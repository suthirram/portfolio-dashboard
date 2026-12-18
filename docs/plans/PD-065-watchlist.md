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
| Frontend and backend never in one PR | PR2–PR4 backend, PR5 frontend |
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
| Create | `frontend/src/ui2/watchlist/*` | page, table, add form, hook, `filterByTab` |
| Modify | `frontend/src/lib/api/schema.gen.ts`, ui2 router + nav | generated types; route `/watchlist` |

## PR sequence

| PR | Branch | Slice | No regression | Adds value | Test that fails without it |
|---|---|---|---|---|---|
| 1 | `docs/PD-065-watchlist` | PRD + DD + plan | docs only | owner-reviewed design | n/a (docs) |
| 2 | `feat/PD-065-watchlist-api` | spec, store, `Quote` fields, service, handlers: add / list / remove with price, day and 52-week ranges, held figures | `Quote` fields are additive; `/prices` `/summary` untouched | working watchlist API | cap, duplicate, privacy, held join |
| 3 | `feat/PD-065-watchlist-pe` | `LookupValuation` + `pe` on items | field is nullable; profile lookups untouched | P/E in the API | fixture parse; 429 → blank |
| 4 | `feat/PD-065-watchlist-logos` | Logos New tab includes watched symbols | only the super admin's New listing changes, and only by adding rows | admin sees watched symbols for logo curation | watched-only symbol listed; decided excluded |
| 5 | `feat/PD-065-watchlist-ui` | page, tabs, add/remove, nav | new route and nav entry only | the feature | tabs/count/blank-Nil/error messages |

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
* [ ] `persistence/watchlist.go` mirrors `sessions.go`/`holdings.go` (`writeTimeout`/`readTimeout`, `translateFindErr`, `ErrDuplicate` mapping from the driver's duplicate-key error exactly as `HoldingStore`/`CompanyStore` do). Methods: `ListByUser`, `Count`, `Insert`, `Delete` (`DeletedCount == 0` → `ErrNotFound`), `WatchedSymbols` (aggregate `$group` on `symbol`, `$addToSet user_id`, `$first name`; unscoped, doc comment states the super-admin-only exception like `HeldSymbols`).
* [ ] `db/mongo.go`: add `"watchlist"` indexes `{user_id:1, symbol:1}` unique and `{symbol:1}`.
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

* [ ] Add `DayHigh, DayLow, FiftyTwoWeekHigh, FiftyTwoWeekLow *float64` to `Quote` and `cachedPrice`; set them in `fetch` (`quote := Quote{… DayHigh: meta.RegularMarketDayHigh …}`) and in the cache read/write so a cached quote returns them. Run `gofmt`.
* [ ] Test (fails before): serve the TCS.NS meta from DD-021 §1 through the existing `httptest` seam in `price_test.go`; assert `DayLow == 2468.3`, `FiftyTwoWeekHigh == 3350`, and that a second `GetQuote` (cache hit) returns the same values; a meta without the fields yields `nil`.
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
* [ ] `watchlist.go`: `WatchlistService{store, holdings, prices PriceFetcher, logger}` with `List`/`Add`/`Remove` per DD-021 §4.1. `Add` order: `NormalizeProfileSymbol` → `Count >= WatchlistLimit` → `GetQuote` → `Insert`; map `ErrInvalidSymbol`, `ErrWatchlistFull`, unpriceable → 400, `persistence.ErrDuplicate` → 409. `List` fans quotes out with a 5-worker `errgroup`-style pool (stdlib `sync.WaitGroup` + semaphore channel; no new dependency); a failed quote sets `PriceError`. Held rows use `holdingQuote` with a synthetic `domain.Holding{Symbol, Currency: position.Currency}` so conversion matches the dashboard, and `UnrealisedPnlPct = (price-avg)/avg*100`.
* [ ] Service tests (stub `PriceFetcher`, mtest store): duplicate → 409 sentinel; 51st add refused; unpriceable symbol refused and not stored; list returns only the caller's rows; one failing quote → that row `PriceError`, others intact; remove absent → `ErrNotFound`.
* [ ] `controllers/watchlist.go`: strict-server methods `ListWatchlist`, `AddWatchlistSymbol`, `RemoveWatchlistSymbol`, calling `currentUserID(ctx)` first like `market.go`, mapping service errors to the generated 400/409/404 responses. Wire `watchlist` in `controllers.New`/`newWithDeps`.
* [ ] Verify: `cd backend && go build ./... && go test ./...` — Expected: PASS.
* [ ] Commit: `git add backend/api backend/internal` (exact new/modified files above) · `✨ Add watchlist API with live market data`.

## Task 6 — P/E (PR 3)

**Files:** `backend/internal/services/company_profile.go`, `company_profile_test.go`, `testdata/quotesummary_summarydetail.json`, `watchlist.go`

WHY: the quoteSummary shape was not verified in the design (Yahoo 429). Capture first, code second.

* [ ] Wait out the rate limit, then fetch once with a crumb session for `TCS.NS`, `AAPL`, and `GOLDBEES.NS` (fund, expected no `trailingPE`); redact nothing sensitive (market data only); save as fixtures. Record the real `trailingPE` shape in DD-021 §1 and replace "unverified".
* [ ] Add `Valuation{TrailingPE *float64}` and `LookupValuation` reusing `currentSession`/`get`, `modules=summaryDetail`, 6 h cache including negative results; 429/401 → blank valuation, session kept.
* [ ] Tests: fixture with `trailingPE.raw` → value; `{}` → nil; second call served from cache; 429 → nil without error.
* [ ] Set `pe` on list rows (same bounded pool). Verify `go test ./internal/services -run Valuation` — Expected: PASS. Commit `✨ Show P/E on watchlist rows`.

## Task 7 — Logos New includes watched symbols (PR 4)

**Files:** `backend/internal/services/logos.go`, `logos_test.go`, `persistence/watchlist.go` (`WatchedSymbols` already added in Task 3)

WHY: the New tab is derived (`HeldSymbols`), so adding the watched union satisfies "added automatically to admin" with no new state and drops rows when the last watcher leaves.

* [ ] In `LogoService.List`, after `HeldSymbols`, call `WatchedSymbols` and merge by symbol (holders added, held name preferred, else watchlist name) before `newSymbols`. In `newCompanyName`, fall back to the watchlist name when `SymbolName` returns empty.
* [ ] Tests: a symbol only in `watchlist` is in `NewSymbols`; a symbol with a decided company is excluded; a symbol both held and watched appears once with summed holders; name falls back to the watchlist name.
* [ ] Verify `go test ./internal/services -run Logo` — Expected: PASS. Commit `✨ List watched symbols in Logos New tab`.

## Task 8 — Frontend page (PR 5)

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

* [ ] Page: tabs with counts, `?tab=` via `useSearchParams`; table columns per DD-021 §6 with `StockIcon`; `—` for null; blank avg / P&L for Nil rows; add form reuses the holding form's Test call and shows 400/409 text inline; remove button calls DELETE then refetches. Route `/watchlist` and a nav item beside Transactions.
* [ ] Tests (vitest): `filterByTab`/`tabCounts`/`parseTab`; render with a mixed list → counts `All 3 · Holdings 1 · Nil 2`, Nil row shows `—` avg; adding a duplicate shows the 409 message; remove issues DELETE.
* [ ] Verify: `cd frontend && npx vitest run src/ui2/watchlist && npm run lint:changed -- origin/main && npm run build` — Expected: all PASS.
* [ ] Commit `✨ Add watchlist page with holdings tabs`.

## Task 9 — End-to-end verification

Run the stack (`run-app` skill) with PRs 2–5 merged:

1. Add `TCS.NS`, `AAPL`, a symbol you hold → rows show price, day and 52-week ranges; held row shows avg and P&L matching the dashboard.
2. Tabs: counts add up; `?tab=nil` survives a refresh.
3. Add a duplicate → 409 message; add 51 symbols → refused.
4. Log in as another user → their list is independent; `GET /api/watchlist` shows no foreign rows.
5. As super admin, Logos → New lists the watched symbol; remove it from every list → it disappears.
6. `/api/summary` and `/api/prices` are byte-identical before and after adding watchlist entries.
7. A fund (`GOLDBEES.NS`) shows `—` for P/E.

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
* [ ] Watchlist page with All / Holdings / Nil tabs (PR 5)

Next: PR 2 (`feat/PD-065-watchlist-api`) after the docs PR is merged.
