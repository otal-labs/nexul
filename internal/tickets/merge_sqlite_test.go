package tickets_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// person is alice signed in on her own device, the only caller that merges; agent is her token, as an agent holds it.
func person() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice", Session: true})
}

func agent() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice"})
}

type merges struct {
	svc       *tickets.Service
	store     tickets.MergeRepo
	exec      func(stmt string, args ...any)
	dup, keep *tickets.Ticket
}

// newMerges is the tickets service on a real database, with a duplicate and the ticket to keep in project-general.
func newMerges(t *testing.T) merges {
	t.Helper()
	db := migrated.DB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(openGate{})
	svc.SetMerges(s.Tickets)
	m := merges{svc: svc, store: s.Tickets, exec: func(stmt string, args ...any) {
		_, err := db.ExecContext(t.Context(), stmt, args...)
		require.NoError(t, err)
	}}
	m.dup = m.ticket(t, "Login times out on 3G")
	m.keep = m.ticket(t, "Login timeout on slow networks")
	return m
}

func (m merges) ticket(t *testing.T, title string) *tickets.Ticket {
	t.Helper()
	tk, err := m.svc.Create(person(), "project-general", title, "", "", "")
	require.NoError(t, err)
	return tk
}

// TestMerge_ByAnAgent_LeavesAProposalAPersonConfirms holds merging to a person: an agent's call leaves the duplicate
// where it was with a proposal on it, an agent cannot un-merge, and the person's own call merges.
func TestMerge_ByAnAgent_LeavesAProposalAPersonConfirms(t *testing.T) {
	m := newMerges(t)

	got, err := m.svc.Merge(agent(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.MergeProposed, got.State)
	still, err := m.svc.Get(person(), m.dup.ID)
	require.NoError(t, err)
	assert.Equal(t, m.dup.Status, still.Status, "a proposal moves nothing")
	links, err := m.svc.Links(person(), m.dup.ID)
	require.NoError(t, err)
	require.NotNil(t, links.MergeProposedInto)
	assert.Equal(t, m.keep.ID, links.MergeProposedInto.ID)

	got, err = m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.MergeMerged, got.State)
	_, err = m.svc.Merge(agent(), m.dup.ID, m.keep.ID)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "a proposal never replaces a merge")
}

