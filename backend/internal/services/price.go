// Package services contains domain-level services (price + forex).
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"go.opentelemetry.io/otel/attribute"

	"portfolio-dashboard/internal/domain"
)

// cachedPrice holds a price with a timestamp for TTL-based invalidation.
type cachedPrice struct {
	price              float64
	currency           string
	previousClosePrice *float64
	schemeCode         *int
	longName           string
	instrumentType     string
	dayHigh            *float64
	dayLow             *float64
	fiftyTwoWeekHigh   *float64
	fiftyTwoWeekLow    *float64
	fetchedAt          time.Time
}

// Quote is a live price in the listing's own currency. The range fields are
// pointers: Yahoo omits them for some instruments, and absent is not zero.
type Quote struct {
	Price              float64
	Currency           string
	PreviousClosePrice *float64
	InstrumentType     string
	LongName           string
	SchemeCode         *int
	DayHigh            *float64
	DayLow             *float64
	FiftyTwoWeekHigh   *float64
	FiftyTwoWeekLow    *float64
}

// PriceService fetches live quotes from Yahoo Finance with a TTL cache.
type PriceService struct {
	client   *http.Client
	baseURL  string
	mfapi    *MfapiClient
	cache    map[string]cachedPrice
	cacheMu  sync.RWMutex
	cacheTTL time.Duration
	logger   *zap.Logger
}

// NewPriceService builds a PriceService with sensible defaults.
func NewPriceService(logger *zap.Logger, mfapi *MfapiClient) *PriceService {
	return &PriceService{
		client:   &http.Client{Timeout: 12 * time.Second},
		baseURL:  "https://query1.finance.yahoo.com",
		mfapi:    mfapi,
		cache:    make(map[string]cachedPrice),
		cacheTTL: 5 * time.Minute,
		logger:   logger,
	}
}

// log returns the configured logger or a discarding one (for tests that
// construct PriceService via struct literal).
func (s *PriceService) log() *zap.Logger {
	if s.logger == nil {
		return zap.NewNop()
	}
	return s.logger
}

