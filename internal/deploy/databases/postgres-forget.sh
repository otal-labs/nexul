alone || exit 1
echo 'DROP DATABASE IF EXISTS :"aside" WITH (FORCE)' | sql -d template1
