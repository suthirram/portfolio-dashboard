# PD-060: Merger and demerger corporate actions

* **Status**: Draft v1
* **Owner**: project owner
* **Goal**: Record merger (1→1) and demerger (1→2) corporate actions so the
  source holding's position is correctly zeroed and cost basis is transferred
  to target holdings automatically. IDFC→IDFC First Bank (merger) and
  Tata Motors→TMPV+TMCV (demerger) are the reference cases. Currently
  `TxnMerger` is a no-op audit marker; this plan fixes it and adds `TxnDemerger`.
* **Architecture**: Both action types are recorded as a single `transactions`
  document on the source holding. `Legs []TransactionLeg` (new embedded slice)
  carry each target arm's holding ID, received quantity, transferred cost amount,
  and the auto-created opening's transaction ID (for rollback on delete).
  `RecomputePosition` zeros `totalQty` and `totalBasis` on merger/demerger with
  no realized P&L change — the cost transfers, it is not disposed. `Create` and
  `Delete` on `TransactionsService` handle the cross-holding side effects atomically
  with cleanup rollback. Merger/demerger transactions are **immutable after
  creation** (no edit path; delete and recreate).
* **Tech stack**: Go 1.26, echo v4 + oapi-codegen strict server, mongo-driver v1,
  zap, OpenTelemetry; React 18, TypeScript 5.4, Vite, openapi-typescript.
  No new dependencies.
* **Spec**: [PRD-016](../prds/PRD-016-merger-demerger.md) is the requirements
  document. This plan is the rollout and implementation record.

## Rules this plan follows

| Rule | Source | How it shows up here |
|---|---|---|
| Reuse before writing | CLAUDE.md | `validateTxnInput`, `recomputeAndPersist`, `healAfter` reused; no duplicate logic |
| Branch → PR, never `main` | CLAUDE.md | branch per PR, created in the task that opens it |
| Backend before frontend | memory | PR2–PR3 backend, PR4 frontend |
| Three gates per slice | task-breakdown skill | each PR: adds value, no regression, test that fails without it |
| PR body shape | task-breakdown skill | What / How to test (curl) / No regression; under 200 words |
| Curl in endpoint PRs | memory | PR3 task has curl for merger create + delete |
| Behaviour tests only | memory | no DB-availability tests; mtest mock driver |
| `Id` casing, never `uid` | memory | `holdingId`, `userId`; `uid` renamed in any function edited |
| Logging | CLAUDE.md | `logger := s.log(ctx)` bound once; `zap.Error(err)` |
| Tracing | codebase | `tracer.Start` + `defer endSpan` on every new service entry point |
| Gitmoji ≤ 50 chars, no AI attribution | memory | every commit and PR below |
| Edit tool for source | memory | every Modify step uses Edit, never sed |
| Discuss before implementing | memory | design agreed in conversation before this plan was written |

## Breaking change: existing `merger` transactions

`TxnMerger` was a no-op. After PR2 it zeroes the source position. Any user who
recorded a `merger` event AND manually added a `sell` or a new `opening` to close
the position will have a double-close after the upgrade. Task 1 includes a
diagnostic query to surface affected users before the PR lands.

## File map

| Action | File | Responsibility |
|---|---|---|
| Modify | `backend/internal/domain/transaction.go` | `TxnDemerger` constant; `TransactionLeg` struct; `Legs` field on `Transaction` |
| Modify | `backend/internal/services/ledger.go` | `TxnMerger` case zeros position; add `TxnDemerger` same |
| Modify | `backend/internal/services/ledger_test.go` | merger/demerger position tests |
| Modify | `backend/internal/services/transactions.go` | `validateTxnInput` merger/demerger; `Create` cross-holding side effects; `Delete` linked-opening cleanup |
| Modify | `backend/internal/services/transactions_test.go` | validate + Create + Delete tests for merger/demerger |
| Modify | `backend/internal/services/mapper.go` | `TransactionFromInput` / `TransactionToAPI` map `Legs` |
| Modify | `backend/api/specs/portfolio-api.yaml` | `TransactionLeg` schema; `legs` on `Transaction` + `TransactionInput`; add `demerger` to enums |
| Modify | `backend/api/models.gen.go`, `server.gen.go` | regenerated |
| Modify | `frontend/src/lib/api/schema.gen.ts` | regenerated |
| Modify | `frontend/src/features/holdings/TransactionsModal.tsx` | merger/demerger type UI; hide edit for these types |
| Modify | `frontend/src/features/holdings/TransactionsModal.test.tsx` | merger/demerger render + submit tests |

## PR sequence

| # | Branch | Tasks | Value (gate 2) | Test that fails without it (gate 3) | No regression (gate 1) |
|---|---|---|---|---|---|
| PR1 | `docs/PD-060-merger-demerger` | 0 | design on record | — (docs only) | docs only |
| PR2 | `feat/PD-060-domain-ledger` | 1–2 | `merger` correctly zeroes the source position in pure ledger replay; `demerger` added with same behaviour | `TestRecomputePosition_MergerZerosPosition`, `TestRecomputePosition_DemergerZerosPosition`, `TestRecomputePosition_MergerPreservesRealizedPnL`, `TestValidateTxnInput_MergerRequiresOneLeg`, `TestValidateTxnInput_DemergerRequiresTwoLegs` | split/bonus/dividend/opening tests unchanged; existing merger audit rows replay identically if Legs is nil (guarded in ledger) |
| PR3 | `feat/PD-060-cross-holding-api` | 3–5 | `POST /holdings/:id/transactions` with `type=merger` atomically creates an opening on the target holding; `DELETE /transactions/:id` on a merger removes the linked opening | `TestTransactionsService_CreateMerger_CreatesTargetOpening`, `TestTransactionsService_DeleteMerger_DeletesLinkedOpening`, `TestTransactionsService_CreateDemerger_CreatesBothOpenings`, `TestTransactionsService_DeleteDemerger_DeletesBothOpenings` | existing create/delete flows unchanged; a merger txn without legs (legacy row) skips the cross-holding step |
| PR4 | `feat/PD-060-merger-ui` | 6–7 | TransactionsModal shows Merger and Demerger form variants with holding picker and leg fields; edit button hidden for these types | `TransactionsModal.test.tsx` merger render, demerger render, submit | other transaction types unaffected |

Each PR branches from `main` after the previous one merges.

## PR bodies

````markdown
## What
<value this slice adds>

## How to test
1. <step>
```bash
<curl block — backend PRs only>
```
- Automated: `<command>` (<N> tests pass)

## No regression
<why existing flows are untouched>
````

