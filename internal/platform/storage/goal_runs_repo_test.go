package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/plays"
)

// newGoalStore is newBoardStore with a, b and c split off goal: alice develops a and b, bob c.
func newGoalStore(t *testing.T) *Store {
	t.Helper()
	s := newBoardStore(t)
	execSQL(t, s, `
INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('a', 'parent', 'goal', 1), ('b', 'parent', 'goal', 1), ('c', 'parent', 'goal', 1);
UPDATE tickets SET developer = 'alice' WHERE id IN ('a', 'b');
UPDATE tickets SET developer = 'bob' WHERE id = 'c'`)
	return s
}

func approvalOf(playID string) *plays.GoalApproval {
	return &plays.GoalApproval{GoalID: "goal", PlayID: playID, MaxParallel: 2, ApprovedBy: "alice", ApprovedAt: boardAt}
}

func yesTo(ticketID, personID string) plays.GoalAgreement {
	return plays.GoalAgreement{TicketID: ticketID, GoalID: "goal", PlayID: "play-1", PersonID: personID, At: boardAt}
}

// approveGoal approves goal for play-1 with these yeses.
func approveGoal(t *testing.T, s *Store, yes ...plays.GoalAgreement) {
	t.Helper()
	require.NoError(t, s.Goals.Approve(t.Context(), approvalOf("play-1"), func([]plays.GoalPieceRow) []plays.GoalAgreement { return yes }))
}

func anyPiece(plays.GoalPieceRow) error { return nil }

// agreedBy is whose yes stands on each piece of goal.
func agreedBy(t *testing.T, s *Store) map[string]string {
	t.Helper()
	rows, err := s.Goals.Pieces(t.Context(), "goal")
	require.NoError(t, err)
	out := map[string]string{}
	for _, p := range rows {
		out[p.TicketID] = p.AgreedBy
	}
	return out
}

func duePieces(t *testing.T, s *Store) map[string]plays.DueGoalPiece {
	t.Helper()
	due, err := s.Goals.Due(t.Context())
	require.NoError(t, err)
	out := map[string]plays.DueGoalPiece{}
	for _, d := range due {
		out[d.TicketID] = d
	}
	return out
}

