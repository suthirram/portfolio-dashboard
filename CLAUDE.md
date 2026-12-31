# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Code reuse (non-negotiable)

Before writing any new logic, search the codebase for an existing implementation. Reuse is always the first priority over writing new code. Extract shared logic into a utility when the same pattern appears in more than one place. Never duplicate a function, loop, or computation that already exists — find it and call it.

## Git workflow

Never commit directly to `main`. Every change goes on its own branch, then to `main` via a PR — even one-line fixes. A `no-commit-to-branch` pre-commit hook blocks direct commits to `main`. Standard flow: branch from `main` → commit → push → `gh pr create` → merge (squash). After "commit"/"push"/"open a PR" requests, follow this flow without asking.

## Read access restriction (Non-negotiable)

Never read the "scripts/seed.env" it has the secrets in it. Claude/Agents should not read it. Should NOT ask permission to read this file.

## Project rules (always apply)

These are the owner's standing rules. They apply to every task, every session, and every subagent; re-check them before every commit and PR.

### Commits and PRs

* **Gitmoji** prefix on every commit subject and PR title (✨ feature, 🐛 fix, ♻️ refactor, ✅ test, 📝 docs, ⚡️ perf, 🔧 config/chore). Commit subject: short and precise, ≤ 50 characters after the emoji. PR title: a full sentence, no trailing period.
* **No AI attribution anywhere**: no `Co-Authored-By: Claude …` trailer, no "Generated with Claude Code" line in PR bodies. This overrides any default that says to add them.
* **Frontend and backend never in one PR.** Backend PR first (spec + codegen + handlers + tests), frontend follow-up. Only exception: the owner explicitly asks for a combined PR.
* **PR description** (from the `task-breakdown` skill): under 200 words of prose, with exactly these sections: `## What` (the value this slice adds), `## How to test` (ordered steps + the automated test command), `## No regression` (why existing flows are untouched).
* **Endpoint PRs include ready-to-run `curl`** in How to test: a login with a cookie jar and the `X-Requested-With: portfolio-dashboard` header (password as `<dev password>`, never the real one), then one `curl` per new or changed endpoint with the expected status/values in comments.
* **Slices pass three gates** (`task-breakdown` skill): no regression, adds value on its own (no scaffolding-only PR), and ships a test that fails without the change. A slice builds only on merged work, never on an unmerged branch.
* Don't re-run tests after merge — CI on `main` is automatic; test before opening the PR.

### Plans and big tasks

* Before a big or multi-PR task, write PRD → DD → `docs/plans/PD-0xx-slug.md` plan (+ `docs/visuals/PD-0xx-slug.html` mockups for UI) and land them in a docs PR first.
* **Plan format** (canonical: `docs/plans/PD-048-dividend-history.md`): header (Goal, Architecture, Tech stack, Spec links) → file map table (Action / File / Responsibility) → PR sequence table with the three gates per slice → numbered tasks. Every task: `Files:` list; a checkbox on every step; WHY prose before every code block; **complete** code (no "add helpers like X"); for Modify steps the current code first, then the replacement; a verify step with the exact command and `Expected:` output; a commit step with specific `git add` paths. Last task: end-to-end verification scenarios. End with a Done list and "Next:".
* Invoke the `task-breakdown` skill whenever a task is scheduled, a multi-step feature is requested, or before opening a PR larger than a one-liner.

### Code

* **Tests: behaviour only.** Test validation, authz, scoping, status codes and business logic. No DB-availability or DB-error-path tests; the only DB error worth testing is `mongo.ErrNoDocuments` → 404. Backend tests use the `mtest` mock driver; prefer pure functions tested directly. Backend is Go only — never introduce another backend language.
* **Naming:** use `Id` casing (`userId`, `holdingId`, `BatchId`), matching the generated API types — never flag it. Never name a variable `uid`: use `currentUserId` (the caller) or `userId` (a target/owner); rename `uid` in any function you edit. Use descriptive names for locals, params and callbacks (`holdings.filter(holding => …)`), not single letters or abbreviations. Kept short: receivers, `t`/`mt`, `ctx`, `err`, `ok` in comma-ok checks, `i`/`j` indexes, and in the frontend `e` for event handlers and `_` for unused. The frontend enforces this with ESLint `id-length` on the files a PR changes (`npm run lint:changed`).
* **Edit source with the Edit tool**, never `sed -i` / `perl -pi` rewrites.
* Every new service method opens a tracing span (`ctx, span := tracer.Start(...)` + `defer endSpan(span, &retErr)`) and follows the logging convention below.
* **UI changes follow the `ui2-design` skill** (`.claude/skills/ui2-design/SKILL.md`): visual hierarchy, the 18px panel padding, `--u2-*` tokens only, and its review checklist. Check the result in a real browser, not from the CSS.

### Environment

* The shell's `grep` is a shim that can return false negatives; use `/usr/bin/grep` (or the Grep tool) whenever a "not found" result matters, and tell spawned agents the same.
* Never upgrade the plan to keep working; wait for the token reset and retry.

