package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

const (
	textLimitsFile = "testdata/text_limits.txt"
	// overLong stands in a probe's body for the value one past the column's limit, and its place in the request.
	overLong = "$long"
)

// readTextLimits is each listed column's class by "table.column".
func readTextLimits(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(textLimitsFile)
	require.NoError(t, err)
	out := map[string]string{}
	for line := range strings.Lines(string(raw)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		table, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		for part := range strings.SplitSeq(rest, ";") {
			class, columns, ok := strings.Cut(part, ":")
			class = strings.TrimSpace(class)
			require.Truef(t, ok, "%q is not a class and its columns", part)
			require.Containsf(t, []string{"name", "text", "copy", "other"}, class, "%s has a class the file's header does not define", table)
			for _, column := range strings.Fields(columns) {
				require.NotContainsf(t, out, table+"."+column, "%s.%s is listed twice", table, column)
				out[table+"."+column] = class
			}
		}
	}
	return out
}

// TestTextLimits_EveryTextColumnSaysWhatHoldsItsLength fails when a new column that holds text is not in
// testdata/text_limits.txt, so a field people type into cannot ship without a limit.
func TestTextLimits_EveryTextColumnSaysWhatHoldsItsLength(t *testing.T) {
	t.Parallel()
	listed := readTextLimits(t)
	rows, err := migrated.DB(t).QueryContext(t.Context(), `SELECT m.name || '.' || p.name FROM sqlite_master m, pragma_table_info(m.name) p
WHERE m.type = 'table' AND m.sql NOT LIKE 'CREATE VIRTUAL%' AND p.type = 'TEXT' AND p.name <> 'id'
AND p.name NOT LIKE '%\_id' ESCAPE '\' AND p.name NOT LIKE '%\_at' ESCAPE '\'`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	for rows.Next() {
		var column string
		require.NoError(t, rows.Scan(&column))
		assert.Containsf(t, listed, column, "%s has no class: hold it with internal/platform/limits and list it in %s, whose header says how", column, textLimitsFile)
		delete(listed, column)
	}
	require.NoError(t, rows.Err())
	assert.Empty(t, listed, "a listed column is gone")
}

// textProbe is the request that writes a column.
type textProbe struct{ method, path, body string }

// TestTextLimits_AValuePastItsLimitIsRefusedAndOneAtItIsNot sends every column listed as name or text one character or
// byte too many, which a person is told, and then as much as it takes.
func TestTextLimits_AValuePastItsLimitIsRefusedAndOneAtItIsNot(t *testing.T) {
	parallel(t)
	p := newAccessProbe(t)
	f := p.f
	session, err := f.svc.authSvc.CreateSession(t.Context(), uOwner)
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, f.store.Pairing.CreateComputer(t.Context(), pairing.Computer{ID: "computer-1", UserID: uOwner, Name: "Desk", Kind: harness.KindT3Code, ServerURL: "https://example.com", CreatedAt: now, UpdatedAt: now}))
	made := callAPI(t, p.h, http.MethodPost, "/api/automations", session, `{"workspace_id":"workspace-default","name":"Tidy","scopes":["tickets:read"]}`)
	require.Equal(t, http.StatusCreated, made.Code, made.Body.String())
	one := func(query string) string {
		var id string
		require.NoError(t, f.db.QueryRowContext(t.Context(), query).Scan(&id), query)
		return id
	}
	status, kind := one(`SELECT id FROM statuses WHERE project_id = 'project-general' LIMIT 1`), one(`SELECT id FROM ticket_types WHERE project_id = 'project-general' LIMIT 1`)
	play := one(`SELECT id FROM plays WHERE workspace_id = 'workspace-default' AND type = 'ticket' LIMIT 1`)
	automation := one(`SELECT id FROM automations WHERE workspace_id = 'workspace-default' LIMIT 1`)
	soon := "2999-01-01T00:00:00Z"
	project, workspaces, doc, channel := "/api/projects/"+pGeneral, "/api/workspaces/"+wsDefault, "/api/docs/"+f.doc, "/api/chat/conversations/"+f.channel.ID
	probes := map[string][]textProbe{
		"tickets.title":                    {{"POST", "/api/tickets", `{"project_id":"project-general","title":"$long"}`}, {"PATCH", "/api/tickets/" + f.ticket.ID, `{"title":"$long"}`}},
		"tickets.body":                     {{"POST", "/api/tickets", `{"project_id":"project-general","title":"Slow","body":"$long"}`}, {"PATCH", "/api/tickets/" + f.ticket.ID, `{"body":"$long"}`}},
		"docs.title":                       {{"POST", "/api/docs", `{"project_id":"project-general","title":"$long"}`}, {"PUT", doc, `{"title":"$long","body":"Steps"}`}},
		"docs.body":                        {{"POST", "/api/docs", `{"project_id":"project-general","title":"Plan","body":"$long"}`}, {"PUT", doc, `{"title":"Spec","body":"$long"}`}},
		"doc_versions.name":                {{"POST", doc + "/versions", `{"name":"$long"}`}},
		"doc_folders.name":                 {{"POST", "/api/docs/folders", `{"project_id":"project-general","name":"$long"}`}},
		"conversations.name":               {{"POST", "/api/chat/channels", `{"workspace_id":"workspace-default","name":"$long"}`}, {"PATCH", channel, `{"name":"$long"}`}},
		"messages.body":                    {{"POST", channel + "/messages", `{"body":"$long"}`}},
		"scheduled_messages.body":          {{"POST", channel + "/scheduled-messages", `{"body":"$long","send_at":"` + soon + `"}`}},
		"categories.name":                  {{"POST", "/api/categories", `{"project_id":"project-general","name":"$long"}`}},
		"ticket_labels.label":              {{"POST", "/api/tickets/" + f.ticket.ID + "/labels", `{"label":"$long"}`}},
		"label_colors.label":               {{"PUT", "/api/tickets/labels/$long/color", `{"project_id":"project-general","color":"#aabbcc"}`}},
		"projects.name":                    {{"POST", "/api/projects", `{"workspace_id":"workspace-default","name":"$long","prefix":"LNG"}`}, {"PATCH", project, `{"name":"$long"}`}},
		"projects.setup_env_keys":          {{"PUT", project + "/setup", `{"env_keys":["$long"]}`}},
		"project_repos.owner":              {{"POST", project + "/repos", `{"owner":"$long","name":"app"}`}},
		"project_repos.name":               {{"POST", project + "/repos", `{"owner":"acme","name":"$long"}`}},
		"workspaces.name":                  {{"PATCH", workspaces, `{"name":"$long"}`}, {"POST", "/api/workspaces", `{"name":"$long"}`}},
		"workspaces.mention_chip_template": {{"PATCH", workspaces + "/mention-chip-template", `{"mention_chip_template":"$long"}`}},
		"roles.name":                       {{"POST", workspaces + "/roles", `{"name":"$long","actions":[]}`}, {"PATCH", workspaces + "/roles/role-reader", `{"name":"$long","actions":[]}`}},
		"statuses.name":                    {{"POST", "/api/statuses", `{"project_id":"project-general","name":"$long"}`}, {"PATCH", "/api/statuses/" + status, `{"name":"$long","kind":"backlog"}`}},
		"ticket_types.name":                {{"POST", "/api/ticket-types", `{"project_id":"project-general","name":"$long"}`}, {"PATCH", "/api/ticket-types/" + kind, `{"name":"$long"}`}},
		"ticket_types.body_template":       {{"PUT", "/api/ticket-types/" + kind + "/template", `{"body_template":"$long"}`}},
		"stacks.name":                      {{"POST", "/api/stacks", `{"project_id":"project-general","name":"$long","machine":"m1","strategy":"compose"}`}, {"PATCH", "/api/stacks/" + f.stack, `{"project_id":"project-general","name":"$long","machine":"m1","strategy":"run","docker_network":"app"}`}},
		"plays.label":                      {{"POST", workspaces + "/plays", `{"label":"$long","type":"doc"}`}, {"PATCH", workspaces + "/plays/" + play, `{"label":"$long","show_when_stage":"progress"}`}},
		"plays.description":                {{"POST", workspaces + "/plays", `{"label":"Describe","type":"doc","description":"$long"}`}},
		"plays.instructions":               {{"POST", workspaces + "/plays", `{"label":"Instruct","type":"doc","instructions":"$long"}`}},
		"play_trails.custom_instructions":  {{"POST", "/api/plays/" + play + "/run", `{"target_type":"ticket","target_id":"` + f.ticket.ID + `","custom_instructions":"$long"}`}},
		"instance_templates.body":          {{"PUT", "/api/templates/mention_chip", `{"body":"$long"}`}},
		"automations.name":                 {{"POST", "/api/automations", `{"workspace_id":"workspace-default","name":"$long","scopes":["tickets:read"]}`}},
		"automation_versions.message":      {{"POST", "/api/automations/" + automation + "/versions", `{"code":"x","message":"$long"}`}},
		"automation_versions.source":       {{"POST", "/api/automations/" + automation + "/versions", `{"code":"x","source":"$long"}`}},
		"personal_access_tokens.name":      {{"POST", "/api/auth/tokens", `{"name":"$long"}`}},
		"users.display_name":               {{"PUT", "/api/auth/profile", `{"display_name":"$long"}`}},
		"allowlist.login":                  {{"POST", "/api/auth/members", `{"login":"$long"}`}},
		"pairing_computers.name":           {{"PATCH", "/api/pairing/computers/computer-1", `{"name":"$long"}`}},
		"integration_installs.name":        {{"POST", "/api/integrations", `{"name":"$long","trust_tier":"community","scopes":["tickets:read"]}`}},
		"memories.title":                   {{"POST", "/api/memories", `{"project_id":"project-general","title":"$long","body":"Use Go"}`}},
		"memories.body":                    {{"POST", "/api/memories", `{"project_id":"project-general","title":"Style","body":"$long"}`}},
		"ticket_branch_links.branch_name":  {{"POST", "/api/tickets/" + f.ticket.ID + "/branches", `{"owner":"acme","repo":"app","branch":"$long"}`}},
	}
	for column, class := range readTextLimits(t) {
		if class != "name" && class != "text" {
			continue
		}
		if !assert.NotEmptyf(t, probes[column], "%s is listed as %s, and no request here writes it", column, class) {
			continue
		}
		most, told := strings.Repeat("é", limits.NameChars), fmt.Sprintf("at most %d characters; this one has %d", limits.NameChars, limits.NameChars+1)
		if class == "text" {
			// The stored form of a doc is a little longer than what is sent.
			most, told = strings.Repeat("a", limits.TextBytes-1000), "at most 2 MB of text"
		}
		over := most + "é"
		if class == "text" {
			over = strings.Repeat("a", limits.TextBytes+1)
		}
		for _, probe := range probes[column] {
			send := func(value string) (int, string) {
				rec := callAPI(t, p.h, probe.method, strings.ReplaceAll(probe.path, overLong, url.PathEscape(value)), session, strings.ReplaceAll(probe.body, overLong, value))
				return rec.Code, rec.Body.String()
			}
			code, answer := send(over)
			assert.Equalf(t, http.StatusBadRequest, code, "%s through %s %s", column, probe.method, probe.path)
			assert.Containsf(t, answer, told, "%s through %s %s", column, probe.method, probe.path)
			_, answer = send(most)
			assert.NotContainsf(t, answer, "at most", "%s through %s %s, at the limit", column, probe.method, probe.path)
		}
		delete(probes, column)
	}
	assert.Empty(t, probes, "a request writes a column that is not listed as name or text")
}

