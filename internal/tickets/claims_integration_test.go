package tickets_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// openGate lets every caller act anywhere; who may claim is checked against the real permission table in server/cmd.
type openGate struct{}

func (openGate) RequireProject(context.Context, string, permissions.Action) error { return nil }
func (openGate) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}
func (openGate) CallerProjectsIn(context.Context, string, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}
func (openGate) Require(context.Context, string, permissions.Action) error { return nil }

func as(login string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: login})
}

func claimService(t *testing.T) (*tickets.Service, *sql.DB) {
	t.Helper()
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(openGate{})
	return svc, db
}

// claimTopics lists the claim events written for ticketID, oldest first.
func claimTopics(t *testing.T, db *sql.DB, ticketID string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT topic FROM outbox WHERE topic LIKE 'ticket.claim%' AND json_extract(payload, '$.ticket.id') = ? ORDER BY created_at, rowid`, ticketID)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var topic string
		require.NoError(t, rows.Scan(&topic))
		out = append(out, topic)
	}
	require.NoError(t, rows.Err())
	return out
}

// TestClaim_OneHolderAtATimeAndItsIdStaysWithIt: a bad lease and an automation are refused; a live claim refuses
// everyone else, the same person's second worker included; its id renews it only for its holder, is on no ticket read,
// and a made-up one is never adopted; anyone who may change the ticket releases it.
func TestClaim_OneHolderAtATimeAndItsIdStaysWithIt(t *testing.T) {
	t.Parallel()
	svc, db := claimService(t)
	tk, err := svc.Create(as("alice"), "project-general", "Flaky upload", "", "", "")
	require.NoError(t, err)

	for _, minutes := range []int{0, -5, tickets.MaxClaimMinutes + 1} {
		_, _, err = svc.Claim(as("alice"), tk.ID, minutes, "")
		require.ErrorIs(t, err, apperrs.ErrInvalid, "%d minutes", minutes)
	}
	bot := identity.WithActor(context.Background(), identity.Actor{ID: "alice", Automation: &identity.AutomationRef{ID: "auto-1"}})
	_, _, err = svc.Claim(bot, tk.ID, 30, "")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "an automation holds no claim")

	first, claimID, err := svc.Claim(as("alice"), tk.ID, 30, "")
	require.NoError(t, err)
	require.NotEmpty(t, claimID)
	assert.Equal(t, "alice", first.Claim.By)
	_, _, err = svc.Claim(as("bob"), tk.ID, 30, "")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "alice", "the refusal names who holds it")
	_, _, err = svc.Claim(as("alice"), tk.ID, 30, "")
	require.ErrorIs(t, err, apperrs.ErrConflict, "a second worker of the same person has no claim id, so it is refused too")
	_, _, err = svc.Claim(as("bob"), tk.ID, 30, claimID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the id renews only for the claim's own holder")
	_, _, err = svc.Claim(as("alice"), tk.ID, 30, "made-up")
	require.ErrorIs(t, err, apperrs.ErrConflict, "an id that is not the ticket's claim is refused, never adopted")

	renewed, renewedID, err := svc.Claim(as("alice"), tk.ID, 60, claimID)
	require.NoError(t, err)
	assert.Equal(t, claimID, renewedID)
	assert.True(t, renewed.Claim.Until.After(*first.Claim.Until), "a renewal moves the lease on")
	read, err := svc.Get(as("bob"), tk.ID)
	require.NoError(t, err)
	raw, err := json.Marshal(read)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), claimID, "no ticket read carries the claim's id")

	_, err = svc.ReleaseClaim(as("bob"), tk.ID)
	require.NoError(t, err, "anyone who may change the ticket frees it")
	again, err := svc.ReleaseClaim(as("bob"), tk.ID)
	require.NoError(t, err, "releasing a free ticket changes nothing")
	assert.Nil(t, again.Claim)
	_, _, err = svc.Claim(as("alice"), tk.ID, 30, claimID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a released claim cannot be renewed")
	_, _, err = svc.Claim(as("bob"), tk.ID, 30, "")
	require.NoError(t, err, "a released ticket is free to claim")

	assert.Equal(t, []string{tickets.TopicClaimed, tickets.TopicClaimed, tickets.TopicClaimReleased, tickets.TopicClaimed}, claimTopics(t, db, tk.ID),
		"each claim, renewal and release is published, and a refused one writes nothing")
	var leaked int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE instr(CAST(payload AS TEXT), ?) > 0`, claimID).Scan(&leaked))
	assert.Zero(t, leaked, "no event carries the claim's id")
}

