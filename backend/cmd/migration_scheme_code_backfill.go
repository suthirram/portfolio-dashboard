package cmd

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

// schemeCodeBatch is how many holdings one batch processes. mfapi.in has no
// documented rate limit, but 50 sequential searches per batch is conservative.
const schemeCodeBatch = 50

// schemeCodeBackfillStep is the tracked migration that stamps AMFI scheme
// codes onto existing Indian MF/ETF holdings that have none. For each holding
// it calls GetQuote (Yahoo → mfapi) the same way HoldingsService.Create does,
// so the LongName Yahoo returns drives the mfapi search rather than the
// user-entered Script field (which can be informal, e.g. "Nifty Next 50 ICICI pru").
// Holdings where mfapi returns no match are logged and left nil; a re-run will
// retry them (the filter still matches). The cursor is a stringified batch count.
type schemeCodeBackfillStep struct {
	store  *persistence.Store
	prices *services.PriceService
	mfapi  *services.MfapiClient
	logger *zap.Logger
}

func newSchemeCodeBackfillStep(store *persistence.Store, logger *zap.Logger) schemeCodeBackfillStep {
	mfapi := services.NewMfapiClient(logger)
	return schemeCodeBackfillStep{
		store:  store,
		prices: services.NewPriceService(logger, mfapi),
		mfapi:  mfapi,
		logger: logger,
	}
}

func (schemeCodeBackfillStep) Version() string { return "20261201_06" }

func (s schemeCodeBackfillStep) Run(ctx context.Context, cursor *string) (*string, error) {
	userIds, err := sectorBackfillUsers(ctx, s.store.Users, primitive.ObjectID{})
	if err != nil {
		return nil, err
	}

	total, matched, written := 0, 0, 0
	for _, userId := range userIds {
		holdings, err := s.store.Holdings.ListMFWithoutSchemeCode(ctx, userId)
		if err != nil {
			return nil, fmt.Errorf("list holdings for user %s: %w", userId.Hex(), err)
		}
		for _, holding := range holdings {
			total++
			if total > schemeCodeBatch {
				// Save progress: return a cursor so the runner calls us again.
				return schemeCodeCursor(cursor), nil
			}
			// Fetch Yahoo quote to get the proper LongName (e.g. "ICICI Prudential
			// Nifty Next 50 Index Fund - Direct Plan - Growth"). This is more
			// reliable than holding.Script (user-entered, often informal).
			// We call mfapi.SearchScheme directly with LongName, bypassing the
			// instrumentType gate in GetQuote — the DB type already tells us this
			// is an ETF/MF and should have a scheme code.
			quote, err := s.prices.GetQuote(ctx, holding.Symbol)
			if err != nil {
				s.logger.Warn("scheme_code backfill: price fetch failed",
					zap.String("symbol", holding.Symbol),
					zap.Error(err),
				)
				continue
			}
			matched++
			searchTerm := quote.LongName
			if searchTerm == "" {
				searchTerm = holding.Script
			}
			// 0P... Yahoo tickers give abbreviated LongNames (e.g. "UTI Nifty 50
			// Index Fund Dir Gr"). Three attempts in order:
			//   1. Full LongName
			//   2. First 5 words of LongName (strips trailing "Dir Gr", "Idx DirGr")
			//   3. holding.Script (user-entered; informal but often recognisable)
			code, ok, err := s.searchWithFallback(ctx, searchTerm, holding.Script)
			if err != nil {
				s.logger.Warn("scheme_code backfill: mfapi search failed",
					zap.String("symbol", holding.Symbol),
					zap.String("search_term", searchTerm),
					zap.Error(err),
				)
				continue
			}
			if !ok {
				s.logger.Info("scheme_code backfill: no match from mfapi",
					zap.String("symbol", holding.Symbol),
					zap.String("search_term", searchTerm),
				)
				continue
			}
			if err := s.store.Holdings.SetSchemeCode(ctx, userId, holding.ID, code); err != nil {
				return nil, fmt.Errorf("set scheme_code on %s: %w", holding.ID.Hex(), err)
			}
			written++
			s.logger.Info("scheme_code backfill: wrote",
				zap.String("symbol", holding.Symbol),
				zap.String("search_term", searchTerm),
				zap.Int("scheme_code", code),
			)
		}
	}

	s.logger.Info("scheme_code backfill batch done",
		zap.Int("candidates", total),
		zap.Int("searched", matched),
		zap.Int("written", written),
	)
	return nil, nil // nil cursor = step complete
}

// searchWithFallback tries up to three queries in order, returning on the first
// hit. This handles 0P Yahoo tickers whose LongName Yahoo abbreviates:
//  1. full LongName
//  2. first 5 words (strips trailing "Dir Gr", "Idx DirGr", etc.)
//  3. user-entered script (informal but often recognisable by mfapi)
func (s schemeCodeBackfillStep) searchWithFallback(ctx context.Context, longName, script string) (int, bool, error) {
	for _, term := range searchCandidates(longName, script) {
		code, ok, err := s.mfapi.SearchScheme(ctx, term)
		if err != nil {
			return 0, false, err
		}
		if ok {
			return code, true, nil
		}
	}
	return 0, false, nil
}

func searchCandidates(longName, script string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(longName)
	words := strings.Fields(longName)
	if len(words) > 5 {
		add(strings.Join(words[:5], " "))
	}
	add(script)
	return out
}

func schemeCodeCursor(cursor *string) *string {
	batch := 0
	if cursor != nil {
		batch, _ = strconv.Atoi(*cursor)
	}
	next := strconv.Itoa(batch + 1)
	return &next
}
