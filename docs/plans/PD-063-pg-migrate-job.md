# PD-063: Run the Postgres schema migration in the migrate job

* **Status**: Draft v1
* **Owner**: project owner
* **Goal**: No `serve` instance takes golang-migrate's advisory lock, so two
  cold starts can no longer race it and leave one instance answering `503`
  on every gold endpoint (incident 2026-12-16, cookbook
  [gold-storage-unavailable](../cookbook/gold-storage-unavailable.md)
  Cause 5). The schema is applied by the existing post-deploy migrate job
  over a direct (non-pooler) Neon connection.
* **Architecture**: `connectPostgres` (`cmd/serve.go`) stops after the ping.
  Bare `migrate` (`cmd/migrate_pending.go`) reuses `connectPostgres`, runs
  `db.MigratePostgres`, then the Mongo steps, and returns both errors joined.
  The one-off `convertMigrationHistory` is deleted. The jobs get the direct
  URL from new secrets mapped to `POSTGRES_URI`. `make migrate` and a
  compose `migrate` service cover local and Docker. Test-database
  provisioning moves into a shared `internal/db/pgtest` helper.
* **Tech stack**: Go 1.26, cobra, GORM v1, golang-migrate v4 (pgx/v5
  driver), zap; Cloud Run Jobs; Neon Postgres. No new dependencies.
* **Spec**: [PRD-019](../prds/PRD-019-pg-migrate-job.md) /
  [DD-019](../designs/DD-019-pg-migrate-job.md)

## Rules this plan follows

| Rule | Source | How it shows up here |
|---|---|---|
| Reuse before writing | CLAUDE.md | `migrate` reuses `connectPostgres`; `closePostgres` replaces two copies; `pgtest.Database` replaces `goldTestStore`'s inline provisioning |
| Branch → PR, never `main` | CLAUDE.md | one branch per PR |
| Backend only | CLAUDE.md | no frontend change |
| Three gates per slice | task-breakdown | PR sequence table |
| Behaviour tests only | CLAUDE.md | no availability/error-path tests |
| Descriptive names, no `uid` | CLAUDE.md | `gormDB`, `dbURL`, `run` |
| Edit tool for source | CLAUDE.md | every Modify step uses Edit |
| Secrets never in docs | cookbook README | URLs shown as `<direct prod url>` |

## File map

| Action | File | Responsibility |
|---|---|---|
| Create | `docs/prds/PRD-019-pg-migrate-job.md` | requirements |
| Create | `docs/designs/DD-019-pg-migrate-job.md` | design |
| Create | `docs/plans/PD-063-pg-migrate-job.md` | this plan |
| Create | `docs/cookbook/gold-storage-unavailable.md` | incident record (+ README link) |
| Create | `backend/internal/db/pgtest/pgtest.go` | throwaway test databases |
| Modify | `backend/internal/persistence/gold_test.go` | use `pgtest.Database` |
| Modify | `backend/cmd/serve.go` | connect only; `closePostgres` |
| Modify | `backend/cmd/migrate_pending.go` | `migratePostgresSchema`; joined error |
| Create | `backend/cmd/postgres_schema_test.go` | serve does not migrate; migrate applies once |
| Modify | `backend/internal/db/postgres.go` | drop `convertMigrationHistory` |
| Modify | `Makefile` | `make migrate` |
| Modify | `docker-compose.yml` | one-shot `migrate` service |
| Modify | `docs/operations.md` | job secrets, dev job |
| Modify | `docs/local-setup.md` | run `make migrate` once |
| Modify | `CLAUDE.md` | "applied on connect" → migrate job |

## PR sequence

| # | Branch | Tasks | Value (gate 2) | Test that fails without it (gate 3) | No regression (gate 1) |
|---|---|---|---|---|---|
| PR1 | `docs/PD-063-pg-migrate-job` | 0 | design + incident on record | — (docs only) | docs only |
| — | (owner, no PR) | 1 | jobs can reach Postgres directly | precondition query returns `dirty, version` | jobs only gain env; service untouched |
| PR2 | `fix/PD-063-pg-migrate-job` | 2–7 | cold starts can no longer disable gold; schema applied by the job | `TestConnectPostgresDoesNotMigrate`, `TestMigratePostgresSchemaAppliesOnceThenNoOps` (need `make dev-db`; skip in CI, which has no Postgres) | every shipped schema file is already applied in prod/dev; Mongo steps unchanged; gold endpoints unchanged |

