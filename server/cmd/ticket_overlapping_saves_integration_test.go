package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/composite"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
)

// readThen runs meanwhile right after the countdown-th read of a ticket: the instant someone else's save lands.
type readThen struct {
	tickets.Repo
	countdown int
	meanwhile func()
}

func (r *readThen) GetByID(ctx context.Context, id string) (*tickets.Ticket, error) {
	t, err := r.Repo.GetByID(ctx, id)
	r.countdown--
	// Once the interrupted save has written, a save landing now is simply the later one.
	if r.countdown == 0 && t.Title == "Login times out" && t.Body == "first" {
		r.meanwhile()
	}
	return t, err
}

// TestTicketSaves_OneLandingInsideAnother_KeepBoth lands every kind of save after each read every other one makes.
func TestTicketSaves_OneLandingInsideAnother_KeepBoth(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := signedIn(uOwner)
	repo := &readThen{Repo: f.store.Tickets}
	slow, quick := tickets.NewService(repo, f.store.Statuses, nil), f.svc.ticketsSvc
	slow.SetGate(f.svc.accessSvc)
	slow.SetMerges(f.store.Tickets)
	slow.SetTicketTypes(f.store.TicketTypes)
	byTool := func(fields string) func(*testing.T, *tickets.Service, string) {
		return func(t *testing.T, s *tickets.Service, id string) {
			_, err := tool(t, composite.TicketTools(s, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_update").Call(withTestMemo(ctx), json.RawMessage(fmt.Sprintf(`{"id":%q,%s}`, id, fields)))
			require.NoError(t, err)
		}
	}
	saves := map[string]struct {
		run         func(t *testing.T, s *tickets.Service, id string)
		title, body string
	}{
		"live commit": {body: "typed live", run: func(t *testing.T, s *tickets.Service, id string) {
			_, err := s.CommitCollab(ctx, id, "", "typed live")
			require.NoError(t, err)
		}},
		"rename": {title: "Renamed", run: func(t *testing.T, s *tickets.Service, id string) {
			_, err := s.UpdateTicket(ctx, id, "Renamed", "first")
			require.NoError(t, err)
		}},
		"ticket_update title": {title: "Renamed by tool", run: byTool(`"title":"Renamed by tool"`)},
		"ticket_update body":  {body: "written by tool", run: byTool(`"body":"written by tool"`)},
		"ticket_update edits": {body: "edited", run: byTool(`"edits":[{"find":"first","replace":"first, edited"}]`)},
		"restored version": {run: func(t *testing.T, s *tickets.Service, id string) {
			_, err := s.RestoreVersion(ctx, id, 1)
			require.NoError(t, err)
		}},
	}
	for outer, second := range saves {
		for _, inner := range []string{"live commit", "rename", "ticket_update title"} {
			first := saves[inner]
			// Edits apply again to text saved meanwhile, where these find nothing; a restore replaces the text or is replaced.
			if inner == "live commit" && (outer == "ticket_update edits" || outer == "restored version") {
				continue
			}
			t.Run(inner+" inside "+outer, func(t *testing.T) {
				landed := true
				for read := 1; landed; read++ {
					tk, err := quick.Create(ctx, pGeneral, "Login times out", "first", "", "")
					require.NoError(t, err)
					landed = false
					repo.countdown, repo.meanwhile = read, func() { landed = true; first.run(t, quick, tk.ID) }
					second.run(t, slow, tk.ID)
					if !landed {
						require.Greater(t, read, 1, "the save read nothing, so nothing landed inside it")
						return
					}
					got, err := quick.Get(ctx, tk.ID)
					require.NoError(t, err)
					assert.Equal(t, cmp.Or(second.title, first.title, "Login times out"), got.Title, "after read %d", read)
					assert.Contains(t, got.Body, cmp.Or(second.body, first.body, "first"), "after read %d", read)
				}
			})
		}
	}
	broken, err := storage.CheckInvariants(t.Context(), f.db, true)
	require.NoError(t, err)
	assert.Empty(t, broken)
}
