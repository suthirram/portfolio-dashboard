package cmd

import (
	"context"

	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
)

// dropImportStep removes the write-only import sub-document from every
// transaction that carries one (issue #251). One batch: UpdateMany is
// idempotent — documents without the field are unaffected.
type dropImportStep struct {
	txns   *persistence.TransactionStore
	logger *zap.Logger
}

func newDropImportStep(store *persistence.Store, logger *zap.Logger) dropImportStep {
	return dropImportStep{txns: store.Transactions, logger: logger}
}

func (dropImportStep) Version() string { return "20261202_01" }

func (s dropImportStep) Run(ctx context.Context, _ *string) (*string, error) {
	modified, err := s.txns.UnsetImport(ctx)
	if err != nil {
		return nil, err
	}
	s.logger.Info("import sub-document removed", zap.Int64("modified", modified))
	return nil, nil
}