// TestLapseClaims_FreesTheTicketOnceAndStartsNothing: a claim past its lease lapses on the next pass, published once and
// with no other event, so nothing that follows a ticket's moves starts a run; the ticket is ready again and waits in its
// holder's Needs you lane, and the loop sleeps until the next live claim's lease ends.
func TestLapseClaims_FreesTheTicketOnceAndStartsNothing(t *testing.T) {
	t.Parallel()
	svc, db := claimService(t)
	wait, err := svc.LapseClaims(t.Context())
	require.NoError(t, err)
	assert.Greater(t, wait, time.Hour, "with no live claim the loop sleeps until a commit wakes it")

	tk, err := svc.Create(as("alice"), "project-general", "Nightly export hangs", "It stops after the last invoice.", "", "")
	require.NoError(t, err)
	_, _, err = svc.Claim(as("alice"), tk.ID, 30, "")
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE tickets SET claimed_until = ? WHERE id = ?`, time.Now().Add(-time.Minute).Unix(), tk.ID)
	require.NoError(t, err)
	var before int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&before))

	_, err = svc.LapseClaims(t.Context())
	require.NoError(t, err)
	_, err = svc.LapseClaims(t.Context())
	require.NoError(t, err)

	rows, err := db.Query(`SELECT topic, payload FROM outbox ORDER BY created_at, rowid LIMIT -1 OFFSET ?`, before)
	require.NoError(t, err)
	var written []string
	var event tickets.ClaimEvent
	for rows.Next() {
		var topic string
		var payload []byte
		require.NoError(t, rows.Scan(&topic, &payload))
		require.NoError(t, json.Unmarshal(payload, &event))
		written = append(written, topic)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	assert.Equal(t, []string{tickets.TopicClaimExpired}, written, "one lapse, once, and nothing an auto play waits on")
	assert.Contains(t, event.Ticket.Body, "It stops after the last invoice.", "the event carries the whole ticket, which a list's read does not")

	got, err := svc.Get(as("alice"), tk.ID)
	require.NoError(t, err)
	require.NotNil(t, got.Claim, "a lapsed claim keeps its holder")
	assert.Equal(t, "alice", got.Claim.By)
	assert.Nil(t, got.Claim.Until)
	ready, _, err := svc.PageTickets(as("alice"), tickets.TicketFilter{ProjectID: "project-general", Ready: true}, paging.Window{Limit: 100})
	require.NoError(t, err)
	assert.Contains(t, ids(ready), tk.ID, "a lapsed claim frees the ticket")
	lane, err := svc.PageLane(as("alice"), tickets.TicketFilter{ProjectID: "project-general", Lane: tickets.LaneNeedsYou}, paging.Window{Limit: 50})
	require.NoError(t, err)
	reasons := map[string]tickets.LaneReason{}
	for _, it := range lane.Items {
		reasons[it.Ticket.ID] = it.Reason
	}
	assert.Equal(t, tickets.ReasonClaimLapsed, reasons[tk.ID], "the stall waits on its holder")

	other, err := svc.Create(as("alice"), "project-general", "Search is slow", "", "", "")
	require.NoError(t, err)
	_, _, err = svc.Claim(as("alice"), other.ID, 30, "")
	require.NoError(t, err)
	wait, err = svc.LapseClaims(t.Context())
	require.NoError(t, err)
	assert.InDelta(t, 30*time.Minute, wait, float64(time.Minute), "the loop sleeps until the next lease ends")
}

// TestClaim_AnAssignedRunHoldsTheTicket_AnAutoRunWaitingOnAComputerDoesNot: a run a person assigned is an agent already
// on the ticket, so ready leaves it out and a claim is refused until it leaves the queue; an auto play's run held for an
// offline computer may wait forever, so it holds nothing (ADR 0281).
func TestClaim_AnAssignedRunHoldsTheTicket_AnAutoRunWaitingOnAComputerDoesNot(t *testing.T) {
	t.Parallel()
	svc, db := claimService(t)
	assigned, err := svc.Create(as("alice"), "project-general", "Invoices export", "", "", "")
	require.NoError(t, err)
	stuck, err := svc.Create(as("alice"), "project-general", "Search is slow", "", "", "")
	require.NoError(t, err)
	queue := func(id, ticketID, autoPlayID, moment string) {
		_, err := db.Exec(`INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id,
			automation_id, person_id, run_on, moment, via, priority, status, reason, trail_id, queued_at, not_before)
			VALUES (?, 'workspace-default', 'project-general', 'ticket', ?, 'play-1', 'Fix with AI', ?, '', 'bob', 'causer',
			?, 'web', 1, 'queued', 'offline', '', 0, 0)`, id, ticketID, autoPlayID, moment)
		require.NoError(t, err)
	}
	queue("q-1", assigned.ID, "", "ticket.assigned")
	queue("q-2", stuck.ID, "ap-1", "ticket.entered_stage")

	ready, _, err := svc.PageTickets(as("alice"), tickets.TicketFilter{ProjectID: "project-general", Ready: true}, paging.Window{Limit: 100})
	require.NoError(t, err)
	assert.NotContains(t, ids(ready), assigned.ID, "a ticket an agent is assigned to is not free")
	assert.Contains(t, ids(ready), stuck.ID, "an auto run waiting on an offline computer hides nothing")
	_, _, err = svc.Claim(as("alice"), assigned.ID, 30, "")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "a play is assigned to this ticket")
	assert.Empty(t, claimTopics(t, db, assigned.ID))
	_, _, err = svc.Claim(as("alice"), stuck.ID, 30, "")
	require.NoError(t, err)

	_, err = db.Exec(`UPDATE play_queue SET status = 'cancelled', decided_at = 1 WHERE id = 'q-1'`)
	require.NoError(t, err)
	_, _, err = svc.Claim(as("alice"), assigned.ID, 30, "")
	require.NoError(t, err, "once the run leaves the queue the ticket is free to claim")
}

func ids(ts []*tickets.Ticket) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
