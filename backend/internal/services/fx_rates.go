package services

import (
	"context"
	"sort"
	"time"

	"portfolio-dashboard/internal/domain"
)

// eurInrSymbol is Yahoo's EUR→INR pair: INR per 1 EUR.
const eurInrSymbol = "EURINR=X"

// DailyCloser fetches a symbol's daily closes (PriceService.GetDailyCloses).
type DailyCloser interface {
	GetDailyCloses(ctx context.Context, symbol string, from, to time.Time) (map[string]float64, error)
}

// sortedDays is a close series' trading days in order, for rateOn.
func sortedDays(closes map[string]float64) []string {
	days := make([]string, 0, len(closes))
	for day := range closes {
		days = append(days, day)
	}
	sort.Strings(days)
	return days
}

// rateOn is the rate for date from a close series: the close on that day,
// else the last close before it (a weekend or holiday, carried with its own
// fx_date, not flagged). No close on or before date is unknown and flagged.
// Shared by the past-day snapshot run and the backfill (PD-059).
func rateOn(days []string, closes map[string]float64, date string) domain.FxRate {
	rate, day, ok := closeOn(days, closes, date)
	if !ok {
		return domain.FxRate{Carried: true}
	}
	return domain.FxRate{EurInr: &rate, FxDate: day}
}

// closeOn is the close on date from a close series, else the last close
// before it, with the trading day that close belongs to. ok is false when the
// series has no close on or before date. Shared by rateOn and the history
// backfill, which prices stocks from the same kind of series.
func closeOn(days []string, closes map[string]float64, date string) (value float64, day string, ok bool) {
	index := sort.SearchStrings(days, date)
	if index < len(days) && days[index] == date {
		return closes[date], date, true
	}
	if index == 0 {
		return 0, "", false
	}
	previous := days[index-1]
	return closes[previous], previous, true
}
