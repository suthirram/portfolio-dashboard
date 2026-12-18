package controllers

import (
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
)

func regionalAdmin(region string) *domain.User {
	return &domain.User{
		ID:       primitive.NewObjectID(),
		Username: "admin_" + region,
		Role:     domain.RoleAdmin,
		Region:   region,
	}
}

func superAdmin() *domain.User {
	return &domain.User{
		ID:       primitive.NewObjectID(),
		Username: "admin",
		Role:     domain.RoleSuperAdmin,
	}
}

func TestAdminGetUserPrices_PreviousClose(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("authorized admin receives target previous close", func(mt *mtest.T) {
		userId := primitive.NewObjectID()
		target := userDocument(t, userId, "target", "irrelevant1", domain.RoleUser, "india", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateCursorResponse(0, mt.DB.Name()+".holdings", mtest.FirstBatch,
				holdingDocument(primitive.NewObjectID(), "TCS", "TCS.NS", "NSE", 10, 3000, 0)),
		)
		handler := newIntegrationHandler(mt, &mockPriceFetcher{
			forexRate:      0.011,
			prices:         map[string]float64{"TCS.NS": 3600},
			previousCloses: map[string]float64{"TCS.NS": 3500},
		})
		response, err := handler.AdminGetUserPrices(userCtx(regionalAdmin("india")), api.AdminGetUserPricesRequestObject{Id: userId.Hex()})
		if err != nil {
			t.Fatal(err)
		}
		got, ok := response.(api.AdminGetUserPrices200JSONResponse)
		if !ok || got.Holdings == nil || len(*got.Holdings) != 1 {
			t.Fatalf("unexpected response: %#v", response)
		}
		previousClose := (*got.Holdings)[0].PreviousClosePrice
		if previousClose == nil || *previousClose != 3500 {
			t.Fatalf("previous close = %v, want 3500", previousClose)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "find" && event.Command.Lookup("find").StringValue() == "holdings" {
				if gotUserId := event.Command.Lookup("filter").Document().Lookup("user_id").ObjectID(); gotUserId != userId {
					t.Fatalf("holdings owner = %v, want %v", gotUserId, userId)
				}
			}
		}
	})
}

// findFilter extracts the filter document of the first `find` command.
func findFilter(t *testing.T, mt *mtest.T) bson.Raw {
	t.Helper()
	for _, e := range mt.GetAllStartedEvents() {
		if e.CommandName == "find" {
			return e.Command.Lookup("filter").Document()
		}
	}
	t.Fatal("no find command issued")
	return nil
}

// firstUpdateSet extracts the $set document of the first `update` command.
func firstUpdateSet(t *testing.T, mt *mtest.T) bson.Raw {
	t.Helper()
	for _, e := range mt.GetAllStartedEvents() {
		if e.CommandName == "update" {
			u := e.Command.Lookup("updates").Array().Index(0).Value().Document()
			return u.Lookup("u").Document().Lookup("$set").Document()
		}
	}
	t.Fatal("no update command issued")
	return nil
}

func TestAdminListUsers_AdminSeesOwnRegionUsersOnly(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("region+role scoped, hidden excluded", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		caller := regionalAdmin("india")
		resp, err := h.AdminListUsers(userCtx(caller), api.AdminListUsersRequestObject{})
		if err != nil {
			t.Fatalf("AdminListUsers: %v", err)
		}
		if _, ok := resp.(api.AdminListUsers200JSONResponse); !ok {
			t.Fatalf("response = %T, want 200", resp)
		}

		filter := findFilter(t, mt)
		if got := filter.Lookup("region").StringValue(); got != "india" {
			t.Errorf("filter.region = %q, want india", got)
		}
		if got := filter.Lookup("role").StringValue(); got != domain.RoleUser {
			t.Errorf("filter.role = %q, want user", got)
		}
		if got, ok := filter.Lookup("disabled").BooleanOK(); !ok || got {
			t.Errorf("filter.disabled = %v, want false (hidden excluded by default)", got)
		}
	})

	mt.Run("include_hidden drops the disabled clause", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		includeHidden := true
		_, err := h.AdminListUsers(userCtx(regionalAdmin("us")), api.AdminListUsersRequestObject{
			Params: api.AdminListUsersParams{IncludeHidden: &includeHidden},
		})
		if err != nil {
			t.Fatalf("AdminListUsers: %v", err)
		}
		filter := findFilter(t, mt)
		if _, err := filter.LookupErr("disabled"); err == nil {
			t.Error("filter still pins disabled despite include_hidden=1")
		}
	})
}

