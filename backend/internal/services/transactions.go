package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
)

// ErrValidation marks a transaction that fails input validation (wrong shape
// for its type). Controllers map it — and ErrOversell — to 400.
var ErrValidation = errors.New("transaction: invalid input")

// TransactionsService owns the per-holding ledger. Every mutating call
// recomputes the owning holding's derived position (average cost) and persists
// it, so holdings stay a materialized projection of the ledger. All reads and
// writes are owner-scoped (DD-001 §6.1).
type TransactionsService struct {
	txns       *persistence.TransactionStore
	holdings   *persistence.HoldingStore
	recomputer snapshotRecomputer
	logger     *zap.Logger
	// now lets tests pin "today" for the backdated-heal skip; defaults to
	// wall-clock UTC, matching SnapshotRecomputer.Now.
	now func() time.Time
}

// snapshotRecomputer heals stored snapshots after a backdated ledger change.
// Optional: nil disables the heal (the ledger/holding still update normally),
// so tests that don't exercise history can omit it.
type snapshotRecomputer interface {
	RecomputeFrom(ctx context.Context, uid primitive.ObjectID, from time.Time) error
}

// NewTransactionsService wires a TransactionsService. recomputer may be nil.
func NewTransactionsService(txns *persistence.TransactionStore, holdings *persistence.HoldingStore, recomputer snapshotRecomputer, logger *zap.Logger) *TransactionsService {
	return &TransactionsService{
		txns:       txns,
		holdings:   holdings,
		recomputer: recomputer,
		logger:     logger,
		now:        func() time.Time { return time.Now().UTC() },
	}
}

// healSnapshots recomputes stored snapshots from the earliest affected date
// when a ledger event touches a past date. A no-op when the recomputer is
// unset or the date is today/future (today's row is the cron's job). Best
// effort: a recompute failure is logged, not surfaced — the ledger write has
// already succeeded and must not be rolled back for a history-heal miss.
func (s *TransactionsService) healSnapshots(ctx context.Context, userId primitive.ObjectID, dates ...time.Time) {
	if s.recomputer == nil {
		return
	}
	var earliest time.Time
	for _, d := range dates {
		if earliest.IsZero() || d.Before(earliest) {
			earliest = d
		}
	}
	if earliest.IsZero() {
		return
	}
	if !domain.UTCDate(earliest).Before(domain.UTCDate(s.currentTime())) {
		return // today or future: nothing earlier to heal
	}
	if err := s.recomputer.RecomputeFrom(ctx, userId, earliest); err != nil {
		logger := s.log(ctx)
		logger.Warn("snapshot heal failed", zap.String("user_id", userId.Hex()), zap.Error(err))
	}
}

// currentTime is s.now, or the wall clock (UTC) when a test built the
// service without it.
func (s *TransactionsService) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

// healAfter heals stored snapshots after a ledger write unless every event
// involved is a dividend: snapshots carry quantity, cost and close, never
// dividends, so a dividend-only change would rewrite History to the same
// values (DD-005 §2.5). Dividends reach History via the on-read overlay.
func (s *TransactionsService) healAfter(ctx context.Context, userId primitive.ObjectID, events ...domain.Transaction) {
	dates := make([]time.Time, 0, len(events))
	for _, event := range events {
		if event.Type != domain.TxnDividend {
			dates = append(dates, event.Date)
		}
	}
	if len(dates) == 0 {
		return
	}
	s.healSnapshots(ctx, userId, dates...)
}

func (s *TransactionsService) log(ctx context.Context) *zap.Logger {
	return logging.FromContextOr(ctx, s.logger)
}

// List returns a holding's transactions. found=false when the holding id is
// invalid, missing, or owned by someone else (so callers respond 404).
func (s *TransactionsService) List(ctx context.Context, uid primitive.ObjectID, holdingHex string) (_ []api.Transaction, _ bool, retErr error) {
	ctx, span := tracer.Start(ctx, "TransactionsService.List")
	defer endSpan(span, &retErr)
	hid, err := primitive.ObjectIDFromHex(holdingHex)
	if err != nil {
		return nil, false, nil
	}
	if _, err := s.holdings.GetScoped(ctx, uid, hid); err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	list, err := s.txns.ListByHolding(ctx, uid, hid)
	if err != nil {
		logger := s.log(ctx)
		logger.Error("list transactions failed", zap.String("error", err.Error()))
		return nil, false, err
	}
	out := make([]api.Transaction, 0, len(list))
	for _, t := range list {
		out = append(out, TransactionToAPI(t))
	}
	return out, true, nil
}

