// Package domain defines domain models used across the application.
package domain

import "time"

// GoldTransaction is one physical gold purchase (PRD-003 §5). Only the
// user-entered fields are stored; every derived column (gold cost, GST,
// nett per gram, nett reduction, NIMMI loss) is computed in the service
// layer at read time — the same derive-don't-store rule the stock ledger
// follows. Gold rows live in Postgres (DD-003 §1); UserID is the Mongo
// user ObjectID hex so both engines share one identity space. The db tags
// map columns by name for pgx's RowToStructByName scanning; gorm tags
// declare the same mapping for GORM (PD-061).
type GoldTransaction struct {
	ID           int64     `db:"id"            gorm:"primaryKey;autoIncrement;column:id"            json:"id"`
	UserID       string    `db:"user_id"       gorm:"column:user_id;not null"                      json:"-"`              // owner; every query scopes on it
	Date         time.Time `db:"txn_date"      gorm:"column:txn_date"                               json:"date"`          // purchase date (DATE)
	GmPrice      float64   `db:"gm_price"      gorm:"column:gm_price"                               json:"gm_price"`      // per-gram purchase rate
	GramsBought  float64   `db:"weight_grams"  gorm:"column:weight_grams"                           json:"grams_bought"`  // actual grams bought
	QuotePrice   *float64  `db:"quote_price"   gorm:"column:quote_price"                            json:"quote_price"`   // jeweler-quoted rate
	BillAmount   *float64  `db:"bill_amount"   gorm:"column:bill_amount"                            json:"bill_amount"`   // amount printed on the bill
	ActualPaid   float64   `db:"actual_paid"   gorm:"column:actual_paid"                            json:"actual_paid"`   // cash actually paid
	BilledWeight *float64  `db:"billed_weight" gorm:"column:billed_weight"                          json:"billed_weight"` // grams on the bill
	ChennaiRate  *string   `db:"chennai_rate"  gorm:"column:chennai_rate"                           json:"chennai_rate"`  // free-text remark (a rate, "Ditto", a note) — not validated
	CreatedAt    time.Time `db:"created_at"    gorm:"column:created_at;autoCreateTime"              json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"    gorm:"column:updated_at;autoUpdateTime"              json:"updated_at"`
}

// TableName pins the Postgres table name so GORM does not pluralise the type.
func (GoldTransaction) TableName() string { return "gold_transactions" }

// GoldComputed carries the derived columns of one gold purchase (PRD-003
// §5, formulas locked in §9). Never stored — recomputed from the entered
// fields on every read. Pointer fields mirror their optional inputs: no
// quote → no GST-on-quote, no bill → no nett reduction.
type GoldComputed struct {
	GoldCost      float64  `json:"gold_cost"`      // GmPrice × GramsBought
	GstOnCost     float64  `json:"gst_on_cost"`    // 3% of GoldCost
	TotalExpected float64  `json:"total_expected"` // GoldCost + GstOnCost
	GstOnQuote    *float64 `json:"gst_on_quote"`   // 3% of QuotePrice
	NettPerGram   float64  `json:"nett_per_gram"`  // ActualPaid ÷ GramsBought
	NettReduction *float64 `json:"nett_reduction"` // BillAmount − ActualPaid
	NimmiLoss     float64  `json:"nimmi_loss"`     // ActualPaid − GoldCost (J − D)
}

// GoldTransactionView is one purchase with its derived columns — the shape
// the Gold page renders (DD-003 §2).
type GoldTransactionView struct {
	GoldTransaction
	GoldComputed
}

// GoldHistoryPoint is the physical-gold position as of one history-row
// date (PRD-003 §8): derived on read from the ledger + price series,
// never snapshotted.
type GoldHistoryPoint struct {
	Invested      float64  `json:"invested"`       // Σ ActualPaid of purchases ≤ date
	Current       float64  `json:"current"`        // grams ≤ date × price as-of date
	VolatilityPct float64  `json:"volatility_pct"` // % change of Current vs previous row in window
	PnlPct        *float64 `json:"pnl_pct"`        // (Current − Invested) / Invested × 100; nil at 0 invested
}

// GoldPrice is one user-entered daily per-gram price row (PRD-003 §7).
// Every calendar day from the user's first gold transaction onward is
// expected to have one; the Gold page prompts for gaps. The table has a
// composite PK (user_id, price_date); gorm tags declare both columns as
// primaryKey so GORM generates the correct WHERE on updates (PD-061).
type GoldPrice struct {
	UserID       string    `db:"user_id"        gorm:"primaryKey;column:user_id"        json:"-"`
	Date         time.Time `db:"price_date"     gorm:"primaryKey;column:price_date"     json:"date"`
	PricePerGram float64   `db:"price_per_gram" gorm:"column:price_per_gram"            json:"price_per_gram"`
	CreatedAt    time.Time `db:"created_at"     gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"     gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

// TableName pins the Postgres table name so GORM does not pluralise the type.
func (GoldPrice) TableName() string { return "gold_daily_prices" }
