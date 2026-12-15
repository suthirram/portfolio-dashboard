package services

import (
	"context"
	"time"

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
	ByCurrency map[string]*CurrencyRecap // "INR" | "EUR" | "combined"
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

// recapInterim collects raw parallel-query results before assembly. Each field
// is written by exactly one goroutine; errgroup.Wait synchronises all writes
// before the sequential realised-P&L phase reads them.
type recapInterim struct {
	startValue      map[string]float64
	endValue        map[string]float64
	capitalDeployed map[string]float64
	dividendIncome  map[string]float64
	snapshotLines   []domain.HoldingSnapshot // last year snapshot for performer computation
	tradeCount      int
	newHoldings     int
	sellHoldingIds  []primitive.ObjectID
	realizedPnL     map[string]float64    // populated after errgroup
	cashFlows       map[string][]cashFlow // per-currency XIRR flows, populated by loadTxnStats
	endDate         time.Time             // date endValue was measured (last snapshot in the year)
	xirr            map[string]*float64   // computed in Build after errgroup
}

// startSnapshotMaxGap bounds how stale the pre-year snapshot may be. An older
// one misses the ledger flows between it and Jan 1, so the ledger fallback
// derives the start value instead.
const startSnapshotMaxGap = 7 * 24 * time.Hour

// recapXirr derives each currency's annual XIRR (percent) plus the combined
// INR-converted rate under "combined". The opening value is an outflow on
// jan1, the year's buys/sells/dividends keep their dates, and the closing
// value is an inflow on the date it was measured. flowSeries.rate drops a
// zero closing value, so a currency absent from an existing closing snapshot
// (sold out) is measured on realised cash. Without a closing snapshot there
// is no rate.
func recapXirr(interim *recapInterim, jan1 time.Time, eurInrRate float64) map[string]*float64 {
	rates := map[string]*float64{}
	currencies := map[string]bool{}
	for cur := range interim.cashFlows {
		currencies[cur] = true
	}
	for cur := range interim.startValue {
		currencies[cur] = true
	}
	for cur := range interim.endValue {
		currencies[cur] = true
	}
	// No closing snapshot means positions still held are unvalued, not sold
	// out; a rate from the realised flows alone would be misleading.
	if len(currencies) == 0 || interim.endDate.IsZero() {
		return rates
	}

	combined := &flowSeries{}
	var combinedEnd float64
	for cur := range currencies {
		mul := 1.0
		if cur == domain.CurrencyEUR && eurInrRate > 0 {
			mul = eurInrRate
		}
		own := &flowSeries{}
		if startValue := interim.startValue[cur]; startValue > 0 {
			own.add(cashFlow{Date: jan1, Amount: -startValue})
			combined.add(cashFlow{Date: jan1, Amount: -startValue * mul})
		}
		for _, flow := range interim.cashFlows[cur] {
			own.add(flow)
			combined.add(cashFlow{Date: flow.Date, Amount: flow.Amount * mul})
		}
		if pct := ratePercent(own.rate(interim.endValue[cur], interim.endDate)); pct != nil {
			rates[cur] = pct
		}
		combinedEnd += interim.endValue[cur] * mul
	}
	if pct := ratePercent(combined.rate(combinedEnd, interim.endDate)); pct != nil {
		rates["combined"] = pct
	}
	return rates
}

func ratePercent(rate *float64) *float64 {
	if rate == nil {
		return nil
	}
	pct := *rate * 100
	return &pct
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

// Build aggregates RecapStats for userId and year. Four sub-queries run in
// parallel; realized P&L runs sequentially after because it needs the sell
// holding IDs collected by loadTxnStats.
func (s *RecapService) Build(ctx context.Context, userId primitive.ObjectID, year int) (*RecapStats, error) {
	ctx, span := tracer.Start(ctx, "RecapService.Build")
	var retErr error
	defer endSpan(span, &retErr)

	logger := s.log(ctx)
	logger.Info("building recap", zap.Int("year", year))

	jan1 := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	jan1Next := time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(year, 12, 31, 23, 59, 59, 0, time.UTC)

	interim := &recapInterim{
		startValue:      map[string]float64{},
		endValue:        map[string]float64{},
		capitalDeployed: map[string]float64{},
		dividendIncome:  map[string]float64{},
		realizedPnL:     map[string]float64{},
		cashFlows:       map[string][]cashFlow{},
		xirr:            map[string]*float64{},
	}

	g, gCtx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.loadSnapshotValues(gCtx, userId, jan1, dec31, interim) })
	g.Go(func() error { return s.loadTxnStats(gCtx, userId, jan1, dec31, interim) })
	g.Go(func() error { return s.loadNewHoldings(gCtx, userId, jan1, dec31, interim) })
	g.Go(func() error { return s.loadPerformers(gCtx, userId, jan1, dec31, interim) })

	if err := g.Wait(); err != nil {
		retErr = err
		return nil, err
	}

	// Realized P&L runs sequentially because it needs sellHoldingIds from loadTxnStats.
	if err := s.loadRealizedPnL(ctx, userId, jan1, jan1Next, interim); err != nil {
		retErr = err
		return nil, err
	}

	// Load the last stored EUR→INR rate for the year for combined FX conversion.
	var eurInrRate float64
	if s.store.Overall != nil {
		if day, err := s.store.Overall.LatestBefore(ctx, userId, jan1Next); err == nil && day.EurInr != nil {
			eurInrRate = *day.EurInr
		}
	}

	// Ledger fallback: when no pre-year snapshot exists for a currency (new
	// historical importer, or snapshot job never ran before this year) but
	// there are holdings at year-end, replay each holding's ledger as-of jan1
	// to derive a cost-basis start value. This prevents the XIRR computation
	// from treating the entire portfolio value as a 1-year return.
	if err := s.loadLedgerStartValues(ctx, userId, jan1, interim); err != nil {
		retErr = err
		return nil, err
	}

	interim.xirr = recapXirr(interim, jan1, eurInrRate)

	stats := assembleRecapStats(year, interim, eurInrRate)
	return stats, nil
}