// ListAll returns every transaction owned by userId, newest first, each enriched
// with its holding's script/symbol (DD-004 §2.2). Two reads (ledger +
// holdings) joined in memory; the view filters client-side. An orphan event
// (holding gone) keeps blank labels rather than being hidden. Always non-nil.
func (s *TransactionsService) ListAll(ctx context.Context, userId primitive.ObjectID) (_ []api.TransactionWithHolding, retErr error) {
	ctx, span := tracer.Start(ctx, "TransactionsService.ListAll")
	defer endSpan(span, &retErr)
	logger := s.log(ctx)
	txns, err := s.txns.ListByUser(ctx, userId)
	if err != nil {
		logger.Error("list user transactions failed", zap.Error(err))
		return nil, err
	}
	holdings, err := s.holdings.ListByUser(ctx, userId)
	if err != nil {
		logger.Error("list user holdings failed", zap.Error(err))
		return nil, err
	}
	holdingsById := make(map[primitive.ObjectID]*domain.Holding, len(holdings))
	for i := range holdings {
		holdingsById[holdings[i].ID] = &holdings[i]
	}
	// ListByUser is replay order (date, created_at ascending); reverse it
	// for newest-first rather than adding a second store sort.
	out := make([]api.TransactionWithHolding, 0, len(txns))
	for _, t := range slices.Backward(txns) {
		out = append(out, TransactionWithHoldingToAPI(t, holdingsById[t.HoldingID]))
	}
	return out, nil
}

// Create appends a transaction to a holding and recomputes its position.
// found=false ⇒ 404 (bad holding); a returned ErrValidation/ErrOversell ⇒ 400.
func (s *TransactionsService) Create(ctx context.Context, userId primitive.ObjectID, holdingHex string, input api.TransactionInput) (_ api.Transaction, _ bool, retErr error) {
	ctx, span := tracer.Start(ctx, "TransactionsService.Create")
	defer endSpan(span, &retErr)
	logger := s.log(ctx)
	hid, err := primitive.ObjectIDFromHex(holdingHex)
	if err != nil {
		return api.Transaction{}, false, nil
	}
	holding, err := s.holdings.GetScoped(ctx, userId, hid)
	if err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return api.Transaction{}, false, nil
		}
		return api.Transaction{}, false, err
	}
	if err := validateTxnInput(input, istToday(), holdingHex); err != nil {
		return api.Transaction{}, true, err
	}

	t := TransactionFromInput(input)
	t.ID = primitive.NewObjectID()
	t.UserID = userId
	t.HoldingID = hid
	t.Currency = ledgerCurrency(holding)
	now := time.Now()
	t.CreatedAt = now
	t.UpdatedAt = now

	if err := s.txns.Insert(ctx, t); err != nil {
		logger.Error("insert transaction failed", zap.String("error", err.Error()))
		return api.Transaction{}, true, err
	}

	if t.Type == domain.TxnMerger || t.Type == domain.TxnDemerger {
		filledLegs, err := s.createLinkedOpenings(ctx, userId, t.Date, holding.Symbol, t.Legs)
		if err != nil {
			_, _ = s.txns.DeleteScoped(ctx, userId, t.ID)
			// Recompute source: a self-referential A→A+B leg may have left the source
			// at zero after rollback (the demerger event was present during rollback's
			// recompute; deleting it above doesn't auto-recompute).
			if _, reErr := recomputeAndPersist(ctx, s.holdings, s.txns, userId, hid); reErr != nil {
				logger.Error("create merger: source recompute after rollback failed", zap.Error(reErr))
			}
			return api.Transaction{}, true, err
		}
		// Stamp the leg TxnIDs onto the stored event so Delete can clean them up.
		if _, err := s.txns.UpdateScopedAndReturn(ctx, userId, t.ID, bson.D{{Key: "legs", Value: filledLegs}}); err != nil {
			logger.Error("create merger: stamp legs failed", zap.Error(err))
			s.rollbackLinkedOpenings(ctx, userId, filledLegs)
			_, _ = s.txns.DeleteScoped(ctx, userId, t.ID)
			return api.Transaction{}, true, err
		}
		t.Legs = filledLegs
	}

	if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, hid); err != nil {
		// Roll back the just-inserted event (e.g. it oversold).
		if t.Type == domain.TxnMerger || t.Type == domain.TxnDemerger {
			s.rollbackLinkedOpenings(ctx, userId, t.Legs)
		}
		_, _ = s.txns.DeleteScoped(ctx, userId, t.ID)
		if errors.Is(err, ErrOversell) {
			return api.Transaction{}, true, err
		}
		return api.Transaction{}, true, err
	}
	logger.Info("transaction created",
		zap.String("id", t.ID.Hex()), zap.String("holding", hid.Hex()), zap.String("type", string(t.Type)))
	s.healAfter(ctx, userId, t)
	return TransactionToAPI(t), true, nil
}

