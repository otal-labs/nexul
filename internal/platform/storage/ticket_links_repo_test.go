package storage

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

func TestTicketLinks_Integration_BlockedClearsOnDoneStageAndCascades(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	project := newTestProject("p-links", "Books", 0)
	project.Prefix = "BKS"
	require.NoError(t, s.Projects.Create(ctx, project))
	statuses, err := s.Statuses.ListByProject(ctx, "p-links")
	require.NoError(t, err)
	stage := map[workspace.StatusKind]string{}
	for _, st := range statuses {
		stage[st.Kind] = st.ID
	}
	// Renaming the done column proves the rule reads the stage, not the name.
	done, err := s.Statuses.Get(ctx, stage[workspace.StatusKindDone])
	require.NoError(t, err)
	done.Name = "Shipped"
	require.NoError(t, s.Statuses.Update(ctx, done))

	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	frontend, err := svc.Create(ctx, "p-links", "frontend /books", "", "", "")
	require.NoError(t, err)
	backend, err := svc.Create(ctx, "p-links", "backend /books", "", "", "")
	require.NoError(t, err)
	bug, err := svc.Create(ctx, "p-links", "books page 500s", "", "", "")
	require.NoError(t, err)
	_, err = svc.UpdateStatus(ctx, backend.ID, tickets.Status(stage[workspace.StatusKindProgress]))
	require.NoError(t, err)

	set, err := svc.AddBlocker(ctx, frontend.ID, backend.ID)
	require.NoError(t, err)
	require.Len(t, set.BlockedBy, 1)
	assert.Equal(t, "BKS", set.BlockedBy[0].Prefix)
	assert.Equal(t, backend.Number, set.BlockedBy[0].Number)
	assert.True(t, set.Blocked)

	_, err = svc.AddBlocker(ctx, backend.ID, frontend.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	err = s.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: frontend.ID, Kind: tickets.LinkBlockedBy, TargetID: backend.ID}, nil)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the unique index refuses a duplicate blocker")

	uncleared, err := svc.UnclearedBlockers(ctx)
	require.NoError(t, err)
	require.Len(t, uncleared[frontend.ID], 1)
	assert.Equal(t, "backend /books", uncleared[frontend.ID][0].Title)

	_, err = svc.UpdateStatus(ctx, backend.ID, tickets.Status(stage[workspace.StatusKindDone]))
	require.NoError(t, err)
	set, err = svc.Links(ctx, frontend.ID)
	require.NoError(t, err)
	assert.False(t, set.Blocked)
	assert.True(t, set.BlockedBy[0].Done)
	uncleared, err = svc.UnclearedBlockers(ctx)
	require.NoError(t, err)
	assert.Empty(t, uncleared)

	_, err = svc.SetFoundIn(ctx, bug.ID, "", true)
	require.NoError(t, err)
	set, err = svc.SetFoundIn(ctx, bug.ID, backend.ID, false)
	require.NoError(t, err)
	require.NotNil(t, set.FoundIn)
	assert.False(t, set.OriginUnknown)
	origin, err := svc.Links(ctx, backend.ID)
	require.NoError(t, err)
	assert.Len(t, origin.BugsFound, 1)
	assert.Len(t, origin.Blocks, 1)

	removed, err := s.Tickets.DeleteLink(ctx, tickets.TicketLink{TicketID: frontend.ID, Kind: tickets.LinkBlockedBy, TargetID: "missing"}, nil, nil)
	require.NoError(t, err)
	assert.False(t, removed)

	require.NoError(t, svc.Delete(ctx, backend.ID))
	set, err = svc.Links(ctx, frontend.ID)
	require.NoError(t, err)
	assert.Empty(t, set.BlockedBy, "deleting a ticket removes the links to it")
	set, err = svc.Links(ctx, bug.ID)
	require.NoError(t, err)
	assert.Nil(t, set.FoundIn)
}

