package main

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/composite"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
)

// viewTickets runs a saved view as user and returns the titles it keeps, in list order.
func viewTickets(t *testing.T, f permFixture, user, viewID string) ([]string, error) {
	t.Helper()
	ts, total, err := f.svc.ticketsSvc.PageTickets(as(user), tickets.TicketFilter{ViewID: viewID}, paging.Window{Limit: paging.MaxLimit})
	if err != nil {
		return nil, err
	}
	titles := make([]string, 0, len(ts))
	for _, tk := range ts {
		titles = append(titles, tk.Title)
	}
	assert.Equal(t, len(ts), total)
	return titles, nil
}

func viewNames(t *testing.T, f permFixture, user string) map[string]tickets.View {
	t.Helper()
	vs, err := f.svc.ticketsSvc.ListViews(as(user), pGeneral)
	require.NoError(t, err)
	out := map[string]tickets.View{}
	for _, v := range vs {
		out[v.Name] = *v
	}
	return out
}

// TestTicketViews_PrivateStaysTheOwnersAndSharingFollowsTheProject: a private view is not found by anyone else, even
// by id; sharing needs tickets:write; a shared view is seen and run by whoever reads the project, changed only by its
// owner or a project admin, and never by someone who cannot read the project.
func TestTicketViews_PrivateStaysTheOwnersAndSharingFollowsTheProject(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc

	_, err := s.CreateView(as(uReader), pGeneral, "Reader's shared", true, tickets.ViewFilter{})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "sharing needs tickets:write")
	_, err = s.CreateView(as(uPlain), pGeneral, "Plain", false, tickets.ViewFilter{})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "saving needs tickets:read")
	_, err = s.CreateView(as(uWriter), pGeneral, "  ", false, tickets.ViewFilter{})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a view needs a name")
	_, err = s.CreateView(context.Background(), pGeneral, "Server's", false, tickets.ViewFilter{})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a view belongs to a person")

	private, err := s.CreateView(as(uWriter), pGeneral, "Mine", false, tickets.ViewFilter{Search: "login"})
	require.NoError(t, err)
	assert.Equal(t, []any{true, true, uWriter}, []any{private.Mine, private.CanEdit, private.OwnerLogin}, "the saved view comes back as the caller's")
	readers, err := s.CreateView(as(uReader), pGeneral, "Reader's", false, tickets.ViewFilter{})
	require.NoError(t, err)

	assert.NotContains(t, viewNames(t, f, uReader), "Mine")
	// Viewing as the owner answers as them, yet their private views stay theirs (ADR 0160).
	for who, actor := range map[string]identity.Actor{
		"someone viewing as the owner":  {Viewer: &identity.ViewerRef{ID: uOwner, WorkspaceID: wsDefault}},
		"an automation the owner wrote": {Automation: &identity.AutomationRef{ID: "automation-1", WorkspaceID: wsDefault}},
		"an app holding their token":    {Scopes: []string{string(permissions.TicketsRead)}},
	} {
		actor.ID = uWriter
		ctx := withTestMemo(identity.WithActor(context.Background(), actor))
		seenAs, err := s.ListViews(ctx, pGeneral)
		require.NoError(t, err)
		assert.Empty(t, seenAs, "%s lists none of their private views", who)
		_, _, err = s.PageTickets(ctx, tickets.TicketFilter{ViewID: private.ID}, paging.Window{})
		require.ErrorIs(t, err, apperrs.ErrNotFound, "%s runs none either", who)
	}
	_, err = viewTickets(t, f, uReader, private.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "someone else's private view is not found, even by id")
	_, err = s.UpdateView(as(uOwner), private.ID, tickets.ViewPatch{Shared: new(true)})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a project admin cannot reach a private view either")
	_, err = s.UpdateView(as(uReader), readers.ID, tickets.ViewPatch{Shared: new(true)})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "sharing an existing view needs tickets:write")

	shared, err := s.UpdateView(as(uWriter), private.ID, tickets.ViewPatch{Shared: new(true)})
	require.NoError(t, err)
	assert.Equal(t, "Mine", shared.Name, "an omitted name keeps its value")
	seen := viewNames(t, f, uReader)
	require.Contains(t, seen, "Mine")
	assert.Equal(t, []any{false, false, uWriter}, []any{seen["Mine"].Mine, seen["Mine"].CanEdit, seen["Mine"].OwnerLogin})
	assert.True(t, seen["Reader's"].Mine)
	got, err := viewTickets(t, f, uReader, private.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Login times out"}, got)

	require.ErrorIs(t, s.DeleteView(as(uReader), private.ID), apperrs.ErrForbidden, "only the owner or a project admin changes a shared view")
	_, err = s.ListViews(as(uPlain), pGeneral)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = viewTickets(t, f, uPlain, private.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a shared view is not found by someone who cannot read its project")
	_, _, err = s.PageTickets(as(uWriter), tickets.TicketFilter{ViewID: private.ID, ProjectID: "project-other"}, paging.Window{})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a view runs in its own project")

	assert.True(t, viewNames(t, f, uOwner)["Mine"].CanEdit, "a project admin edits a shared view")
	require.NoError(t, s.DeleteView(as(uOwner), private.ID))
	assert.NotContains(t, viewNames(t, f, uWriter), "Mine", "deleted for everyone")
}

// TestTicketViews_RunKeepsWhatTheBoardFilterKeeps: a view runs its board filter in SQL as the board applies it, every
// field narrowing, through ticket_list's view_id too; a column deleted since matches nothing, as on the board.
func TestTicketViews_RunKeepsWhatTheBoardFilterKeeps(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	ctx := as(uOwner)
	mk := func(title string) *tickets.Ticket {
		tk, err := s.Create(ctx, pGeneral, title, "", "", "")
		require.NoError(t, err)
		return tk
	}
	checkout, cart, search, blocker := mk("Checkout fails"), mk("Cart totals"), mk("Search ranking"), mk("Payments outage")
	for _, tk := range []*tickets.Ticket{checkout, cart} {
		_, err := s.AddLabel(ctx, tk.ID, "payments")
		require.NoError(t, err)
		_, err = s.SetPerson(ctx, tk.ID, tickets.RoleDeveloper, uWriter)
		require.NoError(t, err)
	}
	_, err := s.UpdateStatus(ctx, cart.ID, "in_progress")
	require.NoError(t, err)
	_, err = s.AddBlocker(ctx, checkout.ID, blocker.ID)
	require.NoError(t, err)

	run := func(name string, filter tickets.ViewFilter) []string {
		v, err := s.CreateView(ctx, pGeneral, name, false, filter)
		require.NoError(t, err)
		got, err := viewTickets(t, f, uOwner, v.ID)
		require.NoError(t, err)
		return got
	}
	assert.Equal(t, []string{"Checkout fails", "Cart totals"}, run("payments", tickets.ViewFilter{Labels: []string{"payments", "nobody-uses"}}))
	assert.Equal(t, []string{"Cart totals"}, run("payments in progress", tickets.ViewFilter{Labels: []string{"payments"}, StatusIDs: []string{"in_progress", "done"}}))
	assert.Equal(t, []string{"Cart totals"}, run("payments not blocked", tickets.ViewFilter{Developers: []string{uWriter}, Unblocked: true}))
	assert.Equal(t, []string{"Search ranking"}, run("by key", tickets.ViewFilter{Search: "  WEB-" + strconv.Itoa(search.Number)}))
	assert.Equal(t, []string{"Search ranking"}, run("by a key whose prefix holds a digit", tickets.ViewFilter{Search: "h2-" + strconv.Itoa(search.Number)}))
	assert.Equal(t, []string{"Checkout fails"}, run("by title", tickets.ViewFilter{Search: "CHECKOUT"}))
	uncategorized := ""
	assert.Len(t, run("uncategorized", tickets.ViewFilter{CategoryID: &uncategorized}), 5, "the four and the fixture's ticket")
	assert.Empty(t, run("deleted column", tickets.ViewFilter{StatusIDs: []string{"status-deleted"}}))
	_, err = s.SetPriority(ctx, checkout.ID, "urgent")
	require.NoError(t, err)
	assert.Equal(t, []string{"Checkout fails"}, run("urgent", tickets.ViewFilter{Priorities: []tickets.Priority{tickets.PriorityUrgent}}))
	assert.Len(t, run("no priority", tickets.ViewFilter{Priorities: []tickets.Priority{tickets.PriorityNone}}), 4, "the other three and the fixture's ticket")

	v, err := s.CreateView(ctx, pGeneral, "payments again", false, tickets.ViewFilter{Labels: []string{"payments"}})
	require.NoError(t, err)
	ids, page := callPage(t, f.svc.accessSvc, tool(t, composite.TicketTools(s, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_list"), uOwner,
		`{"view_id":"`+v.ID+`","status_id":"open"}`)
	assert.Equal(t, []string{checkout.ID}, ids, "the call's own filters combine with the view's")
	assert.Equal(t, 1, page.Total)

	out, err := tool(t, composite.ProjectTools(f.svc.workspaceSvc, s, f.svc.docsSvc, f.svc.issueSyncSvc, f.svc.emailSvc, f.svc.secretScanSvc, f.svc.deploySvc), "project_get").Call(ctx, json.RawMessage(`{"id":"`+pGeneral+`"}`))
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `{"id":"`+v.ID+`","name":"payments again","shared":false,"owner":"`+uOwner+`"}`)
}

// TestTicketViews_AFilterSavedWithSomeListsReadsBackWithEveryList: the API takes a filter naming only some lists, and a
// list left out is stored and returned empty, never null, which the board would fail to read for everyone who sees it;
// a row stored with null lists, or saved before priority existed, reads back the same.
func TestTicketViews_AFilterSavedWithSomeListsReadsBackWithEveryList(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc

	v, err := s.CreateView(as(uWriter), pGeneral, "Bugs", true, tickets.ViewFilter{Labels: []string{"bug"}})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{}, {"bug"}, {}}, [][]string{v.Filter.StatusIDs, v.Filter.Labels, v.Filter.Developers})
	var stored string
	require.NoError(t, f.db.QueryRow(`SELECT filter FROM ticket_views WHERE id = ?`, v.ID).Scan(&stored))
	assert.JSONEq(t, `{"category_id":null,"status_ids":[],"labels":["bug"],"type_id":"","developers":[],"unblocked":false,"search":"","priorities":[]}`, stored)

	_, err = f.db.Exec(`UPDATE ticket_views SET filter = '{"labels":["bug"],"status_ids":null}' WHERE id = ?`, v.ID)
	require.NoError(t, err)
	listed, err := s.ListViews(as(uReader), pGeneral)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	raw, err := json.Marshal(listed[0].Filter)
	require.NoError(t, err)
	assert.JSONEq(t, `{"category_id":null,"status_ids":[],"labels":["bug"],"type_id":"","developers":[],"unblocked":false,"search":"","priorities":[]}`, string(raw))
}

