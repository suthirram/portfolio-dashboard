package services

import (
	"context"
	"errors"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
)

// ErrHistoryRange rejects a from/to window that is reversed or longer than
// two years.
var ErrHistoryRange = errors.New("invalid history range")

// watchlistHistoryMaxDays caps one history read (two years).
const watchlistHistoryMaxDays = 731

// priceHistoryReader is the shared symbol-history surface the watchlist reads
// (SymbolPriceStore).
type priceHistoryReader interface {
	Range(ctx context.Context, symbol string, from, to time.Time) ([]domain.SymbolPrice, error)
	CountSince(ctx context.Context, symbol string, since time.Time) (int, error)
	Window(ctx context.Context, symbol string, since time.Time) (high, low float64, ok bool, err error)
	CompleteThrough(ctx context.Context, symbol string) (time.Time, bool, error)
}

// SetPriceHistory attaches the stored history; nil keeps every row's 52-week
// range on Yahoo's figures and makes History return no points.
func (s *WatchlistService) SetPriceHistory(reader priceHistoryReader) { s.priceHistory = reader }

// History returns the daily candles of a symbol the caller watches. A symbol
// that is not on the caller's list is ErrNotWatched, so the shared store
// cannot be browsed by guessing symbols. Defaults to the last 365 days.
func (s *WatchlistService) History(ctx context.Context, currentUserId primitive.ObjectID, symbol string, from, to *time.Time) (_ api.WatchlistHistory, retErr error) {
	ctx, span := tracer.Start(ctx, "WatchlistService.History")
	defer endSpan(span, &retErr)
	symbol, err := NormalizeProfileSymbol(symbol)
	if err != nil {
		return api.WatchlistHistory{}, ErrNotWatched
	}
	watched, err := s.store.Exists(ctx, currentUserId, symbol)
	if err != nil {
		return api.WatchlistHistory{}, err
	}
	if !watched {
		return api.WatchlistHistory{}, ErrNotWatched
	}
	end := domain.UTCDate(s.now())
	if to != nil {
		end = domain.UTCDate(*to)
	}
	start := end.AddDate(0, 0, -domain.SymbolWindowDays)
	if from != nil {
		start = domain.UTCDate(*from)
	}
	if start.After(end) || end.Sub(start) > time.Duration(watchlistHistoryMaxDays)*24*time.Hour {
		return api.WatchlistHistory{}, ErrHistoryRange
	}
	out := api.WatchlistHistory{Symbol: symbol, Points: []api.WatchlistHistoryPoint{}}
	if s.priceHistory == nil {
		return out, nil
	}
	rows, err := s.priceHistory.Range(ctx, symbol, start, end)
	if err != nil {
		return api.WatchlistHistory{}, err
	}
	for _, row := range rows {
		out.Points = append(out.Points, api.WatchlistHistoryPoint{
			Date: openapi_types.Date{Time: row.Date}, Close: row.Close, High: row.High, Low: row.Low,
		})
	}
	return out, nil
}

// storedRange is the 52-week high/low from stored daily rows, merged with
// today's live price and day range, but only when the symbol is covered (no
// repair pending and enough rows): otherwise ok is false and Yahoo's meta
// figures stay the source. Both are daily highs and lows, so they agree.
func (s *WatchlistService) storedRange(ctx context.Context, symbol string, quote Quote) (high, low float64, ok bool) {
	if s.priceHistory == nil {
		return 0, 0, false
	}
	logger := s.log(ctx)
	completeThrough, _, err := s.priceHistory.CompleteThrough(ctx, symbol)
	if err != nil {
		logger.Warn("watchlist stored range skipped", zap.String("symbol", symbol), zap.Error(err))
		return 0, 0, false
	}
	today := domain.UTCDate(s.now())
	since := today.AddDate(0, 0, -domain.SymbolWindowDays)
	rows, err := s.priceHistory.CountSince(ctx, symbol, since)
	if err != nil || !isCovered(completeThrough, rows, today) {
		return 0, 0, false
	}
	high, low, found, err := s.priceHistory.Window(ctx, symbol, since)
	if err != nil || !found {
		return 0, 0, false
	}
	high, low = max(high, quote.Price), min(low, quote.Price)
	if quote.DayHigh != nil {
		high = max(high, *quote.DayHigh)
	}
	if quote.DayLow != nil {
		low = min(low, *quote.DayLow)
	}
	return high, low, true
}