PR2 branches from `main` after PR1 merges and Task 1 is done.

---

## Task 0: Land the docs (PR1)

**Files:**

* Create: `docs/prds/PRD-019-pg-migrate-job.md`
* Create: `docs/designs/DD-019-pg-migrate-job.md`
* Create: `docs/plans/PD-063-pg-migrate-job.md`
* Create: `docs/cookbook/gold-storage-unavailable.md`
* Modify: `docs/cookbook/README.md`

* [ ] **Step 1: Commit and open the PR**

WHY: the owner reviews the design before any code changes how prod boots.

```bash
git switch -c docs/PD-063-pg-migrate-job origin/main
git add docs/prds/PRD-019-pg-migrate-job.md docs/designs/DD-019-pg-migrate-job.md \
        docs/plans/PD-063-pg-migrate-job.md \
        docs/cookbook/gold-storage-unavailable.md docs/cookbook/README.md
git commit -m "📝 PD-063: Plan Postgres migration in the job"
git push -u origin docs/PD-063-pg-migrate-job
gh pr create --title "📝 PD-063: Plan moving the Postgres schema migration into the migrate job"
```

---

## Task 1: Owner ops — secrets, jobs, precondition (no PR)

**Files:** none (GCP + Neon only).

* [ ] **Step 1: Confirm every database is in golang-migrate format**

WHY: Task 6 deletes `convertMigrationHistory`; a database still in the
pre-PD-061 format would then fail `m.Up()`. Run on prod and dev (Neon SQL
editor) and local (`docker exec -it portfolio_postgres_dev psql -U portfolio`):

```sql
SELECT column_name FROM information_schema.columns
WHERE table_name = 'schema_migrations' ORDER BY column_name;
```

Expected: `dirty`, `version` (no `applied_at`).

* [ ] **Step 2: Create the direct-URL secrets**

WHY: the job must not take a session advisory lock through PgBouncer
(DD-019 §4). In Neon: Connect → uncheck *Connection pooling* → copy. The
host has no `-pooler`. Read from stdin so the URL stays out of shell
history:

```bash
gcloud secrets create POSTGRES_MIGRATE_URI --data-file=-       # paste <direct prod url>, Ctrl-D
gcloud secrets create POSTGRES_MIGRATE_URI_DEV --data-file=-   # paste <direct dev url>, Ctrl-D
for SECRET in POSTGRES_MIGRATE_URI POSTGRES_MIGRATE_URI_DEV; do
  gcloud secrets add-iam-policy-binding "$SECRET" \
    --member serviceAccount:361268533788-compute@developer.gserviceaccount.com \
    --role roles/secretmanager.secretAccessor
done
```

Expected: `Created version [1] of the secret [...]` twice, two policy
updates.

* [ ] **Step 3: Give the prod job the secret; create the dev job**

WHY: `run-migrations.sh` repoints only `--image`, so env set here persists.
The dev job does not exist yet, so the dev deploy currently skips it.

```bash
REGION=europe-west1
gcloud run jobs update portfolio-dashboard-migrate --region $REGION \
  --update-secrets POSTGRES_URI=POSTGRES_MIGRATE_URI:latest

IMAGE=$(gcloud run services describe portfolio-dashboard-api-dev --region $REGION \
  --format='value(spec.template.spec.containers[0].image)')
gcloud run jobs create portfolio-dashboard-migrate-dev \
  --region $REGION --image "$IMAGE" \
  --command /app/portfolio-api --args migrate \
  --set-env-vars LOG_FORMAT=json,MONGODB_DATABASE=portfolio_dev \
  --set-secrets MONGODB_URI=MONGODB_URI:latest,POSTGRES_URI=POSTGRES_MIGRATE_URI_DEV:latest \
  --service-account 361268533788-compute@developer.gserviceaccount.com \
  --task-timeout 30m --max-retries 0 --tasks 1
```

* [ ] **Step 4: Verify**

```bash
gcloud run jobs describe portfolio-dashboard-migrate --region europe-west1 \
  --format='value(spec.template.spec.template.spec.containers[0].env[].name)'
```

