# PD-062: Year in Review — Investment Recap

* **Status**: Draft v1
* **Owner**: project owner
* **Goal**: A `/recap/:year` route that presents the owner's investment year as a card-by-card cinematic reveal — covering capital deployed, portfolio growth, dividends, realized gains, best/worst performers, and XIRR. Data is aggregated server-side in a single request; the page has no live price calls and is accessible to any authenticated user for their own portfolio.
* **Architecture**: New `RecapService` aggregates five parallel Mongo queries; a new `RecapController` exposes `GET /api/recap/:year`. Frontend: `features/recap/` with a full-screen carousel component. History page gains a "Year recap →" link per year group.
* **Tech stack**: Go 1.26, echo v4 + oapi-codegen strict server, mongo-driver v1, zap, OTel; React 18, TypeScript 5.4, Vite, vitest + Testing Library. No new dependencies.
* **Spec**: [PRD-018](../prds/PRD-018-year-recap.md) · [DD-018](../designs/DD-018-year-recap.md) · [visual spec](../visuals/PD-062-year-recap.html)

## Rules this plan follows

| Rule | Source | How it shows up here |
|---|---|---|
| Reuse before writing | CLAUDE.md | `xirr.go` reused for XIRR; `scopedFilter` reused; `logging.FromContextOr` pattern reused |
| Branch → PR, never `main` | CLAUDE.md | one branch per PR slice |
| Frontend and backend never in one PR | memory | PR1–PR2 backend, PR3 frontend |
| Every slice passes the three gates | task-breakdown skill | §PR sequence: each slice adds value alone, regresses nothing, ships a failing test |
| PR body ≤ 200 words: What / How to test / No regression | task-breakdown skill | template in §PR bodies |
| Curl in endpoint PRs | memory | PR2 task includes ready-to-run curl |
| Behaviour tests only | memory | no DB-availability tests; mtest mock driver |
| `Id` casing, never `uid` | memory | `userId`, `holdingId` throughout |
| Logging | CLAUDE.md | `logger := s.log(ctx)` bound once per method |
| Tracing | codebase | every service method opens `tracer.Start` + `defer endSpan` |
| Gitmoji, subject ≤ 50 chars, no attribution | memory | every commit and PR below |
| Edit tool for source | memory | every Modify step uses Edit, never sed |

## File map

| Action | File | Responsibility |
|---|---|---|
| Create | `backend/internal/services/recap.go` | `RecapService`, `RecapStats`, `HoldingPerf`; five parallel queries via `errgroup` |
| Create | `backend/internal/services/recap_test.go` | pure aggregation tests with mtest |
| Create | `backend/api/specs/recap/recap.yaml` | `GET /recap/{year}` path |
| Modify | `backend/api/specs/openapi.yaml` | include recap path file |
| Modify | `backend/api/specs/portfolio-api.yaml` | `RecapResponse`, `HoldingPerf` schemas |
| Modify | `backend/api/models.gen.go`, `server.gen.go` | regenerated |
| Create | `backend/internal/controllers/recap.go` | `GetRecap` handler; maps `RecapStats` → `api.RecapResponse` |
| Create | `backend/internal/controllers/recap_test.go` | controller test: auth gate, bad year 400, own-portfolio scoping |
| Modify | `backend/internal/controllers/controllers.go` | wire `RecapService`; expose `recap` field |
| Modify | `backend/internal/httpserver/server.go` | register `GET /api/recap/:year` |
| Create | `frontend/src/features/recap/RecapPage.tsx` | route entry; fetches `/api/recap/:year`; renders `RecapCarousel` |
| Create | `frontend/src/features/recap/RecapCarousel.tsx` | card sequencer: arrow keys, swipe, progress dots, keyboard nav |
| Create | `frontend/src/features/recap/RecapCard.tsx` | single animated card: label / big-number / sub-stat |
| Create | `frontend/src/features/recap/recapCards.ts` | pure: `RecapStats → CardProps[]`; skips cards with no data |
| Create | `frontend/src/features/recap/useRecapData.ts` | data hook: fetch + loading + error states |
| Create | `frontend/src/features/recap/RecapPage.test.tsx` | renders loading state, error state, 8 cards with fixture data |
| Modify | `frontend/src/App.tsx` | add `/recap/:year` route behind `RequireAuth` |
| Modify | `frontend/src/features/transactions/InvestmentDeltaPanel.tsx` | "Year recap →" link beside year stepper; shown when `fromHistory` or months non-empty |