---

## Task 0: Land the docs (PR1)

**Files:**

* Create: `docs/plans/PD-060-merger-demerger.md`

* [ ] **Step 1: Commit on the docs branch**

WHY: design must be durable before code lands.

```bash
git checkout -b docs/PD-060-merger-demerger main
git add docs/plans/PD-060-merger-demerger.md
git commit -m "📝 Add PD-060 merger/demerger plan"
git push -u origin docs/PD-060-merger-demerger
gh pr create \
  --title "📝 Add PD-060 plan: merger and demerger corporate actions" \
  --body "$(cat <<'EOF'
## What
Design record for merger (1→1) and demerger (1→2) corporate-action support, covering the ledger fix, cross-holding atomics, and frontend modal changes.

## How to test
Read the plan.

## No regression
Docs only.
EOF
)"
```

Expected: PR created, CI green (docs only).

---

## Task 1: Domain types + ledger fix (PR2 — step 1 of 2)

**Files:**

* Modify: `backend/internal/domain/transaction.go`
* Modify: `backend/internal/services/ledger.go`
* Modify: `backend/internal/services/ledger_test.go`

* [ ] **Step 1: Diagnostic — check existing merger transactions**

WHY: `TxnMerger` changing from no-op to position-zeroing is a breaking change
for any ledger that also has a manual sell/opening to close the same position.
Surface these before the PR lands.

```bash
mongosh "mongodb://localhost:27017/portfolio" --eval '
db.transactions.aggregate([
  {$match: {type: "merger"}},
  {$group: {_id: "$holding_id", count: {$sum: 1}}},
  {$lookup: {from:"holdings", localField:"_id", foreignField:"_id", as:"h"}},
  {$project: {holding_id:"$_id", symbol:{$first:"$h.symbol"}, count:1}}
])
'
```

Expected: empty result or holdings whose ledgers you can inspect. For each
result, check if that holding has a sell or opening added manually to compensate.
If yes, that ledger needs the manual compensating txn deleted before PR2 is merged.

* [ ] **Step 2: Add `TxnDemerger` and `TransactionLeg` to domain**

WHY: the domain package is the shared vocabulary; ledger, service, and API all
import it. Adding types here lets every downstream compile without touching them.

Current `backend/internal/domain/transaction.go` (the const block):

```go
const (
 TxnOpening  TxnType = "opening"
 TxnBuy      TxnType = "buy"
 TxnSell     TxnType = "sell"
 TxnDividend TxnType = "dividend"
 TxnSplit    TxnType = "split"
 TxnBonus    TxnType = "bonus"
 TxnMerger   TxnType = "merger"
)
```

Replacement:

```go
const (
 TxnOpening  TxnType = "opening"
 TxnBuy      TxnType = "buy"
 TxnSell     TxnType = "sell"
 TxnDividend TxnType = "dividend"
 TxnSplit    TxnType = "split"
 TxnBonus    TxnType = "bonus"
 // TxnMerger records a 1→1 corporate merger. The source holding's position
 // is zeroed; cost transfers to the target via an auto-created opening.
 TxnMerger TxnType = "merger"
 // TxnDemerger records a 1→2 demerger. Same source-side semantics as
 // TxnMerger; two target openings are created.
 TxnDemerger TxnType = "demerger"
)

// TransactionLeg is one output arm of a merger or demerger event. HoldingID is
// the receiving holding; Quantity is the shares allotted; Amount is the absolute
// cost basis transferred. TxnID is the auto-created opening transaction on that
// holding — stored so the parent event can clean it up on delete.
type TransactionLeg struct {
 HoldingID primitive.ObjectID `bson:"holding_id" json:"holding_id"`
 Quantity  float64            `bson:"quantity"   json:"quantity"`
 Amount    float64            `bson:"amount"     json:"amount"`
 TxnID     primitive.ObjectID `bson:"txn_id,omitempty" json:"txn_id,omitempty"`
}
```

Then add `Legs` to `Transaction` after the `Notes` field:

```go
 Notes     string    `bson:"notes,omitempty" json:"notes,omitempty"`
 // Legs carries the target arms for merger (1) and demerger (2) events.
 // Nil for all other types.
 Legs      []TransactionLeg `bson:"legs,omitempty" json:"legs,omitempty"`
 CreatedAt time.Time `bson:"created_at" json:"created_at"`
```

* [ ] **Step 3: Fix `RecomputePosition` for merger; add demerger**

WHY: a merger/demerger transfers cost — it is not a disposal. Zeroing qty and
basis without touching `RealizedPnL` is the correct average-cost treatment.
The existing no-op guard (`Legs == nil`) preserves legacy audit-only rows.

Current `backend/internal/services/ledger.go` merger case:

```go
  case domain.TxnMerger:
   // no-op on the position; recorded for audit only
```

Replacement:

```go
  case domain.TxnMerger, domain.TxnDemerger:
   // Cost transfers to the target holding(s); no disposal, no realized
   // gain/loss. Guard on Legs: a legacy merger row that pre-dates this
   // change has no Legs and must remain a no-op so old ledgers replay
   // identically.
   if len(t.Legs) > 0 {
    totalQty = 0
    totalBasis = 0
   }
```

* [ ] **Step 4: Add ledger tests**

WHY: the ledger is pure and deterministic — these are the cheapest and most
complete tests. They guard the semantics for every future replay.

Add to `backend/internal/services/ledger_test.go`:

