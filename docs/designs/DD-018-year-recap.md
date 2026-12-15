# DD-018: Year in Review — Design Document

* **Status**: Draft v1
* **PRD**: [PRD-018](../prds/PRD-018-year-recap.md)

## 1. Data model

No new collections. All data is derived on request from existing stores:

| Stat | Source |
|---|---|
| Portfolio value start / end | `portfolio_snapshots` — first and last snapshot of the year for the user |
| Capital deployed | `transactions` — sum of `amount` where `type=buy` and `date` in `[Jan 1, Dec 31]` |
| Sell proceeds / realized P&L | `transactions` — sum of `amount` where `type=sell`, same window; realized P&L from `holdings.realized_pnl` delta (snapshot diff) |
| Trade count / new holdings | `transactions` — count buy+sell; holdings created in the year |
| Dividends | `transactions` — sum of `amount` where `type=dividend`, grouped by `currency` |
| Best / worst performer | `portfolio_snapshots` (last snapshot of year) — `close` vs `avg_cost_price` per holding line; highest / lowest `(close - avg_cost) / avg_cost` |
| XIRR | Existing `services/xirr.go` — cash flows: buy = negative, sell+dividend = positive, terminal value at year-end |

## 2. Backend

### 2.1 Endpoint

```
GET /api/recap/:year          → RecapResponse (own portfolio)
GET /api/recap/:year?userId=  → RecapResponse (super admin only)
```

Auth gate: `RequireAuth`; `userId` query param gated to `RoleSuperAdmin`.  
Year must be a 4-digit integer; reject others with 400.

### 2.2 New service: `RecapService`

```go
// internal/services/recap.go
type RecapService struct { store *persistence.Store; logger *zap.Logger }

type RecapStats struct {
    Year             int
    StartValue       map[string]float64  // currency → value
    EndValue         map[string]float64
    CapitalDeployed  map[string]float64
    TradeCount       int
    NewHoldings      int
    DividendIncome   map[string]float64
    RealizedPnL      map[string]float64
    BestPerformer    *HoldingPerf
    WorstPerformer   *HoldingPerf
    XIRR             *float64            // nil if < 2 data points
}

type HoldingPerf struct {
    Script    string
    Symbol    string
    PctChange float64
}
```

`RecapService.Build(ctx, userId, year)` runs five targeted queries in parallel (using `errgroup`) then assembles `RecapStats`. No live price calls — uses stored snapshot closes only.

### 2.3 New controller: `controllers/recap.go`

Thin wrapper. Maps `RecapStats` → `api.RecapResponse`. Wired into `httpserver` under `/api/recap/:year`.

### 2.4 OpenAPI

New path file `api/specs/recap/recap.yaml`. Single `GET /recap/{year}` operation returning `RecapResponse`. Schema added to `portfolio-api.yaml`.

### 2.5 Performance

Five parallel Mongo queries. Largest is the transactions scan for the year (bounded by date index on `transactions.date`). Expected < 200 ms for a 5-year portfolio. No caching needed in v1.

## 3. Frontend

### 3.1 Route

`/recap/:year` — added to `App.tsx` behind `RequireAuth`. Both `AppShell` (glass) and `Ui2Shell` render the same `RecapPage` component (no dispatcher needed — the page has its own full-screen layout that overrides the shell).

### 3.2 `RecapPage` component

```
features/recap/
  RecapPage.tsx          — route entry; fetches /api/recap/:year
  RecapCard.tsx          — single animated card (title + stat + sub-stat)
  RecapCarousel.tsx      — card sequencer: arrow keys, swipe, progress dots
  useRecapData.ts        — data hook
  recapCards.ts          — pure: RecapStats → CardProps[] (8 cards, skips empties)
```

### 3.3 Animation

CSS `@keyframes` only — no animation library. Cards fade+slide in. Progress dots at bottom. Left/right arrow keys and swipe advance/retreat. No autoplay.

### 3.4 Entry point

**Investment Delta panel** (`InvestmentDeltaPanel.tsx`): a "Year recap →" link beside the year stepper (‹ 2025 ›). The panel already holds the active `year` value, so the link is a `<Link to={`/recap/${year}`}>` — no extra state. Shown only when at least one snapshot exists for the year (`fromHistory` is true or `months` is non-empty).

The Dashboard summary area is a secondary entry point (future); v1 surfaces the button where the year context already lives.

### 3.5 Empty states

* No snapshots for the year → "No history found for 2025. Run the snapshot job to build your recap."
* Partial year (e.g. current year) → shows available stats, greys out future cards.

## 4. Auth / scoping

* Own portfolio: any authenticated user at `/recap/:year`
* Admin act-as: not in v1 (super admin `?userId=` only)
* Investment Delta entry point only shown for the caller's own portfolio (Delta panel already scopes to the caller)

## 5. No new dependencies

Both sides use existing libraries. Animation via plain CSS.

## 6. PR sequence

| PR | Scope | Gates |
|---|---|---|
| PR1 (BE) | `RecapService` + `RecapStats` pure logic + tests | adds value: tested aggregation; no regression: no routes yet |
| PR2 (BE) | OpenAPI spec + codegen + `RecapController` + route | adds value: endpoint live; no regression: new route only; curl test |
| PR3 (FE) | `RecapPage` + carousel + cards + History entry point | adds value: full feature visible; no regression: existing History unchanged |
