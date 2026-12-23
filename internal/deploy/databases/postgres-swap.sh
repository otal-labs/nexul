# Swaps the loaded database in under the real one's name, in one transaction: it is one or the other, never half. 10 says the
# data from before is still there, and no other code does: what runs this can end with 1 by itself.
alone || exit 10
held() { echo "SELECT count(*) FROM pg_database WHERE datname = $1" | sql -d template1; }
[ "$(held "'nexul_restoring'")" = 1 ] || exit 10
before=$(held ":'db'") || exit 10
# A rename waits five seconds for the database's connections to end, and keeps new ones out while it does.
(
  i=0
  while [ $i -lt 100 ]; do
    echo "SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname IN (:'db', 'nexul_restoring');" | sql -d template1 >/dev/null 2>&1
    i=$((i + 1))
    sleep 0.1
  done
) &
closer=$!
sql -d template1 <<'SQL'
BEGIN;
SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'db') AS there \gset
\if :there
INSERT INTO pg_db_role_setting (setdatabase, setrole, setconfig)
  SELECT n.oid, s.setrole, s.setconfig FROM pg_db_role_setting s
  JOIN pg_database o ON o.oid = s.setdatabase AND o.datname = :'db', pg_database n WHERE n.datname = 'nexul_restoring';
ALTER DATABASE :"db" RENAME TO :"aside";
\endif
ALTER DATABASE nexul_restoring RENAME TO :"db";
COMMIT;
SQL
ended=$?
kill $closer 2>/dev/null
wait $closer 2>/dev/null
if [ $ended -ne 0 ]; then
  # A connection that broke can hide a commit, so the server says which of the two it was: only a swap sets the old one aside.
  proof=":'aside'"
  [ "$before" = 1 ] || proof=":'db'"
  through=$(held "$proof") || exit 1
  [ "$through" = 1 ] || exit 10
fi
echo 'DROP DATABASE IF EXISTS :"aside" WITH (FORCE)' | sql -d template1 || echo "WARNING: the replaced data is still there, as the database $aside" >&2
exit 0
