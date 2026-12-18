package services

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
)

const (
	// usdEurSymbol is Yahoo's USD-per-EUR pair; a US listing held in EUR is
	// valued at price / close, the daily counterpart of the live USD→EUR rate
	// used by holdingQuote.
	usdEurSymbol = "EURUSD=X"
	// maxCarryDays bounds how long a stock's last close is carried over a
	// weekend or holiday. A longer gap means the series ended (delisted) and
	// the day is treated as unpriced instead of valued at a stale close.
	maxCarryDays = 7
	// seriesLeadDays fetches closes before the first day so day one can
	// carry a prior close.
	seriesLeadDays = 10
)

// HistoryBackfill writes the daily snapshots a user never had — for example
// a ledger imported from a CSV long after the trades happened. For every
// calendar day in the window it replays the user's ledger as of that day
// (the same replay SnapshotRecomputer uses for backdated edits) and values
// each position at the Yahoo daily close. Only the target user is read or
// written; days that already have a row are never touched.
type HistoryBackfill struct {
	holdings   *persistence.HoldingStore
	txns       *persistence.TransactionStore
	snapshots  *persistence.SnapshotStore
	closer     DailyCloser
	recomputer *SnapshotRecomputer
	logger     *zap.Logger
	Now        func() time.Time
}

// NewHistoryBackfill wires a HistoryBackfill.
func NewHistoryBackfill(
	holdings *persistence.HoldingStore,
	txns *persistence.TransactionStore,
	snapshots *persistence.SnapshotStore,
	closer DailyCloser,
	logger *zap.Logger,
) *HistoryBackfill {
	return &HistoryBackfill{
		holdings:   holdings,
		txns:       txns,
		snapshots:  snapshots,
		closer:     closer,
		recomputer: NewSnapshotRecomputer(holdings, txns, snapshots, logger),
		logger:     logger,
		Now:        func() time.Time { return time.Now().UTC() },
	}
}

func (b *HistoryBackfill) log() *zap.Logger {
	if b.logger != nil {
		return b.logger
	}
	return zap.NewNop()
}

// HistoryBackfillOptions selects the window and mode. To zero means the day
// before the user's earliest existing row (yesterday when there is none).
// Aliases maps a holding's symbol to the Yahoo ticker whose closes price it,
// for a symbol Yahoo no longer serves (e.g. SANWARIA.BO → SANWARIA.NS).
type HistoryBackfillOptions struct {
	From    time.Time
	To      time.Time
	Aliases map[string]string
	DryRun  bool
}

// BackfillFallback is how often one symbol could not be priced from Yahoo.
// AvgCostDays are valued at average cost (current == invested);
// StoredCloseDays use the nearest non-zero close the user's own rows hold.
type BackfillFallback struct {
	AvgCostDays     int
	StoredCloseDays int
	FirstDay        string
	LastDay         string
}

// HistoryBackfillReport is the outcome. A dry run fills it with exactly the
// rows a real run would write.
type HistoryBackfillReport struct {
	From            time.Time
	To              time.Time
	Days            int // calendar days in the window
	SkippedExisting int // days that already have a row, left alone
	SkippedEmpty    int // days with no position yet
	ToWrite         int
	Written         int
	Fallbacks       map[string]*BackfillFallback
	FailedSymbols   []string // Yahoo fetch failed; priced by fallback only
}

// closeSeries is one Yahoo daily-close series in the holding's own currency.
type closeSeries struct {
	days   []string
	closes map[string]float64
}

func newCloseSeries(closes map[string]float64) closeSeries {
	return closeSeries{days: sortedDays(closes), closes: closes}
}

// on is the close on date, else the last close within maxCarryDays before it.
func (series closeSeries) on(date string) (price float64, day string, ok bool) {
	price, day, ok = closeOn(series.days, series.closes, date)
	if !ok || price <= 0 {
		return 0, "", false
	}
	gap, err := daysBetween(day, date)
	if err != nil || gap > maxCarryDays {
		return 0, "", false
	}
	return price, day, true
}

func daysBetween(from, to string) (int, error) {
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return 0, err
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return 0, err
	}
	return int(end.Sub(start).Hours() / 24), nil
}

// storedClose is a non-zero close the user's own rows already hold.
type storedClose struct {
	price     float64
	priceDate string
}

// isUsListing reports whether symbol is a plain US ticker, whose Yahoo quote is
// in USD. Any exchange suffix (.NS, .BO, .SG, ...) means a local-currency quote.
func isUsListing(symbol string) bool {
	return !strings.Contains(symbol, ".")
}

