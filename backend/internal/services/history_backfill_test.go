package services

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
)

type backfillFixture struct {
	userId    primitive.ObjectID
	holding   domain.Holding
	byHolding map[primitive.ObjectID][]domain.Transaction
	backfill  *HistoryBackfill
}

// newBackfillFixture is one INR holding, TCS.NS, bought 10 for 1000 on 2 Jan.
func newBackfillFixture() backfillFixture {
	holding := domain.Holding{ID: primitive.NewObjectID(), Symbol: "TCS.NS", Script: "TCS", Currency: "INR"}
	return backfillFixture{
		userId:  primitive.NewObjectID(),
		holding: holding,
		byHolding: map[primitive.ObjectID][]domain.Transaction{
			holding.ID: {{HoldingID: holding.ID, Type: domain.TxnBuy, Date: utcDay(time.January, 2), Quantity: 10, Amount: 1000}},
		},
		backfill: &HistoryBackfill{recomputer: &SnapshotRecomputer{}},
	}
}

func (f backfillFixture) build(series map[string]closeSeries, stored map[string]storedClose, skip map[string]bool, from, to time.Time) ([]domain.PortfolioSnapshot, HistoryBackfillReport) {
	report := HistoryBackfillReport{Fallbacks: map[string]*BackfillFallback{}}
	rows := f.backfill.buildRows(f.userId, []domain.Holding{f.holding}, f.byHolding, series, stored, skip, from, to, &report)
	return rows, report
}

func tcsKey() string { return storedLineKey("TCS.NS", "INR") }

func TestBuildRows_ReplaysLedgerAsOfEachDayAtYahooClose(t *testing.T) {
	fixture := newBackfillFixture()
	series := map[string]closeSeries{tcsKey(): newCloseSeries(map[string]float64{
		"2026-01-01": 90, "2026-01-02": 100, "2026-01-05": 120, // 3–4 Jan is a weekend
	})}
	rows, report := fixture.build(series, nil, nil, utcDay(time.January, 1), utcDay(time.January, 5))

	// 1 Jan: nothing held yet, so no row.
	if report.SkippedEmpty != 1 || len(rows) != 4 {
		t.Fatalf("want 1 empty day and 4 rows, got empty=%d rows=%d", report.SkippedEmpty, len(rows))
	}
	wantCurrent := map[string]float64{"2026-01-02": 1000, "2026-01-03": 1000, "2026-01-04": 1000, "2026-01-05": 1200}
	for _, row := range rows {
		day := row.Date.Format("2006-01-02")
		if got := row.Buckets[domain.CurrencyINR].Current; got != wantCurrent[day] {
			t.Errorf("%s: current = %v, want %v", day, got, wantCurrent[day])
		}
		if got := row.Buckets[domain.CurrencyINR].Invested; got != 1000 {
			t.Errorf("%s: invested = %v, want 1000", day, got)
		}
		if row.UserID != fixture.userId {
			t.Errorf("%s: row written for another user", day)
		}
	}
	if len(report.Fallbacks) != 0 {
		t.Errorf("Yahoo priced every day; fallbacks = %v", report.Fallbacks)
	}
}

func TestBuildRows_SkipsDaysThatAlreadyHaveARow(t *testing.T) {
	fixture := newBackfillFixture()
	series := map[string]closeSeries{tcsKey(): newCloseSeries(map[string]float64{"2026-01-02": 100, "2026-01-03": 110})}
	rows, report := fixture.build(series, nil, map[string]bool{"2026-01-03": true}, utcDay(time.January, 2), utcDay(time.January, 3))

	if report.SkippedExisting != 1 || len(rows) != 1 || rows[0].Date.Format("2006-01-02") != "2026-01-02" {
		t.Fatalf("want only 2 Jan written, got %d rows, skipped=%d", len(rows), report.SkippedExisting)
	}
}

