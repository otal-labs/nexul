export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"
db="$MARIADB_DATABASE" new=nexul_restoring
case "$db" in '' | *[!A-Za-z0-9._~@:/+-]*) echo "ERROR: the database's name is empty or has a character this does not take" >&2; exit 1 ;; esac
sql() { mariadb -uroot -N -B -r --default-character-set=utf8mb4 "$@"; }
# A migration that renamed a column leaves views mariadb-dump stops at, so each is tried first; "broken" lists those.
views() {
  sql -e "SELECT table_name FROM information_schema.views WHERE table_schema = '$1'" |
    while IFS= read -r v; do
      name=$(printf %s "$v" | sed 's/`/``/g')
      if sql -e "SHOW FIELDS FROM \`$1\`.\`$name\`" >/dev/null 2>&1; then
        [ "$2" = broken ] || printf '%s\n' "$v"
      elif [ "$2" = broken ]; then
        printf '%s\n' "$v"
      fi
    done
}
# A runner that was killed leaves its script going, so one that would get in its way ends here. The lock goes with its process.
alone() {
  command -v flock >/dev/null || return 0
  exec 9>/tmp/nexul-database.lock && flock -n 9 && return 0
  echo "ERROR: an earlier step on this database is still going on" >&2
  return 1
}