// Update edits a transaction by its id and recomputes the holding. found=false
// ⇒ 404; ErrValidation/ErrOversell ⇒ 400. On oversell the prior values are
// restored so the ledger never lands in a rejected state.
func (s *TransactionsService) Update(ctx context.Context, userId primitive.ObjectID, idHex string, input api.TransactionInput) (_ api.Transaction, _ bool, retErr error) {
	ctx, span := tracer.Start(ctx, "TransactionsService.Update")
	defer endSpan(span, &retErr)
	id, err := primitive.ObjectIDFromHex(idHex)
	if err != nil {
		return api.Transaction{}, false, nil
	}
	prev, err := s.txns.GetScoped(ctx, userId, id)
	if err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return api.Transaction{}, false, nil
		}
		return api.Transaction{}, false, err
	}
	// Merger and demerger are immutable after creation: editing or converting to/from
	// them would require re-running cross-holding atomics that Update doesn't perform.
	inputType := domain.TxnType(input.Type)
	if prev.Type == domain.TxnMerger || prev.Type == domain.TxnDemerger ||
		inputType == domain.TxnMerger || inputType == domain.TxnDemerger {
		return api.Transaction{}, true, fmt.Errorf("%w: merger and demerger events cannot be edited; delete and recreate", ErrValidation)
	}
	if err := validateTxnInput(input, istToday(), prev.HoldingID.Hex()); err != nil {
		return api.Transaction{}, true, err
	}

	patch := TransactionFromInput(input)
	set := bson.D{
		{Key: "type", Value: string(patch.Type)},
		{Key: "date", Value: patch.Date},
		{Key: "quantity", Value: patch.Quantity},
		{Key: "amount", Value: patch.Amount},
		{Key: "ratio", Value: patch.Ratio},
		{Key: "realized_seed", Value: patch.RealizedSeed},
		{Key: "notes", Value: patch.Notes},
		{Key: "updated_at", Value: time.Now()},
	}
	// The ledger API carries no opening_date field, but editing an opening's
	// date in the modal IS the user declaring its effective date. Keep the two
	// in sync (mirroring setOpeningDate) whenever an opening's effective day
	// changes, so the snapshot heal's as-of filter (asOfLedger) gates the
	// baseline on the new date instead of retaining it on rows before the
	// position existed. A non-date edit (e.g. quantity only) leaves opening_date
	// untouched: an unset baseline stays unset (retained everywhere), a declared
	// one stays put.
	if patch.Type == domain.TxnOpening && !domain.UTCDate(patch.Date).Equal(domain.UTCDate(prev.Date)) {
		set = append(set, bson.E{Key: "opening_date", Value: patch.Date})
	}
	updated, err := s.txns.UpdateScopedAndReturn(ctx, userId, id, set)
	if err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return api.Transaction{}, false, nil
		}
		return api.Transaction{}, false, err
	}
	if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, prev.HoldingID); err != nil {
		// Restore the prior values and re-derive the holding.
		s.restore(ctx, userId, prev)
		return api.Transaction{}, true, err
	}
	logger := s.log(ctx)
	logger.Info("transaction updated", zap.String("id", idHex))
	// Heal from the earliest of the old and new dates — moving a txn earlier
	// or later both invalidate the range between them.
	s.healAfter(ctx, userId, prev, updated)
	return TransactionToAPI(updated), true, nil
}

