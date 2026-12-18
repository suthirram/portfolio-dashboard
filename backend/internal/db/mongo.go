// Package db owns the MongoDB connection and index management.
package db

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"

	"portfolio-dashboard/internal/domain"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.opentelemetry.io/contrib/instrumentation/go.mongodb.org/mongo-driver/mongo/otelmongo"
)

// Connect dials MongoDB and verifies the connection with a Ping.
func Connect(ctx context.Context, uri string, logger *zap.Logger) (*mongo.Client, error) {
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetMonitor(otelmongo.NewMonitor()))
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, nil); err != nil {
		return nil, err
	}
	logger.Info("mongodb connected")
	return client, nil
}

// EnsureIndexes creates the indexes for all collections (DD-001 §2).
func EnsureIndexes(ctx context.Context, database *mongo.Database, logger *zap.Logger) error {
	var failures []error
	for col, models := range map[string][]mongo.IndexModel{
		"holdings": {
			{Keys: bson.D{{Key: "symbol", Value: 1}}},
			{Keys: bson.D{{Key: "exchange", Value: 1}}},
			// per-user listing sorted by script; replaces the old {script:1}
			// sort index (redundant once everything is user-scoped, DD-001 §2.3)
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "script", Value: 1}}},
		},
		// Company logos (DD-020 §1): a symbol links to at most one company
		// (unique multikey); media references keep ByMedia off a scan.
		"companies": {
			{Keys: bson.D{{Key: "symbols", Value: 1}}, Options: options.Index().SetUnique(true)},
			{Keys: bson.D{{Key: "state", Value: 1}}},
			{Keys: bson.D{{Key: "media_id", Value: 1}}},
			{Keys: bson.D{{Key: "pending.media_id", Value: 1}}},
		},
		"media": {
			{Keys: bson.D{{Key: "hash", Value: 1}}, Options: options.Index().SetUnique(true)},
		},
		// Watchlist (DD-021 §3): one entry per (user, symbol), and one per
		// (user, slot) so the database enforces the 50-symbol cap even for
		// concurrent adds. The names let the store tell the two apart.
		"watchlist": {
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "symbol", Value: 1}}, Options: options.Index().SetUnique(true).SetName(domain.WatchlistSymbolIndex)},
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "slot", Value: 1}}, Options: options.Index().SetUnique(true).SetName(domain.WatchlistSlotIndex)},
			// the Logos New tab's union of watched symbols (PR 4)
			{Keys: bson.D{{Key: "symbol", Value: 1}}},
		},
		// Shared symbol history (DD-021 §3.1): one row per symbol per trading
		// day, kept forever (no TTL), and one marker per symbol.
		"symbol_prices": {
			{Keys: bson.D{{Key: "symbol", Value: 1}, {Key: "date", Value: 1}}, Options: options.Index().SetUnique(true)},
		},
		"symbol_history": {
			{Keys: bson.D{{Key: "symbol", Value: 1}}, Options: options.Index().SetUnique(true)},
		},
		"users": {
			{Keys: bson.D{{Key: "username", Value: 1}}, Options: options.Index().SetUnique(true)},
			// bootstrap check + super-admin "list admins" view
			{Keys: bson.D{{Key: "role", Value: 1}}},
			// region-scoped user listing for admins
			{Keys: bson.D{{Key: "region", Value: 1}, {Key: "role", Value: 1}}},
		},
		"sessions": {
			// bulk-invalidate on password change
			{Keys: bson.D{{Key: "user_id", Value: 1}}},
			// TTL auto-expiry; expires_at is an absolute deadline
			{Keys: bson.D{{Key: "expires_at", Value: 1}},
				Options: options.Index().SetExpireAfterSeconds(0)},
		},
		"transactions": {
			// per-holding ledger replay, ordered by trade date (FIFO).
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "holding_id", Value: 1}, {Key: "date", Value: 1}}},
			// cascade delete when a holding is removed.
			{Keys: bson.D{{Key: "holding_id", Value: 1}}},
			// portfolio-wide ledger listing (DD-004 §2.3). Keys mirror
			// ListByUser's full sort — date THEN created_at — so Mongo walks
			// the index instead of blocking-sorting same-day events. Both
			// descend so the index reverse-scans for the ascending sort.
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "date", Value: -1}, {Key: "created_at", Value: -1}}},
			// dividend tab + import window (DD-005 §2.2): equality on
			// user_id, type, currency, then dividendOrder's keys in order.
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "type", Value: 1}, {Key: "currency", Value: 1}, {Key: "date", Value: 1}, {Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}},
		},
		"portfolio_snapshots": {
			// at most one row per (user, UTC midnight). Also powers the
			// month query `user_id = X AND date BETWEEN start AND end`
			// (DD-002 §2.2).
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "date", Value: -1}},
				Options: options.Index().SetUnique(true)},
			// supports the snapshot job's "everyone who needs a row for date D"
			// scan.
			{Keys: bson.D{{Key: "date", Value: 1}}},
		},
		"portfolio_overall": {
			// one document per (user, UTC midnight); powers the overall
			// chart's range read (DD-015 §2.2).
			{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "date", Value: -1}},
				Options: options.Index().SetUnique(true)},
		},
	} {
		names, err := database.Collection(col).Indexes().CreateMany(ctx, models)
		if err != nil {
			// Keep going: one failing collection must not leave the rest
			// (the watchlist's cap indexes) uncreated, in map order.
			failures = append(failures, fmt.Errorf("%s: %w", col, err))
			continue
		}
		logger.Info("mongodb indexes ensured",
			zap.String("collection", col),
			zap.Any("indexes", names),
		)
	}
	return errors.Join(failures...)
}
