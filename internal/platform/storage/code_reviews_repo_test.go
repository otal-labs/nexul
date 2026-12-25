package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/codereview"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
)

var fixedNow = time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)

func mustCreateTicket(t *testing.T, s *Store, id string) string {
	t.Helper()
	ctx := context.Background()
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	tk, err := svc.Create(ctx, "project-general", "ticket "+id, "", "", "")
	require.NoError(t, err)
	return tk.ID
}

func validReview(id string, number int) *codereview.CodeReview {
	return &codereview.CodeReview{
		ID:        id,
		PRNumber:  number,
		Repo:      "acme/app",
		Status:    codereview.StatusPending,
		CreatedAt: fixedNow,
	}
}

func TestCodeReviewsRepo_CreateAndGet(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	t.Run("round trips a review", func(t *testing.T) {
		rv := validReview("r-1", 42)
		require.NoError(t, s.CodeReviews.Create(ctx, rv))

		got, err := s.CodeReviews.Get(ctx, "r-1")
		require.NoError(t, err)
		assert.Equal(t, "r-1", got.ID)
		assert.Equal(t, 42, got.PRNumber)
		assert.Equal(t, "acme/app", got.Repo)
		assert.Equal(t, codereview.StatusPending, got.Status)
		assert.Equal(t, fixedNow, got.CreatedAt)
	})

	t.Run("duplicate pr is a no-op", func(t *testing.T) {
		require.NoError(t, s.CodeReviews.Create(ctx, validReview("r-2", 43)))
		dup := validReview("r-2b", 43)
		require.NoError(t, s.CodeReviews.Create(ctx, dup))

		var n int
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM code_reviews WHERE repo = 'acme/app' AND pr_number = 43`).Scan(&n))
		assert.Equal(t, 1, n, "redelivered create must stay idempotent")
	})
}

func TestCodeReviewsRepo_UpdateStatus(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	require.NoError(t, s.CodeReviews.Create(ctx, validReview("r-1", 42)))

	t.Run("persists status and reviewer", func(t *testing.T) {
		moved, err := s.CodeReviews.UpdateStatus(ctx, "r-1", codereview.StatusApproved, "alice")
		require.NoError(t, err)
		assert.True(t, moved)
		got, err := s.CodeReviews.Get(ctx, "r-1")
		require.NoError(t, err)
		assert.Equal(t, codereview.StatusApproved, got.Status)
		assert.Equal(t, "alice", got.Reviewer)
	})

	t.Run("a merge is final, and what comes after it is not announced", func(t *testing.T) {
		moved, err := s.CodeReviews.UpdateStatus(ctx, "r-1", codereview.StatusMerged, "")
		require.NoError(t, err)
		require.True(t, moved)
		moved, err = s.CodeReviews.UpdateStatus(ctx, "r-1", codereview.StatusChangesRequested, "alice", eventbus.OutboxEvent{ID: "e-late", Topic: codereview.TopicStatusChanged, Payload: codereview.StatusChangedEvent{ID: "r-1"}})
		require.NoError(t, err)
		assert.False(t, moved)
		got, err := s.CodeReviews.Get(ctx, "r-1")
		require.NoError(t, err)
		assert.Equal(t, codereview.StatusMerged, got.Status)
		pending, err := s.Outbox.Unpublished(ctx, 10)
		require.NoError(t, err)
		assert.Empty(t, pending)
	})

	t.Run("missing review is not found", func(t *testing.T) {
		_, err := s.CodeReviews.UpdateStatus(ctx, "nope", codereview.StatusMerged, "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
}

func TestCodeReviewsRepo_List(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	t1 := mustCreateTicket(t, s, "1")
	t2 := mustCreateTicket(t, s, "2")

	require.NoError(t, s.CodeReviews.Create(ctx, validReview("r-1", 42)))
	require.NoError(t, s.CodeReviews.Create(ctx, validReview("r-2", 43)))
	_, err := s.CodeReviews.UpdateStatus(ctx, "r-2", codereview.StatusMerged, "")
	require.NoError(t, err)

	t.Run("lists by ticket through the pr links", func(t *testing.T) {
		require.NoError(t, s.Tickets.LinkPR(ctx, t1, tickets.PRRef{Owner: "acme", Repo: "app", Number: 42}, tickets.PRStateOpen))
		require.NoError(t, s.Tickets.LinkPR(ctx, t2, tickets.PRRef{Owner: "acme", Repo: "app", Number: 42}, tickets.PRStateOpen))
		rs, err := s.CodeReviews.ListByTicket(ctx, t1)
		require.NoError(t, err)
		require.Len(t, rs, 1)
		assert.Equal(t, "r-1", rs[0].ID)
	})

	t.Run("lists by pr", func(t *testing.T) {
		rs, err := s.CodeReviews.ListByPR(ctx, "acme/app", 42)
		require.NoError(t, err)
		require.Len(t, rs, 1)
		assert.Equal(t, "r-1", rs[0].ID)
	})

	t.Run("empty for unknown ticket or pr", func(t *testing.T) {
		rs, err := s.CodeReviews.ListByTicket(ctx, "none")
		require.NoError(t, err)
		assert.Empty(t, rs)
		rs, err = s.CodeReviews.ListByPR(ctx, "acme/app", 999)
		require.NoError(t, err)
		assert.Empty(t, rs)
	})
}

func TestCodeReviewsRepo_SetChecks(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	tk := mustCreateTicket(t, s, "1")
	require.NoError(t, s.CodeReviews.Create(ctx, validReview("r-1", 42)))
	require.NoError(t, s.CodeReviews.Create(ctx, validReview("r-2", 43)))
	require.NoError(t, s.Tickets.LinkPR(ctx, tk, tickets.PRRef{Owner: "acme", Repo: "app", Number: 42}, tickets.PRStateOpen))
	require.NoError(t, s.Tickets.LinkPR(ctx, tk, tickets.PRRef{Owner: "acme", Repo: "app", Number: 43}, tickets.PRStateOpen))
	build := codereview.CheckRun{ID: 1, Name: "build", HeadSHA: "a", Status: "completed", Conclusion: "failure", URL: "https://github.com/acme/app/runs/1"}
	lint := codereview.CheckRun{ID: 2, Name: "lint", HeadSHA: "a", Status: "queued"}

	t.Run("an unknown review fails and writes no event", func(t *testing.T) {
		err := s.CodeReviews.SetChecks(ctx, "missing", "", "a", []codereview.CheckRun{build}, eventbus.OutboxEvent{ID: "evt-missing", Topic: codereview.TopicChecksChanged, Payload: map[string]string{}})
		require.Error(t, err)
		var n int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-missing'`).Scan(&n))
		assert.Zero(t, n)
	})

	t.Run("replaces the runs and records the event with them", func(t *testing.T) {
		require.NoError(t, s.CodeReviews.SetChecks(ctx, "r-1", "", "a", []codereview.CheckRun{build, lint}))
		require.NoError(t, s.CodeReviews.SetChecks(ctx, "r-1", "a", "a", []codereview.CheckRun{lint}, eventbus.OutboxEvent{ID: "evt-checks", Topic: codereview.TopicChecksChanged, Payload: map[string]string{}}))
		got, err := s.CodeReviews.Get(ctx, "r-1")
		require.NoError(t, err)
		assert.Equal(t, []codereview.CheckRun{lint}, got.CheckRuns)
		var n int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-checks'`).Scan(&n))
		assert.Equal(t, 1, n)
	})

	t.Run("refuses runs worked out from a head that moved meanwhile", func(t *testing.T) {
		require.ErrorIs(t, s.CodeReviews.SetChecks(ctx, "r-1", "", "b", []codereview.CheckRun{build}), apperrs.ErrConflict)
	})

	t.Run("a ticket's reviews come with their own runs", func(t *testing.T) {
		require.NoError(t, s.CodeReviews.SetChecks(ctx, "r-2", "", "a", []codereview.CheckRun{build}))
		rs, err := s.CodeReviews.ListByTicket(ctx, tk)
		require.NoError(t, err)
		require.Len(t, rs, 2)
		assert.Equal(t, []codereview.CheckRun{lint}, rs[0].CheckRuns)
		assert.Equal(t, []codereview.CheckRun{build}, rs[1].CheckRuns)
		none, err := s.CodeReviews.ListByPR(ctx, "acme/app", 42)
		require.NoError(t, err)
		assert.Equal(t, []codereview.CheckRun{lint}, none[0].CheckRuns)
	})
}

