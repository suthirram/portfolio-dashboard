package services

import (
	"testing"

	"portfolio-dashboard/internal/domain"
)

func TestHeldPosition(t *testing.T) {
	holdings := []domain.Holding{
		{Symbol: "TCS.NS", StocksOwned: 10, AvgCostPrice: 100, Currency: "INR"},
		{Symbol: "tcs.ns ", StocksOwned: 30, AvgCostPrice: 200, Currency: "INR"},
		{Symbol: "TCS.NS", StocksOwned: 5, AvgCostPrice: 50, Currency: "EUR"}, // another currency: skipped, not mixed
		{Symbol: "INFY.NS", StocksOwned: 0, AvgCostPrice: 90, Currency: "INR"},
		{Symbol: "AAPL", StocksOwned: 3, AvgCostPrice: 0, Currency: "EUR"},
	}
	position, ok := heldPosition(holdings, "TCS.NS")
	if !ok || position.Quantity != 40 || position.AvgCost != 175 || position.Currency != "INR" {
		t.Errorf("TCS.NS = %+v ok=%v, want 40 @ 175 INR (two lots, case-insensitive, EUR lot skipped)", position, ok)
	}
	if _, ok := heldPosition(holdings, "INFY.NS"); ok {
		t.Error("a sold-out holding must not count as held")
	}
	if _, ok := heldPosition(holdings, "MSFT"); ok {
		t.Error("an unknown symbol must not count as held")
	}
	if position, ok := heldPosition(holdings, "AAPL"); !ok || position.AvgCost != 0 {
		t.Errorf("zero-cost position = %+v ok=%v, want held with avg 0", position, ok)
	}
}

func TestPnlPct(t *testing.T) {
	if got := pnlPct(120, 100); got == nil || *got != 20 {
		t.Errorf("pnlPct(120,100) = %v, want 20", got)
	}
	if got := pnlPct(80, 100); got == nil || *got != -20 {
		t.Errorf("pnlPct(80,100) = %v, want -20", got)
	}
	// A zero-cost buy is a valid ledger event; Inf/NaN would fail JSON encoding.
	for _, avgCost := range []float64{0, -1} {
		if got := pnlPct(120, avgCost); got != nil {
			t.Errorf("pnlPct(120,%v) = %v, want nil", avgCost, *got)
		}
	}
}

func TestChangeSinceAdded(t *testing.T) {
	added := 100.0
	zero := 0.0
	cases := []struct {
		name          string
		price         float64
		currency      string
		addedPrice    *float64
		addedCurrency string
		want          *float64
	}{
		{"up", 110, "USD", &added, "USD", new(10.0)},
		{"down", 90, "USD", &added, "USD", new(-10.0)},
		{"unchanged", 100, "USD", &added, "USD", new(0.0)},
		{"legacy entry without a baseline", 110, "USD", nil, "", nil},
		{"zero baseline", 110, "USD", &zero, "USD", nil},
		{"listing currency changed", 110, "EUR", &added, "USD", nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := changeSinceAdded(testCase.price, testCase.currency, testCase.addedPrice, testCase.addedCurrency)
			if (got == nil) != (testCase.want == nil) || (got != nil && *got != *testCase.want) {
				t.Errorf("changeSinceAdded = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestDayChangePct(t *testing.T) {
	previous := 100.0
	if got := dayChangePct(105, &previous); got == nil || *got != 5 {
		t.Errorf("dayChangePct = %v, want 5", got)
	}
	if got := dayChangePct(105, nil); got != nil {
		t.Errorf("dayChangePct without a previous close = %v, want nil", *got)
	}
}
