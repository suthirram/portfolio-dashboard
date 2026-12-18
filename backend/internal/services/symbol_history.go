package services

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
)

// splitTolerance is the relative close difference above which a stored close
// and a freshly fetched (split-adjusted) one are a corporate action, not
// rounding. Yahoo's close is not dividend-adjusted, so nothing smaller moves.
const splitTolerance = 0.01

// symbolHistoryWorkers bounds the concurrent Yahoo fetches of one daily run.
const symbolHistoryWorkers = 5

// symbolHistoryFetchTimeout bounds one symbol's history fetch.
const symbolHistoryFetchTimeout = 10 * time.Second

// symbolPriceStore is the persistence surface SymbolHistoryService uses.
type symbolPriceStore interface {
	Upsert(ctx context.Context, prices []domain.SymbolPrice) error
	Range(ctx context.Context, symbol string, from, to time.Time) ([]domain.SymbolPrice, error)
	CompleteThrough(ctx context.Context, symbol string) (time.Time, bool, error)
	SetCompleteThrough(ctx context.Context, symbol string, date time.Time) error
	AdvanceCompleteThrough(ctx context.Context, symbol string, from, to time.Time) (bool, error)
	UnsetCompleteThrough(ctx context.Context, symbol string) error
}

// ChartHistory is one chart fetch: the usable candles, oldest first, and the
// trading days Yahoo listed without a close. A skipped day is kept so the
// completeness marker is never advanced across a day we hold no row for.
type ChartHistory struct {
	Prices  []domain.SymbolPrice
	Skipped []time.Time
}

// ChartHistoryFetcher returns a symbol's daily candles for a Yahoo chart range
// ("1y", "1mo"). *PriceService implements it.
type ChartHistoryFetcher interface {
	GetHistory(ctx context.Context, symbol, rangeParam string) (ChartHistory, error)
}

// watchedSymbolLister lists the distinct symbols anyone watches.
type watchedSymbolLister interface {
	WatchedSymbols(ctx context.Context) ([]persistence.SymbolCount, error)
}

// SymbolHistoryReport summarises one AppendToday run.
type SymbolHistoryReport struct {
	Symbols int
	Failed  int
	// DryRun is true when nothing was fetched or written.
	DryRun bool
}

// SymbolHistoryService keeps the shared per-symbol daily history of watched
// symbols (PRD-021 / DD-021 §3.2). It never reads or writes user snapshots.
type SymbolHistoryService struct {
	store   symbolPriceStore
	charts  ChartHistoryFetcher
	watched watchedSymbolLister
	logger  *zap.Logger
	now     func() time.Time
	// flights collapses concurrent backfills of one symbol in this process.
	flights singleflight.Group
}

// NewSymbolHistoryService wires a SymbolHistoryService.
func NewSymbolHistoryService(store symbolPriceStore, charts ChartHistoryFetcher, watched watchedSymbolLister, logger *zap.Logger) *SymbolHistoryService {
	return &SymbolHistoryService{store: store, charts: charts, watched: watched, logger: logger,
		now: func() time.Time { return time.Now().UTC() }}
}

func (s *SymbolHistoryService) log(ctx context.Context) *zap.Logger {
	return logging.FromContextOr(ctx, s.logger)
}

// EnsureBackfill loads a year of history for symbol when it needs repair
// (first watch, a gap left while nobody watched, a split). Failures are logged
// and swallowed: the caller (an add, the daily job) never fails because of it,
// and complete_through stays where it was, which is the persisted
// repair-needed state the next run retries.
func (s *SymbolHistoryService) EnsureBackfill(ctx context.Context, symbol string) {
	if err := s.ensureBackfill(ctx, symbol); err != nil {
		logger := s.log(ctx)
		logger.Warn("symbol history backfill failed", zap.String("symbol", symbol), zap.Error(err))
	}
}