Expected: `LOG_FORMAT;MONGODB_DATABASE;MONGODB_URI;POSTGRES_URI` (order may
differ). The current image still ignores `POSTGRES_URI` in `migrate`; that
changes with PR2.

---

## Task 2: Shared test-database helper (PR2 — step 1 of 6)

**Files:**

* Create: `backend/internal/db/pgtest/pgtest.go`
* Modify: `backend/internal/persistence/gold_test.go`

* [ ] **Step 1: Create the branch**

```bash
git switch -c fix/PD-063-pg-migrate-job origin/main
```

* [ ] **Step 2: Create `pgtest`**

WHY: the new `cmd` tests need the same "skip if no Postgres, create a
database, build its URI" logic `goldTestStore` has inline. They also need an
*empty* database, so the helper can drop it first. One helper, two callers.

```go
// Package pgtest provisions throwaway Postgres databases for integration
// tests over real SQL. Tests skip when no Postgres is reachable; run them
// with `make dev-db` up.
package pgtest

import (
 "net/url"
 "os"
 "testing"

 "gorm.io/driver/postgres"
 "gorm.io/gorm"
 gormlogger "gorm.io/gorm/logger"
)

const localURI = "postgres://portfolio:portfolio@localhost:5432/portfolio?sslmode=disable" //nolint:gosec // local-dev compose credentials

// Database returns the URI of database name on the server at $POSTGRES_URI
// (the local compose server by default), creating it when missing. fresh
// drops it first so the test starts from an empty schema. name must be a
// test constant: it is spliced into DDL.
func Database(t *testing.T, name string, fresh bool) string {
 t.Helper()

 adminURI := os.Getenv("POSTGRES_URI")
 if adminURI == "" {
  adminURI = localURI
 }
 adminDB, err := gorm.Open(postgres.Open(adminURI), &gorm.Config{Logger: gormlogger.Discard})
 if err != nil {
  t.Skipf("postgres not available: %v", err)
 }
 adminSQL, err := adminDB.DB()
 if err != nil {
  t.Fatalf("get sql.DB: %v", err)
 }
 defer func() { _ = adminSQL.Close() }()
 if err := adminSQL.Ping(); err != nil {
  t.Skipf("postgres not available: %v", err)
 }

 if fresh {
  if err := adminDB.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`).Error; err != nil {
   t.Fatalf("drop database %s: %v", name, err)
  }
 }
 var exists bool
 adminDB.Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = ?)`, name).Scan(&exists)
 if !exists {
  if err := adminDB.Exec(`CREATE DATABASE ` + name).Error; err != nil {
   t.Fatalf("create database %s: %v", name, err)
  }
 }

 dbURL, err := url.Parse(adminURI)
 if err != nil {
  t.Fatalf("parse postgres uri: %v", err)
 }
 dbURL.Path = "/" + name
 return dbURL.String()
}
```

* [ ] **Step 3: Point `goldTestStore` at it**

WHY: removes the duplicate provisioning; behaviour is unchanged (same
`portfolio_test` database, not dropped).

Current:

```go
func goldTestStore(t *testing.T) *GoldDao {
 t.Helper()

 adminURI := os.Getenv("POSTGRES_URI")
 if adminURI == "" {
  adminURI = "postgres://portfolio:portfolio@localhost:5432/portfolio?sslmode=disable" //nolint:gosec // local-dev compose credentials
 }

 adminDB, err := gorm.Open(postgres.Open(adminURI), &gorm.Config{Logger: gormlogger.Discard})
 if err != nil {
  t.Skipf("postgres not available: %v", err)
 }
 adminSQL, _ := adminDB.DB()
 if err := adminSQL.Ping(); err != nil {
  t.Skipf("postgres not available: %v", err)
 }
 // Close admin connection only after provisioning is complete.
 defer func() { _ = adminSQL.Close() }()

 var exists bool
 adminDB.Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'portfolio_test')`).Scan(&exists)
 if !exists {
  if err := adminDB.Exec(`CREATE DATABASE portfolio_test`).Error; err != nil {
   t.Fatalf("create test database: %v", err)
  }
 }

 u, err := url.Parse(adminURI)
 if err != nil {
  t.Fatalf("parse postgres uri: %v", err)
 }
 u.Path = "/portfolio_test"
 testURI := u.String()

 testDB, err := gorm.Open(postgres.Open(testURI), &gorm.Config{Logger: gormlogger.Discard})
