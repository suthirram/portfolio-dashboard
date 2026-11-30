# Architecture Assessment & Recommendations

## Architectural Strengths

| Strength | Evidence |
|----------|---------|
| **Strong contract discipline** | OpenAPI spec split by domain; oapi-codegen strict-server pattern; generated types shared FE↔BE via `npm run gen:api` |
| **Ledger-derived positions** | Holdings positions derived from immutable transaction ledger via pure `RecomputePosition` function — auditable, replayable, correct avg-cost |
| **Multi-tenant by construction** | `scopedFilter(userId)` on every Mongo query; mismatches return 404 (no enumeration) |
| **Idempotent snapshot job** | `(user, date)` unique key; IST trading-day logic; `healSnapshots` corrects history on backdated edits |
| **Layered architecture** | Clean HTTP → Controller → Service → Persistence → Domain separation; no business logic in controllers |
| **Observability-ready** | OTel tracing baked in with zero-overhead no-op when disabled; structured zap JSON logging; Cloud Run → GCL auto-capture |
| **Keyless CI/CD** | WIF auth; no stored service account JSON keys in GitHub Secrets |
| **Feature-flagged UI migration** | UI 2.0 behind `ui_mode` flag; super-admin switch per user; no big-bang migration risk |
| **Migration safety** | Per-step status tracking with 2-min lease; idempotent; runs post-rollout (non-blocking on failure — a failed step warns without failing the deploy; DD-014 §7) |
| **Gold isolation** | Postgres at the right level for gold's tabular nature; 503/404 graceful degradation when disabled |

---

## Technical Debt

### High Priority

| Item | Location | Impact |
|------|----------|--------|
| **In-memory price cache not distributed** | `internal/services/price.go` | Multiple Cloud Run replicas each warm up independently (0–4 instances). Under load, Yahoo Finance sees 4× the requests. Each new instance also hits Yahoo on startup. |
| **No connection pooling config for MongoDB** | `internal/db/mongo.go` | Using driver defaults. Under bursty load with multiple replicas, could exhaust Atlas connection limits. |
| **Yahoo Finance unofficial v8 API** | `internal/services/price.go` | No API key, no SLA. Rate-limiting or schema changes break the app with no fallback. |
| **`healSnapshots` on every ledger write** | `internal/services/transactions.go` | Rewrites all snapshots from backdated event forward. For a user with years of history and a backdated edit, this is O(n) snapshot writes. No background job — synchronous in the API request. |

### Medium Priority

| Item | Location | Impact |
|------|----------|--------|
| **Legacy logging sites use `zap.String("error", err.Error())`** | Various service files | Should be `zap.Error(err)` for structured error capture. CLAUDE.md calls for opportunistic migration. |
| **`mongodb_uri` carries auth credentials** | Config | URI includes username/password inline. Rotated via GCP Secret Manager but no dynamic credential refresh — requires redeploy. |
| **No Redis / shared cache** | Architecture | Price cache per-instance. Session data in Mongo means every authenticated request touches Mongo for session lookup. |
| **Snapshot recompute not cancellable** | `snapshot_recompute.go` | Long recompute triggered synchronously on a ledger write. No timeout, no progress. If the transaction request hits Cloud Run's 60s limit, the snapshot may be partially healed. |
| **Frontend served outside repo** | Deployment | No `deploy-frontend.yml` workflow. Frontend deployment process not documented or automated in this repo. |

### Low Priority

| Item | Location | Impact |
|------|----------|--------|
| **UI2 and UI1 code maintained in parallel** | `frontend/src/ui2/` vs `features/` | Feature parity work doubles. Plan to eventually retire UI1. |
| **Duplicate act-as route surface** | `api/specs/admin/admin.yaml` | `~40` admin act-as endpoints mirror the user endpoints. Any new user endpoint requires a parallel admin endpoint. |
| **`openapi-bundled.yaml` not committed** | repo root (untracked) | Bundled spec exists locally but not in source control — may drift. |

---

## Security Vulnerabilities

### Confirmed Findings

| Finding | Severity | Recommendation |
|---------|----------|----------------|
| **No IP-based login rate limiting** | Medium | Add rate limiting middleware (e.g. Echo `RateLimiter` or Cloud Armor) in front of `POST /auth/login`. Current per-account lockout doesn't prevent distributed brute-force. |
| **No Content-Security-Policy** | Low-Medium | Add CSP header on the CDN / frontend host. Reduces XSS impact even if the app is otherwise safe. |
| **SameSite=None on session cookie** | Low | Required for cross-origin, but means cookie sent on all cross-site requests. Fully mitigated by `X-Requested-With` CSRF check — document this dependency explicitly. |
| **No FK from gold rows to Mongo users** | Informational | Postgres `gold_transactions.user_id` has no FK to MongoDB users. `AdminDeleteUser` already calls `Gold.DeleteAllByUser` before removing Mongo data and aborts on failure — gold cleanup is implemented and correct (admin.go:248–257, DD-003 §7). No action needed. |
| **Yahoo Finance via unauthenticated HTTP** | Informational | No secrets at risk. If Yahoo changes their schema or blocks the endpoint, prices go stale silently. Add a stale-price alert or fallback. |

