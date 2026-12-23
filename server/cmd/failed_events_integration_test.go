package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/workspace"
)

type failedEvents struct {
	Items []deadletter.Entry `json:"items"`
	Total int                `json:"total"`
}

// TestFailedEvents_OnlyTheOwnersOwnSessionDeletesThem lists, refuses everyone else, deletes one, then the rest from the
// newest that was listed down, and leaves in the audit log how many of which kinds.
func TestFailedEvents_OnlyTheOwnersOwnSessionDeletesThem(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	const path = "/api/instance/failed-events"
	put := func(id, topic string, at int) {
		_, err := c.db.Exec(`INSERT INTO dead_letters (id, topic, payload, error, attempts, created_at) VALUES (?, ?, '{}', 'boom', 5, ?)`, id, topic, at)
		require.NoError(t, err)
	}
	put("dl-1", "ticket.created", 100)
	put("dl-2", "doc.updated", 200)
	put("dl-3", "ticket.created", 300)
	put("dl-4", "ticket.created", 300)
	session := func(user string) string {
		token, err := c.svc.authSvc.CreateSession(t.Context(), user)
		require.NoError(t, err)
		return token
	}
	owner, carol := session("u-bob"), session("u-carol")
	list := func() failedEvents {
		return decodeBody[failedEvents](t, callAPI(t, c.h, http.MethodGet, path, owner, ""))
	}
	del := func(token, query string) int {
		return callAPI(t, c.h, http.MethodDelete, path+query, token, "").Code
	}

	assert.Equal(t, http.StatusForbidden, del(carol, "?id=dl-1"), "she holds every permission and is no Owner")
	assert.Equal(t, http.StatusForbidden, del(c.owner, "?id=dl-1"), "a token of the Owner's")
	for name, query := range map[string]string{"nothing named": "", "both ways at once": "?id=dl-1&through=dl-2"} {
		assert.Equal(t, http.StatusBadRequest, del(owner, query), name)
	}
	assert.Equal(t, http.StatusNotFound, del(owner, "?id=gone"))
	require.Equal(t, 4, list().Total)

	require.Equal(t, http.StatusOK, del(owner, "?id=dl-1"))
	seen := list()
	require.Equal(t, "dl-4", seen.Items[0].ID)
	put("dl-5", "stack.updated", 300)
	require.Equal(t, http.StatusOK, del(owner, "?through="+seen.Items[0].ID))
	left := list()
	require.Len(t, left.Items, 1, "one that failed since the list was read stays")
	assert.Equal(t, "dl-5", left.Items[0].ID)

	var noted, told int
	require.NoError(t, c.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE actor_id = 'u-bob' AND action LIKE '%deleted 3 failed event(s): doc.updated, ticket.created'`).Scan(&noted))
	assert.Equal(t, 1, noted)
	require.NoError(t, c.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = 'instance.failed_events_changed'`).Scan(&told))
	assert.Equal(t, 2, told)
}

// TestAutomationSkipped_TellsWhoeverMayChangeIt: the workspace's people who hold automations:write get the notice.
func TestAutomationSkipped_TellsWhoeverMayChangeIt(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	require.NoError(t, c.store.Outbox.Record(t.Context(), "", eventbus.OutboxEvent{ID: "skip-1", Topic: automations.TopicEventSkipped,
		Payload: automations.EventSkippedEvent{WorkspaceID: wsDefault, AutomationID: "auto-1", Name: "Relay", EventID: "ev-1", EventTopic: "ticket.created"}}))
	c.settle(t)
	rows, err := c.db.Query(`SELECT user_id FROM notifications WHERE kind = ? AND subject_type = ? AND subject_id = 'auto-1' AND subject_title = 'Relay skipped an event it couldn''t read: ticket.created' ORDER BY user_id`,
		workspace.KindAutomationSkipped, workspace.SubjectAutomation)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var told []string
	for rows.Next() {
		var user string
		require.NoError(t, rows.Scan(&user))
		told = append(told, user)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"u-bob", "u-carol"}, told)
}
