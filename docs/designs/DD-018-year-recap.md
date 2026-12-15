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

// RecapStats is the top-level result. ByCurrency holds one CurrencyRecap per
// currency that has data (e.g. "INR", "EUR") plus a "combined" key that
// converts all amounts to INR using the last stored forex rate of the year.
// Currencies lists the keys present (excludes "combined") so the frontend
// can render tabs only for currencies the user actually holds.
type RecapStats struct {
    Year       int
    Currencies []string                  // e.g. ["INR", "EUR"] — in display order
    ByCurrency map[string]*CurrencyRecap // key: "INR" | "EUR" | "USD" | "combined"
}

// CurrencyRecap holds all stats for one currency (or the combined view).
type CurrencyRecap struct {
    Currency        string   // "INR" | "EUR" | "USD" | "combined"
    StartValue      float64
    EndValue        float64
    CapitalDeployed float64
    TradeCount      int      // buy + sell; shown on combined only (not double-counted)
    NewHoldings     int      // shown on combined only
    DividendIncome  float64
    RealizedPnL     float64
    BestPerformer   *HoldingPerf
    WorstPerformer  *HoldingPerf
    XIRR            *float64 // nil if < 2 data points
}

type HoldingPerf struct {
    Script    string
    Symbol    string
    Currency  string
    PctChange float64
}
```

`RecapService.Build(ctx, userId, year)` runs five targeted queries in parallel (`errgroup`), builds per-currency `CurrencyRecap` maps, then assembles the `combined` bucket by converting EUR/USD amounts to INR at the last stored forex rate of the year (from `portfolio_snapshots`). No live price calls — uses stored snapshot closes only.

Best/worst performer is derived from the last snapshot's holding lines, filtered by currency per tab; the `combined` tab picks the best/worst across all currencies and tags each with its currency.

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
  RecapPage.tsx          — route entry; fetches /api/recap/:year; owns activeCurrency state
  RecapCurrencyTabs.tsx  — tab bar: "Combined | INR | EUR | …"; hides tabs with no data
  RecapCarousel.tsx      — card sequencer: arrow keys, swipe, progress dots; resets on tab change
  RecapCard.tsx          — single animated card (label / big-number / sub-stat / color)
  useRecapData.ts        — data hook
  recapCards.ts          — pure: CurrencyRecap → CardProps[] (skips cards with no data)
```

`RecapPage` owns `activeCurrency` (default: `"combined"`). Switching tabs resets the carousel to card 0. `recapCards` takes a single `CurrencyRecap` — the caller passes `stats.ByCurrency[activeCurrency]`. Tabs only render for currencies present in `stats.Currencies`; the combined tab is always first.

**Cards 8–9** (XIRR and compounding) only appear when `recap.xirr != null && recap.xirr > 0`:

* **Card 8 — XIRR**: value = `24.6%`; sub-label appends `· doubles in ~3 yrs` (Rule of 72: `round(72 / xirr)`).
* **Card 9 — Compounding**: label = "If this continues · 20 years"; value = projected end value at year 20; sub-label = "illustrative · assumes rate holds". `CardProps.chartData` carries 20 `{year, value}` points; `RecapCard` renders them as an inline CSS bar chart (no library) when `chartData` is present, replacing the big-number display.

### 3.3 Animation

CSS `@keyframes` only — no animation library. Tab switch remounts the carousel, resetting it to card 1.

**Story-style playback (owner decision, 2026-12-15 — supersedes the original "no autoplay"):**

* A segmented progress bar sits at the top of the card, one segment per card. The active segment fills over 5 s; its `animationend` advances to the next card. Playback stops on the last card.
* Hover over the card or press Space to pause (the fill freezes in place); leaving or pressing Space again resumes. This is the WCAG 2.2.2 pause control.
* Left/right arrow keys, the ‹ › buttons, the dots, and tapping the card (left third = back, elsewhere = forward) navigate manually.
* The incoming card opens with a circular reveal from the tap point (or from the side it comes from), and each card has its own animated graphic and count-up value.
* With `prefers-reduced-motion`, the reveal, tilt, graphics and count-up are off. The progress bar (a linear fill, not motion) and autoplay remain, so hover/Space still pause.
* When the final card is the SIP projection (INR/EUR tabs), a synthesised champagne-pop sound plays and money bags burst once from the bottom-left. The Combined tab's final card has no sound or burst.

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

## 5. Dependencies

Backend: no new Go modules. Frontend: Recharts upgraded from `^2.10.3`
to `^3.11.3` as part of the docs PR — `TooltipProps` renamed to
`TooltipContentProps`, component-reference tooltip API adopted. See
[dependency manifest](../feature-deps/PD-062-year-recap.md) for the
full audit. Animation via plain CSS; no animation library added.

## 6. PR sequence

| PR | Scope | Gates |
|---|---|---|
| PR1 (BE) | `RecapService` + `RecapStats` pure logic + tests | adds value: tested aggregation; no regression: no routes yet |
| PR2 (BE) | OpenAPI spec + codegen + `RecapController` + route | adds value: endpoint live; no regression: new route only; curl test |
| PR3 (FE) | `RecapPage` + currency tabs + carousel + cards + Delta entry point | adds value: full feature visible; no regression: existing Transactions page unchanged |
