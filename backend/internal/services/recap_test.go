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

// TestRecapXirr pins how the recap assembles XIRR flows: opening value on
// Jan 1, in-year flows on their dates, closing value on the date it was
// measured, and the combined rate in INR.
func TestRecapXirr(t *testing.T) {
	jan1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	newInterim := func() *recapInterim {
		return &recapInterim{
			startValue: map[string]float64{},
			endValue:   map[string]float64{},
			cashFlows:  map[string][]cashFlow{},
		}
	}
	near := func(t *testing.T, label string, got *float64, want, tolerance float64) {
		t.Helper()
		if got == nil {
			t.Fatalf("%s: XIRR is nil, want ≈%.2f%%", label, want)
		}
		if *got < want-tolerance || *got > want+tolerance {
			t.Errorf("%s: XIRR = %.2f%%, want ≈%.2f%%", label, *got, want)
		}
	}

	t.Run("buy-and-hold with no trades still gets a rate", func(t *testing.T) {
		interim := newInterim()
		interim.startValue["INR"] = 100
		interim.endValue["INR"] = 110
		interim.endDate = dec31
		rates := recapXirr(interim, jan1, 0)
		near(t, "INR", rates["INR"], 10, 0.2)
	})

	t.Run("mid-year funding with no opening value is not a loss", func(t *testing.T) {
		interim := newInterim()
		interim.cashFlows["INR"] = []cashFlow{{Date: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), Amount: -100}}
		interim.endValue["INR"] = 100
		interim.endDate = dec31
		rates := recapXirr(interim, jan1, 0)
		near(t, "INR", rates["INR"], 0, 0.1)
	})

	t.Run("sold-out currency keeps its realised rate, combined too", func(t *testing.T) {
		interim := newInterim()
		interim.startValue["INR"] = 100
		interim.cashFlows["INR"] = []cashFlow{{Date: time.Date(2025, 7, 2, 0, 0, 0, 0, time.UTC), Amount: 110}}
		interim.endDate = dec31
		rates := recapXirr(interim, jan1, 0)
		near(t, "INR", rates["INR"], 21, 0.5)
		near(t, "combined", rates["combined"], 21, 0.5)
	})

	t.Run("closing value is dated when it was measured, not Dec 31", func(t *testing.T) {
		interim := newInterim()
		interim.startValue["INR"] = 100
		interim.endValue["INR"] = 110
		interim.endDate = time.Date(2025, 7, 2, 0, 0, 0, 0, time.UTC)
		rates := recapXirr(interim, jan1, 0)
		// +10% over half a year annualises to ≈21%, not 10%.
		near(t, "INR", rates["INR"], 21, 0.5)
	})

	t.Run("combined converts EUR flows to INR", func(t *testing.T) {
		interim := newInterim()
		interim.startValue["INR"] = 1000
		interim.endValue["INR"] = 1000
		interim.startValue["EUR"] = 10
		interim.endValue["EUR"] = 12
		interim.endDate = dec31
		rates := recapXirr(interim, jan1, 100)
		near(t, "EUR", rates["EUR"], 20, 0.5)
		// ₹2,000 → ₹2,200 in INR terms is ≈10%; unconverted it would be ≈0.2%.
		near(t, "combined", rates["combined"], 10, 0.3)
	})

	t.Run("no data yields no rates", func(t *testing.T) {
		if rates := recapXirr(newInterim(), jan1, 0); len(rates) != 0 {
			t.Errorf("rates = %v, want empty", rates)
		}
	})

	t.Run("no closing snapshot leaves held positions unrated", func(t *testing.T) {
		interim := newInterim()
		interim.startValue["INR"] = 1000
		interim.cashFlows["INR"] = []cashFlow{{Date: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), Amount: 110}}
		// endDate stays zero: the year has no snapshot to value what is still held.
		if rates := recapXirr(interim, jan1, 0); len(rates) != 0 {
			t.Errorf("rates = %v, want empty (unvalued, not sold out)", rates)
		}
	})
}

// TestRecapLoadSnapshotValues_StaleStart pins that a pre-year snapshot more
// than a week before Jan 1 is not used as the opening value (it would miss
// the flows in the gap), while the closing value records its measured date.
func TestRecapLoadSnapshotValues_StaleStart(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	jan1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC)
	snapshotDoc := func(userId primitive.ObjectID, date time.Time, current float64) bson.D {
		return bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "date", Value: primitive.NewDateTimeFromTime(date)},
			{Key: "regions", Value: bson.D{{Key: "INR", Value: bson.D{{Key: "current", Value: current}}}}},
		}
	}

	cases := []struct {
		name      string
		startDate time.Time
		wantStart float64
	}{
		{name: "fresh snapshot is used", startDate: time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), wantStart: 100},
		{name: "stale snapshot is ignored", startDate: time.Date(2024, 9, 1, 0, 0, 0, 0, time.UTC), wantStart: 0},
	}
	for _, tc := range cases {
		mt.Run(tc.name, func(mt *mtest.T) {
			userId := primitive.NewObjectID()
			endDate := time.Date(2025, 12, 14, 0, 0, 0, 0, time.UTC)
			ns := mt.DB.Name() + ".portfolio_snapshots"
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, snapshotDoc(userId, tc.startDate, 100)),
				mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, snapshotDoc(userId, endDate, 130)),
			)
			svc := NewRecapService(persistence.New(mt.DB), zap.NewNop())
			interim := &recapInterim{startValue: map[string]float64{}, endValue: map[string]float64{}}
			if err := svc.loadSnapshotValues(context.Background(), userId, jan1, dec31, interim); err != nil {
				t.Fatalf("loadSnapshotValues: %v", err)
			}
			if interim.startValue["INR"] != tc.wantStart {
				t.Errorf("startValue[INR] = %.0f, want %.0f", interim.startValue["INR"], tc.wantStart)
			}
			if interim.endValue["INR"] != 130 || !interim.endDate.Equal(endDate) {
				t.Errorf("end = %.0f on %s, want 130 on %s", interim.endValue["INR"], interim.endDate, endDate)
			}
		})
	}
}

