//go:build !race

// Left to the merge gate, which runs without -race: it asks one request at a time, and -race makes the Go SQLite twenty times slower.

package main

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/crypto"
)

// tableGrower grows every table of a database at once, from the schema alone, so a table added later grows too: a table
// with no row gets a template row, and grow clones each table's template rows. The kth clone's keys end in -g<k>, so a
// column that names another table's row by key names that row's kth clone.
type tableGrower struct {
	t      *testing.T
	conn   *sql.Conn
	tables []*grownTable
	byName map[string]*grownTable
	size   int
	// keys are the rows a path names, for a segment whose newest row is not the one the fixture hangs things on.
	keys map[string]string
	// sealed is a secret as the store encrypts one.
	sealed string
	// known is what a required column of that name holds, whatever its table.
	known map[string]string
	// callers are the people the reads are asked as.
	callers []string
}

type grownTable struct {
	name, ddl string
	cols      []grownColumn
	// vary are the columns a clone changes, at least one of every unique index.
	vary map[string]bool
	// joins are the other references in those indexes, so one person ends in many workspaces, not only many people in one.
	joins     map[string]bool
	templated bool
}

type grownColumn struct {
	name, kind string
	// ref and refCol are the table and column a foreign key names.
	ref, refCol string
	notNull, pk bool
	hasDefault  bool
}

// notGrown is every table grow leaves at the rows it has, with why its rows are not what a list grows by.
var notGrown = map[string]string{
	"schema_migrations": "one row per migration, written by the release",
	"event_schemas":     "one row per event version, written by the release",
}

// oneRowOnly is how the schema writes a settings table that holds a single row.
const oneRowOnly = "CHECK (id = 1)"

// templatesPerTable bounds how many of the fixture's own rows a table with no kinds clones, newest first.
const templatesPerTable = 2

// columnValues are what a template row holds where the schema does not say what a reader accepts there.
var columnValues = map[string]string{
	"attachments.ticket_id":              "(SELECT id FROM tickets LIMIT 1)",
	"attachments.content_type":           "'image/png'",
	"attachments.name":                   "'shot.png'",
	"backup_proposal.changes":            "'{}'",
	"booking_pages.enabled":              "1",
	"booking_pages.hours":                `'[{"day":1,"from":"09:00","to":"17:00"}]'`,
	"doc_change_requests.edits":          `'[{"find":"a","replace":"b"}]'`,
	"integration_installs.scopes":        "'[]'",
	"new_services.answers":               "'{}'",
	"new_services.steps":                 "'[]'",
	"mcp_servers.secret":                 "'SEALED'",
	"mcp_servers.sign_in_secret":         "''",
	"mcp_servers.url":                    "'SEALED'",
	"mcp_servers.tools":                  "'[]'",
	"integration_deliveries.status":      "'delivered'",
	"git_hosts.clone_token":              "'SEALED'",
	"git_hosts.token":                    "'SEALED'",
	"notification_destinations.secret":   "'SEALED'",
	"notification_destinations.url":      "'SEALED'",
	"messages.ticket_id":                 "(SELECT id FROM tickets ORDER BY id LIMIT 1)",
	"ticket_links.kind":                  "'blocked_by'",
	"ticket_links.target_id":             "(SELECT id FROM tickets ORDER BY id LIMIT 1)",
	"services.name":                      "'web'",
	"stack_syncs.enabled":                "1",
	"sessions.expires_at":                "unixepoch() + 864000",
	"saml_settings.idp_certificates":     "'[]'",
	"booking_pages.slug":                 "'acme'",
	"pipelines.steps":                    `'[{"kind":"play","play_id":"p"},{"kind":"gate","name":"Read it","role_id":"role-reader"}]'`,
	"pipeline_runs.steps":                `'[{"kind":"play","play_id":"p"},{"kind":"gate","name":"Read it","role_id":"role-reader"}]'`,
	"pipeline_runs.state":                "'done'",
	"play_instruction_versions.version":  "1",
	"machines.id":                        "'m1'",
	"pairing_computers.token_expires_at": "unixepoch() + 864000",
	"play_trails.state":                  "'done'",
	"play_changes.from_value":            `'"a"'`,
	"play_changes.to_value":              `'"b"'`,
	"play_changes.actor":                 `'{"id":"u-owner"}'`,
	"play_trails.ended_at":               "unixepoch()",
	"tool_approvals.arguments":           "'{}'",
	"tool_approvals.status":              "'pending'",
	"tool_approvals.expires_at":          "unixepoch() + 864000",
	"search_index_queue.kind":            "'ticket'",
	"search_vectors.kind":                "'ticket'",
	"user_pictures.picture":              "'data:image/png;base64,aGVsbG8='",
}