// ensureBackfill is the backfill with its error. Two callers racing on one
// symbol share a single fetch; across processes the repeat is harmless (the
// upsert is idempotent) and only costs a request.
func (s *SymbolHistoryService) ensureBackfill(ctx context.Context, symbol string) (retErr error) {
	ctx, span := tracer.Start(ctx, "SymbolHistoryService.EnsureBackfill")
	span.SetAttributes(attribute.String("symbol", symbol))
	defer endSpan(span, &retErr)
	_, err, _ := s.flights.Do("backfill:"+symbol, func() (any, error) {
		return nil, s.backfill(ctx, symbol)
	})
	return err
}

func (s *SymbolHistoryService) backfill(ctx context.Context, symbol string) error {
	completeThrough, _, err := s.store.CompleteThrough(ctx, symbol)
	if err != nil {
		return err
	}
	today := domain.UTCDate(s.now())
	if !needsRepair(completeThrough, today) {
		return nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, symbolHistoryFetchTimeout)
	defer cancel()
	history, err := s.charts.GetHistory(fetchCtx, symbol, "1y")
	if err != nil {
		return err
	}
	prices := history.Prices
	if len(prices) == 0 {
		return errors.New("no history returned")
	}
	for index := range prices {
		prices[index].Source = "backfill"
	}
	if err := s.store.Upsert(ctx, prices); err != nil {
		return err
	}
	cutoff, hasGap, err := s.gapCutoff(ctx, symbol, history.Skipped, false)
	if err != nil {
		return err
	}
	// The marker stops before the first day we hold no candle for, so a day
	// Yahoo listed without a close is never certified as complete.
	var through time.Time
	for _, price := range prices {
		if (!hasGap || price.Date.Before(cutoff)) && price.Date.After(through) {
			through = price.Date
		}
	}
	if through.IsZero() {
		return errors.New("history has a gap before its first candle")
	}
	return s.store.SetCompleteThrough(ctx, symbol, through)
}

// gapCutoff is the earliest skipped day that is not covered; ok is false when
// every skipped day is covered (or there are none). A stored row covers a
// skipped day only when trustStored is set: the daily advance may trust rows
// already stored under a valid marker, but a repair (backfill) may not, since
// during a split or currency repair a stored row can still be on the old
// scale and existing says nothing about its scale.
func (s *SymbolHistoryService) gapCutoff(ctx context.Context, symbol string, skipped []time.Time, trustStored bool) (time.Time, bool, error) {
	if len(skipped) == 0 {
		return time.Time{}, false, nil
	}
	if !trustStored {
		earliest := skipped[0]
		for _, date := range skipped {
			if date.Before(earliest) {
				earliest = date
			}
		}
		return earliest, true, nil
	}
	first, last := skipped[0], skipped[0]
	for _, date := range skipped {
		if date.Before(first) {
			first = date
		}
		if date.After(last) {
			last = date
		}
	}
	stored, err := s.store.Range(ctx, symbol, first, last)
	if err != nil {
		return time.Time{}, false, err
	}
	have := make(map[string]bool, len(stored))
	for _, price := range stored {
		have[price.Date.Format("2006-01-02")] = true
	}
	var cutoff time.Time
	for _, date := range skipped {
		if !have[date.Format("2006-01-02")] && (cutoff.IsZero() || date.Before(cutoff)) {
			cutoff = date
		}
	}
	return cutoff, !cutoff.IsZero(), nil
}

