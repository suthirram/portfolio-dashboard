package services

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
)

// memoryWatchlist is an in-memory watchlistStore that mimics the real one's
// contract: owner-scoped, one entry per symbol, ErrWatchlistFull at the cap.
type memoryWatchlist struct {
	entries []domain.WatchlistEntry
	// indexErr, when set, is what VerifyIndexes reports (a missing index).
	indexErr error
}

func (m *memoryWatchlist) VerifyIndexes(context.Context) error { return m.indexErr }

func (m *memoryWatchlist) ListByUser(_ context.Context, userId primitive.ObjectID) ([]domain.WatchlistEntry, error) {
	var out []domain.WatchlistEntry
	for _, entry := range m.entries {
		if entry.UserId == userId {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (m *memoryWatchlist) Exists(ctx context.Context, userId primitive.ObjectID, symbol string) (bool, error) {
	list, _ := m.ListByUser(ctx, userId)
	for _, entry := range list {
		if entry.Symbol == symbol {
			return true, nil
		}
	}
	return false, nil
}

func (m *memoryWatchlist) Insert(ctx context.Context, entry *domain.WatchlistEntry) error {
	list, _ := m.ListByUser(ctx, entry.UserId)
	if len(list) >= domain.WatchlistLimit {
		return persistence.ErrWatchlistFull
	}
	m.entries = append(m.entries, *entry)
	return nil
}

func (m *memoryWatchlist) Delete(_ context.Context, userId primitive.ObjectID, symbol string) error {
	for index, entry := range m.entries {
		if entry.UserId == userId && entry.Symbol == symbol {
			m.entries = append(m.entries[:index], m.entries[index+1:]...)
			return nil
		}
	}
	return persistence.ErrNotFound
}

type fixedHoldings []domain.Holding

func (f fixedHoldings) ListByUser(context.Context, primitive.ObjectID) ([]domain.Holding, error) {
	return f, nil
}

// watchlistPrices answers per-symbol quotes; a symbol without one fails.
type watchlistPrices struct {
	quotes map[string]Quote
	rates  map[string]float64
}

func (p *watchlistPrices) GetPrice(ctx context.Context, symbol string) (float64, string, error) {
	quote, err := p.GetQuote(ctx, symbol)
	return quote.Price, quote.Currency, err
}

func (p *watchlistPrices) GetQuote(_ context.Context, symbol string) (Quote, error) {
	quote, ok := p.quotes[symbol]
	if !ok {
		return Quote{}, fmt.Errorf("no quote for %s", symbol)
	}
	return quote, nil
}

func (p *watchlistPrices) GetForexRate(_ context.Context, from, to string) (float64, error) {
	rate, ok := p.rates[from+"/"+to]
	if !ok {
		return 0, fmt.Errorf("no rate %s/%s", from, to)
	}
	return rate, nil
}

func newWatchlistTest(prices *watchlistPrices, holdings ...domain.Holding) (*WatchlistService, *memoryWatchlist) {
	store := &memoryWatchlist{}
	return NewWatchlistService(store, fixedHoldings(holdings), prices, nil, zap.NewNop()), store
}

func TestWatchlistAdd_StoresNameAndBaselineFromTheQuote(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{
		"TCS.NS": {Price: 2540, Currency: "INR", LongName: "Tata Consultancy Services Limited"},
		"NONAME": {Price: 10, Currency: "USD"},
	}}
	service, store := newWatchlistTest(prices)
	userId := primitive.NewObjectID()

	// Test warms the quote cache, then Add reads it: the stored name must be
	// the long name, and the symbol itself when Yahoo has none.
	if _, err := prices.GetQuote(context.Background(), "tcs.ns"); err == nil {
		t.Fatal("setup: lowercase symbol must not match the stub")
	}
	item, err := service.Add(context.Background(), userId, " tcs.ns ")
	if err != nil {
		t.Fatal(err)
	}
	if item.Symbol != "TCS.NS" || item.Name != "Tata Consultancy Services Limited" {
		t.Errorf("item = %+v, want normalised symbol and long name", item)
	}
	if _, err := service.Add(context.Background(), userId, "NONAME"); err != nil {
		t.Fatal(err)
	}
	if got := store.entries[0]; got.AddedPrice == nil || *got.AddedPrice != 2540 || got.AddedCurrency != "INR" {
		t.Errorf("stored baseline = %v %q, want 2540 INR", got.AddedPrice, got.AddedCurrency)
	}
	if store.entries[1].Name != "NONAME" {
		t.Errorf("name without a long name = %q, want the symbol", store.entries[1].Name)
	}
}

func TestWatchlistAdd_RefusesUnpriceableAndInvalidSymbols(t *testing.T) {
	service, store := newWatchlistTest(&watchlistPrices{})
	userId := primitive.NewObjectID()
	if _, err := service.Add(context.Background(), userId, "NOPE.NS"); !errors.Is(err, ErrUnpriceable) {
		t.Errorf("unpriceable add = %v, want ErrUnpriceable", err)
	}
	if _, err := service.Add(context.Background(), userId, "a b/c"); !errors.Is(err, ErrInvalidSymbol) {
		t.Errorf("invalid add = %v, want ErrInvalidSymbol", err)
	}
	if len(store.entries) != 0 {
		t.Errorf("refused adds stored %d entries", len(store.entries))
	}
}

// A duplicate answers 409 before the cap and before Yahoo: at 50 entries and
// while the price source is down.
func TestWatchlistAdd_DuplicateWinsOverCapAndYahooOutage(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{}}
	for index := range domain.WatchlistLimit {
		prices.quotes[fmt.Sprintf("SYM%d", index)] = Quote{Price: 10, Currency: "USD"}
	}
	service, _ := newWatchlistTest(prices)
	userId := primitive.NewObjectID()
	for index := range domain.WatchlistLimit {
		if _, err := service.Add(context.Background(), userId, fmt.Sprintf("SYM%d", index)); err != nil {
			t.Fatalf("add %d: %v", index, err)
		}
	}
	prices.quotes = map[string]Quote{} // Yahoo is now down for everything

	if _, err := service.Add(context.Background(), userId, "sym7"); !errors.Is(err, ErrAlreadyWatched) {
		t.Errorf("duplicate at 50 entries during an outage = %v, want ErrAlreadyWatched", err)
	}
}

func TestWatchlistAdd_FiftyFirstIsRefusedAndNotStored(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"EXTRA": {Price: 5, Currency: "USD"}}}
	for index := range domain.WatchlistLimit {
		prices.quotes[fmt.Sprintf("SYM%d", index)] = Quote{Price: 10, Currency: "USD"}
	}
	service, store := newWatchlistTest(prices)
	userId := primitive.NewObjectID()
	for index := range domain.WatchlistLimit {
		if _, err := service.Add(context.Background(), userId, fmt.Sprintf("SYM%d", index)); err != nil {
			t.Fatalf("add %d: %v", index, err)
		}
	}
	if _, err := service.Add(context.Background(), userId, "EXTRA"); !errors.Is(err, ErrWatchlistFull) {
		t.Fatalf("51st add = %v, want ErrWatchlistFull", err)
	}
	if len(store.entries) != domain.WatchlistLimit {
		t.Errorf("stored %d entries, want %d", len(store.entries), domain.WatchlistLimit)
	}
	// Removing one makes room: nothing is evicted automatically.
	if err := service.Remove(context.Background(), userId, "SYM3"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Add(context.Background(), userId, "EXTRA"); err != nil {
		t.Errorf("add after a remove = %v, want success", err)
	}
}