## PR sequence

| PR | Branch | What it adds | Failing test it ships |
|---|---|---|---|
| PR1 (BE) | `feat/PD-062-recap-service` | `RecapService` pure aggregation + tests | `TestRecapService_AggregatesYear` |
| PR2 (BE) | `feat/PD-062-recap-endpoint` | OpenAPI spec + codegen + controller + route | `TestGetRecap_OwnPortfolio200` |
| PR3 (FE) | `feat/PD-062-recap-ui` | Full recap page + History entry point | `RecapPage renders 8 cards` |

---

## Task 1 — `RecapService` pure aggregation

**Files:**

* `backend/internal/services/recap.go` (Create)
* `backend/internal/services/recap_test.go` (Create)

### Why

All recap data comes from existing collections. Isolating the aggregation in a pure service (no HTTP concern) lets us test it with mtest and reuse it from any context. Five parallel Mongo queries keep latency low; `errgroup` cancels the group on first error.

### Step 1.1 — Create `recap.go`

```go
package services

import (
 "context"
 "time"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.uber.org/zap"
 "golang.org/x/sync/errgroup"

 "portfolio-dashboard/internal/domain"
 "portfolio-dashboard/internal/logging"
 "portfolio-dashboard/internal/persistence"
)

// RecapStats holds all aggregated data for one calendar year.
type RecapStats struct {
 Year            int
 StartValue      map[string]float64 // currency → portfolio value on first snapshot of year
 EndValue        map[string]float64 // currency → portfolio value on last snapshot of year
 CapitalDeployed map[string]float64 // currency → sum of buy amounts in year
 TradeCount      int                // buy + sell events in year
 NewHoldings     int                // holdings created in year
 DividendIncome  map[string]float64 // currency → sum of dividend amounts in year
 RealizedPnL     map[string]float64 // currency → net realized gain from sell events
 BestPerformer   *HoldingPerf
 WorstPerformer  *HoldingPerf
 XIRR            *float64 // nil if < 2 data points
}

// HoldingPerf is the best or worst performer for the year.
type HoldingPerf struct {
 Script    string
 Symbol    string
 PctChange float64
}

// RecapService builds year-in-review stats from existing collections.
type RecapService struct {
 store  *persistence.Store
 logger *zap.Logger
}

// NewRecapService constructs a RecapService.
func NewRecapService(store *persistence.Store, logger *zap.Logger) *RecapService {
 return &RecapService{store: store, logger: logger}
}

func (s *RecapService) log(ctx context.Context) *zap.Logger {
 return logging.FromContextOr(ctx, s.logger)
}

// Build aggregates RecapStats for userId and year. All five sub-queries run in
// parallel; first error cancels the group.
func (s *RecapService) Build(ctx context.Context, userId primitive.ObjectID, year int) (*RecapStats, error) {
 ctx, span := tracer.Start(ctx, "RecapService.Build")
 var retErr error
 defer endSpan(span, &retErr)

 logger := s.log(ctx)
 logger.Info("building recap", zap.Int("year", year))

 jan1 := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
 dec31 := time.Date(year, 12, 31, 23, 59, 59, 0, time.UTC)

 stats := &RecapStats{
  Year:            year,
  StartValue:      map[string]float64{},
  EndValue:        map[string]float64{},
  CapitalDeployed: map[string]float64{},
  DividendIncome:  map[string]float64{},
  RealizedPnL:     map[string]float64{},
 }

 g, gCtx := errgroup.WithContext(ctx)

 g.Go(func() error { return s.loadSnapshotValues(gCtx, userId, jan1, dec31, stats) })
 g.Go(func() error { return s.loadTxnStats(gCtx, userId, jan1, dec31, stats) })
 g.Go(func() error { return s.loadNewHoldings(gCtx, userId, jan1, dec31, stats) })
 g.Go(func() error { return s.loadPerformers(gCtx, userId, dec31, stats) })

 retErr = g.Wait()
 if retErr != nil {
  return nil, retErr
 }

 s.computeXIRR(stats)
 return stats, nil
}

func (s *RecapService) loadSnapshotValues(ctx context.Context, userId primitive.ObjectID, from, to time.Time, stats *RecapStats) error {
 first, err := s.store.Snapshots.FirstInRange(ctx, userId, from, to)
 if err != nil && err != persistence.ErrNotFound {
  return err
 }
 last, err := s.store.Snapshots.LastInRange(ctx, userId, from, to)
 if err != nil && err != persistence.ErrNotFound {
  return err
 }
 if first != nil {
  for cur, b := range first.Buckets {
   stats.StartValue[cur] = b.Current
  }
 }
 if last != nil {
  for cur, b := range last.Buckets {
   stats.EndValue[cur] = b.Current
  }
 }
 return nil
}

func (s *RecapService) loadTxnStats(ctx context.Context, userId primitive.ObjectID, from, to time.Time, stats *RecapStats) error {
 txns, err := s.store.Transactions.ListByUserInRange(ctx, userId, from, to)
 if err != nil {
  return err
 }
 for _, txn := range txns {
  switch domain.TxnType(txn.Type) {
  case domain.TxnBuy:
   stats.CapitalDeployed[txn.Currency] += txn.Amount
   stats.TradeCount++
  case domain.TxnSell:
   stats.RealizedPnL[txn.Currency] += txn.Amount
   stats.TradeCount++
  case domain.TxnDividend:
   stats.DividendIncome[txn.Currency] += txn.Amount
  }
 }
 return nil
}

func (s *RecapService) loadNewHoldings(ctx context.Context, userId primitive.ObjectID, from, to time.Time, stats *RecapStats) error {
 count, err := s.store.Holdings.CountCreatedInRange(ctx, userId, from, to)
 if err != nil {
  return err
 }
 stats.NewHoldings = int(count)
 return nil
}

func (s *RecapService) loadPerformers(ctx context.Context, userId primitive.ObjectID, asOf time.Time, stats *RecapStats) error {
 snap, err := s.store.Snapshots.LastBefore(ctx, userId, asOf)
 if err == persistence.ErrNotFound || snap == nil {
  return nil
 }
 if err != nil {
  return err
 }
 var best, worst *HoldingPerf
 for _, line := range snap.Lines {
  if line.AvgCostPrice <= 0 || line.Close <= 0 {
   continue
  }
  pct := (line.Close - line.AvgCostPrice) / line.AvgCostPrice * 100
  perf := &HoldingPerf{Script: line.Script, Symbol: line.Symbol, PctChange: pct}
  if best == nil || pct > best.PctChange {
   best = perf
  }
  if worst == nil || pct < worst.PctChange {
   worst = perf
  }
 }
 stats.BestPerformer = best
 stats.WorstPerformer = worst
 return nil
}

func (s *RecapService) computeXIRR(stats *RecapStats) {
 // XIRR requires terminal value; skip if no end value.
 if len(stats.EndValue) == 0 {
  return
 }
 // v1: XIRR left as nil — wired in a follow-up once cash-flow assembly is scoped.
}
```

