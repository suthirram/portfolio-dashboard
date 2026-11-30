# Database Schema

Two databases: **MongoDB 7** (primary — all portfolio data) and **PostgreSQL 17** (optional — gold only).

---

## MongoDB Collections

### `holdings`

Stores each user's stock/ETF positions. Position fields are **derived** from the transactions ledger via `recomputeAndPersist` — never written directly.

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | PK |
| `user_id` | ObjectID | Owner (every read scoped via `scopedFilter`) |
| `symbol` | string | e.g. `TCS.NS`, `AAPL`, `SPY` |
| `script` | string | Display name |
| `exchange` | string | `NSE` / `BSE` / `NYSE` / … |
| `currency` | string | `INR` / `USD` / `EUR` |
| `sector` | string | Optional; per-owner derived label |
| `stocks_owned` | float64 | **Derived** (ledger replay) |
| `avg_cost_price` | float64 | **Derived** (average cost method) |
| `realized_pnl` | float64 | **Derived** |
| `total_dividends` | float64 | **Derived** |
| `created_at` | time | |
| `updated_at` | time | |

**Indexes** (`backend/internal/db/mongo.go`):

* `symbol` (single field)
* `exchange` (single field)
* `{user_id, script}` — unique per user (no duplicate scripts per owner)

---

### `transactions`

Immutable-style ledger of all portfolio events per holding.

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | PK |
| `user_id` | ObjectID | Owner |
| `holding_id` | ObjectID | FK → `holdings._id` |
| `type` | string | `opening` / `buy` / `sell` / `dividend` / `split` / `bonus` / `merger` |
| `date` | time | Event date |
| `opening_date` | time\|nil | User-set effective opening date (nil = unset) |
| `quantity` | float64 | Shares (fractional allowed) |
| `amount` | float64 | Total cash (fees folded in) |
| `notes` | string | Optional |
| `created_at` | time | |
| `updated_at` | time | |

**Indexes**:

* `{user_id, holding_id, date}` — time-ordered per holding
* `holding_id` — cascade-delete lookup
* `{user_id, date DESC, created_at DESC}` — recent-first user ledger
* `{user_id, type, currency, date, created_at, _id}` — dividend analytics

---

### `users`

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | PK |
| `username` | string | Unique; login identifier |
| `password_hash` | string | bcrypt |
| `security_question_hashes` | []string | bcrypt hashes of answers |
| `role` | string | `user` / `admin` / `superadmin` |
| `region` | string | `india` / `europe` / `us` |
| `is_hidden` | bool | Soft-delete / deactivate |
| `must_change_password` | bool | First-run / reset gate |
| `failed_recovery_attempts` | int | Locks at 3 wrong answers |
| `recovery_locked` | bool | |
| `failed_login_attempts` | int | |
| `locked_until` | time\|nil | Login lockout expiry |
| `gold_enabled` | bool | Gold feature flag per user |
| `premium` | bool | Premium features flag |
| `delta_from_history` | bool | Investment delta source switch |
| `ui_revamp` | bool | UI 2.0 super-admin switch |
| `ui_mode` | string | `v1` / `v2` |
| `display_name` | string | |
| `created_at` | time | |
| `updated_at` | time | |

**Indexes**:

* `username` — unique
* `role`
* `{region, role}` — admin region-scoped user listing

---

### `sessions`

| Field | Type | Notes |
|-------|------|-------|
| `_id` | string | Opaque base64url (32 random bytes) |
| `user_id` | ObjectID | FK → `users._id` |
| `created_at` | time | |
| `expires_at` | time | Sliding 30-day expiry |

**Indexes**:

* `user_id` — bulk invalidation on logout / user delete
* `expires_at` — **TTL index** (MongoDB auto-expires documents)

---

### `portfolio_snapshots`

Daily snapshot per user. Written by `snapshot` subcommand (cron job) and manually via `/history` endpoints.

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | PK |
| `user_id` | ObjectID | Owner |
| `date` | string | `YYYY-MM-DD` (IST trading day) |
| `source` | string | `cron` / `manual` |
| `buckets` | map[string]Bucket | Per-currency `{invested, current, source, original_cron_*}` |
| `lines` | []HoldingSnapshot | Per-stock: symbol, script, qty, avg_cost, close, price_date |
| `created_at` | time | |
| `updated_at` | time | |

**Indexes**:

* `{user_id, date DESC}` — unique (one row per user per day)
* `date` — range scans

---

### `portfolio_overall`

Aggregated daily totals across all currencies (PD-059). Written by snapshot job after `Store.AttachOverall()`.

