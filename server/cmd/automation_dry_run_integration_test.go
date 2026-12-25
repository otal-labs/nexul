package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// dryRunCast is carol's switched-off automation, which may read tickets, on an enrolled host this test plays. Carol holds
// every permission and sees the Storefront project, not Acquisition; each has one ticket.
type dryRunCast struct {
	privacyCast
	automation, version, host   string
	storeEvent, hiddenEvent     string
	storeTicket, hiddenTicketID string
}

func newDryRunCast(t *testing.T) dryRunCast {
	t.Helper()
	c, _ := newPrivacyCast(t)
	d := dryRunCast{privacyCast: c}
	ticketIn := func(name, prefix, title string) (project, id string) {
		project = toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"`+name+`","prefix":"`+prefix+`"}`)["id"].(string)
		return project, toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+project+`","title":"`+title+`"}`)["id"].(string)
	}
	_, d.hiddenTicketID = ticketIn("Acquisition", "ACQ", "Buy Globex")
	open, storeTicket := ticketIn("Storefront", "STO", "Fix the cart")
	d.storeTicket = storeTicket
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+open+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	eventOf := func(ticketID string) (id string) {
		require.NoError(t, c.db.QueryRow(`SELECT id FROM outbox WHERE topic = 'ticket.created' AND CAST(payload AS TEXT) LIKE ?`, "%"+ticketID+"%").Scan(&id))
		return id
	}
	d.hiddenEvent, d.storeEvent = eventOf(d.hiddenTicketID), eventOf(d.storeTicket)

	made, _, err := c.svc.automationsSvc.Create(as("u-carol"), "u-carol", "workspace-default", "Nightly", []string{"tickets:read"})
	require.NoError(t, err)
	d.automation = made.ID
	v, err := c.svc.automationVersionsSvc.Push(as("u-carol"), "u-carol", made.ID, `automation.on("ticket.created", async () => true)`, "", "")
	require.NoError(t, err)
	d.version = v.ID
	require.NoError(t, c.svc.automationSecretsSvc.Set(as("u-carol"), "u-carol", "workspace-default", "API_KEY", "hunter2-and-more"))

	_, err = c.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	enrollment, err := c.svc.automationHostsSvc.CreateEnrollment(as("u-bob"), automations.InstanceHostName, "")
	require.NoError(t, err)
	enrolled, err := c.svc.automationHostsSvc.Enroll(t.Context(), automations.HostEnrollRequest{Code: enrollment.Code, Name: automations.InstanceHostName, Machine: "edge-box"})
	require.NoError(t, err)
	d.host = enrolled.Credential
	return d
}

// press sends a dry run as token and returns its answer once it comes.
func (d dryRunCast) press(t *testing.T, token, body string) <-chan *httptest.ResponseRecorder {
	t.Helper()
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		answer <- callAPI(t, d.h, http.MethodPost, "/api/automations/"+d.automation+"/dry-run", token, body)
	}()
	return answer
}

// fetch polls as the host until it is handed a dry run.
func (d dryRunCast) fetch(t *testing.T) automations.DryRunJob {
	t.Helper()
	var job automations.DryRunJob
	require.Eventually(t, func() bool {
		rec := callAPI(t, d.h, http.MethodGet, "/api/automation-hosts/self/assignments?version=v1&dry_runs=1", d.host, "")
		jobs := decodeBody[automations.Assignments](t, rec).DryRuns
		if len(jobs) == 0 {
			return false
		}
		job = jobs[0]
		return true
	}, loopWait, 5*time.Millisecond)
	return job
}

func (d dryRunCast) report(t *testing.T, id, body string) int {
	t.Helper()
	return callAPI(t, d.h, http.MethodPost, "/api/automation-hosts/self/dry-runs/"+id, d.host, body).Code
}

