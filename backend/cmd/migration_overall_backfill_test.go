package cmd

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
)

func TestOverallBackfillIsRegistered(t *testing.T) {
	t.Parallel()
	for _, step := range migrationSteps(&persistence.Store{}, zap.NewNop()) {
		if step.Version() == "20261118_02" {
			return
		}
	}
	t.Fatal("overall backfill step 20261118_02 is not in the migration registry")
}

func TestNextOverallUser(t *testing.T) {
	t.Parallel()
	first, second := primitive.NewObjectID(), primitive.NewObjectID()
	userIds := []primitive.ObjectID{first, second}
	if got, ok := nextOverallUser(userIds, nil); !ok || got != first {
		t.Errorf("first batch = %v; want the first user", got)
	}
	cursor := first.Hex()
	if got, ok := nextOverallUser(userIds, &cursor); !ok || got != second {
		t.Errorf("after the first = %v; want the second user", got)
	}
	cursor = second.Hex()
	if _, ok := nextOverallUser(userIds, &cursor); ok {
		t.Error("after the last user the step must be done")
	}
}
