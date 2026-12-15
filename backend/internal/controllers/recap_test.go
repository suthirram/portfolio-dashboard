package controllers

import (
	"context"
	"testing"

	"portfolio-dashboard/api"
)

func TestGetRecap_UnauthenticatedReturnsError(t *testing.T) {
	h := &Controller{}
	_, err := h.GetRecap(context.Background(), api.GetRecapRequestObject{Year: 2025})
	if err == nil {
		t.Fatal("expected error for unauthenticated request, got nil")
	}
}

func TestGetRecap_NonSuperAdminCannotViewOtherUser(t *testing.T) {
	h := &Controller{}
	otherUserId := "507f1f77bcf86cd799439011"
	resp, err := h.GetRecap(userCtx(scopedUser()), api.GetRecapRequestObject{
		Year:   2025,
		Params: api.GetRecapParams{UserId: &otherUserId},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := resp.(api.GetRecap403JSONResponse); !ok {
		t.Fatalf("response = %T, want 403", resp)
	}
}

func TestGetRecap_YearValidation(t *testing.T) {
	h := &Controller{}
	for _, year := range []int{1999, 2101} {
		resp, err := h.GetRecap(userCtx(scopedUser()), api.GetRecapRequestObject{Year: year})
		if err != nil {
			t.Fatalf("year %d: unexpected error: %v", year, err)
		}
		if _, ok := resp.(api.GetRecap400JSONResponse); !ok {
			t.Fatalf("year %d: response = %T, want 400", year, resp)
		}
	}
}
