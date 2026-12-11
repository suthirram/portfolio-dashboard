# PD-061: GORM Postgres migration — dependency manifest

* **Status**: Draft
* **Owner**: project owner
* **Requirements**: [PRD-017](../prds/PRD-017-gorm-postgres.md)
* **Design**: [DD-017](../designs/DD-017-gorm-postgres.md)
* **Plan**: [PD-061](../plans/PD-061-gorm-postgres.md)

## 1. Libraries and images

### Added

| Library | Version | Justification |
|---|---|---|
| `gorm.io/gorm` | v1.x | Core ORM; replaces raw pgx boilerplate in `GoldDao`; standard CRUD without hand-written SQL strings |
| `gorm.io/driver/postgres` | v1.x | GORM's Postgres driver; wraps pgx v5 internally — no second Postgres client introduced |
| `github.com/golang-migrate/migrate/v4` | v4.x | Migration runner; replaces ~100-line custom advisory-lock + file-runner in `internal/db/postgres.go` |
| `github.com/golang-migrate/migrate/v4/database/pgx/v5` | v4.x | golang-migrate database driver for pgx v5 |
| `github.com/golang-migrate/migrate/v4/source/iofs` | v4.x | golang-migrate source driver that reads embedded `*.sql` files via `embed.FS` |

### Removed (direct imports)

| Library | Reason |
|---|---|
| `github.com/jackc/pgx/v5/pgxpool` | Replaced by `*gorm.DB`; pgx v5 remains as a transitive dep via GORM's driver |

No new container images, browser scripts, or external service endpoints.

## 2. External service scope

No change. Yahoo Finance remains the only external financial-data provider.
No new network endpoints are introduced by GORM or golang-migrate — both
libraries communicate only with the existing Postgres instance already
configured via `POSTGRES_URI`.

## 3. Security notes

* `gorm.io/driver/postgres` wraps `pgx/v5` — the same driver already in use.
  No new Postgres authentication mechanism is introduced.
* GORM parameterises all queries by default; raw SQL used in two methods
  (`FirstTransactionDate`, `UpsertPrices`) uses `?` placeholders, not
  string interpolation.
* golang-migrate's advisory lock uses the same `pg_advisory_lock` mechanism
  as the hand-written runner it replaces.

## 4. Licence summary

| Library | Licence |
|---|---|
| `gorm.io/gorm` | MIT |
| `gorm.io/driver/postgres` | MIT |
| `github.com/golang-migrate/migrate/v4` | MIT |
