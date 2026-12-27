package persistence

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"portfolio-dashboard/internal/domain"
)

// SymbolPriceStore owns symbol_prices (one doc per symbol per trading day) and
// symbol_history (one doc per symbol with its complete_through marker), both
// unscoped by design: they hold market data shared by every watcher
// (DD-021 §3.1). Nothing here touches portfolio_snapshots.
type SymbolPriceStore struct {
	prices  *mongo.Collection
	history *mongo.Collection
}

// Upsert stores prices keyed on (symbol, date); re-running changes nothing.
func (s *SymbolPriceStore) Upsert(ctx context.Context, prices []domain.SymbolPrice) error {
	if len(prices) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	models := make([]mongo.WriteModel, len(prices))
	for index, price := range prices {
		models[index] = mongo.NewUpdateOneModel().
			SetFilter(bson.M{"symbol": symbolEquals(price.Symbol), "date": price.Date}).
			SetUpdate(bson.M{"$set": price}).
			SetUpsert(true)
	}
	_, err := s.prices.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false))
	return err
}

// symbolEquals matches a symbol by literal equality. The symbol reaches this
// store from a user-typed ticker; wrapping it in $eq means a value shaped like
// a query operator (a map such as {"$ne": ""}) is compared as a plain value
// and can never widen the filter, whatever the caller validated.
func symbolEquals(symbol string) bson.M {
	return bson.M{"$eq": symbol}
}

// Range returns symbol's daily rows in [from, to], oldest first.
func (s *SymbolPriceStore) Range(ctx context.Context, symbol string, from, to time.Time) ([]domain.SymbolPrice, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	cursor, err := s.prices.Find(ctx,
		bson.M{"symbol": symbolEquals(symbol), "date": bson.M{"$gte": from, "$lte": to}},
		options.Find().SetSort(bson.D{{Key: "date", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var out []domain.SymbolPrice
	if err := cursor.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CountSince is the number of rows on or after since.
func (s *SymbolPriceStore) CountSince(ctx context.Context, symbol string, since time.Time) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	count, err := s.prices.CountDocuments(ctx, bson.M{"symbol": symbolEquals(symbol), "date": bson.M{"$gte": since}})
	return int(count), err
}

// Window is the highest high and lowest low on or after since; ok is false
// when there are no rows.
func (s *SymbolPriceStore) Window(ctx context.Context, symbol string, since time.Time) (high, low float64, ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	cursor, err := s.prices.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"symbol": symbolEquals(symbol), "date": bson.M{"$gte": since}}}},
		{{Key: "$group", Value: bson.M{"_id": nil, "high": bson.M{"$max": "$high"}, "low": bson.M{"$min": "$low"}}}},
	})
	if err != nil {
		return 0, 0, false, err
	}
	var rows []struct {
		High float64 `bson:"high"`
		Low  float64 `bson:"low"`
	}
	if err := cursor.All(ctx, &rows); err != nil || len(rows) == 0 {
		return 0, 0, false, err
	}
	return rows[0].High, rows[0].Low, true, nil
}

type historyMarker struct {
	Symbol          string    `bson:"symbol"`
	CompleteThrough time.Time `bson:"complete_through"`
}

// CompleteThrough is the date up to which symbol's history is known gap-free;
// ok is false when none is known (never backfilled, or flagged for repair).
func (s *SymbolPriceStore) CompleteThrough(ctx context.Context, symbol string) (date time.Time, ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var marker historyMarker
	err = s.history.FindOne(ctx, bson.M{"symbol": symbolEquals(symbol)}).Decode(&marker)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return time.Time{}, false, nil
	}
	if err != nil || marker.CompleteThrough.IsZero() {
		return time.Time{}, false, err
	}
	return marker.CompleteThrough, true, nil
}

// SetCompleteThrough records date as the end of known-complete history. Call
// it only after a repair or backfill that loaded up to date succeeded.
func (s *SymbolPriceStore) SetCompleteThrough(ctx context.Context, symbol string, date time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.history.UpdateOne(ctx, bson.M{"symbol": symbolEquals(symbol)},
		bson.M{"$set": bson.M{"complete_through": date}}, options.Update().SetUpsert(true))
	return err
}

// AdvanceCompleteThrough moves the marker from one expected date to another and
// reports whether it did. The update matches the date the caller read, so a
// decision computed from a stale read (another run flagged a split or moved
// the marker meanwhile) is rejected instead of undoing it.
func (s *SymbolPriceStore) AdvanceCompleteThrough(ctx context.Context, symbol string, from, to time.Time) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	result, err := s.history.UpdateOne(ctx,
		bson.M{"symbol": symbolEquals(symbol), "complete_through": from},
		bson.M{"$set": bson.M{"complete_through": to}})
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

// UnsetCompleteThrough clears the marker, so the symbol needs repair again.
func (s *SymbolPriceStore) UnsetCompleteThrough(ctx context.Context, symbol string) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_, err := s.history.UpdateOne(ctx, bson.M{"symbol": symbolEquals(symbol)}, bson.M{"$unset": bson.M{"complete_through": ""}})
	return err
}
