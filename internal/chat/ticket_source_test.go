package chat

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

func TestMessageForTicket_ReadsOnlyALiveMessageItsCallerReads(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	m, err := s.PostMessage(t.Context(), c.ID, "u-1", "Login loops")
	require.NoError(t, err)
	as := func(id string) context.Context { return identity.WithActor(t.Context(), identity.Actor{ID: id}) }

	_, _, err = s.MessageForTicket(t.Context(), " ")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, _, err = s.MessageForTicket(as("u-3"), m.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "someone outside the DM")
	got, conv, err := s.MessageForTicket(as("u-2"), m.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{m.ID, c.ID}, []string{got.ID, conv.ID})

	require.NoError(t, s.LinkTicket(t.Context(), m.ID, "t-1"))
	updated := repo.eventsFor(TopicMessageUpdated)
	require.Len(t, updated, 1)
	evt := updated[0].Payload.(MessageUpdatedEvent)
	assert.Equal(t, "t-1", evt.Message.TicketID, "open threads show the link from the frame")
	assert.True(t, evt.MembersOnly)
	require.ErrorIs(t, s.LinkTicket(t.Context(), "missing", "t-1"), apperrs.ErrNotFound)

	require.NoError(t, s.DeleteMessage(t.Context(), m.ID, "u-1"))
	_, _, err = s.MessageForTicket(as("u-2"), m.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a deleted message files nothing")
}

type countingRefs struct {
	calls int
	refs  map[string]TicketRef
	err   error
}

func (c *countingRefs) TicketRefs(_ context.Context, ticketIDs []string) (map[string]TicketRef, error) {
	c.calls++
	return c.refs, c.err
}

func TestListMessages_NamesFiledTicketsInOneLookupPerList(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	c, err := s.CreateDM(t.Context(), "w-1", "u-1", []string{"u-2"})
	require.NoError(t, err)
	for i, ticketID := range []string{"t-1", "t-2", "t-3", ""} {
		m, err := s.PostMessage(t.Context(), c.ID, "u-1", fmt.Sprintf("message %d", i))
		require.NoError(t, err)
		if ticketID != "" {
			require.NoError(t, s.LinkTicket(t.Context(), m.ID, ticketID))
		}
	}
	refs := &countingRefs{err: errors.New("database is locked")}
	s.SetTicketRefs(refs)

	_, err = s.ListMessages(t.Context(), c.ID, "u-1", 50)
	require.ErrorContains(t, err, "database is locked", "a list that cannot name its tickets fails rather than drop the links")

	refs.err = nil
	refs.refs = map[string]TicketRef{"t-1": {Key: "ACME-1", Title: "Login loops"}, "t-3": {Title: "Disk full"}}
	refs.calls = 0
	ms, err := s.ListMessages(t.Context(), c.ID, "u-1", 50)
	require.NoError(t, err)
	paged, _, err := s.PageMessages(t.Context(), c.ID, "u-1", paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, 2, refs.calls, "one lookup per list, however many messages were filed")
	named := map[string]TicketRef{}
	for _, m := range append(ms, paged...) {
		named[m.TicketID] = TicketRef{Key: m.TicketKey, Title: m.TicketTitle}
	}
	assert.Equal(t, map[string]TicketRef{"t-1": {Key: "ACME-1", Title: "Login loops"}, "t-2": {}, "t-3": {Title: "Disk full"}, "": {}}, named,
		"t-2, which the caller may not read, keeps only its id")
}
