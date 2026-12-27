//go:build !race

// Left to the merge gate, which runs without -race: it asks one request at a time, and -race makes the Go SQLite twenty times slower.

package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/mcp"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/runner"
)

// outsideColumns is every column a stranger or a program writes text into, with the JSON one needs, MARK being the text.
var outsideColumns = map[string]string{
	"audit_stream_deliveries.last_error": "",
	"automation_runs.error":              "",
	"automation_runs.logs":               "",
	"automation_steps.error":             "",
	"automation_steps.result":            `"MARK"`,
	"backups.error":                      "",
	"call_transcript_lines.body":         "",
	"call_transcripts.summary":           "",
	"ci_reports.failed_tests":            `[{"name":"MARK","message":"MARK"}]`,
	"code_review_checks.name":            "",
	"dead_letters.error":                 "",
	"dead_letters.payload":               `{"title":"MARK"}`,
	"degraded_episodes.output":           "",
	"deploy_log_lines.line":              "",
	"docs_git_mirrors.last_error":        "",
	"email_settings.last_error":          "",
	"error_groups.culprit":               "",
	"error_groups.latest":                `{"release":"MARK","environment":"MARK"}`,
	"error_groups.title":                 "",
	"import_items.error":                 "",
	"imports.report_json":                `{"error":"MARK","people":[{"name":"MARK"}],"statuses":[{"name":"MARK"}],"failures":[{"title":"MARK"}]}`,
	"instance_upgrades.error":            "",
	"integration_deliveries.last_error":  "",
	"meetings.notes":                     "",
	"meetings.title":                     "",
	"messages.body":                      "",
	"notification_deliveries.error":      "",
	"notifications.subject_title":        "",
	"pairing_setup_turns.transcript":     `[{"kind":"tool","summary":"MARK"}]`,
	"play_case_runs.error":               "",
	"play_case_runs.output":              "",
	"play_trails.activity":               `[{"kind":"tool","summary":"MARK"}]`,
	"play_trails.last_error":             "",
	"project_exports.error":              "",
	"runner_shell_jobs.error":            "",
	"runner_shell_jobs.output":           "",
	"saml_settings.refresh_error":        "",
	"search_index_settings.problem":      "",
	"stack_database_dumps.says":          `["MARK"]`,
	"stack_database_restores.says":       `["MARK"]`,
	"stack_findings.package":             "",
	"stack_job_runs.error":               "",
	"stack_job_runs.output":              "",
	"stack_scans.error":                  "",
	"stack_scans.images":                 `[{"image":"MARK","error":"MARK"}]`,
	"stack_scans.list_note":              "",
	"stack_sleep.wake_error":             "",
	"stack_syncs.last_error":             "",
	"ticket_changes.from_value":          "",
	"ticket_changes.to_value":            "",
	"ticket_pr_links.pr_title":           "",
	"tickets.body":                       "",
	"tickets.title":                      "",
}

// soundsOutside is a column named like what a program prints, which outsideColumns or insideColumns has to know.
var soundsOutside = regexp.MustCompile(`(^|_)(errors?|output|logs?|line|message|payload|transcript|activity|results?|summary|reason)$`)

// insideColumns are the columns named so that hold a member's words or the server's own.
var insideColumns = map[string]string{
	"automation_versions.message":       "what a member wrote about their version",
	"call_transcripts.end_reason":       "one of the server's own words",
	"call_transcripts.summary_error":    "Nexul's own words, or the computer's reason to the person whose it is",
	"ci_test_runs.results":              "one letter per run",
	"collab_updates.payload":            "a member's edits, as bytes no tool answers",
	"integration_deliveries.payload":    "an event sent to an integration, which no tool answers",
	"mcp_servers.last_error":            "the server's own words for why a check failed",
	"messages.diff_line":                "the line of a diff a member's comment is on, quoted with their comment",
	"outbox.payload":                    "events, of which automation_list answers a subject (automation_dry_run_integration_test.go plants one)",
	"pipeline_runs.log":                 "the steps the server took and members' notes",
	"pipeline_runs.reason":              "one of the server's own words",
	"play_breakers.reason":              "one of the server's own words",
	"play_queue.reason":                 "one of the server's own words",
	"play_trails.failure_reason":        "one of the server's own words",
	"secret_findings.dismiss_reason":    "a member's",
	"secret_scans.skip_reason":          "the server's own words",
	"stack_database_dumps.bucket_error": "the server's own words",
	"stack_database_dumps.error":        "the server's own words, and the runner's",
	"stack_database_restores.error":     "the server's own words, and the runner's",
	"stack_findings.accepted_reason":    "a member's",
	"status_page_notes.summary":         "a member's",
	"ticket_evidence.summary":           "a tester's, a member or their agent",
	"tool_approvals.reason":             "the server's own words for why it asks",
}

