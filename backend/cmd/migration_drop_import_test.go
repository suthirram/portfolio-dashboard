package cmd

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/persistence"
)

func TestDropImportStepIsRegistered(t *testing.T) {
	t.Parallel()
	for _, step := range migrationSteps(&persistence.Store{}, zap.NewNop()) {
		if step.Version() == "20261202_01" {
			return
		}
	}
	t.Fatal("drop-import step 20261202_01 is not in the migration registry")
}

func TestDropImportStepUnsetsImportField(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("update shape", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateSuccessResponse())
		next, err := newDropImportStep(persistence.New(mt.DB), zap.NewNop()).Run(context.Background(), nil)
		if err != nil || next != nil {
			t.Fatalf("Run = %v, %v; want done in one batch", next, err)
		}
		update := mt.GetStartedEvent().Command.Lookup("updates").Array().Index(0).Value().Document()
		if exists, ok := update.Lookup("q", "import", "$exists").BooleanOK(); !ok || !exists {
			t.Error("filter must select documents with import: {$exists: true}")
		}
		if unset := update.Lookup("u", "$unset", "import").StringValue(); unset != "" {
			t.Errorf("$unset import = %q; want empty string", unset)
		}
		if multi, _ := update.Lookup("multi").BooleanOK(); !multi {
			t.Error("must update every matching document")
		}
	})
}
