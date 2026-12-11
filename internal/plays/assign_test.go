package plays_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/plays"
)

func TestAssignPlay_Refused_SaysWhyAndQueuesNothing(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T, r *rig, fix *plays.Play)
		ctx     func(ctx context.Context) context.Context
		playID  func(t *testing.T, r *rig, fix *plays.Play) string
		want    error
		mention string
	}{
		{"an automation's token, which queues with runPlay", nil,
			func(ctx context.Context) context.Context { return asAutomation(ctx, tester) }, nil, apperrs.ErrForbidden, "runPlay"},
		{"no signed-in person", nil, func(ctx context.Context) context.Context { return ctx }, nil, apperrs.ErrForbidden, "signed-in person"},
		{"a play that does not exist", nil, nil, func(*testing.T, *rig, *plays.Play) string { return "missing" }, apperrs.ErrNotFound, ""},
		{"a person the play is closed to", func(_ *testing.T, r *rig, fix *plays.Play) { r.Exclude(tester, fix.ID) }, nil, nil, nil, ""},
		{"a ticket an agent holds a claim on", func(_ *testing.T, r *rig, _ *plays.Play) { r.SetClaim("t-1", "alice") }, nil, nil,
			apperrs.ErrConflict, "alice holds a claim on this ticket; release it"},
		{"a doc play", nil, nil, func(t *testing.T, r *rig, _ *plays.Play) string { return r.docPlay(t, "Write it") },
			apperrs.ErrInvalid, "only a ticket play is assigned to a ticket"},
		{"another person's run waiting there", func(t *testing.T, r *rig, _ *plays.Play) {
			_, err := r.Runner.AssignPlay(as(t.Context(), dev), r.play(t, "Review it").ID, "t-1", plays.ViaWeb)
			require.NoError(t, err)
		}, nil, nil, apperrs.ErrConflict, "Review it is already queued on this ticket"},
		{"a run going there", func(t *testing.T, r *rig, _ *plays.Play) {
			_, err := r.Runner.AssignPlay(as(t.Context(), dev), r.play(t, "Review it").ID, "t-1", plays.ViaWeb)
			require.NoError(t, err)
			r.dispatch(t)
		}, nil, nil, apperrs.ErrConflict, "Review it is running on this ticket"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			fix := r.play(t, "Fix it")
			r.ticket("t-1")
			if tt.setup != nil {
				tt.setup(t, r, fix)
			}
			before := len(r.queued(t, "t-1"))
			ctx := as(t.Context(), tester)
			if tt.ctx != nil {
				ctx = tt.ctx(t.Context())
			}
			playID := fix.ID
			if tt.playID != nil {
				playID = tt.playID(t, r, fix)
			}

			_, err := r.Runner.AssignPlay(ctx, playID, "t-1", plays.ViaWeb)

			require.Error(t, err)
			if tt.want != nil {
				assert.ErrorIs(t, err, tt.want)
			}
			assert.Contains(t, err.Error(), tt.mention)
			assert.Len(t, r.queued(t, "t-1"), before, "a refused assignment queues nothing")
		})
	}
}

// TestAssignPlay_AfterTheRunEnds_AssignsAgain: only a run waiting or going holds the ticket; one that ended does not.
func TestAssignPlay_AfterTheRunEnds_AssignsAgain(t *testing.T) {
	r := newRig(t, openStore(t))
	r.ticket("t-1")
	_, err := r.Runner.AssignPlay(as(t.Context(), dev), r.play(t, "Review it").ID, "t-1", plays.ViaWeb)
	require.NoError(t, err)
	r.dispatch(t)
	r.endRuns(t, "t-1")

	_, err = r.Runner.AssignPlay(as(t.Context(), tester), r.play(t, "Fix it").ID, "t-1", plays.ViaWeb)
	require.NoError(t, err)
}

