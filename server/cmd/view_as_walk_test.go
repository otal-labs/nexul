package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// plantedView is a view fixture whose viewed member, Reader, holds everything the Owner can give them and has one of
// each thing the app keeps for a person alone, all named PRIVATE.
type plantedView struct {
	viewAsFixture
	play, dm string
}

func newPlantedView(t *testing.T) plantedView {
	t.Helper()
	v := plantedView{viewAsFixture: newViewAsFixture(t)}
	ctx, now := t.Context(), time.Now().Unix()
	withMachineM1(t, v.f, "role-reader")
	reader, err := v.f.store.Roles.Get(ctx, "role-reader")
	require.NoError(t, err)
	reader.Permissions = permissions.SetOf(permissions.AllActions()...)
	require.NoError(t, v.f.store.Roles.Update(ctx, reader))
	require.NoError(t, v.f.db.QueryRowContext(ctx, `SELECT id FROM plays WHERE workspace_id = ? AND type = 'ticket' ORDER BY rowid LIMIT 1`, wsDefault).Scan(&v.play))
	passed := `[{"computer_id":"c-1","name":"PRIVATE laptop","why":"offline","text":"PRIVATE laptop is offline"}]`
	for _, row := range []struct {
		table  string
		values map[string]any
	}{
		{"play_trails", map[string]any{"id": "trail-1", "workspace_id": wsDefault, "play_id": v.play, "play_label": "Fix", "target_type": "ticket", "target_id": v.f.ticket.ID,
			"project_id": pGeneral, "starter_id": uReader, "via": "web", "state": "failed", "started_at": now, "ended_at": now, "passed_over": passed, "computer_id": "c-1", "model": "model-x"}},
		{"play_queue", map[string]any{"id": "queued-1", "workspace_id": wsDefault, "project_id": pGeneral, "target_type": "ticket", "target_id": v.f.ticket.ID, "play_id": v.play,
			"play_label": "Fix", "person_id": uReader, "run_on": "{}", "moment": "manual", "via": "auto", "priority": 1, "status": "queued", "queued_at": now, "not_before": now + 99999, "waiting_on": passed}},
		{"runner_enrollment_codes", map[string]any{"id": "code-1", "code_hash": "h", "name": "PRIVATE laptop", "created_at": now, "expires_at": now + 9999, "owner_user_id": uReader, "computer_id": "c-1", "enrolled_by": uReader}},
		{"booking_pages", map[string]any{"user_id": uReader, "workspace_id": wsDefault, "slug": "reader-page", "enabled": 1, "link": "https://meet.example.com/PRIVATE", "email": "PRIVATE@example.com", "hours": "[]", "timezone": "UTC"}},
		{"email_preferences", map[string]any{"user_id": uReader, "address": "PRIVATE@example.com", "level": "all", "unsubscribe_token": "u-1"}},
		{"scheduled_messages", map[string]any{"id": "later-1", "conversation_id": v.f.channel.ID, "author_id": uReader, "body": "PRIVATE I resign", "starts_at": now + 99999, "send_at": now + 99999, "repeats": "none", "timezone": "UTC"}},
		{"meetings", map[string]any{"id": "meeting-1", "workspace_id": wsDefault, "organiser_id": uReader, "title": "PRIVATE review", "starts_at": now + 9999, "ends_at": now + 12999, "timezone": "UTC"}},
		{"memories", map[string]any{"id": "memory-draft", "workspace_id": wsDefault, "project_id": pGeneral, "title": "PRIVATE draft", "body": "PRIVATE words", "version": 1, "created_by": uReader, "updated_by": uReader}},
		{"memory_versions", map[string]any{"id": "memory-draft-1", "memory_id": "memory-draft", "version": 1, "title": "PRIVATE draft", "body": "PRIVATE words", "author_id": uReader}},
		{"ticket_views", map[string]any{"id": "view-1", "project_id": pGeneral, "owner_id": uReader, "name": "PRIVATE view", "filter": "{}"}},
		{"pairing_computers", map[string]any{"id": "c-1", "user_id": uReader, "name": "PRIVATE laptop", "server_url": "http://PRIVATE:1", "bearer_token": "PRIVATE", "created_at": now, "updated_at": now}},
		{"permission_overwrites", map[string]any{"resource_type": "computer", "resource_id": "c-1", "target": "person", "user_id": uWriter, "allow": `["computers:agents"]`, "deny": "[]"}},
		{"pairing_project_links", map[string]any{"user_id": uReader, "project_id": pGeneral, "provider": "PRIVATE-provider", "model": "PRIVATE-model"}},
		{"pairing_project_checkouts", map[string]any{"user_id": uReader, "project_id": pGeneral, "computer_id": "c-1", "repository": "acme/app", "harness_project_id": "PRIVATE-checkout"}},
		{"pairing_project_computers", map[string]any{"user_id": uReader, "project_id": pGeneral, "computer_id": "c-1"}},
		{"pairing_user_defaults", map[string]any{"user_id": uReader, "provider": "PRIVATE-provider"}},
		{"runner_shell_jobs", map[string]any{"id": "job-own", "requester_id": uReader, "owner_id": uReader, "adapter": "web", "command": "echo PRIVATE", "output": "PRIVATE", "status": "succeeded", "timeout_seconds": 60, "started_at": now, "ended_at": now, "machine_id": "", "computer_id": "c-1"}},
		{"personal_access_tokens", map[string]any{"id": "pat-1", "user_id": uReader, "name": "PRIVATE token", "token_hash": "h1", "prefix": "PRIVATE"}},
		{"user_passkeys", map[string]any{"id": "pk-1", "user_id": uReader, "name": "PRIVATE key", "credential": "{}"}},
		{"tool_approvals", map[string]any{"id": "approval-1", "token_id": "pat-1", "user_id": uReader, "tool": "doc_delete", "arguments": `{"id":"PRIVATE"}`, "status": "pending", "expires_at": now + 9999}},
		{"notifications", map[string]any{"id": "notice-1", "user_id": uReader, "kind": "ticket_mentioned", "subject_type": "ticket", "subject_id": v.f.ticket.ID, "subject_title": "PRIVATE notice", "workspace_id": wsDefault}},
		{"play_cases", map[string]any{"id": "case-1", "play_id": v.play, "project_id": pGeneral, "ticket_id": v.f.ticket.ID, "title": "Login", "check_command": "npm test", "created_by": uOwner}},
		{"play_case_runs", map[string]any{"id": "case-run-1", "case_id": "case-1", "version": 1, "person_id": uReader, "computer": "Laptop", "state": "failed", "exit_code": 1, "output": "PRIVATE output", "ended_at": now}},
		{"project_exports", map[string]any{"id": "export-own", "workspace_id": wsDefault, "project_id": pGeneral, "state": "completed", "created_by": uReader, "expires_at": now + 9999}},
	} {
		seedRow(t, v.f.db, row.table, row.values)
	}
	dm, err := v.f.svc.chatSvc.CreateDM(as(uReader), wsDefault, uReader, []string{uWriter})
	require.NoError(t, err)
	_, err = v.f.svc.chatSvc.PostMessage(as(uReader), dm.ID, uReader, "PRIVATE words in a DM")
	require.NoError(t, err)
	v.dm = dm.ID

	mux := http.NewServeMux()
	mux.HandleFunc("/user/installations", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, `{"total_count":1,"installations":[{"id":10,"account":{"id":7,"login":"PRIVATE-account"}}]}`) //nolint:errcheck // the test reads what arrived
	})
	mux.HandleFunc("/user/installations/10/repositories", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, `{"total_count":1,"repositories":[`+repoJSONFixture("reader", "PRIVATE-side-project", "main")+`]}`) //nolint:errcheck // the test reads what arrived
	})
	github := httptest.NewServer(mux)
	t.Cleanup(github.Close)
	require.NoError(t, v.f.store.ConnectorAppConfig.SetAppConfig(ctx, connectors.AppConfig{ConnectorID: "github", AppSlug: "app"}))
	v.f.store.ConnectorAppConfig.StubAPI = github.URL
	require.NoError(t, v.f.store.GitHubUserLinks.SaveGitHubLink(ctx, auth.GitHubLink{UserID: uReader, AccessToken: "ghu_x", ConnectedAt: time.Now()}))
	return v
}

