package services

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
)

// Without the unique indexes the cap does not hold (every insert would take
// slot 1), so a write is refused until they exist, then accepted without a
// restart.
func TestWatchlistAdd_RefusedUntilCapIndexesExist(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 2540, Currency: "INR"}}}
	service, store := newWatchlistTest(prices)
	store.indexErr = errors.New("index missing")
	userId := primitive.NewObjectID()

	if _, err := service.Add(context.Background(), userId, "TCS.NS"); !errors.Is(err, ErrWatchlistUnavailable) {
		t.Fatalf("Add = %v, want ErrWatchlistUnavailable", err)
	}
	if len(store.entries) != 0 {
		t.Fatalf("stored %d entries while the indexes were missing", len(store.entries))
	}
	store.indexErr = nil
	if _, err := service.Add(context.Background(), userId, "TCS.NS"); err != nil {
		t.Fatalf("Add after the indexes appeared = %v", err)
	}
}

type failingHoldings struct{}

func (failingHoldings) ListByUser(context.Context, primitive.ObjectID) ([]domain.Holding, error) {
	return nil, errors.New("holdings read failed")
}

// A failure while building the 201 must not follow a committed insert: the
// caller would see an error, and the retry a 409.
func TestWatchlistAdd_HoldingsReadFailureStoresNothing(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 2540, Currency: "INR"}}}
	store := &memoryWatchlist{}
	service := NewWatchlistService(store, failingHoldings{}, prices, nil, zap.NewNop())
	userId := primitive.NewObjectID()

	if _, err := service.Add(context.Background(), userId, "TCS.NS"); err == nil {
		t.Fatal("Add succeeded despite the failed holdings read")
	}
	if len(store.entries) != 0 {
		t.Fatalf("stored %d entries; the failed add must stay retryable", len(store.entries))
	}
}

// slowPrices holds one symbol's quote until released, ignoring the context,
// like a provider that does not honour cancellation.
type slowPrices struct {
	*watchlistPrices
	slow    string
	release chan struct{}
	once    sync.Once
}

func (p *slowPrices) GetQuote(ctx context.Context, symbol string) (Quote, error) {
	if symbol == p.slow {
		<-p.release
	}
	return p.watchlistPrices.GetQuote(ctx, symbol)
}

func (p *slowPrices) unblock() { p.once.Do(func() { close(p.release) }) }

// A stalled quote costs only its own row: the list still returns within the
// budget, with the finished rows priced and the stalled one price_error.
func TestWatchlistList_StalledQuoteKeepsFinishedRows(t *testing.T) {
	prices := &slowPrices{
		watchlistPrices: &watchlistPrices{quotes: map[string]Quote{
			"TCS.NS":  {Price: 2540, Currency: "INR"},
			"INFY.NS": {Price: 1500, Currency: "INR"},
			"SLOW.NS": {Price: 10, Currency: "INR"},
		}},
		slow: "SLOW.NS", release: make(chan struct{}),
	}
	t.Cleanup(prices.unblock)
	store := &memoryWatchlist{}
	userId := primitive.NewObjectID()
	for _, symbol := range []string{"TCS.NS", "SLOW.NS", "INFY.NS"} {
		store.entries = append(store.entries, domain.WatchlistEntry{UserId: userId, Symbol: symbol, Name: symbol})
	}
	service := NewWatchlistService(store, fixedHoldings(nil), prices, nil, zap.NewNop())
	service.listBudget = 100 * time.Millisecond

	started := time.Now()
	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("List took %v with a stalled quote, want about the budget", elapsed)
	}
	if len(list.Items) != 3 {
		t.Fatalf("items = %d, want all 3 rows", len(list.Items))
	}
	for _, item := range list.Items {
		stalled := item.Symbol == "SLOW.NS"
		if stalled && (item.PriceError == nil || item.Price != nil) {
			t.Errorf("%s = %+v, want price_error and no price", item.Symbol, item)
		}
		if !stalled && (item.Price == nil || item.PriceError != nil) {
			t.Errorf("%s = %+v, want its price kept", item.Symbol, item)
		}
	}
}
