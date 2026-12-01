package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
)

// navFetcher is satisfied by PriceService when mfapi is wired in.
// A type assertion on PriceFetcher lets tests stay stub-simple.
type navFetcher interface {
	GetNavForDate(ctx context.Context, holding domain.Holding, date time.Time) (float64, bool, error)
}

// SnapshotService builds and persists daily portfolio snapshots
// (PRD-002 / DD-002). It composes the holding store with a PriceFetcher
// the same way PortfolioService does, so the snapshot job benefits from
// the existing 5-minute Yahoo price cache.
type SnapshotService struct {
	holdings  *persistence.HoldingStore
	snapshots *persistence.SnapshotStore
	users     *persistence.UserStore
	prices    PriceFetcher
	logger    *zap.Logger
	// Overall, when set (production wiring), makes Run resolve the day's
	// EUR→INR rate and hand it to the store for portfolio_overall (PD-059).
	Overall *persistence.OverallStore
	// Closes supplies a past day's EUR→INR close for `snapshot --date`.
	Closes DailyCloser
	// Now lets tests inject a deterministic clock without dragging in
	// a time interface.
	Now func() time.Time
}

// NewSnapshotService wires a SnapshotService.
func NewSnapshotService(
	holdings *persistence.HoldingStore,
	snapshots *persistence.SnapshotStore,
	users *persistence.UserStore,
	prices PriceFetcher,
	logger *zap.Logger,
) *SnapshotService {
	return &SnapshotService{
		holdings:  holdings,
		snapshots: snapshots,
		users:     users,
		prices:    prices,
		logger:    logger,
		Now:       func() time.Time { return time.Now().UTC() },
	}
}

func (s *SnapshotService) log(ctx context.Context) *zap.Logger {
	return logging.FromContextOr(ctx, s.logger)
}

// CurrencyOf maps a holding to its snapshot bucket key. Holding.Currency
// is the sole deciding factor: the monetary amount
// (StocksOwned × AvgCostPrice) is denominated in that field, so it — not
// the listing exchange — determines the bucket. Returns ("unknown", false)
// when the currency can't be classified; the caller logs and excludes it.
//
// PR7 design-review (2026-06-16) moved bucketing from region to currency.
// A prod-cron bug then surfaced: an NYSE holding typed with Currency=INR
// (the user paid in rupees for a US-listed security) was bucketed to USD
// because Exchange beat Currency. Exchange is no longer consulted at all.
//
// Rules:
//   - Holding.Currency = INR | EUR → that bucket.
//   - Currency blank → INR (the Holding.Currency default).
//   - Anything else (incl. legacy USD) → "unknown", excluded and logged.
func CurrencyOf(h domain.Holding) (string, bool) {
	switch strings.ToUpper(h.Currency) {
	case domain.CurrencyINR, domain.CurrencyEUR:
		return strings.ToUpper(h.Currency), true
	case "":
		return domain.CurrencyINR, true
	}
	return "unknown", false
}

// storedLines finds a holding's line in a stored snapshot by symbol and
// currency bucket. One symbol can be held in both EUR and INR, and
// holdingQuote converts each holding's close into its own currency, so a
// symbol-only lookup would hand one bucket the other's close.
type storedLines struct {
	byKey map[string]domain.HoldingSnapshot
	// legacy holds lines from a bucket no longer in use (old USD rows) by
	// symbol, only when the symbol has exactly one line in the snapshot.
	legacy map[string]domain.HoldingSnapshot
}

func storedLineKey(symbol, currency string) string { return symbol + "|" + currency }

func newStoredLines(lines []domain.HoldingSnapshot) storedLines {
	index := storedLines{byKey: make(map[string]domain.HoldingSnapshot, len(lines)), legacy: map[string]domain.HoldingSnapshot{}}
	linesPerSymbol := map[string]int{}
	for _, line := range lines {
		index.byKey[storedLineKey(line.Symbol, line.Currency)] = line
		linesPerSymbol[line.Symbol]++
	}
	for _, line := range lines {
		if !slices.Contains(domain.AllCurrencies, line.Currency) && linesPerSymbol[line.Symbol] == 1 {
			index.legacy[line.Symbol] = line
		}
	}
	return index
}