| Field | Type | Notes |
|-------|------|-------|
| `_id` | ObjectID | PK |
| `user_id` | ObjectID | Owner |
| `date` | BSON datetime | Start of trading day (IST) |
| `eur_inr` | float64 | EUR→INR rate; absent when unfetched |
| `fx_date` | BSON datetime | Date the rate was fetched; absent when carried |
| `fx_carried` | bool | `true` when rate is carried from a prior day |
| `stocks_invested_inr` | float64 | Total invested across all currencies, in INR |
| `stocks_current_inr` | float64 | Total current value across all currencies, in INR |
| `updated_at` | BSON datetime | Last write; used by `HealCarried` for optimistic concurrency |

**Indexes**:

* `{user_id, date DESC}` — unique

---

### `migrations`

Tracks per-step migration status (PD-057).

| Field | Type | Notes |
|-------|------|-------|
| `_id` | string | Step version `YYYYMMDD_NN` |
| `status` | string | `in_progress` / `done` / `failed` |
| `cursor` | any | Saved between batches |
| `lease_until` | time | 2-min renewable lease |
| `updated_at` | time | |

---

## MongoDB Entity Relationships

```mermaid
erDiagram
    users {
        ObjectID _id PK
        string username UK
        string role
        string region
        bool gold_enabled
        bool premium
        string ui_mode
    }

    sessions {
        string _id PK
        ObjectID user_id FK
        time expires_at
    }

    holdings {
        ObjectID _id PK
        ObjectID user_id FK
        string symbol
        string script UK
        string exchange
        string currency
        float64 stocks_owned
        float64 avg_cost_price
        float64 realized_pnl
        float64 total_dividends
    }

    transactions {
        ObjectID _id PK
        ObjectID user_id FK
        ObjectID holding_id FK
        string type
        time date
        time opening_date
        float64 quantity
        float64 amount
    }

    portfolio_snapshots {
        ObjectID _id PK
        ObjectID user_id FK
        string date UK
        string source
        json buckets
        json lines
    }

    portfolio_overall {
        ObjectID _id PK
        ObjectID user_id FK
        datetime date UK
        float64 eur_inr
        datetime fx_date
        bool fx_carried
        float64 stocks_invested_inr
        float64 stocks_current_inr
        datetime updated_at
    }

    migrations {
        string _id PK
        string status
        time lease_until
    }

    users ||--o{ sessions : "has"
    users ||--o{ holdings : "owns"
    users ||--o{ portfolio_snapshots : "has"
    users ||--o{ portfolio_overall : "has"
    holdings ||--o{ transactions : "ledger"
    holdings }o--|| users : "scoped to"
    transactions }o--|| holdings : "event for"
```

---

## PostgreSQL Tables (Gold)

Source: `backend/internal/db/migrations/`

### `gold_transactions`

| Column | Type | Notes |
|--------|------|-------|
| `id` | BIGSERIAL | PK |
| `user_id` | TEXT | Mongo ObjectID hex (no FK — shared identity space) |
| `txn_date` | DATE | |
| `gm_price` | NUMERIC(14,2) | Price per gram at time of purchase |
| `weight_grams` | NUMERIC(12,3) | Actual gold weight |
| `quote_price` | NUMERIC(14,2) | Quoted rate |
| `bill_amount` | NUMERIC(14,2) | Total billed (incl. making charges, GST) |
| `actual_paid` | NUMERIC(14,2) | Net paid after discount/negotiation |
| `billed_weight` | NUMERIC(12,3) | Billed weight (may differ from actual) |
| `chennai_rate` | NUMERIC(14,2) | Jeweler reference rate (text→numeric via migration 0002) |
| `created_at` | TIMESTAMPTZ | |
| `updated_at` | TIMESTAMPTZ | |

Index: `gold_txn_user_date (user_id, txn_date)`

**Derived at read time** (never stored): GST 3%, nett per gram, effective cost — computed by `GoldService` layer.

### `gold_daily_prices`

| Column | Type | Notes |
|--------|------|-------|
| `user_id` | TEXT | PK component |
| `price_date` | DATE | PK component |
| `price_per_gram` | NUMERIC(14,2) | Daily jeweler rate |
| `created_at` | TIMESTAMPTZ | |
| `updated_at` | TIMESTAMPTZ | |

PK: `(user_id, price_date)` — one price per user per day.

---

## Cross-Database Identity

`user_id` in Postgres is the **Mongo ObjectID hex string**. No foreign-key constraint exists between databases — the identity space is shared by convention, enforced by the application layer.

```
MongoDB users._id  (ObjectID)  ←→  PostgreSQL gold_transactions.user_id (TEXT hex)
```

---

## Caching (in-memory)

| Data | Location | TTL | Invalidation |
|------|----------|-----|-------------|
| Stock & ETF prices | `PriceService.cache` (sync.RWMutex map) | 5 min | TTL expiry |
| Forex rates | Same cache | 5 min | TTL expiry |
| Session auth | MongoDB `sessions` | 30 days sliding | Logout / TTL index |

No external cache layer (no Redis). Price cache is **per-instance** — multiple Cloud Run replicas each maintain their own cache.
