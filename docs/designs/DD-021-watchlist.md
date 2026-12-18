# DD-021: Watchlist — Design Document

* **Status**: Draft v1
* **Implements**: [PRD-021](../prds/PRD-021-watchlist.md)
* **Rollout plan**: [PD-065](../plans/PD-065-watchlist.md)

## 0. Decisions at a glance

| # | Decision | Why |
|---|---|---|
| D1 | New Mongo collection `watchlist`, one document per (user, symbol) | a watch entry is not a holding; keeps it out of every portfolio computation (PRD §4.2) |
| D2 | Three endpoints: `GET /watchlist`, `POST /watchlist`, `DELETE /watchlist/{symbol}` | no PUT: nothing on an entry is editable |
| D3 | Market fields come from the **chart `meta`** the app already fetches | verified live 2026-12-18: `regularMarketPrice`, `regularMarketDayHigh/Low`, `fiftyTwoWeekHigh/Low`, no auth |
| D4 | P/E comes from `quoteSummary` `summaryDetail.trailingPE` through the existing crumb session | `v7/finance/quote` returns 401; quoteSummary needs cookie + crumb, which `CompanyProfileService` already owns |
| D5 | P/E has its own long TTL cache (6 h), separate from the 5-min price cache | P/E barely moves intraday; quoteSummary is one call per symbol and Yahoo rate-limits (429 hit while probing) |
| D6 | `held` is computed server-side by joining the user's holdings (`stocks_owned > 0`) | one source of truth for tabs and held figures |
| D7 | Tabs are client-side filters over `GET /watchlist` | one list ≤ 50 rows; no extra endpoint |
| D8 | Logos: the Logos **New** tab lists `HeldSymbols ∪ WatchedSymbols` | "added automatically to admin" without creating company state |
| D9 | Cap 50, enforced in the service before insert | owner decision; protects Yahoo rate limits |
| D10 | Backend PRs first (4), then one frontend PR | repo rule: FE and BE never in one PR |
| D11 | Watchlist history lives in a new shared collection `symbol_prices`, one doc per (symbol, trading day) | a close is a market fact, identical for every user; storing it per user is the redundancy the owner rejected |
| D12 | `portfolio_snapshots`, `healSnapshots` and `RecomputeFrom` are untouched; held-only symbols get no `symbol_prices` row | owner: the current snapshot setup works; held history stays on its existing path |
| D13 | Kept forever; one-time 1-year backfill on first watch, then the daily `snapshot` job appends | owner decision; ~250 small docs per symbol per year; the 52-week range is computed locally while stored rows cover the trailing year |
| D15 | Completeness is a persisted date, `complete_through` (`symbol_history` doc), not "rows exist" and not "newest row is recent". A daily row advances it only when it follows without a gap; only a successful backfill/repair can jump it forward. Local 52-week needs **coverage** (`complete_through` recent and enough rows) | a daily row written after a failed backfill **or a failed repair** must not hide the missing days; a symbol unwatched for months must not report a range built from today's row alone |
| D14 | Row date = the quote's own exchange-local trading date, not the wall-clock day | a weekend or holiday run rewrites the last trading day (idempotent upsert), so no calendar or carry-forward logic is needed |

## 1. Yahoo investigation (2026-12-18)

| Need | Endpoint | Auth | Result |
|---|---|---|---|
| Price, previous close, day high/low, 52-week high/low, volume, long name | `GET /v8/finance/chart/{symbol}?range=1d&interval=1d` → `chart.result[0].meta` | none | Verified for `TCS.NS`: `regularMarketPrice 2540`, `regularMarketDayHigh 2540`, `regularMarketDayLow 2468.3`, `fiftyTwoWeekHigh 3350`, `fiftyTwoWeekLow 1976.8`. `price.go` decodes the same response and discards these fields. |
| P/E | `GET /v10/finance/quoteSummary/{symbol}?modules=summaryDetail&crumb=…` | cookie (`fc.yahoo.com`) + crumb (`/v1/test/getcrumb`) | Crumb fetch verified (18 chars). The value probe was cut off by Yahoo's `429 Too Many Requests` — **the JSON shape of `summaryDetail.trailingPE` is unverified; PD-065 task 6 captures a fixture before the field is coded.** |
| Batch quote | `GET /v7/finance/quote?symbols=…` | — | `401 Unauthorized`: unusable. |

