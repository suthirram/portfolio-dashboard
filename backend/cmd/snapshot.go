package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/config"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

var (
	flagSnapshotDate   string
	flagSnapshotUser   string
	flagSnapshotDryRun bool
)

var snapshotCmd = &cobra.Command{
	Use:   "snapshot",
	Short: "Run the daily portfolio snapshot job",
	Long: `Builds a daily portfolio snapshot for every non-disabled user on
the configured date and persists it in the portfolio_snapshots collection.

Defaults to the current IST trading day (08:00 IST cut-over) and every
active user. The date is fixed for the 24h window from 08:00 IST until
07:59 IST the next day, so any run inside that window — scheduled or
manual — records the same date and never hops to overwrite an adjacent
day's history. The job is idempotent: a re-run for the same (user, date)
overwrites cron-sourced regions and preserves manual overrides
(PRD-002 / DD-002).

This subcommand is what the external cron / Cloud Scheduler invokes; the
web 'serve' process does not own any schedule.`,
	RunE: runSnapshot,
}

func init() {
	snapshotCmd.Flags().StringVar(&flagSnapshotDate, "date", "",
		"UTC date in YYYY-MM-DD; defaults to the current IST trading day (08:00 IST cut-over)")
	snapshotCmd.Flags().StringVar(&flagSnapshotUser, "user", "",
		"restrict the run to one user id (hex); defaults to all active users")
	snapshotCmd.Flags().BoolVar(&flagSnapshotDryRun, "dry-run", false,
		"build snapshots and print the report, but do not write to MongoDB")

	rootCmd.AddCommand(snapshotCmd)
}

func runSnapshot(cmd *cobra.Command, _ []string) error {
	cfg := buildSnapshotConfig(cmd)
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}

	logger, err := logging.New(os.Stdout, cfg.LogFormat, cfg.LogLevel)
	if err != nil {
		return fmt.Errorf("init logger: %w", err)
	}
	undo := zap.ReplaceGlobals(logger)
	defer undo()

	date := tradingDate(time.Now())
	if flagSnapshotDate != "" {
		parsed, err := time.Parse("2006-01-02", flagSnapshotDate)
		if err != nil {
			return fmt.Errorf("parse --date %q: %w", flagSnapshotDate, err)
		}
		date = parsed.UTC()
	}

	var userID primitive.ObjectID
	if flagSnapshotUser != "" {
		uid, err := primitive.ObjectIDFromHex(flagSnapshotUser)
		if err != nil {
			return fmt.Errorf("parse --user %q: %w", flagSnapshotUser, err)
		}
		userID = uid
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.StartupTimeout+10*time.Minute)
	defer cancel()

	database, disconnect, err := connectMongo(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer disconnect()

	store := persistence.New(database)
	store.AttachOverall()
	priceSvc := services.NewPriceService(logger, services.NewMfapiClient(logger))
	snapSvc := services.NewSnapshotService(store.Holdings, store.Snapshots, store.Users, priceSvc, logger)
	snapSvc.Overall = store.Overall
	snapSvc.Closes = priceSvc

	report, err := snapSvc.Run(ctx, services.RunOptions{
		Date:   date,
		UserID: userID,
		DryRun: flagSnapshotDryRun,
	})
	if err != nil {
		return fmt.Errorf("snapshot run: %w", err)
	}

	logger.Info("snapshot run complete",
		zap.String("date", domain.UTCDate(report.Date).Format("2006-01-02")),
		zap.Int("total", report.Total),
		zap.Int("succeeded", report.Succeeded),
		zap.Int("failed", len(report.UserErrors)),
		zap.Bool("dry_run", flagSnapshotDryRun),
	)

	// The shared watchlist history is a separate step after the user
	// snapshots: it never changes their outcome.
	if appendsSymbolHistory(flagSnapshotUser, flagSnapshotDate) {
		runSymbolHistoryStep(ctx, services.NewSymbolHistoryService(store.SymbolPrices, priceSvc, store.Watchlist, logger), flagSnapshotDryRun, logger)
	} else {
		logger.Info("symbol history step skipped: --user/--date scope the run to one user's snapshots")
	}

	if report.HasErrors() {
		return fmt.Errorf("snapshot run had %d user-level failures", len(report.UserErrors))
	}
	return nil
}

// appendsSymbolHistory: the shared watchlist history is global market data, so
// it belongs to the ordinary daily run only. A run scoped to one user or
// replaying a date would otherwise fetch and write every user's watched
// symbols.
func appendsSymbolHistory(userFlag, dateFlag string) bool {
	return userFlag == "" && dateFlag == ""
}

// symbolHistoryStep is what the snapshot job needs of the history service.
type symbolHistoryStep interface {
	AppendToday(ctx context.Context, dryRun bool) (services.SymbolHistoryReport, error)
}

// runSymbolHistoryStep appends today's candles for every watched symbol. Its
// failures are logged and swallowed so the user-snapshot result stands; with
// dryRun the service neither fetches nor writes (the flag promises no MongoDB
// writes) and only reports how many symbols it would cover.
func runSymbolHistoryStep(ctx context.Context, step symbolHistoryStep, dryRun bool, logger *zap.Logger) {
	report, err := step.AppendToday(ctx, dryRun)
	if err != nil {
		logger.Warn("symbol history step failed", zap.Error(err))
		return
	}
	logger.Info("symbol history step complete",
		zap.Int("symbols", report.Symbols),
		zap.Int("failed", report.Failed),
		zap.Bool("dry_run", report.DryRun),
	)
}

// tradingDate maps a wall-clock instant to the snapshot date it belongs to,
// using an 08:00 IST cut-over. Every run from 1st 08:00 IST up to 2nd
// 07:59 IST records the 1st; at 2nd 08:00 IST the date rolls to the 2nd.
// This stops intraday / manual re-runs from hopping the date and clobbering
// the wrong day's history: within one IST trading window they all upsert the
// same (user, date) row. The returned value is the UTC midnight of that
// calendar day, matching how snapshot rows are keyed (domain.UTCDate).
func tradingDate(now time.Time) time.Time {
	return services.SnapshotTradingDay(now)
}

// buildSnapshotConfig reuses serve's flags. The snapshot subcommand
// piggybacks on the same defaults+env+flags layering as serve so a single
// container image can run either path with one config set.
func buildSnapshotConfig(cmd *cobra.Command) config.Config {
	cfg := config.Default()
	cfg.ApplyEnv()
	// Snapshot does not own port / log overrides on the CLI surface in
	// v1, but inherits MongoDB-related env. If we add overrides later
	// we layer them here the same way serve does.
	_ = cmd
	return cfg
}