func TestAdminListUsers_SuperAdminSeesAllRegions(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("no region clause", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		if _, err := h.AdminListUsers(userCtx(superAdmin()), api.AdminListUsersRequestObject{}); err != nil {
			t.Fatalf("AdminListUsers: %v", err)
		}
		filter := findFilter(t, mt)
		if _, err := filter.LookupErr("region"); err == nil {
			t.Error("super admin list should not filter by region")
		}
		if _, err := filter.LookupErr("role"); err == nil {
			t.Error("super admin list should not filter by role (sees admins too)")
		}
	})
}

func TestAdminGetUser_OutOfRegionReadsAsNotFound(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("other region target", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminGetUser(userCtx(regionalAdmin("india")), api.AdminGetUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminGetUser: %v", err)
		}
		if _, ok := resp.(api.AdminGetUser404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404 (no enumeration)", resp)
		}
	})

	mt.Run("admin target is out of scope for an admin", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "peeradmin", "irrelevant1", domain.RoleAdmin, "india", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminGetUser(userCtx(regionalAdmin("india")), api.AdminGetUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminGetUser: %v", err)
		}
		if _, ok := resp.(api.AdminGetUser404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404 (admins never manage admins)", resp)
		}
	})

	mt.Run("super admin reaches any region", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminGetUser(userCtx(superAdmin()), api.AdminGetUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminGetUser: %v", err)
		}
		got, ok := resp.(api.AdminGetUser200JSONResponse)
		if !ok {
			t.Fatalf("response = %T, want 200", resp)
		}
		if got.Region != "europe" {
			t.Errorf("target region = %q, want europe", got.Region)
		}
	})
}

func TestAdminResetLockout_ClearsRecoveryNotLoginFailures(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("reset", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "india",
			func(m bson.M) { m["locked"] = true; m["security_question_failures"] = 3; m["login_failures"] = 7 })
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminResetLockout(userCtx(regionalAdmin("india")), api.AdminResetLockoutRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminResetLockout: %v", err)
		}
		if _, ok := resp.(api.AdminResetLockout204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}

		set := firstUpdateSet(t, mt)
		if locked, _ := set.Lookup("locked").BooleanOK(); locked {
			t.Error("locked not cleared")
		}
		if n, _ := set.Lookup("security_question_failures").AsInt64OK(); n != 0 {
			t.Errorf("security_question_failures = %d, want 0", n)
		}
		// DD-001 §8: login failures stay untouched.
		if _, err := set.LookupErr("login_failures"); err == nil {
			t.Error("reset-lockout must not touch login_failures")
		}
	})
}

func TestAdminHideUser_DisablesAndKillsSessions(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("hide", func(mt *mtest.T) {
		targetID := primitive.NewObjectID()
		target := userDocument(t, targetID, "bob", "irrelevant1", domain.RoleUser, "india", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),                           // update disabled
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}), // delete sessions
		)

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminHideUser(userCtx(regionalAdmin("india")), api.AdminHideUserRequestObject{
			Id: targetID.Hex(),
		})
		if err != nil {
			t.Fatalf("AdminHideUser: %v", err)
		}
		if _, ok := resp.(api.AdminHideUser204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}
		set := firstUpdateSet(t, mt)
		if disabled, _ := set.Lookup("disabled").BooleanOK(); !disabled {
			t.Error("disabled not set true")
		}
	})
}

func TestAdminDeleteUser_RemovesUserHoldingsSessions(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("delete cascades", func(mt *mtest.T) {
		targetID := primitive.NewObjectID()
		target := userDocument(t, targetID, "bob", "irrelevant1", domain.RoleUser, "india", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 5}),   // holdings
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 8}),   // transactions
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 4}),   // watchlist
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 300}), // history rows
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 300}), // overall days
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 2}),   // sessions
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),   // user
		)

		// Production wiring: portfolio_overall attached (PD-059).
		h := overallHandler(mt)
		resp, err := h.AdminDeleteUser(userCtx(regionalAdmin("india")), api.AdminDeleteUserRequestObject{
			Id: targetID.Hex(),
		})
		if err != nil {
			t.Fatalf("AdminDeleteUser: %v", err)
		}
		if _, ok := resp.(api.AdminDeleteUser204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}

		var deleted []string
		for _, e := range mt.GetAllStartedEvents() {
			if e.CommandName == "delete" {
				deleted = append(deleted, e.Command.Lookup("delete").StringValue())
			}
		}
		want := []string{"holdings", "transactions", "watchlist", "portfolio_snapshots", "portfolio_overall", "sessions", "users"}
		if strings.Join(deleted, ",") != strings.Join(want, ",") {
			t.Errorf("deleted collections = %v; want %v — nothing of the portfolio may outlive the account, which goes last", deleted, want)
		}
	})
}

