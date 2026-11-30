# Deployment Architecture

## Production Topology

```mermaid
graph TB
    subgraph GH["GitHub"]
        REPO["Repository\nmain branch"]
        GHA["GitHub Actions\n4 workflows"]
    end

    subgraph GCP["Google Cloud Platform — europe-west1"]
        subgraph CR["Cloud Run"]
            API_SVC["portfolio-dashboard-api\nGo binary\n0–4 instances auto-scale\n512 MiB · 1 vCPU\n60s request timeout"]
            MIG_JOB["portfolio-dashboard-migrate\nGo binary — migrate subcommand\nOne-shot after each deploy"]
            SNAP_JOB["pd-snapshot (Cloud Run Job)\nGo binary — snapshot subcommand\nDaily cron via Cloud Scheduler\nIST 08:00+ trigger"]
        end
        subgraph SM["Secret Manager"]
            SEC_MONGO["MONGODB_URI"]
            SEC_PG["POSTGRES_URI"]
            SEC_CORS["CORS_ALLOWED_ORIGINS"]
            SEC_OTEL["OTEL_EXPORTER_OTLP_HEADERS\nOTEL_EXPORTER_OTLP_ENDPOINT"]
        end
        GAR["Artifact Registry\nDocker images"]
        WIF["Workload Identity\nFederation\nKeyless auth from GH Actions"]
    end

    subgraph Atlas["MongoDB Atlas (europe-west1)"]
        MONGO_RS["Replica set rs0\nDB: portfolio\nMongoDB 7"]
    end

    subgraph PGHost["PostgreSQL Host"]
        PG["PostgreSQL 17\nGold DB\n(Cloud SQL or self-hosted)"]
    end

    subgraph FEHost["Frontend Hosting (CDN / static host — not in repo)"]
        CDN["Vite Build\nindex.html + assets"]
    end

    subgraph OBS["Observability"]
        TEMPO["Grafana Cloud\nOTLP ingress\nTraces + dashboards"]
        GCLOG["Google Cloud Logging\nauto-capture from\nCloud Run stdout"]
    end

    REPO -->|push: main + backend/** change| GHA
    GHA -->|WIF keyless auth| WIF
    WIF --> GAR
    GHA -->|docker build + push| GAR
    GHA -->|gcloud run deploy| API_SVC
    GHA -->|repoint-job.sh| SNAP_JOB
    GHA -->|run-migrations.sh| MIG_JOB
    GHA -->|dev label on PR| CR

    API_SVC -->|reads secrets| SM
    MIG_JOB -->|reads secrets| SM
    SNAP_JOB -->|reads secrets| SM

    API_SVC -->|mongo-driver TLS| MONGO_RS
    API_SVC -->|pgx TLS| PG
    API_SVC -->|OTLP/HTTP| TEMPO
    API_SVC -.->|stdout JSON| GCLOG

    MIG_JOB --> MONGO_RS
    SNAP_JOB --> MONGO_RS
    SNAP_JOB --> PG
    SNAP_JOB -->|Yahoo Finance prices| YF["Yahoo Finance v8"]

    CDN -->|HTTPS /api/*| API_SVC
```

## CI/CD Pipelines

### `lint.yml` — PR quality gate

Triggers: push + pull_request

| Job | Steps |
|-----|-------|
| `go-lint` | `gofmt` check · `golangci-lint` · custom grep banning `s.log(ctx).X()` inline chains |
| `go-test` | `go test -race -shuffle=on -parallel=4 -v ./...` (uses `mtest` mock driver — no DB needed) |
| `frontend` | `tsc` (strict) · `vitest` (jsdom) · `playwright` (Chromium) · `lint:changed` on PR base diff |
| `markdown` | `markdownlint` |
| `yaml` | `yamllint` |
| `deploy-scripts` | bash tests for `repoint-job.sh` / `run-migrations.sh` |

