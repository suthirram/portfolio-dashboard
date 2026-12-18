# PD-065: Rollout plan — Watchlist page

* **Status**: Draft v1 — owner decisions of 2026-12-18 applied (private per user, 50-symbol cap, ticker + Test button, no search, avg = average cost, tabs All / Holdings / Nil)
* **Owner**: project owner
* **Goal**: Every user keeps a private watchlist on a new page: add and remove symbols, see live price, day high/low, 52-week high/low and P/E, and — for symbols they also hold — average cost, quantity and unrealised P&L. Tabs filter All / Holdings / Nil. Watched symbols appear in the super admin's Logos New tab automatically.
* **Architecture**: new `watchlist` Mongo collection and `WatchlistService`; market fields come from the chart `meta` the app already fetches (`Quote` gains day/52-week fields); P/E from `quoteSummary` through the existing crumb session in `CompanyProfileService` with a 6 h cache; `held` joins the user's holdings; Logos New = `HeldSymbols ∪ WatchedSymbols`.
* **Tech stack**: Go 1.26, echo + oapi-codegen strict server, mongo-driver v1 (mtest), zap, OTel; React 18, TypeScript, Vite, vitest + Testing Library, openapi-typescript. No new dependencies.
* **Spec**: [PRD-021](../prds/PRD-021-watchlist.md) · [DD-021](../designs/DD-021-watchlist.md)

## Rules this plan follows

| Rule | How it shows up |
|---|---|
| Reuse before writing | `NormalizeProfileSymbol`, `holdingQuote`, `currentSession`, `scopedFilter`, `StockIcon`, the holding form's Test call are called, not copied |
| Branch → PR, never `main` | one branch per PR from `main` |
| Frontend and backend never in one PR | PR2–PR5 backend, PR6 frontend |
| Three gates per slice | table below |
| PR body < 200 words, What / How to test / No regression; curl in endpoint PRs | §PR bodies |
| Behaviour tests only | no DB-availability/error tests; only `ErrNoDocuments` → 404 |
| Naming | `userId`, `currentUserId`, descriptive locals; never `uid` |
| Logging / tracing | `logger := s.log(ctx)` once; `zap.Error(err)`; every service method opens a span |
| Gitmoji, subject ≤ 50 chars, no AI attribution | every commit and PR |
| Edit tool for source | every Modify step is an Edit (current → replacement) |

## File map

| Action | File | Responsibility |
|---|---|---|
| Create | `docs/prds/PRD-021-watchlist.md`, `docs/designs/DD-021-watchlist.md`, `docs/plans/PD-065-watchlist.md` | this docs PR |
| Create | `backend/api/specs/watchlist/watchlist.yaml` | path file |
| Modify | `backend/api/specs/openapi.yaml`, `backend/api/specs/portfolio-api.yaml` | register paths; `WatchlistItem`, `WatchlistList`, `AddWatchlistRequest` |
| Create | `backend/internal/domain/watchlist.go` | `WatchlistEntry`, `WatchlistLimit` |
| Create | `backend/internal/persistence/watchlist.go` (+ wire into `persistence.Store`) | `WatchlistStore` |
| Modify | `backend/internal/db/mongo.go` | unique `(user_id, symbol)` and `symbol` indexes |
| Modify | `backend/internal/services/price.go` | `Quote` + cache carry day / 52-week fields |
| Create | `backend/internal/services/watchlist.go`, `watchlist_held.go` | service; pure `heldPosition` |
| Create | `backend/internal/controllers/watchlist.go` | thin handlers |
| Modify | `backend/internal/services/company_profile.go` | `LookupValuation` (P/E) |
| Modify | `backend/internal/services/logos.go`, `backend/internal/persistence/watchlist.go` | New tab = held ∪ watched |
| Create | `backend/internal/domain/symbol_price.go`, `backend/internal/persistence/symbol_prices.go` | shared `SymbolPrice` and `SymbolPriceStore` (`Upsert`, `Range`, `CountSince`, `Window`, `CompleteThrough`, `SetCompleteThrough`, `AdvanceComplete`); unique `(symbol, date)` index in `db/mongo.go` |
| Create | `backend/internal/services/symbol_history.go` | `EnsureBackfill` (1-year chart), daily append, local 52-week range |
| Modify | `backend/cmd/snapshot.go` | final step: append today's row per watched symbol (user snapshot code untouched) |
| Create | `frontend/src/ui2/watchlist/*` | page, table, add form, hook, `filterByTab` |
| Modify | `frontend/src/lib/api/schema.gen.ts`, ui2 router + nav | generated types; route `/watchlist` |

