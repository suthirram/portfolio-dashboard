package cmd

import (
	"context"

	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
)

// classicToUi2Step migrates every account that still has ui_mode = classic to
// ui2 (R25 cutover). One batch: the UpdateMany is idempotent.
type classicToUi2Step struct {
	users  *persistence.UserStore
	logger *zap.Logger
}

func newClassicToUi2Step(store *persistence.Store, logger *zap.Logger) classicToUi2Step {
	return classicToUi2Step{users: store.Users, logger: logger}
}

func (classicToUi2Step) Version() string { return "20261215_01" }

func (s classicToUi2Step) Run(ctx context.Context, _ *string) (*string, error) {
	migrated, err := s.users.StampClassicToUi2(ctx)
	if err != nil {
		return nil, err
	}
	s.logger.Info("classic accounts migrated to ui2", zap.Int64("accounts", migrated))
	return nil, nil
}
