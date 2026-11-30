# Security Architecture

## Authentication Flow

```mermaid
sequenceDiagram
    participant Browser
    participant API as Backend (AuthGate)
    participant DB as MongoDB

    Browser->>API: POST /api/auth/login\n{username, password}\nX-Requested-With: portfolio-dashboard

    API->>API: CSRFCheck: X-Requested-With == "portfolio-dashboard"?\nFail → 403 Forbidden

    API->>DB: FindByUsername(username)
    DB-->>API: user or ErrNotFound

    API->>API: bcrypt.CompareHashAndPassword\nIncrement login_failures on mismatch\n(no timed lockout — DD-001 §8)

    API->>DB: SessionStore.Create(\n  id=base64url(32 random bytes),\n  userId, expires=now+30d\n)
    DB-->>API: ok

    API-->>Browser: 200 {user}\nSet-Cookie: pd_session=<id>;\n  HttpOnly; Secure; SameSite=None;\n  Max-Age=30d

    Note over Browser,API: Subsequent requests carry\nthe session cookie automatically.\nCSRF token not needed:\nX-Requested-With header serves\nas the CSRF mitigation.
```

## CSRF Protection

The app uses the **custom request header CSRF pattern** — no token required:

```
CSRFCheck middleware (internal/httpserver/auth.go):
  - Applied to all state-changing requests (POST / PUT / DELETE / PATCH)
  - Required header: X-Requested-With: portfolio-dashboard
  - Missing or wrong value → 403
  - lib/api/client.ts adds this header to every non-GET fetch automatically
```

**Why it works**: SameSite=None cookies send on cross-origin requests, but cross-origin requests (from attacker page) cannot set custom headers without a CORS preflight — which the server rejects.

## Authorization Model

```mermaid
graph TD
    subgraph Roles["Role Hierarchy"]
        SA["superadmin\n(single owner)"]
        ADM["admin\n(region-scoped)"]
        USR["user"]
    end

    subgraph Routes["Route Tiers"]
        PUB["Public routes\n/healthz /branding /regions\n/auth/login /auth/signup\n/auth/recover /auth/security-questions"]
        ONBOARD["Onboarding routes\n(must_change_password gate)\n/auth/me /auth/logout /auth/onboarding"]
        AUTH["Authenticated routes\n/holdings /prices /summary\n/transactions /history /dividends /xirr"]
        ADMIN["Admin tier\n/admin/users/:id/*\nrole check: IsAdmin()"]
        SUPERADMIN["Super-admin tier\n/admin/admins /admin/users/:id/promote\n/admin/branding /admin/users/:id/premium\n/admin/users/:id/ui-mode etc.\nrole check: IsSuperAdmin()"]
        GOLD["Gold routes\n/gold/*\ngated by user.GoldEnabled\n404 (no-enumeration) when disabled"]
    end

    SA --> SUPERADMIN
    SA --> ADMIN
    SA --> AUTH
    ADM --> ADMIN
    ADM --> AUTH
    USR --> AUTH

    PUB -.->|no auth required| ANON["Anonymous"]
```

## Tenant Isolation

Every MongoDB query against user-owned data pins `user_id` via `scopedFilter`:

```go
// internal/persistence/holdings.go
func (s *HoldingStore) scopedFilter(userId primitive.ObjectID, extra bson.D) bson.D {
    return append(bson.D{{Key: "user_id", Value: userId}}, extra...)
}
```

**Admin act-as**: Admin endpoints under `/api/admin/users/:id/*` pass the **target** `userId` to the same service methods — no special code paths. The auth middleware validates:

1. Caller `IsAdmin()`
2. Target `role == "user"` (admins cannot act-as admins)
3. Target `region == caller.region` (super-admin bypasses)

A mismatched `user_id` returns 404 — no data enumeration.

## Security Boundaries

