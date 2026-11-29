# Component Architecture

## Backend Component Map

```mermaid
graph TB
    subgraph HTTP["HTTP Layer (internal/httpserver)"]
        SERVER["server.go\nEcho bootstrap\nRoute registration\nGraceful shutdown"]
        MIDDLE["middleware.go\nRequest logger\nRequest ID propagation"]
        AUTH_MW["auth.go\nCSRFCheck\nAuthGate (session+roles)"]
    end

    subgraph Controllers["Controllers (internal/controllers)"]
        C_AUTH["auth.go\nLogin · Logout · Signup\nRecover · Onboarding\nProfile · Password"]
        C_HOLD["holdings.go\nCRUD + opening status\nenrich has_opening"]
        C_TXN["transactions.go\nLedger endpoints\nImport preview/apply"]
        C_DIV["dividends.go\nDividend CRUD\nImport preview/apply"]
        C_HIST["history.go\nSnapshot list/add/edit\npaste · patch regions"]
        C_MKT["market.go\nGetPrices · GetForex\nGetMarketPrice · GetProfile"]
        C_SUM["summary.go\nGetSummary · GetXirr"]
        C_ADM["admin.go\nUser management\nAct-as portfolio ops"]
        C_GOLD["gold.go\nGold CRUD\nMetrics · Missing prices"]
    end

    subgraph Services["Services (internal/services)"]
        S_HOLD["holdings.go\nOwner-scoped CRUD\nOpening event seeding"]
        S_TXN["transactions.go\nLedger CRUD\nhealSnapshots on backdate"]
        S_LEDGER["ledger.go\nRecomputePosition\nAvg-cost pure function"]
        S_POS["position.go\nrecomputeAndPersist\nShared by holdings+txn"]
        S_PORT["portfolio.go\nPrices + Summary\nholdingQuote composer"]
        S_PRICE["price.go\nYahoo Finance v8\n5-min TTL cache"]
        S_HQ["holding_quote.go\nholdingQuote\nCurrency normalisation"]
        S_SNAP["snapshot.go\nBuildSnapshot/Run\nIST trading-day logic"]
        S_SNAPR["snapshot_recompute.go\nRecomputeFrom\nBackdated heal"]
        S_HIST["history.go\nHistoryService\nList/add/paste"]
        S_OVR["overall.go\nOverallService\nOverallPoints daily series"]
        S_FX["fx_rates.go\nrateOn (close or last-before)\nShared rate lookup"]
        S_DIV["dividends.go\nDividend CRUD\nImport+dedup"]
        S_GOLD["gold.go\nOwner-scoped CRUD\nDerived columns at read"]
        S_GOLDP["gold_prices.go\nDaily jeweler rates\nMissing-day window"]
        S_GOLDM["gold_metrics.go\nLive metrics: totals\nGOLDBEES XIRR"]
        S_GOLDH["gold_history.go\nHistoryOverlay\nAs-of gold position"]
        S_XIRR["xirr.go\nACT/365 Newton-Raphson\n+ bisection fallback"]
        S_MAP["mapper.go\nDBO↔DTO conversion\nPriceFetcher interface"]
    end

    subgraph Persistence["Persistence (internal/persistence)"]
        P_HOLD["holdings.go\nHoldingStore\nscopedFilter per user_id"]
        P_USER["users.go\nUserStore"]
        P_SESS["sessions.go\nSessionStore\nsliding expiry logic"]
        P_TXN["transactions.go\nTransactionStore"]
        P_SNAP["snapshots.go\nSnapshotStore\nErrCronProtected"]
        P_OVR["overall.go\nOverallStore\nAttachOverall gate"]
        P_MIG["migration_store.go\nMigrationStore\nstep status rows"]
        P_GOLD["gold.go\nGoldDao (Postgres)\nownerscoped WHERE user_id"]
    end

    subgraph Domain["Domain (internal/domain)"]
        D_H["holding.go"]
        D_T["transaction.go\nTxnType enum"]
        D_S["snapshot.go\nPortfolioSnapshot\nBucketsFromLines"]
        D_U["user.go\nRole · Region\nIsAdmin/IsSuperAdmin"]
        D_SE["session.go\nSessionTTL 30d"]
        D_G["gold.go\nGoldTransaction\nGold metrics models"]
    end

    subgraph Infra["Infrastructure (internal/)"]
        CFG["config/config.go\nTyped config\nenv defaults"]
        LOG["logging/\nzap factory\nFromContextOr helper"]
        DB_M["db/mongo.go\nConnection + indexes"]
        DB_P["db/postgres.go\nPool + embedded migrations"]
        TELEM["telemetry/telemetry.go\nOTel TracerProvider\nW3C propagators"]
        AUTH_PKG["auth/\nPassword hashing (bcrypt)\nSession ID gen\nSecurity questions"]
        MIG_PKG["migration/\nRunner (lease+cursor)\nStep interface"]
    end

    subgraph CLI["CLI (cmd/)"]
        CMD_SERVE["serve.go"]
        CMD_SNAP["snapshot.go"]
        CMD_MIG["migrate.go + migrate_pending.go"]
        CMD_OVR["migrate_overall.go"]
        CMD_COPY["copyholdings.go"]
    end

    HTTP --> Controllers
    Controllers --> Services
    Services --> Persistence
    Services --> Domain
    Persistence --> Domain
    Infra --> HTTP
    Infra --> Services
    Infra --> Persistence
    CLI --> Services
    CLI --> Persistence
    CLI --> Infra
```

## Backend Layering Rules

