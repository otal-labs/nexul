package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
)

// brokenRules is every listed invariant this database breaks now, by name.
func brokenRules(t *testing.T, f permFixture) map[string][]string {
	t.Helper()
	got, err := storage.CheckInvariants(t.Context(), f.db, true)
	require.NoError(t, err)
	out := map[string][]string{}
	for _, v := range got {
		out[v.Name] = v.Keys
	}
	return out
}

// Every way a ticket gets a lane or a type refuses another project's, and hands out nothing written in that project.
func TestTicket_LaneOrTypeOfAnotherProject_IsRefused(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	lane, err := f.svc.workspaceSvc.CreateCategory(as(uOwner), vault, "Vault lane", "", nil)
	require.NoError(t, err)
	kind, err := f.svc.workspaceSvc.CreateTicketType(as(uOwner), vault, "Vault type", "")
	require.NoError(t, err)
	_, err = f.svc.workspaceSvc.SetTicketTypeTemplate(as(uOwner), kind.ID, "vault template text")
	require.NoError(t, err)
	create := func(opt tickets.CreateOptions) func() error {
		return func() error {
			tk, err := f.svc.ticketsSvc.Create(as(uWriter), pGeneral, "Login", "", "", "", opt)
			assert.Nil(t, tk)
			return err
		}
	}
	for name, write := range map[string]func() error{
		"create in the lane":   create(tickets.CreateOptions{CategoryID: lane.ID}),
		"create with the type": create(tickets.CreateOptions{TypeID: kind.ID, ViaMCP: true}),
		"change to the type":   func() error { _, err := f.svc.ticketsSvc.SetType(as(uWriter), f.ticket.ID, kind.ID); return err },
		"move into the lane":   func() error { return f.svc.workspaceSvc.MoveTicketToCategory(as(uWriter), f.ticket.ID, lane.ID) },
		"a type that is gone":  func() error { _, err := f.svc.ticketsSvc.SetType(as(uWriter), f.ticket.ID, "tt-gone"); return err },
		"create, type gone":    create(tickets.CreateOptions{TypeID: "tt-gone"}),
		"create, lane gone":    create(tickets.CreateOptions{CategoryID: "c-gone"}),
	} {
		t.Run(name, func(t *testing.T) { //nolint:paralleltest // shares the fixture
			err := write()
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.NotContains(t, err.Error(), "Vault", "the refusal names nothing of the other project")
		})
	}
	assert.Empty(t, brokenRules(t, f))
}
