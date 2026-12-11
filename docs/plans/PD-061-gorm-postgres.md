# PD-061: Migrate Postgres / gold layer to GORM

* **Status**: Done — merged 2026-12-11 (#440 docs, #442 impl)
* **Owner**: project owner
* **Goal**: Replace raw `pgx/v5` in the gold persistence layer with GORM and
  replace the hand-written `MigratePostgres` runner with `golang-migrate`.
  Zero change to callers; all gold endpoints behave identically after the
  migration. No new features ship in this sequence.
* **Architecture**: `ConnectPostgres` returns `*gorm.DB` instead of
  `*pgxpool.Pool`. Before handing off to `golang-migrate`, `MigratePostgres`
  calls `convertMigrationHistory` to convert the legacy `schema_migrations`
  table (version TEXT + applied\_at) to golang-migrate's format (version BIGINT
  * dirty BOOLEAN) so existing deployments are not broken. The three embedded
  SQL files are renamed to `*.up.sql` so golang-migrate's `iofs` filename parser
  discovers them. `GoldDao` holds `*gorm.DB`; standard CRUD rewrites use the
  fluent GORM API; two methods (`FirstTransactionDate`, `UpsertPrices`) keep raw
  SQL via `db.Raw`/`db.Exec`. Domain structs gain `gorm:` tags alongside `db:`
  tags; nullable columns stay as pointer types; `GoldPrice` uses composite PK
  (`user_id`, `price_date`) — no `id` field.
* **Tech stack**: Go 1.26, `gorm.io/gorm` v1, `gorm.io/driver/postgres` v1,
  `github.com/golang-migrate/migrate/v4` v4. `pgxpool` import removed from
  `internal/db` and `internal/persistence`.
* **Spec**: [PRD-017](../prds/PRD-017-gorm-postgres.md) /
  [DD-017](../designs/DD-017-gorm-postgres.md)
* **Deps**: [feature-deps/PD-061-gorm-postgres.md](../feature-deps/PD-061-gorm-postgres.md)

## Rules this plan follows

| Rule | Source | How it shows up here |
|---|---|---|
| Reuse before writing | CLAUDE.md | `translateGormErr` mirrors `translateFindErr`; test fixture mirrors `newTestGoldDao` |
| Branch → PR, never `main` | CLAUDE.md | branch per PR, created in task that opens it |
| Backend only | memory | no frontend changes in any PR |
| Three gates per slice | task-breakdown | each PR: adds value, no regression, test fails without it |
| PR body shape | task-breakdown | What / How to test (curl) / No regression; under 200 words |
| Curl in endpoint PRs | memory | PR2 has curl for every gold endpoint |
| Behaviour tests only | memory | no DB-availability tests; test against real test DB |
| `Id` casing, never `uid` | memory | `userId` throughout; no new `uid` |
| Logging | CLAUDE.md | `logger := s.log(ctx)` bound once |
| Edit tool for source | memory | every Modify step uses Edit, never sed |
| No scaffolding-only PRs | task-breakdown | PR2 combines deps + domain + db-layer + GoldDao into one behavioural slice |

## File map

| Action | File | Responsibility |
|---|---|---|
| Rename | `backend/internal/db/migrations/0001_gold_schema.sql` → `0001_gold_schema.up.sql` | golang-migrate requires `.up.sql` suffix |
| Rename | `backend/internal/db/migrations/0002_chennai_rate_text.sql` → `0002_chennai_rate_text.up.sql` | same |
| Rename | `backend/internal/db/migrations/0003_allow_return_rows.sql` → `0003_allow_return_rows.up.sql` | same |
| Modify | `backend/go.mod` / `backend/go.sum` | add gorm, gorm/driver/postgres, golang-migrate; remove direct pgxpool dep |
| Modify | `backend/internal/db/postgres.go` | `ConnectPostgres` → `*gorm.DB`; `MigratePostgres` → golang-migrate + `convertMigrationHistory`; add `gormZapLogger` |
| Modify | `backend/internal/persistence/gold.go` | `GoldDao` holds `*gorm.DB`; rewrite all methods; add `translateGormErr` |
| Modify | `backend/internal/persistence/persistence.go` | `AttachGold(db *gorm.DB)`; remove `pgxpool` import |
| Modify | `backend/internal/domain/gold.go` | add `gorm:` struct tags + `TableName()` methods; composite PK on GoldPrice |
| Modify | `backend/cmd/serve.go` | update `ConnectPostgres` / `AttachGold` call sites |
| Modify | `backend/internal/persistence/gold_test.go` | swap `pgxpool.Pool` fixture for `*gorm.DB` |
| Create | `docs/feature-deps/PD-061-gorm-postgres.md` | dependency manifest |

