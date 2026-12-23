# 66 says the database is not there, which a restore may go on from.
there=$(sql -e "SELECT 1 FROM information_schema.schemata WHERE schema_name = '$db'") || exit 1
[ -n "$there" ] || { echo "ERROR: there is no database $db" >&2; exit 66; }
# InnoDB keeps these sizes roughly.
echo "NEXUL-SIZE $(sql -e "SELECT CAST(COALESCE(SUM(data_length + index_length), 0) AS UNSIGNED) FROM information_schema.tables WHERE table_schema = '$db'")" >&2
left=$(views "$db" broken)
set --
while IFS= read -r v; do
  [ -n "$v" ] || continue
  echo "WARNING: the view $v is left out, since it reads something that is gone" >&2
  set -- "$@" "--ignore-table=$db.$v"
done <<END
$left
END
# Releases before 10.11 cannot dump the history of a table that keeps one, and still dump the table.
case "$(mariadb-dump --help 2>/dev/null)" in *--dump-history*) set -- --dump-history "$@" ;; esac
exec mariadb-dump -uroot --single-transaction --quick --routines --events --triggers --hex-blob --default-character-set=utf8mb4 "$@" -- "$db"
