// Package controllers implements the strict OpenAPI server interface.
// Controllers translate between HTTP transport (echo.Context, cookies,
// request/response wrappers) and the per-domain services in
// portfolio-dashboard/internal/services — they own no business logic of
// their own beyond auth-context reads and api↔service marshalling.
package controllers

import (
	"context"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/mongo"
	"gorm.io/gorm"

	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

// Controller implements api.StrictServerInterface. Business logic lives on
// the per-domain services; the controller owns HTTP/authz concerns only.
type Controller struct {
	store        *persistence.Store
	priceService services.PriceFetcher
	profiles     services.ProfileFetcher
	holdings     *services.HoldingsService
	transactions *services.TransactionsService
	portfolio    *services.PortfolioService
	stockXirr    *services.StockXirrService
	history      *services.HistoryService
	overall      *services.OverallService
	fxRefetch    *services.OverallRefetch
	dividends    *services.DividendsService
	tradeImport  *services.TradeImportService
	gold         *services.GoldService // nil when Postgres is not configured (DD-003 §1) — gold routes answer 503
	recap        *services.RecapService
	logos        *services.LogoService
	watchlist    *services.WatchlistService
	logger       *zap.Logger
	cookieSecure bool
}

// AttachGold wires the Postgres-backed gold store and service onto the
// controller. A nil db is a no-op: the gold field stays nil and every
// gold route answers 503 while the rest of the app serves normally.
func (h *Controller) AttachGold(db *gorm.DB) {
	if db == nil {
		return
	}
	h.store.AttachGold(db)
	h.gold = services.NewGoldService(h.store.Gold, h.store.Holdings, h.priceService, h.log())
}

// New builds a Controller with the default PriceService and
// CompanyProfileService. cookieSecure controls whether the session cookie is
// emitted with Secure + SameSite=None (cross-origin prod) or with
// SameSite=Lax (local dev). Sourced from Config.CookieSecure; do not derive
// from the request scheme.
func New(db *mongo.Database, logger *zap.Logger, cookieSecure bool) *Controller {
	return NewWithProfiles(db, logger, cookieSecure, services.NewCompanyProfileService(logger))
}

// NewWithProfiles is New with the profile fetcher supplied. HTTP-level tests
// pass nil so they never contact Yahoo; holdings are then saved unclassified.
func NewWithProfiles(db *mongo.Database, logger *zap.Logger, cookieSecure bool, profiles services.ProfileFetcher) *Controller {
	store := persistence.New(db)
	store.AttachOverall()
	return newWithDeps(store, services.NewPriceService(logger, services.NewMfapiClient(logger)), profiles, logger, cookieSecure)
}

// newWithDeps assembles the per-domain services around a pre-built store,
// price service and profile fetcher. Used by New and by tests that supply an
// in-memory mock store or stub fetchers; a nil profiles leaves new holdings
// unclassified.
func newWithDeps(store *persistence.Store, priceService services.PriceFetcher, profiles services.ProfileFetcher, logger *zap.Logger, cookieSecure bool) *Controller {
	recomputer := services.NewSnapshotRecomputer(store.Holdings, store.Transactions, store.Snapshots, logger)
	// PriceService also serves daily closes; a test fake without them
	// leaves past days flagged on a re-fetch.
	closer, _ := priceService.(services.DailyCloser)
	// The profile service also serves P/E; a test fake without it leaves
	// watchlist rows without one.
	valuations, _ := profiles.(services.ValuationFetcher)
	watchlist := services.NewWatchlistService(store.Watchlist, store.Holdings, priceService, valuations, logger)
	// A price fetcher without chart history (a test fake) leaves the shared
	// history out; adds still work.
	if charts, ok := priceService.(services.ChartHistoryFetcher); ok {
		watchlist.SetHistory(services.NewSymbolHistoryService(store.SymbolPrices, charts, store.Watchlist, logger))
	}
	watchlist.SetPriceHistory(store.SymbolPrices)
	return &Controller{
		store:        store,
		priceService: priceService,
		profiles:     profiles,
		holdings:     services.NewHoldingsService(store.Holdings, store.Transactions, profiles, priceService, logger),
		transactions: services.NewTransactionsService(store.Transactions, store.Holdings, recomputer, logger),
		portfolio:    services.NewPortfolioService(store.Holdings, store.Snapshots, priceService, logger),
		stockXirr:    services.NewStockXirrService(store.Holdings, store.Transactions, priceService, logger),
		history:      services.NewHistoryService(store.Snapshots, logger),
		overall:      services.NewOverallService(store.Overall, logger),
		fxRefetch:    services.NewOverallRefetch(store.Overall, store.Snapshots, priceService, closer, logger),
		dividends:    services.NewDividendsService(store.Transactions, store.Holdings, store, logger),
		tradeImport:  services.NewTradeImportService(store.Transactions, store.Holdings, store, recomputer, logger),
		recap:        services.NewRecapService(store, logger),
		logos:        services.NewLogoService(store.Companies, store.Media, store.Holdings, store.Watchlist, store, logger),
		watchlist:    watchlist,
		logger:       logger,
		cookieSecure: cookieSecure,
	}
}

// GoldAvailable reports whether the Postgres-backed gold store is attached;
// httpserver's goldGate turns false into a 503 on every gold route.
func (h *Controller) GoldAvailable() bool { return h.gold != nil }

// CookieSecure reports the configured session-cookie hardening.
func (h *Controller) CookieSecure() bool { return h.cookieSecure }

func (h *Controller) log() *zap.Logger {
	if h.logger == nil {
		return zap.NewNop()
	}
	return h.logger
}

// reqLog returns the per-request logger stashed on ctx by the RequestLogger
// middleware (carrying request_id). Falls back to the controller-scoped logger
// for unit tests that bypass the HTTP stack.
func (h *Controller) reqLog(ctx context.Context) *zap.Logger {
	if l, ok := logging.FromContext(ctx); ok {
		return l
	}
	return h.log()
}