## PR sequence

| # | Branch | Tasks | Value (gate 2) | Test that fails without it (gate 3) | No regression (gate 1) |
|---|---|---|---|---|---|
| PR1 | `docs/PD-061-gorm-postgres` | 0 | design on record | — (docs only) | docs only |
| PR2 | `feat/PD-061-impl` | 1–4 | gold endpoints work end-to-end on GORM; `convertMigrationHistory` upgrades existing deployments; SQL files renamed and discovered by golang-migrate | all existing `gold_test.go` tests pass against real test DB | gold endpoints respond identically; Mongo layer untouched |
| PR3 | `feat/PD-061-cleanup` | 5 | `pgxpool` import gone from persistence | `go build ./...` with pgxpool removed from go.mod | no behaviour change |

Each PR branches from `main` after the previous one merges.

---

## Task 0: Land the docs (PR1)

**Files:**

* Create: `docs/prds/PRD-017-gorm-postgres.md`
* Create: `docs/designs/DD-017-gorm-postgres.md`
* Create: `docs/plans/PD-061-gorm-postgres.md`
* Create: `docs/feature-deps/PD-061-gorm-postgres.md`

* [ ] **Step 1: Commit on the docs branch**

WHY: design must be durable before code lands. Feature-deps manifest required
by AGENTS.md before introducing new libraries.

```bash
git checkout -b docs/PD-061-gorm-postgres main
git add docs/prds/PRD-017-gorm-postgres.md \
        docs/designs/DD-017-gorm-postgres.md \
        docs/plans/PD-061-gorm-postgres.md \
        docs/feature-deps/PD-061-gorm-postgres.md
git commit -m "📝 Add PD-061 GORM Postgres migration plan"
git push -u origin docs/PD-061-gorm-postgres
```

Expected: PR created, CI green (docs only).

---

## Task 1: Rename SQL files and add dependencies (PR2 — step 1 of 4)

**Files:**

* Rename: `backend/internal/db/migrations/0001_gold_schema.sql` → `0001_gold_schema.up.sql`
* Rename: `backend/internal/db/migrations/0002_chennai_rate_text.sql` → `0002_chennai_rate_text.up.sql`
* Rename: `backend/internal/db/migrations/0003_allow_return_rows.sql` → `0003_allow_return_rows.up.sql`
* Modify: `backend/go.mod`, `backend/go.sum`

* [ ] **Step 1: Rename SQL migration files**

WHY: golang-migrate's `iofs` driver requires `{version}_{title}.up.sql` —
files without `.up.` are silently skipped, so a fresh database would run zero
migrations. The `//go:embed migrations/*.sql` directive still matches `.up.sql`
files (`*.sql` is a suffix glob, not an exact extension). SQL contents unchanged.

```bash
cd backend/internal/db/migrations
git mv 0001_gold_schema.sql       0001_gold_schema.up.sql
git mv 0002_chennai_rate_text.sql  0002_chennai_rate_text.up.sql
git mv 0003_allow_return_rows.sql  0003_allow_return_rows.up.sql
```

* [ ] **Step 2: Add GORM and golang-migrate**

WHY: deps must resolve before implementation compiles.