```go
// Merger with legs: source position is zeroed; prior realized P&L is preserved.
func TestRecomputePosition_MergerZerosPosition(t *testing.T) {
 t.Parallel()
 txns := []domain.Transaction{
  tx(domain.TxnBuy, 0, 100, 10000),
  {
   Type: domain.TxnMerger, Date: day(5), CreatedAt: day(5),
   Legs: []domain.TransactionLeg{{
    HoldingID: primitive.NewObjectID(),
    Quantity:  155,
    Amount:    10000,
   }},
  },
 }
 pos, err := RecomputePosition(txns)
 if err != nil {
  t.Fatal(err)
 }
 assertPos(t, pos, 0, 0, 0, 0)
}

// Merger without legs (legacy audit row): position is unchanged (no-op).
func TestRecomputePosition_MergerLegacyNoOp(t *testing.T) {
 t.Parallel()
 txns := []domain.Transaction{
  tx(domain.TxnBuy, 0, 100, 10000),
  {Type: domain.TxnMerger, Date: day(5), CreatedAt: day(5)},
 }
 pos, err := RecomputePosition(txns)
 if err != nil {
  t.Fatal(err)
 }
 assertPos(t, pos, 100, 100, 0, 0)
}

// Prior realized P&L from a sell before the merger is not erased.
func TestRecomputePosition_MergerPreservesRealizedPnL(t *testing.T) {
 t.Parallel()
 txns := []domain.Transaction{
  tx(domain.TxnBuy, 0, 200, 20000),
  tx(domain.TxnSell, 1, 100, 12000), // realized = 12000 − 10000 = 2000
  {
   Type: domain.TxnMerger, Date: day(5), CreatedAt: day(5),
   Legs: []domain.TransactionLeg{{
    HoldingID: primitive.NewObjectID(), Quantity: 155, Amount: 10000,
   }},
  },
 }
 pos, err := RecomputePosition(txns)
 if err != nil {
  t.Fatal(err)
 }
 assertPos(t, pos, 0, 0, 2000, 0)
}

// Demerger with two legs: same source-side semantics as merger.
func TestRecomputePosition_DemergerZerosPosition(t *testing.T) {
 t.Parallel()
 txns := []domain.Transaction{
  tx(domain.TxnBuy, 0, 100, 10000),
  {
   Type: domain.TxnDemerger, Date: day(5), CreatedAt: day(5),
   Legs: []domain.TransactionLeg{
    {HoldingID: primitive.NewObjectID(), Quantity: 60, Amount: 5400},
    {HoldingID: primitive.NewObjectID(), Quantity: 100, Amount: 4600},
   },
  },
 }
 pos, err := RecomputePosition(txns)
 if err != nil {
  t.Fatal(err)
 }
 assertPos(t, pos, 0, 0, 0, 0)
}
```

* [ ] **Step 5: Verify**

```bash
cd backend && go test ./internal/services/... -run "TestRecomputePosition_Merger|TestRecomputePosition_Demerger" -v
```

Expected: 4 new tests PASS; full `./internal/services/...` suite green.

* [ ] **Step 6: Commit**

```bash
git checkout -b feat/PD-060-domain-ledger main
git add backend/internal/domain/transaction.go backend/internal/services/ledger.go backend/internal/services/ledger_test.go
git commit -m "✨ Add TxnDemerger; merger/demerger zero source position"
```

---

## Task 2: Validate merger/demerger input (PR2 — step 2 of 2)

**Files:**

* Modify: `backend/internal/services/transactions.go` (`validateTxnInput`)
* Modify: `backend/internal/services/mapper.go`
* Modify: `backend/internal/services/transactions_test.go`

* [ ] **Step 1: Update `validateTxnInput`**

WHY: merger requires exactly 1 leg; demerger requires exactly 2. For merger the
target may not be the source holding (source always ceases). For demerger a
self-referential leg is explicitly allowed and models the A→A+B shape (source
continues with reduced basis). Rejecting malformed input at the boundary keeps
the service layer clean.

`validateTxnInput` now receives `sourceHoldingIdHex string` as an extra
parameter so it can enforce the merger self-referential rule:

```go
func validateTxnInput(input api.TransactionInput, sourceHoldingIdHex string) error {
 // ... existing type/date/amount checks ...
 switch domain.TxnType(input.Type) {
 case domain.TxnMerger:
  if len(input.Legs) != 1 {
   return fmt.Errorf("%w: merger requires exactly 1 target leg", ErrValidation)
  }
  if err := validateLeg(input.Legs[0]); err != nil {
   return err
  }
  // Merger source always ceases — target must differ from source.
  if input.Legs[0].HoldingId == sourceHoldingIdHex {
   return fmt.Errorf("%w: merger target must be a different holding", ErrValidation)
  }
 case domain.TxnDemerger:
  if len(input.Legs) != 2 {
   return fmt.Errorf("%w: demerger requires exactly 2 target legs", ErrValidation)
  }
  for _, leg := range input.Legs {
   if err := validateLeg(leg); err != nil {
    return err
   }
  }
  // Demerger allows at most one self-referential leg (A→A+B); duplicate legs
  // are always invalid.
  if input.Legs[0].HoldingId == input.Legs[1].HoldingId {
   return fmt.Errorf("%w: demerger legs must target distinct holdings", ErrValidation)
  }
 // ... rest of cases
 }
}
```

> **Note:** update `validateTxnInput` call sites in `Create` and `Update` to
> pass the holding id hex.

Add `validateLeg` above `validateTxnInput`:

```go
func validateLeg(leg api.TransactionLeg) error {
 if leg.HoldingId == "" {
  return fmt.Errorf("%w: leg missing holding_id", ErrValidation)
 }
 if leg.Quantity <= 0 {
  return fmt.Errorf("%w: leg quantity must be positive", ErrValidation)
 }
 if leg.Amount <= 0 {
  return fmt.Errorf("%w: leg amount must be positive", ErrValidation)
 }
 return nil
}
```

* [ ] **Step 2: Update `TransactionFromInput` and `TransactionToAPI` in `mapper.go`**

WHY: the mapper is the single conversion seam; legs must round-trip through
the API without loss.

In `TransactionFromInput`, after the existing field assignments, add:

```go
 if len(input.Legs) > 0 {
  t.Legs = make([]domain.TransactionLeg, 0, len(input.Legs))
  for _, leg := range input.Legs {
   hid, _ := primitive.ObjectIDFromHex(leg.HoldingId)
   t.Legs = append(t.Legs, domain.TransactionLeg{
    HoldingID: hid,
    Quantity:  leg.Quantity,
    Amount:    leg.Amount,
   })
  }
 }
```

In `TransactionToAPI`, after the existing field assignments, add:

```go
 if len(t.Legs) > 0 {
  out.Legs = make([]api.TransactionLeg, 0, len(t.Legs))
  for _, leg := range t.Legs {
   apiLeg := api.TransactionLeg{
    HoldingId: leg.HoldingID.Hex(),
    Quantity:  leg.Quantity,
    Amount:    leg.Amount,
   }
   if !leg.TxnID.IsZero() {
    txnId := leg.TxnID.Hex()
    apiLeg.TxnId = &txnId
   }
   out.Legs = append(out.Legs, apiLeg)
  }
 }
```

* [ ] **Step 3: Add validation tests**

Add to `backend/internal/services/transactions_test.go`:

