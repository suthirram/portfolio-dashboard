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
| Create | `frontend/src/features/recap/RecapPage.tsx` | route entry; fetches `/api/recap/:year`; owns `activeCurrency` tab state |
| Create | `frontend/src/features/recap/RecapCurrencyTabs.tsx` | tab bar: Combined + per-currency tabs; hides tabs with no data |
| Create | `frontend/src/features/recap/RecapCarousel.tsx` | card sequencer: arrow keys, swipe, progress dots; resets on tab change |
| Create | `frontend/src/features/recap/RecapCard.tsx` | single animated card: label / big-number / sub-stat |
| Create | `frontend/src/features/recap/recapCards.ts` | pure: `CurrencyRecap → CardProps[]`; skips cards with no data |
| Create | `frontend/src/features/recap/useRecapData.ts` | data hook: fetch + loading + error states |
| Create | `frontend/src/features/recap/RecapPage.test.tsx` | renders tabs, loading state, error state, cards per currency fixture |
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

// RecapStats is the top-level result keyed by currency tab.
// ByCurrency holds one CurrencyRecap per currency with data plus "combined".
// Currencies lists the per-currency keys in display order (excludes "combined").
type RecapStats struct {
 Year       int
 Currencies []string                  // e.g. ["INR", "EUR"]
 ByCurrency map[string]*CurrencyRecap // "INR" | "EUR" | "USD" | "combined"
}

// CurrencyRecap holds all stats for one currency or the combined view.
// TradeCount and NewHoldings are only set on the combined recap.
type CurrencyRecap struct {
 Currency        string
 StartValue      float64
 EndValue        float64
 CapitalDeployed float64
 TradeCount      int
 NewHoldings     int
 DividendIncome  float64
 RealizedPnL     float64
 BestPerformer   *HoldingPerf
 WorstPerformer  *HoldingPerf
 XIRR            *float64
}

