//go:build !race

// Left to the merge gate, which runs without -race: it asks one request at a time, and -race makes the Go SQLite twenty times slower.

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

var updateReadCost = flag.Bool("update-read-cost", false, "rewrite testdata/read_cost.txt with what each read costs now, keeping its reasons")

const readCostFile = "testdata/read_cost.txt"

// readClones is how many clones of every template row the smaller instance holds: enough that a page of 100 is full.
const readClones = 51

// joined is how many more workspaces the callers are put in.
const joined = 8

// longerBy is how many bytes a clone may add to a tool's answer before the answer counts as growing.
const longerBy = 20

// readCost is what one read took: the statements it ran, the rows they handed back and the bytes it answered.
type readCost struct{ status, statements, rows, bytes int }

// costLine is one row of testdata/read_cost.txt: what a read adds per clone of every row, or why it has no number.
type costLine struct{ cost, why string }

// TestReads_CostTheSameWhateverTheInstanceHolds grows every table at once and asks each GET route and each read-only tool
// at n and at 3n rows, as an Owner and as a member whose access is checked per project: the statements and the rows are
// the same, or grow by what testdata/read_cost.txt lists with why. A tool's answer stays as long as it was, too.
func TestReads_CostTheSameWhateverTheInstanceHolds(t *testing.T) {
	t.Parallel()
	listed := readCostLines(t)
	p := costedServer(t)
	reads := append(parityRoutes(t, http.MethodGet), readOnlyTools(t, p.h, p.tokens[uOwner])...)
	reads = append(reads, toolVariants()...)
	called := reads[:0:0]
	for _, read := range reads {
		if listed[read].cost != "uncalled" {
			called = append(called, read)
		}
	}

	costs := func(reads []string) []map[string]readCost {
		return []map[string]readCost{p.costs(reads, uOwner), p.costs(reads, uReader)}
	}
	isTool := func(read string) bool { return strings.HasPrefix(read, "tool ") }
	routes := slices.DeleteFunc(slices.Clone(called), isTool)
	tools := slices.DeleteFunc(slices.Clone(called), func(read string) bool { return !isTool(read) })
	// The first call of a route may write what later ones only read, such as a default row.
	p.costs(routes, uCloner)
	p.g.grow(2)
	alone := costs(routes)
	// Another Owner asks the tools in each of these rounds: the server limits the calls a second one person makes.
	toolsAlone := p.costs(tools, uCloner)
	p.g.join(joined, uOwner, uReader, uManager)
	few := costs(routes)
	toolsJoined := p.costs(tools, uManager)
	p.g.grow(readClones)
	small := costs(called)
	p.g.grow(3 * readClones)
	large := costs(called)

	got := map[string]costLine{}
	for _, read := range reads {
		cost := "uncalled"
		if owner := large[0][read]; owner.status != 0 {
			cost = fmt.Sprintf("answers %d", owner.status)
			if owner.status == http.StatusOK {
				cost = growth(read, few, small, large)
				each := perWorkspace(toolsAlone[read], toolsJoined[read])
				for i := range alone {
					each = max(each, perWorkspace(alone[i][read], few[i][read]))
				}
				if each > 0 {
					cost += fmt.Sprintf(" %d/workspace", each)
				}
			}
		}
		if cost != "0 0" {
			got[read] = costLine{cost, cmp.Or(listed[read].why, "unclassified")}
		}
	}
	if *updateReadCost {
		writeReadCost(t, reads, got)
		return
	}
	for _, read := range reads {
		assert.Equalf(t, cmp.Or(listed[read].cost, "0 0"), cmp.Or(got[read].cost, "0 0"),
			"%s: statements and rows it adds per row of every table. A number that went up is a read that grew: read one page or one row in SQL. One that went down, or a read that must grow: go test ./server/cmd -run TestReads_Cost -update-read-cost, then write why", read)
		delete(listed, read)
	}
	for read, line := range listed {
		assert.Failf(t, "a line outlived its read", "%s %s", read, line.cost)
	}
}