---

## Performance Bottlenecks

| Bottleneck | Cause | Recommendation |
|-----------|-------|----------------|
| **Cold start latency** | Cloud Run scales to 0 by default; Go binary starts fast but Mongo + Yahoo warm-up takes a few seconds | Set `--min-instances 1` for the production service if P99 latency matters |
| **Per-request session DB lookup** | Every authenticated request hits MongoDB for session + user | Add a short in-memory session cache (e.g. 60s TTL map) or use a Redis session store |
| **Price cache cold start** | New replica warms cache from scratch; Yahoo gets burst on scale-out events | Distribute cache via Redis or accept warm-up burst (acceptable for current scale) |
| **healSnapshots O(n) on backdate** | Full snapshot range rewritten synchronously | Move to async background job; return 202 Accepted to client; use the migration runner pattern |
| **`RecomputePosition` per ledger write** | Full ledger replay on every txn insert/update/delete | Acceptable now; becomes expensive with thousands of events. Consider incremental position update for non-backdated events |

---

## Scalability Limitations

| Limitation | Current State | Mitigation Path |
|-----------|--------------|----------------|
| **Single Atlas cluster** | All users share one MongoDB cluster | Atlas horizontal sharding by `user_id` when needed |
| **Postgres on a single instance** | No replication for gold DB | Cloud SQL with read replica; or HA setup |
| **In-memory price cache per replica** | No coordination between 0–4 replicas | Redis cache layer; or accept as-is for current user count |
| **Snapshot job sequential per user** | `snapshot` runs all users in sequence | Parallelise via goroutine pool + `golang.org/x/sync/errgroup` |
| **No CDN for API responses** | Each price fetch hits the backend | Cache public market data at CDN edge (not user-specific prices) |

---

## Single Points of Failure

| Component | SPOF Risk | Mitigation |
|-----------|----------|-----------|
| **Yahoo Finance** | Total dependency for pricing; no fallback | Add secondary price provider (e.g. Polygon.io) or grace period with stale prices |
| **MongoDB Atlas** | Primary datastore; Atlas has built-in replication but single cluster | Multi-region Atlas deployment for disaster recovery |
| **Cloud Run service** | Auto-scales but region-scoped | Multi-region deployment with load balancer for HA |
| **Daily snapshot job** | Single cron trigger; job failure = gap in history | Add retry logic + alerting on failed job runs |

---

## Missing Architectural Components

| Component | Why It's Missing | Impact |
|-----------|----------------|--------|
| **Distributed cache (Redis)** | Not justified at current scale | Performance ceiling hit earlier than necessary |
| **API rate limiting** | Not implemented | Brute-force vector on login; Yahoo Finance rate-limit protection |
| **Alerting / alertmanager** | Logging + tracing only; no alert rules | Silent failures (snapshot job, Yahoo outage) go undetected |
| **Frontend deployment pipeline** | Frontend build exists; no GH workflow deploys it | Manual or out-of-band deployment process |
| **Health check endpoint depth** | `GET /healthz` exists but depth unknown | Shallow health check may miss DB connectivity issues |
| **Audit log** | No explicit audit trail for admin actions | Admin act-as mutations not logged separately from user mutations |
| **Backup strategy** | Not documented in repo | Atlas automated backups likely but not verified here |

---

## Proposed Improvements (TO-BE)

These are recommendations only — not currently implemented.

### Short Term (Low Effort / High Value)

1. **Login rate limiting**: Add Echo `RateLimiter` middleware or Cloud Armor rule on `POST /auth/login`
2. **Min instances = 1**: Remove cold starts for the production Cloud Run service
3. **Deeper healthz**: Check MongoDB ping in `GET /healthz`; return 503 on DB unavailability
4. **Frontend deploy workflow**: Add `deploy-frontend.yml` triggered on `frontend/**` changes

### Medium Term

1. **Async healSnapshots**: Return 202, run heal as goroutine with context timeout; poll via `GET /api/holdings/:id/status`
2. **Redis session cache**: 60s TTL per session; reduces Mongo reads per request by ~1 per authenticated call
3. **Backup documentation**: Document Atlas backup schedule, retention, and restore procedure in `docs/operations.md`
4. **Audit log**: Write admin act-as mutations to a separate `audit_log` collection with caller + target + action + timestamp

### Long Term

1. **Secondary price provider**: Implement `PriceFetcher` with a fallback chain (Yahoo → Polygon.io or similar)
2. **Distributed price cache**: Redis with 5-min TTL; shared across replicas; reduces Yahoo blast radius on scale-out
3. **Snapshot parallelisation**: `errgroup`-based concurrent user snapshots with configurable concurrency
4. **Multi-region readiness**: Atlas global clusters + Cloud Run multi-region when user base grows beyond single region
