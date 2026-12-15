package services

import (
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
)

// TestRecapService_AggregatesYear verifies the core financial aggregation by
// testing each helper function individually (avoids errgroup mock-ordering).
func TestRecapService_AggregatesYear(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("loadTxnStats accumulates capital deployed and dividends", func(mt *mtest.T) {
		userId := primitive.NewObjectID()
		holdingId := primitive.NewObjectID()
		store := persistence.New(mt.DB)

		buyDoc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: "buy"},
			{Key: "quantity", Value: 10.0},
			{Key: "amount", Value: 10000.0},
			{Key: "currency", Value: "INR"},
			{Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC))},
			{Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			{Key: "updated_at", Value: primitive.NewDateTimeFromTime(time.Now())},
		}
		divDoc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: "dividend"},
			{Key: "amount", Value: 500.0},
			{Key: "currency", Value: "INR"},
			{Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC))},
			{Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			{Key: "updated_at", Value: primitive.NewDateTimeFromTime(time.Now())},
		}

		mt.AddMockResponses(
			mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, buyDoc, divDoc),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
		)

		svc := NewRecapService(store, zap.NewNop())
		interim := &recapInterim{
			capitalDeployed: map[string]float64{},
			dividendIncome:  map[string]float64{},
			realizedPnL:     map[string]float64{},
			cashFlows:       map[string][]cashFlow{},
		}
		from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC)
		if err := svc.loadTxnStats(context.Background(), userId, from, to, interim); err != nil {
			t.Fatalf("loadTxnStats: %v", err)
		}

		if interim.capitalDeployed["INR"] != 10000.0 {
			t.Errorf("capitalDeployed[INR] = %.2f, want 10000.00", interim.capitalDeployed["INR"])
		}
		if interim.dividendIncome["INR"] != 500.0 {
			t.Errorf("dividendIncome[INR] = %.2f, want 500.00", interim.dividendIncome["INR"])
		}
		if interim.tradeCount != 1 {
			t.Errorf("tradeCount = %d, want 1 (buy only; dividend is not a trade)", interim.tradeCount)
		}
		if len(interim.sellHoldingIds) != 0 {
			t.Errorf("sellHoldingIds len = %d, want 0", len(interim.sellHoldingIds))
		}
		if interim.realizedPnL["INR"] != 0.0 {
			t.Errorf("realizedPnL = %.2f, want 0.00 (no sells)", interim.realizedPnL["INR"])
		}
	})

	mt.Run("opening baseline retained when OpeningDate is unset", func(mt *mtest.T) {
		// Opening entered in 2026 (default creation time) but position began in 2024.
		// A 2025 sell must still see the ₹10,000 cost basis even though the opening
		// txn.Date (2026) > endCutoff (2026-01-01). asOfLedger retains the opening
		// unconditionally when OpeningDate is nil.
		userId := primitive.NewObjectID()
		holdingId := primitive.NewObjectID()
		store := persistence.New(mt.DB)

		openingDoc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: "opening"},
			{Key: "quantity", Value: 10.0},
			{Key: "amount", Value: 10000.0},
			{Key: "currency", Value: "INR"},
			// Date is 2026 (migration time) — after endCutoff; must still be included.
			{Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))},
			{Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			{Key: "updated_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			// opening_date absent (nil) — timeless baseline.
		}
		sellDoc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: "sell"},
			{Key: "quantity", Value: 1.0},
			{Key: "amount", Value: 900.0},
			{Key: "currency", Value: "INR"},
			{Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))},
			{Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			{Key: "updated_at", Value: primitive.NewDateTimeFromTime(time.Now())},
		}

		// loadRealizedPnL — ListByHolding for the sell holding: opening + sell
		mt.AddMockResponses(
			mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, openingDoc, sellDoc),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
		)

		svc := NewRecapService(store, zap.NewNop())
		interim := &recapInterim{
			realizedPnL:    map[string]float64{},
			sellHoldingIds: []primitive.ObjectID{holdingId},
		}
		jan1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		jan1Next := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := svc.loadRealizedPnL(context.Background(), userId, jan1, jan1Next, interim); err != nil {
			t.Fatalf("loadRealizedPnL: %v", err)
		}

		// With opening retained: 1 share sold at ₹900, basis ₹1,000 → loss of ₹100.
		// Without opening (filtering on Date): ErrOversell discarded, P&L = ₹0.
		const wantPnL = -100.0
		if interim.realizedPnL["INR"] != wantPnL {
			t.Errorf("realizedPnL[INR] = %.2f, want %.2f (opening retained despite 2026 Date)", interim.realizedPnL["INR"], wantPnL)
		}
	})

	mt.Run("realized PnL uses avg-cost basis not proceeds", func(mt *mtest.T) {
		userId := primitive.NewObjectID()
		holdingId := primitive.NewObjectID()
		store := persistence.New(mt.DB)

		// Buy 10 shares for ₹10,000 (avg cost ₹1,000/share).
		// Sell 1 share for ₹900 → loss of ₹100 (not a gain of ₹900).
		buyDoc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: "buy"},
			{Key: "quantity", Value: 10.0},
			{Key: "amount", Value: 10000.0},
			{Key: "currency", Value: "INR"},
			{Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC))},
			{Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			{Key: "updated_at", Value: primitive.NewDateTimeFromTime(time.Now())},
		}
		sellDoc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: "sell"},
			{Key: "quantity", Value: 1.0},
			{Key: "amount", Value: 900.0},
			{Key: "currency", Value: "INR"},
			{Key: "date", Value: primitive.NewDateTimeFromTime(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))},
			{Key: "created_at", Value: primitive.NewDateTimeFromTime(time.Now())},
			{Key: "updated_at", Value: primitive.NewDateTimeFromTime(time.Now())},
		}

		mt.AddMockResponses(
			mtest.CreateCursorResponse(1, mt.DB.Name()+".transactions", mtest.FirstBatch, buyDoc, sellDoc),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.NextBatch),
		)

		svc := NewRecapService(store, zap.NewNop())
		interim := &recapInterim{
			realizedPnL:    map[string]float64{},
			sellHoldingIds: []primitive.ObjectID{holdingId},
		}
		jan1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		jan1Next := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := svc.loadRealizedPnL(context.Background(), userId, jan1, jan1Next, interim); err != nil {
			t.Fatalf("loadRealizedPnL: %v", err)
		}

		// Sell ₹900 proceeds − ₹1,000 avg cost basis = −₹100 realized loss.
		// A naïve "sum sell amounts" implementation would return +₹900.
		const wantPnL = -100.0
		if interim.realizedPnL["INR"] != wantPnL {
			t.Errorf("realizedPnL[INR] = %.2f, want %.2f (proceeds minus avg-cost basis)", interim.realizedPnL["INR"], wantPnL)
		}
	})
}
