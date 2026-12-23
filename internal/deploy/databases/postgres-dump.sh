# 66 says the database is not there, which a restore may go on from.
there=$(echo "SELECT pg_database_size(oid) FROM pg_database WHERE datname = :'db'" | sql -d template1) || exit 1
[ -n "$there" ] || { echo "ERROR: there is no database $db" >&2; exit 66; }
echo "NEXUL-SIZE $there" >&2
PGDATABASE="$db" exec pg_dump --no-password
