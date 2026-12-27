package services

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
)

func dayOf(value string) time.Time {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func candle(symbol, date string, closePrice float64) domain.SymbolPrice {
	return domain.SymbolPrice{Symbol: symbol, Date: dayOf(date), Close: closePrice, High: closePrice + 1, Low: closePrice - 1}
}

// memorySymbolStore mimics SymbolPriceStore: rows keyed on (symbol, date), one
// complete_through marker per symbol.
type memorySymbolStore struct {
	mu     sync.Mutex
	rows   map[string]domain.SymbolPrice
	marker map[string]time.Time
	writes int
}

func newMemorySymbolStore() *memorySymbolStore {
	return &memorySymbolStore{rows: map[string]domain.SymbolPrice{}, marker: map[string]time.Time{}}
}

func (m *memorySymbolStore) Upsert(_ context.Context, prices []domain.SymbolPrice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	for _, price := range prices {
		m.rows[price.Symbol+"|"+price.Date.Format("2006-01-02")] = price
	}
	return nil
}

func (m *memorySymbolStore) Range(_ context.Context, symbol string, from, to time.Time) ([]domain.SymbolPrice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.SymbolPrice
	for _, price := range m.rows {
		if price.Symbol == symbol && !price.Date.Before(from) && !price.Date.After(to) {
			out = append(out, price)
		}
	}
	// the real store sorts oldest first
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out, nil
}

func (m *memorySymbolStore) CompleteThrough(_ context.Context, symbol string) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	date, ok := m.marker[symbol]
	return date, ok, nil
}

func (m *memorySymbolStore) SetCompleteThrough(_ context.Context, symbol string, date time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	m.marker[symbol] = date
	return nil
}

func (m *memorySymbolStore) AdvanceCompleteThrough(_ context.Context, symbol string, from, to time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current, ok := m.marker[symbol]; !ok || !current.Equal(from) {
		return false, nil
	}
	m.writes++
	m.marker[symbol] = to
	return true, nil
}

func (m *memorySymbolStore) UnsetCompleteThrough(_ context.Context, symbol string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	delete(m.marker, symbol)
	return nil
}

func (m *memorySymbolStore) rowCount(symbol string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, price := range m.rows {
		if price.Symbol == symbol {
			count++
		}
	}
	return count
}

// scriptedCharts answers GetHistory per (symbol, range); a missing entry or a
// failing one errors. It records every call.
type scriptedCharts struct {
	mu      sync.Mutex
	data    map[string][]domain.SymbolPrice
	skipped map[string][]time.Time // days Yahoo listed without a close
	fail    map[string]bool
	calls   []string
}

func (c *scriptedCharts) GetHistory(_ context.Context, symbol, rangeParam string) (ChartHistory, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := symbol + "|" + rangeParam
	c.calls = append(c.calls, key)
	if c.fail[key] {
		return ChartHistory{}, errors.New("yahoo unavailable")
	}
	rows := c.data[key]
	if rows == nil {
		return ChartHistory{}, errors.New("no scripted data for " + key)
	}
	return ChartHistory{Prices: append([]domain.SymbolPrice(nil), rows...), Skipped: c.skipped[key]}, nil
}

func (c *scriptedCharts) yearFetches() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, call := range c.calls {
		if call == "TCS.NS|1y" {
			count++
		}
	}
	return count
}

type watchedList []string

func (w watchedList) WatchedSymbols(context.Context) ([]persistence.SymbolCount, error) {
	out := make([]persistence.SymbolCount, len(w))
	for index, symbol := range w {
		out[index] = persistence.SymbolCount{Symbol: symbol, Holders: 1}
	}
	return out, nil
}

// historyFixture builds a service whose clock is Friday 2026-12-18.
func historyFixture(charts *scriptedCharts, watched ...string) (*SymbolHistoryService, *memorySymbolStore) {
	store := newMemorySymbolStore()
	service := NewSymbolHistoryService(store, charts, watchedList(watched), zap.NewNop())
	service.now = func() time.Time { return dayOf("2026-12-18") }
	return service, store
}

