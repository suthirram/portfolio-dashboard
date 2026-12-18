package services

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"
)

// The captured responses in testdata/ (2026-12-18, summaryDetail module) show
// Yahoo's real shape: an equity carries trailingPE as {"raw": n, "fmt": "…"};
// a fund (GOLDBEES.NS) has no trailingPE key at all. The bodies below are
// synthetic edge cases Yahoo was not seen to send: an empty object, an absent
// module, and non-positive values.
const (
	peBody     = `{"quoteSummary":{"result":[{"summaryDetail":{"trailingPE":{"raw":29.43,"fmt":"29.43"},"marketCap":{"raw":9.1e12}}}],"error":null}}`
	fundBody   = `{"quoteSummary":{"result":[{"summaryDetail":{"trailingPE":{},"yield":{"raw":0.01}}}],"error":null}}`
	noPEBody   = `{"quoteSummary":{"result":[{"summaryDetail":{}}],"error":null}}`
	noModBody  = `{"quoteSummary":{"result":[{}],"error":null}}`
	noRowsBody = `{"quoteSummary":{"result":[],"error":null}}`
)

func TestParseValuation(t *testing.T) {
	testCases := []struct {
		name    string
		body    string
		want    float64 // 0 means no P/E
		wantErr bool
	}{
		{name: "has a P/E", body: peBody, want: 29.43},
		{name: "fund with an empty trailingPE", body: fundBody},
		{name: "empty summaryDetail", body: noPEBody},
		{name: "module absent", body: noModBody},
		{name: "no result rows", body: noRowsBody},
		{name: "zero is no P/E", body: `{"quoteSummary":{"result":[{"summaryDetail":{"trailingPE":{"raw":0}}}]}}`},
		{name: "negative is no P/E", body: `{"quoteSummary":{"result":[{"summaryDetail":{"trailingPE":{"raw":-4.2}}}]}}`},
		{name: "not json", body: `<html>`, wantErr: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := parseValuation("TCS.NS", []byte(testCase.body))
			if (err != nil) != testCase.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, testCase.wantErr)
			}
			switch {
			case testCase.want == 0 && got.TrailingPE != nil:
				t.Errorf("TrailingPE = %v, want none", *got.TrailingPE)
			case testCase.want != 0 && (got.TrailingPE == nil || *got.TrailingPE != testCase.want):
				t.Errorf("TrailingPE = %v, want %v", got.TrailingPE, testCase.want)
			}
		})
	}
}

// Real Yahoo responses, captured live: an equity has a P/E, a fund has none.
func TestParseValuation_CapturedYahooResponses(t *testing.T) {
	testCases := []struct {
		symbol string
		want   float64 // 0 means no P/E
	}{
		{symbol: "TCS.NS", want: 17.80457},
		{symbol: "AAPL", want: 37.641426},
		{symbol: "GOLDBEES.NS"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.symbol, func(t *testing.T) {
			body, err := os.ReadFile("testdata/quotesummary_summarydetail_" + testCase.symbol + ".json")
			if err != nil {
				t.Fatal(err)
			}
			got, err := parseValuation(testCase.symbol, body)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case testCase.want == 0 && got.TrailingPE != nil:
				t.Errorf("TrailingPE = %v, want none for a fund", *got.TrailingPE)
			case testCase.want != 0 && (got.TrailingPE == nil || *got.TrailingPE != testCase.want):
				t.Errorf("TrailingPE = %v, want %v", got.TrailingPE, testCase.want)
			}
		})
	}
}

func TestLookupValuation_ReturnsPEAndCachesSixHours(t *testing.T) {
	t.Parallel()
	fake := &fakeYahoo{body: peBody}
	service, clock := newFakeProfileService(t, fake)

	for range 2 {
		got, err := service.LookupValuation(context.Background(), "tcs.ns")
		if err != nil || got.Unavailable || got.TrailingPE == nil || *got.TrailingPE != 29.43 {
			t.Fatalf("valuation = %+v err=%v, want P/E 29.43", got, err)
		}
	}
	if _, summaries := fake.counts(); summaries != 1 {
		t.Errorf("summary calls = %d, want 1 (second lookup cached)", summaries)
	}
	clock.advance(valuationTTL + time.Minute)
	if _, err := service.LookupValuation(context.Background(), "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	if _, summaries := fake.counts(); summaries != 2 {
		t.Errorf("summary calls after the TTL = %d, want 2", summaries)
	}
}

