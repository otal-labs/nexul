package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/plays"
)

var boardAt = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

// newBoardStore is workspace ws-1 with two plays, people alice and bob, and project p-1 whose open tickets are goal, a, b
// and c, beside project p-2 with ticket far.
func newBoardStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	seedPlays(t, s, "play-1", "play-2")
	mustCreateUser(t, s, "alice", "alice")
	mustCreateUser(t, s, "bob", "bob")
	execSQL(t, s, `
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-1', 'Web', 'WEB', 0, 'ws-1', 1, 1), ('p-2', 'Ops', 'OPS', 1, 'ws-1', 1, 1);
INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES
  ('p1-todo', 'p-1', 'Todo', 0, 'active', 1, 1), ('p1-done', 'p-1', 'Done', 1, 'done', 1, 1), ('p2-todo', 'p-2', 'Todo', 0, 'active', 1, 1);
INSERT INTO tickets (id, project_id, title, status, number, created_at, updated_at) VALUES
  ('goal', 'p-1', 'Ship checkout', 'p1-todo', 1, 1, 1), ('a', 'p-1', 'Cart', 'p1-todo', 2, 1, 1), ('b', 'p-1', 'Payment', 'p1-todo', 3, 1, 1),
  ('c', 'p-1', 'Receipt', 'p1-todo', 4, 1, 1), ('far', 'p-2', 'Disk fills up', 'p2-todo', 1, 1, 1)`)
	return s
}

func execSQL(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), query, args...)
	require.NoError(t, err)
}

func noticeOf(id, topic string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: id, Topic: topic, Payload: map[string]string{"id": id}}
}

// brokenWrite is a call one of whose later writes fails: on, such as "INSERT ON play_queue", is refused by the database.
type brokenWrite struct {
	name string
	on   string
	call func(ctx context.Context) error
}

// assertNothingLeft makes each call while the write it names is refused, and holds the outbox and tables to what they were.
func assertNothingLeft(t *testing.T, s *Store, tables []string, calls []brokenWrite) {
	t.Helper()
	was := rowsOf(t, s, tables)
	for _, c := range calls {
		execSQL(t, s, `CREATE TRIGGER broken_write BEFORE `+c.on+` BEGIN SELECT RAISE(ABORT, 'refused'); END`)
		require.Error(t, c.call(t.Context()), "%s: %s", c.name, c.on)
		execSQL(t, s, `DROP TRIGGER broken_write`)
		assert.Equal(t, was, rowsOf(t, s, tables), "%s: %s", c.name, c.on)
	}
}