Consequences:

* One chart call already yields every market field except P/E; extending `Quote` is additive and costs no extra request.
* P/E exists only for equities. Funds, ETFs and mutual funds return no `trailingPE`; the field is optional end to end (`null` in the API, `—` in the UI).
* quoteSummary is the scarce resource: ≤ 50 calls per user per 6 h worst case, reused across users because the cache is keyed on symbol, not user. Concurrency to Yahoo is capped (5 in flight) when a list loads cold.

## 2. Data model

```go
// internal/domain/watchlist.go
type WatchlistEntry struct {
 Id        primitive.ObjectID `bson:"_id,omitempty"`
 UserId    primitive.ObjectID `bson:"user_id"`
 Symbol    string             `bson:"symbol"`     // NormalizeSymbol: trimmed, upper-case
 Name      string             `bson:"name"`       // Yahoo longName at add time; names the Logos New row
 CreatedAt time.Time          `bson:"created_at"`
 AddedPrice *float64         `bson:"added_price,omitempty"` // quote at add time; "change since added"
}

const WatchlistLimit = 50

// internal/domain/symbol_price.go — shared across users (§3.1)
type SymbolPrice struct {
 Symbol   string    `bson:"symbol"`   // normalized, upper-case
 Date     string    `bson:"date"`     // exchange-local trading day, YYYY-MM-DD
 Close    float64   `bson:"close"`
 High     float64   `bson:"high"`
 Low      float64   `bson:"low"`
 Currency string    `bson:"currency"`
 Source   string    `bson:"source"`   // "backfill" | "job"
 StoredAt time.Time `bson:"stored_at"`
}
```

Indexes (`internal/db/mongo.go`): unique `{user_id: 1, symbol: 1}` (duplicate → `ErrDuplicate` → 409) and `{symbol: 1}` for the Logos union.

`name` is stored so the Logos page can name a New row without a Yahoo call and without a holder: `LogoService.newCompanyName` falls back to the watchlist name when no holding has the symbol.

## 3. Persistence

`internal/persistence/watchlist.go` — `WatchlistStore`, bundled into `persistence.Store` like the others. Owner-scoped by construction (`scopedFilter`).

| Method | Behaviour |
|---|---|
| `ListByUser(ctx, userId)` | entries, oldest first |
| `Count(ctx, userId)` | for the cap |
| `Insert(ctx, entry)` | `ErrDuplicate` on the unique index |
| `Delete(ctx, userId, symbol)` | `ErrNotFound` when absent (→ 404) |
| `WatchedSymbols(ctx)` | **unscoped**, `[]SymbolCount{Symbol, Holders(=watchers), Name}`; only the super admin's Logos page calls it, after its role check (same exception as `HoldingStore.HeldSymbols`) |

The cap is checked with `Count` then `Insert`. Two concurrent adds could land at 51; accepted — the cap protects Yahoo load, not integrity, and a single user racing themselves is not a threat model worth a transaction.

### 3.1 `symbol_prices` — shared symbol history

`internal/persistence/symbol_prices.go` — `SymbolPriceStore`, unscoped by design (market data, no user data), unique index `{symbol: 1, date: 1}`. No TTL index: rows are kept forever.

