# PRD-019: Run the Postgres schema migration in the migrate job, not at boot

* **Status**: Draft v1
* **Owner**: project owner
* **Type**: Product Requirements — the *what* and *why*. The *how* lives in
  the design doc (DD-019) and plan (PD-063).
* **Builds on**: [PRD-017](PRD-017-gorm-postgres.md) (golang-migrate runner),
  [PRD-014](PRD-014-tracked-migrations.md) (tracked `migrate` job),
  cookbook [gold-storage-unavailable](../cookbook/gold-storage-unavailable.md)
  (Cause 5).

---

## 1. Problem

Every `serve` instance applies the embedded Postgres schema when it boots
(`connectPostgres` → `db.MigratePostgres`). golang-migrate takes a Postgres
advisory lock first, even when nothing is pending, and gives up after 15 s.

On 2026-12-16 at 05:48 UTC the prod service was scaled to zero. A phone
opened the app and sent two requests at once, so Cloud Run cold-started two
instances. Both raced for the lock. One won; the other timed out, logged
`postgres migration failed; gold features disabled`, and answered `503` on
every `/api/gold/*` call for 17 minutes until Cloud Run scaled it down.
Postgres itself was healthy the whole time.

The prod `POSTGRES_URI` is Neon's pooled (`-pooler`) endpoint. Session
advisory locks are unreliable through PgBouncer transaction pooling, which
is the likely reason the lock outlived the winner's 1-second migration
(hypothesis, see DD-019 §4).

Any cold start or deploy that receives two or more requests at once can
repeat this.

## 2. Goals

* G1. No `serve` instance ever takes the migration lock; a boot never
  disables gold because another instance is migrating.
* G2. Schema changes still reach every environment: the `migrate` Cloud Run
  Job (already run after every deploy) applies them.
* G3. The job migrates over a direct (non-pooler) connection.
* G4. Local dev and the Docker stack still get the schema with one command.

## 3. Non-goals

* Changing the schema, the gold features or the Mongo migration steps.
* Making gold recover at runtime after a failed boot connect (option 4 of
  the incident analysis; separate decision).
* Fixing the other cookbook defects (empty-ledger scan, GORM error logging).

## 4. Requirements

| # | Requirement |
|---|---|
| R1 | `serve` connects to Postgres and never runs `MigratePostgres`. Connect failure still disables gold, as today. |
| R2 | Bare `migrate` applies the embedded Postgres schema before the Mongo steps. Re-running with nothing pending is a no-op. |
| R3 | Postgres unconfigured or unreachable in `migrate`: log and skip the schema, still run the Mongo steps. |
| R4 | A schema migration error makes `migrate` exit non-zero after the Mongo steps have run. |
| R5 | The prod and dev migrate jobs read the direct Neon URL from a new secret (`POSTGRES_MIGRATE_URI` / `POSTGRES_MIGRATE_URI_DEV`), exposed to the binary as `POSTGRES_URI`. |
| R6 | The one-off `convertMigrationHistory` (PD-061) is deleted; every live database is already converted. |
| R7 | `make migrate` and the Docker stack apply the schema before the backend serves. |

## 5. Constraint the owner accepts

The deploy runs the job **after** the new revision takes traffic. A future
schema file must therefore be backward compatible with the previous
revision (expand first, contract in a later release), or the new code may
briefly run against the old schema. Today's three files are all applied, so
this only binds future migrations.

## 6. Success

* Two `serve` instances booting together both log `connected to postgres`
  and serve `/api/gold/*` with `200`.
* After a deploy, the migrate job log shows `postgres migrations up to date`.
