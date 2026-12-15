package controllers

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/auth"
	"portfolio-dashboard/internal/services"
)

func (h *Controller) GetRecap(ctx context.Context, request api.GetRecapRequestObject) (api.GetRecapResponseObject, error) {
	caller, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNotLoggedIn
	}
	targetId := caller.ID

	if request.Params.UserId != nil && *request.Params.UserId != "" {
		if !caller.IsSuperAdmin() {
			return api.GetRecap403JSONResponse{}, nil
		}
		id, err := primitive.ObjectIDFromHex(*request.Params.UserId)
		if err != nil {
			msg := "invalid userId"
			return api.GetRecap400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: &msg}}, nil
		}
		targetId = id
	}

	if request.Year < 2000 || request.Year > 2100 {
		msg := "year out of range"
		return api.GetRecap400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: &msg}}, nil
	}

	stats, err := h.recap.Build(ctx, targetId, request.Year)
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusInternalServerError, err.Error())
	}

	return api.GetRecap200JSONResponse(recapToAPI(stats)), nil
}

func recapToAPI(stats *services.RecapStats) api.RecapResponse {
	byCurrency := make(map[string]api.CurrencyRecap, len(stats.ByCurrency))
	for key, recap := range stats.ByCurrency {
		byCurrency[key] = currencyRecapToAPI(recap)
	}
	year := stats.Year
	return api.RecapResponse{
		Year:       &year,
		Currencies: &stats.Currencies,
		ByCurrency: &byCurrency,
	}
}

func currencyRecapToAPI(r *services.CurrencyRecap) api.CurrencyRecap {
	out := api.CurrencyRecap{
		Currency:        &r.Currency,
		StartValue:      &r.StartValue,
		EndValue:        &r.EndValue,
		CapitalDeployed: &r.CapitalDeployed,
		TradeCount:      &r.TradeCount,
		NewHoldings:     &r.NewHoldings,
		DividendIncome:  &r.DividendIncome,
		RealizedPnl:     &r.RealizedPnL,
		Xirr:            r.XIRR,
	}
	if r.BestPerformer != nil {
		out.BestPerformer = holdingPerfToAPI(r.BestPerformer)
	}
	if r.WorstPerformer != nil {
		out.WorstPerformer = holdingPerfToAPI(r.WorstPerformer)
	}
	return out
}

func holdingPerfToAPI(p *services.HoldingPerf) *api.HoldingPerf {
	return &api.HoldingPerf{
		Script:    &p.Script,
		Symbol:    &p.Symbol,
		Currency:  &p.Currency,
		PctChange: &p.PctChange,
	}
}
