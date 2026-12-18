package services

import (
	"context"
	"sync"
	"testing"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"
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

func peRows(t *testing.T, prices *watchlistPrices, lookups *peLookups, symbols ...string) map[string]*float64 {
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
	out := map[string]*float64{}
	for _, item := range list.Items {
		out[item.Symbol] = item.Pe
	}
	return out
}

func TestWatchlistList_ShowsPEForEquities(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{
		"TCS.NS": {Price: 2540, Currency: "INR", InstrumentType: "EQUITY"},
		"NEWCO":  {Price: 10, Currency: "USD"}, // type unknown: still asked
	}}
	pe := 29.43
	lookups := &peLookups{byValue: map[string]Valuation{"TCS.NS": {Symbol: "TCS.NS", TrailingPE: &pe}}}

	rows := peRows(t, prices, lookups, "TCS.NS", "NEWCO")
	if rows["TCS.NS"] == nil || *rows["TCS.NS"] != 29.43 {
		t.Errorf("TCS.NS P/E = %v, want 29.43", rows["TCS.NS"])
	}
	if rows["NEWCO"] != nil {
		t.Errorf("NEWCO P/E = %v, want none (Yahoo had none)", *rows["NEWCO"])
	}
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
	if rows["GOLDBEES.NS"] != nil || rows["SOMEFUND.NS"] != nil {
		t.Errorf("funds show a P/E: %v", rows)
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
