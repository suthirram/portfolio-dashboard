package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMfapiClient_SearchScheme(t *testing.T) {
	t.Run("found returns first result", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/mf/search" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode([]mfapiSearchResult{
				{SchemeCode: 120684, SchemeName: "ICICI Prudential Nifty Next 50 Index Fund - Direct Plan - Growth"},
				{SchemeCode: 120685, SchemeName: "ICICI Prudential Nifty Next 50 Index Fund - Regular Plan - Growth"},
			})
		}))
		defer srv.Close()

		c := newMfapiClientWithBase(srv.URL)

		code, ok, err := c.SearchScheme(context.Background(), "ICICI Nifty Next 50")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !ok {
			t.Fatal("expected ok=true")
		}
		if code != 120684 {
			t.Fatalf("expected 120684, got %d", code)
		}
	})

	t.Run("empty result returns false", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode([]mfapiSearchResult{})
		}))
		defer srv.Close()

		c := newMfapiClientWithBase(srv.URL)
		_, ok, err := c.SearchScheme(context.Background(), "nonexistent fund")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ok {
			t.Fatal("expected ok=false for empty result")
		}
	})

	t.Run("non-200 returns false without error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		c := newMfapiClientWithBase(srv.URL)
		_, ok, err := c.SearchScheme(context.Background(), "any")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ok {
			t.Fatal("expected ok=false on non-200")
		}
	})
}

func TestMfapiClient_GetNav(t *testing.T) {
	t.Run("found returns nav", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(mfapiNavResp{
				Status: "SUCCESS",
				Data: []struct {
					Date string `json:"date"`
					Nav  string `json:"nav"`
				}{{Date: "27-11-2026", Nav: "67.6401"}},
			})
		}))
		defer srv.Close()

		c := newMfapiClientWithBase(srv.URL)
		nav, ok, err := c.GetNav(context.Background(), 120684, "2026-11-27")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !ok {
			t.Fatal("expected ok=true")
		}
		if nav != 67.6401 {
			t.Fatalf("expected 67.6401, got %f", nav)
		}
	})

	t.Run("empty data returns false", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(mfapiNavResp{Status: "SUCCESS", Data: nil})
		}))
		defer srv.Close()

		c := newMfapiClientWithBase(srv.URL)
		_, ok, err := c.GetNav(context.Background(), 120684, "2026-11-30")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ok {
			t.Fatal("expected ok=false for empty data")
		}
	})

	t.Run("non-200 returns false without error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		c := newMfapiClientWithBase(srv.URL)
		_, ok, err := c.GetNav(context.Background(), 120684, "2026-11-27")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ok {
			t.Fatal("expected ok=false on non-200")
		}
	})

	t.Run("invalid date returns error", func(t *testing.T) {
		c := NewMfapiClient(nil)
		_, _, err := c.GetNav(context.Background(), 120684, "not-a-date")
		if err == nil {
			t.Fatal("expected error for invalid date")
		}
	})
}

// newMfapiClientWithBase creates an MfapiClient whose requests go to baseURL
// instead of the real mfapi.in — used only in tests.
func newMfapiClientWithBase(baseURL string) *MfapiClient {
	return &MfapiClient{client: &http.Client{}, baseURL: baseURL}
}
