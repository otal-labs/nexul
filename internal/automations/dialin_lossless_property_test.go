package automations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// flaky fails one read of the log or a cursor in four while on, each time a different one.
type flaky struct {
	automations.EventLogReader
	automations.CursorRepo
	on   atomic.Bool
	mu   sync.Mutex
	dice *rand.Rand
}

func (f *flaky) fail() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on.Load() || f.dice.IntN(4) > 0 {
		return nil
	}
	return errors.New("the disk is away")
}

func (f *flaky) HeadsFrom(ctx context.Context, id string, limit int) ([]automations.LogHead, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	return f.EventLogReader.HeadsFrom(ctx, id, limit)
}

func (f *flaky) After(ctx context.Context, topics []string, c automations.Cursor, limit int) ([]automations.LogEvent, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	return f.EventLogReader.After(ctx, topics, c, limit)
}

func (f *flaky) Settled(ctx context.Context, c automations.Cursor) (automations.Cursor, bool, error) {
	if err := f.fail(); err != nil {
		return automations.Cursor{}, false, err
	}
	return f.EventLogReader.Settled(ctx, c)
}

func (f *flaky) Get(ctx context.Context, id string) (automations.Cursor, bool, error) {
	if err := f.fail(); err != nil {
		return automations.Cursor{}, false, err
	}
	return f.CursorRepo.Get(ctx, id)
}

// hearer is one automation of the story: what it follows, and its connection while it has one.
type hearer struct {
	id, token string
	topics    []string
	// sometimes is a topic it takes up and drops again as it connects.
	sometimes string
	taking    bool
	conn      *websocket.Conn
	ended     chan struct{}
}

// dial connects it and has it finish every run it is handed, until the connection ends. A failed read may refuse the
// connection, and then it tries again, as the SDK does.
func (a *hearer) dial(t *testing.T, s *dialinSetup) {
	t.Helper()
	if a.sometimes != "" {
		a.taking = !a.taking
	}
	ctx := t.Context()
	require.Eventually(t, func() bool {
		conn, _, err := websocket.Dial(ctx, s.wsURL(a.token), nil)
		if err != nil {
			return false
		}
		var hello automations.Frame
		if wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameAnnounce, Name: a.id, Subscriptions: a.follows()}) != nil || wsjson.Read(ctx, conn, &hello) != nil {
			_ = conn.CloseNow() //nolint:errcheck // it is dialed again
			return false
		}
		a.conn = conn
		return true
	}, 20*time.Second, time.Millisecond)
	conn, ended := a.conn, make(chan struct{})
	a.ended = ended
	go func() {
		defer close(ended)
		for {
			var f automations.Frame
			if wsjson.Read(ctx, conn, &f) != nil {
				return
			}
			if f.Type == automations.FrameEvent {
				_ = wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameRunStarted, RunID: f.RunID})                                       //nolint:errcheck // the read after it ends the loop
				_ = wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameRunFinished, RunID: f.RunID, Outcome: automations.OutcomeSuccess}) //nolint:errcheck // the read after it ends the loop
			}
		}
	}()
}

func (a *hearer) follows() []string {
	if !a.taking {
		return a.topics
	}
	return append(slices.Clone(a.topics), a.sometimes)
}

func (a *hearer) drop() {
	if a.conn == nil {
		return
	}
	_ = a.conn.CloseNow() //nolint:errcheck // cutting it off is the point
	<-a.ended
	a.conn = nil
}

