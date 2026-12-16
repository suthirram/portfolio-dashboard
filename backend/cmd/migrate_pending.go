package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/config"
	"portfolio-dashboard/internal/db"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/migration"
	"portfolio-dashboard/internal/persistence"
)

// migrationSteps is the registry `migrate` runs (DD-014 §2), in version
// order. Add a step by appending it with a version dated the day it is
// written ("YYYYMMDD_NN"); never change or remove a shipped version.
func migrationSteps(store *persistence.Store, logger *zap.Logger) []migration.Step {
	return []migration.Step{
		newSectorBackfillStep(store, logger),     // 20261116_01
		newUiModeStep(store, logger),             // 20261118_01
		newOverallBackfillStep(store, logger),    // 20261118_02
		newSchemeCodeBackfillStep(store, logger), // 20261201_06
		newDropImportStep(store, logger),         // 20261202_01
		newClassicToUi2Step(store, logger),       // 20261215_01
	}
}

// runMigratePending applies the Postgres schema, then runs every registered
// step not yet done, recording each
// step's status in the migrations collection. A failed step exits non-zero;
// the next run retries it from its saved cursor.
func runMigratePending(cmd *cobra.Command, _ []string) error {
	ctx, store, logger, closeSession, err := cliSession(cmd)
	if err != nil {
		return err
	}
	defer closeSession()

	// The gold schema goes first; its error is held so the independent Mongo
	// steps still run.
	cfg := config.Default()
	cfg.ApplyEnv()
	schemaErr := migratePostgresSchema(ctx, cfg, logger)

	report, err := migration.NewRunner(store.Migrations, logger).RunPending(ctx, migrationSteps(store, logger))
	logger.Info("migrations finished",
		zap.Strings("ran", report.Ran),
		zap.Strings("skipped", report.Skipped),
		zap.String("held", report.Held),
		zap.String("failed", report.Failed),
	)
	return errors.Join(schemaErr, err)
}

// migratePostgresSchema applies the embedded gold schema (DD-019). It runs
// only here, in the single-task migrate job, never at serve boot. Postgres
// unconfigured or unreachable is skipped, as gold is optional; a migration
// error is returned.
func migratePostgresSchema(ctx context.Context, cfg config.Config, logger *zap.Logger) error {
	gormDB := connectPostgres(ctx, cfg, logger)
	if gormDB == nil {
		return nil
	}
	defer closePostgres(gormDB)
	if err := db.MigratePostgres(ctx, gormDB, logger); err != nil {
		return fmt.Errorf("postgres schema: %w", err)
	}
	return nil
}

// cliSession loads config, builds the logger and connects Mongo for a
// long-running one-shot command. ctx is cancelled on Ctrl-C or SIGTERM so the
// command stops before its next write; closeSession disconnects and releases
// the signal handler.
func cliSession(cmd *cobra.Command) (_ context.Context, _ *persistence.Store, _ *zap.Logger, closeSession func(), _ error) {
	cfg := config.Default()
	cfg.ApplyEnv()
	logger, err := logging.New(os.Stdout, cfg.LogFormat, cfg.LogLevel)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	connectCtx, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()
	store, _, disconnect, err := cliConnect(connectCtx, logger, cfg)
	if err != nil {
		stop()
		return nil, nil, nil, nil, err
	}
	return ctx, store, logger, func() { disconnect(); stop() }, nil
}