func (s *RecapService) loadSnapshotValues(ctx context.Context, userId primitive.ObjectID, from, to time.Time, interim *recapInterim) error {
	// startValue = last snapshot strictly before Jan 1 so mid-year joiners get
	// startValue = 0 (no prior snapshot) and their buy outflows are not
	// double-counted against an in-year snapshot value.
	start, err := s.store.Snapshots.LatestBefore(ctx, userId, from)
	if err != nil && err != persistence.ErrNotFound {
		return err
	}
	last, err := s.store.Snapshots.LastInRange(ctx, userId, from, to)
	if err != nil && err != persistence.ErrNotFound {
		return err
	}
	if !start.Date.IsZero() && from.Sub(start.Date) <= startSnapshotMaxGap {
		for cur, bucket := range start.Buckets {
			interim.startValue[cur] = bucket.Current
		}
	}
	if last != nil {
		interim.endDate = last.Date
		for cur, bucket := range last.Buckets {
			interim.endValue[cur] = bucket.Current
		}
	}
	return nil
}

// loadLedgerStartValues fills startValue for currencies where no pre-year
// snapshot exists (LatestBefore returned nothing) but end-of-year holdings do.
// It replays each holding's full ledger as-of jan1 to get the cost-basis
// position, preventing historical importers from getting nonsense XIRR.
func (s *RecapService) loadLedgerStartValues(ctx context.Context, userId primitive.ObjectID, jan1 time.Time, interim *recapInterim) error {
	// A currency sold out during the year has no closing value but still needs
	// its Jan 1 basis, or its sale proceeds would have no matching outflow.
	needsLedger := map[string]bool{}
	for cur, endValue := range interim.endValue {
		if endValue > 0 && interim.startValue[cur] == 0 {
			needsLedger[cur] = true
		}
	}
	for cur, flows := range interim.cashFlows {
		if len(flows) > 0 && interim.startValue[cur] == 0 {
			needsLedger[cur] = true
		}
	}
	if len(needsLedger) == 0 {
		return nil
	}
	holdings, err := s.store.Holdings.ListByUser(ctx, userId)
	if err != nil {
		return err
	}
	for _, holding := range holdings {
		if !needsLedger[holding.Currency] {
			continue
		}
		txns, err := s.store.Transactions.ListByHolding(ctx, userId, holding.ID)
		if err != nil {
			return err
		}
		pos, _ := RecomputePosition(asOfLedger(txns, jan1))
		if pos.StocksOwned > 0 && pos.AvgCostPrice > 0 {
			interim.startValue[holding.Currency] += pos.StocksOwned * pos.AvgCostPrice
		}
	}
	return nil
}