// seedRow inserts values into table, filling every other required column with an empty value of its type, and a time with now.
func seedRow(t *testing.T, db *sql.DB, table string, values map[string]any) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT name, type FROM pragma_table_info(?) WHERE "notnull" = 1 AND dflt_value IS NULL AND pk = 0`, table)
	require.NoError(t, err)
	values = maps.Clone(values)
	for rows.Next() {
		var name, typ string
		require.NoError(t, rows.Scan(&name, &typ))
		if _, set := values[name]; set {
			continue
		}
		values[name] = ""
		if typ == "INTEGER" {
			values[name] = 1
		}
		// A row of 1970 is one the sweeps that delete by age take away under a slow test.
		if strings.HasSuffix(name, "_at") {
			values[name] = time.Now().Unix()
		}
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	columns := slices.Sorted(maps.Keys(values))
	args := make([]any, len(columns))
	for i, c := range columns {
		args[i] = values[c]
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO `+table+` (`+strings.Join(columns, ", ")+`) VALUES (?`+strings.Repeat(", ?", len(columns)-1)+`)`, args...)
	require.NoError(t, err, table)
}

// TestViewAs_WhatOnlyItsOwnerIsToldIsNotShown: each read tells the person something its own rule tells nobody else, and a
// view of them, whose id is theirs, is not them.
func TestViewAs_WhatOnlyItsOwnerIsToldIsNotShown(t *testing.T) {
	t.Parallel()
	v := newPlantedView(t)
	for name, path := range map[string]string{
		"their GitHub repositories":          "/api/repositories?workspace_id=" + wsDefault,
		"their GitHub accounts":              "/api/repositories/installations",
		"computers a target's runs passed":   "/api/plays/runs?target_type=ticket&target_id=" + v.f.ticket.ID,
		"computers one run passed":           "/api/plays/runs/trail-1",
		"computers a play's runs passed":     "/api/plays/runs?play_id=" + v.play,
		"computers a queued run waits on":    "/api/plays/queued?play_id=" + v.play,
		"unused codes of their computers":    "/api/runners/enrollments",
		"their saved ticket views":           "/api/ticket-views?project_id=" + pGeneral,
		"messages they have not sent":        "/api/chat/conversations/" + v.f.channel.ID + "/scheduled-messages",
		"their booking page's link and mail": "/api/booking-page",
		"where their missed mail goes":       "/api/email/preference",
		"their meetings":                     "/api/meetings/meeting-1",
		"a memory they have not published":   "/api/memories/memory-draft",
		"their computers":                    "/api/pairing/computers",
		"what a case's check printed there":  "/api/plays/cases/case-1",
		"a command they ran on one":          "/api/pairing/commands/job-own",
		"their tokens":                       "/api/auth/tokens",
		"what waits on their approval":       "/api/auth/approvals",
		"their inbox":                        "/api/notifications?workspace_id=" + wsDefault,
		"a direct message":                   "/api/chat/conversations/" + v.dm + "/messages",
	} {
		own, viewed := v.do(t, uReader, http.MethodGet, path, ""), v.do(t, uOwner, http.MethodGet, path, "", asMember(uReader)...)
		assert.Contains(t, own.Body.String(), "PRIVATE", "%s: planted, answered %d", name, own.Code)
		assert.NotContains(t, viewed.Body.String(), "PRIVATE", name)
	}
}

