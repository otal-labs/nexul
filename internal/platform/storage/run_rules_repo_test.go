package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
)

func newTestRunRule(id, workspaceID, projectID string, at time.Time) plays.RunRule {
	return plays.RunRule{Rule: toolrules.Rule{ID: id, Kind: toolrules.KindCommand, Pattern: "git push * master"}, WorkspaceID: workspaceID, ProjectID: projectID, CreatedBy: "alice", CreatedAt: at}
}

func TestRunRulesRepo_AWorkspaceSeesItsOwnRules(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	require.NoError(t, s.Workspaces.Create(ctx, newTestWorkspace("ws-2", "Beta")))
	everywhere, oneProject := newTestRunRule("r-1", "ws-1", "", boardAt.Add(time.Hour)), newTestRunRule("r-2", "ws-1", "p-1", boardAt)
	for i, rule := range []plays.RunRule{everywhere, oneProject, newTestRunRule("r-3", "ws-2", "", boardAt)} {
		require.NoError(t, s.RunRules.AddRunRule(ctx, rule, noticeOf(string(rune('a'+i)), plays.TopicRulesChanged)))
	}
	got, err := s.RunRules.ListRunRules(ctx, "ws-1")
	require.NoError(t, err)
	assert.Equal(t, []plays.RunRule{oneProject, everywhere}, got)
	one, err := s.RunRules.GetRunRule(ctx, "r-2")
	require.NoError(t, err)
	assert.Equal(t, oneProject, one)

	require.NoError(t, s.RunRules.RemoveRunRule(ctx, "r-2", noticeOf("d", plays.TopicRulesChanged)))
	_, err = s.RunRules.GetRunRule(ctx, "r-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, s.RunRules.RemoveRunRule(ctx, "r-2", noticeOf("e", plays.TopicRulesChanged)), apperrs.ErrNotFound)
	require.ErrorIs(t, s.RunRules.AddRunRule(ctx, newTestRunRule("r-4", "ws-1", "gone", boardAt), noticeOf("f", plays.TopicRulesChanged)), apperrs.ErrConflict)
	assert.Len(t, outboxTopicsOf(t, s), 4)
}

func TestPairingRepo_RunHold_StandsUntilItEndsOrTheSessionIsHeldAgain(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c-1", "alice", "laptop")))
	require.NoError(t, s.Pairing.CreateComputer(ctx, newTestComputer("c-2", "bob", "desk")))
	held := func(computer, session string) bool {
		on, err := s.Pairing.HasRunHold(ctx, computer, session)
		require.NoError(t, err)
		return on
	}
	require.NoError(t, s.Pairing.AddRunHold(ctx, "c-1", "s-1", boardAt))
	require.NoError(t, s.Pairing.AddRunHold(ctx, "c-1", "s-2", boardAt))
	assert.Equal(t, []bool{true, false}, []bool{held("c-1", "s-1"), held("c-2", "s-1")})
	require.ErrorIs(t, s.Pairing.AddRunHold(ctx, "gone", "s-1", boardAt), apperrs.ErrConflict)

	require.NoError(t, s.Pairing.EndRunHold(ctx, "c-1", "s-1"))
	assert.False(t, held("c-1", "s-1"))
	list := func() []pairing.RunHold {
		got, err := s.Pairing.ListRunHolds(ctx, "c-1")
		require.NoError(t, err)
		return got
	}
	assert.Equal(t, []pairing.RunHold{{Session: "s-1", HeldAt: boardAt, Ended: true}, {Session: "s-2", HeldAt: boardAt}}, list(), "its copy is still to be dropped")
	require.NoError(t, s.Pairing.AddRunHold(ctx, "c-1", "s-1", boardAt.Add(time.Hour)))
	assert.True(t, held("c-1", "s-1"))
	require.NoError(t, s.Pairing.DeleteRunHold(ctx, "c-1", "s-1"))
	assert.Equal(t, []pairing.RunHold{{Session: "s-2", HeldAt: boardAt}}, list())
}

func TestRunRulesRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	require.NoError(t, s.Pairing.CreateComputer(t.Context(), newTestComputer("c-1", "alice", "laptop")))
	require.NoError(t, s.Pairing.AddRunHold(t.Context(), "c-1", "s-1", boardAt))
	require.NoError(t, s.RunRules.AddRunRule(t.Context(), newTestRunRule("r-1", "ws-1", "", boardAt), noticeOf("a", plays.TopicRulesChanged)))
	note := noticeOf("b", plays.TopicRulesChanged)
	remove := func(ctx context.Context) error { return s.RunRules.RemoveRunRule(ctx, "r-1", note) }
	assertNothingLeft(t, s, []string{"run_rules", "run_holds"}, []brokenWrite{
		{"add", "INSERT ON outbox", func(ctx context.Context) error {
			return s.RunRules.AddRunRule(ctx, newTestRunRule("r-2", "ws-1", "", boardAt), note)
		}},
		{"remove", "DELETE ON run_rules", remove},
		{"remove", "INSERT ON outbox", remove},
		{"end the hold", "UPDATE ON run_holds", func(ctx context.Context) error { return s.Pairing.EndRunHold(ctx, "c-1", "s-1") }},
		{"forget the hold", "DELETE ON run_holds", func(ctx context.Context) error { return s.Pairing.DeleteRunHold(ctx, "c-1", "s-1") }},
	})
}
