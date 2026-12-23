# Loads the dump on its input into a database of its own; the app goes on reading and writing the real one meanwhile.
alone || exit 1
sql -e "DROP DATABASE IF EXISTS $new" </dev/null || exit 1
# 67 says the disk the database is on cannot hold both. One that does not say how full it is still says when it is full.
dir=$(sql -e 'SELECT @@datadir' </dev/null) || exit 1
free=$(df -Pk "$dir" 2>/dev/null | awk 'NR == 2 { print $4 }')
[ -z "$free" ] || [ "$free" -ge "$need" ] || exit 67
sql -e "CREATE DATABASE $new" </dev/null || exit 1
if sql $new >/dev/null; then exit 0; fi
sql -e "DROP DATABASE IF EXISTS $new"
exit 1