// TestViewAs_AnExportsDownloadIsItsCreatorsAlone: a view is refused the download, so it is not offered one.
func TestViewAs_AnExportsDownloadIsItsCreatorsAlone(t *testing.T) {
	t.Parallel()
	v := newPlantedView(t)
	for _, path := range []string{"/api/exports/export-own", "/api/exports?workspace_id=" + wsDefault} {
		own, viewed := v.do(t, uReader, http.MethodGet, path, ""), v.do(t, uOwner, http.MethodGet, path, "", asMember(uReader)...)
		assert.Contains(t, own.Body.String(), "/export-own/download", path)
		assert.Contains(t, viewed.Body.String(), "export-own", path)
		assert.NotContains(t, viewed.Body.String(), "/download", path)
	}
}

// TestViewAs_SomeoneWhoNeverSignedInOpensTheApp: the web sends whoever /api/auth/me asks for the first-login wizard to
// it, and a view, which saves nothing, could never leave it.
func TestViewAs_SomeoneWhoNeverSignedInOpensTheApp(t *testing.T) {
	t.Parallel()
	v := newViewAsFixture(t)
	needsWizard := func(rec *httptest.ResponseRecorder) bool {
		return decodeBody[auth.OnboardingStatus](t, rec).NeedsFirstLoginWizard
	}
	assert.True(t, needsWizard(v.do(t, uReader, http.MethodGet, "/api/auth/me", "")), "they have not finished it")
	assert.False(t, needsWizard(v.do(t, uOwner, http.MethodGet, "/api/auth/me", "", asMember(uReader)...)))
}

