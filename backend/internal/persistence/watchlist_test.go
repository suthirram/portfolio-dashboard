package persistence

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"

	"portfolio-dashboard/internal/domain"
)

func duplicateOn(index string) bson.D {
	return mtest.CreateWriteErrorsResponse(mtest.WriteError{
		Index: 0, Code: 11000,
		Message: "E11000 duplicate key error collection: portfolio.watchlist index: " + index + " dup key: { user_id: 1 }",
	})
}

// A taken slot (duplicate key on the slot index) moves the entry to the next
// slot; the first free slot is used, so deleting an entry frees its place.
func TestWatchlistInsert_TakesLowestFreeSlot(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("slots", func(mt *mtest.T) {
		mt.AddMockResponses(duplicateOn(domain.WatchlistSlotIndex), duplicateOn(domain.WatchlistSlotIndex), mtest.CreateSuccessResponse())
		entry := &domain.WatchlistEntry{UserId: primitive.NewObjectID(), Symbol: "TCS.NS"}
		if err := New(mt.DB).Watchlist.Insert(context.Background(), entry); err != nil {
			t.Fatalf("Insert = %v", err)
		}
		if entry.Slot != 3 {
			t.Errorf("slot = %d, want 3 (slots 1 and 2 were taken)", entry.Slot)
		}
	})
}

// The same symbol twice is a conflict, not a slot retry.
func TestWatchlistInsert_SameSymbolIsDuplicate(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("duplicate", func(mt *mtest.T) {
		mt.AddMockResponses(duplicateOn(domain.WatchlistSymbolIndex))
		err := New(mt.DB).Watchlist.Insert(context.Background(), &domain.WatchlistEntry{UserId: primitive.NewObjectID(), Symbol: "TCS.NS"})
		if !errors.Is(err, ErrDuplicate) {
			t.Fatalf("Insert = %v, want ErrDuplicate", err)
		}
	})
}

// With every slot taken the 51st entry is refused by the database itself
// (PRD-021 §4.3), however many adds race.
func TestWatchlistInsert_FullListIsRefused(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("full", func(mt *mtest.T) {
		for range domain.WatchlistLimit {
			mt.AddMockResponses(duplicateOn(domain.WatchlistSlotIndex))
		}
		err := New(mt.DB).Watchlist.Insert(context.Background(), &domain.WatchlistEntry{UserId: primitive.NewObjectID(), Symbol: "TCS.NS"})
		if !errors.Is(err, ErrWatchlistFull) {
			t.Fatalf("Insert = %v, want ErrWatchlistFull", err)
		}
	})
}

func TestWatchlistDelete_AbsentSymbolIsNotFound(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("absent", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}))
		err := New(mt.DB).Watchlist.Delete(context.Background(), primitive.NewObjectID(), "TCS.NS")
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Delete = %v, want ErrNotFound", err)
		}
	})
}

func indexSpec(name string, unique bool) bson.D {
	spec := bson.D{{Key: "v", Value: 2}, {Key: "name", Value: name}, {Key: "key", Value: bson.D{{Key: "user_id", Value: 1}}}}
	if unique {
		spec = append(spec, bson.E{Key: "unique", Value: true})
	}
	return spec
}

// Writes must wait for both unique indexes: a missing slot index would let
// every insert succeed at slot 1 and the cap would not hold.
func TestWatchlistVerifyIndexes(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("both present", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch,
			indexSpec("_id_", false), indexSpec(domain.WatchlistSymbolIndex, true), indexSpec(domain.WatchlistSlotIndex, true)))
		if err := New(mt.DB).Watchlist.VerifyIndexes(context.Background()); err != nil {
			t.Fatalf("VerifyIndexes = %v, want nil", err)
		}
	})
	mt.Run("slot index missing", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch,
			indexSpec("_id_", false), indexSpec(domain.WatchlistSymbolIndex, true)))
		if err := New(mt.DB).Watchlist.VerifyIndexes(context.Background()); !errors.Is(err, ErrWatchlistIndexMissing) {
			t.Fatalf("VerifyIndexes = %v, want ErrWatchlistIndexMissing", err)
		}
	})
	mt.Run("slot index present but not unique", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch,
			indexSpec(domain.WatchlistSymbolIndex, true), indexSpec(domain.WatchlistSlotIndex, false)))
		if err := New(mt.DB).Watchlist.VerifyIndexes(context.Background()); !errors.Is(err, ErrWatchlistIndexMissing) {
			t.Fatalf("VerifyIndexes = %v, want ErrWatchlistIndexMissing", err)
		}
	})
}

