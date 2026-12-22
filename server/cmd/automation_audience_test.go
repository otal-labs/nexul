package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/workspace"
)

// unheardTopics reach no automation at all, by their workspace rule.
var unheardTopics = []string{
	"meeting.created", "meeting.updated", "meeting.cancelled", "meeting.restored", "meeting.replied", "meeting.reminder_due",
	"meeting.call_notes_saved", "stack.stats_sampled",
}

// TestAutomationAudience_EveryTopicNamesItsReaders: a topic with neither a live rule nor one here would never reach an
// automation a person made, and nothing else would say so.
func TestAutomationAudience_EveryTopicNamesItsReaders(t *testing.T) {
	t.Parallel()
	for _, topic := range eventcatalog.AllTopics() {
		_, live := liveRules[topic]
		_, own := automationRules[topic]
		if slices.Contains(unheardTopics, topic) {
			continue
		}
		assert.True(t, live || own, "%s names no readers: give it a live rule, or one in automationRules", topic)
		assert.False(t, live && own, "%s has a live rule now; take it off automationRules", topic)
	}
}

// dialAutomation connects an enabled automation of whoever holds token, subscribed to topic; shipped makes it one that no
// person made, as a shipped default is.
func dialAutomation(t *testing.T, c privacyCast, srv *httptest.Server, token string, shipped bool, topic string) *websocket.Conn {
	t.Helper()
	rec := callAPI(t, c.h, http.MethodPost, "/api/automations", token, `{"workspace_id":"workspace-default","name":"Nightly","scopes":["plays:read"]}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var made struct {
		Automation struct {
			ID string `json:"id"`
		} `json:"automation"`
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &made))
	require.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPatch, "/api/automations/"+made.Automation.ID+"/enabled", token, `{"enabled":true}`).Code)
	if shipped {
		_, err := c.db.Exec(`UPDATE automations SET created_by = '' WHERE id = ?`, made.Automation.ID)
		require.NoError(t, err)
	}
	conn, _, err := websocket.Dial(t.Context(), "ws"+srv.URL[len("http"):]+"/ws/automations?token="+made.Token, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	conn.SetReadLimit(1 << 22)
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "Nightly", Subscriptions: []string{topic}}))
	var hello automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &hello))
	require.Equal(t, automations.FrameHello, hello.Type)
	return conn
}

// nextEvent is the payload of the next event an automation is sent.
func nextEvent(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), loopWait)
	defer cancel()
	var ev automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	require.Equal(t, automations.FrameEvent, ev.Type)
	return string(ev.Payload)
}

// TestAutomationEvents_ReachWhoseCreatorReadsTheirSubject dials two automations in. Carol holds every permission but is
// in none of the Owner's projects, so hers hears only the ticket of the project opened to her. One that no person made,
// as a shipped default is, hears its whole workspace.
func TestAutomationEvents_ReachWhoseCreatorReadsTheirSubject(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	srv := httptest.NewServer(c.h)
	t.Cleanup(srv.Close)
	project := func(name, prefix string) string {
		return toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"`+name+`","prefix":"`+prefix+`"}`)["id"].(string)
	}
	hidden, open := project("Acquisition", "ACQ"), project("Storefront", "STO")
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+open+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	require.Equal(t, http.StatusNotFound, callAPI(t, c.h, http.MethodGet, "/api/projects/"+hidden, c.everyBits, "").Code)

	carols, shipped := dialAutomation(t, c, srv, c.everyBits, false, "ticket.created"), dialAutomation(t, c, srv, c.everyBits, true, "ticket.created")
	toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+hidden+`","title":"Buy Globex"}`)
	toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+open+`","title":"Fix the cart"}`)

	assert.Contains(t, nextEvent(t, shipped), "Buy Globex", "nobody made it, so it hears its workspace")
	assert.Contains(t, nextEvent(t, carols), "Fix the cart", "carol's automation is sent no ticket of a project she is not in")
}

// addressedEvents counts the places that publish an event naming its readers.
func addressedEvents(t *testing.T) int {
	t.Helper()
	n := 0
	for _, root := range []string{"../../internal", "."} {
		require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			n += strings.Count(string(src), "eventbus.ToPeople(")
			return err
		}))
	}
	return n
}