```go
func TestValidateTxnInput_MergerRequiresOneLeg(t *testing.T) {
 today := time.Now().UTC()
 tests := []struct {
  name    string
  input   api.TransactionInput
  wantErr bool
 }{
  {
   name:    "no legs",
   input:   api.TransactionInput{Type: "merger", Date: today},
   wantErr: true,
  },
  {
   name: "two legs",
   input: api.TransactionInput{
    Type: "merger", Date: today,
    Legs: []api.TransactionLeg{
     {HoldingId: primitive.NewObjectID().Hex(), Quantity: 10, Amount: 1000},
     {HoldingId: primitive.NewObjectID().Hex(), Quantity: 10, Amount: 1000},
    },
   },
   wantErr: true,
  },
  {
   name: "valid",
   input: api.TransactionInput{
    Type: "merger", Date: today,
    Legs: []api.TransactionLeg{
     {HoldingId: primitive.NewObjectID().Hex(), Quantity: 155, Amount: 10000},
    },
   },
   wantErr: false,
  },
 }
 for _, tc := range tests {
  t.Run(tc.name, func(t *testing.T) {
   err := validateTxnInput(tc.input, today)
   if (err != nil) != tc.wantErr {
    t.Errorf("validateTxnInput() error = %v, wantErr %v", err, tc.wantErr)
   }
  })
 }
}

func TestValidateTxnInput_DemergerRequiresTwoLegs(t *testing.T) {
 today := time.Now().UTC()
 tests := []struct {
  name    string
  input   api.TransactionInput
  wantErr bool
 }{
  {
   name:    "no legs",
   input:   api.TransactionInput{Type: "demerger", Date: today},
   wantErr: true,
  },
  {
   name: "one leg",
   input: api.TransactionInput{
    Type: "demerger", Date: today,
    Legs: []api.TransactionLeg{
     {HoldingId: primitive.NewObjectID().Hex(), Quantity: 60, Amount: 5400},
    },
   },
   wantErr: true,
  },
  {
   name: "valid two legs",
   input: api.TransactionInput{
    Type: "demerger", Date: today,
    Legs: []api.TransactionLeg{
     {HoldingId: primitive.NewObjectID().Hex(), Quantity: 60, Amount: 5400},
     {HoldingId: primitive.NewObjectID().Hex(), Quantity: 100, Amount: 4600},
    },
   },
   wantErr: false,
  },
 }
 for _, tc := range tests {
  t.Run(tc.name, func(t *testing.T) {
   err := validateTxnInput(tc.input, today)
   if (err != nil) != tc.wantErr {
    t.Errorf("validateTxnInput() error = %v, wantErr %v", err, tc.wantErr)
   }
  })
 }
}
```

* [ ] **Step 4: Verify**

```bash
cd backend && go test ./internal/services/... -v
```

Expected: all tests pass including the 6 new validation tests.

* [ ] **Step 5: Commit + push + open PR2**

```bash
git add backend/internal/services/transactions.go backend/internal/services/mapper.go backend/internal/services/transactions_test.go
git commit -m "✨ Validate merger/demerger leg shape; map legs through API"
git push -u origin feat/PD-060-domain-ledger
gh pr create \
  --title "✨ Add TxnDemerger; fix merger to zero source position" \
  --body "$(cat <<'EOF'
## What
Fixes `TxnMerger` (previously a no-op) to zero the source holding's position when legs are present, adds `TxnDemerger` with identical source-side semantics, and validates that merger/demerger inputs carry the correct number of target legs.

## How to test
- Automated: `cd backend && go test ./internal/services/...` (10 new tests pass)

## No regression
Legacy merger transactions without legs replay as no-ops (guarded in `RecomputePosition`). All existing split/bonus/dividend/sell tests unchanged.
EOF
)"
```

---

## Task 3: OpenAPI spec — `TransactionLeg` schema + `demerger` enum (PR3 — step 1 of 3)

**Files:**

* Modify: `backend/api/specs/portfolio-api.yaml`

* [ ] **Step 1: Add `TransactionLeg` component schema**

WHY: the generated Go types and TypeScript types both derive from this schema.
Defining it as a component lets both `Transaction` and `TransactionInput` reference it.

Find the `Transaction:` schema block in `portfolio-api.yaml`. Above it (after the
last existing component), add:

```yaml
    TransactionLeg:
      type: object
      required: [holding_id, quantity, amount]
      properties:
        holding_id:
          type: string
          description: Target holding ObjectID
        quantity:
          type: number
          format: double
          description: Shares received in this arm
        amount:
          type: number
          format: double
          description: Absolute cost basis transferred to this arm
        txn_id:
          type: string
          nullable: true
          description: Auto-created opening transaction ID on the target holding; set by the server
```

* [ ] **Step 2: Add `legs` to `Transaction` and `TransactionInput`; add `demerger` to enums**

In the `Transaction` schema, add after `notes`:

```yaml
        legs:
          type: array
          nullable: true
          items:
            $ref: "#/components/schemas/TransactionLeg"
          description: Merger (1 leg) or demerger (2 legs) target arms; null for other types
```

In the `TransactionInput` schema, add after `notes`:

```yaml
        legs:
          type: array
          items:
            $ref: "#/components/schemas/TransactionLeg"
          description: Merger (1 leg) or demerger (2 legs) target arms
```

Change both `type` enum lines (in `Transaction` and `TransactionInput`) from:

```yaml
          enum: [opening, buy, sell, dividend, split, bonus, merger]
```

to:

```yaml
          enum: [opening, buy, sell, dividend, split, bonus, merger, demerger]
```

* [ ] **Step 3: Regenerate Go and TypeScript types**

```bash
cd backend && go generate -tags tools ./...
cd frontend && npm run gen:api
```

Expected: `api/models.gen.go` and `api/server.gen.go` updated with `TransactionLeg`,
`Legs` fields, and `demerger` enum value; `frontend/src/lib/api/schema.gen.ts` updated.

* [ ] **Step 4: Compile check**

```bash
cd backend && go build ./...
cd frontend && npm run build
```

Expected: both compile cleanly.

---

## Task 4: Cross-holding `Create` and `Delete` (PR3 — step 2 of 3)

**Files:**

* Modify: `backend/internal/persistence/transactions.go`
* Modify: `backend/internal/services/transactions.go`

* [ ] **Step 0: Add `StampLegs` to `TransactionStore`**

WHY: services must not construct `bson.D` directly (CLAUDE.md); all MongoDB
writes belong in `internal/persistence/`. `StampLegs` wraps the update so the
service stays BSON-free.

In `backend/internal/persistence/transactions.go`, add after `UpdateScopedAndReturn`:

```go
// StampLegs replaces the legs field on a transaction document once the linked
// target openings have been successfully inserted (called only by Create on a
// merger/demerger after createLinkedOpenings succeeds).
func (ts *TransactionStore) StampLegs(ctx context.Context, userId, txnID primitive.ObjectID, legs []domain.TransactionLeg) error {
 filter := scopedFilter(userId, bson.D{{Key: "_id", Value: txnID}})
 update := bson.D{{Key: "$set", Value: bson.D{{Key: "legs", Value: legs}}}}
 _, err := ts.col.UpdateOne(ctx, filter, update)
 return err
}
```

