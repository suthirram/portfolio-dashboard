package controllers

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/services"
)

// countingReader records how many bytes were pulled from the request body.
type countingReader struct {
	reader io.Reader
	read   int
}

func (c *countingReader) Read(buffer []byte) (int, error) {
	count, err := c.reader.Read(buffer)
	c.read += count
	return count, err
}

func multipartBody(t *testing.T, build func(writer *multipart.Writer)) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	build(writer)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, writer.Boundary()
}

// An image over the cap is refused as soon as it is seen, without draining
// the rest of the part: a caller streaming far more than the limit must not
// make the server read it all before it is rejected.
func TestReadLogoUpload_OversizedImageRefusedWithoutDraining(t *testing.T) {
	const total = 12 << 20
	body, boundary := multipartBody(t, func(writer *multipart.Writer) {
		part, err := writer.CreateFormFile("image", "logo")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(make([]byte, total)); err != nil {
			t.Fatal(err)
		}
	})
	counter := &countingReader{reader: body}

	_, err := readLogoUpload(multipart.NewReader(counter, boundary))
	if !errors.Is(err, services.ErrLogoTooLarge) {
		t.Fatalf("readLogoUpload error = %v, want ErrLogoTooLarge", err)
	}
	if limit := services.LogoMaxUploadBytes + 64<<10; counter.read > limit {
		t.Errorf("read %d bytes of a %d byte body, want at most %d (the cap plus buffering)", counter.read, total, limit)
	}
}

// The whole-request cap (httpserver.LogoBodyLimit) surfaces as a read error
// partway through a part; it must read as "too large" (413), not a bad request.
func TestReadLogoUpload_RequestCapIsTooLarge(t *testing.T) {
	body, boundary := multipartBody(t, func(writer *multipart.Writer) {
		part, err := writer.CreateFormFile("image", "logo")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(make([]byte, 4096)); err != nil {
			t.Fatal(err)
		}
	})
	capped := http.MaxBytesReader(httptest.NewRecorder(), io.NopCloser(body), 1024)

	if _, err := readLogoUpload(multipart.NewReader(capped, boundary)); !errors.Is(err, services.ErrLogoTooLarge) {
		t.Fatalf("readLogoUpload error = %v, want ErrLogoTooLarge", err)
	}
}

// Repeated symbols parts can't grow the list without bound.
func TestReadLogoUpload_TooManySymbolsRejected(t *testing.T) {
	body, boundary := multipartBody(t, func(writer *multipart.Writer) {
		for range logoMaxSymbolParts + 1 {
			if err := writer.WriteField("symbols", "TCS.NS"); err != nil {
				t.Fatal(err)
			}
		}
	})
	if _, err := readLogoUpload(multipart.NewReader(body, boundary)); !errors.Is(err, services.ErrLogoInvalid) {
		t.Fatalf("readLogoUpload error = %v, want ErrLogoInvalid", err)
	}
}

// The symbol cap counts symbols parts only: a name or media_id after exactly
// the maximum number of symbols is accepted, so a valid combined edit or
// approval doesn't depend on multipart field order.
func TestReadLogoUpload_SymbolCapIgnoresOtherFields(t *testing.T) {
	for name, trailing := range map[string][2]string{"name": {"name", "Jio Platforms"}, "media_id": {"media_id", primitive.NewObjectID().Hex()}} {
		t.Run("after the cap, "+name, func(t *testing.T) {
			body, boundary := multipartBody(t, func(writer *multipart.Writer) {
				for range logoMaxSymbolParts {
					if err := writer.WriteField("symbols", "TCS.NS"); err != nil {
						t.Fatal(err)
					}
				}
				if err := writer.WriteField(trailing[0], trailing[1]); err != nil {
					t.Fatal(err)
				}
			})
			upload, err := readLogoUpload(multipart.NewReader(body, boundary))
			if err != nil {
				t.Fatalf("readLogoUpload = %v, want the %s accepted after %d symbols", err, name, logoMaxSymbolParts)
			}
			if len(upload.symbols) != logoMaxSymbolParts {
				t.Errorf("symbols = %d, want %d", len(upload.symbols), logoMaxSymbolParts)
			}
		})
	}
}

// The New tab shows a company by the name most holders typed, so an admin
// upload for an unknown symbol, which sends only the image, must create the
// company under that name rather than the bare ticker.
func TestPutLogo_AdminUploadNamesNewCompanyFromHolders(t *testing.T) {
	var logo bytes.Buffer
	if err := png.Encode(&logo, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("upload for a New symbol", func(mt *mtest.T) {
		holders := mt.DB.Name() + ".holdings"
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, companiesNS(mt), mtest.FirstBatch),                                               // companyFor: unknown symbol
			mtest.CreateSuccessResponse(bson.E{Key: "value", Value: bson.D{{Key: "_id", Value: primitive.NewObjectID()}}}), // MediaStore.Put
			mtest.CreateCursorResponse(0, holders, mtest.FirstBatch, bson.D{ // SymbolName: one holder
				{Key: "_id", Value: "NEWCO.NS"}, {Key: "holders", Value: 1},
				{Key: "scripts", Value: bson.A{bson.D{{Key: "user", Value: primitive.NewObjectID()}, {Key: "script", Value: "New Co"}}}},
			}),
			mtest.CreateSuccessResponse(), // Insert company
			mtest.CreateSuccessResponse(), // commitTransaction
		)
		body, boundary := multipartBody(t, func(writer *multipart.Writer) {
			part, err := writer.CreateFormFile("image", "logo.png")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(logo.Bytes()); err != nil {
				t.Fatal(err)
			}
		})

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.PutLogo(userCtx(superAdminUser()), api.PutLogoRequestObject{Symbol: "NEWCO.NS", Body: multipart.NewReader(body, boundary)})
		if err != nil {
			t.Fatalf("PutLogo: %v", err)
		}
		if _, ok := resp.(api.PutLogo200JSONResponse); !ok {
			t.Fatalf("response = %T, want 200", resp)
		}

		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "insert" {
				continue
			}
			documents, _ := event.Command.Lookup("documents").Array().Values()
			if name := documents[0].Document().Lookup("name").StringValue(); name != "New Co" {
				t.Errorf("company created as %q, want the holders' name %q", name, "New Co")
			}
			return
		}
		t.Error("no insert issued for the new company")
	})
}