// TestRecapOpeningFlowsAndLedgerFallback pins two flow rules: an opening event
// effective inside the year is new money (an outflow on its effective date)
// while an unset or earlier one is already in the Jan 1 value; and a currency
// sold out during the year still gets its Jan 1 cost basis from the ledger.
func TestRecapOpeningFlowsAndLedgerFallback(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	jan1 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC)
	txnDoc := func(userId, holdingId primitive.ObjectID, txnType string, quantity, amount float64, date time.Time, openingDate *time.Time) bson.D {
		doc := bson.D{
			{Key: "_id", Value: primitive.NewObjectID()},
			{Key: "user_id", Value: userId},
			{Key: "holding_id", Value: holdingId},
			{Key: "type", Value: txnType},
			{Key: "quantity", Value: quantity},
			{Key: "amount", Value: amount},
			{Key: "currency", Value: "INR"},
			{Key: "date", Value: primitive.NewDateTimeFromTime(date)},
		}
		if openingDate != nil {
			doc = append(doc, bson.E{Key: "opening_date", Value: primitive.NewDateTimeFromTime(*openingDate)})
		}
		return doc
	}

	mt.Run("only in-year openings become outflows", func(mt *mtest.T) {
		userId := primitive.NewObjectID()
		june := time.Date(2025, 6, 10, 0, 0, 0, 0, time.UTC)
		created := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
		ns := mt.DB.Name() + ".transactions"
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, ns, mtest.FirstBatch,
				txnDoc(userId, primitive.NewObjectID(), "opening", 10, 5000, june, &june),
				txnDoc(userId, primitive.NewObjectID(), "opening", 10, 9000, created, nil),
			),
		)
		svc := NewRecapService(persistence.New(mt.DB), zap.NewNop())
		interim := &recapInterim{
			capitalDeployed: map[string]float64{},
			dividendIncome:  map[string]float64{},
			cashFlows:       map[string][]cashFlow{},
		}
		if err := svc.loadTxnStats(context.Background(), userId, jan1, dec31, interim); err != nil {
			t.Fatalf("loadTxnStats: %v", err)
		}
		flows := interim.cashFlows["INR"]
		if len(flows) != 1 || flows[0].Amount != -5000 || !flows[0].Date.Equal(june) {
			t.Errorf("INR flows = %+v, want one -5000 outflow on %s (unset opening excluded)", flows, june)
		}
	})

	mt.Run("sold-out currency gets its Jan 1 basis", func(mt *mtest.T) {
		userId := primitive.NewObjectID()
		holdingId := primitive.NewObjectID()
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+".holdings", mtest.FirstBatch, bson.D{
				{Key: "_id", Value: holdingId},
				{Key: "user_id", Value: userId},
				{Key: "script", Value: "TCS"},
				{Key: "currency", Value: "INR"},
			}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.FirstBatch,
				txnDoc(userId, holdingId, "buy", 10, 1000, time.Date(2023, 5, 1, 0, 0, 0, 0, time.UTC), nil),
				txnDoc(userId, holdingId, "sell", 10, 1300, time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC), nil),
			),
		)
		svc := NewRecapService(persistence.New(mt.DB), zap.NewNop())
		interim := &recapInterim{
			startValue: map[string]float64{},
			endValue:   map[string]float64{},
			cashFlows: map[string][]cashFlow{
				"INR": {{Date: time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC), Amount: 1300}},
			},
		}
		if err := svc.loadLedgerStartValues(context.Background(), userId, jan1, interim); err != nil {
			t.Fatalf("loadLedgerStartValues: %v", err)
		}
		if interim.startValue["INR"] != 1000 {
			t.Errorf("startValue[INR] = %.0f, want 1000 (cost basis held on Jan 1)", interim.startValue["INR"])
		}
	})
}

// TestAssembleRecapStats_UnvaluedYear pins that a year without a closing
// snapshot does not report its opening value, so the recap shows its
// no-history state instead of a -100% "loss".
func TestAssembleRecapStats_UnvaluedYear(t *testing.T) {
	newInterim := func() *recapInterim {
		return &recapInterim{
			startValue:      map[string]float64{"INR": 1000},
			endValue:        map[string]float64{},
			capitalDeployed: map[string]float64{},
			dividendIncome:  map[string]float64{},
			realizedPnL:     map[string]float64{},
		}
	}

	unvalued := assembleRecapStats(2025, newInterim(), 0)
	if len(unvalued.Currencies) != 0 || unvalued.ByCurrency["combined"] != nil {
		t.Errorf("no closing snapshot: currencies = %v, combined = %+v; want no recap data", unvalued.Currencies, unvalued.ByCurrency["combined"])
	}

	valued := newInterim()
	valued.endValue["INR"] = 1100
	valued.endDate = time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	stats := assembleRecapStats(2025, valued, 0)
	if inr := stats.ByCurrency["INR"]; inr == nil || inr.StartValue != 1000 || inr.EndValue != 1100 {
		t.Errorf("valued year: INR = %+v, want start 1000, end 1100", inr)
	}
}
