package services

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.uber.org/zap"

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
	UnsetCompleteThrough(ctx context.Context, symbol string) error
}

// ChartHistoryFetcher returns a symbol's daily candles for a Yahoo chart range
// ("1y", "1mo"), oldest first. *PriceService implements it.
type ChartHistoryFetcher interface {
	GetHistory(ctx context.Context, symbol, rangeParam string) ([]domain.SymbolPrice, error)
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

func (s *SymbolHistoryService) ensureBackfill(ctx context.Context, symbol string) (retErr error) {
	ctx, span := tracer.Start(ctx, "SymbolHistoryService.EnsureBackfill")
	span.SetAttributes(attribute.String("symbol", symbol))
	defer endSpan(span, &retErr)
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
	prices, err := s.charts.GetHistory(fetchCtx, symbol, "1y")
	if err != nil {
		return err
	}
	if len(prices) == 0 {
		return errors.New("no history returned")
	}
	for index := range prices {
		prices[index].Source = "backfill"
	}
	if err := s.store.Upsert(ctx, prices); err != nil {
		return err
	}
	return s.store.SetCompleteThrough(ctx, symbol, prices[len(prices)-1].Date)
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
	fetched, err := s.charts.GetHistory(fetchCtx, symbol, "1mo")
	if err != nil {
		return err
	}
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
	split := splitSuspected(closesByDate(stored), closesByDate(fetched))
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
		if err := s.advance(ctx, symbol, fetched); err != nil {
			return err
		}
	}
	s.EnsureBackfill(ctx, symbol)
	return nil
}

// advance moves complete_through to the newest fetched date when the window
// overlaps known-complete history; otherwise the gap stays flagged.
func (s *SymbolHistoryService) advance(ctx context.Context, symbol string, fetched []domain.SymbolPrice) error {
	current, _, err := s.store.CompleteThrough(ctx, symbol)
	if err != nil {
		return err
	}
	dates := make([]time.Time, len(fetched))
	for index := range fetched {
		dates[index] = fetched[index].Date
	}
	if next := nextComplete(current, dates); !next.Equal(current) {
		return s.store.SetCompleteThrough(ctx, symbol, next)
	}
	return nil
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

func closesByDate(prices []domain.SymbolPrice) map[string]float64 {
	out := make(map[string]float64, len(prices))
	for _, price := range prices {
		out[price.Date.Format("2006-01-02")] = price.Close
	}
	return out
}

// parseChartHistory pairs each candle's timestamp with its close/high/low.
// The date is the exchange-local trading day (timestamp + gmtoffset). A null
// close skips the candle; a null high or low falls back to the close.
func parseChartHistory(symbol string, chart yahooChartResp) []domain.SymbolPrice {
	if len(chart.Chart.Result) == 0 {
		return nil
	}
	result := chart.Chart.Result[0]
	if len(result.Indicators.Quote) == 0 {
		return nil
	}
	quote := result.Indicators.Quote[0]
	prices := make([]domain.SymbolPrice, 0, len(result.Timestamp))
	for index, timestamp := range result.Timestamp {
		if index >= len(quote.Close) || !validPreviousClose(quote.Close[index]) {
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
		day := time.Unix(timestamp+result.Meta.GmtOffset, 0).UTC()
		prices = append(prices, domain.SymbolPrice{
			Symbol: symbol,
			Date:   time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC),
			Close:  closePrice, High: high, Low: low,
		})
	}
	return prices
}