## PR sequence

| PR | Branch | Slice | No regression | Adds value | Test that fails without it |
|---|---|---|---|---|---|
| 1 | `docs/PD-065-watchlist` | PRD + DD + plan | docs only | owner-reviewed design | n/a (docs) |
| 2 | `feat/PD-065-watchlist-api` | spec, store, `Quote` fields, service, handlers: add / list / remove with price, day and 52-week ranges, held figures | `Quote` fields are additive; `/prices` `/summary` untouched | working watchlist API | cap, duplicate, privacy, held join |
| 3 | `feat/PD-065-watchlist-pe` | `LookupValuation` + `pe` on items | field is nullable; profile lookups untouched | P/E in the API | fixture parse; 429 → blank |
| 4 | `feat/PD-065-watchlist-logos` | Logos New tab includes watched symbols | only the super admin's New listing changes, and only by adding rows | admin sees watched symbols for logo curation | watched-only symbol listed; decided excluded |
| 5 | `feat/PD-065-symbol-history` | shared `symbol_prices`, 1-year backfill on first watch, daily append in the `snapshot` job, `/watchlist/{symbol}/history`, local 52-week range, `change_since_added_pct` | new collection and one extra job step after user snapshots; `portfolio_snapshots`, `healSnapshots`, `RecomputeFrom` untouched | history and a 52-week range from our own data | one row per symbol/day across users; backfill once; idempotent re-run; failing symbol isolated |
| 6 | `feat/PD-065-watchlist-ui` | page, tabs, add/remove, nav, history sparkline | new route and nav entry only | the feature | tabs/count/blank-Nil/error messages |

Each PR builds on merged work only. PR 3 and PR 4 are independent after PR 2.

## Task 1 — Docs PR (this PR)

**Files:** `docs/prds/PRD-021-watchlist.md`, `docs/designs/DD-021-watchlist.md`, `docs/plans/PD-065-watchlist.md`

* [x] Write PRD, DD and plan.
* [ ] Owner reviews; open the PR with gitmoji title `📝 Add watchlist PRD, design and plan`.

```bash
git add docs/prds/PRD-021-watchlist.md docs/designs/DD-021-watchlist.md docs/plans/PD-065-watchlist.md
git commit -m "📝 Add watchlist PRD, DD and plan"
```

## Task 2 — API contract (PR 2)

**Files:** `backend/api/specs/watchlist/watchlist.yaml`, `backend/api/specs/openapi.yaml`, `backend/api/specs/portfolio-api.yaml`, generated `backend/api/*.gen.go`

WHY: the spec is the contract both PRs build on, and codegen fails the build if a handler drifts from it. Paths use `$ref` into the inline components, like `gold.yaml`.

* [ ] Create `watchlist/watchlist.yaml`:

```yaml
watchlist:
  get:
    operationId: listWatchlist
    tags: [Watchlist]
    summary: The caller's watchlist with live market data
    responses:
      "200":
        description: Watchlist
        content:
          application/json:
            schema: {$ref: "../portfolio-api.yaml#/components/schemas/WatchlistList"}
      "401": {$ref: "../portfolio-api.yaml#/components/responses/Unauthorized"}
  post:
    operationId: addWatchlistSymbol
    tags: [Watchlist]
    summary: Add a symbol (max 50 per user)
    requestBody:
      required: true
      content:
        application/json:
          schema: {$ref: "../portfolio-api.yaml#/components/schemas/AddWatchlistRequest"}
    responses:
      "201":
        description: Added
        content:
          application/json:
            schema: {$ref: "../portfolio-api.yaml#/components/schemas/WatchlistItem"}
      "400": {$ref: "../portfolio-api.yaml#/components/responses/BadRequest"}
      "401": {$ref: "../portfolio-api.yaml#/components/responses/Unauthorized"}
      "409": {$ref: "../portfolio-api.yaml#/components/responses/Conflict"}
symbol:
  delete:
    operationId: removeWatchlistSymbol
    tags: [Watchlist]
    summary: Remove a symbol from the caller's watchlist
    parameters:
      - {name: symbol, in: path, required: true, schema: {type: string}}
    responses:
      "204": {description: Removed}
      "401": {$ref: "../portfolio-api.yaml#/components/responses/Unauthorized"}
      "404": {$ref: "../portfolio-api.yaml#/components/responses/NotFound"}
```

