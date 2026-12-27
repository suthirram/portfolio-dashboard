package controllers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/auth"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

type memoryWatchlist struct {
	entries []domain.WatchlistEntry
	// indexErr, when set, is what VerifyIndexes reports (a missing index).
	indexErr error
}

func (m *memoryWatchlist) VerifyIndexes(context.Context) error { return m.indexErr }

func (m *memoryWatchlist) ListByUser(_ context.Context, userId primitive.ObjectID) ([]domain.WatchlistEntry, error) {
	var out []domain.WatchlistEntry
	for _, entry := range m.entries {
		if entry.UserId == userId {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (m *memoryWatchlist) Exists(ctx context.Context, userId primitive.ObjectID, symbol string) (bool, error) {
	list, _ := m.ListByUser(ctx, userId)
	for _, entry := range list {
		if entry.Symbol == symbol {
			return true, nil
		}
	}
	return false, nil
}

func (m *memoryWatchlist) Insert(ctx context.Context, entry *domain.WatchlistEntry) error {
	if list, _ := m.ListByUser(ctx, entry.UserId); len(list) >= domain.WatchlistLimit {
		return persistence.ErrWatchlistFull
	}
	m.entries = append(m.entries, *entry)
	return nil
}

func (m *memoryWatchlist) Delete(_ context.Context, userId primitive.ObjectID, symbol string) error {
	for index, entry := range m.entries {
		if entry.UserId == userId && entry.Symbol == symbol {
			m.entries = append(m.entries[:index], m.entries[index+1:]...)
			return nil
		}
	}
	return persistence.ErrNotFound
}

type noHoldings struct{}

func (noHoldings) ListByUser(context.Context, primitive.ObjectID) ([]domain.Holding, error) {
	return nil, nil
}

type listedPrices struct{ symbols map[string]bool }

func (p listedPrices) GetPrice(context.Context, string) (float64, string, error) {
	return 1, "INR", nil
}
func (p listedPrices) GetForexRate(context.Context, string, string) (float64, error) {
	return 1, nil
}
func (p listedPrices) GetQuote(_ context.Context, symbol string) (services.Quote, error) {
	if !p.symbols[symbol] {
		return services.Quote{}, errors.New("no quote")
	}
	return services.Quote{Price: 10, Currency: "INR", LongName: symbol + " Ltd"}, nil
}

func watchlistController(symbols ...string) (*Controller, context.Context) {
	known := map[string]bool{}
	for _, symbol := range symbols {
		known[symbol] = true
	}
	controller := &Controller{watchlist: services.NewWatchlistService(&memoryWatchlist{}, noHoldings{}, listedPrices{known}, nil, zap.NewNop())}
	user := &domain.User{ID: primitive.NewObjectID(), Username: "alice", Role: domain.RoleUser}
	return controller, auth.WithUser(context.Background(), user)
}

func addSymbol(controller *Controller, ctx context.Context, symbol string) (api.AddWatchlistSymbolResponseObject, error) {
	return controller.AddWatchlistSymbol(ctx, api.AddWatchlistSymbolRequestObject{Body: &api.AddWatchlistRequest{Symbol: symbol}})
}

func TestAddWatchlistSymbol_StatusCodes(t *testing.T) {
	controller, ctx := watchlistController("TCS.NS")

	if response, err := addSymbol(controller, ctx, "tcs.ns"); err != nil {
		t.Fatal(err)
	} else if _, ok := response.(api.AddWatchlistSymbol201JSONResponse); !ok {
		t.Errorf("first add = %T, want 201", response)
	}
	if response, _ := addSymbol(controller, ctx, "TCS.NS"); fmt.Sprintf("%T", response) != "api.AddWatchlistSymbol409JSONResponse" {
		t.Errorf("duplicate add = %T, want 409", response)
	}
	if response, _ := addSymbol(controller, ctx, "NOPE.NS"); fmt.Sprintf("%T", response) != "api.AddWatchlistSymbol400JSONResponse" {
		t.Errorf("unpriceable add = %T, want 400", response)
	}
	if response, _ := addSymbol(controller, ctx, "a b"); fmt.Sprintf("%T", response) != "api.AddWatchlistSymbol400JSONResponse" {
		t.Errorf("invalid add = %T, want 400", response)
	}
}

func TestAddWatchlistSymbol_FullListSaysToRemoveOne(t *testing.T) {
	symbols := []string{"EXTRA"}
	for index := range domain.WatchlistLimit {
		symbols = append(symbols, fmt.Sprintf("SYM%d", index))
	}
	controller, ctx := watchlistController(symbols...)
	for index := range domain.WatchlistLimit {
		if _, err := addSymbol(controller, ctx, fmt.Sprintf("SYM%d", index)); err != nil {
			t.Fatal(err)
		}
	}
	response, err := addSymbol(controller, ctx, "EXTRA")
	if err != nil {
		t.Fatal(err)
	}
	full, ok := response.(api.AddWatchlistSymbol400JSONResponse)
	if !ok || full.Error == nil || !strings.Contains(*full.Error, "Watchlist is full (50). Remove a symbol to add another.") {
		t.Fatalf("51st add = %#v, want 400 with the remove-one message", response)
	}
	// Removing one makes room.
	if _, err := controller.RemoveWatchlistSymbol(ctx, api.RemoveWatchlistSymbolRequestObject{Symbol: "SYM0"}); err != nil {
		t.Fatal(err)
	}
	if response, _ := addSymbol(controller, ctx, "EXTRA"); fmt.Sprintf("%T", response) != "api.AddWatchlistSymbol201JSONResponse" {
		t.Errorf("add after a remove = %T, want 201", response)
	}
}

func TestRemoveWatchlistSymbol_StatusCodes(t *testing.T) {
	controller, ctx := watchlistController("TCS.NS")
	if _, err := addSymbol(controller, ctx, "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	if response, _ := controller.RemoveWatchlistSymbol(ctx, api.RemoveWatchlistSymbolRequestObject{Symbol: "TCS.NS"}); fmt.Sprintf("%T", response) != "api.RemoveWatchlistSymbol204Response" {
		t.Errorf("remove = %T, want 204", response)
	}
	if response, _ := controller.RemoveWatchlistSymbol(ctx, api.RemoveWatchlistSymbolRequestObject{Symbol: "TCS.NS"}); fmt.Sprintf("%T", response) != "api.RemoveWatchlistSymbol404JSONResponse" {
		t.Errorf("second remove = %T, want 404", response)
	}
}

// Watchlists are private: another user's list is empty and cannot be touched.
func TestWatchlist_IsPrivatePerUser(t *testing.T) {
	controller, aliceCtx := watchlistController("TCS.NS")
	if _, err := addSymbol(controller, aliceCtx, "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	bobCtx := auth.WithUser(context.Background(), &domain.User{ID: primitive.NewObjectID(), Username: "bob", Role: domain.RoleUser})

	response, err := controller.ListWatchlist(bobCtx, api.ListWatchlistRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	if list := response.(api.ListWatchlist200JSONResponse); len(list.Items) != 0 || list.Limit != domain.WatchlistLimit {
		t.Errorf("bob sees %+v, want an empty list with the limit", list)
	}
	if response, _ := controller.RemoveWatchlistSymbol(bobCtx, api.RemoveWatchlistSymbolRequestObject{Symbol: "TCS.NS"}); fmt.Sprintf("%T", response) != "api.RemoveWatchlistSymbol404JSONResponse" {
		t.Errorf("bob removing alice's symbol = %T, want 404", response)
	}
}

func TestWatchlist_RequiresLogin(t *testing.T) {
	controller, _ := watchlistController()
	if _, err := controller.ListWatchlist(context.Background(), api.ListWatchlistRequestObject{}); err == nil {
		t.Error("anonymous list must fail")
	}
}

// With the cap's unique indexes missing, an add is a 503, never an uncapped
// write.
func TestAddWatchlistSymbol_503WhenCapIndexesMissing(t *testing.T) {
	store := &memoryWatchlist{indexErr: errors.New("index missing")}
	controller := &Controller{watchlist: services.NewWatchlistService(store, noHoldings{}, listedPrices{map[string]bool{"TCS.NS": true}}, nil, zap.NewNop())}
	user := &domain.User{ID: primitive.NewObjectID(), Username: "alice", Role: domain.RoleUser}
	_, err := addSymbol(controller, auth.WithUser(context.Background(), user), "TCS.NS")
	var httpErr *echo.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Code != http.StatusServiceUnavailable {
		t.Fatalf("err = %v, want a 503", err)
	}
	if len(store.entries) != 0 {
		t.Errorf("stored %d entries with the indexes missing", len(store.entries))
	}
}

// History is readable only for symbols on the caller's own list: an unwatched
// symbol and another user's symbol are both 404, a bad range is 400.
func TestGetWatchlistHistory_StatusCodes(t *testing.T) {
	controller, ctx := watchlistController("TCS.NS")
	if _, err := addSymbol(controller, ctx, "TCS.NS"); err != nil {
		t.Fatal(err)
	}
	if response, err := controller.GetWatchlistHistory(ctx, api.GetWatchlistHistoryRequestObject{Symbol: "TCS.NS"}); err != nil {
		t.Fatal(err)
	} else if _, ok := response.(api.GetWatchlistHistory200JSONResponse); !ok {
		t.Errorf("watched symbol = %T, want 200", response)
	}
	if response, _ := controller.GetWatchlistHistory(ctx, api.GetWatchlistHistoryRequestObject{Symbol: "INFY.NS"}); fmt.Sprintf("%T", response) != "api.GetWatchlistHistory404JSONResponse" {
		t.Errorf("unwatched symbol = %T, want 404", response)
	}
	otherUser := auth.WithUser(context.Background(), &domain.User{ID: primitive.NewObjectID(), Username: "bob", Role: domain.RoleUser})
	if response, _ := controller.GetWatchlistHistory(otherUser, api.GetWatchlistHistoryRequestObject{Symbol: "TCS.NS"}); fmt.Sprintf("%T", response) != "api.GetWatchlistHistory404JSONResponse" {
		t.Errorf("another user's symbol = %T, want 404", response)
	}
	from, to := openapi_types.Date{Time: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}, openapi_types.Date{Time: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	params := api.GetWatchlistHistoryParams{From: &from, To: &to}
	if response, _ := controller.GetWatchlistHistory(ctx, api.GetWatchlistHistoryRequestObject{Symbol: "TCS.NS", Params: params}); fmt.Sprintf("%T", response) != "api.GetWatchlistHistory400JSONResponse" {
		t.Errorf("reversed range = %T, want 400", response)
	}
}
