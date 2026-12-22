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
	for id, body := range map[string]string{"t-done": checked, "t-plain": "A long body nobody needs on the board."} {
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{ID: id, ProjectID: "p-1", Title: id, Body: body, Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})))
		require.NoError(t, s.Tickets.RecordEvidence(ctx, tickets.EvidenceItem{
			ID: "test-" + id, TicketID: id, Kind: tickets.EvidenceTest, Passed: true, Heads: []string{"aaa111"}, Attachments: []string{}, CreatedAt: time.Now(),
		}, nil))
	}

	got, err := s.Tickets.LatestEvidenceInProject(ctx, "p-1")
	require.NoError(t, err)
	require.Len(t, got["t-done"], 1)
	require.Len(t, got["t-plain"], 1)
	assert.Equal(t, checked, got["t-done"][0].DoneBody)
	assert.Empty(t, got["t-plain"][0].DoneBody)
	assert.Equal(t, []string{"aaa111"}, got["t-done"][0].Heads, "the evidence itself reads as before")
}
