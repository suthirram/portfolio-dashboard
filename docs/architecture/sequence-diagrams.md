# Sequence Diagrams

## 1. User Authentication (Login)

```mermaid
sequenceDiagram
    actor User
    participant SPA as React SPA
    participant API as Backend API
    participant DB as MongoDB

    User->>SPA: Enter username + password
    SPA->>API: POST /api/auth/login\n{username, password}\nX-Requested-With: portfolio-dashboard
    API->>API: CSRFCheck: verify X-Requested-With header
    API->>DB: UserStore.FindByUsername(username)
    DB-->>API: user doc
    API->>API: bcrypt.CompareHashAndPassword\ncheck failed_login_attempts\ncheck locked_until
    API->>DB: SessionStore.Create(sessionId, userId, 30d)
    DB-->>API: ok
    API-->>SPA: 200 {user}\nSet-Cookie: pd_session=<id>; HttpOnly; Secure; SameSite=None
    SPA->>SPA: AuthContext.setUser(user)
    SPA-->>User: Redirect to dashboard

    Note over API: If must_change_password=true,\nonly /auth/onboarding routes allowed
```

## 2. Authenticated Request (AuthGate)

```mermaid
sequenceDiagram
    participant SPA as React SPA
    participant MW as AuthGate Middleware
    participant DB as MongoDB
    participant H as Handler

    SPA->>MW: GET /api/holdings\nCookie: pd_session=<id>\nX-Requested-With: portfolio-dashboard
    MW->>MW: Check public route table → not public
    MW->>DB: SessionStore.FindById(sessionId)
    DB-->>MW: session doc
    MW->>MW: Check expiry (delete if expired)
    MW->>DB: UserStore.FindById(session.userId)
    DB-->>MW: user doc
    MW->>MW: Check is_hidden → 401 if hidden
    MW->>MW: Slide expiry if < 29 days remain
    MW->>MW: Check route tier (admin/superadmin) → 403 if insufficient role
    MW->>MW: Check gold route + user.GoldEnabled → 404 if disabled
    MW->>MW: Stash user+sessionId on context
    MW->>H: Next()
    H-->>SPA: 200 {holdings}
```

## 3. Adding a Portfolio Transaction

```mermaid
sequenceDiagram
    actor User
    participant SPA as React SPA
    participant API as Backend API
    participant TS as TransactionsService
    participant LS as ledger.go
    participant PS as position.go
    participant SR as snapshot_recompute.go
    participant DB as MongoDB

    User->>SPA: Fill transaction form (buy 10 shares @ ₹500)
    SPA->>API: POST /api/holdings/:id/transactions\n{type:"buy", quantity:10, amount:5000, date:"2026-01-15"}\nX-Requested-With header

    API->>TS: Create(ctx, holdingId, userId, input)
    TS->>TS: Validate type shape (buy requires quantity + amount)
    TS->>DB: TransactionStore.Insert(txn)
    DB-->>TS: ok

    TS->>PS: recomputeAndPersist(ctx, holdingId, userId)
    PS->>DB: TransactionStore.ListByHolding(holdingId)
    DB-->>PS: []Transaction (all ledger events)
    PS->>LS: RecomputePosition(transactions)
    LS->>LS: Sort: opening first, rest by date\nAvg-cost replay: buy adds to position\nsell reduces, check oversell\ndividend adds to total_dividends
    LS-->>PS: Position{stocks_owned, avg_cost, realized_pnl, total_dividends}
    PS->>DB: HoldingStore.UpdatePosition(holdingId, position)
    DB-->>PS: ok

    TS->>SR: healSnapshots(ctx, userId, backdateFrom)
    SR->>DB: SnapshotStore.ListFrom(userId, backdateFrom)
    DB-->>SR: []PortfolioSnapshot
    SR->>SR: Replay each holding ledger as-of row date\nReapply closes from stored lines
    SR->>DB: SnapshotStore.BulkUpsert(healed rows)
    DB-->>SR: ok

    TS-->>API: Transaction
    API-->>SPA: 201 {transaction}
    SPA-->>User: Updated ledger view
```

## 4. Fetching and Refreshing Stock Prices

```mermaid
sequenceDiagram
    participant SPA as React SPA
    participant API as Backend API
    participant PS as PriceService
    participant Cache as In-Memory Cache\n(sync.RWMutex)
    participant YF as Yahoo Finance v8

    SPA->>API: GET /api/prices
    API->>API: PortfolioService.Prices(ctx, userId)
    API->>DB: HoldingStore.ListByUser(userId)
    DB-->>API: []Holding

    loop For each unique symbol
        API->>PS: GetPrice(ctx, symbol)
        PS->>Cache: RLock → lookup symbol
        alt Cache hit (< 5 min old)
            Cache-->>PS: CachedQuote
        else Cache miss or expired
            Cache-->>PS: miss
            PS->>YF: GET query1.finance.yahoo.com/v8/finance/quote?symbols=<sym>
            YF-->>PS: {regularMarketPrice, currency, ...}
            PS->>Cache: Lock → store quote with timestamp
            Cache-->>PS: ok
        end
        PS-->>API: Quote{price, currency}
    end

    API->>API: holdingQuote: normalize to holding currency\n(USD quote on EUR holding → convert at live forex rate)
    API-->>SPA: 200 [{holding, currentPrice, unrealisedPnl, ...}]

    Note over Cache: Cache is per-instance.\nMultiple Cloud Run replicas\neach maintain independent caches.
```

## 5. Portfolio Valuation and Currency Conversion