// find returns the line for symbol in currency, or the symbol's sole legacy
// line, whose close predates per-currency buckets.
func (index storedLines) find(symbol, currency string) (domain.HoldingSnapshot, bool) {
	if line, ok := index.byKey[storedLineKey(symbol, currency)]; ok {
		return line, true
	}
	line, ok := index.legacy[symbol]
	return line, ok
}

// BuildSnapshot computes the (user, date) snapshot for userId.
//
// On a trading day the position is marked to the live current price
// (PriceService.GetPrice — same source as the dashboard). On a weekend the
// market is closed, so instead of fetching a non-session price we re-value the
// CURRENT positions at the prior snapshot's stored per-stock price (carried
// forward with its original PriceDate). A symbol with no prior line — e.g.
// bought over the weekend — falls back to the live price. A per-symbol price
// error or zero degrades that symbol to current == 0 (worthless, matching the
// dashboard) and is logged. An empty portfolio still produces a row with all
// canonical regions at zero, so the chart starts the day the user signed up
// (PRD-002 §6).
func (s *SnapshotService) BuildSnapshot(ctx context.Context, userId primitive.ObjectID, date time.Time) (domain.PortfolioSnapshot, error) {
	holdings, err := s.holdings.ListByUser(ctx, userId)
	if err != nil {
		return domain.PortfolioSnapshot{}, fmt.Errorf("list holdings: %w", err)
	}

	logger := s.log(ctx)

	// On a weekend, load the most recent prior snapshot once and re-use its
	// per-stock prices rather than fetching a closed-market quote.
	weekend := isWeekend(date)
	prior := newStoredLines(nil)
	if weekend {
		prev, perr := s.snapshots.LatestBefore(ctx, userId, date)
		switch {
		case perr == nil:
			prior = newStoredLines(prev.Lines)
			logger.Info("snapshot: weekend; re-valuing current positions at prior close",
				zap.String("user_id", userId.Hex()),
				zap.String("date", date.UTC().Format("2006-01-02")),
				zap.String("prior_date", prev.Date.UTC().Format("2006-01-02")),
			)
		case errors.Is(perr, persistence.ErrNotFound):
			// No prior row to carry from (first-ever snapshot lands on a
			// weekend): fall through to live pricing for every holding.
		default:
			return domain.PortfolioSnapshot{}, fmt.Errorf("weekend prior snapshot: %w", perr)
		}
	}

	lines := make([]domain.HoldingSnapshot, 0, len(holdings))
	for _, holding := range holdings {
		cur, ok := CurrencyOf(holding)
		if !ok {
			logger.Warn("snapshot: holding has unknown currency; excluded",
				zap.String("script", holding.Script),
				zap.String("exchange", holding.Exchange),
				zap.String("currency", holding.Currency),
			)
			continue
		}
		invested := holding.StocksOwned * holding.AvgCostPrice
		price, priceCur, priceDate := s.priceFor(ctx, logger, userId, holding, cur, date, prior)
		current := 0.0
		if price > 0 {
			current = holding.StocksOwned * price
		}
		logger.Info("snapshot: holding valued",
			zap.String("user_id", userId.Hex()),
			zap.String("script", holding.Script),
			zap.String("symbol", holding.Symbol),
			zap.String("exchange", holding.Exchange),
			zap.String("holding_currency", holding.Currency),
			zap.String("bucket", cur),
			zap.String("price_currency", priceCur),
			zap.String("price_date", priceDate),
			zap.Bool("weekend", weekend),
			zap.Float64("quantity", holding.StocksOwned),
			zap.Float64("avg_cost_price", holding.AvgCostPrice),
			zap.Float64("price", price),
			zap.Float64("invested_value", invested),
			zap.Float64("current_value", current),
		)
		lines = append(lines, domain.HoldingSnapshot{
			Symbol:     holding.Symbol,
			Script:     holding.Script,
			Currency:   cur,
			Quantity:   holding.StocksOwned,
			AvgCost:    holding.AvgCostPrice,
			ClosePrice: price,
			PriceDate:  priceDate,
			Invested:   round(invested),
			Current:    round(current),
		})
	}

	buckets := domain.BucketsFromLines(lines)
	for cur, rs := range buckets {
		logger.Info("snapshot: bucket total",
			zap.String("user_id", userId.Hex()),
			zap.String("bucket", cur),
			zap.Float64("invested", rs.Invested),
			zap.Float64("current", rs.Current),
		)
	}

	return domain.PortfolioSnapshot{
		UserID: userId,
		Date:   domain.UTCDate(date),
		// Currency on the document is the "display anchor" — kept as
		// INR for backwards-compatibility with PR4-era docs. The actual
		// per-bucket amounts live in their native currency under Regions.
		Currency: "INR",
		Buckets:  buckets,
		Lines:    lines,
	}, nil
}