var sealedColumn = regexp.MustCompile(`^(access_token|bearer_token|token|client_secret|webhook_secret|sp_key|value_encrypted|encrypted_value|value)$`)

var checkIn = regexp.MustCompile(`(?s)CHECK\s*\(\s*(\w+)\s+IN\s*\(\s*('[^']*'|\d+)`)

func newTableGrower(t *testing.T, db *sql.DB, known map[string]string, callers ...string) *tableGrower {
	t.Helper()
	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	sealed, err := crypto.Encrypt([]byte("0123456789abcdef0123456789abcdef"), []byte("secret"))
	require.NoError(t, err)
	g := &tableGrower{t: t, conn: conn, byName: map[string]*grownTable{}, sealed: sealed, callers: callers}
	// A row and the row it names can be written in either order; grow checks the references when every row is in.
	g.exec(`PRAGMA foreign_keys=OFF`)
	for _, r := range g.query(`SELECT name, sql FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%_fts%' ORDER BY name`) {
		if _, skip := notGrown[r[0]]; skip {
			continue
		}
		g.load(r[0], r[1])
	}
	g.known = known
	for _, tbl := range g.tables {
		g.template(tbl)
	}
	return g
}

func (g *tableGrower) load(name, ddl string) {
	tbl := &grownTable{name: name, ddl: ddl, vary: map[string]bool{}, joins: map[string]bool{}}
	refs := map[string][]string{}
	for _, r := range g.query(`SELECT "from", "table", COALESCE("to", '') FROM pragma_foreign_key_list(?)`, name) {
		refs[r[0]] = r[1:]
	}
	for _, r := range g.query(`SELECT name, upper(type), "notnull", pk, dflt_value IS NOT NULL FROM pragma_table_info(?)`, name) {
		c := grownColumn{name: r[0], kind: r[1], notNull: r[2] == "1", pk: r[3] != "0", hasDefault: r[4] == "1"}
		if ref := refs[r[0]]; ref != nil {
			c.ref, c.refCol = ref[0], ref[1]
		}
		tbl.cols = append(tbl.cols, c)
	}
	g.tables, g.byName[name] = append(g.tables, tbl), tbl
}

func (tbl *grownTable) col(name string) *grownColumn {
	i := slices.IndexFunc(tbl.cols, func(c grownColumn) bool { return c.name == name })
	if i < 0 {
		return nil
	}
	return &tbl.cols[i]
}