* [ ] In `openapi.yaml` register `/watchlist` → `./watchlist/watchlist.yaml#/watchlist`, `/watchlist/{symbol}` → `#/symbol`, and a `Watchlist` tag. In `portfolio-api.yaml` add the `WatchlistItem` schema from DD-021 §5, `WatchlistList {items, limit}`, `AddWatchlistRequest {symbol}`. Reuse the existing `BadRequest` / `Conflict` / `NotFound` / `Unauthorized` responses; add one only if absent.
* [ ] Regenerate. Run: `cd backend && go generate -tags tools ./...` — Expected: `models.gen.go` and `server.gen.go` gain the Watchlist types; the build fails until Task 5 adds the handlers, so stage and let Task 5 commit (same pattern as PD-048 spec tasks).

## Task 3 — Store, indexes, domain (PR 2)

**Files:** `backend/internal/domain/watchlist.go`, `backend/internal/persistence/watchlist.go`, `backend/internal/db/mongo.go`, `backend/internal/persistence/store.go` (where `Store` bundles stores)

WHY: owner scoping lives in the store so no caller can forget it; the unique index turns a duplicate into `ErrDuplicate` instead of a race.

* [ ] `domain/watchlist.go`: the struct and `WatchlistLimit = 50` from DD-021 §2.
* [ ] `persistence/watchlist.go` mirrors `sessions.go`/`holdings.go` (`writeTimeout`/`readTimeout`, `translateFindErr`, `ErrDuplicate` mapping from the driver's duplicate-key error exactly as `HoldingStore`/`CompanyStore` do). Methods: `ListByUser`, `Exists`, `Insert` (assigns the lowest free `slot` 1..50, retrying on a duplicate-key error for `(user_id, slot)`; none free → `ErrWatchlistFull`; a duplicate on `(user_id, symbol)` → `ErrDuplicate`; the two are told apart by the index named in the driver error), `Delete` (`DeletedCount == 0` → `ErrNotFound`), `WatchedSymbols` (aggregate `$group` on `symbol`, `$addToSet user_id`, `$first name`; unscoped, doc comment states the super-admin-only exception like `HeldSymbols`).
* [ ] `db/mongo.go`: add `"watchlist"` indexes `{user_id:1, symbol:1}` unique, `{user_id:1, slot:1}` unique (the atomic cap) and `{symbol:1}`. `WatchlistEntry` also carries `Slot`, `AddedPrice` and `AddedCurrency` (DD-021 §2).
* [ ] Verify: `cd backend && go build ./internal/...` — Expected: builds (the generated handlers are not yet referenced from `internal/persistence`).

## Task 4 — Market fields on `Quote` (PR 2)

**Files:** `backend/internal/services/price.go`, `backend/internal/services/price_test.go`

WHY: the chart response already carries these; decoding them costs no request. Pointers keep "absent" distinct from 0.

Current (`price.go`, `yahooChartResp.Meta`):

```go
LongName           string   `json:"longName"`
```

* [ ] Replace with:

```go
LongName           string   `json:"longName"`
RegularMarketDayHigh *float64 `json:"regularMarketDayHigh"`
RegularMarketDayLow  *float64 `json:"regularMarketDayLow"`
FiftyTwoWeekHigh     *float64 `json:"fiftyTwoWeekHigh"`
FiftyTwoWeekLow      *float64 `json:"fiftyTwoWeekLow"`
```

* [ ] Add `DayHigh, DayLow, FiftyTwoWeekHigh, FiftyTwoWeekLow *float64` to `Quote` and `cachedPrice`; set them in `fetch` (`quote := Quote{… DayHigh: meta.RegularMarketDayHigh …}`) and in the cache read/write so a cached quote returns them. Also add `longName string` to `cachedPrice`, set it in `cacheSet`, and return `LongName: c.longName` in the cache-hit `Quote{…}` of `GetQuote` (it is dropped today; the Test button warms the cache before Add, so Add would otherwise store an empty name). Run `gofmt`.
* [ ] Test (fails before): serve the TCS.NS meta from DD-021 §1 through the existing `httptest` seam in `price_test.go`; assert `DayLow == 2468.3`, `FiftyTwoWeekHigh == 3350`, and that a second `GetQuote` (cache hit) returns the same values; a meta without the fields yields `nil`; and the cache-hit quote keeps `LongName == "Tata Consultancy Services Limited"`.
* [ ] Add to Task 5's service tests the Test → Add path: `GetQuote` once (as the Test button does), then `Add` served from the cache → the stored `Name` is the long name, not empty; with no `LongName` the name is the symbol.
* [ ] Verify: `cd backend && go test ./internal/services -run Price` — Expected: PASS.
* [ ] Commit: `git add backend/internal/services/price.go backend/internal/services/price_test.go` · `✨ Carry day and 52-week range on quotes`.

## Task 5 — Service, held join, handlers (PR 2)

**Files:** `backend/internal/services/watchlist_held.go`, `watchlist.go`, `watchlist_held_test.go`, `watchlist_test.go`, `backend/internal/controllers/watchlist.go`, `controllers.go` (wire `watchlist` service)

WHY: `heldPosition` is pure so the weighted-average rule is tested without a database; the service composes it with the cached quotes.

* [ ] `watchlist_held.go`:

```go
package services

import "portfolio-dashboard/internal/domain"

// HeldPosition is a user's open position in one symbol.
type HeldPosition struct {
 Quantity float64
 AvgCost  float64
 Currency string
}

// heldPosition sums every holding of symbol with stocks_owned > 0 into one
// quantity-weighted average cost. The first matching holding's currency wins;
// holdings in another currency are skipped rather than mixed. ok is false when
// the user holds nothing of the symbol (a fully sold holding is not held).
func heldPosition(holdings []domain.Holding, symbol string) (position HeldPosition, ok bool) {
 want := domain.NormalizeSymbol(symbol)
 var cost float64
 for _, holding := range holdings {
  if domain.NormalizeSymbol(holding.Symbol) != want || holding.StocksOwned <= 0 {
   continue
  }
  if position.Currency == "" {
   position.Currency = holding.Currency
  }
  if holding.Currency != position.Currency {
   continue
  }
  position.Quantity += holding.StocksOwned
  cost += holding.StocksOwned * holding.AvgCostPrice
 }
 if position.Quantity <= 0 {
  return HeldPosition{}, false
 }
 position.AvgCost = cost / position.Quantity
 return position, true
}
```

(field names `StocksOwned` / `AvgCostPrice` follow `domain.Holding`; confirm against the struct when implementing and adjust the two identifiers only.)

* [ ] `watchlist_held_test.go`: table test — two lots 10@100 and 30@200 → qty 40, avg 175; a sold-out holding → `ok == false`; `tcs.ns` matches `TCS.NS`; a EUR lot beside an INR first lot is skipped.
* [ ] `watchlist.go`: `WatchlistService{store, holdings, prices PriceFetcher, logger}` with `List`/`Add`/`Remove` per DD-021 §4.1. `Add` order: `NormalizeProfileSymbol` → `Exists` (→ 409, before the cap and before Yahoo) → `GetQuote` → `Insert` with `AddedPrice`/`AddedCurrency` from the raw quote; map `ErrInvalidSymbol`, `ErrWatchlistFull`, unpriceable → 400, `persistence.ErrDuplicate` (including a concurrent duplicate caught by the index) → 409. `List` fans quotes out with a 5-worker `errgroup`-style pool (stdlib `sync.WaitGroup` + semaphore channel; no new dependency); a failed quote sets `PriceError`. Market fields (price, day and 52-week ranges, P/E) come from the raw `GetQuote` in the listing currency and are **never** taken from `holdingQuote`, whose fresh `Quote` drops the range fields and converts to the holding currency. Held rows call `holdingQuote` with a synthetic `domain.Holding{Symbol, Currency: position.Currency}` only for the P&L price, so conversion matches the dashboard: `pnlPct(price, avg)` is `(price-avg)/avg*100`, **nil when `avg <= 0`** (zero-amount buys are valid; `Inf`/`NaN` would fail JSON encoding of the whole list). `changeSinceAdded(price, addedPrice, currency, addedCurrency)` compares the raw listing price to `AddedPrice`, nil for a legacy entry or a currency mismatch, and never uses `holdingQuote`.
* [ ] Service tests (stub `PriceFetcher`, mtest store): duplicate → 409 sentinel, **also at 50 entries and while the price fetcher fails**; 51st add refused, and **two concurrent adds of different symbols at 49 entries → exactly one succeeds**; a zero-cost held position lists with a nil P&L and the other rows still list; **a USD listing held in EUR keeps its USD day/52-week ranges, shows a EUR avg cost and a converted P&L %**; `pnlPct` and `changeSinceAdded` table tests (zero avg, legacy entry, currency mismatch); change since added is 0% when neither price nor rate moved, and buying or selling the holding after the entry was created does not change it; unpriceable symbol refused and not stored; list returns only the caller's rows; one failing quote → that row `PriceError`, others intact; remove absent → `ErrNotFound`.
* [ ] `controllers/watchlist.go`: strict-server methods `ListWatchlist`, `AddWatchlistSymbol`, `RemoveWatchlistSymbol`, calling `currentUserID(ctx)` first like `market.go`, mapping service errors to the generated 400/409/404 responses. Wire `watchlist` in `controllers.New`/`newWithDeps`.
* [ ] Verify: `cd backend && go build ./... && go test ./...` — Expected: PASS.
* [ ] Commit: `git add backend/api backend/internal` (exact new/modified files above) · `✨ Add watchlist API with live market data`.

## Task 6 — P/E (PR 3)

**Files:** `backend/internal/services/company_profile.go`, `company_profile_test.go`, `testdata/quotesummary_summarydetail.json`, `watchlist.go`

WHY: the quoteSummary shape was not verified in the design (Yahoo 429). Capture first, code second.

* [ ] Wait out the rate limit, then fetch once with a crumb session for `TCS.NS`, `AAPL`, and `GOLDBEES.NS` (fund, expected no `trailingPE`); redact nothing sensitive (market data only); save as fixtures. Record the real `trailingPE` shape in DD-021 §1 and replace "unverified".
* [ ] Add `Valuation{TrailingPE *float64}` and `LookupValuation` reusing `currentSession`/`get`, `modules=summaryDetail`, 6 h cache including negative results. Rejection handling is `fetchOnce`'s: **401/403 → `dropSession` and one retry with a fresh session**; a 429 → blank valuation, session kept, not cached.
* [ ] Tests: fixture with `trailingPE.raw` → value; `{}` → nil; second call served from cache; 429 → nil without error and the session is kept; **401 with an expired session → session dropped, retry with a fresh one returns the P/E; a 401 that persists after the retry → blank**.
* [ ] Set `pe` on list rows (same bounded pool). Verify `go test ./internal/services -run Valuation` — Expected: PASS. Commit `✨ Show P/E on watchlist rows`.

## Task 7 — Logos New includes watched symbols (PR 4)

**Files:** `backend/internal/services/logos.go`, `logos_test.go`, `persistence/watchlist.go` (`WatchedSymbols` already added in Task 3)

WHY: the New tab is derived (`HeldSymbols`), so adding the watched union satisfies "added automatically to admin" with no new state and drops rows when the last watcher leaves.

* [ ] In `LogoService.List`, after `HeldSymbols`, call `WatchedSymbols` and merge by symbol (holders added, held name preferred, else watchlist name) before `newSymbols`. In `newCompanyName`, fall back to the watchlist name when `SymbolName` returns empty.
* [ ] Tests: a symbol only in `watchlist` is in `NewSymbols`; a symbol with a decided company is excluded; a symbol both held and watched appears once with summed holders; name falls back to the watchlist name.
* [ ] Verify `go test ./internal/services -run Logo` — Expected: PASS. Commit `✨ List watched symbols in Logos New tab`.

## Task 8 — Shared symbol history store and capture (PR 5)

**Files:** `backend/internal/domain/symbol_price.go`, `backend/internal/persistence/symbol_prices.go`, `backend/internal/db/mongo.go`, `backend/internal/services/symbol_history.go`, `backend/internal/services/watchlist.go` (call `EnsureBackfill` after insert), `backend/cmd/snapshot.go`, tests beside each

WHY: a close is the same for every user, so it is stored once per (symbol, trading day) in its own collection. The existing snapshot code is not edited; the job only gains a final step, so user snapshots cannot regress.

* [ ] `domain/symbol_price.go` and the unique `{symbol, date}` index (no TTL: kept forever).
* [ ] `SymbolPriceStore`: `Upsert` (bulk, keyed on `symbol+date`), `Range`, `CountSince`, `Window`, `CompleteThrough`, `SetCompleteThrough`, `UnsetCompleteThrough`, `AdvanceComplete` per DD-021 §3.1, with a `symbol_history` collection (unique `symbol`, `complete_through`). Pure helpers, table-tested: `nextComplete(current, fetchedDates)` (current unset → unchanged; earliest fetched date after `current` → unchanged; otherwise the newest fetched date — no calendar-day tolerance), `needsRepair(completeThrough, today)` (unset or > 5 days stale) and `isCovered(completeThrough, count, today)` (no repair needed and ≥ 200 rows).
* [ ] `parseChartHistory(resp yahooChartResp) []SymbolPrice` — pure: pairs `timestamp[i]` with `close/high/low[i]`, converts the timestamp to the exchange-local date with `meta.gmtoffset`, skips null closes, falls back to close for a null high/low. Table test with a nulls-and-weekend fixture. Reuses `fetchChart`; only the endpoint URL (`range=1y`) differs.
* [ ] `SymbolHistoryService.EnsureBackfill(ctx, symbol)`: `needsRepair` → fetch 1y → `Upsert` with `source: "backfill"` → `SetCompleteThrough` with the newest loaded date (only on success; a failure leaves `complete_through` unchanged, which is the persisted repair-needed state); any error is logged (`logger := s.log(ctx)`, `zap.Error(err)`) and swallowed. `WatchlistService.Add` calls it after `Insert`.
* [ ] `SymbolHistoryService.AppendToday(ctx)`: distinct `WatchedSymbols` → through a 5-worker pool, one `range=1mo&interval=1d` chart fetch per symbol (`parseChartHistory`, shared with the backfill) → split check on the overlap → `Upsert` **every** fetched candle with `source: "job"` (so a missed session is filled by the next run) → `AdvanceComplete(fetchedDates)` (a no-op when the window does not overlap `complete_through`). Also runs `EnsureBackfill` for every watched symbol, so a failed backfill or repair is retried even when today's row was written (`complete_through`, not row existence, decides). One symbol failing is logged and skipped.
* [ ] `cmd/snapshot.go`: after the user-snapshot loop succeeds, call `AppendToday` **unless `--dry-run` is set** (the flag promises no MongoDB writes, so no row, no backfill, no `complete_through` write; the step may only log what it would do); its errors never change the job's user-snapshot outcome. Do not edit `SnapshotService`.
* [ ] Splits: `AppendToday` compares the fetched adjusted closes with the stored closes for the same dates and, when any pair differs by more than 1%, calls `UnsetCompleteThrough` so the next `EnsureBackfill` overwrites the stored rows with the adjusted series (pure `splitSuspected(stored, fetched map[date]close)` table-tested: equal, 0.3% apart, exactly 2×, 0.5×, no overlapping dates → false).
* [ ] Tests (fail before): two users watch one symbol → one row/day; second watcher triggers no fetch; re-running `AppendToday` the same day → unchanged row count; run on a Saturday rewrites Friday's row; backfill failure → `Add` still succeeds; a held-only symbol gets no row; a failing symbol does not stop the rest; **backfill fails, then the daily append succeeds → the next run still backfills** (`complete_through` unset, today's row did not hide the gap); **a previously complete symbol (≥ 200 trailing rows) goes unwatched for several weeks, the re-add repair fails, the daily append succeeds → `complete_through` is unchanged, the next run retries the repair, and the 52-week range stays on Yahoo rather than the partial local one (PRD §4.12)**; `nextComplete` table test (unset; window overlapping `current`; window starting right after `current` → unchanged; window starting before `current`); **failed-weekday-capture regression: Monday captured, Tuesday's fetch fails, Wednesday's fetch succeeds → Tuesday's candle is stored by Wednesday's window and `complete_through` advances to Wednesday; and the variant where Wednesday's window cannot reach back to Monday leaves `complete_through` at Monday so the repair runs**; **split: stored pre-split closes at 200, the fetched adjusted close for the same date is 100 → `complete_through` is unset, the repair overwrites the rows, and the stored 52-week high is about half the old one**; **command-level `snapshot --dry-run` test: no `symbol_prices` or `symbol_history` write and no backfill fetch**; **last watcher removes the symbol, a long gap passes, a user re-adds it → one fetch repairs the gap and the 52-week range stays on Yahoo until coverage holds**.
* [ ] Verify: `cd backend && go test ./internal/services ./internal/persistence ./cmd -run 'SymbolHistory|SymbolPrice|Snapshot'` — Expected: PASS, and the pre-existing snapshot tests still pass unchanged.
* [ ] Commit `✨ Store shared watchlist symbol history`.

