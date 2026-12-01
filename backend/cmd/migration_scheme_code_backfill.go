package cmd

import (
	"context"
	"fmt"
	"strconv"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

// schemeCodeBatch is how many holdings one batch processes. mfapi.in has no
// documented rate limit, but 50 sequential searches per batch is conservative.
const schemeCodeBatch = 50

// schemeCodeBackfillStep is the tracked migration that stamps AMFI scheme
// codes onto existing Indian MF holdings that have none. For each user, it
// finds all .BO/.NS holdings missing scheme_code, queries mfapi.in for each,
// and writes the result back. Holdings where mfapi returns no match are
// skipped (they stay nil; a future re-run will not retry them because the
// filter would still match — that is intentional: the operator can re-run
// to pick up newly indexed schemes). The cursor is a stringified batch count
// so progress is visible in the migrations log.
type schemeCodeBackfillStep struct {
	store  *persistence.Store
	mfapi  *services.MfapiClient
	logger *zap.Logger
}

func newSchemeCodeBackfillStep(store *persistence.Store, logger *zap.Logger) schemeCodeBackfillStep {
	return schemeCodeBackfillStep{store: store, mfapi: services.NewMfapiClient(), logger: logger}
}

func (schemeCodeBackfillStep) Version() string { return "20261201_01" }

func (s schemeCodeBackfillStep) Run(ctx context.Context, cursor *string) (*string, error) {
	userIds, err := sectorBackfillUsers(ctx, s.store.Users, primitive.ObjectID{})
	if err != nil {
		return nil, err
	}

	total, matched, written := 0, 0, 0
	for _, userId := range userIds {
		holdings, err := s.store.Holdings.ListMFWithoutSchemeCode(ctx, userId)
		if err != nil {
			return nil, fmt.Errorf("list holdings for user %s: %w", userId.Hex(), err)
		}
		for _, holding := range holdings {
			total++
			if total > schemeCodeBatch {
				// Save progress: return a cursor so the runner calls us again.
				return schemeCodeCursor(cursor), nil
			}
			code, ok, err := s.mfapi.SearchScheme(ctx, holding.Script)
			if err != nil {
				s.logger.Warn("scheme_code backfill: mfapi search failed",
					zap.String("symbol", holding.Symbol),
					zap.String("script", holding.Script),
					zap.Error(err),
				)
				continue
			}
			matched++
			if !ok {
				s.logger.Info("scheme_code backfill: no match",
					zap.String("symbol", holding.Symbol),
					zap.String("script", holding.Script),
				)
				continue
			}
			if err := s.store.Holdings.SetSchemeCode(ctx, userId, holding.ID, code); err != nil {
				return nil, fmt.Errorf("set scheme_code on %s: %w", holding.ID.Hex(), err)
			}
			written++
			s.logger.Info("scheme_code backfill: wrote",
				zap.String("symbol", holding.Symbol),
				zap.String("script", holding.Script),
				zap.Int("scheme_code", code),
			)
		}
	}

	s.logger.Info("scheme_code backfill batch done",
		zap.Int("candidates", total),
		zap.Int("searched", matched),
		zap.Int("written", written),
	)
	return nil, nil // nil cursor = step complete
}

func schemeCodeCursor(cursor *string) *string {
	batch := 0
	if cursor != nil {
		batch, _ = strconv.Atoi(*cursor)
	}
	next := strconv.Itoa(batch + 1)
	return &next
}