// Delete removes a transaction and recomputes the holding. Removing a buy can
// leave a later sell oversold; in that case the transaction is re-inserted and
// the delete rejected with ErrOversell.
func (s *TransactionsService) Delete(ctx context.Context, userId primitive.ObjectID, idHex string) (_ bool, retErr error) {
	ctx, span := tracer.Start(ctx, "TransactionsService.Delete")
	defer endSpan(span, &retErr)
	logger := s.log(ctx)
	id, err := primitive.ObjectIDFromHex(idHex)
	if err != nil {
		return false, nil
	}
	prev, err := s.txns.GetScoped(ctx, userId, id)
	if err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	deleted, err := s.txns.DeleteScoped(ctx, userId, id)
	if err != nil {
		return false, err
	}
	if !deleted {
		return false, nil
	}
	if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, prev.HoldingID); err != nil {
		// Re-insert and re-derive so the ledger stays consistent. Best-effort:
		// a failed rollback must still surface the original error, but leaves
		// the ledger inconsistent, so log it loudly.
		if insErr := s.txns.Insert(ctx, prev); insErr != nil {
			logger.Error("delete rollback: re-insert failed, ledger missing transaction",
				zap.String("transaction_id", idHex), zap.Error(insErr))
		} else if _, rcErr := recomputeAndPersist(ctx, s.holdings, s.txns, userId, prev.HoldingID); rcErr != nil {
			logger.Error("delete rollback: recompute failed, holding position stale",
				zap.String("transaction_id", idHex), zap.Error(rcErr))
		}
		return false, err
	}
	if prev.Type == domain.TxnMerger || prev.Type == domain.TxnDemerger {
		s.rollbackLinkedOpenings(ctx, userId, prev.Legs)
		s.healAfter(ctx, userId, prev)
		logger.Info("transaction deleted", zap.String("id", idHex))
		return true, nil
	}
	logger.Info("transaction deleted", zap.String("id", idHex))
	s.healAfter(ctx, userId, prev)
	return true, nil
}

// restore rewrites prev's stored fields and re-derives its holding. Used to
// undo an Update that left the ledger oversold.
func (s *TransactionsService) restore(ctx context.Context, uid primitive.ObjectID, prev domain.Transaction) {
	logger := s.log(ctx)
	set := bson.D{
		{Key: "type", Value: string(prev.Type)},
		{Key: "date", Value: prev.Date},
		{Key: "quantity", Value: prev.Quantity},
		{Key: "amount", Value: prev.Amount},
		{Key: "ratio", Value: prev.Ratio},
		{Key: "realized_seed", Value: prev.RealizedSeed},
		{Key: "notes", Value: prev.Notes},
		{Key: "updated_at", Value: prev.UpdatedAt},
		// Update may stamp opening_date when an opening's date changes; the
		// rollback must restore the prior value (nil = unset) so a rejected edit
		// can't leave asOfLedger gating history on a date that was reverted.
		{Key: "opening_date", Value: prev.OpeningDate},
	}
	if _, err := s.txns.UpdateScopedAndReturn(ctx, uid, prev.ID, set); err != nil {
		logger.Error("restore transaction failed", zap.String("error", err.Error()))
		return
	}
	if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, uid, prev.HoldingID); err != nil {
		logger.Error("restore rollback: recompute failed, holding position stale",
			zap.String("transaction_id", prev.ID.Hex()), zap.Error(err))
	}
}

