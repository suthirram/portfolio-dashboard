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

// The shared history is global market data: only the ordinary daily run
// appends it. A run scoped to one user or replaying a date must not fetch or
// write every user's watched symbols.
func TestAppendsSymbolHistory_OnlyForTheOrdinaryDailyRun(t *testing.T) {
	testCases := []struct {
		name       string
		user, date string
		want       bool
	}{
		{"ordinary daily run", "", "", true},
		{"scoped to one user", "6b25ab942f94875d06b66de0", "", false},
		{"backdated run", "", "2026-12-01", false},
		{"both", "6b25ab942f94875d06b66de0", "2026-12-01", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := appendsSymbolHistory(testCase.user, testCase.date); got != testCase.want {
				t.Errorf("appendsSymbolHistory(%q, %q) = %v, want %v", testCase.user, testCase.date, got, testCase.want)
			}
		})
	}
}