// seedForWalk adds one of each thing a read names by id, so the walk below answers 200 where it can.
func (v plantedView) seedForWalk(t *testing.T) {
	t.Helper()
	now := time.Now().Unix()
	goal, err := v.f.svc.ticketsSvc.Create(as(uOwner), pGeneral, "Checkout", "", "", "")
	require.NoError(t, err)
	for _, row := range []struct {
		table  string
		values map[string]any
	}{
		{"releases", map[string]any{"id": "release-1", "project_id": pGeneral, "name": "v1"}},
		{"memories", map[string]any{"id": "memory-1", "workspace_id": wsDefault, "project_id": pGeneral, "title": "Tests", "body": "Run them.", "version": 1, "published_version": 1, "published_title": "Tests", "published_body": "Run them.", "published_by": uOwner, "published_at": now}},
		{"memory_versions", map[string]any{"id": "memory-version-1", "memory_id": "memory-1", "version": 1, "title": "Tests", "body": "Run them."}},
		{"attachments", map[string]any{"id": "file-1", "ticket_id": v.f.ticket.ID, "name": "notes.txt", "content_type": "text/plain", "size": 2, "data": []byte("hi")}},
		{"visual_pages", map[string]any{"project_id": pGeneral, "path": "/", "position": 0}},
		{"visual_pictures", map[string]any{"id": "picture-1", "project_id": pGeneral, "pixels": "hash-1", "width": 1, "height": 1, "size": 2, "data": []byte("hi")}},
		{"visual_shots", map[string]any{"ticket_id": v.f.ticket.ID, "project_id": pGeneral, "path": "/", "width": 1024, "picture_id": "picture-1", "author": uOwner}},
		{"automations", map[string]any{"id": "automation-1", "workspace_id": wsDefault, "name": "Nightly", "kind": "custom", "created_by": uOwner, "token_hash": "h-1"}},
		{"automation_versions", map[string]any{"id": "automation-version-1", "automation_id": "automation-1", "sequence": 1, "code": "export {}", "status": "active"}},
		{"automation_runs", map[string]any{"id": "run-1", "automation_id": "automation-1", "event_topic": "ticket.created", "event_id": "event-1", "outcome": "success", "started_at": now, "finished_at": now}},
		{"categories", map[string]any{"id": "category-1", "project_id": pGeneral, "name": "Checkout"}},
		{"dns_gateways", map[string]any{"id": "gateway-1", "kind": "traefik", "docker_network": "web"}},
		{"dns_exposures", map[string]any{"id": "exposure-1", "gateway_id": "gateway-1", "hostname": "shop.example.com", "service": "web", "port": 80}},
		{"dns_tunnels", map[string]any{"id": "tunnel-1", "name": "edge"}},
		{"integration_installs", map[string]any{"id": "install-1", "name": "ci", "trust_tier": "community", "webhook_url": "https://example.com/hook", "scopes": "[]", "created_by": uOwner}},
		{"runner_shell_jobs", map[string]any{"id": "job-1", "requester_id": uOwner, "adapter": "web", "command": "uptime", "status": "succeeded", "timeout_seconds": 60, "started_at": now, "ended_at": now, "machine_id": machineM1, "computer_id": "", "owner_id": ""}},
		{"project_exports", map[string]any{"id": "export-1", "workspace_id": wsDefault, "project_id": pGeneral, "state": "queued", "created_by": uOwner}},
		{"dns_service_hostnames", map[string]any{"service": "web", "hostname": "web.example.com", "zone": "example.com", "type": "CNAME"}},
		{"auto_plays", map[string]any{"id": "auto-1", "workspace_id": wsDefault, "play_id": v.play, "created_by": uOwner, "run_as": uOwner}},
		{"auto_play_sweeps", map[string]any{"id": "sweep-1", "workspace_id": wsDefault, "auto_play_id": "auto-1", "play_id": v.play, "play_label": "Fix", "fired_at": now, "finished_at": now, "counts": "{}"}},
		{"service_outages", map[string]any{"id": "outage-1", "stack_id": v.f.stack, "service": "web", "container": "web-1", "started_at": now, "page_count": 99}}, // no pages left, or a walk of over a minute meets one
		{"stack_job_runs", map[string]any{"id": "job-run-1", "stack_id": v.f.stack, "job_id": "stack-job-1", "job_name": "Nightly", "service": "web", "status": "succeeded", "started_at": now, "ended_at": now}},
		{"stack_databases", map[string]any{"stack_id": v.f.stack, "engine": "postgres", "service": "web", "keep": 7, "updated_at": now}},
		{"on_call_rotations", map[string]any{"project_id": pGeneral, "role_id": "role-reader"}},
		// The ticket with the viewed person's own runs is a piece of this goal, whose answer names them.
		{"call_transcripts", map[string]any{"id": "transcript-1", "conversation_id": v.f.channel.ID, "room_sid": "RM_1", "sent_to": "speech.example.com", "started_by": uOwner, "started_at": now, "ended_at": now, "ready_at": now}},
		{"goal_runs", map[string]any{"goal_id": goal.ID, "play_id": v.play, "max_parallel": 2, "approved_by": uOwner}},
		{"ticket_links", map[string]any{"ticket_id": v.f.ticket.ID, "target_id": goal.ID, "kind": "parent"}},
	} {
		seedRow(t, v.f.db, row.table, row.values)
	}
	_, err = v.f.svc.botwebhookSvc.Create(as(uOwner), v.f.channel.ID, "CI", pngAvatar)
	require.NoError(t, err)
}

