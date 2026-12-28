package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/mcp/composite"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// ticket_get gathers eight parts of one ticket. Each part once loaded the ticket again, body and labels included, so a long
// ticket was read nine times to be shown once.
func TestTicketGet_LoadsTheTicketOnce(t *testing.T) {
	t.Parallel()
	f, st := newCountedFixture(t)
	body := strings.Repeat("steps to reproduce ", 1000)
	_, err := f.svc.ticketsSvc.UpdateTicket(as(uOwner), f.ticket.ID, f.ticket.Title, body)
	require.NoError(t, err)
	get := tool(t, composite.TicketTools(f.svc.ticketsSvc, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_get")
	ctx := access.WithMemo(identity.WithActor(t.Context(), identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())

	st.Reset()
	_, err = get.Call(ctx, json.RawMessage(`{"id":"`+f.ticket.ID+`"}`))
	texts, read := st.Texts(), st.Bytes()

	require.NoError(t, err)
	loads, labels := 0, 0
	for _, text := range texts {
		if strings.Contains(text, "-- name: GetTicket :one") {
			loads++
		}
		if strings.Contains(text, "-- name: ListTicketLabels :many") {
			labels++
		}
	}
	assert.Equal(t, 1, loads, "the ticket itself")
	assert.Equal(t, 1, labels, "its labels")
	assert.Less(t, read, int64(2*len(body)), "bytes read for a ticket of 19 KB")
	t.Logf("%d statements, %d bytes", len(texts), read)
}

// A read handed a loaded ticket still asks whether this caller may see it: the ticket in hand is no proof of that.
func TestTicketReads_OfALoadedTicket_CheckTheCallerThemselves(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s, tk := f.svc.ticketsSvc, f.ticket
	for name, read := range map[string]func(context.Context) error{
		"history":      func(ctx context.Context) error { _, err := s.HistoryOf(ctx, tk); return err },
		"links":        func(ctx context.Context) error { _, err := s.LinksOf(ctx, tk); return err },
		"git links":    func(ctx context.Context) error { _, _, err := s.ListLinksOf(ctx, tk); return err },
		"fields":       func(ctx context.Context) error { _, err := s.FieldValuesOf(ctx, tk); return err },
		"evidence":     func(ctx context.Context) error { _, err := s.EvidenceOf(ctx, tk); return err },
		"visual check": func(ctx context.Context) error { _, err := s.VisualCheckOf(ctx, tk); return err },
		"test target":  func(ctx context.Context) error { _, err := s.TestTargetOf(ctx, tk); return err },
		"reviews": func(ctx context.Context) error {
			_, err := f.svc.reviewSvc.ListByTicketIn(ctx, tk.ProjectID, tk.ID)
			return err
		},
	} {
		require.NoError(t, read(as(uReader)), name)
		assert.ErrorIs(t, read(as(uPlain)), apperrs.ErrForbidden, name)
		assert.Error(t, read(as(uOutsider)), name)
	}
}
