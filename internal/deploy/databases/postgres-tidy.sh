# A load that was cut off leaves its half, which the dump can make again. What a swap set aside is somebody's to remove, unless a
# drop of it was cut off: Postgres marks that one invalid, and nobody can read it any more.
alone || exit 1
sql -d template1 -c 'DROP DATABASE IF EXISTS nexul_restoring WITH (FORCE)' || exit 1
sql -d template1 <<'SQL' >/dev/null || exit 1
SELECT format('DROP DATABASE %I', datname) FROM pg_database WHERE datname LIKE 'nexul\_replaced\_%' AND datconnlimit = -2 \gexec
SQL
exec psql -X -q -w -A -t -F ' ' -d template1 -c "SELECT datname, pg_database_size(oid) FROM pg_database WHERE datname LIKE 'nexul\_replaced\_%' ORDER BY datname"
