package persistence

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

// Linking a symbol that an open (state none) company still owns, which is
// what a rejected suggestion leaves behind, must take the symbol off that
// company and drop it once empty; decided or pending companies are never
// touched, so their symbols still conflict on the unique index.
func TestReleaseSymbols_OnlyTouchesOpenCompanies(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("release", func(mt *mtest.T) {
		keep := primitive.NewObjectID()
		mt.AddMockResponses(
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
		)

		err := New(mt.DB).Companies.ReleaseSymbols(context.Background(), []string{"JPL.BO"}, keep)
		if err != nil {
			t.Fatalf("ReleaseSymbols = %v", err)
		}

		pull := mt.GetStartedEvent()
		if pull == nil || pull.CommandName != "update" {
			t.Fatalf("first command = %v, want update", pull)
		}
		query := pull.Command.Lookup("updates").Array().Index(0).Value().Document()
		if state, _ := query.Lookup("q", "state").StringValueOK(); state != "none" {
			t.Errorf("update matches state %q, want only none", state)
		}
		if id, ok := query.Lookup("q", "_id", "$ne").ObjectIDOK(); !ok || id != keep {
			t.Errorf("update must skip the company being edited, got %v", query.Lookup("q", "_id"))
		}

		drop := mt.GetStartedEvent()
		if drop == nil || drop.CommandName != "delete" {
			t.Fatalf("second command = %v, want delete", drop)
		}
		deleted := drop.Command.Lookup("deletes").Array().Index(0).Value().Document()
		if state, _ := deleted.Lookup("q", "state").StringValueOK(); state != "none" {
			t.Errorf("delete matches state %q, want only none", state)
		}
		if size, ok := deleted.Lookup("q", "symbols", "$size").Int32OK(); !ok || size != 0 {
			t.Errorf("delete must only drop companies left with no symbols, got %v", deleted.Lookup("q"))
		}
	})
}
