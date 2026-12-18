package domain

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

func TestCompanyDisplay(t *testing.T) {
	mediaId := primitive.NewObjectID()
	cases := []struct {
		name    string
		company *Company
		want    LogoDisplay
	}{
		{"unknown symbol", nil, DisplayNew},
		{"none", &Company{State: LogoNone}, DisplayNew},
		{"pending", &Company{State: LogoPending, Pending: &PendingLogo{MediaId: mediaId}}, DisplayPending},
		{"decided with logo", &Company{State: LogoDecided, MediaId: &mediaId}, DisplayDecided},
		{"decided without logo", &Company{State: LogoDecided}, DisplayRemoved},
	}
	for _, tc := range cases {
		if got := tc.company.Display(); got != tc.want {
			t.Errorf("%s: Display() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeSymbol(t *testing.T) {
	if got := NormalizeSymbol("  jpl.ns "); got != "JPL.NS" {
		t.Errorf("NormalizeSymbol = %q, want JPL.NS", got)
	}
}
