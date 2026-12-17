package services

import (
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
)

func logoUser(role string) *domain.User {
	return &domain.User{ID: primitive.NewObjectID(), Role: role, Region: "india"}
}

func TestDecideLogo_SuperAdminManagesCompanies(t *testing.T) {
	superAdmin := logoUser(domain.RoleSuperAdmin)
	logo := primitive.NewObjectID()
	decided := &domain.Company{State: domain.LogoDecided, MediaId: &logo}
	removed := &domain.Company{State: domain.LogoDecided}
	none := &domain.Company{State: domain.LogoNone}
	cases := []struct {
		name    string
		company *domain.Company
		action  LogoAction
		want    LogoOp
		wantErr error
	}{
		{"upload on unknown", nil, ActionUpload, OpSetDecided, nil},
		{"upload on decided", decided, ActionUpload, OpSetDecided, nil},
		{"edit", decided, ActionEditCompany, OpEditCompany, nil},
		{"delete decided removes the logo", decided, ActionDelete, OpRemove, nil},
		{"delete removed deletes the company", removed, ActionDelete, OpDeleteCompany, nil},
		{"delete none deletes the company", none, ActionDelete, OpDeleteCompany, nil},
		{"delete unknown", nil, ActionDelete, 0, ErrLogoNotFound},
	}
	for _, tc := range cases {
		op, err := decideLogo(superAdmin, tc.company, LogoRequest{Action: tc.action})
		if op != tc.want || !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: got %v, %v; want %v, %v", tc.name, op, err, tc.want, tc.wantErr)
		}
	}
}

func TestDecideLogo_RejectsStaleDeleteState(t *testing.T) {
	logo := primitive.NewObjectID()
	decided := &domain.Company{State: domain.LogoDecided, MediaId: &logo}
	if _, err := decideLogo(logoUser(domain.RoleSuperAdmin), decided, LogoRequest{
		Action:        ActionDelete,
		ExpectedState: domain.DisplayRemoved,
	}); !errors.Is(err, ErrLogoChanged) {
		t.Fatalf("stale delete error = %v, want ErrLogoChanged", err)
	}
}

func TestDecideLogo_UsersAndRegionAdminsForbidden(t *testing.T) {
	logo := primitive.NewObjectID()
	decided := &domain.Company{State: domain.LogoDecided, MediaId: &logo}
	for _, role := range []string{domain.RoleUser, domain.RoleAdmin} {
		for _, action := range []LogoAction{ActionUpload, ActionEditCompany, ActionDelete} {
			if _, err := decideLogo(logoUser(role), decided, LogoRequest{Action: action}); !errors.Is(err, ErrLogoForbidden) {
				t.Errorf("%s action %d: err = %v, want ErrLogoForbidden", role, action, err)
			}
		}
	}
}

func TestEntryFor(t *testing.T) {
	viewer := primitive.NewObjectID()
	logo := primitive.NewObjectID()
	decided := entryFor(&domain.Company{State: domain.LogoDecided, MediaId: &logo}, viewer)
	if decided.MediaId == nil || *decided.MediaId != logo {
		t.Errorf("decided entry hides the logo: %+v", decided)
	}
	removed := entryFor(&domain.Company{State: domain.LogoDecided}, viewer)
	if removed.Display != domain.DisplayRemoved || removed.MediaId != nil {
		t.Errorf("removed entry = %+v, want removed without media", removed)
	}
}

// The New tab lists held symbols with no logo decision: unknown symbols and
// companies in state none, not Pending/Decided/Removed ones.
func TestNewSymbols(t *testing.T) {
	logo := primitive.NewObjectID()
	held := []persistence.SymbolCount{{Symbol: "GOLDBEES.NS", Holders: 2}, {Symbol: "JPL.BO", Holders: 1}, {Symbol: "NEW.NS", Holders: 1}, {Symbol: "HDFC.NS", Holders: 1}}
	linked := []domain.Company{
		{Symbols: []string{"JPL.NS", "JPL.BO"}, State: domain.LogoDecided, MediaId: &logo},
		{Symbols: []string{"NEW.NS"}, State: domain.LogoNone},
		{Symbols: []string{"HDFC.NS"}, State: domain.LogoDecided},
	}
	got := newSymbols(held, linked)
	if len(got) != 2 || got[0].Symbol != "GOLDBEES.NS" || got[1].Symbol != "NEW.NS" {
		t.Errorf("newSymbols = %+v, want GOLDBEES.NS and NEW.NS", got)
	}
}

func TestDroppedMedia(t *testing.T) {
	oldLogo, pending, kept := primitive.NewObjectID(), primitive.NewObjectID(), primitive.NewObjectID()
	before := domain.Company{MediaId: &oldLogo, Pending: &domain.PendingLogo{MediaId: pending}}
	if got := droppedMedia(before, &kept); len(got) != 2 {
		t.Errorf("dropped = %v, want old logo and pending", got)
	}
	if got := droppedMedia(domain.Company{MediaId: &kept}, &kept); len(got) != 0 {
		t.Errorf("dropped the kept image: %v", got)
	}
}