// rowsOf reads every row of tables, in the order they are stored, and the outbox.
func rowsOf(t *testing.T, s *Store, tables []string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, table := range append([]string{"outbox"}, tables...) {
		rows, err := s.db.QueryContext(t.Context(), `SELECT * FROM `+table)
		require.NoError(t, err)
		cols, err := rows.Columns()
		require.NoError(t, err)
		for rows.Next() {
			cells, into := make([]any, len(cols)), make([]any, len(cols))
			for i := range cells {
				into[i] = &cells[i]
			}
			require.NoError(t, rows.Scan(into...))
			out[table] = append(out[table], fmt.Sprint(cells...))
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
	}
	return out
}

func newTestAttempts(id, ticketID string, wanted int, at time.Time) *plays.Attempts {
	return &plays.Attempts{
		ID: id, WorkspaceID: "ws-1", TicketID: ticketID, PlayID: "play-1", PlayLabel: "Fix", PersonID: "alice", Via: plays.ViaWeb, OwnDevice: true,
		HeldTo: []string{"p-1", "p-2"}, Branch: "web-2-cart", Wanted: wanted, CreatedAt: at,
		Press: plays.AttemptsPress{CustomInstructions: "keep it small", Model: "large"},
	}
}

func attemptItem(attemptsID string, n int, ticketID string) *plays.QueueItem {
	it := newTestQueueItem(fmt.Sprintf("%s-q%d", attemptsID, n), "", ticketID, "alice", plays.LevelNormal, boardAt)
	it.AttemptsID, it.Attempt = attemptsID, n
	return it
}

func pressAttempts(t *testing.T, s *Store, id, ticketID string, wanted int, at time.Time) {
	t.Helper()
	queued, err := s.Attempts.Create(t.Context(), newTestAttempts(id, ticketID, wanted, at), attemptItem(id, 1, ticketID))
	require.NoError(t, err)
	require.True(t, queued)
}

// runAttempt has attempt n's queued run started and over, in state.
func runAttempt(t *testing.T, s *Store, attemptsID string, n int, ticketID string, state plays.TrailState) string {
	t.Helper()
	execSQL(t, s, `UPDATE play_queue SET status = 'started' WHERE id = ?`, attemptItem(attemptsID, n, ticketID).ID)
	tr := newTestTrail(fmt.Sprintf("%s-run%d", attemptsID, n), boardAt.Add(time.Duration(n)*time.Hour))
	tr.TargetID, tr.ProjectID, tr.StarterID, tr.State, tr.AttemptsID, tr.Attempt = ticketID, "p-1", "alice", state, attemptsID, n
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	return tr.ID
}

func attemptsIDs(presses []*plays.Attempts) []string {
	out := []string{}
	for _, a := range presses {
		out = append(out, a.ID)
	}
	return out
}

func TestPlayAttemptsRepo_Create_StoresThePressAndQueuesItsFirst(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	queued, err := s.Attempts.Create(ctx, newTestAttempts("at-1", "a", 3, boardAt), attemptItem("at-1", 1, "a"), noticeOf("e-1", plays.TopicAttemptsChanged))
	require.NoError(t, err)
	require.True(t, queued)

	want := newTestAttempts("at-1", "a", 3, boardAt)
	want.Queued, want.Open = 1, true
	want.Attempts = []plays.Attempt{
		{Number: 1, Branch: "web-2-cart-1", State: "queued", QueueItemID: "at-1-q1"}, {Number: 2, Branch: "web-2-cart-2"}, {Number: 3, Branch: "web-2-cart-3"},
	}
	got, err := s.Attempts.Get(ctx, "at-1")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, []string{plays.TopicAttemptsChanged}, outboxTopicsOf(t, s))
	for ticket, left := range map[string]bool{"a": true, "b": false} {
		still, err := s.Attempts.LeftOn(ctx, ticket)
		require.NoError(t, err)
		assert.Equal(t, left, still, ticket)
	}
	_, err = s.Attempts.Get(ctx, "nobody-pressed")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestPlayAttemptsRepo_Create_RefusedOnATicketThatTakesNone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup string
		press *plays.Attempts
		want  error
	}{
		{"a ticket nobody stored", ``, newTestAttempts("at-1", "gone", 2, boardAt), apperrs.ErrNotFound},
		{"a ticket in a done column", `UPDATE tickets SET status = 'p1-done' WHERE id = 'a'`, newTestAttempts("at-1", "a", 2, boardAt), plays.ErrAttemptsOnDone},
		{"a merged ticket", `UPDATE tickets SET finished_at = 5 WHERE id = 'a'`, newTestAttempts("at-1", "a", 2, boardAt), plays.ErrAttemptsOnDone},
		{"a pipeline stopped on the ticket", `INSERT INTO pipeline_runs (id, pipeline_id, name, workspace_id, ticket_id, person_id, steps, state, yes_at, started_at)
VALUES ('r-1', 'pl-1', 'Ship', 'ws-1', 'a', 'bob', '[]', 'stopped', 1, 1)`, newTestAttempts("at-1", "a", 2, boardAt), plays.ErrAttemptsInPipeline},
		{"a claim held on the ticket", `UPDATE tickets SET claim_id = 'claim-1', claimed_until = 9999999999 WHERE id = 'a'`, newTestAttempts("at-1", "a", 2, boardAt), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newBoardStore(t)
			execSQL(t, s, tc.setup)
			was := rowsOf(t, s, []string{"play_attempts", "play_queue"})
			queued, err := s.Attempts.Create(t.Context(), tc.press, attemptItem("at-1", 1, tc.press.TicketID), noticeOf("e-1", plays.TopicAttemptsChanged))
			require.ErrorIs(t, err, tc.want)
			assert.False(t, queued)
			assert.Equal(t, was, rowsOf(t, s, []string{"play_attempts", "play_queue"}))
		})
	}
}