// createLinkedOpenings inserts an opening transaction on each leg's target
// holding and stores the auto-created ID back into the leg slice. On any
// failure it rolls back every opening already inserted. Returns the mutated
// legs with TxnIDs filled in.
func (s *TransactionsService) createLinkedOpenings(
	ctx context.Context,
	userId primitive.ObjectID,
	sourceDate time.Time,
	sourceSymbol string,
	legs []domain.TransactionLeg,
) ([]domain.TransactionLeg, error) {
	logger := s.log(ctx)
	filled := make([]domain.TransactionLeg, len(legs))
	copy(filled, legs)

	for i, leg := range filled {
		if _, err := s.holdings.GetScoped(ctx, userId, leg.HoldingID); err != nil {
			if errors.Is(err, persistence.ErrNotFound) {
				s.rollbackLinkedOpenings(ctx, userId, filled[:i])
				return nil, fmt.Errorf("%w: target holding %s not found", ErrValidation, leg.HoldingID.Hex())
			}
			s.rollbackLinkedOpenings(ctx, userId, filled[:i])
			return nil, err
		}

		now := time.Now()
		// Use TxnBuy (not TxnOpening) so the receipt sorts by date, not timeless-first.
		// TxnOpening sorts before all other events regardless of Date; for A→A+B
		// demergers the receipt on the source holding would then replay before the
		// demerger zeroes it, leaving the source at zero instead of the new basis.
		receipt := domain.Transaction{
			ID:        primitive.NewObjectID(),
			UserID:    userId,
			HoldingID: leg.HoldingID,
			Type:      domain.TxnBuy,
			Date:      sourceDate,
			Quantity:  leg.Quantity,
			Amount:    leg.Amount,
			Notes:     fmt.Sprintf("from corporate action with %s", sourceSymbol),
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.txns.Insert(ctx, receipt); err != nil {
			logger.Error("createLinkedOpenings: insert failed",
				zap.String("holding_id", leg.HoldingID.Hex()), zap.Error(err))
			s.rollbackLinkedOpenings(ctx, userId, filled[:i])
			return nil, err
		}
		// Assign TxnID before recompute so the rollback slice has it if recompute fails.
		filled[i].TxnID = receipt.ID
		if _, err := recomputeAndPersist(ctx, s.holdings, s.txns, userId, leg.HoldingID); err != nil {
			logger.Error("createLinkedOpenings: recompute failed",
				zap.String("holding_id", leg.HoldingID.Hex()), zap.Error(err))
			s.rollbackLinkedOpenings(ctx, userId, filled[:i+1])
			return nil, err
		}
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

// maxDividendAmount bounds one dividend so a mistyped cell (an account number
// pasted into the amount) is rejected instead of stored.
const maxDividendAmount = 1e12

// validateDividend is the dividend rule shared by the ledger form and the CSV
// import (PRD-005 §4): a positive finite amount below the bound, dated no
// later than today (IST).
func validateDividend(date time.Time, amount float64, today time.Time) error {
	// Judged at cent precision (the stored precision): 0.004 rounds to 0.
	if math.IsNaN(amount) || math.IsInf(amount, 0) || domain.AmountCents(amount) <= 0 || amount >= maxDividendAmount {
		return fmt.Errorf("%w: dividend must be a positive amount", ErrValidation)
	}
	if domain.UTCDate(date).After(today) {
		return fmt.Errorf("%w: dividend date is in the future", ErrValidation)
	}
	return nil
}

// inputLegs unpacks the nullable legs slice from a TransactionInput.
func inputLegs(input api.TransactionInput) []api.TransactionLeg {
	if input.Legs == nil {
		return nil
	}
	return *input.Legs
}

// validateLeg checks one merger/demerger target arm.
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

// validateTxnInput enforces the shape required by each transaction type.
// today is the IST calendar day (istToday), a parameter so tests pin it.
// sourceHoldingIdHex is the hex ID of the holding the event is being created on;
// it is used to enforce merger/demerger leg constraints.
func validateTxnInput(input api.TransactionInput, today time.Time, sourceHoldingIdHex string) error {
	typ := domain.TxnType(input.Type)
	switch typ {
	case domain.TxnBuy, domain.TxnSell:
		if input.Quantity == nil || *input.Quantity <= 0 {
			return fmt.Errorf("%w: %s requires a positive quantity", ErrValidation, typ)
		}
		if input.Amount == nil || *input.Amount < 0 {
			return fmt.Errorf("%w: %s requires a non-negative amount", ErrValidation, typ)
		}
	case domain.TxnOpening:
		if input.Quantity != nil && *input.Quantity < 0 {
			return fmt.Errorf("%w: opening quantity cannot be negative", ErrValidation)
		}
	case domain.TxnDividend:
		if input.Amount == nil {
			return fmt.Errorf("%w: dividend must be a positive amount", ErrValidation)
		}
		return validateDividend(input.Date, *input.Amount, today)
	case domain.TxnSplit, domain.TxnBonus:
		if input.Ratio == nil || *input.Ratio <= 0 {
			return fmt.Errorf("%w: %s requires a positive ratio", ErrValidation, typ)
		}
	case domain.TxnMerger:
		legs := inputLegs(input)
		if len(legs) != 1 {
			return fmt.Errorf("%w: merger requires exactly 1 target leg", ErrValidation)
		}
		if err := validateLeg(legs[0]); err != nil {
			return err
		}
		// Merger source always ceases — target must be a different holding.
		if legs[0].HoldingId == sourceHoldingIdHex {
			return fmt.Errorf("%w: merger target must be a different holding from the source", ErrValidation)
		}
	case domain.TxnDemerger:
		legs := inputLegs(input)
		if len(legs) != 2 {
			return fmt.Errorf("%w: demerger requires exactly 2 target legs", ErrValidation)
		}
		for _, leg := range legs {
			if err := validateLeg(leg); err != nil {
				return err
			}
		}
		// Two legs on the same holding are always invalid (would double-count).
		if legs[0].HoldingId == legs[1].HoldingId {
			return fmt.Errorf("%w: demerger legs must target distinct holdings", ErrValidation)
		}
	default:
		return fmt.Errorf("%w: unknown type %q", ErrValidation, input.Type)
	}
	return nil
}

// ledgerCurrency is the currency a ledger event stores for holding h: the
// canonical INR/EUR from CurrencyOf (blank → INR), or the holding's own code
// upper-cased for a legacy currency CurrencyOf does not bucket. Never blank,
// so readers filter on the stored value without special cases.
func ledgerCurrency(holding domain.Holding) string {
	if currency, ok := CurrencyOf(holding); ok {
		return currency
	}
	return strings.ToUpper(holding.Currency)
}
