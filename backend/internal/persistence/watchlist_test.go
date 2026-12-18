package persistence

import (
	"context"
	"errors"
	"testing"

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
