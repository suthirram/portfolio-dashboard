# DD-020: Company Logos — Design Document

* **Status**: Draft v1
* **Implements**: [PRD-020](../prds/PRD-020-company-logos.md)
* **Rollout plan**: [PD-064](../plans/PD-064-company-logos.md)
* **ADR**: [ADR-0005](../adrs/ADR-0005-media-in-mongo.md) (media bytes in Mongo)
* **Dependencies**: [PD-064 manifest](../feature-deps/PD-064-company-logos.md)
* **Visual spec**: [PD-064-company-logos.html](../visuals/PD-064-company-logos.html)

## 0. Decisions at a glance

| # | Decision | Why |
|---|---|---|
| D1 | Auto-fetch deferred | no vendor, licence or Yahoo-website parsing in v1; coverage comes from the super admin and user suggestions |
| D2 | Logo belongs to a **company**; a company has many symbols; a symbol has at most one company | `JPL.NS` + `JPL.BO` share one logo; renamed tickers become one more link |
| D3 | Lookup is by **symbol** (exact, case-insensitive) | holdings only carry symbols; never the user-typed script name |
| D4 | Bytes in a generic Mongo `media` collection, referenced by id | ADR-0005 |
| D5 | Media immutable, deduplicated by sha256 `hash`, served at `/api/media/{id}` cached forever | no stale caches; "approve what you reviewed" pins an id |
| D6 | No logo history | owner call; replace/remove deletes the old image when unreferenced |
| D7 | Three `/logos` endpoints; the backend decides by **role × state** | one resource, `403`/`409` where not allowed; no per-role URL trees |
| D8 | Users suggest only from the holding **Edit** dialog; the super admin manages on **Administration → Logos** | display surfaces only render |
| D9 | Frontend fetches one per-viewer **symbol → logo map**, revalidated with an ETag | every tile reads one cache; no endpoint changes elsewhere |
| D11 | **Glass and UI_2.0 behave the same**: one shared `StockIcon` (logo, else letters) in both UIs' holdings and Transactions tables; glass gains the tile | owner call; one component, one cache |
| D10 | Feature branch `feat/PD-064-company-logos`, one PR per slice (§9) | suggestions must not reach prod without the review UI |

## 1. Data model

### 1.1 `companies`

```go
// internal/domain/company.go
type LogoState string

const (
    LogoNone    LogoState = "none"    // no logo; open for one suggestion
    LogoPending LogoState = "pending" // a user's suggestion awaits review
    LogoDecided LogoState = "decided" // super admin's call; MediaId nil = Removed
)

type PendingLogo struct {
    MediaId     primitive.ObjectID `bson:"media_id"`
    SubmittedBy primitive.ObjectID `bson:"submitted_by"`
    SubmittedAt time.Time          `bson:"submitted_at"`
}

type Company struct {
    Id        primitive.ObjectID  `bson:"_id,omitempty"`
    Name      string              `bson:"name"`
    Symbols   []string            `bson:"symbols"`            // uppercase, ≥ 1
    State     LogoState           `bson:"state"`
    MediaId   *primitive.ObjectID `bson:"media_id,omitempty"` // live logo (Decided only)
    Pending   *PendingLogo        `bson:"pending,omitempty"`  // set iff State == pending
    DecidedBy *primitive.ObjectID `bson:"decided_by,omitempty"`
    DecidedAt *time.Time          `bson:"decided_at,omitempty"`
    CreatedAt time.Time           `bson:"created_at"`
    UpdatedAt time.Time           `bson:"updated_at"`
}
```

**Display state** (what the UI calls the four tabs) is derived, never stored:

| Display | Stored |
|---|---|
| New | no company for the symbol, or `state = none` |
| Pending | `state = pending` |
| Decided | `state = decided`, `media_id` set |
| Removed | `state = decided`, `media_id` absent (locked to letters) |

Indexes (added to `db.EnsureIndexes`):

* `{symbols: 1}` **unique** — Mongo enforces multikey uniqueness across documents, so a symbol can never link to two companies. A clash surfaces as `persistence.ErrDuplicate` → `409`.
* `{state: 1}` — tab listings.

### 1.2 `media`

```go
// internal/domain/media.go
type Media struct {
    Id          primitive.ObjectID `bson:"_id,omitempty"`
    Hash        string             `bson:"hash"`         // sha256 hex of Bytes, unique
    ContentType string             `bson:"content_type"` // always "image/png" in v1
    Bytes       []byte             `bson:"bytes"`
    Width       int                `bson:"width"`
    Height      int                `bson:"height"`
    Size        int                `bson:"size"`
    UploadedBy  primitive.ObjectID `bson:"uploaded_by"`
    CreatedAt   time.Time          `bson:"created_at"`
    LastUsedAt  time.Time          `bson:"last_used_at"` // stamped on every store, incl. reuse (§5)
}
```

