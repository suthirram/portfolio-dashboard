package services

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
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
	// ErrWatchlistUnavailable means the unique indexes that enforce the cap are
	// not in place, so writes are refused (503) rather than accepted uncapped.
	ErrWatchlistUnavailable = errors.New("watchlist storage is not ready")
)

// watchlistQuoteWorkers bounds the concurrent Yahoo quotes of one list load.
const watchlistQuoteWorkers = 5

// watchlistListBudget bounds one list load's quote enrichment. It sits inside
// the server's 30 s write timeout, so a slow quote provider costs the rows it
// has not answered (price_error), never the whole response.
const watchlistListBudget = 20 * time.Second

// watchlistPEBudget bounds the optional P/E lookups of one load. They run
// after the prices are in hand, so a slow quoteSummary can only cost P/E
// cells, never a price row (DD-021 §8); 20 s + 5 s stays inside the 30 s
// write timeout.
const watchlistPEBudget = 5 * time.Second

// watchlistStore is the persistence surface WatchlistService uses.
type watchlistStore interface {
	ListByUser(ctx context.Context, userId primitive.ObjectID) ([]domain.WatchlistEntry, error)
	Exists(ctx context.Context, userId primitive.ObjectID, symbol string) (bool, error)
	Insert(ctx context.Context, entry *domain.WatchlistEntry) error
	Delete(ctx context.Context, userId primitive.ObjectID, symbol string) error
	VerifyIndexes(ctx context.Context) error
}

// historyBackfiller loads a symbol's shared price history when it needs it.
type historyBackfiller interface {
	EnsureBackfill(ctx context.Context, symbol string)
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
	// valuations supplies the P/E and P/B; nil leaves every row without them.
	valuations ValuationFetcher
	logger     *zap.Logger
	now        func() time.Time
	// listBudget is watchlistListBudget; a field so tests can shorten it.
	listBudget time.Duration
	peBudget   time.Duration
	// indexesReady latches once VerifyIndexes passes.
	indexesReady atomic.Bool
	// history backfills a newly watched symbol's price history; nil skips it.
	history historyBackfiller
	// priceHistory is the stored daily history (nil: Yahoo's 52-week range).
	priceHistory priceHistoryReader
}

// SetHistory attaches the shared symbol-history service (DD-021 §3.2).
func (s *WatchlistService) SetHistory(history historyBackfiller) { s.history = history }

// NewWatchlistService wires a WatchlistService. valuations may be nil (tests,
// or a deployment without Yahoo's quoteSummary): rows then carry no P/E.
func NewWatchlistService(store watchlistStore, holdings holdingLister, prices PriceFetcher, valuations ValuationFetcher, logger *zap.Logger) *WatchlistService {
	return &WatchlistService{store: store, holdings: holdings, prices: prices, valuations: valuations, logger: logger,
		now: func() time.Time { return time.Now().UTC() }, listBudget: watchlistListBudget, peBudget: watchlistPEBudget}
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
	return api.WatchlistList{Items: s.enrich(ctx, entries, holdings), Limit: domain.WatchlistLimit}, nil
}

// enrich builds every row within listBudget. A row whose quote has not
// finished by then lists with price_error, and the rows that did finish are
// kept: the caller always gets a response.
func (s *WatchlistService) enrich(ctx context.Context, entries []domain.WatchlistEntry, holdings []domain.Holding) []api.WatchlistItem {
	budgetCtx, cancel := context.WithTimeout(ctx, s.listBudget)
	defer cancel()
	items := make([]api.WatchlistItem, len(entries))
	filled := make([]bool, len(entries))
	instrumentTypes := make([]string, len(entries))
	var mu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		var group sync.WaitGroup
		slots := make(chan struct{}, watchlistQuoteWorkers)
		for index := range entries {
			if budgetCtx.Err() != nil {
				break
			}
			group.Add(1)
			slots <- struct{}{}
			go func() {
				defer group.Done()
				defer func() { <-slots }()
				row, instrumentType := s.item(budgetCtx, entries[index], holdings)
				mu.Lock()
				defer mu.Unlock()
				// After the deadline the response is gone; do not overwrite
				// the unpriced fallback it was built from.
				if budgetCtx.Err() == nil {
					items[index], filled[index], instrumentTypes[index] = row, true, instrumentType
				}
			}()
		}
		group.Wait()
	}()
	select {
	case <-done:
	case <-budgetCtx.Done():
	}
	mu.Lock()
	for index := range items {
		if !filled[index] {
			items[index] = s.unpriced(entries[index], holdings)
		}
	}
	pricesComplete := budgetCtx.Err() == nil
	mu.Unlock()
	if pricesComplete {
		s.fillPE(ctx, items, instrumentTypes, &mu)
	}
	return items
}

// fillPE adds the P/E to priced rows. It runs once every price is final,
// under its own short budget. A lookup that has not
// answered by then leaves its cell blank; the row keeps its price.
func (s *WatchlistService) fillPE(ctx context.Context, items []api.WatchlistItem, instrumentTypes []string, mu *sync.Mutex) {
	peCtx, cancel := context.WithTimeout(ctx, s.peBudget)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		var group sync.WaitGroup
		slots := make(chan struct{}, watchlistQuoteWorkers)
		for index := range items {
			if items[index].PriceError != nil || peCtx.Err() != nil {
				continue
			}
			group.Add(1)
			slots <- struct{}{}
			go func() {
				defer group.Done()
				defer func() { <-slots }()
				valuation := s.valuation(peCtx, items[index].Symbol, instrumentTypes[index])
				mu.Lock()
				defer mu.Unlock()
				if peCtx.Err() == nil {
					items[index].Pe, items[index].Pb = valuation.TrailingPE, valuation.PriceToBook
				}
			}()
		}
		group.Wait()
	}()
	select {
	case <-done:
	case <-peCtx.Done():
	}
	// Late answers must not write once the rows are handed back.
	mu.Lock()
	cancel()
	mu.Unlock()
}