func TestAssignPlay_RunsAsTheAssignerThroughTheQueue_NotAsTheDeveloper(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.ticket("t-1")

	it, err := r.Runner.AssignPlay(as(t.Context(), tester), fix.ID, "t-1", plays.ViaMCP)
	require.NoError(t, err)
	assert.Equal(t,
		[]any{plays.QueueQueued, tester, plays.MomentTicketAssigned, plays.RunOnCauser, plays.ViaMCP, "", ""},
		[]any{it.Status, it.PersonID, it.Moment, it.RunOn, it.Via, it.AutoPlayID, it.AutomationID})
	assert.True(t, r.Kicked())

	r.dispatch(t)
	started := r.only(t, "t-1")
	require.Equal(t, plays.QueueStarted, started.Status, started.Reason)
	trail, err := r.store.PlayTrails.GetTrail(t.Context(), started.TrailID)
	require.NoError(t, err)
	assert.Equal(t, []any{tester, plays.ViaMCP}, []any{trail.StarterID, trail.Via})
	assert.False(t, r.LastChoice().Auto, "an assignment is the person's own choice, not an auto play")
	assert.True(t, r.LastChoice().Assigned, "placement passes over a shared computer whose owner refused auto plays")
}

func TestAssignPlay_Reassigning_ReplacesTheAssignersOwnWaitingRun(t *testing.T) {
	r := newRig(t, openStore(t))
	fix, review := r.play(t, "Fix it"), r.play(t, "Review it")
	r.ticket("t-1")
	ctx := as(t.Context(), tester)

	first, err := r.Runner.AssignPlay(ctx, fix.ID, "t-1", plays.ViaWeb)
	require.NoError(t, err)
	again, err := r.Runner.AssignPlay(ctx, fix.ID, "t-1", plays.ViaWeb)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID, "assigning the same play again answers the waiting run")

	second, err := r.Runner.AssignPlay(ctx, review.ID, "t-1", plays.ViaWeb)
	require.NoError(t, err)

	byID := map[string]*plays.QueueItem{}
	for _, it := range r.queued(t, "t-1") {
		byID[it.ID] = it
	}
	require.Len(t, byID, 2)
	assert.Equal(t, []any{plays.QueueCancelled, "reassigned to Review it"}, []any{byID[first.ID].Status, byID[first.ID].Reason})
	assert.Equal(t, plays.QueueQueued, byID[second.ID].Status)
}

func TestAssignPlay_OverHTTPAndMCP_RecordsWhereItCameFrom_AndMCPRefusesRunChoices(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	r.ticket("t-1")
	r.ticket("t-2")
	routes := plays.NewRunHandler(r.Runner, nil).Routes()
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(as(t.Context(), tester), http.MethodPost, "/api/plays/"+fix.ID+"/assign", strings.NewReader(body))
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusBadRequest, post(`{"ticket_id":`).Code)
	assert.Equal(t, http.StatusNotFound, post(`{"ticket_id":"t-missing"}`).Code)
	rec := post(`{"ticket_id":"t-1"}`)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	var it plays.QueueItem
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &it))
	assert.Equal(t, []any{plays.ViaWeb, tester}, []any{it.Via, it.PersonID})

	ctx := as(t.Context(), tester)
	_, err := tool(t, r, ctx, "play_run", `{"play_id":"`+fix.ID+`","target_type":"ticket","target_id":"t-2","queue":true,"model":"sonnet"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a queued run carries no per-run choices, so none is silently dropped")
	_, err = tool(t, r, ctx, "play_run", `{"play_id":"`+fix.ID+`","target_type":"doc","target_id":"t-2","queue":true}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	out, err := tool(t, r, ctx, "play_run", `{"play_id":"`+fix.ID+`","target_type":"ticket","target_id":"t-2","queue":true}`)
	require.NoError(t, err)
	assert.Equal(t, plays.ViaMCP, out.(*plays.QueueItem).Via)
}

// barrierQueue holds every caller's read of a ticket's queue until all n have read it, so each one's checks pass
// before any of them writes, as a burst of assignments in the same instant would.
type barrierQueue struct {
	plays.QueueRepo
	n    int
	mu   sync.Mutex
	seen int
	all  chan struct{}
}

