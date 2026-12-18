package persistence

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"portfolio-dashboard/internal/domain"
)

// replSetStore connects to a real MongoDB replica set (MONGODB_URI, default
// localhost) and returns a Store on a throwaway database with the unique
// companies.symbols index. It skips when none is reachable or it is not a
// replica set, like the Postgres-backed tests, so CI without Mongo is
// unaffected; run it locally against `make dev-db`.
func replSetStore(t *testing.T) (*Store, *mongo.Database) {
	t.Helper()
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(2*time.Second))
	if err != nil {
		t.Skipf("no MongoDB: %v", err)
	}
	var hello bson.M
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
		t.Skipf("MongoDB unreachable: %v", err)
	}
	if hello["setName"] == nil {
		t.Skip("MongoDB is not a replica set; transactions are unavailable")
	}
	db := client.Database(fmt.Sprintf("pd_replset_test_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = db.Drop(cleanup)
		_ = client.Disconnect(cleanup)
	})
	if _, err := db.Collection("companies").Indexes().CreateOne(context.Background(), mongo.IndexModel{
		Keys: bson.D{{Key: "symbols", Value: 1}}, Options: options.Index().SetUnique(true),
	}); err != nil {
		t.Fatalf("create unique symbols index: %v", err)
	}
	return New(db), db
}

// Linking a symbol that a rejected suggestion left on an open company must
// work in one transaction: the symbol is released from the open company and
// added to the destination, even though the unique index is multikey. This
// is the exact sequence LogoService.Put runs, against a real replica set.
func TestReleaseSymbols_ThenLinkInOneTransaction(t *testing.T) {
	store, db := replSetStore(t)
	ctx := context.Background()
	now := time.Now()
	decided := domain.Company{Name: "Jio Platforms", Symbols: []string{"JPL.NS"}, State: domain.LogoDecided, CreatedAt: now, UpdatedAt: now}
	open := domain.Company{Name: "JPL.BO", Symbols: []string{"JPL.BO"}, State: domain.LogoNone, CreatedAt: now, UpdatedAt: now}
	for _, company := range []*domain.Company{&decided, &open} {
		if err := store.Companies.Insert(ctx, company); err != nil {
			t.Fatalf("insert %v: %v", company.Symbols, err)
		}
	}

	err := store.InTransaction(ctx, func(ctx context.Context) error {
		if err := store.Companies.ReleaseSymbols(ctx, []string{"JPL.NS", "JPL.BO"}, decided.Id); err != nil {
			return err
		}
		_, err := store.Companies.UpdateDetails(ctx, decided.Id, nil, []string{"JPL.NS", "JPL.BO"}, now)
		return err
	})
	if err != nil {
		t.Fatalf("release + link in one transaction = %v (duplicate: %v), want success", err, errors.Is(err, ErrDuplicate))
	}

	var linked domain.Company
	if err := db.Collection("companies").FindOne(ctx, bson.M{"_id": decided.Id}).Decode(&linked); err != nil {
		t.Fatalf("read linked company: %v", err)
	}
	if len(linked.Symbols) != 2 {
		t.Errorf("linked symbols = %v, want JPL.NS and JPL.BO", linked.Symbols)
	}
	if count, _ := db.Collection("companies").CountDocuments(ctx, bson.M{"_id": open.Id}); count != 0 {
		t.Error("the emptied open company should have been deleted")
	}
}

// Control for the test above: without the release, the same link conflicts on
// the unique index. It proves the index is enforced in this environment, so
// a passing link in the test above really is the release at work.
func TestLinkWithoutRelease_ConflictsOnTheUniqueIndex(t *testing.T) {
	store, _ := replSetStore(t)
	ctx := context.Background()
	now := time.Now()
	decided := domain.Company{Name: "Jio Platforms", Symbols: []string{"JPL.NS"}, State: domain.LogoDecided, CreatedAt: now, UpdatedAt: now}
	open := domain.Company{Name: "JPL.BO", Symbols: []string{"JPL.BO"}, State: domain.LogoNone, CreatedAt: now, UpdatedAt: now}
	for _, company := range []*domain.Company{&decided, &open} {
		if err := store.Companies.Insert(ctx, company); err != nil {
			t.Fatalf("insert %v: %v", company.Symbols, err)
		}
	}
	err := store.InTransaction(ctx, func(ctx context.Context) error {
		_, err := store.Companies.UpdateDetails(ctx, decided.Id, nil, []string{"JPL.NS", "JPL.BO"}, now)
		return err
	})
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("link without release = %v, want ErrDuplicate", err)
	}
}

// A symbol owned by a company with a decision is never released, so linking
// it is still a duplicate-key conflict and the transaction rolls back whole.
func TestReleaseSymbols_LeavesDecidedCompaniesAlone(t *testing.T) {
	store, db := replSetStore(t)
	ctx := context.Background()
	now := time.Now()
	mine := domain.Company{Name: "Jio", Symbols: []string{"JPL.NS"}, State: domain.LogoDecided, CreatedAt: now, UpdatedAt: now}
	theirs := domain.Company{Name: "TCS", Symbols: []string{"TCS.NS"}, State: domain.LogoDecided, MediaId: &primitive.ObjectID{}, CreatedAt: now, UpdatedAt: now}
	for _, company := range []*domain.Company{&mine, &theirs} {
		if err := store.Companies.Insert(ctx, company); err != nil {
			t.Fatalf("insert %v: %v", company.Symbols, err)
		}
	}

	err := store.InTransaction(ctx, func(ctx context.Context) error {
		if err := store.Companies.ReleaseSymbols(ctx, []string{"TCS.NS"}, mine.Id); err != nil {
			return err
		}
		_, err := store.Companies.UpdateDetails(ctx, mine.Id, nil, []string{"JPL.NS", "TCS.NS"}, now)
		return err
	})
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("linking a decided company's symbol = %v, want ErrDuplicate", err)
	}
	var kept domain.Company
	if err := db.Collection("companies").FindOne(ctx, bson.M{"_id": theirs.Id}).Decode(&kept); err != nil || len(kept.Symbols) != 1 {
		t.Errorf("decided company changed: %+v (%v)", kept, err)
	}
}