// growth is the statements and rows read adds per clone, the more of the two callers. A list's page is full at n, so its
// rows stop there and round to 0, while a statement per row of that page still shows between the few rows and n.
func growth(read string, few, small, large []map[string]readCost) string {
	var statements, rows int
	var longer string
	for i := range large {
		b, c := small[i][read], large[i][read]
		statements = max(statements, perClone(c.statements-b.statements, 2*readClones))
		if a, ok := few[i][read]; ok {
			statements = max(statements, perClone(b.statements-a.statements, readClones))
		}
		rows = max(rows, (c.rows-b.rows+readClones)/(2*readClones))
		// What a tool answers goes into an agent's context; ids and counts alone grow by a few bytes.
		if strings.HasPrefix(read, "tool ") && c.bytes-b.bytes > 2*readClones*longerBy {
			longer = " longer"
		}
	}
	return fmt.Sprintf("%d %d%s", statements, rows, longer)
}

// perWorkspace is the statements a read adds for each workspace the caller joins.
func perWorkspace(alone, in readCost) int {
	return (in.statements - alone.statements + joined/2) / joined
}

// perClone rounds up, leaving out the few statements a read runs once there is anything to read.
func perClone(statements, clones int) int {
	if statements < 5 {
		return 0
	}
	return (statements + clones - 1) / clones
}

// readCostLines is testdata/read_cost.txt by read, each with a reason.
func readCostLines(t *testing.T) map[string]costLine {
	t.Helper()
	raw, err := os.ReadFile(readCostFile)
	require.NoError(t, err)
	out := map[string]costLine{}
	for line := range strings.Lines(string(raw)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		entry, why, _ := strings.Cut(strings.TrimSpace(line), " # ")
		f := strings.Fields(entry)
		require.Greaterf(t, len(f), 2, "%q is not a read, its cost and # why", line)
		if !*updateReadCost {
			assert.NotContainsf(t, []string{"", "unclassified"}, why, "%s has no reason", entry)
		}
		out[f[0]+" "+f[1]] = costLine{strings.Join(f[2:], " "), why}
	}
	return out
}

func writeReadCost(t *testing.T, reads []string, got map[string]costLine) {
	t.Helper()
	raw, err := os.ReadFile(readCostFile)
	require.NoError(t, err)
	var out strings.Builder
	for line := range strings.Lines(string(raw)) {
		if strings.HasPrefix(line, "#") {
			out.WriteString(line)
		}
	}
	for _, read := range reads {
		if line, ok := got[read]; ok {
			fmt.Fprintf(&out, "%s %s # %s\n", read, line.cost, line.why)
		}
	}
	require.NoError(t, os.WriteFile(readCostFile, []byte(out.String()), 0o644))
}

// costed is a whole server whose reads can be counted while its database grows.
type costed struct {
	*accessProbe
	g *tableGrower
	// calls paces each person's tool calls two short of what the server lets one person make at once, 40 and 10 a second.
	calls map[string]*rate.Limiter
}

