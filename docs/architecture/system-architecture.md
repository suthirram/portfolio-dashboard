# System Architecture

## A. High-Level System Architecture

```mermaid
graph TB
    subgraph Clients["Client Layer"]
        UB["User Browser\nReact SPA"]
        AB["Admin / Super-Admin\nSame SPA, role-gated routes"]
    end

    subgraph CDN["Frontend Hosting (external CDN / static host)"]
        FE["Vite Build\nReact 18 · React Router 7\nRecharts · TypeScript"]
    end

    subgraph GCR["Google Cloud Run — europe-west1"]
        API["portfolio-dashboard-api\nGo 1.26 · Echo v4\n0–4 instances · 512 MiB · 1 vCPU"]
        JOB["pd-snapshot (Cloud Run Job)\nGo binary — snapshot subcommand\nDaily cron via Cloud Scheduler"]
        MIG["portfolio-dashboard-migrate\nGo binary — migrate subcommand\nRuns once per deploy"]
    end

    subgraph Atlas["MongoDB Atlas (europe-west1)"]
        MONGO[("MongoDB 7\nReplica set rs0\nDB: portfolio")]
    end

    subgraph PG["PostgreSQL 17"]
        PGDB[("PostgreSQL\nGold transactions\n& daily prices")]
    end

    subgraph Ext["External APIs"]
        YF["Yahoo Finance v8\nquery1.finance.yahoo.com\nStock & ETF prices\n5-min TTL cache"]
        YFX["Yahoo Finance v8\nForex rates\nINR·EUR·USD"]
    end

    subgraph Obs["Observability"]
        TEMPO["Grafana Tempo\nOTLP/HTTP :4318\n(optional)"]
        GCLOG["Google Cloud Logging\nStructured JSON logs\nvia Cloud Run stdout"]
    end

    subgraph GH["GitHub Actions CI/CD"]
        LINT["lint.yml\ngofmt · golangci-lint\ntsc · vitest · playwright"]
        DEPLOY["deploy-cloudrun.yml\nKeyless WIF auth\ngcloud run deploy"]
        DEVDEP["deploy-dev.yml\ndev label trigger\nportfolio-dashboard-api-dev"]
    end

    UB -->|HTTPS| CDN
    AB -->|HTTPS| CDN
    FE -->|"HTTPS /api/* (credentials+CSRF)"| API

    API -->|"mongo-driver (otelmongo)"| MONGO
    API -->|"pgx/v5"| PGDB
    API -->|"HTTPS (5-min TTL cache)"| YF
    API -->|"HTTPS"| YFX
    API -->|"OTLP/HTTP"| TEMPO
    API -.->|"stdout JSON"| GCLOG

    JOB -->|mongo-driver| MONGO
    JOB -->|pgx/v5| PGDB
    JOB -->|HTTPS| YF
    JOB -->|HTTPS| YFX

    MIG -->|mongo-driver| MONGO

    GH -->|"push: main\nbackend/** changed"| DEPLOY
    DEPLOY -->|"gcloud run deploy"| GCR
```

## B. C4 Container Diagram

```mermaid
C4Container
    title Portfolio Dashboard — Container Diagram

    Person(user, "Portfolio User", "Tracks holdings, views P&L, history")
    Person(admin, "Admin / Super-Admin", "Manages users, can act-as, controls features")

    System_Boundary(web, "Web Application") {
        Container(spa, "Single Page App", "React 18 / Vite / TypeScript", "Portfolio UI: holdings table, charts, history, gold, admin")
    }

    System_Boundary(api_tier, "API Tier — Google Cloud Run") {
        Container(backend, "Backend API", "Go 1.26 / Echo v4", "REST API, business logic, auth, price caching, snapshot job")
    }

    System_Boundary(data, "Data Tier") {
        ContainerDb(mongo, "MongoDB 7", "Atlas replica set rs0", "Holdings, users, sessions, transactions, snapshots")
        ContainerDb(postgres, "PostgreSQL 17", "Docker / Cloud SQL", "Gold transactions, daily gold prices")
    }

    System_Ext(yahoo, "Yahoo Finance v8", "Live equity + forex prices")
    System_Ext(otel, "Grafana Tempo / Cloud", "Distributed traces (optional)")

    Rel(user, spa, "Uses", "HTTPS")
    Rel(admin, spa, "Uses", "HTTPS")
    Rel(spa, backend, "API calls", "HTTPS JSON / Cookie auth + CSRF")
    Rel(backend, mongo, "Reads/Writes", "mongo-driver TLS")
    Rel(backend, postgres, "Reads/Writes (gold only)", "pgx TLS")
    Rel(backend, yahoo, "Price lookups", "HTTPS")
    Rel(backend, otel, "Traces", "OTLP/HTTP")
```

## C. Technology Stack

| Concern | Choice | Version | Notes |
|---------|--------|---------|-------|
| Backend language | Go | 1.26 | Only backend language (non-negotiable rule) |
| HTTP framework | Echo | v4.16 | Strict-server pattern via oapi-codegen |
| CLI | Cobra | v1.10 | `serve`, `snapshot`, `migrate`, `migrate copy-holdings` subcommands |
| API contract | OpenAPI 3 | — | Split spec files; codegen via `go generate` |
| Primary DB driver | mongo-driver | v1.17 | Replica set required for multi-doc transactions |
| Gold DB driver | pgx | v5.10 | Embedded SQL migrations applied on connect |
| Auth | Session cookie | — | `pd_session`, HttpOnly, Secure, SameSite=None, 30-day sliding |
| Logging | zap | v1.28 | Structured JSON in prod, text in dev |
| Tracing | OpenTelemetry | v1.47 | OTLP/HTTP exporter; zero-overhead when disabled |
| Frontend framework | React | 18.2 | SPA, no SSR |
| Bundler | Vite | 8.3 | Dev proxy to :8080; `npm run gen:api` for type regen |
| Routing | React Router | 7.18 | File-conventional feature folders |
| Charts | Recharts | 2.10 | Pie, bar, area charts |
| FE type safety | openapi-typescript | 7.13 | Auto-generated from OpenAPI spec |
| FE testing | Vitest + Playwright | 4.1 / 1.60 | Unit + browser tests |
| CI | GitHub Actions | — | 4 workflows |
| Hosting (backend) | Google Cloud Run | — | europe-west1, 0–4 instances |
| Container registry | Google Artifact Registry | — | Used by deploy workflow |

## D. Communication Patterns

```
Browser → SPA        HTTPS static assets (CDN)
SPA → Backend        HTTPS /api/* JSON REST
                     Cookie: pd_session (session auth)
                     X-Requested-With: portfolio-dashboard (CSRF)
Backend → MongoDB    mongo-driver TLS (Atlas connection string)
Backend → Postgres   pgx/v5 TLS (optional — gold disabled if absent)
Backend → Yahoo      HTTPS GET query1.finance.yahoo.com/v8/finance/...
                     In-memory LRU cache, 5-min TTL, sync.RWMutex
Backend → Tempo      OTLP/HTTP (optional env var; no-op when unset)
```
