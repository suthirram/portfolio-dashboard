#!/usr/bin/env bash
# Runs the history backfill for one user against production, one step at a time.
# Every setting comes from the environment; nothing is hard-coded and the Mongo
# URI is never printed.
#
#   BACKFILL_USER_ID    required  hex id of the user to backfill
#   BACKFILL_FROM       required  first day to backfill, YYYY-MM-DD
#   MONGO_URI           required  prod Mongo connection string
#   MONGO_DATABASE      required  prod database name
#   BACKFILL_ALIASES    optional  OLD=NEW pairs, comma separated, for symbols
#                                 Yahoo no longer serves
#   FIRST_ROW_DATE      optional  user's earliest existing row, YYYY-MM-DD;
#                                 'check' records it, 'undo' needs it
#   REGION              optional  Cloud Run region        (default europe-west1)
#   JOB                 optional  Cloud Run migrate job   (default portfolio-dashboard-migrate)
#   SERVICE             optional  Cloud Run API service   (default portfolio-dashboard-api)
#   BACKUP_DIR          optional  dump + state folder     (default ./pre-backfill-<user id>)
#   ASSUME_YES=1        optional  skip the confirmation before a write step
#
# Usage: scripts/backfill-history.sh <step>
#   check      image check + the user's row counts and first row date
#   backup     mongodump of the user's snapshots and overall documents
#   dry-run    backfill with --dry-run, then print its report
#   run        the real backfill (needs a backup and a dry run first)
#   overall    fill the EUR to INR rates for the new days
#   verify     row counts and days still without a rate
#   undo       delete the backfilled days (before FIRST_ROW_DATE)
#   restore    delete the user's history and restore it from the dump
#   all        check, backup, dry-run, run, overall, verify, pausing before writes

set -euo pipefail

REGION="${REGION:-europe-west1}"
JOB="${JOB:-portfolio-dashboard-migrate}"
SERVICE="${SERVICE:-portfolio-dashboard-api}"

die() { echo "error: $*" >&2; exit 1; }

require_env() {
  local name
  for name in "$@"; do
    [[ -n "${!name:-}" ]] || die "$name is not set"
  done
}

require_tool() {
  local tool
  for tool in "$@"; do
    command -v "$tool" >/dev/null 2>&1 || die "$tool is not installed"
  done
}