func TestAdminPromoteUser(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("user becomes admin, region kept", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminPromoteUser(userCtx(superAdmin()), api.AdminPromoteUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminPromoteUser: %v", err)
		}
		got, ok := resp.(api.AdminPromoteUser200JSONResponse)
		if !ok {
			t.Fatalf("response = %T, want 200", resp)
		}
		if got.Role != api.UserRoleAdmin || got.Region != "europe" {
			t.Errorf("promoted = role %q region %q, want admin/europe", got.Role, got.Region)
		}
	})

	mt.Run("promoting an admin is a 400", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleAdmin, "europe", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminPromoteUser(userCtx(superAdmin()), api.AdminPromoteUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminPromoteUser: %v", err)
		}
		if _, ok := resp.(api.AdminPromoteUser400JSONResponse); !ok {
			t.Fatalf("response = %T, want 400", resp)
		}
	})

	mt.Run("regional admins cannot promote", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminPromoteUser(userCtx(regionalAdmin("india")), api.AdminPromoteUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminPromoteUser: %v", err)
		}
		if _, ok := resp.(api.AdminPromoteUser403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})
}

func TestAdminDemoteUser(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("admin becomes user", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleAdmin, "us", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminDemoteUser(userCtx(superAdmin()), api.AdminDemoteUserRequestObject{
			Id: primitive.NewObjectID().Hex(),
		})
		if err != nil {
			t.Fatalf("AdminDemoteUser: %v", err)
		}
		got, ok := resp.(api.AdminDemoteUser200JSONResponse)
		if !ok {
			t.Fatalf("response = %T, want 200", resp)
		}
		if got.Role != api.UserRoleUser {
			t.Errorf("demoted role = %q, want user", got.Role)
		}
	})

	mt.Run("super admin cannot demote itself", func(mt *mtest.T) {
		caller := superAdmin()
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminDemoteUser(userCtx(caller), api.AdminDemoteUserRequestObject{
			Id: caller.ID.Hex(),
		})
		if err != nil {
			t.Fatalf("AdminDemoteUser: %v", err)
		}
		if _, ok := resp.(api.AdminDemoteUser403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403 (self-demotion forbidden)", resp)
		}
	})
}

func TestAdminSetUserGold(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("super admin enables gold on any account", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserGold(userCtx(superAdmin()), api.AdminSetUserGoldRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.GoldToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserGold: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserGold204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}
	})

	mt.Run("super admin may toggle its own account", func(mt *mtest.T) {
		caller := superAdmin()
		self := userDocument(t, caller.ID, "admin", "irrelevant1", domain.RoleSuperAdmin, "", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, self),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserGold(userCtx(caller), api.AdminSetUserGoldRequestObject{
			Id:   caller.ID.Hex(),
			Body: &api.GoldToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserGold: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserGold204Response); !ok {
			t.Fatalf("response = %T, want 204 (self-toggle allowed)", resp)
		}
	})

	mt.Run("regional admins cannot toggle gold", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserGold(userCtx(regionalAdmin("india")), api.AdminSetUserGoldRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.GoldToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserGold: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserGold403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})

	mt.Run("unknown target is a 404", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserGold(userCtx(superAdmin()), api.AdminSetUserGoldRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.GoldToggleRequest{Enabled: false},
		})
		if err != nil {
			t.Fatalf("AdminSetUserGold: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserGold404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", resp)
		}
	})
}

func TestAdminSetUserPremium(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("super admin enables premium on any account", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserPremium(userCtx(superAdmin()), api.AdminSetUserPremiumRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.PremiumToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserPremium: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserPremium204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}
	})

	mt.Run("super admin may toggle its own account", func(mt *mtest.T) {
		caller := superAdmin()
		self := userDocument(t, caller.ID, "admin", "irrelevant1", domain.RoleSuperAdmin, "", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, self),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserPremium(userCtx(caller), api.AdminSetUserPremiumRequestObject{
			Id:   caller.ID.Hex(),
			Body: &api.PremiumToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserPremium: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserPremium204Response); !ok {
			t.Fatalf("response = %T, want 204 (self-toggle allowed)", resp)
		}
	})

	mt.Run("regional admins cannot toggle premium", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserPremium(userCtx(regionalAdmin("india")), api.AdminSetUserPremiumRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.PremiumToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserPremium: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserPremium403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})

	mt.Run("unknown target is a 404", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserPremium(userCtx(superAdmin()), api.AdminSetUserPremiumRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.PremiumToggleRequest{Enabled: false},
		})
		if err != nil {
			t.Fatalf("AdminSetUserPremium: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserPremium404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", resp)
		}
	})
}