func TestTicketLinks_Integration_BugFiledWithFoundIn(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-bugs", "Bugs", 0)))
	types, err := s.TicketTypes.ListByProject(ctx, "p-bugs")
	require.NoError(t, err)
	bugType := ""
	for _, tt := range types {
		if tickets.IsBugType(tt.Name) {
			bugType = tt.ID
		}
	}
	require.NotEmpty(t, bugType, "every project is seeded with a bug type")

	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetTicketTypes(s.TicketTypes)
	origin, err := svc.Create(ctx, "p-bugs", "login page", "", "", "")
	require.NoError(t, err)

	_, err = svc.Create(ctx, "p-bugs", "login 500s", "", "", "", tickets.CreateOptions{TypeID: bugType})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	bug, err := svc.Create(ctx, "p-bugs", "login 500s", "", "", "", tickets.CreateOptions{TypeID: bugType, OriginID: origin.ID})
	require.NoError(t, err)
	set, err := svc.Links(ctx, bug.ID)
	require.NoError(t, err)
	require.NotNil(t, set.FoundIn)
	assert.Equal(t, origin.ID, set.FoundIn.ID)

	unknown, err := svc.Create(ctx, "p-bugs", "random crash", "", "", "", tickets.CreateOptions{TypeID: bugType, OriginUnknown: true})
	require.NoError(t, err)
	set, err = svc.Links(ctx, unknown.ID)
	require.NoError(t, err)
	assert.True(t, set.OriginUnknown)

	_, err = svc.Create(ctx, "p-bugs", "dangling", "", "", "", tickets.CreateOptions{TypeID: bugType, OriginID: "ghost"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	all, err := svc.ListByProject(ctx, "p-bugs")
	require.NoError(t, err)
	assert.Len(t, all, 3, "a refused bug leaves no ticket behind")
}

func TestTicketsRepo_Integration_SameWorkspace(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Workspaces.Create(ctx, newTestWorkspace("ws-2", "Second")))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-a", "A", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-b", "B", 1)))
	other := newTestProject("p-c", "C", 0)
	other.WorkspaceID = "ws-2"
	require.NoError(t, s.Projects.Create(ctx, other))

	same, err := s.Tickets.SameWorkspace(ctx, "p-a", "p-b")
	require.NoError(t, err)
	assert.True(t, same)
	same, err = s.Tickets.SameWorkspace(ctx, "p-a", "p-c")
	require.NoError(t, err)
	assert.False(t, same)
}

// unblockFixture is ticket a blocked by the given tickets, every ticket starting in the backlog.
type unblockFixture struct {
	svc   *tickets.Service
	stage map[workspace.StatusKind]string
	ids   map[string]string
}

func newUnblockFixture(t *testing.T, s *Store, blockers []string) *unblockFixture {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-unblock", "Unblock", 0)))
	statuses, err := s.Statuses.ListByProject(ctx, "p-unblock")
	require.NoError(t, err)
	f := &unblockFixture{svc: tickets.NewService(s.Tickets, s.Statuses, nil), stage: map[workspace.StatusKind]string{}, ids: map[string]string{}}
	for _, st := range statuses {
		f.stage[st.Kind] = st.ID
	}
	for _, name := range []string{"a", "b", "c"} {
		tk, err := f.svc.Create(ctx, "p-unblock", name, "", "", "")
		require.NoError(t, err)
		f.ids[name] = tk.ID
	}
	for _, b := range blockers {
		_, err := f.svc.AddBlocker(ctx, f.ids["a"], f.ids[b])
		require.NoError(t, err)
	}
	return f
}

func (f *unblockFixture) move(t *testing.T, name string, kind workspace.StatusKind) {
	t.Helper()
	_, err := f.svc.UpdateStatus(t.Context(), f.ids[name], tickets.Status(f.stage[kind]))
	require.NoError(t, err)
}

// merge links a pull request to the named ticket and merges it, which finishes the ticket.
func (f *unblockFixture) merge(t *testing.T, name string) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, f.svc.LinkPR(ctx, f.ids[name], tickets.PRRef{Owner: "acme", Repo: "app", Number: 7}))
	payload := json.RawMessage(`{"owner":"acme","repo":"app","pr":{"number":7,"linked_ticket_ids":[]}}`)
	require.NoError(t, f.svc.HandlePRMerged(ctx, eventbus.Event{Payload: payload}))
}

func TestTicketLinks_Integration_AMergedBlockerIsClearedBeforeDone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newUnblockFixture(t, newTestStore(t), []string{"b"})
	f.move(t, "b", workspace.StatusKindTesting)
	f.merge(t, "b")

	set, err := f.svc.Links(ctx, f.ids["a"])
	require.NoError(t, err)
	assert.False(t, set.Blocked)
	require.Len(t, set.BlockedBy, 1)
	assert.True(t, set.BlockedBy[0].Finished)
	assert.False(t, set.BlockedBy[0].Done)
	uncleared, err := f.svc.UnclearedBlockers(ctx)
	require.NoError(t, err)
	assert.Empty(t, uncleared)
}

