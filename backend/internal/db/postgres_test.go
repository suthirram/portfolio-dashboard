package db

import (
	"testing"

	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// TestEmbeddedMigrationsWellFormed verifies that the embedded *.up.sql files
// are discovered by golang-migrate's iofs driver, are readable, and non-empty.
// A missing .up.sql suffix or an empty file fails here rather than at boot.
func TestEmbeddedMigrationsWellFormed(t *testing.T) {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("iofs.New: %v", err)
	}

	version, err := src.First()
	if err != nil {
		t.Fatalf("no migrations found: %v", err)
	}

	count := 0
	for {
		r, _, err := src.ReadUp(version)
		if err != nil {
			t.Fatalf("ReadUp(%d): %v", version, err)
		}
		buf := make([]byte, 1)
		n, _ := r.Read(buf)
		r.Close()
		if n == 0 {
			t.Fatalf("migration version %d is empty", version)
		}
		count++

		next, err := src.Next(version)
		if err != nil {
			break // no more migrations
		}
		version = next
	}

	if count == 0 {
		t.Fatal("no migrations read")
	}
	t.Logf("verified %d embedded migration(s)", count)
}