### `pr-rules.yml` — PR hygiene

Checks:

* Gitmoji prefix in PR title
* Description contains `## What`, `## How to test`, `## No regression`
* No `uid` identifier in added Go lines

### `deploy-cloudrun.yml` — Production deploy

Triggers: `push: main` when `backend/**` changes

```
1. Auth via Workload Identity Federation (keyless — no stored JSON key)
2. docker build backend/ → push to Artifact Registry
3. gcloud run deploy portfolio-dashboard-api \
     --region europe-west1 \
     --image <digest> \
     --min-instances 0 --max-instances 4 \
     --memory 512Mi --cpu 1 \
     --timeout 60 \
     --set-secrets MONGODB_URI,POSTGRES_URI,CORS_ALLOWED_ORIGINS,... \
     --set-env-vars LOG_FORMAT=json,COOKIE_SECURE=true,MONGODB_DATABASE=portfolio,...
4. repoint-job.sh  → pin pd-snapshot job to new image digest
5. run-migrations.sh → invoke portfolio-dashboard-migrate job
```

### `deploy-dev.yml` — Dev deploy

Triggers: `dev` label applied to PR

Same flow as prod but:

* Service: `portfolio-dashboard-api-dev`
* `MONGODB_DATABASE=portfolio_dev` (isolated DB on same Atlas cluster)
* `POSTGRES_URI_DEV` secret (optional)
* Posts dev URL as PR comment

## Environments

| Env | Backend service | MongoDB DB | Trigger |
|-----|----------------|-----------|---------|
| Local | `localhost:8080` | `portfolio` (Docker compose) | `make backend` |
| Dev | `portfolio-dashboard-api-dev` | `portfolio_dev` (Atlas) | `dev` PR label |
| Production | `portfolio-dashboard-api` | `portfolio` (Atlas) | push to main |

## Local Development Stack

```bash
make dev-db          # MongoDB 7 + Postgres 17 via Docker Compose (dev)
make backend         # go run . serve on :8080
make frontend        # Vite dev server on :3000 (proxies /api → :8080)

# Optional: local tracing
make dev-trace       # + Grafana Tempo :4318, Grafana UI :3001
make backend-trace   # dev containers + backend with OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
```

**Full Docker stack** (`make prod`):

* `mongodb:7` — single-node replica set `rs0` on port 27017
* `postgres:17-alpine` — gold DB on port 5432
* `backend` — built from `backend/Dockerfile`, port 8080
* `frontend` — built from `frontend/Dockerfile`, nginx on port 3000→80

## Snapshot Job

```mermaid
flowchart TD
    CS["Cloud Scheduler\nDaily cron (IST 08:00+)"]
    JOB["pd-snapshot\nCloud Run Job"]
    CHECK{"IST trading\nday calc\n(08:00 cut-over)"}
    USERS["List all users"]
    SNAP["BuildSnapshot(user, date)\n- Holdings + live prices\n- Weekend: carry-forward prior close\n- Per-currency buckets\n- Per-stock lines"]
    UPSERT["SnapshotStore.Upsert\nIdempotent per (user, date)\nPreserves manual overrides"]
    OVERALL["OverallStore.Upsert\nAggregated daily totals\n+ EUR→INR rate"]

    CS --> JOB
    JOB --> CHECK
    CHECK --> USERS
    USERS --> SNAP
    SNAP --> UPSERT
    UPSERT --> OVERALL
```

## Migration System (PD-057)

Migrations run automatically after each deploy via `portfolio-dashboard-migrate`:

```
cmd/migrate_pending.go  — ordered step registry (YYYYMMDD_NN versions)
internal/migration/     — Runner: lease + cursor + status tracking
persistence/migration_store.go — migrations collection
```

Steps are idempotent. Failed/held steps block subsequent steps. The deploy workflow calls `run-migrations.sh` which invokes the migration Cloud Run job and waits for completion.
