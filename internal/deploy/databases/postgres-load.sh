# Loads the dump on its input into a database of its own; the app goes on reading and writing the real one meanwhile.
alone || exit 1
sql -d template1 -c 'DROP DATABASE IF EXISTS nexul_restoring WITH (FORCE)' </dev/null || exit 1
# 67 says the disk the database is on cannot hold both. One that does not say how full it is still says when it is full.
dir=$(sql -d template1 -c 'SHOW data_directory' </dev/null) || exit 1
free=$(df -Pk "$dir" 2>/dev/null | awk 'NR == 2 { print $4 }')
[ -z "$free" ] || [ "$free" -ge "$need" ] || exit 67
sql -d template1 -c 'CREATE DATABASE nexul_restoring TEMPLATE template0' </dev/null || exit 1
if psql -X -q -w -v ON_ERROR_STOP=1 -d nexul_restoring >/dev/null; then exit 0; fi
sql -d template1 -c 'DROP DATABASE IF EXISTS nexul_restoring WITH (FORCE)'
exit 1