func (s *RecapService) loadTxnStats(ctx context.Context, userId primitive.ObjectID, from, to time.Time, interim *recapInterim) error {
	txns, err := s.store.Transactions.ListByUserInRange(ctx, userId, from, to)
	if err != nil {
		return err
	}
	seen := map[primitive.ObjectID]bool{}
	for _, txn := range txns {
		switch domain.TxnType(txn.Type) {
		case domain.TxnBuy:
			interim.capitalDeployed[txn.Currency] += txn.Amount
			interim.tradeCount++
			interim.cashFlows[txn.Currency] = append(interim.cashFlows[txn.Currency],
				cashFlow{Date: txn.Date, Amount: -txn.Amount})
		case domain.TxnSell:
			// Do NOT add txn.Amount here: that would be proceeds, not P&L.
			// loadRealizedPnL computes the avg-cost delta via RecomputePosition.
			interim.tradeCount++
			if !seen[txn.HoldingID] {
				seen[txn.HoldingID] = true
				interim.sellHoldingIds = append(interim.sellHoldingIds, txn.HoldingID)
			}
			interim.cashFlows[txn.Currency] = append(interim.cashFlows[txn.Currency],
				cashFlow{Date: txn.Date, Amount: txn.Amount})
		case domain.TxnDividend:
			interim.dividendIncome[txn.Currency] += txn.Amount
			interim.cashFlows[txn.Currency] = append(interim.cashFlows[txn.Currency],
				cashFlow{Date: txn.Date, Amount: txn.Amount})
		case domain.TxnOpening:
			// Only an opening effective within the year is new money; an earlier
			// or unset one is already in the Jan 1 value (same rule as asOfLedger).
			if openingOnOrAfter(txn, from) {
				interim.cashFlows[txn.Currency] = append(interim.cashFlows[txn.Currency],
					cashFlow{Date: domain.UTCDate(*txn.OpeningDate), Amount: -txn.Amount})
			}
		}
	}
	return nil
}

func (s *RecapService) loadNewHoldings(ctx context.Context, userId primitive.ObjectID, from, to time.Time, interim *recapInterim) error {
	count, err := s.store.Holdings.CountCreatedInRange(ctx, userId, from, to)
	if err != nil {
		return err
	}
	interim.newHoldings = int(count)
	return nil
}

// loadPerformers loads the last snapshot within the year window [from, to] and
// stores its lines for performer computation in assembleRecapStats. Using the
// bounded range prevents a previous-year snapshot from seeding performers when
// no snapshot exists for the requested year (DD-018 §3.5).
func (s *RecapService) loadPerformers(ctx context.Context, userId primitive.ObjectID, from, to time.Time, interim *recapInterim) error {
	snap, err := s.store.Snapshots.LastInRange(ctx, userId, from, to)
	if err == persistence.ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	interim.snapshotLines = snap.Lines
	return nil
}

// loadRealizedPnL computes realized P&L correctly for each holding that had a
// sell event in the year. It replays the full ledger with asOfLedger at two
// cut-offs (jan1 and jan1Next) and takes the delta — reusing the same
// average-cost engine as the transaction service so the recap never diverges
// from ledger truth. See asOfLedger for the opening-baseline membership rule.
func (s *RecapService) loadRealizedPnL(ctx context.Context, userId primitive.ObjectID, jan1, jan1Next time.Time, interim *recapInterim) error {
	for _, holdingId := range interim.sellHoldingIds {
		all, err := s.store.Transactions.ListByHolding(ctx, userId, holdingId)
		if err != nil {
			return err
		}

		posStart, _ := RecomputePosition(asOfLedger(all, jan1))
		posEnd, _ := RecomputePosition(asOfLedger(all, jan1Next))

		yearPnL := posEnd.RealizedPnL - posStart.RealizedPnL
		if yearPnL == 0 {
			continue
		}
		cur := "INR"
		if len(all) > 0 {
			cur = all[0].Currency
		}
		interim.realizedPnL[cur] += yearPnL
	}
	return nil
}