| Method | Behaviour |
|---|---|
| `Upsert(ctx, prices []SymbolPrice)` | bulk upsert on `(symbol, date)`; re-running changes nothing |
| `Range(ctx, symbol, from, to)` | daily rows ascending |
| `CountSince(ctx, symbol, since)` | rows on or after `since`; one input to local 52-week eligibility |
| `CompleteThrough(ctx, symbol)` | the date up to which history is known gap-free, or none. Stored in a tiny `symbol_history` collection (unique `symbol`, `complete_through`) |
| `SetCompleteThrough(ctx, symbol, date)` | called **only** by a successful backfill/repair, with the newest date it loaded; jumps the value forward |
| `AdvanceComplete(ctx, symbol, rowDate)` | called by the daily append: moves `complete_through` to `rowDate` **only if** `nextComplete` says the row follows without a gap; otherwise leaves it unchanged. This is the persisted "repair needed" state: a gap stays visible until a repair succeeds |

Pure rule `nextComplete(current, rowDate)`: unset → unchanged (nothing is known complete until a backfill succeeds); `rowDate` more than 5 days after `current` → unchanged (a gap); otherwise `max(current, rowDate)`.

Two thresholds (constants, exported for tests): a symbol **needs repair** when `complete_through` is unset or more than 5 days before today; it is **covered** when it needs no repair and the trailing 365 days hold at least 200 rows (200 is below any exchange's ~250 trading days, so holidays do not matter).
| `Window(ctx, symbol, since)` | max `high` / min `low` since a date, for the local 52-week range |

Nothing here is written for a held-only symbol, and nothing in `portfolio_snapshots` reads or writes this collection.

## 3.2 Capturing history

* **Backfill on first watch.** `WatchlistService.Add`, after the entry is stored, calls `SymbolHistoryService.EnsureBackfill(symbol)`: if the symbol **needs repair** (§3.1: `complete_through` unset or stale, which covers both the first backfill and a gap left while nobody watched), one `GET /v8/finance/chart/{symbol}?range=1y&interval=1d` (the same call shape `price.go` makes; the response carries per-day `close`, `high`, `low`) is upserted with `source: "backfill"`. The upsert is idempotent, so the same fetch both loads the first year and fills a gap left while nobody watched the symbol; `SetCompleteThrough` is called only when it succeeds. A second watcher of a symbol that needs no repair fetches nothing. A failure is logged and never fails the add, and `complete_through` stays where it was, so the repair-needed state persists. The daily job runs the same check for every watched symbol, so a failed first backfill **or a failed re-add repair** is retried on the next run even though that day's row was written successfully: the new row cannot advance `complete_through` across the gap.
* **Daily append.** The existing `snapshot` subcommand gains a final step, after user snapshots succeed: take the distinct `WatchedSymbols`, fetch each quote once (the 5-min cache and a 5-worker pool apply), derive the trading date from `regularMarketTime` + `gmtoffset`, and upsert one `source: "job"` row, then `AdvanceComplete` (a no-op across a gap). One failing symbol is logged and skipped; it never changes the job's user-snapshot result. Idempotent per (symbol, date) like the user job.
* **52-week range.** `Window` over the trailing 365 days, merged with the live day range, replaces Yahoo's `fiftyTwoWeek*` only when the symbol is **covered** (§3.1: no repair needed and ≥ 200 rows in the trailing 365 days); otherwise the Yahoo `meta` value stays the source. Both come from daily high/low, so they agree (a test pins this against the TCS.NS fixture).
* **Still Yahoo:** the live price (5-min cache) and P/E (6 h cache). Stored data replaces only history and the 52-week range.

## 4. Services

### 4.1 `WatchlistService` (`internal/services/watchlist.go`)

* `List(ctx, currentUserId)`: entries → for each, `GetQuote` (reuses the 5-min cache) and `Valuation` (6 h cache), fanned out with a bounded worker pool; joins `HoldingStore.ListByUser` to fill held fields. A per-row failure sets `price_error` on that row only (PRD §4.7).
* `Add(ctx, currentUserId, symbol)`: normalise (`NormalizeProfileSymbol` — reused, not copied) → cap check → `GetQuote` (refuses unpriceable symbols → 400) → `Insert` with `Name = quote.LongName` (the symbol when Yahoo has no name, so a name is never empty). The normal flow is Test then Add, and Test warms the price cache; `cachedPrice` and the cache-hit branch of `GetQuote` today drop `LongName`, so §4.3 makes the cache carry it. Without that, the cached Add would store an empty name and the Logos New row would lose its company name.
* `Remove(ctx, currentUserId, symbol)`.
* Every method opens a span (`tracer.Start` + `defer endSpan(span, &retErr)`) and binds `logger := s.log(ctx)`.

### 4.2 Held figures

`heldPosition(holdings []domain.Holding, symbol string)` is a pure function: sums `stocks_owned` over holdings whose normalised symbol matches and `stocks_owned > 0`, returns quantity and quantity-weighted average cost. Unrealised % = `(price − avg) / avg × 100`, where `price` comes from the existing `holdingQuote` (so a USD quote on a EUR holding converts exactly like the dashboard). Holdings of one symbol in different currencies are not mixed: the first holding's currency wins and others in another currency are skipped (documented edge; real portfolios hold one listing per currency).

### 4.3 Quote and valuation

* `cachedPrice` also stores `LongName`, and the cache-hit branch of `GetQuote` returns it (it is dropped today). Other callers ignore the extra field.
* `Quote` gains `DayHigh`, `DayLow`, `FiftyTwoWeekHigh`, `FiftyTwoWeekLow *float64` (pointers: absent ≠ 0). `fetch` fills them from `meta`; `cachedPrice` carries them. Existing consumers ignore the new fields, so `/prices` and `/summary` are unchanged.
* `CompanyProfileService.LookupValuation(ctx, symbol) (Valuation, error)`: reuses `currentSession`/`get` (cookie + crumb, drop-on-reject), requests `modules=summaryDetail`, extracts `trailingPE.raw`. Own cache, TTL 6 h; negative results (no P/E) are cached too so a fund is not re-queried on every load. A 429/401 returns an "unavailable" valuation (P/E blank) without poisoning the session.

### 4.4 Logos integration

`LogoService` gains a `watched` dependency (`WatchedSymbols`). `List(DisplayNew)` merges `HeldSymbols()` and `WatchedSymbols()` by symbol (holders summed, name from holders first, else watchlist) before `newSymbols` filters out settled companies. `newCompanyName` falls back to the watchlist name when `SymbolName` is empty. `requireHeld` is unchanged (PRD §5).

## 5. API

New path file `api/specs/watchlist/watchlist.yaml`, registered in `openapi.yaml`; components inline in `portfolio-api.yaml`.

| Operation | Success | Errors |
|---|---|---|
| `GET /watchlist` | `200 {items: WatchlistItem[], limit: 50}` | `401` |
| `POST /watchlist` `{symbol}` | `201 WatchlistItem` | `400` invalid/unpriceable symbol or list full, `409` already watched |
| `DELETE /watchlist/{symbol}` | `204` | `404` not on the list |
| `GET /watchlist/{symbol}/history?from&to` | `200 {symbol, points: [{date, close, high, low}]}` | `401`, `404` symbol not on the caller's list (history is only readable for symbols the caller watches, so the store cannot be browsed) |

`WatchlistItem` also carries `added_price` and `change_since_added_pct` (both nullable).

```yaml
WatchlistItem:
  type: object
  required: [symbol, name, held]
  properties:
    symbol: {type: string}
    name: {type: string}
    currency: {type: string}
    price: {type: number, nullable: true}
    previous_close: {type: number, nullable: true}
    day_change_pct: {type: number, nullable: true}
    day_high: {type: number, nullable: true}
    day_low: {type: number, nullable: true}
    fifty_two_week_high: {type: number, nullable: true}
    fifty_two_week_low: {type: number, nullable: true}
    pe: {type: number, nullable: true}
    price_error: {type: boolean}
    held: {type: boolean}
    quantity: {type: number, nullable: true}
    avg_cost_price: {type: number, nullable: true}
    holding_currency: {type: string, nullable: true}
    unrealised_pnl_pct: {type: number, nullable: true}
```

State-changing calls need the `X-Requested-With` header like every other route (existing `CSRFCheck`). No new auth rule: the route is session-gated, and the handler takes the caller's id from context, so there is no `:id` of another user to enumerate.

## 6. Frontend

* Route `/watchlist` in the `ui2` shell; nav item next to Transactions. Page: `ui2/watchlist/WatchlistPage.tsx` (+ `WatchlistTable.tsx`, `AddSymbolForm.tsx`).
* Tabs **All / Holdings / Nil** with counts; `?tab=` in the URL via the router's search params. Filter is a pure function `filterByTab(items, tab)` tested directly.
* Add form: ticker input + **Test** (reuses the holding form's `/api/market/price` call) + **Add**. Surfaces `409`/`400` messages inline.
* Columns: logo tile (`StockIcon`), symbol/name, price, day change %, day range, 52-week range, P/E, avg cost, P&L % (blank for Nil rows), remove action. Range cells render a small bar marking where the price sits between low and high.
* Data hook `useWatchlist` fetches `GET /watchlist`, refetches on add/remove, and reuses the app's price-refresh cadence.
* Types come from `schema.gen.ts` (`npm run gen:api`); naming follows `id-length` (`npm run lint:changed`).

## 7. Testing (behaviour only)

| Layer | Tests |
|---|---|
| Pure | `heldPosition` (sum, weighted avg, zero-quantity excluded, case-insensitive match); `filterByTab`; range-position math |
| Service (mocked price/profile fetchers, mtest) | add normalises and refuses duplicate (409), cap (400), unpriceable symbol (400); list never returns another user's rows; remove absent → `ErrNotFound`; one failing quote does not fail the list |
| Handlers | status codes 200/201/204/400/401/404/409; CSRF header required on POST/DELETE |
| Valuation | fixture-based parse of `trailingPE` incl. `{}` (fund, no P/E); 429 → blank, session kept |
| Logos | `List(New)` includes a watched-only symbol; a decided symbol is excluded; name falls back to the watchlist name |
| Symbol history | two users watching one symbol → one row per day; backfill runs once (second watcher fetches nothing); re-running the job the same day adds nothing; weekend run rewrites the last trading day; one failing symbol does not stop the others or the user snapshots; backfill failure does not fail the add; history for an unwatched symbol → 404; 52-week from stored data equals the fixture's Yahoo value, and falls back to Yahoo while coverage is incomplete (young listing, or a gap); backfill fails then the daily row succeeds → the next run still backfills (`complete_through` unset) and the 52-week range stays on Yahoo until it does; **a previously complete symbol goes unwatched for weeks, the re-add repair fails, the daily append succeeds → `complete_through` does not advance, the next run retries the repair, and the partial local range is never served (PRD §4.12)**; last watcher removes the symbol, a long gap passes, someone re-adds it → the gap is repaired by one fetch and no partial local range is ever served; a held-only symbol gets no row; `portfolio_snapshots` untouched by the job step |
| Frontend | tabs filter and show counts; Nil row has blank avg/P&L; add error messages; remove calls DELETE |

No DB-availability or DB-error tests (only `ErrNoDocuments` → 404).

## 8. Risks

| Risk | Mitigation |
|---|---|
| Yahoo `429` on a cold 50-row list | 6 h P/E cache shared across users, bounded concurrency, P/E degrades to `—`, price path unaffected |
| `trailingPE` JSON shape unverified | task 6 records a fixture first; field coded against it |
| Yahoo changes chart `meta` | new fields are pointers; absent shows `—`, never breaks the row |
| 1-year backfill of a 50-symbol list loads in one burst | one chart call per *new* symbol, shared across users, non-fatal, retried by the daily job; bounded pool |
| Chart daily `high`/`low` arrays hold nulls (halts, holidays) | rows with a null close are skipped; a null high/low falls back to close |
| Stored 52-week differs from Yahoo's after a split | chart data is split-adjusted like `meta`; fixture test compares both |
| Watch entries leak into portfolio numbers | separate collection; no service that sums holdings reads it (test asserts `/summary` unchanged) |