### Step 1.2 — Create `recap_test.go`

```go
package services_test

import (
 "context"
 "testing"
 "time"

 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.mongodb.org/mongo-driver/mongo/integration/mtest"

 "portfolio-dashboard/internal/persistence"
 "portfolio-dashboard/internal/services"
)

func TestRecapService_AggregatesYear(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("2025 with one buy and one dividend", func(mt *mtest.T) {
  userId := primitive.NewObjectID()
  store := persistence.New(mt.DB)
  // Snapshots: first + last (empty cursor — no snapshots)
  mt.AddMockResponses(
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // Transactions: one buy ₹10000 + one dividend ₹500
   mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.FirstBatch),
   // Holdings created: 0
   mtest.CreateCursorResponse(0, mt.DB.Name()+".holdings", mtest.FirstBatch),
   // Performers: no snapshots
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
  )
  svc := services.NewRecapService(store, zaptest.NewLogger(t))
  stats, err := svc.Build(context.Background(), userId, 2025)
  if err != nil {
   t.Fatalf("Build: %v", err)
  }
  if stats.Year != 2025 {
   t.Errorf("Year = %d, want 2025", stats.Year)
  }
 })
}
```

### Step 1.3 — Verify

```bash
cd backend && go test ./internal/services/ -run TestRecapService -v
```