// assembleRecapStats builds RecapStats from the populated interim data.
// Per-currency performers are derived from snapshotLines; the combined view
// converts EUR amounts to INR using eurInrRate before summing. When eurInrRate
// is 0 (no stored rate available) the raw values are summed as a fallback.
// Without a closing snapshot the opening value is withheld: the portfolio is
// unvalued, and pairing it with a zero end would read as a total loss.
func assembleRecapStats(year int, interim *recapInterim, eurInrRate float64) *RecapStats {
	startValue := interim.startValue
	if interim.endDate.IsZero() {
		startValue = map[string]float64{}
	}

	bestByCur := map[string]*HoldingPerf{}
	worstByCur := map[string]*HoldingPerf{}
	var combinedBest, combinedWorst *HoldingPerf

	for _, line := range interim.snapshotLines {
		if line.AvgCost <= 0 || line.ClosePrice <= 0 {
			continue
		}
		pct := (line.ClosePrice - line.AvgCost) / line.AvgCost * 100
		perf := &HoldingPerf{Script: line.Script, Symbol: line.Symbol, Currency: line.Currency, PctChange: pct}
		if best := bestByCur[line.Currency]; best == nil || pct > best.PctChange {
			bestByCur[line.Currency] = perf
		}
		if worst := worstByCur[line.Currency]; worst == nil || pct < worst.PctChange {
			worstByCur[line.Currency] = perf
		}
		if combinedBest == nil || pct > combinedBest.PctChange {
			combinedBest = perf
		}
		if combinedWorst == nil || pct < combinedWorst.PctChange {
			combinedWorst = perf
		}
	}

	seen := map[string]bool{}
	for cur := range startValue {
		seen[cur] = true
	}
	for cur := range interim.endValue {
		seen[cur] = true
	}
	for cur := range interim.capitalDeployed {
		seen[cur] = true
	}
	for cur := range interim.dividendIncome {
		seen[cur] = true
	}
	for cur := range interim.realizedPnL {
		seen[cur] = true
	}
	for _, line := range interim.snapshotLines {
		seen[line.Currency] = true
	}

	stats := &RecapStats{Year: year, ByCurrency: map[string]*CurrencyRecap{}}
	var currencies []string
	for _, cur := range domain.AllCurrencies {
		if !seen[cur] {
			continue
		}
		currencies = append(currencies, cur)
		stats.ByCurrency[cur] = &CurrencyRecap{
			Currency:        cur,
			StartValue:      startValue[cur],
			EndValue:        interim.endValue[cur],
			CapitalDeployed: interim.capitalDeployed[cur],
			DividendIncome:  interim.dividendIncome[cur],
			RealizedPnL:     interim.realizedPnL[cur],
			BestPerformer:   bestByCur[cur],
			WorstPerformer:  worstByCur[cur],
			XIRR:            interim.xirr[cur],
		}
	}
	stats.Currencies = currencies

	if len(currencies) > 0 {
		combined := &CurrencyRecap{
			Currency:       "combined",
			TradeCount:     interim.tradeCount,
			NewHoldings:    interim.newHoldings,
			BestPerformer:  combinedBest,
			WorstPerformer: combinedWorst,
			XIRR:           interim.xirr["combined"],
		}
		for _, cur := range currencies {
			mul := 1.0
			if cur == domain.CurrencyEUR && eurInrRate > 0 {
				mul = eurInrRate
			}
			combined.StartValue += startValue[cur] * mul
			combined.EndValue += interim.endValue[cur] * mul
			combined.CapitalDeployed += interim.capitalDeployed[cur] * mul
			combined.DividendIncome += interim.dividendIncome[cur] * mul
			combined.RealizedPnL += interim.realizedPnL[cur] * mul
		}
		stats.ByCurrency["combined"] = combined
	}

	return stats
}