// walkPath is path with a real id in each placeholder, where the fixture has such a thing, and what else its read asks for.
func (v plantedView) walkPath(t *testing.T, path string) string {
	t.Helper()
	first := func(query string) string {
		var id string
		require.NoError(t, v.f.db.QueryRowContext(t.Context(), query).Scan(&id))
		return id
	}
	query := "?workspace_id=" + wsDefault + "&workspace=" + wsDefault + "&project_id=" + pGeneral + "&refresh=1&q=PRIVATE&target_type=ticket&target_id=" + v.f.ticket.ID +
		"&ticket_id=" + v.f.ticket.ID + "&doc_id=" + v.f.doc + "&type=ticket&resource_type=project&resource_id=" + pGeneral + "&user_id=" + uReader + "&play=" + v.play
	extra := map[string]string{
		"/api/plays/runs": "&play_id=" + v.play, "/api/plays/queued": "&play_id=" + v.play, "/api/plays/cases": "&play_id=" + v.play,
		"/api/transcripts": "&conversation_id=" + v.f.channel.ID, "/api/tickets/due": "&from=2026-12-01&to=2026-12-31", "/api/tickets/lanes": "&lane=needs_you", "/api/repos/{owner}/{repo}/change-context": "&pr=7",
		"/api/workspaces/{workspaceID}/meetings": "&from=2026-12-01T00:00:00Z&to=2026-12-31T00:00:00Z", "/api/projects/{id}/ci-tests": "&repository=acme/app&branch=main&suite=unit&name=TestA",
		"/api/workspaces/{workspaceID}/on-call": "&from=" + time.Now().UTC().Format(time.RFC3339) + "&to=" + time.Now().UTC().AddDate(0, 0, 21).Format(time.RFC3339),
		"/api/plays/sweeps":                     "&play_id=" + v.play, "/api/plays/latest-choices": "&play_id=" + v.play, "/api/templates/{kind}": "&key=task", "/api/automations/{id}/versions/diff": "&from=1&to=1",
	}[path]
	bot := first(`SELECT id FROM botwebhooks LIMIT 1`)
	ids := map[string]string{
		"/api/tickets/{id}": v.f.ticket.ID, "/api/docs/{id}": v.f.doc, "/api/stacks/{id}": v.f.stack, "/api/deploys/{id}": v.f.deploy, "/api/projects/{id}": pGeneral,
		"/api/chat/conversations/{id}": v.f.channel.ID, "/api/call-notes/{conversationID}": v.f.channel.ID, "/api/transcripts/{id}": "transcript-1", "/api/conversations/{id}": v.f.channel.ID, "/api/plays/{id}": v.play, "/api/reviews/{id}": v.f.review, "/api/connectors/{id}": "github",
		"/api/chat/docs/{docID}": v.f.doc, "/api/chat/tickets/{ticketID}": v.f.ticket.ID, "/api/releases/{id}": "release-1", "/api/memories/{id}": "memory-1", "/api/attachments/{id}": "file-1", "/api/visual/pictures/{id}": "picture-1",
		"/api/automations/{id}": "automation-1", "/api/categories/{id}": "category-1", "/api/dns/exposures/{exposureID}": "exposure-1", "/api/dns/gateways/{gatewayID}": "gateway-1",
		"/api/dns/tunnels/{tunnelID}": "tunnel-1", "/api/integrations/{id}": "install-1", "/api/runners/commands/{jobID}": "job-1",
		"/api/machines/{id}": machineM1, "/api/meetings/{id}": "meeting-1", "/api/exports/{id}": "export-1", "/api/dns/service-hostnames/{service}": "web", "/api/plays/sweeps/{sweepID}": "sweep-1", "/api/plays/cases/{caseID}": "case-1", "/api/botwebhooks/{id}": bot, "/api/booking-pages/{slug}": "reader-page", "/api/templates/{kind}": "ticket_body",
		"/api/statuses/{id}": "statuses", "/api/ticket-types/{id}": "ticket_types", "/api/plays/goals/{goalID}": first(`SELECT goal_id FROM goal_runs LIMIT 1`),
	}
	for prefix, id := range ids {
		if path != prefix && !strings.HasPrefix(path, prefix+"/") {
			continue
		}
		if id == "statuses" || id == "ticket_types" {
			id = first(`SELECT id FROM ` + id + ` WHERE project_id = 'project-general' LIMIT 1`)
		}
		path = prefix[:strings.Index(prefix, "{")] + id + path[len(prefix):]
		break
	}
	path = strings.NewReplacer("{workspaceID}", wsDefault, "{projectID}", pGeneral, "{playID}", v.play, "{userID}", uReader, "{trailID}", "trail-1", "{roleID}", "role-reader", "{runID}", "run-1", "{run_id}", "job-run-1",
		"{versionID}", "automation-version-1", "{episode_id}", "outage-1", "{owner}", "acme", "{repo}", "app",
		"{number}", "7", "{version}", "1", "{n}", "1", "{name}", "web").Replace(path)
	for strings.Contains(path, "{") {
		path = path[:strings.Index(path, "{")] + "unknown" + path[strings.Index(path, "}")+1:]
	}
	if path == "/api/attachments" {
		return path + "?ticket_id=" + v.f.ticket.ID
	}
	return path + query + extra
}