Index: `{hash: 1}` unique. The bytes are never updated; only `last_used_at` changes (§5).

### 1.3 Holdings

Unchanged. Two new read methods on `HoldingStore`:

* `HoldsSymbol(ctx, userId, symbol) (bool, error)` — owner-scoped, case-insensitive; gates a user's suggestion.
* `HeldSymbols(ctx) ([]SymbolCount, error)` — **unscoped** distinct symbols with holder counts, for the super admin's **New** tab only. This is the one deliberate exception to owner scoping; the service calls it only after the super-admin check.

## 2. State machine

`LogoService.Put` is the single PUT write path (image, rename, symbols, approve) and `Delete` the single DELETE path. Each reads the company and decides **inside one Mongo transaction** (`Store.InTransaction`); a concurrent change conflicts and the transaction re-runs with fresh state, so races resolve in Mongo, not in Go. Every refusal happens before any write. `DELETE ?expect=<state>` answers `409` (`ErrLogoChanged`) without writing when the company is no longer in that state; the Logos page always sends it.

| Request | Caller | From | To | Else |
|---|---|---|---|---|
| `PUT image` | user / admin | New (no company → create one, named by the name most holders typed for the symbol, else the symbol) | Pending (`pending.submitted_by = me`) | must hold the symbol, else `403` |
| `PUT image` | user / admin | Pending, own | Pending (new `pending.media_id`) | — |
| `PUT image` | user / admin | Pending, other's | — | `409 awaiting review` |
| `PUT image` | user / admin | Decided / Removed | — | `403` |
| `PUT image` | super admin | any | Decided (`media_id` = upload; clears `pending`) | — |
| `PUT media_id` (approve) | super admin | Pending with `pending.media_id` = the sent `media_id` | Decided (`media_id` = the approved image) | stale id → `409 changed, re-review`; not Pending → `409` |
| `PUT name / symbols` | super admin | any (company must exist, or is created) | unchanged | symbol linked elsewhere → `409`; empty symbols → `400` |
| `DELETE` | user / admin | Pending, own | New (withdraw) | otherwise `403` |
| `DELETE` | super admin | Pending | New (reject) | — |
| `DELETE` | super admin | Decided | Removed | — |
| `DELETE` | super admin | Removed / New | company deleted → symbols New | — |
| any write | any | unknown symbol on DELETE | — | `404` |

Rules this table guarantees (PRD-020 §5):

* Users never overwrite or refill a super-admin decision (rows 4, 8).
* First suggestion wins (row 3; the filter `state: none` makes the second writer match nothing).
* Approve pins the reviewed image (row 6; filter includes `pending.media_id`).
* `DELETE` steps down one level per call; the Logos page labels each button by its effect (Reject / Remove logo / Delete company).
* A Pending suggestion survives its submitter deleting the holding (nothing in the table reads holdings after submission).

The transition decision is a **pure function** so it is tested exhaustively without Mongo:

```go
// internal/services/logo_rules.go
type LogoAction int

const (
    ActionUpload LogoAction = iota
    ActionApprove
    ActionEditCompany
    ActionDelete
)

// decideLogo returns the transition for (caller, current company, action), or
// a typed error mapped to 403 / 409 by the controller. company is nil when
// the symbol is unknown.
func decideLogo(isSuperAdmin bool, callerId primitive.ObjectID, company *domain.Company, action LogoAction, approveId *primitive.ObjectID) (LogoTransition, error)
```

## 3. API

New spec file `api/specs/logos/logos.yaml` (components in `portfolio-api.yaml`), regenerated with `go generate -tags tools ./...` and `npm run gen:api`.

```
GET    /api/logos                     caller's held symbols → entries
GET    /api/logos?symbols=A.NS,B.BO   those symbols → entries (act-as views)
GET    /api/logos?state=new|pending|decided|removed   super admin only, else 403
PUT    /api/logos/{symbol}            multipart/form-data
DELETE /api/logos/{symbol}
GET    /api/media/{id}                image/png
```

### 3.1 `GET /api/logos` — the map

```json
{
  "logos": {
    "JPL.NS": { "state": "decided", "media_id": "6761…a1" },
    "JPL.BO": { "state": "decided", "media_id": "6761…a1" },
    "TCS.NS": { "state": "pending", "mine": true, "media_id": "6761…b7" },
    "INFY.NS": { "state": "pending", "mine": false },
    "HDFCBANK.NS": { "state": "removed" }
  }
}
```