func TestPlayAttemptsRepo_Enqueue_OneAfterAnotherUntilTheLast(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	pressAttempts(t, s, "at-1", "a", 2, boardAt)
	enqueue := func(n int) bool {
		queued, err := s.Attempts.Enqueue(ctx, attemptItem("at-1", n, "a"), noticeOf(fmt.Sprintf("e-%d", n), plays.TopicQueued))
		require.NoError(t, err)
		return queued
	}
	due := func() []*plays.Attempts {
		presses, err := s.Attempts.Due(ctx)
		require.NoError(t, err)
		return presses
	}
	assert.Empty(t, due(), "the first still waits")
	assert.False(t, enqueue(2))

	runAttempt(t, s, "at-1", 1, "a", plays.TrailFailed)
	ready := due()
	require.Len(t, ready, 1, "one that failed by itself is followed by the next")
	assert.Equal(t, "p-1", ready[0].ProjectID)
	assert.False(t, enqueue(3), "the second comes first")
	execSQL(t, s, `UPDATE tickets SET claim_id = 'claim-1', claimed_until = 9999999999 WHERE id = 'a'`)
	assert.False(t, enqueue(2), "a claim holds the ticket")
	execSQL(t, s, `UPDATE tickets SET claim_id = '', claimed_until = NULL WHERE id = 'a'`)
	assert.True(t, enqueue(2))

	runAttempt(t, s, "at-1", 2, "a", plays.TrailDone)
	assert.Empty(t, due())
	got, err := s.Attempts.Get(ctx, "at-1")
	require.NoError(t, err)
	assert.False(t, got.Open, "none is left to start")
	assert.Equal(t, []string{"failed", "done"}, []string{got.Attempts[0].State, got.Attempts[1].State})
	assert.Equal(t, "at-1-run2", got.Attempts[1].TrailID)
	assert.Equal(t, boardAt.Add(2*time.Hour), *got.Attempts[1].StartedAt)
	assert.Equal(t, []string{plays.TopicQueued}, outboxTopicsOf(t, s), "only the one that was queued told anyone")
}

func TestPlayAttemptsRepo_Spent_AreThePressesThatStartNoMore(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	for id, ticket := range map[string]string{"at-stopped": "a", "at-cancelled": "b", "at-done": "c", "at-going": "goal"} {
		pressAttempts(t, s, id, ticket, 3, boardAt)
	}
	runAttempt(t, s, "at-stopped", 1, "a", plays.TrailInterrupted)
	execSQL(t, s, `UPDATE play_queue SET status = 'cancelled' WHERE id = 'at-cancelled-q1'; UPDATE tickets SET status = 'p1-done' WHERE id = 'c'`)
	spent, err := s.Attempts.Spent(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"at-stopped", "at-cancelled", "at-done"}, attemptsIDs(spent))
	assert.Equal(t, "p-1", spent[0].ProjectID)

	for _, a := range spent {
		require.NoError(t, s.Attempts.End(ctx, a.ID, noticeOf("e-"+a.ID, plays.TopicAttemptsChanged)))
	}
	spent, err = s.Attempts.Spent(ctx)
	require.NoError(t, err)
	assert.Empty(t, spent)
	assert.Len(t, outboxTopicsOf(t, s), 3)
}