// TestTextLimits_ARowLongerThanTheLimitKeepsItsOtherFieldsEditable is a row saved before the limit: it is read, moved and
// shortened, and refused only when it grows.
func TestTextLimits_ARowLongerThanTheLimitKeepsItsOtherFieldsEditable(t *testing.T) {
	parallel(t)
	p := newAccessProbe(t)
	long := strings.Repeat("t", limits.NameChars+100)
	_, err := p.f.db.ExecContext(t.Context(), `UPDATE tickets SET title = ? WHERE id = ?`, long, p.f.ticket.ID)
	require.NoError(t, err)
	save := func(fields map[string]string) (int, string) {
		body, err := json.Marshal(fields)
		require.NoError(t, err)
		rec := callAPI(t, p.h, http.MethodPatch, "/api/tickets/"+p.f.ticket.ID, p.tokens[uOwner], string(body))
		return rec.Code, rec.Body.String()
	}
	code, answer := save(map[string]string{"title": long, "body": "What happens"})
	assert.Equal(t, http.StatusOK, code, answer)
	assert.Contains(t, answer, "What happens")
	code, answer = save(map[string]string{"title": long[:limits.NameChars+50]})
	assert.Equal(t, http.StatusOK, code, answer)
	code, _ = save(map[string]string{"title": long})
	assert.Equal(t, http.StatusBadRequest, code, "a longer title than the one it has")
}