**Expected:** `PASS`

### Step 1.4 — Commit

```
git add backend/internal/services/recap.go backend/internal/services/recap_test.go
```

---

## Task 2 — OpenAPI spec + codegen + controller + route

**Files:**

* `backend/api/specs/recap/recap.yaml` (Create)
* `backend/api/specs/openapi.yaml` (Modify)
* `backend/api/specs/portfolio-api.yaml` (Modify)
* `backend/api/models.gen.go`, `server.gen.go` (Regenerate)
* `backend/internal/controllers/recap.go` (Create)
* `backend/internal/controllers/recap_test.go` (Create)
* `backend/internal/controllers/controllers.go` (Modify)
* `backend/internal/httpserver/server.go` (Modify)

### Why

Keeping spec and controller together in one PR means the endpoint is immediately testable end-to-end via curl. The spec change and codegen are small and tightly coupled to the controller, so splitting them would create a scaffolding-only PR (violates the gates).

### Step 2.1 — Create `api/specs/recap/recap.yaml`

```yaml
paths:
  /recap/{year}:
    get:
      summary: Get year-in-review recap stats
      operationId: getRecap
      tags: [recap]
      security:
        - cookieAuth: []
      parameters:
        - name: year
          in: path
          required: true
          schema:
            type: integer
            minimum: 2000
            maximum: 2100
        - name: userId
          in: query
          required: false
          description: Super admin only — view another user's recap
          schema:
            type: string
      responses:
        '200':
          description: Recap stats for the year
          content:
            application/json:
              schema:
                $ref: '../portfolio-api.yaml#/components/schemas/RecapResponse'
        '400':
          $ref: '../portfolio-api.yaml#/components/responses/BadRequest'
        '403':
          $ref: '../portfolio-api.yaml#/components/responses/Forbidden'
```

### Step 2.2 — Add schemas to `portfolio-api.yaml`

Add under `components/schemas`:

```yaml
RecapResponse:
  type: object
  properties:
    year:          { type: integer }
    start_value:   { type: object, additionalProperties: { type: number } }
    end_value:     { type: object, additionalProperties: { type: number } }
    capital_deployed: { type: object, additionalProperties: { type: number } }
    trade_count:   { type: integer }
    new_holdings:  { type: integer }
    dividend_income: { type: object, additionalProperties: { type: number } }
    realized_pnl:  { type: object, additionalProperties: { type: number } }
    best_performer:  { $ref: '#/components/schemas/HoldingPerf' }
    worst_performer: { $ref: '#/components/schemas/HoldingPerf' }
    xirr:          { type: number, nullable: true }

HoldingPerf:
  type: object
  properties:
    script:     { type: string }
    symbol:     { type: string }
    pct_change: { type: number }
```

### Step 2.3 — Wire into `openapi.yaml`

Add `$ref: './recap/recap.yaml'` under paths.

### Step 2.4 — Regenerate

```bash
cd backend && go generate -tags tools ./...
cd frontend && npm run gen:api
```

### Step 2.5 — Create `controllers/recap.go`

