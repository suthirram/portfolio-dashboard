package services

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
)

// peLookups answers per-symbol valuations and records which were asked.
type peLookups struct {
	mu      sync.Mutex // List looks rows up concurrently
	byValue map[string]Valuation
	asked   []string
}

func (p *peLookups) LookupValuation(_ context.Context, symbol string) (Valuation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, symbol)
	if valuation, ok := p.byValue[symbol]; ok {
		return valuation, nil
	}
	return Valuation{Symbol: symbol}, nil
}

func peRows(t *testing.T, prices *watchlistPrices, lookups *peLookups, symbols ...string) map[string]api.WatchlistItem {
	t.Helper()
	store := &memoryWatchlist{}
	service := NewWatchlistService(store, fixedHoldings(nil), prices, lookups, zap.NewNop())
	userId := primitive.NewObjectID()
	for _, symbol := range symbols {
		if _, err := service.Add(context.Background(), userId, symbol); err != nil {
			t.Fatal(err)
		}
	}
	lookups.asked = nil // only the list's own lookups count
	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]api.WatchlistItem{}
	for _, item := range list.Items {
		out[item.Symbol] = item
	}
	return out
}

func TestWatchlistList_ShowsPEForEquities(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{
		"TCS.NS": {Price: 2540, Currency: "INR", InstrumentType: "EQUITY"},
		"NEWCO":  {Price: 10, Currency: "USD"}, // type unknown: still asked
	}}
	pe, pb := 29.43, 7.54
	lookups := &peLookups{byValue: map[string]Valuation{"TCS.NS": {Symbol: "TCS.NS", TrailingPE: &pe, PriceToBook: &pb}}}

	rows := peRows(t, prices, lookups, "TCS.NS", "NEWCO")
	assertRatio(t, "TCS.NS P/E", rows["TCS.NS"].Pe, 29.43)
	assertRatio(t, "TCS.NS P/B", rows["TCS.NS"].Pb, 7.54)
	assertRatio(t, "NEWCO P/E (Yahoo had none)", rows["NEWCO"].Pe, 0)
	assertRatio(t, "NEWCO P/B (Yahoo had none)", rows["NEWCO"].Pb, 0)
	if len(lookups.asked) != 2 {
		t.Errorf("asked %v, want both an equity and an unknown type", lookups.asked)
	}
}

// A fund or ETF has no P/E, so it must not cost a Yahoo call: quoteSummary is
// the rate-limited resource.
func TestWatchlistList_DoesNotAskForFundPE(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{
		"GOLDBEES.NS": {Price: 80, Currency: "INR", InstrumentType: "ETF"},
		"SOMEFUND.NS": {Price: 20, Currency: "INR", InstrumentType: "MUTUALFUND"},
	}}
	lookups := &peLookups{}
	rows := peRows(t, prices, lookups, "GOLDBEES.NS", "SOMEFUND.NS")
	if len(lookups.asked) != 0 {
		t.Errorf("asked Yahoo for %v, want no lookups for funds", lookups.asked)
	}
	for symbol, row := range rows {
		if row.Pe != nil || row.Pb != nil {
			t.Errorf("fund %s shows a P/E or P/B: %+v", symbol, row)
		}
	}
}

// An unavailable valuation (rate limit, session) is a blank P/E, never a
// failed row: the price still lists.
func TestWatchlistList_UnavailablePEKeepsThePriceRow(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 2540, Currency: "INR", InstrumentType: "EQUITY"}}}
	lookups := &peLookups{byValue: map[string]Valuation{"TCS.NS": {Symbol: "TCS.NS", Unavailable: true}}}
	store := &memoryWatchlist{}
	service := NewWatchlistService(store, fixedHoldings(nil), prices, lookups, zap.NewNop())
	userId := primitive.NewObjectID()
	if _, err := service.Add(context.Background(), userId, "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	row := list.Items[0]
	if row.Pe != nil || row.Price == nil || row.PriceError != nil {
		t.Errorf("row = %+v, want a priced row without a P/E", row)
	}
}

func TestWatchlistList_NoPEWhenThePriceFailed(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 2540, Currency: "INR", InstrumentType: "EQUITY"}}}
	lookups := &peLookups{}
	store := &memoryWatchlist{}
	service := NewWatchlistService(store, fixedHoldings(nil), prices, lookups, zap.NewNop())
	userId := primitive.NewObjectID()
	if _, err := service.Add(context.Background(), userId, "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	delete(prices.quotes, "TCS.NS")
	lookups.asked = nil
	if _, err := service.List(context.Background(), userId); err != nil {
		t.Fatal(err)
	}
	if len(lookups.asked) != 0 {
		t.Errorf("asked %v for a row whose price failed", lookups.asked)
	}
}

// stalledPE never answers until released, like a quoteSummary that hangs.
type stalledPE struct{ release chan struct{} }

func (p stalledPE) LookupValuation(ctx context.Context, symbol string) (Valuation, error) {
	select {
	case <-p.release:
	case <-ctx.Done():
	}
	return Valuation{Symbol: symbol, Unavailable: true}, nil
}

// Optional P/E work must not eat the price budget: with every valuation
// stalled, all rows still list with their prices, only the P/E cells blank,
// and the call returns after the (short) P/E budget.
func TestWatchlistList_StalledPEKeepsEveryPriceRow(t *testing.T) {
	quotes := map[string]Quote{}
	store := &memoryWatchlist{}
	userId := primitive.NewObjectID()
	for index := range 12 { // more than the five workers, so a P/E-in-the-worker design would queue
		symbol := "EQ" + string(rune('A'+index))
		quotes[symbol] = Quote{Price: 10, Currency: "INR", InstrumentType: "EQUITY"}
		store.entries = append(store.entries, domain.WatchlistEntry{UserId: userId, Symbol: symbol, Name: symbol})
	}
	lookups := stalledPE{release: make(chan struct{})}
	t.Cleanup(func() { close(lookups.release) })
	service := NewWatchlistService(store, fixedHoldings(nil), &watchlistPrices{quotes: quotes}, lookups, zap.NewNop())
	service.listBudget = 200 * time.Millisecond
	service.peBudget = 100 * time.Millisecond

	started := time.Now()
	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("List took %v, want about the P/E budget", elapsed)
	}
	for _, item := range list.Items {
		if item.Price == nil || item.PriceError != nil {
			t.Errorf("%s = %+v, want its price kept", item.Symbol, item)
		}
		if item.Pe != nil {
			t.Errorf("%s has a P/E from a stalled lookup", item.Symbol)
		}
	}
}