// yahooChartResp is the subset of the Yahoo Finance v8 chart response we use.
type yahooChartResp struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Currency           string   `json:"currency"`
				RegularMarketPrice float64  `json:"regularMarketPrice"`
				PreviousClose      *float64 `json:"previousClose"`
				ChartPreviousClose *float64 `json:"chartPreviousClose"`
				GmtOffset          int64    `json:"gmtoffset"`
				InstrumentType     string   `json:"instrumentType"`
				LongName           string   `json:"longName"`
				DayHigh            *float64 `json:"regularMarketDayHigh"`
				DayLow             *float64 `json:"regularMarketDayLow"`
				FiftyTwoWeekHigh   *float64 `json:"fiftyTwoWeekHigh"`
				FiftyTwoWeekLow    *float64 `json:"fiftyTwoWeekLow"`
			} `json:"meta"`
			// Timestamp and Indicators carry daily candles for period queries
			// (GetDailyCloses); a range=1d quote ignores them.
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Close []*float64 `json:"close"`
					High  []*float64 `json:"high"`
					Low   []*float64 `json:"low"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
		Error any `json:"error"`
	} `json:"chart"`
}

// GetPrice fetches the current price for a Yahoo Finance symbol.
// For NSE stocks append ".NS" (e.g. "TCS.NS"), for BSE append ".BO".
// US symbols are plain (e.g. "AAPL").
func (s *PriceService) GetPrice(ctx context.Context, symbol string) (_ float64, _ string, retErr error) {
	ctx, span := tracer.Start(ctx, "PriceService.GetPrice")
	span.SetAttributes(attribute.String("symbol", symbol))
	defer endSpan(span, &retErr)
	quote, err := s.GetQuote(ctx, symbol)
	return quote.Price, quote.Currency, err
}

func (s *PriceService) GetQuote(ctx context.Context, symbol string) (_ Quote, retErr error) {
	ctx, span := tracer.Start(ctx, "PriceService.GetQuote")
	span.SetAttributes(attribute.String("symbol", symbol))
	defer endSpan(span, &retErr)
	logger := s.log()
	if c, ok := s.cacheGet(symbol); ok {
		logger.Debug("price cache hit",
			zap.String("symbol", symbol),
			zap.Float64("price", c.price),
		)
		return Quote{
			Price: c.price, Currency: c.currency, PreviousClosePrice: c.previousClosePrice, SchemeCode: c.schemeCode,
			LongName: c.longName, InstrumentType: c.instrumentType, DayHigh: c.dayHigh, DayLow: c.dayLow,
			FiftyTwoWeekHigh: c.fiftyTwoWeekHigh, FiftyTwoWeekLow: c.fiftyTwoWeekLow,
		}, nil
	}

	quote, err := s.fetch(ctx, symbol)
	if err != nil {
		logger.Warn("price fetch failed",
			zap.String("symbol", symbol),
			zap.Error(err),
		)
		return Quote{}, err
	}

	s.cacheSet(symbol, quote)
	logger.Debug("price fetched",
		zap.String("symbol", symbol),
		zap.Float64("price", quote.Price),
		zap.String("currency", quote.Currency),
	)
	return quote, nil
}

// GetForexRate returns how many `to` units equal 1 `from` unit.
// e.g. GetForexRate(ctx, "INR","EUR") → ~0.011
// Fetches the inverse pair (EURINR=X) which Yahoo quotes natively, then inverts.
func (s *PriceService) GetForexRate(ctx context.Context, from, to string) (float64, error) {
	symbol := fmt.Sprintf("%s%s=X", strings.ToUpper(to), strings.ToUpper(from))
	price, _, err := s.GetPrice(ctx, symbol)
	if err != nil {
		return 0, err
	}
	if price == 0 {
		return 0, fmt.Errorf("yahoo returned zero for %s", symbol)
	}
	return 1 / price, nil
}

// GetDailyCloses returns symbol's daily closes in [from, to] keyed by the
// exchange-local trading day ("YYYY-MM-DD"). Days Yahoo has no close for
// are absent, never zero. Not cached: the backfill, the past-day snapshot
// and the user-triggered re-fetch each call it once.
func (s *PriceService) GetDailyCloses(ctx context.Context, symbol string, from, to time.Time) (_ map[string]float64, retErr error) {
	ctx, span := tracer.Start(ctx, "PriceService.GetDailyCloses")
	span.SetAttributes(attribute.String("symbol", symbol))
	defer endSpan(span, &retErr)
	endpoint := fmt.Sprintf("%s/v8/finance/chart/%s?interval=1d&period1=%d&period2=%d",
		s.baseURL, url.PathEscape(symbol), from.UTC().Unix(), to.UTC().AddDate(0, 0, 1).Unix())
	chart, err := s.fetchChart(ctx, endpoint, symbol)
	if err != nil {
		return nil, err
	}
	result := chart.Chart.Result[0]
	closes := make(map[string]float64, len(result.Timestamp))
	if len(result.Indicators.Quote) == 0 {
		return closes, nil
	}
	values := result.Indicators.Quote[0].Close
	for i, timestamp := range result.Timestamp {
		if i >= len(values) || !validPreviousClose(values[i]) {
			continue
		}
		day := time.Unix(timestamp+result.Meta.GmtOffset, 0).UTC().Format("2006-01-02")
		closes[day] = *values[i]
	}
	return closes, nil
}

// GetNavForDate returns the NAV/close for a holding on a specific date.
// For Indian MF holdings with a SchemeCode, mfapi.in is tried first.
// Falls back to Yahoo's daily-close series when mfapi has no data for that date.
func (s *PriceService) GetNavForDate(ctx context.Context, holding domain.Holding, date time.Time) (float64, bool, error) {
	logger := s.log()
	dateStr := date.UTC().Format("2006-01-02")
	if holding.SchemeCode != nil && s.mfapi != nil {
		nav, ok, err := s.mfapi.GetNav(ctx, *holding.SchemeCode, dateStr)
		switch {
		case err != nil:
			logger.Warn("mfapi NAV fetch failed; falling back to Yahoo",
				zap.String("symbol", holding.Symbol),
				zap.Int("scheme_code", *holding.SchemeCode),
				zap.String("date", dateStr),
				zap.Error(err),
			)
		case ok:
			logger.Debug("NAV from mfapi", zap.String("symbol", holding.Symbol), zap.String("date", dateStr), zap.Float64("nav", nav))
			return nav, true, nil
		default:
			logger.Debug("mfapi has no NAV for date; falling back to Yahoo",
				zap.String("symbol", holding.Symbol),
				zap.Int("scheme_code", *holding.SchemeCode),
				zap.String("date", dateStr),
			)
		}
	}
	// Yahoo fallback: fetch a week's closes and pick the requested day.
	closes, err := s.GetDailyCloses(ctx, holding.Symbol, date.AddDate(0, 0, -1), date.AddDate(0, 0, 1))
	if err != nil {
		return 0, false, err
	}
	if price, ok := closes[dateStr]; ok {
		logger.Debug("NAV from Yahoo fallback", zap.String("symbol", holding.Symbol), zap.String("date", dateStr), zap.Float64("nav", price))
		return price, true, nil
	}
	return 0, false, nil
}

func (s *PriceService) cacheGet(symbol string) (cachedPrice, bool) {
	s.cacheMu.RLock()
	defer s.cacheMu.RUnlock()
	c, ok := s.cache[symbol]
	if !ok || time.Since(c.fetchedAt) >= s.cacheTTL {
		return cachedPrice{}, false
	}
	return c, true
}

func (s *PriceService) cacheSet(symbol string, quote Quote) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	s.cache[symbol] = cachedPrice{
		price: quote.Price, currency: quote.Currency, previousClosePrice: quote.PreviousClosePrice, schemeCode: quote.SchemeCode,
		longName: quote.LongName, instrumentType: quote.InstrumentType, dayHigh: quote.DayHigh, dayLow: quote.DayLow,
		fiftyTwoWeekHigh: quote.FiftyTwoWeekHigh, fiftyTwoWeekLow: quote.FiftyTwoWeekLow,
		fetchedAt: time.Now(),
	}
}

func (s *PriceService) fetch(ctx context.Context, symbol string) (_ Quote, retErr error) {
	ctx, span := tracer.Start(ctx, "PriceService.fetch")
	defer endSpan(span, &retErr)
	endpoint := fmt.Sprintf("%s/v8/finance/chart/%s?interval=1d&range=1d",
		s.baseURL, url.PathEscape(symbol))
	yr, err := s.fetchChart(ctx, endpoint, symbol)
	if err != nil {
		return Quote{}, err
	}
	meta := yr.Chart.Result[0].Meta
	previousClose := meta.PreviousClose
	if !validPreviousClose(previousClose) {
		previousClose = meta.ChartPreviousClose
	}
	if !validPreviousClose(previousClose) {
		previousClose = nil
	}
	quote := Quote{
		Price:              meta.RegularMarketPrice,
		Currency:           meta.Currency,
		PreviousClosePrice: previousClose,
		InstrumentType:     meta.InstrumentType,
		LongName:           meta.LongName,
		DayHigh:            meta.DayHigh,
		DayLow:             meta.DayLow,
		FiftyTwoWeekHigh:   meta.FiftyTwoWeekHigh,
		FiftyTwoWeekLow:    meta.FiftyTwoWeekLow,
	}
	if meta.InstrumentType == "MUTUALFUND" && s.mfapi != nil && isIndianMF(symbol) {
		logger := s.log()
		if code, ok, err := s.mfapi.SearchScheme(ctx, meta.LongName); err != nil {
			logger.Warn("scheme_code lookup failed", zap.String("symbol", symbol), zap.String("name", meta.LongName), zap.Error(err))
		} else if !ok {
			logger.Debug("scheme_code not found in mfapi", zap.String("symbol", symbol), zap.String("name", meta.LongName))
		} else {
			quote.SchemeCode = &code
			logger.Info("scheme_code resolved", zap.String("symbol", symbol), zap.Int("scheme_code", code))
		}
	}
	return quote, nil
}

// isIndianMF reports whether symbol is a BSE/NSE-listed mutual fund ticker.
func isIndianMF(symbol string) bool {
	return len(symbol) > 3 &&
		(symbol[len(symbol)-3:] == ".BO" || symbol[len(symbol)-3:] == ".NS")
}

func validPreviousClose(price *float64) bool {
	return price != nil && *price > 0 && !math.IsNaN(*price) && !math.IsInf(*price, 0)
}

// fetchChart performs the Yahoo chart GET and decodes the shared response,
// guaranteeing at least one Result entry. Both fetch (regularMarketPrice) and
// GetClose (daily candles) build on it.
func (s *PriceService) fetchChart(ctx context.Context, endpoint, symbol string) (yahooChartResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return yahooChartResp{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cookie", "GUC=AQEBCAFm")

	resp, err := s.client.Do(req)
	if err != nil {
		return yahooChartResp{}, fmt.Errorf("fetch %s: %w", symbol, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return yahooChartResp{}, fmt.Errorf("yahoo status %d for %s: %s", resp.StatusCode, symbol, string(body))
	}

	var yr yahooChartResp
	if err := json.NewDecoder(resp.Body).Decode(&yr); err != nil {
		return yahooChartResp{}, fmt.Errorf("decode %s: %w", symbol, err)
	}
	if len(yr.Chart.Result) == 0 {
		return yahooChartResp{}, fmt.Errorf("no quote result for %s", symbol)
	}
	return yr, nil
}

// GetHistory returns symbol's daily candles for a Yahoo chart range ("1y",
// "1mo"), oldest first, dates in the exchange's own trading days. Not cached:
// the backfill and the daily append call it once per symbol.
func (s *PriceService) GetHistory(ctx context.Context, symbol, rangeParam string) (_ ChartHistory, retErr error) {
	ctx, span := tracer.Start(ctx, "PriceService.GetHistory")
	span.SetAttributes(attribute.String("symbol", symbol))
	defer endSpan(span, &retErr)
	endpoint := fmt.Sprintf("%s/v8/finance/chart/%s?interval=1d&range=%s",
		s.baseURL, url.PathEscape(symbol), url.QueryEscape(rangeParam))
	chart, err := s.fetchChart(ctx, endpoint, symbol)
	if err != nil {
		return ChartHistory{}, err
	}
	return parseChartHistory(symbol, chart), nil
}
