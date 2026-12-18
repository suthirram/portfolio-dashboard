package httpserver

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"portfolio-dashboard/internal/services"
)

func logoLimitEcho() (*echo.Echo, *int) {
	read := new(int)
	e := echo.New()
	e.Use(LogoBodyLimit())
	handler := func(c echo.Context) error {
		data, err := io.ReadAll(c.Request().Body)
		*read = len(data)
		if err != nil {
			if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
				return c.NoContent(http.StatusRequestEntityTooLarge)
			}
			return err
		}
		return c.NoContent(http.StatusNoContent)
	}
	e.PUT("/api/logos/:symbol", handler)
	e.PUT("/api/holdings/:id", handler)
	e.GET("/api/logos/:symbol", handler)
	return e, read
}

func putBody(e *echo.Echo, path string, size int, chunked bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(make([]byte, size)))
	if chunked {
		request.ContentLength = -1 // length not declared, as with chunked uploads
	}
	recorder := httptest.NewRecorder()
	e.ServeHTTP(recorder, request)
	return recorder
}

// A logo upload is capped as a whole (DD-020 §4): a declared length over the
// cap is refused up front, and an undeclared one fails once it reads past the
// cap, so the server never streams an unbounded body.
func TestLogoBodyLimit_CapsLogoUploads(t *testing.T) {
	limit := services.LogoMaxRequestBytes

	if code := putBody(func() *echo.Echo { e, _ := logoLimitEcho(); return e }(), "/api/logos/TCS.NS", limit, false).Code; code != http.StatusNoContent {
		t.Errorf("body at the cap = %d, want 204", code)
	}

	e, _ := logoLimitEcho()
	declared := putBody(e, "/api/logos/TCS.NS", limit+1, false)
	if declared.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("declared over the cap = %d, want 413", declared.Code)
	}

	e, read := logoLimitEcho()
	undeclared := putBody(e, "/api/logos/TCS.NS", limit*4, true)
	if undeclared.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("undeclared over the cap = %d, want 413", undeclared.Code)
	}
	if *read > limit {
		t.Errorf("handler read %d bytes, want at most the cap %d", *read, limit)
	}
}

// Only PUT /api/logos/* is capped; other routes and methods are untouched.
func TestLogoBodyLimit_LeavesOtherRoutesAlone(t *testing.T) {
	e, _ := logoLimitEcho()
	if code := putBody(e, "/api/holdings/abc", services.LogoMaxRequestBytes*2, false).Code; code != http.StatusNoContent {
		t.Errorf("PUT on another route = %d, want 204", code)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/logos/TCS.NS", nil)
	recorder := httptest.NewRecorder()
	e.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Errorf("GET on the logos route = %d, want 204", recorder.Code)
	}
}
