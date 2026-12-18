package controllers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/services"
)

// ListWatchlist returns the caller's own watchlist; there is no user id in the
// route, so no other user's list can be asked for.
func (h *Controller) ListWatchlist(ctx context.Context, _ api.ListWatchlistRequestObject) (api.ListWatchlistResponseObject, error) {
	currentUserId, err := currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.watchlist.List(ctx, currentUserId)
	if err != nil {
		return nil, err
	}
	return api.ListWatchlist200JSONResponse(list), nil
}

func (h *Controller) AddWatchlistSymbol(ctx context.Context, request api.AddWatchlistSymbolRequestObject) (api.AddWatchlistSymbolResponseObject, error) {
	currentUserId, err := currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	var symbol string
	if request.Body != nil {
		symbol = request.Body.Symbol
	}
	item, err := h.watchlist.Add(ctx, currentUserId, symbol)
	switch {
	case err == nil:
		return api.AddWatchlistSymbol201JSONResponse(item), nil
	case errors.Is(err, services.ErrAlreadyWatched):
		message := "symbol is already on your watchlist"
		return api.AddWatchlistSymbol409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse{Error: &message}}, nil
	case errors.Is(err, services.ErrInvalidSymbol):
		message := "symbol must be 1–64 letters, digits or . - ^ = _"
		return api.AddWatchlistSymbol400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: &message}}, nil
	case errors.Is(err, services.ErrUnpriceable):
		message := "no price found for that symbol; check the ticker (for example TCS.NS or AAPL)"
		return api.AddWatchlistSymbol400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: &message}}, nil
	case errors.Is(err, services.ErrWatchlistUnavailable):
		return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "watchlist storage unavailable")
	case errors.Is(err, services.ErrWatchlistFull):
		message := fmt.Sprintf("Watchlist is full (%d). Remove a symbol to add another.", domain.WatchlistLimit)
		return api.AddWatchlistSymbol400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: &message}}, nil
	}
	return nil, err
}

func (h *Controller) RemoveWatchlistSymbol(ctx context.Context, request api.RemoveWatchlistSymbolRequestObject) (api.RemoveWatchlistSymbolResponseObject, error) {
	currentUserId, err := currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	err = h.watchlist.Remove(ctx, currentUserId, request.Symbol)
	switch {
	case err == nil:
		return api.RemoveWatchlistSymbol204Response{}, nil
	case errors.Is(err, services.ErrNotWatched):
		message := "symbol is not on your watchlist"
		return api.RemoveWatchlistSymbol404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse{Error: &message}}, nil
	}
	return nil, err
}

// GetWatchlistHistory returns the daily history of a symbol on the caller's
// own list; anything else is a 404, so the shared store cannot be browsed.
func (h *Controller) GetWatchlistHistory(ctx context.Context, request api.GetWatchlistHistoryRequestObject) (api.GetWatchlistHistoryResponseObject, error) {
	currentUserId, err := currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	var from, to *time.Time
	if request.Params.From != nil {
		from = &request.Params.From.Time
	}
	if request.Params.To != nil {
		to = &request.Params.To.Time
	}
	history, err := h.watchlist.History(ctx, currentUserId, request.Symbol, from, to)
	switch {
	case err == nil:
		return api.GetWatchlistHistory200JSONResponse(history), nil
	case errors.Is(err, services.ErrNotWatched):
		message := "symbol is not on your watchlist"
		return api.GetWatchlistHistory404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse{Error: &message}}, nil
	case errors.Is(err, services.ErrHistoryRange):
		message := "from must not be after to, and the range is at most two years"
		return api.GetWatchlistHistory400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: &message}}, nil
	}
	return nil, err
}
