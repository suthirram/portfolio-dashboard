package domain

import "time"

// SymbolPrice is one symbol's daily candle, stored once for everyone who
// watches it (DD-021 §3.1). It is market data, not user data, and is kept
// forever. Date is the exchange-local trading day at UTC midnight.
type SymbolPrice struct {
	Symbol string    `bson:"symbol"`
	Date   time.Time `bson:"date"`
	// Currency is the chart's listing currency when the row was ingested, so a
	// later listing-currency change is detectable (DD-021 §2).
	Currency string  `bson:"currency,omitempty"`
	Close    float64 `bson:"close"`
	High     float64 `bson:"high"`
	Low      float64 `bson:"low"`
	// Source is "backfill" (the 1-year load) or "job" (the daily append).
	Source string `bson:"source"`
}

// Symbol-history thresholds (DD-021 §3.1).
const (
	// SymbolRepairStaleDays: a symbol whose known-complete history ends more
	// than this many days ago needs a repair fetch.
	SymbolRepairStaleDays = 5
	// SymbolCoverageMinRows: rows in the trailing year that make the local
	// 52-week range trustworthy. Below any exchange's ~250 sessions, so
	// holidays never matter.
	SymbolCoverageMinRows = 200
	// SymbolWindowDays is the 52-week window.
	SymbolWindowDays = 365
)
