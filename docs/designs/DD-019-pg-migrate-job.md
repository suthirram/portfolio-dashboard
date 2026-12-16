# DD-019: Postgres schema migration in the migrate job

* **Status**: Draft v1
* **Owner**: project owner
* **Implements**: [PRD-019](../prds/PRD-019-pg-migrate-job.md)
* **Rollout plan**: [PD-063](../plans/PD-063-pg-migrate-job.md)

---

## 1. Overview

| Where | Today | After |
|---|---|---|
| `serve` boot | connect → `MigratePostgres` (advisory lock, 15 s timeout) → gold on/off | connect → gold on/off. No lock. |
| bare `migrate` (Cloud Run Job, post-deploy) | Mongo steps only; prod job has no Postgres env | Postgres schema, then Mongo steps |
| Job's Postgres URL | — | direct Neon host via `POSTGRES_MIGRATE_URI[_DEV]` secret, mapped to `POSTGRES_URI` |
| `convertMigrationHistory` | runs on every boot, no-op since PD-061 | deleted |
| Local / Docker | schema applied by `serve` | `make migrate` / compose `migrate` service |

No schema, API, or Mongo step changes. No new dependencies.

## 2. `serve` (R1)

`connectPostgres` in `cmd/serve.go` keeps its contract — never fatal, `nil`
means gold disabled — but stops after the ping. The 60-second migration
context and its comment go. The pool-close snippet that appears twice
(`serve` shutdown and the old migrate-failure branch) becomes one helper,
`closePostgres(*gorm.DB)`, reused by `migrate`.

A booting instance whose database lacks the schema (a brand-new local DB
before `make migrate`) still enables gold; gold queries then fail with
`500` until the schema is applied. That is a setup error, documented in
`docs/local-setup.md`, and never happens in prod because the job has
already applied every shipped file.

## 3. `migrate` (R2–R4)

`runMigratePending` (`cmd/migrate_pending.go`) calls a new
`migratePostgresSchema(ctx, cfg, logger)` before the Mongo runner:

1. `connectPostgres(ctx, cfg, logger)` — **reused** from `serve`, so
   "unconfigured" and "unreachable" both return `nil` and are logged there.
   `nil` → skip (R3): gold is optional everywhere, and a job without the
   secret must still run the Mongo steps.
2. `db.MigratePostgres(ctx, gormDB, logger)` with the job's signal context.
3. `closePostgres(gormDB)`.

The schema error is held, the Mongo steps run regardless, and the command
returns `errors.Join(schemaErr, mongoErr)` (R4). `run-migrations.sh`
already turns a failed job into a deploy warning, so a broken schema file
does not fail the deploy but is visible.

The schema is not a `migration.Step`: golang-migrate already tracks its own
versions in Postgres `schema_migrations`; a Mongo-side status row would be a
second source of truth.

`cfg` comes from `config.Default()` + `ApplyEnv()`, the same two lines every
`migrate` subcommand in `cmd/migrate.go` uses; `cliSession` keeps its
signature (three callers).

## 4. Connection and lock (R5)

`MigratePostgres` holds a session-level `pg_advisory_lock` for the whole
`Up()`. Through Neon's `-pooler` endpoint (PgBouncer, transaction mode) the
lock and unlock can land on different server connections, so a lock can
outlive its holder. Observed: the 05:48 winner finished in ~1 s, yet the
loser waited the full 15 s. **Hypothesis, not reproduced.** The job runs as
a single task (`--tasks 1 --max-retries 0`), so it has no peer to race; the
direct host removes the leaked-lock risk for the next run.

| Secret | Value | Used by |
|---|---|---|
| `POSTGRES_URI` (existing) | pooled host | service `portfolio-dashboard-api` |
| `POSTGRES_URI_DEV` (existing) | pooled dev host | service `portfolio-dashboard-api-dev` |
| `POSTGRES_MIGRATE_URI` (new) | prod URL with `-pooler` removed from the host | job `portfolio-dashboard-migrate` as `POSTGRES_URI` |
| `POSTGRES_MIGRATE_URI_DEV` (new) | dev URL, direct host | job `portfolio-dashboard-migrate-dev` as `POSTGRES_URI` |

The binary reads only `POSTGRES_URI`; the mapping lives in the job
definition, so no config field is added. Neon gives the direct string in
the console (Connect → uncheck *Connection pooling*).

## 5. Deploy and jobs

`run-migrations.sh` repoints the job with `--image` only, so env and
secrets set once on the job persist across deploys. The owner, once:

* adds `POSTGRES_URI=POSTGRES_MIGRATE_URI:latest` to the prod job;
* creates the dev job (it does not exist yet; the dev deploy skips it) with
  `POSTGRES_URI=POSTGRES_MIGRATE_URI_DEV:latest`.

Commands are in PD-063 Task 2 and `docs/operations.md`.

Order: ops first, then the backend PR. Reversed order is still safe —
without the secret the job skips the schema (R3) and every shipped file is
already applied — but the next schema file would not reach prod.

## 6. Local and Docker (R7)

* `make migrate` → `cd backend && go run . migrate` (schema + Mongo steps,
  same as prod). `make dev` prints it as the first step.
* `docker-compose.yml` gains a one-shot `migrate` service from the backend
  image (`./portfolio-api migrate`); `backend` depends on it with
  `service_completed_successfully`.

## 7. Deleting `convertMigrationHistory` (R6)

It upgrades the pre-PD-061 `schema_migrations` (`version TEXT, applied_at`)
to golang-migrate's (`version BIGINT, dirty BOOLEAN`), and is a no-op once
`applied_at` is gone. Precondition, checked in PD-063 Task 2 on prod, dev
and the owner's local DB:

```sql
SELECT column_name FROM information_schema.columns
WHERE table_name = 'schema_migrations' ORDER BY column_name;
-- expected: dirty, version
```

Evidence already in hand: prod revision `00097` (built after #442) logged
`postgres migrations up to date` on 2026-12-15. A database still in the old
format would make `m.Up()` fail loudly in the job, not silently.

## 8. Tests

Integration tests over real Postgres, following `goldTestStore`: they skip
when no local Postgres is reachable (`make dev-db`), as CI has none. The
provisioning code moves from `persistence/gold_test.go` into a shared
`internal/db/pgtest` helper so both packages reuse it.

| Test | Fails without the change because |
|---|---|
| `connectPostgres` on a fresh database leaves `gold_transactions` absent | today it migrates and creates the table |
| `migratePostgresSchema` on a fresh database creates the tables; a second run returns `nil` | the function does not exist |

No DB-availability or error-path tests (project test policy).