// HoldingPerf is the best or worst performer for the year.
type HoldingPerf struct {
 Script    string
 Symbol    string
 Currency  string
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

 // intermediate flat maps; assembled into ByCurrency after the parallel phase
 interim := struct {
  StartValue      map[string]float64
  EndValue        map[string]float64
  CapitalDeployed map[string]float64
  DividendIncome  map[string]float64
  RealizedPnL     map[string]float64
  TradeCount      int
  NewHoldings     int
  BestPerformer   *HoldingPerf
  WorstPerformer  *HoldingPerf
 }{
  StartValue:      map[string]float64{},
  EndValue:        map[string]float64{},
  CapitalDeployed: map[string]float64{},
  DividendIncome:  map[string]float64{},
  RealizedPnL:     map[string]float64{},
 }

 var sellHoldingIds []primitive.ObjectID

 g, gCtx := errgroup.WithContext(ctx)
 g.Go(func() error { return s.loadSnapshotValues(gCtx, userId, jan1, dec31, &interim) })
 g.Go(func() error { return s.loadTxnStats(gCtx, userId, jan1, dec31, &interim, &sellHoldingIds) })
 g.Go(func() error { return s.loadNewHoldings(gCtx, userId, jan1, dec31, &interim) })
 g.Go(func() error { return s.loadPerformers(gCtx, userId, dec31, &interim) })

 retErr = g.Wait()
 if retErr != nil {
  return nil, retErr
 }

 // Realized P&L runs sequentially after the parallel phase because it needs
 // the sell holding IDs collected by loadTxnStats.
 if err := s.loadRealizedPnL(ctx, sellHoldingIds, jan1, dec31, &interim); err != nil {
  retErr = err
  return nil, err
 }

 // Assemble ByCurrency from interim flat maps.
 stats := &RecapStats{Year: year, ByCurrency: map[string]*CurrencyRecap{}}
 // ... (assembly into CurrencyRecap per currency + "combined" key; see DD-018 §2.2)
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

// loadTxnStats accumulates capital deployed, trade count, dividends, and
// collects the holding IDs with sell events so loadRealizedPnL can compute
// the correct average-cost basis delta.
func (s *RecapService) loadTxnStats(ctx context.Context, userId primitive.ObjectID, from, to time.Time, stats *RecapStats, sellHoldingIds *[]primitive.ObjectID) error {
 txns, err := s.store.Transactions.ListByUserInRange(ctx, userId, from, to)
 if err != nil {
  return err
 }
 seen := map[primitive.ObjectID]bool{}
 for _, txn := range txns {
  switch domain.TxnType(txn.Type) {
  case domain.TxnBuy:
   stats.CapitalDeployed[txn.Currency] += txn.Amount
   stats.TradeCount++
  case domain.TxnSell:
   // Do NOT add txn.Amount here: that would be proceeds, not P&L.
   // Realized P&L = proceeds minus avg-cost basis; computed by
   // loadRealizedPnL via RecomputePosition so we get the exact same
   // answer as the ledger engine.
   stats.TradeCount++
   if !seen[txn.HoldingId] {
    seen[txn.HoldingId] = true
    *sellHoldingIds = append(*sellHoldingIds, txn.HoldingId)
   }
  case domain.TxnDividend:
   stats.DividendIncome[txn.Currency] += txn.Amount
  }
 }
 return nil
}

// loadRealizedPnL computes realized P&L correctly for each holding that had
// a sell event this year: it replays the full ledger with RecomputePosition at
// two cut-offs (the day before year-start and year-end) and takes the delta.
// This reuses the existing average-cost engine so the recap never diverges from
// what the ledger service itself computes.
//
// IMPORTANT — opening transaction membership: filtering by txn.Date alone would
// discard the entire cost basis for holdings whose OpeningDate is unset (the
// ordering Date defaults to creation / migration time, which may fall after the
// cutoff being tested). asOfLedger from snapshot_recompute.go implements the
// correct membership rule: a non-opening event is included iff Date < cutoff;
// an opening event is included iff OpeningDate is nil (unset = timeless
// baseline) OR OpeningDate < cutoff (declared date is before the cutoff).
// Using asOfLedger at both cutoffs matches the semantics used by the existing
// snapshot-recompute path.
func (s *RecapService) loadRealizedPnL(ctx context.Context, holdingIds []primitive.ObjectID, jan1, dec31 time.Time, stats *RecapStats) error {
 // asOfLedger uses a strict cutoff (Date < cutoff), so pass jan1 for
 // "everything before the year" and dec31+1ns for "through end of year".
 startCutoff := jan1
 endCutoff := dec31.Add(time.Nanosecond)

 for _, holdingId := range holdingIds {
  all, err := s.store.Transactions.ListByHolding(ctx, holdingId)
  if err != nil {
   return err
  }
  // Position at start of year — excludes any event dated on/after jan1,
  // but retains the opening baseline (see asOfLedger for membership rule).
  posStart, _ := RecomputePosition(asOfLedger(all, startCutoff))

  // Position at end of year — includes everything through dec31.
  posEnd, _ := RecomputePosition(asOfLedger(all, endCutoff))

  // Delta is the P&L realized during the year for this holding.
  yearPnL := posEnd.RealizedPnL - posStart.RealizedPnL
  if yearPnL == 0 {
   continue
  }
  // Determine holding currency from the first transaction (all share one currency).
  cur := "INR"
  if len(all) > 0 {
   cur = all[0].Currency
  }
  stats.RealizedPnL[cur] += yearPnL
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
  holdingId := primitive.NewObjectID()
  store := persistence.New(mt.DB)

  // Build real BSON fixtures for a buy (₹10,000) and a dividend (₹500).
  buyDoc := bson.D{
   {Key: "_id", Value: primitive.NewObjectID()},
   {Key: "user_id", Value: userId},
   {Key: "holding_id", Value: holdingId},
   {Key: "type", Value: "buy"},
   {Key: "amount", Value: 10000.0},
   {Key: "currency", Value: "INR"},
   {Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC))},
   {Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
  }
  divDoc := bson.D{
   {Key: "_id", Value: primitive.NewObjectID()},
   {Key: "user_id", Value: userId},
   {Key: "holding_id", Value: holdingId},
   {Key: "type", Value: "dividend"},
   {Key: "amount", Value: 500.0},
   {Key: "currency", Value: "INR"},
   {Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC))},
   {Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
  }

  mt.AddMockResponses(
   // Snapshots: first + last (no snapshots this year)
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // ListByUserInRange: returns buy + dividend
   mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, buyDoc, divDoc),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
   // Holdings created count: 1
   mtest.CreateSuccessResponse(bson.D{{Key: "n", Value: int64(1)}}),
   // loadPerformers: no end-of-year snapshot
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // loadRealizedPnL: no sell events so no ListByHolding calls
  )

  svc := services.NewRecapService(store, zaptest.NewLogger(t))
  stats, err := svc.Build(context.Background(), userId, 2025)
  if err != nil {
   t.Fatalf("Build: %v", err)
  }

  // Financial assertions — an empty-stats implementation cannot satisfy these.
  combined := stats.ByCurrency["combined"]
  if combined == nil {
   t.Fatal("missing combined bucket")
  }
  if combined.CapitalDeployed != 10000.0 {
   t.Errorf("CapitalDeployed = %.2f, want 10000.00", combined.CapitalDeployed)
  }
  if combined.DividendIncome != 500.0 {
   t.Errorf("DividendIncome = %.2f, want 500.00", combined.DividendIncome)
  }
  if combined.TradeCount != 1 {
   t.Errorf("TradeCount = %d, want 1 (buy only; dividend is not a trade)", combined.TradeCount)
  }
  if combined.NewHoldings != 1 {
   t.Errorf("NewHoldings = %d, want 1", combined.NewHoldings)
  }
  // No sells → realized P&L must be zero (not some garbage from proceed amounts).
  if combined.RealizedPnL != 0.0 {
   t.Errorf("RealizedPnL = %.2f, want 0.00 (no sells)", combined.RealizedPnL)
  }
 })

 mt.Run("opening baseline retained when OpeningDate is unset", func(mt *mtest.T) {
  // Opening entered in 2026 (default creation time) but position began in 2024.
  // A 2025 sell must still see the ₹10,000 cost basis even though the opening
  // txn.Date (2026) > endCutoff (2025-12-31). asOfLedger retains the opening
  // unconditionally when OpeningDate is nil.
  userId := primitive.NewObjectID()
  holdingId := primitive.NewObjectID()
  store := persistence.New(mt.DB)

  openingDoc := bson.D{
   {Key: "_id", Value: primitive.NewObjectID()},
   {Key: "user_id", Value: userId},
   {Key: "holding_id", Value: holdingId},
   {Key: "type", Value: "opening"},
   {Key: "quantity", Value: 10.0},
   {Key: "amount", Value: 10000.0},
   {Key: "currency", Value: "INR"},
   // Date is 2026 (migration time) — after endCutoff; must still be included.
   {Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))},
   {Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
   // OpeningDate is absent (nil) — timeless baseline.
  }
  sellDoc := bson.D{
   {Key: "_id", Value: primitive.NewObjectID()},
   {Key: "user_id", Value: userId},
   {Key: "holding_id", Value: holdingId},
   {Key: "type", Value: "sell"},
   {Key: "quantity", Value: 1.0},
   {Key: "amount", Value: 900.0},
   {Key: "currency", Value: "INR"},
   {Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))},
   {Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
  }

  mt.AddMockResponses(
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // ListByUserInRange: sell only (opening is a 2026 date, outside the year window)
   mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, sellDoc),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
   mtest.CreateSuccessResponse(bson.D{{Key: "n", Value: int64(0)}}),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // loadRealizedPnL — ListByHolding returns both docs
   mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, openingDoc, sellDoc),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
  )

  svc := services.NewRecapService(store, zaptest.NewLogger(t))
  stats, err := svc.Build(context.Background(), userId, 2025)
  if err != nil {
   t.Fatalf("Build: %v", err)
  }
  combined := stats.ByCurrency["combined"]
  if combined == nil {
   t.Fatal("missing combined bucket")
  }
  // With opening retained: 1 share sold at ₹900, basis ₹1,000 → loss of ₹100.
  // Without opening (filtering on Date): ErrOversell discarded, P&L = ₹900.
  const wantPnL = -100.0
  if combined.RealizedPnL != wantPnL {
   t.Errorf("RealizedPnL = %.2f, want %.2f (opening retained despite 2026 Date)", combined.RealizedPnL, wantPnL)
  }
 })

 mt.Run("realized PnL uses avg-cost basis not proceeds", func(mt *mtest.T) {
  userId := primitive.NewObjectID()
  holdingId := primitive.NewObjectID()
  store := persistence.New(mt.DB)

  // Buy 10 shares for ₹10,000 (avg cost ₹1,000/share).
  // Sell 1 share for ₹900 → loss of ₹100 (not a gain of ₹900).
  buyDoc := bson.D{
   {Key: "_id", Value: primitive.NewObjectID()},
   {Key: "user_id", Value: userId},
   {Key: "holding_id", Value: holdingId},
   {Key: "type", Value: "buy"},
   {Key: "quantity", Value: 10.0},
   {Key: "amount", Value: 10000.0},
   {Key: "currency", Value: "INR"},
   {Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC))},
   {Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
  }
  sellDoc := bson.D{
   {Key: "_id", Value: primitive.NewObjectID()},
   {Key: "user_id", Value: userId},
   {Key: "holding_id", Value: holdingId},
   {Key: "type", Value: "sell"},
   {Key: "quantity", Value: 1.0},
   {Key: "amount", Value: 900.0},
   {Key: "currency", Value: "INR"},
   {Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))},
   {Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
  }

  mt.AddMockResponses(
   // Snapshots: none
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // ListByUserInRange: returns the sell doc (buy is pre-year)
   mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, sellDoc),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
   // Holdings count: 0
   mtest.CreateSuccessResponse(bson.D{{Key: "n", Value: int64(0)}}),
   // loadPerformers: no snapshot
   mtest.CreateCursorResponse(0, mt.DB.Name()+".portfolio_snapshots", mtest.FirstBatch),
   // loadRealizedPnL — ListByHolding for the one sell holding: buy + sell
   mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, buyDoc, sellDoc),
   mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
  )

  svc := services.NewRecapService(store, zaptest.NewLogger(t))
  stats, err := svc.Build(context.Background(), userId, 2025)
  if err != nil {
   t.Fatalf("Build: %v", err)
  }

  combined := stats.ByCurrency["combined"]
  if combined == nil {
   t.Fatal("missing combined bucket")
  }
  // Sell ₹900 proceeds − ₹1,000 avg cost basis = −₹100 realized loss.
  // A naïve "sum sell amounts" implementation would return +₹900.
  const wantPnL = -100.0
  if combined.RealizedPnL != wantPnL {
   t.Errorf("RealizedPnL = %.2f, want %.2f (proceeds minus avg-cost basis)", combined.RealizedPnL, wantPnL)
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
* `frontend/src/features/recap/RecapCurrencyTabs.tsx` (Create)
* `frontend/src/features/recap/RecapCarousel.tsx` (Create)
* `frontend/src/features/recap/RecapCard.tsx` (Create)
* `frontend/src/features/recap/recapCards.ts` (Create)
* `frontend/src/features/recap/useRecapData.ts` (Create)
* `frontend/src/features/recap/RecapPage.test.tsx` (Create)
* `frontend/src/App.tsx` (Modify)
* `frontend/src/features/transactions/InvestmentDeltaPanel.tsx` (Modify)

### Why

The frontend is self-contained: fetches one endpoint, renders tabs + carousel. `recapCards` now takes a `CurrencyRecap` (one currency's stats) rather than the whole response — the caller passes `stats.by_currency[activeCurrency]`. Tab switching resets carousel to card 0.

### Step 3.1 — Create `recapCards.ts`

Pure function: `CurrencyRecap → CardProps[]`. Receives one currency slice; skips any card whose primary value is zero/null/undefined. Format helpers use the currency field to pick the right symbol.

```typescript
import type { components } from '../../lib/api/schema.gen'

type CurrencyRecap = components['schemas']['CurrencyRecap']

export interface CardProps {
  index: number
  label: string
  value: string
  subLabel: string
  color?: 'gain' | 'loss' | 'neutral'
  chartData?: Array<{ year: number; value: number }> // present on the compounding card
}

function fmt(amount: number, currency: string): string {
  if (currency === 'EUR') return `€${amount.toLocaleString('en-IN', { maximumFractionDigits: 0 })}`
  if (currency === 'USD') return `$${amount.toLocaleString('en-US', { maximumFractionDigits: 0 })}`
  // INR and combined (combined is converted to INR)
  return `₹${(amount / 100000).toFixed(1)}L`
}

export function buildCards(recap: CurrencyRecap): CardProps[] {
  const cards: CardProps[] = []
  const cur = recap.currency === 'combined' ? 'INR' : recap.currency

  if (recap.start_value > 0 || recap.end_value > 0) {
    const pct = recap.start_value > 0
      ? ((recap.end_value - recap.start_value) / recap.start_value * 100)
      : 0
    cards.push({
      index: cards.length,
      label: 'Your portfolio',
      value: fmt(recap.end_value, cur),
      subLabel: `${pct >= 0 ? '+' : ''}${pct.toFixed(1)}% since Jan 1`,
      color: pct >= 0 ? 'gain' : 'loss',
    })
  }

  if (recap.capital_deployed > 0) {
    cards.push({
      index: cards.length,
      label: 'You invested',
      value: fmt(recap.capital_deployed, cur),
      subLabel: recap.trade_count > 0 ? `across ${recap.trade_count} trades` : 'this year',
      color: 'neutral',
    })
  }

  if (recap.trade_count > 0) {
    cards.push({
      index: cards.length,
      label: 'Trades made',
      value: String(recap.trade_count),
      subLabel: recap.new_holdings > 0 ? `${recap.new_holdings} new holdings added` : 'buy + sell events',
      color: 'neutral',
    })
  }

  if (recap.dividend_income > 0) {
    cards.push({
      index: cards.length,
      label: 'Dividends received',
      value: fmt(recap.dividend_income, cur),
      subLabel: 'passive income',
      color: 'gain',
    })
  }

  if (recap.realized_pnl !== 0) {
    cards.push({
      index: cards.length,
      label: 'Realized gains',
      value: fmt(Math.abs(recap.realized_pnl), cur),
      subLabel: recap.realized_pnl >= 0 ? 'booked profit' : 'booked loss',
      color: recap.realized_pnl >= 0 ? 'gain' : 'loss',
    })
  }

  if (recap.best_performer) {
    const p = recap.best_performer
    cards.push({
      index: cards.length,
      label: 'Star performer',
      value: p.script,
      subLabel: `+${p.pct_change.toFixed(1)}% return`,
      color: 'gain',
    })
  }

  if (recap.worst_performer && recap.worst_performer.script !== recap.best_performer?.script) {
    const p = recap.worst_performer
    cards.push({
      index: cards.length,
      label: 'One to watch',
      value: p.script,
      subLabel: `${p.pct_change.toFixed(1)}% return`,
      color: p.pct_change < 0 ? 'loss' : 'neutral',
    })
  }

  if (recap.xirr != null) {
    const yearsToDouble = recap.xirr > 0 ? Math.round(72 / recap.xirr) : null
    cards.push({
      index: cards.length,
      label: 'Your XIRR',
      value: `${recap.xirr.toFixed(1)}%`,
      subLabel: yearsToDouble != null
        ? `annualised return · doubles in ~${yearsToDouble} yrs`
        : 'annualised return',
      color: recap.xirr >= 0 ? 'gain' : 'loss',
    })
  }

  // Compounding card: requires both XIRR and an end value to project from.
  if (recap.xirr != null && recap.xirr > 0 && recap.end_value > 0) {
    cards.push({
      index: cards.length,
      label: 'If this continues · 20 years',
      // The card value is not a single number — RecapCard renders a bar chart
      // when `chartData` is present. recapCards sets it here; RecapCard checks.
      value: fmt(recap.end_value * Math.pow(1 + recap.xirr / 100, 20), cur),
      subLabel: 'illustrative · assumes rate holds',
      color: 'gain',
      chartData: Array.from({ length: 20 }, (_, i) => ({
        year: i + 1,
        value: recap.end_value * Math.pow(1 + recap.xirr! / 100, i + 1),
      })),
    })
  }

  return cards
}
```

### Step 3.2 — Create `RecapCurrencyTabs.tsx`

Tab bar above the carousel. Renders "Combined" always first, then one tab per entry in `stats.currencies`. Hides tabs whose `by_currency` entry has all-zero stats. Calls `onSelect(currency)` on click; active tab is highlighted.

### Step 3.3 — Create `RecapCard.tsx`, `RecapCarousel.tsx`, `RecapPage.tsx`, `useRecapData.ts`

See DD-018 §3 for component structure. Key points:

* `RecapPage` owns `activeCurrency` state (default: `"combined"`); passes `stats.by_currency[activeCurrency]` to `buildCards`
* Tab switch calls `setActiveCurrency` and resets carousel index to 0 (via a `key` prop on `RecapCarousel`)
* `RecapCarousel` registers `keydown` on `window` for arrow navigation; unmounts/remounts on key change handles the reset
* `RecapPage` renders a full-screen dark overlay above the shell (position: fixed, z-index above nav)

### Step 3.4 — Create `RecapPage.test.tsx`

```typescript
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { vi } from 'vitest'
import { api } from '../../lib/api/client'
import RecapPage from './RecapPage'

vi.mock('../../lib/api/client', () => ({
  api: { getRecap: vi.fn() },
}))

const inrRecap = {
  currency: 'INR', start_value: 1000000, end_value: 1420000,
  capital_deployed: 300000, trade_count: 12, new_holdings: 2,
  dividend_income: 15000, realized_pnl: 8000,
  best_performer: { script: 'TCS', symbol: 'TCS.NS', currency: 'INR', pct_change: 42.3 },
  worst_performer: { script: 'IDEA', symbol: 'IDEA.NS', currency: 'INR', pct_change: -18.5 },
  xirr: null,
}
const eurRecap = {
  currency: 'EUR', start_value: 5000, end_value: 6200,
  capital_deployed: 1200, trade_count: 0, new_holdings: 0,
  dividend_income: 180, realized_pnl: 0,
  best_performer: { script: 'VWCE', symbol: 'VWCE.AS', currency: 'EUR', pct_change: 24.0 },
  worst_performer: null, xirr: null,
}
const fixture = {
  year: 2025,
  currencies: ['INR', 'EUR'],
  by_currency: {
    combined: { ...inrRecap, currency: 'combined' },
    INR: inrRecap,
    EUR: eurRecap,
  },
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

it('renders Combined tab by default', async () => {
  vi.mocked(api.getRecap).mockResolvedValue(fixture)
  renderRecap()
  expect(await screen.findByRole('tab', { name: 'Combined', selected: true })).toBeInTheDocument()
  expect(screen.getByText('Your portfolio')).toBeInTheDocument()
})

it('renders INR and EUR tabs', async () => {
  vi.mocked(api.getRecap).mockResolvedValue(fixture)
  renderRecap()
  await screen.findByRole('tab', { name: 'Combined' })
  expect(screen.getByRole('tab', { name: 'INR' })).toBeInTheDocument()
  expect(screen.getByRole('tab', { name: 'EUR' })).toBeInTheDocument()
})

it('switches to EUR cards on tab click', async () => {
  vi.mocked(api.getRecap).mockResolvedValue(fixture)
  renderRecap()
  await screen.findByRole('tab', { name: 'EUR' })
  fireEvent.click(screen.getByRole('tab', { name: 'EUR' }))
  expect(await screen.findByText('VWCE')).toBeInTheDocument()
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