// rowCounts is every table's rows but the audit log's: a person pressed the button, and that is recorded.
func (d dryRunCast) rowCounts(t *testing.T) map[string]int {
	t.Helper()
	rows, err := d.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%_fts%' AND name NOT LIKE 'audit%'
		AND name <> 'processed_events'`) // the server's own loops go on handling what was there before
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables = append(tables, name)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	out := map[string]int{}
	for _, name := range tables {
		var n int
		require.NoError(t, d.db.QueryRow(`SELECT COUNT(*) FROM "`+name+`"`).Scan(&n))
		out[name] = n
	}
	return out
}

// TestAutomationDryRun_ItsTokenOnlyReadsAndNothingIsKept runs a switched-off automation's unmerged version through the real
// router: the host is handed no secret's value, the token reads as the automation, is refused every write and dies with
// the answer, and no table but the audit log gains or loses a row.
func TestAutomationDryRun_ItsTokenOnlyReadsAndNothingIsKept(t *testing.T) {
	t.Parallel()
	d := newDryRunCast(t)
	d.settle(t) // the setup's own events write more rows as they are handled
	before := d.rowCounts(t)
	answer := d.press(t, d.everyBits, `{"event_id":"`+d.storeEvent+`","version_id":"`+d.version+`"}`)
	job := d.fetch(t)

	raw, err := json.Marshal(job)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hunter2")
	assert.Equal(t, []string{"API_KEY"}, job.SecretNames)
	assert.Contains(t, string(job.Payload), "Fix the cart")
	assert.Equal(t, "workspace-default", job.WorkspaceID, "the host checks its own token against it")

	as := func(method, path string) int { return callAPI(t, d.h, method, path, job.Token, `{}`).Code }
	assert.Equal(t, http.StatusOK, as(http.MethodGet, "/api/tickets/"+d.storeTicket))
	assert.Equal(t, http.StatusNotFound, as(http.MethodGet, "/api/tickets/"+d.hiddenTicketID), "it reads as its creator")
	assert.Equal(t, http.StatusForbidden, as(http.MethodGet, "/api/docs"), "a scope it lacks")
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, "OPTIONS", "PROPFIND"} {
		rec := callAPI(t, d.h, method, "/api/tickets/"+d.storeTicket, job.Token, `{}`)
		assert.Equal(t, http.StatusForbidden, rec.Code, method)
		assert.Contains(t, rec.Body.String(), "dry_run_reads_only", method)
	}
	assert.Equal(t, http.StatusUnauthorized, as(http.MethodGet, "/ws/automations?token="+job.Token), "it dials nothing in")
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, as(http.MethodPost, "/mcp"))

	assert.Equal(t, http.StatusNoContent, d.report(t, job.ID, `{"outcome":"success","returned":"true","duration_ms":12,"logs":"token `+job.Token+`","calls":[
		{"kind":"api","method":"GET","target":"/api/tickets/1","status":200,"made_up":false},
		{"kind":"api","method":"PATCH","target":"/api/tickets/1/status","body":"{}","status":200,"made_up":true},
		{"kind":"web","method":"POST","target":"https://hooks.example.com/x","status":200,"made_up":true}]}`))
	rec := <-answer
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := decodeBody[automations.DryRun](t, rec)
	assert.Equal(t, d.version, out.Version.ID)
	assert.Equal(t, "ticket.created", out.Event.Topic)
	assert.NotContains(t, rec.Body.String(), job.Token)
	assert.Equal(t, automations.DryRunWarning, out.Warning)
	marked := []bool{}
	for _, call := range out.Calls {
		marked = append(marked, call.OutOfScope)
	}
	assert.Equal(t, []bool{false, true, false}, marked, "a write its scopes refuse is marked")

	assert.Equal(t, http.StatusUnauthorized, as(http.MethodGet, "/api/tickets/"+d.storeTicket), "the token ends with the answer")
	assert.Equal(t, http.StatusNotFound, d.report(t, job.ID, `{"outcome":"success"}`))
	assert.Equal(t, before, d.rowCounts(t))
	var action string
	require.NoError(t, d.db.QueryRow(`SELECT action FROM audit_log WHERE action LIKE '%/dry-run%'`).Scan(&action))
	assert.Equal(t, "POST /api/automations/"+d.automation+"/dry-run ran version "+d.version+" (code sha256 "+crypto.Digest(job.Code)+")", action)
	a, err := d.store.Automations.Get(t.Context(), d.automation)
	require.NoError(t, err)
	assert.False(t, a.Enabled)
}

// TestAutomationDryRun_OffersAndTakesOnlyEventsItsCallerReads: an automation nobody made hears its whole workspace, so what
// carol may dry run it on is held to what she reads herself.
func TestAutomationDryRun_OffersAndTakesOnlyEventsItsCallerReads(t *testing.T) {
	t.Parallel()
	d := newDryRunCast(t)
	_, err := d.db.Exec(`UPDATE automations SET created_by = '' WHERE id = ?`, d.automation)
	require.NoError(t, err)

	rec := callAPI(t, d.h, http.MethodGet, "/api/automations/"+d.automation+"/dry-run/events", d.everyBits, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	events := decodeBody[automations.DryRunEvents](t, rec)
	assert.Equal(t, []string{"ticket.created"}, events.Topics)
	require.Len(t, events.Events, 1)
	assert.Equal(t, d.storeEvent, events.Events[0].ID)
	assert.Equal(t, "Fix the cart", strings.TrimPrefix(events.Events[0].Subject, "STO-1 "))

	assert.Equal(t, http.StatusNotFound, (<-d.press(t, d.everyBits, `{"event_id":"`+d.hiddenEvent+`","version_id":"`+d.version+`"}`)).Code)
}

// TestAutomationDryRun_Refused covers who and what may not dry run, before any host hears of it.
func TestAutomationDryRun_Refused(t *testing.T) {
	t.Parallel()
	d := newDryRunCast(t)
	version := `"version_id":"` + d.version + `"`
	sample := `{"topic":"ticket.created",` + version + `}`
	for _, tc := range []struct {
		name, token, body, change string
		want                      int
	}{
		{name: "without permission to edit it", token: d.alice, body: sample, want: http.StatusForbidden},
		{name: "naming no event", token: d.everyBits, body: `{` + version + `}`, want: http.StatusBadRequest},
		{name: "naming two", token: d.everyBits, body: `{"topic":"ticket.created","event_id":"e",` + version + `}`, want: http.StatusBadRequest},
		{name: "on a topic there is none of", token: d.everyBits, body: `{"topic":"ticket.vanished",` + version + `}`, want: http.StatusBadRequest},
		{name: "a version of another automation", token: d.everyBits, body: `{"topic":"ticket.created","version_id":"v-other"}`, want: http.StatusNotFound},
		{name: "unmerged code nobody named", token: d.everyBits, body: `{"topic":"ticket.created"}`, want: http.StatusConflict},
		{name: "a revoked token", token: d.everyBits, body: sample, change: `UPDATE automations SET token_revoked_at = 1`, want: http.StatusConflict},
		{name: "a host that is away", token: d.everyBits, body: sample, change: `UPDATE automations SET token_revoked_at = NULL; UPDATE automation_hosts SET last_seen = 1`, want: http.StatusConflict},
	} {
		if tc.change != "" {
			_, err := d.db.Exec(tc.change)
			require.NoError(t, err, tc.name)
		}
		rec := <-d.press(t, tc.token, tc.body)
		assert.Equal(t, tc.want, rec.Code, "%s: %s", tc.name, rec.Body.String())
	}
}

// TestStore_ARequestThatOnlyReadsIsRefusedEveryWrite: a GET route that writes on the way changes nothing for a dry run.
func TestStore_ARequestThatOnlyReadsIsRefusedEveryWrite(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	_, err := c.store.Settings.Set(identity.WithReadOnly(as("u-bob")), "https://changed.example.com")
	require.ErrorContains(t, err, "only reads")
}

// TestAutomationDryRun_AnAgentReadsAStrangersTitleFenced: an event's subject can be a mailed ticket's title.
func TestAutomationDryRun_AnAgentReadsAStrangersTitleFenced(t *testing.T) {
	t.Parallel()
	d := newDryRunCast(t)
	_, err := d.db.Exec(`UPDATE outbox SET payload = json_set(CAST(payload AS TEXT), '$.ticket.title', ?) WHERE id = ?`, outside("tickets.title"), d.storeEvent)
	require.NoError(t, err)

	requireFenced(t, callToolResult(t, d.h, d.everyBits, "automation_list", `{"id":"`+d.automation+`","events":true}`), "tickets.title")

	answer := make(chan string, 1)
	go func() {
		answer <- callToolResult(t, d.h, d.everyBits, "automation_update", `{"id":"`+d.automation+`","dry_run":{"event_id":"`+d.storeEvent+`","version_id":"`+d.version+`"}}`)
	}()
	job := d.fetch(t)
	require.Equal(t, http.StatusNoContent, d.report(t, job.ID, `{"outcome":"failure","returned":"`+outside("dry.returned")+`","error":"`+outside("dry.error")+`","logs":"`+outside("dry.logs")+`",
		"calls":[{"kind":"web","method":"POST","target":"`+outside("dry.calls")+`","made_up":true}]}`))
	body := <-answer
	for _, where := range []string{"tickets.title", "dry.returned", "dry.error", "dry.logs", "dry.calls"} {
		requireFenced(t, body, where)
	}
}

// After a restore without the old auth secret one secret can't be opened. What names it, and what shows its automation, is
// where it is found and replaced, so all of that still answers.
func TestAutomations_ALostSecret_IsNamedOnEveryReadOfItsAutomation(t *testing.T) {
	t.Parallel()
	d := newDryRunCast(t)
	require.NoError(t, d.svc.automationSecretsSvc.Set(as("u-carol"), "u-carol", "workspace-default", "DB_PASSWORD", "op://Acme/db/password"))
	sealed, err := crypto.Encrypt(crypto.DeriveKey("the old auth secret"), []byte("hunter2-and-more"))
	require.NoError(t, err)
	_, err = d.db.Exec(`UPDATE automation_secrets SET value = ? WHERE name = 'API_KEY'`, sealed)
	require.NoError(t, err)

	rec := callAPI(t, d.h, http.MethodGet, "/api/automations/"+d.automation, d.everyBits, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, decodeBody[automations.Automation](t, rec).PoolHasReferences, "the secrets that open are still read")
	assert.Equal(t, []any{"API_KEY"}, toolJSON(t, d.h, d.everyBits, "automation_list", `{"id":"`+d.automation+`"}`)["lost_secret_names"])

	d.press(t, d.everyBits, `{"event_id":"`+d.storeEvent+`","version_id":"`+d.version+`"}`)
	assert.ElementsMatch(t, []string{"API_KEY", "DB_PASSWORD"}, d.fetch(t).SecretNames, "a dry run is handed names only, so it needs no value")
}