// plant writes marked text into every outside column, and makes each row one a tool shows.
func (g *tableGrower) plant() {
	for name, shape := range outsideColumns {
		table, column, _ := strings.Cut(name, ".")
		require.NotNil(g.t, g.byName[table], name)
		require.NotNil(g.t, g.byName[table].col(column), name)
		g.exec(fmt.Sprintf(`UPDATE "%s" SET "%s" = ?`, table, column), strings.ReplaceAll(cmp.Or(shape, "MARK"), "MARK", outside(name)))
	}
	g.exec(`UPDATE tickets SET reporter_kind = 'email'`)
	g.exec(`UPDATE call_transcripts SET meeting_id = '', summary_state = 'done'`)
	g.exec(`UPDATE messages SET author_kind = 'bot', via = ''`)
	g.exec(`UPDATE error_groups SET first_seen = unixepoch(), last_seen = unixepoch(), status = 'open'`)
	g.exec(`UPDATE automation_steps SET (automation_id, event_id) = (SELECT automation_id, event_id FROM automation_runs)`)
	g.exec(`UPDATE play_case_runs SET person_id = ?`, uOwner)
	g.exec(`UPDATE services SET container_name = 'web-1'`)
	g.exec(`UPDATE stacks SET derived_from = 'its-base' WHERE id = ?`, g.key("stacks"))
	g.exec(`UPDATE stack_sleep SET stack_id = ?, asleep_at = unixepoch()`, g.key("stacks"))
	g.exec(`UPDATE stack_databases SET engine = 'postgres'`)
	g.exec(`UPDATE deploys SET target = (SELECT name FROM machines WHERE id = ?)`, g.key("machines"))
	g.exec(`UPDATE stacks SET machine = (SELECT name FROM machines WHERE id = ?) WHERE id = ?`, g.key("machines"), g.key("stacks"))
	g.exec(`INSERT OR REPLACE INTO image_scan_settings (id, enabled, updated_by, updated_at) VALUES (1, 1, ?, 1)`, uOwner)
	g.exec(`UPDATE stack_scans SET stack_id = ?`, g.key("stacks"))
	g.exec(`UPDATE stack_findings SET stack_id = ?, gone = 0, accepted_at = NULL`, g.key("stacks"))
	g.exec(`UPDATE stack_syncs SET project_id = ?, enabled = 0`, pGeneral)
	g.exec(`UPDATE stack_crash_tickets SET subject = (SELECT service FROM service_outages LIMIT 1)`)
	g.exec(`UPDATE ci_reports SET (repository, branch) = (SELECT lower(branch_owner || '/' || branch_repo), branch_name FROM ticket_branch_links LIMIT 1)`)
	// One ticket stands in every link a ticket can have.
	other := g.query(`SELECT id FROM tickets WHERE id <> ? LIMIT 1`, g.key("tickets"))[0][0]
	g.keys["proposed_merge"] = other
	g.exec(`DELETE FROM ticket_merges`)
	g.exec(`INSERT INTO ticket_merges (ticket_id, into_id, state, created_at) VALUES (?, ?, 'proposed', unixepoch())`, other, g.key("tickets"))
	for _, kind := range []string{"found_in", "parent"} {
		g.exec(`INSERT OR IGNORE INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, ?, ?, unixepoch())`, g.key("tickets"), kind, g.key("tickets"))
	}
	g.exec(`INSERT INTO ticket_merges (ticket_id, into_id, state, created_at) VALUES (?1, ?1, 'merged', unixepoch())`, g.key("tickets"))
	var trace bytes.Buffer
	zw := zip.NewWriter(&trace)
	w, err := zw.Create("trace.trace")
	require.NoError(g.t, err)
	_, err = io.WriteString(w, `{"type":"before","callId":"c","title":"`+outside("trace")+`"}`+"\n")
	require.NoError(g.t, err)
	require.NoError(g.t, zw.Close())
	g.exec(`UPDATE attachments SET content_type = 'application/zip', data = ?, size = ?`, trace.Bytes(), trace.Len())
}

