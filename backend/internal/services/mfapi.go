package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const mfapiBase = "https://api.mfapi.in"

// MfapiClient fetches Indian MF NAVs from mfapi.in (wraps AMFI).
// All methods return (zero, false, nil) when the scheme is not found or
// the date has no data — callers treat that as "no data", not an error.
type MfapiClient struct {
	client  *http.Client
	baseURL string
}

// NewMfapiClient builds an MfapiClient with a sensible timeout.
func NewMfapiClient() *MfapiClient {
	return &MfapiClient{client: &http.Client{Timeout: 8 * time.Second}, baseURL: mfapiBase}
}

type mfapiSearchResult struct {
	SchemeCode int    `json:"schemeCode"`
	SchemeName string `json:"schemeName"`
}

type mfapiNavResp struct {
	Data []struct {
		Date string `json:"date"` // "DD-MM-YYYY"
		Nav  string `json:"nav"`
	} `json:"data"`
	Status string `json:"status"`
}

// SearchScheme searches mfapi.in for the AMFI scheme code matching name.
// Returns (schemeCode, true, nil) on match, (0, false, nil) when not found.
func (c *MfapiClient) SearchScheme(ctx context.Context, name string) (int, bool, error) {
	endpoint := c.baseURL + "/mf/search?q=" + url.QueryEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, false, fmt.Errorf("mfapi search: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false, nil
	}
	var results []mfapiSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return 0, false, fmt.Errorf("mfapi search decode: %w", err)
	}
	if len(results) == 0 {
		return 0, false, nil
	}
	return results[0].SchemeCode, true, nil
}

// GetNav returns the NAV for schemeCode on date ("YYYY-MM-DD").
// Returns (nav, true, nil) on success, (0, false, nil) when no data for that date.
func (c *MfapiClient) GetNav(ctx context.Context, schemeCode int, date string) (float64, bool, error) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0, false, fmt.Errorf("mfapi GetNav: invalid date %q: %w", date, err)
	}
	mfDate := t.Format("02-01-2006")
	endpoint := fmt.Sprintf("%s/mf/%d?startDate=%s&endDate=%s", c.baseURL, schemeCode, mfDate, mfDate)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, false, fmt.Errorf("mfapi GetNav: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false, nil
	}
	var nr mfapiNavResp
	if err := json.NewDecoder(resp.Body).Decode(&nr); err != nil {
		return 0, false, fmt.Errorf("mfapi GetNav decode: %w", err)
	}
	if nr.Status != "SUCCESS" || len(nr.Data) == 0 {
		return 0, false, nil
	}
	var nav float64
	if _, err := fmt.Sscanf(nr.Data[0].Nav, "%f", &nav); err != nil || nav == 0 {
		return 0, false, nil
	}
	return nav, true, nil
}
