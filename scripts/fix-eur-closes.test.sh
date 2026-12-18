#!/usr/bin/env bash
# Behaviour test for scripts/fix-eur-closes.js against a throwaway database on
# the local dev Mongo (make dev-db). Never touches any other database.
#
# Usage: scripts/fix-eur-closes.test.sh

set -uo pipefail

SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/fix-eur-closes.js"
MONGO="${TEST_MONGO_URI:-mongodb://localhost:27017}"
DATABASE="fix_eur_closes_test_$$"
failures=0
trap 'mongosh --quiet "$MONGO/$DATABASE" --eval "db.dropDatabase()" >/dev/null' EXIT

run() { mongosh --quiet "$MONGO/$DATABASE" --eval "$1" "$SCRIPT"; }
query() { mongosh --quiet "$MONGO/$DATABASE" --eval "$1"; }

check() { # name expected actual
  if [[ "$2" == "$3" ]]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; failures=$((failures + 1)); fi
}

query '
const ref = db.users.insertOne({username: "ref"}).insertedId;
const tgt = db.users.insertOne({username: "tgt"}).insertedId;
const line = (symbol, close, priceDate, quantity, currency) =>
  ({symbol, currency: currency || "EUR", quantity, close_price: close, price_date: priceDate, invested: 100, current: +(quantity * close).toFixed(2)});
const day = d => ISODate(d + "T00:00:00Z");
db.portfolio_snapshots.insertMany([
  {user_id: ref, date: day("2026-06-30"), regions: {EUR: {invested: 100, current: 50, source: "cron"}}, holdings: [line("A.SG", 5.0, "2026-06-30", 10)]},
  {user_id: ref, date: day("2026-07-01"), regions: {EUR: {invested: 100, current: 0, source: "cron"}}, holdings: [line("A.SG", 0, "2026-07-01", 10)]},
  {user_id: tgt, date: day("2026-06-30"), regions: {EUR: {invested: 100, current: 40, source: "cron"}}, holdings: [line("A.SG", 4.2, "2026-12-02", 8), line("B.NS", 7, "2026-06-30", 2, "INR")]},
  {user_id: tgt, date: day("2026-07-01"), regions: {EUR: {invested: 100, current: 33.6, source: "cron"}}, holdings: [line("A.SG", 4.2, "2026-12-02", 8)]},
  {user_id: tgt, date: day("2026-06-01"), regions: {EUR: {invested: 100, current: 33.6, source: "cron"}}, holdings: [line("A.SG", 4.2, "2026-06-01", 8)]}
]);
db.portfolio_overall.insertMany([
  {user_id: tgt, date: day("2026-06-30"), eur_inr: 100, stocks_current_inr: 3360},
  {user_id: tgt, date: day("2026-07-01"), eur_inr: 100, stocks_current_inr: 3360}
]);' >/dev/null

dry=$(run 'var REF="ref", TARGETS=["tgt"], APPLY=false')
check "dry run reports a change" "1" "$(echo "$dry" | grep -c 'rows: 1,')"
check "dry run writes nothing" "4.2" "$(query 'db.portfolio_snapshots.findOne({user_id: db.users.findOne({username:"tgt"})._id, date: ISODate("2026-06-30T00:00:00Z")}).holdings[0].close_price')"

applied=$(run 'var REF="ref", TARGETS=["tgt"], APPLY=true')
row() { query "const r = db.portfolio_snapshots.findOne({user_id: db.users.findOne({username:\"$1\"})._id, date: ISODate(\"$2T00:00:00Z\")}); print($3)"; }
check "close copied from reference" "5" "$(row tgt 2026-06-30 'r.holdings[0].close_price')"
check "price_date copied" "2026-06-30" "$(row tgt 2026-06-30 'r.holdings[0].price_date')"
check "line current recomputed" "40" "$(row tgt 2026-06-30 'r.holdings[0].current')"
check "EUR bucket re-summed" "40" "$(row tgt 2026-06-30 'r.regions.EUR.current')"
check "non-EUR line untouched" "7" "$(row tgt 2026-06-30 'r.holdings[1].close_price')"
check "zero reference close skipped" "4.2" "$(row tgt 2026-07-01 'r.holdings[0].close_price')"
check "rows before FROM_DATE untouched" "4.2" "$(row tgt 2026-06-01 'r.holdings[0].close_price')"
check "reference user untouched" "5" "$(row ref 2026-06-30 'r.holdings[0].close_price')"

check "stale overall day reported" "1" "$(echo "$applied" | grep -c 'overallStale: 1')"
check "next step names the overall rebuild" "1" "$(echo "$applied" | grep -c 'migrate overall --rebuild')"
check "overall document not written" "3360" "$(query 'db.portfolio_overall.findOne({date: ISODate("2026-06-30T00:00:00Z")}).stocks_current_inr')"

err=$(run 'var REF="ref", TARGETS=["ref"], APPLY=true' 2>&1)
check "reference as target refused" "1" "$(echo "$err" | grep -c 'target is the reference user')"

if ((failures > 0)); then echo "$failures failed"; exit 1; fi
echo "all passed"
