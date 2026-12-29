# Architecture Documentation

Portfolio Dashboard — AS-IS architecture reference.

> **Start with [hld.html](hld.html)** — the current high-level design (December 2026),
> then [lld.html](lld.html) for the module-level design.
> The Markdown set below dates from PR #410 and predates company logos, the
> watchlist and symbol history, `portfolio_overall`, and the migration runner.

## Documents

| File | Contents |
|------|----------|
| [hld.html](hld.html) | Current HLD: system context, backend layers, data stores, ledger and nightly flows, tenancy, API contract, frontend, CI/CD |
| [lld.html](lld.html) | Current LLD: error contract, auth gate and sessions, ledger replay, snapshots and healing, pricing, imports, watchlist, logo state machine, gold schema, migrations, Mongo indexes, API catalogue, frontend routes |
| [system-architecture.md](system-architecture.md) | High-level system overview, C4 container diagram, component map |
| [component-architecture.md](component-architecture.md) | Internal backend + frontend module breakdown |
| [database-schema.md](database-schema.md) | MongoDB collections, Postgres tables, indexes, relationships |
| [sequence-diagrams.md](sequence-diagrams.md) | Key workflow flows (auth, transactions, prices, valuation, admin) |
| [deployment.md](deployment.md) | Cloud Run, CI/CD pipelines, environments, Docker |
| [security.md](security.md) | Auth model, CSRF, tenant isolation, trust boundaries |
| [recommendations.md](recommendations.md) | Strengths, tech debt, security findings, improvement opportunities |
| [architecture.html](architecture.html) | Standalone interactive HTML with all diagrams |

## Stack at a Glance

| Layer | Technology |
|-------|-----------|
| Frontend | React 18 · Vite 8 · TypeScript 5 · React Router 7 · Recharts 2 |
| Backend | Go 1.26 · Echo v4 · Cobra · oapi-codegen strict-server |
| Primary DB | MongoDB 7 (Atlas, single-node replica set `rs0`) |
| Gold DB | PostgreSQL 17 (pgx v5, embedded SQL migrations) |
| Hosting | Google Cloud Run (`europe-west1`) |
| Tracing | OpenTelemetry → Grafana Tempo / Grafana Cloud |
| CI | GitHub Actions (lint · test · deploy) |

## Source roots

```
backend/          Go service (cmd/, internal/, api/)
frontend/src/     React SPA (features/, components/, lib/, ui2/)
docs/             Plans, PRDs, DDs, architecture
.github/workflows/ CI/CD pipelines
```

> All diagrams use Mermaid syntax. Render in GitHub, VS Code (Mermaid Preview), or open `architecture.html`.