// template gives tbl the rows its clones copy: its newest rows, or one made of the schema's defaults, of the row each
// reference names, and of known values.
func (g *tableGrower) template(tbl *grownTable) {
	if tbl.templated {
		return
	}
	tbl.templated = true
	if g.query(`SELECT COUNT(*) FROM "` + tbl.name + `"`)[0][0] == "0" {
		var cols, vals []string
		for _, c := range tbl.cols {
			value, ok := g.columnValue(tbl, c)
			if !ok {
				continue
			}
			cols, vals = append(cols, `"`+c.name+`"`), append(vals, value)
		}
		g.exec(fmt.Sprintf(`INSERT INTO "%s" (%s) VALUES (%s)`, tbl.name, strings.Join(cols, ", "), strings.Join(vals, ", ")))
	}
	newest := fmt.Sprintf(" ORDER BY rowid DESC LIMIT %d", templatesPerTable)
	if strings.Contains(strings.ToUpper(tbl.ddl), "WITHOUT ROWID") {
		newest = fmt.Sprintf(" LIMIT %d", templatesPerTable)
	}
	// Threads, channels and direct messages are read by different rules, so each kind of row grows.
	if tbl.col("kind") != nil {
		newest = fmt.Sprintf(` WHERE rowid IN (SELECT MAX(rowid) FROM "%s" GROUP BY kind) ORDER BY rowid DESC`, tbl.name)
	}
	g.exec(fmt.Sprintf(`CREATE TEMP TABLE "tmpl_%s" AS SELECT * FROM "%s"%s`, tbl.name, tbl.name, newest))
	for _, idx := range g.query(`SELECT l.name, COALESCE(m.sql, '') FROM pragma_index_list(?) l LEFT JOIN sqlite_master m ON m.name = l.name WHERE l."unique" = 1`, tbl.name) {
		// A partial index holds a clone only when it holds the row cloned.
		if _, where, partial := strings.Cut(idx[1], " WHERE "); partial && g.query(`SELECT COUNT(*) FROM "tmpl_` + tbl.name + `" WHERE ` + where)[0][0] == "0" {
			continue
		}
		var cols []string
		for _, r := range g.query(`SELECT name FROM pragma_index_info(?) WHERE name IS NOT NULL`, idx[0]) {
			cols = append(cols, r[0])
		}
		g.varyOne(tbl, cols)
	}
	var pk []string
	for _, c := range tbl.cols {
		if c.pk {
			pk = append(pk, c.name)
		}
	}
	// A lone INTEGER PRIMARY KEY numbers itself.
	if len(pk) == 1 && tbl.col(pk[0]).kind == "INTEGER" {
		tbl.vary[pk[0]] = true
		return
	}
	g.varyOne(tbl, pk)
}

// noteJoins marks the references among cols when there are several, so each of them can be the one that grows.
func (g *tableGrower) noteJoins(tbl *grownTable, cols []string) {
	var refs []string
	for _, name := range cols {
		if g.root(tbl, *tbl.col(name)) != nil {
			refs = append(refs, name)
		}
	}
	for _, name := range refs {
		tbl.joins[name] = tbl.joins[name] || len(refs) > 1
	}
}

// varyOne makes a clone differ in one of cols: one another index already varies, else a column of the row's own, else
// the reference that makes the clone another row's.
func (g *tableGrower) varyOne(tbl *grownTable, cols []string) {
	g.noteJoins(tbl, cols)
	if len(cols) == 0 || slices.ContainsFunc(cols, func(c string) bool { return tbl.vary[c] }) {
		return
	}
	limited := checkIn.FindAllStringSubmatch(tbl.ddl, -1)
	best, rank := "", 9
	for _, name := range cols {
		r := 0
		switch {
		case slices.ContainsFunc(limited, func(m []string) bool { return m[1] == name }):
			r = 8
		case name == "provider" || name == "kind":
			// A word the code owns, though no CHECK lists it.
			r = 7
		case name == "workspace_id" || name == "project_id":
			r = 3
		case tbl.col(name).ref != "":
			r = 2
		case strings.HasSuffix(name, "_id") && name != "id":
			r = 1
		}
		if r < rank {
			best, rank = name, r
		}
	}
	tbl.vary[best] = true
}

// columnValue is the SQL a template row holds in c; ok is false for a column left to its default or NULL.
func (g *tableGrower) columnValue(tbl *grownTable, c grownColumn) (string, bool) {
	if v, ok := columnValues[tbl.name+"."+c.name]; ok {
		return strings.Replace(v, "SEALED", g.sealed, 1), true
	}
	if c.notNull || c.pk {
		if v, ok := g.keyValue(tbl, c); ok {
			return v, true
		}
	}
	if !c.notNull || c.hasDefault {
		return "", false
	}
	for _, m := range checkIn.FindAllStringSubmatch(tbl.ddl, -1) {
		if m[1] == c.name {
			return m[2], true
		}
	}
	return g.plainValue(tbl, c), true
}