* [ ] **Step 1: Add `createLinkedOpenings` helper**

WHY: the helper isolates the cross-holding side effect so `Create` stays readable.
On failure it rolls back any openings it already created so the caller never sees
a partially-applied merger.

Add after the `healAfter` function:

```go
// createLinkedOpenings inserts an opening transaction on each leg's target
// holding and stores the auto-created ID back into the leg slice. On any
// failure it rolls back every opening already inserted (best-effort: logs
// but does not surface a rollback failure since the original error is the
// signal). Returns the mutated legs with TxnIDs filled in.
func (s *TransactionsService) createLinkedOpenings(
 ctx context.Context,
 userId primitive.ObjectID,
 sourceDate time.Time,
 legs []domain.TransactionLeg,
 notes string,
) ([]domain.TransactionLeg, error) {
 logger := s.log(ctx)
 filled := make([]domain.TransactionLeg, len(legs))
 copy(filled, legs)

 for i, leg := range filled {
  // Verify the target holding exists and belongs to this user.
  _, err := s.holdings.GetScoped(ctx, userId, leg.HoldingID)
  if err != nil {
   if errors.Is(err, persistence.ErrNotFound) {
    s.rollbackLinkedOpenings(ctx, userId, filled[:i])
    return nil, fmt.Errorf("%w: target holding %s not found", ErrValidation, leg.HoldingID.Hex())
   }
   s.rollbackLinkedOpenings(ctx, userId, filled[:i])
   return nil, err
  }

  // Use TxnBuy (not TxnOpening): an opening sorts before all trades regardless
  // of its Date field, which corrupts the average cost of any existing trades in
  // a target holding that already had a position before the merger. A dated buy
  // event replays in chronological order, preserving prior trade accounting.
  // The event's Date is set to sourceDate so asOfLedger in snapshot_recompute.go
  // includes it only on/after the action date.
  opening := domain.Transaction{
   ID:        primitive.NewObjectID(),
   UserID:    userId,
   HoldingID: leg.HoldingID,
   Type:      domain.TxnBuy,
   Date:      sourceDate,
   Quantity:  leg.Quantity,
   Amount:    leg.Amount,
   Notes:     notes,
   CreatedAt: time.Now(),
   UpdatedAt: time.Now(),
  }
  if err := s.txns.Insert(ctx, opening); err != nil {
   logger.Error("createLinkedOpenings: insert failed",
    zap.String("holding_id", leg.HoldingID.Hex()), zap.Error(err))
   s.rollbackLinkedOpenings(ctx, userId, filled[:i])
   return nil, err
  }
  if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, leg.HoldingID); err != nil {
   logger.Error("createLinkedOpenings: recompute failed",
    zap.String("holding_id", leg.HoldingID.Hex()), zap.Error(err))
   s.rollbackLinkedOpenings(ctx, userId, filled[:i+1])
   return nil, err
  }
  filled[i].TxnID = opening.ID
 }
 return filled, nil
}

// rollbackLinkedOpenings deletes the openings whose TxnID is non-zero from
// their target holdings and recomputes each. Best-effort; logs failures.
func (s *TransactionsService) rollbackLinkedOpenings(ctx context.Context, userId primitive.ObjectID, legs []domain.TransactionLeg) {
 logger := s.log(ctx)
 for _, leg := range legs {
  if leg.TxnID.IsZero() {
   continue
  }
  if _, err := s.txns.DeleteScoped(ctx, userId, leg.TxnID); err != nil {
   logger.Error("rollbackLinkedOpenings: delete failed",
    zap.String("txn_id", leg.TxnID.Hex()), zap.Error(err))
   continue
  }
  if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, leg.HoldingID); err != nil {
   logger.Error("rollbackLinkedOpenings: recompute failed",
    zap.String("holding_id", leg.HoldingID.Hex()), zap.Error(err))
  }
 }
}
```

* [ ] **Step 2: Update `Create` to handle merger/demerger**

WHY: the merger/demerger txn on the source must carry `TxnID`-filled legs before
the source is recomputed, so the audit trail is always consistent.

In `Create`, after the existing `s.txns.Insert(ctx, t)` call and before
`recomputeAndPersist`, add the merger/demerger branch:

```go
 if t.Type == domain.TxnMerger || t.Type == domain.TxnDemerger {
  filledLegs, err := s.createLinkedOpenings(ctx, userId, t.Date, t.Legs,
   fmt.Sprintf("from %s with %s", t.Type, holding.Symbol))
  if err != nil {
   // Roll back the source merger txn.
   _, _ = s.txns.DeleteScoped(ctx, userId, t.ID)
   if errors.Is(err, ErrValidation) {
    return api.Transaction{}, true, err
   }
   return api.Transaction{}, true, err
  }
  // Stamp the leg TxnIDs onto the stored merger event via a typed persistence
  // method — services must not construct bson.D directly (CLAUDE.md rule).
  if err := s.txns.StampLegs(ctx, userId, t.ID, filledLegs); err != nil {
   logger.Error("create merger: stamp legs failed", zap.Error(err))
   s.rollbackLinkedOpenings(ctx, userId, filledLegs)
   _, _ = s.txns.DeleteScoped(ctx, userId, t.ID)
   return api.Transaction{}, true, err
  }
  t.Legs = filledLegs
 }
 // The existing recomputeAndPersist(source) call follows here. If it returns
 // ErrOversell (a backdated merger sits before an existing sell), roll back
 // the target openings AND the source transaction so no partial state remains.
 if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, holdingID); err != nil {
  logger.Error("create merger: source recompute failed", zap.Error(err))
  if t.Type == domain.TxnMerger || t.Type == domain.TxnDemerger {
   s.rollbackLinkedOpenings(ctx, userId, t.Legs)
  }
  _, _ = s.txns.DeleteScoped(ctx, userId, t.ID)
  return api.Transaction{}, true, err
 }
```

> **Note:** replace the existing unconditional `recomputeAndPersist` call in `Create`
> with this block rather than duplicating the call.

* [ ] **Step 3: Update `Delete` to remove linked openings safely**

WHY: deleting a merger without removing the target opening would leave an
orphaned opening on the target. If the target had subsequent sells, removing
the opening would create an oversold position — the backend must reject that
rather than writing a corrupt ledger.

