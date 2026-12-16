package cmd

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"portfolio-dashboard/internal/config"
	"portfolio-dashboard/internal/db/pgtest"
)

// freshSchemaConfig points a config at an empty throwaway database.
func freshSchemaConfig(t *testing.T, name string) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.PostgresURI = pgtest.Database(t, name, true)
	return cfg
}

func goldTableExists(t *testing.T, gormDB *gorm.DB) bool {
	t.Helper()
	var exists bool
	if err := gormDB.Raw(`SELECT to_regclass('gold_transactions') IS NOT NULL`).Scan(&exists).Error; err != nil {
		t.Fatalf("probe gold_transactions: %v", err)
	}
	return exists
}

func TestConnectPostgresDoesNotMigrate(t *testing.T) {
	// Two cold starts racing golang-migrate's lock left one instance with
	// gold disabled (2026-12-16); serve must leave the schema to the job.
	cfg := freshSchemaConfig(t, "portfolio_cmd_serve_test")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	gormDB := connectPostgres(ctx, cfg, zap.NewNop())
	if gormDB == nil {
		t.Fatal("connectPostgres returned nil for a reachable database")
	}
	defer closePostgres(gormDB)
	if goldTableExists(t, gormDB) {
		t.Error("serve boot created gold_transactions; the schema belongs to the migrate job")
	}
}

func TestMigratePostgresSchemaAppliesOnceThenNoOps(t *testing.T) {
	cfg := freshSchemaConfig(t, "portfolio_cmd_migrate_test")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	for run := 1; run <= 2; run++ {
		if err := migratePostgresSchema(ctx, cfg, zap.NewNop()); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
	}

	gormDB := connectPostgres(ctx, cfg, zap.NewNop())
	if gormDB == nil {
		t.Fatal("connectPostgres returned nil for a reachable database")
	}
	defer closePostgres(gormDB)
	if !goldTableExists(t, gormDB) {
		t.Error("migrate did not create gold_transactions")
	}
}
