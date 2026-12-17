# Gold page shows no rates: every /gold endpoint returns 503

* Status: Investigating
* Last verified: 2026-12-17 (prod: Causes 5–6, migrate job); local Causes 1–3 not re-verified
* Environment: local dev — Docker `postgres:17-alpine` (`portfolio_postgres_dev`), backend via `go run . serve`, GORM gold layer (#442). Production: Cloud Run `portfolio-dashboard-api` (europe-west1) + Neon; incident 2026-12-16 checked via Cloud Logging (Cause 5).
* Related: [DD-003](../designs/DD-003-physical-gold-tracking.md), `backend/internal/db/postgres.go`, `backend/internal/persistence/gold.go`

## Problem and trigger

The Gold page loads no prices, transactions or metrics. Every gold endpoint
answers `503 {"error":"gold storage unavailable"}`, which is `goldGate`'s
response when the server booted without a Postgres handle.

A separate defect in the same layer: `GET /gold/missing-dates` fails for a
user with no gold purchases (see Cause 2).

## Reproduction and diagnostic aids

From a logged-in browser tab on `http://localhost:3000` (DevTools console):

```js
await Promise.all(['/api/gold/prices', '/api/gold/missing-dates'].map(path =>
  fetch(path, { credentials: 'include' }).then(res => `${path} ${res.status}`)))
// observed: both 503 "gold storage unavailable"
```

Check Postgres itself and a fresh boot, without touching the running server:

```bash
docker ps --filter name=portfolio_postgres_dev
pg_isready -h localhost -p 5432          # observed: accepting connections
cd backend && go build -o /tmp/pd-serve . && (PORT=8099 /tmp/pd-serve serve > /tmp/pd.log 2>&1 &) \
  && sleep 12 && pkill -f '/tmp/pd-serve' ; grep -iE 'postgres|migrat' /tmp/pd.log
# observed: "connected to postgres", "postgres migrations up to date"
```

Empty-ledger defect:

```bash
cd backend && go test ./internal/persistence/ -run TestGoldFirstTransactionDate -v
# observed: sql: Scan error on column index 0, name "min": unsupported Scan,
#           storing driver.Value type <nil> into type *time.Time
```

## Cause and evidence

1. **503s (local):** the backend on :8080 (started 2026-12-15 22:40) has gold
   disabled, so its Postgres connect or migrate failed at boot. Postgres had
   been up since 2026-12-14 and a fresh boot at 2026-12-16 00:04 connects and
   migrates cleanly, so the failure was transient at that boot. *Hypothesis,
   unconfirmed:* the startup error is not visible because the original
   process's log is in the owner's terminal.
2. **Empty ledger:** after the GORM migration, `GoldDao.FirstTransactionDate`
   scans `SELECT min(txn_date)` into `*time.Time` via `Raw(...).Scan(&d)`.
   For a user with no purchases `min` is NULL, which GORM cannot store, so
   `GoldService.MissingDates` returns an error instead of an empty list.
3. **Errors are not logged:** `gormZapLogger.Trace` ignores its `err`
   argument, so failing GORM queries leave no server log line.
4. **Neon + GORM (hypothesis, not checked):** a Neon *pooled* URL routes
   through PgBouncer in transaction mode; pgx's default prepared-statement
   cache can fail there. Only relevant if production also returns 503/500.

5. **503s (prod, 2026-12-16 05:48–06:05 UTC = 06:48–07:05 CET), confirmed
   from Cloud Run logs:** Postgres was *not* down. Two instances of revision
   `portfolio-dashboard-api-00097-rqw` cold-started together at 05:48:33Z,
   both connected to Postgres, and raced the boot migration. Instance
   `…04d26cd4` took the migration lock ("postgres migrations up to date");
   instance `…bc060a02` waited 15 s and logged
   `postgres migration failed; gold features disabled  run migrations: timeout: can't acquire database lock`.
   Gold is decided once at boot, so that instance served 503 on every
   `/api/gold/*` request until Cloud Run scaled it down (shutdown 06:05:01Z).
   The next cold start (06:32Z) migrated cleanly on both instances.
   Trigger: the service had scaled to zero (no logs 03:00–05:48Z;
   min-instances 0, maxScale 4). A phone opening the app at 05:48:33Z sent
   `/api/auth/me` and `/api/branding` at the same moment, and Cloud Run
   cold-started one instance per pending request. Any cold start or deploy
   that gets two or more simultaneous requests can repeat the race.

   ```bash
   gcloud logging read 'resource.type="cloud_run_revision"
     AND resource.labels.service_name="portfolio-dashboard-api"
     AND timestamp>="<from>Z" AND timestamp<="<to>Z"
     AND (jsonPayload.msg=~"postgres|starting|shutdown" OR httpRequest.status=503)' \
     --project portfolio-dashboard-suthir --limit 100 \
     --format='csv[no-heading](timestamp,labels.instanceId,jsonPayload.msg,jsonPayload.error,httpRequest.status,httpRequest.requestUrl)'
   ```

6. **503s (prod, 2026-12-17 from ~08:02 UTC until 11:33 UTC), confirmed:**
   during the PD-063 secret setup the *service's* secret `POSTGRES_URI` got
   two new versions: v2 (direct URL, 2026-12-16 12:45Z) and v3 (the literal
   text `POSTGRES_MIGRATE_URI:latest`, 12:46Z). Every instance started after
   that resolved `POSTGRES_URI:latest` to v3 and logged
   `postgres unavailable; gold features disabled  open postgres: cannot parse
   'POSTGRES_MIGRATE_URI:latest': failed to parse as keyword/value`.
   `NAME=SECRET:VERSION` is `--set-secrets`/`--update-secrets` syntax for a
   *job or service*, never a secret value. Diagnose without printing the
   value:

   ```bash
   V=$(gcloud secrets versions access latest --secret POSTGRES_URI)
   case "$V" in postgres*) echo "URL, host: $(echo "$V" | sed -E 's#.*@([^/]+)/.*#\1#')";; *) echo "NOT a URL";; esac
   gcloud secrets versions list POSTGRES_URI
   ```

   Fix applied 11:33Z: v4 = copy of v1 (pooled URL), v3 disabled, new
   revision `00100-2f4` rolled (`gcloud run services update … --update-labels`)
   so instances re-read the secret. Verified: both instances logged
   `connected to postgres`; `/api/gold/prices` answers `401` unauthenticated
   instead of `503`.

   Migrate job: wiring `POSTGRES_URI=POSTGRES_MIGRATE_URI:latest` before
   granting the compute SA `roles/secretmanager.secretAccessor` on
   `POSTGRES_MIGRATE_URI` left the job `Ready=False`
   (`SecretsAccessCheckFailed`). Granting the role later does not clear
   it: `jobs execute` keeps failing with `FAILED_PRECONDITION … error
   state`. Fix: a no-op `gcloud run jobs update … --update-labels
   secret-recheck=<ts>` re-runs the check. Verified 2026-12-17 13:39Z:
   execution `portfolio-dashboard-migrate-8cscv` succeeded and logged
   `connected to postgres`, `postgres migrations up to date`,
   `migrations finished`.

## Solution

Local 503: restart the backend (`make backend`). No data impact.

Prod migration-lock race: self-heals when the losing instance scales down;
redeploying or `gcloud run services update portfolio-dashboard-api --region
europe-west1 --update-env-vars RESTART=<ts>` forces fresh instances. Durable
fix chosen (owner, 2026-12-16): move the schema migration out of `serve`
into the `migrate` job over a direct Neon URL —
[PD-063](../plans/PD-063-pg-migrate-job.md), shipped in #465; the prod job
runs it (verified 2026-12-17, Cause 6). The prod `POSTGRES_URI` is
confirmed to use Neon's `-pooler` host, which supports (does not prove) the
hypothesis that the advisory lock outlived the winning instance's
migration.

Code fixes (pending, not yet applied): scan `min(txn_date)` into
`sql.NullTime`; log `err` in `gormZapLogger.Trace`.

## Verification

Not yet verified. After the restart, the probe above should return `200` for
`/api/gold/prices`, and `TestGoldFirstTransactionDate` should pass after the
scan fix.

## Follow-up

* Restart the local backend and re-run the probe.
* Check whether production `/api/gold/*` also fails; if so, check the
  backend's Cloud Run logs for the Postgres connect or migrate error and
  whether `POSTGRES_URI` uses Neon's `-pooler` host.
