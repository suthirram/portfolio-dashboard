// Package pgtest provisions throwaway Postgres databases for integration
// tests over real SQL. Tests skip when no Postgres is reachable; run them
// with `make dev-db` up.
package pgtest

import (
	"net/url"
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const localURI = "postgres://portfolio:portfolio@localhost:5432/portfolio?sslmode=disable" //nolint:gosec // local-dev compose credentials

// Database returns the URI of database name on the server at $POSTGRES_URI
// (the local compose server by default), creating it when missing. fresh
// drops it first so the test starts from an empty schema. name must be a
// test constant: it is spliced into DDL.
func Database(t *testing.T, name string, fresh bool) string {
	t.Helper()

	adminURI := os.Getenv("POSTGRES_URI")
	if adminURI == "" {
		adminURI = localURI
	}
	adminDB, err := gorm.Open(postgres.Open(adminURI), &gorm.Config{Logger: gormlogger.Discard})
	if err != nil {
		t.Skipf("postgres not available: %v", err)
	}
	adminSQL, err := adminDB.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	defer func() { _ = adminSQL.Close() }()
	if err := adminSQL.Ping(); err != nil {
		t.Skipf("postgres not available: %v", err)
	}

	if fresh {
		if err := adminDB.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`).Error; err != nil {
			t.Fatalf("drop database %s: %v", name, err)
		}
	}
	var exists bool
	adminDB.Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = ?)`, name).Scan(&exists)
	if !exists {
		if err := adminDB.Exec(`CREATE DATABASE ` + name).Error; err != nil {
			t.Fatalf("create database %s: %v", name, err)
		}
	}

	dbURL, err := url.Parse(adminURI)
	if err != nil {
		t.Fatalf("parse postgres uri: %v", err)
	}
	dbURL.Path = "/" + name
	return dbURL.String()
}