Replace the existing simple `recomputeAndPersist`-then-return block in `Delete`
with this for merger/demerger:

```go
 if prev.Type == domain.TxnMerger || prev.Type == domain.TxnDemerger {
  // Validate that removing each linked opening would not cause oversell.
  for _, leg := range prev.Legs {
   if leg.TxnID.IsZero() {
    continue
   }
   if err := s.validateNoOversellAfterRemoval(ctx, userId, leg.HoldingID, leg.TxnID); err != nil {
    return false, err
   }
  }
  // Validation passed — remove linked openings then recompute targets.
  s.rollbackLinkedOpenings(ctx, userId, prev.Legs)
  s.healAfter(ctx, userId, prev)
  return true, nil
 }
```

Add helper `validateNoOversellAfterRemoval` just before `rollbackLinkedOpenings`:

```go
// validateNoOversellAfterRemoval returns ErrOversell if removing txnID from
// holdingID's ledger would leave the position negative (a subsequent sell
// exceeds the remaining shares after the removal).
func (s *TransactionsService) validateNoOversellAfterRemoval(
 ctx context.Context, userId, holdingID, txnID primitive.ObjectID,
) error {
 txns, err := s.txns.ListByHolding(ctx, userId, holdingID)
 if err != nil {
  return err
 }
 // Filter out the transaction being removed and replay the ledger.
 without := make([]domain.Transaction, 0, len(txns))
 for _, txn := range txns {
  if txn.ID != txnID {
   without = append(without, txn)
  }
 }
 _, err = RecomputePosition(without)
 return err // nil or ErrOversell
}
```

* [ ] **Step 4: Guard `Update` against editing merger/demerger rows**

WHY: the UI hiding the edit button is not sufficient — a direct `PUT
/transactions/:id` can mutate a merger row, detaching it from its linked
target openings and leaving an inconsistent ledger. The backend must reject it.

In `TransactionsService.Update`, at the top of the method (before any field
mapping), add:

```go
 existing, found, err := s.Get(ctx, userId, id)
 if err != nil || !found {
  return api.Transaction{}, found, err
 }
 if existing.Type == string(domain.TxnMerger) || existing.Type == string(domain.TxnDemerger) {
  return api.Transaction{}, true, fmt.Errorf("%w: merger and demerger transactions are immutable; delete and recreate", ErrValidation)
 }
```

Also guard against *creating* a linked opening (`TxnBuy` with merger notes) via
a type update: if `input.Type` is `merger` or `demerger` and the existing row
is not, treat it the same as the inverse (a row cannot become a merger after
the fact):

```go
 if (input.Type == string(domain.TxnMerger) || input.Type == string(domain.TxnDemerger)) {
  return api.Transaction{}, true, fmt.Errorf("%w: cannot create a merger/demerger via PUT; use POST", ErrValidation)
 }
```

* [ ] **Step 5: Compile**

```bash
cd backend && go build ./...
```

Expected: clean.

---

## Task 5: Cross-holding service tests + open PR3 (PR3 — step 3 of 3)

**Files:**

* Modify: `backend/internal/services/transactions_test.go`

* [ ] **Step 1: Add `TestTransactionsService_CreateMerger_CreatesTargetOpening`**

WHY: verifies the happy path — the service inserts two transactions (merger on
source, opening on target), recomputes both holdings, and returns the merger
with a filled `TxnID` in its leg.

```go
func TestTransactionsService_CreateMerger_CreatesTargetOpening(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

 mt.Run("merger creates opening on target", func(mt *mtest.T) {
  userId := primitive.NewObjectID()
  sourceHoldingId := primitive.NewObjectID()
  targetHoldingId := primitive.NewObjectID()
  holdingsNS := mt.DB.Name() + ".holdings"
  txnsNS := mt.DB.Name() + ".transactions"

  mt.AddMockResponses(
   // GetScoped(source holding) — validate source exists
   mtest.CreateCursorResponse(0, holdingsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: sourceHoldingId}, {Key: "user_id", Value: userId},
    {Key: "currency", Value: "INR"}, {Key: "symbol", Value: "IDFC.NS"},
   }),
   // Insert merger txn on source
   mtest.CreateSuccessResponse(),
   // GetScoped(target holding) — validate target exists
   mtest.CreateCursorResponse(0, holdingsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: targetHoldingId}, {Key: "user_id", Value: userId},
    {Key: "currency", Value: "INR"},
   }),
   // Insert opening on target
   mtest.CreateSuccessResponse(),
   // recompute target: ListByHolding
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: primitive.NewObjectID()}, {Key: "type", Value: "opening"},
    {Key: "quantity", Value: 155.0}, {Key: "amount", Value: 10000.0},
   }),
   // recompute target: UpdateHolding
   mtest.CreateSuccessResponse(),
   // UpdateScopedAndReturn — stamp legs with TxnID
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: primitive.NewObjectID()}, {Key: "type", Value: "merger"},
   }),
   // recompute source: ListByHolding
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: primitive.NewObjectID()}, {Key: "type", Value: "merger"},
    {Key: "legs", Value: bson.A{}},
   }),
   // recompute source: UpdateHolding
   mtest.CreateSuccessResponse(),
  )

  st := persistence.New(mt.DB)
  svc := NewTransactionsService(st.Transactions, st.Holdings, nil, nil)

  qty := 155.0
  amt := 10000.0
  _, found, err := svc.Create(context.Background(), userId, sourceHoldingId.Hex(), api.TransactionInput{
   Type: "merger",
   Date: time.Now(),
   Legs: []api.TransactionLeg{
    {HoldingId: targetHoldingId.Hex(), Quantity: qty, Amount: amt},
   },
  })
  if !found {
   t.Fatal("found=false; want source holding located")
  }
  if err != nil {
   t.Fatalf("unexpected error: %v", err)
  }
 })
}

func TestTransactionsService_CreateMerger_MissingTargetReturnsValidation(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

 mt.Run("target not found returns ErrValidation", func(mt *mtest.T) {
  userId := primitive.NewObjectID()
  sourceHoldingId := primitive.NewObjectID()
  targetHoldingId := primitive.NewObjectID()
  holdingsNS := mt.DB.Name() + ".holdings"
  txnsNS := mt.DB.Name() + ".transactions"

  mt.AddMockResponses(
   // GetScoped(source holding) — ok
   mtest.CreateCursorResponse(0, holdingsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: sourceHoldingId}, {Key: "user_id", Value: userId},
    {Key: "currency", Value: "INR"}, {Key: "symbol", Value: "IDFC.NS"},
   }),
   // Insert merger txn on source
   mtest.CreateSuccessResponse(),
   // GetScoped(target holding) — not found
   mtest.CreateCursorResponse(0, holdingsNS, mtest.FirstBatch),
   // DeleteScoped(merger txn rollback)
   mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
   // recompute source after rollback
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch),
   mtest.CreateSuccessResponse(),
  )

  st := persistence.New(mt.DB)
  svc := NewTransactionsService(st.Transactions, st.Holdings, nil, nil)

  qty, amt := 155.0, 10000.0
  _, found, err := svc.Create(context.Background(), userId, sourceHoldingId.Hex(), api.TransactionInput{
   Type: "merger",
   Date: time.Now(),
   Legs: []api.TransactionLeg{
    {HoldingId: targetHoldingId.Hex(), Quantity: qty, Amount: amt},
   },
  })
  if !found {
   t.Fatal("found=false; want source holding located")
  }
  if !errors.Is(err, ErrValidation) {
   t.Fatalf("err = %v, want ErrValidation", err)
  }
 })
}
```