// keyValue is a required column's value when it is a key: a known one, the row's own, or the one it refers to.
func (g *tableGrower) keyValue(tbl *grownTable, c grownColumn) (string, bool) {
	if v, ok := g.known[c.name]; ok {
		return quoted(v), true
	}
	if c.pk && c.ref == "" && c.kind == "TEXT" {
		return quoted(tbl.name), true
	}
	if c.pk && c.kind == "INTEGER" {
		return "1", true
	}
	named := g.named(tbl, c)
	return quoted(named), named != ""
}

// plainValue is any value of c's type.
func (g *tableGrower) plainValue(tbl *grownTable, c grownColumn) string {
	switch {
	case sealedColumn.MatchString(c.name):
		return quoted(g.sealed)
	case c.kind == "INTEGER" && (strings.HasSuffix(c.name, "_at") || c.name == "at"):
		return "unixepoch()"
	case c.kind == "BLOB":
		return "x'00'"
	case c.kind == "TEXT":
		return quoted(tbl.name + " " + c.name)
	}
	return "1"
}

func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// refersTo is the table whose rows c names, by its foreign key or, without one, by a table its name ends like.
func (g *tableGrower) refersTo(tbl *grownTable, c grownColumn) *grownTable {
	if c.ref != "" {
		return g.byName[c.ref]
	}
	stem, ok := strings.CutSuffix(c.name, "_id")
	if !ok || c.kind != "TEXT" {
		return nil
	}
	for _, other := range g.tables {
		if other != tbl && (other.name == stem+"s" || strings.HasSuffix(other.name, "_"+stem+"s")) {
			return other
		}
	}
	return nil
}

// named is the key of a row of the table c refers to.
func (g *tableGrower) named(tbl *grownTable, c grownColumn) string {
	ref := g.refersTo(tbl, c)
	if ref == nil {
		return ""
	}
	g.template(ref)
	col := ref.keyColumn()
	if c.refCol != "" {
		col = `"` + c.refCol + `"`
	}
	if got := g.query(fmt.Sprintf(`SELECT %s FROM "%s" LIMIT 1`, col, ref.name)); len(got) == 1 {
		return got[0][0]
	}
	// Two tables that name each other: this one's row comes first.
	return ref.name
}

// keyColumn is the column other tables name tbl's rows by.
func (tbl *grownTable) keyColumn() string {
	for _, c := range tbl.cols {
		if c.pk {
			return `"` + c.name + `"`
		}
	}
	return "rowid"
}

// grow clones each table's template rows until each has size clones.
func (g *tableGrower) grow(size int) {
	g.exec("BEGIN IMMEDIATE")
	for _, tbl := range g.tables {
		if strings.Contains(tbl.ddl, oneRowOnly) {
			continue
		}
		g.clone(tbl, size)
		for _, c := range tbl.cols {
			if tbl.joins[c.name] && !tbl.vary[c.name] && !slices.Contains(memberships, tbl.name) {
				g.spread(tbl, c, size)
			}
		}
	}
	g.exec("COMMIT")
	g.size = size
	require.Empty(g.t, g.query(`SELECT "table", parent, COUNT(*) FROM pragma_foreign_key_check GROUP BY 1, 2`), "a clone names a row that is not there")
	for _, tbl := range g.tables {
		if !strings.Contains(tbl.ddl, oneRowOnly) {
			require.Lenf(g.t, g.query(fmt.Sprintf(`SELECT 1 FROM "%s" LIMIT %d`, tbl.name, size)), size, "%s did not grow: give its template row a value in columnValues, or say in notGrown why it cannot grow", tbl.name)
		}
	}
}

// memberships are the tables that say what the caller belongs to, which every read looks at: join grows them on their own.
var memberships = []string{"workspace_members", "member_roles"}

