package services

import (
	"context"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
)

// openingStatus reports a holding's opening-date status for the API: whether an
// opening event seeds it, and the user-set opening date (nil until the user sets
// it). Drives the dashboard's opening-date prompt.
func openingStatus(openings map[primitive.ObjectID]domain.Transaction, holdingID primitive.ObjectID) (hasOpening *bool, openingDate *openapi_types.Date) {
	opening, ok := openings[holdingID]
	hasOpening = &ok
	if ok {
		openingDate = apiDate(opening.OpeningDate)
	}
	return hasOpening, openingDate
}

// apiDate converts an optional calendar date to its API form; nil stays nil.
func apiDate(d *time.Time) *openapi_types.Date {
	if d == nil {
		return nil
	}
	return &openapi_types.Date{Time: *d}
}

// PriceFetcher abstracts PriceService. Services and mappers depend on it
// rather than the concrete type so tests can substitute a stub.
type PriceFetcher interface {
	GetPrice(ctx context.Context, symbol string) (float64, string, error)
	GetQuote(ctx context.Context, symbol string) (Quote, error)
	GetForexRate(ctx context.Context, from, to string) (float64, error)
}

// ValidCurrency reports whether s is one of the supported currency codes.
func ValidCurrency[T ~string](s T) bool { return s == "INR" || s == "EUR" }

// HoldingFromInput maps a DTO (HoldingInput) to a DBO (domain.Holding).
// Currency defaults to INR; invalid values are rejected and fall back to INR.
func HoldingFromInput(input api.HoldingInput) domain.Holding {
	h := domain.Holding{
		Script:   input.Script,
		Exchange: string(input.Exchange),
		Type:     string(input.Type),
		Currency: "INR",
	}
	if input.Symbol != nil {
		h.Symbol = *input.Symbol
	}
	if input.StocksOwned != nil {
		h.StocksOwned = *input.StocksOwned
	}
	if input.AvgCostPrice != nil {
		h.AvgCostPrice = *input.AvgCostPrice
	}
	if input.RealizedPnl != nil {
		h.RealizedPnL = *input.RealizedPnl
	}
	if input.Currency != nil && ValidCurrency(*input.Currency) {
		h.Currency = string(*input.Currency)
	}
	if input.Notes != nil {
		h.Notes = *input.Notes
	}
	return h
}

// HoldingToAPI maps a DBO (domain.Holding) to a DTO (api.Holding).
// Empty currency is normalised to INR for legacy documents.
func HoldingToAPI(h domain.Holding) api.Holding {
	id := h.ID.Hex()
	exchange := api.HoldingExchange(h.Exchange)
	holdingType := api.HoldingType(h.Type)
	currency := api.HoldingCurrency(h.Currency)
	if currency == "" {
		currency = api.HoldingCurrencyINR
	}
	return api.Holding{
		Id:             &id,
		Script:         &h.Script,
		Symbol:         &h.Symbol,
		Exchange:       &exchange,
		Type:           &holdingType,
		StocksOwned:    &h.StocksOwned,
		AvgCostPrice:   &h.AvgCostPrice,
		RealizedPnl:    &h.RealizedPnL,
		TotalDividends: &h.TotalDividends,
		Currency:       &currency,
		Notes:          &h.Notes,
		SchemeCode:     h.SchemeCode,
		Classification: ClassificationToAPI(h),
		CreatedAt:      &h.CreatedAt,
		UpdatedAt:      &h.UpdatedAt,
	}
}

// ClassificationToAPI maps a holding's classification to its DTO. A missing
// classification, or one made for an earlier symbol, reads as needs_review
// with no stale details (DD-013 §1). Empty strings stay absent.
func ClassificationToAPI(holding domain.Holding) *api.HoldingClassification {
	classification := holding.Classification
	if !classification.CurrentFor(holding.Symbol) {
		return &api.HoldingClassification{Status: api.ClassificationStatusNeedsReview}
	}
	out := &api.HoldingClassification{
		Symbol:    &classification.Symbol,
		Status:    api.HoldingClassificationStatus(classification.Status),
		CheckedAt: &classification.CheckedAt,
	}
	if classification.Source != "" {
		out.Source = new(api.HoldingClassificationSource(classification.Source))
	}
	if classification.Sector != "" {
		out.Sector = &classification.Sector
	}
	if classification.ProviderSector != "" {
		out.ProviderSector = &classification.ProviderSector
	}
	if classification.Industry != "" {
		out.Industry = &classification.Industry
	}
	if classification.SuggestedType != "" {
		out.SuggestedType = new(api.SuggestedHoldingType(classification.SuggestedType))
	}
	return out
}

