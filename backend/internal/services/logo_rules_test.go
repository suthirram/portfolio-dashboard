package services

import (
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
)

func logoUser(role string) *domain.User {
	return &domain.User{ID: primitive.NewObjectID(), Role: role, Region: "india"}
}

func TestDecideLogo_Slice1(t *testing.T) {
	if op, err := decideLogo(logoUser(domain.RoleSuperAdmin), nil, LogoRequest{Action: ActionUpload}); err != nil || op != OpSetDecided {
		t.Errorf("super admin upload = %v, %v; want OpSetDecided", op, err)
	}
	for _, role := range []string{domain.RoleUser, domain.RoleAdmin} {
		if _, err := decideLogo(logoUser(role), nil, LogoRequest{Action: ActionUpload}); !errors.Is(err, ErrLogoForbidden) {
			t.Errorf("%s upload err = %v, want ErrLogoForbidden", role, err)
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
