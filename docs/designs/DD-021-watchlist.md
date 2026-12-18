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
| P/E | `GET /v10/finance/quoteSummary/{symbol}?modules=summaryDetail&crumb=…` | cookie (`fc.yahoo.com`) + crumb (`/v1/test/getcrumb`) | **Verified live 2026-12-18** through the app's own session: an equity carries `summaryDetail.trailingPE = {"raw": 17.80457, "fmt": "17.80"}` (TCS.NS) and `{"raw": 37.641426, "fmt": "37.64"}` (AAPL); a fund (GOLDBEES.NS) has **no `trailingPE` key** (its `forwardPE` is `{}`). Captured responses are the fixtures in `backend/internal/services/testdata/`. Plain `curl` was still `429`-blocked from this IP at the time, the Go client was not, so Yahoo's limiter is sensitive to request pattern; the app's pause-on-429 handles it. |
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
 Slot      int                `bson:"slot"`                  // 1..WatchlistLimit; the cap is enforced by a unique (user_id, slot) index
 AddedPrice *float64         `bson:"added_price,omitempty"` // raw listing price at add time; "change since added" (nil on legacy entries)
 AddedCurrency string        `bson:"added_currency,omitempty"` // listing currency of AddedPrice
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

Indexes (`internal/db/mongo.go`): unique `{user_id: 1, symbol: 1}` (duplicate → `ErrDuplicate` → 409), unique `{user_id: 1, slot: 1}` (the cap, below) and `{symbol: 1}` for the Logos union.

`name` is stored so the Logos page can name a New row without a Yahoo call and without a holder: `LogoService.newCompanyName` falls back to the watchlist name when no holding has the symbol.

## 3. Persistence

`internal/persistence/watchlist.go` — `WatchlistStore`, bundled into `persistence.Store` like the others. Owner-scoped by construction (`scopedFilter`).

| Method | Behaviour |
|---|---|
| `ListByUser(ctx, userId)` | entries, oldest first |
| `Exists(ctx, userId, symbol)` | membership check, so a duplicate is detected before the cap and Yahoo (§4.1) |
| `Insert(ctx, entry)` | assigns the lowest free `slot` in 1..50: tries slot `n`, and a duplicate-key error on `(user_id, slot)` means that slot is taken, so it tries the next; no free slot → `ErrWatchlistFull`; a duplicate-key error on `(user_id, symbol)` → `ErrDuplicate` (told apart by the index name in the driver error) |
| `Delete(ctx, userId, symbol)` | `ErrNotFound` when absent (→ 404) |
| `WatchedSymbols(ctx)` | **unscoped**, `[]SymbolCount{Symbol, Holders(=watchers), Name}`; only the super admin's Logos page calls it, after its role check (same exception as `HoldingStore.HeldSymbols`) |

**The cap is atomic and hard (owner decision: no soft cap, remove one to add another), so PRD §4.3 holds with no exception.** `ErrWatchlistFull` maps to `400` with the message "Watchlist is full (50). Remove a symbol to add another." Each entry takes a `slot` from 1 to 50 and the unique `(user_id, slot)` index makes the database refuse a 51st entry even when two different symbols are added at the same instant (a count-then-insert would let both through, because the `(user_id, symbol)` index does not serialize different symbols). `Delete` frees the slot. Worst case an add tries 50 inserts, which is trivial for a list this size.

### 3.1 `symbol_prices` — shared symbol history

`internal/persistence/symbol_prices.go` — `SymbolPriceStore`, unscoped by design (market data, no user data), unique index `{symbol: 1, date: 1}`. No TTL index: rows are kept forever.

