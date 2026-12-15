package cmd

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
)

func TestClassicToUi2StepIsRegistered(t *testing.T) {
	t.Parallel()
	for _, step := range migrationSteps(&persistence.Store{}, zap.NewNop()) {
		if step.Version() == "20261215_01" {
			return
		}
	}
	t.Fatal("classic-to-ui2 step 20261215_01 is not in the migration registry")
}

func TestClassicToUi2StepOnlyMovesClassicAccounts(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("update shape", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse())
		next, err := newClassicToUi2Step(persistence.New(mt.DB), zap.NewNop()).Run(context.Background(), nil)
		if err != nil || next != nil {
			t.Fatalf("Run = %v, %v; want done in one batch", next, err)
		}
		update := mt.GetStartedEvent().Command.Lookup("updates").Array().Index(0).Value().Document()
		if mode := update.Lookup("q", "ui_mode").StringValue(); mode != "classic" {
			t.Errorf("filter ui_mode = %q; want classic", mode)
		}
		if newMode := update.Lookup("u", "$set", "ui_mode").StringValue(); newMode != "ui2" {
			t.Errorf("$set ui_mode = %q; want ui2", newMode)
		}
		if revamp, _ := update.Lookup("u", "$set", "ui_revamp").BooleanOK(); revamp {
			t.Error("$set ui_revamp must be false (not true) for ui2 accounts")
		}
		if multi, _ := update.Lookup("multi").BooleanOK(); !multi {
			t.Error("must update every matching account")
		}
	})
}
