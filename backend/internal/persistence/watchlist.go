package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"portfolio-dashboard/internal/domain"
)

// ErrWatchlistFull is returned by Insert when every one of the user's
// domain.WatchlistLimit slots is taken.
var ErrWatchlistFull = errors.New("store: watchlist is full")

// WatchlistStore owns the watchlist collection (DD-021 §3). Symbols are in
// domain.CanonicalSymbol form. Every method but WatchedSymbols is scoped to
// one user by construction.
type WatchlistStore struct {
	col *mongo.Collection
}

// ListByUser returns userId's entries, oldest first.
func (s *WatchlistStore) ListByUser(ctx context.Context, userId primitive.ObjectID) ([]domain.WatchlistEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	cursor, err := s.col.Find(ctx, bson.M{"user_id": userId}, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var out []domain.WatchlistEntry
	if err := cursor.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Exists reports whether userId already watches symbol.
func (s *WatchlistStore) Exists(ctx context.Context, userId primitive.ObjectID, symbol string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	count, err := s.col.CountDocuments(ctx, bson.M{"user_id": userId, "symbol": symbol}, options.Count().SetLimit(1))
	return count > 0, err
}

// Insert stores entry in the lowest free slot of its user's list, setting
// Slot and Id. A taken slot (duplicate key on the slot index) moves on to the
// next one; the same symbol twice is ErrDuplicate; no free slot is
// ErrWatchlistFull. The unique indexes, not a count, enforce both rules, so
// two concurrent adds of different symbols at 49 entries cannot both succeed.
func (s *WatchlistStore) Insert(ctx context.Context, entry *domain.WatchlistEntry) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	for slot := 1; slot <= domain.WatchlistLimit; slot++ {
		entry.Slot = slot
		result, err := s.col.InsertOne(ctx, entry)
		if err == nil {
			if id, ok := result.InsertedID.(primitive.ObjectID); ok {
				entry.Id = id
			}
			return nil
		}
		if !mongo.IsDuplicateKeyError(err) {
			return err
		}
		if strings.Contains(err.Error(), domain.WatchlistSymbolIndex) {
			return ErrDuplicate
		}
		if !strings.Contains(err.Error(), domain.WatchlistSlotIndex) {
			return err
		}
	}
	return ErrWatchlistFull
}

// Delete removes userId's entry for symbol, freeing its slot; ErrNotFound when
// the user does not watch it.
func (s *WatchlistStore) Delete(ctx context.Context, userId primitive.ObjectID, symbol string) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	result, err := s.col.DeleteOne(ctx, bson.M{"user_id": userId, "symbol": symbol})
	if err != nil {
		return err
	}
	if result.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteByUser removes every entry userId watches; other users' entries for
// the same symbols are untouched. Part of account deletion (PRD-001 §6).
func (s *WatchlistStore) DeleteByUser(ctx context.Context, userId primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.col.DeleteMany(ctx, bson.M{"user_id": userId})
	return err
}

// ErrWatchlistIndexMissing means a unique index the cap depends on is absent.
var ErrWatchlistIndexMissing = errors.New("store: watchlist unique index missing")

// VerifyIndexes confirms both unique indexes exist. The 50-symbol cap is
// enforced only by them: without the slot index every insert would succeed at
// slot 1, so writes must not be accepted until this returns nil.
func (s *WatchlistStore) VerifyIndexes(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	specs, err := s.col.Indexes().ListSpecifications(ctx)
	if err != nil {
		return err
	}
	unique := map[string]bool{}
	for _, spec := range specs {
		if spec.Unique != nil && *spec.Unique {
			unique[spec.Name] = true
		}
	}
	for _, name := range []string{domain.WatchlistSymbolIndex, domain.WatchlistSlotIndex} {
		if !unique[name] {
			return fmt.Errorf("%w: %s", ErrWatchlistIndexMissing, name)
		}
	}
	return nil
}

// WatchedSymbols lists every symbol any user watches with its watcher count
// (in SymbolCount.Holders) and a display name taken from an entry. Unscoped
// on purpose, like HoldingStore.HeldSymbols: only the super admin's Logos page
// calls it, after its role check, so watched symbols reach the New tab without
// a suggestion (PRD-021).
func (s *WatchlistStore) WatchedSymbols(ctx context.Context) ([]SymbolCount, error) {
	return s.watchedSymbols(ctx, "")
}

// SymbolName is the name a watcher's entry carries for symbol (upper-case),
// empty when nobody watches it; the fallback when no holder named the symbol.
func (s *WatchlistStore) SymbolName(ctx context.Context, symbol string) (string, error) {
	counts, err := s.watchedSymbols(ctx, symbol)
	if err != nil || len(counts) == 0 {
		return "", err
	}
	return counts[0].Name, nil
}

func (s *WatchlistStore) watchedSymbols(ctx context.Context, only string) ([]SymbolCount, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	pipeline := mongo.Pipeline{}
	if only != "" {
		pipeline = append(pipeline, bson.D{{Key: "$match", Value: bson.M{"symbol": only}}})
	}
	// Oldest entry first, ties by id, so $first is the same name on every read:
	// the New tab (all symbols) and a company created for one symbol must agree
	// even when two watchers stored different names.
	pipeline = append(pipeline,
		bson.D{{Key: "$sort", Value: bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}}},
		bson.D{{Key: "$group", Value: bson.M{"_id": "$symbol", "watchers": bson.M{"$sum": 1}, "name": bson.M{"$first": "$name"}}}},
		bson.D{{Key: "$sort", Value: bson.M{"_id": 1}}},
	)
	cursor, err := s.col.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Symbol   string `bson:"_id"`
		Watchers int    `bson:"watchers"`
		Name     string `bson:"name"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]SymbolCount, len(rows))
	for index, row := range rows {
		out[index] = SymbolCount{Symbol: row.Symbol, Holders: row.Watchers, Name: row.Name}
	}
	return out, nil
}
