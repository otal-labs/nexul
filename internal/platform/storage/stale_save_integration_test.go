package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

const sameReadSaves = 32

// saveAtOnce starts n saves together and counts the ones that landed; every other one must be a conflict.
func saveAtOnce(t *testing.T, n int, save func(i int) error) int {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = save(i)
		})
	}
	close(start)
	wg.Wait()
	landed := 0
	for _, err := range errs {
		if err == nil {
			landed++
			continue
		}
		require.True(t, errors.Is(err, apperrs.ErrConflict), "want a conflict, got %v", err)
	}
	return landed
}

// oneWorkspace places every project in the default workspace, as a single-workspace instance does.
type oneWorkspace struct{}

func (oneWorkspace) WorkspaceForProject(context.Context, string) (string, error) {
	return "workspace-default", nil
}

func (oneWorkspace) ProjectName(context.Context, string) (string, error) { return "General", nil }

func TestMemorySave_ManyAtOnceFromOneRead_OnlyOneLands(t *testing.T) {
	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	svc := memories.NewService(s.Memories, allowAll{}, oneWorkspace{}, nil)
	m, err := svc.Create(actor("alice"), "project-general", "Deploy quirks", "", "first", false, "")
	require.NoError(t, err)

	landed := saveAtOnce(t, sameReadSaves, func(i int) error {
		_, err := svc.UpdateWithFooter(actor("alice"), m.ID, m.Title, "", fmt.Sprintf("save %d", i), false, nil, "", m.Version)
		return err
	})

	assert.Equal(t, 1, landed)
	got, err := svc.Get(actor("alice"), m.ID)
	require.NoError(t, err)
	assert.Equal(t, m.Version+1, got.Version)
}

func TestTicketSave_ManyAtOnceFromOneRead_OnlyOneLands(t *testing.T) {
	db := newDB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(allowAll{})
	tests := []struct {
		name string
		read func(t *testing.T, tk *tickets.Ticket) tickets.SaveGuard
	}{
		{"by updated_at", func(t *testing.T, tk *tickets.Ticket) tickets.SaveGuard {
			// Read an hour back, so the first save lands in a later second than the read and the rest must see it.
			readAt := tk.UpdatedAt.Add(-time.Hour)
			_, err := db.Exec(`UPDATE tickets SET updated_at = ? WHERE id = ?`, readAt.Unix(), tk.ID)
			require.NoError(t, err)
			return tickets.SaveGuard{ReadAt: readAt}
		}},
		{"by revision, in the read's own second", func(_ *testing.T, tk *tickets.Ticket) tickets.SaveGuard {
			return tickets.SaveGuard{Revision: tk.Revision}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tk, err := svc.Create(actor("alice"), "project-general", "Login times out", "first", "", "")
			require.NoError(t, err)
			guard := tt.read(t, tk)

			landed := saveAtOnce(t, sameReadSaves, func(i int) error {
				title := tk.Title
				body := fmt.Sprintf("save %d", i)
				// Half rename only, which skips the live room's fence and so has only the write itself to order it.
				if i%2 == 0 {
					title, body = fmt.Sprintf("Login times out %d", i), tk.Body
				}
				_, err := svc.UpdateTicketGuarded(actor("alice"), tk.ID, &title, &body, guard)
				return err
			})

			assert.Equal(t, 1, landed)
		})
	}
}

// TestTicketRevision_EveryChangeRefusesASaveFromBeforeIt: each kind of change moves the revision by one, the answer
// carries the stored one, and a save made on the read before it is refused; what is no change to the ticket is not.
func TestTicketRevision_EveryChangeRefusesASaveFromBeforeIt(t *testing.T) {
	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(allowAll{})
	ctx := actor("alice")
	tk, err := svc.Create(ctx, "project-general", "Login times out", "first", "", "")
	require.NoError(t, err)
	assert.Equal(t, 1, tk.Revision)
	get := func() *tickets.Ticket {
		t.Helper()
		got, err := svc.Get(ctx, tk.ID)
		require.NoError(t, err)
		return got
	}
	columns, err := s.Statuses.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	other := columns[slices.IndexFunc(columns, func(c *workspace.Status) bool { return c.ID != string(tk.Status) })].ID

	changes := []struct {
		name string
		do   func() (*tickets.Ticket, error)
	}{
		{"a title and body save", func() (*tickets.Ticket, error) { return svc.UpdateTicket(ctx, tk.ID, "Login is slow", "second") }},
		{"a live room's commit", func() (*tickets.Ticket, error) { return nil, live(svc.CommitCollab(ctx, tk.ID, "", "third")) }},
		{"a new column", func() (*tickets.Ticket, error) { return svc.UpdateStatus(ctx, tk.ID, tickets.Status(other)) }},
		{"a place on the board", func() (*tickets.Ticket, error) {
			placed, err := svc.SetPosition(ctx, tk.ID, 4)
			return placed.Ticket, err
		}},
		{"a due date", func() (*tickets.Ticket, error) { return svc.SetDueOn(ctx, tk.ID, "2027-01-31") }},
		{"a priority", func() (*tickets.Ticket, error) { return svc.SetPriority(ctx, tk.ID, "high") }},
		{"a label", func() (*tickets.Ticket, error) { return svc.AddLabel(ctx, tk.ID, "login") }},
		{"a label gone", func() (*tickets.Ticket, error) { return svc.RemoveLabel(ctx, tk.ID, "login") }},
	}
	for _, tt := range changes {
		t.Run(tt.name, func(t *testing.T) {
			before := get()
			got, err := tt.do()
			require.NoError(t, err)
			after := get()
			assert.Equal(t, before.Revision+1, after.Revision)
			if got != nil {
				assert.Equal(t, after.Revision, got.Revision, "the answer can be saved from")
			}
			body := "stale"
			_, err = svc.UpdateTicketGuarded(ctx, tk.ID, nil, &body, tickets.SaveGuard{Revision: before.Revision})
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.Equal(t, after.Body, get().Body)
		})
	}

	before := get().Revision
	_, _, err = svc.Claim(ctx, tk.ID, 30, "")
	require.NoError(t, err)
	_, err = svc.RemoveLabel(ctx, tk.ID, "never-there")
	require.NoError(t, err)
	assert.Equal(t, before, get().Revision, "a claim and a label that was not there change nothing a save could lose")
	body := "fourth"
	saved, err := svc.UpdateTicketGuarded(ctx, tk.ID, nil, &body, tickets.SaveGuard{Revision: before})
	require.NoError(t, err)
	assert.Equal(t, before+1, saved.Revision)
}
