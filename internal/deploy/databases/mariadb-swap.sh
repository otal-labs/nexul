# Swaps the loaded tables in under the real database's name with one RENAME TABLE, which MariaDB does whole or not at all.
# Triggers cannot cross databases and views, routines and events cannot be renamed, so those are written out and read in again.
# 10 says the data from before is still there, whole, and no other code does: what runs this can end with 1 by itself.
alone || exit 10
old=$aside
code() { mariadb-dump -uroot --skip-lock-tables --no-data --no-create-info --add-drop-trigger --triggers --routines --events --default-character-set=utf8mb4 -- "$1"; }
seen() {
  views "$1" >"$tmp/names" || return 1
  [ -s "$tmp/names" ] || return 0
  schema=$1
  set --
  while IFS= read -r v; do set -- "$@" "$v"; done <"$tmp/names"
  mariadb-dump -uroot --skip-lock-tables --no-data --skip-triggers --default-character-set=utf8mb4 -- "$schema" "$@"
}
moves() {
  sql -e "SET SESSION group_concat_max_len = 1073741824;
    SELECT GROUP_CONCAT(CONCAT('\`$1\`.\`', REPLACE(table_name, '\`', '\`\`'), '\` TO \`$2\`.\`', REPLACE(table_name, '\`', '\`\`'), '\`') SEPARATOR ', ')
    FROM information_schema.tables WHERE table_schema = '$1' AND table_type IN ('BASE TABLE', 'SEQUENCE', 'SYSTEM VERSIONED') HAVING COUNT(*) > 0"
}
drops() {
  sql -e "SELECT CONCAT('DROP TRIGGER IF EXISTS \`$1\`.\`', REPLACE(trigger_name, '\`', '\`\`'), '\`;') FROM information_schema.triggers WHERE trigger_schema = '$1'"
}
leftovers() {
  sql -e "SELECT CONCAT('DROP VIEW IF EXISTS \`$db\`.\`', REPLACE(table_name, '\`', '\`\`'), '\`;') FROM information_schema.views WHERE table_schema = '$db'
    UNION ALL SELECT CONCAT('DROP ', routine_type, ' IF EXISTS \`$db\`.\`', REPLACE(routine_name, '\`', '\`\`'), '\`;') FROM information_schema.routines WHERE routine_schema = '$db'
    UNION ALL SELECT CONCAT('DROP EVENT IF EXISTS \`$db\`.\`', REPLACE(event_name, '\`', '\`\`'), '\`;') FROM information_schema.events WHERE event_schema = '$db'"
}
rename() {
  [ -n "$1$2" ] || return 0
  both="$1"
  [ -n "$1" ] && [ -n "$2" ] && both="$both, "
  { echo "SET SESSION lock_wait_timeout = 30;"; echo "RENAME TABLE $both$2;"; } | sql
}
tmp=$(mktemp -d) || exit 10
closer=
trap 'reopen; rm -rf "$tmp"' EXIT
# A rename waits for the app's open transactions, so its connections are ended while one runs, and only then.
shut() {
  (
    i=0
    while [ $i -lt 300 ]; do
      sql -e "SELECT CONCAT('KILL ', id, ';') FROM information_schema.processlist WHERE db = '$db'" | sql --force >/dev/null 2>&1
      i=$((i + 1))
      sleep 0.1
    done
  ) &
  closer=$!
}
reopen() {
  [ -n "$closer" ] || return 0
  kill "$closer" 2>/dev/null
  wait "$closer" 2>/dev/null
  closer=
}
# Puts back what is not a table, once the tables are the ones from before.
back() {
  reopen
  if ! { leftovers >"$tmp/left" && sql <"$tmp/left" && sql "$db" <"$tmp/old.sql"; }; then
    echo "ERROR: $1; the tables from before are back, and some of the views, triggers, routines or events are not" >&2
    exit 1
  fi
  echo "ERROR: $1; the data from before is back in place" >&2
  exit 10
}
sql -e "CREATE DATABASE \`$old\`; CREATE DATABASE IF NOT EXISTS \`$db\`" || exit 10
{ seen $new && code $new; } >"$tmp/new.sql" || exit 10
{ seen "$db" && code "$db"; } >"$tmp/old.sql" || exit 10
drops $new | sql || exit 10
aside=$(moves "$db" "$old") || exit 10
into=$(moves $new "$db") || exit 10
[ -n "$into" ] || exit 10
drops "$db" >"$tmp/drops" || exit 10
shut
sql <"$tmp/drops" || back "the triggers could not be taken off"
if ! rename "$aside" "$into"; then
  # A connection that broke can hide a rename that went through, so the server says which of the two it was: only the rename
  # puts the old tables in the database set aside, or any at all where there were none.
  if [ -n "$aside" ]; then through=$(moves "$old" "$db") || exit 1; else through=$(moves "$db" $new) || exit 1; fi
  [ -n "$through" ] || back "the tables could not be swapped"
fi
reopen
if ! { leftovers >"$tmp/left" && sql <"$tmp/left" && sql "$db" <"$tmp/new.sql"; }; then
  # The way back needs the old tables to be there: without them it would only take the ones in place away.
  home=$(moves "$old" "$db") && away=$(moves "$db" $new) || exit 1
  [ -n "$home" ] || [ -z "$aside" ] || exit 1
  sql -e "CREATE DATABASE IF NOT EXISTS $new" && drops "$db" | sql || exit 1
  shut
  rename "$away" "$home" || { echo "ERROR: the views, triggers and routines could not be put in, nor the tables put back; the replaced data is in the database $old" >&2; exit 1; }
  back "the views, triggers and routines could not be put in"
fi
sql -e "DROP DATABASE IF EXISTS \`$old\`" || echo "WARNING: the replaced data is still there, as the database $old" >&2
exit 0