// A connected host is asked for a head's checks whole, and answers may be written in another order than they were asked for.
func TestCodeReviewsRepo_SetHeadChecks_KeepsTheNewestAnswer(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.CodeReviews.Create(ctx, &codereview.CodeReview{ID: "r-1", PRNumber: 1, Repo: "acme@git.example.com/app", Status: codereview.StatusPending, CreatedAt: time.Now()}))
	at := time.Unix(1_800_000_000, 0)
	changed := func(id string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: codereview.TopicChecksChanged, Payload: map[string]string{}}
	}
	onB := codereview.CheckRun{ID: 1, Name: "ci", HeadSHA: "bbb", Status: "completed", Conclusion: "failure"}
	kept, err := s.CodeReviews.SetHeadChecks(ctx, "r-1", "bbb", at.Add(time.Second), []codereview.CheckRun{onB}, changed("e-new"))
	require.NoError(t, err)
	assert.True(t, kept)
	kept, err = s.CodeReviews.SetHeadChecks(ctx, "r-1", "aaa", at, []codereview.CheckRun{{ID: 9, Name: "ci", HeadSHA: "aaa", Status: "completed", Conclusion: "success"}}, changed("e-old"))
	require.NoError(t, err)
	assert.False(t, kept)
	got, err := s.CodeReviews.Get(ctx, "r-1")
	require.NoError(t, err)
	assert.Equal(t, []codereview.CheckRun{onB}, got.CheckRuns)
	var events int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE id LIKE 'e-%'`).Scan(&events))
	assert.Equal(t, 1, events, "an answer that is dropped announces nothing")
}
