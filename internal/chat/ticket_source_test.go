package chat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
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
