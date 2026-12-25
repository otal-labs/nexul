package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/transcripts"
)

// hook is a service of someone's that keeps what it is posted.
type hook struct {
	*httptest.Server
	mu   sync.Mutex
	sent []string
}

func newHook(t *testing.T) *hook {
	t.Helper()
	h := &hook{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) //nolint:errcheck // a cut body fails the test's checks on what arrived
		h.mu.Lock()
		defer h.mu.Unlock()
		h.sent = append(h.sent, string(body))
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hook) all() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.sent, "\n")
}

// topics is each kind of event posted, once.
func (h *hook) topics(t *testing.T) []string {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, body := range h.sent {
		var envelope struct{ Topic string }
		require.NoError(t, json.Unmarshal([]byte(body), &envelope))
		out = append(out, envelope.Topic)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (h *hook) waitFor(t *testing.T, text string) {
	t.Helper()
	require.Eventually(t, func() bool { return strings.Contains(h.all(), text) }, loopWait, 5*time.Millisecond, "%q never arrived", text)
}

// settle waits until every event went to its subscribers and every delivery was sent or given up.
func (c privacyCast) settle(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		var open int
		err := c.db.QueryRow(`SELECT (SELECT COUNT(*) FROM outbox WHERE published = 0) + (SELECT COUNT(*) FROM integration_deliveries WHERE status IN ('pending', 'failed'))`).Scan(&open)
		return err == nil && open == 0
	}, loopWait, 5*time.Millisecond, "events or deliveries are still waiting")
}

// install registers an integration as userID from their own browser, with the permissions its topics take.
func install(t *testing.T, c privacyCast, userID string, h *hook, topics ...string) string {
	t.Helper()
	session, err := c.svc.authSvc.CreateSession(t.Context(), userID)
	require.NoError(t, err)
	scopes := []permissions.Action{permissions.DNSRead}
	for _, topic := range topics {
		scopes = append(scopes, eventcatalog.Permissions()[topic])
	}
	asked, err := json.Marshal(scopes)
	require.NoError(t, err)
	rec := callAPI(t, c.h, http.MethodPost, "/api/integrations", session, `{"name":"Relay","trust_tier":"community","webhook_url":"`+h.URL+`","scopes":`+string(asked)+`}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var id string
	require.NoError(t, c.db.QueryRow(`SELECT id FROM integration_installs WHERE created_by = ? ORDER BY rowid DESC LIMIT 1`, userID).Scan(&id))
	for _, topic := range topics {
		rec := callAPI(t, c.h, http.MethodPost, "/api/integrations/"+id+"/subscriptions", session, `{"topic":"`+topic+`"}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}
	return id
}

// newHookCast is the cast with posts to this machine allowed, and two of bob's projects: carol, who holds every
// permission, is in the open one alone.
func newHookCast(t *testing.T) (c privacyCast, hidden, open string) {
	t.Helper()
	c, _ = newPrivacyCast(t)
	_, err := c.db.Exec(`INSERT INTO private_network_settings (id, enabled, by_upgrade, updated_by, updated_at) VALUES (1, 1, 0, '', 1) ON CONFLICT (id) DO UPDATE SET enabled = 1`)
	require.NoError(t, err)
	hidden = toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Acquisition","prefix":"ACQ"}`)["id"].(string)
	open = toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+open+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	require.Equal(t, http.StatusNotFound, callAPI(t, c.h, http.MethodGet, "/api/projects/"+hidden, c.everyBits, "").Code)
	return c, hidden, open
}