func TestMerge_RefusesWhatCannotMergeOrUnmerge(t *testing.T) {
	m := newMerges(t)
	m.exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 1, 'workspace-default', 1, 1)`)
	m.exec(`INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES ('web-open', 'p-web', 'Open', 0, 'backlog', '', 1, 1)`)
	elsewhere, err := m.svc.Create(person(), "p-web", "Login times out", "", "", "")
	require.NoError(t, err)
	third := m.ticket(t, "Login fails")

	_, err = m.svc.Merge(person(), m.dup.ID, m.dup.ID)
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "into itself")
	_, err = m.svc.Merge(person(), m.dup.ID, elsewhere.ID)
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "into another project")
	_, err = m.svc.SetParent(person(), third.ID, m.dup.ID)
	require.NoError(t, err)
	_, err = m.svc.Merge(person(), m.dup.ID, third.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a parent into its own sub-ticket")
	assert.ErrorContains(t, err, `"Login fails" is a sub-ticket`)
	_, err = m.svc.RemoveParent(person(), third.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID), apperrs.ErrInvalid, "un-merging a ticket never merged")
	assert.ErrorIs(t, m.svc.DismissMerge(person(), m.dup.ID), apperrs.ErrNotFound, "dismissing no proposal")

	_, err = m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)
	_, err = m.svc.Merge(person(), m.dup.ID, third.ID)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "a merged ticket again")
	_, err = m.svc.Merge(person(), third.ID, m.dup.ID)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "into a merged ticket")
	assert.ErrorIs(t, m.svc.DismissMerge(person(), m.dup.ID), apperrs.ErrNotFound, "dismissing a merge already made")
	_, err = m.svc.UpdateStatus(person(), m.dup.ID, m.dup.Status)
	assert.ErrorIs(t, err, apperrs.ErrConflict, "moving a merged ticket back onto the board")

	_, err = m.svc.Merge(person(), m.keep.ID, third.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID), apperrs.ErrConflict, "the survivor was merged since: un-merge it first")
	require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.keep.ID))
	require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID))
}

// unreadMerges fails every read of a merge record but the first left ones.
type unreadMerges struct {
	tickets.MergeRepo
	left int
}

func (u *unreadMerges) GetMerge(ctx context.Context, id string) (*tickets.Merge, error) {
	if u.left--; u.left < 0 {
		return nil, errors.New("disk gone")
	}
	return u.MergeRepo.GetMerge(ctx, id)
}

func TestMerge_AFailedReadOfTheMergeRecord_IsNoConflict(t *testing.T) {
	m := newMerges(t)
	for left := range 2 {
		m.svc.SetMerges(&unreadMerges{MergeRepo: m.store, left: left})
		_, err := m.svc.Merge(person(), m.dup.ID, m.keep.ID)
		require.Error(t, err)
		assert.NotErrorIs(t, err, apperrs.ErrConflict, "neither ticket is merged")
	}
	m.svc.SetMerges(m.store)
	_, err := m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)
	m.svc.SetMerges(&unreadMerges{MergeRepo: m.store, left: 1})
	err = m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID)
	require.Error(t, err)
	assert.NotErrorIs(t, err, apperrs.ErrConflict, "the ticket kept is not merged")
}

// TestMerge_ABlockerThatWouldCloseACycle_StaysOnTheDuplicate: release waits on dup, keep waits on release; release
// waiting on keep instead would make the two wait on each other forever.
func TestMerge_ABlockerThatWouldCloseACycle_StaysOnTheDuplicate(t *testing.T) {
	m := newMerges(t)
	release := m.ticket(t, "Release 2.1")
	_, err := m.svc.AddBlocker(person(), release.ID, m.dup.ID)
	require.NoError(t, err)
	_, err = m.svc.AddBlocker(person(), m.keep.ID, release.ID)
	require.NoError(t, err)

	_, err = m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)

	links, err := m.svc.Links(person(), release.ID)
	require.NoError(t, err)
	require.Len(t, links.BlockedBy, 1)
	assert.Equal(t, m.dup.ID, links.BlockedBy[0].ID)
}

// mergesAfterPlanning runs between once the merge is planned, before its write.
type mergesAfterPlanning struct {
	tickets.MergeRepo
	between func()
}

func (r *mergesAfterPlanning) Merge(ctx context.Context, plan tickets.MergePlan, evts ...eventbus.OutboxEvent) error {
	r.between()
	return r.MergeRepo.Merge(ctx, plan, evts...)
}

// keep waiting on release lands after the merge planned to move release's blocker from dup to keep: the write must
// leave it on dup, or release and keep wait on each other forever.
func TestMerge_ABlockerAddedWhileMerging_NeverClosesACycle(t *testing.T) {
	m := newMerges(t)
	release := m.ticket(t, "Release 2.1")
	_, err := m.svc.AddBlocker(person(), release.ID, m.dup.ID)
	require.NoError(t, err)
	m.svc.SetMerges(&mergesAfterPlanning{MergeRepo: m.store, between: func() {
		_, err := m.svc.AddBlocker(person(), m.keep.ID, release.ID)
		require.NoError(t, err)
	}})

	_, err = m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)

	links, err := m.svc.Links(person(), release.ID)
	require.NoError(t, err)
	require.Len(t, links.BlockedBy, 1)
	assert.Equal(t, m.dup.ID, links.BlockedBy[0].ID)
}

// The duplicate was fixed, then folded into the older ticket that others wait for.
func TestMerge_ADuplicatesMergedPullRequest_FinishesTheTicketItGoesInto(t *testing.T) {
	m := newMerges(t)
	release := m.ticket(t, "Release 2.1")
	_, err := m.svc.AddBlocker(person(), release.ID, m.keep.ID)
	require.NoError(t, err)
	m.exec(`INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_title, pr_sha, pr_state, linked_at) VALUES (?, 'acme', 'web', 7, '', '', 'merged', 1)`, m.dup.ID)

	_, err = m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)

	got, err := m.svc.Get(person(), m.keep.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.FinishedAt)
	links, err := m.svc.Links(person(), release.ID)
	require.NoError(t, err)
	assert.False(t, links.Blocked, "and frees what waited for it")
}

// TestUnmerge_SettlesWhatTheSurvivorsRemainingPullRequestsSay: the duplicate takes its pull request back, which may have
// been the last open one beside the survivor's merged one, or the only merged one that finished it.
func TestUnmerge_SettlesWhatTheSurvivorsRemainingPullRequestsSay(t *testing.T) {
	for name, tt := range map[string]struct {
		keep, dup    string
		wantFinished bool
	}{
		"the last open one leaves":   {keep: "merged", dup: "open", wantFinished: true},
		"the only merged one leaves": {keep: "closed", dup: "merged", wantFinished: false},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMerges(t)
			for number, link := range [][2]string{{m.keep.ID, tt.keep}, {m.dup.ID, tt.dup}} {
				m.exec(`INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_title, pr_sha, pr_state, linked_at) VALUES (?, 'acme', 'web', ?, '', '', ?, 1)`, link[0], number+1, link[1])
			}
			_, err := m.svc.Merge(person(), m.dup.ID, m.keep.ID)
			require.NoError(t, err)
			merged, err := m.svc.Get(person(), m.keep.ID)
			require.NoError(t, err)
			assert.Equal(t, !tt.wantFinished, merged.FinishedAt != nil, "while it holds both")

			require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID))
			got, err := m.svc.Get(person(), m.keep.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantFinished, got.FinishedAt != nil)
		})
	}
}

// TestUnmerge_APullRequestMergedMeanwhile_FinishesTheDuplicate: the host reports to whichever ticket links the pull request,
// so the duplicate takes it back merged, not as it was when the duplicate was folded in.
func TestUnmerge_APullRequestMergedMeanwhile_FinishesTheDuplicate(t *testing.T) {
	m := newMerges(t)
	require.NoError(t, m.svc.LinkPR(person(), m.dup.ID, tickets.PRRef{Owner: "acme", Repo: "web", Number: 7}))
	_, err := m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)
	require.NoError(t, m.svc.HandlePRMerged(t.Context(), eventbus.Event{Payload: []byte(`{"owner":"acme","repo":"web","number":7,"pr":{"number":7}}`)}))

	require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID))
	prs, _, err := m.svc.ListLinks(person(), m.dup.ID)
	require.NoError(t, err)
	require.Len(t, prs, 1)
	assert.Equal(t, tickets.PRStateMerged, prs[0].State)
	for id, finished := range map[string]bool{m.dup.ID: true, m.keep.ID: false} {
		got, err := m.svc.Get(person(), id)
		require.NoError(t, err)
		assert.Equal(t, finished, got.FinishedAt != nil)
	}
}

// The duplicate is closed and shows no links, so one left on it is seen by nobody and finishes nothing.
func TestLink_ByHandToAMergedTicket_LinksTheTicketKept(t *testing.T) {
	m := newMerges(t)
	last := m.ticket(t, "Slow sign-in")
	for _, step := range [][2]string{{m.dup.ID, m.keep.ID}, {m.keep.ID, last.ID}} {
		_, err := m.svc.Merge(person(), step[0], step[1])
		require.NoError(t, err)
	}

	require.NoError(t, m.svc.LinkPR(agent(), m.dup.ID, tickets.PRRef{Owner: "acme", Repo: "web", Number: 7}))
	require.NoError(t, m.svc.LinkBranch(agent(), m.dup.ID, "acme", "web", "fix-login"))

	for id, want := range map[string]int{m.dup.ID: 0, m.keep.ID: 0, last.ID: 1} {
		prs, branches, err := m.svc.ListLinks(person(), id)
		require.NoError(t, err)
		assert.Len(t, prs, want)
		assert.Len(t, branches, want)
	}
}

// TestDelete_ATicketOthersWereMergedInto_IsRefusedUntilTheyAreUnmerged: deleting the survivor would take every merged
// duplicate's thread, files and links with it and leave the duplicate a done ticket with nothing to un-merge.
func TestDelete_ATicketOthersWereMergedInto_IsRefusedUntilTheyAreUnmerged(t *testing.T) {
	m := newMerges(t)
	_, err := m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)

	err = m.svc.Delete(person(), m.keep.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "Login times out on 3G")
	assert.Contains(t, err.Error(), "un-merge")

	require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID))
	require.NoError(t, m.svc.Delete(person(), m.keep.ID))
}

// TestMerge_AStrangersTicketMarksTheSurvivorUntilUnmerged holds ADR 0265 for every kind of stranger's ticket: merged into
// a member's ticket it marks the survivor, so prompts fence it and ready passes it by, and un-merging takes the mark off.
func TestMerge_AStrangersTicketMarksTheSurvivorUntilUnmerged(t *testing.T) {
	for name, file := range map[string]func(m merges, t *testing.T) *tickets.Ticket{
		"promoted from a feedback board": func(m merges, t *testing.T) *tickets.Ticket {
			tk, err := m.svc.Create(person(), "project-general", "Export to CSV", "", "", "",
				tickets.CreateOptions{Reporter: &tickets.Reporter{Kind: tickets.ReporterKindPublic, Source: "feedback board"}})
			require.NoError(t, err)
			return tk
		},
		"opened by error tracking, its group since deleted": func(m merges, t *testing.T) *tickets.Ticket {
			tk, err := m.svc.Create(person(), "project-general", "Error: TypeError: x is undefined", "", "", "",
				tickets.CreateOptions{Reporter: &tickets.Reporter{Kind: tickets.ActorKindAutomation, AutomationName: "Error tracking"}})
			require.NoError(t, err)
			return tk
		},
		"filed from a bot's message": func(m merges, t *testing.T) *tickets.Ticket {
			tk := m.ticket(t, "Deploy failed on main")
			m.exec(`INSERT INTO conversations (id, kind, workspace_id, created_by, created_at, updated_at) VALUES ('c-bot', 'channel', 'workspace-default', 'alice', 1, 1)`)
			m.exec(`INSERT INTO messages (id, conversation_id, author_id, author_kind, body, ticket_id, created_at, updated_at)
				VALUES ('m-bot', 'c-bot', 'b-1', 'bot', 'Deploy failed on main', ?, 1, 1)`, tk.ID)
			return tk
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMerges(t)
			stranger := file(m, t)
			marked, err := m.svc.StrangerWrote(t.Context(), stranger.ID)
			require.NoError(t, err)
			require.True(t, marked)

			_, err = m.svc.Merge(agent(), stranger.ID, m.keep.ID)
			require.NoError(t, err)
			marked, err = m.svc.StrangerWrote(t.Context(), m.keep.ID)
			require.NoError(t, err)
			assert.False(t, marked, "an agent's proposal alone marks nothing")

			_, err = m.svc.Merge(person(), stranger.ID, m.keep.ID)
			require.NoError(t, err)
			marked, err = m.svc.StrangerWrote(t.Context(), m.keep.ID)
			require.NoError(t, err)
			assert.True(t, marked, "the survivor takes the mark")

			require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), stranger.ID))
			marked, err = m.svc.StrangerWrote(t.Context(), m.keep.ID)
			require.NoError(t, err)
			assert.False(t, marked, "un-merging takes it off")
		})
	}
}

// mergesDuringUnmerge merges the survivor into another ticket after the un-merge read it free, before the un-merge writes.
type mergesDuringUnmerge struct {
	tickets.MergeRepo
	between func()
}

func (r *mergesDuringUnmerge) Unmerge(ctx context.Context, id string, at time.Time, changes map[string][]tickets.Change, evts ...eventbus.OutboxEvent) error {
	if between := r.between; between != nil {
		r.between = nil
		between()
	}
	return r.MergeRepo.Unmerge(ctx, id, at, changes, evts...)
}

// Replays the bug path of docs/verification/ticket-merge: un-merging a duplicate while its survivor is merged on.
func TestUnmerge_ASurvivorMergedIntoAnotherDuringTheUnmerge_IsRefusedInTheWrite(t *testing.T) {
	m := newMerges(t)
	third := m.ticket(t, "Slow sign-in, all networks")
	_, err := m.svc.Merge(person(), m.dup.ID, m.keep.ID)
	require.NoError(t, err)

	repo := &mergesDuringUnmerge{MergeRepo: m.store}
	m.svc.SetMerges(repo)
	repo.between = func() {
		_, err := m.svc.Merge(person(), m.keep.ID, third.ID)
		require.NoError(t, err)
	}
	err = m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "what the duplicate's merge moved now sits under the survivor's own merge record")

	// Undone in order, everything comes back where it started.
	require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.keep.ID))
	require.NoError(t, m.svc.Unmerge(identitytest.OwnDevice(person()), m.dup.ID))
}
