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
	"github.com/otal-labs/nexul/internal/platform/paging"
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
	assert.Equal(t, []string{"Checkout fails"}, run("by title", tickets.ViewFilter{Search: "CHECKOUT"}))
	uncategorized := ""
	assert.Len(t, run("uncategorized", tickets.ViewFilter{CategoryID: &uncategorized}), 5, "the four and the fixture's ticket")
	assert.Empty(t, run("deleted column", tickets.ViewFilter{StatusIDs: []string{"status-deleted"}}))

	v, err := s.CreateView(ctx, pGeneral, "payments again", false, tickets.ViewFilter{Labels: []string{"payments"}})
	require.NoError(t, err)
	ids, page := callPage(t, f.svc.accessSvc, tool(t, composite.TicketTools(s, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_list"), uOwner,
		`{"view_id":"`+v.ID+`","status_id":"open"}`)
	assert.Equal(t, []string{checkout.ID}, ids, "the call's own filters combine with the view's")
	assert.Equal(t, 1, page.Total)

	out, err := tool(t, composite.ProjectTools(f.svc.workspaceSvc, s, f.svc.docsSvc, f.svc.issueSyncSvc), "project_get").Call(ctx, json.RawMessage(`{"id":"`+pGeneral+`"}`))
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `{"id":"`+v.ID+`","name":"payments again","shared":false,"owner":"`+uOwner+`"}`)
}