// Account deletion removes only that user's entries: the filter carries the
// user id and nothing else, so another user watching the same symbol keeps it.
func TestWatchlistDeleteByUser_IsScopedToTheUser(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("scoped", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 3}))
		userId := primitive.NewObjectID()
		if err := New(mt.DB).Watchlist.DeleteByUser(context.Background(), userId); err != nil {
			t.Fatal(err)
		}
		deletes := mt.GetStartedEvent().Command.Lookup("deletes").Array()
		filter, err := deletes.IndexErr(0)
		if err != nil {
			t.Fatal(err)
		}
		query := filter.Value().Document().Lookup("q").Document()
		elements, _ := query.Elements()
		if len(elements) != 1 || query.Lookup("user_id").ObjectID() != userId {
			t.Errorf("delete filter = %v, want only user_id %s", query, userId.Hex())
		}
	})
}

// The Logos New tab reads the watched union: one row per symbol with the
// watcher count and a name taken from an entry.
func TestWatchlistWatchedSymbols_GroupsBySymbol(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("grouped", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch,
			bson.D{{Key: "_id", Value: "AAPL"}, {Key: "watchers", Value: int32(3)}, {Key: "name", Value: "Apple Inc."}},
			bson.D{{Key: "_id", Value: "TCS.NS"}, {Key: "watchers", Value: int32(1)}, {Key: "name", Value: "TCS"}}))
		got, err := New(mt.DB).Watchlist.WatchedSymbols(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Symbol != "AAPL" || got[0].Holders != 3 || got[0].Name != "Apple Inc." {
			t.Errorf("WatchedSymbols = %+v", got)
		}
	})
}

// A symbol nobody watches has no name: the caller falls back to the symbol.
func TestWatchlistSymbolName_EmptyWhenNobodyWatches(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("none", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch))
		name, err := New(mt.DB).Watchlist.SymbolName(context.Background(), "NOBODY")
		if err != nil || name != "" {
			t.Fatalf("SymbolName = %q, %v, want empty", name, err)
		}
	})
}

// pipelineStages returns the aggregate stage names of the started command.
func pipelineStages(t *testing.T, mt *mtest.T) []string {
	t.Helper()
	var names []string
	stages, err := mt.GetStartedEvent().Command.Lookup("pipeline").Array().Values()
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range stages {
		elements, _ := stage.Document().Elements()
		names = append(names, elements[0].Key())
	}
	return names
}

// Two watchers can store different names for one symbol. The New tab reads all
// symbols and company creation reads one; both must pick the same entry, so
// the oldest entry (ties by id) is ordered ahead of the $first in each.
func TestWatchlistNameSelection_IsDeterministicForBothReads(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("all symbols", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch))
		if _, err := New(mt.DB).Watchlist.WatchedSymbols(context.Background()); err != nil {
			t.Fatal(err)
		}
		stages := pipelineStages(t, mt)
		if len(stages) < 2 || stages[0] != "$sort" || stages[1] != "$group" {
			t.Errorf("all-symbols stages = %v, want a $sort before the $group", stages)
		}
	})
	mt.Run("one symbol", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch))
		if _, err := New(mt.DB).Watchlist.SymbolName(context.Background(), "AAPL"); err != nil {
			t.Fatal(err)
		}
		stages := pipelineStages(t, mt)
		if len(stages) < 3 || stages[0] != "$match" || stages[1] != "$sort" || stages[2] != "$group" {
			t.Errorf("one-symbol stages = %v, want $match, $sort, $group", stages)
		}
	})
}