### Troubleshooting

For every troubleshooting task, consult the [cookbook](docs/cookbook/README.md)
first and add or update an entry before handing off. Record the problem,
reproduction or diagnostic aids, redacted evidence, cause, solution, and
verification results using its template. Record unresolved work with its
blocker and next step; label hypotheses and unverified fixes explicitly.
Never include secrets or personal portfolio data. See also the `run-app` skill
for development-stack troubleshooting.

## Project Overview

A full-stack portfolio tracker for NSE/BSE (Indian) and US stocks/ETFs. Tracks holdings with live prices from Yahoo Finance (5-min cache), unrealised P&L, realised P&L, and INR/EUR conversion via live forex.

Each holding's position is **derived from a per-holding transactions ledger** (average-cost method): the stored `stocks_owned`/`avg_cost_price`/`realized_pnl`/`total_dividends` are a projection recomputed on every ledger write (derive-from-ledger). The portfolio is snapshotted daily by the `snapshot` subcommand into per-user history rows (per-currency totals + per-stock closes) — PRD-002 / DD-002 — browsable on the History page with charts and a per-currency per-stock breakdown modal.

Multi-tenant: every user owns a private portfolio (PRD-001 / DD-001). Roles: `user` → `admin` (one region) → `superadmin` (single owner). Regions (`india`/`europe`/`us`) are an oversight grouping, not data residency. First-run creates `admin`/`admin` with `must_change_password=true`; the super admin sets a real password + 3 security questions on first login (`/onboarding`).

## Commands

### Local Development

```bash
# Start MongoDB (required before running backend)
make dev-db                        # or: docker compose -f docker-compose.dev.yml up -d

# Start dev databases + local trace stack (Grafana Tempo :4318, Grafana UI :3001)
make dev-trace                     # then run backend with OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
make backend-trace                 # start dev containers + backend with local tracing enabled

# Backend (Go) — runs on :8080
make backend                           # or: cd backend && go run . serve

# Frontend (React/Vite) — runs on :3000
make frontend                      # or: cd frontend && npm run dev

# First-time setup
make tidy                          # cd backend && go mod tidy
make install                       # cd frontend && npm install
```

### Full Docker Stack

```bash
make prod          # docker compose up --build  (MongoDB + backend + frontend)
make down          # stop all containers
```

### Frontend build

```bash
cd frontend && npm run build       # outputs to frontend/dist
cd frontend && npm run lint:changed   # ESLint naming rule on files changed vs origin/main (CI runs it vs the PR base)
cd frontend && npm run preview     # preview production build locally
```

## Architecture

### Backend (`backend/`)

Go service using **echo** router and **cobra** CLI with structured logging via `go.uber.org/zap`. Entry point: `main.go` calls `cmd.Execute()`.