func queueItemIDs(items []*plays.QueueItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

// queuePiece queues the due run of ticketID as id.
func queuePiece(t *testing.T, s *Store, id, ticketID string) *plays.QueueItem {
	t.Helper()
	d, ok := duePieces(t, s)[ticketID]
	require.True(t, ok, "%s is due", ticketID)
	it := newTestQueueItem(id, "", ticketID, d.PersonID, plays.LevelNormal, boardAt.Add(time.Minute))
	queued, err := s.Goals.Enqueue(t.Context(), it, d)
	require.NoError(t, err)
	require.True(t, queued)
	return it
}

func TestGoalRunsRepo_Approve_SavesTheYesesGivenForThePiecesAsTheyStand(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	ctx := t.Context()
	_, err := s.Goals.Approval(ctx, "goal")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	var seen []string
	err = s.Goals.Approve(ctx, approvalOf("play-1"), func(rows []plays.GoalPieceRow) []plays.GoalAgreement {
		for _, p := range rows {
			seen = append(seen, p.TicketID+" of "+p.Developer)
		}
		return []plays.GoalAgreement{yesTo("a", "alice"), yesTo("c", "bob")}
	}, noticeOf("e-1", plays.TopicGoalUpdated))
	require.NoError(t, err)
	assert.Equal(t, []string{"a of alice", "b of alice", "c of bob"}, seen)
	got, err := s.Goals.Approval(ctx, "goal")
	require.NoError(t, err)
	assert.Equal(t, approvalOf("play-1"), got)
	assert.Equal(t, map[string]string{"a": "alice", "b": "", "c": "bob"}, agreedBy(t, s))
	assert.Equal(t, []string{plays.TopicGoalUpdated}, outboxTopicsOf(t, s))

	require.NoError(t, s.Goals.Approve(ctx, approvalOf("play-2"), func([]plays.GoalPieceRow) []plays.GoalAgreement { return nil }))
	assert.Equal(t, map[string]string{"a": "", "b": "", "c": ""}, agreedBy(t, s), "a yes was to the other play")
	approveGoal(t, s)
	assert.Equal(t, map[string]string{"a": "", "b": "", "c": ""}, agreedBy(t, s), "naming it again does not bring the yes back")
	require.ErrorIs(t, s.Goals.Approve(ctx, approvalOf("no-play"), func([]plays.GoalPieceRow) []plays.GoalAgreement { return nil }), apperrs.ErrConflict)
}

func TestGoalRunsRepo_Agree_OnlyToThePieceAndPlayAsTheyStand(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	ctx := t.Context()
	otherPlay, elsewhere := yesTo("a", "alice"), yesTo("far", "alice")
	otherPlay.PlayID = "play-2"
	refused := errors.New("the piece is taken")
	assert.ErrorIs(t, s.Goals.Agree(ctx, yesTo("a", "alice"), anyPiece), apperrs.ErrConflict, "the goal is not approved")
	approveGoal(t, s)
	assert.ErrorIs(t, s.Goals.Agree(ctx, otherPlay, anyPiece), apperrs.ErrConflict)
	assert.ErrorIs(t, s.Goals.Agree(ctx, elsewhere, anyPiece), apperrs.ErrConflict, "no piece of the goal")
	assert.ErrorIs(t, s.Goals.Agree(ctx, yesTo("a", "alice"), func(plays.GoalPieceRow) error { return refused }), refused)
	assert.Empty(t, duePieces(t, s))

	require.NoError(t, s.Goals.Agree(ctx, yesTo("a", "alice"), func(p plays.GoalPieceRow) error {
		assert.Equal(t, "a", p.TicketID)
		return nil
	}, noticeOf("e-1", plays.TopicGoalUpdated)))
	assert.Equal(t, map[string]plays.DueGoalPiece{"a": {TicketID: "a", ProjectID: "p-1", GoalID: "goal", PlayID: "play-1", PlayLabel: "play-1", WorkspaceID: "ws-1", PersonID: "alice"}}, duePieces(t, s))
	assert.Equal(t, []string{plays.TopicGoalUpdated}, outboxTopicsOf(t, s))
}

func TestGoalRunsRepo_Due_NeverAPieceThatIsBlockedDoneOrBusy(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string]string{
		"blocked":               `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('a', 'blocked_by', 'far', 1)`,
		"done":                  `UPDATE tickets SET status = 'p1-done' WHERE id = 'a'`,
		"claimed":               `UPDATE tickets SET claim_id = 'claim-1', claimed_until = 9999999999 WHERE id = 'a'`,
		"its goal done":         `UPDATE tickets SET status = 'p1-done' WHERE id = 'goal'`,
		"its person gone":       `UPDATE users SET account_status = 'disabled' WHERE id = 'alice'`,
		"given to someone else": `UPDATE tickets SET developer = 'bob' WHERE id = 'a'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newGoalStore(t)
			approveGoal(t, s, yesTo("a", "alice"))
			d := duePieces(t, s)["a"]
			require.Equal(t, "alice", d.PersonID)
			execSQL(t, s, setup)
			assert.Empty(t, duePieces(t, s))
			queued, err := s.Goals.Enqueue(t.Context(), newTestQueueItem("q-1", "", "a", "alice", plays.LevelNormal, boardAt), d, noticeOf("e-1", plays.TopicQueued))
			require.NoError(t, err)
			assert.False(t, queued, "it stopped being due since the list was read")
			assert.Empty(t, rowsOf(t, s, []string{"play_queue"}))
		})
	}
}

func TestGoalRunsRepo_Enqueue_SpendsTheYesOnOneRun(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	ctx := t.Context()
	approveGoal(t, s, yesTo("a", "alice"), yesTo("c", "bob"))
	queuePiece(t, s, "q-a", "a")
	assert.NotContains(t, duePieces(t, s), "a")
	got, err := s.Goals.Queued(ctx, "q-a", "a")
	require.NoError(t, err)
	assert.Equal(t, &plays.QueuedGoalPiece{MaxParallel: 2}, got)
	_, err = s.Goals.Queued(ctx, "q-a", "c")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	running := newTestTrail("tr-c", boardAt.Add(-time.Hour))
	running.TargetID, running.State = "c", plays.TrailRunning
	require.NoError(t, s.PlayTrails.CreateTrail(ctx, running))
	execSQL(t, s, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('a', 'blocked_by', 'far', 1)`)
	got, err = s.Goals.Queued(ctx, "q-a", "a")
	require.NoError(t, err)
	assert.Equal(t, &plays.QueuedGoalPiece{MaxParallel: 2, Going: 1, Blocked: true}, got)

	rows, err := s.Goals.Pieces(ctx, "goal")
	require.NoError(t, err)
	require.Len(t, rows, 3)
	assert.Equal(t, []string{"q-a", "play-1", "alice"}, []string{rows[0].QueueItemID, rows[0].QueuePlayID, rows[0].QueuePersonID})
	assert.Equal(t, []string{"far"}, rows[0].BlockedBy)
	assert.Equal(t, plays.TrailRunning, rows[2].TrailState)
	assert.Equal(t, []string{}, rows[2].BlockedBy)
}

