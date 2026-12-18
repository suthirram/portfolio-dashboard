package services

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
)

func logoUser(role string) *domain.User {
	return &domain.User{ID: primitive.NewObjectID(), Role: role, Region: "india"}
}

// Every row of DD-020 §2 for all three roles; any rule drift fails here.
func TestDecideLogo(t *testing.T) {
	superAdmin, submitter, other := logoUser(domain.RoleSuperAdmin), logoUser(domain.RoleUser), logoUser(domain.RoleAdmin)
	logo, reviewed := primitive.NewObjectID(), primitive.NewObjectID()
	none := &domain.Company{State: domain.LogoNone}
	pending := &domain.Company{State: domain.LogoPending, Pending: &domain.PendingLogo{MediaId: reviewed, SubmittedBy: submitter.ID}}
	decided := &domain.Company{State: domain.LogoDecided, MediaId: &logo}
	removed := &domain.Company{State: domain.LogoDecided}
	cases := []struct {
		name    string
		caller  *domain.User
		company *domain.Company
		request LogoRequest
		want    LogoOp
		wantErr error
	}{
		{"user suggests on unknown", submitter, nil, LogoRequest{Action: ActionUpload}, OpSuggest, nil},
		{"user suggests on none", submitter, none, LogoRequest{Action: ActionUpload}, OpSuggest, nil},
		{"submitter replaces own", submitter, pending, LogoRequest{Action: ActionUpload}, OpSuggest, nil},
		{"other hits pending", other, pending, LogoRequest{Action: ActionUpload}, 0, ErrLogoAwaitingReview},
		{"user on decided", submitter, decided, LogoRequest{Action: ActionUpload}, 0, ErrLogoForbidden},
		{"user on removed", submitter, removed, LogoRequest{Action: ActionUpload}, 0, ErrLogoForbidden},
		{"submitter withdraws", submitter, pending, LogoRequest{Action: ActionDelete}, OpWithdraw, nil},
		{"other cannot withdraw", other, pending, LogoRequest{Action: ActionDelete}, 0, ErrLogoForbidden},
		{"user cannot remove", submitter, decided, LogoRequest{Action: ActionDelete}, 0, ErrLogoForbidden},
		{"user delete unknown", submitter, nil, LogoRequest{Action: ActionDelete}, 0, ErrLogoNotFound},
		{"user cannot approve", submitter, pending, LogoRequest{Action: ActionApprove, ApproveId: reviewed}, 0, ErrLogoForbidden},
		{"user cannot edit", other, decided, LogoRequest{Action: ActionEditCompany}, 0, ErrLogoForbidden},
		{"super admin sets", superAdmin, decided, LogoRequest{Action: ActionUpload}, OpSetDecided, nil},
		{"super admin sets on unknown", superAdmin, nil, LogoRequest{Action: ActionUpload}, OpSetDecided, nil},
		{"super admin edits", superAdmin, decided, LogoRequest{Action: ActionEditCompany}, OpEditCompany, nil},
		{"super admin approves reviewed", superAdmin, pending, LogoRequest{Action: ActionApprove, ApproveId: reviewed}, OpApprove, nil},
		{"super admin approves stale", superAdmin, pending, LogoRequest{Action: ActionApprove, ApproveId: logo}, 0, ErrLogoStale},
		{"super admin approves non-pending", superAdmin, decided, LogoRequest{Action: ActionApprove, ApproveId: logo}, 0, ErrLogoNotPending},
		{"super admin rejects", superAdmin, pending, LogoRequest{Action: ActionDelete}, OpReject, nil},
		{"super admin removes", superAdmin, decided, LogoRequest{Action: ActionDelete}, OpRemove, nil},
		{"super admin deletes removed", superAdmin, removed, LogoRequest{Action: ActionDelete}, OpDeleteCompany, nil},
		{"super admin deletes none", superAdmin, none, LogoRequest{Action: ActionDelete}, OpDeleteCompany, nil},
		{"super admin delete unknown", superAdmin, nil, LogoRequest{Action: ActionDelete}, 0, ErrLogoNotFound},
	}
	for _, tc := range cases {
		op, err := decideLogo(tc.caller, tc.company, tc.request)
		if op != tc.want || !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: got %v, %v; want %v, %v", tc.name, op, err, tc.want, tc.wantErr)
		}
	}
}

