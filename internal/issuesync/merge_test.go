package issuesync

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// mergeFixture is ticket t-1, filed from the open issue #7, and the ticket t-2 it is merged into.
func mergeFixture(t *testing.T) *fixture {
	t.Helper()
	f := linkedFixture(t)
	f.issues.live[7] = newIssue()
	f.desk.tickets["t-2"] = &fakeTicket{Stage: StageBacklog}
	return f
}

// merge folds t-1 into t-2 as the tickets domain does: closed with no status event, then the event.
func (f *fixture) merge(t *testing.T) {
	t.Helper()
	f.merges["t-1"] = "t-2"
	f.desk.edit("t-1", func(tk *fakeTicket) { tk.Stage = StageDone })
	require.NoError(t, f.svc.MergeChanged(t.Context(), "t-1"))
}

func (f *fixture) unmerge(t *testing.T) {
	t.Helper()
	delete(f.merges, "t-1")
	f.desk.edit("t-1", func(tk *fakeTicket) { tk.Stage = StageBacklog })
	require.NoError(t, f.svc.MergeChanged(t.Context(), "t-1"))
}

// drain runs the push loop until nothing waits; a write GitHub refused is an error it logs and goes on from.
func (f *fixture) drain(t *testing.T) {
	t.Helper()
	for range 40 {
		wait, err := f.svc.Push(t.Context())
		if err != nil {
			t.Log(err)
		}
		if wait < 0 {
			return
		}
		f.now = f.now.Add(wait)
	}
	t.Fatal("the push loop never settled")
}

func (f *fixture) notes() []string {
	var out []string
	for _, n := range f.desk.notes {
		out = append(out, n)
	}
	return out
}

func TestMerge_GitHubRefuses_TheTicketSaysTheIssueIsStillOpen(t *testing.T) {
	f := mergeFixture(t)
	f.github.fail = []error{nil, &apperrs.RefusedElsewhereError{Service: "GitHub", Reason: "Resource not accessible"}}
	f.merge(t)
	f.drain(t)

	assert.Equal(t, "open", f.issues.live[7].State)
	require.Len(t, f.notes(), 1)
	assert.Contains(t, f.notes()[0], "t-1: GitHub issue acme/app#7 is still open")

	f.desk.edit("t-1", func(tk *fakeTicket) { tk.Fields.Title = "Edited while merged" })
	f.changed(t)
	f.now = f.now.Add(Quiet)
	f.drain(t)
	require.Len(t, f.github.updates, 1)
	assert.True(t, f.github.updates[0].KeepState, "a later edit of the merged ticket doesn't close the issue behind the note's back")

	f.unmerge(t)
	f.drain(t)
	assert.Equal(t, []int64{7001}, f.github.removed, "the comment calling an open issue closed goes")
	assert.Empty(t, f.repo.merges)
}

func TestMerge_LostAnswers_CommentAndCloseOnce(t *testing.T) {
	f := mergeFixture(t)
	timeout := apperrs.Retryable(assert.AnError)
	f.github.fail, f.github.accept = []error{timeout, timeout}, true
	f.merge(t)
	f.drain(t)
	require.NoError(t, f.svc.MergeChanged(t.Context(), "t-1"), "the event delivered again")
	f.drain(t)

	assert.Len(t, f.github.posted, 1)
	assert.Equal(t, []string{"closed"}, f.github.states)

	f.unmerge(t)
	f.drain(t)
	assert.Equal(t, "open", f.issues.live[7].State, "the close whose answer was lost is still known as Nexul's own")
}

func TestMerge_WritesNothing(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, f *fixture){
		"for a repository whose sync is off": func(_ *testing.T, f *fixture) {
			sy := onSync()
			sy.Enabled = false
			f.repo.syncs["acme/app"] = sy
		},
		"for a paused issue": func(t *testing.T, f *fixture) {
			handle(t, f, "unlabeled", newIssue(withLabels("bug"), later(time.Minute)))
		},
		"for a ticket with no issue": func(_ *testing.T, f *fixture) { clear(f.repo.links) },
		"for an issue closed already": func(_ *testing.T, f *fixture) {
			f.issues.live[7] = newIssue(closed("completed"), func(i *Issue) { i.ClosedAt, i.ClosedBy = issueTime, "nexul-app[bot]" })
		},
		"for an issue still waiting to be made": func(t *testing.T, f *fixture) {
			clear(f.repo.links)
			f.changed(t, DefaultLabel)
			f.now = f.now.Add(Quiet)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := mergeFixture(t)
			setup(t, f)
			f.merge(t)
			f.drain(t)
			assert.Zero(t, f.github.writes())

			f.unmerge(t)
			f.drain(t)
			assert.Empty(t, f.github.states, "an un-merge opens only what the merge closed")
		})
	}
}

