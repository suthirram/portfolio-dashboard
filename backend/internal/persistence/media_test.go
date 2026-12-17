package persistence

import (
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"

	"portfolio-dashboard/internal/domain"
)

// Reusing stored bytes must write the media document (not only read it), so
// a concurrent transaction deleting it as unreferenced hits a write conflict
// instead of both committing and leaving a reference to deleted bytes.
func TestMediaPut_ReuseWritesTheDocument(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("reuse", func(mt *mtest.T) {
		existing := primitive.NewObjectID()
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "value", Value: bson.D{{Key: "_id", Value: existing}}}))

		id, err := New(mt.DB).Media.Put(context.Background(), domain.Media{Hash: "abc", ContentType: "image/png", Bytes: []byte{1}, CreatedAt: time.Now()})
		if err != nil || id != existing {
			t.Fatalf("Put = %v, %v; want the stored id %v", id, err, existing)
		}

		started := mt.GetStartedEvent()
		if started == nil || started.CommandName != "findAndModify" {
			t.Fatalf("command = %v, want one findAndModify", started)
		}
		if upsert, _ := started.Command.Lookup("upsert").BooleanOK(); !upsert {
			t.Error("Put must upsert so a first upload and a reuse are one write")
		}
		if _, stamped := started.Command.Lookup("update", "$set", "last_used_at").TimeOK(); !stamped {
			t.Error("Put must stamp last_used_at on reuse so reuse and deletion conflict")
		}
		if hash, _ := started.Command.Lookup("query", "hash").StringValueOK(); hash != "abc" {
			t.Errorf("query hash = %q, want abc", hash)
		}
	})
}
