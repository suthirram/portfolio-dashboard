package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
)

// storedYear fills n daily rows ending 2026-12-17 for symbol; the extremes sit
// at the TCS.NS fixture's 52-week figures (3350 / 1976.8).
func storedYear(store *memorySymbolStore, rows int) {
	const symbol = "TCS.NS"
	end := dayOf("2026-12-17")
	for index := range rows {
		date := end.AddDate(0, 0, -index)
		price := domain.SymbolPrice{Symbol: symbol, Date: date, Close: 2500, High: 2600, Low: 2400}
		switch index {
		case 10:
			price.High = 3350
		case 20:
			price.Low = 1976.8
		}
		store.rows[symbol+"|"+date.Format("2006-01-02")] = price
	}
	store.marker[symbol] = end
}

func watchedWithPrices(t *testing.T, quote Quote) (*WatchlistService, *memorySymbolStore, primitive.ObjectID) {
	t.Helper()
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": quote}}
	service, store := newWatchlistTest(prices)
	service.now = func() time.Time { return dayOf("2026-12-18") }
	userId := primitive.NewObjectID()
	store.entries = append(store.entries, domain.WatchlistEntry{UserId: userId, Symbol: "TCS.NS", Name: "TCS"})
	history := newMemorySymbolStore()
	service.SetPriceHistory(history)
	return service, history, userId
}

func yahooQuote() Quote {
	high, low := 9999.0, 1.0 // deliberately different from the stored extremes
	return Quote{Price: 2540, Currency: "INR", FiftyTwoWeekHigh: &high, FiftyTwoWeekLow: &low}
}

// A covered symbol's 52-week range comes from stored rows, not Yahoo.
func TestWatchlistList_CoveredSymbolUsesStoredFiftyTwoWeekRange(t *testing.T) {
	service, history, userId := watchedWithPrices(t, yahooQuote())
	storedYear(history, 250)

	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	row := list.Items[0]
	if row.FiftyTwoWeekHigh == nil || *row.FiftyTwoWeekHigh != 3350 || row.FiftyTwoWeekLow == nil || *row.FiftyTwoWeekLow != 1976.8 {
		t.Errorf("52-week = %v..%v, want the stored 1976.8..3350", row.FiftyTwoWeekLow, row.FiftyTwoWeekHigh)
	}
}

// Today's live range extends the stored window: a new high today shows today.
func TestWatchlistList_LiveDayRangeExtendsTheStoredWindow(t *testing.T) {
	quote := yahooQuote()
	dayHigh, dayLow := 3400.0, 1900.0
	quote.DayHigh, quote.DayLow = &dayHigh, &dayLow
	service, history, userId := watchedWithPrices(t, quote)
	storedYear(history, 250)

	list, err := service.List(context.Background(), userId)
	if err != nil {
		t.Fatal(err)
	}
	row := list.Items[0]
	if *row.FiftyTwoWeekHigh != 3400 || *row.FiftyTwoWeekLow != 1900 {
		t.Errorf("52-week = %v..%v, want the live day range merged in", *row.FiftyTwoWeekLow, *row.FiftyTwoWeekHigh)
	}
}

// Too few rows, or a repair still pending, keeps Yahoo's range: a partial
// local window must never replace the real 52-week figures (PRD §4.12).
func TestWatchlistList_UncoveredSymbolKeepsYahooFiftyTwoWeekRange(t *testing.T) {
	testCases := []struct {
		name  string
		setup func(*memorySymbolStore)
	}{
		{"only 100 rows", func(store *memorySymbolStore) { storedYear(store, 100) }},
		{"stale marker", func(store *memorySymbolStore) {
			storedYear(store, 250)
			store.marker["TCS.NS"] = dayOf("2026-11-01")
		}},
		{"repair flagged (no marker)", func(store *memorySymbolStore) {
			storedYear(store, 250)
			delete(store.marker, "TCS.NS")
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, history, userId := watchedWithPrices(t, yahooQuote())
			testCase.setup(history)
			list, err := service.List(context.Background(), userId)
			if err != nil {
				t.Fatal(err)
			}
			if row := list.Items[0]; *row.FiftyTwoWeekHigh != 9999 || *row.FiftyTwoWeekLow != 1 {
				t.Errorf("52-week = %v..%v, want Yahoo's 1..9999", *row.FiftyTwoWeekLow, *row.FiftyTwoWeekHigh)
			}
		})
	}
}

func TestWatchlistHistory_OnlyForSymbolsTheCallerWatches(t *testing.T) {
	service, history, userId := watchedWithPrices(t, yahooQuote())
	storedYear(history, 5)

	got, err := service.History(context.Background(), userId, "tcs.ns", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Symbol != "TCS.NS" || len(got.Points) != 5 {
		t.Fatalf("history = %+v, want 5 points", got)
	}
	for index := 1; index < len(got.Points); index++ {
		if !got.Points[index-1].Date.Before(got.Points[index].Date.Time) {
			t.Errorf("points not oldest first: %v", got.Points)
		}
	}
	if _, err := service.History(context.Background(), primitive.NewObjectID(), "TCS.NS", nil, nil); !errors.Is(err, ErrNotWatched) {
		t.Errorf("another user's symbol = %v, want ErrNotWatched", err)
	}
	if _, err := service.History(context.Background(), userId, "INFY.NS", nil, nil); !errors.Is(err, ErrNotWatched) {
		t.Errorf("an unwatched symbol = %v, want ErrNotWatched", err)
	}
}

func TestWatchlistHistory_RangeRules(t *testing.T) {
	service, history, userId := watchedWithPrices(t, yahooQuote())
	storedYear(history, 30)
	from, to := dayOf("2026-12-10"), dayOf("2026-12-15")

	got, err := service.History(context.Background(), userId, "TCS.NS", &from, &to)
	if err != nil || len(got.Points) != 6 {
		t.Fatalf("window = %d points, err %v, want the 6 days 10..15", len(got.Points), err)
	}
	if _, err := service.History(context.Background(), userId, "TCS.NS", &to, &from); !errors.Is(err, ErrHistoryRange) {
		t.Errorf("reversed range = %v, want ErrHistoryRange", err)
	}
	tooEarly := dayOf("2020-01-01")
	if _, err := service.History(context.Background(), userId, "TCS.NS", &tooEarly, &to); !errors.Is(err, ErrHistoryRange) {
		t.Errorf("a range over two years = %v, want ErrHistoryRange", err)
	}
}
