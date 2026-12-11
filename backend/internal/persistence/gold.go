package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"portfolio-dashboard/internal/domain"
)

// GoldDao owns the Postgres gold tables (DD-003). Like the Mongo stores,
// every method takes the owner userId (the Mongo user ObjectID hex) and pins
// it in the WHERE clause, so a gold row can never be read or written
// without naming whose it is. Single reads return ErrNotFound — including
// for rows owned by someone else (no enumeration).
type GoldDao struct {
	db *gorm.DB
}

// NewGoldDao wires the gold DAO onto a live GORM DB handle.
func NewGoldDao(db *gorm.DB) *GoldDao { return &GoldDao{db: db} }

// translateGormErr maps GORM's not-found sentinel to ErrNotFound and passes
// everything else through, mirroring translateFindErr for Mongo.
func translateGormErr(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// ListTransactions returns userId's gold purchases in replay order (date,
// then id) — callers presenting newest-first reverse it themselves.
func (s *GoldDao) ListTransactions(ctx context.Context, userId string) ([]domain.GoldTransaction, error) {
	var rows []domain.GoldTransaction
	if err := s.db.WithContext(ctx).
		Where("user_id = ?", userId).
		Order("txn_date, id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetTransaction returns userId's gold purchase with the given id, or
// ErrNotFound (also covering a row owned by someone else).
func (s *GoldDao) GetTransaction(ctx context.Context, userId string, id int64) (domain.GoldTransaction, error) {
	var row domain.GoldTransaction
	if err := s.db.WithContext(ctx).
		Where("user_id = ? AND id = ?", userId, id).
		First(&row).Error; err != nil {
		return domain.GoldTransaction{}, translateGormErr(err)
	}
	return row, nil
}

// InsertTransaction stores a new gold purchase (its UserID must already be
// set) and returns the stored row with id and timestamps filled in.
func (s *GoldDao) InsertTransaction(ctx context.Context, t domain.GoldTransaction) (domain.GoldTransaction, error) {
	if err := s.db.WithContext(ctx).Create(&t).Error; err != nil {
		return domain.GoldTransaction{}, err
	}
	return t, nil
}

// UpdateTransaction rewrites userId's gold purchase id with t's entered
// fields and returns the post-update row, or ErrNotFound when nothing
// matched (wrong id or wrong owner).
func (s *GoldDao) UpdateTransaction(ctx context.Context, userId string, id int64, t domain.GoldTransaction) (domain.GoldTransaction, error) {
	result := s.db.WithContext(ctx).
		Model(&domain.GoldTransaction{}).
		Where("user_id = ? AND id = ?", userId, id).
		Updates(map[string]any{
			"txn_date":      t.Date,
			"gm_price":      t.GmPrice,
			"weight_grams":  t.GramsBought,
			"quote_price":   t.QuotePrice,
			"bill_amount":   t.BillAmount,
			"actual_paid":   t.ActualPaid,
			"billed_weight": t.BilledWeight,
			"chennai_rate":  t.ChennaiRate,
			"updated_at":    time.Now(),
		})
	if result.Error != nil {
		return domain.GoldTransaction{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domain.GoldTransaction{}, ErrNotFound
	}
	return s.GetTransaction(ctx, userId, id)
}

// DeleteTransaction removes userId's gold purchase id. Returns false when
// nothing matched.
func (s *GoldDao) DeleteTransaction(ctx context.Context, userId string, id int64) (bool, error) {
	result := s.db.WithContext(ctx).
		Where("user_id = ? AND id = ?", userId, id).
		Delete(&domain.GoldTransaction{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// FirstTransactionDate returns the date of userId's earliest gold purchase.
// ok is false when the user has no gold transactions yet — the missing-
// price window (PRD-003 §7) then has no start and nothing prompts.
func (s *GoldDao) FirstTransactionDate(ctx context.Context, userId string) (time.Time, bool, error) {
	var d *time.Time
	if err := s.db.WithContext(ctx).
		Raw(`SELECT min(txn_date) FROM gold_transactions WHERE user_id = ?`, userId).
		Scan(&d).Error; err != nil {
		return time.Time{}, false, err
	}
	if d == nil {
		return time.Time{}, false, nil
	}
	return *d, true, nil
}

// ListPrices returns userId's daily prices with from ≤ date ≤ to, ascending.
func (s *GoldDao) ListPrices(ctx context.Context, userId string, from, to time.Time) ([]domain.GoldPrice, error) {
	var rows []domain.GoldPrice
	if err := s.db.WithContext(ctx).
		Where("user_id = ? AND price_date BETWEEN ? AND ?", userId, from, to).
		Order("price_date").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// UpsertPrices bulk-inserts userId's daily prices, overwriting the price on
// date collision — the missing-day prompt saves every gap in one call, and
// re-entering a day's price is an edit, not an error. All rows run in one
// transaction for atomicity.
func (s *GoldDao) UpsertPrices(ctx context.Context, userId string, prices []domain.GoldPrice) error {
	if len(prices) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, p := range prices {
			if err := tx.Exec(
				`INSERT INTO gold_daily_prices (user_id, price_date, price_per_gram)
				 VALUES (?, ?, ?)
				 ON CONFLICT (user_id, price_date)
				 DO UPDATE SET price_per_gram = EXCLUDED.price_per_gram, updated_at = now()`,
				userId, p.Date, p.PricePerGram).Error; err != nil {
				return fmt.Errorf("upsert price %s: %w", p.Date.Format("2006-01-02"), err)
			}
		}
		return nil
	})
}

// LatestPriceOnOrBefore returns userId's most recent price row with
// date ≤ onOrBefore, or ErrNotFound. This is the valuation price rule
// (PRD-003 §7): a missing today falls back to the nearest earlier entry.
func (s *GoldDao) LatestPriceOnOrBefore(ctx context.Context, userId string, onOrBefore time.Time) (domain.GoldPrice, error) {
	var row domain.GoldPrice
	if err := s.db.WithContext(ctx).
		Where("user_id = ? AND price_date <= ?", userId, onOrBefore).
		Order("price_date DESC").
		First(&row).Error; err != nil {
		return domain.GoldPrice{}, translateGormErr(err)
	}
	return row, nil
}

// DeleteAllByUser purges every gold row owned by userId (cascade on user
// delete, mirroring the Mongo stores' DeleteByUser). Both deletes run in
// one transaction so a failure can't leave half the user's data behind.
func (s *GoldDao) DeleteAllByUser(ctx context.Context, userId string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userId).Delete(&domain.GoldTransaction{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", userId).Delete(&domain.GoldPrice{}).Error
	})
}