// rowsByTable is every table's rows as text, to tell which one a request wrote.
func rowsByTable(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	rows, err := db.QueryContext(t.Context(), `SELECT m.name, group_concat('quote("' || p.name || '")', ' || ''|'' || ') FROM sqlite_master m JOIN pragma_table_info(m.name) p WHERE m.type = 'table' AND m.name NOT LIKE '%_fts%' GROUP BY m.name`)
	require.NoError(t, err)
	queries := map[string]string{}
	for rows.Next() {
		var table, columns string
		require.NoError(t, rows.Scan(&table, &columns))
		queries[table] = `SELECT coalesce(group_concat(row, char(10)), '') FROM (SELECT ` + columns + ` AS row FROM "` + table + `")`
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	for table, query := range queries {
		var all string
		require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&all), table)
		out[table] = all
	}
	return out
}

// TestViewAs_NoRequestWritesOrShowsAPrivateThing sends every request the API has in a view of someone with a private
// thing of each kind: none writes a row, and no answer holds one. A read the walk cannot make answer 200 is listed in
// unwalked with why, so a new route either answers here or says there why nobody looked at what it answers in a view.
func TestViewAs_NoRequestWritesOrShowsAPrivateThing(t *testing.T) {
	t.Parallel()
	v := newPlantedView(t)
	v.seedForWalk(t)
	var doc struct {
		Paths map[string]map[string]json.RawMessage
	}
	require.NoError(t, json.Unmarshal(v.do(t, uOwner, http.MethodGet, "/openapi.json", "").Body.Bytes(), &doc))

	commits := v.f.store.Commits()
	waitForQuiet(commits)
	before, reads, missed := rowsByTable(t, v.f.db), 0, map[string]int{}
	sweepByAge(t, v.f.svc)
	assert.Equal(t, before, rowsByTable(t, v.f.db), "nothing planted is old enough for a sweep, which a slow walk meets")
	for _, path := range slices.Sorted(maps.Keys(doc.Paths)) {
		for method := range doc.Paths[path] {
			method = strings.ToUpper(method)
			if _, outside := asksOutside[path]; outside && method == http.MethodGet {
				continue
			}
			committed := commits.Next()
			rec := v.do(t, uOwner, method, v.walkPath(t, path), `{}`, asMember(uReader)...)
			body := strings.ReplaceAll(rec.Body.String(), "q=PRIVATE", "")
			assert.NotContains(t, body, "PRIVATE", "%s %s shows it in a view", method, path)
			if method == http.MethodGet {
				reads++
				if rec.Code/100 != 2 {
					missed[path] = rec.Code
				}
			}
			select {
			case <-committed:
				after := rowsByTable(t, v.f.db)
				for table := range after {
					assert.Equal(t, before[table], after[table], "%s %s wrote %s in a view (%d)", method, path, table, rec.Code)
				}
				before = after
			default:
			}
		}
	}
	for _, path := range []string{
		"/api/permissions?resource_type=computer&resource_id=c-1", "/api/permissions/explain?resource_type=computer&resource_id=c-1&user_id=" + uReader,
		"/api/permissions/explain?resource_type=computer&resource_id=c-1&user_id=" + uWriter, "/api/pairing/commands/job-own", "/api/exports/export-own",
		"/api/chat/conversations/" + v.dm + "/messages", "/api/conversations/" + v.dm + "/botwebhooks", "/api/search?workspace_id=" + wsDefault + "&q=words",
		"/api/mentions/search?workspace_id=" + wsDefault + "&q=laptop", "/api/memories/memory-draft/history", "/api/memories/memory-draft/versions/1",
	} {
		assert.NotContains(t, v.do(t, uOwner, http.MethodGet, path, "", asMember(uReader)...).Body.String(), "PRIVATE", path)
	}
	t.Logf("%d of %d reads answered 200", reads-len(missed), reads)
	checkUnwalked(t, missed)
}

