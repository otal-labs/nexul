package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestDocFeedback_OneOpenTicketPerDocCollectsReports walks reports on a doc through the real tickets, docs, chat and
// permissions: refusals file nothing, the first report opens a labelled ticket on the doc, the next joins its thread,
// and once that ticket is done a new report opens another.
func TestDocFeedback_OneOpenTicketPerDocCollectsReports(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	report := tickets.DocReport{DocID: f.doc, Text: "Step 3 names the wrong flag\nIt is --force now", Quote: "Run it with\n--yes"}

	_, err := s.ReportDoc(as(uReader), report)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading the doc is not enough without writing tickets")
	_, err = s.ReportDoc(as(uWriter), report)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "writing tickets is not enough without reading the doc")
	_, err = s.ReportDoc(as(uOwner), tickets.DocReport{DocID: f.doc, Text: strings.Repeat("x", tickets.MaxFeedbackText+1)})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.ReportDoc(as(uOwner), tickets.DocReport{DocID: f.doc, Text: " "})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	filed, err := s.ListByDoc(as(uOwner), f.doc)
	require.NoError(t, err)
	require.Empty(t, filed, "a refused report files nothing")

	// A labelled ticket on the doc in another project must not capture the doc's reports.
	now := time.Now()
	require.NoError(t, f.store.Projects.Create(context.Background(), &workspace.Project{ID: "p-side", Name: "Side", Prefix: "SID", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now}))
	elsewhere, err := s.Create(as(uOwner), "p-side", "Side note", "", f.doc, "", tickets.CreateOptions{Labels: []string{tickets.FeedbackLabel}})
	require.NoError(t, err)

	first, err := s.ReportDoc(as(uOwner), report)
	require.NoError(t, err)
	assert.False(t, first.Joined)
	assert.NotEqual(t, elsewhere.ID, first.Ticket.ID)
	assert.Equal(t, "project-general", first.Ticket.ProjectID)
	assert.Equal(t, f.doc, first.Ticket.DocID)
	assert.Equal(t, []string{tickets.FeedbackLabel}, first.Ticket.Labels)
	assert.Equal(t, "Doc feedback: Step 3 names the wrong flag", first.Ticket.Title, "the title never copies the doc's own")
	assert.Equal(t, "> Run it with\n> --yes\n\nStep 3 names the wrong flag\nIt is --force now", first.Ticket.Body)

	second, err := s.ReportDoc(as(uOwner), tickets.DocReport{DocID: f.doc, Text: "The screenshot is from the old UI"})
	require.NoError(t, err)
	assert.True(t, second.Joined)
	assert.Equal(t, first.Ticket.ID, second.Ticket.ID)
	thread, err := f.store.Chat.GetTicketThread(context.Background(), first.Ticket.ID)
	require.NoError(t, err)
	msgs, err := f.store.Chat.ListMessages(context.Background(), thread.ID, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	assert.Equal(t, uOwner, msgs[0].AuthorID)
	assert.Equal(t, "The screenshot is from the old UI", msgs[0].Body)
	require.NoError(t, f.store.Access.Set(context.Background(), "doc", f.doc, uWriter, grant("docs:read"), nil))
	byWriter, err := s.ReportDoc(as(uWriter), tickets.DocReport{DocID: f.doc, Text: "Step 4 is missing"})
	require.NoError(t, err, "a reader who writes tickets in the doc's project reaches its own feedback ticket")
	assert.Equal(t, first.Ticket.ID, byWriter.Ticket.ID)

	_, err = s.UpdateStatus(as(uOwner), first.Ticket.ID, "done")
	require.NoError(t, err)
	third, err := s.ReportDoc(as(uOwner), tickets.DocReport{DocID: f.doc, Text: "Wrong again"})
	require.NoError(t, err)
	assert.False(t, third.Joined)
	assert.NotEqual(t, first.Ticket.ID, third.Ticket.ID, "a done ticket collects nothing more")
}

// TestDocFeedback_ReportsAtOnceOpenOneTicket fires first reports on a doc together: exactly one opens the ticket.
func TestDocFeedback_ReportsAtOnceOpenOneTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	var wg sync.WaitGroup
	opened := make(chan string, 10)
	for range 10 {
		wg.Go(func() {
			res, err := s.ReportDoc(as(uOwner), tickets.DocReport{DocID: f.doc, Text: "Wrong"})
			assert.NoError(t, err)
			if err == nil && !res.Joined {
				opened <- res.Ticket.ID
			}
		})
	}
	wg.Wait()
	close(opened)
	assert.Len(t, opened, 1)
	filed, err := s.ListByDoc(as(uOwner), f.doc)
	require.NoError(t, err)
	assert.Len(t, filed, 1)
}
