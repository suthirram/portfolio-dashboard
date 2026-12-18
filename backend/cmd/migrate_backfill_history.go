package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/services"
)

var (
	flagBackfillUser    string
	flagBackfillFrom    string
	flagBackfillTo      string
	flagBackfillAliases map[string]string
	flagBackfillDryRun  bool
)

// migrateBackfillHistoryCmd writes the daily snapshots one user never had,
// from the user's own ledger valued at Yahoo daily closes. It reads and writes
// only the named user; days that already have a row are never touched.
var migrateBackfillHistoryCmd = &cobra.Command{
	Use:   "backfill-history",
	Short: "Backfill one user's missing history from their ledger and Yahoo closes",
	Long: `Builds a snapshot row for every calendar day from --from up to --to
(default: the day before the user's earliest existing row), replaying the
user's ledger as of that day and valuing each position at the Yahoo daily
close. Days that already have a row are skipped, so the command is safe to
repeat. A symbol Yahoo cannot serve can be priced from another ticker with
--alias OLD=NEW; anything still unpriced is valued at the user's nearest
stored close, then at average cost, and listed in the report.

Run with --dry-run first. Afterwards run 'migrate overall --user <id>' to
fill the exchange rates.`,
	Args: cobra.NoArgs,
	RunE: runMigrateBackfillHistory,
}

func init() {
	migrateBackfillHistoryCmd.Flags().StringVar(&flagBackfillUser, "user", "", "user id (hex) to backfill (required)")
	migrateBackfillHistoryCmd.Flags().StringVar(&flagBackfillFrom, "from", "", "first day, YYYY-MM-DD (required)")
	migrateBackfillHistoryCmd.Flags().StringVar(&flagBackfillTo, "to", "", "last day, YYYY-MM-DD; default the day before the user's earliest row")
	migrateBackfillHistoryCmd.Flags().StringToStringVar(&flagBackfillAliases, "alias", nil, "price a symbol from another Yahoo ticker, OLD=NEW (repeatable)")
	migrateBackfillHistoryCmd.Flags().BoolVar(&flagBackfillDryRun, "dry-run", false, "report what would be written; write nothing")
	_ = migrateBackfillHistoryCmd.MarkFlagRequired("user")
	_ = migrateBackfillHistoryCmd.MarkFlagRequired("from")
	migrateCmd.AddCommand(migrateBackfillHistoryCmd)
}

func runMigrateBackfillHistory(cmd *cobra.Command, _ []string) error {
	userId, err := primitive.ObjectIDFromHex(flagBackfillUser)
	if err != nil {
		return fmt.Errorf("parse --user %q: %w", flagBackfillUser, err)
	}
	from, err := time.Parse("2006-01-02", flagBackfillFrom)
	if err != nil {
		return fmt.Errorf("parse --from %q: %w", flagBackfillFrom, err)
	}
	var to time.Time
	if flagBackfillTo != "" {
		if to, err = time.Parse("2006-01-02", flagBackfillTo); err != nil {
			return fmt.Errorf("parse --to %q: %w", flagBackfillTo, err)
		}
	}

	ctx, store, logger, closeSession, err := cliSession(cmd)
	if err != nil {
		return err
	}
	defer closeSession()

	priceSvc := services.NewPriceService(logger, services.NewMfapiClient(logger))
	backfill := services.NewHistoryBackfill(store.Holdings, store.Transactions, store.Snapshots, priceSvc, logger)
	report, err := backfill.RunUser(ctx, userId, services.HistoryBackfillOptions{
		From:    from,
		To:      to,
		Aliases: flagBackfillAliases,
		DryRun:  flagBackfillDryRun,
	})
	logBackfillHistoryReport(logger, userId, report, flagBackfillDryRun)
	if err != nil {
		return fmt.Errorf("user %s: %w", userId.Hex(), err)
	}
	return nil
}

func logBackfillHistoryReport(logger *zap.Logger, userId primitive.ObjectID, report services.HistoryBackfillReport, dryRun bool) {
	logger.Info("history backfill",
		zap.String("user_id", userId.Hex()),
		zap.Bool("dry_run", dryRun),
		zap.String("from", domain.UTCDate(report.From).Format("2006-01-02")),
		zap.String("to", domain.UTCDate(report.To).Format("2006-01-02")),
		zap.Int("days", report.Days),
		zap.Int("skipped_existing", report.SkippedExisting),
		zap.Int("skipped_empty", report.SkippedEmpty),
		zap.Int("to_write", report.ToWrite),
		zap.Int("written", report.Written),
		zap.Strings("yahoo_failed", report.FailedSymbols),
	)
	for _, symbol := range report.FallbackSymbols() {
		use := report.Fallbacks[symbol]
		logger.Info("history backfill fallback",
			zap.String("symbol", symbol),
			zap.Int("avg_cost_days", use.AvgCostDays),
			zap.Int("stored_close_days", use.StoredCloseDays),
			zap.String("first_day", use.FirstDay),
			zap.String("last_day", use.LastDay),
		)
	}
}