1. **Controllers** — HTTP only. Marshal/unmarshal, delegate to services, return api DTOs. No business logic.
2. **Services** — Business logic only. No `*echo.Context`, no `bson`. Use `PriceFetcher` interface for testability.
3. **Persistence** — Mongo/Postgres only. All `bson`/SQL lives here. Returns domain types. `scopedFilter` enforces ownership.
4. **Domain** — Pure structs. No DB tags, no HTTP tags.

## Frontend Component Map

```mermaid
graph TB
    subgraph Root["Root"]
        APP["App.tsx\nBrowserRouter + AuthProvider\nRoute tree"]
        MAIN["main.tsx\nReact 18 createRoot"]
    end

    subgraph AuthLayer["Auth (features/auth/)"]
        ACTX["AuthContext.tsx\n/api/auth/me on mount\nuser · loading · refresh"]
        GUARDS["guards.tsx\nRequireAuth\nRequireAdmin\nRequireSuperAdmin\nRedirectIfAuthed"]
        LOGIN["LoginPage.tsx"]
        SIGNUP["SignupPage.tsx"]
        FORGOT["ForgotPasswordPage.tsx"]
        ONBOARD["OnboardingPage.tsx"]
        PROFILE["ProfilePage.tsx"]
    end

    subgraph Dashboard["Dashboard (features/dashboard/)"]
        DASH["DashboardPage.tsx\nMain app shell\nOptional actAs props\nOpening-date prompt gate"]
    end

    subgraph Holdings["Holdings (features/holdings/)"]
        UHOLD["useHoldings.ts\nFetch holdings/prices/summary\nAdmin userId param"]
        HTABLE["HoldingsTable.tsx"]
        AEMOD["AddEditModal.tsx\nSymbol Test button"]
        TXNMOD["TransactionsModal.tsx\nLedger editor"]
        OPMOD["OpeningDateModal.tsx\nBlocking date prompt"]
    end

    subgraph History["History (features/history/)"]
        HPAGE["HistoryPage.tsx\nMonth picker + charts\nGold panel"]
        HTBL["HistoryTable.tsx\nSortable month table\nCell tints"]
        HMODS["HistoryModals.tsx\nAdd/Edit/Paste/HoldingsModal"]
        HCHART["HistoryChartPage.tsx\n/history/chart/:region\nZoomable full-history"]
        HSHARED["historyShared.ts\nConstants · helpers · palette\nNo local imports"]
    end

    subgraph Dividends["Dividends (features/dividends/)"]
        DPAGE["DividendsPage.tsx"]
        DTBL["DividendsTable.tsx"]
        DANALYTICS["DividendsAnalytics.tsx"]
        DMODAL["DividendModal.tsx + ImportModal.tsx"]
    end

    subgraph Gold["Gold (features/gold/)"]
        GPAGE["GoldPage.tsx\nRequireGold gate"]
        GTXN["GoldTxnModal.tsx"]
        GPRICE["GoldPricesPanel.tsx"]
        GMET["GoldMetricsPanel.tsx\nTotals · GOLDBEES · XIRR"]
        GMISS["MissingPricesModal.tsx"]
    end

    subgraph Admin["Admin (features/admin/)"]
        ALIST["AdminUserList.tsx\nRegion-scoped users"]
        AVIEW["AdminUserView.tsx\nDashboardPage in act-as mode"]
        AADM["AdminManageAdmins.tsx\nSuper-admin only"]
        ASHELL["AdminShell.tsx + ActAsShell.tsx"]
        ABRAND["AdminBranding.tsx"]
        AHOOK["useActAsUser.ts · useAdminActions.ts · useAdminUsers.ts"]
    end

    subgraph UI2["UI 2.0 (ui2/ — behind ui_mode flag)"]
        UI2SHELL["shell/\nUi2Shell · Ui2Dialog · CommandPalette"]
        UI2OVR["overview/\nOverviewDashboard · Ui2Holdings\nUi2SummaryCards · Ui2Allocation\nOverallPerformance"]
        UI2HIST["history/\nUi2History · Ui2HistoryChartPage\nUi2DailyRecords · Ui2FxPrompt"]
        UI2TXN["transactions/\nUi2TransactionsPage · Ui2TradeImport\nUi2InvestmentDelta"]
        UI2GOLD["gold/Ui2GoldPrices"]
        UI2PRIM["primitives/ (CSS tokens)"]
    end

    subgraph Shared["Shared"]
        CLIENT["lib/api/client.ts\nTyped fetch wrapper\ncredentials + CSRF header"]
        SCHEMA["lib/api/schema.gen.ts\nGenerated OpenAPI types"]
        CHARTS["components/Charts.tsx\nRecharts wrappers"]
        SUMCARDS["components/SummaryCards.tsx"]
        LIBUTIL["lib/\ncurrency · rate · csv · toast\nformDates · uiMode · pagination"]
    end

    APP --> AuthLayer
    APP --> Dashboard
    APP --> History
    APP --> Dividends
    APP --> Gold
    APP --> Admin
    APP --> UI2
    Dashboard --> Holdings
    Dashboard --> Shared
    Holdings --> Shared
    History --> Shared
    Admin --> Shared
    Gold --> Shared
    UI2 --> Shared
```

## API Contract Flow

```
backend/api/specs/portfolio-api.yaml   ← component schemas (source of truth)
backend/api/specs/openapi.yaml         ← root spec ($refs domain files)
backend/api/specs/*/  *.yaml           ← per-domain path files

go generate -tags tools ./...          → api/models.gen.go + api/server.gen.go
npm run gen:api                        → frontend/src/lib/api/schema.gen.ts
```

Changes to any spec file require re-running both generators before PR.
