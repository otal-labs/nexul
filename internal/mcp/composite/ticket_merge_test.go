package composite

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
)

// proposals is a MergeRepo that records proposals; an agent's call never reaches the others.
type proposals struct {
	tickets.MergeRepo
	made map[string]string
}

func (p *proposals) GetMerge(_ context.Context, id string) (*tickets.Merge, error) {
	into, ok := p.made[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return &tickets.Merge{TicketID: id, IntoID: into, State: tickets.MergeProposed}, nil
}

func (p *proposals) ProposeMerge(_ context.Context, m tickets.Merge, _ time.Time, _ []tickets.Change, _ ...eventbus.OutboxEvent) (bool, error) {
	p.made[m.TicketID] = m.IntoID
	return true, nil
}

// TestTicketUpdate_MergeInto_TellsTheAgentItIsAProposal: an agent that read "applied" alone would think the duplicate
// was merged and closed; the answer says a person has yet to confirm, and the key resolves to the ticket kept.
func TestTicketUpdate_MergeInto_TellsTheAgentItIsAProposal(t *testing.T) {
	f := newFixture(t)
	made := &proposals{made: map[string]string{}}
	f.tickets.SetMerges(made)

	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"ids":["t-1","t-2"],"merge_into":"t-2"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "merge_into folds one ticket")
	out, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","merge_into":"REF-2"}`)
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"merge":"proposed"`)
	assert.Equal(t, map[string]string{"t-1": "t-2"}, made.made)
}
