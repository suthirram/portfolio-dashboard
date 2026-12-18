package services

import (
	"math"

	"portfolio-dashboard/internal/domain"
)

// HeldPosition is a user's open position in one symbol, in the holding's own
// currency.
type HeldPosition struct {
	Quantity float64
	AvgCost  float64
	Currency string
}

// heldPosition sums every holding of symbol with stocks_owned > 0 into one
// quantity-weighted average cost. The first matching holding's currency wins;
// holdings in another currency are skipped rather than mixed. ok is false
// when the user holds nothing of the symbol (a fully sold holding is not held).
func heldPosition(holdings []domain.Holding, symbol string) (position HeldPosition, ok bool) {
	want := domain.CanonicalSymbol(symbol)
	var cost float64
	for _, holding := range holdings {
		if domain.CanonicalSymbol(holding.Symbol) != want || holding.StocksOwned <= 0 {
			continue
		}
		if position.Currency == "" {
			position.Currency = holding.Currency
		}
		if holding.Currency != position.Currency {
			continue
		}
		position.Quantity += holding.StocksOwned
		cost += holding.StocksOwned * holding.AvgCostPrice
	}
	if position.Quantity <= 0 {
		return HeldPosition{}, false
	}
	position.AvgCost = cost / position.Quantity
	return position, true
}

// pnlPct is the unrealised P&L of a position as a percentage of its cost.
// Nil when the average cost is not positive: zero-amount buys are valid
// ledger events, and a division by zero would give Inf/NaN, which JSON
// cannot encode (it would fail the whole watchlist response).
func pnlPct(price, avgCost float64) *float64 {
	if avgCost <= 0 || !finite(price) || !finite(avgCost) {
		return nil
	}
	value := (price - avgCost) / avgCost * 100
	return &value
}

// changeSinceAdded compares the raw listing price now with the raw price when
// the symbol was added; both are in the listing currency, so no conversion is
// involved and holding the symbol is irrelevant. Nil for an entry that
// predates the baseline, a non-positive baseline, or a currency that changed.
func changeSinceAdded(price float64, currency string, addedPrice *float64, addedCurrency string) *float64 {
	if addedPrice == nil || *addedPrice <= 0 || !finite(price) || addedCurrency == "" || addedCurrency != currency {
		return nil
	}
	value := (price - *addedPrice) / *addedPrice * 100
	return &value
}

// dayChangePct is today's move against the previous close; nil without one.
func dayChangePct(price float64, previousClose *float64) *float64 {
	if !validPreviousClose(previousClose) || !finite(price) {
		return nil
	}
	value := (price - *previousClose) / *previousClose * 100
	return &value
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