// outsideCalls ask a tool for the parts the other calls leave out, the ones that change something last.
var outsideCalls = [][2]string{
	{"stack_get", `{"id":"{stacks}","episode":{"id":"{service_outages}"}}`},
	{"stack_get", `{"id":"{stacks}","episode":{"id":"{degraded_episodes}"}}`},
	{"stack_get", `{"id":"{stacks}","logs":{"service":"web"}}`},
	{"stack_get", `{"id":"{stacks}","job_runs":{}}`},
	{"stack_get", `{"id":"{stacks}","job_runs":{"run_id":"{stack_job_runs}"}}`},
	{"stack_update", `{"id":"{stacks}","database":{"keep":8}}`},
	{"stack_sync", `{"project_id":"project-general"}`},
	{"import_run", `{"id":"{imports}"}`},
	{"computer_list", `{"id":"{pairing_computers}","commands":{"job_id":"{runner_shell_jobs}"}}`},
	{"machine_list", `{"id":"{machines}","commands":{"job_id":"{runner_shell_jobs}"}}`},
	{"automation_list", `{"id":"{automations}","run_id":"{automation_runs}"}`},
	{"play_list", `{"workspace_id":"workspace-default","id":"{plays}","case_id":"{play_cases}"}`},
	{"ticket_get", `{"id":"{proposed_merge}"}`},
	{"trail_list", `{"target_type":"ticket","target_id":"{tickets}","queue":true}`},
	{"mention_search", `{"workspace_id":"workspace-default","kind":"all","query":"OUTSIDE"}`},
	{"mention_search", `{"workspace_id":"workspace-default","query":"OUTSIDE"}`},
	{"pull_request_get", `{"owner":"acme","repo":"app","number":7,"diff":"all"}`},
	{"pull_request_list", `{"owner":"acme","repo":"app"}`},
	{"instance_get", `{"logs":{}}`},
	{"instance_get", `{"logs":{"group":"patterns"}}`},
	{"instance_get", `{"logs":{"group":"outliers"}}`},
	{"error_group_update", `{"id":"{error_groups}","status":"resolved"}`},
	{"meeting_update", `{"id":"{meetings}","remind_minutes":15}`},
	{"ticket_update", `{"id":"{tickets}","priority":"high"}`},
	{"ticket_create", `{"message_id":"{messages}","project_id":"project-general"}`},
}

// TestToolAnswers_FenceTheTextOfStrangersAndPrograms plants text in every place someone outside or a program writes it,
// asks every read-only tool, and holds each answer to mcp.OutsideText: the text is between marker lines, or its field is
// there with why it is open. A row no planted text reaches is one nothing shows to be right.
func TestToolAnswers_FenceTheTextOfStrangersAndPrograms(t *testing.T) {
	t.Parallel()
	p := costedServer(t)
	p.g.plant()
	p.f.svc.deploySvc.SetLogSource(outsideLogs{})
	// What is read live from a git host or the log store.
	instance := logsService(true, outsideLogStore(t)).WithInstall(runner.InstallConfig{Release: release.New(release.Config{APIBase: "http://127.0.0.1:1"})})
	live := asUser(uOwner, mcp.New(mcp.RegistryOptions{Git: outsideHost{}, ChangeContext: outsideHost{}, GitGate: outsideHost{}, Runner: instance}))
	calls := slices.Clone(outsideCalls)
	for _, read := range append(toolVariants(), readOnlyTools(t, p.h, p.tokens[uOwner])...) {
		name := strings.TrimPrefix(read, "tool ")
		tool, _, _ := strings.Cut(name, ":")
		calls = slices.Insert(calls, 0, [2]string{tool, cmp.Or(toolArgs[name], "{}")})
	}
	seen := map[string]bool{}
	for _, c := range calls {
		h := p.h
		if c[0] == "pull_request_get" || c[0] == "pull_request_list" || c[0] == "instance_get" && strings.Contains(c[1], `"logs"`) {
			h = live
		}
		require.NoError(t, p.calls[uOwner].Wait(t.Context()))
		rec := callMCP(t, h, p.tokens[uOwner], "tools/call", c[0], p.g.fill(c[1]))
		for _, f := range textFound(t, rec.Body.Bytes()) {
			row := outsideRow(c[0], f.at)
			if !assert.NotNilf(t, row, "%s answers %s, which strangers or programs write, in %s: list it in mcp.OutsideText", c[0], f.planted, f.at) {
				continue
			}
			assert.Truef(t, f.fenced || row.Open != "", "%s answers %s in %s outside the marker lines", c[0], f.planted, f.at)
			seen[row.Tool+" "+row.Field] = true
		}
	}
	requireFenced(t, readTicketResource(t, p.h, p.tokens[uOwner], p.g.key("tickets")), "tickets.body")
	for _, row := range mcp.OutsideText {
		name := row.Tool + " " + row.Field
		if !seen[name] && row.Open == "" && !fencedElsewhere[name] {
			t.Errorf("no text was planted that reaches %s: plant some, or show it with requireFenced and name it in fencedElsewhere", name)
		}
	}
}

