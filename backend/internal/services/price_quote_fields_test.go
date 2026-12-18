package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// tcsMeta is the chart meta Yahoo returned for TCS.NS on 2026-12-18 (DD-021 §1).
const tcsMeta = `{"currency":"INR","regularMarketPrice":2540,"regularMarketDayHigh":2540,"regularMarketDayLow":2468.3,` +
	`"fiftyTwoWeekHigh":3350,"fiftyTwoWeekLow":1976.8,"longName":"Tata Consultancy Services Limited","instrumentType":"EQUITY"}`

func serveMeta(t *testing.T, meta string, calls *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		*calls++
		if _, err := writer.Write([]byte(`{"chart":{"result":[{"meta":` + meta + `}]}}`)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
}

func TestGetQuote_CarriesRangeFieldsAndNameThroughCache(t *testing.T) {
	calls := 0
	server := serveMeta(t, tcsMeta, &calls)
	defer server.Close()
	service := newTestPriceService(server.URL)

	// The second call is the cache hit a Test-then-Add flow takes: the name
	// and ranges must survive it, or Add would store an empty name.
	for attempt := range 2 {
		quote, err := service.GetQuote(context.Background(), "TCS.NS")
		if err != nil {
			t.Fatal(err)
		}
		if quote.LongName != "Tata Consultancy Services Limited" {
			t.Errorf("attempt %d: LongName = %q", attempt, quote.LongName)
		}
		// The watchlist skips the P/E lookup for funds by instrument type, on a
		// cache hit as much as on a fresh fetch.
		if quote.InstrumentType != "EQUITY" {
			t.Errorf("attempt %d: InstrumentType = %q, want EQUITY", attempt, quote.InstrumentType)
		}
		if quote.DayLow == nil || *quote.DayLow != 2468.3 || quote.DayHigh == nil || *quote.DayHigh != 2540 {
			t.Errorf("attempt %d: day range = %v..%v", attempt, quote.DayLow, quote.DayHigh)
		}
		if quote.FiftyTwoWeekHigh == nil || *quote.FiftyTwoWeekHigh != 3350 || quote.FiftyTwoWeekLow == nil || *quote.FiftyTwoWeekLow != 1976.8 {
			t.Errorf("attempt %d: 52-week range = %v..%v", attempt, quote.FiftyTwoWeekLow, quote.FiftyTwoWeekHigh)
		}
	}
	if calls != 1 {
		t.Errorf("Yahoo called %d times, want 1 (second call must be cached)", calls)
	}
}

func TestGetQuote_AbsentRangeFieldsStayNil(t *testing.T) {
	calls := 0
	server := serveMeta(t, `{"currency":"INR","regularMarketPrice":105}`, &calls)
	defer server.Close()
	quote, err := newTestPriceService(server.URL).GetQuote(context.Background(), "TCS.NS")
	if err != nil {
		t.Fatal(err)
	}
	if quote.DayHigh != nil || quote.DayLow != nil || quote.FiftyTwoWeekHigh != nil || quote.FiftyTwoWeekLow != nil {
		t.Errorf("absent range fields must be nil, got %+v", quote)
	}
}