// join puts people in n cloned workspaces, with a role in each like the one they hold in their own.
func (g *tableGrower) join(n int, people ...string) {
	g.exec("BEGIN IMMEDIATE")
	g.clone(g.byName["workspaces"], n)
	for _, person := range people {
		theirs := " src, (SELECT id FROM workspaces WHERE id LIKE '%-g%') w WHERE src.user_id = '" + person + "'"
		inEach := map[string]string{"workspace_id": "w.id", "role_id": "src.role_id || '-' || w.id"}
		g.copyRows("roles", fmt.Sprintf(`roles src, (SELECT id FROM workspaces WHERE id LIKE '%%-g%%') w WHERE src.id IN (SELECT role_id FROM member_roles WHERE user_id = '%s')`, person),
			map[string]string{"id": "src.id || '-' || w.id", "workspace_id": "w.id"})
		// Each has a project of its own, whose rules a list over their workspaces reads.
		g.copyRows("projects", "tmpl_projects src, (SELECT id FROM workspaces WHERE id LIKE '%-g%') w WHERE src.rowid = 1", map[string]string{"id": "src.id || '-' || w.id", "workspace_id": "w.id"})
		for _, name := range memberships {
			g.copyRows(name, name+theirs, inEach)
		}
	}
	g.exec("COMMIT")
}

// copyRows writes from's src rows to table again, with the columns of set changed.
func (g *tableGrower) copyRows(table, from string, set map[string]string) {
	var cols, vals []string
	for _, c := range g.byName[table].cols {
		value, ok := set[c.name]
		if !ok {
			value = `src."` + c.name + `"`
		}
		cols, vals = append(cols, `"`+c.name+`"`), append(vals, value)
	}
	g.exec(fmt.Sprintf(`INSERT OR IGNORE INTO "%s" (%s) SELECT %s FROM %s`, table, strings.Join(cols, ", "), strings.Join(vals, ", "), from))
}

const clones = `WITH RECURSIVE n(k) AS (SELECT %d UNION ALL SELECT k + 1 FROM n WHERE k < %d) INSERT OR IGNORE INTO "%s" (%s) SELECT %s FROM n, `

func (g *tableGrower) clone(tbl *grownTable, size int) {
	var cols, vals []string
	for _, c := range tbl.cols {
		if c.pk && c.kind == "INTEGER" && tbl.vary[c.name] && len(tbl.pks()) == 1 {
			continue
		}
		value := `src."` + c.name + `"`
		if ref := g.source(tbl, c); ref != nil {
			// The clone of a row that joins two others joins one of those tables' own clones; one that names none still does.
			value = fmt.Sprintf(`(SELECT p.%s FROM "tmpl_%s" p WHERE src."%s" IS NOT NULL AND p.rowid = 1 + (src.rowid - 1) %% (SELECT COUNT(*) FROM "tmpl_%s"))`, ref.keyColumn(), ref.name, c.name, ref.name)
		}
		if tbl.vary[c.name] && c.kind == "INTEGER" {
			value += " + k * 1000"
		}
		if tbl.vary[c.name] && c.kind != "INTEGER" {
			value += " || '-g' || k"
		}
		cols, vals = append(cols, `"`+c.name+`"`), append(vals, value)
	}
	g.exec(fmt.Sprintf(clones+`"tmpl_%s" src`, g.size+1, size, tbl.name, strings.Join(cols, ", "), strings.Join(vals, ", "), tbl.name))
}

