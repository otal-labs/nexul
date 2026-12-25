package issuesync

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

func swept(f *fixture, at time.Time) {
	s := f.repo.syncs["acme/app"]
	s.LastSweptAt = &at
	f.repo.syncs["acme/app"] = s
}

func TestSweep_Backfill_LinksTheOpenLabelledIssuesOnce(t *testing.T) {
	f := newFixture(onSync())
	f.issues.pages[1] = []Issue{newIssue()}
	f.issues.next[1] = 2
	f.issues.pages[2] = []Issue{newIssue(func(i *Issue) { i.Number, i.ID = 8, 9002 })}

	require.NoError(t, f.svc.Sweep(t.Context(), false))

	assert.Equal(t, []IssueQuery{{State: "open", Labels: []string{"nexul"}, Page: 1}, {State: "open", Labels: []string{"nexul"}, Page: 2}}, f.issues.queries)
	assert.Len(t, f.desk.tickets, 2)
	assert.Equal(t, f.now, *f.repo.syncs["acme/app"].LastSweptAt)

	handle(t, f, "opened", newIssue())
	require.NoError(t, f.svc.Sweep(t.Context(), false))
	assert.Len(t, f.desk.tickets, 2, "neither the webhook nor a wake after the backfill files the issue again")
	assert.Len(t, f.issues.queries, 2, "a wake sweeps only syncs not yet backfilled")
}

func TestSweep_Backfill_FilesQuietly_ALaterIssueDoesNot(t *testing.T) {
	f := newFixture(onSync())
	for n := range 5 {
		f.issues.pages[1] = append(f.issues.pages[1], newIssue(func(i *Issue) { i.Number, i.ID = 20+n, int64(9100+n) }))
	}

	require.NoError(t, f.svc.Sweep(t.Context(), false))
	handle(t, f, "opened", newIssue(func(i *Issue) { i.Number, i.ID = 40, 9200 }))

	quiet := 0
	for _, tk := range f.desk.tickets {
		if tk.Backfilled {
			quiet++
		}
	}
	assert.Equal(t, []int{6, 5}, []int{len(f.desk.tickets), quiet}, "the 5 backfilled issues file quietly; one opened afterwards does not")
}

func TestSweep_Since_CatchesWhatWebhooksMissed(t *testing.T) {
	f := newFixture(onSync())
	handle(t, f, "opened", newIssue())
	last := issueTime.Add(-time.Hour)
	swept(f, last)
	f.issues.pages[1] = []Issue{newIssue(withLabels("bug"), later(time.Minute)), newIssue(func(i *Issue) { i.Number, i.Title = 9, "New" })}
	f.issues.comments[7] = []Comment{{ID: 41, Body: "Missed comment", Author: "carol-gh"}}

	require.NoError(t, f.svc.Sweep(t.Context(), true))

	assert.Equal(t, []IssueQuery{{State: "all", Since: last, Page: 1}}, f.issues.queries, "every changed issue, labelled or not, so a removed label is seen")
	assert.True(t, f.repo.links[linkKey{"acme", "app", 7}].Paused, "the label removal the webhook missed pauses the issue")
	assert.Len(t, f.desk.tickets, 2, "an issue labelled while its webhook was lost is filed")
	assert.Empty(t, f.desk.messages, "a paused issue's comments wait")

	handle(t, f, "labeled", newIssue(later(2*time.Minute)))
	f.issues.pages[1] = []Issue{newIssue(later(2 * time.Minute))}
	swept(f, last)
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	assert.Equal(t, map[string]string{"m-41": "Missed comment"}, f.desk.messages)
}

func TestSweep_RateLimitLow_RestsUntilTheReset(t *testing.T) {
	f := newFixture(onSync())
	f.issues.rate = Rate{Remaining: 199, Reset: f.now.Add(10 * time.Minute)}
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	assert.Empty(t, f.issues.queries)
	assert.Nil(t, f.repo.syncs["acme/app"].LastSweptAt, "a paused sweep is not recorded, so it resumes from the same point")

	f.issues.rate = Rate{Remaining: 5000}
	f.now = f.now.Add(5 * time.Minute)
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	assert.Empty(t, f.issues.queries, "it still waits for the reset")

	f.now = f.now.Add(6 * time.Minute)
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	assert.Len(t, f.issues.queries, 1)
	assert.NotNil(t, f.repo.syncs["acme/app"].LastSweptAt)
}

