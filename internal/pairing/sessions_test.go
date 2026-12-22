package pairing

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// listingT3 is a harness that reports its sessions, as T3 Code on protocol 2 does.
type listingT3 struct {
	*fakeExchanger
	list func() ([]harness.SessionUpdate, error)
}

func (listingT3) WatchSessions(context.Context, harness.Session, func(harness.SessionUpdate)) (harness.Conn, error) {
	return nil, errBoom
}

func (l listingT3) ListSessions(context.Context, harness.Session) ([]harness.SessionUpdate, error) {
	return l.list()
}

type sessionsFixture struct {
	*placementFixture
	bus  *fakeBus
	list func() ([]harness.SessionUpdate, error)
}

func newSessionsFixture(t *testing.T) *sessionsFixture {
	t.Helper()
	f := &sessionsFixture{placementFixture: newPlacementFixture(t), bus: &fakeBus{}}
	f.list = func() ([]harness.SessionUpdate, error) { return nil, errBoom }
	f.svc.bus = f.bus
	f.svc.harnesses = harness.Registry{harness.KindT3CodeV2: listingT3{f.exch, func() ([]harness.SessionUpdate, error) { return f.list() }}, harness.KindT3Code: f.exch}
	f.add(t, "laptop", func(c *Computer) {
		c.Kind = harness.KindT3CodeV2
		c.Facts.Projects[0].Title = "Shop"
	})
	return f
}

func (f *sessionsFixture) states(t *testing.T) map[string]SessionState {
	t.Helper()
	computers, err := f.svc.LiveSessions(t.Context(), "u1")
	require.NoError(t, err)
	require.Len(t, computers, 1)
	require.Empty(t, computers[0].Unread)
	out := map[string]SessionState{}
	for _, s := range computers[0].Sessions {
		out[s.ID] = s.State
	}
	return out
}

func TestLiveSessions_AreTheOnesGoingOnNow(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)
	since := placementNow.Add(-time.Minute)
	f.svc.PublishPresence("u1", "laptop", "connected")
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "idle", Latest: "run-1"})
	require.Empty(t, f.bus.sessions, "a thread with nothing under way is no news to the list")

	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "busy", Working: true, Row: harness.SessionRow{RootID: "busy", Title: "Fix login", ProjectID: "t3-app-laptop", Branch: "fix-login", Since: since}})
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "asks", Working: true, Row: harness.SessionRow{RootID: "asks", Asking: true}})
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "monitor", Background: true, Row: harness.SessionRow{RootID: "monitor"}})
	assert.Equal(t, map[string]SessionState{"busy": SessionWorking, "asks": SessionWaiting, "monitor": SessionBackground}, f.states(t))
	computers, err := f.svc.LiveSessions(t.Context(), "u1")
	require.NoError(t, err)
	assert.Contains(t, computers[0].Sessions, LiveSession{ID: "busy", Title: "Fix login", Project: "Shop", Branch: "fix-login", State: SessionWorking, Since: &since})

	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "busy", Latest: "run-2"})
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "asks", Gone: true, Working: true})
	assert.Equal(t, map[string]SessionState{"monitor": SessionBackground}, f.states(t))
	assert.Len(t, f.bus.sessions, 5, "each came or went once")
	assert.Equal(t, SessionsChangedEvent{ComputerID: "laptop", UserID: "u1", MembersOnly: true}, f.bus.sessions[0])
}

func TestLiveSessions_ADroppedConnectionForgetsThem(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)
	f.svc.PublishPresence("u1", "laptop", "connected")
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "busy", Working: true, Row: harness.SessionRow{RootID: "busy"}})

	f.svc.PublishPresence("u1", "laptop", "connecting")
	computers, err := f.svc.LiveSessions(t.Context(), "u1")
	require.NoError(t, err)
	assert.Equal(t, []ComputerSessions{{ComputerID: "laptop", Name: "laptop", Unread: "T3 Code on laptop isn't connected", Sessions: []LiveSession{}}}, computers)

	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "new", Working: true, Row: harness.SessionRow{RootID: "new"}})
	f.svc.PublishPresence("u1", "laptop", "connected")
	assert.Equal(t, map[string]SessionState{"new": SessionWorking}, f.states(t), "what the new connection says before it counts as connected stays, what the old one said is gone")
}

