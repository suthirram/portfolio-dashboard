# DD-017: GORM migration for Postgres / gold layer

* **Status**: Draft v1
* **Owner**: project owner
* **Implements**: [PRD-017](../prds/PRD-017-gorm-postgres.md)
* **Rollout plan**: [PD-061](../plans/PD-061-gorm-postgres.md)

---

## 1. Overview

This design replaces raw `pgx/v5` in the gold persistence layer with GORM
(`gorm.io/gorm` + `gorm.io/driver/postgres`), and replaces the hand-written
`MigratePostgres` runner with `golang-migrate` reading the existing embedded
`*.sql` files. All changes are confined to three packages:

| Package | Current | After |
|---|---|---|
| `internal/db` | `pgxpool.Pool` + custom runner | `*gorm.DB` + `golang-migrate` |
| `internal/persistence` | `GoldDao` over `pgxpool.Pool` | `GoldDao` over `*gorm.DB` |
| `internal/domain` | `db:` tags only | `db:` + `gorm:` tags (coexist) |

No other package changes.

---

## 2. Dependency additions

```
gorm.io/gorm              v1.x   — core ORM
gorm.io/driver/postgres   v1.x   — GORM Postgres driver (wraps pgx v5)
github.com/golang-migrate/migrate/v4   v4.x   — migration runner
```

`pgxpool` is removed from `internal/db` and `internal/persistence`.
`pgx/v5` itself may remain transitively via GORM's driver — it must not be
imported directly in `internal/persistence` after the migration.

---

## 3. Connection: `internal/db/postgres.go`

### 3.1 `ConnectPostgres`

```go
// Before
func ConnectPostgres(ctx context.Context, uri string, logger *zap.Logger) (*pgxpool.Pool, error)

// After
func ConnectPostgres(ctx context.Context, uri string, logger *zap.Logger) (*gorm.DB, error)
```

Implementation:

```go
func ConnectPostgres(ctx context.Context, uri string, logger *zap.Logger) (*gorm.DB, error) {
    db, err := gorm.Open(postgres.Open(uri), &gorm.Config{
        Logger: logger.NewGormLogger(), // see §3.3
    })
    if err != nil {
        return nil, fmt.Errorf("open postgres: %w", err)
    }
    sqlDB, err := db.DB()
    if err != nil {
        return nil, fmt.Errorf("get sql.DB: %w", err)
    }
    if err := sqlDB.PingContext(ctx); err != nil {
        _ = sqlDB.Close()
        return nil, fmt.Errorf("ping postgres: %w", err)
    }
    logger.Info("connected to postgres")
    return db, nil
}
```

### 3.2 `MigratePostgres`

```go
// Before
func MigratePostgres(ctx context.Context, pool *pgxpool.Pool, logger *zap.Logger) error

// After
func MigratePostgres(ctx context.Context, db *gorm.DB, logger *zap.Logger) error
```

Implementation uses `golang-migrate` with the `iofs` source driver and
the `pgx5` database driver. The advisory-lock serialisation is provided by
`golang-migrate`'s built-in Postgres locking (`WithAdvisoryLock`), so the
~100-line custom locking code is deleted.

```go
func MigratePostgres(ctx context.Context, db *gorm.DB, logger *zap.Logger) error {
    sqlDB, _ := db.DB()
    src, err := iofs.New(migrationsFS, "migrations")
    if err != nil {
        return fmt.Errorf("open embedded migrations: %w", err)
    }
    m, err := migrate.NewWithInstance("iofs", src, "postgres", postgres_migrate.New(sqlDB))
    if err != nil {
        return fmt.Errorf("create migrator: %w", err)
    }
    if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
        return fmt.Errorf("run migrations: %w", err)
    }
    logger.Info("postgres migrations up to date")
    return nil
}
```

`golang-migrate` uses its own `schema_migrations` table (compatible with
our existing one — same `version TEXT PRIMARY KEY` structure). Existing
applied migration versions remain intact; no re-run occurs.

### 3.3 GORM logger bridge

A thin adapter satisfies `gorm.io/gorm/logger.Interface` and delegates to
the existing `*zap.Logger`. Slow-query threshold: 200 ms.

```go
type gormZapLogger struct{ log *zap.Logger }

func (g *gormZapLogger) LogMode(level logger.LogLevel) logger.Interface { return g }
func (g *gormZapLogger) Info(ctx context.Context, msg string, args ...any) {
    g.log.Sugar().Infof(msg, args...)
}
func (g *gormZapLogger) Warn(ctx context.Context, msg string, args ...any) {
    g.log.Sugar().Warnf(msg, args...)
}
func (g *gormZapLogger) Error(ctx context.Context, msg string, args ...any) {
    g.log.Sugar().Errorf(msg, args...)
}
func (g *gormZapLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
    elapsed := time.Since(begin)
    sql, rows := fc()
    if elapsed > 200*time.Millisecond {
        g.log.Warn("slow postgres query", zap.Duration("elapsed", elapsed),
            zap.String("sql", sql), zap.Int64("rows", rows))
    }
}
```