// spread gives each caller's row of tbl, or its template when tbl names no person, one clone per clone of the table join
// names: the same person in every workspace, the same computer in every project.
func (g *tableGrower) spread(tbl *grownTable, join grownColumn, size int) {
	rows := fmt.Sprintf(`(SELECT * FROM "tmpl_%s" LIMIT 1) src, (SELECT NULL AS id) caller`, tbl.name)
	person := tbl.col("user_id")
	if person != nil && join.name != person.name {
		rows = fmt.Sprintf(`(SELECT value AS id FROM json_each('["%s"]')) caller JOIN "%s" src ON src.rowid = COALESCE((SELECT MIN(rowid) FROM "%s" WHERE user_id = caller.id AND "%s" NOT LIKE '%%-g%%'), (SELECT MIN(rowid) FROM "%s"))`,
			strings.Join(g.callers, `","`), tbl.name, tbl.name, join.name, tbl.name)
	}
	var cols, vals []string
	for _, c := range tbl.cols {
		value := `src."` + c.name + `"`
		switch {
		case c.name == join.name:
			root := g.root(tbl, c)
			value = fmt.Sprintf(`(SELECT %s || '-g' || k FROM "tmpl_%s" WHERE rowid = 1)`, root.keyColumn(), root.name)
		case person != nil && c.name == person.name:
			value = "COALESCE(caller.id, " + value + ")"
		case tbl.vary[c.name] && g.refersTo(tbl, c) == nil && c.kind == "INTEGER":
			value = "NULL"
		case tbl.vary[c.name] && g.refersTo(tbl, c) == nil:
			value += fmt.Sprintf(` || COALESCE('-' || caller.id, '') || '-%s-g' || k`, join.name)
		}
		cols, vals = append(cols, `"`+c.name+`"`), append(vals, value)
	}
	g.exec(fmt.Sprintf(clones, g.size+1, size, tbl.name, strings.Join(cols, ", "), strings.Join(vals, ", ")) + rows)
}

// root is the table whose rows c names in the end, when one column is that table's whole key.
func (g *tableGrower) root(tbl *grownTable, c grownColumn) *grownTable {
	ref := g.refersTo(tbl, c)
	if ref == nil {
		return nil
	}
	if c.refCol != "" {
		if further := g.root(ref, *ref.col(c.refCol)); further != nil {
			return further
		}
	}
	if pks := ref.pks(); len(pks) != 1 || (c.refCol != "" && pks[0].name != c.refCol) {
		return nil
	}
	return ref
}

// source is the table whose clones a varied reference of tbl names, followed through a table that only joins others.
func (g *tableGrower) source(tbl *grownTable, c grownColumn) *grownTable {
	if !tbl.vary[c.name] {
		return nil
	}
	ref := g.refersTo(tbl, c)
	if ref == nil || c.refCol == "" {
		return ref
	}
	if further := g.source(ref, *ref.col(c.refCol)); further != nil {
		return further
	}
	return ref
}

func (tbl *grownTable) pks() []grownColumn {
	return slices.DeleteFunc(slices.Clone(tbl.cols), func(c grownColumn) bool { return !c.pk })
}

func (g *tableGrower) exec(stmt string, args ...any) {
	g.t.Helper()
	_, err := g.conn.ExecContext(context.Background(), stmt, args...)
	require.NoError(g.t, err, stmt)
}

// query is every row of a read, each value as text and NULL as "".
func (g *tableGrower) query(stmt string, args ...any) [][]string {
	g.t.Helper()
	rows, err := g.conn.QueryContext(context.Background(), stmt, args...)
	require.NoError(g.t, err, stmt)
	defer func() { require.NoError(g.t, rows.Close()) }()
	cols, err := rows.Columns()
	require.NoError(g.t, err)
	var out [][]string
	for rows.Next() {
		row := make([]sql.NullString, len(cols))
		into := make([]any, len(cols))
		for i := range row {
			into[i] = &row[i]
		}
		require.NoError(g.t, rows.Scan(into...))
		line := make([]string, len(cols))
		for i, v := range row {
			line[i] = v.String
		}
		out = append(out, line)
	}
	require.NoError(g.t, rows.Err())
	return out
}

// key is the key of the row a path segment such as doc-folders names: the fixture's own, or a template of the table of
// that name or ending in it.
func (g *tableGrower) key(segment string) string {
	name := strings.ReplaceAll(segment, "-", "_")
	if key, ok := g.keys[name]; ok {
		return key
	}
	tbl := g.byName[name]
	for _, other := range g.tables {
		if tbl == nil && strings.HasSuffix(other.name, "_"+name) {
			tbl = other
		}
	}
	if tbl == nil {
		return "missing"
	}
	return g.query(fmt.Sprintf(`SELECT %s FROM "tmpl_%s" LIMIT 1`, tbl.keyColumn(), tbl.name))[0][0]
}