| Method | Behaviour |
|---|---|
| `Upsert(ctx, prices []SymbolPrice)` | bulk upsert on `(symbol, date)`; re-running changes nothing |
| `Range(ctx, symbol, from, to)` | daily rows ascending |
| `CountSince(ctx, symbol, since)` | rows on or after `since`; one input to local 52-week eligibility |
| `CompleteThrough(ctx, symbol)` | the date up to which history is known gap-free, or none. Stored in a tiny `symbol_history` collection (unique `symbol`, `complete_through`) |
| `SetCompleteThrough(ctx, symbol, date)` | called **only** by a successful backfill/repair, with the newest date it loaded; jumps the value forward |
| `UnsetCompleteThrough(ctx, symbol)` | clears the date; called by the daily append when a split is suspected (§3.2), so the symbol is repaired like a first backfill |
| *(service-side)* advance | not a store method: `SymbolHistoryService.advance` reads `CompleteThrough`, applies `nextComplete` and calls `SetCompleteThrough`. Called by the daily append with the dates of the candles it just stored: moves `complete_through` to the newest one **only if** `nextComplete` proves the window overlaps known-complete history; otherwise leaves it unchanged. This is the persisted "repair needed" state: a gap stays visible until a repair succeeds |

Pure rule `nextComplete(current, fetchedDates)`: `current` unset → unchanged (nothing is known complete until a backfill succeeds); the earliest fetched date is **after** `current` → unchanged (the window does not reach back to known-complete history, so a session in between may be missing); otherwise the newest fetched date. There is no calendar-day tolerance: contiguity comes from Yahoo's own consecutive candles overlapping what we already hold, so exchange holidays and weekends need no special case and a skipped weekday can never be accepted (a Tuesday that failed is simply inside Wednesday's window and is stored by it).