```mermaid
sequenceDiagram
    participant SPA as React SPA
    participant API as Backend API
    participant PORT as PortfolioService
    participant PS as PriceService
    participant HQ as holdingQuote

    SPA->>API: GET /api/summary
    API->>PORT: Summary(ctx, userId)

    PORT->>DB: HoldingStore.ListByUser(userId)
    DB-->>PORT: []Holding

    PORT->>PS: GetForexRate(ctx, "EURINR=X")
    PS-->>PORT: eurInrRate (cached 5 min)

    loop For each holding
        PORT->>HQ: Price(ctx, holding)
        HQ->>PS: GetPrice(ctx, holding.Symbol)
        PS-->>HQ: Quote{price, quoteCurrency}

        alt Holding currency ≠ quote currency
            HQ->>PS: GetForexRate(ctx, pair)
            PS-->>HQ: rate
            HQ->>HQ: Convert: price × rate
        end
        HQ-->>PORT: holdingPrice (in holding.Currency)
    end

    PORT->>PORT: Bucket by currency (INR/EUR/USD)\nSum invested (avg_cost × qty)\nSum current (live price × qty)\nCompute unrealised P&L per bucket

    PORT->>PORT: Convert EUR bucket → INR at eurInrRate\nCompute grand totals

    PORT-->>SPA: 200 {summary: {inr: {...}, eur: {...}, usd: {...}, total_inr: ...}}
```

## 6. Dividend Tracking

```mermaid
sequenceDiagram
    actor User
    participant SPA as React SPA
    participant API as Backend API
    participant DS as DividendsService
    participant TS as TransactionsService
    participant DB as MongoDB

    User->>SPA: Record dividend (or import from CSV)
    SPA->>API: POST /api/holdings/:id/transactions\n{type:"dividend", amount:500, date:"2026-03-15"}

    API->>TS: Create(ctx, holdingId, userId, {type:dividend, ...})
    TS->>TS: Validate: dividend requires amount (no quantity)
    TS->>DB: TransactionStore.Insert(dividendTxn)
    TS->>PS: recomputeAndPersist → updates holding.total_dividends
    TS-->>API: Transaction

    Note over API,DB: Dividend analytics via dedicated endpoint
    SPA->>API: GET /api/dividends
    API->>DS: List(ctx, userId, filters)
    DS->>DB: TransactionStore.ListDividends(userId,\n{type:"dividend", ...}, paginate)
    DB-->>DS: []Transaction
    DS-->>API: []DividendRow
    API-->>SPA: 200 {dividends: [...]}

    Note over SPA: DividendsPage shows\nper-holding totals, analytics
```

## 7. Dashboard Loading

```mermaid
sequenceDiagram
    actor User
    participant SPA as React SPA
    participant AUTH as AuthContext
    participant API as Backend API
    participant DB as MongoDB
    participant YF as Yahoo Finance

    User->>SPA: Navigate to /
    SPA->>AUTH: Check user (AuthContext)
    AUTH->>API: GET /api/auth/me
    API-->>AUTH: {user} or 401
    AUTH-->>SPA: user state

    SPA->>SPA: RequireAuth gate: user present?
    SPA->>SPA: Check ui_mode flag\nui2: render OverviewDashboard\nui1: render DashboardPage

    par Parallel data fetch
        SPA->>API: GET /api/holdings
        API->>DB: HoldingStore.ListByUser
        DB-->>API: []Holding
        API->>API: Enrich has_opening / opening_date
        API-->>SPA: []Holding
    and
        SPA->>API: GET /api/prices
        API->>DB: HoldingStore.ListByUser
        API->>YF: Batch price lookup (5-min cache)
        YF-->>API: quotes
        API-->>SPA: []HoldingWithPrice
    and
        SPA->>API: GET /api/summary
        API->>API: Aggregate by currency
        API-->>SPA: Summary
    end

    SPA->>SPA: Check: any holding has opening event\nwith opening_date == nil?
    alt Opening dates missing
        SPA-->>User: OpeningDateModal (blocking)
        User->>SPA: Set opening dates
        SPA->>API: PUT /api/holdings/:id\n{opening_date:"2026-01-01"}
        API-->>SPA: ok
    end

    SPA-->>User: Dashboard rendered\n(HoldingsTable + SummaryCards + Charts)
```

## 8. Admin Impersonation (Act-As)

```mermaid
sequenceDiagram
    actor Admin
    participant SPA as React SPA
    participant API as Backend API
    participant MW as AuthGate
    participant DB as MongoDB

    Admin->>SPA: Navigate to /admin/users/:targetId
    SPA->>API: GET /api/admin/users/:targetId
    MW->>MW: Verify caller.IsAdmin()\nVerify target.role == "user"\nVerify target.region == caller.region
    API->>DB: UserStore.FindById(targetId)
    DB-->>API: targetUser
    API-->>SPA: {targetUser}

    SPA->>SPA: Render AdminUserView\nwith actAsUserId=targetId\nactAsLabel=targetUser.username

    Admin->>SPA: View act-as dashboard
    SPA->>API: GET /api/admin/users/:targetId/holdings
    MW->>MW: Verify caller.IsAdmin()\nScope check: target.region == caller.region
    API->>DB: HoldingStore.ListByUser(targetId)
    DB-->>API: []Holding (target's holdings)
    API-->>SPA: Target's portfolio data

    Note over SPA,API: All act-as endpoints mirror normal\nendpoints under /api/admin/users/:id/*\nSame services, different userId

    Admin->>SPA: Add holding for target user
    SPA->>API: POST /api/admin/users/:targetId/holdings\n{symbol:"TCS.NS", ...}
    MW->>MW: Role + region scope check
    API->>DB: HoldingStore.Insert({...user_id: targetId})
    DB-->>API: Holding
    API-->>SPA: 201 {holding}
```