// HoldingWithPriceToAPI enriches a DBO with live price data and maps to a DTO.
// All monetary values are normalised to INR; EUR equivalents are also populated.
// eurRate = 1 INR → X EUR, so 1 EUR = 1/eurRate INR.
func HoldingWithPriceToAPI(ctx context.Context, holding domain.Holding, ps PriceFetcher, eurRate float64) api.HoldingWithPrice {
	isEUR := holding.Currency == "EUR"
	currency := api.HoldingWithPriceCurrency(holding.Currency)
	if currency == "" {
		currency = api.HoldingWithPriceCurrency("INR")
	}

	var costPrice, costPriceEUR, realizedPnLEUR float64
	if isEUR {
		costPriceEUR = holding.StocksOwned * holding.AvgCostPrice
		costPrice = costPriceEUR / eurRate
		realizedPnLEUR = holding.RealizedPnL
	} else {
		costPrice = holding.StocksOwned * holding.AvgCostPrice
		costPriceEUR = costPrice * eurRate
		realizedPnLEUR = holding.RealizedPnL * eurRate
	}
	// Round monetary table values to two decimals at the response boundary.
	costPrice = round(costPrice)
	costPriceEUR = round(costPriceEUR)
	realizedPnLEUR = round(realizedPnLEUR)

	hwp := api.HoldingWithPrice{
		Id:             new(holding.ID.Hex()),
		Script:         &holding.Script,
		Symbol:         &holding.Symbol,
		Exchange:       (*api.HoldingWithPriceExchange)(&holding.Exchange),
		Type:           (*api.HoldingWithPriceType)(&holding.Type),
		StocksOwned:    &holding.StocksOwned,
		AvgCostPrice:   &holding.AvgCostPrice,
		RealizedPnl:    &holding.RealizedPnL,
		TotalDividends: &holding.TotalDividends,
		Currency:       &currency,
		Notes:          &holding.Notes,
		Classification: ClassificationToAPI(holding),
		CreatedAt:      &holding.CreatedAt,
		UpdatedAt:      &holding.UpdatedAt,
		CostPrice:      &costPrice,
		CostPriceEur:   &costPriceEUR,
		RealizedPnlEur: &realizedPnLEUR,
	}

	if holding.Symbol != "" {
		quote, priceErr := holdingQuote(ctx, ps, holding)
		price := quote.Price
		if priceErr == nil {
			hwp.PreviousClosePrice = quote.PreviousClosePrice
		}
		if priceErr != nil {
			// A failed/delisted price (Yahoo 404) is treated as a market
			// price of 0: current value 0, full cost as unrealized loss.
			// The error is still surfaced so the UI can flag the row, but
			// the numbers match the cron snapshot and summary totals.
			errMsg := priceErr.Error()
			hwp.PriceError = &errMsg
			price = 0
		}
		var currentValue, currentValueEUR, unrealizedPnL, unrealizedPnLEUR float64
		if isEUR {
			currentValueEUR = holding.StocksOwned * price
			currentValue = currentValueEUR / eurRate
			unrealizedPnLEUR = currentValueEUR - costPriceEUR
			unrealizedPnL = unrealizedPnLEUR / eurRate
		} else {
			currentValue = holding.StocksOwned * price
			unrealizedPnL = currentValue - costPrice
			currentValueEUR = currentValue * eurRate
			unrealizedPnLEUR = unrealizedPnL * eurRate
		}

		currentValue = round(currentValue)
		currentValueEUR = round(currentValueEUR)
		unrealizedPnL = round(unrealizedPnL)
		unrealizedPnLEUR = round(unrealizedPnLEUR)

		hwp.CurrentPrice = &price
		hwp.CurrentValue = &currentValue
		hwp.UnrealizedPnl = &unrealizedPnL
		hwp.CurrentValueEur = &currentValueEUR
		hwp.UnrealizedPnlEur = &unrealizedPnLEUR
	}

	return hwp
}

// TransactionFromInput maps a DTO (TransactionInput) to a DBO. UserID,
// HoldingID, Currency, ID and timestamps are set by the service.
func TransactionFromInput(input api.TransactionInput) domain.Transaction {
	t := domain.Transaction{
		Type: domain.TxnType(input.Type),
		Date: input.Date,
	}
	if input.Quantity != nil {
		t.Quantity = *input.Quantity
	}
	if input.Amount != nil {
		t.Amount = *input.Amount
		if t.Type == domain.TxnDividend {
			t.Amount = domain.RoundCents(t.Amount)
		}
	}
	if input.Ratio != nil {
		t.Ratio = *input.Ratio
	}
	if input.RealizedSeed != nil {
		t.RealizedSeed = *input.RealizedSeed
	}
	if input.Notes != nil {
		t.Notes = *input.Notes
	}
	if input.Legs != nil && len(*input.Legs) > 0 {
		t.Legs = make([]domain.TransactionLeg, 0, len(*input.Legs))
		for _, leg := range *input.Legs {
			hid, _ := primitive.ObjectIDFromHex(leg.HoldingId)
			t.Legs = append(t.Legs, domain.TransactionLeg{
				HoldingID: hid,
				Quantity:  leg.Quantity,
				Amount:    leg.Amount,
			})
		}
	}
	return t
}