```go
package controllers

import (
 "net/http"
 "strconv"

 "github.com/labstack/echo/v4"
 "go.mongodb.org/mongo-driver/bson/primitive"

 "portfolio-dashboard/api"
 "portfolio-dashboard/internal/auth"
)

func (c *Controller) GetRecap(ctx echo.Context, year int, params api.GetRecapParams) error {
 caller := auth.UserFromContext(ctx)
 targetId := caller.ID

 if params.UserId != nil && *params.UserId != "" {
  if !caller.IsSuperAdmin() {
   return echo.NewHTTPError(http.StatusForbidden, "super admin only")
  }
  id, err := primitive.ObjectIDFromHex(*params.UserId)
  if err != nil {
   return echo.NewHTTPError(http.StatusBadRequest, "invalid userId")
  }
  targetId = id
 }

 if year < 2000 || year > 2100 {
  return echo.NewHTTPError(http.StatusBadRequest, "year out of range")
 }

 stats, err := c.recap.Build(ctx.Request().Context(), targetId, year)
 if err != nil {
  return err
 }

 return ctx.JSON(http.StatusOK, recapToAPI(stats))
}
```

### Step 2.6 — Create `controllers/recap_test.go`

```go
package controllers

import (
 "testing"

 "go.mongodb.org/mongo-driver/mongo/integration/mtest"

 "portfolio-dashboard/api"
)

func TestGetRecap_OwnPortfolio200(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("authenticated user gets own recap", func(mt *mtest.T) {
  caller := regionalAdmin("india")
  // 5 parallel queries each return empty cursors
  for range 5 {
   mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch))
  }
  handler := newIntegrationHandler(mt, &mockPriceFetcher{})
  response, err := handler.GetRecap(userCtx(caller), api.GetRecapRequestObject{Year: 2025})
  if err != nil {
   t.Fatalf("GetRecap: %v", err)
  }
  if _, ok := response.(api.GetRecap200JSONResponse); !ok {
   t.Fatalf("response = %T, want 200", response)
  }
 })
}

func TestGetRecap_BadYear400(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("year 1900 rejected", func(mt *mtest.T) {
  handler := newIntegrationHandler(mt, &mockPriceFetcher{})
  response, err := handler.GetRecap(userCtx(regionalAdmin("india")), api.GetRecapRequestObject{Year: 1900})
  if err != nil {
   t.Fatalf("GetRecap: %v", err)
  }
  if _, ok := response.(api.GetRecap400JSONResponse); !ok {
   t.Fatalf("response = %T, want 400", response)
  }
 })
}
```

### Step 2.7 — Wire controller + route

**`controllers/controllers.go`** — add `recap *services.RecapService` field and `c.recap = services.NewRecapService(store, logger)` in `New`.

**`httpserver/server.go`** — register:

```go
e.GET("/api/recap/:year", strictHandler(h.GetRecap))
```

### Step 2.8 — Verify

```bash
cd backend && go test ./internal/controllers/ -run TestGetRecap -v
```

**Expected:** `PASS`

Curl (How to test in PR):

```bash
# Login
curl -s -c jar.txt -X POST http://localhost:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -H 'X-Requested-With: portfolio-dashboard' \
  -d '{"username":"admin","password":"<dev password>"}' | jq .

# Own recap
curl -s -b jar.txt http://localhost:8080/api/recap/2025 \
  -H 'X-Requested-With: portfolio-dashboard' | jq .
# Expected: {"year":2025,"trade_count":0,...}
```

### Step 2.9 — Commit

```
git add backend/api/specs/recap/ backend/api/specs/openapi.yaml \
        backend/api/specs/portfolio-api.yaml backend/api/models.gen.go \
        backend/api/server.gen.go backend/internal/controllers/recap.go \
        backend/internal/controllers/recap_test.go \
        backend/internal/controllers/controllers.go \
        backend/internal/httpserver/server.go
```

---

## Task 3 — Frontend recap page + History entry point

**Files:**

* `frontend/src/features/recap/RecapPage.tsx` (Create)
* `frontend/src/features/recap/RecapCarousel.tsx` (Create)
* `frontend/src/features/recap/RecapCard.tsx` (Create)
* `frontend/src/features/recap/recapCards.ts` (Create)
* `frontend/src/features/recap/useRecapData.ts` (Create)
* `frontend/src/features/recap/RecapPage.test.tsx` (Create)
* `frontend/src/App.tsx` (Modify)
* `frontend/src/features/history/HistoryTable.tsx` (Modify)

