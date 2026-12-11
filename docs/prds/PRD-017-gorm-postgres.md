# PRD-017: Migrate Postgres/gold layer to GORM

* **Status**: Draft v1
* **Owner**: project owner
* **Type**: Product Requirements — the *what* and *why*. The *how* lives in
  the design doc (DD-017) and plan (PD-061).
* **Builds on**: [PRD-003](PRD-003-gold-tracking.md) gold tracking,
  `internal/persistence/gold.go` (pgx), `internal/db/postgres.go` (pgx pool +
  embedded SQL migrations).

---

## 1. Problem

The Postgres layer (gold tracking only) uses raw `pgx/v5` throughout:

* `GoldDao` methods hand-write every SQL string — column lists, `$N`
  placeholders, `RETURNING *` — in `internal/persistence/gold.go`.
* `MigratePostgres` is a custom advisory-lock + `schema_migrations` runner
  in `internal/db/postgres.go` (~100 lines of bookkeeping that have nothing
  to do with the domain).
* Adding a new Postgres-backed feature means duplicating the same
  `pgx.Batch`, `collectAll`/`collectOne`, `context.WithTimeout`, and
  `pgx.ErrNoRows` translation scaffolding.

As the gold feature grows (more queries, more tables, more joins) this
hand-written layer accumulates maintenance cost with no corresponding
correctness benefit — the Mongo side is justified in staying raw because
no mature Go ORM exists for Mongo, but Postgres has GORM, a mature,
well-tested library that eliminates this boilerplate.

---

## 2. Goals

1. **Replace `pgxpool.Pool` with `*gorm.DB`** as the dependency injected
   into `GoldDao` and anything else Postgres-backed.
2. **Replace the custom `MigratePostgres` runner** with an embedded-SQL
   migration approach compatible with GORM (using `go-migrate` or
   `gormigrate`), keeping the existing `internal/db/migrations/*.sql` files
   unchanged so the applied schema is identical.
3. **Rewrite `GoldDao` CRUD** using GORM's fluent API — no raw SQL for
   standard inserts, updates, deletes, and simple selects. Complex queries
   (upsert-on-conflict, `min(txn_date)`) may keep raw SQL via
   `db.Raw`/`db.Exec`.
4. **Preserve all existing security invariants**: every GORM query must
   still pin `user_id` explicitly; no query may read or write a row without
   naming the owner.
5. **Zero change to callers**: `services/gold*.go`,
   `controllers/gold.go`, `cmd/serve.go` see no API change. Only the
   persistence and db packages change.
6. **All existing gold tests pass unchanged** after the migration.

---

## 3. Non-goals (v1)

* **Mongo migration**: Mongo stays on the raw driver — no Go ORM exists
  for it.
* **AutoMigrate**: GORM's struct-driven DDL generator is not used. The
  existing hand-written `*.sql` files remain the schema source of truth.
* **GORM hooks / callbacks**: no `BeforeCreate`, `AfterUpdate`, etc.
  Domain logic stays in the service layer.
* **New gold features**: this is a pure internal refactor. No new
  endpoints, fields, or behaviours ship in this PR sequence.
* **Connection pool tuning**: pool settings (`MaxOpenConns`,
  `MaxIdleConns`) are carried over from the existing pgx defaults; no
  tuning is in scope.

---

## 4. Behaviour changes visible to the owner

None. This is an internal refactor. Every gold endpoint, every error
message, every HTTP status code stays identical. The advisory-lock
migration serialisation is preserved via the chosen migration library.

---

## 5. Data model

No schema changes. The existing tables (`gold_transactions`,
`gold_daily_prices`, `schema_migrations`) are unchanged. GORM struct tags
are added to `domain.GoldTransaction` and `domain.GoldPrice` alongside the
existing `db:` tags (both coexist; pgx `RowToStructByName` reads `db:`,
GORM reads `gorm:`).

```go
type GoldTransaction struct {
    ID           int64     `db:"id"           gorm:"primaryKey;autoIncrement"`
    UserID       string    `db:"user_id"       gorm:"column:user_id;not null"`
    Date         time.Time `db:"txn_date"      gorm:"column:txn_date"`
    GmPrice      float64   `db:"gm_price"      gorm:"column:gm_price"`
    // ... remaining fields follow same pattern
}

func (GoldTransaction) TableName() string { return "gold_transactions" }
```

---

## 6. Migration library choice

| Option | Pros | Cons |
|---|---|---|
| `gormigrate` | GORM-native, Go struct migrations | Forces Go-code migrations; our files are SQL |
| `golang-migrate` | Reads embedded `*.sql` files; advisory lock built-in; widely used | Extra dependency |
| Keep custom runner, swap pool only | Minimal change | Defeats goal 2 |

**Decision**: `golang-migrate` with the `embed` source driver. It reads the
existing `internal/db/migrations/*.sql` files, keeps the advisory-lock
serialisation via its Postgres locking strategy, and requires no changes to
the SQL files.

---

## 7. Error mapping

| pgx (now) | GORM equivalent |
|---|---|
| `pgx.ErrNoRows` → `persistence.ErrNotFound` | `gorm.ErrRecordNotFound` → `persistence.ErrNotFound` |
| `translatePgErr` helper | `translateGormErr` helper (same shape, one-line swap) |

`ErrDuplicate` mapping (unique-index violation) is added to
`translateGormErr` via `pgconn.PgError` code `23505` — same as the Mongo
layer's duplicate detection.

---

## 8. Acceptance criteria

* [ ] `ConnectPostgres` returns `*gorm.DB`; `pgxpool.Pool` is gone from
      all call sites.
* [ ] `MigratePostgres` uses `golang-migrate`; existing `*.sql` files are
      applied in the same order with the same advisory-lock guarantee.
* [ ] `GoldDao` holds `*gorm.DB`; no raw `pool.Query`/`pool.Exec` calls
      remain for standard CRUD.
* [ ] Every `GoldDao` method still pins `user_id` in its `Where` clause.
* [ ] `persistence.ErrNotFound` is returned on no-rows; callers unchanged.
* [ ] All existing `gold_test.go` and `gold_metrics` tests pass.
* [ ] `make backend` starts cleanly; gold endpoints respond correctly on
      a local stack (`make dev-db`).
* [ ] No change to any file outside `internal/db/`, `internal/persistence/`,
      and `internal/domain/gold.go`.