// A live logo is everyone's; a pending one only its submitter's and the
// super admin's; an unreferenced one nobody's.
func TestMediaVisible(t *testing.T) {
	submitter, other, superAdmin := logoUser(domain.RoleUser), logoUser(domain.RoleUser), logoUser(domain.RoleSuperAdmin)
	logo, pendingId := primitive.NewObjectID(), primitive.NewObjectID()
	companies := []domain.Company{
		{State: domain.LogoDecided, MediaId: &logo},
		{State: domain.LogoPending, Pending: &domain.PendingLogo{MediaId: pendingId, SubmittedBy: submitter.ID}},
	}
	if !mediaVisible(companies, logo, other) {
		t.Error("a live logo must be visible to everyone")
	}
	if !mediaVisible(companies, pendingId, submitter) || !mediaVisible(companies, pendingId, superAdmin) {
		t.Error("a pending image must be visible to its submitter and the super admin")
	}
	if mediaVisible(companies, pendingId, other) {
		t.Error("a pending image must be hidden from other users")
	}
	if mediaVisible(nil, logo, superAdmin) {
		t.Error("an unreferenced image must be hidden")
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
	suggestion := primitive.NewObjectID()
	pending := &domain.Company{State: domain.LogoPending, Pending: &domain.PendingLogo{MediaId: suggestion, SubmittedBy: viewer}}
	if mine := entryFor(pending, viewer); !mine.Mine || mine.MediaId == nil || *mine.MediaId != suggestion {
		t.Errorf("submitter's entry = %+v, want mine with the suggestion", mine)
	}
	if others := entryFor(pending, primitive.NewObjectID()); others.Mine || others.MediaId != nil {
		t.Errorf("another viewer's entry = %+v, want pending without media", others)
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

// A suggestion that creates a company names it by the holders' common script
// name, the bare symbol only when no holder named it.
func TestSuggestedName(t *testing.T) {
	if got := suggestedName("  Jio Platforms ", "JPL.NS"); got != "Jio Platforms" {
		t.Errorf("suggestedName = %q, want the trimmed holder name", got)
	}
	if got := suggestedName("   ", "JPL.NS"); got != "JPL.NS" {
		t.Errorf("suggestedName with no holder name = %q, want the symbol", got)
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

// A link or unlink replaces the whole symbol list, so it is refused when the
// company's list is no longer the one the caller saw (order doesn't matter).
func TestSymbolsChanged(t *testing.T) {
	company := &domain.Company{Symbols: []string{"JPL.NS", "JPL.BO"}}
	cases := []struct {
		name     string
		company  *domain.Company
		expected []string
		want     bool
	}{
		{"same list", company, []string{"JPL.NS", "JPL.BO"}, false},
		{"same list reordered", company, []string{"JPL.BO", "JPL.NS"}, false},
		{"another tab linked a symbol", company, []string{"JPL.NS"}, true},
		{"another tab unlinked a symbol", company, []string{"JPL.NS", "JPL.BO", "X.NS"}, true},
		{"different symbol, same length", company, []string{"JPL.NS", "X.NS"}, true},
		{"company gone", nil, []string{"JPL.NS"}, true},
	}
	for _, tc := range cases {
		if got := symbolsChanged(tc.company, tc.expected); got != tc.want {
			t.Errorf("%s: symbolsChanged = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The New tab is the union of held and watched symbols (PRD-021): a symbol
// only watched appears, one both held and watched appears once with its
// counts added, and a watched symbol with a decided logo is still excluded.
func TestMergeSymbolCounts_WatchedSymbolsReachTheNewTab(t *testing.T) {
	held := []persistence.SymbolCount{{Symbol: "TCS.NS", Holders: 2, Name: "TCS"}, {Symbol: "UNNAMED.NS", Holders: 1}}
	watched := []persistence.SymbolCount{
		{Symbol: "AAPL", Holders: 3, Name: "Apple Inc."},
		{Symbol: "TCS.NS", Holders: 1, Name: "Tata Consultancy Services Limited"},
		{Symbol: "UNNAMED.NS", Holders: 1, Name: "Unnamed Industries"},
		{Symbol: "DONE.NS", Holders: 1, Name: "Done Ltd"},
	}
	merged := mergeSymbolCounts(held, watched)
	bySymbol := map[string]persistence.SymbolCount{}
	for _, count := range merged {
		bySymbol[count.Symbol] = count
	}
	if len(merged) != 4 {
		t.Fatalf("merged = %+v, want 4 distinct symbols", merged)
	}
	if got := bySymbol["AAPL"]; got.Holders != 3 || got.Name != "Apple Inc." {
		t.Errorf("watched-only AAPL = %+v", got)
	}
	if got := bySymbol["TCS.NS"]; got.Holders != 3 || got.Name != "TCS" {
		t.Errorf("held and watched TCS.NS = %+v, want counts added and the holders' name", got)
	}
	if got := bySymbol["UNNAMED.NS"]; got.Name != "Unnamed Industries" {
		t.Errorf("name = %q, want the watchlist name when no holder typed one", got.Name)
	}
	for index := 1; index < len(merged); index++ {
		if merged[index-1].Symbol > merged[index].Symbol {
			t.Errorf("not sorted by symbol: %+v", merged)
		}
	}

	decided := []domain.Company{{Symbols: []string{"DONE.NS"}, State: domain.LogoDecided}}
	for _, count := range newSymbols(merged, decided) {
		if count.Symbol == "DONE.NS" {
			t.Error("a watched symbol with a decided logo must not be on the New tab")
		}
	}
}

// Through List(DisplayNew): a symbol that is only watched reaches the admin's
// New tab, with the watcher count and the watchlist name. Fails if List stops
// reading the watchlist.
func TestLogoList_NewTabIncludesWatchedOnlySymbols(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("watched only", func(mt *mtest.T) {
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, "portfolio.holdings", mtest.FirstBatch), // nobody holds anything
			mtest.CreateCursorResponse(0, "portfolio.watchlist", mtest.FirstBatch,
				bson.D{{Key: "_id", Value: "AAPL"}, {Key: "watchers", Value: int32(1)}, {Key: "name", Value: "Apple Inc."}}),
			mtest.CreateCursorResponse(0, "portfolio.companies", mtest.FirstBatch), // no company decided
		)
		store := persistence.New(mt.DB)
		service := NewLogoService(store.Companies, store.Media, store.Holdings, store.Watchlist, store, zap.NewNop())
		superAdmin := &domain.User{ID: primitive.NewObjectID(), Role: domain.RoleSuperAdmin}

		listing, err := service.List(context.Background(), superAdmin, domain.DisplayNew)
		if err != nil {
			t.Fatal(err)
		}
		if len(listing.NewSymbols) != 1 || listing.NewSymbols[0].Symbol != "AAPL" ||
			listing.NewSymbols[0].Holders != 1 || listing.NewSymbols[0].Name != "Apple Inc." {
			t.Errorf("NewSymbols = %+v, want the watched-only AAPL with its watchlist name", listing.NewSymbols)
		}
	})
}