```bash
cd backend
go get gorm.io/gorm@latest
go get gorm.io/driver/postgres@latest
go get github.com/golang-migrate/migrate/v4@latest
go get github.com/golang-migrate/migrate/v4/database/pgx/v5@latest
go get github.com/golang-migrate/migrate/v4/source/iofs@latest
go mod tidy
```

* [ ] **Step 3: Verify compile**

```bash
cd backend && go build ./...
```

Expected: zero errors.

---

## Task 2: Domain struct tags (PR2 — step 2 of 4)

**Files:**

* Modify: `backend/internal/domain/gold.go`

* [ ] **Step 1: Add `gorm:` tags to `GoldTransaction`**

WHY: GORM needs column names declared; `TableName()` prevents GORM from
pluralising the type name incorrectly. Nullable columns (`quote_price`,
`bill_amount`, `billed_weight`, `chennai_rate`) stay as pointer types so GORM
writes NULL for nil values, matching the schema.

Locate `GoldTransaction` in `backend/internal/domain/gold.go` and add `gorm:`
tags alongside existing `db:` and `json:` tags (keep all pointer types exactly
as they are in the current struct):

```go
type GoldTransaction struct {
    ID           int64     `db:"id"            gorm:"primaryKey;autoIncrement;column:id"            json:"id"`
    UserID       string    `db:"user_id"        gorm:"column:user_id;not null"                      json:"-"`
    Date         time.Time `db:"txn_date"       gorm:"column:txn_date"                               json:"date"`
    GmPrice      float64   `db:"gm_price"       gorm:"column:gm_price"                               json:"gm_price"`
    GramsBought  float64   `db:"weight_grams"   gorm:"column:weight_grams"                           json:"grams_bought"`
    QuotePrice   *float64  `db:"quote_price"    gorm:"column:quote_price"                            json:"quote_price"`
    BillAmount   *float64  `db:"bill_amount"    gorm:"column:bill_amount"                            json:"bill_amount"`
    ActualPaid   float64   `db:"actual_paid"    gorm:"column:actual_paid"                            json:"actual_paid"`
    BilledWeight *float64  `db:"billed_weight"  gorm:"column:billed_weight"                          json:"billed_weight"`
    ChennaiRate  *string   `db:"chennai_rate"   gorm:"column:chennai_rate"                           json:"chennai_rate"`
    CreatedAt    time.Time `db:"created_at"     gorm:"column:created_at;autoCreateTime"              json:"created_at"`
    UpdatedAt    time.Time `db:"updated_at"     gorm:"column:updated_at;autoUpdateTime"              json:"updated_at"`
}

func (GoldTransaction) TableName() string { return "gold_transactions" }
```

* [ ] **Step 2: Add `gorm:` tags to `GoldPrice`**

WHY: `gold_daily_prices` has composite PK `(user_id, price_date)` — no `id`
column exists. Both PK fields carry `gorm:"primaryKey"`. `GoldPrice` currently
has no `TableName()` method so GORM would guess the wrong table name.

```go
// GoldPrice has a composite PK (user_id, price_date) — no id column.
type GoldPrice struct {
    UserID       string    `db:"user_id"        gorm:"primaryKey;column:user_id"        json:"-"`
    Date         time.Time `db:"price_date"     gorm:"primaryKey;column:price_date"     json:"date"`
    PricePerGram float64   `db:"price_per_gram" gorm:"column:price_per_gram"            json:"price_per_gram"`
    CreatedAt    time.Time `db:"created_at"     gorm:"column:created_at;autoCreateTime" json:"created_at"`
    UpdatedAt    time.Time `db:"updated_at"     gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (GoldPrice) TableName() string { return "gold_daily_prices" }
