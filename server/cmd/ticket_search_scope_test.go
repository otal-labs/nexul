package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Better hits in a project the caller may not open must not use up the answer.
func TestTicketSearch_FindsWhatTheCallerReads_PastBetterHitsTheyDoNot(t *testing.T) {
	t.Parallel()
	c, hidden, open := newHookCast(t)
	for i := range 20 {
		toolJSON(t, c.h, c.owner, "ticket_create", fmt.Sprintf(`{"project_id":%q,"title":"lantern lantern lantern %d"}`, hidden, i))
	}
	theirs := toolJSON(t, c.h, c.owner, "ticket_create", fmt.Sprintf(`{"project_id":%q,"title":"A long title that names the lantern only once among many other words"}`, open))["id"]

	found, err := c.svc.ticketsSvc.Search(as("u-carol"), "lantern", 20)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, theirs, found[0].ID)

	all, err := c.svc.ticketsSvc.Search(as("u-bob"), "lantern", 20)
	require.NoError(t, err)
	assert.Len(t, all, 20, "who reads both still gets the best ones first")
}
