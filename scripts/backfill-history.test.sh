#!/usr/bin/env bash
# Behaviour tests for scripts/backfill-history.sh. Every external tool (gcloud,
# mongosh, mongodump, mongorestore) is a fake on PATH that records its calls,
# so nothing here can reach production.
#
# Usage: scripts/backfill-history.test.sh

set -uo pipefail

SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/backfill-history.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

USER_ID="6b1049bcc48f76c40bb5e2ed"
DATABASE="portfolio"
failures=0

fake_tools() {
  local bin="$WORK/bin"
  mkdir -p "$bin"
  local tool
  for tool in gcloud mongosh mongodump mongorestore; do
    cat >"$bin/$tool" <<'FAKE'
#!/usr/bin/env bash
echo "$(basename "$0") $*" >>"$CALL_LOG"
if [[ "$(basename "$0")" == "mongosh" && -n "${FAKE_MONGOSH_OUTPUT:-}" ]]; then
  echo "$FAKE_MONGOSH_OUTPUT"
fi
FAKE
    chmod +x "$bin/$tool"
  done
}

# run_script <backupDir> <args...>: runs the script with fakes; sets $output, $status.
run_script() {
  local backupDir="$1"
  shift
  : >"$WORK/calls.log"
  output="$(
    PATH="$WORK/bin:$PATH" CALL_LOG="$WORK/calls.log" \
      BACKFILL_USER_ID="$USER_ID" BACKFILL_FROM="2017-06-12" \
      MONGO_URI="mongodb://fake.invalid" MONGO_DATABASE="$DATABASE" \
      BACKUP_DIR="$backupDir" ASSUME_YES=1 \
      "$SCRIPT" "$@" 2>&1
  )"
  status=$?
}

calls() { cat "$WORK/calls.log"; }

expect() {
  local name="$1" condition="$2"
  if eval "$condition"; then
    echo "ok   - $name"
  else
    echo "FAIL - $name"
    echo "       status=$status output=$output"
    echo "       calls=$(calls | tr '\n' ';')"
    failures=$((failures + 1))
  fi
}

new_backup_dir() {
  local dir
  dir="$(mktemp -d "$WORK/backup.XXXXXX")"
  echo "$dir"
}

dump_collection() {
  mkdir -p "$1/$DATABASE"
  : >"$1/$DATABASE/$2.bson"
}

fake_tools

# restore must not delete anything without a completed backup marker
dir="$(new_backup_dir)"
dump_collection "$dir" portfolio_snapshots
dump_collection "$dir" portfolio_overall
run_script "$dir" restore
expect "restore refuses without the backup marker" '[[ $status -ne 0 ]] && ! calls | /usr/bin/grep -q mongosh'

# restore must not delete anything when one collection was never dumped
dir="$(new_backup_dir)"
dump_collection "$dir" portfolio_snapshots
date -u >"$dir/backup_done"
run_script "$dir" restore
expect "restore refuses when the overall dump is missing" '[[ $status -ne 0 ]] && ! calls | /usr/bin/grep -q mongosh'

# a complete backup lets restore delete, then restore both collections
dir="$(new_backup_dir)"
dump_collection "$dir" portfolio_snapshots
dump_collection "$dir" portfolio_overall
date -u >"$dir/backup_done"
run_script "$dir" restore
expect "restore deletes then restores both collections" \
  '[[ $status -eq 0 ]] && [[ "$(calls | /usr/bin/grep -c "^mongorestore")" == 2 ]] && [[ "$(calls | head -1)" == mongosh* ]]'

# run needs a backup and a dry run first
dir="$(new_backup_dir)"
run_script "$dir" run
expect "run refuses without a backup" '[[ $status -ne 0 ]] && ! calls | /usr/bin/grep -q "run jobs execute"'
date -u >"$dir/backup_done"
run_script "$dir" run
expect "run refuses without a dry run" '[[ $status -ne 0 ]] && ! calls | /usr/bin/grep -q "run jobs execute"'

# a repeat check must keep the original rollback boundary
dir="$(new_backup_dir)"
echo "2026-12-02" >"$dir/first_row_date"
FAKE_MONGOSH_OUTPUT="FIRST 2017-06-12" run_script "$dir" check
expect "check keeps the recorded first row date" '[[ "$(cat "$dir/first_row_date")" == "2026-12-02" ]]'

# the first check records it
dir="$(new_backup_dir)"
FAKE_MONGOSH_OUTPUT="FIRST 2026-12-02" run_script "$dir" check
expect "check records the first row date once" '[[ "$(cat "$dir/first_row_date")" == "2026-12-02" ]]'

# several aliases travel in one --alias flag
dir="$(new_backup_dir)"
BACKFILL_ALIASES="A.NS=B.NS,C.BO=D.NS" run_script "$dir" dry-run
expect "aliases go out as a single --alias" \
  '[[ "$(calls | /usr/bin/grep -o -e "--alias" | wc -l | tr -d " ")" == 1 ]]'

if [[ $failures -ne 0 ]]; then
  echo "$failures failing"
  exit 1
fi
echo "all passed"