func (b *barrierQueue) ListQueueByTarget(ctx context.Context, targetType plays.TargetType, targetID string) ([]*plays.QueueItem, error) {
	items, err := b.QueueRepo.ListQueueByTarget(ctx, targetType, targetID)
	b.mu.Lock()
	b.seen++
	if b.seen == b.n {
		close(b.all)
	}
	b.mu.Unlock()
	<-b.all
	return items, err
}

func TestAssignPlay_ManyAtOnce_OneLandsAndTheRestAreRefused(t *testing.T) {
	const n = 4
	store := openStore(t)
	r := &rig{clock: time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC), store: store}
	q := &barrierQueue{QueueRepo: store.PlayQueue, n: n, all: make(chan struct{})}
	r.QueueRig = plays.NewQueueRig(store.Plays, store.PlayTrails, q, ws, project, func() time.Time { return r.clock })
	r.ticket("t-1")
	type call struct{ person, playID string }
	calls := make([]call, n)
	for i := range calls {
		calls[i] = call{fmt.Sprintf("u-%d", i), r.play(t, fmt.Sprintf("Play %d", i)).ID}
		r.Grant(calls[i].person)
	}

	errs := make([]error, n)
	var wg sync.WaitGroup
	for i, c := range calls {
		wg.Go(func() { _, errs[i] = r.Runner.AssignPlay(as(t.Context(), c.person), c.playID, "t-1", plays.ViaWeb) })
	}
	wg.Wait()

	landed := 0
	for _, err := range errs {
		if err == nil {
			landed++
			continue
		}
		require.ErrorIs(t, err, apperrs.ErrConflict)
	}
	assert.Equal(t, 1, landed, "one agent per ticket, however many assign at once")
	waiting := 0
	for _, it := range r.queued(t, "t-1") {
		if it.Status == plays.QueueQueued {
			waiting++
		}
	}
	assert.Equal(t, 1, waiting)
}

// TestStrangerTicket_OnlyAPersonOnTheirOwnDevice_StartsOrQueuesAPlay: an agent that has just read a stranger's text is who
// should not press, so a token is refused both pressing and assigning there, with the way out; a person signed in to the
// app still does both.
func TestStrangerTicket_OnlyAPersonOnTheirOwnDevice_StartsOrQueuesAPlay(t *testing.T) {
	r := newRig(t, openStore(t))
	fix := r.play(t, "Fix it")
	for _, id := range []string{"t-press", "t-assign"} {
		r.ticket(id, func(f *plays.Facts) { f.Stage, f.Stranger = plays.StageProgress, true })
	}
	token := as(t.Context(), dev)
	person := identity.WithActor(t.Context(), identity.Actor{ID: dev, Session: true})

	_, err := r.Runner.Run(token, plays.RunInput{PlayID: fix.ID, TargetType: plays.TargetTicket, TargetID: "t-press", Via: plays.ViaMCP})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "open the ticket and run the play yourself")
	_, err = r.Runner.AssignPlay(token, fix.ID, "t-assign", plays.ViaMCP)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	overMCP := identity.WithActor(t.Context(), identity.Actor{ID: dev, Session: true, MCP: true})
	_, err = r.Runner.Run(overMCP, plays.RunInput{PlayID: fix.ID, TargetType: plays.TargetTicket, TargetID: "t-press", Via: plays.ViaMCP})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a session's bearer over MCP is still an agent pressing")
	_, err = r.Runner.AssignPlay(overMCP, fix.ID, "t-assign", plays.ViaMCP)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Empty(t, r.queued(t, "t-assign"))

	_, err = r.Runner.Run(person, plays.RunInput{PlayID: fix.ID, TargetType: plays.TargetTicket, TargetID: "t-press", Via: plays.ViaWeb})
	require.NoError(t, err, "a person in the app reads it and presses")
	it, err := r.Runner.AssignPlay(person, fix.ID, "t-assign", plays.ViaWeb)
	require.NoError(t, err)
	assert.Equal(t, plays.QueueQueued, it.Status)
}