// TestTicketViews_AChangeReachesThoseWhoListTheView: a private view's frame is its owner's alone, and one that was shared
// until this change still reaches the people it leaves.
func TestTicketViews_AChangeReachesThoseWhoListTheView(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	a := liveAudience{access: f.svc.accessSvc}
	view, err := s.CreateView(as(uWriter), pGeneral, "Mine", false, tickets.ViewFilter{})
	require.NoError(t, err)
	share := func(shared bool) func() error {
		return func() error {
			_, err := s.UpdateView(as(uWriter), view.ID, tickets.ViewPatch{Shared: &shared})
			return err
		}
	}
	for _, step := range []struct {
		name  string
		do    func() error
		reads bool
	}{
		{"made private", func() error { return nil }, false},
		{"shared", share(true), true},
		{"unshared", share(false), true},
		{"deleted while private", func() error { return s.DeleteView(as(uWriter), view.ID) }, false},
	} {
		require.NoError(t, step.do(), step.name)
		raw := json.RawMessage(lastOutboxPayload(t, f, tickets.TopicViewChanged).Payload)
		assert.NotContains(t, string(raw), "Mine", "%s: the frame leaves the name out", step.name)
		for user, want := range map[string]bool{uWriter: true, uReader: step.reads, uPlain: false, uOutsider: false} {
			assert.Equal(t, want, a.allows(as(user), tickets.TopicViewChanged, raw), "%s as %s", step.name, user)
		}
	}
}