// TestIntegration_ItsWebhook_IsSentWhatItsInstallerMayOpen: carol's hears of the project she is in and of what is her
// own, bob's of both projects, and neither of a meeting, whoever is in it.
func TestIntegration_ItsWebhook_IsSentWhatItsInstallerMayOpen(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	topics := []string{"ticket.created", "doc.created", "session.created", "mail.failed", "service.deleted", calendar.TopicMeetingCreated}
	carols, bobs := newHook(t), newHook(t)
	install(t, c, "u-carol", carols, topics...)
	install(t, c, "u-bob", bobs, topics...)

	rec := callAPI(t, c.h, http.MethodPost, "/api/workspaces/workspace-default/meetings", c.everyBits, `{"title":"Carol's one to one","starts_at":"2030-01-01T10:00:00Z","ends_at":"2030-01-01T11:00:00Z","timezone":"UTC"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	for _, user := range []string{"u-alice", "u-carol"} {
		_, err := c.svc.authSvc.CreateSession(t.Context(), user)
		require.NoError(t, err)
	}
	require.NoError(t, c.store.Outbox.Record(t.Context(), "", eventbus.OutboxEvent{ID: "mail-1", Topic: "mail.failed", Payload: map[string]string{"kind": "missed", "user_id": "u-carol"}}))
	now := time.Now()
	for project, name := range map[string]string{hidden: "Globex", open: "Checkout"} {
		toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+project+`","title":"`+name+` ticket"}`)
		toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+project+`","title":"`+name+` doc","body":"`+name+` text"}`)
		require.NoError(t, c.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "stack-" + name, ProjectID: project, Name: name + " stack", Slug: strings.ToLower(name), Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, c.svc.deploySvc.DeleteStack(as("u-bob"), "stack-"+name))
	}
	c.settle(t)
	assert.Equal(t, []string{"doc.created", "mail.failed", "service.deleted", "session.created", "ticket.created"}, carols.topics(t))
	for _, theirs := range []string{"Checkout ticket", "Checkout text", "stack-Checkout", open, `"user_id":"u-carol"`} {
		assert.Contains(t, carols.all(), theirs)
	}
	for _, others := range []string{"Globex", hidden, `"user_id":"u-alice"`, "one to one"} {
		assert.NotContains(t, carols.all(), others)
	}
	for _, his := range []string{"Checkout ticket", "Globex ticket", "Globex text", "stack-Globex", hidden, open} {
		assert.Contains(t, bobs.all(), his)
	}
	assert.NotContains(t, bobs.all(), "one to one")
}

// TestIntegration_ItsWebhook_StopsWithItsInstaller: once carol's account is disabled nothing more is posted, a delivery
// that was waiting included, while bob's goes on.
func TestIntegration_ItsWebhook_StopsWithItsInstaller(t *testing.T) {
	t.Parallel()
	c, _, open := newHookCast(t)
	carols, bobs := newHook(t), newHook(t)
	id := install(t, c, "u-carol", carols, "ticket.created")
	install(t, c, "u-bob", bobs, "ticket.created")
	require.NoError(t, c.store.IntegrationDeliveries.Create(t.Context(), &integrations.Delivery{
		ID: "waiting", InstallID: id, Topic: "ticket.created", EventID: "ev-old", URL: carols.URL, Status: integrations.DeliveryPending,
		Payload: []byte(`{"event_id":"ev-old","topic":"ticket.created","data":{"ticket":{"project_id":"` + open + `"}}}`), NextAttemptAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}))

	require.NoError(t, c.svc.authSvc.DisableAccount(as("u-bob"), "u-bob", "u-carol"))
	_, err := c.db.Exec(`UPDATE integration_deliveries SET next_attempt_at = 0 WHERE id = 'waiting'`)
	require.NoError(t, err)
	toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+open+`","title":"After she left"}`)

	bobs.waitFor(t, "After she left")
	c.settle(t)
	assert.Empty(t, carols.all())
	var status, why string
	require.NoError(t, c.db.QueryRow(`SELECT status, last_error FROM integration_deliveries WHERE id = 'waiting'`).Scan(&status, &why))
	assert.Equal(t, "dead", status)
	assert.Contains(t, why, "not active")
}