```

Replacement:

```go
func goldTestStore(t *testing.T) *GoldDao {
 t.Helper()

 testURI := pgtest.Database(t, "portfolio_test", false)
 testDB, err := gorm.Open(postgres.Open(testURI), &gorm.Config{Logger: gormlogger.Discard})
```

Update the doc comment's first line to "goldTestStore connects to the shared
portfolio_test database (see pgtest.Database), migrates it, …", drop the
`net/url` and `os` imports, and add `"portfolio-dashboard/internal/db/pgtest"`.

* [ ] **Step 4: Verify**

```bash
make dev-db && cd backend && go test ./internal/persistence/ -run Gold -count=1
```

Expected: `ok  portfolio-dashboard/internal/persistence` (not `[no tests to run]`, not skipped).

---

## Task 3: `serve` connects without migrating (PR2 — step 2 of 6)

**Files:**

* Modify: `backend/cmd/serve.go`
* Create: `backend/cmd/postgres_schema_test.go`

* [ ] **Step 1: Write the failing test**

WHY: pins R1 — the behaviour whose absence caused the incident. On today's
code `connectPostgres` migrates, so the table exists and the test fails.

```go
package cmd

import (
 "context"
 "testing"
 "time"

 "go.uber.org/zap"
 "gorm.io/gorm"

 "portfolio-dashboard/internal/config"
 "portfolio-dashboard/internal/db/pgtest"
)

// freshSchemaConfig points a config at an empty throwaway database.
func freshSchemaConfig(t *testing.T, name string) config.Config {
 t.Helper()
 cfg := config.Default()
 cfg.PostgresURI = pgtest.Database(t, name, true)
 return cfg
}

func goldTableExists(t *testing.T, gormDB *gorm.DB) bool {
 t.Helper()
 var exists bool
 if err := gormDB.Raw(`SELECT to_regclass('gold_transactions') IS NOT NULL`).Scan(&exists).Error; err != nil {
  t.Fatalf("probe gold_transactions: %v", err)
 }
 return exists
}

func TestConnectPostgresDoesNotMigrate(t *testing.T) {
 // Two cold starts racing golang-migrate's lock left one instance with
 // gold disabled (2026-12-16); serve must leave the schema to the job.
 cfg := freshSchemaConfig(t, "portfolio_cmd_serve_test")
 ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
 defer cancel()

 gormDB := connectPostgres(ctx, cfg, zap.NewNop())
 if gormDB == nil {
  t.Fatal("connectPostgres returned nil for a reachable database")
 }
 defer closePostgres(gormDB)
 if goldTableExists(t, gormDB) {
  t.Error("serve boot created gold_transactions; the schema belongs to the migrate job")
 }
}
```

Run: `cd backend && go test ./cmd/ -run TestConnectPostgresDoesNotMigrate -count=1`
Expected now: build failure `undefined: closePostgres`.

* [ ] **Step 2: Stop migrating in `connectPostgres`; extract `closePostgres`**

WHY: removes the lock from the boot path (R1) and folds the two pool-close
copies into one helper that `migrate` reuses.

Current:

```go
// connectPostgres connects and migrates the gold database. Never fatal: any
// failure returns nil (gold features off) and the server boots without it.
func connectPostgres(ctx context.Context, cfg config.Config, logger *zap.Logger) *gorm.DB {
 ...
 gormDB, err := db.ConnectPostgres(startCtx, cfg.PostgresURI, logger)
 if err != nil {
  logger.Warn("postgres unavailable; gold features disabled", zap.String("error", err.Error()))
  return nil
 }
 // Migration uses a separate 60-second context so the advisory-lock wait
 // (serialising concurrent Cloud Run boots) does not race against the
 // shorter startup ping timeout.
 migrCtx, migrCancel := context.WithTimeout(ctx, 60*time.Second)
 defer migrCancel()
 if err := db.MigratePostgres(migrCtx, gormDB, logger); err != nil {
  logger.Error("postgres migration failed; gold features disabled", zap.String("error", err.Error()))
  if sqlDB, e := gormDB.DB(); e == nil {
   _ = sqlDB.Close()
  }
  return nil
 }
 return gormDB
}
```

Replacement:

```go
// connectPostgres connects to the gold database. Never fatal: any failure
// returns nil (gold features off) and the server boots without it. It never
// migrates: the schema belongs to the single-task `migrate` job (DD-019), so
// concurrent cold starts cannot race golang-migrate's lock.
func connectPostgres(ctx context.Context, cfg config.Config, logger *zap.Logger) *gorm.DB {
 ...
 gormDB, err := db.ConnectPostgres(startCtx, cfg.PostgresURI, logger)
 if err != nil {
  logger.Warn("postgres unavailable; gold features disabled", zap.String("error", err.Error()))
  return nil
 }
 return gormDB
}

// closePostgres releases the gold pool; a close error is not actionable.
func closePostgres(gormDB *gorm.DB) {
 if sqlDB, err := gormDB.DB(); err == nil {
  _ = sqlDB.Close()
 }
}
```

(`...` = the unchanged unconfigured check and `startCtx` lines.)

And in `runServe`, current:

```go
 gormDB := connectPostgres(ctx, cfg, logger)
 if gormDB != nil {
  defer func() {
   if sqlDB, err := gormDB.DB(); err == nil {
    _ = sqlDB.Close()
   }
  }()
 }
```

Replacement:

```go
 gormDB := connectPostgres(ctx, cfg, logger)
 if gormDB != nil {
  defer closePostgres(gormDB)
 }
```

* [ ] **Step 3: Verify**

```bash
cd backend && go test ./cmd/ -run TestConnectPostgresDoesNotMigrate -count=1 -v
```

Expected: `--- PASS: TestConnectPostgresDoesNotMigrate`.

---

## Task 4: `migrate` applies the schema (PR2 — step 3 of 6)

**Files:**

* Modify: `backend/cmd/migrate_pending.go`
* Modify: `backend/cmd/postgres_schema_test.go`

* [ ] **Step 1: Write the failing test**

WHY: pins R2 — the job applies the schema, and a re-run (every deploy) is a
no-op rather than an error.

Append to `postgres_schema_test.go`:

```go
func TestMigratePostgresSchemaAppliesOnceThenNoOps(t *testing.T) {
 cfg := freshSchemaConfig(t, "portfolio_cmd_migrate_test")
 ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
 defer cancel()

 for run := 1; run <= 2; run++ {
  if err := migratePostgresSchema(ctx, cfg, zap.NewNop()); err != nil {
   t.Fatalf("run %d: %v", run, err)
  }
 }

 gormDB := connectPostgres(ctx, cfg, zap.NewNop())
 if gormDB == nil {
  t.Fatal("connectPostgres returned nil for a reachable database")
 }
 defer closePostgres(gormDB)
 if !goldTableExists(t, gormDB) {
  t.Error("migrate did not create gold_transactions")
 }
}
```

Run: `cd backend && go test ./cmd/ -run TestMigratePostgresSchema -count=1`
Expected now: `undefined: migratePostgresSchema`.

* [ ] **Step 2: Add `migratePostgresSchema` and call it first**

WHY: R2–R4. Reuses `connectPostgres` so unconfigured/unreachable is logged
once and skipped; the Mongo steps run even when the schema fails, and both
errors reach the exit code.

Current:

```go
 defer closeSession()

 report, err := migration.NewRunner(store.Migrations, logger).RunPending(ctx, migrationSteps(store, logger))
 logger.Info("migrations finished",
  zap.Strings("ran", report.Ran),
  zap.Strings("skipped", report.Skipped),
  zap.String("held", report.Held),
  zap.String("failed", report.Failed),
 )
 return err
}
```

Replacement:

```go
 defer closeSession()

 // The gold schema goes first; its error is held so the independent Mongo
 // steps still run.
 cfg := config.Default()
 cfg.ApplyEnv()
 schemaErr := migratePostgresSchema(ctx, cfg, logger)

 report, err := migration.NewRunner(store.Migrations, logger).RunPending(ctx, migrationSteps(store, logger))
 logger.Info("migrations finished",
  zap.Strings("ran", report.Ran),
  zap.Strings("skipped", report.Skipped),
  zap.String("held", report.Held),
  zap.String("failed", report.Failed),
 )
 return errors.Join(schemaErr, err)
}

