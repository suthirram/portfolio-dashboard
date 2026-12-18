package persistence

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

// Linking a symbol that open (state none) companies still own, which is what
// a rejected suggestion leaves behind, must take the symbol off them: an
// emptied company is deleted, one with other symbols keeps those, and the
// company being edited is untouched. Open companies are read with a constant
// filter (no caller symbol in any query) and written by _id with a state
// guard, so a company that has since been decided is left alone.
func TestReleaseSymbols_OnlyTouchesOpenCompanies(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("release", func(mt *mtest.T) {
		keep, emptied, shared := primitive.NewObjectID(), primitive.NewObjectID(), primitive.NewObjectID()
		company := func(id primitive.ObjectID, symbols ...string) bson.D {
			list := bson.A{}
			for _, symbol := range symbols {
				list = append(list, symbol)
			}
			return bson.D{{Key: "_id", Value: id}, {Key: "symbols", Value: list}, {Key: "state", Value: "none"}}
		}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+".companies", mtest.FirstBatch,
				company(keep, "JPL.NS", "JPL.BO"), company(emptied, "JPL.BO"), company(shared, "JPL.BO", "TCS.NS")),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
		)

		if err := New(mt.DB).Companies.ReleaseSymbols(context.Background(), []string{"JPL.BO"}, keep); err != nil {
			t.Fatalf("ReleaseSymbols = %v", err)
		}

		read := mt.GetStartedEvent()
		if read == nil || read.CommandName != "find" {
			t.Fatalf("first command = %v, want find", read)
		}
		filter := read.Command.Lookup("filter").Document()
		fields, _ := filter.Elements()
		if state, _ := filter.Lookup("state").StringValueOK(); state != "none" || len(fields) != 1 {
			t.Errorf("find filter = %s, want only state none (no caller-supplied symbol)", filter)
		}

		drop := mt.GetStartedEvent()
		if drop == nil || drop.CommandName != "delete" {
			t.Fatalf("second command = %v, want delete of the emptied company", drop)
		}
		deleted := drop.Command.Lookup("deletes").Array().Index(0).Value().Document()
		if id, _ := deleted.Lookup("q", "_id").ObjectIDOK(); id != emptied {
			t.Errorf("deleted %v, want only the emptied company %v", id, emptied)
		}
		if state, _ := deleted.Lookup("q", "state").StringValueOK(); state != "none" {
			t.Errorf("delete guard state = %q, want none", state)
		}

		trim := mt.GetStartedEvent()
		if trim == nil || trim.CommandName != "update" {
			t.Fatalf("third command = %v, want update of the shared company", trim)
		}
		updated := trim.Command.Lookup("updates").Array().Index(0).Value().Document()
		if id, _ := updated.Lookup("q", "_id").ObjectIDOK(); id != shared {
			t.Errorf("updated %v, want the shared company %v", id, shared)
		}
		left, _ := updated.Lookup("u", "$set", "symbols").Array().Values()
		if len(left) != 1 || left[0].StringValue() != "TCS.NS" {
			t.Errorf("remaining symbols = %v, want only TCS.NS", left)
		}
		if extra := mt.GetStartedEvent(); extra != nil {
			t.Errorf("unexpected extra command %v: the company being edited must be untouched", extra.CommandName)
		}
	})
}

func TestWithoutSymbols(t *testing.T) {
	tests := []struct {
		name        string
		have, drop  []string
		want        []string
		wantChanged bool
	}{
		{"removes only the named symbols", []string{"JPL.NS", "JPL.BO"}, []string{"JPL.BO"}, []string{"JPL.NS"}, true},
		{"nothing to remove", []string{"JPL.NS"}, []string{"TCS.NS"}, []string{"JPL.NS"}, false},
		{"empties the company", []string{"JPL.BO"}, []string{"JPL.BO", "X"}, []string{}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, changed := withoutSymbols(test.have, test.drop)
			if changed != test.wantChanged || len(got) != len(test.want) {
				t.Fatalf("withoutSymbols = %v, %v; want %v, %v", got, changed, test.want, test.wantChanged)
			}
			for index := range got {
				if got[index] != test.want[index] {
					t.Errorf("withoutSymbols = %v, want %v", got, test.want)
				}
			}
		})
	}
}