---

## 4. `GoldDao`: `internal/persistence/gold.go`

### 4.1 Struct and constructor

```go
type GoldDao struct { db *gorm.DB }

func NewGoldDao(db *gorm.DB) *GoldDao { return &GoldDao{db: db} }
```

`Store.AttachGold` signature becomes `AttachGold(db *gorm.DB)`.

### 4.2 Error translation

```go
func translateGormErr(err error) error {
    if errors.Is(err, gorm.ErrRecordNotFound) {
        return ErrNotFound
    }
    var pgErr *pgconn.PgError
    if errors.As(err, &pgErr) && pgErr.Code == "23505" {
        return ErrDuplicate
    }
    return err
}
```

`pgconn` is imported from `gorm.io/driver/postgres`'s transitive dep —
no direct `pgx` import needed.

### 4.3 CRUD rewrites

#### ListTransactions

```go
func (s *GoldDao) ListTransactions(ctx context.Context, uid string) ([]domain.GoldTransaction, error) {
    var txns []domain.GoldTransaction
    err := s.db.WithContext(ctx).
        Where("user_id = ?", uid).
        Order("txn_date, id").
        Find(&txns).Error
    return txns, err
}
```

#### GetTransaction

```go
func (s *GoldDao) GetTransaction(ctx context.Context, uid string, id int64) (domain.GoldTransaction, error) {
    var txn domain.GoldTransaction
    err := s.db.WithContext(ctx).
        Where("user_id = ? AND id = ?", uid, id).
        First(&txn).Error
    return txn, translateGormErr(err)
}
```

#### InsertTransaction — GORM fills `t.ID` after `Create`

```go
func (s *GoldDao) InsertTransaction(ctx context.Context, t domain.GoldTransaction) (domain.GoldTransaction, error) {
    err := s.db.WithContext(ctx).Create(&t).Error
    return t, translateGormErr(err)
}
```

#### UpdateTransaction

```go
func (s *GoldDao) UpdateTransaction(ctx context.Context, uid string, id int64, t domain.GoldTransaction) (domain.GoldTransaction, error) {
    result := s.db.WithContext(ctx).
        Model(&domain.GoldTransaction{}).
        Where("user_id = ? AND id = ?", uid, id).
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
        return domain.GoldTransaction{}, translateGormErr(result.Error)
    }
    if result.RowsAffected == 0 {
        return domain.GoldTransaction{}, ErrNotFound
    }
    return s.GetTransaction(ctx, uid, id)
}
```

#### DeleteTransaction

```go
func (s *GoldDao) DeleteTransaction(ctx context.Context, uid string, id int64) (bool, error) {
    result := s.db.WithContext(ctx).
        Where("user_id = ? AND id = ?", uid, id).
        Delete(&domain.GoldTransaction{})
    return result.RowsAffected > 0, result.Error
}
```

#### FirstTransactionDate — keep raw SQL via `db.Raw` (aggregate, no GORM sugar)

```go
func (s *GoldDao) FirstTransactionDate(ctx context.Context, uid string) (time.Time, bool, error) {
    var d *time.Time
    err := s.db.WithContext(ctx).
        Raw(`SELECT min(txn_date) FROM gold_transactions WHERE user_id = ?`, uid).
        Scan(&d).Error
    if err != nil || d == nil {
        return time.Time{}, false, err
    }
    return *d, true, nil
}
```

#### ListPrices / LatestPriceOnOrBefore

```go
func (s *GoldDao) ListPrices(ctx context.Context, uid string, from, to time.Time) ([]domain.GoldPrice, error) {
    var prices []domain.GoldPrice
    err := s.db.WithContext(ctx).
        Where("user_id = ? AND price_date BETWEEN ? AND ?", uid, from, to).
        Order("price_date").
        Find(&prices).Error
    return prices, err
}

func (s *GoldDao) LatestPriceOnOrBefore(ctx context.Context, uid string, onOrBefore time.Time) (domain.GoldPrice, error) {
    var price domain.GoldPrice
    err := s.db.WithContext(ctx).
        Where("user_id = ? AND price_date <= ?", uid, onOrBefore).
        Order("price_date DESC").
        First(&price).Error
    return price, translateGormErr(err)
}
```

#### UpsertPrices — keep raw SQL for `ON CONFLICT … DO UPDATE`

GORM's `OnConflict` clause is clunky with multi-row batches:

```go
func (s *GoldDao) UpsertPrices(ctx context.Context, uid string, prices []domain.GoldPrice) error {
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
                uid, p.Date, p.PricePerGram).Error; err != nil {
                return fmt.Errorf("upsert price %s: %w", p.Date.Format("2006-01-02"), err)
            }
        }
        return nil
    })
}
```

