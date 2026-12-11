package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestIntegration_DoneChecklist_IsCopiedOnceAndHoldsProvenUntilTicked sets a definition of done on a type, files a
// ticket of it, proves its change, and ticks the lines as an agent's edit would, reading the evidence as a reader.
func TestIntegration_DoneChecklist_IsCopiedOnceAndHoldsProvenUntilTicked(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	as := func(user string) context.Context {
		return access.WithMemo(identity.WithActor(ctx, identity.Actor{ID: user}), f.svc.accessSvc.NewMemo())
	}
	task, err := f.svc.workspaceSvc.TicketTypeNamed(as(uOwner), pGeneral, "task")
	require.NoError(t, err)

	_, err = f.svc.workspaceSvc.SetTicketTypeDoneChecklist(as(uReader), task.ID, []string{"Tests added"})
	assert.True(t, permissions.Refused(err), "a reader may not change the project's types: %v", err)
	tt, err := f.svc.workspaceSvc.SetTicketTypeDoneChecklist(as(uOwner), task.ID, []string{"- [ ] Tests added", " ", "Docs updated"})
	require.NoError(t, err)
	assert.Equal(t, []string{"Tests added", "Docs updated"}, tt.DoneChecklist, "pasted markers and blank lines go")

	tk, err := f.svc.ticketsSvc.Create(as(uOwner), pGeneral, "Login", "Fix it.", "", "", tickets.CreateOptions{TypeID: task.ID})
	require.NoError(t, err)
	assert.Equal(t, "Fix it.\n\n## Definition of done\n\n- [ ] Tests added\n- [ ] Docs updated\n", tk.Body)
	_, err = f.svc.workspaceSvc.SetTicketTypeDoneChecklist(as(uOwner), task.ID, nil)
	require.NoError(t, err)
	got, err := f.svc.ticketsSvc.Get(as(uOwner), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, tk.Body, got.Body, "clearing the type never rewrites a ticket born with its lines")

	require.NoError(t, f.store.Tickets.LinkPR(ctx, tk.ID, tickets.PRRef{Owner: "acme", Repo: "app", Number: 8}, tickets.PRStateOpen))
	_, err = f.svc.reviewSvc.ApplyCheckRun(ctx, "acme/app", 8, checkRun(80, "ccc333", "completed", "success"))
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.TestPass(onDevice(uOwner), tk.ID, tickets.TestReport{Checked: []string{"Sign in works"}}, false)
	require.NoError(t, err)
	thread, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, "workspace-default", tk.ID, uOwner)
	require.NoError(t, err)
	_, _, err = f.svc.chatSvc.PostNote(as(uOwner), thread.ID, uOwner, "Built it", chat.NoteFileInput{Name: "n.md", Markdown: "x"})
	require.NoError(t, err)
	deliverEvidence(t, f)

	e, err := f.svc.ticketsSvc.Evidence(as(uReader), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, &tickets.Checklist{Done: 0, Total: 2}, e.Checklist)
	assert.False(t, e.Proven, "checks, test and note are on the head, but two done lines are open")
	proven, err := f.svc.ticketsSvc.ProvenTickets(as(uReader), pGeneral)
	require.NoError(t, err)
	assert.NotContains(t, proven, tk.ID)

	_, err = f.svc.ticketsSvc.UpdateTicket(as(uOwner), tk.ID, "Login, renamed", tk.Body)
	require.NoError(t, err)
	assert.Empty(t, deliverEvidence(t, f), "a write that moves no done line tells no page")

	for i, line := range []string{"Tests added", "Docs updated"} {
		current, err := f.svc.ticketsSvc.Get(as(uOwner), tk.ID)
		require.NoError(t, err)
		_, err = f.svc.ticketsSvc.UpdateTicket(as(uOwner), tk.ID, current.Title, strings.Replace(current.Body, "- [ ] "+line, "- [x] "+line, 1))
		require.NoError(t, err)
		assert.Equal(t, []tickets.EvidenceChangedEvent{{TicketID: tk.ID, ProjectID: pGeneral, Cause: tickets.EvidenceChecklist}}, deliverEvidence(t, f),
			fmt.Sprintf("ticking line %d tells open pages and the board", i+1))
	}
	e, err = f.svc.ticketsSvc.Evidence(as(uReader), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, &tickets.Checklist{Done: 2, Total: 2}, e.Checklist)
	assert.True(t, e.Proven)
	proven, err = f.svc.ticketsSvc.ProvenTickets(as(uReader), pGeneral)
	require.NoError(t, err)
	assert.True(t, proven[tk.ID], "the board's marker reads the same lines")
}