// AppendToday stores the recent candles of every watched symbol (one chart
// fetch each, 5 at a time) and retries any pending repair. One symbol failing
// is logged and counted, never fatal. With dryRun nothing is fetched or
// written: the flag promises no MongoDB writes.
func (s *SymbolHistoryService) AppendToday(ctx context.Context, dryRun bool) (_ SymbolHistoryReport, retErr error) {
	ctx, span := tracer.Start(ctx, "SymbolHistoryService.AppendToday")
	defer endSpan(span, &retErr)
	watched, err := s.watched.WatchedSymbols(ctx)
	if err != nil {
		return SymbolHistoryReport{}, err
	}
	report := SymbolHistoryReport{Symbols: len(watched), DryRun: dryRun}
	if dryRun {
		return report, nil
	}
	var mu sync.Mutex
	var group sync.WaitGroup
	slots := make(chan struct{}, symbolHistoryWorkers)
	for _, entry := range watched {
		group.Add(1)
		slots <- struct{}{}
		go func() {
			defer group.Done()
			defer func() { <-slots }()
			if err := s.appendOne(ctx, entry.Symbol); err != nil {
				logger := s.log(ctx)
				logger.Warn("symbol history append failed", zap.String("symbol", entry.Symbol), zap.Error(err))
				mu.Lock()
				report.Failed++
				mu.Unlock()
			}
		}()
	}
	group.Wait()
	return report, nil
}

// appendOne stores symbol's last month of candles, flags a split, advances
// complete_through when the window proves it contiguous, and runs any
// pending repair.
func (s *SymbolHistoryService) appendOne(ctx context.Context, symbol string) error {
	fetchCtx, cancel := context.WithTimeout(ctx, symbolHistoryFetchTimeout)
	defer cancel()
	history, err := s.charts.GetHistory(fetchCtx, symbol, "1mo")
	if err != nil {
		return err
	}
	fetched := history.Prices
	if len(fetched) == 0 {
		return errors.New("no candles returned")
	}
	for index := range fetched {
		fetched[index].Source = "job"
	}
	stored, err := s.store.Range(ctx, symbol, fetched[0].Date, fetched[len(fetched)-1].Date)
	if err != nil {
		return err
	}
	// A close on another scale (split) or in another currency (relisting) means
	// the stored rows no longer match the fetched series.
	split := splitSuspected(closesByDate(stored), closesByDate(fetched)) || currencyChanged(stored, fetched)
	if split {
		// Flag the repair BEFORE any stored candle is overwritten: if the job
		// dies after the upsert, the old marker would otherwise survive, the
		// overlap would match on the next run and no split would be seen, so
		// older rows would stay on the pre-split scale for good.
		if err := s.store.UnsetCompleteThrough(ctx, symbol); err != nil {
			return err
		}
	}
	// Every candle, not only the latest: a session an earlier run missed is
	// filled by this window.
	if err := s.store.Upsert(ctx, fetched); err != nil {
		return err
	}
	if !split {
		if err := s.advance(ctx, symbol, fetched, history.Skipped); err != nil {
			return err
		}
	}
	// A failed repair counts against this symbol in the job report.
	return s.ensureBackfill(ctx, symbol)
}

// advance moves complete_through to the newest fetched date when the window
// overlaps known-complete history; otherwise the gap stays flagged.
func (s *SymbolHistoryService) advance(ctx context.Context, symbol string, fetched []domain.SymbolPrice, skipped []time.Time) error {
	current, _, err := s.store.CompleteThrough(ctx, symbol)
	if err != nil {
		return err
	}
	cutoff, hasGap, err := s.gapCutoff(ctx, symbol, skipped, true)
	if err != nil {
		return err
	}
	dates := make([]time.Time, 0, len(fetched))
	for index := range fetched {
		if !hasGap || fetched[index].Date.Before(cutoff) {
			dates = append(dates, fetched[index].Date)
		}
	}
	next := nextComplete(current, dates)
	if next.Equal(current) {
		return nil
	}
	// Conditional on the date just read: if another run flagged a split or
	// moved the marker meanwhile, this stale advance is dropped.
	_, err = s.store.AdvanceCompleteThrough(ctx, symbol, current, next)
	return err
}