// Add puts symbol on the caller's watchlist. The order matters: a duplicate is
// answered before the cap and before Yahoo, so it is a 409 even at 50 entries
// or during a Yahoo outage; the unique indexes still settle a concurrent
// duplicate or a concurrent 51st.
func (s *WatchlistService) Add(ctx context.Context, currentUserId primitive.ObjectID, symbol string) (_ api.WatchlistItem, retErr error) {
	ctx, span := tracer.Start(ctx, "WatchlistService.Add")
	defer endSpan(span, &retErr)
	if err := s.requireIndexes(ctx); err != nil {
		return api.WatchlistItem{}, err
	}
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
	// Every read the 201 needs happens before the insert: a failure after it
	// would report an error for a committed add, and the retry would get 409.
	holdings, err := s.holdings.ListByUser(ctx, currentUserId)
	if err != nil {
		return api.WatchlistItem{}, err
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
	// A failed backfill is logged inside and never fails the add: the next
	// daily run retries it.
	if s.history != nil {
		s.history.EnsureBackfill(ctx, symbol)
	}
	row, instrumentType := s.item(ctx, entry, holdings)
	peCtx, cancel := context.WithTimeout(ctx, s.peBudget)
	defer cancel()
	valuation := s.valuation(peCtx, entry.Symbol, instrumentType)
	row.Pe, row.Pb = valuation.TrailingPE, valuation.PriceToBook
	return row, nil
}

// requireIndexes refuses writes until both unique indexes exist: they are the
// only thing enforcing the cap (EnsureIndexes can fail at startup and the
// server still boots). Success latches; a failure is rechecked next call, so
// running `migrate` heals it without a restart.
func (s *WatchlistService) requireIndexes(ctx context.Context) error {
	if s.indexesReady.Load() {
		return nil
	}
	if err := s.store.VerifyIndexes(ctx); err != nil {
		logger := s.log(ctx)
		logger.Error("watchlist writes refused: unique indexes missing", zap.Error(err))
		return ErrWatchlistUnavailable
	}
	s.indexesReady.Store(true)
	return nil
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
func (s *WatchlistService) item(ctx context.Context, entry domain.WatchlistEntry, holdings []domain.Holding) (api.WatchlistItem, string) {
	item, position, held := baseItem(entry, holdings)
	quote, err := s.prices.GetQuote(ctx, entry.Symbol)
	if err != nil || quote.Price <= 0 || !finite(quote.Price) {
		logger := s.log(ctx)
		logger.Warn("watchlist quote failed", zap.String("symbol", entry.Symbol), zap.Error(err))
		failed := true
		item.PriceError = &failed
		return item, ""
	}
	item.Currency = &quote.Currency
	item.Price = &quote.Price
	item.PreviousClose = quote.PreviousClosePrice
	item.DayChangePct = dayChangePct(quote.Price, quote.PreviousClosePrice)
	item.DayHigh, item.DayLow = quote.DayHigh, quote.DayLow
	item.FiftyTwoWeekHigh, item.FiftyTwoWeekLow = quote.FiftyTwoWeekHigh, quote.FiftyTwoWeekLow
	if high, low, ok := s.storedRange(ctx, entry.Symbol, quote); ok {
		item.FiftyTwoWeekHigh, item.FiftyTwoWeekLow = &high, &low
	}
	item.ChangeSinceAddedPct = changeSinceAdded(quote.Price, quote.Currency, entry.AddedPrice, entry.AddedCurrency)
	if held {
		item.UnrealisedPnlPct = s.heldPnlPct(ctx, entry.Symbol, position)
	}
	// The P/E is filled separately (fillPE, Add) under its own budget, so a slow
	// quoteSummary can never hold a price row back.
	return item, quote.InstrumentType
}

// valuation is the symbol's P/E and P/B; either may be nil. Only equities
// have them, so a fund or ETF (by the quote's instrument type) never costs a
// Yahoo call; an unknown type is asked. A failed or rate-limited lookup is
// simply no P/E or P/B: the row still lists with its price.
func (s *WatchlistService) valuation(ctx context.Context, symbol, instrumentType string) Valuation {
	if s.valuations == nil || (instrumentType != "" && instrumentType != "EQUITY") {
		return Valuation{Symbol: symbol}
	}
	valuation, err := s.valuations.LookupValuation(ctx, symbol)
	if err != nil || valuation.Unavailable {
		return Valuation{Symbol: symbol}
	}
	return valuation
}

// baseItem is a row without any market data: the entry's own fields and the
// held position.
func baseItem(entry domain.WatchlistEntry, holdings []domain.Holding) (item api.WatchlistItem, position HeldPosition, held bool) {
	item = api.WatchlistItem{Symbol: entry.Symbol, Name: entry.Name, AddedPrice: entry.AddedPrice}
	if entry.AddedCurrency != "" {
		item.AddedCurrency = &entry.AddedCurrency
	}
	position, held = heldPosition(holdings, entry.Symbol)
	item.Held = held
	if held {
		item.Quantity = &position.Quantity
		item.AvgCostPrice = &position.AvgCost
		item.HoldingCurrency = &position.Currency
	}
	return item, position, held
}

// unpriced is a row whose quote did not arrive in time.
func (s *WatchlistService) unpriced(entry domain.WatchlistEntry, holdings []domain.Holding) api.WatchlistItem {
	item, _, _ := baseItem(entry, holdings)
	failed := true
	item.PriceError = &failed
	return item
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