func TestLiveSessions_LeaveOutARunSomeoneElseStarted(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)
	f.repo.sessionStarters = map[string]string{"mine": "u1", "theirs": "u2"}
	f.svc.PublishPresence("u1", "laptop", "connected")
	for _, id := range []string{"mine", "theirs", "not recorded yet"} {
		f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: id, Working: true, Row: harness.SessionRow{RootID: id, OwnToken: true, Title: "Secret plan"}})
	}

	assert.Equal(t, map[string]SessionState{"mine": SessionWorking}, f.states(t))
}

func TestLiveSessions_LeaveOutWhatSomeoneElsesRunOpened(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)
	f.repo.sessionStarters = map[string]string{"mine": "u1", "theirs": "u2"}
	f.svc.PublishPresence("u1", "laptop", "connected")
	for id, row := range map[string]harness.SessionRow{
		"delegated by theirs": {RootID: "theirs", OwnToken: true, Subagent: true},
		"forked from theirs":  {RootID: "theirs", OwnToken: true},
		"forked from mine":    {RootID: "mine", OwnToken: true},
		"my own subagent":     {RootID: "typed", Subagent: true},
		"root not known":      {},
		"typed":               {RootID: "typed"},
		"opened by an agent":  {RootID: "opened by an agent", ByAgent: true},
	} {
		row.Title = "Secret plan"
		f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: id, Working: true, Row: row})
	}

	assert.Equal(t, map[string]SessionState{"forked from mine": SessionWorking, "typed": SessionWorking, "opened by an agent": SessionWorking}, f.states(t))
	f.repo.sharedWithAnyone = true
	assert.Equal(t, map[string]SessionState{"forked from mine": SessionWorking, "typed": SessionWorking}, f.states(t),
		"on a computer others may run on, nobody can say whose agent opened a thread of its own")
}

func TestLiveSessions_AreTheirOwnersAlone(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)
	f.svc.PublishPresence("u1", "laptop", "connected")
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "busy", Working: true, Row: harness.SessionRow{RootID: "busy"}})

	others, err := f.svc.LiveSessions(t.Context(), "u2")
	require.NoError(t, err)
	assert.Empty(t, others)
	_, err = f.svc.ComputerSessions(t.Context(), "u2", "laptop")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = f.svc.LiveSessions(t.Context(), "")
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
}

func TestComputerSessions_AsksAComputerNobodyHolds(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)

	got, err := f.svc.ComputerSessions(t.Context(), "u1", "laptop")
	require.NoError(t, err)
	assert.Equal(t, "T3 Code on laptop isn't connected", got.Unread, "a computer that does not answer is unread, not idle")

	f.list = func() ([]harness.SessionUpdate, error) {
		return []harness.SessionUpdate{{SessionID: "busy", Working: true, Row: harness.SessionRow{RootID: "busy"}}, {SessionID: "idle"}}, nil
	}
	got, err = f.svc.ComputerSessions(t.Context(), "u1", "laptop")
	require.NoError(t, err)
	assert.Equal(t, ComputerSessions{ComputerID: "laptop", Name: "laptop", Sessions: []LiveSession{{ID: "busy", State: SessionWorking}}}, got)
}

func TestLiveSessions_AT3CodeThatReportsNone_SaysToUpdateIt(t *testing.T) {
	t.Parallel()
	f := newSessionsFixture(t)
	c := f.repo.computers["laptop"]
	c.Kind = harness.KindT3Code
	f.repo.computers["laptop"] = c
	f.svc.PublishPresence("u1", "laptop", "connected")

	computers, err := f.svc.LiveSessions(t.Context(), "u1")

	require.NoError(t, err)
	assert.Equal(t, "Update T3 Code on laptop to see its sessions", computers[0].Unread)
}