* `cmd/root.go` — cobra root command; registers subcommands
* `cmd/serve.go` — `serve` subcommand; loads config, builds the logger, connects MongoDB, ensures indexes + bootstrap super admin, wires the `Handler` and HTTP server, runs with graceful shutdown
* `cmd/migrate.go` — one-shot subcommands: `migrate users --owner <name>` (stamp legacy holdings with `user_id`), `migrate transactions` (seed an `opening` ledger event per existing holding so the position becomes ledger-derived; idempotent), and `admin reset-lockout|set-password --username <name>` break-glass CLI (DD-001 §8/§10)
* `cmd/migrate_pending.go` — bare `migrate`: the tracked-migration registry (`migrationSteps`, ordered `YYYYMMDD_NN` versions) and `cliSession` (config + logger + SIGTERM ctx + Mongo for long one-shot commands). Runs every step not yet done via `internal/migration` (PRD-014 / DD-014)
* `internal/migration/` — generic migration runner: `Step` (`Version()`, `Run(ctx, cursor) (next, err)` one idempotent batch), `Validate`, `Runner.RunPending` (claims each step with a renewed 2-min lease, saves the cursor between batches, records `in_progress`/`done`/`failed` in the `migrations` collection via `persistence.MigrationStore`; a failed or held step stops the run)
* `cmd/copyholdings.go` — `migrate copy-holdings --to-uri <uri> --to-db <db>` copies the super admin's holdings into another database (local → prod seeding); `--dry-run`/`--replace`
* `cmd/snapshot.go` — `snapshot [--date YYYY-MM-DD] [--user <id>] [--dry-run]` daily history job (run by external cron / Cloud Run Job `pd-snapshot`); maps the wall clock to an IST trading day (08:00 cut-over), idempotent per (user, date), preserves manual overrides
* `cmd/migrate_overall.go` — `migrate overall [--dry-run] [--rebuild] [--user <id>]` builds `portfolio_overall` from stored snapshots (PD-059); only reads snapshots, fills days without a rate, `--rebuild` keeps stored rates; Yahoo is called only for days that need a rate
* `internal/auth/` — catalogues (regions, security questions), password/answer hashing (bcrypt), session id generator, super-admin bootstrap, request-context helpers (`WithUser`, `WithSessionID`)
* `internal/config/config.go` — typed `Config` (defaults < env < explicit flag)
* `internal/logging/logging.go` — zap factory (`json`/`text`); `internal/logging/context.go` stashes a per-request logger on context
* `internal/httpserver/server.go` — builds `*echo.Echo`, registers routes, owns graceful shutdown, and renders errors in the OpenAPI `{"error": "..."}` shape via a custom `HTTPErrorHandler`. Wires `CSRFCheck` (refuses state-changing requests without `X-Requested-With: portfolio-dashboard`) and `AuthGate` (session lookup, role/region/onboarding gates).
* `internal/httpserver/middleware.go` — zap-backed request logger (severity tracks status, propagates `request_id` to context)
* `internal/httpserver/auth.go` — `CSRFCheck`, `AuthGate`, session loading + sliding expiry
* `internal/persistence/` — **data-access layer, one store type per collection** (`holdings.go`, `users.go`, `sessions.go`, `transactions.go`, `snapshots.go`). `persistence.New(db)` builds a `*Store` bundling `HoldingStore`/`UserStore`/`SessionStore`/`TransactionStore`/`SnapshotStore`. All MongoDB reads/writes live here; callers (services, controllers, middleware, CLI) use domain types and never touch `*mongo.Collection`/`bson` directly. Holdings/transactions methods are owner-scoped by construction (`scopedFilter`); single reads return `persistence.ErrNotFound`, inserts return `persistence.ErrDuplicate`. `companies.go` / `media.go` own the logo collections (`MediaStore.Put` is an upsert on `hash` that stamps `last_used_at`; `HoldingStore.HeldSymbols`/`SymbolName` are deliberately unscoped, super-admin Logos page and suggestion naming only). `snapshots.go` upserts per (user, date) and merges manual overrides (`ErrCronProtected` guards cron rows on delete). `overall.go` — `OverallStore` (`portfolio_overall`, PD-059): one doc per (user, day) with the stored EUR→INR rate and the stock buckets in INR; written only by `SnapshotStore`'s write methods once `Store.AttachOverall()` is called (serve, snapshot, migrate attach it; `persistence.New` alone does not). `gold.go` is the exception to "Mongo per collection": `GoldDao` owns the Postgres gold tables (DD-003), keyed on the Mongo user ObjectID hex so both engines share one identity space; every method pins the owner uid in the WHERE clause.
* `internal/controllers/controllers.go` — `Controller` struct (owns `*persistence.Store`, the per-domain services, and `*zap.Logger`). `New(db, logger, cookieSecure)` wires the default services; `newWithDeps` is the test seam.
* `internal/controllers/auth.go` — signup, login, logout, recover (two-step), me, change password, update profile, update security questions, onboarding. Still owns the auth flow end-to-end because it composes credential checks with cookie writes.
* `internal/controllers/admin.go` — admin/super-admin endpoints: list users/admins, get/hide/reactivate/delete user, reset-lockout, promote, demote, set region, act-as holdings CRUD/prices/summary. Region scope enforced server-side on every target; act-as endpoints delegate to `holdings`/`portfolio` services.
* `internal/controllers/holdings.go` — thin HTTP wrappers; every method calls `Controller.holdings` (the `services.HoldingsService`) for the scoped CRUD. `List`/`Get` enrich each holding with `has_opening`/`opening_date`; `Update` accepts `opening_date` to stamp the holding's opening event.
* `internal/controllers/transactions.go` — per-holding ledger endpoints (`/holdings/{id}/transactions` GET/POST, `/transactions/{id}` PUT/DELETE) delegating to `Controller.transactions` (`services.TransactionsService`).
* `internal/controllers/history.go` — strict-server bodies for `/history` (list/add/patch-regions/delete/paste); maps `services.HistoryRow`↔`api.HistoryRow` incl. the per-stock `holdings` breakdown.
* `internal/controllers/market.go` — `GetPrices` delegates to `Controller.portfolio.Prices`; `GetMarketPrice` / `GetForexRate` thin-wrap `priceService`.
* `internal/controllers/summary.go` — `GetSummary` delegates to `Controller.portfolio.Summary`.
* `internal/controllers/logos.go` — `/logos` (GET map with ETag/304 or `?state=` tabs, `PUT`/`DELETE /logos/{symbol}` with `?expect=<state>` → 409) and `GET /media/{id}`; parses multipart (text parts ≤ 256 bytes, longer rejected) and maps `ErrLogo*` to 403/404/409/413/415. Spec: `api/specs/logos/logos.yaml`.
* `internal/controllers/watchlist.go` — `/watchlist` (GET list, POST add, `DELETE /watchlist/{symbol}`); the caller's id comes from context only, so there is no way to address another user's list. Spec: `api/specs/watchlist/watchlist.yaml`.
* `internal/controllers/gold.go` — `/gold/*` endpoints (transactions CRUD, prices, metrics, missing-price days) thin-wrapping `Controller.gold` (`services.GoldService`). httpserver's `goldGate` answers 503 on every gold operation when Postgres is not configured, so handlers can assume the service exists.
* `internal/services/mapper.go` — DBO↔DTO conversion helpers (`HoldingFromInput`, `HoldingToAPI`, `HoldingWithPriceToAPI`, `UserToAPI`) and the `PriceFetcher` interface every service depends on.
* `internal/services/holdings.go` — `HoldingsService`: owner-scoped CRUD on top of `*persistence.HoldingStore`; returns api DTOs (`(api.Holding, found, err)`) so controllers stay marshaller-free. Seeds the opening event on create, enriches list/get with opening status (`OpeningsByUser`), and `setOpeningDate` stamps the opening event's date.
* `internal/services/transactions.go` — `TransactionsService`: owns the per-holding ledger CRUD; every mutating call recomputes the holding's position via `recomputeAndPersist` and heals affected snapshots (`healSnapshots`). Validates per-type shape; rejects oversell.
* `internal/services/ledger.go` — `RecomputePosition`: pure average-cost replay of a holding's transactions into `Position` (opening sorts first as the timeless baseline; buy/sell/dividend/split/bonus/merger); returns `ErrOversell`.
* `internal/services/position.go` — `recomputeAndPersist`: replays the ledger and writes the derived position back to the holding (shared by holdings + transactions services).
* `internal/services/snapshot.go` — `SnapshotService.BuildSnapshot`/`Run`: builds a (user, date) snapshot from live holdings + prices (weekend carry-forward of prior close); `CurrencyOf` buckets a holding by `Currency`.
* `internal/services/snapshot_recompute.go` — `SnapshotRecomputer.RecomputeFrom`: rewrites stored snapshots after a backdated ledger edit, replaying each holding's ledger as-of the row date against the stored close.
* `internal/services/history.go` — `HistoryService`: list/add/patch-regions/delete/paste over `SnapshotStore`; `HistoryRow` carries per-currency buckets, totals, and the per-stock `Holdings` lines.
* `internal/services/overall.go` — `OverallService` + `OverallPoints` (PD-059): `GET /history/overall` daily points = stored stock totals + gold on read, in INR and EUR at the day's stored rate; amounts are absent (never zero) on a missing rate, unpriced held gold, or unreadable gold. `fx_rates.go` holds `rateOn` (close on the day, else the last before) shared by the snapshot job and the backfill; `SnapshotService` picks a live rate only for the current IST trading day (`SnapshotTradingDay`) and never overwrites a stored good rate.
* `internal/services/portfolio.go` — `PortfolioService`: composes holdings + live prices + the INR↔EUR rate for `/prices` and `/summary` (own portfolio and admin act-as).
* `internal/services/price.go` — `PriceService` hits Yahoo Finance v8 API with an in-memory TTL cache (5 min, `sync.RWMutex`)
* `internal/services/holding_quote.go` — `holdingQuote`: a holding's live quote in the holding's own currency (USD quote on a EUR holding → EUR at the live rate); every holding valuation (`/prices`, `/summary`, snapshot, stock XIRR) prices through it
* `internal/services/gold.go` — `GoldService`: gold use cases (DD-003 §2) — owner-scoped transaction CRUD over the Postgres store with derived columns (GST 3%, nett per gram) computed at read time; constructed only when Postgres is up.
* `internal/services/gold_prices.go` — daily gold price series (owner-entered jeweler rate); IST calendar bounds the missing-day window.
* `internal/services/gold_metrics.go` — live metrics table: ledger totals, valuation at the latest price, GOLDBEES ETF P&L folded in from the stock holdings, XIRR of the physical flows.
* `internal/services/gold_history.go` — `HistoryOverlay`: as-of gold position per history-row date for the History page's gold column/chart.
* `internal/services/logos.go` — `LogoService` (PRD-020 / DD-020): `Map` (a viewer's symbol → logo entries), `Put` (the single PUT write path: image, rename, symbols, approve), `Delete` (steps a company down one level), `List` (super-admin tabs), `Media`. `Put`/`Delete` read the company and decide inside one Mongo transaction (`Store.InTransaction`), refusals before any write. `logo_rules.go` — pure `decideLogo` (role × state), `entryFor`, `mediaVisible`, `ErrLogo*`; `logo_image.go` — `NormalizeLogo` (PNG/JPEG/WebP ≤ 2 MB → PNG ≤ 128 px, sha256; no SVG). A company created by a suggestion is named by `HoldingStore.SymbolName` (the name most holders typed). The New tab lists held ∪ watched symbols (`mergeSymbolCounts`; `WatchlistStore.WatchedSymbols`, unscoped, super admin only); a watched-only symbol is named by its watchlist entry (`WatchlistStore.SymbolName`).
* `internal/services/valuation.go` — `CompanyProfileService.LookupValuation` (PRD-021): a symbol's trailing P/E from quoteSummary `summaryDetail`, reusing the profile lookup's cookie/crumb session, `retryRejectedSession` (401/403 → fresh session, one retry) and 429 pause via the shared `fetchSummary`. Own 6 h cache (a fund's "no P/E" is cached too); an unavailable result is not. Funds/ETFs are skipped by instrument type so they cost no Yahoo call.
* `internal/services/watchlist.go` — `WatchlistService` (PRD-021 / DD-021): a user's private watched symbols. `Add` checks duplicate (409) before the cap and before Yahoo, then stores the raw add-time price as the "change since added" baseline; `List` builds each row from the raw listing-currency quote (never `holdingQuote`, which only prices the held P&L) and joins held figures via `watchlist_held.go` (`heldPosition`, `pnlPct` nil for zero cost, `changeSinceAdded`). The 50-symbol cap is enforced by the database: `persistence.WatchlistStore.Insert` takes the lowest free `slot` under a unique `(user_id, slot)` index. `Add` first checks `VerifyIndexes` (both unique indexes present, else 503) and does every read before the insert; `List` bounds quote enrichment to 20 s and returns unfinished rows with `price_error`; account deletion calls `WatchlistStore.DeleteByUser`.
* `internal/services/symbol_history.go` — `SymbolHistoryService` (PRD-021 / DD-021 §3): shared per-symbol daily history of watched symbols in `symbol_prices` (one row per symbol per trading day, kept forever, never per user) with a `symbol_history.complete_through` marker. `EnsureBackfill` (1y fetch when `needsRepair`; called by `WatchlistService.Add`, failures swallowed) and `AppendToday` (the `snapshot` job's last step, 1-month window per watched symbol, 5 workers, split check, `nextComplete`; skipped entirely by `--dry-run`). Pure rules `nextComplete`, `needsRepair`, `isCovered`, `splitSuspected`, `parseChartHistory`. Reads/writes `symbol_*` only, never `portfolio_snapshots`. `WatchlistService` reads it back: `History` (only for symbols the caller watches) and `storedRange`, which replaces Yahoo's 52-week range with stored daily highs/lows (merged with today's live range) only when `isCovered`.
* `internal/services/xirr.go` — spreadsheet-style XIRR (ACT/365, Newton–Raphson with bisection fallback) used by gold metrics.
* `internal/domain/holding.go` — `Holding` struct (carries `user_id`; position fields are ledger-derived)
* `internal/domain/transaction.go` — `Transaction` (ledger event; `TxnType` enum; nullable `OpeningDate` = user-set effective opening date)
* `internal/domain/snapshot.go` — `PortfolioSnapshot` (per-currency `Buckets` + per-stock `Lines`/`HoldingSnapshot`), `BucketsFromLines`, `Totals`
* `internal/domain/user.go` — `User` (with `Role`, `Region`, lockout counters, `IsAdmin`/`IsSuperAdmin`/`Oversees` helpers)
* `internal/domain/session.go` — `Session` (opaque id, sliding 30-day expiry); `SessionTTL` constant
* `internal/domain/company.go` / `media.go` — `Company` (name, `Symbols[]`, `LogoState`, live `MediaId`, optional `PendingLogo`; `Display()` gives the UI tab New/Pending/Decided/Removed) and `Media` (PNG bytes, unique sha256 `Hash`, `LastUsedAt`). One company owns one logo; a symbol belongs to at most one company.
* `internal/domain/gold.go` — `GoldTransaction` / gold price / metrics models (PRD-003); only user-entered fields are stored, derived columns computed in the service layer (same derive-don't-store rule as the stock ledger)
* `internal/telemetry/telemetry.go` — `Setup(ctx, cfg, logger)`: initialises the global OTel `TracerProvider` and W3C propagators when `cfg.OTelEndpoint` is non-empty; returns a no-op shutdown when disabled (default). See [`plan.md`](plan.md) for architecture, env vars, dev runbook, and extension points.
* `internal/db/mongo.go` — MongoDB connection + index creation for `holdings`, `users`, `sessions`, `transactions`, `portfolio_snapshots` (incl. TTL on `sessions.expires_at`), `companies` (unique `symbols`) and `media` (unique `hash`)
* `internal/db/postgres.go` — Postgres pool + embedded schema migrations (`internal/db/migrations/*.sql`, applied by bare `migrate`, never by `serve` — DD-019); optional at boot — a nil pool means "gold disabled"
* `api/specs/openapi.yaml` — root spec; served live at `/api/specs/openapi.yaml`. Path surface is split by domain under per-domain folders: `api/specs/holdings/holdings.yaml`, `api/specs/transactions/transactions.yaml`, `api/specs/history/history.yaml`, `api/specs/market/market.yaml`, `api/specs/auth/auth.yaml`, `api/specs/admin/admin.yaml`, `api/specs/gold/gold.yaml`. Every component (schemas, responses, parameters) lives inline in `api/specs/portfolio-api.yaml`; the path files reference it via `../portfolio-api.yaml#/components/...`. Every file under `api/specs/` is served at the matching URL by `httpserver.New`; the auth gate lets the whole `/api/specs/` GET tree through via `isPublicSpecRoute`, so adding a new sibling spec file does not require touching the public-routes table.
* `api/oapi-codegen-models.yaml` + `api/oapi-codegen-server.yaml` — split codegen configs. Models config reads `api/specs/portfolio-api.yaml` (paths-empty, `skip-prune` on) and emits `api/models.gen.go` with the component types and the strict-server response wrappers. Server config reads `api/specs/openapi.yaml`, uses `import-mapping: ../portfolio-api.yaml: "-"` so external refs resolve to the same Go package, and emits `api/server.gen.go` with the operation params, request bodies, and Echo/strict-server scaffolding. Regen both with `go generate -tags tools ./...` from `backend/`; frontend types live at `frontend/src/lib/api/schema.gen.ts` and regen with `npm run gen:api` (openapi-typescript follows external `$ref`s natively).

All app-private packages live under `internal/` per idiomatic Go layout.

#### Logging convention

In service methods, bind the request logger to a local variable — `logger := s.log(ctx)` (or `s.log()` / `r.log()` for services without a ctx-aware logger) — and call `logger.Error(...)` / `logger.Info(...)` on it. A function that logs in several places binds it once up front; never chain `s.log(ctx).Error(...)` inline at a call site (CI greps for this). The ctx-aware `log(ctx)` helpers are one-line delegates to `logging.FromContextOr(ctx, s.logger)` — new services reuse that, not a copy of the resolution logic. Attach errors as `zap.Error(err)` in new code; many legacy sites use `zap.String("error", err.Error())` — migrate them opportunistically, don't sweep.

### Frontend (`frontend/src/`)

React 18 + Vite SPA written in TypeScript with `react-router-dom`. Feature-folder organization: domain features under `features/`, cross-cutting utilities under `lib/`, shared dumb UI under `components/`.

* `App.tsx` — `BrowserRouter` + `AuthProvider`; wires public / authed / admin / super-admin routes with guards
* `pages.ts` — every page except Login as a `lazyPage` (its code loads when opened); `preloadPage` / `warmDailyPages` fetch the daily pages early. `lib/lazyPage.ts` reloads the app once when a page's file is gone after a deploy. A new page is added here, not imported in `App.tsx`.
* `styles/stylesheets.ts` — every component stylesheet in cascade order, imported by `main.tsx`, so the order does not depend on which page opens first; a new `.css` file must be listed (a test checks).
* `components/ErrorBoundary.tsx` — `ErrorBoundary` (around the whole app) and `PageOutlet` (the shells' outlet: loading spinner and crash screen inside the shell).
* `components/shell/AppShell.tsx` — `ShellLayout` (the single routing decision point for which shell renders: `ui2` → `Ui2Shell`, else → `AppShell`; Classic is gone — R25/R26 migrated all Classic accounts to `ui2`), `AppShell` (the glass sidebar shell with ⌘K palette and mobile tab bar), exports `navItems`. `lib/uiMode.ts` — per-account UI mode (`glass` or `ui2`); `useUiMode()` hook, `applyUiMode`, `initUiMode`, `UiModeSync`, `UI_MODE_LABELS`.
* `ui2/shell/Ui2Shell.tsx` — the UI_2.0 shell (top nav + sidebar for the `ui2` interface); `ui2/` folder holds all UI_2.0–specific pages and components (overview, transactions, dividends, gold, history, etc.); dispatchers in features check `useUiMode() === 'ui2'` to route to `ui2/` or the glass path.
* `features/auth/AuthContext.tsx` — calls `/api/auth/me` on mount, exposes `{user, loading, refresh, setUser, logout}`
* `features/auth/guards.tsx` — `RequireAuth`, `RequireAdmin`, `RequireSuperAdmin`, `RedirectIfAuthed`
* `features/auth/LoginPage.tsx`, `SignupPage.tsx`, `ForgotPasswordPage.tsx`, `OnboardingPage.tsx`, `ProfilePage.tsx`, `AuthShell.tsx` — auth screens
* `features/dashboard/DashboardPage.tsx` — main app shell; takes optional `actAsUserId`/`actAsLabel` for admin act-as. Shows a blocking **opening-date** prompt (own portfolio only) when a holding has an opening balance with no date set.
* `features/history/HistoryPage.tsx` — the `/history` view: month picker, per-currency charts + a gold chart panel (Recharts), and the modal wiring. Re-exports everything the module historically exported so tests and `HistoryChartPage` import unchanged. The rest of the feature is split alongside it:
  * `features/history/historyShared.ts` — constants (regions, palettes, tints), pure helpers (chart data, row stats, form state, paste parsing), shared style objects; imports nothing local
  * `features/history/HistoryTable.tsx` — the sortable month table: per-currency + gold column groups and the day-over-day cell tints
  * `features/history/HistoryModals.tsx` — `AddRowModal`/`EditRowModal`/`PasteModal`/`ConflictDialog`/`HoldingsModal` (the per-stock breakdown opened by clicking a currency cell; positive positions only)
* `features/history/HistoryChartPage.tsx` — `/history/chart/:region`: the full-history invested-vs-current chart for one currency, zoomable and horizontally scrollable; opened from the History page's mini-chart
* `features/gold/GoldPage.tsx` — the `/gold` view (route gated by `RequireGold`): physical gold transactions table + `GoldTxnModal` (add/edit), `GoldPricesPanel` (monthly jeweler rates), `GoldMetricsPanel` (totals, GOLDBEES, XIRR), `MissingPricesModal` (prompts for missing price days)
* `features/admin/AdminUserList.tsx` — region-scoped users with promote/demote/hide/reactivate/move-region/delete actions
* `features/admin/AdminUserView.tsx` — renders `DashboardPage` in act-as mode for a target user
* `components/StockIcon.tsx` — `StockIcon` (a holding's tile from the viewer's logo map) and `StockTile` (explicit media id); both UIs render every symbol tile through it, letters when there is no logo. `lib/logos/LogoMapContext.tsx` — `LogoMapProvider` (above both shells; ETag-revalidated on navigation/focus, fetches symbols the viewer doesn't hold for act-as), `useLogo`, `useLogoRefresh`.
* `features/logos/LogosManager.tsx` (+ `features/admin/AdminLogos.tsx`, route `/admin/logos`, super admin) — New / Pending / Decided / Removed tabs; every action is one `/api/logos` call and sends `?expect` on DELETE. `features/holdings/LogoField.tsx` — the optional logo section in the holding Edit dialog (own portfolio only). `features/admin/userNames.ts` — shared id → username cache filled by `useAdminUsers`, used to show who suggested a logo.
* `features/admin/AdminManageAdmins.tsx` — super-admin only; demote/move-region across all admins
* `features/holdings/useHoldings.ts` — data hook owning holdings/prices/summary fetching state; takes optional `userId` for admin act-as (`/api/admin/users/:id/holdings`)
* `features/holdings/HoldingsTable.tsx` — main table with inline actions
* `features/holdings/AddEditModal.tsx` — create/edit holding form; symbol **Test** button hits `/api/market/price`; accepts `userId` to target an admin act-as portfolio. Opening position fields seed the holding's `opening` ledger event.
* `features/holdings/TransactionsModal.tsx` — per-holding ledger editor (add/edit/delete buy/sell/opening/dividend/split/bonus/merger) over `/api/holdings/:id/transactions`; the position recomputes server-side after each write
* `features/holdings/OpeningDateModal.tsx` — the dashboard's blocking "set opening dates" prompt; inline date pickers, **Save all** PUTs each holding's `opening_date`
* `components/SummaryCards.tsx` — totals bar (cost, current value, P&L); shared display component
* `components/Charts.tsx` — Recharts pie/bar charts; shared display component
* `lib/api/client.ts` — typed fetch wrapper with `credentials: 'include'` and `X-Requested-With` CSRF header on state-changing requests; in dev, Vite proxies `/api` → `localhost:8080`
* `lib/api/schema.gen.ts` — **generated** OpenAPI types; regenerate via `npm run gen:api` after editing any file under `backend/api/specs/` (`openapi.yaml`, `portfolio-api.yaml`, or a domain path file)
* `types.ts` — public type aliases re-exported from `schema.gen.ts`

### Data flow

```
Frontend → /api/prices                      → backend fetches live Yahoo Finance price per holding
         → /api/summary                     → aggregated portfolio totals
         → /api/market/price                → ad-hoc symbol lookup (modal Test button)
         → /api/market/forex                → INR→EUR rate
         → /api/holdings/:id/transactions   → per-holding ledger; position recomputes on write
         → /api/history?from&to             → daily snapshot rows (per-currency totals + per-stock lines + gold overlay)
         → /api/gold/*                       → gold transactions/prices/metrics (Postgres; 503 when POSTGRES_URI unset)
         → /api/logos, /api/media/:id        → company logos by symbol (viewer's map; super admin decides, users suggest)

External cron → `snapshot` subcommand → writes one PortfolioSnapshot per user per day
```

All prices are cached per-symbol in `PriceService.cache` (5-min TTL).

## Symbol format

| Exchange | Format | Example |
|---|---|---|
| NSE | `TICKER.NS` | `TCS.NS` |
| BSE | `TICKER.BO` | `RELIANCE.BO` |
| US | plain ticker | `AAPL`, `SPY` |

## Environment Variables

**Backend** (defaults work for local dev):

* `MONGODB_URI` — default `mongodb://localhost:27017/portfolio`
* `POSTGRES_URI` — gold-tracking DB (DD-003); default `postgres://portfolio:portfolio@localhost:5432/portfolio?sslmode=disable`. Optional at boot: unreachable/empty ⇒ server runs with gold features disabled. Embedded migrations in `internal/db/migrations/` are applied by `make migrate` / the migrate job (the job uses the direct, non-pooler URL).
* `PORT` — default `8080`
* `CORS_ALLOWED_ORIGINS` — comma-separated; **required in production** because credentialed CORS forbids `*`. Dev fallback is `http://localhost:3000,http://localhost:5173`.
* `COOKIE_SECURE` — `true` in production, default `false`. Drives session-cookie `Secure` / `SameSite=None`; do not derive from `c.Scheme()`.
* `PD_NEW_PASSWORD` — read by `admin set-password` to avoid leaking the password into shell history
* `OTEL_EXPORTER_OTLP_ENDPOINT` — base OTLP endpoint (e.g. `http://localhost:4318` for dev Tempo or `https://otlp-gateway-<region>.grafana.net/otlp` for Grafana Cloud). Empty (default) disables tracing entirely with zero overhead.
* `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` — overrides `OTEL_EXPORTER_OTLP_ENDPOINT` for traces only (used as-is, no path appended). Either var enables tracing.
* `OTEL_EXPORTER_OTLP_HEADERS` — headers for the OTLP exporter (e.g. `Authorization=Basic <base64>` for Grafana Cloud).
* `OTEL_SERVICE_NAME` — service name shown in Grafana/Jaeger. Default `portfolio-api`.

**Frontend** (`frontend/.env.example`):

* `VITE_API_URL` — set for production builds; in dev, Vite proxy handles `/api`

## Auth conventions (PRD-001 / DD-001)

* Session cookie: `pd_session`, `HttpOnly`, `Secure`, `SameSite=None`, 30-day sliding expiry. Opaque random id (32 random bytes, base64url); revocation by deleting the row.
* CSRF: every state-changing request (POST/PUT/DELETE) must carry `X-Requested-With: portfolio-dashboard`. `lib/api/client.ts` and the strict server handler enforce this.
* Per-user scoping: every Mongo call against `holdings` pins `user_id` via `scopedFilter(uid, extra)`. Mismatched ids return `404` (no enumeration).
* Region scope: admin requests against a user `:id` are accepted only when `target.role == "user" AND target.region == caller.region`. Super admin bypasses; super admin cannot demote/move/delete itself.
* Recovery: three wrong security-question answers lock recovery (`423`); reset via `POST /admin/users/:id/reset-lockout` (for users/admins) or break-glass CLI (for the super admin).

## Transactions ledger conventions

* The ledger is the source of truth; a holding's `stocks_owned`/`avg_cost_price`/`realized_pnl`/`total_dividends` are **derived** (average-cost) and rewritten on every ledger mutation. Never write those fields directly outside `recomputeAndPersist`.
* Money is the **total cash amount** per event (fees folded in), not a per-share price. Fractional shares are allowed.
* The `opening` event is the timeless baseline (sorts first in `RecomputePosition` regardless of date). Its `OpeningDate` is the user-set effective date; nil = unset → the dashboard prompts. The event's ordering `Date` is the holding's creation time on create (`migrate transactions` uses `h.CreatedAt`, else now); `setOpeningDate` syncs both to the user's chosen date. Editing the opening through the transactions ledger (`TransactionsService.Update`) likewise stamps `opening_date` whenever its effective day changes — the ledger API has no `opening_date` field, so a date edit there IS the user declaring the effective date, and the two must not desync (asOfLedger gates the baseline on `OpeningDate`). The opening-date prompt's picker defaults to `2026-06-15` (a frontend default in `OpeningDateModal`).
* A backdated ledger edit triggers `healSnapshots` → `RecomputeFrom`, which rewrites stored snapshots from the earliest affected date so history stays consistent. `asOfLedger` filters non-opening events by date, but treats the `opening` event as the **timeless baseline**: it is retained on a healed row unless its user-set `OpeningDate` falls on/after that row (the position did not yet exist). An **unset** `OpeningDate` is retained unconditionally — the opening's ordering `Date` defaults to creation/migration time, and filtering on it used to drop the holding (zeroing its position) whenever an unrelated backdated edit re-healed an earlier row. Setting the real opening date narrows membership precisely.

## Snapshots / history conventions (PRD-002 / DD-002)

* The `snapshot` job is idempotent per (user, date) and keyed on the **IST trading day** (08:00 cut-over) so intraday re-runs never hop the date.
* A snapshot row stores per-currency `Buckets` (INR/EUR/USD `invested`/`current`) **and** per-stock `Lines` (symbol, script, quantity, avg cost, close, price date). Cron rows carry lines; manual-only rows don't.
* Manual edits (`PUT /history/:date/regions`, add, paste) override a currency bucket and flip its `source` to `manual`, preserving `original_cron_*` for audit. A cron row can't be deleted except by a super admin (`ErrCronProtected`).
