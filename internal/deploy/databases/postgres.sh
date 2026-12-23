export PGUSER="${POSTGRES_USER:-postgres}" PGPASSWORD="$POSTGRES_PASSWORD" PGOPTIONS="-c client_min_messages=warning"
db="${POSTGRES_DB:-$PGUSER}"
sql() { psql -X -q -w -A -t -v ON_ERROR_STOP=1 -v db="$db" -v aside="$aside" "$@"; }
# A runner that was killed leaves its script going, so one that would get in its way ends here. The lock goes with its process.
alone() {
  command -v flock >/dev/null || return 0
  exec 9>/tmp/nexul-database.lock && flock -n 9 && return 0
  echo "ERROR: an earlier step on this database is still going on" >&2
  return 1
}