// A fund has no P/E; that answer is cached too, or every list load would
// re-ask Yahoo about it.
func TestLookupValuation_NoPEIsCachedToo(t *testing.T) {
	t.Parallel()
	fake := &fakeYahoo{body: fundBody}
	service, _ := newFakeProfileService(t, fake)
	for range 3 {
		got, err := service.LookupValuation(context.Background(), "GOLDBEES.NS")
		if err != nil || got.Unavailable || got.TrailingPE != nil {
			t.Fatalf("valuation = %+v err=%v, want available with no P/E", got, err)
		}
	}
	if _, summaries := fake.counts(); summaries != 1 {
		t.Errorf("summary calls = %d, want 1", summaries)
	}
}

func TestLookupValuation_RejectsInvalidSymbolWithoutRequest(t *testing.T) {
	t.Parallel()
	fake := &fakeYahoo{body: peBody}
	service, _ := newFakeProfileService(t, fake)
	if _, err := service.LookupValuation(context.Background(), "a b/c"); !errors.Is(err, ErrInvalidSymbol) {
		t.Fatalf("err = %v, want ErrInvalidSymbol", err)
	}
	if crumbs, summaries := fake.counts(); crumbs != 0 || summaries != 0 {
		t.Errorf("crumb/summary calls = %d/%d, want none", crumbs, summaries)
	}
}

// A 429 is rate limiting, not a bad session: the session is kept, the P/E is
// blank, nothing is cached, and the next lookup after the pause succeeds.
func TestLookupValuation_RateLimitKeepsSessionAndIsNotCached(t *testing.T) {
	t.Parallel()
	fake := &fakeYahoo{body: peBody, summaryStatus: []int{http.StatusTooManyRequests}, retryAfter: "120"}
	service, clock := newFakeProfileService(t, fake)

	got, err := service.LookupValuation(context.Background(), "TCS.NS")
	if err != nil || !got.Unavailable || got.TrailingPE != nil {
		t.Fatalf("valuation = %+v err=%v, want unavailable", got, err)
	}
	clock.advance(121 * time.Second)
	got, err = service.LookupValuation(context.Background(), "TCS.NS")
	if err != nil || got.Unavailable || got.TrailingPE == nil {
		t.Fatalf("after the pause: %+v err=%v, want the P/E (the 429 was not cached)", got, err)
	}
	if crumbs, _ := fake.counts(); crumbs != 1 {
		t.Errorf("crumb calls = %d, want 1 (the session survived the 429)", crumbs)
	}
}

// A 401 means the cookie/crumb expired: drop the session and retry once with
// a fresh one, like profile lookups, so watchlist-only traffic recovers.
func TestLookupValuation_ExpiredSessionIsRefreshedOnce(t *testing.T) {
	t.Parallel()
	t.Run("fresh session succeeds", func(t *testing.T) {
		fake := &fakeYahoo{body: peBody, summaryStatus: []int{http.StatusUnauthorized}}
		service, _ := newFakeProfileService(t, fake)
		got, err := service.LookupValuation(context.Background(), "TCS.NS")
		if err != nil || got.Unavailable || got.TrailingPE == nil {
			t.Fatalf("valuation = %+v err=%v, want the P/E after a refresh", got, err)
		}
		if crumbs, summaries := fake.counts(); crumbs != 2 || summaries != 2 {
			t.Errorf("crumb/summary calls = %d/%d, want 2/2", crumbs, summaries)
		}
	})
	t.Run("a persistent 401 stays blank and bounded", func(t *testing.T) {
		fake := &fakeYahoo{summaryStatus: []int{http.StatusUnauthorized, http.StatusUnauthorized, http.StatusUnauthorized}}
		service, _ := newFakeProfileService(t, fake)
		got, err := service.LookupValuation(context.Background(), "TCS.NS")
		if err != nil || !got.Unavailable || got.TrailingPE != nil {
			t.Fatalf("valuation = %+v err=%v, want unavailable", got, err)
		}
		if _, summaries := fake.counts(); summaries != 2 {
			t.Errorf("summary calls = %d, want 2 (one retry)", summaries)
		}
	})
}
