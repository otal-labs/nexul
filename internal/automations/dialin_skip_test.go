package automations_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// fixable reads every event but the ones whose payload names "bad", until it is fixed.
// While elsewhere, every event happened in another workspace.
type fixable struct{ fixed, elsewhere atomic.Bool }

func (s *fixable) Workspaces(_ context.Context, _ string, payload []byte) ([]string, bool, error) {
	var p struct {
		Bad bool `json:"bad"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || (p.Bad && !s.fixed.Load()) {
		return nil, false, fmt.Errorf("resolve workspace: %w: workspace_id is a number", automations.ErrUnreadable)
	}
	return []string{"ws-2"}, !s.elsewhere.Load(), nil
}

func (s *dialinSetup) runningAutomation(t *testing.T, name string) (id string, conn *websocket.Conn) {
	t.Helper()
	created, token, err := s.svc.Create(t.Context(), "owner", "ws-1", name, []string{"tickets:read"})
	require.NoError(t, err)
	_, err = s.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	return created.ID, dialAnnounce(t, s.wsURL(token), automations.Frame{Name: name, Subscriptions: []string{"ticket.created"}})
}

// handle takes the next event off conn, reports it done and returns its id.
func handle(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var ev automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
	return ev.EventID
}

func (s *dialinSetup) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, s.db.QueryRow(query, args...).Scan(&n))
	return n
}

func TestDialinHandler_AnUnreadableEvent_IsKeptAndTheOnesAfterItAreHandledInOrder(t *testing.T) {
	setup := newDialinSetup(t, &fixable{})
	id, conn := setup.runningAutomation(t, "Relay")
	told := func() int {
		return setup.count(t, `SELECT COUNT(*) FROM outbox WHERE topic = 'automation.event_skipped'`)
	}
	now := time.Now()
	for _, ev := range [][2]string{{"ev-1", `{}`}, {"ev-2", `{"bad":true}`}, {"ev-3", `not json`}, {"ev-4", `{}`}} {
		setup.seedEvent(t, ev[0], "ticket.created", ev[1], now)
	}
	assert.Equal(t, []string{"ev-1", "ev-4"}, []string{handle(t, conn), handle(t, conn)})
	assert.Equal(t, 1, told(), "two in a row are one notice")

	store := storage.New(setup.db, []byte(settleStoreKey))
	letters, err := store.DeadLetters.List(t.Context(), 10, 0)
	require.NoError(t, err)
	require.Len(t, letters, 2)
	for _, l := range letters {
		assert.Equal(t, id, l.AutomationID)
		assert.Equal(t, 3, l.Attempts)
	}
	assert.Equal(t, 1, setup.count(t, `SELECT COUNT(*) FROM dead_letters WHERE event_id = 'ev-2' AND error LIKE '%"Relay"%workspace_id is a number'`), "with its reason")
	assert.Equal(t, 1, setup.count(t, `SELECT COUNT(*) FROM automation_runs WHERE event_id = 'ev-2' AND outcome = 'failure' AND error LIKE 'Skipped%'`), "and among its runs")

	require.Eventually(t, func() bool { return setup.count(t, `SELECT skipping FROM automation_cursors`) == 0 }, 20*time.Second, 5*time.Millisecond)
	setup.seedEvent(t, "ev-5", "ticket.created", `{"bad":true}`, now)
	require.Eventually(t, func() bool { return told() == 2 }, 20*time.Second, 5*time.Millisecond, "one handled in between starts a new streak")
}

func TestDialinHandler_AReplayedSkip_ReachesOnlyTheAutomationThatSkippedIt(t *testing.T) {
	scope := &fixable{}
	setup := newDialinSetup(t, scope)
	a, connA := setup.runningAutomation(t, "Relay")
	_, connB := setup.runningAutomation(t, "Mirror")
	setup.seedEvent(t, "ev-1", "ticket.created", `{"bad":true}`, time.Now())
	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, time.Now())
	require.Equal(t, "ev-2", handle(t, connA))
	require.Equal(t, "ev-2", handle(t, connB))
	letters := storage.New(setup.db, []byte(settleStoreKey)).DeadLetters
	require.Equal(t, 2, setup.count(t, `SELECT COUNT(*) FROM dead_letters WHERE event_id = 'ev-1'`), "each its own")
	replay := func() { require.NoError(t, deadletter.Replay(t.Context(), letters, nil, "ev-1:"+a)) }

	replay()
	require.Eventually(t, func() bool {
		return setup.count(t, `SELECT COUNT(*) FROM automation_runs WHERE event_id = 'ev-1' AND automation_id = ?`, a) == 2
	}, 20*time.Second, 5*time.Millisecond, "not fixed yet, it is skipped again")
	require.Equal(t, 2, setup.count(t, `SELECT COUNT(*) FROM dead_letters WHERE event_id = 'ev-1'`))

	scope.fixed.Store(true)
	replay()
	assert.Equal(t, "ev-1", handle(t, connA))
	setup.seedEvent(t, "ev-3", "ticket.created", `{}`, time.Now())
	assert.Equal(t, "ev-3", handle(t, connA), "it goes on from where it was, and once is enough")
	assert.Equal(t, "ev-3", handle(t, connB), "the other one is not handed it")
	assert.Zero(t, setup.count(t, `SELECT COUNT(*) FROM automation_replays`))
	assert.Equal(t, 1, setup.count(t, `SELECT COUNT(*) FROM dead_letters`))
}

// A replay it doesn't hear any more is a failed event again, with the reason, and tells nobody anew.
func TestDialinHandler_AReplayItDoesNotHear_IsBackInTheFailedEvents(t *testing.T) {
	scope := &fixable{}
	setup := newDialinSetup(t, scope)
	id, conn := setup.runningAutomation(t, "Relay")
	setup.seedEvent(t, "ev-1", "ticket.created", `{"bad":true}`, time.Now())
	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, time.Now())
	require.Equal(t, "ev-2", handle(t, conn))
	letters := storage.New(setup.db, []byte(settleStoreKey)).DeadLetters
	scope.fixed.Store(true)
	replayed := func(reason string) {
		t.Helper()
		require.NoError(t, deadletter.Replay(t.Context(), letters, nil, "ev-1:"+id))
		require.Eventually(t, func() bool {
			return setup.count(t, `SELECT COUNT(*) FROM dead_letters WHERE id = ? AND error LIKE ?`, "ev-1:"+id, "%"+reason+"%") == 1
		}, 20*time.Second, 5*time.Millisecond)
	}

	scope.elsewhere.Store(true)
	replayed("may not read it")
	scope.elsewhere.Store(false)
	// What it follows changes only as its code connects, so no delivery goes on with the old list.
	_, token, err := setup.svc.MintToken(t.Context(), "owner", id)
	require.NoError(t, err)
	dialAnnounce(t, setup.wsURL(token), automations.Frame{Name: "Relay", Subscriptions: []string{"doc.created"}})
	replayed("no longer follows ticket.created")
	assert.Zero(t, setup.count(t, `SELECT COUNT(*) FROM automation_replays`))
	assert.Equal(t, 1, setup.count(t, `SELECT COUNT(*) FROM outbox WHERE topic = 'automation.event_skipped'`), "only the skip was told")

	_, err = setup.svc.SetEnabled(t.Context(), "owner", id, false)
	require.NoError(t, err)
	require.ErrorIs(t, deadletter.Replay(t.Context(), letters, nil, "ev-1:"+id), apperrs.ErrConflict, "switched off, it could not run")
	assert.Equal(t, 1, setup.count(t, `SELECT COUNT(*) FROM dead_letters`))
}

// away answers twice that the event can't be read and then that the database is, until it is back.
type away struct {
	back  atomic.Bool
	asked atomic.Int32
}

func (s *away) Workspaces(context.Context, string, []byte) ([]string, bool, error) {
	if s.back.Load() {
		return nil, true, nil
	}
	if s.asked.Add(1)%3 != 0 {
		return nil, false, automations.ErrUnreadable
	}
	return nil, false, errors.New("database is locked")
}

func TestDialinHandler_AFailureThatIsNotTheEvents_NeverSkipsIt(t *testing.T) {
	scope := &away{}
	setup := newDialinSetup(t, scope)
	_, conn := setup.runningAutomation(t, "Relay")
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())
	require.Eventually(t, func() bool { return scope.asked.Load() > 9 }, 5*time.Second, time.Millisecond, "asked again on later passes")
	require.Zero(t, setup.count(t, `SELECT COUNT(*) FROM dead_letters`))
	scope.back.Store(true)
	assert.Equal(t, "ev-1", handle(t, conn))
}

func TestDialinHandler_ASkipThatCannotBeKept_WaitsAtTheEvent(t *testing.T) {
	setup := newDialinSetup(t, &fixable{})
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "Relay", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	announce := automations.Frame{Subscriptions: []string{"ticket.created"}}
	conn := dialAnnounce(t, setup.wsURL(token), announce)
	_, err = setup.db.Exec(`CREATE TRIGGER full BEFORE INSERT ON dead_letters BEGIN SELECT RAISE(ABORT, 'disk is full'); END`)
	require.NoError(t, err)
	setup.seedEvent(t, "ev-1", "ticket.created", `{"bad":true}`, time.Now())
	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, time.Now())
	quiet, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	var ev automations.Frame
	require.Error(t, wsjson.Read(quiet, conn, &ev), "nothing is passed that was not kept")
	assert.Zero(t, setup.count(t, `SELECT COUNT(*) FROM automation_runs`))

	_, err = setup.db.Exec(`DROP TRIGGER full`)
	require.NoError(t, err)
	assert.Equal(t, "ev-2", handle(t, dialAnnounce(t, setup.wsURL(token), announce)))
	assert.Equal(t, 1, setup.count(t, `SELECT COUNT(*) FROM dead_letters`))
}
