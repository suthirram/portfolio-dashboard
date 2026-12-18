package services

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
)

var (
	// ErrWatchlistFull is the hard cap of domain.WatchlistLimit symbols per user.
	ErrWatchlistFull = persistence.ErrWatchlistFull
	// ErrAlreadyWatched means the caller already has the symbol (409).
	ErrAlreadyWatched = errors.New("symbol is already on the watchlist")
	// ErrNotWatched means the caller does not have the symbol (404).
	ErrNotWatched = errors.New("symbol is not on the watchlist")
	// ErrUnpriceable means Yahoo has no usable price for the symbol (400).
	ErrUnpriceable = errors.New("no price available for this symbol")
)

// watchlistQuoteWorkers bounds the concurrent Yahoo quotes of one list load.
const watchlistQuoteWorkers = 5

// watchlistStore is the persistence surface WatchlistService uses.
type watchlistStore interface {
	ListByUser(ctx context.Context, userId primitive.ObjectID) ([]domain.WatchlistEntry, error)
	Exists(ctx context.Context, userId primitive.ObjectID, symbol string) (bool, error)
	Insert(ctx context.Context, entry *domain.WatchlistEntry) error
	Delete(ctx context.Context, userId primitive.ObjectID, symbol string) error
}

// holdingLister lists a user's holdings, for the held join.
type holdingLister interface {
	ListByUser(ctx context.Context, userId primitive.ObjectID) ([]domain.Holding, error)
}

// WatchlistService is a user's private list of watched symbols with live
// market data (PRD-021 / DD-021). An entry is not a holding: nothing that
// sums holdings reads it.
type WatchlistService struct {
	store    watchlistStore
	holdings holdingLister
	prices   PriceFetcher
	// valuations supplies the P/E; nil leaves every row without one.
	valuations ValuationFetcher
	logger     *zap.Logger
	now        func() time.Time
}

// NewWatchlistService wires a WatchlistService. valuations may be nil (tests,
// or a deployment without Yahoo's quoteSummary): rows then carry no P/E.
func NewWatchlistService(store watchlistStore, holdings holdingLister, prices PriceFetcher, valuations ValuationFetcher, logger *zap.Logger) *WatchlistService {
	return &WatchlistService{store: store, holdings: holdings, prices: prices, valuations: valuations, logger: logger,
		now: func() time.Time { return time.Now().UTC() }}
}

func (s *WatchlistService) log(ctx context.Context) *zap.Logger {
	return logging.FromContextOr(ctx, s.logger)
}

// List returns the caller's watchlist, oldest entry first. A symbol whose
// quote fails still lists, with price_error and no market fields.
func (s *WatchlistService) List(ctx context.Context, currentUserId primitive.ObjectID) (_ api.WatchlistList, retErr error) {
	ctx, span := tracer.Start(ctx, "WatchlistService.List")
	defer endSpan(span, &retErr)
	entries, err := s.store.ListByUser(ctx, currentUserId)
	if err != nil {
		return api.WatchlistList{}, err
	}
	holdings, err := s.holdings.ListByUser(ctx, currentUserId)
	if err != nil {
		return api.WatchlistList{}, err
	}
	items := make([]api.WatchlistItem, len(entries))
	var group sync.WaitGroup
	slots := make(chan struct{}, watchlistQuoteWorkers)
	for index := range entries {
		group.Add(1)
		slots <- struct{}{}
		go func() {
			defer group.Done()
			defer func() { <-slots }()
			items[index] = s.item(ctx, entries[index], holdings)
		}()
	}
	group.Wait()
	return api.WatchlistList{Items: items, Limit: domain.WatchlistLimit}, nil
}

// Add puts symbol on the caller's watchlist. The order matters: a duplicate is
// answered before the cap and before Yahoo, so it is a 409 even at 50 entries
// or during a Yahoo outage; the unique indexes still settle a concurrent
// duplicate or a concurrent 51st.
func (s *WatchlistService) Add(ctx context.Context, currentUserId primitive.ObjectID, symbol string) (_ api.WatchlistItem, retErr error) {
	ctx, span := tracer.Start(ctx, "WatchlistService.Add")
	defer endSpan(span, &retErr)
	symbol, err := NormalizeProfileSymbol(symbol)
	if err != nil {
		return api.WatchlistItem{}, err
	}
	exists, err := s.store.Exists(ctx, currentUserId, symbol)
	if err != nil {
		return api.WatchlistItem{}, err
	}
	if exists {
		return api.WatchlistItem{}, ErrAlreadyWatched
	}
	quote, err := s.prices.GetQuote(ctx, symbol)
	if err != nil || quote.Price <= 0 || !finite(quote.Price) {
		logger := s.log(ctx)
		logger.Info("watchlist add refused: no price", zap.String("symbol", symbol), zap.Error(err))
		return api.WatchlistItem{}, ErrUnpriceable
	}
	entry := domain.WatchlistEntry{
		UserId:        currentUserId,
		Symbol:        symbol,
		Name:          watchlistName(quote.LongName, symbol),
		CreatedAt:     s.now(),
		AddedPrice:    &quote.Price,
		AddedCurrency: quote.Currency,
	}
	if err := s.store.Insert(ctx, &entry); err != nil {
		if errors.Is(err, persistence.ErrDuplicate) {
			return api.WatchlistItem{}, ErrAlreadyWatched
		}
		return api.WatchlistItem{}, err
	}
	holdings, err := s.holdings.ListByUser(ctx, currentUserId)
	if err != nil {
		return api.WatchlistItem{}, err
	}
	return s.item(ctx, entry, holdings), nil
}

