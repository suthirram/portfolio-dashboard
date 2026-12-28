package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.uber.org/zap"
)

const (
	// valuationTTL is how long a P/E and P/B (or the lack of them) are reused.
	// Neither moves much intraday, and quoteSummary is one Yahoo call per
	// symbol (DD-021 D5).
	valuationTTL = 6 * time.Hour
	// valuationCacheLimit bounds the cache; at the cap, expired entries go first
	// and a new result is simply not cached.
	valuationCacheLimit = 2000
	// valuationModules are the quoteSummary modules one lookup asks for:
	// summaryDetail carries the P/E, defaultKeyStatistics the P/B. Both come
	// back in the same call, so P/B costs no extra Yahoo request.
	valuationModules = "summaryDetail,defaultKeyStatistics"
)

// Valuation is a symbol's P/E (quoteSummary summaryDetail) and P/B
// (defaultKeyStatistics), fetched together in one Yahoo call.
type Valuation struct {
	Symbol string
	// TrailingPE is nil for instruments without one (funds, ETFs, loss-makers).
	TrailingPE *float64
	// PriceToBook is nil for instruments without one (funds, ETFs, negative
	// book value).
	PriceToBook *float64
	// Unavailable means Yahoo could not be asked (rate limit, session, network);
	// the caller shows no P/E or P/B, and the result is not cached.
	Unavailable bool
}

// ValuationFetcher abstracts the P/E lookup so watchlist tests stay offline.
// Provider failures are an unavailable valuation, never an error; the only
// error is ErrInvalidSymbol.
type ValuationFetcher interface {
	LookupValuation(ctx context.Context, symbol string) (Valuation, error)
}

type valuationEntry struct {
	valuation Valuation
	expiresAt time.Time
}

// LookupValuation returns symbol's P/E from the 6 h cache, joining an in-flight
// lookup for the same symbol, or fetching it within the lookup budget. It
// reuses the profile lookup's cookie/crumb session, retry-on-rejected-session
// and 429 pause (ADR-0004), so watchlist traffic recovers from an expired
// session exactly as profile lookups do.
func (s *CompanyProfileService) LookupValuation(ctx context.Context, symbol string) (_ Valuation, retErr error) {
	ctx, span := tracer.Start(ctx, "CompanyProfileService.LookupValuation")
	defer endSpan(span, &retErr)
	normalized, err := NormalizeProfileSymbol(symbol)
	if err != nil {
		return Valuation{}, err
	}
	span.SetAttributes(attribute.String("symbol", normalized))
	if valuation, ok := s.cachedValuation(normalized); ok {
		return valuation, nil
	}
	results := s.flights.DoChan("valuation:"+normalized, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
		defer cancel()
		valuation := s.fetchValuation(fetchCtx, normalized)
		if !valuation.Unavailable {
			s.storeValuation(valuation)
		}
		return valuation, nil
	})
	select {
	case result := <-results:
		return result.Val.(Valuation), nil
	case <-ctx.Done():
		return Valuation{Symbol: normalized, Unavailable: true}, nil
	}
}

func (s *CompanyProfileService) cachedValuation(symbol string) (Valuation, bool) {
	s.valuationMu.Lock()
	defer s.valuationMu.Unlock()
	entry, ok := s.valuations[symbol]
	if !ok || !s.now().Before(entry.expiresAt) {
		return Valuation{}, false
	}
	return entry.valuation, true
}

func (s *CompanyProfileService) storeValuation(valuation Valuation) {
	s.valuationMu.Lock()
	defer s.valuationMu.Unlock()
	now := s.now()
	if s.valuations == nil {
		s.valuations = make(map[string]valuationEntry)
	}
	if _, exists := s.valuations[valuation.Symbol]; !exists && len(s.valuations) >= valuationCacheLimit {
		for symbol, entry := range s.valuations {
			if !now.Before(entry.expiresAt) {
				delete(s.valuations, symbol)
			}
		}
		if len(s.valuations) >= valuationCacheLimit {
			return
		}
	}
	s.valuations[valuation.Symbol] = valuationEntry{valuation: valuation, expiresAt: now.Add(valuationTTL)}
}

// fetchValuation runs one lookup. A 401/403 drops the session and retries once
// with a fresh one; a 429 pauses every lookup (the session is kept). Any
// failure is an unavailable valuation, logged and not cached.
func (s *CompanyProfileService) fetchValuation(ctx context.Context, symbol string) Valuation {
	logger := s.log(ctx)
	var body []byte
	var found bool
	err := retryRejectedSession(func() (attemptErr error) {
		body, found, attemptErr = s.fetchSummary(ctx, symbol, valuationModules)
		return attemptErr
	})
	if errors.Is(err, errRateLimited) {
		logger.Info("valuation lookup skipped", zap.String("symbol", symbol), zap.String("outcome", "rate_limit_pause"))
		return Valuation{Symbol: symbol, Unavailable: true}
	}
	if err != nil {
		logger.Warn("valuation lookup failed", zap.String("symbol", symbol), zap.Error(err))
		return Valuation{Symbol: symbol, Unavailable: true}
	}
	if !found {
		return Valuation{Symbol: symbol}
	}
	valuation, err := parseValuation(symbol, body)
	if err != nil {
		logger.Warn("valuation response unreadable", zap.String("symbol", symbol), zap.Error(err))
		return Valuation{Symbol: symbol, Unavailable: true}
	}
	return valuation
}

// summaryFigure is how Yahoo wraps each figure: {"raw": 29.4, "fmt": "29.40"},
// or an empty object (or no key) when it has none.
type summaryFigure struct {
	Raw *float64 `json:"raw"`
}

// positive is the figure when it is a positive finite number, else nil: a
// fund's {}, a missing key, zero or a negative ratio must show "—", never 0.
func (figure *summaryFigure) positive() *float64 {
	if figure == nil || figure.Raw == nil {
		return nil
	}
	if raw := *figure.Raw; raw > 0 && !math.IsNaN(raw) && !math.IsInf(raw, 0) {
		return &raw
	}
	return nil
}

// quoteSummaryValuation is the subset of the valuationModules we use. A fund
// gets no defaultKeyStatistics module at all (GOLDBEES.NS, captured live).
type quoteSummaryValuation struct {
	QuoteSummary struct {
		Result []struct {
			SummaryDetail *struct {
				TrailingPE *summaryFigure `json:"trailingPE"`
			} `json:"summaryDetail"`
			DefaultKeyStatistics *struct {
				PriceToBook *summaryFigure `json:"priceToBook"`
			} `json:"defaultKeyStatistics"`
		} `json:"result"`
	} `json:"quoteSummary"`
}

// parseValuation reads summaryDetail.trailingPE and
// defaultKeyStatistics.priceToBook; either can be absent on its own.
func parseValuation(symbol string, body []byte) (Valuation, error) {
	var decoded quoteSummaryValuation
	if err := json.Unmarshal(body, &decoded); err != nil {
		return Valuation{}, fmt.Errorf("decode quoteSummary: %w", err)
	}
	valuation := Valuation{Symbol: symbol}
	if len(decoded.QuoteSummary.Result) == 0 {
		return valuation, nil
	}
	result := decoded.QuoteSummary.Result[0]
	if result.SummaryDetail != nil {
		valuation.TrailingPE = result.SummaryDetail.TrailingPE.positive()
	}
	if result.DefaultKeyStatistics != nil {
		valuation.PriceToBook = result.DefaultKeyStatistics.PriceToBook.positive()
	}
	return valuation, nil
}