// sweepByAge runs the server's sweeps that delete rows past their age, which its loops start a minute or an hour in.
func sweepByAge(t *testing.T, svc *coreServices) {
	t.Helper()
	_, _, err := svc.notifSvc.CleanupExpired(t.Context())
	require.NoError(t, err)
	_, err = svc.notifSvc.CleanupDestinationSends(t.Context())
	require.NoError(t, err)
	_, err = svc.automationRunsSvc.Cleanup(t.Context(), 30*24*time.Hour)
	require.NoError(t, err)
	_, err = svc.pairingSvc.PurgeShellOutput(t.Context())
	require.NoError(t, err)
	_, err = svc.integrationsSvc.PurgeEvents(t.Context())
	require.NoError(t, err)
}

// waitForQuiet returns once start-up work has stopped committing, so from then on only a request does.
func waitForQuiet(commits *wake.Broadcast) {
	for {
		select {
		case <-commits.Next():
		case <-time.After(time.Second):
			return
		}
	}
}

// checkUnwalked holds unwalked to exactly the reads that did not answer, but for the routes a view refuses as personal.
func checkUnwalked(t *testing.T, missed map[string]int) {
	t.Helper()
	for path, code := range missed {
		if _, listed := unwalked[path]; !listed && !routed(viewAsPersonal, httptest.NewRequest(http.MethodGet, path, nil)) {
			t.Errorf("GET %s answers %d in the walk: seed what it needs, or list it in unwalked with why", path, code)
		}
	}
	for path := range unwalked {
		if _, still := missed[path]; !still {
			t.Errorf("unwalked lists %s, which answers 200 now or is gone: delete it", path)
		}
	}
}