Two thresholds (constants, exported for tests): a symbol **needs repair** when `complete_through` is unset or more than 5 days before today; it is **covered** when it needs no repair and the trailing 365 days hold at least 200 rows (200 is below any exchange's ~250 trading days, so holidays do not matter).
| `Window(ctx, symbol, since)` | max `high` / min `low` since a date, for the local 52-week range |

Nothing here is written for a held-only symbol, and nothing in `portfolio_snapshots` reads or writes this collection.

## 3.2 Capturing history

* **Backfill on first watch.** `WatchlistService.Add`, after the entry is stored, calls `SymbolHistoryService.EnsureBackfill(symbol)`: if the symbol **needs repair** (§3.1: `complete_through` unset or stale, which covers both the first backfill and a gap left while nobody watched), one `GET /v8/finance/chart/{symbol}?range=1y&interval=1d` (the same call shape `price.go` makes; the response carries per-day `close`, `high`, `low`) is upserted with `source: "backfill"`. The upsert is idempotent, so the same fetch both loads the first year and fills a gap left while nobody watched the symbol; `SetCompleteThrough` is called only when it succeeds. A second watcher of a symbol that needs no repair fetches nothing. A failure is logged and never fails the add, and `complete_through` stays where it was, so the repair-needed state persists. The daily job runs the same check for every watched symbol, so a failed first backfill **or a failed re-add repair** is retried on the next run even though that day's row was written successfully: the new row cannot advance `complete_through` across the gap.
* **Daily append.** The existing `snapshot` subcommand gains a final step, after user snapshots succeed: take the distinct `WatchedSymbols` and, through a 5-worker pool, fetch each one's recent candles once (`GET /v8/finance/chart/{symbol}?range=1mo&interval=1d`, parsed by the same `parseChartHistory` as the backfill, so dates come from the exchange's own `timestamp` + `gmtoffset`). The split check below runs on the overlap, then **every** fetched candle is upserted as `source: "job"` (not just the latest, so a session an earlier run missed is filled by the next run), then `AdvanceComplete` with the fetched dates. A window of about a month covers any outage shorter than that; a longer one leaves `complete_through` stale, which `needsRepair` turns into the 1-year repair. **`snapshot --dry-run` skips this whole step**, including backfill and `complete_through` writes: the flag promises "do not write to MongoDB" (DD-002 §5), so with it the step may only report what it would do. One failing symbol is logged and skipped; it never changes the job's user-snapshot result. Idempotent per (symbol, date) like the user job.
* **Splits.** Chart history is split-adjusted when fetched, but rows already stored keep their old scale, so a continuously watched stock that splits would leave pre-split rows at the old price while new rows use the new one, and no gap exists to trigger a repair. Each daily append therefore compares the freshly fetched adjusted closes with our stored closes for the same dates (the overlap of the window); when any pair differs by more than 1% (a corporate action, not rounding — Yahoo's `close` is not dividend-adjusted), the symbol's `complete_through` is **unset**, which flags it as needing repair: the same idempotent 1-year fetch then overwrites every stored row with the adjusted series, and until it succeeds the 52-week range stays on Yahoo. The reconciliation reuses the repair state, so it needs no extra mechanism. The flag is persisted **before** any stored candle is overwritten, so an interrupted run cannot lose it. A listing-currency change against stored rows (each candle keeps the chart `currency`) is handled the same way.
* **No certified holes.** A day Yahoo lists with a null close is kept as skipped; `complete_through` never advances past an uncovered skipped day (the backfill stops before it, the daily advance ignores dates beyond it). A day that stays null leaves the symbol on Yahoo's 52-week range and retried daily: safe, never wrong.
* **Concurrency.** The daily advance is conditional on the marker it read (`AdvanceCompleteThrough`), so a stale decision cannot undo a split flag set by another run; concurrent backfills of one symbol share a fetch in-process, and across processes the repeat is idempotent. `snapshot --user/--date` skips this step (global data belongs to the ordinary daily run); a failed repair counts as the symbol failing in the job report.
* **52-week range.** `Window` over the trailing 365 days, merged with the live day range, replaces Yahoo's `fiftyTwoWeek*` only when the symbol is **covered** (§3.1: no repair needed and ≥ 200 rows in the trailing 365 days); otherwise the Yahoo `meta` value stays the source. Both come from daily high/low, so they agree (a test pins this against the TCS.NS fixture).
* **Still Yahoo:** the live price (5-min cache) and P/E (6 h cache). Stored data replaces only history and the 52-week range.

## 4. Services

### 4.1 `WatchlistService` (`internal/services/watchlist.go`)

* `List(ctx, currentUserId)`: entries → for each, `GetQuote` (reuses the 5-min cache) and `Valuation` (6 h cache), fanned out with a bounded worker pool; joins `HoldingStore.ListByUser` to fill held fields. A per-row failure sets `price_error` on that row only (PRD §4.7).
* `Add(ctx, currentUserId, symbol)`: normalise (`NormalizeProfileSymbol` — reused, not copied) → `Exists` (already watched → 409, **before** the cap and before Yahoo, so a duplicate answers 409 even at 50 entries or during a Yahoo outage) → `GetQuote` (refuses unpriceable symbols → 400) → `Insert` (assigns the slot; `ErrWatchlistFull` → 400; the unique indexes still settle a concurrent duplicate or a concurrent 51st) with `AddedPrice`/`AddedCurrency` from the raw quote and `Name = quote.LongName` (the symbol when Yahoo has no name, so a name is never empty). The normal flow is Test then Add, and Test warms the price cache; `cachedPrice` and the cache-hit branch of `GetQuote` today drop `LongName`, so §4.3 makes the cache carry it. Without that, the cached Add would store an empty name and the Logos New row would lose its company name.
* `Remove(ctx, currentUserId, symbol)`.
* Every method opens a span (`tracer.Start` + `defer endSpan(span, &retErr)`) and binds `logger := s.log(ctx)`.

### 4.2 Held figures

`heldPosition(holdings []domain.Holding, symbol string)` is a pure function: sums `stocks_owned` over holdings whose normalised symbol matches and `stocks_owned > 0`, returns quantity and quantity-weighted average cost. Unrealised % = `(price − avg) / avg × 100`, where `price` comes from the existing `holdingQuote` (so a USD quote on a EUR holding converts exactly like the dashboard). **It is nil when `avg ≤ 0`**: zero-amount buys are valid today (`validateTxnInput` accepts them, `RecomputePosition` keeps the quantity at zero average cost), and an `Inf`/`NaN` would make Go's JSON encoder fail the whole response, so a zero-cost row shows quantity and a blank P&L and never breaks the list.

**Two currencies per held row, kept apart.** `holdingQuote` returns a fresh `Quote` with only price, currency and previous close, converted into the *holding's* currency, so it must not be the source of market fields. Market fields (price, day range, 52-week range, P/E, history, `added_price`) always come from the raw `GetQuote` in the **listing currency** (`currency`) and are never converted. Held fields (`avg_cost_price`, `unrealised_pnl_pct`) are in the **holding currency** (`holding_currency`), and the UI labels each. A USD listing held in EUR therefore shows its USD ranges next to a EUR average cost; only the P&L % uses the converted price.

**Change since added is a raw-to-raw comparison.** `change_since_added_pct = (price − added_price) / added_price × 100`, both from `GetQuote` in the listing currency (`added_currency` is stored so a currency change on the listing yields nil rather than a wrong number). It never goes through `holdingQuote` and does not depend on holding the symbol: buying or selling after the entry was created changes `held`, not this figure. Nil when `added_price` is absent (legacy entry) or ≤ 0. Holdings of one symbol in different currencies are not mixed: the first holding's currency wins and others in another currency are skipped (documented edge; real portfolios hold one listing per currency).

### 4.3 Quote and valuation

* `cachedPrice` also stores `LongName`, and the cache-hit branch of `GetQuote` returns it (it is dropped today). Other callers ignore the extra field.
* `Quote` gains `DayHigh`, `DayLow`, `FiftyTwoWeekHigh`, `FiftyTwoWeekLow *float64` (pointers: absent ≠ 0). `fetch` fills them from `meta`; `cachedPrice` carries them. Existing consumers ignore the new fields, so `/prices` and `/summary` are unchanged.
* `CompanyProfileService.LookupValuation(ctx, symbol) (Valuation, error)`: reuses `currentSession`/`get` (cookie + crumb), requests `modules=summaryDetail`, extracts `trailingPE.raw`. Own cache, TTL 6 h; negative results (no P/E) are cached too so a fund is not re-queried on every load. **Rejection handling is the profile path's, reused, not re-invented:** a 401/403 means the cookie/crumb session expired, so the session is dropped (`dropSession`) and the request retried once with a fresh one, exactly as `fetchOnce` does for profiles; otherwise watchlist-only traffic would keep a dead session and show blank P/E indefinitely. A 429 is rate limiting, not a bad session, so the session is kept and the valuation is "unavailable" (P/E blank, not cached as a negative result).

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

`WatchlistItem` also carries `added_price`, `added_currency` and `change_since_added_pct` (nullable; definition in §4.2), plus `quantity`, `avg_cost_price`, `holding_currency` and `unrealised_pnl_pct` for held rows. `unrealised_pnl_pct` is nil for a zero-cost position.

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
* Add form: ticker input + **Test** (reuses the holding form's `/api/market/price` call) + **Add**. Surfaces `409`/`400` messages inline. A `n / 50` counter sits beside the form; at 50 the **Add** button is disabled with the hint "Watchlist is full (50). Remove a symbol to add another." and re-enables as soon as a remove succeeds. The server stays the authority (a stale page that still submits gets the same `400`).
* Columns: logo tile (`StockIcon`), symbol/name, price, day change %, day range, 52-week range, P/E, **quantity**, avg cost, P&L % (blank for Nil rows and for a zero-cost position), **change since added %**, a **history sparkline**, remove action. Price and range cells show the listing currency; avg cost and P&L show the holding currency, each labelled. Range cells render a small bar marking where the price sits between low and high.
* History: `useSymbolHistory(symbol)` fetches `GET /watchlist/{symbol}/history` lazily (when the row scrolls into view or is expanded) and renders a sparkline of `close`; an empty or failed history shows `—` and never blocks the row. Change since added shows `—` when null.
* Data hook `useWatchlist` fetches `GET /watchlist`, refetches on add/remove, and reuses the app's price-refresh cadence.
* Types come from `schema.gen.ts` (`npm run gen:api`); naming follows `id-length` (`npm run lint:changed`).

## 7. Testing (behaviour only)

| Layer | Tests |
|---|---|
| Pure | `heldPosition` (sum, weighted avg, zero-quantity excluded, case-insensitive match); `filterByTab`; range-position math; `pnlPct` is nil for zero average cost; `changeSinceAdded` (up, down, nil for a legacy entry or a currency mismatch) |
| Service additions | a zero-cost held position lists with a nil P&L and does not fail the other rows; a USD listing held in EUR keeps its USD day/52-week ranges and shows a EUR avg cost and converted P&L; change since added for that row compares raw USD to raw USD (no move in price or rate → 0%), and buying or selling the symbol after adding does not change it; a duplicate add returns 409 at 50 entries and while Yahoo is down; two concurrent adds of different symbols at 49 entries → exactly one succeeds (slot index) |
| Service (mocked price/profile fetchers, mtest) | add normalises and refuses duplicate (409), cap (400), unpriceable symbol (400); list never returns another user's rows; remove absent → `ErrNotFound`; one failing quote does not fail the list |
| Handlers | status codes 200/201/204/400/401/404/409; CSRF header required on POST/DELETE |
| Valuation | fixture-based parse of `trailingPE` incl. `{}` (fund, no P/E); 429 → blank, session kept; 401 with an expired session → session dropped and one retry with a fresh session succeeds (P/E returned), and a 401 that persists after the retry → blank |
| Logos | `List(New)` includes a watched-only symbol; a decided symbol is excluded; name falls back to the watchlist name |
| Symbol history | two users watching one symbol → one row per day; backfill runs once (second watcher fetches nothing); re-running the job the same day adds nothing; weekend run rewrites the last trading day; one failing symbol does not stop the others or the user snapshots; backfill failure does not fail the add; history for an unwatched symbol → 404; 52-week from stored data equals the fixture's Yahoo value, and falls back to Yahoo while coverage is incomplete (young listing, or a gap); backfill fails then the daily row succeeds → the next run still backfills (`complete_through` unset) and the 52-week range stays on Yahoo until it does; **a previously complete symbol goes unwatched for weeks, the re-add repair fails, the daily append succeeds → `complete_through` does not advance, the next run retries the repair, and the partial local range is never served (PRD §4.12)**; last watcher removes the symbol, a long gap passes, someone re-adds it → the gap is repaired by one fetch and no partial local range is ever served; a held-only symbol gets no row; `portfolio_snapshots` untouched by the job step; **split: stored pre-split closes at 200, the fetched adjusted close for the same date is 100 → `complete_through` is unset, the repair overwrites the rows with the adjusted series, and the 52-week high is ~half the old one; a 0.3% difference does not trigger it**; **`snapshot --dry-run` writes nothing to `symbol_prices` or `symbol_history`, and does not fetch a backfill** (command-level test) |
| Frontend | tabs filter and show counts; Nil row has blank avg/P&L; add error messages; remove calls DELETE; a held row shows quantity and avg cost and a USD-listing/EUR-holding row labels both currencies; change since added renders with sign and `—` when null; the sparkline renders from history points, and an empty or failing history shows `—` while the row still renders |

No DB-availability or DB-error tests (only `ErrNoDocuments` → 404).

## 8. Risks

| Risk | Mitigation |
|---|---|
| Yahoo `429` on a cold 50-row list | 6 h P/E cache shared across users, bounded concurrency, P/E degrades to `—`, price path unaffected |
| `trailingPE` JSON shape | verified and fixture-tested (§1); a missing key, `{}` or a non-positive value is "no P/E" |
| Yahoo changes chart `meta` | new fields are pointers; absent shows `—`, never breaks the row |
| 1-year backfill of a 50-symbol list loads in one burst | one chart call per *new* symbol, shared across users, non-fatal, retried by the daily job; bounded pool |
| Chart daily `high`/`low` arrays hold nulls (halts, holidays) | rows with a null close are skipped; a null high/low falls back to close |
| Stored 52-week differs from Yahoo's after a split | chart data is split-adjusted like `meta`; fixture test compares both |
| Watch entries leak into portfolio numbers | separate collection; no service that sums holdings reads it (test asserts `/summary` unchanged) |
