package controllers

import (
	"bytes"
	"errors"
	"mime/multipart"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/services"
)

func companiesNS(mt *mtest.T) string { return mt.DB.Name() + ".companies" }

func superAdminUser() *domain.User {
	return &domain.User{ID: primitive.NewObjectID(), Username: "root", Role: domain.RoleSuperAdmin}
}

// multipartImage builds a PUT /logos body with one image part.
func multipartImage(t *testing.T, content []byte) *multipart.Reader {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("image", "logo.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return multipart.NewReader(&body, writer.Boundary())
}

// A super-admin decision is final: users and region admins can't upload over
// it. The decision comes before any image work.
func TestPutLogo_UserForbiddenOnDecided(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("user upload", func(mt *mtest.T) {
		regionAdmin := &domain.User{ID: primitive.NewObjectID(), Role: domain.RoleAdmin, Region: "india"}
		decided := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbols", Value: bson.A{"TCS.NS"}},
			{Key: "state", Value: "decided"}, {Key: "media_id", Value: primitive.NewObjectID()}}
		for _, caller := range []*domain.User{scopedUser(), regionAdmin} {
			mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, decided))
			h := newIntegrationHandler(mt, &mockPriceFetcher{})
			resp, err := h.PutLogo(userCtx(caller), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
			if err != nil {
				t.Fatalf("PutLogo: %v", err)
			}
			if _, ok := resp.(api.PutLogo403JSONResponse); !ok {
				t.Errorf("%s: response = %T, want 403", caller.Role, resp)
			}
		}
	})
}

// A user may only suggest a logo for a symbol they hold.
func TestPutLogo_SuggestionNeedsTheHolding(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("not held", func(mt *mtest.T) {
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch), // unknown symbol
			mtest.CreateCursorResponse(0, holdingsNS(mt), mtest.FirstBatch, bson.D{
				{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbol", Value: "INFY.NS"}, {Key: "script", Value: "Infosys"}}),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		if _, ok := resp.(api.PutLogo403JSONResponse); !ok {
			t.Errorf("response = %T, want 403", resp)
		}
	})
}

// The first suggestion wins: someone else's pending suggestion answers 409
// "awaiting review" instead of a second upload.
func TestPutLogo_SecondSuggestion409(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("someone else's pending", func(mt *mtest.T) {
		company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "TCS.NS"},
			{Key: "symbols", Value: bson.A{"TCS.NS"}}, {Key: "state", Value: "pending"},
			{Key: "pending", Value: bson.D{{Key: "media_id", Value: primitive.NewObjectID()}, {Key: "submitted_by", Value: primitive.NewObjectID()}}}}
		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		if _, ok := resp.(api.PutLogo409JSONResponse); !ok {
			t.Errorf("response = %T, want 409", resp)
		}
	})
}

// An approve-only request (just media_id) reaches the approval and makes the
// reviewed image the live logo.
func TestPutLogo_ApproveReviewedImage(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("approve-only request", func(mt *mtest.T) {
		reviewed := primitive.NewObjectID()
		company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "TCS.NS"},
			{Key: "symbols", Value: bson.A{"TCS.NS"}}, {Key: "state", Value: "pending"},
			{Key: "pending", Value: bson.D{{Key: "media_id", Value: reviewed}, {Key: "submitted_by", Value: primitive.NewObjectID()}}}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company), // companyFor
			mtest.CreateSuccessResponse(bson.E{Key: "value", Value: company}),         // Approve (document before)
			mtest.CreateSuccessResponse(),                                             // commitTransaction
		)
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if err := writer.WriteField("media_id", reviewed.Hex()); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipart.NewReader(&body, writer.Boundary())})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		approved, ok := resp.(api.PutLogo200JSONResponse)
		if !ok || approved.State != "decided" || approved.MediaId == nil || *approved.MediaId != reviewed.Hex() {
			t.Errorf("response = %#v, want 200 decided with the reviewed image", resp)
		}
	})
}

// Approving an image other than the pending one (the submitter replaced it
// during review) is a 409, never a silent approval of the new image.
func TestPutLogo_ApproveStale409(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("stale approve", func(mt *mtest.T) {
		company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbols", Value: bson.A{"TCS.NS"}}, {Key: "state", Value: "pending"},
			{Key: "pending", Value: bson.D{{Key: "media_id", Value: primitive.NewObjectID()}, {Key: "submitted_by", Value: primitive.NewObjectID()}}}}
		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if err := writer.WriteField("media_id", primitive.NewObjectID().Hex()); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipart.NewReader(&body, writer.Boundary())})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		if _, ok := resp.(api.PutLogo409JSONResponse); !ok {
			t.Errorf("response = %T, want 409", resp)
		}
	})
}

func TestPutLogo_SVGUnsupported(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("svg", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
		resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, svg)})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		if _, ok := resp.(api.PutLogo415JSONResponse); !ok {
			t.Errorf("response = %T, want 415", resp)
		}
	})
}