// Who reads an issue is not who reads a ticket, so the comment names an issue only where the same people can open it.
func TestMerge_CommentNamesTheKeptIssueOnlyToThoseWhoCanReadIt(t *testing.T) {
	kept := func(repo string) func(*fixture) {
		return func(f *fixture) {
			f.repo.links[linkKey{"acme", repo, 12}] = Link{Owner: "acme", Repo: repo, IssueNumber: 12, TicketID: "t-2"}
		}
	}
	for name, tt := range map[string]struct {
		setup func(*fixture)
		want  string
	}{
		"no issue on the kept ticket": {func(*fixture) {}, "Closed as a duplicate.\n"},
		"the same repository":         {kept("app"), "Closed as a duplicate of #12.\n"},
		"a public repository": {func(f *fixture) {
			kept("site")(f)
			f.repos["acme/site"], f.issues.public["acme/site"] = "p-1", true
		}, "Closed as a duplicate of acme/site#12.\n"},
		"a private repository": {func(f *fixture) {
			kept("site")(f)
			f.repos["acme/site"] = "p-1"
		}, "Closed as a duplicate.\n"},
		"a public repository now another project's": {func(f *fixture) {
			kept("other")(f)
			f.issues.public["acme/other"] = true
		}, "Closed as a duplicate.\n"},
		"a public repository no longer attached": {func(f *fixture) {
			kept("gone")(f)
			f.issues.public["acme/gone"] = true
		}, "Closed as a duplicate.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			f := mergeFixture(t)
			tt.setup(f)
			f.merge(t)
			f.drain(t)
			require.Len(t, f.github.posted, 1)
			assert.Contains(t, f.github.posted[0], tt.want)
			assert.NotContains(t, f.github.posted[0], "t-2")
		})
	}
}

func TestUnmerge_AnIssueSomeoneElseChanged_StaysClosed(t *testing.T) {
	f := mergeFixture(t)
	f.merge(t)
	f.drain(t)
	f.issues.live[7] = newIssue(closed("not_planned"), func(i *Issue) { i.ClosedAt, i.ClosedBy = f.now.Add(time.Hour), "alice-gh" })
	f.unmerge(t)
	f.drain(t)

	assert.Equal(t, []string{"closed"}, f.github.states)
	require.Len(t, f.notes(), 1)
	assert.Contains(t, f.notes()[0], "stays closed")

	edit := func(change func(*fakeTicket)) IssueWrite {
		f.desk.edit("t-1", change)
		f.changed(t)
		f.now = f.now.Add(Quiet)
		f.drain(t)
		return f.github.updates[len(f.github.updates)-1]
	}
	assert.True(t, edit(func(tk *fakeTicket) { tk.Fields.Title = "Edited after" }).KeepState, "an edit of the open ticket doesn't reopen it either")
	written := len(f.github.updates)
	edit(func(tk *fakeTicket) { tk.Stage = StageDone })
	assert.Empty(t, f.repo.merges, "once the ticket is done the two agree")
	assert.Len(t, f.github.updates, written)
	assert.False(t, edit(func(tk *fakeTicket) { tk.Stage = StageBacklog }).KeepState, "and the ticket drives the issue again")
}

func TestUnmerge_ATicketDoneMeanwhile_KeepsItsIssueClosed(t *testing.T) {
	t.Run("closed by the merge", func(t *testing.T) {
		f := mergeFixture(t)
		f.merge(t)
		f.drain(t)
		f.unmerge(t)
		f.desk.edit("t-1", func(tk *fakeTicket) { tk.Stage = StageDone })
		f.drain(t)
		assert.Equal(t, []string{"closed"}, f.github.states)
		assert.Empty(t, f.repo.merges)
	})
	t.Run("still open, as GitHub refused the merge's close", func(t *testing.T) {
		f := mergeFixture(t)
		f.github.fail = []error{&apperrs.RefusedElsewhereError{Service: "GitHub", Reason: "no"}}
		f.merge(t)
		f.drain(t)
		f.unmerge(t)
		f.desk.edit("t-1", func(tk *fakeTicket) { tk.Stage = StageDone })
		f.changed(t)
		f.now = f.now.Add(Quiet)
		f.drain(t)
		require.Len(t, f.github.updates, 1)
		assert.True(t, f.github.updates[0].Closed)
		assert.False(t, f.github.updates[0].KeepState)
	})
}

// The answer to the comment was lost, so only its marker says it is there.
func TestUnmerge_BeforeALostCommentIsRetried_TakesItBack(t *testing.T) {
	f := mergeFixture(t)
	f.github.fail, f.github.accept = []error{apperrs.Retryable(assert.AnError)}, true
	f.merge(t)
	f.push(t)
	require.Len(t, f.github.posted, 1)
	f.unmerge(t)
	f.drain(t)
	assert.Equal(t, []int64{7001}, f.github.removed)
	assert.Empty(t, f.github.states)
}