* Symbols with no company are omitted (= New, letters).
* `media_id` appears only when the viewer may see the image: Decided, or Pending + `mine`.
* `ETag` = weak hash of the body; `If-None-Match` match → `304` with no body.
* The same entry drives the Edit dialog's logo section (§6.3), so the dialog needs no extra endpoint.

### 3.2 `GET /api/logos?state=…` — super-admin tabs

`new` → `[{symbol, holders, name}]` from `HeldSymbols` minus linked companies that are not `none`; `name` is the script name most users typed for the symbol (each user counts once per name, case-insensitive, ties alphabetical; empty when none did). A suggestion that creates a company is named by the same rule (`HoldingStore.SymbolName`). `pending | decided | removed` → `[{id, name, symbols, media_id, pending: {media_id, submitted_by, submitted_at}, decided_at}]`. JSON is snake_case like the rest of the API. Non–super admin → `403`.

### 3.3 `PUT /api/logos/{symbol}` — multipart parts

| Part | Who | Meaning |
|---|---|---|
| `image` (file) | anyone | upload (suggest / replace / set) |
| `media_id` | super admin | approve this pending image |
| `name` | super admin | rename the company |
| `symbols` (repeated) | super admin | replace the full symbol list (uppercased, ≥ 1) |
| `expect_symbols` (repeated) | super admin | with `symbols`: the list the caller saw; a company whose list differs → `409`, so a stale tab never overwrites another link |

`image` and `media_id` are mutually exclusive (`400`). A user sending anything but `image` gets `403`. Response: the symbol's entry (§3.1 shape) plus, for the super admin, the company.

Status codes: `200`, `400` (bad combination, empty symbols, undecodable image), `403`, `404` (DELETE on an unknown symbol), `409` (awaiting review, stale approve, symbol linked elsewhere), `413` (> 2 MB), `415` (not PNG / JPEG / WebP).

### 3.4 `GET /api/media/{id}`

