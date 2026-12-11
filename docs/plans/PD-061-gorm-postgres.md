# PD-061: Migrate Postgres / gold layer to GORM

* **Status**: Draft v1
* **Owner**: project owner
* **Goal**: Replace raw `pgx/v5` in the gold persistence layer with GORM and
  replace the hand-written `MigratePostgres` runner with `golang-migrate`.
  Zero change to callers; all gold endpoints behave identically after the
  migration. No new features ship in this sequence.
* **Architecture**: `ConnectPostgres` returns `*gorm.DB` instead of
  `*pgxpool.Pool`. `MigratePostgres` delegates to `golang-migrate` with the
  `iofs` source driver reading the existing embedded `*.sql` files.
  `GoldDao` holds `*gorm.DB`; standard CRUD rewrites use the fluent GORM
  API; two methods (`FirstTransactionDate`, `UpsertPrices`) keep raw SQL via
  `db.Raw`/`db.Exec`. Domain structs gain `gorm:` tags alongside `db:` tags.
* **Tech stack**: Go 1.26, `gorm.io/gorm` v1, `gorm.io/driver/postgres` v1,
  `github.com/golang-migrate/migrate/v4` v4. `pgxpool` import removed from
  `internal/db` and `internal/persistence`.
* **Spec**: [PRD-017](../prds/PRD-017-gorm-postgres.md) /
  [DD-017](../designs/DD-017-gorm-postgres.md)

## Rules this plan follows

| Rule | Source | How it shows up here |
|---|---|---|
| Reuse before writing | CLAUDE.md | `translateGormErr` mirrors `translateFindErr`; test fixture mirrors `newTestGoldDao` |
| Branch → PR, never `main` | CLAUDE.md | branch per PR, created in task that opens it |
| Backend only | memory | no frontend changes in any PR |
| Three gates per slice | task-breakdown | each PR: adds value, no regression, test fails without it |
| PR body shape | task-breakdown | What / How to test (curl) / No regression; under 200 words |
| Curl in endpoint PRs | memory | PR3 has curl for every gold endpoint |
| Behaviour tests only | memory | no DB-availability tests; test against real test DB |
| `Id` casing, never `uid` | memory | `userId` throughout; no new `uid` |
| Logging | CLAUDE.md | `logger := s.log(ctx)` bound once |
| Edit tool for source | memory | every Modify step uses Edit, never sed |

## File map

| Action | File | Responsibility |
|---|---|---|
| Modify | `backend/go.mod` / `backend/go.sum` | add gorm, gorm/driver/postgres, golang-migrate; remove direct pgx dep from persistence |
| Modify | `backend/internal/db/postgres.go` | `ConnectPostgres` → `*gorm.DB`; `MigratePostgres` → golang-migrate; add `gormZapLogger` |
| Modify | `backend/internal/persistence/gold.go` | `GoldDao` holds `*gorm.DB`; rewrite all methods; add `translateGormErr` |
| Modify | `backend/internal/persistence/persistence.go` | `AttachGold(db *gorm.DB)`; remove `pgxpool` import |
| Modify | `backend/internal/domain/gold.go` | add `gorm:` struct tags + `TableName()` methods |
| Modify | `backend/cmd/serve.go` | update `ConnectPostgres` / `AttachGold` call sites |
| Modify | `backend/internal/persistence/gold_test.go` | swap `pgxpool.Pool` fixture for `*gorm.DB` |

## PR sequence

| # | Branch | Tasks | Value (gate 2) | Test that fails without it (gate 3) | No regression (gate 1) |
|---|---|---|---|---|---|
| PR1 | `docs/PD-061-gorm-postgres` | 0 | design on record | — (docs only) | docs only |
| PR2 | `feat/PD-061-deps-domain` | 1–2 | GORM + golang-migrate added; domain structs have `gorm:` tags; project compiles | `TestGoldTransactionTableName`, `TestGoldPriceTableName` | no behaviour change; existing code still compiles |
| PR3 | `feat/PD-061-db-layer` | 3–4 | `ConnectPostgres` and `MigratePostgres` use GORM/golang-migrate; `GoldDao` fully ported | all existing `gold_test.go` tests pass against real test DB | gold endpoints respond identically; Mongo layer untouched |
| PR4 | `feat/PD-061-cleanup` | 5 | `pgxpool` import gone; `readTimeout`/`writeTimeout` removed from `GoldDao` context | `TestNoPgxpoolImportInPersistence` (import-graph check) | no behaviour change |

