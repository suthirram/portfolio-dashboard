# PRD-016: Merger and demerger corporate actions

* **Status**: Draft v1
* **Owner**: project owner
* **Type**: Product Requirements — the *what* and *why*. The *how* lives in
  [PD-060](../plans/PD-060-merger-demerger.md).
* **Builds on**: the per-holding transactions ledger (average cost,
  derive-from-ledger), [PRD-001](PRD-001-user-auth-and-multi-tenancy.md)
  multi-tenancy.

---

## 1. Problem

Indian market corporate actions regularly restructure share ownership in ways
the current ledger cannot model correctly:

**Merger (1 → 1):** Company A is absorbed into Company B. All A shareholders
receive B shares at a fixed swap ratio, and A ceases to trade. Example:
IDFC Ltd → IDFC First Bank (100 IDFC shares → 155 IDFC First Bank shares).
Currently `TxnMerger` is a no-op audit marker: the source holding retains its
old position and the target holding has no record of the transferred cost basis.

**Demerger (1 → 2):** A parent company splits off a subsidiary as a separately
listed entity. Shareholders receive shares in both companies. Example: Tata
Motors demerged into TMPV (passenger vehicles) and TMCV (commercial vehicles).
No `TxnDemerger` type exists; there is no way to record this in the ledger at
all.

In both cases the owner ends up with wrong unrealised P&L, wrong average costs,
wrong realized P&L history, and no audit trail of what happened.

---

## 2. Goals

1. **Merger**: record a merger event on the source holding that — when
   created — zeroes the source position and creates an opening entry on the
   target holding with the received quantity and transferred cost basis.
2. **Demerger**: record a demerger event on the source holding that — when
   created — zeroes the source position and creates an opening entry on each
   of the two target holdings, each with their respective quantities and
   split cost bases.
3. **Correct average-cost accounting**: the target's opening entry must be
   anchored to the action's date and must not corrupt the average cost of
   trades the owner placed *before* the action date in an existing holding.
4. **Atomic semantics**: the cross-holding side effects (insert target
   openings, recompute target positions) are rolled back on any failure;
   the source transaction is never left without its matching target openings.
5. **Immutability**: merger/demerger events cannot be edited (the linked
   openings would become inconsistent). Delete and recreate is the correction
   path. The backend enforces this — the UI hiding the edit button is not
   sufficient.
6. **Safe deletion**: deleting a merger/demerger that has had subsequent sells
   on the target must be rejected if those sells would leave the target
   oversold after the opening is removed. The user gets a clear error; no
   partial state is written.
7. **Audit trail**: each leg's auto-created opening stores the action type,
   source holding symbol, and action date in its `notes` field. The source
   event stores the `txn_id` of each linked opening for cleanup on delete.
8. **Admin act-as**: an admin acting as a user can record and delete
   merger/demerger events under the existing region-scope rules.

---

## 3. Non-goals (v1)

* **More than 2 targets**: demerger is capped at 2 legs; more complex
  decompositions are not in scope.
* **Merger from multiple sources**: the 1→1 model is sufficient for the
  reference cases.
* **Historical rewrite**: the action is recorded at a user-chosen date.
  The backend recomputes snapshots from that date forward via the existing
  `healSnapshots` path; no separate backfill tool is added.
* **Automatic corporate-action calendar**: the user enters actions manually.
* **Stock split / bonus**: already handled by `TxnSplit`/`TxnBonus`; no
  changes to those types.

---

## 4. User flow

### 4.1 Recording a merger

1. Owner opens Holdings → Transactions on the source holding (IDFC).
2. Selects type **Merger**, picks a date, picks the target holding from
   a dropdown (IDFC First Bank), enters received shares (155) and cost
   basis (the total amount allocated to the target).
3. Submits. Source position drops to 0. Target holding's ledger gains an
   opening entry for 155 shares. Both positions show the correct avg cost.

### 4.2 Recording a demerger

1. Same flow, type **Demerger**.
2. Two leg rows appear — each with its own holding picker, shares, and
   cost basis. Total cost basis across both legs should sum to the source's
   original cost (the app does not enforce this, but it is documented as the
   correct accounting approach).
3. Source position drops to 0. Both target holdings gain opening entries.

### 4.3 Deleting a corporate action

1. Owner clicks Delete on the merger/demerger row.
2. Backend checks every target holding for oversell: if the target has
   subsequent sells that would exceed the remaining position after removing
   the opening, the delete is rejected with a descriptive error.
3. If safe, source transaction is deleted, target openings are removed,
   all affected positions are recomputed.

---

## 5. Data model

A merger/demerger `transactions` document stores a `legs` array alongside
the standard fields:

```
{
  type: "merger" | "demerger",
  date: <action date>,
  legs: [
    {
      holding_id: <ObjectID of target>,
      quantity:   <shares received>,
      amount:     <cost basis transferred>,
      txn_id:     <ObjectID of auto-created opening on target>
    }
  ]
}
```

The `txn_id` within each leg is nil until the opening is successfully inserted;
it is stamped back via a persistence method (`StampLegs`) once the opening
exists. This record enables atomic cleanup on delete.

---

## 6. Error cases

| Scenario | Behaviour |
|---|---|
| Target holding not owned by this user | 400 Validation error |
| Source has existing sells that would result in negative position | 400 `ErrOversell` on source recompute; full rollback |
| Target insert succeeds but source recompute fails | Roll back all inserted target openings; delete source transaction; return error |
| Delete: target has subsequent sells that would go negative | 409 Conflict; nothing deleted |
| PUT /transactions/:id on a merger or demerger | 400 Immutable corporate action |

---

## 7. Acceptance criteria

* [ ] Creating a merger zeroes source `stocks_owned`; target gains opening with correct quantity and basis.
* [ ] Creating a demerger zeroes source; both targets gain openings.
* [ ] Failure during target creation rolls back all target openings and the source event.
* [ ] Deleting a merger where the target has subsequent sells is rejected; positions unchanged.
* [ ] Deleting a merger where target has no subsequent sells removes openings and restores source.
* [ ] PUT on a merger/demerger transaction returns 400.
* [ ] All existing transaction types (buy/sell/dividend/split/bonus/opening) are unaffected.
* [ ] Admin acting as a user can record and delete corporate actions scoped to that user.