func TestReadLogoUpload_OversizedTextRejected(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("name", string(bytes.Repeat([]byte("x"), logoTextPartLimit+1))); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := readLogoUpload(multipart.NewReader(&body, writer.Boundary())); !errors.Is(err, services.ErrLogoInvalid) {
		t.Fatalf("readLogoUpload error = %v, want ErrLogoInvalid", err)
	}
}

// One company with two symbols serves the same logo for both, and a
// matching If-None-Match revalidates to 304.
func TestListLogos_ETag304(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("revalidate", func(mt *mtest.T) {
		logo := primitive.NewObjectID()
		company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "Jio Platforms"},
			{Key: "symbols", Value: bson.A{"JPL.NS", "JPL.BO"}}, {Key: "state", Value: "decided"}, {Key: "media_id", Value: logo}}
		request := api.ListLogosRequestObject{Params: api.ListLogosParams{Symbols: new("jpl.ns,JPL.BO")}}
		h := newIntegrationHandler(mt, &mockPriceFetcher{})

		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
		first, err := h.ListLogos(userCtx(scopedUser()), request)
		if err != nil {
			t.Fatalf("ListLogos: %v", err)
		}
		fresh, ok := first.(api.ListLogos200JSONResponse)
		if !ok || fresh.Headers.ETag == nil {
			t.Fatalf("first = %#v, want 200 with an ETag", first)
		}
		for _, symbol := range []string{"JPL.NS", "JPL.BO"} {
			entry := (*fresh.Body.Logos)[symbol]
			if entry.MediaId == nil || *entry.MediaId != logo.Hex() {
				t.Errorf("%s entry = %+v, want the company's logo", symbol, entry)
			}
		}

		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
		request.Params.IfNoneMatch = fresh.Headers.ETag
		second, err := h.ListLogos(userCtx(scopedUser()), request)
		if err != nil {
			t.Fatalf("ListLogos: %v", err)
		}
		if _, notModified := second.(api.ListLogos304Response); !notModified {
			t.Errorf("second = %T, want 304", second)
		}
	})
}

// A symbol belongs to at most one company: linking one already linked
// to a decided or pending company is a 409, not a silent move. (Symbols on
// open companies are released first; see TestReleaseSymbols.)
func TestPutLogo_SymbolTaken409(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("link a taken symbol", func(mt *mtest.T) {
		company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "Jio"},
			{Key: "symbols", Value: bson.A{"JPL.NS"}}, {Key: "state", Value: "none"}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}),
			mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 11000, Message: "E11000 duplicate key error"}),
		)
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for _, symbol := range []string{"JPL.NS", "TCS.NS"} {
			if err := writer.WriteField("symbols", symbol); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "JPL.NS", Body: multipart.NewReader(&body, writer.Boundary())})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		if _, ok := resp.(api.PutLogo409JSONResponse); !ok {
			t.Errorf("response = %T, want 409", resp)
		}
	})
}

// A DELETE that names the state the admin saw is refused (409) once the
// company has moved on, so a double click or a stale tab can't step a
// Removed company down to deleted without the confirm.
func TestDeleteLogo_ExpectedStateMismatch409(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("already removed", func(mt *mtest.T) {
		removed := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbols", Value: bson.A{"JPL.NS"}}, {Key: "state", Value: "decided"}}
		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, removed))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		expect := api.LogoState("decided")
		resp, err := h.DeleteLogo(userCtx(superAdminUser()), api.DeleteLogoRequestObject{Symbol: "JPL.NS", Params: api.DeleteLogoParams{Expect: &expect}})
		if err != nil {
			t.Fatalf("DeleteLogo: %v", err)
		}
		if _, ok := resp.(api.DeleteLogo409JSONResponse); !ok {
			t.Errorf("response = %T, want 409", resp)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if writeCommands[event.CommandName] {
				t.Errorf("issued %q; a refused delete must not write", event.CommandName)
			}
		}
	})
}

// writeCommands are the wire commands that change data; an aborted
// transaction (abortTransaction) changes nothing.
var writeCommands = map[string]bool{"insert": true, "update": true, "delete": true, "findAndModify": true}

// The company is read inside the write transaction, so a concurrent change
// conflicts and the transaction re-runs with fresh state instead of acting
// on a stale decision (e.g. deleting a company that just got a logo).
func TestLogoWrites_ReadCompanyInsideTransaction(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("read in transaction", func(mt *mtest.T) {
		decided := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbols", Value: bson.A{"TCS.NS"}},
			{Key: "state", Value: "decided"}, {Key: "media_id", Value: primitive.NewObjectID()}}
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		writes := map[string]func(){
			"DELETE": func() {
				if _, err := h.DeleteLogo(userCtx(scopedUser()), api.DeleteLogoRequestObject{Symbol: "TCS.NS"}); err != nil {
					t.Fatalf("DeleteLogo: %v", err)
				}
			},
			"PUT": func() {
				if _, err := h.PutLogo(userCtx(scopedUser()), api.PutLogoRequestObject{Symbol: "TCS.NS", Body: multipartImage(t, []byte("x"))}); err != nil {
					t.Fatalf("PutLogo: %v", err)
				}
			},
		}
		for name, write := range writes {
			mt.ClearEvents()
			mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, decided))
			write()
			started := mt.GetStartedEvent()
			if started == nil || started.CommandName != "find" {
				t.Fatalf("%s: first command = %v, want the company find", name, started)
			}
			if inTransaction, _ := started.Command.Lookup("startTransaction").BooleanOK(); !inTransaction {
				t.Errorf("%s: the company was read outside the write transaction", name)
			}
		}
	})
}