validate_inputs() {
  require_env BACKFILL_USER_ID BACKFILL_FROM MONGO_URI MONGO_DATABASE
  [[ "$BACKFILL_USER_ID" =~ ^[0-9a-f]{24}$ ]] || die "BACKFILL_USER_ID must be 24 hex characters"
  [[ "$BACKFILL_FROM" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || die "BACKFILL_FROM must be YYYY-MM-DD"
  if [[ -n "${FIRST_ROW_DATE:-}" && ! "$FIRST_ROW_DATE" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
    die "FIRST_ROW_DATE must be YYYY-MM-DD"
  fi
  BACKUP_DIR="${BACKUP_DIR:-./pre-backfill-$BACKFILL_USER_ID}"
  export BACKFILL_USER_ID BACKFILL_FROM MONGO_URI MONGO_DATABASE FIRST_ROW_DATE
}

step() { printf '\n==> %s\n' "$*"; }

confirm() {
  [[ "${ASSUME_YES:-}" == "1" ]] && return 0
  local answer
  read -r -p "$1 [y/N] " answer
  [[ "$answer" == "y" || "$answer" == "Y" ]] || die "stopped by you"
}

# Runs a mongosh script with the user id, database and first row date in the
# environment, so no value is spliced into the JavaScript.
mongo_eval() {
  mongosh "$MONGO_URI" --quiet --eval "$1"
}

state_file() { echo "$BACKUP_DIR/$1"; }

first_row_date() {
  if [[ -n "${FIRST_ROW_DATE:-}" ]]; then
    echo "$FIRST_ROW_DATE"
  elif [[ -f "$(state_file first_row_date)" ]]; then
    cat "$(state_file first_row_date)"
  else
    die "FIRST_ROW_DATE is not set and 'check' has not recorded it"
  fi
}

# gcloud --args value: '^@^' makes @ the separator so commas and = pass through.
job_args() {
  local args="^@^migrate@$1"
  shift
  local extra
  for extra in "$@"; do
    args+="@$extra"
  done
  echo "$args"
}

backfill_args() {
  local args=("--user" "$BACKFILL_USER_ID" "--from" "$BACKFILL_FROM")
  local pair
  if [[ -n "${BACKFILL_ALIASES:-}" ]]; then
    IFS=',' read -r -a pairs <<<"$BACKFILL_ALIASES"
    for pair in "${pairs[@]}"; do
      [[ "$pair" == *=* ]] || die "BACKFILL_ALIASES entry '$pair' is not OLD=NEW"
    done
    # One --alias carrying every pair: gcloud's --args parser rejects a repeated flag.
    args+=("--alias" "$BACKFILL_ALIASES")
  fi
  args+=("$@")
  printf '%s\n' "${args[@]}"
}

execute_job() {
  gcloud run jobs execute "$JOB" --region "$REGION" --wait --args="$1"
}

print_job_report() {
  local execution
  execution="$(gcloud run jobs executions list --job "$JOB" --region "$REGION" --limit 1 --format='value(name)')"
  [[ -n "$execution" ]] || die "no execution found for $JOB"
  step "Report of $execution"
  gcloud logging read \
    "resource.type=\"cloud_run_job\" AND resource.labels.job_name=\"$JOB\" AND labels.\"run.googleapis.com/execution_name\"=\"$execution\"" \
    --freshness 1h --order asc --format='value(textPayload,jsonPayload)' \
    | grep -E 'history backfill|yahoo|oversold|overall backfill|error|Error' || echo "(no matching log lines; read the execution's logs in the console)"
}

step_check() {
  require_tool gcloud mongosh
  step "Job and service images (they must match)"
  gcloud run services describe "$SERVICE" --region "$REGION" \
    --format='value(spec.template.spec.containers[0].image)'
  gcloud run jobs describe "$JOB" --region "$REGION" \
    --format='value(spec.template.spec.template.spec.containers[0].image)'

  step "User history before the run"
  mkdir -p "$BACKUP_DIR"
  local first
  first="$(mongo_eval '
    const store = db.getSiblingDB(process.env.MONGO_DATABASE);
    const user = ObjectId(process.env.BACKFILL_USER_ID);
    const range = store.portfolio_snapshots.aggregate([
      {$match: {user_id: user}},
      {$group: {_id: null, first: {$min: "$date"}, last: {$max: "$date"}}}
    ]).toArray()[0];
    print("snapshot rows: " + store.portfolio_snapshots.countDocuments({user_id: user}));
    print("overall docs: " + store.portfolio_overall.countDocuments({user_id: user}));
    print("range: " + (range ? range.first.toISOString().slice(0, 10) + " -> " + range.last.toISOString().slice(0, 10) : "none"));
    if (range) print("FIRST " + range.first.toISOString().slice(0, 10));
  ')"
  echo "$first" | grep -v '^FIRST ' || true
  local firstDate
  firstDate="$(echo "$first" | sed -n 's/^FIRST //p')"
  if [[ -f "$(state_file first_row_date)" ]]; then
    # A re-check after a run sees the backfilled rows; the original boundary is what 'undo' needs.
    echo "keeping the recorded first row date $(cat "$(state_file first_row_date)") (delete $(state_file first_row_date) to re-record)"
  elif [[ -n "$firstDate" ]]; then
    echo "$firstDate" >"$(state_file first_row_date)"
    echo "recorded first row date $firstDate in $(state_file first_row_date)"
  else
    echo "the user has no rows yet; set FIRST_ROW_DATE yourself if you need 'undo'"
  fi
}

step_backup() {
  require_tool mongodump
  step "Dumping the user's history to $BACKUP_DIR"
  mkdir -p "$BACKUP_DIR"
  local collection
  for collection in portfolio_snapshots portfolio_overall; do
    mongodump --uri "$MONGO_URI" --db "$MONGO_DATABASE" --collection "$collection" \
      --query "{\"user_id\":{\"\$oid\":\"$BACKFILL_USER_ID\"}}" --out "$BACKUP_DIR"
  done
  for collection in portfolio_snapshots portfolio_overall; do
    [[ -f "$BACKUP_DIR/$MONGO_DATABASE/$collection.bson" ]] || die "dump of $collection is missing"
  done
  ls -l "$BACKUP_DIR/$MONGO_DATABASE"
  date -u +%FT%TZ >"$(state_file backup_done)"
}

step_dry_run() {
  require_tool gcloud
  step "Dry run (writes nothing)"
  local args=()
  while IFS= read -r line; do args+=("$line"); done < <(backfill_args --dry-run)
  execute_job "$(job_args backfill-history "${args[@]}")"
  print_job_report
  mkdir -p "$BACKUP_DIR"
  date -u +%FT%TZ >"$(state_file dry_run_done)"
  echo
  echo "Check: written 0, skipped_existing 0, 'to' is the day before the first row, and every fallback is acceptable."
}

step_run() {
  require_tool gcloud
  [[ -f "$(state_file backup_done)" ]] || die "no backup recorded; run 'backup' first"
  [[ -f "$(state_file dry_run_done)" ]] || die "no dry run recorded; run 'dry-run' first"
  confirm "Write the backfilled history for user $BACKFILL_USER_ID from $BACKFILL_FROM to production?"
  step "Backfill"
  local args=()
  while IFS= read -r line; do args+=("$line"); done < <(backfill_args)
  execute_job "$(job_args backfill-history "${args[@]}")"
  print_job_report
}

step_overall() {
  require_tool gcloud
  confirm "Fill the EUR to INR rates for user $BACKFILL_USER_ID?"
  step "Overall rates"
  execute_job "$(job_args overall --user "$BACKFILL_USER_ID")"
  print_job_report
}

step_verify() {
  require_tool mongosh
  step "User history after the run"
  mongo_eval '
    const store = db.getSiblingDB(process.env.MONGO_DATABASE);
    const user = ObjectId(process.env.BACKFILL_USER_ID);
    const range = store.portfolio_snapshots.aggregate([
      {$match: {user_id: user}},
      {$group: {_id: null, first: {$min: "$date"}, last: {$max: "$date"}}}
    ]).toArray()[0];
    print("snapshot rows: " + store.portfolio_snapshots.countDocuments({user_id: user}));
    print("overall docs: " + store.portfolio_overall.countDocuments({user_id: user}));
    print("overall without rate: " + store.portfolio_overall.countDocuments({user_id: user, eur_inr: {$exists: false}}));
    print("range: " + (range ? range.first.toISOString().slice(0, 10) + " -> " + range.last.toISOString().slice(0, 10) : "none"));
  '
  echo
  echo "Now open the user's History page: old months, charts and the dividends column should be filled."
}

step_undo() {
  require_tool mongosh
  local first
  first="$(first_row_date)"
  export FIRST_ROW_DATE="$first"
  step "Rows that would be deleted (dated before $first)"
  mongo_eval '
    const store = db.getSiblingDB(process.env.MONGO_DATABASE);
    const user = ObjectId(process.env.BACKFILL_USER_ID);
    const end = ISODate(process.env.FIRST_ROW_DATE + "T00:00:00Z");
    print("snapshots: " + store.portfolio_snapshots.countDocuments({user_id: user, date: {$lt: end}}));
    print("overall: " + store.portfolio_overall.countDocuments({user_id: user, date: {$lt: end}}));
  '
  confirm "Delete these rows for user $BACKFILL_USER_ID? A dump from 'backup' is the only way back."
  mongo_eval '
    const store = db.getSiblingDB(process.env.MONGO_DATABASE);
    const user = ObjectId(process.env.BACKFILL_USER_ID);
    const end = ISODate(process.env.FIRST_ROW_DATE + "T00:00:00Z");
    printjson(store.portfolio_snapshots.deleteMany({user_id: user, date: {$lt: end}}));
    printjson(store.portfolio_overall.deleteMany({user_id: user, date: {$lt: end}}));
  '
  rm -f "$(state_file dry_run_done)"
}

step_restore() {
  require_tool mongosh mongorestore
  [[ -f "$(state_file backup_done)" ]] || die "no completed backup recorded in $BACKUP_DIR; run 'backup' first"
  local collection
  for collection in portfolio_snapshots portfolio_overall; do
    [[ -f "$BACKUP_DIR/$MONGO_DATABASE/$collection.bson" ]] || die "dump of $collection is missing in $BACKUP_DIR"
  done
  confirm "DELETE all history of user $BACKFILL_USER_ID and restore it from $BACKUP_DIR?"
  step "Deleting the user's current history"
  mongo_eval '
    const store = db.getSiblingDB(process.env.MONGO_DATABASE);
    const user = ObjectId(process.env.BACKFILL_USER_ID);
    printjson(store.portfolio_snapshots.deleteMany({user_id: user}));
    printjson(store.portfolio_overall.deleteMany({user_id: user}));
  '
  step "Restoring"
  for collection in portfolio_snapshots portfolio_overall; do
    mongorestore --uri "$MONGO_URI" --nsInclude "$MONGO_DATABASE.$collection" "$BACKUP_DIR"
  done
  rm -f "$(state_file dry_run_done)"
}

step_all() {
  step_check
  step_backup
  step_dry_run
  step_run
  step_overall
  step_verify
}

usage() {
  sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
}

main() {
  local command="${1:-}"
  case "$command" in
    check | backup | dry-run | run | overall | verify | undo | restore | all)
      validate_inputs
      "step_${command//-/_}"
      ;;
    "" | help | -h | --help) usage ;;
    *)
      usage >&2
      die "unknown step '$command'"
      ;;
  esac
}

main "$@"