## Task 9 — History endpoint, 52-week from stored data, change since added (PR 5)

**Files:** `backend/api/specs/watchlist/watchlist.yaml`, `portfolio-api.yaml`, `backend/internal/controllers/watchlist.go`, `backend/internal/services/watchlist.go`, tests

WHY: once a year of rows exists the 52-week range is a local query, and history needs an endpoint scoped to symbols the caller watches so the store cannot be browsed.

* [ ] Spec `GET /watchlist/{symbol}/history?from&to` and `WatchlistItem.added_price` / `change_since_added_pct`; regenerate.
* [ ] `Add` already stores `AddedPrice`/`AddedCurrency` from the raw quote (Task 5); `List` sets `change_since_added_pct` through `changeSinceAdded` (raw listing price vs raw `AddedPrice`, nil when absent or the currency differs).
* [ ] Tests (fail without the change): `Add` persists the add-time raw price and currency; a later price change yields the expected percentage; a legacy entry without `AddedPrice` yields nil; a USD listing held in EUR shows 0% when neither price nor rate moved; buying the symbol after adding it leaves the figure unchanged.
* [ ] `List` takes the 52-week range from `SymbolPriceStore.Window` merged with the live day range only when `isCovered` (reading `CompleteThrough` and `CountSince`), else from `Quote`.
* [ ] Handler: `404` when the symbol is not on the caller's list.
* [ ] Tests: stored 52-week equals the TCS.NS fixture (2540 / 3350 / 1976.8 path); incomplete coverage falls back to Yahoo; history of an unwatched symbol → 404; another user's symbol → 404.
* [ ] Verify: `cd backend && go test ./...` — Expected: PASS. Commit `✨ Add watchlist history endpoint and local 52-week range`.