type mergedOnHost struct{}

func (mergedOnHost) PRState(context.Context, string, string, int) (tickets.PRState, string, error) {
	return tickets.PRStateMerged, "", nil
}

func TestTicketLinks_Integration_ABlockerLinkedAfterItsMergeIsCleared(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newUnblockFixture(t, newTestStore(t), []string{"b"})
	f.move(t, "b", workspace.StatusKindTesting)
	f.svc.SetPRStates(mergedOnHost{})
	require.NoError(t, f.svc.LinkPR(ctx, f.ids["b"], tickets.PRRef{Owner: "acme", Repo: "app", Number: 7}))

	set, err := f.svc.Links(ctx, f.ids["a"])
	require.NoError(t, err)
	assert.False(t, set.Blocked)
	require.Len(t, set.BlockedBy, 1)
	assert.True(t, set.BlockedBy[0].Finished)
}

func TestTicketsRepo_Integration_UnblockedFiresOncePerUnblock(t *testing.T) {
	t.Parallel()
	done, progress := workspace.StatusKindDone, workspace.StatusKindProgress
	tests := []struct {
		name     string
		blockers []string
		act      func(t *testing.T, f *unblockFixture)
		want     [][3]string
	}{
		{"a blocker entering done unblocks", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "b", done)
		}, [][3]string{{"a", "b", "blocker_done"}}},
		{"two open blockers unblock only when the last clears", []string{"b", "c"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "b", done)
			f.move(t, "c", done)
		}, [][3]string{{"a", "c", "blocker_done"}}},
		{"a blocker leaving done and entering it again unblocks again", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "b", done)
			f.move(t, "b", progress)
			f.move(t, "b", done)
		}, [][3]string{{"a", "b", "blocker_done"}, {"a", "b", "blocker_done"}}},
		{"a blocker's pull request merging unblocks", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.merge(t, "b")
		}, [][3]string{{"a", "b", "blocker_finished"}}},
		{"a merged blocker entering done unblocks nothing more", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.merge(t, "b")
			f.move(t, "b", done)
			f.move(t, "b", progress)
			f.move(t, "b", done)
		}, [][3]string{{"a", "b", "blocker_finished"}}},
		{"a done blocker merging unblocks nothing more", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "b", done)
			f.merge(t, "b")
		}, [][3]string{{"a", "b", "blocker_done"}}},
		{"one of two blockers merging unblocks nothing", []string{"b", "c"}, func(t *testing.T, f *unblockFixture) {
			f.merge(t, "b")
		}, nil},
		{"a blocker moving between open stages unblocks nothing", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "b", progress)
		}, nil},
		{"removing the last open blocker's link unblocks", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			_, err := f.svc.RemoveBlocker(t.Context(), f.ids["a"], f.ids["b"])
			require.NoError(t, err)
		}, [][3]string{{"a", "b", "link_deleted"}}},
		{"removing the link of a done blocker unblocks nothing more", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "b", done)
			_, err := f.svc.RemoveBlocker(t.Context(), f.ids["a"], f.ids["b"])
			require.NoError(t, err)
		}, [][3]string{{"a", "b", "blocker_done"}}},
		{"removing one of two open blockers unblocks nothing", []string{"b", "c"}, func(t *testing.T, f *unblockFixture) {
			_, err := f.svc.RemoveBlocker(t.Context(), f.ids["a"], f.ids["b"])
			require.NoError(t, err)
		}, nil},
		{"deleting an open blocker unblocks", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			require.NoError(t, f.svc.Delete(t.Context(), f.ids["b"]))
		}, [][3]string{{"a", "b", "blocker_deleted"}}},
		{"deleting the blocked ticket unblocks nothing", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			require.NoError(t, f.svc.Delete(t.Context(), f.ids["a"]))
		}, nil},
		{"a ticket already done is never unblocked", []string{"b"}, func(t *testing.T, f *unblockFixture) {
			f.move(t, "a", done)
			f.move(t, "b", done)
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			f := newUnblockFixture(t, s, tt.blockers)
			tt.act(t, f)
			names := map[string]string{}
			for name, id := range f.ids {
				names[id] = name
			}
			var got [][3]string
			for _, p := range outboxPayload(t, s, tickets.TopicUnblocked) {
				assert.Equal(t, "p-unblock", p["project_id"])
				got = append(got, [3]string{names[p["ticket_id"].(string)], names[p["blocker_id"].(string)], p["cause"].(string)})
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestTicketLinks_Integration_UnlinkingTheMergedPRBlocksAgain(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-unlink", "Books", 0)))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetPRStates(mergedPRStates{})
	frontend, err := svc.Create(ctx, "p-unlink", "frontend", "", "", "")
	require.NoError(t, err)
	backend, err := svc.Create(ctx, "p-unlink", "backend", "", "", "")
	require.NoError(t, err)
	_, err = svc.AddBlocker(ctx, frontend.ID, backend.ID)
	require.NoError(t, err)

	ref := tickets.PRRef{Owner: "acme", Repo: "app", Number: 7}
	require.NoError(t, svc.LinkPR(ctx, backend.ID, ref))
	set, err := svc.Links(ctx, frontend.ID)
	require.NoError(t, err)
	require.False(t, set.Blocked, "a merged pr finishes the blocker")

	require.NoError(t, svc.UnlinkPR(ctx, backend.ID, ref))
	set, err = svc.Links(ctx, frontend.ID)
	require.NoError(t, err)
	assert.True(t, set.Blocked)
	uncleared, err := svc.UnclearedBlockers(ctx)
	require.NoError(t, err)
	assert.Len(t, uncleared[frontend.ID], 1)
}

type mergedPRStates struct{}

func (mergedPRStates) PRState(context.Context, string, string, int) (tickets.PRState, string, error) {
	return tickets.PRStateMerged, "", nil
}

// TestTicketLinks_AParentLinkIsRefusedInsideTheWriteWhenEitherEndIsNested: the use-case checks first, but the insert
// itself refuses, so two saves at one instant can make neither a second level, a cycle nor a parent in another project.
func TestTicketLinks_AParentLinkIsRefusedInsideTheWriteWhenEitherEndIsNested(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-nest", "Shop", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-far", "Web", 1)))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	var ids []string
	for _, title := range []string{"Epic", "Child", "Other"} {
		tk, err := svc.Create(ctx, "p-nest", title, "", "", "")
		require.NoError(t, err)
		ids = append(ids, tk.ID)
	}
	epic, child, other := ids[0], ids[1], ids[2]
	parent := func(c, p string) error {
		return s.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: c, Kind: tickets.LinkParent, TargetID: p}, nil)
	}
	far, err := svc.Create(ctx, "p-far", "Elsewhere", "", "", "")
	require.NoError(t, err)
	require.ErrorIs(t, parent(child, far.ID), apperrs.ErrInvalid, "a parent that has just moved to another project")
	require.NoError(t, svc.Delete(ctx, far.ID))
	require.ErrorIs(t, parent(child, far.ID), apperrs.ErrNotFound, "a parent that was deleted a moment ago")
	require.NoError(t, parent(child, epic))
	require.ErrorIs(t, parent(epic, child), apperrs.ErrConflict, "a cycle")
	require.ErrorIs(t, parent(other, child), apperrs.ErrConflict, "a parent that is itself a sub-ticket")
	require.ErrorIs(t, parent(epic, other), apperrs.ErrConflict, "a ticket that has sub-tickets")
	require.NoError(t, parent(child, other), "moving a sub-ticket to a new parent replaces its old one")
	set, err := svc.Links(ctx, child)
	require.NoError(t, err)
	assert.Equal(t, other, set.Parent.ID)
}

// The use-case reads the pull requests before it writes the finish date; one unlinked or merged in between decides too.
func TestTicketsRepo_FinishDate_FollowsThePullRequestsAtTheWrite(t *testing.T) {
	t.Parallel()
	ctx, s := t.Context(), newTestStore(t)
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, newTestTicket("t-1", ""))))
	ref := tickets.PRRef{Owner: "acme", Repo: "web", Number: 1}
	set, err := s.Tickets.SetFinishedAt(ctx, "t-1", time.Now(), nil, nil)
	require.NoError(t, err)
	assert.False(t, set, "its merged pull request was unlinked meanwhile")

	require.NoError(t, s.Tickets.LinkPR(ctx, "t-1", ref, tickets.PRStateMerged))
	set, err = s.Tickets.SetFinishedAt(ctx, "t-1", time.Now(), nil, nil)
	require.NoError(t, err)
	assert.True(t, set)
	cleared, err := s.Tickets.ClearFinishedAt(ctx, "t-1", nil)
	require.NoError(t, err)
	assert.False(t, cleared, "a pull request of it merged meanwhile")
}