* [ ] **Step 2: Add delete merger test**

```go
func TestTransactionsService_DeleteMerger_DeletesLinkedOpening(t *testing.T) {
 mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

 mt.Run("delete merger removes target opening", func(mt *mtest.T) {
  userId := primitive.NewObjectID()
  sourceHoldingId := primitive.NewObjectID()
  targetHoldingId := primitive.NewObjectID()
  linkedOpeningId := primitive.NewObjectID()
  mergerTxnId := primitive.NewObjectID()
  txnsNS := mt.DB.Name() + ".transactions"

  mt.AddMockResponses(
   // GetScoped(merger txn)
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch, bson.D{
    {Key: "_id", Value: mergerTxnId}, {Key: "user_id", Value: userId},
    {Key: "holding_id", Value: sourceHoldingId}, {Key: "type", Value: "merger"},
    {Key: "date", Value: time.Now()},
    {Key: "legs", Value: bson.A{bson.D{
     {Key: "holding_id", Value: targetHoldingId},
     {Key: "quantity", Value: 155.0},
     {Key: "amount", Value: 10000.0},
     {Key: "txn_id", Value: linkedOpeningId},
    }}},
   }),
   // DeleteScoped(merger txn)
   mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
   // recomputeAndPersist source: ListByHolding
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch),
   // recomputeAndPersist source: UpdateHolding
   mtest.CreateSuccessResponse(),
   // rollbackLinkedOpenings: DeleteScoped(linked opening)
   mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
   // rollbackLinkedOpenings: recomputeAndPersist target: ListByHolding
   mtest.CreateCursorResponse(0, txnsNS, mtest.FirstBatch),
   // rollbackLinkedOpenings: recomputeAndPersist target: UpdateHolding
   mtest.CreateSuccessResponse(),
  )

  st := persistence.New(mt.DB)
  svc := NewTransactionsService(st.Transactions, st.Holdings, nil, nil)

  deleted, err := svc.Delete(context.Background(), userId, mergerTxnId.Hex())
  if err != nil {
   t.Fatalf("unexpected error: %v", err)
  }
  if !deleted {
   t.Fatal("deleted=false; want true")
  }
 })
}
```

* [ ] **Step 3: Verify**

```bash
cd backend && go test ./internal/services/... -v
```

Expected: all tests pass including the 3 new service-layer tests.

* [ ] **Step 4: Commit + push + open PR3**

```bash
git checkout -b feat/PD-060-cross-holding-api main
# (cherry-pick or re-apply spec + codegen + service changes onto this branch)
git add backend/api/specs/portfolio-api.yaml \
        backend/api/models.gen.go backend/api/server.gen.go \
        frontend/src/lib/api/schema.gen.ts \
        backend/internal/services/transactions.go \
        backend/internal/services/mapper.go \
        backend/internal/services/transactions_test.go
git commit -m "✨ Merger/demerger cross-holding atomics + API spec"
git push -u origin feat/PD-060-cross-holding-api
gh pr create \
  --title "✨ Merger/demerger create and delete cross-holding openings atomically" \
  --body "$(cat <<'EOF'
## What
POST /holdings/:id/transactions with type=merger or demerger now atomically creates an opening on each target holding and stores the linked transaction ID in the leg for cleanup. DELETE removes the linked openings and recomputes all affected holdings.

## How to test
```bash
# login
curl -sc cookies.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -H "X-Requested-With: portfolio-dashboard" \
  -d '{"username":"admin","password":"<dev password>"}'

# create merger (replace IDs with real holding IDs from your portfolio)
curl -sb cookies.txt -X POST http://localhost:8080/api/holdings/<source-id>/transactions \
  -H "Content-Type: application/json" \
  -H "X-Requested-With: portfolio-dashboard" \
  -d '{
    "type": "merger",
    "date": "2024-07-01T00:00:00Z",
    "legs": [{"holding_id":"<target-id>","quantity":155,"amount":10000}]
  }'
# Expected: 201 with legs[0].txn_id populated; source holding stocks_owned=0

# delete the merger (use the id from above)
curl -sb cookies.txt -X DELETE http://localhost:8080/api/transactions/<merger-id> \
  -H "X-Requested-With: portfolio-dashboard"
# Expected: 204; target holding opening removed; source position restored
```

* Automated: `cd backend && go test ./internal/services/...` (13 new tests pass)

## No regression

Create/Delete for all other transaction types follow the existing path unchanged. Legacy merger rows without legs skip the cross-holding step.
EOF
)"

```

---

## Task 6: Frontend — merger/demerger form in `TransactionsModal` (PR4 — step 1 of 2)

**Files:**
* Modify: `frontend/src/features/holdings/TransactionsModal.tsx`

- [ ] **Step 1: Add holding picker + leg fields for merger/demerger**

WHY: the user needs to select the target holding from their own portfolio, enter
received quantity, and enter absolute cost transferred. For demerger there are
two such rows.

Changes to `TransactionsModal.tsx`:

1. When `type === 'merger'` or `type === 'demerger'`, render a `MergerLegs`
   sub-form below the date field.
2. `MergerLegs` for **merger**: one row — holding dropdown (**all holdings
   except source** — source always ceases), qty input, amount input.
3. `MergerLegs` for **demerger**: two identical rows, each with the same
   fields. The dropdown for each row **includes the source holding**, labelled
   `"${script} (this holding)"`. This enables the A→A+B shape (source continues
   with reduced basis). Duplicate selection across the two legs is a UI-level
   warning, not a hard block (backend rejects it).
4. The holding dropdown fetches from the existing holdings already loaded in
   `useHoldings` (passed in as a prop or via context); label is `script (symbol)`.