// costedServer is the whole server over a database whose every table can grow, with its people signed in.
func costedServer(t *testing.T) *costed {
	t.Helper()
	ctx, stopLoops := context.WithCancel(t.Context())
	defer stopLoops()
	p := accessProbeUntil(ctx, t)
	migrated.PlantsBrokenRows(t) // a clone copies its row's place, state and version, which no two rows share
	grow(t, p.f, 1)
	var play string
	require.NoError(t, p.f.db.QueryRowContext(t.Context(), `SELECT id FROM plays WHERE workspace_id = ? ORDER BY label LIMIT 1`, wsDefault).Scan(&play))
	own := map[string]string{"workspaces": wsDefault, "projects": pGeneral, "people": uOwner, "tickets": p.f.ticket.ID, "docs": p.f.doc,
		"stacks": p.f.stack, "conversations": p.f.channel.ID, "machines": "m1", "plays": play}
	// Two more Owners, each with calls of their own to spend.
	_, err := p.f.db.ExecContext(t.Context(), `UPDATE member_roles SET role_id = 'role-owner' WHERE user_id IN (?, ?)`, uCloner, uManager)
	require.NoError(t, err)
	// Someone still on the other single sign-on protocol.
	_, err = p.f.db.ExecContext(t.Context(), `UPDATE user_identities SET provider = 'saml' WHERE user_id = ?`, uCopier)
	require.NoError(t, err)
	// Rows made up from the schema are due, expired or unsent, so a loop still running would send or delete them while
	// the test counts. An event not sent yet is kept by every sweep, and so is each clone of one.
	require.Eventually(t, func() bool {
		var unsent int
		return p.f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM outbox WHERE published = 0`).Scan(&unsent) == nil && unsent == 0
	}, loopWait, 5*time.Millisecond, "the relay sends what the setup wrote")
	stopLoops()
	h := p.h
	p.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(testutil.Counted(r.Context())))
	})
	p.st.CountOnly()
	g := newTableGrower(t, p.f.db, map[string]string{"workspace_id": own["workspaces"], "project_id": own["projects"], "user_id": uOwner, "author_id": uOwner,
		"created_by": uOwner, "owner_id": uOwner, "ticket_id": own["tickets"], "doc_id": own["docs"], "stack_id": own["stacks"],
		"conversation_id": own["conversations"], "machine_id": own["machines"], "machine": own["machines"], "play_id": play}, uOwner, uReader)
	own["now"] = time.Now().UTC().Format(time.RFC3339)
	own["month_ago"], own["month_ahead"] = time.Now().UTC().AddDate(0, -1, 0).Format(time.RFC3339), time.Now().UTC().AddDate(0, 1, 0).Format(time.RFC3339)
	g.keys = own
	// Some routes answer only a browser's session.
	for _, user := range []string{uOwner, uReader, uCloner, uManager} {
		session, err := p.f.svc.authSvc.CreateSession(t.Context(), user)
		require.NoError(t, err)
		p.tokens[user] = session
	}
	// The relay that would send the sign-ins' events is stopped.
	_, err = p.f.db.ExecContext(t.Context(), `UPDATE outbox SET published = 1`)
	require.NoError(t, err)
	calls := map[string]*rate.Limiter{}
	for _, user := range []string{uOwner, uReader, uCloner, uManager} {
		calls[user] = rate.NewLimiter(10, 38)
	}
	return &costed{p, g, calls}
}

// parityRoutes is every route of method in testdata/mcp_parity.txt, which a guard holds to the router's own.
func parityRoutes(t *testing.T, method string) []string {
	t.Helper()
	ledger, err := os.ReadFile("testdata/mcp_parity.txt")
	require.NoError(t, err)
	var out []string
	for line := range strings.Lines(string(ledger)) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == method {
			out = append(out, f[0]+" "+f[1])
		}
	}
	require.NotEmpty(t, out)
	return out
}

// readOnlyTools is every tool the server marks read only, as "tool <name>".
func readOnlyTools(t *testing.T, h http.Handler, token string) []string {
	t.Helper()
	var out struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Annotations struct {
					ReadOnly bool `json:"readOnlyHint"`
				} `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	rec := callMCP(t, h, token, "tools/list", "", "{}")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	var names []string
	for _, tool := range out.Result.Tools {
		if tool.Annotations.ReadOnly {
			names = append(names, "tool "+tool.Name)
		}
	}
	require.NotEmpty(t, names)
	return names
}

// costs is what each read costs user now, asked one at a time.
func (p *costed) costs(reads []string, user string) map[string]readCost {
	p.t.Helper()
	out := map[string]readCost{}
	for _, read := range reads {
		out[read] = p.cost(read, user)
	}
	return out
}

// cost is what read costs user when nothing else commits meanwhile: a commit under way makes a request read again who
// may see what.
func (p *costed) cost(read, user string) readCost {
	p.t.Helper()
	version := func() string { return p.g.query(`PRAGMA data_version`)[0][0] }
	var c readCost
	for range 5 {
		before := version()
		if c = p.ask(read, user); version() == before {
			break
		}
	}
	return c
}

func (p *costed) ask(read, user string) readCost {
	p.t.Helper()
	kind, name, _ := strings.Cut(read, " ")
	p.st.Reset()
	if kind != "tool" {
		rec := callAPI(p.t, p.h, kind, p.g.request(name), p.tokens[user], "")
		return readCost{rec.Code, int(p.st.Count()), int(p.st.Rows()), rec.Body.Len()}
	}
	tool, _, _ := strings.Cut(name, ":")
	require.NoError(p.t, p.calls[user].Wait(p.t.Context()))
	rec := callMCP(p.t, p.h, p.tokens[user], "tools/call", tool, p.g.fill(cmp.Or(toolArgs[name], "{}")))
	status := rec.Code
	if strings.Contains(rec.Body.String(), `"isError":true`) {
		status = http.StatusBadRequest
	}
	return readCost{status, int(p.st.Count()), int(p.st.Rows()), rec.Body.Len()}
}

func callMCP(t *testing.T, h http.Handler, token, method, tool, args string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"name":"` + tool + `","arguments":` + args + `,"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	for name, value := range map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": method, "Mcp-Name": tool} {
		if value != "" {
			req.Header.Set(name, value)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// toolVariants are the tools toolArgs asks a second way, each as "tool <name>:<variant>".
func toolVariants() []string {
	var out []string
	for name := range toolArgs {
		if strings.Contains(name, ":") {
			out = append(out, "tool "+name)
		}
	}
	slices.Sort(out)
	return out
}

// toolArgs is what a read-only tool is asked with, "<name>:<variant>" being a second way; a {table} is the key of that
// table's row.
var toolArgs = map[string]string{
	"account_list:old_sign_in":  `{"old_sign_in":true}`,
	"automation_list:id":        `{"workspace_id":"workspace-default","id":"{automations}"}`,
	"deploy_list:id":            `{"id":"{deploys}","log_lines":20}`,
	"machine_list:id":           `{"id":"{machines}"}`,
	"play_list:id":              `{"workspace_id":"workspace-default","id":"{plays}"}`,
	"trail_list:id":             `{"id":"{play_trails}"}`,
	"workspace_list:id":         `{"id":"workspace-default"}`,
	"account_get":               `{"id":"u-owner"}`,
	"attachment_get":            `{"id":"{attachments}"}`,
	"botwebhook_list":           `{"conversation_id":"{conversations}"}`,
	"computer_list":             `{}`,
	"conversation_list":         `{"workspace_id":"workspace-default"}`,
	"doc_get":                   `{"id":"{docs}"}`,
	"error_group_list":          `{"stack_id":"{stacks}"}`,
	"meeting_list":              `{"workspace_id":"workspace-default"}`,
	"memory_get":                `{"id":"{memories}"}`,
	"memory_list":               `{"project_id":"project-general"}`,
	"mention_search":            `{"workspace_id":"workspace-default","query":"login"}`,
	"message_list":              `{"conversation_id":"{conversations}"}`,
	"permission_overwrite_list": `{"resource_type":"project","resource_id":"project-general"}`,
	"play_list":                 `{"workspace_id":"workspace-default"}`,
	"pipeline_list":             `{"workspace_id":"workspace-default"}`,
	"project_get":               `{"id":"project-general"}`,
	"project_list":              `{"workspace_id":"workspace-default"}`,
	"stack_get":                 `{"id":"{stacks}"}`,
	"template_get":              `{"scope":"instance","kind":"ticket_body","key":"bug"}`,
	"ticket_get":                `{"id":"{tickets}"}`,
	"pipeline_list:ticket":      `{"ticket_id":"{tickets}"}`,
	"trail_list":                `{"target_type":"ticket","target_id":"{tickets}"}`,
	"automation_list":           `{"workspace_id":"workspace-default"}`,
	"skill_get":                 `{"name":"nexul-memory"}`,
	"topology_get":              `{"workspace_id":"workspace-default"}`,
}

var (
	routeParam = regexp.MustCompile(`\{[^}]+\}`)
	tableName  = regexp.MustCompile(`\{[a-z_]+\}`)
)

// routeArgs is what a route needs beyond the keys its path names and the workspace and project every request names.
var routeArgs = map[string]string{
	"/api/attachments":                               "?ticket_id={tickets}",
	"/api/connectors/{id}/app-config":                "/api/connectors/github/app-config",
	"/api/integrations/{id}":                         "/api/integrations/{integration_installs}",
	"/api/stacks/{id}/services/{name}/logs":          "/api/stacks/{id}/services/web/logs",
	"/api/chat/conversations":                        "?workspace_id=workspace-default&limit=20",
	"/api/stacks/{id}/deploys":                       "?limit=20",
	"/api/booking-pages/{slug}":                      "/api/booking-pages/acme",
	"/api/docs/search":                               "?q=spec",
	"/api/docs/{id}/versions/{version}":              "/api/docs/{id}/versions/1",
	"/api/memories/{id}/versions/{version}":          "/api/memories/{id}/versions/1",
	"/api/mentions/search":                           "?q=login&workspace_id=workspace-default",
	"/api/search":                                    "?q=login&workspace_id=workspace-default",
	"/api/tickets/search":                            "?q=login",
	"/api/pairing/commands/{jobID}":                  "/api/pairing/commands/{runner_shell_jobs}",
	"/api/runners/commands/{jobID}":                  "/api/runners/commands/{runner_shell_jobs}",
	"/api/permissions":                               "?doc_id={docs}",
	"/api/permissions/explain":                       "?resource_type=project&resource_id=project-general",
	"/api/plays/attempts":                            "?ticket_id={tickets}",
	"/api/plays/goals/{goalID}":                      "/api/plays/goals/{tickets}",
	"/api/plays/cases":                               "?play_id={plays}",
	"/api/plays/latest-choices":                      "?play_id={plays}&project_id=project-general",
	"/api/plays/pipeline-runs":                       "?ticket_id={tickets}",
	"/api/plays/queue":                               "?target_type=ticket&target_id={tickets}",
	"/api/plays/runs":                                "?target_type=ticket&target_id={tickets}",
	"/api/plays/runs/active":                         "?target_type=ticket&project_id=project-general",
	"/api/plays/runs/{trailID}":                      "/api/plays/runs/{play_trails}",
	"/api/plays/sweeps":                              "?play_id={plays}",
	"/api/plays/{id}/versions/{n}":                   "/api/plays/{play_instruction_versions}/versions/1",
	"/api/projects/{id}/ci-tests":                    "?repository=acme/app&branch=main&suite=unit&name=login",
	"/api/repos/{owner}/{repo}":                      "/api/repos/acme/app",
	"/api/repos/{owner}/{repo}/change-context":       "/api/repos/acme/app/change-context?pr=7",
	"/api/repos/{owner}/{repo}/prs":                  "/api/repos/acme/app/prs",
	"/api/repos/{owner}/{repo}/prs/{number}":         "/api/repos/acme/app/prs/7",
	"/api/repos/{owner}/{repo}/prs/{number}/diff":    "/api/repos/acme/app/prs/7/diff",
	"/api/reviews":                                   "?ticket_id={tickets}",
	"/api/templates/{kind}":                          "/api/templates/ticket_body?key=bug",
	"/api/tickets/due":                               "?from=2026-10-01&to=2026-10-31&workspace_id=workspace-default",
	"/api/tickets/lanes":                             "?lane=needs_you&workspace_id=workspace-default",
	"/api/tickets/{id}/versions/{version}":           "/api/tickets/{id}/versions/1",
	"/api/workspaces/{workspaceID}/meetings":         "?from={month_ago}&to={month_ahead}",
	"/api/workspaces/{workspaceID}/on-call":          "?from={now}&to={month_ahead}",
	"/api/workspaces/{workspaceID}/plays/applicable": "?type=ticket&project_id=project-general",
	"/api/instance/logs":                             "?limit=100",
}

func (g *tableGrower) request(route string) string {
	path, query := route, "workspace_id="+wsDefault+"&project_id="+pGeneral
	if args, ok := routeArgs[route]; ok {
		if p, q, ok := strings.Cut(args, "?"); ok {
			if p != "" {
				path = p
			}
			query = q
		} else {
			path = args
		}
	}
	for routeParam.MatchString(path) {
		loc := routeParam.FindStringIndex(path)
		before := strings.Split(strings.Trim(path[:loc[0]], "/"), "/")
		names := before[len(before)-1]
		// A route whose segment is not its table's name spells the table in routeArgs.
		if table := path[loc[0]+1 : loc[1]-1]; g.byName[table] != nil {
			names = table
		}
		path = path[:loc[0]] + g.key(names) + path[loc[1]:]
	}
	return path + "?" + g.fill(query)
}

// fill puts a key in place of each {table} in args.
func (g *tableGrower) fill(args string) string {
	return tableName.ReplaceAllStringFunc(args, func(m string) string { return g.key(strings.Trim(m, "{}")) })
}