// priceFor returns the price to value one holding at, its currency, and the
// trading date the price belongs to. On a weekend it re-uses the prior
// snapshot's stored price for the symbol (carried forward with its original
// PriceDate, including a 0 — a worthless holding stays worthless). Otherwise —
// a trading day, or a weekend symbol with no prior line — it reads the live
// current price. A fetch error or non-positive quote returns price 0 (the
// holding is valued as worthless, matching the dashboard) and is logged.
func (s *SnapshotService) priceFor(
	ctx context.Context,
	logger *zap.Logger,
	userId primitive.ObjectID,
	holding domain.Holding,
	bucket string,
	date time.Time,
	prior storedLines,
) (price float64, currency, priceDate string) {
	if pl, ok := prior.find(holding.Symbol, bucket); ok {
		// Weekend carry-forward: current position re-valued at the prior
		// stored price. PriceDate keeps the trading day that price belonged to.
		return pl.ClosePrice, holding.Currency, pl.PriceDate
	}

	dateStr := date.UTC().Format("2006-01-02")
	quote, perr := holdingQuote(ctx, s.prices, holding)
	p, cur := quote.Price, quote.Currency
	switch {
	case perr != nil:
		logger.Warn("snapshot: price fetch failed; assuming current price 0",
			zap.String("user_id", userId.Hex()),
			zap.String("script", holding.Script),
			zap.String("symbol", holding.Symbol),
			zap.Error(perr),
		)
		return 0, cur, dateStr
	case p <= 0:
		// Zero quote with no error — try mfapi for Indian MF holdings before
		// giving up, since Yahoo NAV data can lag by several days.
		if nav, ok := s.mfNavForDate(ctx, logger, holding, date); ok {
			return nav, cur, dateStr
		}
		logger.Warn("snapshot: zero price with no error; assuming current price 0",
			zap.String("user_id", userId.Hex()),
			zap.String("script", holding.Script),
			zap.String("symbol", holding.Symbol),
		)
		return 0, cur, dateStr
	default:
		return p, cur, dateStr
	}
}

// mfNavForDate tries mfapi for the holding's NAV on date.
// Returns (nav, true) on success, (0, false) when unavailable or not applicable.
func (s *SnapshotService) mfNavForDate(ctx context.Context, logger *zap.Logger, holding domain.Holding, date time.Time) (float64, bool) {
	nf, ok := s.prices.(navFetcher)
	if !ok || holding.SchemeCode == nil {
		return 0, false
	}
	nav, found, err := nf.GetNavForDate(ctx, holding, date)
	if err != nil {
		logger.Warn("snapshot: mfapi NAV fetch failed",
			zap.String("symbol", holding.Symbol),
			zap.Error(err),
		)
		return 0, false
	}
	return nav, found
}