Each PR branches from `main` after the previous one merges.

---

## Task 0: Land the docs (PR1)

**Files:**

* Create: `docs/prds/PRD-017-gorm-postgres.md`
* Create: `docs/designs/DD-017-gorm-postgres.md`
* Create: `docs/plans/PD-061-gorm-postgres.md`

* [ ] **Step 1: Commit on the docs branch**

WHY: design must be durable before code lands.

```bash
git checkout -b docs/PD-061-gorm-postgres main
git add docs/prds/PRD-017-gorm-postgres.md \
        docs/designs/DD-017-gorm-postgres.md \
        docs/plans/PD-061-gorm-postgres.md
git commit -m "📝 Add PD-061 GORM Postgres migration plan"
git push -u origin docs/PD-061-gorm-postgres
gh pr create \
  --title "📝 Add PD-061 plan: migrate Postgres layer to GORM" \
  --body "$(cat <<'EOF'
## What
Design record for migrating the gold persistence layer from raw pgx to GORM and from a hand-written migration runner to golang-migrate.

## How to test
Read the docs.

## No regression
Docs only.
EOF
)"
```

Expected: PR created, CI green (docs only).

---

## Task 1: Add dependencies (PR2 — step 1 of 2)

**Files:**

* Modify: `backend/go.mod`, `backend/go.sum`

* [ ] **Step 1: Add GORM and golang-migrate**

WHY: deps must land before the implementation so the compiler resolves
imports when the code changes arrive.

```bash
cd backend
go get gorm.io/gorm@latest
go get gorm.io/driver/postgres@latest
go get github.com/golang-migrate/migrate/v4@latest
go get github.com/golang-migrate/migrate/v4/database/pgx/v5@latest
go get github.com/golang-migrate/migrate/v4/source/iofs@latest
go mod tidy
```

* [ ] **Step 2: Verify project still compiles**

```bash
cd backend && go build ./...
```

Expected: zero errors.

---

## Task 2: Domain struct tags (PR2 — step 2 of 2)

**Files:**

* Modify: `backend/internal/domain/gold.go`

* [ ] **Step 1: Add `gorm:` tags to `GoldTransaction`**

WHY: GORM needs column names declared; `TableName()` prevents GORM from
pluralising the type name incorrectly.

Locate the current `GoldTransaction` struct in `backend/internal/domain/gold.go`
and add `gorm:` tags alongside existing `db:` tags (complete replacement of
the struct, keeping all existing fields):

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
```

* [ ] **Step 2: Add `gorm:` tags to `GoldPrice`**

```go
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

* [ ] **Step 3: Verify compile + existing tests unchanged**

```bash
cd backend && go build ./...
cd backend && go test ./internal/domain/...
```

Expected: zero errors, existing tests pass.

* [ ] **Step 4: Commit and open PR2**

```bash
git checkout -b feat/PD-061-deps-domain main
git add backend/go.mod backend/go.sum backend/internal/domain/gold.go
git commit -m "✨ Add GORM deps and gorm struct tags to gold domain"
git push -u origin feat/PD-061-deps-domain
gh pr create \
  --title "✨ Add GORM + golang-migrate deps; gold domain gorm tags" \
  --body "$(cat <<'EOF'
## What
Adds gorm.io/gorm, gorm.io/driver/postgres and golang-migrate as dependencies. Adds gorm: struct tags and TableName() to GoldTransaction and GoldPrice — required by the GoldDao rewrite in the next slice.

## How to test
1. `cd backend && go build ./...` — zero errors
2. `cd backend && go test ./internal/domain/...` — passes

## No regression
No logic changes; db: tags intact; existing pgx code compiles unchanged.
EOF
)"
```