// TestIntegration_RetryFailed_SendsWhatItsInstallerMayStillRead: over MCP, carol's failed deliveries go out again but for the
// one in a project she has left since; without integrations:write, or once her account is off, none does.
func TestIntegration_RetryFailed_SendsWhatItsInstallerMayStillRead(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	rule := func(project, state string) {
		callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"`+state+`"}`)
	}
	rule(hidden, "allow")
	carols := newHook(t)
	id := install(t, c, "u-carol", carols, "ticket.created")
	for project, title := range map[string]string{hidden: "Globex ticket", open: "Checkout ticket"} {
		toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+project+`","title":"`+title+`"}`)
	}
	c.settle(t)
	require.Contains(t, carols.all(), "Globex ticket")
	_, err := c.db.Exec(`UPDATE integration_deliveries SET status = 'dead', attempts = 8, last_error = 'webhook returned 500'`)
	require.NoError(t, err)
	rule(hidden, "fallback")
	carols.mu.Lock()
	carols.sent = nil
	carols.mu.Unlock()

	failed := toolJSON(t, c.h, c.owner, "dead_letter_list", `{}`)["integrations"]
	assert.Equal(t, []any{map[string]any{"id": id, "name": "Relay", "failed": 2.0}}, failed)
	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPost, "/api/integrations/"+id+"/deliveries/retry", c.alice, "").Code)
	assert.Equal(t, 2.0, toolJSON(t, c.h, c.owner, "dead_letter_replay", `{"integration_id":"`+id+`"}`)["queued"])
	c.settle(t)
	assert.Contains(t, carols.all(), "Checkout ticket")
	assert.NotContains(t, carols.all(), "Globex")
	assert.Nil(t, toolJSON(t, c.h, c.owner, "dead_letter_list", `{}`)["integrations"], "the refused one failed no more")

	require.NoError(t, c.svc.authSvc.DisableAccount(as("u-bob"), "u-bob", "u-carol"))
	_, err = c.db.Exec(`UPDATE integration_deliveries SET status = 'dead', last_error = 'webhook returned 500'`)
	require.NoError(t, err)
	rec := callAPI(t, c.h, http.MethodPost, "/api/integrations/"+id+"/deliveries/retry", c.owner, "")
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	var dead int
	require.NoError(t, c.db.QueryRow(`SELECT COUNT(*) FROM integration_deliveries WHERE status = 'dead'`).Scan(&dead))
	assert.Equal(t, 2, dead, "nothing is queued while it is off")
}

// TestIntegration_DeliveriesQueuedBefore_AreDecidedOnAsTheyAreSent: what was queued for carol when nobody asked goes out
// only where she may read it, a deleted thing by the readers its stored event names.
func TestIntegration_DeliveriesQueuedBefore_AreDecidedOnAsTheyAreSent(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	carols := newHook(t)
	id := install(t, c, "u-carol", carols, "ticket.created", "service.deleted")
	for event, readers := range map[string][]string{"gone-hers": {"u-carol", "u-bob"}, "gone-not-hers": {"u-bob"}} {
		require.NoError(t, c.store.Outbox.Record(t.Context(), "", eventbus.OutboxEvent{ID: event, Topic: "service.deleted", Payload: eventbus.ToPeople(map[string]string{"stack": event}, readers)}))
	}
	queued := map[string][2]string{
		"ev-hidden": {"ticket.created", `{"ticket":{"project_id":"` + hidden + `","title":"Globex ticket"}}`}, "ev-open": {"ticket.created", `{"ticket":{"project_id":"` + open + `","title":"Checkout ticket"}}`},
		"ev-meeting": {"meeting.created", `{"meeting":{"title":"one to one"},"user_ids":["u-carol"]}`},
		"gone-hers":  {"service.deleted", `{"stack":"gone-hers"}`}, "gone-not-hers": {"service.deleted", `{"stack":"gone-not-hers"}`},
	}
	for event, q := range queued {
		require.NoError(t, c.store.IntegrationDeliveries.Create(t.Context(), &integrations.Delivery{
			ID: event, InstallID: id, Topic: q[0], EventID: event, URL: carols.URL, Status: integrations.DeliveryPending,
			Payload: []byte(`{"event_id":"` + event + `","topic":"` + q[0] + `","data":` + q[1] + `}`), NextAttemptAt: time.Unix(1, 0), CreatedAt: time.Now(),
		}))
	}
	c.settle(t)
	assert.Contains(t, carols.all(), "Checkout ticket")
	assert.Contains(t, carols.all(), "gone-hers")
	for _, others := range []string{"Globex", "one to one", "gone-not-hers"} {
		assert.NotContains(t, carols.all(), others)
	}
}