// migratePostgresSchema applies the embedded gold schema (DD-019). It runs
// only here, in the single-task migrate job, never at serve boot. Postgres
// unconfigured or unreachable is skipped, as gold is optional; a migration
// error is returned.
func migratePostgresSchema(ctx context.Context, cfg config.Config, logger *zap.Logger) error {
 gormDB := connectPostgres(ctx, cfg, logger)
 if gormDB == nil {
  return nil
 }
 defer closePostgres(gormDB)
 if err := db.MigratePostgres(ctx, gormDB, logger); err != nil {
  return fmt.Errorf("postgres schema: %w", err)
 }
 return nil
}
```

Add imports `"errors"`, `"fmt"` and `"portfolio-dashboard/internal/db"`.
Update the `runMigratePending` doc comment: "runs the Postgres schema, then
every registered step not yet done …".

* [ ] **Step 3: Verify**

```bash
cd backend && go test ./cmd/ -count=1 -run 'Postgres|Migrat' -v 2>&1 | /usr/bin/grep -E '^(--- |ok|FAIL)'
```

Expected: `--- PASS` for both Postgres tests and the existing migrate tests; `ok`.

---

## Task 5: Delete `convertMigrationHistory` (PR2 — step 4 of 6)

**Files:**

* Modify: `backend/internal/db/postgres.go`

* [ ] **Step 1: Remove the one-off conversion**

WHY: R6. Task 1 Step 1 confirmed every database is converted; keeping it
means ~60 lines of untested code on the migrate path.

Current:

```go
// MigratePostgres converts any legacy schema_migrations table to the
// golang-migrate format, then applies embedded *.up.sql files that have not
// yet been recorded.
func MigratePostgres(ctx context.Context, db *gorm.DB, logger *zap.Logger) error {
 sqlDB, err := db.DB()
 if err != nil {
  return fmt.Errorf("get sql.DB: %w", err)
 }
 if err := convertMigrationHistory(ctx, sqlDB); err != nil {
  return fmt.Errorf("convert migration history: %w", err)
 }
 src, err := iofs.New(migrationsFS, "migrations")
```

Replacement:

```go
// MigratePostgres applies the embedded *.up.sql files golang-migrate has
// not yet recorded. It holds golang-migrate's advisory lock throughout, so
// only the single-task `migrate` job calls it (DD-019), over a direct
// (non-pooler) connection.
func MigratePostgres(_ context.Context, db *gorm.DB, logger *zap.Logger) error {
 sqlDB, err := db.DB()
 if err != nil {
  return fmt.Errorf("get sql.DB: %w", err)
 }
 src, err := iofs.New(migrationsFS, "migrations")
```

Delete the whole `convertMigrationHistory` function and its doc comment, and
drop the now-unused imports `"database/sql"`, `"strconv"`, `"strings"`.

* [ ] **Step 2: Verify**

```bash
cd backend && go vet ./... && go test ./internal/db/ ./internal/persistence/ ./cmd/ -count=1
```

Expected: no vet output; `ok` for all three packages.

---

## Task 6: Local and Docker entry points (PR2 — step 5 of 6)

**Files:**

* Modify: `Makefile`
* Modify: `docker-compose.yml`

* [ ] **Step 1: `make migrate`**

WHY: R7 — a fresh local Postgres no longer gets the schema from `serve`.

Current:

```make
.PHONY: dev dev-db dev-trace prod down backend backend-trace frontend install tidy generate
```

Replacement:

```make
.PHONY: dev dev-db dev-trace prod down backend backend-trace frontend install tidy generate migrate
```

Add after the `backend:` target:

```make
# Apply the Postgres schema and pending Mongo steps (what the deploy job runs)
migrate:
 cd backend && go run . migrate
```

And in `dev:`, current:

```make
 @echo "MongoDB + Postgres running. Now open two terminals:"
```

Replacement:

```make
 @echo "MongoDB + Postgres running. Run 'make migrate' once, then open two terminals:"
```

* [ ] **Step 2: compose `migrate` service**

WHY: `make prod` must apply the schema before the backend serves.

Current:

```yaml
  backend:
    build:
      context: ./backend
      dockerfile: Dockerfile
    container_name: portfolio_backend
    ports:
      - "8080:8080"
    environment:
      MONGODB_URI: mongodb://mongodb:27017/portfolio?replicaSet=rs0
      POSTGRES_URI: postgres://portfolio:portfolio@postgres:5432/portfolio?sslmode=disable
      PORT: 8080
    depends_on:
      mongodb:
        condition: service_healthy
      postgres:
        condition: service_healthy
    restart: unless-stopped
```

Replacement:

```yaml
  # One-shot: Postgres schema + pending Mongo steps before the backend serves
  # (DD-019). Same image as backend.
  migrate:
    build:
      context: ./backend
      dockerfile: Dockerfile
    command: ["./portfolio-api", "migrate"]
    environment:
      MONGODB_URI: mongodb://mongodb:27017/portfolio?replicaSet=rs0
      POSTGRES_URI: postgres://portfolio:portfolio@postgres:5432/portfolio?sslmode=disable
    depends_on:
      mongodb:
        condition: service_healthy
      postgres:
        condition: service_healthy
    restart: "no"

  backend:
    build:
      context: ./backend
      dockerfile: Dockerfile
    container_name: portfolio_backend
    ports:
      - "8080:8080"
    environment:
      MONGODB_URI: mongodb://mongodb:27017/portfolio?replicaSet=rs0
      POSTGRES_URI: postgres://portfolio:portfolio@postgres:5432/portfolio?sslmode=disable
      PORT: 8080
    depends_on:
      migrate:
        condition: service_completed_successfully
    restart: unless-stopped
```

* [ ] **Step 3: Verify**

```bash
docker compose config --quiet && echo compose-ok
make dev-db && make migrate 2>&1 | /usr/bin/grep -E 'postgres migrations up to date|migrations finished'
```

Expected: `compose-ok`; both log lines.

---

## Task 7: Docs, then open PR2 (PR2 — step 6 of 6)

**Files:**

* Modify: `docs/operations.md`
* Modify: `docs/local-setup.md`
* Modify: `CLAUDE.md`

* [ ] **Step 1: `docs/operations.md`**

WHY: the job-creation commands are the runbook for recreating the jobs.

In the "On deploy (Cloud Run Jobs)" block, change both `--set-secrets` lines.

Current (prod, then dev):

```bash
  --set-secrets MONGODB_URI=MONGODB_URI:latest \
```

Replacement (prod / dev respectively):

```bash
  --set-secrets MONGODB_URI=MONGODB_URI:latest,POSTGRES_URI=POSTGRES_MIGRATE_URI:latest \
  --set-secrets MONGODB_URI=MONGODB_URI:latest,POSTGRES_URI=POSTGRES_MIGRATE_URI_DEV:latest \
```

Add after the block's last paragraph:

```markdown
The job also applies the Postgres (gold) schema before the Mongo steps;
`serve` never migrates (DD-019). `POSTGRES_MIGRATE_URI[_DEV]` hold Neon's
**direct** URL (no `-pooler` in the host): golang-migrate's session advisory
lock is unreliable through the pooler. Without the secret the job logs
`postgres unavailable` and skips the schema. A new schema file must work
with the previous revision too: the job runs after traffic has shifted.
```

* [ ] **Step 2: `docs/local-setup.md`**

After the `make dev-db` instructions add:

```markdown
Apply the schema once per fresh database (and after pulling a new
`backend/internal/db/migrations/*.sql`): `make migrate`. The backend does
not migrate on boot; without this, gold endpoints answer `500`.
```

* [ ] **Step 3: `CLAUDE.md`**

Current (`internal/db/postgres.go` bullet):

```markdown
(`internal/db/migrations/*.sql`, applied on connect)
```

Replacement:

```markdown
(`internal/db/migrations/*.sql`, applied by bare `migrate`, never by `serve` — DD-019)
```

Current (`POSTGRES_URI` bullet):

```markdown
Embedded migrations in `internal/db/migrations/` apply on connect.
```

Replacement:

```markdown
Embedded migrations in `internal/db/migrations/` are applied by `make migrate` / the migrate job (the job uses the direct, non-pooler URL).
```

* [ ] **Step 4: Full verify**

```bash
make dev-db && cd backend && go vet ./... && go test ./... -count=1
```

Expected: every package `ok`.

* [ ] **Step 5: Commit, push, open PR2**

```bash
git add backend/internal/db/pgtest/pgtest.go backend/internal/persistence/gold_test.go \
        backend/cmd/serve.go backend/cmd/migrate_pending.go backend/cmd/postgres_schema_test.go \
        backend/internal/db/postgres.go Makefile docker-compose.yml \
        docs/operations.md docs/local-setup.md CLAUDE.md
git commit -m "🐛 PD-063: Migrate Postgres in the job, not at boot"
git push -u origin fix/PD-063-pg-migrate-job
gh pr create --title "🐛 PD-063: Apply the Postgres schema in the migrate job instead of at server boot"
```

PR body (What / How to test / No regression, < 200 words). How to test:
`make dev-db`, `go test ./cmd/ ./internal/persistence/ -count=1`, then the
two-instance check in Task 8 on dev after deploy. No endpoint changes, so
no curl.

---

## Task 8: End-to-end verification

* [ ] **Scenario 1 — job migrates.** After PR2 deploys to prod:

```bash
gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="portfolio-dashboard-migrate" AND jsonPayload.msg=~"postgres|migrations finished"' \
  --project portfolio-dashboard-suthir --limit 5 --format='value(timestamp,jsonPayload.msg)'
```

Expected: `connected to postgres`, `postgres migrations up to date`,
`migrations finished` from the latest execution.

* [ ] **Scenario 2 — concurrent cold starts keep gold.** Dev
(`portfolio-dashboard-api-dev`) deploys with `--max-instances 1`, which can
never start two instances, so the check passes even without the fix. Open
it up temporarily: `--concurrency 1` makes Cloud Run start one instance per
in-flight request, and `--min-instances 0` lets the new revision start cold.

```bash
REGION=europe-west1
gcloud run services describe portfolio-dashboard-api-dev --region $REGION \
  --format='value(spec.template.spec.containerConcurrency)'   # note it, for the restore below
gcloud run services update portfolio-dashboard-api-dev --region $REGION \
  --max-instances 4 --concurrency 1 --min-instances 0
SINCE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
DEV=$(gcloud run services describe portfolio-dashboard-api-dev --region $REGION --format='value(status.url)')
for i in 1 2 3 4; do curl -s -o /dev/null -w '%{http_code}\n' "$DEV/api/branding" & done; wait
sleep 20
gcloud logging read "resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"portfolio-dashboard-api-dev\" AND timestamp>=\"$SINCE\" AND jsonPayload.msg=~\"postgres\"" \
  --project portfolio-dashboard-suthir --limit 20 --format='value(labels.instanceId,jsonPayload.msg)' | sort | uniq -c
```

Expected: `connected to postgres` from **at least two distinct instance
IDs** (otherwise the scenario is not verified: re-run the curl burst), and
no `migrations` or `migration failed` lines. Then, logged in, load the gold
page several times. Every `/api/gold/*` call returns `200`.

Restore the deploy settings (`deploy-dev.yml` sets `--max-instances 1`; the
next dev deploy would restore it too):

```bash
gcloud run services update portfolio-dashboard-api-dev --region $REGION \
  --max-instances 1 --concurrency <value noted above>
```

Expected: `gcloud run services describe portfolio-dashboard-api-dev --region $REGION --format='value(spec.template.metadata.annotations)'`
shows `autoscaling.knative.dev/maxScale=1`.

* [ ] **Scenario 3 — Postgres unreachable.** Locally, against a scratch
Mongo database:

```bash
docker stop portfolio_postgres_dev
cd backend && MONGODB_DATABASE=pd063_scratch go run . migrate; echo "exit=$?"
docker start portfolio_postgres_dev
```

Expected: `postgres unavailable; gold features disabled` warning,
`migrations finished`, `exit=0`.

---

## Done

* [ ] PR1 docs merged
* [ ] Task 1 ops done (secrets, prod job env, dev job)
* [ ] PR2 merged and deployed
* [ ] Task 8 scenarios pass; cookbook entry Cause 5 marked resolved

## Next

Cookbook items still open in the same entry: `FirstTransactionDate` NULL
scan and GORM error logging. Option 4 (runtime gold reconnect) stays parked
unless a boot-time connect failure recurs.
