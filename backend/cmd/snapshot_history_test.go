package cmd

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/zap"

	"portfolio-dashboard/internal/services"
)

type recordingStep struct {
	dryRun []bool
	err    error
}

func (r *recordingStep) AppendToday(_ context.Context, dryRun bool) (services.SymbolHistoryReport, error) {
	r.dryRun = append(r.dryRun, dryRun)
	return services.SymbolHistoryReport{DryRun: dryRun}, r.err
}

// The snapshot job hands --dry-run to the history step (which then fetches and
// writes nothing), and a failing step is swallowed: it must never change the
// user-snapshot outcome.
func TestRunSymbolHistoryStep_PassesDryRunAndSwallowsFailure(t *testing.T) {
	step := &recordingStep{}
	runSymbolHistoryStep(context.Background(), step, true, zap.NewNop())
	runSymbolHistoryStep(context.Background(), step, false, zap.NewNop())
	if len(step.dryRun) != 2 || !step.dryRun[0] || step.dryRun[1] {
		t.Errorf("dry-run flags passed = %v, want [true false]", step.dryRun)
	}
	failing := &recordingStep{err: errors.New("yahoo down")}
	runSymbolHistoryStep(context.Background(), failing, false, zap.NewNop()) // must not panic or return
}