```

* [ ] **Step 3: Verify compile + domain tests**

```bash
cd backend && go build ./...
cd backend && go test ./internal/domain/...
```

Expected: zero errors, existing tests pass.

---

## Task 3: `ConnectPostgres`, `MigratePostgres`, and history conversion (PR2 — step 3 of 4)

**Files:**

* Modify: `backend/internal/db/postgres.go`
* Modify: `backend/cmd/serve.go`

* [ ] **Step 1: Replace `ConnectPostgres`**

WHY: returning `*gorm.DB` lets every downstream caller drop its `pgxpool` dep.

Current code (`backend/internal/db/postgres.go`, lines 26–37):

```go
func ConnectPostgres(ctx context.Context, uri string, logger *zap.Logger) (*pgxpool.Pool, error) {
    pool, err := pgxpool.New(ctx, uri)
    if err != nil {
        return nil, fmt.Errorf("parse postgres uri: %w", err)
    }
    if err := pool.Ping(ctx); err != nil {
        pool.Close()
        return nil, fmt.Errorf("ping postgres: %w", err)
    }
    logger.Info("connected to postgres")
    return pool, nil
}
```

Replacement:

```go
func ConnectPostgres(ctx context.Context, uri string, logger *zap.Logger) (*gorm.DB, error) {
    db, err := gorm.Open(postgres.Open(uri), &gorm.Config{
        Logger: &gormZapLogger{log: logger},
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

* [ ] **Step 2: Add `gormZapLogger`**

WHY: GORM needs a logger that delegates to zap; slow queries (>200 ms) warn.

Add after the imports block:

```go
type gormZapLogger struct{ log *zap.Logger }

func (g *gormZapLogger) LogMode(_ gormlogger.LogLevel) gormlogger.Interface { return g }
func (g *gormZapLogger) Info(_ context.Context, msg string, args ...any) {
    g.log.Sugar().Infof(msg, args...)
}
func (g *gormZapLogger) Warn(_ context.Context, msg string, args ...any) {
    g.log.Sugar().Warnf(msg, args...)
}
func (g *gormZapLogger) Error(_ context.Context, msg string, args ...any) {
    g.log.Sugar().Errorf(msg, args...)
}
func (g *gormZapLogger) Trace(_ context.Context, begin time.Time, fc func() (string, int64), _ error) {
    elapsed := time.Since(begin)
    sql, rows := fc()
    if elapsed > 200*time.Millisecond {
        g.log.Warn("slow postgres query",
            zap.Duration("elapsed", elapsed),
            zap.String("sql", sql),
            zap.Int64("rows", rows))
    }
}
```

Import alias: `gormlogger "gorm.io/gorm/logger"`.

* [ ] **Step 3: Add `convertMigrationHistory`**

WHY: existing deployments have `schema_migrations(version TEXT, applied_at
TIMESTAMPTZ)`; golang-migrate's pgx driver expects `(version BIGINT, dirty
BOOLEAN)`. Without conversion the driver fails to read the table and reports a
"dirty" or "version not found" error, disabling gold features on upgrade.
`convertMigrationHistory` detects the old format and converts it atomically.
Idempotent: a no-op if `applied_at` column is absent.

Add this function to `backend/internal/db/postgres.go`:

```go
// convertMigrationHistory converts the hand-written schema_migrations table
// (version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ) to golang-migrate's
// format (version BIGINT NOT NULL PRIMARY KEY, dirty BOOLEAN NOT NULL).
// Idempotent: a no-op when applied_at is absent (table already converted
// or missing entirely).
func convertMigrationHistory(ctx context.Context, sqlDB *sql.DB) error {
    var hasOldFormat bool
    if err := sqlDB.QueryRowContext(ctx, `
        SELECT EXISTS (
            SELECT 1 FROM information_schema.columns
            WHERE table_name = 'schema_migrations'
            AND column_name = 'applied_at'
        )
    `).Scan(&hasOldFormat); err != nil {
        return fmt.Errorf("probe schema_migrations: %w", err)
    }
    if !hasOldFormat {
        return nil
    }

    rows, err := sqlDB.QueryContext(ctx,
        `SELECT version FROM schema_migrations ORDER BY version`)
    if err != nil {
        return fmt.Errorf("read old schema_migrations: %w", err)
    }
    defer rows.Close()

    var nums []int64
    for rows.Next() {
        var v string
        if err := rows.Scan(&v); err != nil {
            return err
        }
        // "0001_gold_schema.up.sql" or "0001_gold_schema.sql" → prefix "0001" → 1
        prefix, _, _ := strings.Cut(v, "_")
        n, err := strconv.ParseInt(prefix, 10, 64)
        if err != nil {
            return fmt.Errorf("non-numeric migration prefix %q: %w", v, err)
        }
        nums = append(nums, n)
    }
    if err := rows.Err(); err != nil {
        return err
    }

    tx, err := sqlDB.BeginTx(ctx, nil)
    if err != nil {
        return err
    }
    defer func() { _ = tx.Rollback() }()

    if _, err := tx.ExecContext(ctx, `DROP TABLE schema_migrations`); err != nil {
        return fmt.Errorf("drop old schema_migrations: %w", err)
    }
    if _, err := tx.ExecContext(ctx, `
        CREATE TABLE schema_migrations (
            version BIGINT  NOT NULL PRIMARY KEY,
            dirty   BOOLEAN NOT NULL
        )
    `); err != nil {
        return fmt.Errorf("create new schema_migrations: %w", err)
    }
    for _, n := range nums {
        if _, err := tx.ExecContext(ctx,
            `INSERT INTO schema_migrations (version, dirty) VALUES ($1, false)`, n); err != nil {
            return fmt.Errorf("insert version %d: %w", n, err)
        }
    }
    return tx.Commit()
}
```

Required imports: `"database/sql"`, `"strconv"`, `"strings"`.

* [ ] **Step 4: Replace `MigratePostgres`**

WHY: delegates to golang-migrate after history conversion; replaces ~100 lines
of custom advisory-lock + file-runner code.

Current signature: `func MigratePostgres(ctx context.Context, pool *pgxpool.Pool, logger *zap.Logger) error`

Replacement:

```go
func MigratePostgres(ctx context.Context, db *gorm.DB, logger *zap.Logger) error {
    sqlDB, err := db.DB()
    if err != nil {
        return fmt.Errorf("get sql.DB: %w", err)
    }
    if err := convertMigrationHistory(ctx, sqlDB); err != nil {
        return fmt.Errorf("convert migration history: %w", err)
    }
    src, err := iofs.New(migrationsFS, "migrations")
    if err != nil {
        return fmt.Errorf("open embedded migrations: %w", err)
    }
    driver, err := pgxmigrate.WithInstance(sqlDB, &pgxmigrate.Config{})
    if err != nil {
        return fmt.Errorf("create migrate driver: %w", err)
    }
    m, err := migrate.NewWithInstance("iofs", src, "postgres", driver)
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

Imports to add:

```go
"github.com/golang-migrate/migrate/v4"
"github.com/golang-migrate/migrate/v4/source/iofs"
pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
"gorm.io/driver/postgres"
"gorm.io/gorm"
gormlogger "gorm.io/gorm/logger"
```

Remove: `pgxpool` import, `migrationLockKey` const, `migrationFiles`, `orderMigrations`.

* [ ] **Step 5: Update `cmd/serve.go` call sites**

Current in `backend/cmd/serve.go`:

```go
pool, err := db.ConnectPostgres(ctx, cfg.PostgresURI, logger)
// ...
if err := db.MigratePostgres(ctx, pool, logger); err != nil { ... }
// ...
store.AttachGold(pool)
```

Replacement:

```go
gormDB, err := db.ConnectPostgres(ctx, cfg.PostgresURI, logger)
// ...
if err := db.MigratePostgres(ctx, gormDB, logger); err != nil { ... }
// ...
store.AttachGold(gormDB)
```

* [ ] **Step 6: Verify compile**

```bash
cd backend && go build ./...
```

Expected: zero errors.

---

## Task 4: Rewrite `GoldDao` (PR2 — step 4 of 4)

**Files:**

* Modify: `backend/internal/persistence/gold.go`
* Modify: `backend/internal/persistence/persistence.go`
* Modify: `backend/internal/persistence/gold_test.go`

* [ ] **Step 1: Update `GoldDao` struct, constructor, and `AttachGold`**

WHY: pool is gone; every method calls `s.db.WithContext(ctx)`.

In `backend/internal/persistence/gold.go`, replace struct + constructor:

```go
type GoldDao struct { db *gorm.DB }

func NewGoldDao(db *gorm.DB) *GoldDao { return &GoldDao{db: db} }
```

Add `translateGormErr`:

```go
func translateGormErr(err error) error {
    if errors.Is(err, gorm.ErrRecordNotFound) {
        return ErrNotFound
    }
    return err
}
```

In `backend/internal/persistence/persistence.go`, update `AttachGold`:

Current:

```go
func (s *Store) AttachGold(pool *pgxpool.Pool) {
    if pool != nil {
        s.Gold = NewGoldDao(pool)
    }
}
```

Replacement:

```go
func (s *Store) AttachGold(db *gorm.DB) {
    if db != nil {
        s.Gold = NewGoldDao(db)
    }
}
```

* [ ] **Step 2: Rewrite all `GoldDao` methods**

WHY: every method must use GORM fluent API; raw SQL kept only for
`FirstTransactionDate` and `UpsertPrices` (see DD-017 §9).

Replace each method body per the complete implementations in DD-017 §4.3.
Every method still pins `user_id` explicitly in its `Where` clause.

* [ ] **Step 3: Update test fixture**

Current `gold_test.go` fixture opens a pgx pool:

```go
func newTestGoldDao(t *testing.T) *GoldDao {
    pool, err := pgxpool.New(context.Background(), testPostgresURI)
    // ...
    return NewGoldDao(pool)
}
```

Replacement:

```go
func newTestGoldDao(t *testing.T) *GoldDao {
    db, err := gorm.Open(postgres.Open(testPostgresURI), &gorm.Config{})
    if err != nil {
        t.Fatalf("open test db: %v", err)
    }
    t.Cleanup(func() {
        sqlDB, _ := db.DB()
        _ = sqlDB.Close()
    })
    return NewGoldDao(db)
}
```

All test cases stay identical — only the fixture changes.

* [ ] **Step 4: Run all gold tests**

```bash
cd backend && go test ./internal/persistence/... -run TestGold -v
```

Expected: all existing gold tests pass.

* [ ] **Step 5: Smoke test endpoints on local stack**

```bash
# Start stack
make dev-db && make backend &

# Login
curl -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -H "X-Requested-With: portfolio-dashboard" \
  -d '{"username":"admin","password":"<dev password>"}' | jq .status
# Expected: "ok"

# List gold transactions
curl -s -c jar.txt -b jar.txt http://localhost:8080/api/gold/transactions \
  -H "X-Requested-With: portfolio-dashboard" | jq length
# Expected: 200, array (length ≥ 0)

# Add a gold transaction
curl -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/gold/transactions \
  -H "Content-Type: application/json" \
  -H "X-Requested-With: portfolio-dashboard" \
  -d '{"txn_date":"2026-01-15","gm_price":6500,"weight_grams":10,"actual_paid":66950}' | jq .id
# Expected: numeric id

# Get gold metrics
curl -s -c jar.txt -b jar.txt http://localhost:8080/api/gold/metrics \
  -H "X-Requested-With: portfolio-dashboard" | jq .total_grams
# Expected: 10 (or whatever total is in db)
```

* [ ] **Step 6: Commit and open PR2**

```bash
git checkout -b feat/PD-061-impl main
git add backend/internal/db/migrations/ \
        backend/go.mod backend/go.sum \
        backend/internal/domain/gold.go \
        backend/internal/db/postgres.go \
        backend/cmd/serve.go \
        backend/internal/persistence/gold.go \
        backend/internal/persistence/persistence.go \
        backend/internal/persistence/gold_test.go
git commit -m "♻️ Migrate gold persistence to GORM and golang-migrate"
git push -u origin feat/PD-061-impl
```

PR body (use `--body-file`):

```markdown
## What
Replaces raw pgx/v5 in the gold persistence layer with GORM. ConnectPostgres
returns *gorm.DB; MigratePostgres converts existing schema_migrations history
then delegates to golang-migrate (reads renamed *.up.sql files, advisory lock
built in). GoldDao CRUD rewrites use the GORM fluent API; two methods keep raw
SQL for aggregate and upsert-on-conflict queries. Zero change to callers.

## How to test
1. `cd backend && go test ./internal/persistence/... -run TestGold -v` — all pass
2. `make dev-db && make backend` then:

```bash
curl -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" -H "X-Requested-With: portfolio-dashboard" \
  -d '{"username":"admin","password":"<dev password>"}' | jq .status
curl -s -c jar.txt -b jar.txt http://localhost:8080/api/gold/transactions \
  -H "X-Requested-With: portfolio-dashboard" | jq length
```

## No regression

Mongo layer untouched. All gold endpoints return identical payloads.
Existing deployment: convertMigrationHistory converts schema_migrations on
first boot; subsequent boots are a no-op.

```

---

## Task 5: Remove pgxpool import (PR3)

**Files:**

* Modify: `backend/internal/persistence/gold.go` (remove any remaining pgx imports)
* Modify: `backend/internal/persistence/persistence.go` (remove pgxpool import)
* Modify: `backend/go.mod` (remove direct pgxpool dep if no other package uses it)

* [ ] **Step 1: Verify no pgxpool import remains in persistence**

```bash
/usr/bin/grep -r "pgxpool" backend/internal/persistence/
```

Expected: no output. If any remain, remove them.

* [ ] **Step 2: Remove dead `context.WithTimeout` calls in `gold.go`**

WHY: `GoldDao` no longer creates its own `context.WithTimeout`. The constants
stay in `persistence.go` for the Mongo stores.

```bash
/usr/bin/grep -n "WithTimeout" backend/internal/persistence/gold.go
```

Expected: no output after cleanup.

* [ ] **Step 3: Tidy go.mod**

```bash
cd backend && go mod tidy
/usr/bin/grep "pgxpool" backend/go.mod
```

Expected: absent, or only as an indirect dep via GORM's driver.

* [ ] **Step 4: Final compile + full test run**

```bash
cd backend && go build ./...
cd backend && go test ./...
```

Expected: zero errors, all tests pass.

* [ ] **Step 5: Commit and open PR3**

```bash
git checkout -b feat/PD-061-cleanup main
git add backend/internal/persistence/gold.go \
        backend/internal/persistence/persistence.go \
        backend/go.mod backend/go.sum
git commit -m "♻️ Remove pgxpool from gold persistence layer"
git push -u origin feat/PD-061-cleanup
```

PR body (use `--body-file`):

```markdown
## What
Finalises the GORM migration by removing the last pgxpool imports from the
persistence package and dropping any dead context.WithTimeout calls in GoldDao.

## How to test
1. `cd backend && go build ./...` — zero errors
2. `cd backend && go test ./...` — all pass
3. `/usr/bin/grep -r "pgxpool" backend/internal/persistence/` — no output

## No regression
Behaviour identical to PR2. Mongo stores unaffected; their readTimeout/writeTimeout constants remain.
```

---

## Done

* [x] PRD-017 merged (#440)
* [x] DD-017 merged (#440)
* [x] PD-061 merged — this file (#440)
* [x] feature-deps/PD-061 merged (#440 + #442)
* [x] PR2: full implementation merged (#442)
* [x] PR3: cleanup — no-op; pgxpool fully removed by `go mod tidy` after #442

## Next

Gold layer is on GORM. Any new Postgres-backed feature (new table, new service)
uses `*gorm.DB` from day one — no pgx boilerplate to copy.
