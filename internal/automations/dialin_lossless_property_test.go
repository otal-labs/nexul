package automations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

// lookedUpTo tells when the end of the log was looked at past an event.
type lookedUpTo struct {
	automations.EventLogReader
	last atomic.Value
}

func (l *lookedUpTo) HeadsFrom(ctx context.Context, id string, limit int) ([]automations.LogHead, error) {
	heads, err := l.EventLogReader.HeadsFrom(ctx, id, limit)
	if len(heads) > 0 {
		l.last.Store(heads[len(heads)-1].ID)
	}
	return heads, err
}

// A quiet automation's stored cursor is left behind by the events it doesn't follow. Its code taking up their topic hears
// of them from then on, as ADR 0046 has it, and not of those from before.
func TestDialin_ATopicTakenUpIsHeardOfFromThenOn(t *testing.T) {
	t.Parallel()
	db, store := newTestStore(t)
	log := &lookedUpTo{EventLogReader: store.AutomationEventLog}
	svc := automations.NewService(store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: log, Runs: store.AutomationRuns, Logger: testutil.DiscardLogger(), PollInterval: time.Hour,
		Wake: store.CommitsTo(storage.DialinWrites...).Next, Appended: store.CommitsTo(storage.EventLogWrites...).Next,
	})
	svc.SetConnectionRegistry(dh)
	s := serveDialin(t, db, svc, dh)
	made, token, err := svc.Create(t.Context(), "owner", "ws-1", "a", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(t.Context(), "owner", made.ID, true)
	require.NoError(t, err)
	publish := func(id, topic string) {
		require.NoError(t, store.Outbox.Record(t.Context(), "", eventbus.OutboxEvent{ID: id, Topic: topic, Payload: map[string]string{}}))
	}

	conn := dialAnnounce(t, s.wsURL(token), automations.Frame{Subscriptions: []string{"story.a"}})
	require.Eventually(t, func() bool { publish(ids.New(), "story.b"); return log.last.Load() != nil }, 20*time.Second, 10*time.Millisecond)
	publish("before", "story.b")
	require.Eventually(t, func() bool { return log.last.Load() == "before" }, 20*time.Second, time.Millisecond)
	require.NoError(t, conn.CloseNow())
	conn = dialAnnounce(t, s.wsURL(token), automations.Frame{Subscriptions: []string{"story.a", "story.b"}})
	publish("after", "story.b")

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var ev automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	assert.Equal(t, "after", ev.EventID)
}