// PD-052: the per-user switch back to the History-based investment delta,
// on the shared super-admin flag path.
func TestAdminSetUserDeltaFromHistory(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("super admin switches an account to History", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserDeltaFromHistory(userCtx(superAdmin()), api.AdminSetUserDeltaFromHistoryRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UserFlagToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserDeltaFromHistory: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserDeltaFromHistory204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "update" {
				set := event.Command.Lookup("updates").Array().Index(0).Value().Document().Lookup("u", "$set").Document()
				if enabled, ok := set.Lookup("delta_from_history").BooleanOK(); !ok || !enabled {
					t.Errorf("update $set = %v; want delta_from_history true", set)
				}
			}
		}
	})

	mt.Run("regional admins cannot switch it", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserDeltaFromHistory(userCtx(regionalAdmin("india")), api.AdminSetUserDeltaFromHistoryRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UserFlagToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserDeltaFromHistory: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserDeltaFromHistory403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})

	mt.Run("unknown target is a 404", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserDeltaFromHistory(userCtx(superAdmin()), api.AdminSetUserDeltaFromHistoryRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UserFlagToggleRequest{Enabled: false},
		})
		if err != nil {
			t.Fatalf("AdminSetUserDeltaFromHistory: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserDeltaFromHistory404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", resp)
		}
	})
}

// PD-054: the per-user switch to the glass UI, on the shared super-admin
// flag path.
func TestAdminSetUserUiRevamp(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("super admin switches an account to the glass UI", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserUiRevamp(userCtx(superAdmin()), api.AdminSetUserUiRevampRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UserFlagToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserUiRevamp: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserUiRevamp204Response); !ok {
			t.Fatalf("response = %T, want 204", resp)
		}
		updated := false
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "update" {
				updated = true
				set := event.Command.Lookup("updates").Array().Index(0).Value().Document().Lookup("u", "$set").Document()
				if enabled, ok := set.Lookup("ui_revamp").BooleanOK(); !ok || !enabled {
					t.Errorf("update $set = %v; want ui_revamp true", set)
				}
				if mode, _ := set.Lookup("ui_mode").StringValueOK(); mode != domain.UiModeGlass {
					t.Errorf("update $set = %v; want ui_mode glass kept in step", set)
				}
			}
		}
		if !updated {
			t.Fatal("no update command sent")
		}
	})

	mt.Run("regional admins cannot switch it", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserUiRevamp(userCtx(regionalAdmin("india")), api.AdminSetUserUiRevampRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UserFlagToggleRequest{Enabled: true},
		})
		if err != nil {
			t.Fatalf("AdminSetUserUiRevamp: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserUiRevamp403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})

	mt.Run("unknown target is a 404", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserUiRevamp(userCtx(superAdmin()), api.AdminSetUserUiRevampRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UserFlagToggleRequest{Enabled: false},
		})
		if err != nil {
			t.Fatalf("AdminSetUserUiRevamp: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserUiRevamp404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", resp)
		}
	})
}

