package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/composite"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestIntegration_TicketClaim_AReaderCanNeitherClaimNorRelease: claiming and releasing are tickets:write changes on the
// real permission table, which internal/tickets' claim tests open to everyone.
func TestIntegration_TicketClaim_AReaderCanNeitherClaimNorRelease(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	tk, err := s.Create(as(uOwner), pGeneral, "Flaky upload", "", "", "")
	require.NoError(t, err)
	_, _, err = s.Claim(as(uReader), tk.ID, 30, "")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, _, err = s.Claim(as(uWriter), tk.ID, 30, "")
	require.NoError(t, err)
	_, err = s.ReleaseClaim(as(uReader), tk.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

// TestIntegration_TicketClaim_TwoWorkersOfOnePersonTakeDifferentTickets: two agents acting as one person each ask
// ticket_list for the next ready ticket and claim it; the second is never offered the first's, nor a blocked one, and
// claiming the first's is refused.
func TestIntegration_TicketClaim_TwoWorkersOfOnePersonTakeDifferentTickets(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	newUrgent := func(title string) *tickets.Ticket {
		tk, err := s.Create(as(uOwner), pGeneral, title, "", "", "", tickets.CreateOptions{Priority: tickets.PriorityUrgent})
		require.NoError(t, err)
		return tk
	}
	first, blocked, second := newUrgent("Login loop"), newUrgent("Rotate keys"), newUrgent("Billing page 500")
	_, err := s.AddBlocker(as(uOwner), blocked.ID, first.ID)
	require.NoError(t, err)
	tools := composite.TicketTools(s, f.svc.workspaceSvc, f.svc.reviewSvc)
	list, update := tool(t, tools, "ticket_list"), tool(t, tools, "ticket_update")
	next := func() string {
		ids, _ := callPage(t, f.svc.accessSvc, list, uWriter, `{"project_id":"`+pGeneral+`","ready":true,"limit":1}`)
		require.Len(t, ids, 1)
		return ids[0]
	}
	call := func(args string) (map[string]any, error) {
		out, err := update.Call(as(uWriter), json.RawMessage(args))
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		return got, nil
	}

	require.Equal(t, first.ID, next(), "the oldest urgent ticket comes first")
	claimed, err := call(`{"id":"` + first.ID + `","claim_minutes":30}`)
	require.NoError(t, err)
	claim := claimed["ticket"].(map[string]any)["claim"].(map[string]any)
	assert.Equal(t, uWriter, claim["by"])
	claimID, _ := claimed["claim_id"].(string)
	if claimID == "" {
		claimID, _ = claim["id"].(string)
	}
	require.NotEmpty(t, claimID, "the claim call returns the id that renews it")
	assert.NotContains(t, claim, "id", "the ticket itself never carries the claim's id")

	read, err := tool(t, tools, "ticket_get").Call(as(uOwner), json.RawMessage(`{"id":"`+first.ID+`"}`))
	require.NoError(t, err)
	rawRead, err := json.Marshal(read)
	require.NoError(t, err)
	assert.NotContains(t, string(rawRead), claimID, "another reader never learns the claim's id")
	_, listed := callPage(t, f.svc.accessSvc, list, uOwner, `{"project_id":"`+pGeneral+`"}`)
	rawList, err := json.Marshal(listed)
	require.NoError(t, err)
	assert.NotContains(t, string(rawList), claimID)
	_, _, err = s.Claim(as(uOwner), first.ID, 30, claimID)
	require.Error(t, err, "a claim id someone else got is no way in")
	_, _, err = s.Claim(as(uOwner), first.ID, 30, "made-up")
	require.ErrorIs(t, err, apperrs.ErrConflict, "an id that is not the ticket's claim is refused, never adopted")

	require.Equal(t, second.ID, next(), "the claimed ticket and the one it blocks are skipped")
	_, err = call(`{"id":"` + first.ID + `","claim_minutes":30}`)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = call(`{"id":"` + first.ID + `","claim_minutes":30,"claim_id":"` + claimID + `"}`)
	require.NoError(t, err, "its own claim id renews it")
	_, err = call(`{"id":"` + first.ID + `","claim_id":"` + claimID + `"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a claim id alone changes nothing, so it is refused")
	_, err = call(`{"id":"` + first.ID + `","claim_minutes":0}`)
	require.NoError(t, err)
	require.Equal(t, first.ID, next(), "released, it is next again")
}

// TestIntegration_TicketClaim_ReadyShowsEachViewerWhatTheRowByRowCheckShowed: ticket_list's ready filter, run in SQL,
// keeps for every viewer the tickets they may read that wait on no blocker they can read and that nobody holds,
// highest priority first, then oldest.
func TestIntegration_TicketClaim_ReadyShowsEachViewerWhatTheRowByRowCheckShowed(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	s := f.svc.ticketsSvc
	all, err := s.List(as(uOwner))
	require.NoError(t, err)
	require.Greater(t, len(all), 2)
	_, _, err = s.Claim(as(uOwner), all[0].ID, 30, "")
	require.NoError(t, err)
	_, err = s.SetPriority(as(uOwner), all[len(all)-1].ID, "high")
	require.NoError(t, err)
	// A run already building it, a stranger's mail or bot post, and a ticket Nexul filed from outside input are no agent's
	// next work; a ticket a person filed beside them is.
	newTicket := func(title string) *tickets.Ticket {
		tk, err := s.Create(as(uOwner), pGeneral, title, "", "", "")
		require.NoError(t, err)
		return tk
	}
	building, mailed, filed := newTicket("Cache warmup"), newTicket("Refund please"), newTicket("Crash: SIGSEGV (renderer)")
	crashed, grouped, legacy := newTicket("api crashed"), newTicket("TypeError: x is undefined"), newTicket("Retry webhooks")
	_, err = f.db.Exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
		VALUES ('tr-building', 'workspace-default', 'play-implement', 'Implement with AI', 'ticket', ?, ?, ?, 'web', 'running', ?)`, building.ID, building.ProjectID, uOwner, time.Now().Unix())
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE tickets SET reporter_kind = 'email', reporter_source = 'mallory@example.com' WHERE id = ?`, mailed.ID)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE tickets SET reporter_kind = 'automation', reporter_automation_id = '', reporter_automation_name = '' WHERE id = ?`, filed.ID)
	require.NoError(t, err)
	var stackID string
	require.NoError(t, f.db.QueryRow(`SELECT id FROM stacks LIMIT 1`).Scan(&stackID))
	_, err = f.db.Exec(`INSERT INTO stack_crash_tickets (stack_id, subject, ticket_id) VALUES (?, 'api', ?)`, stackID, crashed.ID)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO error_groups (id, stack_id, fingerprint, title, first_seen, last_seen, ticket_id, noted_at) VALUES ('eg-1', ?, 'fp-1', 'TypeError', 1, 1, ?, 1)`, stackID, grouped.ID)
	require.NoError(t, err)
	// A ticket a person filed before reporters were recorded reads as migration 0006 left it, and is ready like any other.
	_, err = f.db.Exec(`UPDATE tickets SET reporter_kind = 'user', reporter_login = '', reporter_automation_id = '', reporter_automation_name = '' WHERE id = ?`, legacy.ID)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO messages (id, conversation_id, author_id, author_kind, author_name, body, created_at, updated_at)
		VALUES ('m-bot', ?, 'bot-1', 'bot', 'Alerts', 'Disk 91% on db-1', 1, 1)`, f.channel.ID)
	require.NoError(t, err)
	posted, err := s.CreateFromMessage(as(uOwner), tickets.MessageTicket{MessageID: "m-bot", ProjectID: pGeneral, Title: "Disk filling"})
	require.NoError(t, err)
	skipped := map[string]bool{building.ID: true, filed.ID: true, crashed.ID: true, grouped.ID: true}
	// The prompts' own stranger test names what ready leaves out, so the two cannot drift apart.
	strangerWrote := func(id string) bool {
		stranger, err := s.StrangerWrote(t.Context(), id)
		require.NoError(t, err)
		return stranger
	}
	require.True(t, strangerWrote(mailed.ID) && strangerWrote(posted.Ticket.ID), "the mail and the bot's post are a stranger's")
	list := tool(t, composite.TicketTools(s, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_list")

	sawAny := false
	for _, user := range []string{uOwner, uReader, uWriter, uPlain, uOverwrite, uOutsider, uClient, uUnlisted, uNoRole} {
		t.Run(user, func(t *testing.T) {
			ctx := as(user)
			readable, err := s.List(ctx)
			require.NoError(t, err)
			blockers, err := s.UnclearedBlockersOf(ctx, readable)
			require.NoError(t, err)
			want := slices.DeleteFunc(readable, func(tk *tickets.Ticket) bool {
				return skipped[tk.ID] || strangerWrote(tk.ID) || len(blockers[tk.ID]) > 0 || tk.Claim.Live(time.Now()) || isDone(ctx, t, f, tk)
			})
			slices.SortFunc(want, func(a, b *tickets.Ticket) int {
				return cmp.Or(b.Priority.Rank()-a.Priority.Rank(), a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
			})
			got := pageThrough(t, f.svc.accessSvc, list, user, `"ready":true,`)
			assert.Equal(t, ticketIDs(want), got)
			if user == uOwner {
				assert.Contains(t, got, legacy.ID, "a person's ticket from before reporters is offered")
			}
			sawAny = sawAny || len(got) > 0
		})
	}
	assert.True(t, sawAny, "some viewer saw a ticket, or the check proves nothing")
}

// isDone reads the stage of tk's column as the ticket's own project defines it.
func isDone(ctx context.Context, t *testing.T, f permFixture, tk *tickets.Ticket) bool {
	t.Helper()
	var kind string
	err := f.db.QueryRowContext(ctx, `SELECT kind FROM statuses WHERE id = ? AND project_id = ?`, string(tk.Status), tk.ProjectID).Scan(&kind)
	if err == sql.ErrNoRows {
		return tk.Status == tickets.StatusDone
	}
	require.NoError(t, err)
	return kind == "done"
}
