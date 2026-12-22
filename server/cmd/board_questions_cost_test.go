package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/plays"
)

// The board asks which cards have a run and which have a thread. Both answers name a few tickets, so neither may read the
// project's other tickets, or its ended runs, to find them.
func TestBoardQuestions_ReadWhatTheyAnswer_NotEveryTicket(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), query, args...)
		require.NoError(t, err)
	}
	more := func(prefix string, n int) {
		exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?1)
			INSERT INTO tickets (id, title, status, position, number, project_id, created_at, updated_at)
			SELECT ?2 || i, 'Card', (SELECT status FROM tickets WHERE id = ?3), 1000 + number.top + i, number.top + i, ?4, 1, 1 FROM n, (SELECT MAX(number) AS top FROM tickets) number`, n, prefix, f.ticket.ID, pGeneral)
		exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at, ended_at)
			SELECT 'ended-' || id, ?, 'play-1', 'Build', 'ticket', id, ?, ?, 'web', 'done', 1, 2 FROM tickets WHERE id LIKE ? || '%'`, wsDefault, pGeneral, uReader, prefix)
	}
	more("a-", 40)
	exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
		VALUES ('run-1', ?1, 'play-1', 'Build', 'ticket', 'a-1', ?2, ?3, 'web', 'running', 5), ('run-2', ?1, 'play-1', 'Build', 'ticket', 'a-2', ?2, ?3, 'web', 'waiting', 6)`, wsDefault, pGeneral, uReader)
	exec(`INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, person_id, run_on, moment, via, priority, status, queued_at, not_before)
		VALUES ('item-1', ?, ?, 'ticket', 'a-3', 'play-1', 'Test', '', ?, 'developer', 'ticket.created', 'web', 1, 'queued', 5, 5)`, wsDefault, pGeneral, uReader)
	exec(`INSERT INTO conversations (id, workspace_id, kind, name, ticket_id, created_by, created_at, updated_at) VALUES ('th-1', ?1, 'ticket_thread', '', 'a-1', ?2, 1, 1), ('th-4', ?1, 'ticket_thread', '', 'a-4', ?2, 1, 1)`, wsDefault, uOwner)

	runner := plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Queue: f.store.PlayQueue, Perm: f.svc.accessSvc})
	runs := plays.NewRunHandler(runner, projectTargets{tickets: f.svc.ticketsSvc, docs: f.svc.docsSvc}).Routes()
	threads := chat.NewHandler(f.svc.chatSvc, f.svc.ticketsSvc).Routes()
	ask := func(routes http.Handler, path string) (body map[string]any, statements, rows int64) {
		t.Helper()
		st.Reset()
		rec := serveAs(routes, uReader, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body, st.Count(), st.Rows()
	}
	for name, q := range map[string]struct {
		routes http.Handler
		path   string
		want   func(body map[string]any)
	}{
		"runs": {runs, "/api/plays/runs/active?target_type=ticket&project_id=" + pGeneral, func(body map[string]any) {
			assert.Equal(t, map[string]any{"a-1": "run-1", "a-2": "run-2"}, body["active"])
			assert.Equal(t, map[string]any{"a-2": "run-2"}, body["waiting"])
			assert.Equal(t, map[string]any{"a-3": "item-1"}, body["queued"])
			assert.Equal(t, map[string]any{"a-1": "Build", "a-2": "Build", "a-3": "Test"}, body["play_labels"])
		}},
		"threads": {threads, "/api/chat/tickets/thread-status?project_id=" + pGeneral, func(body map[string]any) {
			assert.Equal(t, map[string]any{f.ticket.ID: true, "a-1": true, "a-4": true}, body)
		}},
	} {
		body, statements, rows := ask(q.routes, q.path)
		q.want(body)
		more("more-"+name+"-", 80)
		body, statementsAfter, rowsAfter := ask(q.routes, q.path)
		q.want(body)
		assert.Equal(t, statements, statementsAfter, "%s: statements with three times the tickets", name)
		assert.Equal(t, rows, rowsAfter, "%s: rows with three times the tickets", name)
		t.Logf("%s: %d statements, %d rows", name, statements, rows)
	}
}