func TestSweep_Refused_RestsForTheWaitGitHubGave(t *testing.T) {
	f := newFixture(onSync())
	f.issues.listErr = &apperrs.RetryAfterError{Wait: time.Minute, Err: errors.New("rate limited")}
	require.ErrorIs(t, f.svc.Sweep(t.Context(), true), apperrs.ErrRetryable)
	f.issues.listErr = nil
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	assert.Len(t, f.issues.queries, 1, "no listing while GitHub's wait lasts")
	f.now = f.now.Add(2 * time.Minute)
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	assert.Len(t, f.issues.queries, 2)
}

func TestSweep_OneRepositoryFailing_LeavesTheOthersToRun(t *testing.T) {
	other := onSync()
	other.Repo = "zeta"
	f := newFixture(onSync(), other)
	f.repos["acme/zeta"] = "p-1"
	f.issues.listErr = errors.New("boom")
	err := f.svc.Sweep(t.Context(), true)
	require.ErrorContains(t, err, "acme/app")
	assert.ErrorContains(t, err, "acme/zeta")
	assert.Len(t, f.issues.queries, 2)
}

func TestSweep_OneIssueFailing_LeavesTheOthersToSync(t *testing.T) {
	for name, tc := range map[string]struct {
		why      error
		recorded bool
	}{
		"a failure is tried again from the same point": {errors.New("disk I/O error"), false},
		"a refusal would be one again":                 {apperrs.ErrInvalid, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(onSync())
			last := issueTime.Add(-time.Hour)
			swept(f, last)
			f.issues.pages[1] = []Issue{newIssue(), newIssue(func(i *Issue) { i.Number, i.ID, i.Title = 9, 9009, "New" })}
			f.issues.comments[7] = []Comment{{ID: 41, Body: "Kept out", Author: "carol-gh"}}
			f.desk.unpostable = map[int64]error{41: tc.why}

			require.ErrorIs(t, f.svc.Sweep(t.Context(), true), tc.why)

			assert.Contains(t, f.repo.links, linkKey{"acme", "app", 9})
			assert.Equal(t, tc.recorded, f.repo.syncs["acme/app"].LastSweptAt.After(last))
		})
	}
}

func TestSweep_OneCommentRefused_LeavesTheOnesAfterItToPost(t *testing.T) {
	for name, tc := range map[string]struct {
		second   error
		recorded bool
	}{
		"and the sweep moves on":                             {nil, true},
		"and one that failed beside it is still tried again": {errors.New("disk I/O error"), false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(onSync())
			last := issueTime.Add(-time.Hour)
			swept(f, last)
			f.issues.pages[1] = []Issue{newIssue()}
			f.issues.comments[7] = []Comment{{ID: 41, Body: "Kept out", Author: "carol-gh"}, {ID: 42, Body: "Second", Author: "carol-gh"}, {ID: 43, Body: "Third", Author: "carol-gh"}}
			f.desk.unpostable = map[int64]error{41: apperrs.ErrInvalid, 42: tc.second}

			require.Error(t, f.svc.Sweep(t.Context(), true))

			assert.Equal(t, "Third", f.desk.messages["m-43"])
			assert.Equal(t, tc.recorded, f.repo.syncs["acme/app"].LastSweptAt.After(last), "a sweep on record never lists the comment again")
		})
	}
}

func TestSweep_AnIssueRefused_StillPostsItsComments(t *testing.T) {
	f := newFixture(onSync())
	f.issues.pages[1] = []Issue{newIssue()}
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	f.issues.pages[1] = []Issue{newIssue(func(i *Issue) { i.Title, i.UpdatedAt = "Refused", i.UpdatedAt.Add(time.Hour) })}
	f.issues.comments[7] = []Comment{{ID: 41, Body: "Missed comment", Author: "carol-gh"}}
	f.desk.fail = apperrs.ErrInvalid

	require.ErrorIs(t, f.svc.Sweep(t.Context(), true), apperrs.ErrInvalid)

	assert.Equal(t, "Missed comment", f.desk.messages["m-41"])
}

func TestRunSweepLoop_SweepsAtStartOnCommitsAndOnTheTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(onSync())
		swept(f, issueTime)
		var commits wake.Broadcast
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			f.svc.RunSweepLoop(ctx, commits.Next, slog.New(slog.DiscardHandler))
			close(done)
		}()
		synctest.Wait()
		assert.Equal(t, 1, f.issues.listed(), "every enabled sync sweeps at start")

		commits.Notify()
		synctest.Wait()
		assert.Equal(t, 1, f.issues.listed(), "a commit backfills only what is not yet backfilled")

		time.Sleep(SweepEvery)
		synctest.Wait()
		assert.Equal(t, 2, f.issues.listed(), "the timer sweeps again")

		cancel()
		<-done
	})
}
