// Postgres connection + embedded schema migrations. Gold data (PRD-003 /
// DD-003) lives in Postgres while everything else stays in MongoDB; the
// db handle is optional at boot — callers treat a nil db as "gold disabled".
package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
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

// MigratePostgres applies the embedded *.up.sql files golang-migrate has
// not yet recorded. It holds golang-migrate's advisory lock throughout, so
// only the single-task `migrate` job calls it (DD-019), over a direct
// (non-pooler) connection.
func MigratePostgres(_ context.Context, db *gorm.DB, logger *zap.Logger) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get sql.DB: %w", err)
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