// RunUser backfills one user's history over the window. Yahoo is read once
// per symbol; rows are written oldest first so an interrupted run can be
// repeated (finished days are skipped as existing).
func (b *HistoryBackfill) RunUser(ctx context.Context, userId primitive.ObjectID, opts HistoryBackfillOptions) (_ HistoryBackfillReport, retErr error) {
	ctx, span := tracer.Start(ctx, "HistoryBackfill.RunUser")
	defer endSpan(span, &retErr)
	logger := b.log()
	report := HistoryBackfillReport{Fallbacks: map[string]*BackfillFallback{}}

	if userId.IsZero() {
		return report, fmt.Errorf("history backfill: user id required")
	}
	if opts.From.IsZero() {
		return report, fmt.Errorf("history backfill: from date required")
	}
	today := domain.UTCDate(b.Now())
	existing, err := b.snapshots.List(ctx, userId, time.Time{}, today)
	if err != nil {
		return report, err
	}
	from := domain.UTCDate(opts.From)
	to := domain.UTCDate(opts.To)
	if opts.To.IsZero() {
		to = today.AddDate(0, 0, -1)
		if len(existing) > 0 {
			to = domain.UTCDate(existing[len(existing)-1].Date).AddDate(0, 0, -1) // List is newest first
		}
	}
	report.From, report.To = from, to
	if to.Before(from) {
		return report, nil
	}

	holdings, err := b.holdings.ListByUser(ctx, userId)
	if err != nil {
		return report, err
	}
	allTxns, err := b.txns.ListByUser(ctx, userId)
	if err != nil {
		return report, err
	}
	byHolding := make(map[primitive.ObjectID][]domain.Transaction, len(holdings))
	for _, txn := range allTxns {
		byHolding[txn.HoldingID] = append(byHolding[txn.HoldingID], txn)
	}

	series, failed := b.fetchSeries(ctx, logger, holdings, opts.Aliases, from, to)
	report.FailedSymbols = failed

	rows := b.buildRows(userId, holdings, byHolding, series, storedCloses(existing), existingDays(existing), from, to, &report)
	report.ToWrite = len(rows)
	if opts.DryRun {
		return report, nil
	}
	for _, row := range rows {
		if err := b.snapshots.Upsert(ctx, row); err != nil {
			return report, fmt.Errorf("write %s: %w", row.Date.Format("2006-01-02"), err)
		}
		report.Written++
	}
	return report, nil
}

// fetchSeries downloads each distinct Yahoo source symbol once and converts it
// to the holding's currency. A symbol Yahoo cannot serve is reported and left
// out; its days fall back. Keyed by storedLineKey(symbol, currency).
func (b *HistoryBackfill) fetchSeries(
	ctx context.Context,
	logger *zap.Logger,
	holdings []domain.Holding,
	aliases map[string]string,
	from, to time.Time,
) (map[string]closeSeries, []string) {
	fetchFrom := from.AddDate(0, 0, -seriesLeadDays)
	raw := map[string]map[string]float64{}
	var failed []string
	fetch := func(symbol string) map[string]float64 {
		if closes, done := raw[symbol]; done {
			return closes
		}
		closes, err := b.closer.GetDailyCloses(ctx, symbol, fetchFrom, to)
		if err != nil {
			logger.Warn("history backfill: yahoo closes unavailable", zap.String("symbol", symbol), zap.Error(err))
			failed = append(failed, symbol)
			closes = nil
		}
		raw[symbol] = closes
		return closes
	}

	var usdToEur *closeSeries
	series := map[string]closeSeries{}
	for _, holding := range holdings {
		currency, ok := CurrencyOf(holding)
		if !ok {
			continue
		}
		source := holding.Symbol
		if alias, aliased := aliases[holding.Symbol]; aliased {
			source = alias
		}
		closes := fetch(source)
		if len(closes) == 0 {
			continue
		}
		if currency == domain.CurrencyEUR && isUsListing(source) {
			if usdToEur == nil {
				eurUsd := newCloseSeries(fetch(usdEurSymbol))
				usdToEur = &eurUsd
			}
			closes = divideBySeries(closes, *usdToEur)
		}
		series[storedLineKey(holding.Symbol, currency)] = newCloseSeries(closes)
	}
	return series, failed
}

// divideBySeries converts USD closes to EUR by dividing by that day's USD-per-
// EUR close (carried over non-trading days). A day with no rate is dropped
// rather than left in the wrong currency.
func divideBySeries(closes map[string]float64, eurUsd closeSeries) map[string]float64 {
	converted := make(map[string]float64, len(closes))
	for day, price := range closes {
		rate, _, ok := eurUsd.on(day)
		if !ok {
			continue
		}
		converted[day] = price / rate
	}
	return converted
}

// existingDays is the set of days the user already has a row for.
func existingDays(rows []domain.PortfolioSnapshot) map[string]bool {
	days := make(map[string]bool, len(rows))
	for _, row := range rows {
		days[domain.UTCDate(row.Date).Format("2006-01-02")] = true
	}
	return days
}

