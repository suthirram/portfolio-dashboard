// Postgres connection + embedded schema migrations. Gold data (PRD-003 /
// DD-003) lives in Postgres while everything else stays in MongoDB; the
// db handle is optional at boot — callers treat a nil db as "gold disabled".
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ConnectPostgres opens a GORM DB and verifies connectivity with a ping.
func ConnectPostgres(ctx context.Context, uri string, logger *zap.Logger) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(uri), &gorm.Config{
		Logger:               &gormZapLogger{log: logger},
		DisableAutomaticPing: true, // explicit PingContext below controls the startup timeout
	})
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	logger.Info("connected to postgres")
	return db, nil
}

// MigratePostgres converts any legacy schema_migrations table to the
// golang-migrate format, then applies embedded *.up.sql files that have not
// yet been recorded.
func MigratePostgres(ctx context.Context, db *gorm.DB, logger *zap.Logger) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get sql.DB: %w", err)
	}
	if err := convertMigrationHistory(ctx, sqlDB); err != nil {
		return fmt.Errorf("convert migration history: %w", err)
	}
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("open embedded migrations: %w", err)
	}
	driver, err := pgxmigrate.WithInstance(sqlDB, &pgxmigrate.Config{})
	if err != nil {
		return fmt.Errorf("create migrate driver: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "postgres", driver)
	if err != nil {
		return fmt.Errorf("create migrator: %w", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("run migrations: %w", err)
	}
	logger.Info("postgres migrations up to date")
	return nil
}

// convertMigrationHistory converts the hand-written schema_migrations table
// (version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ) to golang-migrate's
// format (version BIGINT NOT NULL PRIMARY KEY, dirty BOOLEAN NOT NULL).
// Idempotent: a no-op when applied_at is absent (table already converted
// or missing entirely).
func convertMigrationHistory(ctx context.Context, sqlDB *sql.DB) error {
	var hasOldFormat bool
	if err := sqlDB.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_name = 'schema_migrations'
			AND column_name = 'applied_at'
		)
	`).Scan(&hasOldFormat); err != nil {
		return fmt.Errorf("probe schema_migrations: %w", err)
	}
	if !hasOldFormat {
		return nil
	}

	rows, err := sqlDB.QueryContext(ctx,
		`SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("read old schema_migrations: %w", err)
	}
	defer rows.Close()

	var nums []int64
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return err
		}
		// "0001_gold_schema.sql" or "0001_gold_schema.up.sql" → prefix "0001" → 1
		prefix, _, _ := strings.Cut(v, "_")
		n, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			return fmt.Errorf("non-numeric migration prefix %q: %w", v, err)
		}
		nums = append(nums, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DROP TABLE schema_migrations`); err != nil {
		return fmt.Errorf("drop old schema_migrations: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE schema_migrations (
			version BIGINT  NOT NULL PRIMARY KEY,
			dirty   BOOLEAN NOT NULL
		)
	`); err != nil {
		return fmt.Errorf("create new schema_migrations: %w", err)
	}
	for _, n := range nums {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, dirty) VALUES ($1, false)`, n); err != nil {
			return fmt.Errorf("insert version %d: %w", n, err)
		}
	}
	return tx.Commit()
}

// gormZapLogger bridges GORM's logger interface to zap. Slow queries
// (>200 ms) emit a warning; everything else uses info/error.
type gormZapLogger struct{ log *zap.Logger }

func (g *gormZapLogger) LogMode(_ gormlogger.LogLevel) gormlogger.Interface { return g }
func (g *gormZapLogger) Info(_ context.Context, msg string, args ...any) {
	g.log.Sugar().Infof(msg, args...)
}
func (g *gormZapLogger) Warn(_ context.Context, msg string, args ...any) {
	g.log.Sugar().Warnf(msg, args...)
}
func (g *gormZapLogger) Error(_ context.Context, msg string, args ...any) {
	g.log.Sugar().Errorf(msg, args...)
}
func (g *gormZapLogger) Trace(_ context.Context, begin time.Time, fc func() (string, int64), _ error) {
	elapsed := time.Since(begin)
	sql, rows := fc()
	if elapsed > 200*time.Millisecond {
		g.log.Warn("slow postgres query",
			zap.Duration("elapsed", elapsed),
			zap.String("sql", sql),
			zap.Int64("rows", rows))
	}
}