// A rename or relink sent with a bad image is refused as a whole: the image
// is validated before any write, so the company is never left renamed
// beside a 413/415.
func TestPutLogo_BadImageWritesNothing(t *testing.T) {
	cases := map[string]struct {
		image []byte
		want  func(api.PutLogoResponseObject) bool
	}{
		"svg (415)": {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), func(resp api.PutLogoResponseObject) bool {
			_, ok := resp.(api.PutLogo415JSONResponse)
			return ok
		}},
		"over 2 MB (413)": {make([]byte, services.LogoMaxUploadBytes+1), func(resp api.PutLogoResponseObject) bool {
			_, ok := resp.(api.PutLogo413JSONResponse)
			return ok
		}},
	}
	for name, tc := range cases {
		mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
		mt.Run(name, func(mt *mtest.T) {
			company := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "name", Value: "Jio"},
				{Key: "symbols", Value: bson.A{"JPL.NS"}}, {Key: "state", Value: "none"}}
			mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, company))
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			if err := writer.WriteField("name", "Jio Platforms"); err != nil {
				t.Fatal(err)
			}
			if err := writer.WriteField("symbols", "JPL.NS"); err != nil {
				t.Fatal(err)
			}
			if err := writer.WriteField("symbols", "JPL.BO"); err != nil {
				t.Fatal(err)
			}
			part, err := writer.CreateFormFile("image", "logo")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(tc.image); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			h := newIntegrationHandler(mt, &mockPriceFetcher{})
			resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "JPL.NS", Body: multipart.NewReader(&body, writer.Boundary())})
			if err != nil {
				t.Fatalf("PutLogo: %v", err)
			}
			if !tc.want(resp) {
				t.Errorf("response = %T", resp)
			}
			for _, event := range mt.GetAllStartedEvents() {
				if writeCommands[event.CommandName] {
					t.Errorf("issued %q; a refused request must not write", event.CommandName)
				}
			}
		})
	}
}

// The Logos-page tabs are super admin only, including the unscoped New
// listing of every held symbol.
func TestListLogos_StateForbiddenForUser(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("user asks for a tab", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		regionAdmin := &domain.User{ID: primitive.NewObjectID(), Role: domain.RoleAdmin, Region: "india"}
		for _, state := range []api.LogoState{"new", "decided"} {
			for _, caller := range []*domain.User{scopedUser(), regionAdmin} {
				resp, err := h.ListLogos(userCtx(caller), api.ListLogosRequestObject{Params: api.ListLogosParams{State: &state}})
				if err != nil {
					t.Fatalf("ListLogos: %v", err)
				}
				if _, ok := resp.(api.ListLogos403JSONResponse); !ok {
					t.Errorf("%s %s: response = %T, want 403", caller.Role, state, resp)
				}
			}
		}
	})
}

// Users and region admins can't remove a logo or delete a company.
func TestDeleteLogo_UserForbidden(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("user delete", func(mt *mtest.T) {
		decided := bson.D{{Key: "_id", Value: primitive.NewObjectID()}, {Key: "symbols", Value: bson.A{"TCS.NS"}},
			{Key: "state", Value: "decided"}, {Key: "media_id", Value: primitive.NewObjectID()}}
		regionAdmin := &domain.User{ID: primitive.NewObjectID(), Role: domain.RoleAdmin, Region: "india"}
		for _, caller := range []*domain.User{scopedUser(), regionAdmin} {
			mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch, decided))
			h := newIntegrationHandler(mt, &mockPriceFetcher{})
			resp, err := h.DeleteLogo(userCtx(caller), api.DeleteLogoRequestObject{Symbol: "TCS.NS"})
			if err != nil {
				t.Fatalf("DeleteLogo: %v", err)
			}
			if _, ok := resp.(api.DeleteLogo403JSONResponse); !ok {
				t.Errorf("%s: response = %T, want 403", caller.Role, resp)
			}
		}
	})
}

// An image no company references is not served, even to the super admin.
func TestGetMedia_UnreferencedNotFound(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("orphan", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.GetMedia(userCtx(superAdminUser()), api.GetMediaRequestObject{Id: primitive.NewObjectID().Hex()})
		if err != nil {
			t.Fatalf("GetMedia: %v", err)
		}
		if _, ok := resp.(api.GetMedia404JSONResponse); !ok {
			t.Errorf("response = %T, want 404", resp)
		}
	})
}