func TestNextComplete(t *testing.T) {
	monday, tuesday, wednesday := dayOf("2026-12-14"), dayOf("2026-12-15"), dayOf("2026-12-16")
	testCases := []struct {
		name    string
		current time.Time
		fetched []time.Time
		want    time.Time
	}{
		{"unset stays unset", time.Time{}, []time.Time{monday, tuesday}, time.Time{}},
		{"window overlapping current advances to the newest", monday, []time.Time{monday, tuesday, wednesday}, wednesday},
		{"window starting right after current keeps current", monday, []time.Time{tuesday, wednesday}, monday},
		{"window starting before current advances", tuesday, []time.Time{monday, tuesday, wednesday}, wednesday},
		{"nothing newer keeps current", wednesday, []time.Time{monday, tuesday}, wednesday},
		{"empty window keeps current", monday, nil, monday},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := nextComplete(testCase.current, testCase.fetched); !got.Equal(testCase.want) {
				t.Errorf("nextComplete = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestRepairAndCoverageThresholds(t *testing.T) {
	today := dayOf("2026-12-18")
	if !needsRepair(time.Time{}, today) {
		t.Error("unset must need repair")
	}
	if needsRepair(dayOf("2026-12-13"), today) {
		t.Error("5 days old needs no repair")
	}
	if !needsRepair(dayOf("2026-12-12"), today) {
		t.Error("6 days old needs repair")
	}
	if isCovered(dayOf("2026-12-17"), domain.SymbolCoverageMinRows-1, today) {
		t.Error("199 rows must not be covered")
	}
	if !isCovered(dayOf("2026-12-17"), domain.SymbolCoverageMinRows, today) {
		t.Error("200 rows and fresh must be covered")
	}
	if isCovered(dayOf("2026-12-01"), 250, today) {
		t.Error("a stale marker must not be covered however many rows exist")
	}
}

func TestSplitSuspected(t *testing.T) {
	testCases := []struct {
		name            string
		stored, fetched map[string]float64
		want            bool
	}{
		{"equal", map[string]float64{"d1": 100}, map[string]float64{"d1": 100}, false},
		{"0.3 percent apart is rounding", map[string]float64{"d1": 100}, map[string]float64{"d1": 100.3}, false},
		{"exactly half after a 2:1 split", map[string]float64{"d1": 200}, map[string]float64{"d1": 100}, true},
		{"doubled after a reverse split", map[string]float64{"d1": 100}, map[string]float64{"d1": 200}, true},
		{"no overlapping dates is no evidence", map[string]float64{"d1": 100}, map[string]float64{"d2": 50}, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := splitSuspected(testCase.stored, testCase.fetched); got != testCase.want {
				t.Errorf("splitSuspected = %v, want %v", got, testCase.want)
			}
		})
	}
}

// Dates come from the exchange's own clock (timestamp + gmtoffset): an NSE
// open at 03:45 UTC is the same Indian day, and a null close skips the candle.
func TestParseChartHistory(t *testing.T) {
	// 2026-12-14, 15 and 16 at 03:45 UTC (09:15 IST).
	body := `{"chart":{"result":[{"meta":{"gmtoffset":19800,"currency":"INR"},"timestamp":[1797219900,1797306300,1797392700],` +
		`"indicators":{"quote":[{"close":[100,null,102],"high":[101,5,null],"low":[99,4,null]}]}}]}}`
	var chart yahooChartResp
	if err := json.Unmarshal([]byte(body), &chart); err != nil {
		t.Fatal(err)
	}
	history := parseChartHistory("TCS.NS", chart)
	got := history.Prices
	if len(got) != 2 {
		t.Fatalf("candles = %+v, want 2 (the null close is skipped)", got)
	}
	if len(history.Skipped) != 1 || history.Skipped[0].Format("2006-01-02") != "2026-12-15" {
		t.Errorf("skipped = %v, want the null-close day 2026-12-15 kept for the gap check", history.Skipped)
	}
	if got[0].Currency != "INR" {
		t.Errorf("currency = %q, want the chart currency INR on every candle", got[0].Currency)
	}
	if got[0].Date.Format("2006-01-02") != "2026-12-14" || got[0].Close != 100 || got[0].High != 101 || got[0].Low != 99 {
		t.Errorf("first candle = %+v", got[0])
	}
	if got[1].Date.Format("2006-01-02") != "2026-12-16" || got[1].High != 102 || got[1].Low != 102 {
		t.Errorf("third candle = %+v, want a null high/low to fall back to the close", got[1])
	}
}

func TestEnsureBackfill_LoadsAYearOnceAndMarksItComplete(t *testing.T) {
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{
		"TCS.NS|1y": {candle("TCS.NS", "2026-12-16", 100), candle("TCS.NS", "2026-12-17", 101)},
	}}
	service, store := historyFixture(charts)

	service.EnsureBackfill(context.Background(), "TCS.NS")
	service.EnsureBackfill(context.Background(), "TCS.NS") // a second watcher
	if charts.yearFetches() != 1 {
		t.Errorf("1y fetches = %d, want 1: a second watcher of a covered symbol fetches nothing", charts.yearFetches())
	}
	if store.rowCount("TCS.NS") != 2 || store.rows["TCS.NS|2026-12-17"].Source != "backfill" {
		t.Errorf("rows = %+v", store.rows)
	}
	if got := store.marker["TCS.NS"]; !got.Equal(dayOf("2026-12-17")) {
		t.Errorf("complete_through = %v, want the newest loaded date", got)
	}
}

func TestEnsureBackfill_FailureLeavesTheRepairFlagged(t *testing.T) {
	charts := &scriptedCharts{fail: map[string]bool{"TCS.NS|1y": true}}
	service, store := historyFixture(charts)
	service.EnsureBackfill(context.Background(), "TCS.NS") // must not panic or surface an error
	if _, ok := store.marker["TCS.NS"]; ok || store.rowCount("TCS.NS") != 0 {
		t.Errorf("a failed backfill left state behind: %+v %+v", store.marker, store.rows)
	}
}

// Two users watching one symbol is one watched symbol: one row per day, and
// re-running the job the same day changes nothing.
func TestAppendToday_OneRowPerSymbolPerDayAndIdempotent(t *testing.T) {
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{
		"TCS.NS|1mo": {candle("TCS.NS", "2026-12-17", 100), candle("TCS.NS", "2026-12-18", 101)},
		"TCS.NS|1y":  {candle("TCS.NS", "2026-12-17", 100), candle("TCS.NS", "2026-12-18", 101)},
	}}
	service, store := historyFixture(charts, "TCS.NS")
	for range 2 {
		if _, err := service.AppendToday(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	if store.rowCount("TCS.NS") != 2 {
		t.Errorf("rows = %d, want 2 (one per day)", store.rowCount("TCS.NS"))
	}
}

func TestAppendToday_NothingForUnwatchedAndOneFailureDoesNotStopTheRest(t *testing.T) {
	charts := &scriptedCharts{
		data: map[string][]domain.SymbolPrice{
			"GOOD.NS|1mo": {candle("GOOD.NS", "2026-12-18", 10)},
			"GOOD.NS|1y":  {candle("GOOD.NS", "2026-12-18", 10)},
			"HELD.NS|1mo": {candle("HELD.NS", "2026-12-18", 10)},
		},
		fail: map[string]bool{"BAD.NS|1mo": true},
	}
	service, store := historyFixture(charts, "BAD.NS", "GOOD.NS") // HELD.NS is held, not watched
	report, err := service.AppendToday(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 || report.Symbols != 2 {
		t.Errorf("report = %+v, want 1 failure of 2 symbols", report)
	}
	if store.rowCount("GOOD.NS") != 1 || store.rowCount("BAD.NS") != 0 || store.rowCount("HELD.NS") != 0 {
		t.Errorf("rows = %+v, want only the working watched symbol", store.rows)
	}
}

// A failed first backfill must not be hidden by a successful daily row: with
// complete_through unset, the next run backfills.
func TestAppendToday_RetriesAFailedBackfillEvenWhenTodayWasWritten(t *testing.T) {
	charts := &scriptedCharts{
		data: map[string][]domain.SymbolPrice{
			"TCS.NS|1mo": {candle("TCS.NS", "2026-12-18", 101)},
			"TCS.NS|1y":  {candle("TCS.NS", "2026-12-17", 100), candle("TCS.NS", "2026-12-18", 101)},
		},
		fail: map[string]bool{"TCS.NS|1y": true},
	}
	service, store := historyFixture(charts, "TCS.NS")
	if _, err := service.AppendToday(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.marker["TCS.NS"]; ok {
		t.Fatal("complete_through was set although the backfill failed")
	}
	charts.fail["TCS.NS|1y"] = false
	if _, err := service.AppendToday(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if got := store.marker["TCS.NS"]; !got.Equal(dayOf("2026-12-18")) || store.rowCount("TCS.NS") != 2 {
		t.Errorf("after the retry: complete_through = %v rows = %d, want the backfill to have run", got, store.rowCount("TCS.NS"))
	}
}

// A symbol that was complete, then unwatched for weeks: a failed re-add repair
// followed by a successful daily append leaves the gap flagged and retried,
// because the month window does not reach back to the old marker.
func TestAppendToday_StaleSymbolStaysFlaggedUntilTheRepairSucceeds(t *testing.T) {
	charts := &scriptedCharts{
		data: map[string][]domain.SymbolPrice{
			"TCS.NS|1mo": {candle("TCS.NS", "2026-12-17", 100), candle("TCS.NS", "2026-12-18", 101)},
		},
		fail: map[string]bool{"TCS.NS|1y": true},
	}
	service, store := historyFixture(charts, "TCS.NS")
	store.marker["TCS.NS"] = dayOf("2026-11-01") // complete until six weeks ago

	for range 2 {
		if _, err := service.AppendToday(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.marker["TCS.NS"]; !got.Equal(dayOf("2026-11-01")) {
		t.Errorf("complete_through = %v, want it unchanged (the gap is still there)", got)
	}
	if charts.yearFetches() != 2 {
		t.Errorf("repair attempts = %d, want one per run", charts.yearFetches())
	}
}

// Monday captured, Tuesday's fetch failed, Wednesday's succeeds: Wednesday's
// month window contains Tuesday, so it is stored and complete_through moves
// to Wednesday. When the window cannot reach back to Monday, it stays.
func TestAppendToday_MissedWeekdayIsFilledByTheNextWindow(t *testing.T) {
	monday, tuesday, wednesday := "2026-12-14", "2026-12-15", "2026-12-16"
	t.Run("window reaches the marker", func(t *testing.T) {
		charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{
			"TCS.NS|1mo": {candle("TCS.NS", monday, 100), candle("TCS.NS", tuesday, 101), candle("TCS.NS", wednesday, 102)},
		}}
		service, store := historyFixture(charts, "TCS.NS")
		store.marker["TCS.NS"] = dayOf(monday)
		store.rows["TCS.NS|"+monday] = candle("TCS.NS", monday, 100)
		service.now = func() time.Time { return dayOf(wednesday) }
		if _, err := service.AppendToday(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if _, ok := store.rows["TCS.NS|"+tuesday]; !ok {
			t.Error("Tuesday's candle was not stored by Wednesday's window")
		}
		if got := store.marker["TCS.NS"]; !got.Equal(dayOf(wednesday)) {
			t.Errorf("complete_through = %v, want Wednesday", got)
		}
	})
	t.Run("window cannot reach the marker", func(t *testing.T) {
		charts := &scriptedCharts{
			data: map[string][]domain.SymbolPrice{
				"TCS.NS|1mo": {candle("TCS.NS", tuesday, 101), candle("TCS.NS", wednesday, 102)},
			},
			fail: map[string]bool{"TCS.NS|1y": true},
		}
		service, store := historyFixture(charts, "TCS.NS")
		store.marker["TCS.NS"] = dayOf(monday)
		service.now = func() time.Time { return dayOf(wednesday) }
		if _, err := service.AppendToday(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if got := store.marker["TCS.NS"]; !got.Equal(dayOf(monday)) {
			t.Errorf("complete_through = %v, want Monday so the repair runs", got)
		}
	})
}

// A split rescales history at the source: stored closes at 200 against a
// fetched adjusted 100 flags the symbol, and the repair overwrites the rows.
func TestAppendToday_SplitIsRepairedFromTheAdjustedSeries(t *testing.T) {
	adjusted := []domain.SymbolPrice{candle("TCS.NS", "2026-12-17", 100), candle("TCS.NS", "2026-12-18", 101)}
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{"TCS.NS|1mo": adjusted, "TCS.NS|1y": adjusted}}
	service, store := historyFixture(charts, "TCS.NS")
	store.marker["TCS.NS"] = dayOf("2026-12-17")
	store.rows["TCS.NS|2026-12-17"] = candle("TCS.NS", "2026-12-17", 200)

	if _, err := service.AppendToday(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if charts.yearFetches() != 1 {
		t.Errorf("repair fetches = %d, want 1 after the split was detected", charts.yearFetches())
	}
	if got := store.rows["TCS.NS|2026-12-17"].Close; got != 100 {
		t.Errorf("stored close = %v, want the adjusted 100", got)
	}
}

// --dry-run promises no MongoDB writes: nothing is fetched or stored, and the
// run only reports what it would cover.
func TestAppendToday_DryRunFetchesAndWritesNothing(t *testing.T) {
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{"TCS.NS|1mo": {candle("TCS.NS", "2026-12-18", 101)}}}
	service, store := historyFixture(charts, "TCS.NS")
	report, err := service.AppendToday(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !report.DryRun || report.Symbols != 1 || len(charts.calls) != 0 || store.writes != 0 {
		t.Errorf("report=%+v fetches=%v writes=%d, want a report only", report, charts.calls, store.writes)
	}
}

// The watchlist add backfills the new symbol, and the backfiller cannot fail
// the add (EnsureBackfill returns nothing).
func TestWatchlistAdd_BackfillsTheNewSymbol(t *testing.T) {
	prices := &watchlistPrices{quotes: map[string]Quote{"TCS.NS": {Price: 2540, Currency: "INR"}}}
	service, _ := newWatchlistTest(prices)
	recorder := &recordingBackfiller{}
	service.SetHistory(recorder)
	if _, err := service.Add(context.Background(), newUserId(), "tcs.ns"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.symbols) != 1 || recorder.symbols[0] != "TCS.NS" {
		t.Errorf("backfilled %v, want [TCS.NS]", recorder.symbols)
	}
}

type recordingBackfiller struct{ symbols []string }

func (r *recordingBackfiller) EnsureBackfill(_ context.Context, symbol string) {
	r.symbols = append(r.symbols, symbol)
}

func newUserId() primitive.ObjectID { return primitive.NewObjectID() }

func (m *memorySymbolStore) CountSince(_ context.Context, symbol string, since time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, price := range m.rows {
		if price.Symbol == symbol && !price.Date.Before(since) {
			count++
		}
	}
	return count, nil
}

func (m *memorySymbolStore) Window(_ context.Context, symbol string, since time.Time) (high, low float64, ok bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, price := range m.rows {
		if price.Symbol != symbol || price.Date.Before(since) {
			continue
		}
		if !ok || price.High > high {
			high = price.High
		}
		if !ok || price.Low < low {
			low = price.Low
		}
		ok = true
	}
	return high, low, ok, nil
}

// failingUpsertStore fails every Upsert, like a job interrupted mid-run.
type failingUpsertStore struct{ *memorySymbolStore }

func (failingUpsertStore) Upsert(context.Context, []domain.SymbolPrice) error {
	return errors.New("interrupted")
}

// The split flag is persisted before any candle is overwritten: if the upsert
// then fails, the symbol is still marked for repair, so the next run repairs
// it instead of seeing matching closes and skipping.
func TestAppendToday_SplitFlagSurvivesAnInterruptedUpsert(t *testing.T) {
	adjusted := []domain.SymbolPrice{candle("TCS.NS", "2026-12-17", 100), candle("TCS.NS", "2026-12-18", 101)}
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{"TCS.NS|1mo": adjusted}}
	memory := newMemorySymbolStore()
	memory.marker["TCS.NS"] = dayOf("2026-12-17")
	memory.rows["TCS.NS|2026-12-17"] = candle("TCS.NS", "2026-12-17", 200)
	service := NewSymbolHistoryService(failingUpsertStore{memory}, charts, watchedList{"TCS.NS"}, zap.NewNop())
	service.now = func() time.Time { return dayOf("2026-12-18") }

	report, err := service.AppendToday(context.Background(), false)
	if err != nil || report.Failed != 1 {
		t.Fatalf("report = %+v err %v, want the symbol counted as failed", report, err)
	}
	if _, ok := memory.marker["TCS.NS"]; ok {
		t.Error("complete_through still set after a failed split upsert: the next run would skip the repair")
	}
}

// A day Yahoo lists without a close must not be certified complete. Monday is
// complete; the response has Monday, a null Tuesday and a valid Wednesday:
// the marker stays on Monday unless a valid Tuesday is already stored.
func TestAppendToday_NullCandleIsNotCertifiedAsComplete(t *testing.T) {
	monday, tuesday, wednesday := "2026-12-14", "2026-12-15", "2026-12-16"
	window := []domain.SymbolPrice{candle("TCS.NS", monday, 100), candle("TCS.NS", wednesday, 102)}
	skipped := []time.Time{dayOf(tuesday)}
	t.Run("hole never stored", func(t *testing.T) {
		charts := &scriptedCharts{
			data:    map[string][]domain.SymbolPrice{"TCS.NS|1mo": window},
			skipped: map[string][]time.Time{"TCS.NS|1mo": skipped},
		}
		service, store := historyFixture(charts, "TCS.NS")
		store.marker["TCS.NS"] = dayOf(monday)
		service.now = func() time.Time { return dayOf(wednesday) }
		if _, err := service.AppendToday(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if got := store.marker["TCS.NS"]; !got.Equal(dayOf(monday)) {
			t.Errorf("complete_through = %v, want Monday: Tuesday has no stored candle", got)
		}
	})
	t.Run("hole already covered by a stored candle", func(t *testing.T) {
		charts := &scriptedCharts{
			data:    map[string][]domain.SymbolPrice{"TCS.NS|1mo": window},
			skipped: map[string][]time.Time{"TCS.NS|1mo": skipped},
		}
		service, store := historyFixture(charts, "TCS.NS")
		store.marker["TCS.NS"] = dayOf(monday)
		store.rows["TCS.NS|"+tuesday] = candle("TCS.NS", tuesday, 101)
		service.now = func() time.Time { return dayOf(wednesday) }
		if _, err := service.AppendToday(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if got := store.marker["TCS.NS"]; !got.Equal(dayOf(wednesday)) {
			t.Errorf("complete_through = %v, want Wednesday: Tuesday is covered", got)
		}
	})
}

// The yearly backfill obeys the same rule: its marker stops before an
// uncovered null day.
func TestEnsureBackfill_MarkerStopsBeforeANullCandle(t *testing.T) {
	charts := &scriptedCharts{
		data: map[string][]domain.SymbolPrice{"TCS.NS|1y": {
			candle("TCS.NS", "2026-12-14", 100), candle("TCS.NS", "2026-12-16", 102),
		}},
		skipped: map[string][]time.Time{"TCS.NS|1y": {dayOf("2026-12-15")}},
	}
	service, store := historyFixture(charts)
	service.EnsureBackfill(context.Background(), "TCS.NS")
	if got := store.marker["TCS.NS"]; !got.Equal(dayOf("2026-12-14")) {
		t.Errorf("complete_through = %v, want Monday, before the null Tuesday", got)
	}
}

// interleavingStore lets another "process" act right after this one read the
// marker, as a scheduled and a manual run can.
type interleavingStore struct {
	*memorySymbolStore
	afterRead func()
}

func (i *interleavingStore) CompleteThrough(ctx context.Context, symbol string) (time.Time, bool, error) {
	date, ok, err := i.memorySymbolStore.CompleteThrough(ctx, symbol)
	if i.afterRead != nil {
		hook := i.afterRead
		i.afterRead = nil
		hook()
	}
	return date, ok, err
}

// A run that read the marker, then lost it to another run flagging a split,
// must not publish its advance from the stale read.
func TestAppendToday_StaleAdvanceCannotUndoASplitFlag(t *testing.T) {
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{
		"TCS.NS|1mo": {candle("TCS.NS", "2026-12-14", 100), candle("TCS.NS", "2026-12-15", 101)},
		"TCS.NS|1y":  {candle("TCS.NS", "2026-12-14", 100), candle("TCS.NS", "2026-12-15", 101)},
	}, fail: map[string]bool{"TCS.NS|1y": true}}
	memory := newMemorySymbolStore()
	memory.marker["TCS.NS"] = dayOf("2026-12-14")
	store := &interleavingStore{memorySymbolStore: memory}
	store.afterRead = func() { delete(memory.marker, "TCS.NS") } // the other run's Unset
	service := NewSymbolHistoryService(store, charts, watchedList{"TCS.NS"}, zap.NewNop())
	service.now = func() time.Time { return dayOf("2026-12-16") }

	if _, err := service.AppendToday(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, ok := memory.marker["TCS.NS"]; ok {
		t.Error("a stale advance re-set the marker the other run had cleared")
	}
}

// Two adds of one symbol at once share one yearly fetch in this process.
func TestEnsureBackfill_ConcurrentCallersShareOneFetch(t *testing.T) {
	charts := &scriptedCharts{data: map[string][]domain.SymbolPrice{"TCS.NS|1y": {candle("TCS.NS", "2026-12-17", 100)}}}
	service, _ := historyFixture(charts)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() { service.EnsureBackfill(context.Background(), "TCS.NS") })
	}
	group.Wait()
	if fetches := charts.yearFetches(); fetches > 2 {
		t.Errorf("yearly fetches = %d for 8 concurrent callers, want them collapsed", fetches)
	}
}

// A candle's listing currency is kept; a currency change against stored rows is
// handled like a split (repair), and legacy rows without one never trigger it.
func TestCurrencyChanged(t *testing.T) {
	stored := []domain.SymbolPrice{{Date: dayOf("2026-12-14"), Currency: "INR"}, {Date: dayOf("2026-12-15")}}
	if currencyChanged(stored, []domain.SymbolPrice{{Date: dayOf("2026-12-14"), Currency: "INR"}}) {
		t.Error("same currency flagged")
	}
	if !currencyChanged(stored, []domain.SymbolPrice{{Date: dayOf("2026-12-14"), Currency: "USD"}}) {
		t.Error("a listing currency change must be flagged")
	}
	if currencyChanged(stored, []domain.SymbolPrice{{Date: dayOf("2026-12-15"), Currency: "USD"}}) {
		t.Error("a legacy row without a currency must not trigger")
	}
}

// The monthly append worked but the required yearly repair failed: the symbol
// counts as failed in the job report, and the rows are still stored.
func TestAppendToday_FailedRepairCountsAsFailed(t *testing.T) {
	charts := &scriptedCharts{
		data: map[string][]domain.SymbolPrice{"TCS.NS|1mo": {candle("TCS.NS", "2026-12-18", 101)}},
		fail: map[string]bool{"TCS.NS|1y": true},
	}
	service, store := historyFixture(charts, "TCS.NS")
	report, err := service.AppendToday(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 || store.rowCount("TCS.NS") != 1 {
		t.Errorf("report = %+v rows = %d, want 1 failed with the monthly rows kept", report, store.rowCount("TCS.NS"))
	}
}

// During a repair a stored row says nothing about its scale: a pre-split
// candle (200) on a day the repaired yearly response has no close for must not
// count as covering it, or the marker would certify a mixed-scale series.
func TestEnsureBackfill_RepairDoesNotTrustAStoredRowForANullDay(t *testing.T) {
	charts := &scriptedCharts{
		data: map[string][]domain.SymbolPrice{"TCS.NS|1y": {
			candle("TCS.NS", "2026-12-14", 100), candle("TCS.NS", "2026-12-16", 101),
		}},
		skipped: map[string][]time.Time{"TCS.NS|1y": {dayOf("2026-12-15")}},
	}
	service, store := historyFixture(charts)
	store.rows["TCS.NS|2026-12-15"] = candle("TCS.NS", "2026-12-15", 200) // pre-split scale, never rewritten

	service.EnsureBackfill(context.Background(), "TCS.NS")
	if got := store.marker["TCS.NS"]; !got.Equal(dayOf("2026-12-14")) {
		t.Errorf("complete_through = %v, want Monday: the stored Tuesday is not proven to be on the repaired scale", got)
	}
}
