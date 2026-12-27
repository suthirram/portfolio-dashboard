package db

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"portfolio-dashboard/internal/domain"
)

func newBufLogger(buf *bytes.Buffer) *zap.Logger {
	enc := zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig())
	core := zapcore.NewCore(enc, zapcore.AddSync(buf), zapcore.DebugLevel)
	return zap.New(core)
}

func TestEnsureIndexesCreatesAllCollectionIndexes(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("indexes created", func(mt *mtest.T) {
		// One createIndexes command per collection: holdings, transactions,
		// users, sessions, portfolio_snapshots, portfolio_overall, companies,
		// media, watchlist, symbol_prices, symbol_history.
		for range 11 {
			mt.AddMockResponses(mtest.CreateSuccessResponse(
				bson.E{Key: "createdCollectionAutomatically", Value: false},
				bson.E{Key: "numIndexesBefore", Value: 1},
				bson.E{Key: "numIndexesAfter", Value: 4},
			))
		}

		var buf bytes.Buffer
		logger := newBufLogger(&buf)

		if err := EnsureIndexes(context.Background(), mt.DB, logger); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		for _, col := range []string{"holdings", "transactions", "users", "sessions", "portfolio_snapshots", "portfolio_overall", "companies", "media", "watchlist", "symbol_prices", "symbol_history"} {
			if !strings.Contains(buf.String(), `"collection":"`+col+`"`) {
				t.Errorf("log output missing collection %q: %s", col, buf.String())
			}
		}
		// watchlist: the 50-symbol cap is enforced by the database through a
		// unique (user_id, slot) index, and a symbol can be watched once
		// through a unique (user_id, symbol) index (DD-021 §3). The store
		// tells them apart by name, so the names are part of the contract.
		uniqueByName := map[string]bool{}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "createIndexes" || event.Command.Lookup("createIndexes").StringValue() != "watchlist" {
				continue
			}
			indexes, _ := event.Command.Lookup("indexes").Array().Values()
			for _, index := range indexes {
				document := index.Document()
				name, _ := document.Lookup("name").StringValueOK()
				unique, _ := document.Lookup("unique").BooleanOK()
				uniqueByName[name] = unique
			}
		}
		for _, name := range []string{domain.WatchlistSymbolIndex, domain.WatchlistSlotIndex} {
			if !uniqueByName[name] {
				t.Errorf("watchlist index %q missing or not unique", name)
			}
		}
		// companies: a symbol links to at most one company (DD-020 §1.1), which
		// only a unique index on symbols guarantees across documents.
		uniqueSymbols := false
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "createIndexes" || event.Command.Lookup("createIndexes").StringValue() != "companies" {
				continue
			}
			indexes, _ := event.Command.Lookup("indexes").Array().Values()
			for _, index := range indexes {
				document := index.Document()
				if _, onSymbols := document.Lookup("key").Document().Lookup("symbols").Int32OK(); onSymbols {
					unique, _ := document.Lookup("unique").BooleanOK()
					uniqueSymbols = unique
				}
			}
		}
		if !uniqueSymbols {
			t.Error("companies.symbols index missing or not unique")
		}
		// transactions: replay, cascade, user listing, dividend tab (DD-005 §2.2).
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "createIndexes" || event.Command.Lookup("createIndexes").StringValue() != "transactions" {
				continue
			}
			indexes, _ := event.Command.Lookup("indexes").Array().Values()
			if len(indexes) != 4 {
				t.Errorf("transactions indexes = %d, want 4", len(indexes))
			}
		}
		// portfolio_overall: one document per (user, day) (PD-059), which the
		// backfill's "already rated" duplicate-key check relies on.
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "createIndexes" || event.Command.Lookup("createIndexes").StringValue() != "portfolio_overall" {
				continue
			}
			index := event.Command.Lookup("indexes").Array().Index(0).Value().Document()
			if unique, _ := index.Lookup("unique").BooleanOK(); !unique {
				t.Error("portfolio_overall (user_id, date) index must be unique")
			}
		}
	})
}

// One collection failing must not leave the others without indexes: map order
// is random, so a stop at the first error could skip the watchlist's cap
// indexes. The failure is still reported.
func TestEnsureIndexesKeepsGoingAfterAFailure(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("one failure", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 13, Name: "Unauthorized", Message: "not allowed"}))
		for range 10 {
			mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "numIndexesAfter", Value: 2}))
		}
		err := EnsureIndexes(context.Background(), mt.DB, newBufLogger(&bytes.Buffer{}))
		if err == nil {
			t.Fatal("EnsureIndexes = nil, want the failure reported")
		}
		created := map[string]bool{}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "createIndexes" {
				created[event.Command.Lookup("createIndexes").StringValue()] = true
			}
		}
		if len(created) != 11 || !created["watchlist"] {
			t.Errorf("createIndexes ran for %d collections (watchlist: %v), want all 11", len(created), created["watchlist"])
		}
	})
}