// TestAutomationEvents_AboutADeletedThing_ReachWhoseCreatorCouldReadIt deletes one the creator could not read and then
// one they could, for every topic whose event names its readers: carol's automation hears the second alone, one nobody
// made hears both, and neither is told who the readers were.
func TestAutomationEvents_AboutADeletedThing_ReachWhoseCreatorCouldReadIt(t *testing.T) {
	t.Parallel()
	// Each deletes a thing in projectID, or the project, and returns the id the event names it by; carol sees it or not.
	deletes := map[string]func(t *testing.T, c privacyCast, projectID string, seen bool) string{
		deploy.TopicStackDeleted: func(t *testing.T, c privacyCast, projectID string, _ bool) string {
			id, now := "stack-of-"+projectID, time.Now()
			require.NoError(t, c.store.Stacks.Create(t.Context(), &deploy.Stack{ID: id, ProjectID: projectID, Name: id, Slug: id, Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
			require.NoError(t, c.svc.deploySvc.DeleteStack(as("u-bob"), id))
			return id
		},
		workspace.TopicProjectDeleted: func(t *testing.T, c privacyCast, projectID string, _ bool) string {
			require.NoError(t, c.svc.workspaceSvc.Delete(as("u-bob"), projectID))
			return projectID
		},
		runner.TopicMachineDeleted: func(t *testing.T, c privacyCast, projectID string, seen bool) string {
			id, now := "machine-of-"+projectID, time.Now()
			require.NoError(t, c.store.Machines.Create(t.Context(), &runner.Machine{ID: id, Name: id, FirstSeen: now, LastSeen: now}))
			if seen {
				require.NoError(t, c.store.Access.SetRole(t.Context(), "machine", id, "role-everything", permissions.SetOf(permissions.MachinesSee), permissions.Set{}))
			}
			rec := callAPI(t, c.h, http.MethodDelete, "/api/machines/"+id, c.owner, "")
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
			return id
		},
	}
	assert.Len(t, deletes, addressedEvents(t), "every event made with eventbus.ToPeople is one of these")
	for topic, remove := range deletes {
		t.Run(topic, func(t *testing.T) {
			t.Parallel()
			c, _ := newPrivacyCast(t)
			srv := httptest.NewServer(c.h)
			t.Cleanup(srv.Close)
			project := func(name, prefix string) string {
				return toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"`+name+`","prefix":"`+prefix+`"}`)["id"].(string)
			}
			hidden, open := project("Acquisition", "ACQ"), project("Storefront", "STO")
			callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+open+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
			carols, shipped := dialAutomation(t, c, srv, c.everyBits, false, topic), dialAutomation(t, c, srv, c.everyBits, true, topic)

			hiddenID, openID := remove(t, c, hidden, false), remove(t, c, open, true)

			sent := []string{nextEvent(t, shipped), nextEvent(t, carols)}
			assert.Contains(t, sent[0], hiddenID, "nobody made it, so it hears its workspace")
			assert.Contains(t, sent[1], openID, "carol could not read the first")
			for _, payload := range sent {
				for _, private := range []string{"_audience", `["u-`} {
					assert.NotContains(t, payload, private)
				}
			}
		})
	}
}

// TestAutomationAudience_AnEventWithNoFrameFollowsItsSubjectsRead covers the events no client is sent, whose readers
// automationRules names, and a doc comment, whose quoted text only the doc's readers are shown.
func TestAutomationAudience_AnEventWithNoFrameFollowsItsSubjectsRead(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	a := automationAudience{liveAudienceOf(f.svc), projectEntityGate{access: f.svc.accessSvc, projects: f.store.Projects, tickets: f.store.Tickets}}
	_, err := f.db.Exec(`INSERT INTO project_repos (project_id, owner, name, added_at) VALUES ('project-general', 'acme', 'web', 1)`)
	require.NoError(t, err)
	paragraphDoc(t, f, "doc-quoted", "project-general", "Plan", "Quoted.")
	require.NoError(t, f.store.Access.Set(t.Context(), "doc", "doc-quoted", uWriter, grant("docs:thread"), nil))
	quoted, err := f.svc.chatSvc.GetOrCreateDocThread(as(uOwner), "workspace-default", "doc-quoted", uOwner)
	require.NoError(t, err)

	linked := `{"owner":"acme","repo":"web","pr":{"title":"Cart","linked_ticket_ids":["` + f.ticket.ID + `"]}}`
	for _, tc := range []struct {
		topic, payload string
		want           map[string]bool
	}{
		{"git.push", `{"owner":"acme","repo":"web"}`, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		// A ticket's page names its pull requests; their description and branch take the repository.
		{"git.pr_opened", linked, map[string]bool{uReader: true, uWriter: false, uPlain: false}},
		{"git.provider_event", `{"repository":{"owner":"acme","name":"web"}}`, map[string]bool{uReader: true, uPlain: false}},
		{"review.checks_changed", `{"repo":"acme/web"}`, map[string]bool{uReader: true, uPlain: false}},
		{"ticket.unblocked", `{"ticket_id":"` + f.ticket.ID + `"}`, map[string]bool{uReader: true, uPlain: false}},
		{"ticket.review_posted", `{"review":{"ticket_id":"` + f.ticket.ID + `"}}`, map[string]bool{uReader: true, uPlain: false}},
		{"passkey.added", `{"user_id":"` + uPlain + `"}`, map[string]bool{uPlain: true, uOwner: false}},
		{"notification.push_requested", `{"notifications":[{"user_id":"` + uPlain + `"}]}`, map[string]bool{uPlain: true, uOwner: false}},
		{"notification.push_requested", `{"notifications":[{"user_id":"` + uPlain + `"},{"user_id":"` + uReader + `"}]}`, map[string]bool{uPlain: false, uReader: false}},
		{"made.up", `{}`, map[string]bool{uOwner: false}},
	} {
		for user, want := range tc.want {
			_, got, err := a.Shown(t.Context(), user, automations.LogEvent{Topic: tc.topic, Payload: []byte(tc.payload)})
			require.NoError(t, err)
			assert.Equal(t, want, got, "%s as %s", tc.topic, user)
		}
	}

	comment, err := json.Marshal(chat.MessageCreatedEvent{Message: chat.Message{ID: "m-1", ConversationID: quoted.ID, Body: "fix", Anchor: "Quoted."}})
	require.NoError(t, err)
	for user, anchor := range map[string]string{uWriter: "", uOwner: "Quoted."} {
		shown, ok, err := a.Shown(t.Context(), user, automations.LogEvent{Topic: chat.TopicMessageCreated, Payload: comment})
		require.NoError(t, err)
		require.True(t, ok, user)
		var e chat.MessageCreatedEvent
		require.NoError(t, json.Unmarshal(shown, &e))
		assert.Equal(t, anchor, e.Message.Anchor, "a comment reaches an automation as its creator %s is shown it", user)
	}
}

// about is payload with each field that names a thing pointed at one that exists.
func about(payload any, parent string, ids map[string]string) any {
	switch v := payload.(type) {
	case map[string]any:
		for key, field := range v {
			if id, ok := ids[strings.TrimPrefix(parent+"."+key, ".")]; ok {
				v[key] = id
				continue
			}
			if id, ok := ids[key]; ok {
				v[key] = id
				continue
			}
			v[key] = about(field, key, ids)
		}
	case []any:
		for i := range v {
			v[i] = about(v[i], parent, ids)
		}
	}
	return payload
}

// A no that rests on a failed read would pass the event over for good, so it has to come with the error.
func TestAutomationAudience_WhenTheDatabaseFails_NoTopicIsAnsweredNo(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	_, err := f.db.Exec(`INSERT INTO project_repos (project_id, owner, name, added_at) VALUES ('project-general', 'acme', 'web', 1);
		INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES ('folder-1', 'project-general', 'Plans', 1, 1)`)
	require.NoError(t, err)
	a := automationAudience{liveAudienceOf(f.svc), projectEntityGate{access: f.svc.accessSvc, projects: f.store.Projects, tickets: f.store.Tickets}}
	ids := map[string]string{
		"workspace_id": "workspace-default", "project_id": "project-general", "previous_project_id": "project-general",
		"ticket_id": f.ticket.ID, "ticket.id": f.ticket.ID, "doc_id": f.doc, "doc.id": f.doc, "folder_id": "folder-1", "folder.id": "folder-1",
		"conversation_id": f.channel.ID, "conversation.id": f.channel.ID, "stack_id": f.stack, "stack.id": f.stack, "deploy_id": f.deploy,
		"target_type": "ticket", "target_id": f.ticket.ID, "owner": "acme", "repo": "web", "repository.name": "web",
		"resource_type": "project", "resource_id": "project-general",
	}
	events := map[string]automations.LogEvent{}
	for _, topic := range eventcatalog.AllTopics() {
		var payload any
		require.NoError(t, json.Unmarshal(filled(t, topic), &payload))
		prefix, _, _ := strings.Cut(topic, ".")
		byTopic := maps.Clone(ids)
		byTopic["id"] = map[string]string{"doc": f.doc, "deploy": f.deploy, "ticket": f.ticket.ID}[prefix]
		if prefix == "review" {
			byTopic["repo"] = "acme/web"
		}
		raw, err := json.Marshal(about(payload, "", byTopic))
		require.NoError(t, err)
		events[topic] = automations.LogEvent{Topic: topic, Payload: raw}
	}
	heard := map[string]bool{}
	for topic, ev := range events {
		_, ok, err := a.Shown(t.Context(), uOwner, ev)
		require.NoError(t, err, topic)
		heard[topic] = ok
	}
	require.NoError(t, f.db.Close())

	asked := 0
	for topic, ev := range events {
		_, ok, err := a.Shown(t.Context(), uOwner, ev)
		if err != nil {
			asked++
			continue
		}
		assert.Equal(t, heard[topic], ok, "%s: a failed read answered it", topic)
	}
	t.Logf("%d of %d topics reach the owner, %d ask the database", len(slices.DeleteFunc(slices.Collect(maps.Values(heard)), func(ok bool) bool { return !ok })), len(events), asked)
}