// nextComplete is the new complete_through after a window of candles was
// stored. A zero current is unset: nothing is known complete until a backfill
// succeeds, so it stays unset. A window starting after current may miss a
// session in between, so current is kept; otherwise the window overlaps
// known-complete history and the newest date wins (never moving backward).
// There is no calendar tolerance: Yahoo's own consecutive candles prove
// contiguity, so holidays need no special case and a skipped weekday cannot
// be accepted.
func nextComplete(current time.Time, fetched []time.Time) time.Time {
	if current.IsZero() || len(fetched) == 0 {
		return current
	}
	earliest, newest := fetched[0], fetched[0]
	for _, date := range fetched {
		if date.Before(earliest) {
			earliest = date
		}
		if date.After(newest) {
			newest = date
		}
	}
	if earliest.After(current) || !newest.After(current) {
		return current
	}
	return newest
}

// needsRepair: complete_through is unset or more than SymbolRepairStaleDays
// before today.
func needsRepair(completeThrough, today time.Time) bool {
	if completeThrough.IsZero() {
		return true
	}
	return today.Sub(completeThrough) > time.Duration(domain.SymbolRepairStaleDays)*24*time.Hour
}

// isCovered: no repair needed and enough rows in the trailing year that the
// local 52-week range can replace Yahoo's.
func isCovered(completeThrough time.Time, rowsInWindow int, today time.Time) bool {
	return !needsRepair(completeThrough, today) && rowsInWindow >= domain.SymbolCoverageMinRows
}

// splitSuspected: some date present in both sets has closes more than
// splitTolerance apart. No overlapping dates is no evidence.
func splitSuspected(stored, fetched map[string]float64) bool {
	for date, storedClose := range stored {
		fetchedClose, ok := fetched[date]
		if !ok || storedClose <= 0 {
			continue
		}
		if math.Abs(fetchedClose-storedClose)/storedClose > splitTolerance {
			return true
		}
	}
	return false
}

// currencyChanged: a stored row and a fetched candle for the same day carry
// different non-empty currencies. Rows ingested before currencies were kept
// have none and never trigger it.
func currencyChanged(stored, fetched []domain.SymbolPrice) bool {
	byDate := make(map[string]string, len(fetched))
	for _, price := range fetched {
		byDate[price.Date.Format("2006-01-02")] = price.Currency
	}
	for _, price := range stored {
		if price.Currency == "" {
			continue
		}
		if now := byDate[price.Date.Format("2006-01-02")]; now != "" && now != price.Currency {
			return true
		}
	}
	return false
}

func closesByDate(prices []domain.SymbolPrice) map[string]float64 {
	out := make(map[string]float64, len(prices))
	for _, price := range prices {
		out[price.Date.Format("2006-01-02")] = price.Close
	}
	return out
}

// parseChartHistory pairs each candle's timestamp with its close/high/low.
// The date is the exchange-local trading day (timestamp + gmtoffset). A null
// close skips the candle but the day is returned in Skipped; a null high or
// low falls back to the close. Every candle carries the chart's currency.
func parseChartHistory(symbol string, chart yahooChartResp) ChartHistory {
	if len(chart.Chart.Result) == 0 {
		return ChartHistory{}
	}
	result := chart.Chart.Result[0]
	if len(result.Indicators.Quote) == 0 {
		return ChartHistory{}
	}
	quote := result.Indicators.Quote[0]
	history := ChartHistory{Prices: make([]domain.SymbolPrice, 0, len(result.Timestamp))}
	for index, timestamp := range result.Timestamp {
		local := time.Unix(timestamp+result.Meta.GmtOffset, 0).UTC()
		date := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		if index >= len(quote.Close) || !validPreviousClose(quote.Close[index]) {
			history.Skipped = append(history.Skipped, date)
			continue
		}
		closePrice := *quote.Close[index]
		high, low := closePrice, closePrice
		if index < len(quote.High) && validPreviousClose(quote.High[index]) {
			high = *quote.High[index]
		}
		if index < len(quote.Low) && validPreviousClose(quote.Low[index]) {
			low = *quote.Low[index]
		}
		history.Prices = append(history.Prices, domain.SymbolPrice{
			Symbol: symbol, Date: date, Currency: result.Meta.Currency,
			Close: closePrice, High: high, Low: low,
		})
	}
	return history
}