// finished is the events whose runs it reported done, in the order it did.
func (a *hearer) finished(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT event_id FROM automation_runs WHERE automation_id = ? AND outcome = 'success' ORDER BY rowid`, a.id)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		out = append(out, id)
	}
	require.NoError(t, rows.Err())
	return out
}

// heardAll waits until it finished every published event it always follows, once and in order. What it only sometimes
// follows it may miss while it doesn't, but the last one is published while it does, and it never hears one twice.
func (a *hearer) heardAll(t *testing.T, db *sql.DB, published []eventbus.OutboxEvent) {
	t.Helper()
	var want []string
	for _, ev := range published {
		if slices.Contains(a.topics, ev.Topic) {
			want = append(want, ev.ID)
		}
	}
	always := func() []string {
		return slices.DeleteFunc(a.finished(t, db), func(id string) bool { return a.sometimes != "" && strings.HasPrefix(id, a.sometimes) })
	}
	last := published[len(published)-1].ID
	assert.Eventually(t, func() bool {
		return len(always()) >= len(want) && (a.sometimes == "" || slices.Contains(a.finished(t, db), last))
	}, 20*time.Second, 5*time.Millisecond, "events nobody was woken for")
	assert.Equal(t, want, always(), "what %s finished, of %d events", a.id, len(published))
	all := a.finished(t, db)
	slices.Sort(all)
	assert.Len(t, slices.Compact(slices.Clone(all)), len(all), "heard twice")
}

// TestDialin_NothingIsLostOrTwice: whatever order events, connections, drops and failed reads come in, each automation
// finishes every event on its topics once and in the order they were committed. The fallback never comes round here, so
// an event nobody was woken for stays undelivered and fails it.
func TestDialin_NothingIsLostOrTwice(t *testing.T) {
	t.Parallel()
	for seed := range uint64(8) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			dice := rand.New(rand.NewPCG(seed, 7))
			db, store := newTestStore(t)
			log := &flaky{EventLogReader: store.AutomationEventLog, CursorRepo: store.AutomationCursors, dice: rand.New(rand.NewPCG(seed, 8))}
			svc := automations.NewService(store.Automations, allowAllPerm{})
			dh := automations.NewDialinHandler(svc, automations.DialinConfig{
				Repo: store.Automations, Cursors: log, EventLog: log, Runs: store.AutomationRuns, Logger: testutil.DiscardLogger(),
				PollInterval: time.Hour, RetryInterval: 5 * time.Millisecond, BatchSize: 1 + dice.IntN(5), MaxRunLength: time.Minute,
				Wake: store.CommitsTo(storage.DialinWrites...).Next, Appended: store.CommitsTo(storage.EventLogWrites...).Next,
			})
			svc.SetConnectionRegistry(dh)
			s := serveDialin(t, db, svc, dh)

			topics := []string{"story.a", "story.b", "story.c", "story.d"}
			hearers := []*hearer{{topics: topics[:1]}, {topics: topics[:2]}, {topics: topics[1:3]}, {topics: topics[1:2]}, {topics: []string{topics[0]}, sometimes: topics[3]}}
			for i, a := range hearers {
				made, token, err := svc.Create(t.Context(), "owner", "ws-1", fmt.Sprintf("a%d", i), []string{"tickets:read"})
				require.NoError(t, err)
				_, err = svc.SetEnabled(t.Context(), "owner", made.ID, true)
				require.NoError(t, err)
				a.id, a.token = made.ID, token
				a.dial(t, s)
			}
			// Nothing before a first connection is its automation's, and by the first drop each has its place in the log.
			var published []eventbus.OutboxEvent
			publish := func(topic string) {
				ev := eventbus.OutboxEvent{ID: fmt.Sprintf("%s-%03d", topic, len(published)), Topic: topic, Payload: map[string]string{}}
				require.NoError(t, store.Outbox.Record(t.Context(), "", ev))
				published = append(published, ev)
			}
			for range 80 {
				a := hearers[dice.IntN(len(hearers))]
				switch dice.IntN(9) {
				case 0:
					a.drop()
				case 1:
					// Over a live connection too, which it takes the place of.
					old, ended := a.conn, a.ended
					a.dial(t, s)
					if old != nil {
						_ = old.CloseNow() //nolint:errcheck // the server closed it already
						<-ended
					}
				case 2:
					log.on.Store(!log.on.Load())
				default:
					publish(topics[dice.IntN(len(topics))])
				}
			}
			log.on.Store(false)
			for _, a := range hearers {
				if a.conn == nil {
					a.dial(t, s)
				}
			}
			taking := hearers[len(hearers)-1]
			if !taking.taking {
				taking.drop()
				taking.dial(t, s)
			}
			publish(taking.sometimes)

			for _, a := range hearers {
				a.heardAll(t, db, published)
				a.drop()
			}
		})
	}
}

// lookedAt counts the looks at the end of the log, and has the newest event one found.
type lookedAt struct {
	automations.EventLogReader
	looks atomic.Int64
	last  atomic.Value
}

func (l *lookedAt) HeadsFrom(ctx context.Context, id string, limit int) ([]automations.LogHead, error) {
	heads, err := l.EventLogReader.HeadsFrom(ctx, id, limit)
	if len(heads) > 0 {
		l.last.Store(heads[len(heads)-1].ID)
	}
	l.looks.Add(1)
	return heads, err
}

// quietServer is a server whose fallback never comes round, over a store that outlives it, with one automation switched on.
type quietServer struct {
	*dialinSetup
	store    *storage.Store
	log      *lookedAt
	appended *wake.Broadcast
	id       string
	token    string
}

func newQuietServer(t *testing.T) *quietServer {
	t.Helper()
	db, store := newTestStore(t)
	s := &quietServer{store: store, dialinSetup: &dialinSetup{db: db}}
	s.start(t)
	made, token, err := s.svc.Create(t.Context(), "owner", "ws-1", "a", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = s.svc.SetEnabled(t.Context(), "owner", made.ID, true)
	require.NoError(t, err)
	s.id, s.token = made.ID, token
	return s
}

func (s *quietServer) start(t *testing.T) {
	t.Helper()
	s.log, s.appended = &lookedAt{EventLogReader: s.store.AutomationEventLog}, s.store.CommitsTo(storage.EventLogWrites...)
	svc := automations.NewService(s.store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: s.store.Automations, Cursors: s.store.AutomationCursors, EventLog: s.log, Runs: s.store.AutomationRuns, Logger: testutil.DiscardLogger(), PollInterval: time.Hour,
		Wake: s.store.CommitsTo(storage.DialinWrites...).Next, Appended: s.appended.Next,
	})
	svc.SetConnectionRegistry(dh)
	s.dialinSetup = serveDialin(t, s.db, svc, dh)
}

func (s *quietServer) publish(t *testing.T, id, topic string) {
	t.Helper()
	require.NoError(t, s.store.Outbox.Record(t.Context(), "", eventbus.OutboxEvent{ID: id, Topic: topic, Payload: map[string]string{}}))
}

func (s *quietServer) dial(t *testing.T, topics ...string) *websocket.Conn {
	t.Helper()
	return dialAnnounce(t, s.wsURL(s.token), automations.Frame{Subscriptions: topics})
}

// hears reads the next event conn is handed.
func hears(t *testing.T, conn *websocket.Conn) automations.Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var ev automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	require.Equal(t, automations.FrameEvent, ev.Type)
	return ev
}

// comesBack is each way an automation's connection ends and its next one begins, by what the server does in between.
var comesBack = map[string]func(t *testing.T, s *quietServer, conn *websocket.Conn){
	"it reconnects": func(t *testing.T, _ *quietServer, conn *websocket.Conn) { require.NoError(t, conn.CloseNow()) },
	"the server restarts": func(t *testing.T, s *quietServer, _ *websocket.Conn) {
		s.dh.CloseAll("shutdown")
		s.start(t)
	},
}

// A quiet automation's stored cursor is left behind by the events it doesn't follow. Its code taking up their topic hears
// of them from then on, as ADR 0046 has it, and not of those from before. A release ships such code with its restart.
func TestDialin_ATopicTakenUpIsHeardOfFromThenOn(t *testing.T) {
	t.Parallel()
	for name, comeBack := range comesBack {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newQuietServer(t)
			conn := s.dial(t, "story.a")
			require.Eventually(t, func() bool { s.publish(t, ids.New(), "story.b"); return s.log.looks.Load() > 0 }, 20*time.Second, 10*time.Millisecond)
			s.publish(t, "before", "story.b")
			require.Eventually(t, func() bool { return s.log.last.Load() == "before" }, 20*time.Second, time.Millisecond)

			comeBack(t, s, conn)
			conn = s.dial(t, "story.a", "story.b")
			s.publish(t, "after", "story.b")

			assert.Equal(t, "after", hears(t, conn).EventID)
		})
	}
}

// How far an automation read may be the very event someone had replayed to it. Keeping its place is not handing it over.
func TestDialin_KeepingItsPlaceTakesNoReplayAway(t *testing.T) {
	t.Parallel()
	ways := maps.Clone(comesBack)
	ways["it is switched off and on"] = func(t *testing.T, s *quietServer, _ *websocket.Conn) {
		for _, on := range []bool{false, true} {
			_, err := s.svc.SetEnabled(t.Context(), "owner", s.id, on)
			require.NoError(t, err)
		}
	}
	for name, comeBack := range ways {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newQuietServer(t)
			// Its own events, such as being switched on, would be newer than the one it read last.
			_, err := s.db.ExecContext(t.Context(), `CREATE TRIGGER own_events BEFORE INSERT ON outbox WHEN NEW.topic = 'automation.changed' BEGIN SELECT RAISE(IGNORE); END`)
			require.NoError(t, err)
			conn := s.dial(t, "story.a")
			s.publish(t, "ev-1", "story.a")
			ev := hears(t, conn)
			require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
			require.Eventually(t, func() bool { return s.count(t, `SELECT COUNT(*) FROM automation_runs`) == 1 }, 20*time.Second, time.Millisecond)
			// Woken for nothing new, it has read as far as that event.
			before := s.log.looks.Load()
			require.Eventually(t, func() bool { s.appended.Notify(); return s.log.looks.Load() > before+1 }, 20*time.Second, time.Millisecond)
			_, err = s.db.ExecContext(t.Context(), `INSERT INTO automation_replays (automation_id, event_id, created_at) VALUES (?, 'ev-1', 1)`, s.id)
			require.NoError(t, err)

			comeBack(t, s, conn)

			assert.Equal(t, "ev-1", hears(t, s.dial(t, "story.a")).EventID)
		})
	}
}

// slowRuns holds the first run it is to store until goOn closes.
type slowRuns struct {
	automations.RunsRepo
	storing chan struct{}
	goOn    chan struct{}
	once    sync.Once
}

func (r *slowRuns) Settle(ctx context.Context, run *automations.Run, cursor automations.Cursor) error {
	r.once.Do(func() {
		close(r.storing)
		<-r.goOn
	})
	return r.RunsRepo.Settle(ctx, run, cursor)
}

// A connection that took the place of one still storing its run, and ended itself, must not hide that one from the next:
// the next would be handed the event again before the cursor is past it, and run it twice.
func TestDialin_ARunStillBeingStoredHoldsEveryLaterConnection(t *testing.T) {
	t.Parallel()
	db, store := newTestStore(t)
	runs := &slowRuns{RunsRepo: store.AutomationRuns, storing: make(chan struct{}), goOn: make(chan struct{})}
	svc := automations.NewService(store.Automations, allowAllPerm{})
	s := serveDialin(t, db, svc, automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: runs, Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond,
	}))
	t.Cleanup(func() { close(runs.goOn) })
	made, token, err := svc.Create(t.Context(), "owner", "ws-1", "a", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(t.Context(), "owner", made.ID, true)
	require.NoError(t, err)
	frame := automations.Frame{Subscriptions: []string{"story.a"}}

	first := dialAnnounce(t, s.wsURL(token), frame)
	s.seedEvent(t, "ev-1", "story.a", `{}`, time.Now())
	ev := hears(t, first)
	require.NoError(t, wsjson.Write(t.Context(), first, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
	<-runs.storing
	require.NoError(t, dialAnnounce(t, s.wsURL(token), frame).Close(websocket.StatusNormalClosure, ""))
	last := dialAnnounce(t, s.wsURL(token), frame)

	quiet, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	assert.Error(t, wsjson.Read(quiet, last, &ev), "handed %s again", ev.EventID)
	assert.ErrorIs(t, quiet.Err(), context.DeadlineExceeded, "the connection stayed open and quiet")
}