func TestGoalRunsRepo_Refuse_KeepsAStandingYesOffThePieceUntilTheyAgree(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	ctx := t.Context()
	approveGoal(t, s)
	_, err := s.Goals.SetOptIn(ctx, "alice", "play-1", true, boardAt)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"a": "alice", "b": "alice", "c": ""}, agreedBy(t, s))
	assert.True(t, duePieces(t, s)["a"].Standing)

	require.NoError(t, s.Goals.Refuse(ctx, "goal", "a", "alice", noticeOf("e-1", plays.TopicGoalUpdated)))
	assert.Equal(t, map[string]string{"a": "", "b": "alice", "c": ""}, agreedBy(t, s))
	assert.Equal(t, []string{plays.TopicGoalUpdated}, outboxTopicsOf(t, s))
	on := yesTo("a", "alice")
	on.OnPiece = true
	require.NoError(t, s.Goals.Agree(ctx, on, anyPiece))
	assert.True(t, duePieces(t, s)["a"].OnPiece)
	assert.False(t, duePieces(t, s)["a"].Standing)
}

func TestGoalRunsRepo_SetOptIn_OffTakesBackWhatItQueued(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	ctx := t.Context()
	approveGoal(t, s, yesTo("b", "alice"))
	optedIn := func(person, play string) bool {
		on, err := s.Goals.OptedIn(ctx, person, play)
		require.NoError(t, err)
		return on
	}
	for range 2 {
		queued, err := s.Goals.SetOptIn(ctx, "alice", "play-1", true, boardAt)
		require.NoError(t, err)
		assert.Empty(t, queued)
	}
	assert.Equal(t, []bool{true, false, false}, []bool{optedIn("alice", "play-1"), optedIn("alice", "play-2"), optedIn("bob", "play-1")})
	queuePiece(t, s, "q-a", "a")
	queuePiece(t, s, "q-b", "b")
	standing, err := s.Goals.Queued(ctx, "q-a", "a")
	require.NoError(t, err)
	assert.True(t, standing.Standing)

	queued, err := s.Goals.SetOptIn(ctx, "alice", "play-1", false, boardAt, noticeOf("e-1", plays.TopicGoalUpdated))
	require.NoError(t, err)
	assert.Equal(t, []string{"q-a"}, queueItemIDs(queued), "the yes given for b is its own")
	assert.False(t, optedIn("alice", "play-1"))
	without, err := s.Goals.WithoutYes(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"q-a"}, queueItemIDs(without))
	_, err = s.Goals.Queued(ctx, "q-a", "a")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, []string{plays.TopicGoalUpdated}, outboxTopicsOf(t, s))
}

func TestGoalRunsRepo_Withdraw_EndsEveryYesAndNamesTheRunsStillQueued(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	ctx := t.Context()
	approveGoal(t, s, yesTo("a", "alice"), yesTo("c", "bob"))
	queuePiece(t, s, "q-a", "a")
	queuePiece(t, s, "q-c", "c")
	execSQL(t, s, `UPDATE play_queue SET status = 'started' WHERE id = 'q-c'`)

	queued, err := s.Goals.Withdraw(ctx, "goal", noticeOf("e-1", plays.TopicGoalUpdated))
	require.NoError(t, err)
	assert.Equal(t, []string{"q-a"}, queueItemIDs(queued))
	_, err = s.Goals.Approval(ctx, "goal")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, map[string]string{"a": "", "b": "", "c": ""}, agreedBy(t, s))

	queued, err = s.Goals.Withdraw(ctx, "goal", noticeOf("e-2", plays.TopicGoalUpdated))
	require.NoError(t, err)
	assert.Empty(t, queued)
	assert.Len(t, outboxTopicsOf(t, s), 1, "a goal with no approval has nothing to tell")
}

