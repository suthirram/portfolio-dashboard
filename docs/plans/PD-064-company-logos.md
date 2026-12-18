# PD-064: Rollout plan — company logos

* **Status**: In progress: docs #470 merged; slice 1 #471 and slice 2 #472
  (stacked on #471) open; slices 3–6 not started
* **Owner**: project owner
* **Goal**: Holdings show their company's logo instead of the letter tile, in
  UI_2.0 and glass alike, with no prompt to any user. Logos live in one central
  store keyed by company and looked up by symbol. The super admin manages them
  on Administration → Logos (New / Pending / Decided / Removed); a user may
  suggest one logo from the holding Edit dialog while the super admin has not
  decided, visible only to them until approved.
* **Architecture**: two Mongo collections. `companies` (name, symbols, state,
  live `media_id`, `pending` suggestion) and a generic `media` collection
  (immutable PNG bytes, unique sha256 `hash`; ADR-0005). `LogoService` owns
  the viewer's map, uploads, company edits, the stepped delete and the
  suggestion flow; the role × state rules live in the pure `decideLogo`, the
  upload pipeline in the pure `NormalizeLogo`. Three `/api/logos` endpoints +
  `/api/media/{id}`; the backend decides by role and state. The frontend loads
  one per-viewer map (ETag-revalidated) behind a shared `StockIcon` used by
  both UIs.
* **Tech stack**: Go 1.26, echo v4 + oapi-codegen v2.7 strict server
  (multipart request, binary response), mongo-driver v1, zap, OpenTelemetry;
  React 18, TypeScript 5.4, vitest 4 + Testing Library, openapi-typescript.
  **New dependency**: `golang.org/x/image` (WebP decode, resampling).
* **Spec**: [PRD-020](../prds/PRD-020-company-logos.md) ·
  [DD-020](../designs/DD-020-company-logos.md) ·
  [ADR-0005](../adrs/ADR-0005-media-in-mongo.md) ·
  [dependency manifest](../feature-deps/PD-064-company-logos.md) ·
  [visual spec](../visuals/PD-064-company-logos.html)

## Revisions during implementation

Where the shipped code differs from the tasks below, the code (and this list)
wins. Later tasks build on the shipped version.

| Date | Task | Change | Why | Where |
|---|---|---|---|---|
| 2026-12-17 | 2 | `golang.org/x/image` pinned to **v0.46.0**, not `@latest` | later releases also upgrade `x/text` and `x/tools` | #471 |
| 2026-12-17 | 3 | `EnsureIndexes` test expects the `companies` and `media` collections and asserts `companies.symbols` is unique | the index test counts one response per collection | #471 |
| 2026-12-17 | 3 | `MediaStore.Put` is one upsert on `hash` that always stamps `last_used_at` (`domain.Media.LastUsedAt`); `byHash` is gone; `persistence/media_test.go` asserts reuse is a write | a read-only reuse races `dropUnreferenced` (write skew); see DD-020 §5 | #471 (Codex review) |
| 2026-12-17 | 5 → 7 | `frontend/src/lib/api/schema.gen.ts` is regenerated in slice 2, not staged in Task 5 | the repo hook rejects backend PRs that touch `frontend/` | #471 / #472 |
| 2026-12-17 | 6 | `TestGetMedia_UnreferencedNotFound` added; `TestPutLogo_UserForbidden` also covers a region admin | authz coverage | #471 |
| 2026-12-17 | 7, 8 | `getLogos(symbols)` added; `LogoMapProvider` takes `register(symbol)` from `useLogo` and fetches symbols the held map doesn't cover in one batch; `revalidateHeld` (navigation, focus) is separate from `refresh` (after writes); `LogoMapContext.test.tsx` added; test providers pass `register` | admin act-as views showed letters for symbols the admin doesn't hold (Codex review) | #472 |
| 2026-12-17 | 9 | `SectorTables.test.tsx` / `SectorNavigation.test.tsx` text queries ignore `[aria-hidden="true"]` | a test ticker's tile letters equal its script name | #472 |
| 2026-12-18 | 10–18 | `LogoService.Put` is the single PUT write path (image, rename, symbols, approve); `Upload`/`EditCompany` are gone; all refusals happen before any write, in one transaction | one place decides role × state; no partial writes | #478 |
| 2026-12-18 | 10–18 | `Put` and `Delete` read and decide inside the transaction | a concurrent upload must turn "delete company" back into "remove logo" | #478 |
| 2026-12-18 | 18 | `DELETE ?expect=<state>` → `409 ErrLogoChanged` when the state differs; the Logos page always sends it | a double click or stale tab must not step a company down twice | #481 (Codex review on #480) |
| 2026-12-18 | 15–17 | Logos page: in-flight guard, latest-request-wins loading, quiet reloads, edit form kept on error, **Link to company**, rows cleared on tab switch | stale or racing responses showed the wrong tab; a refused save lost the typed text | #480 |
| 2026-12-18 | 15 | `request()` takes `FormData`; `requestForm` removed; `LogoPending` is a named schema | one request path (reuse) | #477 / #481 |
| 2026-12-18 | 10–18 | Suggestions require holding the symbol (`requireHeld`), checked in the transaction; held symbols are trimmed and upper-cased; text parts over 256 bytes are rejected, not truncated | block suggestions for symbols the user doesn't hold; silent truncation corrupts names | #478 (Codex review) |
| 2026-12-18 | 19–21 | Slice 6 ships `LogoField` (Edit dialog, own portfolio only) and the **Pending** tab (Approve sends `media_id`; Reject sends `expect=pending`) | final shape of the suggest and review UI | slice 6 PR |
| 2026-12-18 | 19–21 | A refused write on the Logos page (e.g. a stale-approval 409) reloads the shown tab before showing the message | the row kept a stale `media_id`, so a retry repeated the refused approve (Codex review on #483) | #483 |
| 2026-12-18 | post-22 | `LogoNewSymbol.name` and company names: New rows show the name most users typed for the symbol (each user once per name, ties alphabetical); a suggestion creates its company with the same name via `HoldingStore.SymbolName`, not the bare symbol | the Logos page showed only tickers (`JPL.NS`) | #485 (Codex review: count holders, not holdings) |
| 2026-12-18 | post-22 | Pending rows show the submitter's username from a shared `userNames` cache (filled by `useAdminUsers`, one `include_hidden` fetch on a miss) | a raw user id told the super admin nothing | #486, re-landed on the feature branch (it merged into the already-merged #485 branch and was stranded) |
| 2026-12-18 | 9–18 | Slices 2–5 were stranded on stacked branches and re-landed as #477, #478, #480, #481 | children merged into parent branches after the parents had merged | #477, #478, #480, #481 |

## Rules this plan follows

| Rule | Source | How it shows up here |
|---|---|---|
| Reuse before writing | CLAUDE.md | `stockIconStyle` moved (not copied) into `lib/stockIcon.ts`; one `StockIcon` for both UIs replaces two inline copies; `request()` error parsing extracted and shared with the multipart helper; `HoldingStore.ListByUser` reused for "symbols I hold"; `txRunner`, `translateFindErr`, `superAdminCaller`, `forbiddenMsg` reused |
| Feature branch, PR per task | memory | `feat/PD-064-company-logos` from `main`; each slice branches from it and its PR targets it; the feature branch merges to `main` when slice 6 lands |
| Frontend and backend never in one PR | CLAUDE.md | slices 1, 3, 5 backend; 2, 4, 6 frontend |
| Three gates per slice | `task-breakdown` | §PR sequence |
| PR body < 200 words, What / How to test / No regression | `task-breakdown` | §PR bodies |
| Curl in endpoint PRs | CLAUDE.md | Tasks 6, 12, 18 |
| Behaviour tests only | CLAUDE.md | pure functions tested directly; mtest only for handler authz/flows; no DB-error tests |
| `Id` casing, never `uid` | CLAUDE.md | new code uses `userId`, `mediaId`, `currentUserId` |
| Logging + tracing | CLAUDE.md | every `LogoService` method opens a span; `logger := s.log(ctx)` bound once where it logs; `zap.Error(err)` |
| Gitmoji, subject ≤ 50 chars, no attribution | CLAUDE.md | every commit below |
| Edit tool for source | CLAUDE.md | Modify steps show current → replacement |
| `lint:changed` before frontend commits | memory | Tasks 9, 15, 21 |

## File map

| Action | File | Responsibility |
|---|---|---|
| Create | `docs/feature-deps/PD-064-company-logos.md` | dependency manifest (`golang.org/x/image`; AGENTS.md) |
| Create | `backend/internal/domain/company.go`, `company_test.go` | `Company`, `PendingLogo`, `LogoState`, `LogoDisplay`, `Display()`, `NormalizeSymbol` |
| Create | `backend/internal/domain/media.go` | `Media` |
| Create | `backend/internal/persistence/companies.go` | `CompanyStore` |
| Create | `backend/internal/persistence/media.go` | `MediaStore` (put with hash dedup, get, delete) |
| Modify | `backend/internal/persistence/persistence.go` | `Companies`, `Media` on `Store` |
| Modify | `backend/internal/persistence/holdings.go` | `HeldSymbols` (slice 3) |
| Modify | `backend/internal/db/mongo.go` | `companies` + `media` indexes |
| Create | `backend/internal/services/logo_image.go`, `_test.go` | `NormalizeLogo`, `fitWithin` |
| Create | `backend/internal/services/logo_rules.go`, `_test.go` | `decideLogo`, `entryFor`, `mediaVisible`, logo errors |
| Create | `backend/internal/services/logos.go` | `LogoService` |
| Create | `backend/api/specs/logos/logos.yaml` | `/logos`, `/logos/{symbol}`, `/media/{id}` |
| Modify | `backend/api/specs/openapi.yaml`, `portfolio-api.yaml` | wiring, `Logo*` schemas, tag |
| Modify | `backend/api/models.gen.go`, `server.gen.go` | regenerated |
| Create | `backend/internal/controllers/logos.go`, `logos_test.go` | handlers, multipart reading, ETag, error mapping |
| Modify | `backend/internal/controllers/controllers.go` | wire `LogoService` |
| Modify | `backend/internal/httpserver/server.go` | serve `logos/logos.yaml` |
| Modify | `backend/go.mod`, `go.sum` | `golang.org/x/image` |
| Modify | `frontend/src/lib/api/schema.gen.ts` | regenerated |
| Modify | `frontend/src/lib/api/client.ts` | `parseResponse` extracted; `requestForm`; `getLogoMap`, `mediaUrl`, `listLogos`, `putLogo`, `deleteLogo`; `Logo*` types |
| Create | `frontend/src/lib/stockIcon.ts` | moved from `ui2/overview/holdingIcon.ts`; + `stockIconLetters` |
| Delete | `frontend/src/ui2/overview/holdingIcon.ts` | moved |
| Create | `frontend/src/lib/logos/LogoMapContext.tsx` | `LogoMapProvider`, `useLogo`, `useLogoRefresh` |
| Create | `frontend/src/components/StockIcon.tsx`, `StockIcon.css`, `StockIcon.test.tsx` | the shared tile |
| Modify | `frontend/src/components/shell/AppShell.tsx` | `ShellLayout` mounts `LogoMapProvider` |
| Modify | `frontend/src/ui2/overview/Ui2Holdings.tsx`, `ui2/transactions/Ui2TransactionsPage.tsx` | use `StockIcon` |
| Modify | `frontend/src/features/holdings/HoldingsTable.tsx`, `features/transactions/TransactionsAllTable.tsx` | glass gains `StockIcon` |
| Create | `frontend/src/features/logos/LogosManager.tsx`, `LogosManager.test.tsx`, `logos.css` | Logos page body (both UIs) |
| Create | `frontend/src/features/admin/AdminLogos.tsx` | route dispatcher (UI_2.0 intro + tabs / glass `AdminShell`) |
| Modify | `frontend/src/ui2/admin/Ui2AdminUsers.tsx` | `Ui2AdminTabs` gains Logos |
| Modify | `frontend/src/App.tsx` | `/admin/logos` route |
| Create | `frontend/src/features/holdings/LogoField.tsx`, `LogoField.test.tsx` | Edit dialog logo section |
| Modify | `frontend/src/features/holdings/AddEditModal.tsx` | render `LogoField` when editing own holding |

## PR sequence

Feature branch `feat/PD-064-company-logos` is cut from `main` in Task 0. Every slice branch is cut from the feature branch and its PR targets it.

| PR | Branch | Side | Slice | No regression | Adds value | Test that fails without it |
|---|---|---|---|---|---|---|
| 0 | `docs/pd-064-company-logos` → `main` | docs | PRD-020, DD-020, ADR-0005, this plan, visual spec | docs only | design agreed | — |
| 1 | `feat/pd-064-s1-logo-store` | BE | store, upload pipeline, super-admin upload, map + ETag, media | new routes and collections only | super admin seeds logos via curl; served | `TestDecideLogo_Slice1`, `TestNormalizeLogo_*`, `TestPutLogo_UserForbidden`, `TestListLogos_ETag304` |
| 2 | `feat/pd-064-s2-stock-icon` | FE | shared `StockIcon` + map provider in both UIs | letters identical to today in UI_2.0; empty map → letters | **everyone sees logos** | `StockIcon.test.tsx` |
| 3 | `feat/pd-064-s3-company-admin` | BE | edit name/symbols, stepped delete, `?state=` listings | user calls still `403` | company management via curl | `TestDecideLogo_Slice3`, `TestPutLogo_SymbolTaken409`, `TestListLogos_StateForbiddenForUser` |
| 4 | `feat/pd-064-s4-logos-page` | FE | Logos page: New / Decided / Removed | new route only | management in the UI | `LogosManager.test.tsx` |
| 5 | `feat/pd-064-s5-suggestions` | BE | user suggestions, approve, reject, withdraw, pending visibility | super-admin flows unchanged | suggestion flow via curl | `TestDecideLogo` (full table), `TestMediaVisible`, `TestPutLogo_ApproveReviewedImage`, `TestPutLogo_SecondSuggestion409` |
| 6 | `feat/pd-064-s6-suggest-ui` | FE | Edit dialog `LogoField` + Pending tab | field only in edit mode, own holding | full feature | `LogoField.test.tsx`, Pending cases in `LogosManager.test.tsx` |

## PR bodies

Each PR writes its body to `/tmp/pd-064-pr.md` first (the repo hook requires `gh pr create --body-file` with these three sections). Template (< 200 words):

```markdown
## What
<value of the slice>

## How to test
1. <steps / curl from the task>
- Automated: `<command>` (N tests pass)

## No regression
<why existing flows are untouched>
```

---

## Task 0: Docs PR and feature branch

**Files:** `docs/prds/PRD-020-company-logos.md`, `docs/designs/DD-020-company-logos.md`, `docs/adrs/ADR-0005-media-in-mongo.md`, `docs/plans/PD-064-company-logos.md`, `docs/visuals/PD-064-company-logos.html`, `docs/visuals/README.md`, `docs/feature-deps/PD-064-company-logos.md`

* [ ] **Step 1: Branch from `main` and commit the docs**

WHY: the design lands on `main` before any code (CLAUDE.md "Plans and big tasks").

```bash
git switch main && git pull --ff-only
git switch -c docs/pd-064-company-logos
git add docs/prds/PRD-020-company-logos.md docs/designs/DD-020-company-logos.md \
  docs/adrs/ADR-0005-media-in-mongo.md docs/plans/PD-064-company-logos.md \
  docs/visuals/PD-064-company-logos.html docs/visuals/README.md docs/feature-deps/PD-064-company-logos.md
git commit -m "📝 PD-064: Company logos PRD, DD, ADR, plan"
git push -u origin docs/pd-064-company-logos
gh pr create --base main --title "📝 PD-064: Add the company logos PRD, design, ADR and plan" --body-file /tmp/pd-064-pr.md
```

* [ ] **Step 2: After the docs PR merges, cut the feature branch**

```bash
git switch main && git pull --ff-only
git switch -c feat/PD-064-company-logos && git push -u origin feat/PD-064-company-logos
```

Expected: `feat/PD-064-company-logos` exists on origin at `main`'s head.

---

## Slice 1 (BE): logo store, upload, map, media

Branch: `git switch feat/PD-064-company-logos && git switch -c feat/pd-064-s1-logo-store`

## Task 1: Domain types

**Files:** Create `backend/internal/domain/company.go`, `backend/internal/domain/company_test.go`, `backend/internal/domain/media.go`

* [ ] **Step 1: Company and logo states**

WHY: DD-020 §1.1. Only `none | pending | decided` is stored; the four UI tabs are derived by `Display()`, so "Removed" (decided, no logo) can never drift from its fields. A nil `*Company` is a symbol the store doesn't know, which displays as New — making `Display` nil-safe lets every caller treat "unknown" and "none" the same.

```go
package domain

import (
 "strings"
 "time"

 "go.mongodb.org/mongo-driver/bson/primitive"
)

// LogoState is a company's stored logo state (DD-020 §1.1). The UI's
// "Removed" is LogoDecided with no MediaId.
type LogoState string

const (
 LogoNone    LogoState = "none"    // no logo; open for one suggestion
 LogoPending LogoState = "pending" // a user's suggestion awaits review
 LogoDecided LogoState = "decided" // the super admin's call; final
)

// LogoDisplay is the derived four-way state the UI shows (DD-020 §1.1).
type LogoDisplay string

const (
 DisplayNew     LogoDisplay = "new"
 DisplayPending LogoDisplay = "pending"
 DisplayDecided LogoDisplay = "decided"
 DisplayRemoved LogoDisplay = "removed"
)

// PendingLogo is a user's suggestion awaiting super-admin review.
type PendingLogo struct {
 MediaId     primitive.ObjectID `bson:"media_id"`
 SubmittedBy primitive.ObjectID `bson:"submitted_by"`
 SubmittedAt time.Time          `bson:"submitted_at"`
}

// Company owns one logo and the symbols that resolve to it. A symbol
// belongs to at most one company (unique index on symbols).
type Company struct {
 Id        primitive.ObjectID  `bson:"_id,omitempty"`
 Name      string              `bson:"name"`
 Symbols   []string            `bson:"symbols"` // NormalizeSymbol form, at least one
 State     LogoState           `bson:"state"`
 MediaId   *primitive.ObjectID `bson:"media_id,omitempty"` // live logo; Decided only
 Pending   *PendingLogo        `bson:"pending,omitempty"`  // set iff State == LogoPending
 DecidedBy *primitive.ObjectID `bson:"decided_by,omitempty"`
 DecidedAt *time.Time          `bson:"decided_at,omitempty"`
 CreatedAt time.Time           `bson:"created_at"`
 UpdatedAt time.Time           `bson:"updated_at"`
}

// Display derives the UI state. A nil company (unknown symbol) is New.
func (c *Company) Display() LogoDisplay {
 switch {
 case c == nil || c.State == LogoNone:
  return DisplayNew
 case c.State == LogoPending:
  return DisplayPending
 case c.MediaId != nil:
  return DisplayDecided
 default:
  return DisplayRemoved
 }
}

// NormalizeSymbol is the one canonical key for a symbol: trimmed and
// upper-cased, so "jpl.ns" and "JPL.NS" resolve to the same company.
func NormalizeSymbol(symbol string) string {
 return strings.ToUpper(strings.TrimSpace(symbol))
}
```

* [ ] **Step 2: Media**

WHY: ADR-0005. Media documents are immutable; `Hash` makes identical uploads share one document.

```go
package domain

import (
 "time"

 "go.mongodb.org/mongo-driver/bson/primitive"
)

// Media is one stored image (ADR-0005). Never updated in place: a change
// stores a new document and moves the reference.
type Media struct {
 Id          primitive.ObjectID `bson:"_id,omitempty"`
 Hash        string             `bson:"hash"` // sha256 hex of Bytes, unique
 ContentType string             `bson:"content_type"`
 Bytes       []byte             `bson:"bytes"`
 Width       int                `bson:"width"`
 Height      int                `bson:"height"`
 Size        int                `bson:"size"`
 UploadedBy  primitive.ObjectID `bson:"uploaded_by"`
 CreatedAt   time.Time          `bson:"created_at"`
}
```

* [ ] **Step 3: Test `Display` and `NormalizeSymbol`**

WHY: the four tabs and the symbol key are the contract every later slice relies on.

```go
package domain

import (
 "testing"

 "go.mongodb.org/mongo-driver/bson/primitive"
)

func TestCompanyDisplay(t *testing.T) {
 mediaId := primitive.NewObjectID()
 cases := []struct {
  name    string
  company *Company
  want    LogoDisplay
 }{
  {"unknown symbol", nil, DisplayNew},
  {"none", &Company{State: LogoNone}, DisplayNew},
  {"pending", &Company{State: LogoPending, Pending: &PendingLogo{MediaId: mediaId}}, DisplayPending},
  {"decided with logo", &Company{State: LogoDecided, MediaId: &mediaId}, DisplayDecided},
  {"decided without logo", &Company{State: LogoDecided}, DisplayRemoved},
 }
 for _, tc := range cases {
  if got := tc.company.Display(); got != tc.want {
   t.Errorf("%s: Display() = %q, want %q", tc.name, got, tc.want)
  }
 }
}

func TestNormalizeSymbol(t *testing.T) {
 if got := NormalizeSymbol("  jpl.ns "); got != "JPL.NS" {
  t.Errorf("NormalizeSymbol = %q, want JPL.NS", got)
 }
}
```

* [ ] **Step 4: Verify**

```bash
cd backend && go test ./internal/domain/ -run 'TestCompanyDisplay|TestNormalizeSymbol' -v
```

Expected: `--- PASS: TestCompanyDisplay`, `--- PASS: TestNormalizeSymbol`, `ok portfolio-dashboard/internal/domain`.

* [ ] **Step 5: Commit**

```bash
git add backend/internal/domain/company.go backend/internal/domain/company_test.go backend/internal/domain/media.go
git commit -m "✨ Add company and media domain types"
```

## Task 2: Upload pipeline

**Files:** Create `backend/internal/services/logo_image.go`, `backend/internal/services/logo_image_test.go`; Modify `backend/go.mod`, `backend/go.sum`

* [ ] **Step 1: Add `golang.org/x/image`**

WHY: the standard library has no WebP decoder and no quality resampler (DD-020 §4).

```bash
cd backend && go get golang.org/x/image@latest && go mod tidy
```

Expected: `go.mod` gains `golang.org/x/image vX.Y.Z`.

* [ ] **Step 2: `NormalizeLogo`**

WHY: an upload is untrusted. The size cap runs before any decoding; the format comes from the bytes (`image.DecodeConfig`), never the file name; dimensions are capped before a full decode (decompression bombs); re-encoding to PNG drops metadata and any trailing payload. Only PNG, JPEG and WebP decoders are accepted even if another package registers more (e.g. GIF). The hash is of the *output*, so the same picture uploaded twice dedups.

```go
package services

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "image"
 _ "image/jpeg" // registers the JPEG decoder
 "image/png"

 "golang.org/x/image/draw"
 _ "golang.org/x/image/webp" // registers the WebP decoder
)

const (
 // LogoMaxUploadBytes caps a raw upload (DD-020 §4).
 LogoMaxUploadBytes = 2 << 20
 logoMaxSourceSide  = 4096
 logoTileSide       = 128
)

var (
 ErrLogoTooLarge    = errors.New("logo: image larger than 2 MB")
 ErrLogoUnsupported = errors.New("logo: image must be PNG, JPEG or WebP")
)

// NormalizedLogo is an upload ready to store.
type NormalizedLogo struct {
 PNG    []byte
 Width  int
 Height int
 Hash   string // sha256 hex of PNG
}

var logoFormats = map[string]bool{"png": true, "jpeg": true, "webp": true}

// NormalizeLogo turns an untrusted upload into the stored PNG: size-capped,
// decoded by content, fitted into 128×128 with the aspect ratio kept (never
// upscaled), and re-encoded.
func NormalizeLogo(raw []byte) (NormalizedLogo, error) {
 if len(raw) > LogoMaxUploadBytes {
  return NormalizedLogo{}, ErrLogoTooLarge
 }
 config, format, err := image.DecodeConfig(bytes.NewReader(raw))
 if err != nil || !logoFormats[format] {
  return NormalizedLogo{}, ErrLogoUnsupported
 }
 if config.Width < 1 || config.Height < 1 || config.Width > logoMaxSourceSide || config.Height > logoMaxSourceSide {
  return NormalizedLogo{}, ErrLogoUnsupported
 }
 source, _, err := image.Decode(bytes.NewReader(raw))
 if err != nil {
  return NormalizedLogo{}, ErrLogoUnsupported
 }
 width, height := fitWithin(config.Width, config.Height, logoTileSide)
 target := image.NewNRGBA(image.Rect(0, 0, width, height))
 draw.CatmullRom.Scale(target, target.Bounds(), source, source.Bounds(), draw.Src, nil)
 var encoded bytes.Buffer
 if err := png.Encode(&encoded, target); err != nil {
  return NormalizedLogo{}, err
 }
 sum := sha256.Sum256(encoded.Bytes())
 return NormalizedLogo{PNG: encoded.Bytes(), Width: width, Height: height, Hash: hex.EncodeToString(sum[:])}, nil
}

// fitWithin scales width×height down to fit a side×side box, keeping the
// aspect ratio. It never upscales.
func fitWithin(width, height, side int) (int, int) {
 if width <= side && height <= side {
  return width, height
 }
 if width >= height {
  return side, max(1, height*side/width)
 }
 return max(1, width*side/height), side
}
```

* [ ] **Step 3: Tests**

WHY: every rejection path is a security boundary; the fit and dedup behaviour is what keeps documents small. The WebP fixture is a 1×1 lossless image (Go has no WebP encoder).

```go
package services

import (
 "bytes"
 "encoding/base64"
 "errors"
 "image"
 "image/color"
 "image/jpeg"
 "image/png"
 "testing"
)

func encodedPNG(t *testing.T, width, height int) []byte {
 t.Helper()
 canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
 for x := 0; x < width; x++ {
  canvas.Set(x, 0, color.NRGBA{R: 200, A: 255})
 }
 var out bytes.Buffer
 if err := png.Encode(&out, canvas); err != nil {
  t.Fatal(err)
 }
 return out.Bytes()
}

func TestNormalizeLogo_FitsInto128KeepingAspect(t *testing.T) {
 got, err := NormalizeLogo(encodedPNG(t, 400, 200))
 if err != nil {
  t.Fatalf("NormalizeLogo: %v", err)
 }
 if got.Width != 128 || got.Height != 64 {
  t.Errorf("size = %d×%d, want 128×64", got.Width, got.Height)
 }
 decoded, format, err := image.Decode(bytes.NewReader(got.PNG))
 if err != nil || format != "png" || decoded.Bounds().Dx() != 128 {
  t.Errorf("output does not decode as a 128-wide PNG: format=%q err=%v", format, err)
 }
}

func TestNormalizeLogo_NeverUpscales(t *testing.T) {
 got, err := NormalizeLogo(encodedPNG(t, 32, 32))
 if err != nil || got.Width != 32 || got.Height != 32 {
  t.Errorf("got %d×%d err=%v, want 32×32", got.Width, got.Height, err)
 }
}

func TestNormalizeLogo_AcceptsJPEGAndWebP(t *testing.T) {
 var jpegBytes bytes.Buffer
 if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil); err != nil {
  t.Fatal(err)
 }
 if _, err := NormalizeLogo(jpegBytes.Bytes()); err != nil {
  t.Errorf("JPEG rejected: %v", err)
 }
 webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
 if _, err := NormalizeLogo(webp); err != nil {
  t.Errorf("WebP rejected: %v", err)
 }
}

func TestNormalizeLogo_Rejects(t *testing.T) {
 cases := map[string]struct {
  raw  []byte
  want error
 }{
  "svg":           {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), ErrLogoUnsupported},
  "text":          {[]byte("not an image"), ErrLogoUnsupported},
  "over 2 MB":     {make([]byte, LogoMaxUploadBytes+1), ErrLogoTooLarge},
  "huge pixel dims": {encodedPNG(t, 5000, 1), ErrLogoUnsupported},
 }
 for name, tc := range cases {
  if _, err := NormalizeLogo(tc.raw); !errors.Is(err, tc.want) {
   t.Errorf("%s: err = %v, want %v", name, err, tc.want)
  }
 }
}

func TestNormalizeLogo_SameInputSameHash(t *testing.T) {
 raw := encodedPNG(t, 300, 300)
 first, _ := NormalizeLogo(raw)
 second, _ := NormalizeLogo(raw)
 if first.Hash == "" || first.Hash != second.Hash {
  t.Errorf("hashes %q / %q, want equal and non-empty", first.Hash, second.Hash)
 }
}
```

* [ ] **Step 4: Verify**

```bash
cd backend && go test ./internal/services/ -run TestNormalizeLogo -v
```

Expected: five `--- PASS: TestNormalizeLogo_*` lines, `ok portfolio-dashboard/internal/services`.

* [ ] **Step 5: Commit**

```bash
git add backend/go.mod backend/go.sum backend/internal/services/logo_image.go backend/internal/services/logo_image_test.go
git commit -m "✨ Normalize logo uploads to a 128px PNG"
```

## Task 3: Stores and indexes

**Files:** Create `backend/internal/persistence/companies.go`, `backend/internal/persistence/media.go`; Modify `backend/internal/persistence/persistence.go`, `backend/internal/db/mongo.go`

* [ ] **Step 1: `MediaStore`**

WHY: ADR-0005's put / get / delete interface. `Put` reuses an existing document with the same hash; losing an insert race to an identical upload (duplicate key) is the same outcome, so it reads the winner back.

```go
package persistence

import (
 "context"
 "errors"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.mongodb.org/mongo-driver/mongo"

 "portfolio-dashboard/internal/domain"
)

// MediaStore owns the media collection (ADR-0005): immutable image bytes,
// deduplicated by hash.
type MediaStore struct {
 col *mongo.Collection
}

// Put stores media and returns its id, reusing the stored document when the
// same bytes (hash) already exist.
func (s *MediaStore) Put(ctx context.Context, media domain.Media) (primitive.ObjectID, error) {
 ctx, cancel := context.WithTimeout(ctx, writeTimeout)
 defer cancel()

 if existing, err := s.byHash(ctx, media.Hash); err == nil {
  return existing.Id, nil
 } else if !errors.Is(err, ErrNotFound) {
  return primitive.NilObjectID, err
 }
 media.Id = primitive.NewObjectID()
 if _, err := s.col.InsertOne(ctx, media); err != nil {
  if mongo.IsDuplicateKeyError(err) {
   existing, findErr := s.byHash(ctx, media.Hash)
   return existing.Id, findErr
  }
  return primitive.NilObjectID, err
 }
 return media.Id, nil
}

func (s *MediaStore) byHash(ctx context.Context, hash string) (domain.Media, error) {
 var out domain.Media
 err := s.col.FindOne(ctx, bson.M{"hash": hash}).Decode(&out)
 return out, translateFindErr(err)
}

// Get returns one media document; ErrNotFound when absent.
func (s *MediaStore) Get(ctx context.Context, id primitive.ObjectID) (domain.Media, error) {
 ctx, cancel := context.WithTimeout(ctx, readTimeout)
 defer cancel()
 var out domain.Media
 err := s.col.FindOne(ctx, bson.M{"_id": id}).Decode(&out)
 return out, translateFindErr(err)
}

// Delete removes one media document. Callers check references first.
func (s *MediaStore) Delete(ctx context.Context, id primitive.ObjectID) error {
 ctx, cancel := context.WithTimeout(ctx, writeTimeout)
 defer cancel()
 _, err := s.col.DeleteOne(ctx, bson.M{"_id": id})
 return err
}
```

* [ ] **Step 2: `CompanyStore` (slice 1 methods)**

WHY: reads by symbol(s) and by media id serve the map, uploads and media visibility. `SetDecided` is the one write slice 1 needs (super-admin upload) and slice 3 reuses it for "remove logo" with a nil media id. It returns the document *before* the change so the service can clean up the images it dropped.

```go
package persistence

import (
 "context"
 "time"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.mongodb.org/mongo-driver/mongo"
 "go.mongodb.org/mongo-driver/mongo/options"

 "portfolio-dashboard/internal/domain"
)

// CompanyStore owns the companies collection (DD-020 §1.1). Symbols are
// stored in domain.NormalizeSymbol form; callers pass normalized keys.
type CompanyStore struct {
 col *mongo.Collection
}

// BySymbol returns the company a symbol links to; ErrNotFound when none.
func (s *CompanyStore) BySymbol(ctx context.Context, symbol string) (domain.Company, error) {
 ctx, cancel := context.WithTimeout(ctx, readTimeout)
 defer cancel()
 var out domain.Company
 err := s.col.FindOne(ctx, bson.M{"symbols": symbol}).Decode(&out)
 return out, translateFindErr(err)
}

// BySymbols returns every company linking any of symbols.
func (s *CompanyStore) BySymbols(ctx context.Context, symbols []string) ([]domain.Company, error) {
 if len(symbols) == 0 {
  return nil, nil
 }
 return s.find(ctx, bson.M{"symbols": bson.M{"$in": symbols}})
}

// ByMedia returns every company referencing mediaId as its live logo or as
// a pending suggestion. Identical images dedup, so several may match.
func (s *CompanyStore) ByMedia(ctx context.Context, mediaId primitive.ObjectID) ([]domain.Company, error) {
 return s.find(ctx, bson.M{"$or": bson.A{bson.M{"media_id": mediaId}, bson.M{"pending.media_id": mediaId}}})
}

func (s *CompanyStore) find(ctx context.Context, filter bson.M) ([]domain.Company, error) {
 ctx, cancel := context.WithTimeout(ctx, readTimeout)
 defer cancel()
 cursor, err := s.col.Find(ctx, filter)
 if err != nil {
  return nil, err
 }
 var out []domain.Company
 if err := cursor.All(ctx, &out); err != nil {
  return nil, err
 }
 return out, nil
}

// Insert stores a new company, setting its id. A symbol already linked to
// another company returns ErrDuplicate (unique index on symbols).
func (s *CompanyStore) Insert(ctx context.Context, company *domain.Company) error {
 ctx, cancel := context.WithTimeout(ctx, writeTimeout)
 defer cancel()
 company.Id = primitive.NewObjectID()
 if _, err := s.col.InsertOne(ctx, company); err != nil {
  if mongo.IsDuplicateKeyError(err) {
   return ErrDuplicate
  }
  return err
 }
 return nil
}

// SetDecided records the super admin's decision: mediaId is the live logo,
// nil means "removed" (letters, locked). Any pending suggestion is dropped.
// Returns the company as it was before the change.
func (s *CompanyStore) SetDecided(ctx context.Context, id primitive.ObjectID, mediaId *primitive.ObjectID, decidedBy primitive.ObjectID, at time.Time) (domain.Company, error) {
 set := bson.M{"state": domain.LogoDecided, "decided_by": decidedBy, "decided_at": at, "updated_at": at}
 unset := bson.M{"pending": ""}
 if mediaId != nil {
  set["media_id"] = *mediaId
 } else {
  unset["media_id"] = ""
 }
 return s.findAndUpdate(ctx, bson.M{"_id": id}, bson.M{"$set": set, "$unset": unset})
}

// findAndUpdate applies update to the one company matching filter and
// returns it as it was before. ErrNotFound when the filter matches nothing,
// which guarded transitions read as "state changed underneath you".
func (s *CompanyStore) findAndUpdate(ctx context.Context, filter, update bson.M) (domain.Company, error) {
 ctx, cancel := context.WithTimeout(ctx, writeTimeout)
 defer cancel()
 var before domain.Company
 err := s.col.FindOneAndUpdate(ctx, filter, update, options.FindOneAndUpdate().SetReturnDocument(options.Before)).Decode(&before)
 return before, translateFindErr(err)
}
```

* [ ] **Step 3: Wire onto `Store`**

WHY: services get stores from the bundle, never collections (persistence package rule).

Current (`persistence.go`):

```go
 Branding   *BrandingStore
 Migrations *MigrationStore
```

Replacement:

```go
 Branding   *BrandingStore
 Migrations *MigrationStore
 Companies  *CompanyStore // company logos (DD-020)
 Media      *MediaStore   // image bytes (ADR-0005)
```

Current (in `New`):

```go
  Branding:     &BrandingStore{col: db.Collection("app_branding")},
  Migrations:   &MigrationStore{col: db.Collection("migrations")},
```

Replacement:

```go
  Branding:     &BrandingStore{col: db.Collection("app_branding")},
  Migrations:   &MigrationStore{col: db.Collection("migrations")},
  Companies:    &CompanyStore{col: db.Collection("companies")},
  Media:        &MediaStore{col: db.Collection("media")},
```

* [ ] **Step 4: Indexes**

WHY: the unique multikey index on `symbols` is what enforces "a symbol belongs to at most one company" across documents (DD-020 §1.1); the media-reference indexes keep `ByMedia` (run on every image request and every cleanup) off a collection scan.

Current (`db/mongo.go`, inside the map literal):

```go
  "users": {
```

Replacement:

```go
  "companies": {
   {Keys: bson.D{{Key: "symbols", Value: 1}}, Options: options.Index().SetUnique(true)},
   {Keys: bson.D{{Key: "state", Value: 1}}},
   {Keys: bson.D{{Key: "media_id", Value: 1}}},
   {Keys: bson.D{{Key: "pending.media_id", Value: 1}}},
  },
  "media": {
   {Keys: bson.D{{Key: "hash", Value: 1}}, Options: options.Index().SetUnique(true)},
  },
  "users": {
```

* [ ] **Step 5: Verify**

```bash
cd backend && go build ./... && go vet ./internal/persistence/ ./internal/db/
```

Expected: no output, exit 0.

* [ ] **Step 6: Commit**

```bash
git add backend/internal/persistence/companies.go backend/internal/persistence/media.go \
  backend/internal/persistence/persistence.go backend/internal/db/mongo.go
git commit -m "✨ Add company and media stores with indexes"
```

## Task 4: Rules and `LogoService` (slice 1)

**Files:** Create `backend/internal/services/logo_rules.go`, `backend/internal/services/logo_rules_test.go`, `backend/internal/services/logos.go`

* [ ] **Step 1: Rules (slice 1 subset)**

WHY: DD-020 §2 puts every role × state decision in one pure function so it is tested exhaustively. Slice 1 only allows the super admin to upload; every other request is `ErrLogoForbidden`. Slices 3 and 5 extend this function (Tasks 11, 17). `entryFor` and `mediaVisible` are complete from the start: with no pending suggestions in slice 1 their pending branches are simply unreachable until slice 5 adds the writer.

```go
package services

import (
 "errors"

 "go.mongodb.org/mongo-driver/bson/primitive"

 "portfolio-dashboard/internal/domain"
)

var (
 ErrLogoForbidden      = errors.New("logo: not allowed")
 ErrLogoInvalid        = errors.New("logo: invalid request")
 ErrLogoNotFound       = errors.New("logo: not found")
 ErrLogoAwaitingReview = errors.New("logo: a logo for this company is awaiting review")
 ErrLogoStale          = errors.New("logo: the suggestion changed since you reviewed it")
 ErrLogoNotPending     = errors.New("logo: nothing to review")
)

// LogoAction is what a caller asks for on one symbol.
type LogoAction int

const (
 ActionUpload LogoAction = iota + 1
 ActionApprove
 ActionEditCompany
 ActionDelete
)

// LogoOp is the transition decideLogo allows.
type LogoOp int

const (
 OpSetDecided LogoOp = iota + 1 // super admin's image becomes the live logo
 OpEditCompany
 OpApprove
 OpReject
 OpRemove
 OpDeleteCompany
 OpSuggest
 OpWithdraw
)

// LogoRequest is one request against a symbol's company.
type LogoRequest struct {
 Action    LogoAction
 ApproveId primitive.ObjectID // ActionApprove: the image the super admin reviewed
}

// decideLogo returns the transition for (caller, company, request), or a
// typed error the controller maps to 400 / 403 / 404 / 409 (DD-020 §2).
// company is nil when the symbol is unknown.
func decideLogo(caller *domain.User, company *domain.Company, request LogoRequest) (LogoOp, error) {
 if caller.IsSuperAdmin() && request.Action == ActionUpload {
  return OpSetDecided, nil
 }
 return 0, ErrLogoForbidden
}

// LogoEntry is one symbol's logo as a viewer may see it (DD-020 §3.1).
type LogoEntry struct {
 Display domain.LogoDisplay
 MediaId *primitive.ObjectID // set only when the viewer may see the image
 Mine    bool                // pending suggestion is the viewer's own
}

// entryFor is viewerId's view of company: Decided shows its logo, a Pending
// suggestion shows only to its submitter, Removed shows letters.
func entryFor(company *domain.Company, viewerId primitive.ObjectID) LogoEntry {
 entry := LogoEntry{Display: company.Display()}
 switch entry.Display {
 case domain.DisplayDecided:
  entry.MediaId = company.MediaId
 case domain.DisplayPending:
  entry.Mine = company.Pending.SubmittedBy == viewerId
  if entry.Mine {
   pendingId := company.Pending.MediaId
   entry.MediaId = &pendingId
  }
 }
 return entry
}

// mediaVisible reports whether viewer may load mediaId given the companies
// referencing it: a live logo is visible to everyone, a pending one only to
// its submitter and the super admin, an unreferenced one to nobody.
func mediaVisible(companies []domain.Company, mediaId primitive.ObjectID, viewer *domain.User) bool {
 for _, company := range companies {
  if company.MediaId != nil && *company.MediaId == mediaId {
   return true
  }
  if company.Pending != nil && company.Pending.MediaId == mediaId &&
   (viewer.IsSuperAdmin() || company.Pending.SubmittedBy == viewer.ID) {
   return true
  }
 }
 return false
}
```

* [ ] **Step 2: Rule tests (slice 1)**

WHY: the gate test for slice 1: only the super admin uploads, and users and region admins get `403` (CLAUDE.md: authz tests).

```go
package services

import (
 "errors"
 "testing"

 "go.mongodb.org/mongo-driver/bson/primitive"

 "portfolio-dashboard/internal/domain"
)

func logoUser(role string) *domain.User {
 return &domain.User{ID: primitive.NewObjectID(), Role: role, Region: "india"}
}

func TestDecideLogo_Slice1(t *testing.T) {
 if op, err := decideLogo(logoUser(domain.RoleSuperAdmin), nil, LogoRequest{Action: ActionUpload}); err != nil || op != OpSetDecided {
  t.Errorf("super admin upload = %v, %v; want OpSetDecided", op, err)
 }
 for _, role := range []string{domain.RoleUser, domain.RoleAdmin} {
  if _, err := decideLogo(logoUser(role), nil, LogoRequest{Action: ActionUpload}); !errors.Is(err, ErrLogoForbidden) {
   t.Errorf("%s upload err = %v, want ErrLogoForbidden", role, err)
  }
 }
}

func TestEntryFor(t *testing.T) {
 viewer := primitive.NewObjectID()
 logo := primitive.NewObjectID()
 decided := entryFor(&domain.Company{State: domain.LogoDecided, MediaId: &logo}, viewer)
 if decided.MediaId == nil || *decided.MediaId != logo {
  t.Errorf("decided entry hides the logo: %+v", decided)
 }
 removed := entryFor(&domain.Company{State: domain.LogoDecided}, viewer)
 if removed.Display != domain.DisplayRemoved || removed.MediaId != nil {
  t.Errorf("removed entry = %+v, want removed without media", removed)
 }
}
```

* [ ] **Step 3: `LogoService` (slice 1)**

WHY: `Map` serves every tile; with no symbols given it uses the symbols the viewer holds (reusing `HoldingStore.ListByUser`). `Upload` decides before it decodes, so a forbidden caller never costs an image decode; the media write and the company write run in one transaction, and the images the company stops pointing at are deleted only when no other company references them (DD-020 §5, no stored counters).

```go
package services

import (
 "context"
 "errors"
 "time"

 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.uber.org/zap"

 "portfolio-dashboard/internal/domain"
 "portfolio-dashboard/internal/logging"
 "portfolio-dashboard/internal/persistence"
)

// LogoService owns company logos (PRD-020 / DD-020).
type LogoService struct {
 companies *persistence.CompanyStore
 media     *persistence.MediaStore
 holdings  *persistence.HoldingStore
 runner    txRunner
 logger    *zap.Logger
 now       func() time.Time
}

// NewLogoService wires a LogoService.
func NewLogoService(companies *persistence.CompanyStore, media *persistence.MediaStore, holdings *persistence.HoldingStore, runner txRunner, logger *zap.Logger) *LogoService {
 return &LogoService{companies: companies, media: media, holdings: holdings, runner: runner, logger: logger,
  now: func() time.Time { return time.Now().UTC() }}
}

func (s *LogoService) log(ctx context.Context) *zap.Logger {
 return logging.FromContextOr(ctx, s.logger)
}

// normalizeSymbols upper-cases, trims and de-duplicates, dropping blanks.
func normalizeSymbols(symbols []string) []string {
 seen := make(map[string]bool, len(symbols))
 out := make([]string, 0, len(symbols))
 for _, symbol := range symbols {
  key := domain.NormalizeSymbol(symbol)
  if key != "" && !seen[key] {
   seen[key] = true
   out = append(out, key)
  }
 }
 return out
}

// Map returns viewer's entries for symbols, or for every symbol they hold
// when symbols is empty. Symbols with no logo state (New) are omitted.
func (s *LogoService) Map(ctx context.Context, viewer *domain.User, symbols []string) (_ map[string]LogoEntry, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.Map")
 defer endSpan(span, &retErr)
 if len(symbols) == 0 {
  held, err := s.holdings.ListByUser(ctx, viewer.ID)
  if err != nil {
   return nil, err
  }
  for _, holding := range held {
   symbols = append(symbols, holding.Symbol)
  }
 }
 keys := normalizeSymbols(symbols)
 companies, err := s.companies.BySymbols(ctx, keys)
 if err != nil {
  return nil, err
 }
 wanted := make(map[string]bool, len(keys))
 for _, key := range keys {
  wanted[key] = true
 }
 out := make(map[string]LogoEntry)
 for index := range companies {
  company := &companies[index]
  if company.Display() == domain.DisplayNew {
   continue
  }
  entry := entryFor(company, viewer.ID)
  for _, symbol := range company.Symbols {
   if wanted[symbol] {
    out[symbol] = entry
   }
  }
 }
 return out, nil
}

// companyFor returns the company symbol links to, or nil when unknown.
func (s *LogoService) companyFor(ctx context.Context, symbol string) (*domain.Company, error) {
 company, err := s.companies.BySymbol(ctx, symbol)
 if errors.Is(err, persistence.ErrNotFound) {
  return nil, nil
 }
 if err != nil {
  return nil, err
 }
 return &company, nil
}

// Upload stores raw as symbol's logo for caller, per decideLogo.
func (s *LogoService) Upload(ctx context.Context, caller *domain.User, symbol string, raw []byte) (_ LogoEntry, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.Upload")
 defer endSpan(span, &retErr)
 logger := s.log(ctx)
 key := domain.NormalizeSymbol(symbol)
 if key == "" {
  return LogoEntry{}, ErrLogoInvalid
 }
 company, err := s.companyFor(ctx, key)
 if err != nil {
  return LogoEntry{}, err
 }
 op, err := decideLogo(caller, company, LogoRequest{Action: ActionUpload})
 if err != nil {
  return LogoEntry{}, err
 }
 normalized, err := NormalizeLogo(raw)
 if err != nil {
  return LogoEntry{}, err
 }
 var entry LogoEntry
 err = s.runner.InTransaction(ctx, func(ctx context.Context) error {
  now := s.now()
  mediaId, err := s.media.Put(ctx, domain.Media{Hash: normalized.Hash, ContentType: "image/png", Bytes: normalized.PNG,
   Width: normalized.Width, Height: normalized.Height, Size: len(normalized.PNG), UploadedBy: caller.ID, CreatedAt: now})
  if err != nil {
   return err
  }
  switch op {
  case OpSetDecided:
   entry, err = s.setDecided(ctx, key, company, &mediaId, caller.ID, now)
   return err
  }
  return ErrLogoForbidden
 })
 if err != nil {
  return LogoEntry{}, err
 }
 logger.Info("logo uploaded", zap.String("symbol", key), zap.String("by", caller.ID.Hex()))
 return entry, nil
}

// setDecided makes mediaId (nil = removed) the super admin's decision for
// key, creating the company when the symbol is unknown, then drops images
// the company no longer references.
func (s *LogoService) setDecided(ctx context.Context, key string, company *domain.Company, mediaId *primitive.ObjectID, by primitive.ObjectID, now time.Time) (LogoEntry, error) {
 if company == nil {
  created := domain.Company{Name: key, Symbols: []string{key}, State: domain.LogoDecided, MediaId: mediaId,
   DecidedBy: &by, DecidedAt: &now, CreatedAt: now, UpdatedAt: now}
  if err := s.companies.Insert(ctx, &created); err != nil {
   return LogoEntry{}, err
  }
  return entryFor(&created, by), nil
 }
 before, err := s.companies.SetDecided(ctx, company.Id, mediaId, by, now)
 if err != nil {
  return LogoEntry{}, err
 }
 if err := s.dropUnreferenced(ctx, droppedMedia(before, mediaId)); err != nil {
  return LogoEntry{}, err
 }
 after := before
 after.State, after.MediaId, after.Pending = domain.LogoDecided, mediaId, nil
 return entryFor(&after, by), nil
}

// droppedMedia lists the images before referenced that keep does not.
func droppedMedia(before domain.Company, keep *primitive.ObjectID) []primitive.ObjectID {
 var dropped []primitive.ObjectID
 if before.MediaId != nil && (keep == nil || *before.MediaId != *keep) {
  dropped = append(dropped, *before.MediaId)
 }
 if before.Pending != nil && (keep == nil || before.Pending.MediaId != *keep) {
  dropped = append(dropped, before.Pending.MediaId)
 }
 return dropped
}

// dropUnreferenced deletes each image no company references any more.
func (s *LogoService) dropUnreferenced(ctx context.Context, mediaIds []primitive.ObjectID) error {
 for _, mediaId := range mediaIds {
  referencing, err := s.companies.ByMedia(ctx, mediaId)
  if err != nil {
   return err
  }
  if len(referencing) == 0 {
   if err := s.media.Delete(ctx, mediaId); err != nil {
    return err
   }
  }
 }
 return nil
}

// Media returns an image viewer may see; ErrLogoNotFound otherwise, so
// pending images are not enumerable.
func (s *LogoService) Media(ctx context.Context, viewer *domain.User, mediaId primitive.ObjectID) (_ domain.Media, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.Media")
 defer endSpan(span, &retErr)
 referencing, err := s.companies.ByMedia(ctx, mediaId)
 if err != nil {
  return domain.Media{}, err
 }
 if !mediaVisible(referencing, mediaId, viewer) {
  return domain.Media{}, ErrLogoNotFound
 }
 media, err := s.media.Get(ctx, mediaId)
 if errors.Is(err, persistence.ErrNotFound) {
  return domain.Media{}, ErrLogoNotFound
 }
 return media, err
}
```

* [ ] **Step 4: Test `droppedMedia`**

WHY: orphan cleanup must never drop the image being kept, and must drop both a replaced logo and a pending suggestion.

```go
func TestDroppedMedia(t *testing.T) {
 oldLogo, pending, kept := primitive.NewObjectID(), primitive.NewObjectID(), primitive.NewObjectID()
 before := domain.Company{MediaId: &oldLogo, Pending: &domain.PendingLogo{MediaId: pending}}
 if got := droppedMedia(before, &kept); len(got) != 2 {
  t.Errorf("dropped = %v, want old logo and pending", got)
 }
 if got := droppedMedia(domain.Company{MediaId: &kept}, &kept); len(got) != 0 {
  t.Errorf("dropped the kept image: %v", got)
 }
}
```

Append it to `logo_rules_test.go`.

* [ ] **Step 5: Verify**

```bash
cd backend && go test ./internal/services/ -run 'TestDecideLogo_Slice1|TestEntryFor|TestDroppedMedia' -v
```

Expected: three `--- PASS` lines, `ok portfolio-dashboard/internal/services`.

* [ ] **Step 6: Commit**

```bash
git add backend/internal/services/logo_rules.go backend/internal/services/logo_rules_test.go backend/internal/services/logos.go
git commit -m "✨ Add LogoService map, upload and media"
```

## Task 5: OpenAPI spec and codegen

**Files:** Create `backend/api/specs/logos/logos.yaml`; Modify `backend/api/specs/openapi.yaml`, `backend/api/specs/portfolio-api.yaml`, `backend/api/models.gen.go`, `backend/api/server.gen.go`, `backend/internal/httpserver/server.go`, `frontend/src/lib/api/schema.gen.ts`

* [ ] **Step 1: Schemas** (append under `components.schemas` in `portfolio-api.yaml`)

WHY: snake_case like every other schema; `new` is in the state enum because write responses can report it (a deleted company), even though the map omits New symbols.

```yaml
    LogoState:
      type: string
      enum: [new, pending, decided, removed]
      description: Display state of a symbol's logo (DD-020 §1.1)
    LogoEntry:
      type: object
      required: [state]
      properties:
        state:
          $ref: "#/components/schemas/LogoState"
        media_id:
          type: string
          description: Image id the viewer may load; decided, or pending when mine
        mine:
          type: boolean
          description: The pending suggestion is the viewer's own
    LogoListResponse:
      type: object
      properties:
        logos:
          type: object
          description: Entries keyed by upper-case symbol; New symbols are omitted
          additionalProperties:
            $ref: "#/components/schemas/LogoEntry"
    LogoUpdate:
      type: object
      properties:
        image:
          type: string
          format: binary
          description: PNG, JPEG or WebP, at most 2 MB
```

* [ ] **Step 2: Paths** (`api/specs/logos/logos.yaml`)

WHY: DD-020 §3. One resource; the backend decides by role. `GET /media/{id}` is cached forever (immutable ids).

```yaml
logos:
  get:
    tags: [Logos]
    summary: The viewer's symbol → logo map
    operationId: listLogos
    parameters:
      - name: symbols
        in: query
        required: false
        description: Comma-separated symbols; default is every symbol the caller holds
        schema:
          type: string
      - name: If-None-Match
        in: header
        required: false
        schema:
          type: string
    responses:
      "200":
        description: Logo entries
        headers:
          ETag:
            schema:
              type: string
        content:
          application/json:
            schema:
              $ref: "../portfolio-api.yaml#/components/schemas/LogoListResponse"
      "304":
        description: Unchanged since If-None-Match

logo_by_symbol:
  parameters:
    - name: symbol
      in: path
      required: true
      schema:
        type: string
  put:
    tags: [Logos]
    summary: Upload a logo for a symbol (role and state decide the effect)
    operationId: putLogo
    requestBody:
      required: true
      content:
        multipart/form-data:
          schema:
            $ref: "../portfolio-api.yaml#/components/schemas/LogoUpdate"
    responses:
      "200":
        description: The symbol's entry after the change
        content:
          application/json:
            schema:
              $ref: "../portfolio-api.yaml#/components/schemas/LogoEntry"
      "400":
        $ref: "../portfolio-api.yaml#/components/responses/BadRequest"
      "403":
        $ref: "../portfolio-api.yaml#/components/responses/Forbidden"
      "409":
        $ref: "../portfolio-api.yaml#/components/responses/Conflict"
      "413":
        description: Image larger than 2 MB
        content:
          application/json:
            schema:
              $ref: "../portfolio-api.yaml#/components/schemas/Error"
      "415":
        description: Not a PNG, JPEG or WebP image
        content:
          application/json:
            schema:
              $ref: "../portfolio-api.yaml#/components/schemas/Error"

media_by_id:
  get:
    tags: [Logos]
    summary: Image bytes (immutable, cached forever)
    operationId: getMedia
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    responses:
      "200":
        description: PNG image
        headers:
          Cache-Control:
            schema:
              type: string
          ETag:
            schema:
              type: string
        content:
          image/png:
            schema:
              type: string
              format: binary
      "404":
        $ref: "../portfolio-api.yaml#/components/responses/NotFound"
```

* [ ] **Step 3: Root wiring** (`openapi.yaml`)

Current:

```yaml
  /recap/{year}:
    $ref: "./recap/recap.yaml#/recap_year"
```

Replacement:

```yaml
  /recap/{year}:
    $ref: "./recap/recap.yaml#/recap_year"
  /logos:
    $ref: "./logos/logos.yaml#/logos"
  /logos/{symbol}:
    $ref: "./logos/logos.yaml#/logo_by_symbol"
  /media/{id}:
    $ref: "./logos/logos.yaml#/media_by_id"
```

And under `tags:` add:

```yaml
  - name: Logos
    description: Company logos shared by all users (PRD-020)
```

* [ ] **Step 4: Serve the spec file** (`httpserver/server.go`)

Current:

```go
  "recap/recap.yaml",
 } {
```

Replacement:

```go
  "recap/recap.yaml", "logos/logos.yaml",
 } {
```

* [ ] **Step 5: Regenerate**

```bash
cd backend && go generate -tags tools ./...
cd ../frontend && npm run gen:api
cd ../backend && /usr/bin/grep -n -e 'PutLogo200JSONResponse' -e 'GetMedia200.*Response struct' -e 'ListLogos304Response' -e 'IfNoneMatch' api/server.gen.go api/models.gen.go
```

Expected: matches for all four. Note the exact generated name of the image response (oapi-codegen derives it from `image/png`, e.g. `GetMedia200ImagepngResponse`) and use that name in Task 6.

* [ ] **Step 6: Stage** (commits with Task 6; the generated interface needs the handlers to compile)

```bash
git add backend/api/specs/logos/logos.yaml backend/api/specs/openapi.yaml backend/api/specs/portfolio-api.yaml \
  backend/api/models.gen.go backend/api/server.gen.go backend/internal/httpserver/server.go frontend/src/lib/api/schema.gen.ts
```

## Task 6: Handlers, wiring, tests, PR

**Files:** Create `backend/internal/controllers/logos.go`, `backend/internal/controllers/logos_test.go`; Modify `backend/internal/controllers/controllers.go`

* [ ] **Step 1: Wire the service**

Current (`controllers.go`, struct):

```go
 recap        *services.RecapService
```

Replacement:

```go
 recap        *services.RecapService
 logos        *services.LogoService
```

Current (`newWithDeps`):

```go
  recap:        services.NewRecapService(store, logger),
```

Replacement:

```go
  recap:        services.NewRecapService(store, logger),
  logos:        services.NewLogoService(store.Companies, store.Media, store.Holdings, store, logger),
```

* [ ] **Step 2: Handlers**

WHY: controllers stay thin (CLAUDE.md): read the multipart parts, call the service, map typed errors to status codes in one place. The image part is read through a limit one byte past the cap so an oversized upload fails without being buffered whole. The ETag hashes the JSON body; `encoding/json` sorts map keys, so equal maps always give equal tags.

```go
package controllers

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "mime/multipart"
 "strings"

 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.uber.org/zap"

 "portfolio-dashboard/api"
 "portfolio-dashboard/internal/auth"
 "portfolio-dashboard/internal/persistence"
 "portfolio-dashboard/internal/services"
)

// logoUpload is the multipart body of PUT /logos/{symbol}.
type logoUpload struct {
 image    []byte
 hasImage bool
}

func readLogoUpload(reader *multipart.Reader) (logoUpload, error) {
 var upload logoUpload
 for {
  part, err := reader.NextPart()
  if errors.Is(err, io.EOF) {
   return upload, nil
  }
  if err != nil {
   return upload, services.ErrLogoInvalid
  }
  if part.FormName() == "image" {
   data, err := io.ReadAll(io.LimitReader(part, services.LogoMaxUploadBytes+1))
   if err != nil {
    return upload, services.ErrLogoInvalid
   }
   upload.image, upload.hasImage = data, true
  }
  part.Close()
 }
}

func logoEntryToAPI(entry services.LogoEntry) api.LogoEntry {
 out := api.LogoEntry{State: api.LogoState(entry.Display)}
 if entry.MediaId != nil {
  out.MediaId = new(entry.MediaId.Hex())
 }
 if entry.Mine {
  out.Mine = new(true)
 }
 return out
}

func logoETag(body api.LogoListResponse) (string, error) {
 encoded, err := json.Marshal(body)
 if err != nil {
  return "", err
 }
 sum := sha256.Sum256(encoded)
 return `W/"` + hex.EncodeToString(sum[:8]) + `"`, nil
}

func (h *Controller) ListLogos(ctx context.Context, request api.ListLogosRequestObject) (api.ListLogosResponseObject, error) {
 caller, ok := auth.UserFromContext(ctx)
 if !ok {
  return nil, errNotLoggedIn
 }
 var symbols []string
 if request.Params.Symbols != nil {
  symbols = strings.Split(*request.Params.Symbols, ",")
 }
 entries, err := h.logos.Map(ctx, caller, symbols)
 if err != nil {
  h.reqLog(ctx).Error("logo map failed", zap.Error(err))
  return nil, err
 }
 logos := make(map[string]api.LogoEntry, len(entries))
 for symbol, entry := range entries {
  logos[symbol] = logoEntryToAPI(entry)
 }
 body := api.LogoListResponse{Logos: &logos}
 etag, err := logoETag(body)
 if err != nil {
  return nil, err
 }
 if request.Params.IfNoneMatch != nil && *request.Params.IfNoneMatch == etag {
  return api.ListLogos304Response{}, nil
 }
 return api.ListLogos200JSONResponse{Body: body, Headers: api.ListLogos200ResponseHeaders{ETag: etag}}, nil
}

func (h *Controller) PutLogo(ctx context.Context, request api.PutLogoRequestObject) (api.PutLogoResponseObject, error) {
 caller, ok := auth.UserFromContext(ctx)
 if !ok {
  return nil, errNotLoggedIn
 }
 upload, err := readLogoUpload(request.Body)
 if err == nil && !upload.hasImage {
  err = services.ErrLogoInvalid
 }
 if err != nil {
  return h.putLogoError(ctx, err)
 }
 entry, err := h.logos.Upload(ctx, caller, request.Symbol, upload.image)
 if err != nil {
  return h.putLogoError(ctx, err)
 }
 return api.PutLogo200JSONResponse(logoEntryToAPI(entry)), nil
}

// putLogoError maps LogoService errors to PUT /logos/{symbol} responses.
func (h *Controller) putLogoError(ctx context.Context, err error) (api.PutLogoResponseObject, error) {
 message := new(err.Error())
 switch {
 case errors.Is(err, services.ErrLogoInvalid):
  return api.PutLogo400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: message}}, nil
 case errors.Is(err, services.ErrLogoForbidden):
  return api.PutLogo403JSONResponse{ForbiddenJSONResponse: forbiddenMsg(err.Error())}, nil
 case errors.Is(err, services.ErrLogoAwaitingReview), errors.Is(err, services.ErrLogoStale),
  errors.Is(err, services.ErrLogoNotPending), errors.Is(err, persistence.ErrDuplicate):
  return api.PutLogo409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse{Error: message}}, nil
 case errors.Is(err, services.ErrLogoTooLarge):
  return api.PutLogo413JSONResponse{Error: message}, nil
 case errors.Is(err, services.ErrLogoUnsupported):
  return api.PutLogo415JSONResponse{Error: message}, nil
 }
 h.reqLog(ctx).Error("logo upload failed", zap.Error(err))
 return nil, err
}

func (h *Controller) GetMedia(ctx context.Context, request api.GetMediaRequestObject) (api.GetMediaResponseObject, error) {
 caller, ok := auth.UserFromContext(ctx)
 if !ok {
  return nil, errNotLoggedIn
 }
 notFound := api.GetMedia404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse{Error: new("media not found")}}
 mediaId, err := primitive.ObjectIDFromHex(request.Id)
 if err != nil {
  return notFound, nil
 }
 media, err := h.logos.Media(ctx, caller, mediaId)
 if errors.Is(err, services.ErrLogoNotFound) {
  return notFound, nil
 }
 if err != nil {
  h.reqLog(ctx).Error("media read failed", zap.Error(err))
  return nil, err
 }
 return api.GetMedia200ImagepngResponse{
  Body:          bytes.NewReader(media.Bytes),
  ContentLength: int64(len(media.Bytes)),
  Headers: api.GetMedia200ResponseHeaders{
   CacheControl: "private, max-age=31536000, immutable",
   ETag:         `"` + media.Hash + `"`,
  },
 }, nil
}
```

(Use the generated image response name from Task 5 Step 5 if it differs.)

* [ ] **Step 3: Handler tests**

WHY: the slice's gate tests at the HTTP boundary: a user upload is `403` before any image work, an SVG is `415`, and a matching `If-None-Match` gives `304`. mtest mocks only the reads each path makes.

```go
package controllers

import (
 "bytes"
 "mime/multipart"
 "testing"

 "go.mongodb.org/mongo-driver/bson"
 "go.mongodb.org/mongo-driver/bson/primitive"
 "go.mongodb.org/mongo-driver/mongo/integration/mtest"

 "portfolio-dashboard/api"
 "portfolio-dashboard/internal/domain"
)

func companiesNS(mt *mtest.T) string { return mt.DB.Name() + ".companies" }

func superAdminUser() *domain.User {
 return &domain.User{ID: primitive.NewObjectID(), Username: "root", Role: domain.RoleSuperAdmin}
}

// multipartImage builds a PUT /logos body with one image part.
func multipartImage(t *testing.T, content []byte) *multipart.Reader {
 t.Helper()
 var body bytes.Buffer
 writer := multipart.NewWriter(&body)
 part, err := writer.CreateFormFile("image", "logo.png")
 if err != nil {
  t.Fatal(err)
 }
 part.Write(content)
 writer.Close()
 return multipart.NewReader(&body, writer.Boundary())
}

func TestPutLogo_UserForbidden(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("user upload", func(mt *mtest.T) {
  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch))
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  resp, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
  if err != nil {
   t.Fatalf("PutLogo: %v", err)
  }
  if _, ok := resp.(api.PutLogo403JSONResponse); !ok {
   t.Errorf("response = %T, want 403", resp)
  }
 })
}

func TestPutLogo_SVGUnsupported(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("svg", func(mt *mtest.T) {
  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch))
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
  resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, svg)})
  if err != nil {
   t.Fatalf("PutLogo: %v", err)
  }
  if _, ok := resp.(api.PutLogo415JSONResponse); !ok {
   t.Errorf("response = %T, want 415", resp)
  }
 })
}

func TestListLogos_ETag304(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("revalidate", func(mt *mtest.T) {
  logo := primitive.NewObjectID()
  company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "Jio Platforms"},
   {Key: "symbols", Value: bson.A{"JPL.NS", "JPL.BO"}}, {Key: "state", Value: "decided"}, {Key: "media_id", Value: logo}}
  request := api.ListLogosRequestObject{Params: api.ListLogosParams{Symbols: new("jpl.ns,JPL.BO")}}
  h := newIntegrationHandler(mt, &mockPriceFetcher{})

  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
  first, err := h.ListLogos(userCtx(scopedUser()), request)
  if err != nil {
   t.Fatalf("ListLogos: %v", err)
  }
  ok200, isOK := first.(api.ListLogos200JSONResponse)
  if !isOK || (*ok200.Body.Logos)["JPL.BO"].MediaId == nil || *(*ok200.Body.Logos)["JPL.BO"].MediaId != logo.Hex() {
   t.Fatalf("first = %#v, want both symbols with the logo", first)
  }

  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
  request.Params.IfNoneMatch = new(ok200.Headers.ETag)
  second, err := h.ListLogos(userCtx(scopedUser()), request)
  if err != nil {
   t.Fatalf("ListLogos: %v", err)
  }
  if _, is304 := second.(api.ListLogos304Response); !is304 {
   t.Errorf("second = %T, want 304", second)
  }
 })
}
```

If `superAdminUser` already exists in the controllers test package, reuse it instead of declaring it.

* [ ] **Step 4: Verify**

```bash
cd backend && go build ./... && go test ./internal/controllers/ -run 'TestPutLogo|TestListLogos' -v && go test ./...
```

Expected: `--- PASS: TestPutLogo_UserForbidden`, `--- PASS: TestPutLogo_SVGUnsupported`, `--- PASS: TestListLogos_ETag304`; full suite `ok` for every package.

* [ ] **Step 5: Run against the dev stack (curl for the PR body)**

WHY: CLAUDE.md requires ready-to-run curl in endpoint PRs.

```bash
make dev-db && make backend   # separate terminal
curl -s -c /tmp/pd.jar -H 'X-Requested-With: portfolio-dashboard' -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"<dev password>"}' http://localhost:8080/api/auth/login
# Super admin sets a logo → 200 {"state":"decided","media_id":"…"}
curl -s -b /tmp/pd.jar -X PUT -H 'X-Requested-With: portfolio-dashboard' -F image=@logo.png \
  http://localhost:8080/api/logos/TCS.NS
# Map → 200 with ETag header; TCS.NS present
curl -s -i -b /tmp/pd.jar 'http://localhost:8080/api/logos?symbols=TCS.NS'
# Same ETag → 304
curl -s -o /dev/null -w '%{http_code}\n' -b /tmp/pd.jar -H 'If-None-Match: <etag from above>' \
  'http://localhost:8080/api/logos?symbols=TCS.NS'
# Image → 200 image/png, Cache-Control immutable
curl -s -D - -o /tmp/logo.png -b /tmp/pd.jar http://localhost:8080/api/media/<media_id>
# An SVG → 415
curl -s -b /tmp/pd.jar -X PUT -H 'X-Requested-With: portfolio-dashboard' -F image=@logo.svg \
  http://localhost:8080/api/logos/TCS.NS
```

Expected: statuses as in the comments.

* [ ] **Step 6: Commit, push, PR**

```bash
git add backend/internal/controllers/logos.go backend/internal/controllers/logos_test.go backend/internal/controllers/controllers.go
git commit -m "✨ Serve logo map, uploads and media"
git push -u origin feat/pd-064-s1-logo-store
gh pr create --base feat/PD-064-company-logos --title "✨ PD-064 slice 1: Let the super admin store company logos and serve them by symbol" --body-file /tmp/pd-064-pr.md
```

PR body: What = super admin uploads a logo per symbol; `GET /api/logos` map with ETag; `GET /api/media/{id}`. How to test = Step 5 curl + `cd backend && go test ./...`. No regression = new routes and collections only; no existing handler, store or index changes beyond additions.

---

## Slice 2 (FE): shared `StockIcon` in both UIs

Branch (after PR 1 merges into the feature branch): `git switch feat/PD-064-company-logos && git pull && git switch -c feat/pd-064-s2-stock-icon`

## Task 7: API client — map and media URL

**Files:** Modify `frontend/src/lib/api/client.ts`

* [ ] **Step 1: Types**

Current:

```ts
export type CurrencyRecap = Schemas['CurrencyRecap']
```

Replacement:

```ts
export type CurrencyRecap = Schemas['CurrencyRecap']
export type LogoEntry = Schemas['LogoEntry']
export type LogoListResponse = Schemas['LogoListResponse']
```

* [ ] **Step 2: `getLogoMap` and `mediaUrl`** (append after the `api` object)

WHY: `request()` hides headers and treats non-2xx as errors, but the map needs `If-None-Match` in and `ETag` / `304` out (DD-020 §3.1). `mediaUrl` keeps `BASE` the single place that knows the API prefix.

```ts
// getLogoMap revalidates the viewer's logo map (DD-020 §3.1). Resolves to
// null on 304 so the caller keeps its cached map.
export async function getLogoMap(etag: string | null): Promise<{ logos: Record<string, LogoEntry>; etag: string | null } | null> {
  const headers: Record<string, string> = {}
  if (etag) headers['If-None-Match'] = etag
  const res = await fetch(`${BASE}/logos`, { headers, credentials: 'include' })
  if (res.status === 304) return null
  if (!res.ok) throw new ApiError(res.status, `HTTP ${res.status}`)
  const body = await res.json() as LogoListResponse
  return { logos: body.logos ?? {}, etag: res.headers.get('ETag') }
}

// mediaUrl is where an image id is served (cached forever; ADR-0005).
export const mediaUrl = (mediaId: string) => `${BASE}/media/${encodeURIComponent(mediaId)}`
```

* [ ] **Step 3: Stage** (commits with Task 9)

```bash
git add frontend/src/lib/api/client.ts
```

## Task 8: `StockIcon`, map provider, moved helper

**Files:** Create `frontend/src/lib/stockIcon.ts` (moved), `frontend/src/lib/logos/LogoMapContext.tsx`, `frontend/src/components/StockIcon.tsx`, `frontend/src/components/StockIcon.css`, `frontend/src/components/StockIcon.test.tsx`; Delete `frontend/src/ui2/overview/holdingIcon.ts`

* [ ] **Step 1: Move the colour helper to `lib/`**

WHY: `components/` must not import from `ui2/`; moving (not copying) keeps one implementation. The letters rule is inlined at both UI_2.0 call sites today; it joins the helper so `StockIcon` is its only user.

```bash
git mv frontend/src/ui2/overview/holdingIcon.ts frontend/src/lib/stockIcon.ts
```

Current (`lib/stockIcon.ts`, first two lines):

```ts
// Derives a consistent, visually distinct color pair from the ticker symbol.
// Used by any UI_2.0 component that renders a holding's stock icon badge.
```

Replacement:

```ts
// Derives a consistent, visually distinct color pair from the ticker symbol.
// Used by StockIcon, the holding tile in both UIs (DD-020 §6.1).
```

Append:

```ts

// stockIconLetters is the tile's fallback text: up to four letters of the
// ticker (JPL.NS → JPL).
export function stockIconLetters(symbol: string): string {
  return (symbol ?? '').split('.')[0].slice(0, 4)
}
```

* [ ] **Step 2: Map provider**

WHY: one fetch per app load, revalidated on route change and tab focus (DD-020 D9); a failed fetch keeps letters and never breaks a page. The context is exported so tests can provide a map directly.

```tsx
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import { getLogoMap, type LogoEntry } from '../api/client'

interface LogoMapValue {
  logos: Record<string, LogoEntry>
  refresh: () => Promise<void>
}

export const LogoMapContext = createContext<LogoMapValue>({ logos: {}, refresh: async () => {} })

// LogoMapProvider loads the viewer's symbol → logo map (DD-020 §6.2) and
// revalidates it with its ETag on navigation and when the tab is shown.
export function LogoMapProvider({ children }: { children: ReactNode }) {
  const [logos, setLogos] = useState<Record<string, LogoEntry>>({})
  const etag = useRef<string | null>(null)
  const { pathname } = useLocation()

  const refresh = useCallback(async () => {
    try {
      const result = await getLogoMap(etag.current)
      if (result) {
        etag.current = result.etag
        setLogos(result.logos)
      }
    } catch {
      // Letters stay; a missing map never breaks a page.
    }
  }, [])

  useEffect(() => { void refresh() }, [pathname, refresh])
  useEffect(() => {
    const onVisible = () => { if (document.visibilityState === 'visible') void refresh() }
    document.addEventListener('visibilitychange', onVisible)
    return () => document.removeEventListener('visibilitychange', onVisible)
  }, [refresh])

  const value = useMemo(() => ({ logos, refresh }), [logos, refresh])
  return <LogoMapContext.Provider value={value}>{children}</LogoMapContext.Provider>
}

// useLogo is symbol's entry in the viewer's map; undefined means letters.
export function useLogo(symbol: string | undefined): LogoEntry | undefined {
  const { logos } = useContext(LogoMapContext)
  return symbol ? logos[symbol.trim().toUpperCase()] : undefined
}

// useLogoRefresh re-reads the map after a logo write.
export function useLogoRefresh(): () => Promise<void> {
  return useContext(LogoMapContext).refresh
}
```

* [ ] **Step 3: `StockIcon`**

WHY: the one tile for both UIs (DD-020 §6.1). A visible `media_id` renders the logo; anything else, or an image that fails to load, renders today's letters. `u2-stock-icon` keeps UI_2.0's existing styling; `stock-icon` gives glass the same box.

```tsx
import { useState } from 'react'
import { mediaUrl } from '../lib/api/client'
import { useLogo } from '../lib/logos/LogoMapContext'
import { stockIconLetters, stockIconStyle } from '../lib/stockIcon'
import './StockIcon.css'

// StockIcon is a holding's tile in both UIs (DD-020 §6.1): the company logo
// when the viewer's map has one they may see, else the ticker letters.
export function StockIcon({ symbol }: { symbol: string }) {
  const entry = useLogo(symbol)
  const [failedId, setFailedId] = useState<string | null>(null)
  const mediaId = entry?.media_id
  if (mediaId && mediaId !== failedId) {
    return (
      <div className="stock-icon u2-stock-icon stock-icon-logo" aria-hidden="true">
        <img src={mediaUrl(mediaId)} alt="" onError={() => setFailedId(mediaId)} />
      </div>
    )
  }
  return (
    <div className="stock-icon u2-stock-icon" style={stockIconStyle(symbol)} aria-hidden="true">
      {stockIconLetters(symbol)}
    </div>
  )
}
```

`StockIcon.css`:

```css
/* The holding tile (DD-020 §6.1). UI_2.0's .u2-stock-icon rules still apply
 * under data-ui="ui2"; these give glass the same 31px box. */
.stock-icon {
  width: 31px;
  height: 31px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: 8px;
  font-size: 9px;
  font-weight: 700;
  letter-spacing: .3px;
}

/* Uniform logo tile: neutral background in every theme. */
.stock-icon-logo {
  background: #fff;
  border: 1px solid var(--border);
  padding: 3px;
}

:root[data-ui="ui2"] .stock-icon-logo { border-color: var(--u2-border); }

.stock-icon-logo img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}
```

* [ ] **Step 4: Tests**

WHY: the slice's gate: logo on a map hit, letters otherwise, letters for a removed logo and for a broken image.

```tsx
import { describe, expect, it } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import type { LogoEntry } from '../lib/api/client'
import { LogoMapContext } from '../lib/logos/LogoMapContext'
import { StockIcon } from './StockIcon'

const withMap = (logos: Record<string, LogoEntry>, ui: ReactNode) =>
  render(<LogoMapContext.Provider value={{ logos, refresh: async () => {} }}>{ui}</LogoMapContext.Provider>)

describe('StockIcon', () => {
  it('shows the logo when the map has one, matching the symbol in any case', () => {
    const { container } = withMap({ 'JPL.NS': { state: 'decided', media_id: 'abc' } }, <StockIcon symbol="jpl.ns" />)
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/abc')
  })

  it('shows the ticker letters when the map has no entry', () => {
    withMap({}, <StockIcon symbol="HDFCBANK.NS" />)
    expect(screen.getByText('HDFC')).toBeInTheDocument()
  })

  it('shows letters for a removed logo', () => {
    const { container } = withMap({ 'TCS.NS': { state: 'removed' } }, <StockIcon symbol="TCS.NS" />)
    expect(container.querySelector('img')).toBeNull()
    expect(screen.getByText('TCS')).toBeInTheDocument()
  })

  it('falls back to letters when the image fails to load', () => {
    const { container } = withMap({ 'TCS.NS': { state: 'decided', media_id: 'gone' } }, <StockIcon symbol="TCS.NS" />)
    fireEvent.error(container.querySelector('img')!)
    expect(screen.getByText('TCS')).toBeInTheDocument()
  })
})
```

* [ ] **Step 5: Stage** (commits with Task 9)

```bash
git add frontend/src/lib/stockIcon.ts frontend/src/lib/logos/LogoMapContext.tsx frontend/src/components/StockIcon.tsx \
  frontend/src/components/StockIcon.css frontend/src/components/StockIcon.test.tsx
```

## Task 9: Use `StockIcon` in both UIs

**Files:** Modify `frontend/src/ui2/overview/Ui2Holdings.tsx`, `frontend/src/ui2/transactions/Ui2TransactionsPage.tsx`, `frontend/src/features/holdings/HoldingsTable.tsx`, `frontend/src/features/transactions/TransactionsAllTable.tsx`, `frontend/src/components/shell/AppShell.tsx`; Create `frontend/src/features/holdings/HoldingsTable.logo.test.tsx`

* [ ] **Step 1: UI_2.0 Overview**

WHY: replace the inline copy (CLAUDE.md reuse rule).

Current (import):

```tsx
import { stockIconStyle } from './holdingIcon'
```

Replacement:

```tsx
import { StockIcon } from '../../components/StockIcon'
```

Current:

```tsx
            const sym = holding.symbol ?? ''
            const icon = sym.split('.')[0].slice(0, 4)
```

Replacement:

```tsx
            const sym = holding.symbol ?? ''
```

Current:

```tsx
                    <div className="u2-stock-icon" style={stockIconStyle(sym)} aria-hidden="true">
                      {icon}
                    </div>
```

Replacement:

```tsx
                    <StockIcon symbol={sym} />
```

* [ ] **Step 2: UI_2.0 Transactions**

Current (import):

```tsx
import { stockIconStyle } from '../overview/holdingIcon'
```

Replacement:

```tsx
import { StockIcon } from '../../components/StockIcon'
```

Current:

```tsx
                    const sym = holding?.symbol ?? txn.symbol ?? ''
                    const icon = sym.split('.')[0].slice(0, 4)
```

Replacement:

```tsx
                    const sym = holding?.symbol ?? txn.symbol ?? ''
```

Current:

```tsx
                            <div className="u2-stock-icon" style={stockIconStyle(sym)} aria-hidden="true">{icon}</div>
```

Replacement:

```tsx
                            <StockIcon symbol={sym} />
```

* [ ] **Step 3: Glass holdings table** (D11: glass gains the tile)

Current (import):

```tsx
import SectorBadge from './SectorBadge'
```

Replacement:

```tsx
import SectorBadge from './SectorBadge'
import { StockIcon } from '../../components/StockIcon'
```

Current (Script cell):

```tsx
                <TD style={{ textAlign: 'left' }}>
                  <div style={{ fontWeight: 600, color: 'var(--text-primary)' }}>{holding.script}</div>
                  <SectorBadge holding={holding} />
                  {holding.symbol && (
                    <div style={{ fontSize: 10, color: 'var(--text-muted)', marginTop: 1 }}>
                      {holding.symbol} · {holding.exchange} · {holding.type?.toUpperCase()}
                    </div>
                  )}
                  {holding.price_error && (
                    <div style={{ fontSize: 10, color: 'var(--red)', marginTop: 1, display: 'inline-flex', alignItems: 'center', gap: 3 }} title={holding.price_error}><AlertTriangleIcon size={10} /> price unavail.<span className="sr-only">: {holding.price_error}</span></div>
                  )}
                </TD>
```

Replacement:

```tsx
                <TD style={{ textAlign: 'left' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
                    <StockIcon symbol={holding.symbol ?? ''} />
                    <div>
                      <div style={{ fontWeight: 600, color: 'var(--text-primary)' }}>{holding.script}</div>
                      <SectorBadge holding={holding} />
                      {holding.symbol && (
                        <div style={{ fontSize: 10, color: 'var(--text-muted)', marginTop: 1 }}>
                          {holding.symbol} · {holding.exchange} · {holding.type?.toUpperCase()}
                        </div>
                      )}
                      {holding.price_error && (
                        <div style={{ fontSize: 10, color: 'var(--red)', marginTop: 1, display: 'inline-flex', alignItems: 'center', gap: 3 }} title={holding.price_error}><AlertTriangleIcon size={10} /> price unavail.<span className="sr-only">: {holding.price_error}</span></div>
                      )}
                    </div>
                  </div>
                </TD>
```

* [ ] **Step 4: Glass transactions table**

Current (import):

```tsx
import { EditIcon } from '../../components/Icon'
```

Replacement:

```tsx
import { EditIcon } from '../../components/Icon'
import { StockIcon } from '../../components/StockIcon'
```

Current:

```tsx
                <Td style={{ textAlign: 'left' }}>
                  <div style={{ fontWeight: 600 }}>{txn.script || '—'}</div>
                  <div style={{ fontSize: 10, color: 'var(--text-muted)' }}>{txn.symbol}</div>
                </Td>
```

Replacement:

```tsx
                <Td style={{ textAlign: 'left' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
                    <StockIcon symbol={txn.symbol ?? ''} />
                    <div>
                      <div style={{ fontWeight: 600 }}>{txn.script || '—'}</div>
                      <div style={{ fontSize: 10, color: 'var(--text-muted)' }}>{txn.symbol}</div>
                    </div>
                  </div>
                </Td>
```

* [ ] **Step 5: Mount the provider above both shells**

WHY: one map and one cache for both UIs (DD-020 §6.2); `ShellLayout` is the single place that picks the shell.

Current (import):

```tsx
import { Ui2Shell } from '../../ui2/shell/Ui2Shell'
```

Replacement:

```tsx
import { Ui2Shell } from '../../ui2/shell/Ui2Shell'
import { LogoMapProvider } from '../../lib/logos/LogoMapContext'
```

Current:

```tsx
export function ShellLayout() {
  const mode = useUiMode()
  if (mode === 'ui2') return <Ui2Shell><Outlet /></Ui2Shell>
  return <AppShell><Outlet /></AppShell>
}
```

Replacement:

```tsx
export function ShellLayout() {
  const mode = useUiMode()
  const shell = mode === 'ui2' ? <Ui2Shell><Outlet /></Ui2Shell> : <AppShell><Outlet /></AppShell>
  return <LogoMapProvider>{shell}</LogoMapProvider>
}
```

* [ ] **Step 6: Glass table test**

WHY: proves glass renders the same tile from the same map (D11).

```tsx
import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { HoldingWithPrice } from '../../types'
import { LogoMapContext } from '../../lib/logos/LogoMapContext'
import HoldingsTable from './HoldingsTable'

const holding = { id: 'one', script: 'Jio Platforms', symbol: 'JPL.NS', currency: 'INR', stocks_owned: 5, avg_cost_price: 10, current_price: 12 } as HoldingWithPrice

describe('HoldingsTable tile (glass)', () => {
  it('shows the company logo from the shared map', () => {
    const { container } = render(
      <LogoMapContext.Provider value={{ logos: { 'JPL.NS': { state: 'decided', media_id: 'abc' } }, refresh: async () => {} }}>
        <HoldingsTable holdings={[holding]} loading={false} onEdit={() => {}} onDelete={() => {}} />
      </LogoMapContext.Provider>,
    )
    expect(container.querySelector('img[src="/api/media/abc"]')).not.toBeNull()
  })

  it('shows the ticker letters without a provider', () => {
    const { getByText } = render(<HoldingsTable holdings={[holding]} loading={false} onEdit={() => {}} onDelete={() => {}} />)
    expect(getByText('JPL')).toBeInTheDocument()
  })
})
```

* [ ] **Step 7: Verify**

```bash
cd frontend && /usr/bin/grep -rn -e "holdingIcon" -e "split('.')\[0\].slice(0, 4)" src --include='*.tsx' --include='*.ts'
npx vitest run src/components/StockIcon.test.tsx src/features/holdings/ src/ui2/ src/features/transactions/
npm run lint:changed -- origin/feat/PD-064-company-logos && npx tsc --noEmit
```

Expected: the grep prints only `src/lib/stockIcon.ts`; vitest `Test Files … passed`, 0 failed; lint and `tsc` exit 0.

* [ ] **Step 8: Commit, push, PR**

```bash
git add frontend/src/ui2/overview/Ui2Holdings.tsx frontend/src/ui2/transactions/Ui2TransactionsPage.tsx \
  frontend/src/features/holdings/HoldingsTable.tsx frontend/src/features/transactions/TransactionsAllTable.tsx \
  frontend/src/components/shell/AppShell.tsx frontend/src/features/holdings/HoldingsTable.logo.test.tsx
git commit -m "✨ Show company logos in both UIs' tiles"
git push -u origin feat/pd-064-s2-stock-icon
gh pr create --base feat/PD-064-company-logos --title "✨ PD-064 slice 2: Show company logos on holding tiles in UI_2.0 and glass" --body-file /tmp/pd-064-pr.md
```

PR body: What = one `StockIcon` (logo, else letters) in UI_2.0 Overview + Transactions and, new, in glass holdings + Transactions. How to test = seed a logo with slice 1's curl, open Overview in both UIs; `npx vitest run src/components/StockIcon.test.tsx src/features/holdings/HoldingsTable.logo.test.tsx`. No regression = UI_2.0 letters and colours unchanged; glass gains the tile by design (D11); a failed map fetch shows letters.

---

## Slice 3 (BE): company management

Branch: `git switch feat/PD-064-company-logos && git pull && git switch -c feat/pd-064-s3-company-admin`

## Task 10: Store methods for edit, delete, listings

**Files:** Modify `backend/internal/persistence/companies.go`, `backend/internal/persistence/holdings.go`

* [ ] **Step 1: `CompanyStore` additions** (append)

WHY: DD-020 §2 rows "PUT name/symbols" and the stepped DELETE. `UpdateDetails` maps the unique-index clash to `ErrDuplicate` (→ `409`). `ByDisplay` serves the tabs; New comes from holdings, not from stored companies alone.

```go
// UpdateDetails renames company id and/or replaces its symbol list. A
// symbol linked to another company returns ErrDuplicate.
func (s *CompanyStore) UpdateDetails(ctx context.Context, id primitive.ObjectID, name *string, symbols []string, at time.Time) (domain.Company, error) {
 set := bson.M{"updated_at": at}
 if name != nil {
  set["name"] = *name
 }
 if symbols != nil {
  set["symbols"] = symbols
 }
 ctx, cancel := context.WithTimeout(ctx, writeTimeout)
 defer cancel()
 var after domain.Company
 err := s.col.FindOneAndUpdate(ctx, bson.M{"_id": id}, bson.M{"$set": set},
  options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&after)
 if mongo.IsDuplicateKeyError(err) {
  return domain.Company{}, ErrDuplicate
 }
 return after, translateFindErr(err)
}

// Delete removes company id; its symbols become unknown (New).
func (s *CompanyStore) Delete(ctx context.Context, id primitive.ObjectID) error {
 ctx, cancel := context.WithTimeout(ctx, writeTimeout)
 defer cancel()
 _, err := s.col.DeleteOne(ctx, bson.M{"_id": id})
 return err
}

// ByDisplay lists companies in one stored display state.
func (s *CompanyStore) ByDisplay(ctx context.Context, display domain.LogoDisplay) ([]domain.Company, error) {
 var filter bson.M
 switch display {
 case domain.DisplayPending:
  filter = bson.M{"state": domain.LogoPending}
 case domain.DisplayDecided:
  filter = bson.M{"state": domain.LogoDecided, "media_id": bson.M{"$exists": true}}
 case domain.DisplayRemoved:
  filter = bson.M{"state": domain.LogoDecided, "media_id": bson.M{"$exists": false}}
 default:
  filter = bson.M{"state": domain.LogoNone}
 }
 return s.find(ctx, filter)
}
```

* [ ] **Step 2: `HoldingStore.HeldSymbols`** (append to `holdings.go`)

WHY: the New tab lists symbols anyone holds (DD-020 §1.3). Deliberately **unscoped**; only `LogoService.List` calls it, after its super-admin check.

```go
// SymbolCount is a held symbol and how many users hold it.
type SymbolCount struct {
 Symbol  string `bson:"_id"`
 Holders int    `bson:"holders"`
}

// HeldSymbols lists every symbol any user holds with its holder count.
// Unscoped on purpose: only the super admin's Logos page (DD-020 §1.3)
// calls it.
func (s *HoldingStore) HeldSymbols(ctx context.Context) ([]SymbolCount, error) {
 ctx, cancel := context.WithTimeout(ctx, readTimeout)
 defer cancel()
 pipeline := mongo.Pipeline{
  {{Key: "$match", Value: bson.M{"symbol": bson.M{"$nin": bson.A{"", nil}}}}},
  {{Key: "$group", Value: bson.M{"_id": bson.M{"$toUpper": "$symbol"}, "users": bson.M{"$addToSet": "$user_id"}}}},
  {{Key: "$project", Value: bson.M{"holders": bson.M{"$size": "$users"}}}},
  {{Key: "$sort", Value: bson.M{"_id": 1}}},
 }
 cursor, err := s.col.Aggregate(ctx, pipeline)
 if err != nil {
  return nil, err
 }
 var out []SymbolCount
 if err := cursor.All(ctx, &out); err != nil {
  return nil, err
 }
 return out, nil
}
```

* [ ] **Step 3: Verify**

```bash
cd backend && go build ./... && go vet ./internal/persistence/
```

Expected: exit 0, no output.

* [ ] **Step 4: Commit**

```bash
git add backend/internal/persistence/companies.go backend/internal/persistence/holdings.go
git commit -m "✨ Add company edit, delete and listing stores"
```

## Task 11: Rules and service for management

**Files:** Modify `backend/internal/services/logo_rules.go`, `logo_rules_test.go`, `logos.go`

* [ ] **Step 1: Extend `decideLogo`**

WHY: DD-020 §2 super-admin rows: edit any company; DELETE steps down one level (Decided → Removed, Removed/None → deleted). Users stay `403` until slice 5. Pending can't exist yet, so reject arrives with slice 5.

Current:

```go
func decideLogo(caller *domain.User, company *domain.Company, request LogoRequest) (LogoOp, error) {
 if caller.IsSuperAdmin() && request.Action == ActionUpload {
  return OpSetDecided, nil
 }
 return 0, ErrLogoForbidden
}
```

Replacement:

```go
func decideLogo(caller *domain.User, company *domain.Company, request LogoRequest) (LogoOp, error) {
 if !caller.IsSuperAdmin() {
  return 0, ErrLogoForbidden
 }
 switch request.Action {
 case ActionUpload:
  return OpSetDecided, nil
 case ActionEditCompany:
  return OpEditCompany, nil
 case ActionDelete:
  if company == nil {
   return 0, ErrLogoNotFound
  }
  if company.Display() == domain.DisplayDecided {
   return OpRemove, nil
  }
  return OpDeleteCompany, nil
 }
 return 0, ErrLogoInvalid
}
```

* [ ] **Step 2: Rule tests** (replace `TestDecideLogo_Slice1` with)

```go
func TestDecideLogo_Slice3(t *testing.T) {
 superAdmin := logoUser(domain.RoleSuperAdmin)
 logo := primitive.NewObjectID()
 decided := &domain.Company{State: domain.LogoDecided, MediaId: &logo}
 removed := &domain.Company{State: domain.LogoDecided}
 cases := []struct {
  name    string
  company *domain.Company
  action  LogoAction
  want    LogoOp
  wantErr error
 }{
  {"upload", nil, ActionUpload, OpSetDecided, nil},
  {"edit", decided, ActionEditCompany, OpEditCompany, nil},
  {"delete decided removes the logo", decided, ActionDelete, OpRemove, nil},
  {"delete removed deletes the company", removed, ActionDelete, OpDeleteCompany, nil},
  {"delete unknown", nil, ActionDelete, 0, ErrLogoNotFound},
 }
 for _, tc := range cases {
  op, err := decideLogo(superAdmin, tc.company, LogoRequest{Action: tc.action})
  if op != tc.want || !errors.Is(err, tc.wantErr) {
   t.Errorf("%s: got %v, %v; want %v, %v", tc.name, op, err, tc.want, tc.wantErr)
  }
 }
 for _, role := range []string{domain.RoleUser, domain.RoleAdmin} {
  for _, action := range []LogoAction{ActionUpload, ActionEditCompany, ActionDelete} {
   if _, err := decideLogo(logoUser(role), decided, LogoRequest{Action: action}); !errors.Is(err, ErrLogoForbidden) {
    t.Errorf("%s action %d: err = %v, want ErrLogoForbidden", role, action, err)
   }
  }
 }
}
```

* [ ] **Step 3: Service methods** (append to `logos.go`; add `"strings"` to its imports)

WHY: `EditCompany` creates the company when the symbol is unknown (linking a New symbol). `Delete` reuses `setDecided` with a nil media id for "remove". `List` checks the super admin *before* the unscoped `HeldSymbols` read.

```go
// CompanyEdit is a super-admin change to a company's name and/or symbols.
type CompanyEdit struct {
 Name    *string
 Symbols []string // nil = unchanged; otherwise the full new list
}

// EditCompany renames symbol's company or replaces its symbols, creating
// the company (state none) when the symbol is unknown.
func (s *LogoService) EditCompany(ctx context.Context, caller *domain.User, symbol string, edit CompanyEdit) (_ domain.Company, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.EditCompany")
 defer endSpan(span, &retErr)
 logger := s.log(ctx)
 key := domain.NormalizeSymbol(symbol)
 if edit.Symbols != nil {
  edit.Symbols = normalizeSymbols(edit.Symbols)
  if len(edit.Symbols) == 0 {
   return domain.Company{}, ErrLogoInvalid
  }
 }
 if edit.Name != nil {
  trimmed := strings.TrimSpace(*edit.Name)
  if trimmed == "" {
   return domain.Company{}, ErrLogoInvalid
  }
  edit.Name = &trimmed
 }
 company, err := s.companyFor(ctx, key)
 if err != nil {
  return domain.Company{}, err
 }
 if _, err := decideLogo(caller, company, LogoRequest{Action: ActionEditCompany}); err != nil {
  return domain.Company{}, err
 }
 now := s.now()
 if company == nil {
  created := domain.Company{Name: key, Symbols: []string{key}, State: domain.LogoNone, CreatedAt: now, UpdatedAt: now}
  if edit.Name != nil {
   created.Name = *edit.Name
  }
  if edit.Symbols != nil {
   created.Symbols = edit.Symbols
  }
  if err := s.companies.Insert(ctx, &created); err != nil {
   return domain.Company{}, err
  }
  logger.Info("company created", zap.String("symbol", key), zap.String("by", caller.ID.Hex()))
  return created, nil
 }
 updated, err := s.companies.UpdateDetails(ctx, company.Id, edit.Name, edit.Symbols, now)
 if err != nil {
  return domain.Company{}, err
 }
 logger.Info("company edited", zap.String("company", company.Id.Hex()), zap.String("by", caller.ID.Hex()))
 return updated, nil
}

// Delete steps symbol's company down one level for caller (DD-020 §2).
func (s *LogoService) Delete(ctx context.Context, caller *domain.User, symbol string) (_ LogoEntry, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.Delete")
 defer endSpan(span, &retErr)
 logger := s.log(ctx)
 key := domain.NormalizeSymbol(symbol)
 company, err := s.companyFor(ctx, key)
 if err != nil {
  return LogoEntry{}, err
 }
 op, err := decideLogo(caller, company, LogoRequest{Action: ActionDelete})
 if err != nil {
  return LogoEntry{}, err
 }
 var entry LogoEntry
 err = s.runner.InTransaction(ctx, func(ctx context.Context) error {
  switch op {
  case OpRemove:
   var err error
   entry, err = s.setDecided(ctx, key, company, nil, caller.ID, s.now())
   return err
  case OpDeleteCompany:
   if err := s.companies.Delete(ctx, company.Id); err != nil {
    return err
   }
   entry = LogoEntry{Display: domain.DisplayNew}
   return s.dropUnreferenced(ctx, droppedMedia(*company, nil))
  }
  return ErrLogoForbidden
 })
 if err != nil {
  return LogoEntry{}, err
 }
 logger.Info("logo delete step", zap.String("symbol", key), zap.String("result", string(entry.Display)), zap.String("by", caller.ID.Hex()))
 return entry, nil
}

// LogoListing is one tab of the Logos page.
type LogoListing struct {
 Companies  []domain.Company
 NewSymbols []persistence.SymbolCount
}

// List returns one Logos-page tab; super admin only.
func (s *LogoService) List(ctx context.Context, caller *domain.User, display domain.LogoDisplay) (_ LogoListing, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.List")
 defer endSpan(span, &retErr)
 if !caller.IsSuperAdmin() {
  return LogoListing{}, ErrLogoForbidden
 }
 if display != domain.DisplayNew {
  companies, err := s.companies.ByDisplay(ctx, display)
  return LogoListing{Companies: companies}, err
 }
 held, err := s.holdings.HeldSymbols(ctx)
 if err != nil {
  return LogoListing{}, err
 }
 symbols := make([]string, 0, len(held))
 for _, count := range held {
  symbols = append(symbols, count.Symbol)
 }
 linked, err := s.companies.BySymbols(ctx, symbols)
 if err != nil {
  return LogoListing{}, err
 }
 settled := make(map[string]bool)
 for index := range linked {
  if linked[index].Display() != domain.DisplayNew {
   for _, symbol := range linked[index].Symbols {
    settled[symbol] = true
   }
  }
 }
 var listing LogoListing
 for _, count := range held {
  if !settled[count.Symbol] {
   listing.NewSymbols = append(listing.NewSymbols, count)
  }
 }
 return listing, nil
}
```

* [ ] **Step 4: Verify**

```bash
cd backend && go test ./internal/services/ -run 'TestDecideLogo_Slice3|TestEntryFor|TestDroppedMedia' -v
```

Expected: three `--- PASS` lines, `ok`.

* [ ] **Step 5: Commit**

```bash
git add backend/internal/services/logo_rules.go backend/internal/services/logo_rules_test.go backend/internal/services/logos.go
git commit -m "✨ Add company edit, stepped delete and tabs"
```

## Task 12: Spec, handlers, tests, PR

**Files:** Modify `backend/api/specs/portfolio-api.yaml`, `backend/api/specs/logos/logos.yaml`, `backend/api/models.gen.go`, `backend/api/server.gen.go`, `frontend/src/lib/api/schema.gen.ts`, `backend/internal/controllers/logos.go`, `backend/internal/controllers/logos_test.go`

* [ ] **Step 1: Schemas**

Current (`portfolio-api.yaml`):

```yaml
    LogoListResponse:
      type: object
      properties:
        logos:
          type: object
          description: Entries keyed by upper-case symbol; New symbols are omitted
          additionalProperties:
            $ref: "#/components/schemas/LogoEntry"
    LogoUpdate:
      type: object
      properties:
        image:
          type: string
          format: binary
          description: PNG, JPEG or WebP, at most 2 MB
```

Replacement:

```yaml
    LogoCompany:
      type: object
      required: [id, name, symbols, state]
      properties:
        id:
          type: string
        name:
          type: string
        symbols:
          type: array
          items:
            type: string
        state:
          $ref: "#/components/schemas/LogoState"
        media_id:
          type: string
        decided_at:
          type: string
          format: date-time
    LogoNewSymbol:
      type: object
      required: [symbol, holders]
      properties:
        symbol:
          type: string
        holders:
          type: integer
    LogoListResponse:
      type: object
      properties:
        logos:
          type: object
          description: Entries keyed by upper-case symbol; New symbols are omitted
          additionalProperties:
            $ref: "#/components/schemas/LogoEntry"
        companies:
          type: array
          description: "?state=pending|decided|removed (super admin)"
          items:
            $ref: "#/components/schemas/LogoCompany"
        new_symbols:
          type: array
          description: "?state=new (super admin)"
          items:
            $ref: "#/components/schemas/LogoNewSymbol"
    LogoUpdate:
      type: object
      properties:
        image:
          type: string
          format: binary
          description: PNG, JPEG or WebP, at most 2 MB
        name:
          type: string
          description: Super admin; rename the company
        symbols:
          type: array
          description: Super admin; the company's full symbol list
          items:
            type: string
```

* [ ] **Step 2: Paths** (`logos.yaml`)

Current (`listLogos` parameters):

```yaml
      - name: If-None-Match
        in: header
```

Replacement:

```yaml
      - name: state
        in: query
        required: false
        description: Super admin; one Logos-page tab instead of the map
        schema:
          $ref: "../portfolio-api.yaml#/components/schemas/LogoState"
      - name: If-None-Match
        in: header
```

Current (`listLogos` responses end):

```yaml
      "304":
        description: Unchanged since If-None-Match
```

Replacement:

```yaml
      "304":
        description: Unchanged since If-None-Match
      "403":
        $ref: "../portfolio-api.yaml#/components/responses/Forbidden"
```

Append under `logo_by_symbol` (after `put`):

```yaml
  delete:
    tags: [Logos]
    summary: Step the symbol's logo down one level (role and state decide)
    operationId: deleteLogo
    responses:
      "200":
        description: The symbol's entry after the change
        content:
          application/json:
            schema:
              $ref: "../portfolio-api.yaml#/components/schemas/LogoEntry"
      "403":
        $ref: "../portfolio-api.yaml#/components/responses/Forbidden"
      "404":
        $ref: "../portfolio-api.yaml#/components/responses/NotFound"
```

* [ ] **Step 3: Regenerate**

```bash
cd backend && go generate -tags tools ./... && cd ../frontend && npm run gen:api
cd ../backend && /usr/bin/grep -n -e 'DeleteLogo200JSONResponse' -e 'LogoCompany struct' -e 'State \*LogoState' api/*.go
```

Expected: one match for each.

* [ ] **Step 4: Handlers**

WHY: PUT reads the new parts; name/symbols apply first, then an image, so one request can create, link and set a logo. `?state=` turns the list into a tab.

Current:

```go
type logoUpload struct {
 image    []byte
 hasImage bool
}
```

Replacement:

```go
type logoUpload struct {
 image    []byte
 hasImage bool
 name     *string
 symbols  []string
}
```

Current (inside `readLogoUpload`):

```go
  if part.FormName() == "image" {
   data, err := io.ReadAll(io.LimitReader(part, services.LogoMaxUploadBytes+1))
   if err != nil {
    return upload, services.ErrLogoInvalid
   }
   upload.image, upload.hasImage = data, true
  }
  part.Close()
```

Replacement:

```go
  switch part.FormName() {
  case "image":
   data, err := io.ReadAll(io.LimitReader(part, services.LogoMaxUploadBytes+1))
   if err != nil {
    return upload, services.ErrLogoInvalid
   }
   upload.image, upload.hasImage = data, true
  case "name", "symbols":
   value, err := io.ReadAll(io.LimitReader(part, 256))
   if err != nil {
    return upload, services.ErrLogoInvalid
   }
   text := string(value)
   if part.FormName() == "name" {
    upload.name = &text
   } else {
    upload.symbols = append(upload.symbols, text)
   }
  }
  part.Close()
```

Current (`PutLogo` after the caller check):

```go
 upload, err := readLogoUpload(request.Body)
 if err == nil && !upload.hasImage {
  err = services.ErrLogoInvalid
 }
 if err != nil {
  return h.putLogoError(ctx, err)
 }
 entry, err := h.logos.Upload(ctx, caller, request.Symbol, upload.image)
 if err != nil {
  return h.putLogoError(ctx, err)
 }
 return api.PutLogo200JSONResponse(logoEntryToAPI(entry)), nil
```

Replacement:

```go
 upload, err := readLogoUpload(request.Body)
 editing := upload.name != nil || upload.symbols != nil
 if err == nil && !upload.hasImage && !editing {
  err = services.ErrLogoInvalid
 }
 if err != nil {
  return h.putLogoError(ctx, err)
 }
 symbol := request.Symbol
 if editing {
  company, err := h.logos.EditCompany(ctx, caller, symbol, services.CompanyEdit{Name: upload.name, Symbols: upload.symbols})
  if err != nil {
   return h.putLogoError(ctx, err)
  }
  symbol = company.Symbols[0]
 }
 if !upload.hasImage {
  entries, err := h.logos.Map(ctx, caller, []string{symbol})
  if err != nil {
   return h.putLogoError(ctx, err)
  }
  return api.PutLogo200JSONResponse(logoEntryToAPI(entryOrNew(entries, symbol))), nil
 }
 entry, err := h.logos.Upload(ctx, caller, symbol, upload.image)
 if err != nil {
  return h.putLogoError(ctx, err)
 }
 return api.PutLogo200JSONResponse(logoEntryToAPI(entry)), nil
```

Current (`ListLogos`):

```go
 var symbols []string
 if request.Params.Symbols != nil {
```

Replacement:

```go
 if request.Params.State != nil {
  return h.listLogoTab(ctx, caller, domain.LogoDisplay(*request.Params.State))
 }
 var symbols []string
 if request.Params.Symbols != nil {
```

Append (and add `"portfolio-dashboard/internal/domain"` to the imports):

```go
// entryOrNew is symbol's entry, or New when the map omits it.
func entryOrNew(entries map[string]services.LogoEntry, symbol string) services.LogoEntry {
 if entry, ok := entries[domain.NormalizeSymbol(symbol)]; ok {
  return entry
 }
 return services.LogoEntry{Display: domain.DisplayNew}
}

func logoCompanyToAPI(company domain.Company) api.LogoCompany {
 out := api.LogoCompany{Id: company.Id.Hex(), Name: company.Name, Symbols: company.Symbols,
  State: api.LogoState(company.Display()), DecidedAt: company.DecidedAt}
 if company.MediaId != nil {
  out.MediaId = new(company.MediaId.Hex())
 }
 return out
}

// listLogoTab answers GET /logos?state= with one Logos-page tab.
func (h *Controller) listLogoTab(ctx context.Context, caller *domain.User, display domain.LogoDisplay) (api.ListLogosResponseObject, error) {
 listing, err := h.logos.List(ctx, caller, display)
 if errors.Is(err, services.ErrLogoForbidden) {
  return api.ListLogos403JSONResponse{ForbiddenJSONResponse: forbiddenMsg(err.Error())}, nil
 }
 if err != nil {
  h.reqLog(ctx).Error("logo listing failed", zap.Error(err))
  return nil, err
 }
 companies := make([]api.LogoCompany, 0, len(listing.Companies))
 for _, company := range listing.Companies {
  companies = append(companies, logoCompanyToAPI(company))
 }
 newSymbols := make([]api.LogoNewSymbol, 0, len(listing.NewSymbols))
 for _, count := range listing.NewSymbols {
  newSymbols = append(newSymbols, api.LogoNewSymbol{Symbol: count.Symbol, Holders: count.Holders})
 }
 return api.ListLogos200JSONResponse{Body: api.LogoListResponse{Companies: &companies, NewSymbols: &newSymbols}}, nil
}

func (h *Controller) DeleteLogo(ctx context.Context, request api.DeleteLogoRequestObject) (api.DeleteLogoResponseObject, error) {
 caller, ok := auth.UserFromContext(ctx)
 if !ok {
  return nil, errNotLoggedIn
 }
 entry, err := h.logos.Delete(ctx, caller, request.Symbol)
 switch {
 case errors.Is(err, services.ErrLogoForbidden):
  return api.DeleteLogo403JSONResponse{ForbiddenJSONResponse: forbiddenMsg(err.Error())}, nil
 case errors.Is(err, services.ErrLogoNotFound):
  return api.DeleteLogo404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse{Error: new(err.Error())}}, nil
 case err != nil:
  h.reqLog(ctx).Error("logo delete failed", zap.Error(err))
  return nil, err
 }
 return api.DeleteLogo200JSONResponse(logoEntryToAPI(entry)), nil
}
```

* [ ] **Step 5: Handler tests** (append to `logos_test.go`)

WHY: the gate tests: linking a symbol owned by another company is `409`; users and region admins can't list tabs.

```go
func TestPutLogo_SymbolTaken409(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("link a taken symbol", func(mt *mtest.T) {
  company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "Jio"},
   {Key: "symbols", Value: bson.A{"JPL.NS"}}, {Key: "state", Value: "none"}}
  mt.AddMockResponses(
   mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company),
   mtest.CreateWriteErrorsResponse(mtest.WriteError{Index: 0, Code: 11000, Message: "duplicate key"}),
  )
  var body bytes.Buffer
  writer := multipart.NewWriter(&body)
  writer.WriteField("symbols", "JPL.NS")
  writer.WriteField("symbols", "TCS.NS")
  writer.Close()
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "JPL.NS", Body: multipart.NewReader(&body, writer.Boundary())})
  if err != nil {
   t.Fatalf("PutLogo: %v", err)
  }
  if _, ok := resp.(api.PutLogo409JSONResponse); !ok {
   t.Errorf("response = %T, want 409", resp)
  }
 })
}

func TestListLogos_StateForbiddenForUser(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("user asks for a tab", func(mt *mtest.T) {
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  state := api.LogoState("decided")
  regionAdmin := &domain.User{ID: primitive.NewObjectID(), Role: domain.RoleAdmin, Region: "india"}
  for _, caller := range []*domain.User{scopedUser(), regionAdmin} {
   resp, err := h.ListLogos(userCtx(caller), api.ListLogosRequestObject{Params: api.ListLogosParams{State: &state}})
   if err != nil {
    t.Fatalf("ListLogos: %v", err)
   }
   if _, ok := resp.(api.ListLogos403JSONResponse); !ok {
    t.Errorf("%s: response = %T, want 403", caller.Role, resp)
   }
  }
 })
}
```

If the mock driver reports the duplicate on `findAndModify` with a different response shape, use `mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 11000, Message: "duplicate key"})` instead; the assertion stays the same.

* [ ] **Step 6: Verify**

```bash
cd backend && go test ./internal/controllers/ -run 'TestPutLogo|TestListLogos' -v && go test ./...
```

Expected: every `TestPutLogo_*` / `TestListLogos_*` passes; full suite `ok`.

* [ ] **Step 7: Curl (PR body)**

```bash
# (login as in Task 6)
# Rename + link a second symbol → 200 {"state":"decided","media_id":"…"}
curl -s -b /tmp/pd.jar -X PUT -H 'X-Requested-With: portfolio-dashboard' \
  -F name='Jio Platforms' -F symbols=JPL.NS -F symbols=JPL.BO http://localhost:8080/api/logos/JPL.NS
# Tabs → 200 {"companies":[…]} and {"new_symbols":[{"symbol":"…","holders":1}]}
curl -s -b /tmp/pd.jar 'http://localhost:8080/api/logos?state=decided'
curl -s -b /tmp/pd.jar 'http://localhost:8080/api/logos?state=new'
# Step down: → {"state":"removed"}, then → {"state":"new"} (company deleted)
curl -s -b /tmp/pd.jar -X DELETE -H 'X-Requested-With: portfolio-dashboard' http://localhost:8080/api/logos/JPL.NS
curl -s -b /tmp/pd.jar -X DELETE -H 'X-Requested-With: portfolio-dashboard' http://localhost:8080/api/logos/JPL.NS
# As a regular user: ?state=decided → 403
```

* [ ] **Step 8: Commit, push, PR**

```bash
git add backend/api/specs/portfolio-api.yaml backend/api/specs/logos/logos.yaml backend/api/models.gen.go backend/api/server.gen.go \
  frontend/src/lib/api/schema.gen.ts backend/internal/controllers/logos.go backend/internal/controllers/logos_test.go
git commit -m "✨ Manage companies: edit, remove, delete, tabs"
git push -u origin feat/pd-064-s3-company-admin
gh pr create --base feat/PD-064-company-logos --title "✨ PD-064 slice 3: Let the super admin edit, remove and list company logos" --body-file /tmp/pd-064-pr.md
```

PR body: What = rename / link symbols, stepped DELETE (remove logo → delete company), `?state=` tabs incl. New. How to test = Step 7 + `go test ./...`. No regression = user calls stay `403`; map and media unchanged.

---

## Slice 4 (FE): Logos page (New / Decided / Removed)

Branch: `git switch feat/PD-064-company-logos && git pull && git switch -c feat/pd-064-s4-logos-page`

## Task 13: API client — multipart and logo calls

**Files:** Modify `frontend/src/lib/api/client.ts`

* [ ] **Step 1: Extract `parseResponse`**

WHY: the multipart helper needs the same error handling as `request()`; extracting it keeps one implementation (CLAUDE.md reuse rule).

Current:

```ts
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (method !== 'GET' && method !== 'HEAD') headers[CSRF_HEADER] = CSRF_VALUE
  const opts: RequestInit = { method, headers, credentials: 'include' }
  if (body !== undefined) opts.body = JSON.stringify(body)

  const res = await fetch(`${BASE}${path}`, opts)
  const text = await res.text()
```

Replacement:

```ts
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (method !== 'GET' && method !== 'HEAD') headers[CSRF_HEADER] = CSRF_VALUE
  const opts: RequestInit = { method, headers, credentials: 'include' }
  if (body !== undefined) opts.body = JSON.stringify(body)
  return parseResponse<T>(await fetch(`${BASE}${path}`, opts))
}

// requestForm sends multipart form data (logo uploads); the browser sets
// the multipart Content-Type with its boundary.
async function requestForm<T>(method: string, path: string, form: FormData): Promise<T> {
  const res = await fetch(`${BASE}${path}`, { method, body: form, credentials: 'include', headers: { [CSRF_HEADER]: CSRF_VALUE } })
  return parseResponse<T>(res)
}

// parseResponse decodes a JSON body and turns a non-2xx status into an
// ApiError carrying the server's {"error": "..."} message.
async function parseResponse<T>(res: Response): Promise<T> {
  const text = await res.text()
```

(The rest of the old function body — JSON parse, `ApiError` on `!res.ok`, `return data as T` — stays as the body of `parseResponse`.)

* [ ] **Step 2: Types and calls**

Current:

```ts
export type LogoListResponse = Schemas['LogoListResponse']
```

Replacement:

```ts
export type LogoListResponse = Schemas['LogoListResponse']
export type LogoState = Schemas['LogoState']
export type LogoCompany = Schemas['LogoCompany']
export type LogoNewSymbol = Schemas['LogoNewSymbol']
```

Current (in the `api` object):

```ts
  adminUpdateBranding:  (body: BrandingUpdateRequest) => request<BrandingSettings>('PUT', '/admin/branding', body),
```

Replacement:

```ts
  adminUpdateBranding:  (body: BrandingUpdateRequest) => request<BrandingSettings>('PUT', '/admin/branding', body),

  // Company logos (DD-020). The backend decides by role and state.
  listLogoTab:          (state: LogoState) => request<LogoListResponse>('GET', `/logos?state=${state}`),
  putLogo:              (symbol: string, form: FormData) => requestForm<LogoEntry>('PUT', `/logos/${encodeURIComponent(symbol)}`, form),
  deleteLogo:           (symbol: string) => request<LogoEntry>('DELETE', `/logos/${encodeURIComponent(symbol)}`),
```

* [ ] **Step 3: Stage** (commits with Task 15)

```bash
git add frontend/src/lib/api/client.ts
```

## Task 14: `StockTile`, `LogosManager`, page, route

**Files:** Modify `frontend/src/components/StockIcon.tsx`, `frontend/src/ui2/admin/Ui2AdminUsers.tsx`, `frontend/src/App.tsx`; Create `frontend/src/features/logos/LogosManager.tsx`, `frontend/src/features/logos/logos.css`, `frontend/src/features/admin/AdminLogos.tsx`

* [ ] **Step 1: Split the presentational tile out of `StockIcon`**

WHY: the Logos page shows a company's logo by its own `media_id`, not through the viewer's map (the super admin's map only covers what they hold). Splitting keeps one tile.

Current (`StockIcon.tsx`, from the comment to the end):

```tsx
// StockIcon is a holding's tile in both UIs (DD-020 §6.1): the company logo
// when the viewer's map has one they may see, else the ticker letters.
export function StockIcon({ symbol }: { symbol: string }) {
  const entry = useLogo(symbol)
  const [failedId, setFailedId] = useState<string | null>(null)
  const mediaId = entry?.media_id
```

Replacement:

```tsx
// StockIcon is a holding's tile in both UIs (DD-020 §6.1): the company logo
// when the viewer's map has one they may see, else the ticker letters.
export function StockIcon({ symbol }: { symbol: string }) {
  return <StockTile symbol={symbol} mediaId={useLogo(symbol)?.media_id} />
}

// StockTile renders mediaId's image, or symbol's letters when there is none
// or the image fails to load.
export function StockTile({ symbol, mediaId }: { symbol: string; mediaId?: string }) {
  const [failedId, setFailedId] = useState<string | null>(null)
```

* [ ] **Step 2: `LogosManager`**

WHY: DD-020 §6.4. One body for both UIs; every button is labelled by its effect and is one `/api/logos` call (the backend steps DELETE down by state). "Delete company" asks for a second click because it unlinks every symbol. After any write it reloads the tab and the shared map, so tiles update at once.

```tsx
import { useCallback, useEffect, useRef, useState, type ChangeEvent } from 'react'
import { api, ApiError, type LogoCompany, type LogoNewSymbol, type LogoState } from '../../lib/api/client'
import { useLogoRefresh } from '../../lib/logos/LogoMapContext'
import { StockTile } from '../../components/StockIcon'
import './logos.css'

const TABS: Array<[LogoState, string]> = [['new', 'New'], ['decided', 'Decided'], ['removed', 'Removed']]

// LogosManager is the super admin's Logos page body (DD-020 §6.4), shared by
// both UIs.
export function LogosManager() {
  const [tab, setTab] = useState<LogoState>('new')
  const [companies, setCompanies] = useState<LogoCompany[]>([])
  const [newSymbols, setNewSymbols] = useState<LogoNewSymbol[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const uploadSymbol = useRef<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const refreshMap = useLogoRefresh()

  const load = useCallback(async (state: LogoState) => {
    setLoading(true)
    setError(null)
    try {
      const listing = await api.listLogoTab(state)
      setCompanies(listing.companies ?? [])
      setNewSymbols(listing.new_symbols ?? [])
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : 'Could not load logos')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { void load(tab) }, [tab, load])

  const run = async (action: () => Promise<unknown>) => {
    setError(null)
    try {
      await action()
      await Promise.all([load(tab), refreshMap()])
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : 'Action failed')
    }
  }

  const chooseImage = (symbol: string) => {
    uploadSymbol.current = symbol
    fileInput.current?.click()
  }

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    const symbol = uploadSymbol.current
    e.target.value = ''
    if (!file || !symbol) return
    const form = new FormData()
    form.append('image', file)
    void run(() => api.putLogo(symbol, form))
  }

  const saveDetails = (company: LogoCompany, name: string, symbols: string) => {
    const form = new FormData()
    form.append('name', name)
    symbols.split(',').map(symbol => symbol.trim()).filter(Boolean).forEach(symbol => form.append('symbols', symbol))
    setEditingId(null)
    void run(() => api.putLogo(company.symbols[0], form))
  }

  const remove = (company: LogoCompany) => {
    if (tab === 'removed' && confirmDeleteId !== company.id) {
      setConfirmDeleteId(company.id)
      return
    }
    setConfirmDeleteId(null)
    void run(() => api.deleteLogo(company.symbols[0]))
  }

  return (
    <div className="logos-manager">
      <input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={onFile} aria-label="Logo image" />
      <div role="tablist" aria-label="Logo states" className="logos-tabs">
        {TABS.map(([state, label]) => (
          <button key={state} type="button" role="tab" aria-selected={tab === state} className="logos-tab" onClick={() => setTab(state)}>
            {label}
          </button>
        ))}
      </div>
      {error && <div role="alert" className="logos-error">{error}</div>}
      {loading ? <p className="logos-empty">Loading…</p> : tab === 'new' ? (
        newSymbols.length === 0 ? <p className="logos-empty">Every held symbol has a logo decision.</p> : (
          <table className="logos-table">
            <thead><tr><th scope="col">Symbol</th><th scope="col">Holders</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
            <tbody>
              {newSymbols.map(row => (
                <tr key={row.symbol}>
                  <td><span className="logos-who"><StockTile symbol={row.symbol} />{row.symbol}</span></td>
                  <td>{row.holders}</td>
                  <td className="logos-actions"><button type="button" className="ui2-btn btn" onClick={() => chooseImage(row.symbol)}>Upload logo</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      ) : companies.length === 0 ? <p className="logos-empty">Nothing here.</p> : (
        <table className="logos-table">
          <thead><tr><th scope="col">Company</th><th scope="col">Symbols</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
          <tbody>
            {companies.map(company => (
              <tr key={company.id}>
                <td><span className="logos-who"><StockTile symbol={company.symbols[0]} mediaId={company.media_id} /><b>{company.name}</b></span></td>
                <td>{editingId === company.id
                  ? <DetailsForm company={company} onSave={(name, symbols) => saveDetails(company, name, symbols)} onCancel={() => setEditingId(null)} />
                  : company.symbols.join(' · ')}</td>
                <td className="logos-actions">
                  <button type="button" className="ui2-btn btn" onClick={() => chooseImage(company.symbols[0])}>{tab === 'decided' ? 'Change logo' : 'Add logo'}</button>
                  <button type="button" className="ui2-btn btn" onClick={() => setEditingId(company.id)}>Edit</button>
                  <button type="button" className="ui2-btn btn logos-danger" onClick={() => remove(company)}>
                    {tab === 'decided' ? 'Remove logo' : confirmDeleteId === company.id ? 'Confirm delete' : 'Delete company'}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

function DetailsForm({ company, onSave, onCancel }: { company: LogoCompany; onSave: (name: string, symbols: string) => void; onCancel: () => void }) {
  const [name, setName] = useState(company.name)
  const [symbols, setSymbols] = useState(company.symbols.join(', '))
  return (
    <form className="logos-form" onSubmit={e => { e.preventDefault(); onSave(name, symbols) }}>
      <input aria-label="Company name" value={name} onChange={e => setName(e.target.value)} />
      <input aria-label="Symbols, comma separated" value={symbols} onChange={e => setSymbols(e.target.value)} />
      <button type="submit" className="ui2-btn btn">Save</button>
      <button type="button" className="ui2-btn btn" onClick={onCancel}>Cancel</button>
    </form>
  )
}
```

`logos.css`:

```css
/* Logos page (DD-020 §6.4); app tokens so it reads in glass and UI_2.0. */
.logos-tabs { display: flex; gap: 4px; flex-wrap: wrap; border-bottom: 1px solid var(--border); margin: 16px 0 8px; }
:root[data-ui="ui2"] .logos-tabs { border-color: var(--u2-border); }
.logos-tab { background: none; border: 0; border-bottom: 2px solid transparent; padding: 9px 12px; font: inherit; font-weight: 600; color: var(--text-muted); cursor: pointer; }
.logos-tab[aria-selected="true"] { color: var(--text-primary); border-bottom-color: var(--blue); }
:root[data-ui="ui2"] .logos-tab[aria-selected="true"] { color: var(--u2-text); border-bottom-color: var(--u2-accent); }
.logos-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.logos-table th { text-align: left; font-size: 10px; text-transform: uppercase; letter-spacing: .4px; color: var(--text-muted); padding: 8px 10px; }
.logos-table td { padding: 10px; border-top: 1px solid var(--border); vertical-align: middle; }
.logos-who { display: inline-flex; align-items: center; gap: 9px; }
.logos-actions { display: flex; gap: 6px; justify-content: flex-end; flex-wrap: wrap; }
.logos-danger { color: var(--red); }
.logos-form { display: flex; gap: 6px; flex-wrap: wrap; }
.logos-error { color: var(--red); margin: 8px 0; }
.logos-empty { color: var(--text-muted); padding: 24px 0; text-align: center; }
```

* [ ] **Step 3: Page dispatcher, admin tab, route**

WHY: same pattern as `AdminBranding` (a pure dispatcher on `useUiMode()`), so both UIs reach the page (D11).

`features/admin/AdminLogos.tsx`:

```tsx
import { useUiMode } from '../../lib/uiMode'
import { Ui2PageIntro } from '../../ui2/shell/Ui2PageIntro'
import { Ui2AdminTabs } from '../../ui2/admin/Ui2AdminUsers'
import { LogosManager } from '../logos/LogosManager'
import { AdminShell } from './AdminShell'

// AdminLogos is a pure dispatcher (like AdminBranding): one LogosManager in
// either UI's frame. Super admin only (route guard).
export default function AdminLogos() {
  const ui2 = useUiMode() === 'ui2'
  if (ui2) {
    return (
      <>
        <Ui2PageIntro title="Logos" subtitle="Company logos shown on every holding, for every user." />
        <Ui2AdminTabs isSuper />
        <LogosManager />
      </>
    )
  }
  return (
    <AdminShell>
      <h1 style={{ fontSize: 22, fontWeight: 600, marginBottom: 16 }}>Logos</h1>
      <LogosManager />
    </AdminShell>
  )
}
```

Current (`Ui2AdminUsers.tsx`):

```tsx
    ? [['/admin/admins', 'Administrators'], ['/admin/branding', 'Branding']] as Array<[string, string]>
```

Replacement:

```tsx
    ? [['/admin/admins', 'Administrators'], ['/admin/branding', 'Branding'], ['/admin/logos', 'Logos']] as Array<[string, string]>
```

Current (`App.tsx`):

```tsx
import AdminBranding from './features/admin/AdminBranding'
```

Replacement:

```tsx
import AdminBranding from './features/admin/AdminBranding'
import AdminLogos from './features/admin/AdminLogos'
```

Current:

```tsx
              <Route path="/admin/branding" element={<RequireSuperAdmin><AdminBranding /></RequireSuperAdmin>} />
```

Replacement:

```tsx
              <Route path="/admin/branding" element={<RequireSuperAdmin><AdminBranding /></RequireSuperAdmin>} />
              <Route path="/admin/logos" element={<RequireSuperAdmin><AdminLogos /></RequireSuperAdmin>} />
```

* [ ] **Step 4: Stage** (commits with Task 15)

```bash
git add frontend/src/components/StockIcon.tsx frontend/src/features/logos/LogosManager.tsx frontend/src/features/logos/logos.css \
  frontend/src/features/admin/AdminLogos.tsx frontend/src/ui2/admin/Ui2AdminUsers.tsx frontend/src/App.tsx
```

## Task 15: Tests, PR

**Files:** Create `frontend/src/features/logos/LogosManager.test.tsx`

* [ ] **Step 1: Tests**

WHY: the gate: each tab lists from its `?state=` call and each button sends the call its label promises; Delete company needs the confirm click.

```tsx
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { LogosManager } from './LogosManager'

const client = vi.hoisted(() => ({
  listLogoTab: vi.fn(),
  putLogo: vi.fn(),
  deleteLogo: vi.fn(),
}))

vi.mock('../../lib/api/client', async importOriginal => ({
  ...(await importOriginal<typeof import('../../lib/api/client')>()),
  api: client,
}))

const decided = { id: 'c1', name: 'Jio Platforms', symbols: ['JPL.NS', 'JPL.BO'], state: 'decided', media_id: 'm1' }
const removed = { id: 'c2', name: 'HDFC Bank', symbols: ['HDFCBANK.NS'], state: 'removed' }

beforeEach(() => {
  vi.clearAllMocks()
  client.listLogoTab.mockImplementation(async (state: string) => ({
    new: { new_symbols: [{ symbol: 'GOLDBEES.NS', holders: 2 }] },
    decided: { companies: [decided] },
    removed: { companies: [removed] },
  }[state] ?? {}))
  client.deleteLogo.mockResolvedValue({ state: 'removed' })
})

describe('LogosManager', () => {
  it('lists held symbols without a logo on New', async () => {
    render(<LogosManager />)
    expect(await screen.findByText('GOLDBEES.NS')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Upload logo' })).toBeInTheDocument()
  })

  it('removes a decided logo with one DELETE', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Remove logo' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('JPL.NS'))
  })

  it('asks for a second click before deleting a company', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Removed' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete company' }))
    expect(client.deleteLogo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm delete' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('HDFCBANK.NS'))
  })

  it('saves name and symbols as one multipart PUT', async () => {
    client.putLogo.mockResolvedValue({ state: 'decided', media_id: 'm1' })
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.change(screen.getByLabelText('Symbols, comma separated'), { target: { value: 'JPL.NS, JPL.BO, JIO.NS' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalled())
    const form = client.putLogo.mock.calls[0][1] as FormData
    expect(form.getAll('symbols')).toEqual(['JPL.NS', 'JPL.BO', 'JIO.NS'])
  })
})
```

* [ ] **Step 2: Verify**

```bash
cd frontend && npx vitest run src/features/logos/ src/components/StockIcon.test.tsx src/ui2/admin/
npm run lint:changed -- origin/feat/PD-064-company-logos && npx tsc --noEmit
```

Expected: `Test Files … passed`, 0 failed; lint and `tsc` exit 0.

* [ ] **Step 3: Commit, push, PR**

```bash
git add frontend/src/features/logos/LogosManager.test.tsx
git commit -m "✨ Add the super admin Logos page"
git push -u origin feat/pd-064-s4-logos-page
gh pr create --base feat/PD-064-company-logos --title "✨ PD-064 slice 4: Add an Administration Logos page to manage company logos" --body-file /tmp/pd-064-pr.md
```

PR body: What = Administration → Logos (both UIs): New / Decided / Removed, upload / change / edit / remove / delete. How to test = as super admin open `/admin/logos`, upload a logo on New, see it on Overview; `npx vitest run src/features/logos/`. No regression = new route behind `RequireSuperAdmin`; `StockIcon` behaviour unchanged (split only).

---

## Slice 5 (BE): user suggestions and review

Branch: `git switch feat/PD-064-company-logos && git pull && git switch -c feat/pd-064-s5-suggestions`

## Task 16: Store transitions for suggestions

**Files:** Modify `backend/internal/persistence/companies.go`

* [ ] **Step 1: Guarded transitions** (append)

WHY: DD-020 §2. Every transition filters on the state it expects, so races resolve in Mongo: the second suggester matches nothing (`ErrNotFound` → "awaiting review"), and an approve whose reviewed image was replaced matches nothing (→ "changed, re-review").

```go
// SetPending makes pending company id's suggestion when the company is
// open (none) or already holds this submitter's suggestion. Returns the
// company as it was; ErrNotFound when someone else got there first.
func (s *CompanyStore) SetPending(ctx context.Context, id primitive.ObjectID, pending domain.PendingLogo) (domain.Company, error) {
 filter := bson.M{"_id": id, "$or": bson.A{
  bson.M{"state": domain.LogoNone},
  bson.M{"state": domain.LogoPending, "pending.submitted_by": pending.SubmittedBy},
 }}
 update := bson.M{"$set": bson.M{"state": domain.LogoPending, "pending": pending, "updated_at": pending.SubmittedAt}}
 return s.findAndUpdate(ctx, filter, update)
}

// Approve makes the reviewed pending image the live logo. ErrNotFound when
// the company is no longer pending with that image.
func (s *CompanyStore) Approve(ctx context.Context, id, mediaId, decidedBy primitive.ObjectID, at time.Time) (domain.Company, error) {
 filter := bson.M{"_id": id, "state": domain.LogoPending, "pending.media_id": mediaId}
 update := bson.M{
  "$set":   bson.M{"state": domain.LogoDecided, "media_id": mediaId, "decided_by": decidedBy, "decided_at": at, "updated_at": at},
  "$unset": bson.M{"pending": ""},
 }
 return s.findAndUpdate(ctx, filter, update)
}

// ClearPending reopens company id (reject, or withdraw when submittedBy is
// set). ErrNotFound when it is not pending (for that submitter).
func (s *CompanyStore) ClearPending(ctx context.Context, id primitive.ObjectID, submittedBy *primitive.ObjectID, at time.Time) (domain.Company, error) {
 filter := bson.M{"_id": id, "state": domain.LogoPending}
 if submittedBy != nil {
  filter["pending.submitted_by"] = *submittedBy
 }
 update := bson.M{"$set": bson.M{"state": domain.LogoNone, "updated_at": at}, "$unset": bson.M{"pending": ""}}
 return s.findAndUpdate(ctx, filter, update)
}
```

* [ ] **Step 2: Verify and commit**

```bash
cd backend && go build ./... && git add backend/internal/persistence/companies.go && git commit -m "✨ Add guarded logo suggestion transitions"
```

Expected: build exit 0; one commit.

## Task 17: Full rules and service

**Files:** Modify `backend/internal/services/logo_rules.go`, `logo_rules_test.go`, `logos.go`

* [ ] **Step 1: Final `decideLogo`**

WHY: completes DD-020 §2: users suggest while New, replace or withdraw their own Pending, get `409` on someone else's; the super admin approves (pinned to the reviewed image) and rejects.

Current (the Task 11 version, whole function) → Replacement:

```go
func decideLogo(caller *domain.User, company *domain.Company, request LogoRequest) (LogoOp, error) {
 display := company.Display()
 if caller.IsSuperAdmin() {
  switch request.Action {
  case ActionUpload:
   return OpSetDecided, nil
  case ActionEditCompany:
   return OpEditCompany, nil
  case ActionApprove:
   if display != domain.DisplayPending {
    return 0, ErrLogoNotPending
   }
   if company.Pending.MediaId != request.ApproveId {
    return 0, ErrLogoStale
   }
   return OpApprove, nil
  case ActionDelete:
   switch {
   case company == nil:
    return 0, ErrLogoNotFound
   case display == domain.DisplayPending:
    return OpReject, nil
   case display == domain.DisplayDecided:
    return OpRemove, nil
   }
   return OpDeleteCompany, nil
  }
  return 0, ErrLogoInvalid
 }
 ownPending := display == domain.DisplayPending && company.Pending.SubmittedBy == caller.ID
 switch request.Action {
 case ActionUpload:
  switch {
  case display == domain.DisplayNew, ownPending:
   return OpSuggest, nil
  case display == domain.DisplayPending:
   return 0, ErrLogoAwaitingReview
  }
 case ActionDelete:
  if ownPending {
   return OpWithdraw, nil
  }
  if company == nil {
   return 0, ErrLogoNotFound
  }
 }
 return 0, ErrLogoForbidden
}
```

* [ ] **Step 2: Full rule table test** (replace `TestDecideLogo_Slice3` with)

WHY: every row of DD-020 §2, for all three roles, in one table; it fails on any rule drift.

```go
func TestDecideLogo(t *testing.T) {
 superAdmin, submitter, other := logoUser(domain.RoleSuperAdmin), logoUser(domain.RoleUser), logoUser(domain.RoleAdmin)
 logo, reviewed := primitive.NewObjectID(), primitive.NewObjectID()
 none := &domain.Company{State: domain.LogoNone}
 pending := &domain.Company{State: domain.LogoPending, Pending: &domain.PendingLogo{MediaId: reviewed, SubmittedBy: submitter.ID}}
 decided := &domain.Company{State: domain.LogoDecided, MediaId: &logo}
 removed := &domain.Company{State: domain.LogoDecided}
 cases := []struct {
  name    string
  caller  *domain.User
  company *domain.Company
  request LogoRequest
  want    LogoOp
  wantErr error
 }{
  {"user suggests on unknown", submitter, nil, LogoRequest{Action: ActionUpload}, OpSuggest, nil},
  {"user suggests on none", submitter, none, LogoRequest{Action: ActionUpload}, OpSuggest, nil},
  {"submitter replaces own", submitter, pending, LogoRequest{Action: ActionUpload}, OpSuggest, nil},
  {"other hits pending", other, pending, LogoRequest{Action: ActionUpload}, 0, ErrLogoAwaitingReview},
  {"user on decided", submitter, decided, LogoRequest{Action: ActionUpload}, 0, ErrLogoForbidden},
  {"user on removed", submitter, removed, LogoRequest{Action: ActionUpload}, 0, ErrLogoForbidden},
  {"submitter withdraws", submitter, pending, LogoRequest{Action: ActionDelete}, OpWithdraw, nil},
  {"other cannot withdraw", other, pending, LogoRequest{Action: ActionDelete}, 0, ErrLogoForbidden},
  {"user cannot remove", submitter, decided, LogoRequest{Action: ActionDelete}, 0, ErrLogoForbidden},
  {"user cannot approve", submitter, pending, LogoRequest{Action: ActionApprove, ApproveId: reviewed}, 0, ErrLogoForbidden},
  {"user cannot edit", other, decided, LogoRequest{Action: ActionEditCompany}, 0, ErrLogoForbidden},
  {"super admin sets", superAdmin, decided, LogoRequest{Action: ActionUpload}, OpSetDecided, nil},
  {"super admin approves reviewed", superAdmin, pending, LogoRequest{Action: ActionApprove, ApproveId: reviewed}, OpApprove, nil},
  {"super admin approves stale", superAdmin, pending, LogoRequest{Action: ActionApprove, ApproveId: logo}, 0, ErrLogoStale},
  {"super admin approves non-pending", superAdmin, decided, LogoRequest{Action: ActionApprove, ApproveId: logo}, 0, ErrLogoNotPending},
  {"super admin rejects", superAdmin, pending, LogoRequest{Action: ActionDelete}, OpReject, nil},
  {"super admin removes", superAdmin, decided, LogoRequest{Action: ActionDelete}, OpRemove, nil},
  {"super admin deletes removed", superAdmin, removed, LogoRequest{Action: ActionDelete}, OpDeleteCompany, nil},
  {"delete unknown", superAdmin, nil, LogoRequest{Action: ActionDelete}, 0, ErrLogoNotFound},
 }
 for _, tc := range cases {
  op, err := decideLogo(tc.caller, tc.company, tc.request)
  if op != tc.want || !errors.Is(err, tc.wantErr) {
   t.Errorf("%s: got %v, %v; want %v, %v", tc.name, op, err, tc.want, tc.wantErr)
  }
 }
}

func TestMediaVisible(t *testing.T) {
 submitter, other, superAdmin := logoUser(domain.RoleUser), logoUser(domain.RoleUser), logoUser(domain.RoleSuperAdmin)
 logo, pendingId := primitive.NewObjectID(), primitive.NewObjectID()
 companies := []domain.Company{
  {State: domain.LogoDecided, MediaId: &logo},
  {State: domain.LogoPending, Pending: &domain.PendingLogo{MediaId: pendingId, SubmittedBy: submitter.ID}},
 }
 if !mediaVisible(companies, logo, other) {
  t.Error("a live logo must be visible to everyone")
 }
 if !mediaVisible(companies, pendingId, submitter) || !mediaVisible(companies, pendingId, superAdmin) {
  t.Error("a pending image must be visible to its submitter and the super admin")
 }
 if mediaVisible(companies, pendingId, other) {
  t.Error("a pending image must be hidden from other users")
 }
 if mediaVisible(nil, logo, superAdmin) {
  t.Error("an unreferenced image must be hidden")
 }
}
```

* [ ] **Step 3: Service — suggestions, approve, reject, withdraw**

WHY: users may only suggest for a symbol they hold (reusing `HoldingStore.ListByUser`); a user's first suggestion on an unknown symbol creates the company in Pending. A replaced own suggestion and a rejected/withdrawn one drop their now-unreferenced image.

In `Upload`, current:

```go
  switch op {
  case OpSetDecided:
   entry, err = s.setDecided(ctx, key, company, &mediaId, caller.ID, now)
   return err
  }
  return ErrLogoForbidden
```

Replacement:

```go
  switch op {
  case OpSetDecided:
   entry, err = s.setDecided(ctx, key, company, &mediaId, caller.ID, now)
   return err
  case OpSuggest:
   entry, err = s.suggest(ctx, key, company, domain.PendingLogo{MediaId: mediaId, SubmittedBy: caller.ID, SubmittedAt: now})
   return err
  }
  return ErrLogoForbidden
```

And before `normalized, err := NormalizeLogo(raw)` in `Upload` insert:

```go
 if op == OpSuggest {
  holds, err := s.holdsSymbol(ctx, caller.ID, key)
  if err != nil {
   return LogoEntry{}, err
  }
  if !holds {
   return LogoEntry{}, ErrLogoForbidden
  }
 }
```

In `Delete`, current:

```go
  case OpDeleteCompany:
```

Replacement:

```go
  case OpReject, OpWithdraw:
   var submittedBy *primitive.ObjectID
   if op == OpWithdraw {
    submittedBy = &caller.ID
   }
   before, err := s.companies.ClearPending(ctx, company.Id, submittedBy, s.now())
   if errors.Is(err, persistence.ErrNotFound) {
    return ErrLogoNotPending
   }
   if err != nil {
    return err
   }
   entry = LogoEntry{Display: domain.DisplayNew}
   return s.dropUnreferenced(ctx, droppedMedia(before, nil))
  case OpDeleteCompany:
```

Append:

```go
// holdsSymbol reports whether userId holds symbol (any exchange case).
func (s *LogoService) holdsSymbol(ctx context.Context, userId primitive.ObjectID, symbol string) (bool, error) {
 held, err := s.holdings.ListByUser(ctx, userId)
 if err != nil {
  return false, err
 }
 for _, holding := range held {
  if domain.NormalizeSymbol(holding.Symbol) == symbol {
   return true, nil
  }
 }
 return false, nil
}

// suggest records pending as key's suggestion, creating the company when
// the symbol is unknown; a replaced own suggestion drops its old image.
func (s *LogoService) suggest(ctx context.Context, key string, company *domain.Company, pending domain.PendingLogo) (LogoEntry, error) {
 if company == nil {
  created := domain.Company{Name: key, Symbols: []string{key}, State: domain.LogoPending, Pending: &pending,
   CreatedAt: pending.SubmittedAt, UpdatedAt: pending.SubmittedAt}
  if err := s.companies.Insert(ctx, &created); err != nil {
   if errors.Is(err, persistence.ErrDuplicate) {
    return LogoEntry{}, ErrLogoAwaitingReview
   }
   return LogoEntry{}, err
  }
  return entryFor(&created, pending.SubmittedBy), nil
 }
 before, err := s.companies.SetPending(ctx, company.Id, pending)
 if errors.Is(err, persistence.ErrNotFound) {
  return LogoEntry{}, ErrLogoAwaitingReview
 }
 if err != nil {
  return LogoEntry{}, err
 }
 if err := s.dropUnreferenced(ctx, droppedMedia(before, &pending.MediaId)); err != nil {
  return LogoEntry{}, err
 }
 after := before
 after.State, after.Pending = domain.LogoPending, &pending
 return entryFor(&after, pending.SubmittedBy), nil
}

// Approve makes the reviewed pending image symbol's live logo.
func (s *LogoService) Approve(ctx context.Context, caller *domain.User, symbol string, reviewedId primitive.ObjectID) (_ LogoEntry, retErr error) {
 ctx, span := tracer.Start(ctx, "LogoService.Approve")
 defer endSpan(span, &retErr)
 logger := s.log(ctx)
 key := domain.NormalizeSymbol(symbol)
 company, err := s.companyFor(ctx, key)
 if err != nil {
  return LogoEntry{}, err
 }
 if _, err := decideLogo(caller, company, LogoRequest{Action: ActionApprove, ApproveId: reviewedId}); err != nil {
  return LogoEntry{}, err
 }
 before, err := s.companies.Approve(ctx, company.Id, reviewedId, caller.ID, s.now())
 if errors.Is(err, persistence.ErrNotFound) {
  return LogoEntry{}, ErrLogoStale
 }
 if err != nil {
  return LogoEntry{}, err
 }
 logger.Info("logo approved", zap.String("symbol", key), zap.String("submitted_by", before.Pending.SubmittedBy.Hex()))
 after := before
 after.State, after.MediaId, after.Pending = domain.LogoDecided, &reviewedId, nil
 return entryFor(&after, caller.ID), nil
}
```

* [ ] **Step 4: Verify and commit**

```bash
cd backend && go test ./internal/services/ -run 'TestDecideLogo|TestMediaVisible|TestEntryFor|TestDroppedMedia' -v
git add backend/internal/services/logo_rules.go backend/internal/services/logo_rules_test.go backend/internal/services/logos.go
git commit -m "✨ Let users suggest logos for review"
```

Expected: `--- PASS: TestDecideLogo` (19 cases), `--- PASS: TestMediaVisible`, `ok`.

## Task 18: Spec, handlers, tests, PR

**Files:** Modify `backend/api/specs/portfolio-api.yaml`, generated files, `frontend/src/lib/api/schema.gen.ts`, `backend/internal/controllers/logos.go`, `logos_test.go`

* [ ] **Step 1: Schemas**

WHY: the super admin's Pending tab needs the suggestion; the approve call carries the reviewed id.

Current (`LogoCompany` properties end):

```yaml
        decided_at:
          type: string
          format: date-time
    LogoNewSymbol:
```

Replacement:

```yaml
        decided_at:
          type: string
          format: date-time
        pending:
          type: object
          required: [media_id, submitted_by, submitted_at]
          properties:
            media_id:
              type: string
            submitted_by:
              type: string
            submitted_at:
              type: string
              format: date-time
    LogoNewSymbol:
```

Current (`LogoUpdate`, after `image`):

```yaml
          description: PNG, JPEG or WebP, at most 2 MB
        name:
```

Replacement:

```yaml
          description: PNG, JPEG or WebP, at most 2 MB
        media_id:
          type: string
          description: Super admin; approve this pending image (the one reviewed)
        name:
```

Regenerate: `cd backend && go generate -tags tools ./... && cd ../frontend && npm run gen:api`.

* [ ] **Step 2: Handlers**

Current (`logoUpload`):

```go
 name     *string
 symbols  []string
}
```

Replacement:

```go
 name     *string
 symbols  []string
 approve  *string
}
```

Current (`readLogoUpload` switch):

```go
  case "name", "symbols":
```

Replacement:

```go
  case "name", "symbols", "media_id":
```

and inside that case, current:

```go
   if part.FormName() == "name" {
    upload.name = &text
   } else {
    upload.symbols = append(upload.symbols, text)
   }
```

Replacement:

```go
   switch part.FormName() {
   case "name":
    upload.name = &text
   case "media_id":
    upload.approve = &text
   default:
    upload.symbols = append(upload.symbols, text)
   }
```

WHY: Task 12's up-front check rejects a request with neither an image nor an edit as `400`, and the Pending tab's Approve sends only `media_id`. The check must count an approval as a valid request, or no suggestion can ever be approved.

In `PutLogo`, current (validation):

```go
 editing := upload.name != nil || upload.symbols != nil
 if err == nil && !upload.hasImage && !editing {
  err = services.ErrLogoInvalid
 }
```

Replacement:

```go
 editing := upload.name != nil || upload.symbols != nil
 if err == nil && !upload.hasImage && !editing && upload.approve == nil {
  err = services.ErrLogoInvalid
 }
```

In `PutLogo`, current (dispatch):

```go
 symbol := request.Symbol
 if editing {
```

Replacement:

```go
 symbol := request.Symbol
 if upload.approve != nil {
  if upload.hasImage {
   return h.putLogoError(ctx, services.ErrLogoInvalid)
  }
  reviewedId, err := primitive.ObjectIDFromHex(*upload.approve)
  if err != nil {
   return h.putLogoError(ctx, services.ErrLogoInvalid)
  }
  entry, err := h.logos.Approve(ctx, caller, symbol, reviewedId)
  if err != nil {
   return h.putLogoError(ctx, err)
  }
  return api.PutLogo200JSONResponse(logoEntryToAPI(entry)), nil
 }
 if editing {
```

In `logoCompanyToAPI`, current:

```go
 if company.MediaId != nil {
  out.MediaId = new(company.MediaId.Hex())
 }
 return out
```

Replacement:

```go
 if company.MediaId != nil {
  out.MediaId = new(company.MediaId.Hex())
 }
 if company.Pending != nil {
  out.Pending = &struct {
   MediaId     string    `json:"media_id"`
   SubmittedAt time.Time `json:"submitted_at"`
   SubmittedBy string    `json:"submitted_by"`
  }{MediaId: company.Pending.MediaId.Hex(), SubmittedAt: company.Pending.SubmittedAt, SubmittedBy: company.Pending.SubmittedBy.Hex()}
 }
 return out
```

(Use the generated type for `LogoCompany.Pending` if oapi-codegen names it, e.g. `api.LogoCompanyPending`; add `"time"` to the imports only if the anonymous struct is kept.)

`DeleteLogo`: add `ErrLogoNotPending` → `404` next to `ErrLogoNotFound`:

Current:

```go
 case errors.Is(err, services.ErrLogoNotFound):
```

Replacement:

```go
 case errors.Is(err, services.ErrLogoNotFound), errors.Is(err, services.ErrLogoNotPending):
```

* [ ] **Step 3: Handler test** (append)

WHY: the gates at the HTTP boundary: an approval-only request (just `media_id`) reaches `Approve` and succeeds, and a second user's suggestion on a pending company is `409`.

```go
func TestPutLogo_ApproveReviewedImage(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("approve-only request", func(mt *mtest.T) {
  reviewed := primitive.NewObjectID()
  company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "TCS.NS"},
   {Key: "symbols", Value: bson.A{"TCS.NS"}}, {Key: "state", Value: "pending"},
   {Key: "pending", Value: bson.D{{Key: "media_id", Value: reviewed}, {Key: "submitted_by", Value: primitive.NewObjectID()}}}}
  mt.AddMockResponses(
   mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company), // companyFor
   mtest.CreateSuccessResponse(bson.E{Key: "value", Value: company}),          // Approve findAndModify (before)
  )
  var body bytes.Buffer
  writer := multipart.NewWriter(&body)
  writer.WriteField("media_id", reviewed.Hex())
  writer.Close()
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipart.NewReader(&body, writer.Boundary())})
  if err != nil {
   t.Fatalf("PutLogo: %v", err)
  }
  ok200, ok := resp.(api.PutLogo200JSONResponse)
  if !ok || ok200.State != "decided" || ok200.MediaId == nil || *ok200.MediaId != reviewed.Hex() {
   t.Errorf("response = %#v, want 200 decided with the reviewed image", resp)
  }
 })
}
```

```go
func TestPutLogo_SecondSuggestion409(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
 mt.Run("someone else's pending", func(mt *mtest.T) {
  company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "TCS.NS"},
   {Key: "symbols", Value: bson.A{"TCS.NS"}}, {Key: "state", Value: "pending"},
   {Key: "pending", Value: bson.D{{Key: "media_id", Value: primitive.NewObjectID()}, {Key: "submitted_by", Value: primitive.NewObjectID()}}}}
  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  resp, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
  if err != nil {
   t.Fatalf("PutLogo: %v", err)
  }
  if _, ok := resp.(api.PutLogo409JSONResponse); !ok {
   t.Errorf("response = %T, want 409", resp)
  }
 })
}
```

Also update `TestPutLogo_UserForbidden` (slice 1): a user upload on an **unknown** symbol is now a suggestion, so make the company `decided` to keep asserting `403`:

Current:

```go
  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch))
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  resp, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
```

Replacement:

```go
  decided := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbols", Value: bson.A{"TCS.NS"}},
   {Key: "state", Value: "decided"}, {Key: "media_id", Value: primitive.NewObjectID()}}
  mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, decided))
  h := newIntegrationHandler(mt, &mockPriceFetcher{})
  resp, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
```

* [ ] **Step 4: Verify**

```bash
cd backend && go test ./internal/controllers/ -run 'TestPutLogo|TestListLogos' -v && go test ./...
```

Expected: all pass; full suite `ok`.

* [ ] **Step 5: Curl (PR body)**

```bash
# As a regular user holding TCS.NS (cookie jar /tmp/user.jar):
# Suggest → 200 {"state":"pending","mine":true,"media_id":"…"}
curl -s -b /tmp/user.jar -X PUT -H 'X-Requested-With: portfolio-dashboard' -F image=@logo.png http://localhost:8080/api/logos/TCS.NS
# A second user → 409 awaiting review; a symbol you don't hold → 403
# Another user's map has TCS.NS as {"state":"pending","mine":false} (no media_id); /api/media/<id> → 404 for them
# Super admin: pending tab → 200 {"companies":[{… "pending":{"media_id":"…"}}]}
curl -s -b /tmp/pd.jar 'http://localhost:8080/api/logos?state=pending'
# Approve the reviewed image → 200 {"state":"decided",…}; a stale media_id → 409
curl -s -b /tmp/pd.jar -X PUT -H 'X-Requested-With: portfolio-dashboard' -F media_id=<pending media_id> http://localhost:8080/api/logos/TCS.NS
# Reject (super admin) or withdraw (submitter) → 200 {"state":"new"}
curl -s -b /tmp/user.jar -X DELETE -H 'X-Requested-With: portfolio-dashboard' http://localhost:8080/api/logos/TCS.NS
```

* [ ] **Step 6: Commit, push, PR**

```bash
git add backend/api/specs/portfolio-api.yaml backend/api/models.gen.go backend/api/server.gen.go frontend/src/lib/api/schema.gen.ts \
  backend/internal/controllers/logos.go backend/internal/controllers/logos_test.go
git commit -m "✨ Review logo suggestions: approve, reject"
git push -u origin feat/pd-064-s5-suggestions
gh pr create --base feat/PD-064-company-logos --title "✨ PD-064 slice 5: Let users suggest a logo and the super admin review it" --body-file /tmp/pd-064-pr.md
```

PR body: What = users suggest one logo per undecided company (visible only to them), replace or withdraw it; the super admin approves the reviewed image or rejects. How to test = Step 5 + `go test ./...`. No regression = super-admin set / edit / remove / delete unchanged; decided logos still can't be touched by users.

---

## Slice 6 (FE): suggest from the Edit dialog, Pending tab

Branch: `git switch feat/PD-064-company-logos && git pull && git switch -c feat/pd-064-s6-suggest-ui`

## Task 19: `LogoField` in the Edit dialog

**Files:** Create `frontend/src/features/holdings/LogoField.tsx`, `frontend/src/features/holdings/LogoField.test.tsx`; Modify `frontend/src/features/holdings/AddEditModal.tsx`

* [ ] **Step 1: `LogoField`**

WHY: DD-020 §6.3. Optional and never prompts; it uploads on its own button so it never blocks or fails the holding Save. Its state comes from the shared map entry, so no extra endpoint.

```tsx
import { useRef, useState, type ChangeEvent } from 'react'
import { api, ApiError } from '../../lib/api/client'
import { useLogo, useLogoRefresh } from '../../lib/logos/LogoMapContext'
import { StockTile } from '../../components/StockIcon'

// LogoField is the Edit dialog's optional logo section (DD-020 §6.3): suggest
// a logo while the super admin has not decided; replace or withdraw your own.
export function LogoField({ symbol }: { symbol: string }) {
  const entry = useLogo(symbol)
  const refresh = useLogoRefresh()
  const fileInput = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  if (entry?.state === 'removed') return null

  const act = async (action: () => Promise<unknown>) => {
    setBusy(true)
    setError(null)
    try {
      await action()
      await refresh()
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : 'Could not save the logo')
    } finally {
      setBusy(false)
    }
  }

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const form = new FormData()
    form.append('image', file)
    void act(() => api.putLogo(symbol, form))
  }

  const mine = entry?.state === 'pending' && entry.mine
  let body
  if (!entry) {
    body = <>
      <p className="logo-field-note">Optional. Add this company's logo for everyone; the super admin reviews it first and until then only you see it. PNG, JPEG or WebP up to 2 MB.</p>
      <button type="button" className="btn" disabled={busy} onClick={() => fileInput.current?.click()}>Choose image…</button>
    </>
  } else if (mine) {
    body = <>
      <p className="logo-field-note"><b>Awaiting review.</b> Only you see this logo until the super admin approves it.</p>
      <button type="button" className="btn" disabled={busy} onClick={() => fileInput.current?.click()}>Replace…</button>
      <button type="button" className="btn" disabled={busy} onClick={() => void act(() => api.deleteLogo(symbol))}>Withdraw</button>
    </>
  } else if (entry.state === 'pending') {
    body = <p className="logo-field-note">A logo for this company is awaiting review.</p>
  } else {
    body = <p className="logo-field-note">Set by the super admin.</p>
  }

  return (
    <section aria-label="Logo" style={{ marginTop: 16, borderTop: '1px solid var(--border)', paddingTop: 12 }}>
      <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 8 }}>Logo</div>
      <div style={{ display: 'flex', gap: 12, alignItems: 'center', flexWrap: 'wrap' }}>
        <StockTile symbol={symbol} mediaId={entry?.media_id} />
        {body}
      </div>
      <input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={onFile} aria-label="Logo image" />
      {error && <div role="alert" style={{ color: 'var(--red)', fontSize: 12, marginTop: 8 }}>{error}</div>}
    </section>
  )
}
```

* [ ] **Step 2: Render it in the dialog**

WHY: only when editing an existing holding of the caller's own (PRD rule 7): not on add, not in act-as (`userId` set).

Current (import):

```tsx
import ClassificationReview from './ClassificationReview'
```

Replacement:

```tsx
import ClassificationReview from './ClassificationReview'
import { LogoField } from './LogoField'
```

Current:

```tsx
          {err && <div style={{ color: 'var(--red)', fontSize: 12, marginTop: 10 }}>{err}</div>}
```

Replacement:

```tsx
          {isEdit && !userId && holding?.symbol && <LogoField symbol={holding.symbol} />}

          {err && <div style={{ color: 'var(--red)', fontSize: 12, marginTop: 10 }}>{err}</div>}
```

* [ ] **Step 3: Tests**

```tsx
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { LogoEntry } from '../../lib/api/client'
import { LogoMapContext } from '../../lib/logos/LogoMapContext'
import { LogoField } from './LogoField'

const client = vi.hoisted(() => ({ putLogo: vi.fn(), deleteLogo: vi.fn() }))
vi.mock('../../lib/api/client', async importOriginal => ({
  ...(await importOriginal<typeof import('../../lib/api/client')>()),
  api: client,
}))

const refresh = vi.fn(async () => {})
const show = (logos: Record<string, LogoEntry>) =>
  render(<LogoMapContext.Provider value={{ logos, refresh }}><LogoField symbol="TCS.NS" /></LogoMapContext.Provider>)

beforeEach(() => vi.clearAllMocks())

describe('LogoField', () => {
  it('offers an optional upload when the company has no logo', () => {
    show({})
    expect(screen.getByRole('button', { name: 'Choose image…' })).toBeInTheDocument()
  })

  it('uploads the chosen image and refreshes the map', async () => {
    client.putLogo.mockResolvedValue({ state: 'pending', mine: true, media_id: 'p1' })
    show({})
    const file = new File(['png'], 'logo.png', { type: 'image/png' })
    fireEvent.change(screen.getByLabelText('Logo image'), { target: { files: [file] } })
    await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('TCS.NS', expect.any(FormData)))
    expect(refresh).toHaveBeenCalled()
  })

  it('lets the submitter replace or withdraw their pending logo', async () => {
    client.deleteLogo.mockResolvedValue({ state: 'new' })
    show({ 'TCS.NS': { state: 'pending', mine: true, media_id: 'p1' } })
    expect(screen.getByRole('button', { name: 'Replace…' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Withdraw' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('TCS.NS'))
  })

  it("tells others a logo is awaiting review and offers no upload", () => {
    show({ 'TCS.NS': { state: 'pending', mine: false } })
    expect(screen.getByText('A logo for this company is awaiting review.')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('renders nothing for a removed logo', () => {
    const { container } = show({ 'TCS.NS': { state: 'removed' } })
    expect(container).toBeEmptyDOMElement()
  })
})
```

* [ ] **Step 4: Stage** (commits with Task 21)

```bash
git add frontend/src/features/holdings/LogoField.tsx frontend/src/features/holdings/LogoField.test.tsx frontend/src/features/holdings/AddEditModal.tsx
```

## Task 20: Pending tab on the Logos page

**Files:** Modify `frontend/src/features/logos/LogosManager.tsx`, `frontend/src/features/logos/LogosManager.test.tsx`

* [ ] **Step 1: Tab and actions**

WHY: the review queue (DD-020 §6.4). Approve sends the `media_id` the super admin is looking at, so a swap during review fails with `409` and the tab reloads to show the new image.

Current:

```tsx
const TABS: Array<[LogoState, string]> = [['new', 'New'], ['decided', 'Decided'], ['removed', 'Removed']]
```

Replacement:

```tsx
const TABS: Array<[LogoState, string]> = [['new', 'New'], ['pending', 'Pending'], ['decided', 'Decided'], ['removed', 'Removed']]
```

Current (company row actions cell):

```tsx
                <td className="logos-actions">
                  <button type="button" className="ui2-btn btn" onClick={() => chooseImage(company.symbols[0])}>{tab === 'decided' ? 'Change logo' : 'Add logo'}</button>
```

Replacement:

```tsx
                <td className="logos-actions">
                  {tab === 'pending' && company.pending ? <>
                    <span className="logos-who">→ <StockTile symbol={company.symbols[0]} mediaId={company.pending.media_id} /></span>
                    <button type="button" className="ui2-btn btn" onClick={() => approve(company)}>Approve</button>
                    <button type="button" className="ui2-btn btn" onClick={() => chooseImage(company.symbols[0])}>Replace</button>
                    <button type="button" className="ui2-btn btn logos-danger" onClick={() => void run(() => api.deleteLogo(company.symbols[0]))}>Reject</button>
                  </> : <>
                  <button type="button" className="ui2-btn btn" onClick={() => chooseImage(company.symbols[0])}>{tab === 'decided' ? 'Change logo' : 'Add logo'}</button>
```

and close the fragment after the existing Delete/Remove button:

Current:

```tsx
                    {tab === 'decided' ? 'Remove logo' : confirmDeleteId === company.id ? 'Confirm delete' : 'Delete company'}
                  </button>
                </td>
```

Replacement:

```tsx
                    {tab === 'decided' ? 'Remove logo' : confirmDeleteId === company.id ? 'Confirm delete' : 'Delete company'}
                  </button>
                  </>}
                </td>
```

Add next to `remove`:

```tsx
  const approve = (company: LogoCompany) => {
    const form = new FormData()
    form.append('media_id', company.pending!.media_id)
    void run(() => api.putLogo(company.symbols[0], form))
  }
```

* [ ] **Step 2: Tests** (append to `LogosManager.test.tsx`)

Add to the `listLogoTab` mock map:

```tsx
    pending: { companies: [{ id: 'c3', name: 'TCS.NS', symbols: ['TCS.NS'], state: 'pending', pending: { media_id: 'p1', submitted_by: 'u1', submitted_at: '2026-12-17T00:00:00Z' } }] },
```

```tsx
  it('approves the pending image the super admin is looking at', async () => {
    client.putLogo.mockResolvedValue({ state: 'decided', media_id: 'p1' })
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Approve' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalled())
    expect((client.putLogo.mock.calls[0][1] as FormData).get('media_id')).toBe('p1')
  })

  it('rejects a suggestion with one DELETE', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('TCS.NS'))
  })
```

* [ ] **Step 3: Stage** (commits with Task 21)

```bash
git add frontend/src/features/logos/LogosManager.tsx frontend/src/features/logos/LogosManager.test.tsx
```

## Task 21: Verify, PR, merge the feature branch

* [ ] **Step 1: Verify**

```bash
cd frontend && npx vitest run src/features/holdings/ src/features/logos/ src/components/
npm run lint:changed -- origin/feat/PD-064-company-logos && npx tsc --noEmit && npm run build
```

Expected: `Test Files … passed`, 0 failed; lint, `tsc` and build exit 0.

* [ ] **Step 2: Commit, push, PR**

```bash
git commit -m "✨ Suggest logos from Edit; review Pending"
git push -u origin feat/pd-064-s6-suggest-ui
gh pr create --base feat/PD-064-company-logos --title "✨ PD-064 slice 6: Let users suggest a logo from the Edit dialog and the super admin review it" --body-file /tmp/pd-064-pr.md
```

PR body: What = optional logo section in the holding Edit dialog (both UIs); Pending tab with Approve / Replace / Reject. How to test = Task 22 scenarios 3–6; `npx vitest run src/features/holdings/LogoField.test.tsx src/features/logos/`. No regression = section hidden on add and act-as; Save unaffected by logo actions.

* [ ] **Step 3: After slice 6 merges, PR the feature branch to `main`**

```bash
git switch feat/PD-064-company-logos && git pull
gh pr create --base main --head feat/PD-064-company-logos --title "✨ PD-064: Show company logos on holdings, managed centrally by the super admin" --body-file /tmp/pd-064-pr.md
```

---

## Task 22: End-to-end verification

Run against the dev stack (`make dev-db`, `make backend`, `make frontend`) with the super admin and two regular users (A holds TCS.NS and GOLDBEES.NS; B holds GOLDBEES.NS). Check each in UI_2.0 **and** glass.

* [ ] **1. Letters by default.** No logos stored → Overview and Transactions show letter tiles in both UIs; glass shows the new tile left of each script name.
* [ ] **2. Super admin sets a logo.** Logos → New → `TCS.NS` → Upload logo. Expected: A's Overview shows the logo after a page change or tab focus; `TCS.NS` moves to Decided.
* [ ] **3. One company, two symbols.** Decided → Edit → symbols `JPL.NS, JPL.BO` → Save. Expected: both symbols render the same logo; linking `TCS.NS` (owned by another company) shows the `409` message.
* [ ] **4. Suggest.** A edits GOLDBEES.NS → Logo → Choose image. Expected: A sees "Awaiting review" and the logo on their tile; B's tile stays letters and B's Edit dialog says "A logo for this company is awaiting review."; B loading A's `/api/media/<id>` gets `404`.
* [ ] **5. Review.** Super admin → Pending → Approve. Expected: B sees the logo on next view. Repeat with a new suggestion, have A Replace it before the super admin clicks Approve on the old one → `409`, the tab reloads with A's new image. Reject → back to New; A can suggest again.
* [ ] **6. Remove locks.** Decided → Remove logo. Expected: letters for everyone; A's Edit dialog shows no logo section; Removed → Delete company (two clicks) → symbol back on New.
* [ ] **7. Act-as and add.** Admin act-as on A's holding Edit dialog shows no logo section; Add holding dialog shows none.
* [ ] **8. Uploads rejected.** An SVG → "image must be PNG, JPEG or WebP"; a 3 MB PNG → "larger than 2 MB".
* [ ] **9. Cleanup.** After Replace / Reject / Remove, `db.media.countDocuments()` equals the number of distinct images still referenced by `companies` (`media_id` + `pending.media_id`).

## Done

* [x] Docs PR merged; feature branch cut
* [x] Slice 1: store, upload pipeline, map + ETag, media
* [x] Slice 2: `StockIcon` in UI_2.0 and glass
* [x] Slice 3: company edit, stepped delete, tabs
* [x] Slice 4: Logos page
* [x] Slice 5: suggestions, approve, reject, withdraw
* [x] Slice 6: Edit dialog `LogoField`, Pending tab
* [x] Task 22 scenarios pass in both UIs (2026-12-18)
* [ ] Feature branch merged to `main`
* [ ] Prod deploy: indexes are created by `serve` on boot (`EnsureIndexes`); no migration needed

The numbered step checkboxes in the tasks above are the original implementation script and were not ticked one by one; this Done list is the completion record.

**Next:** auto-fetch (PRD-020 §8; adds the `auto` state below `pending`), the `/admin/*` vs role-in-service authz discussion, and review of the stale-approval 409 behaviour after merge. The act-as logo map shipped in #477 (`docs/cookbook/act-as-logo-refresh.md`).