// PD-059: the per-account interface writes ui_mode and keeps ui_revamp in step.
func TestAdminSetUserUiMode(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	setOf := func(mt *mtest.T) bson.Raw {
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "update" {
				return event.Command.Lookup("updates").Array().Index(0).Value().Document().Lookup("u", "$set").Document()
			}
		}
		mt.Fatal("no update command sent")
		return nil
	}

	for _, testCase := range []struct {
		mode      api.UiModeRequestMode
		wantGlass bool
	}{
		{mode: api.UiModeRequestModeUi2, wantGlass: false},
		{mode: api.UiModeRequestModeGlass, wantGlass: true},
		{mode: api.UiModeRequestModeClassic, wantGlass: false},
	} {
		mt.Run("super admin sets "+string(testCase.mode), func(mt *mtest.T) {
			target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
				mtest.CreateSuccessResponse(),
			)
			h := newIntegrationHandler(mt, &mockPriceFetcher{})
			resp, err := h.AdminSetUserUiMode(userCtx(superAdmin()), api.AdminSetUserUiModeRequestObject{
				Id:   primitive.NewObjectID().Hex(),
				Body: &api.UiModeRequest{Mode: testCase.mode},
			})
			if err != nil {
				t.Fatalf("AdminSetUserUiMode: %v", err)
			}
			if _, ok := resp.(api.AdminSetUserUiMode204Response); !ok {
				t.Fatalf("response = %T, want 204", resp)
			}
			set := setOf(mt)
			if mode, _ := set.Lookup("ui_mode").StringValueOK(); mode != string(testCase.mode) {
				t.Errorf("$set ui_mode = %q; want %q", mode, testCase.mode)
			}
			if glass, _ := set.Lookup("ui_revamp").BooleanOK(); glass != testCase.wantGlass {
				t.Errorf("$set ui_revamp = %v; want %v", glass, testCase.wantGlass)
			}
		})
	}

	mt.Run("an unknown mode is a 400", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserUiMode(userCtx(superAdmin()), api.AdminSetUserUiModeRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UiModeRequest{Mode: "neon"},
		})
		if err != nil {
			t.Fatalf("AdminSetUserUiMode: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserUiMode400JSONResponse); !ok {
			t.Fatalf("response = %T, want 400", resp)
		}
	})

	mt.Run("regional admins cannot set it", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserUiMode(userCtx(regionalAdmin("india")), api.AdminSetUserUiModeRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UiModeRequest{Mode: api.UiModeRequestModeUi2},
		})
		if err != nil {
			t.Fatalf("AdminSetUserUiMode: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserUiMode403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})

	mt.Run("unknown target is a 404", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserUiMode(userCtx(superAdmin()), api.AdminSetUserUiModeRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.UiModeRequest{Mode: api.UiModeRequestModeUi2},
		})
		if err != nil {
			t.Fatalf("AdminSetUserUiMode: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserUiMode404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", resp)
		}
	})
}

func TestAdminSetUserRegion(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("moves any account", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleAdmin, "us", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserRegion(userCtx(superAdmin()), api.AdminSetUserRegionRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.RegionUpdateRequest{Region: "india"},
		})
		if err != nil {
			t.Fatalf("AdminSetUserRegion: %v", err)
		}
		got, ok := resp.(api.AdminSetUserRegion200JSONResponse)
		if !ok {
			t.Fatalf("response = %T, want 200", resp)
		}
		if got.Region != "india" {
			t.Errorf("region = %q, want india", got.Region)
		}
	})

	mt.Run("invalid region is a 400", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserRegion(userCtx(superAdmin()), api.AdminSetUserRegionRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &api.RegionUpdateRequest{Region: "atlantis"},
		})
		if err != nil {
			t.Fatalf("AdminSetUserRegion: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserRegion400JSONResponse); !ok {
			t.Fatalf("response = %T, want 400", resp)
		}
	})

	mt.Run("cannot move itself", func(mt *mtest.T) {
		caller := superAdmin()
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminSetUserRegion(userCtx(caller), api.AdminSetUserRegionRequestObject{
			Id:   caller.ID.Hex(),
			Body: &api.RegionUpdateRequest{Region: "india"},
		})
		if err != nil {
			t.Fatalf("AdminSetUserRegion: %v", err)
		}
		if _, ok := resp.(api.AdminSetUserRegion403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})
}

func TestAdminListAdmins(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("filters to admin roles", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch))
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		if _, err := h.AdminListAdmins(userCtx(superAdmin()), api.AdminListAdminsRequestObject{}); err != nil {
			t.Fatalf("AdminListAdmins: %v", err)
		}
		filter := findFilter(t, mt)
		if _, err := filter.LookupErr("role"); err != nil {
			t.Error("admins list missing role filter")
		}
	})

	mt.Run("regional admin is refused", func(mt *mtest.T) {
		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminListAdmins(userCtx(regionalAdmin("india")), api.AdminListAdminsRequestObject{})
		if err != nil {
			t.Fatalf("AdminListAdmins: %v", err)
		}
		if _, ok := resp.(api.AdminListAdmins403JSONResponse); !ok {
			t.Fatalf("response = %T, want 403", resp)
		}
	})
}