func TestGoalRunsRepo_GoalsOfDeveloper_OnlyThoseApprovedWithThePlay(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	approveGoal(t, s)
	want := []plays.GoalChangedEvent{{GoalID: "goal", ProjectID: "p-1", WorkspaceID: "ws-1"}}
	for _, c := range []struct {
		person, play string
		want         []plays.GoalChangedEvent
	}{{"alice", "play-1", want}, {"alice", "play-2", []plays.GoalChangedEvent{}}, {"carol", "play-1", []plays.GoalChangedEvent{}}} {
		got, err := s.Goals.GoalsOfDeveloper(t.Context(), c.person, c.play)
		require.NoError(t, err)
		assert.Equal(t, c.want, got, c.person+" "+c.play)
	}
}

func TestGoalRunsRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newGoalStore(t)
	approveGoal(t, s, yesTo("a", "alice"), yesTo("c", "bob"))
	_, err := s.Goals.SetOptIn(t.Context(), "alice", "play-1", true, boardAt)
	require.NoError(t, err)
	queuePiece(t, s, "q-b", "b")
	require.NoError(t, s.Goals.Refuse(t.Context(), "goal", "c", "alice"))
	given, note := duePieces(t, s)["a"], noticeOf("e-1", plays.TopicGoalUpdated)
	approve := func(ctx context.Context) error {
		return s.Goals.Approve(ctx, approvalOf("play-2"), func([]plays.GoalPieceRow) []plays.GoalAgreement {
			g := yesTo("c", "alice")
			g.PlayID = "play-2"
			return []plays.GoalAgreement{g}
		}, note)
	}
	agree := func(ctx context.Context) error { return s.Goals.Agree(ctx, yesTo("c", "alice"), anyPiece, note) }
	enqueue := func(ctx context.Context) error {
		_, err := s.Goals.Enqueue(ctx, newTestQueueItem("q-a", "", "a", "alice", plays.LevelNormal, boardAt), given, note)
		return err
	}
	withdraw := func(ctx context.Context) error { _, err := s.Goals.Withdraw(ctx, "goal", note); return err }
	refuse := func(ctx context.Context) error { return s.Goals.Refuse(ctx, "goal", "a", "alice", note) }
	optIn := func(person string, on bool) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := s.Goals.SetOptIn(ctx, person, "play-1", on, boardAt, note)
			return err
		}
	}
	assertNothingLeft(t, s, []string{"goal_runs", "goal_run_pieces", "goal_run_refusals", "goal_run_opt_ins", "play_queue"}, []brokenWrite{
		{"approve", "UPDATE ON goal_runs", approve},
		{"approve", "DELETE ON goal_run_pieces", approve},
		{"approve", "INSERT ON goal_run_pieces", approve},
		{"approve", "DELETE ON goal_run_refusals", approve},
		{"approve", "INSERT ON outbox", approve},
		{"agree", "UPDATE ON goal_run_pieces", agree},
		{"agree", "DELETE ON goal_run_refusals", agree},
		{"agree", "INSERT ON outbox", agree},
		{"enqueue", "INSERT ON play_queue", enqueue},
		{"enqueue", "UPDATE ON play_queue", enqueue},
		{"enqueue", "UPDATE ON goal_run_pieces", enqueue},
		{"enqueue", "INSERT ON outbox", enqueue},
		{"withdraw", "DELETE ON goal_runs", withdraw},
		{"withdraw", "INSERT ON outbox", withdraw},
		{"refuse", "DELETE ON goal_run_pieces", refuse},
		{"refuse", "INSERT ON goal_run_refusals", refuse},
		{"refuse", "INSERT ON outbox", refuse},
		{"opt in", "INSERT ON goal_run_opt_ins", optIn("bob", true)},
		{"opt in", "INSERT ON outbox", optIn("bob", true)},
		{"opt out", "DELETE ON goal_run_opt_ins", optIn("alice", false)},
		{"opt out", "DELETE ON goal_run_pieces", optIn("alice", false)},
		{"opt out", "INSERT ON outbox", optIn("alice", false)},
	})
}
