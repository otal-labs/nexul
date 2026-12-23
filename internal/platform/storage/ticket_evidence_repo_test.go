package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/tickets"
)

// TestLatestEvidenceInProject_ReadsABodyOnlyWhereItMentionsADefinitionOfDone: the board's candidate read carries the
// body a definition-of-done count needs, and no other ticket's body.
func TestLatestEvidenceInProject_ReadsABodyOnlyWhereItMentionsADefinitionOfDone(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	checked := "Fix it.\n\n## Definition of done\n\n- [x] Tests added\n"
	for id, body := range map[string]string{"t-done": checked, "t-plain": "A long body nobody needs on the board.", "t-untested": checked, "t-unnoted": checked} {
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{ID: id, ProjectID: "p-1", Title: id, Body: body, Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})))
		for _, kind := range []string{tickets.EvidenceTest, tickets.EvidenceNote} {
			if id == "t-untested" && kind == tickets.EvidenceTest || id == "t-unnoted" && kind == tickets.EvidenceNote {
				continue
			}
			require.NoError(t, s.Tickets.RecordEvidence(ctx, tickets.EvidenceItem{
				ID: kind + "-" + id, TicketID: id, Kind: kind, Passed: true, Heads: []string{"aaa111"}, Attachments: []string{}, CreatedAt: time.Now(),
			}, nil))
		}
	}

	got, err := s.Tickets.LatestEvidenceInProject(ctx, "p-1")
	require.NoError(t, err)
	require.Len(t, got, 2, "a ticket without a test result or without a note cannot be proven, so it is never read")
	require.Len(t, got["t-done"], 1)
	require.Len(t, got["t-plain"], 1)
	assert.Equal(t, checked, got["t-done"][0].DoneBody)
	assert.Empty(t, got["t-plain"][0].DoneBody)
	assert.Equal(t, []string{"aaa111"}, got["t-done"][0].Heads, "the evidence itself reads as before")
}

// TestLatestEvidence_PicksEachTicketsRowsOnce: asked again for every evidence row, a ticket tested 3,000 times took nine
// seconds to open.
func TestLatestEvidence_PicksEachTicketsRowsOnce(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	for name, read := range map[string]func() error{
		"some tickets": func() error { _, err := s.Tickets.LatestEvidence(t.Context(), []string{"t-1"}); return err },
		"a project":    func() error { _, err := s.Tickets.LatestEvidenceInProject(t.Context(), "p-1"); return err },
	} {
		require.NoError(t, read(), name)
		query, args := st.Last()
		plan := queryPlan(t, s.db, query, args...)
		assert.Contains(t, plan, "SEARCH e USING INDEX sqlite_autoindex_ticket_evidence_1 (id=?)", name+": "+plan)
	}
}
