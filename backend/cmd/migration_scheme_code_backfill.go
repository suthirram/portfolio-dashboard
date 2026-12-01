package cmd

import (
	"context"
	"fmt"
	"strconv"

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
	prices services.PriceFetcher
	logger *zap.Logger
}

func newSchemeCodeBackfillStep(store *persistence.Store, logger *zap.Logger) schemeCodeBackfillStep {
	return schemeCodeBackfillStep{
		store:  store,
		prices: services.NewPriceService(logger, services.NewMfapiClient()),
		logger: logger,
	}
}

func (schemeCodeBackfillStep) Version() string { return "20261201_01" }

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
			// GetQuote → Yahoo gives LongName → mfapi SearchScheme internally.
			// Same path as HoldingsService.Create so informal Script names never drive the lookup.
			quote, err := s.prices.GetQuote(ctx, holding.Symbol)
			if err != nil {
				s.logger.Warn("scheme_code backfill: price fetch failed",
					zap.String("symbol", holding.Symbol),
					zap.Error(err),
				)
				continue
			}
			matched++
			if quote.SchemeCode == nil {
				s.logger.Info("scheme_code backfill: no match from mfapi",
					zap.String("symbol", holding.Symbol),
					zap.String("script", holding.Script),
				)
				continue
			}
			if err := s.store.Holdings.SetSchemeCode(ctx, userId, holding.ID, *quote.SchemeCode); err != nil {
				return nil, fmt.Errorf("set scheme_code on %s: %w", holding.ID.Hex(), err)
			}
			written++
			s.logger.Info("scheme_code backfill: wrote",
				zap.String("symbol", holding.Symbol),
				zap.String("script", holding.Script),
				zap.Int("scheme_code", *quote.SchemeCode),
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

func schemeCodeCursor(cursor *string) *string {
	batch := 0
	if cursor != nil {
		batch, _ = strconv.Atoi(*cursor)
	}
	next := strconv.Itoa(batch + 1)
	return &next
}