// TestIntegration_ItsWebhook_HearsNothingOfACallsNotes: the Owner's, holding what they take, is told that the speech
// address changed and nothing of any call.
func TestIntegration_ItsWebhook_HearsNothingOfACallsNotes(t *testing.T) {
	t.Parallel()
	c, _, _ := newHookCast(t)
	bobs := newHook(t)
	install(t, c, "u-bob", bobs, transcripts.TopicNotesChanged, transcripts.TopicNotesReady, transcripts.TopicSpeechChanged)
	call := toolJSON(t, c.h, c.owner, "conversation_create", `{"workspace_id":"workspace-default","name":"standup"}`)["id"].(string)
	now := time.Now().UTC()
	repo := c.store.CallTranscripts
	require.NoError(t, repo.Insert(t.Context(), transcripts.Transcript{ID: "t-1", ConversationID: call, RoomSID: "RM_1", StartedBy: "u-bob", StartedAt: now},
		eventbus.OutboxEvent{ID: "e-1", Topic: transcripts.TopicNotesChanged, Payload: transcripts.NotesChangedEvent{ConversationID: call, TranscriptID: "t-1", Running: true, MembersOnly: true}}))
	require.NoError(t, repo.Ready(t.Context(), "t-1", now, 0, 0, func(int) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: "e-2", Topic: transcripts.TopicNotesReady, Payload: transcripts.NotesReadyEvent{ConversationID: call, TranscriptID: "t-1", StartedBy: "u-bob", MembersOnly: true}}
	}))
	require.NoError(t, repo.SetSpeechService(t.Context(), transcripts.SpeechService{Settings: modelservice.Settings{URL: "https://speech.example.com/v1", Model: "m"}, UpdatedBy: "u-bob", UpdatedAt: now},
		eventbus.OutboxEvent{ID: "e-3", Topic: transcripts.TopicSpeechChanged, Payload: transcripts.SpeechChangedEvent{Set: true, ChangedBy: "u-bob", ChangedAt: now}}))
	bobs.waitFor(t, transcripts.TopicSpeechChanged)
	c.settle(t)
	assert.Equal(t, []string{transcripts.TopicSpeechChanged}, bobs.topics(t))
	assert.NotContains(t, bobs.all(), "speech.example.com")
}

// TestIntegration_ItsDeliveries_ShowAPayloadToWhoMayReadTheEvent: carol lists what bob's integration was sent, and reads
// of the hidden project only ids.
func TestIntegration_ItsDeliveries_ShowAPayloadToWhoMayReadTheEvent(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	bobs := newHook(t)
	id := install(t, c, "u-bob", bobs, "ticket.created")
	require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", "instance_area", []string{"integrations"}, access.Targets{UserIDs: []string{"u-carol"}}, []permissions.Action{permissions.IntegrationsRead}, "allow"))
	toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+hidden+`","title":"Globex ticket"}`)
	toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+open+`","title":"Checkout ticket"}`)
	bobs.waitFor(t, "Checkout ticket")
	bobs.waitFor(t, "Globex ticket")

	read := func(token string) (payloads string, withheld int) {
		rec := callAPI(t, c.h, http.MethodGet, "/api/integrations/"+id+"/deliveries", token, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		for _, d := range decodeBody[struct{ Deliveries []integrations.Delivery }](t, rec).Deliveries {
			payloads += string(d.Payload)
			if d.Withheld != "" {
				withheld++
			}
		}
		return payloads, withheld
	}
	carolSees, withheld := read(c.everyBits)
	assert.Contains(t, carolSees, "Checkout ticket")
	assert.NotContains(t, carolSees, "Globex")
	assert.Contains(t, carolSees, hidden, "ids stay, to say what was sent")
	assert.Equal(t, 1, withheld)
	bobSees, withheld := read(c.owner)
	assert.Contains(t, bobSees, "Globex ticket")
	assert.Zero(t, withheld)
}