func TestWatchlistList_OnlyTheCallersRows(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 1, Currency: "INR"}, "AAPL": {Price: 2, Currency: "USD"}}}
	service, _ := newWatchlistTest(prices)
	alice, bob := primitive.NewObjectID(), primitive.NewObjectID()
	if _, err := service.Add(context.Background(), alice, "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Add(context.Background(), bob, "AAPL"); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(context.Background(), alice)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Symbol != "TCS.NS" || list.Limit != domain.WatchlistLimit {
		t.Errorf("alice's list = %+v, want only TCS.NS and the limit", list)
	}
	if err := service.Remove(context.Background(), alice, "AAPL"); !errors.Is(err, ErrNotWatched) {
		t.Errorf("removing bob's symbol = %v, want ErrNotWatched", err)
	}
}

func TestWatchlistList_OneFailingQuoteDoesNotFailTheList(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 100, Currency: "INR"}, "AAPL": {Price: 2, Currency: "USD"}}}
	service, _ := newWatchlistTest(prices)
	userId := primitive.NewObjectID()
	for _, symbol := range []string{"TCS.NS", "AAPL"} {
		if _, err := service.Add(context.Background(), userId, symbol); err != nil {
			t.Fatal(err)
		}
	}
	delete(prices.quotes, "AAPL") // Yahoo fails for one symbol only

	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 {
		t.Fatalf("listed %d rows, want 2", len(list.Items))
	}
	if list.Items[0].Price == nil || list.Items[0].PriceError != nil {
		t.Errorf("healthy row = %+v", list.Items[0])
	}
	if list.Items[1].PriceError == nil || !*list.Items[1].PriceError || list.Items[1].Price != nil {
		t.Errorf("failed row = %+v, want price_error and no price", list.Items[1])
	}
}

