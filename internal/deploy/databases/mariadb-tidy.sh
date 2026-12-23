# A load that was cut off leaves its half, which the dump can make again. What a swap set aside is somebody's to remove, once
# there is a table in it.
alone || exit 1
sql -e "DROP DATABASE IF EXISTS $new" || exit 1
sql -e "SELECT s.schema_name, COUNT(t.table_name), CAST(COALESCE(SUM(t.data_length + t.index_length), 0) AS UNSIGNED) FROM information_schema.schemata s
  LEFT JOIN information_schema.tables t ON t.table_schema = s.schema_name WHERE s.schema_name LIKE 'nexul\\_replaced\\_%' GROUP BY s.schema_name" |
  while read -r name tables size; do
    if [ "$tables" = 0 ]; then
      sql -e "DROP DATABASE IF EXISTS \`$name\`"
    else
      echo "$name $size"
    fi
  done