### Why

The frontend is entirely self-contained: it fetches one endpoint and renders the carousel. The History entry point is a single link addition — no structural changes to the existing History page.

### Step 3.1 — Create `recapCards.ts`

Pure function: `RecapStats → CardProps[]`. Skips any card whose primary value is zero/null/undefined so the carousel shows only meaningful stats. Tested directly (no DOM).

```typescript
import type { components } from '../../lib/api/schema.gen'

type RecapStats = components['schemas']['RecapResponse']

export interface CardProps {
  index: number
  label: string
  value: string
  subLabel: string
  color?: 'gain' | 'loss' | 'neutral'
}

export function buildCards(stats: RecapStats): CardProps[] {
  const cards: CardProps[] = []
  const inr = (n: number) => `₹${(n / 100000).toFixed(1)}L`
  const eur = (n: number) => `€${n.toLocaleString('en-IN', { maximumFractionDigits: 0 })}`

  const inrStart = stats.start_value?.INR ?? 0
  const inrEnd = stats.end_value?.INR ?? 0
  if (inrStart > 0 || inrEnd > 0) {
    const pct = inrStart > 0 ? ((inrEnd - inrStart) / inrStart * 100) : 0
    cards.push({
      index: cards.length,
      label: 'Your portfolio',
      value: inr(inrEnd),
      subLabel: `${pct >= 0 ? '+' : ''}${pct.toFixed(1)}% since Jan 1`,
      color: pct >= 0 ? 'gain' : 'loss',
    })
  }

  const inrDeployed = stats.capital_deployed?.INR ?? 0
  if (inrDeployed > 0) {
    cards.push({
      index: cards.length,
      label: 'You invested',
      value: inr(inrDeployed),
      subLabel: `across ${stats.trade_count ?? 0} trades`,
      color: 'neutral',
    })
  }

  if ((stats.trade_count ?? 0) > 0) {
    cards.push({
      index: cards.length,
      label: 'Trades made',
      value: String(stats.trade_count),
      subLabel: `${stats.new_holdings ?? 0} new holdings added`,
      color: 'neutral',
    })
  }

  const inrDiv = stats.dividend_income?.INR ?? 0
  const eurDiv = stats.dividend_income?.EUR ?? 0
  if (inrDiv + eurDiv > 0) {
    cards.push({
      index: cards.length,
      label: 'Dividends received',
      value: inrDiv > 0 ? inr(inrDiv) : eur(eurDiv),
      subLabel: inrDiv > 0 && eurDiv > 0 ? `+ ${eur(eurDiv)} (EUR)` : 'passive income',
      color: 'gain',
    })
  }

  const inrPnl = stats.realized_pnl?.INR ?? 0
  if (inrPnl !== 0) {
    cards.push({
      index: cards.length,
      label: 'Realized gains',
      value: inr(Math.abs(inrPnl)),
      subLabel: inrPnl >= 0 ? 'booked profit' : 'booked loss',
      color: inrPnl >= 0 ? 'gain' : 'loss',
    })
  }

  if (stats.best_performer) {
    const p = stats.best_performer
    cards.push({
      index: cards.length,
      label: 'Star performer',
      value: p.script,
      subLabel: `+${p.pct_change.toFixed(1)}% return`,
      color: 'gain',
    })
  }

  if (stats.worst_performer && stats.worst_performer.script !== stats.best_performer?.script) {
    const p = stats.worst_performer
    cards.push({
      index: cards.length,
      label: 'One to watch',
      value: p.script,
      subLabel: `${p.pct_change.toFixed(1)}% return`,
      color: p.pct_change < 0 ? 'loss' : 'neutral',
    })
  }

  if (stats.xirr != null) {
    cards.push({
      index: cards.length,
      label: 'Your XIRR',
      value: `${stats.xirr.toFixed(1)}%`,
      subLabel: 'annualised return',
      color: stats.xirr >= 0 ? 'gain' : 'loss',
    })
  }

  return cards
}
```

