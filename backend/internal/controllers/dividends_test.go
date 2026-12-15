package controllers

import (
	"testing"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
)

// The tab query pins the caller, type=dividend and the requested currency.
func TestListDividends_ScopedToCallerAndCurrency(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("EUR tab", func(mt *mtest.T) {
		caller := regionalAdmin("india")
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.FirstBatch),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".holdings", mtest.FirstBatch),
		)
		handler := newIntegrationHandler(mt, &mockPriceFetcher{})
		response, err := handler.ListDividends(userCtx(caller), api.ListDividendsRequestObject{Params: api.ListDividendsParams{Currency: "EUR"}})
		if err != nil {
			t.Fatalf("ListDividends: %v", err)
		}
		if _, ok := response.(api.ListDividends200JSONResponse); !ok {
			t.Fatalf("response = %T, want 200", response)
		}
		filter := findFilter(t, mt) // first find = the transactions query
		if got := filter.Lookup("type").StringValue(); got != "dividend" {
			t.Errorf("type filter = %q, want dividend", got)
		}
		if got := filter.Lookup("currency").StringValue(); got != "EUR" {
			t.Errorf("currency filter = %q, want EUR", got)
		}
		if got := filter.Lookup("user_id").ObjectID(); got != caller.ID {
			t.Errorf("user_id = %s, want caller %s", got.Hex(), caller.ID.Hex())
		}
	})
}

// Act-as is region-scoped: out-of-region reads as 404.
func TestAdminListUserDividends_OutOfRegion404(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("europe target, india admin", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))
		handler := newIntegrationHandler(mt, &mockPriceFetcher{})
		response, err := handler.AdminListUserDividends(userCtx(regionalAdmin("india")), api.AdminListUserDividendsRequestObject{
			Id: primitive.NewObjectID().Hex(), Params: api.AdminListUserDividendsParams{Currency: "INR"},
		})
		if err != nil {
			t.Fatalf("AdminListUserDividends: %v", err)
		}
		if _, ok := response.(api.AdminListUserDividends404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", response)
		}
	})
}

// ListDividends must return rows newest-first so the tab shows the most recent
// dividend at the top without the user having to scroll.
func TestListDividends_SortDescByDate(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("sort order", func(mt *mtest.T) {
		caller := regionalAdmin("india")
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.FirstBatch),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".holdings", mtest.FirstBatch),
		)
		handler := newIntegrationHandler(mt, &mockPriceFetcher{})
		_, err := handler.ListDividends(userCtx(caller), api.ListDividendsRequestObject{Params: api.ListDividendsParams{Currency: "INR"}})
		if err != nil {
			t.Fatalf("ListDividends: %v", err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" || event.Command.Lookup("find").StringValue() != "transactions" {
				continue
			}
			sort := event.Command.Lookup("sort").Document()
			if got := sort.Lookup("date").Int32(); got != -1 {
				t.Errorf("sort.date = %d, want -1 (DESC)", got)
			}
			if got := sort.Lookup("created_at").Int32(); got != -1 {
				t.Errorf("sort.created_at = %d, want -1 (DESC)", got)
			}
			if got := sort.Lookup("_id").Int32(); got != 1 {
				t.Errorf("sort._id = %d, want 1 (ASC)", got)
			}
			return
		}
		t.Fatal("no find on transactions issued")
	})
}

// No request validator enforces the enum: an unknown currency must be a 400
// with a message, never an empty 200 that reads as "no dividends".
func TestListDividends_BadCurrency400(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("USD", func(mt *mtest.T) {
		handler := newIntegrationHandler(mt, &mockPriceFetcher{})
		response, err := handler.ListDividends(userCtx(regionalAdmin("india")), api.ListDividendsRequestObject{Params: api.ListDividendsParams{Currency: "USD"}})
		if err != nil {
			t.Fatalf("ListDividends: %v", err)
		}
		if _, ok := response.(api.ListDividends400JSONResponse); !ok {
			t.Fatalf("response = %T, want 400", response)
		}
		if commands := len(mt.GetAllStartedEvents()); commands != 0 {
			t.Errorf("%d database commands issued for an invalid currency; want none", commands)
		}
	})
}

// Preview never writes: every command it issues is a read.
func TestPreviewDividendImport_ReadOnly(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("one row", func(mt *mtest.T) {
		caller := regionalAdmin("india")
		holdingId := primitive.NewObjectID()
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+".holdings", mtest.FirstBatch, bson.D{
				{Key: "_id", Value: holdingId}, {Key: "user_id", Value: caller.ID}, {Key: "script", Value: "TCS"},
				{Key: "symbol", Value: "TCS.NS"}, {Key: "currency", Value: "INR"},
			}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.FirstBatch),
		)
		handler := newIntegrationHandler(mt, &mockPriceFetcher{})
		day := openapi_types.Date{Time: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)}
		response, err := handler.PreviewDividendImport(userCtx(caller), api.PreviewDividendImportRequestObject{Body: &api.DividendImportInput{
			Currency: "INR", Rows: []api.DividendImportRow{{Line: 2, Date: day, ShareName: "TCS", Amount: 300}},
		}})
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		preview, ok := response.(api.PreviewDividendImport200JSONResponse)
		if !ok || preview.Counts.Ready != 1 {
			t.Fatalf("response = %#v, want 200 with 1 ready", response)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				t.Errorf("preview issued %s; want reads only", event.CommandName)
			}
		}
	})
}

func TestAdminDeleteUserDividends_BadCurrency400(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("USD", func(mt *mtest.T) {
		targetId := primitive.NewObjectID()
		target := userDocument(t, targetId, "bob", "irrelevant1", domain.RoleUser, "india", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))
		handler := newIntegrationHandler(mt, &mockPriceFetcher{})
		response, err := handler.AdminDeleteUserDividends(userCtx(regionalAdmin("india")), api.AdminDeleteUserDividendsRequestObject{
			Id: targetId.Hex(), Params: api.AdminDeleteUserDividendsParams{Currency: "USD"},
		})
		if err != nil {
			t.Fatalf("AdminDeleteUserDividends: %v", err)
		}
		if _, ok := response.(api.AdminDeleteUserDividends400JSONResponse); !ok {
			t.Fatalf("response = %T, want 400", response)
		}
	})
}