// Both kinds of code a person can make hear the same of every topic, but for a meeting, which neither hears: an
// automation by its workspace rule, an integration by this one.
func TestIntegrationAudience_HearsWhatAnAutomationDoes(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	a := audienceOf(f)
	for topic, ev := range eventsAbout(t, f, eventcatalog.AllTopics(), subjects(t, f)) {
		_, automation, err := a.Shown(t.Context(), uOwner, heardBefore, ev)
		require.NoError(t, err, topic)
		_, integration, err := integrationAudience{a}.Shown(t.Context(), uOwner, heardBefore, eventbus.Event{Topic: topic, Payload: ev.Payload})
		require.NoError(t, err, topic)
		want := automation && !same(scopeRules[topic], inviteesOnly) && !eventbus.MembersOnly(ev.Payload)
		assert.Equal(t, want, integration, topic)
	}
}

// TestIntegration_ItsWebhook_HearsOnlyWhatItsPermissionsName walks an integration of the Owner's that holds tickets:read
// alone: a ticket arrives and a doc doesn't, though it was subscribed to both before permissions said so, until it is
// given docs:read.
func TestIntegration_ItsWebhook_HearsOnlyWhatItsPermissionsName(t *testing.T) {
	t.Parallel()
	c, _, open := newHookCast(t)
	bobs := newHook(t)
	id := install(t, c, "u-bob", bobs, "ticket.created", "doc.created", "session.created")
	_, err := c.db.Exec(`UPDATE integration_installs SET scopes = '["tickets:read"]' WHERE id = ?`, id)
	require.NoError(t, err)
	file := func(name string) {
		toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+open+`","title":"`+name+` doc","body":"text"}`)
		toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+open+`","title":"`+name+` ticket"}`)
		bobs.waitFor(t, name+" ticket")
		c.settle(t)
	}
	file("First")
	session, err := c.svc.authSvc.CreateSession(t.Context(), "u-bob")
	require.NoError(t, err)
	c.settle(t)
	assert.Equal(t, []string{"ticket.created"}, bobs.topics(t))

	path := "/api/integrations/" + id
	shown := decodeBody[integrations.Install](t, callAPI(t, c.h, http.MethodGet, path, session, ""))
	assert.Equal(t, []integrations.UnheardTopic{{Topic: "doc.created", Needs: "docs:read"}, {Topic: "session.created", Needs: "accounts:read"}}, shown.Unheard)
	assert.Contains(t, callAPI(t, c.h, http.MethodPost, path+"/subscriptions", session, `{"topic":"deploy.updated"}`).Body.String(), "deploys:read")
	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPatch, path, c.owner, `{"scopes":["docs:read"]}`).Code, "a token, though it is the Owner's")

	rec := callAPI(t, c.h, http.MethodPatch, path, session, `{"scopes":["tickets:read","docs:read"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	file("Second")
	assert.Equal(t, []string{"doc.created", "ticket.created"}, bobs.topics(t))
	assert.Contains(t, bobs.all(), "Second doc")
	assert.NotContains(t, bobs.all(), "First doc", "what it wasn't sent does not come later")
}