// asksOutside is every read that goes to the internet, with whom it asks: a test never does.
var asksOutside = map[string]string{
	"/api/auth/members/lookup":    "GitHub, for accounts by name",
	"/api/instance/upgrade":       "GitHub, for the newest release",
	"/api/runners/latest-version": "GitHub, for the newest release",
	"/api/setup/public-address":   "a public resolver, for the server's own address",
}

// unwalked is every read the walk gets no answer from, with why; the routes a view refuses as personal are left out.
var unwalked = map[string]string{
	"/api/projects/{id}/new-services/accounts":               "refused in a view: it reads the person's own GitHub",
	"/api/projects/{id}/new-services/{new_service_id}":       "not found in a view: it is its person's alone",
	"/api/stacks/{id}/database/connection":                   "refused in a view: it holds the database's password",
	"/api/projects/{id}/stack-sync/plan":                     "the project compares no file, and one is read with a token the git host here does not know; TestStackSync asks it",
	"/api/attachments/{id}/trace":                            "needs a Playwright trace; a file's own read is walked",
	"/api/automation-hosts/self/assignments":                 "takes an automations host's credential, never a session",
	"/api/automation-hosts/self/workspace":                   "takes an automations host's credential, never a session",
	"/api/botwebhooks/media":                                 "proxies a picture a message links to",
	"/api/branding/logo":                                     "public, and no logo is set",
	"/api/calendar-feed":                                     "refused in a view: only its owner's own device reads it",
	"/api/calendar-feeds/{file}":                             "public: the secret in the path is the credential",
	"/api/dns/resolve":                                       "looks a name up in public DNS",
	"/api/dns/tunnels/{tunnelID}/status":                     "asks Cloudflare, which is not connected",
	"/api/dns/zones":                                         "asks Cloudflare, which is not connected",
	"/api/dns/zones/{zoneID}/records":                        "asks Cloudflare, which is not connected",
	"/api/dns/zones/{zoneID}/records/{recordID}/propagation": "asks Cloudflare, which is not connected",
	"/api/exports/{id}/download":                             "refused in a view: only a person's own device downloads",
	"/api/imports":                                           "the workspace Owner's alone, and an Owner cannot be viewed",
	"/api/imports/{id}":                                      "the workspace Owner's alone, and an Owner cannot be viewed",
	"/api/instance/logs":                                     "needs a log store",
	"/api/instance/speech-service":                           "the Owner's alone, and an Owner cannot be viewed",
	"/api/instance/private-network-targets":                  "the Owner's alone, and an Owner cannot be viewed",
	"/api/instance/search-index":                             "the Owner's alone, and an Owner cannot be viewed",
	"/api/meetings/{id}":                                     "refused in a view: a meeting is its people's",
	"/api/notification-destinations/{id}/deliveries":         "needs a destination with a sealed address; the workspace's own list is walked",
	"/api/people/{userID}/avatar":                            "nobody in the fixture uploaded a picture",
	"/api/projects/{id}/ci-tests":                            "needs a failing test's reports",
	"/api/repos/{owner}/{repo}":                              "asks GitHub as the connected account, which is not connected",
	"/api/repos/{owner}/{repo}/change-context":               "asks GitHub as the connected account, which is not connected",
	"/api/repos/{owner}/{repo}/prs":                          "asks GitHub as the connected account, which is not connected",
	"/api/repos/{owner}/{repo}/prs/{number}":                 "asks GitHub as the connected account, which is not connected",
	"/api/repos/{owner}/{repo}/prs/{number}/diff":            "asks GitHub as the connected account, which is not connected",
	"/api/runners/computer-steps/{token}":                    "public: the token in the path is the credential",
	"/api/runners/download/{target}":                         "takes a runner's credential, never a session",
	"/api/runners/streams/{id}":                              "takes a runner's credential, never a session",
	"/api/stacks/{id}/services/{name}/logs":                  "streams from a connected runner",
	"/api/workspaces/archived":                               "refused in a view: it names other workspaces",
}
