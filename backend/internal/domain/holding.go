package domain

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Holding represents a stock/ETF position in the portfolio
type Holding struct {
	ID             primitive.ObjectID `bson:"_id,omitempty" json:"id"`
	UserID         primitive.ObjectID `bson:"user_id,omitempty" json:"-"`             // owner; every query must scope on it (DD-001 §6.1)
	Script         string             `bson:"script" json:"script"`                   // display name (e.g. "TCS", "GOLD BEES")
	Symbol         string             `bson:"symbol" json:"symbol"`                   // Yahoo Finance ticker (e.g. "TCS.NS", "GOLDBEES.NS")
	Exchange       string             `bson:"exchange" json:"exchange"`               // NSE, BSE, NYSE, NASDAQ
	Type           string             `bson:"type" json:"type"`                       // stock | etf | mutual_fund
	StocksOwned    float64            `bson:"stocks_owned" json:"stocks_owned"`       // DERIVED from ledger: current quantity held
	AvgCostPrice   float64            `bson:"avg_cost_price" json:"avg_cost_price"`   // DERIVED (average cost): running basis / qty, in Currency
	RealizedPnL    float64            `bson:"realized_pnl" json:"realized_pnl"`       // DERIVED: profit/loss from sold shares, in Currency
	TotalDividends float64            `bson:"total_dividends" json:"total_dividends"` // DERIVED: cumulative cash dividend income, in Currency
	Currency       string             `bson:"currency" json:"currency"`               // "INR" or "EUR"; defaults to "INR"
	// Aliases are sheet names (exactKey: lower-case, spaces collapsed) the owner confirmed as this
	// holding during a dividend import (PRD-005 §6.3); later imports map them
	// automatically. Written only by the import commit, never derived.
	Aliases []string `bson:"aliases,omitempty" json:"-"`
	// Classification is the holding's sector/type metadata (PRD-013). nil on
	// legacy and imported holdings, which read as needs-review.
	Classification *Classification `bson:"classification,omitempty" json:"-"`
	// SchemeCode is the AMFI scheme code from mfapi.in, set automatically on
	// create for Indian mutual fund holdings (instrumentType == MUTUALFUND).
	// nil on all other holdings and on MFs where the lookup found no match.
	SchemeCode *int      `bson:"scheme_code,omitempty" json:"scheme_code,omitempty"`
	Notes      string    `bson:"notes,omitempty" json:"notes,omitempty"`
	CreatedAt  time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt  time.Time `bson:"updated_at" json:"updated_at"`
}

// HoldingWithPrice adds live market data to a Holding
type HoldingWithPrice struct {
	Holding
	CurrentPrice     float64 `json:"current_price"`
	CostPrice        float64 `json:"cost_price"`     // stocks_owned × avg_cost_price
	CurrentValue     float64 `json:"current_value"`  // stocks_owned × current_price
	UnrealizedPnL    float64 `json:"unrealized_pnl"` // current_value − cost_price
	CostPriceEUR     float64 `json:"cost_price_eur"`
	CurrentValueEUR  float64 `json:"current_value_eur"`
	UnrealizedPnLEUR float64 `json:"unrealized_pnl_eur"`
	RealizedPnLEUR   float64 `json:"realized_pnl_eur"`
	PriceError       string  `json:"price_error,omitempty"`
}

// PricesResponse wraps holdings-with-prices and the live EUR rate
type PricesResponse struct {
	Holdings []HoldingWithPrice `json:"holdings"`
	EURRate  float64            `json:"eur_rate"` // 1 INR = X EUR
}

// Summary is the portfolio-level aggregate
type Summary struct {
	TotalCost            float64 `json:"total_cost"`
	TotalCurrentValue    float64 `json:"total_current_value"`
	TotalUnrealized      float64 `json:"total_unrealized"`
	TotalRealized        float64 `json:"total_realized"`
	TotalCostEUR         float64 `json:"total_cost_eur"`
	TotalCurrentValueEUR float64 `json:"total_current_value_eur"`
	TotalUnrealizedEUR   float64 `json:"total_unrealized_eur"`
	TotalRealizedEUR     float64 `json:"total_realized_eur"`
	EURRate              float64 `json:"eur_rate"`
}