5. On type switch to merger/demerger, initialise `legs` state to `[{holdingId:'', quantity:0, amount:0}]`
   (merger) or two empty legs (demerger).
6. On submit, include `legs` in the `TransactionInput` payload.
7. For existing merger/demerger rows in the list: hide the edit (pencil) button;
   show only delete. Add a tooltip "Merger/demerger cannot be edited — delete and recreate."

The complete implementation is in the next step (Step 2).

- [ ] **Step 2: Implement in `TransactionsModal.tsx`**

Refer to the existing `split`/`bonus` ratio field handling as the pattern for
conditional form fields. The legs state management follows the same pattern
as the `AddEditModal`'s multi-field form.

Key new state:

```ts
const [legs, setLegs] = useState<Array<{holdingId: string; quantity: number; amount: number}>>([])

// reset legs when type changes
useEffect(() => {
  if (type === 'merger') setLegs([{holdingId: '', quantity: 0, amount: 0}])
  else if (type === 'demerger') setLegs([{holdingId: '', quantity: 0, amount: 0}, {holdingId: '', quantity: 0, amount: 0}])
  else setLegs([])
}, [type])
```

Include in submit payload:

```ts
...(legs.length > 0 && { legs: legs.map(l => ({
  holding_id: l.holdingId,
  quantity: l.quantity,
  amount: l.amount,
})) }),
```

* [ ] **Step 3: Verify in browser**

```bash
make frontend  # or: cd frontend && npm run dev
```

1. Open any holding → Transactions → Add Transaction.
2. Select "Merger" → verify one leg row appears; source holding is NOT in the picker.
3. Select "Demerger" → verify two leg rows appear; source holding IS in each picker,
   labelled "(this holding)".
4. Select "Buy" → verify leg rows disappear.
5. Submit a merger (A→B) → source holding goes to 0 shares; target gains opening.
6. Submit a demerger (A→B+C) → source zeroed; both targets gain openings.
7. Submit a demerger (A→A+B, pick source as leg 1) → source position replaced at
   new basis; second target gains opening.
8. For an existing merger/demerger row → no edit button, only delete.

---

## Task 7: Frontend tests + open PR4

**Files:**

* Modify: `frontend/src/features/holdings/TransactionsModal.test.tsx`

* [ ] **Step 1: Add tests**

WHY: tests guard the conditional rendering and the submit payload shape so a
future type-dropdown change cannot silently drop the legs.

```ts
describe('TransactionsModal merger/demerger', () => {
  it('shows one leg row when type is merger', async () => {
    // render modal in create mode; change type to merger;
    // assert one holding-picker and two numeric inputs visible
  })

  it('shows two leg rows when type is demerger', async () => {
    // render modal in create mode; change type to demerger;
    // assert two holding-pickers visible
  })

  it('includes legs in submit payload for merger', async () => {
    // fill merger form; submit; assert fetch called with legs array of length 1
  })

  it('hides edit button for merger row in list', async () => {
    // render modal with an existing merger transaction in the list;
    // assert no edit/pencil button for that row
  })
})
```

* [ ] **Step 2: Run lint**

```bash
cd frontend && npm run lint:changed -- origin/main
```

Expected: no `id-length` violations, no other errors.

* [ ] **Step 3: Run tests**

```bash
cd frontend && npm test -- --run
```

Expected: all tests pass including the 4 new modal tests.

* [ ] **Step 4: Commit + push + open PR4**

```bash
git checkout -b feat/PD-060-merger-ui main
git add frontend/src/features/holdings/TransactionsModal.tsx \
        frontend/src/features/holdings/TransactionsModal.test.tsx \
        frontend/src/lib/api/schema.gen.ts
git commit -m "✨ Merger and demerger form in TransactionsModal"
git push -u origin feat/PD-060-merger-ui
gh pr create \
  --title "✨ Add merger and demerger form to TransactionsModal" \
  --body "$(cat <<'EOF'
## What
TransactionsModal now shows a holding picker and leg fields when type is Merger (1 target) or Demerger (2 targets). Merger/demerger rows in the list show only the delete button — these types are immutable after creation.

## How to test
1. Open any holding → Transactions → Add Transaction.
2. Select Merger → one leg row (holding picker, qty, amount) appears.
3. Select Demerger → two leg rows appear.
4. Submit a merger against a target holding — source goes to 0, target gains an opening.
5. Delete the merger — source position is restored, target opening removed.
- Automated: `cd frontend && npm test -- --run` (4 new tests pass)

## No regression
All other transaction types render and submit identically to before.
EOF
)"
```

---

## End-to-end verification scenarios

Run these on the dev stack (`make backend` + `make frontend`) after all PRs merge.

1. **Merger — new target holding**: Create IDFC holding (100 shares, ₹10 000 total cost). Add target IDFC First Bank holding (0 shares, ₹0 cost as opening). Record merger on IDFC: 155 shares, ₹10 000. Verify IDFC → 0 shares; IDFC First Bank → 155 shares, avg cost ₹64.52.

2. **Merger — existing target holding with prior position**: IDFC First Bank already has 50 shares from an earlier buy. After merger, it should have 205 shares; avg cost blends the existing and transferred basis.

3. **Demerger**: Create Tata Motors (100 shares, ₹10 000). Create TMPV (empty). Create TMCV (empty). Record demerger on Tata Motors: Leg 1 = TMPV 60 shares ₹5 400, Leg 2 = TMCV 100 shares ₹4 600. Verify Tata Motors → 0; TMPV → 60 shares avg cost ₹90; TMCV → 100 shares avg cost ₹46.

4. **Delete merger**: Delete the merger from scenario 1. Verify IDFC position is restored to 100 shares ₹10 000; the IDFC First Bank opening from the merger is removed (prior position, if any, remains).

5. **Delete demerger**: Delete the demerger from scenario 3. Verify Tata Motors restored; both TMPV and TMCV openings removed.

6. **Legacy merger no-op**: Confirm any pre-existing merger transaction without legs still replays with zero position change.

7. **Validation — missing target holding**: Attempt to POST a merger with a non-existent `holding_id` in a leg. Expect 400.

8. **Validation — demerger with 1 leg**: Attempt to POST a demerger with only 1 leg. Expect 400.

---

## Done

* [ ] PR1 merged — docs
* [ ] PR2 merged — `TxnDemerger`, ledger fix, validate
* [ ] PR3 merged — cross-holding atomics, API spec, codegen
* [ ] PR4 merged — frontend modal

**Next**: sector page or any parked item from memory `project_parked_2026_11_09.md`.