// readTicketResource is a ticket as a person attaches it to a conversation, in the shape of a tool's answer.
func readTicketResource(t *testing.T, h http.Handler, token, id string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"tickets://`+id+`","_meta":{`+
		`"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`))
	for name, value := range map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "resources/read", "Mcp-Name": "tickets://" + id} {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return strings.Replace(rec.Body.String(), `"contents":`, `"content":`, 1)
}

// fencedElsewhere are the rows only a connected runner or automations host answers, and what an automation hears; the tests that have one call requireFenced.
var fencedElsewhere = map[string]bool{
	"command_run error": true, "command_run output": true,
	"automation_list events[].subject": true, "automation_update calls": true, "automation_update error": true, "automation_update event.subject": true,
	"automation_update logs": true, "automation_update returned": true,
	"automation_run error": true, "automation_run logs": true, "automation_run steps[].error": true, "automation_run steps[].result": true,
	"computer_list items[].container_logs.lines": true, "computer_list items[].runner_logs.lines": true,
}

func TestColumns_NamedLikeAProgramsTextAreKnownToTheFence(t *testing.T) {
	t.Parallel()
	p := costedServer(t)
	for _, tbl := range p.g.tables {
		for _, c := range tbl.cols {
			name := tbl.name + "." + c.name
			_, out := outsideColumns[name]
			if soundsOutside.MatchString(c.name) && (c.kind == "TEXT" || c.kind == "BLOB") && !out && insideColumns[name] == "" {
				t.Errorf("who writes %s? a stranger or a program: plant it in outsideColumns; a member or the server: say so in insideColumns", name)
			}
		}
	}
}

// outsideRow is the row of mcp.OutsideText a field of tool's answer is under.
func outsideRow(tool, at string) *mcp.OutsideField {
	for i, row := range mcp.OutsideText {
		rest, ok := strings.CutPrefix(at, row.Field)
		if row.Tool == tool && ok && (rest == "" || rest[0] == '.' || rest[0] == '[') {
			return &mcp.OutsideText[i]
		}
	}
	return nil
}

// outsideHost is a git host whose pull request a stranger opened, on a ticket a stranger filed.
type outsideHost struct{ gitprovider.GitProvider }

func (outsideHost) RequireRepo(context.Context, string, string, permissions.Action) error { return nil }

func (outsideHost) GetPR(context.Context, string, string, int) (*gitprovider.PR, error) {
	return &gitprovider.PR{Number: 7, Title: outside("pr.title"), Body: outside("pr.body")}, nil
}

func (h outsideHost) ListPRs(ctx context.Context, _, _ string, _ gitprovider.PROpts) ([]*gitprovider.PR, error) {
	pr, err := h.GetPR(ctx, "", "", 7)
	return []*gitprovider.PR{pr}, err
}

func (outsideHost) PRFiles(context.Context, string, string, int) ([]gitprovider.PRFile, bool, error) {
	return []gitprovider.PRFile{{Path: "app.go", Status: "modified", Patch: "@@ -1 +1 @@\n+" + outside("pr.patch")}}, false, nil
}

func (outsideHost) TicketsForPR(context.Context, string, string, int) ([]gitprovider.ChangeTicket, error) {
	return []gitprovider.ChangeTicket{{ID: "t-1", Title: outside("pr.ticket")}}, nil
}

func (outsideHost) DecisionEntries(context.Context, string, []string) ([]string, error) {
	return nil, nil
}

// outsideLogs is a runner whose container printed what a stranger sent it.
type outsideLogs struct{}

func (outsideLogs) OpenLogs(context.Context, string, string, int, bool) (deploy.LogFeed, error) {
	return &outsideFeed{lines: []deploy.ContainerLogLine{{TS: "2026-12-01T10:00:00Z", Stream: "stdout", Line: outside("container.log")}}}, nil
}

type outsideFeed struct{ lines []deploy.ContainerLogLine }

func (f *outsideFeed) Next(context.Context) ([]deploy.ContainerLogLine, error) {
	lines := f.lines
	f.lines = nil
	if lines == nil {
		return nil, io.EOF
	}
	return lines, nil
}

func (*outsideFeed) Close() {}

func outsideLogStore(t *testing.T) *url.URL {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, _ := io.ReadAll(r.Body) //nolint:errcheck // a request that is cut short answers no line, and the test fails
		line := `{"_timestamp":1790000000000000,"severity":"ERROR","url":"` + outside("instance.log") + `","body":"` + outside("instance.log") + `","c":1}`
		if bytes.Contains(asked, []byte("severity NOT IN")) {
			// The other side of outliers, which differs from the first in its url.
			line = `{"_timestamp":1790000000000000,"severity":"INFO","url":"/","body":"ok","c":20,"work":"other"}`
		}
		answer := `{"hits":[` + strings.Repeat(line+",", 19) + line + `]}`
		if strings.HasSuffix(r.URL.Path, "/schema") {
			answer = `{"schema":[{"name":"_timestamp"},{"name":"body"},{"name":"severity"},{"name":"url"},{"name":"duration"}]}`
		}
		_, _ = io.WriteString(w, answer) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	return u
}