// Someone else closed the issue, and the un-merge can't look at it; the edit that comes once it can must not reopen it.
func TestUnmerge_ThatCannotBeWritten_LeavesTheStateToWhoeverSetIt(t *testing.T) {
	for name, tt := range map[string]struct{ off, on func(f *fixture) }{
		"the sync is off": {
			func(f *fixture) { sy := onSync(); sy.Enabled = false; f.repo.syncs["acme/app"] = sy },
			func(f *fixture) { f.repo.syncs["acme/app"] = onSync() },
		},
		"the App has no access": {
			func(f *fixture) { delete(f.issues.live, 7) },
			func(*fixture) {},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := mergeFixture(t)
			f.merge(t)
			f.drain(t)
			theirs := newIssue(closed("not_planned"), func(i *Issue) { i.ClosedAt, i.ClosedBy = f.now.Add(time.Hour), "alice-gh" })
			f.issues.live[7] = theirs
			tt.off(f)
			f.unmerge(t)
			f.drain(t)
			require.Len(t, f.notes(), 1)
			assert.Contains(t, f.notes()[0], "was not opened again")

			tt.on(f)
			f.issues.live[7] = theirs
			f.desk.edit("t-1", func(tk *fakeTicket) { tk.Fields.Title = "Renamed" })
			f.changed(t)
			f.now = f.now.Add(Quiet)
			f.drain(t)
			require.Len(t, f.github.updates, 1)
			assert.True(t, f.github.updates[0].KeepState)
		})
	}
}

func TestMerge_AnIssueReopenedBeforeTheRetry_IsNotClosedAgain(t *testing.T) {
	f := mergeFixture(t)
	f.github.fail, f.github.accept = []error{nil, apperrs.Retryable(assert.AnError)}, true
	f.merge(t)
	for len(f.github.states) == 0 {
		f.now = f.now.Add(f.push(t))
	}
	f.issues.live[7] = newIssue(func(i *Issue) { i.StateReason, i.UpdatedAt = "reopened", f.now.Add(time.Second) })
	f.drain(t)
	assert.Equal(t, []string{"closed"}, f.github.states)
	require.Len(t, f.notes(), 1)
	assert.Contains(t, f.notes()[0], "someone reopened it")
}

// GitHub goes on calling an issue reopened long after it was, which says nothing about a close that never landed.
func TestMerge_AnIssueReopenedLongBefore_IsClosedOnTheRetry(t *testing.T) {
	f := mergeFixture(t)
	f.issues.live[7] = newIssue(func(i *Issue) { i.StateReason = "reopened" })
	f.github.fail = []error{nil, apperrs.Retryable(assert.AnError)}
	f.merge(t)
	f.issues.afterRead = func() {
		i := f.issues.live[7]
		i.UpdatedAt = f.now.Add(time.Second)
		f.issues.live[7] = i
	}
	f.drain(t)
	assert.Equal(t, []string{"closed"}, f.github.states)
	assert.Empty(t, f.notes())
}

func TestUnmerge_AnIssueSomeoneClosedJustBeforeNexul_StaysClosed(t *testing.T) {
	f := mergeFixture(t)
	f.issues.afterRead = func() {
		if len(f.github.posted) > 0 {
			f.issues.live[7] = newIssue(closed("completed"), func(i *Issue) { i.ClosedAt, i.ClosedBy = issueTime, "alice-gh" })
		}
	}
	f.merge(t)
	f.drain(t)
	f.issues.afterRead = nil
	f.unmerge(t)
	f.drain(t)
	assert.Equal(t, "closed", f.issues.live[7].State)
	assert.Contains(t, f.notes()[0], "stays closed")
}

func TestUnmerge_ReopensOnceAndTheEchoesChangeNothing(t *testing.T) {
	f := mergeFixture(t)
	f.merge(t)
	f.drain(t)
	applied := f.desk.applied
	// The sweep lists the issue with no sender to skip, so only the stored hashes know the echo.
	f.issues.pages[1] = []Issue{f.issues.live[7]}
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	f.unmerge(t)
	f.drain(t)
	f.issues.pages[1] = []Issue{f.issues.live[7]}
	require.NoError(t, f.svc.Sweep(t.Context(), true))
	f.changed(t)
	f.now = f.now.Add(Quiet)
	f.drain(t)

	assert.Equal(t, []string{"closed", "open"}, f.github.states)
	assert.Equal(t, applied, f.desk.applied, "neither the close nor the reopening comes back as a change")
	assert.Equal(t, StageBacklog, f.desk.tickets["t-1"].Stage)
	assert.Empty(t, f.github.updates, "the ticket is in step, so nothing is written")
	assert.Empty(t, f.repo.merges)

	f.merge(t)
	f.drain(t)
	assert.Len(t, f.github.posted, 2, "merging again says so again")
}

// An edit made on GitHub whose webhook is still on its way is not swallowed by recording Nexul's own close.
func TestMerge_AnEditOnItsWayFromGitHubStillArrives(t *testing.T) {
	f := mergeFixture(t)
	edited := newIssue(withTitle("Renamed on GitHub"), later(time.Minute))
	f.issues.live[7] = edited
	f.merge(t)
	f.drain(t)
	handle(t, f, "edited", edited)
	assert.Equal(t, "Renamed on GitHub", f.desk.tickets["t-1"].Fields.Title)
}
