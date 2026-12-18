// Repairs EUR close prices in portfolio_snapshots from a trusted reference user.
//
// For every row from FROM_DATE (default 2026-06-23) of each target user, each
// EUR line takes close_price and price_date from the reference user's EUR line
// with the same day and symbol; the line's `current` and the row's
// regions.EUR.current (cron-sourced buckets only) are recomputed. `invested`,
// non-EUR lines, manual buckets and the reference user are never written.
// Days where the reference has no positive close are left as they are.
//
// This script writes portfolio_snapshots only. portfolio_overall (read by
// GET /history/overall) keeps its own totals, so after APPLY=true run, per
// reported user id:
//   backend: go run . migrate overall --rebuild --user <id>
// (it keeps the stored rates). The report's overallStale counts the days whose
// stored INR total no longer matches the snapshot at the stored rate; it must
// read 0 after the rebuild.
//
// Dry run by default. Take a mongodump of portfolio_snapshots first.
//   mongosh "$MONGODB_URI/$DB" --quiet \
//     --eval 'var REF="<reference username>", TARGETS=["<username>"], APPLY=false' \
//     scripts/fix-eur-closes.js
if (typeof REF === "undefined" || typeof TARGETS === "undefined") {
  throw new Error("set REF (username) and TARGETS (usernames) via --eval");
}
if (typeof APPLY === "undefined") { var APPLY = false; }
const FROM = ISODate(typeof FROM_DATE === "undefined" ? "2026-06-23" : FROM_DATE);
const round2 = x => Math.round(x * 100) / 100;
const refDoc = db.users.findOne({ username: REF });
if (!refDoc) { throw new Error("reference user not found: " + REF); }
const refUser = refDoc._id;

// ref close per day+symbol (EUR lines only)
const refClose = {};
db.portfolio_snapshots.find({ user_id: refUser, date: { $gte: FROM } }).forEach(row => {
  (row.holdings || []).filter(line => line.currency === "EUR" && line.close_price > 0).forEach(line => {
    refClose[row.date.toISOString().slice(0, 10) + "|" + line.symbol] = { close: line.close_price, priceDate: line.price_date };
  });
});

const report = { rows: 0, linesChanged: 0, linesNoRef: {}, manualBucketSkipped: 0, users: {} };
for (const name of TARGETS) {
  const targetDoc = db.users.findOne({ username: name });
  if (!targetDoc) { throw new Error("target user not found: " + name); }
  if (targetDoc._id.equals(refUser)) { throw new Error("target is the reference user: " + name); }
  const targetUser = targetDoc._id;
  db.portfolio_snapshots.find({ user_id: targetUser, date: { $gte: FROM } }).forEach(row => {
    let changed = false;
    const day = row.date.toISOString().slice(0, 10);
    for (const line of row.holdings || []) {
      if (line.currency !== "EUR") continue;
      const ref = refClose[day + "|" + line.symbol];
      if (!ref) { line.noRef = true; report.linesNoRef[line.symbol] = (report.linesNoRef[line.symbol] || 0) + 1; continue; }
      if (line.close_price !== ref.close || line.price_date !== ref.priceDate) {
        line.close_price = ref.close;
        line.price_date = ref.priceDate;
        line.current = round2(line.quantity * ref.close);
        changed = true; report.linesChanged++;
      }
    }
    if (!changed) return;
    report.rows++;
    const set = { holdings: row.holdings.map(line => { const { noRef, ...rest } = line; return rest; }) };
    const eur = row.regions && row.regions.EUR;
    if (eur && eur.source === "cron") {
      set["regions.EUR.current"] = round2(row.holdings.filter(line => line.currency === "EUR").reduce((sum, line) => sum + line.current, 0));
    } else if (eur) report.manualBucketSkipped++;
    if (APPLY) db.portfolio_snapshots.updateOne({ _id: row._id }, { $set: set });
  });
  report.users[name] = { userId: targetUser.str, overallStale: staleOverallDays(targetUser) };
}
printjson(report);
if (APPLY) { print("next: migrate overall --rebuild --user <userId> for each user above, then overallStale must be 0"); }

// Days (from FROM) whose portfolio_overall INR total differs from the snapshot's
// INR + EUR bucket at the rate the overall document stores. Read-only.
function staleOverallDays(userId) {
  let stale = 0;
  db.portfolio_overall.find({ user_id: userId, date: { $gte: FROM } }).forEach(overall => {
    const snapshot = db.portfolio_snapshots.findOne({ user_id: userId, date: overall.date });
    if (!snapshot || !overall.eur_inr) return;
    const buckets = snapshot.regions || {};
    const expected = round2(((buckets.INR || {}).current || 0) + ((buckets.EUR || {}).current || 0) * overall.eur_inr);
    if (Math.abs(expected - overall.stocks_current_inr) > 0.02) stale++;
  });
  return stale;
}