func TestAdminCreateUserHolding_StampsTargetOwner(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("insert carries the target's user_id", func(mt *mtest.T) {
		targetID := primitive.NewObjectID()
		target := userDocument(t, targetID, "bob", "irrelevant1", domain.RoleUser, "india", nil)
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateSuccessResponse(),
		)

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		body := api.HoldingInput{Script: "TCS", Exchange: "NSE", Type: "stock"}
		resp, err := h.AdminCreateUserHolding(userCtx(regionalAdmin("india")), api.AdminCreateUserHoldingRequestObject{
			Id:   targetID.Hex(),
			Body: &body,
		})
		if err != nil {
			t.Fatalf("AdminCreateUserHolding: %v", err)
		}
		if _, ok := resp.(api.AdminCreateUserHolding201JSONResponse); !ok {
			t.Fatalf("response = %T, want 201", resp)
		}

		for _, e := range mt.GetAllStartedEvents() {
			if e.CommandName != "insert" || e.Command.Lookup("insert").StringValue() != "holdings" {
				continue
			}
			doc := e.Command.Lookup("documents").Array().Index(0).Value().Document()
			oid, ok := doc.Lookup("user_id").ObjectIDOK()
			if !ok || oid != targetID {
				t.Fatalf("inserted user_id = %v, want target %s", oid, targetID.Hex())
			}
			return
		}
		t.Fatal("no holdings insert issued")
	})

	mt.Run("out-of-region target reads as 404", func(mt *mtest.T) {
		target := userDocument(t, primitive.NewObjectID(), "bob", "irrelevant1", domain.RoleUser, "europe", nil)
		mt.AddMockResponses(mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target))

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		body := api.HoldingInput{Script: "TCS", Exchange: "NSE", Type: "stock"}
		resp, err := h.AdminCreateUserHolding(userCtx(regionalAdmin("india")), api.AdminCreateUserHoldingRequestObject{
			Id:   primitive.NewObjectID().Hex(),
			Body: &body,
		})
		if err != nil {
			t.Fatalf("AdminCreateUserHolding: %v", err)
		}
		if _, ok := resp.(api.AdminCreateUserHolding404JSONResponse); !ok {
			t.Fatalf("response = %T, want 404", resp)
		}
	})
}

func TestAdminListUserHoldings_ScopedToTarget(t *testing.T) {
	t.Parallel()
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))

	mt.Run("list", func(mt *mtest.T) {
		targetID := primitive.NewObjectID()
		target := userDocument(t, targetID, "bob", "irrelevant1", domain.RoleUser, "india", nil)
		holdingsNS := mt.DB.Name() + ".holdings"
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, usersNS(mt), mtest.FirstBatch, target),
			mtest.CreateCursorResponse(0, holdingsNS, mtest.FirstBatch),
			// List enriches holdings with opening-date status (Find transactions).
			mtest.CreateCursorResponse(0, mt.DB.Name()+".transactions", mtest.FirstBatch),
		)

		h := newIntegrationHandler(mt, &mockPriceFetcher{})
		resp, err := h.AdminListUserHoldings(userCtx(regionalAdmin("india")), api.AdminListUserHoldingsRequestObject{
			Id: targetID.Hex(),
		})
		if err != nil {
			t.Fatalf("AdminListUserHoldings: %v", err)
		}
		if _, ok := resp.(api.AdminListUserHoldings200JSONResponse); !ok {
			t.Fatalf("response = %T, want 200", resp)
		}

		// second find (holdings) must pin the target's user_id
		var sawHoldingsFind bool
		for _, e := range mt.GetAllStartedEvents() {
			if e.CommandName != "find" || e.Command.Lookup("find").StringValue() != "holdings" {
				continue
			}
			sawHoldingsFind = true
			oid, ok := e.Command.Lookup("filter").Document().Lookup("user_id").ObjectIDOK()
			if !ok || oid != targetID {
				t.Fatalf("holdings find user_id = %v, want %s", oid, targetID.Hex())
			}
		}
		if !sawHoldingsFind {
			t.Fatal("no holdings find issued")
		}
	})
}

func TestAdminGetUserSummary_PlainUserRefused(t *testing.T) {
	t.Parallel()
	h := newWithDeps(&persistence.Store{}, &mockPriceFetcher{}, nil, nil, false)
	caller := scopedUser() // role: user
	_, err := h.AdminGetUserSummary(userCtx(caller), api.AdminGetUserSummaryRequestObject{
		Id: primitive.NewObjectID().Hex(),
	})
	if err == nil {
		t.Fatal("expected an authorization error for a plain user")
	}
}