// A zero-cost buy is valid; its P&L must be blank, not Inf/NaN (which would
// fail JSON encoding of the whole list), and other rows still list.
func TestWatchlistList_ZeroCostPositionDoesNotBreakTheList(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"FREE.NS": {Price: 50, Currency: "INR"}, "TCS.NS": {Price: 100, Currency: "INR"}}}
	service, _ := newWatchlistTest(prices,
		domain.Holding{Symbol: "FREE.NS", StocksOwned: 4, AvgCostPrice: 0, Currency: "INR"},
		domain.Holding{Symbol: "TCS.NS", StocksOwned: 2, AvgCostPrice: 80, Currency: "INR"})
	userId := primitive.NewObjectID()
	for _, symbol := range []string{"FREE.NS", "TCS.NS"} {
		if _, err := service.Add(context.Background(), userId, symbol); err != nil {
			t.Fatal(err)
		}
	}
	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	free, tcs := list.Items[0], list.Items[1]
	if !free.Held || free.Quantity == nil || *free.Quantity != 4 || free.UnrealisedPnlPct != nil {
		t.Errorf("zero-cost row = %+v, want held, quantity 4, blank P&L", free)
	}
	if tcs.UnrealisedPnlPct == nil || *tcs.UnrealisedPnlPct != 25 {
		t.Errorf("other row P&L = %v, want 25", tcs.UnrealisedPnlPct)
	}
}

// A USD listing held in EUR keeps its USD market fields, shows a EUR average
// cost, and its P&L uses the converted price like the dashboard. Change since
// added compares raw USD to raw USD, so it is 0% when neither price nor rate
// moved, and buying the symbol after adding it does not change it.
func TestWatchlistList_UsdListingHeldInEur(t *testing.T) {
	high, low := 120.0, 80.0
	prices := &watchlistPrices{
		quotes: map[string]Quote{"AAPL": {Price: 100, Currency: "USD", FiftyTwoWeekHigh: &high, FiftyTwoWeekLow: &low}},
		rates:  map[string]float64{"USD/EUR": 0.9},
	}
	service, store := newWatchlistTest(prices) // not held yet
	userId := primitive.NewObjectID()
	if _, err := service.Add(context.Background(), userId, "AAPL"); err != nil {
		t.Fatal(err)
	}
	before, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}

	held := NewWatchlistService(store, fixedHoldings{{Symbol: "AAPL", StocksOwned: 10, AvgCostPrice: 80, Currency: "EUR"}}, prices, nil, zap.NewNop())
	after, err := held.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	row := after.Items[0]
	if *row.Currency != "USD" || *row.Price != 100 || row.FiftyTwoWeekHigh == nil || *row.FiftyTwoWeekHigh != 120 {
		t.Errorf("market fields = %v %v high %v, want raw USD values", *row.Currency, *row.Price, row.FiftyTwoWeekHigh)
	}
	if *row.HoldingCurrency != "EUR" || *row.AvgCostPrice != 80 {
		t.Errorf("held fields = %v %v, want EUR 80", *row.HoldingCurrency, *row.AvgCostPrice)
	}
	if row.UnrealisedPnlPct == nil || *row.UnrealisedPnlPct != 12.5 { // 100 USD * 0.9 = 90 EUR vs 80 EUR
		t.Errorf("P&L = %v, want 12.5 (converted price vs EUR cost)", row.UnrealisedPnlPct)
	}
	for name, got := range map[string]*float64{"before buying": before.Items[0].ChangeSinceAddedPct, "after buying": row.ChangeSinceAddedPct} {
		if got == nil || *got != 0 {
			t.Errorf("change since added %s = %v, want 0 (raw USD vs raw USD, no move)", name, got)
		}
	}
}

func TestWatchlistList_PriceInAnotherCurrencyThanTheHoldingGivesNoPnl(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"AAPL": {Price: 100, Currency: "USD"}}}
	service, _ := newWatchlistTest(prices, domain.Holding{Symbol: "AAPL", StocksOwned: 1, AvgCostPrice: 5000, Currency: "INR"})
	userId := primitive.NewObjectID()
	if _, err := service.Add(context.Background(), userId, "AAPL"); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	if list.Items[0].UnrealisedPnlPct != nil {
		t.Errorf("P&L = %v, want none rather than a USD price against an INR cost", *list.Items[0].UnrealisedPnlPct)
	}
}

func TestWatchlistRemove_AbsentSymbolIsNotWatched(t *testing.T) {
	service, _ := newWatchlistTest(&watchlistPrices{})
	if err := service.Remove(context.Background(), primitive.NewObjectID(), "TCS.NS"); !errors.Is(err, ErrNotWatched) {
		t.Errorf("Remove = %v, want ErrNotWatched", err)
	}
}