// TestTextLimits_ALiveRenameIsSavedThoughItsBodyIsRefused: the browser sends a new title once, with whatever body it holds.
func TestTextLimits_ALiveRenameIsSavedThoughItsBodyIsRefused(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	tooLong := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("a", limits.TextBytes) + `"}]}]}`
	titled, err := f.svc.docsSvc.CommitCollab(as(uOwner), f.doc, "Renamed", tooLong)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.True(t, titled)
	doc, err := f.svc.docsSvc.Get(as(uOwner), f.doc)
	require.NoError(t, err)
	assert.Equal(t, []string{"Renamed", `{"type":"doc","content":[]}`}, []string{doc.Title, doc.Body})

	titled, err = f.svc.ticketsSvc.CommitCollab(as(uOwner), f.ticket.ID, "Renamed", tooLong)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.True(t, titled)
	ticket, err := f.svc.ticketsSvc.Get(as(uOwner), f.ticket.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Renamed", ""}, []string{ticket.Title, ticket.Body})
}

// TestTextLimits_ATicketTakenAsMarkdownCanBeEditedInTheEditor: a checklist is about eleven times longer as the editor saves
// it, so a ticket is held to its limit in that form, and one filed before it was still takes an edit that makes it no longer.
func TestTextLimits_ATicketTakenAsMarkdownCanBeEditedInTheEditor(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	owner := as(uOwner)
	checklist := strings.Repeat("- [ ] step\n", 17_000)
	require.Less(t, len(checklist), limits.TextBytes/10)
	_, err := f.svc.ticketsSvc.Create(owner, pGeneral, "Runbook", checklist, "", "")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "the editor could never save it")

	_, err = f.db.ExecContext(t.Context(), `UPDATE tickets SET body = ? WHERE id = ?`, checklist, f.ticket.ID)
	require.NoError(t, err)
	edited, err := richtext.Normalize(strings.Replace(checklist, "- [ ] step", "- [x] step", 1))
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.CommitCollab(owner, f.ticket.ID, "", edited)
	require.NoError(t, err)
}
