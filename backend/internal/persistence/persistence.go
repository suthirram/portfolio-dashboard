// Package persistence is the data-access layer: every database read and write
// lives here — one store type per Mongo collection (HoldingStore, UserStore,
// SessionStore, ...) plus the Postgres-backed GoldDao. Callers (handlers,
// middleware, CLI) receive domain types and run no queries of their own. The one Mongo detail that crosses the boundary
// is the bson field patch passed to the update and list methods — a deliberate
// trade-off for partial updates that keeps the API small. Query construction
// otherwise lives in exactly one place per collection and is easy to audit.
package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/mongo"
	"gorm.io/gorm"
)

// ErrNotFound is returned by single-document reads when no document matches.
// It decouples callers from the mongo driver's sentinel.
var ErrNotFound = errors.New("store: document not found")

// ErrDuplicate is returned by inserts that violate a unique index (e.g. a
// taken username).
var ErrDuplicate = errors.New("store: duplicate key")

// Default per-operation timeouts. Reads are generous because a few endpoints
// scan a whole portfolio; writes are short. Each store method derives a
// child context bounded by one of these via context.WithTimeout.
const (
	readTimeout  = 15 * time.Second
	writeTimeout = 5 * time.Second
)

// Store bundles the per-collection stores behind one handle.
type Store struct {
	Holdings     *HoldingStore
	Transactions *TransactionStore
	Users        *UserStore
	Sessions     *SessionStore
	Snapshots    *SnapshotStore
	// Overall is portfolio_overall (PD-059). Nil until AttachOverall; the
	// mock-driver tests built with New alone keep their command sequences.
	Overall    *OverallStore
	Branding   *BrandingStore
	Migrations *MigrationStore
	Companies  *CompanyStore   // company logos (DD-020)
	Media      *MediaStore     // image bytes (ADR-0005)
	Watchlist  *WatchlistStore // per-user watched symbols (DD-021)
	// SymbolPrices is the shared per-symbol daily history (DD-021 §3.1).
	SymbolPrices *SymbolPriceStore

	client *mongo.Client // for InTransaction

	// Gold is the Postgres-backed gold store (DD-003). Nil when Postgres
	// is not configured or unreachable at boot — callers must treat nil as
	// "gold features disabled".
	Gold *GoldDao
}

// AttachGold wires the Postgres-backed gold store onto the bundle. A nil
// db is a no-op, leaving Gold nil.
func (s *Store) AttachGold(db *gorm.DB) {
	if db != nil {
		s.Gold = NewGoldDao(db)
	}
}

// AttachOverall wires portfolio_overall and makes every SnapshotStore write
// refresh it (DD-015 §2.3). Production entry points call it once after New.
func (s *Store) AttachOverall() {
	if s.Overall != nil {
		return
	}
	s.Overall = &OverallStore{col: s.Snapshots.col.Database().Collection("portfolio_overall")}
	s.Snapshots.overall = s.Overall
}

// New wires the collection stores onto db.
func New(db *mongo.Database) *Store {
	return &Store{
		Holdings:     &HoldingStore{col: db.Collection("holdings")},
		Transactions: &TransactionStore{col: db.Collection("transactions")},
		Users:        &UserStore{col: db.Collection("users")},
		Sessions:     &SessionStore{col: db.Collection("sessions")},
		Snapshots:    &SnapshotStore{col: db.Collection("portfolio_snapshots")},
		Branding:     &BrandingStore{col: db.Collection("app_branding")},
		Migrations:   &MigrationStore{col: db.Collection("migrations")},
		Companies:    &CompanyStore{col: db.Collection("companies")},
		Media:        &MediaStore{col: db.Collection("media")},
		Watchlist:    &WatchlistStore{col: db.Collection("watchlist")},
		SymbolPrices: &SymbolPriceStore{prices: db.Collection("symbol_prices"), history: db.Collection("symbol_history")},
		client:       db.Client(),
	}
}

// InTransaction runs work in a MongoDB multi-document transaction (DD-005
// §2.6). Store methods called with the ctx work receives join it; any error
// from work aborts and rolls back every write. Requires a replica set.
func (s *Store) InTransaction(ctx context.Context, work func(ctx context.Context) error) error {
	session, err := s.client.StartSession()
	if err != nil {
		return fmt.Errorf("start session (transactions need a replica set): %w", err)
	}
	defer session.EndSession(ctx)
	_, err = session.WithTransaction(ctx, func(sessionCtx mongo.SessionContext) (any, error) {
		return nil, work(sessionCtx)
	})
	return err
}

// translateFindErr maps the driver's no-documents sentinel to ErrNotFound and
// passes everything else through unchanged.
func translateFindErr(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ErrNotFound
	}
	return err
}