func TestPlayAttemptsRepo_Keep_PutsTheOthersAwayAndUnkeepBringsThemBack(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	pressAttempts(t, s, "at-1", "a", 2, boardAt)
	first := runAttempt(t, s, "at-1", 1, "a", plays.TrailDone)
	_, err := s.Attempts.Enqueue(ctx, attemptItem("at-1", 2, "a"))
	require.NoError(t, err)
	second := runAttempt(t, s, "at-1", 2, "a", plays.TrailDone)
	execSQL(t, s, `
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, agent_thread_id, agent_seen, created_at, updated_at) VALUES ('conv-1', 'ws-1', 'ticket', 'a', 'alice', 'session-at-1-run2', '{"since":"m-9"}', 1, 1);
UPDATE play_trails SET harness_session_id = 'session-' || id, conversation_id = 'conv-1'`)
	state := func() (thread, seen string, archived []bool) {
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT agent_thread_id, agent_seen FROM conversations WHERE id = 'conv-1'`).Scan(&thread, &seen))
		a, err := s.Attempts.Get(ctx, "at-1")
		require.NoError(t, err)
		return thread, seen, []bool{a.Attempts[0].Archived, a.Attempts[1].Archived}
	}

	rev, err := s.Attempts.Keep(ctx, "at-1", first, noticeOf("e-1", plays.TopicAttemptsChanged))
	require.NoError(t, err)
	thread, seen, archived := state()
	assert.Equal(t, "session-"+first, thread, "the ticket's thread goes on with the one kept")
	assert.JSONEq(t, `{"since":""}`, seen, "which has read nothing yet")
	assert.Equal(t, []bool{false, true}, archived)
	_, err = s.Attempts.Keep(ctx, "at-1", second)
	require.ErrorIs(t, err, apperrs.ErrConflict, "one is kept already")

	prs := []plays.AttemptPR{{Owner: "acme", Repo: "web", Number: 12}}
	recorded, err := s.Attempts.RecordClosedPRs(ctx, "at-1", rev, prs)
	require.NoError(t, err)
	assert.True(t, recorded)
	recorded, err = s.Attempts.RecordClosedPRs(ctx, "at-1", rev-1, nil)
	require.NoError(t, err)
	assert.False(t, recorded, "the press moved on")

	next, closed, err := s.Attempts.Unkeep(ctx, "at-1", noticeOf("e-2", plays.TopicAttemptsChanged))
	require.NoError(t, err)
	assert.Greater(t, next, rev)
	assert.Equal(t, prs, closed)
	thread, _, archived = state()
	assert.Equal(t, "session-"+second, thread, "the newest again")
	assert.Equal(t, []bool{false, false}, archived)
	_, _, err = s.Attempts.Unkeep(ctx, "at-1")
	require.ErrorIs(t, err, apperrs.ErrConflict, "none is kept")
}

func TestPlayAttemptsRepo_Keep_LeavesAThreadThatMovedOnAlone(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	pressAttempts(t, s, "at-1", "a", 2, boardAt)
	run := runAttempt(t, s, "at-1", 1, "a", plays.TrailDone)
	execSQL(t, s, `
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, agent_thread_id, created_at, updated_at) VALUES ('conv-1', 'ws-1', 'ticket', 'a', 'alice', 'session-newer', 1, 1);
UPDATE play_trails SET harness_session_id = 'session-1', conversation_id = 'conv-1'`)
	_, err := s.Attempts.Keep(t.Context(), "at-1", run)
	require.NoError(t, err)
	var thread string
	require.NoError(t, s.db.QueryRow(`SELECT agent_thread_id FROM conversations WHERE id = 'conv-1'`).Scan(&thread))
	assert.Equal(t, "session-newer", thread)
}

func TestPlayAttemptsRepo_ListByTicket_NewestFirstEachWithItsOwnRuns(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	for i, id := range []string{"at-1", "at-2", "at-3"} {
		pressAttempts(t, s, id, "a", 2, boardAt.Add(time.Duration(i)*time.Hour))
		runAttempt(t, s, id, 1, "a", plays.TrailInterrupted)
		require.NoError(t, s.Attempts.End(ctx, id))
	}
	pressAttempts(t, s, "at-other", "b", 2, boardAt)
	got, err := s.Attempts.ListByTicket(ctx, "a", 2)
	require.NoError(t, err)
	assert.Equal(t, []string{"at-3", "at-2"}, attemptsIDs(got))
	assert.Equal(t, []string{"at-3-run1", "at-2-run1"}, []string{got[0].Attempts[0].TrailID, got[1].Attempts[0].TrailID})
	got, err = s.Attempts.ListByTicket(ctx, "c", 2)
	require.NoError(t, err)
	assert.Equal(t, []*plays.Attempts{}, got)
}

func TestPlayAttemptsRepo_APressThatCannotBeReadIsAnErrorNamingIt(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	pressAttempts(t, s, "at-1", "a", 2, boardAt)
	pressAttempts(t, s, "at-2", "b", 2, boardAt)
	runAttempt(t, s, "at-1", 1, "a", plays.TrailDone)
	runAttempt(t, s, "at-2", 1, "b", plays.TrailInterrupted)
	_, err := s.Attempts.Keep(ctx, "at-2", "at-2-run1")
	require.NoError(t, err)
	execSQL(t, s, `UPDATE play_attempts SET press = '{', closed_prs = '{', open = 1`)
	for name, read := range map[string]func() error{
		"get":    func() error { _, err := s.Attempts.Get(ctx, "at-1"); return err },
		"list":   func() error { _, err := s.Attempts.ListByTicket(ctx, "a", 5); return err },
		"due":    func() error { _, err := s.Attempts.Due(ctx); return err },
		"spent":  func() error { _, err := s.Attempts.Spent(ctx); return err },
		"queue":  func() error { _, err := s.Attempts.Enqueue(ctx, attemptItem("at-1", 2, "a")); return err },
		"unkeep": func() error { _, _, err := s.Attempts.Unkeep(ctx, "at-2"); return err },
	} {
		require.ErrorContains(t, read(), "attempts at-", name)
	}
	kept := 0
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM play_attempts WHERE kept_trail_id = 'at-2-run1'`).Scan(&kept))
	assert.Equal(t, 1, kept, "what could not be taken back whole is still kept")
}

func TestPlayAttemptsRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	pressAttempts(t, s, "at-1", "a", 3, boardAt)
	pressAttempts(t, s, "at-kept", "b", 2, boardAt)
	run := runAttempt(t, s, "at-1", 1, "a", plays.TrailDone)
	kept := runAttempt(t, s, "at-kept", 1, "b", plays.TrailDone)
	_, err := s.Attempts.Keep(t.Context(), "at-kept", kept)
	require.NoError(t, err)
	execSQL(t, s, `
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, agent_thread_id, created_at, updated_at) VALUES ('conv-1', 'ws-1', 'ticket', 'a', 'alice', 'session-old', 1, 1);
UPDATE play_trails SET harness_session_id = 'session-1', conversation_id = 'conv-1' WHERE id = 'at-1-run1'`)
	old := newTestTrail("old", boardAt)
	old.TargetID, old.State, old.AttemptsID, old.Attempt = "a", plays.TrailDone, "at-1", 1
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), old))
	execSQL(t, s, `UPDATE play_trails SET harness_session_id = 'session-old' WHERE id = 'old'`)
	note := noticeOf("e-1", plays.TopicAttemptsChanged)
	create := func(ctx context.Context) error {
		_, err := s.Attempts.Create(ctx, newTestAttempts("at-2", "c", 2, boardAt), attemptItem("at-2", 1, "c"), note)
		return err
	}
	enqueue := func(ctx context.Context) error {
		_, err := s.Attempts.Enqueue(ctx, attemptItem("at-1", 2, "a"), note)
		return err
	}
	keep := func(ctx context.Context) error { _, err := s.Attempts.Keep(ctx, "at-1", run, note); return err }
	unkeep := func(ctx context.Context) error { _, _, err := s.Attempts.Unkeep(ctx, "at-kept", note); return err }
	assertNothingLeft(t, s, []string{"play_attempts", "play_queue", "play_trails", "conversations"}, []brokenWrite{
		{"create", "INSERT ON play_queue", create},
		{"create", "INSERT ON play_attempts", create},
		{"create", "UPDATE ON play_queue", create},
		{"create", "INSERT ON outbox", create},
		{"enqueue", "INSERT ON play_queue", enqueue},
		{"enqueue", "UPDATE ON play_queue", enqueue},
		{"enqueue", "INSERT ON outbox", enqueue},
		{"keep", "UPDATE ON play_attempts", keep},
		{"keep", "UPDATE ON play_trails", keep},
		{"keep", "UPDATE ON conversations", keep},
		{"keep", "INSERT ON outbox", keep},
		{"unkeep", "UPDATE ON play_attempts", unkeep},
		{"unkeep", "UPDATE ON play_trails", unkeep},
		{"end", "UPDATE ON play_attempts", func(ctx context.Context) error { return s.Attempts.End(ctx, "at-1", note) }},
		{"end", "INSERT ON outbox", func(ctx context.Context) error { return s.Attempts.End(ctx, "at-1", note) }},
		{"closed pull requests", "UPDATE ON play_attempts", func(ctx context.Context) error {
			_, err := s.Attempts.RecordClosedPRs(ctx, "at-kept", 1, nil)
			return err
		}},
	})
}
