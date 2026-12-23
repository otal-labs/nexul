package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/newservice"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func newTestService(id, projectID, userID string, status newservice.Status) newservice.Run {
	return newservice.Run{
		ID: id, ProjectID: projectID, UserID: userID, Answers: newservice.Answers{Template: "acme/template", Name: "shop", Port: 8080},
		Steps: []newservice.Step{{Kind: "repository", Status: newservice.StatusDone, Ref: "acme/shop"}, {Kind: "stack", Status: status}}, CreatedAt: boardAt, UpdatedAt: boardAt,
	}
}

func TestNewServicesRepo_SaveIsReadBackAndOneThatIsGoneIsNotFound(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	n := newTestService("n-1", "p-1", "alice", newservice.StatusWaiting)
	require.NoError(t, s.NewServices.Create(ctx, n, noticeOf("e-1", newservice.TopicChanged)))
	got, err := s.NewServices.Get(ctx, "n-1")
	require.NoError(t, err)
	assert.Equal(t, n, got)

	n.Steps[1] = newservice.Step{Kind: "stack", Status: newservice.StatusFailed, Error: "no machine"}
	n.AskedAt, n.UpdatedAt = boardAt.Add(1500*time.Millisecond), boardAt.Add(time.Minute)
	require.NoError(t, s.NewServices.Save(ctx, n, noticeOf("e-2", newservice.TopicChanged)))
	got, err = s.NewServices.Get(ctx, "n-1")
	require.NoError(t, err)
	assert.Equal(t, n, got)

	require.NoError(t, s.NewServices.Delete(ctx, "n-1", noticeOf("e-3", newservice.TopicChanged)))
	late := noticeOf("e-4", newservice.TopicChanged)
	_, err = s.NewServices.Get(ctx, "n-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, s.NewServices.Save(ctx, n, late), apperrs.ErrNotFound)
	require.ErrorIs(t, s.NewServices.Delete(ctx, "n-1", late), apperrs.ErrNotFound)
	require.ErrorIs(t, s.NewServices.Create(ctx, newTestService("n-2", "gone", "alice", newservice.StatusWaiting), late), apperrs.ErrConflict)
	assert.Len(t, outboxTopicsOf(t, s), 3)
}

func TestNewServicesRepo_ListUnfinished_ThePersonsOwnNewestFirst(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	create := func(n newservice.Run) {
		require.NoError(t, s.NewServices.Create(ctx, n, noticeOf("e-"+n.ID, newservice.TopicChanged)))
	}
	for _, id := range []string{"n-1", "n-2", "n-3"} {
		create(newTestService(id, "p-1", "alice", newservice.StatusRunning))
	}
	create(newTestService("n-4", "p-1", "bob", newservice.StatusRunning))
	create(newTestService("n-5", "p-2", "alice", newservice.StatusRunning))
	finished := newTestService("n-3", "p-1", "alice", newservice.StatusDone)
	require.NoError(t, s.NewServices.Save(ctx, finished, noticeOf("e-done", newservice.TopicChanged)))
	unfinished := func(limit int) []string {
		runs, err := s.NewServices.ListUnfinished(ctx, "p-1", "alice", limit)
		require.NoError(t, err)
		ids := []string{}
		for _, n := range runs {
			ids = append(ids, n.ID)
		}
		return ids
	}
	assert.Equal(t, []string{"n-2", "n-1"}, unfinished(5))
	assert.Equal(t, []string{"n-2"}, unfinished(1))

	_, err := s.NewServices.Get(ctx, "n-3")
	require.NoError(t, err, "a finished one stays until the next is started")
	create(newTestService("n-6", "p-1", "alice", newservice.StatusWaiting))
	_, err = s.NewServices.Get(ctx, "n-3")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	for column, want := range map[string]string{"steps": "decode steps of new service n-", "answers": "decode answers of new service n-"} {
		execSQL(t, s, `UPDATE new_services SET `+column+` = '{'`)
		_, err := s.NewServices.ListUnfinished(ctx, "p-1", "alice", 5)
		require.ErrorContains(t, err, want)
		execSQL(t, s, `UPDATE new_services SET answers = '{}', steps = '[]'`)
	}
}

func TestNewServicesRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	require.NoError(t, s.NewServices.Create(t.Context(), newTestService("n-1", "p-1", "alice", newservice.StatusDone), noticeOf("e-1", newservice.TopicChanged)))
	done := newTestService("n-1", "p-1", "alice", newservice.StatusDone)
	require.NoError(t, s.NewServices.Save(t.Context(), done, noticeOf("e-2", newservice.TopicChanged)))
	create := func(ctx context.Context) error {
		return s.NewServices.Create(ctx, newTestService("n-2", "p-1", "alice", newservice.StatusWaiting), noticeOf("e-3", newservice.TopicChanged))
	}
	assertNothingLeft(t, s, []string{"new_services"}, []brokenWrite{
		{"create, which drops the finished", "DELETE ON new_services", create},
		{"create, the finished dropped", "INSERT ON new_services", create},
		{"create", "INSERT ON outbox", create},
	})
}