// Remove takes symbol off the caller's watchlist, freeing its place.
func (s *WatchlistService) Remove(ctx context.Context, currentUserId primitive.ObjectID, symbol string) (retErr error) {
	ctx, span := tracer.Start(ctx, "WatchlistService.Remove")
	defer endSpan(span, &retErr)
	symbol, err := NormalizeProfileSymbol(symbol)
	if err != nil {
		return ErrNotWatched
	}
	if err := s.store.Delete(ctx, currentUserId, symbol); err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return ErrNotWatched
		}
		return err
	}
	return nil
}

// item builds one row. Market fields come from the raw quote in the listing
// currency and are never converted. Held fields are in the holding's
// currency, and only the P&L price goes through holdingQuote, so it matches
// the dashboard. Change since added is raw price vs raw price and does not
// depend on holding the symbol.
func (s *WatchlistService) item(ctx context.Context, entry domain.WatchlistEntry, holdings []domain.Holding) api.WatchlistItem {
	item := api.WatchlistItem{Symbol: entry.Symbol, Name: entry.Name, AddedPrice: entry.AddedPrice}
	if entry.AddedCurrency != "" {
		item.AddedCurrency = &entry.AddedCurrency
	}
	position, held := heldPosition(holdings, entry.Symbol)
	item.Held = held
	if held {
		item.Quantity = &position.Quantity
		item.AvgCostPrice = &position.AvgCost
		item.HoldingCurrency = &position.Currency
	}
	quote, err := s.prices.GetQuote(ctx, entry.Symbol)
	if err != nil || quote.Price <= 0 || !finite(quote.Price) {
		logger := s.log(ctx)
		logger.Warn("watchlist quote failed", zap.String("symbol", entry.Symbol), zap.Error(err))
		failed := true
		item.PriceError = &failed
		return item
	}
	item.Currency = &quote.Currency
	item.Price = &quote.Price
	item.PreviousClose = quote.PreviousClosePrice
	item.DayChangePct = dayChangePct(quote.Price, quote.PreviousClosePrice)
	item.DayHigh, item.DayLow = quote.DayHigh, quote.DayLow
	item.FiftyTwoWeekHigh, item.FiftyTwoWeekLow = quote.FiftyTwoWeekHigh, quote.FiftyTwoWeekLow
	item.ChangeSinceAddedPct = changeSinceAdded(quote.Price, quote.Currency, entry.AddedPrice, entry.AddedCurrency)
	item.Pe = s.trailingPE(ctx, entry.Symbol, quote.InstrumentType)
	if held {
		item.UnrealisedPnlPct = s.heldPnlPct(ctx, entry.Symbol, position)
	}
	return item
}

// trailingPE is the symbol's P/E, or nil. Only equities have one, so a fund
// or ETF (by the quote's instrument type) never costs a Yahoo call; an unknown
// type is asked. A failed or rate-limited lookup is simply no P/E: the row
// still lists with its price.
func (s *WatchlistService) trailingPE(ctx context.Context, symbol, instrumentType string) *float64 {
	if s.valuations == nil || (instrumentType != "" && instrumentType != "EQUITY") {
		return nil
	}
	valuation, err := s.valuations.LookupValuation(ctx, symbol)
	if err != nil || valuation.Unavailable {
		return nil
	}
	return valuation.TrailingPE
}

// heldPnlPct prices the position the way the dashboard does (a USD quote on a
// EUR holding converts at the live rate). A price still in another currency
// than the holding's, or a failed conversion, gives no figure rather than a
// wrong one.
func (s *WatchlistService) heldPnlPct(ctx context.Context, symbol string, position HeldPosition) *float64 {
	quote, err := holdingQuote(ctx, s.prices, domain.Holding{Symbol: symbol, Currency: position.Currency})
	if err != nil {
		logger := s.log(ctx)
		logger.Warn("watchlist held price failed", zap.String("symbol", symbol), zap.Error(err))
		return nil
	}
	if quote.Currency != position.Currency {
		return nil
	}
	return pnlPct(quote.Price, position.AvgCost)
}

// watchlistName is Yahoo's long name, else the symbol, so a name is never empty.
func watchlistName(longName, symbol string) string {
	if name := strings.TrimSpace(longName); name != "" {
		return name
	}
	return symbol
}