// A symbol never backfilled has no marker and no rows: both read as "none",
// not as an error.
func TestSymbolPrices_EmptyReadsAreNotErrors(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("none", func(mt *mtest.T) {
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, "portfolio.symbol_history", mtest.FirstBatch),
			mtest.CreateCursorResponse(0, "portfolio.symbol_prices", mtest.FirstBatch),
		)
		store := New(mt.DB).SymbolPrices
		if _, ok, err := store.CompleteThrough(context.Background(), "TCS.NS"); err != nil || ok {
			t.Fatalf("CompleteThrough = ok %v err %v, want none", ok, err)
		}
		if _, _, ok, err := store.Window(context.Background(), "TCS.NS", time.Now()); err != nil || ok {
			t.Fatalf("Window = ok %v err %v, want none", ok, err)
		}
	})
}

// A candle's currency is stored with it, and the marker moves only from the
// date the caller read: a stale advance matches nothing.
func TestSymbolPrices_CurrencyRoundTripAndConditionalAdvance(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("currency stored", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}))
		err := New(mt.DB).SymbolPrices.Upsert(context.Background(), []domain.SymbolPrice{
			{Symbol: "TCS.NS", Date: time.Now().UTC().Truncate(24 * time.Hour), Currency: "INR", Close: 1, High: 1, Low: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		updates, _ := mt.GetStartedEvent().Command.Lookup("updates").Array().Values()
		set := updates[0].Document().Lookup("u").Document().Lookup("$set").Document()
		if currency, _ := set.Lookup("currency").StringValueOK(); currency != "INR" {
			t.Errorf("stored currency = %q, want INR: %v", currency, set)
		}
	})
	mt.Run("stale advance matches nothing", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}))
		moved, err := New(mt.DB).SymbolPrices.AdvanceCompleteThrough(context.Background(), "TCS.NS", time.Now().UTC(), time.Now().UTC())
		if err != nil || moved {
			t.Fatalf("AdvanceCompleteThrough = %v, %v, want false (nothing matched)", moved, err)
		}
		filter := mt.GetStartedEvent().Command.Lookup("updates").Array().Index(0).Value().Document().Lookup("q").Document()
		if _, ok := filter.Lookup("complete_through").TimeOK(); !ok {
			t.Errorf("advance filter = %v, want it to match the date the caller read", filter)
		}
	})
}

// A symbol is always compared by literal equality, so a user-typed value can
// never act as a query operator on the shared history collections.
func TestSymbolPrices_SymbolFilterIsLiteralEquality(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("marker read", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, "db.symbol_history", mtest.FirstBatch))
		if _, _, err := New(mt.DB).SymbolPrices.CompleteThrough(context.Background(), "TCS.NS"); err != nil {
			t.Fatal(err)
		}
		filter := mt.GetStartedEvent().Command.Lookup("filter").Document()
		if got, ok := filter.Lookup("symbol", "$eq").StringValueOK(); !ok || got != "TCS.NS" {
			t.Errorf("filter = %v, want symbol matched through $eq", filter)
		}
	})
	mt.Run("marker write", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}))
		if err := New(mt.DB).SymbolPrices.SetCompleteThrough(context.Background(), "TCS.NS", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		updates, _ := mt.GetStartedEvent().Command.Lookup("updates").Array().Values()
		filter := updates[0].Document().Lookup("q").Document()
		if got, ok := filter.Lookup("symbol", "$eq").StringValueOK(); !ok || got != "TCS.NS" {
			t.Errorf("filter = %v, want symbol matched through $eq", filter)
		}
	})
}