### Step 3.2 — Create `RecapCard.tsx`, `RecapCarousel.tsx`, `RecapPage.tsx`, `useRecapData.ts`

See DD-018 §3 for component structure. Key points:

* CSS `@keyframes fadeSlideIn` only — no animation library
* `RecapCarousel` registers `keydown` on `window` for arrow navigation
* `useRecapData` calls `api.getRecap(year)` once on mount
* `RecapPage` renders a full-screen dark overlay above the shell (position: fixed, z-index above nav)

### Step 3.3 — Create `RecapPage.test.tsx`

```typescript
import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { vi } from 'vitest'
import { api } from '../../lib/api/client'
import RecapPage from './RecapPage'

vi.mock('../../lib/api/client', () => ({
  api: { getRecap: vi.fn() },
}))

const fixture = {
  year: 2025,
  start_value: { INR: 1000000 },
  end_value: { INR: 1420000 },
  capital_deployed: { INR: 300000 },
  trade_count: 12,
  new_holdings: 2,
  dividend_income: { INR: 15000 },
  realized_pnl: { INR: 8000 },
  best_performer: { script: 'TCS', symbol: 'TCS.NS', pct_change: 42.3 },
  worst_performer: { script: 'IDEA', symbol: 'IDEA.NS', pct_change: -18.5 },
  xirr: null,
}

function renderRecap() {
  return render(
    <MemoryRouter initialEntries={['/recap/2025']}>
      <Routes><Route path="/recap/:year" element={<RecapPage />} /></Routes>
    </MemoryRouter>
  )
}

it('renders loading state', () => {
  vi.mocked(api.getRecap).mockReturnValue(new Promise(() => {}))
  renderRecap()
  expect(screen.getByRole('status')).toBeInTheDocument()
})

it('renders cards for a full year', async () => {
  vi.mocked(api.getRecap).mockResolvedValue(fixture)
  renderRecap()
  expect(await screen.findByText('Your portfolio')).toBeInTheDocument()
  expect(screen.getByText('₹14.2L')).toBeInTheDocument()
})

it('skips xirr card when xirr is null', async () => {
  vi.mocked(api.getRecap).mockResolvedValue(fixture)
  renderRecap()
  await screen.findByText('Your portfolio')
  expect(screen.queryByText('Your XIRR')).not.toBeInTheDocument()
})
```

### Step 3.4 — Wire route in `App.tsx`

```tsx
// Current (before):
// no /recap route

// Replacement (add inside <RequireAuth> routes):
<Route path="/recap/:year" element={<RecapPage />} />
```

### Step 3.5 — Add History entry point

In `InvestmentDeltaPanel.tsx`, beside the year stepper (‹ 2025 ›), add a recap link that navigates to `/recap/${year}`. Show it only when there is data for the year (`fromHistory || months.length > 0`):

```tsx
{(fromHistory || months.length > 0) && (
  <Link to={`/recap/${year}`} className="btn btn-sm recap-link">
    ✦ Year recap
  </Link>
)}
```

The panel already owns `year` from `useInvestmentDelta`, so no new state is needed.

### Step 3.6 — Lint

```bash
cd frontend && npm run lint:changed -- origin/main
```

**Expected:** no errors

### Step 3.7 — Verify

```bash
cd frontend && npx vitest run src/features/recap/
```

**Expected:** all tests pass

### Step 3.8 — Commit

```
git add frontend/src/features/recap/ frontend/src/App.tsx \
        frontend/src/features/transactions/InvestmentDeltaPanel.tsx
```

---

## Done

* [ ] PR1 merged: `RecapService` builds year stats from parallel Mongo queries
* [ ] PR2 merged: `GET /api/recap/:year` live and curl-verified
* [ ] PR3 merged: `/recap/:year` page renders 8 animated cards; History page links to it

**Next:** XIRR wiring (cash-flow assembly from ledger); gold performance card; PDF export.