```mermaid
graph LR
    subgraph Trust["Trust Boundary: Internet"]
        BROWSER["Browser\n(untrusted)"]
    end

    subgraph API_BOUNDARY["Trust Boundary: API"]
        CSRF_CHECK["CSRFCheck\nX-Requested-With"]
        AUTH_GATE["AuthGate\nSession lookup + role check"]
        SCOPE["scopedFilter\nuser_id enforcement"]
    end

    subgraph DATA["Trust Boundary: Data"]
        MONGO["MongoDB\n(TLS, Atlas network policy)"]
        PG["PostgreSQL\n(pgx TLS, WHERE user_id)"]
    end

    subgraph SECRETS["Secrets"]
        SEC_MGR["GCP Secret Manager\nMONGODB_URI · POSTGRES_URI\nCORS_ALLOWED_ORIGINS\nOTEL credentials"]
    end

    BROWSER -->|HTTPS| CSRF_CHECK
    CSRF_CHECK --> AUTH_GATE
    AUTH_GATE --> SCOPE
    SCOPE --> MONGO
    SCOPE --> PG
    API_BOUNDARY -->|no env secrets in code| SEC_MGR
```

## Secrets Management

| Secret | Storage | Access |
|--------|---------|--------|
| MongoDB URI | GCP Secret Manager | Cloud Run service account via volume mount |
| PostgreSQL URI | GCP Secret Manager | Cloud Run service account |
| CORS origins | GCP Secret Manager | Cloud Run service account |
| OTEL headers (Grafana token) | GCP Secret Manager | Cloud Run service account |
| Session IDs | MongoDB `sessions` | Random 32 bytes, base64url encoded |
| Passwords | MongoDB `users` | bcrypt hash only — plaintext never stored |
| Security question answers | MongoDB `users` | bcrypt hash only |

**CI/CD**: GitHub Actions uses **Workload Identity Federation** (keyless) — no service account JSON key stored in GitHub Secrets.

## Password & Account Security

| Control | Implementation |
|---------|---------------|
| Password hashing | bcrypt (golang.org/x/crypto) |
| Login failures | `login_failures` counter incremented on each wrong password; **no timed lockout** — login failures do not lock the account (DD-001 §8) |
| Recovery lockout | 3 wrong security question answers → `locked=true` on the User document; also blocks login until reset |
| Recovery unlock | Admin via `POST /admin/users/:id/reset-lockout` or break-glass CLI |
| Super admin break-glass | `admin reset-lockout --username` / `admin set-password` CLI |
| First-run | Default `admin/admin` with `must_change_password=true` |

## Session Management

```
Session cookie: pd_session
  HttpOnly: true          → XSS cannot read it
  Secure: true (prod)     → HTTPS only
  SameSite: None          → Required for cross-origin CDN → API calls
  Max-Age: 30 days        → Sliding window

Sliding expiry logic:
  - Checked on every authenticated request
  - If expiry < 29 days away → extend to now+30d (at most once/day)
  - MongoDB TTL index auto-deletes expired session docs

Revocation:
  - Logout: immediate delete from sessions collection
  - User delete / hide: SessionStore.DeleteByUser(userId) bulk invalidation
```

## CORS Configuration

```
CORS_ALLOWED_ORIGINS: comma-separated list (required in prod; GCP Secret Manager)
Credentials: true (required for session cookies)
Wildcard "*" not allowed with credentialed CORS (blocked by browser)
Dev fallback: http://localhost:3000,http://localhost:5173
```

## Gold Feature Isolation

Gold endpoints (`/api/gold/*`) are gated at three levels:

1. **Config**: `POSTGRES_URI` absent/unreachable → gold service not constructed → `goldGate` middleware returns 503 on all `/gold/*` routes
2. **User flag**: `user.GoldEnabled == false` → AuthGate returns **404** (not 403) to avoid enumeration
3. **Persistence**: every Postgres query pins `WHERE user_id = $1`

## Identified Security Concerns

| Finding | Severity | Notes |
|---------|----------|-------|
| In-memory price cache not shared between instances | Low | Multiple Cloud Run replicas each fetch independently after cold start. Not a security issue but noted. |
| No rate limiting on login | Medium | Failed attempts tracked in DB, but no IP-based rate limiting. Brute-force possible from multiple IPs. |
| `SameSite=None` required | Low-Medium | Required for CDN → API cross-origin, but widens CSRF surface; mitigated by `X-Requested-With` check. |
| No Content-Security-Policy | Low | No CSP headers on the API responses; frontend served by CDN (not in this repo). |
| Yahoo Finance calls unauthenticated | Informational | Public API; no credentials to protect. Rate-limited upstream; cache reduces call volume. |
| Postgres `user_id` as TEXT | Low | No DB-level FK to MongoDB `users`. Orphan gold rows possible if user deleted. Application-layer only. |