* Decided media (referenced as some company's `media_id`): any logged-in user.
* Pending media: the submitter and the super admin; everyone else `404` (no enumeration).
* Headers: `Content-Type: image/png`, `Cache-Control: private, max-age=31536000, immutable`, `ETag: "<hash>"`.

### 3.5 Authorization note

Role checks run in `LogoService` (via `decideLogo` and the `state=` guard), not by URL prefix. Every super-admin-only action has a test proving a `user` and a region `admin` get `403` (§8). Whether this pattern should replace `/admin/*` path gating elsewhere is **out of scope** and parked for a separate discussion.

## 4. Upload pipeline

Pure function, tested directly:

```go
// internal/services/logo_image.go
// NormalizeLogo turns an untrusted upload into the stored PNG: size-capped,
// decoded by content (never by extension), fitted into 128×128 with the
// aspect ratio kept, and re-encoded — which also drops metadata and any
// trailing payload.
func NormalizeLogo(raw []byte) (png []byte, width, height int, err error)
```

1. `len(raw) > 2 MB` → `ErrTooLarge` (`413`). The controller also caps the request body so oversized uploads are cut off before buffering.
2. `image.DecodeConfig` on the bytes: only `png`, `jpeg`, `webp` → else `ErrUnsupported` (`415`). **No SVG.** Reject decoded dimensions above 4096×4096 (decompression bombs).
3. Decode; scale to fit 128×128 with `golang.org/x/image/draw.CatmullRom` (never upscale).
4. Encode PNG (keeps transparency).
5. `sha256` → look up `media.hash`; reuse the existing id, else insert.

New dependency: `golang.org/x/image` (WebP decoding + resampling), the Go project's own extension module.

## 5. Backend layering

| Layer | File | Responsibility |
|---|---|---|
| domain | `internal/domain/company.go`, `media.go` | types above |
| persistence | `internal/persistence/companies.go` | `CompanyStore`: `BySymbols`, `ByState`, `BySymbol`, conditional transitions (`findOneAndUpdate` with state filter), `Delete` |
| persistence | `internal/persistence/media.go` | `MediaStore` (Mongo impl of the ADR-0005 interface): `Put` (dedup by hash), `Get`, `DeleteIfUnreferenced` |
| persistence | `internal/persistence/holdings.go` | + `HoldsSymbol`, `HeldSymbols` |
| db | `internal/db/mongo.go` | indexes §1 |
| services | `internal/services/logo_rules.go` | `decideLogo` (pure) |
| services | `internal/services/logo_image.go` | `NormalizeLogo` (pure) |
| services | `internal/services/logos.go` | `LogoService`: `Map`, `List`, `Put`, `Delete`, `Media`; each opens a tracing span and binds `logger := s.log(ctx)` |
| controllers | `internal/controllers/logos.go` | thin strict-server wrappers; ETag / `304`; body cap |
| httpserver | route registration | `/api/logos*`, `/api/media/*` behind `AuthGate` (logged in), `CSRFCheck` on PUT/DELETE |

**Orphan cleanup.** Every operation that moves a company off a media id (replace, reject, withdraw, remove, delete company) runs in `Store.InTransaction` and ends with `LogoService.dropUnreferenced`, which deletes an image (`MediaStore.Delete`) only when no company has it as `media_id` or `pending.media_id`. No stored counters (they drift).

**Reuse vs cleanup race.** `MediaStore.Put` is one upsert on `hash` that always writes the document (`$set: {last_used_at}`; bytes only in `$setOnInsert`), even when the bytes already exist. A transaction reusing image X and one deleting X as unreferenced therefore write the same document; Mongo raises a write conflict and `WithTransaction` retries the loser, which then re-inserts the bytes or sees the new reference. A read-only reuse would let both commit and leave a reference to deleted bytes (Codex review on #471).

## 6. Frontend

### 6.1 `StockIcon` (one component, both UIs)

Today `ui2/overview/Ui2Holdings.tsx:107` and `ui2/transactions/Ui2TransactionsPage.tsx:227` both inline `sym.split('.')[0].slice(0, 4)` + `stockIconStyle(sym)`; glass shows no tile. Extract a shared `components/StockIcon.tsx` (moving `stockIconStyle` from `ui2/overview/holdingIcon.ts` to `lib/stockIcon.ts`):

* map has a visible `media_id` → `<img src="/api/media/{id}" alt="">` inside the 31×31 tile, `object-fit: contain`, neutral background and padding (uniform tile in every theme).
* otherwise, or on `<img>` `error` → today's UI_2.0 letters and colours.
* styling: the UI_2.0 class `u2-stock-icon` keeps applying under `data-ui="ui2"`; a `stock-icon` base class in `styles/` gives glass the same size, radius and font with glass tokens.

Used in four places:

| UI | File | Where |
|---|---|---|
| UI_2.0 | `ui2/overview/Ui2Holdings.tsx` | replaces the inline tile |
| UI_2.0 | `ui2/transactions/Ui2TransactionsPage.tsx` | replaces the inline tile |
| glass | `features/holdings/HoldingsTable.tsx` (Script cell) | new, left of the script name |
| glass | `features/transactions/TransactionsAllTable.tsx` (symbol cell) | new, left of the name |

### 6.2 `LogoMapProvider` / `useLogo(symbol)`

`lib/logos/LogoMapContext.tsx`, mounted in `ShellLayout` (`components/shell/AppShell.tsx`), above both shells. Fetches `GET /api/logos` once; revalidates with `If-None-Match` on route change and `visibilitychange` → visible. `useLogo` registers each symbol a tile shows; symbols the held map doesn't cover (e.g. a target user's holdings in admin act-as views) are fetched once in one batched `GET /api/logos?symbols=…`, after the first held load so held symbols are never fetched twice. The server applies the logged-in viewer's visibility. Exposes `refresh()` for the dialog and Logos page after a write.

### 6.3 Edit dialog logo section

`features/holdings/LogoField.tsx`, rendered by `AddEditModal` **only** when editing an existing holding and not in act-as (`userId` unset). Shared by both shells. States from the map entry:

| Entry | Shows |
|---|---|
| absent (New) | "Logo (optional)" + choose image. The chosen file is only staged: a preview with **Upload** / **Cancel** appears, and nothing is sent until Upload, so cancelling the edit leaves no suggestion behind |
| pending, mine | image + "Awaiting review" + Replace / Withdraw |
| pending, not mine | "A logo for this company is awaiting review." |
| decided | logo, read-only |
| removed | nothing |

The logo uploads on its own button, independent of the holding Save, so it never blocks or fails a holding edit.

### 6.4 Logos page

`features/admin/AdminLogos.tsx` at `/admin/logos` (`RequireSuperAdmin`) hosts `features/logos/LogosManager.tsx`, shared by both UIs; both admin navs gain **Logos** for the super admin. Inner tabs **New / Pending / Decided / Removed** call `GET /api/logos?state=…`. The page runs one write at a time, loads latest-request-wins (quiet reloads after a write), clears rows on tab switch, keeps an edit form open when the server refuses it, and offers **Link to company** on New symbols. New rows show the company name over the symbol; Pending rows show "Suggested by" the submitter's username, resolved from the shared `features/admin/userNames.ts` cache (filled by `useAdminUsers`, else one `GET /admin/users?include_hidden=1`; the id shows if that fails). In the holding Edit dialog (own portfolio only), `features/holdings/LogoField.tsx` lets a user suggest, replace or withdraw their own suggestion; it never blocks the holding's Save.

| Tab | Row | Actions |
|---|---|---|
| New | company (letter tile + name), symbol, holders | Upload logo · Link to company |
| Pending | suggestion vs letters, company, submitter, date | Approve · Replace · Reject |
| Decided | logo, company, symbols (× unlinks one when there are several) | Change logo · Remove logo |
| Removed | letters, company, symbols (× as above) | Add logo · Delete company |

Name and symbols are read-only on the page: the name is derived from the holders' script names, and symbols are added only by **Link to company** on New (or removed with ×). The API's `PUT name / symbols` stays for those two uses; the page has no free-text rename or symbol editor.

## 7. Edge cases

* **Symbol case**: stored uppercase; requests uppercased before lookup.
* **Approve after the submitter replaced the image**: `409`, the page refetches and shows the new image.
* **Two users suggest at once**: one wins, the other sees "awaiting review".
* **Linking a symbol that is held under a pending suggestion of another company**: `409` from the unique index; the super admin resolves by deleting or editing one company.
* **Same image for several ETFs**: one media document, several references; removing it from one company keeps it for the others.
* **Glass shell**: gains the tile (D11). Visible change for glass users on day one, even before any logo exists: letters appear left of every script name.

## 8. Testing

Behaviour only (project rules); `mtest` for stores/services, pure functions directly.

* `decideLogo`: table test over every (role, state, own/other, action) row of §2, including every super-admin-only action returning `403` for `user` and region `admin`.
* `NormalizeLogo`: PNG / JPEG / WebP accepted and fitted to 128; SVG and text → unsupported; > 2 MB → too large; huge dimensions → rejected; output decodes as PNG; same input → same hash.
* `LogoService.Map`: Pending visible to submitter only; Removed carries no `media_id`; unknown symbols omitted.
* `GET /media/{id}`: pending media → `404` for another user, `200` for submitter and super admin.
* Orphan cleanup: replace deletes the old image only when no other company references it.
* Frontend: `StockIcon` renders `<img>` for a map hit and letters otherwise / on error, in both a UI_2.0 and a glass table; `LogoField` renders each §6.3 state and hides in add mode and act-as; Logos page lists and actions per tab.

## 9. Slices

Feature branch `feat/PD-064-company-logos`; one PR per slice targeting it; backend before its frontend; each passes the three gates.

| # | Side | Slice | Value alone | Test that fails without it |
|---|---|---|---|---|
| 0 | docs | PRD-020, DD-020, ADR-0005, PD-064 plan, visual spec | design agreed | — |
| 1 | BE | `media` + `companies` + indexes, `NormalizeLogo`, super-admin `PUT image`, `GET /logos` (+ ETag), `GET /media/{id}`, orphan cleanup on replace | super admin seeds logos via curl; served | super-admin PUT → map has the id; user PUT → `403`; SVG / > 2 MB rejected |
| 2 | FE | shared `StockIcon` + `LogoMapProvider`; replaces the two UI_2.0 inline tiles and adds the tile to the two glass tables | **users of both UIs see logos** | `<img>` on a map hit, letters otherwise, in a UI_2.0 and a glass table |
| 3 | BE | `PUT name/symbols`, stepped `DELETE`, `GET ?state=new\|decided\|removed`, `HeldSymbols` | company management via curl; remove locks | unique-symbol `409`; remove → Removed; delete → New |
| 4 | FE | Logos page: New / Decided / Removed | management in the UI | tab lists + per-state actions |
| 5 | BE | user `PUT image` → Pending, approve via `media_id`, reject / withdraw, Pending visibility in map + media, `?state=pending` | suggestion flow via curl | first wins; second `409`; stale approve `409`; other user can't see Pending |
| 6 | FE | `LogoField` in the Edit dialog + Pending tab | full feature | each dialog state; approve / reject from the tab |

## 10. Deferred

* **Auto-fetch** (PRD-020 §8): adds an `auto` state below `pending`/`decided`; same transition table with auto-fetch as a lowest-priority writer.
* **`/admin/*` vs role-in-service authz** as a project-wide convention.
* GCS `MediaStore` (ADR-0005 §5).