#### DeleteAllByUser

```go
func (s *GoldDao) DeleteAllByUser(ctx context.Context, uid string) error {
    return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
        if err := tx.Where("user_id = ?", uid).Delete(&domain.GoldTransaction{}).Error; err != nil {
            return err
        }
        return tx.Where("user_id = ?", uid).Delete(&domain.GoldPrice{}).Error
    })
}
```

---

## 5. Domain struct tags: `internal/domain/gold.go`

Add `gorm:` tags alongside existing `db:` tags. Both coexist; no field removed.

```go
type GoldTransaction struct {
    ID           int64     `db:"id"            gorm:"primaryKey;autoIncrement;column:id"`
    UserID       string    `db:"user_id"        gorm:"column:user_id;not null"`
    Date         time.Time `db:"txn_date"       gorm:"column:txn_date"`
    GmPrice      float64   `db:"gm_price"       gorm:"column:gm_price"`
    GramsBought  float64   `db:"weight_grams"   gorm:"column:weight_grams"`
    QuotePrice   float64   `db:"quote_price"    gorm:"column:quote_price"`
    BillAmount   float64   `db:"bill_amount"    gorm:"column:bill_amount"`
    ActualPaid   float64   `db:"actual_paid"    gorm:"column:actual_paid"`
    BilledWeight float64   `db:"billed_weight"  gorm:"column:billed_weight"`
    ChennaiRate  float64   `db:"chennai_rate"   gorm:"column:chennai_rate"`
    CreatedAt    time.Time `db:"created_at"     gorm:"column:created_at;autoCreateTime"`
    UpdatedAt    time.Time `db:"updated_at"     gorm:"column:updated_at;autoUpdateTime"`
}

func (GoldTransaction) TableName() string { return "gold_transactions" }

type GoldPrice struct {
    ID           int64     `db:"id"             gorm:"primaryKey;autoIncrement;column:id"`
    UserID       string    `db:"user_id"         gorm:"column:user_id;not null"`
    Date         time.Time `db:"price_date"      gorm:"column:price_date"`
    PricePerGram float64   `db:"price_per_gram"  gorm:"column:price_per_gram"`
    CreatedAt    time.Time `db:"created_at"      gorm:"column:created_at;autoCreateTime"`
    UpdatedAt    time.Time `db:"updated_at"      gorm:"column:updated_at;autoUpdateTime"`
}

func (GoldPrice) TableName() string { return "gold_daily_prices" }
```

---

## 6. Call-site changes: `cmd/serve.go` and `persistence.Store`

```go
// Before
pool, err := db.ConnectPostgres(ctx, cfg.PostgresURI, logger)
if err == nil {
    if err := db.MigratePostgres(ctx, pool, logger); err != nil { ... }
    store.AttachGold(pool)
}

// After
gormDB, err := db.ConnectPostgres(ctx, cfg.PostgresURI, logger)
if err == nil {
    if err := db.MigratePostgres(ctx, gormDB, logger); err != nil { ... }
    store.AttachGold(gormDB)
}
```

`persistence.Store.AttachGold` signature: `func (s *Store) AttachGold(db *gorm.DB)`.

---

## 7. Context timeout strategy

GORM does not have per-method timeout helpers like pgx's `context.WithTimeout`.
Each `GoldDao` method passes `s.db.WithContext(ctx)` — the caller's context
carries the deadline. `cmd/serve.go` already sets a request-level timeout via
Echo middleware; gold service methods do not add their own. The `readTimeout`
/ `writeTimeout` constants in `persistence.go` are unused by `GoldDao` after
this change and are removed from that file (they remain for the Mongo stores).

---

## 8. Testing

Existing `gold_test.go` uses `pgxtest` helpers that inject a real pool.
After migration, tests inject `*gorm.DB` opened against the same test
database URI. The test helper `newTestGoldDao(t, db *gorm.DB) *GoldDao`
replaces `newTestGoldDao(t, pool *pgxpool.Pool)`. All test cases are
unchanged — only the fixture wiring changes.

---

## 9. What stays raw SQL

| Method | Reason |
|---|---|
| `FirstTransactionDate` | aggregate (`min`) — no GORM sugar |
| `UpsertPrices` | `ON CONFLICT … DO UPDATE` — GORM's clause API is awkward for batches |

Both use `db.Raw` / `db.Exec` — still `WithContext`, still owner-scoped.

---

## 10. Rollback plan

If GORM introduces a regression, revert is a single-commit swap: restore
`pgxpool.Pool` in `ConnectPostgres` and `GoldDao`, re-add `collectAll`/
`collectOne`, and restore `MigratePostgres`. The SQL schema is unchanged;
no data migration is needed in either direction.