func TestBuildRows_PricesWithStoredCloseThenAverageCost(t *testing.T) {
	fixture := newBackfillFixture()
	stored := map[string]storedClose{tcsKey(): {price: 150, priceDate: "2026-02-01"}}

	rows, report := fixture.build(nil, stored, nil, utcDay(time.January, 2), utcDay(time.January, 2))
	if got := rows[0].Buckets[domain.CurrencyINR].Current; got != 1500 {
		t.Errorf("stored close: current = %v, want 1500", got)
	}
	if use := report.Fallbacks["TCS.NS"]; use == nil || use.StoredCloseDays != 1 || use.AvgCostDays != 0 {
		t.Errorf("want 1 stored-close day, got %+v", use)
	}

	rows, report = fixture.build(nil, nil, nil, utcDay(time.January, 2), utcDay(time.January, 2))
	if got := rows[0].Buckets[domain.CurrencyINR].Current; got != 1000 {
		t.Errorf("average cost: current = %v, want invested 1000", got)
	}
	if use := report.Fallbacks["TCS.NS"]; use == nil || use.AvgCostDays != 1 {
		t.Errorf("want 1 average-cost day, got %+v", use)
	}
}

func TestCloseSeriesOn_StopsCarryingAfterAWeek(t *testing.T) {
	series := newCloseSeries(map[string]float64{"2026-01-02": 100})
	if _, day, ok := series.on("2026-01-09"); !ok || day != "2026-01-02" {
		t.Errorf("7 days after the last close should still carry it, got ok=%v day=%q", ok, day)
	}
	if _, _, ok := series.on("2026-01-10"); ok {
		t.Errorf("8 days after the last close must be unpriced, not valued at a stale close")
	}
	if _, _, ok := series.on("2026-01-01"); ok {
		t.Errorf("a day before the first close must be unpriced")
	}
}

func TestStoredCloses_IgnoresZeroCloseAndUsesEarliestRow(t *testing.T) {
	line := func(close float64, priceDate string) domain.HoldingSnapshot {
		return domain.HoldingSnapshot{Symbol: "TCS.NS", Currency: "INR", ClosePrice: close, PriceDate: priceDate}
	}
	rows := []domain.PortfolioSnapshot{ // newest first, as SnapshotStore.List returns
		{Date: utcDay(time.March, 3), Lines: []domain.HoldingSnapshot{line(300, "2026-03-03")}},
		{Date: utcDay(time.March, 2), Lines: []domain.HoldingSnapshot{line(200, "2026-03-02")}},
		{Date: utcDay(time.March, 1), Lines: []domain.HoldingSnapshot{line(0, "2026-03-01")}},
	}
	got := storedCloses(rows)[tcsKey()]
	if got.price != 200 || got.priceDate != "2026-03-02" {
		t.Errorf("want the earliest non-zero close (200 on 2026-03-02), got %+v", got)
	}
}

func TestDivideBySeries_ConvertsUsdClosesToEur(t *testing.T) {
	eurUsd := newCloseSeries(map[string]float64{"2026-01-02": 1.25}) // 1 EUR = 1.25 USD
	got := divideBySeries(map[string]float64{"2026-01-02": 100, "2026-01-03": 125, "2025-12-01": 90}, eurUsd)

	if got["2026-01-02"] != 80 || got["2026-01-03"] != 100 {
		t.Errorf("USD 100 and 125 at 1.25 should be EUR 80 and 100, got %v", got)
	}
	if _, kept := got["2025-12-01"]; kept {
		t.Errorf("a day with no USD/EUR rate must be dropped, not left in USD")
	}
}

func TestIsUsListing(t *testing.T) {
	for symbol, want := range map[string]bool{"NVDA": true, "SPY": true, "TCS.NS": false, "RELIANCE.BO": false, "IUSA.SG": false} {
		if got := isUsListing(symbol); got != want {
			t.Errorf("isUsListing(%q) = %v, want %v", symbol, got, want)
		}
	}
}