## Task 10 — Frontend page (PR 6)

**Files:** `frontend/src/lib/api/schema.gen.ts` (via `npm run gen:api`), `frontend/src/ui2/watchlist/{WatchlistPage,WatchlistTable,AddSymbolForm,useWatchlist,watchlistTabs}.ts(x)` and tests, ui2 router + nav

WHY: `filterByTab` is pure and carries the Holdings/Nil rule, so it is unit tested; everything else is thin rendering over generated types.

* [ ] `watchlistTabs.ts`:

```ts
import type { WatchlistItem } from '../../types'

export type WatchlistTab = 'all' | 'holdings' | 'nil'

export function filterByTab(items: WatchlistItem[], tab: WatchlistTab): WatchlistItem[] {
  if (tab === 'holdings') return items.filter(item => item.held)
  if (tab === 'nil') return items.filter(item => !item.held)
  return items
}

export function tabCounts(items: WatchlistItem[]): Record<WatchlistTab, number> {
  const held = items.filter(item => item.held).length
  return { all: items.length, holdings: held, nil: items.length - held }
}

export function parseTab(value: string | null): WatchlistTab {
  return value === 'holdings' || value === 'nil' ? value : 'all'
}
```

* [ ] `useSymbolHistory.ts`: `useSymbolHistory(symbol)` fetches `GET /api/watchlist/{symbol}/history` lazily (when the row is expanded or scrolls into view) and returns `{points, loading, failed}`; `Sparkline.tsx` renders `close` as a small SVG line (reuse the app's existing sparkline/chart helper if one exists in `components/Charts.tsx`; otherwise a minimal inline SVG, no new dependency). An empty or failed history renders `—`.
* [ ] Page: tabs with counts, `?tab=` via `useSearchParams`; table columns per DD-021 §6 with `StockIcon`, including **quantity**, avg cost, P&L %, **change since added %** (signed, `—` when null) and the **sparkline**; price/range cells in the listing currency and avg/P&L in the holding currency, each labelled; `—` for null; blank avg / P&L for Nil rows and zero-cost positions; add form reuses the holding form's Test call and shows 400/409 text inline; remove button calls DELETE then refetches. Route `/watchlist` and a nav item beside Transactions.
* [ ] Tests (vitest): `filterByTab`/`tabCounts`/`parseTab`; render with a mixed list → counts `All 3 · Holdings 1 · Nil 2`, Nil row shows `—` avg; adding a duplicate shows the 409 message; remove issues DELETE; **with 50 items the counter reads `50 / 50`, Add is disabled with the full-list hint, and removing one re-enables it; a `400` full-list response from a stale page shows the same message**; **a held row shows quantity and avg cost, and a USD-listing/EUR-holding row labels both currencies; change since added renders `+4.0%`/`−2.5%` and `—` when null; the sparkline renders from history points and an empty or failing history shows `—` while the row still renders (fails without the history and change-since-added columns, covering PRD stories 3 and 7)**.
* [ ] Verify: `cd frontend && npx vitest run src/ui2/watchlist && npm run lint:changed -- origin/main && npm run build` — Expected: all PASS.
* [ ] Commit `✨ Add watchlist page with holdings tabs`.

## Task 11 — End-to-end verification

Run the stack (`run-app` skill) with PRs 2–6 merged:

1. Add `TCS.NS`, `AAPL`, a symbol you hold → rows show price, day and 52-week ranges; held row shows avg and P&L matching the dashboard.
2. Tabs: counts add up; `?tab=nil` survives a refresh.
3. Add a duplicate → 409 message; add 51 symbols → refused.
4. Log in as another user → their list is independent; `GET /api/watchlist` shows no foreign rows.
5. As super admin, Logos → New lists the watched symbol; remove it from every list → it disappears.
6. `/api/summary` and `/api/prices` are byte-identical before and after adding watchlist entries.
7. A fund (`GOLDBEES.NS`) shows `—` for P/E.
8. Two users watch the same new symbol → `symbol_prices` holds about 250 rows for it, not 500; run `snapshot` twice → no new rows; `portfolio_snapshots` is byte-identical before and after the run's watchlist step.
9. `GET /api/watchlist/<symbol>/history` for a symbol you do not watch → 404.

## PR bodies and curl

Backend PR bodies include a login with a cookie jar and `X-Requested-With: portfolio-dashboard` (password `<dev password>`), then:

```bash
curl -b jar -c jar -H 'X-Requested-With: portfolio-dashboard' -H 'Content-Type: application/json' -d '{"symbol":"TCS.NS"}' localhost:8080/api/watchlist      # 201, price + 52w fields
curl -b jar localhost:8080/api/watchlist                                                                                                   # 200, items[], limit 50
curl -b jar -c jar -H 'X-Requested-With: portfolio-dashboard' -H 'Content-Type: application/json' -d '{"symbol":"tcs.ns"}' localhost:8080/api/watchlist   # 409
curl -b jar -X DELETE -H 'X-Requested-With: portfolio-dashboard' localhost:8080/api/watchlist/TCS.NS                                        # 204 (second time 404)
```

## Done

* [ ] PRD-021, DD-021, PD-065 merged (PR 1)
* [ ] Watchlist API with market data and held figures (PR 2)
* [ ] P/E with cached valuation (PR 3)
* [ ] Watched symbols in Logos New (PR 4)
* [ ] Shared symbol history, 1-year backfill and local 52-week range (PR 5)
* [ ] Watchlist page with All / Holdings / Nil tabs and history sparkline (PR 6)

Next: PR 2 (`feat/PD-065-watchlist-api`) after the docs PR is merged.