// isWeekend reports whether the snapshot date falls on a Saturday or Sunday
// (UTC). This iteration accounts for weekends only, not exchange holidays.
func isWeekend(t time.Time) bool {
	wd := t.UTC().Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

// rateSources is what a run knows about the day's EUR→INR rate. Live is
// today's quote, fetched only when the run is for the current trading day.
// Historical is the requested day's close, fetched only when the run is for
// a past day (`snapshot --date`), so a past row never gets today's quote.
type rateSources struct {
	Live       *float64
	Historical *domain.FxRate
}

// pickRate is the rate a snapshot day is converted with (DD-015 §2.4):
//  1. a rate already stored for the day and not flagged is kept, so a
//     re-run never overwrites a good rate;
//  2. a weekday with a live quote (current day) or a historical close
//     (past day) uses it;
//  3. otherwise the prior day's rate is carried with its own fx_date —
//     flagged when a weekday's fetch failed, inheriting the prior flag on a
//     weekend;
//  4. with nothing to carry the rate is unknown and flagged, never guessed.
func pickRate(date time.Time, sources rateSources, existing, prior *domain.OverallDay) domain.FxRate {
	if existing != nil && existing.EurInr != nil && !existing.FxCarried {
		return domain.FxRate{EurInr: existing.EurInr, FxDate: existing.FxDate}
	}
	weekend := isWeekend(date)
	if !weekend && sources.Live != nil {
		return domain.FxRate{EurInr: sources.Live, FxDate: domain.UTCDate(date).Format("2006-01-02")}
	}
	if sources.Historical != nil && sources.Historical.EurInr != nil {
		return *sources.Historical
	}
	if prior != nil && prior.EurInr != nil {
		return domain.FxRate{EurInr: prior.EurInr, FxDate: prior.FxDate, Carried: prior.FxCarried || !weekend}
	}
	return domain.FxRate{Carried: true}
}

// isCurrentDay reports whether date is the trading day a run at s.Now()
// records under the job's 08:00 IST cut-over (SnapshotTradingDay). Only that
// day may use the live quote; any earlier day — including yesterday once the
// cut-over has passed — uses its historical close.
func (s *SnapshotService) isCurrentDay(date time.Time) bool {
	return domain.UTCDate(date).Equal(SnapshotTradingDay(s.Now()))
}

// rateSourcesFor fetches the run's rate once: today's live quote for the
// current day, or the requested day's historical close for a past day.
// A failed fetch leaves the source nil (logged) and the rate carries.
func (s *SnapshotService) rateSourcesFor(ctx context.Context, logger *zap.Logger, date time.Time) rateSources {
	if s.Overall == nil || isWeekend(date) {
		return rateSources{}
	}
	if s.isCurrentDay(date) {
		rate, _, err := s.prices.GetPrice(ctx, eurInrSymbol)
		if err != nil || rate <= 0 {
			logger.Warn("snapshot: EUR→INR fetch failed; carrying the prior rate", zap.Float64("rate", rate), zap.Error(err))
			return rateSources{}
		}
		return rateSources{Live: &rate}
	}
	if s.Closes == nil {
		return rateSources{}
	}
	day := domain.UTCDate(date)
	closes, err := s.Closes.GetDailyCloses(ctx, eurInrSymbol, day.AddDate(0, 0, -7), day)
	if err != nil {
		logger.Warn("snapshot: historical EUR→INR fetch failed; carrying the prior rate", zap.Error(err))
		return rateSources{}
	}
	historical := rateOn(sortedDays(closes), closes, day.Format("2006-01-02"))
	return rateSources{Historical: &historical}
}

// rateFor resolves one user's rate for date from the day's stored document,
// the run's sources and the prior day for carry-forward. A day that already
// has a good stored rate keeps it without reading the prior day.
func (s *SnapshotService) rateFor(ctx context.Context, userId primitive.ObjectID, date time.Time, sources rateSources) (domain.FxRate, error) {
	var existing, prior *domain.OverallDay
	stored, err := s.Overall.Get(ctx, userId, date)
	switch {
	case err == nil:
		existing = &stored
		if stored.EurInr != nil && !stored.FxCarried {
			return pickRate(date, sources, existing, nil), nil
		}
	case !errors.Is(err, persistence.ErrNotFound):
		return domain.FxRate{}, err
	}
	previous, err := s.Overall.LatestBefore(ctx, userId, date)
	switch {
	case err == nil:
		prior = &previous
	case !errors.Is(err, persistence.ErrNotFound):
		return domain.FxRate{}, err
	}
	return pickRate(date, sources, existing, prior), nil
}

// fxFor is the rate handed to the store with a user's snapshot, or nil. The
// snapshot itself never depends on it: when the overall days cannot be read
// the failure is logged and nil is returned, so the snapshot is still written
// and the store only re-values that day at the rate it already holds — it
// can never overwrite a good stored rate.
func (s *SnapshotService) fxFor(ctx context.Context, logger *zap.Logger, userId primitive.ObjectID, date time.Time, sources rateSources) *domain.FxRate {
	if s.Overall == nil {
		return nil
	}
	rate, err := s.rateFor(ctx, userId, date, sources)
	if err != nil {
		logger.Warn("snapshot: overall rate lookup failed; snapshot written without a new rate",
			zap.String("user_id", userId.Hex()), zap.Error(err))
		return nil
	}
	return &rate
}

// RunOptions configures a snapshot run. Zero-value RunOptions = now (UTC),
// every non-disabled user, persist for real. The cron entry point
// (cmd/snapshot) passes yesterday, not now — see that command for why.
type RunOptions struct {
	Date   time.Time          // zero value = now (UTC); cron passes yesterday
	UserID primitive.ObjectID // optional: restrict to one user
	DryRun bool               // when true, no Upsert is called
}

// RunReport summarises a Run. UserErrors maps user-id hex → error message;
// the run continues past a single user's failure (DD-002 §3.4).
type RunReport struct {
	Date       time.Time
	Total      int
	Succeeded  int
	UserErrors map[string]string
}

// HasErrors reports whether the run hit any user-level failure.
func (r RunReport) HasErrors() bool { return len(r.UserErrors) > 0 }

// Run executes the snapshot job for the configured user set on the
// configured date.
func (s *SnapshotService) Run(ctx context.Context, opts RunOptions) (RunReport, error) {
	if opts.Date.IsZero() {
		opts.Date = s.Now()
	}
	date := domain.UTCDate(opts.Date)
	users, err := s.activeUsers(ctx, opts.UserID)
	if err != nil {
		return RunReport{Date: date}, err
	}

	logger := s.log(ctx)
	report := RunReport{Date: date, Total: len(users), UserErrors: map[string]string{}}
	sources := s.rateSourcesFor(ctx, logger, date)
	for _, u := range users {
		// Bail early on parent ctx cancellation rather than continue
		// recording per-user failures that are really one cancellation
		// in disguise. Surfaces a single ctx error to the caller.
		if err := ctx.Err(); err != nil {
			return report, err
		}
		snap, err := s.BuildSnapshot(ctx, u.ID, date)
		if err != nil {
			report.UserErrors[u.ID.Hex()] = err.Error()
			logger.Error("snapshot build failed",
				zap.String("user_id", u.ID.Hex()),
				zap.Error(err),
			)
			continue
		}
		snap.Fx = s.fxFor(ctx, logger, u.ID, date, sources)
		if opts.DryRun {
			report.Succeeded++
			continue
		}
		if err := s.snapshots.Upsert(ctx, snap); err != nil {
			report.UserErrors[u.ID.Hex()] = err.Error()
			logger.Error("snapshot upsert failed",
				zap.String("user_id", u.ID.Hex()),
				zap.Error(err),
			)
			continue
		}
		report.Succeeded++
	}
	return report, nil
}

// activeUsers returns the user set the run should iterate. When restrict
// is non-zero, only that user is returned (still filtered for disabled).
func (s *SnapshotService) activeUsers(ctx context.Context, restrict primitive.ObjectID) ([]domain.User, error) {
	if !restrict.IsZero() {
		u, err := s.users.FindByID(ctx, restrict)
		if err != nil {
			if errors.Is(err, persistence.ErrNotFound) {
				return nil, fmt.Errorf("user %s not found", restrict.Hex())
			}
			return nil, err
		}
		if u.Disabled {
			return nil, nil
		}
		return []domain.User{*u}, nil
	}
	// Non-disabled users only (PRD-002 §8). Sort by _id so a mid-run
	// restart resumes deterministically; the upsert is idempotent so a
	// re-run of already-snapshotted users is a no-op (DD-002 §3.1).
	return s.users.List(ctx,
		bson.M{"disabled": bson.M{"$ne": true}},
		bson.D{{Key: "_id", Value: 1}},
	)
}