Expected: PR created, CI green.

---

## Task 3: `ConnectPostgres` and `MigratePostgres` (PR3 — step 1 of 2)

**Files:**

* Modify: `backend/internal/db/postgres.go`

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

WHY: GORM needs a logger that bridges to zap; slow queries (>200 ms) warn.

Add after the imports block:

```go
type gormZapLogger struct{ log *zap.Logger }

func (g *gormZapLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface { return g }
func (g *gormZapLogger) Info(_ context.Context, msg string, args ...any) {
    g.log.Sugar().Infof(msg, args...)
}
func (g *gormZapLogger) Warn(_ context.Context, msg string, args ...any) {
    g.log.Sugar().Warnf(msg, args...)
}
func (g *gormZapLogger) Error(_ context.Context, msg string, args ...any) {
    g.log.Sugar().Errorf(msg, args...)
}
func (g *gormZapLogger) Trace(_ context.Context, begin time.Time, fc func() (string, int64), err error) {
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

* [ ] **Step 3: Replace `MigratePostgres`**

WHY: `golang-migrate` reads existing `*.sql` files, keeps advisory-lock
serialisation, and replaces ~100 lines of custom bookkeeping.

Current signature: `func MigratePostgres(ctx context.Context, pool *pgxpool.Pool, logger *zap.Logger) error`

Replacement:

```go
func MigratePostgres(ctx context.Context, db *gorm.DB, logger *zap.Logger) error {
    src, err := iofs.New(migrationsFS, "migrations")
    if err != nil {
        return fmt.Errorf("open embedded migrations: %w", err)
    }
    sqlDB, err := db.DB()
    if err != nil {
        return fmt.Errorf("get sql.DB for migrate: %w", err)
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

* [ ] **Step 4: Update `cmd/serve.go` call sites**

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

* [ ] **Step 5: Verify compile**

```bash
cd backend && go build ./...
```

Expected: zero errors.

---

## Task 4: Rewrite `GoldDao` (PR3 — step 2 of 2)

**Files:**

* Modify: `backend/internal/persistence/gold.go`
* Modify: `backend/internal/persistence/persistence.go`
* Modify: `backend/internal/persistence/gold_test.go`

* [ ] **Step 1: Update `GoldDao` struct, constructor, and `AttachGold`**

WHY: the pool is gone; every method will call `s.db.WithContext(ctx)`.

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
make dev-db

# Login
curl -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -H "X-Requested-With: portfolio-dashboard" \
  -d '{"username":"admin","password":"<dev password>"}' | jq .status

# List gold transactions
curl -s -c jar.txt -b jar.txt http://localhost:8080/api/gold/transactions \
  -H "X-Requested-With: portfolio-dashboard" | jq length
# Expected: 200, array

# Add a gold transaction
curl -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/gold/transactions \
  -H "Content-Type: application/json" \
  -H "X-Requested-With: portfolio-dashboard" \
  -d '{"txn_date":"2026-01-15","gm_price":6500,"weight_grams":10,"quote_price":65000,"bill_amount":66950,"actual_paid":66950,"billed_weight":10}' | jq .id
# Expected: numeric id

# Get gold metrics
curl -s -c jar.txt -b jar.txt http://localhost:8080/api/gold/metrics \
  -H "X-Requested-With: portfolio-dashboard" | jq .total_grams
# Expected: 10
```

* [ ] **Step 6: Commit and open PR3**

```bash
git checkout -b feat/PD-061-db-layer main
git add backend/internal/db/postgres.go \
        backend/internal/persistence/gold.go \
        backend/internal/persistence/persistence.go \
        backend/internal/persistence/gold_test.go \
        backend/cmd/serve.go
git commit -m "♻️ Replace pgx with GORM in Postgres/gold layer"
git push -u origin feat/PD-061-db-layer
gh pr create \
  --title "♻️ Migrate gold persistence to GORM and golang-migrate" \
  --body "$(cat <<'EOF'
## What
Replaces raw pgx/v5 in the gold layer with GORM. ConnectPostgres returns *gorm.DB; MigratePostgres delegates to golang-migrate (reads existing *.sql files, keeps advisory-lock serialisation). GoldDao CRUD rewrites use the GORM fluent API; two methods keep raw SQL for aggregate and upsert-on-conflict queries.

## How to test
1. `cd backend && go test ./internal/persistence/... -run TestGold -v` — all pass
2. `make dev-db && make backend` — server starts, gold endpoints respond
```bash
curl -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" -H "X-Requested-With: portfolio-dashboard" \
  -d '{"username":"admin","password":"<dev password>"}' | jq .status
curl -s -c jar.txt -b jar.txt http://localhost:8080/api/gold/transactions \
  -H "X-Requested-With: portfolio-dashboard" | jq length
```

## No regression

Mongo layer untouched. All gold endpoints return identical payloads. Existing migration files applied by golang-migrate in same order; schema_migrations table compatible.
EOF
)"

```

Expected: PR created, CI green.

---

## Task 5: Remove pgxpool import (PR4)

**Files:**
* Modify: `backend/internal/persistence/gold.go` (remove any remaining pgx imports)
* Modify: `backend/internal/persistence/persistence.go` (remove pgxpool import)
* Modify: `backend/go.mod` (remove direct pgxpool dep if no other package uses it)

* [ ] **Step 1: Verify no pgxpool import remains in persistence**

```bash
/usr/bin/grep -r "pgxpool" backend/internal/persistence/
```

Expected: no output. If any remain, remove them.

* [ ] **Step 2: Remove `readTimeout`/`writeTimeout` from GoldDao context**

WHY: GoldDao no longer creates its own `context.WithTimeout`. Confirm the
constants are only used by Mongo stores, then leave them in `persistence.go`
(they serve `HoldingStore` etc.). Remove any dead `context.WithTimeout` calls
in `gold.go` only.

```bash
/usr/bin/grep -n "WithTimeout" backend/internal/persistence/gold.go
```

Expected: no output after cleanup.

* [ ] **Step 3: Tidy go.mod**

```bash
cd backend && go mod tidy
```

Verify `pgxpool` is not a direct dep of `internal/persistence` or `internal/db`:

```bash
/usr/bin/grep "pgxpool" backend/go.mod
```

Expected: absent, or only as an indirect dep via GORM's driver.

* [ ] **Step 4: Final compile + full test run**

```bash
cd backend && go build ./...
cd backend && go test ./...
```

Expected: zero errors, all tests pass.

* [ ] **Step 5: Commit and open PR4**

```bash
git checkout -b feat/PD-061-cleanup main
git add backend/internal/persistence/gold.go \
        backend/internal/persistence/persistence.go \
        backend/go.mod backend/go.sum
git commit -m "♻️ Remove pgxpool from gold persistence layer"
git push -u origin feat/PD-061-cleanup
gh pr create \
  --title "♻️ Remove pgxpool import from gold persistence layer" \
  --body "$(cat <<'EOF'
## What
Finalises the GORM migration by removing the last pgxpool imports from the persistence package and dropping any dead context.WithTimeout calls in GoldDao.

## How to test
1. `cd backend && go build ./...` — zero errors
2. `cd backend && go test ./...` — all pass
3. `grep -r "pgxpool" backend/internal/persistence/` — no output

## No regression
Behaviour identical to PR3. Mongo stores unaffected; their readTimeout/writeTimeout constants remain.
EOF
)"
```

Expected: PR created, CI green.

---

## Done

* [ ] PRD-017 merged
* [ ] DD-017 merged
* [ ] PD-061 merged (this file)
* [ ] PR2: deps + domain tags merged
* [ ] PR3: db layer + GoldDao rewrite merged
* [ ] PR4: cleanup merged

## Next

Gold layer is on GORM. Any new Postgres-backed feature (new table, new service)
uses `*gorm.DB` from day one — no pgx boilerplate to copy.