// TransactionToAPI maps a DBO (domain.Transaction) to a DTO (api.Transaction).
func TransactionToAPI(t domain.Transaction) api.Transaction {
	id := t.ID.Hex()
	holdingID := t.HoldingID.Hex()
	typ := api.TransactionType(t.Type)
	currency := t.Currency
	date := t.Date
	out := api.Transaction{
		Id:           &id,
		HoldingId:    &holdingID,
		Type:         &typ,
		Date:         &date,
		Quantity:     &t.Quantity,
		Amount:       &t.Amount,
		Ratio:        &t.Ratio,
		RealizedSeed: &t.RealizedSeed,
		OpeningDate:  apiDate(t.OpeningDate),
		Currency:     &currency,
		Notes:        &t.Notes,
		CreatedAt:    &t.CreatedAt,
		UpdatedAt:    &t.UpdatedAt,
	}
	if len(t.Legs) > 0 {
		apiLegs := make([]api.TransactionLeg, 0, len(t.Legs))
		for _, leg := range t.Legs {
			apiLeg := api.TransactionLeg{
				HoldingId: leg.HoldingID.Hex(),
				Quantity:  leg.Quantity,
				Amount:    leg.Amount,
			}
			if !leg.TxnID.IsZero() {
				txnId := leg.TxnID.Hex()
				apiLeg.TxnId = &txnId
			}
			apiLegs = append(apiLegs, apiLeg)
		}
		out.Legs = &apiLegs
	}
	return out
}

// TransactionWithHoldingToAPI maps a ledger event plus its owning holding's
// labels to the all-transactions row. h is nil for an orphan event (holding
// deleted), which keeps blank labels rather than being dropped.
func TransactionWithHoldingToAPI(t domain.Transaction, h *domain.Holding) api.TransactionWithHolding {
	base := TransactionToAPI(t)
	typ := api.TransactionWithHoldingType(t.Type)
	var script, symbol string
	if h != nil {
		script, symbol = h.Script, h.Symbol
	}
	return api.TransactionWithHolding{
		Id:           base.Id,
		HoldingId:    base.HoldingId,
		Type:         &typ,
		Date:         base.Date,
		Quantity:     base.Quantity,
		Amount:       base.Amount,
		Ratio:        base.Ratio,
		RealizedSeed: base.RealizedSeed,
		OpeningDate:  base.OpeningDate,
		Currency:     base.Currency,
		Notes:        base.Notes,
		CreatedAt:    base.CreatedAt,
		UpdatedAt:    base.UpdatedAt,
		Script:       &script,
		Symbol:       &symbol,
	}
}

// UserToAPI maps a user DBO to the public DTO. Question ids are included
// only for the account itself (profile screen), not in admin listings.
func UserToAPI(u *domain.User, includeQuestionIDs bool) api.User {
	out := api.User{
		Id:                 u.ID.Hex(),
		Username:           u.UsernameDisplay,
		Name:               u.Name,
		Role:               api.UserRole(u.Role),
		Region:             u.Region,
		Disabled:           u.Disabled,
		Locked:             u.Locked,
		GoldEnabled:        u.GoldEnabled,
		Premium:            u.Premium,
		DeltaFromHistory:   u.DeltaFromHistory,
		UiRevamp:           u.EffectiveUiMode() == domain.UiModeGlass,
		UiMode:             api.UserUiMode(u.EffectiveUiMode()),
		MustChangePassword: u.MustChangePassword,
	}
	if out.Username == "" {
		out.Username = u.Username
	}
	if !u.CreatedAt.IsZero() {
		out.CreatedAt = &u.CreatedAt
	}
	out.LastLoginAt = u.LastLoginAt
	if includeQuestionIDs {
		ids := make([]string, 0, len(u.SecurityQuestions))
		for _, q := range u.SecurityQuestions {
			ids = append(ids, q.QuestionID)
		}
		out.SecurityQuestionIds = &ids
	}
	return out
}

// DividendRowToAPI maps one dividend event with its holding labels and the two
// running totals computed by buildDividendView. holding may be nil (orphan).
func DividendRowToAPI(dividend domain.Transaction, holding *domain.Holding, cumulative, holdingCumulative float64) api.DividendRow {
	var script, symbol string
	if holding != nil {
		script, symbol = holding.Script, holding.Symbol
	}
	return api.DividendRow{
		Id:                dividend.ID.Hex(),
		HoldingId:         dividend.HoldingID.Hex(),
		Script:            script,
		Symbol:            symbol,
		Date:              openapi_types.Date{Time: domain.UTCDate(dividend.Date)},
		Amount:            dividend.Amount,
		Currency:          dividend.Currency,
		Notes:             &dividend.Notes,
		Cumulative:        cumulative,
		HoldingCumulative: holdingCumulative,
	}
}

// ProfileToAPI maps a profile lookup to its DTO. The preview is provider-only:
// the sector is Yahoo's text, never an owner's rename. Empty text fields stay
// absent, not "".
func ProfileToAPI(profile CompanyProfile) api.ProfileLookup {
	lookup := api.ProfileLookup{
		Symbol:       profile.Symbol,
		LookupStatus: api.ProfileLookupLookupStatus(profile.Status),
	}
	if profile.Sector != "" {
		lookup.Sector = &profile.Sector
	}
	if profile.Industry != "" {
		lookup.Industry = &profile.Industry
	}
	if profile.SuggestedType != "" {
		lookup.SuggestedType = new(api.SuggestedHoldingType(profile.SuggestedType))
	}
	return lookup
}