// storedCloses is, per symbol and currency, the non-zero close on the user's
// earliest existing row that has one — the nearest real price to the window.
func storedCloses(rows []domain.PortfolioSnapshot) map[string]storedClose {
	stored := map[string]storedClose{}
	for _, row := range slices.Backward(rows) { // oldest first
		for _, line := range row.Lines {
			key := storedLineKey(line.Symbol, line.Currency)
			if _, found := stored[key]; found || line.ClosePrice <= 0 {
				continue
			}
			priceDate := line.PriceDate
			if priceDate == "" {
				priceDate = domain.UTCDate(row.Date).Format("2006-01-02")
			}
			stored[key] = storedClose{price: line.ClosePrice, priceDate: priceDate}
		}
	}
	return stored
}

// buildRows replays the ledger for every day in [from, to] and returns the
// rows to write, oldest first. It reads nothing and writes nothing, so it is
// the unit under test. Per holding and day the close is, in order: the Yahoo
// series (carried over non-trading days), the user's nearest stored close,
// then average cost (no line, which linesAsOf values at cost).
func (b *HistoryBackfill) buildRows(
	userId primitive.ObjectID,
	holdings []domain.Holding,
	byHolding map[primitive.ObjectID][]domain.Transaction,
	series map[string]closeSeries,
	stored map[string]storedClose,
	skipDays map[string]bool,
	from, to time.Time,
	report *HistoryBackfillReport,
) []domain.PortfolioSnapshot {
	var rows []domain.PortfolioSnapshot
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		report.Days++
		dayKey := day.Format("2006-01-02")
		if skipDays[dayKey] {
			report.SkippedExisting++
			continue
		}
		priced := b.pricedLines(holdings, series, stored, dayKey)
		lines := b.recomputer.linesAsOf(holdings, byHolding, domain.PortfolioSnapshot{Date: day, Lines: priced})
		held := lines[:0]
		for _, line := range lines {
			if line.Quantity > 0 {
				held = append(held, line)
			}
		}
		if len(held) == 0 {
			report.SkippedEmpty++
			continue
		}
		for _, line := range held {
			recordFallback(report, line, dayKey, stored)
		}
		rows = append(rows, domain.PortfolioSnapshot{
			UserID:   userId,
			Date:     day,
			Currency: "INR",
			Buckets:  domain.BucketsFromLines(held),
			Lines:    held,
		})
	}
	return rows
}

// pricedLines is the per-holding close for one day, as the stored lines
// linesAsOf reads. A holding with no close is omitted so it is valued at cost.
func (b *HistoryBackfill) pricedLines(
	holdings []domain.Holding,
	series map[string]closeSeries,
	stored map[string]storedClose,
	dayKey string,
) []domain.HoldingSnapshot {
	priced := make([]domain.HoldingSnapshot, 0, len(holdings))
	for _, holding := range holdings {
		currency, ok := CurrencyOf(holding)
		if !ok {
			continue
		}
		key := storedLineKey(holding.Symbol, currency)
		if price, priceDate, found := series[key].on(dayKey); found {
			priced = append(priced, domain.HoldingSnapshot{Symbol: holding.Symbol, Currency: currency, ClosePrice: price, PriceDate: priceDate})
			continue
		}
		if fallback, found := stored[key]; found {
			priced = append(priced, domain.HoldingSnapshot{Symbol: holding.Symbol, Currency: currency, ClosePrice: fallback.price, PriceDate: fallback.priceDate})
		}
	}
	return priced
}

// recordFallback counts a line that Yahoo did not price. A Yahoo-priced line
// carries a PriceDate within maxCarryDays of its day; a stored-close line
// carries the stored row's date, which is later than the window.
func recordFallback(report *HistoryBackfillReport, line domain.HoldingSnapshot, dayKey string, stored map[string]storedClose) {
	usedStored := false
	if fallback, found := stored[storedLineKey(line.Symbol, line.Currency)]; found {
		usedStored = line.PriceDate == fallback.priceDate && line.ClosePrice == fallback.price
	}
	avgCost := line.PriceDate == ""
	if !usedStored && !avgCost {
		return
	}
	use := report.Fallbacks[line.Symbol]
	if use == nil {
		use = &BackfillFallback{FirstDay: dayKey}
		report.Fallbacks[line.Symbol] = use
	}
	use.LastDay = dayKey
	if usedStored {
		use.StoredCloseDays++
		return
	}
	use.AvgCostDays++
}

// FallbackSymbols is the report's fallback symbols in name order.
func (report HistoryBackfillReport) FallbackSymbols() []string {
	symbols := make([]string, 0, len(report.Fallbacks))
	for symbol := range report.Fallbacks {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)
	return symbols
}
