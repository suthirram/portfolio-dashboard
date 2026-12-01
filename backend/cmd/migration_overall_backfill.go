package cmd

import (
	"context"
	"slices"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

// overallBackfillStep is the tracked form of `migrate overall` (PD-059):
// one user per batch, the cursor is the last user id done, so a killed run
// resumes with the next user. Inserting only missing days keeps every batch
// idempotent.
type overallBackfillStep struct {
	store    *persistence.Store
	backfill *services.OverallBackfill
	logger   *zap.Logger
}

func newOverallBackfillStep(store *persistence.Store, logger *zap.Logger) overallBackfillStep {
	backfill := services.NewOverallBackfill(store.Snapshots, store.Overall, services.NewPriceService(logger, services.NewMfapiClient(logger)), logger)
	return overallBackfillStep{store: store, backfill: backfill, logger: logger}
}

func (overallBackfillStep) Version() string { return "20261118_02" }

func (s overallBackfillStep) Run(ctx context.Context, cursor *string) (*string, error) {
	userIds, err := overallBackfillUsers(ctx, s.store, "")
	if err != nil {
		return nil, err
	}
	next, ok := nextOverallUser(userIds, cursor)
	if !ok {
		return nil, nil
	}
	opts := services.OverallBackfillOptions{}
	report, err := s.backfill.RunUser(ctx, next, opts)
	logOverallBackfillReport(s.logger, next, opts, report)
	if err != nil {
		return nil, err
	}
	done := next.Hex()
	return &done, nil
}

// nextOverallUser is the first user after cursor in _id order.
func nextOverallUser(userIds []primitive.ObjectID, cursor *string) (primitive.ObjectID, bool) {
	start := 0
	if cursor != nil {
		start = slices.IndexFunc(userIds, func(userId primitive.ObjectID) bool { return userId.Hex() > *cursor })
		if start < 0 {
			return primitive.ObjectID{}, false
		}
	}
	if start < len(userIds) {
		return userIds[start], true
	}
	return primitive.ObjectID{}, false
}
