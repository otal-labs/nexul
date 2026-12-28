// This file exercises the dial-in transport end to end over a real
// websocket and a real SQLite store, so it lives in an external test
// package (automations_test): internal/platform/storage already imports
// internal/automations for AutomationsRepo, so a white-box test file here
// importing storage back would be an import cycle.
package automations_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// allowAllPerm grants every automation.* action — these tests exercise the
// transport, not the access domain's own rules (already covered in
// usecase_test.go).
type allowAllPerm struct{}

func (allowAllPerm) Require(context.Context, string, permissions.Action) error { return nil }

func newTestStore(t *testing.T) (*sql.DB, *storage.Store) {
	t.Helper()
	db := migrated.DB(t)
	return db, storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
}

type dialinSetup struct {
	db  *sql.DB
	svc *automations.Service
	dh  *automations.DialinHandler
	srv *httptest.Server
}

// payloadScope reads an event's workspace from its "ws" field; "*" marks an instance-level event.
type payloadScope struct{}

func (payloadScope) Workspaces(_ context.Context, _ string, payload []byte) ([]string, bool, error) {
	var p struct {
		WS string `json:"ws"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, false, err
	}
	return []string{p.WS}, p.WS == "*", nil
}

func newDialinSetup(t *testing.T, scope ...automations.EventScope) *dialinSetup {
	t.Helper()
	db, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo:         store.Automations,
		Cursors:      store.AutomationCursors,
		EventLog:     store.AutomationEventLog,
		Runs:         store.AutomationRuns,
		Logger:       testutil.DiscardLogger(),
		PollInterval: 10 * time.Millisecond,
	})
	if len(scope) > 0 {
		dh = automations.NewDialinHandler(svc, automations.DialinConfig{
			Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog,
			Runs: store.AutomationRuns, Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond, Scope: scope[0],
		})
	}
	svc.SetConnectionRegistry(dh)
	return serveDialin(t, db, svc, dh)
}

func serveDialin(t *testing.T, db *sql.DB, svc *automations.Service, dh *automations.DialinHandler) *dialinSetup {
	t.Helper()
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	return &dialinSetup{db: db, svc: svc, dh: dh, srv: srv}
}

func (s *dialinSetup) wsURL(token string) string {
	return "ws" + strings.TrimPrefix(s.srv.URL, "http") + "/?token=" + token
}

// seedEvent inserts a durable log row directly (bypassing the relay, which
// is irrelevant to automations' own cursor-based reads over the same table).
func (s *dialinSetup) seedEvent(t *testing.T, id, topic, payload string, createdAt time.Time) {
	t.Helper()
	_, err := s.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published) VALUES (?, ?, ?, ?, 0)`,
		id, topic, []byte(payload), createdAt.Unix())
	require.NoError(t, err)
}

// dialAnnounce connects, sends the announce frame, and consumes the
// resulting hello — the handshake every scenario starts from.
func dialAnnounce(t *testing.T, url string, announce automations.Frame) *websocket.Conn {
	t.Helper()
	announce.Type = automations.FrameAnnounce
	if announce.Name == "" {
		announce.Name = "Test Automation"
	}
	conn, _, err := websocket.Dial(context.Background(), url, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks

	require.NoError(t, wsjson.Write(context.Background(), conn, announce))
	var hello automations.Frame
	require.NoError(t, wsjson.Read(context.Background(), conn, &hello))
	require.Equal(t, automations.FrameHello, hello.Type)
	return conn
}

// readClosedByServer fails when the read only ran out its deadline, which also returns an error.
func readClosedByServer(t *testing.T, conn *websocket.Conn) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var f automations.Frame
	err := wsjson.Read(ctx, conn, &f)
	require.Error(t, err)
	require.NoError(t, ctx.Err(), "the server never closed the connection: %v", err)
	return err
}

func TestDialinHandler_ServeHTTP_RevokedToken_Refuses(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.RevokeToken(context.Background(), "owner", created.ID)
	require.NoError(t, err)

	resp, err := http.Get(setup.srv.URL + "/?token=" + token)
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestDialinHandler_Announce_SyncsCodeAndHelloCarriesConfig(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.UpdateConfigValues(context.Background(), "owner", created.ID, json.RawMessage(`{"status":"done"}`))
	require.NoError(t, err)

	conn, _, err := websocket.Dial(context.Background(), setup.wsURL(token), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks

	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{
		Type:          automations.FrameAnnounce,
		Name:          "PR notifier",
		Description:   "notifies on PR open",
		Subscriptions: []string{"ticket.created"},
		ConfigSchema:  json.RawMessage(`{"status":{"type":"string"}}`),
	}))
	var hello automations.Frame
	require.NoError(t, wsjson.Read(context.Background(), conn, &hello))
	assert.Equal(t, automations.FrameHello, hello.Type)
	assert.JSONEq(t, `{"status":"done"}`, string(hello.ConfigValues))

	got, err := setup.svc.Get(context.Background(), "owner", created.ID)
	require.NoError(t, err)
	assert.Equal(t, "PR notifier", got.Name)
	assert.Equal(t, "notifies on PR open", got.Description)
	assert.Equal(t, []string{"ticket.created"}, got.Subscriptions)
}

func TestDialinHandler_AnnounceNotFirst_ClosesConnection(t *testing.T) {
	setup := newDialinSetup(t)
	_, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conn, _, err := websocket.Dial(context.Background(), setup.wsURL(token), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks

	// run_started before announce is a protocol violation.
	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameRunStarted, RunID: "r1"}))

	var f automations.Frame
	err = wsjson.Read(context.Background(), conn, &f)
	require.Error(t, err)
}

func TestDialinHandler_DeliversSubscribedEvent_RunSuccess_AdvancesCursor(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})

	// Seeded after connect: the automation's cursor was established at
	// connect time on an empty log, so anything published from here on is
	// "after" it.
	setup.seedEvent(t, "ev-1", "ticket.created", `{"id":"t1"}`, time.Now())

	var ev automations.Frame
	require.NoError(t, wsjson.Read(context.Background(), conn, &ev))
	require.Equal(t, automations.FrameEvent, ev.Type)
	assert.Equal(t, "ticket.created", ev.Topic)
	assert.Equal(t, "ev-1", ev.EventID)
	assert.JSONEq(t, `{"id":"t1"}`, string(ev.Payload))
	require.NotEmpty(t, ev.RunID)

	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameRunStarted, RunID: ev.RunID}))
	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameRunLog, RunID: ev.RunID, Log: "handled\n"}))
	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))

	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	var runs []automations.Run
	require.Eventually(t, func() bool {
		var err error
		runs, err = store.AutomationRuns.ListByAutomation(context.Background(), created.ID, 10)
		return err == nil && len(runs) == 1
	}, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, automations.RunOutcomeSuccess, runs[0].Outcome)
	assert.Equal(t, "ev-1", runs[0].EventID)
	assert.Equal(t, "handled\n", runs[0].Logs)

	// The cursor is set after the run row is written, and connect already stored a baseline with an empty id.
	require.Eventually(t, func() bool {
		cursor, ok, err := store.AutomationCursors.Get(context.Background(), created.ID)
		return err == nil && ok && cursor.ID == "ev-1"
	}, 2*time.Second, 10*time.Millisecond, "a clean finish advances the cursor to the delivered event")
}

func TestDialinHandler_DisabledAutomation_NoDelivery(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	// left disabled until the event is seeded

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())

	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	var f automations.Frame
	assert.Error(t, wsjson.Read(t.Context(), conn, &f), "switching it on drops the connection, and nothing was delivered before")
}

func TestDialinHandler_DisabledMidBatch_StopsDeliveringTheRest(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	now := time.Now()
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, now)
	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, now)

	var ev automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &ev))
	require.Equal(t, "ev-1", ev.EventID)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, false)
	require.NoError(t, err)
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))

	var f automations.Frame
	assert.Error(t, wsjson.Read(t.Context(), conn, &f), "an automation disabled mid-batch must not receive the rest of the batch")
}

func TestDialinHandler_DeliversOnlyItsOwnWorkspacesEvents(t *testing.T) {
	setup := newDialinSetup(t, payloadScope{})
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created", "chat.message.created"}})

	now := time.Now()
	setup.seedEvent(t, "ev-other", "ticket.created", `{"ws":"ws-2"}`, now)
	setup.seedEvent(t, "ev-instance", "ticket.created", `{"ws":"*"}`, now.Add(time.Second))
	setup.seedEvent(t, "ev-own-members-only", "ticket.created", `{"ws":"ws-1","members_only":true}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own-mailed", "chat.message.created", `{"ws":"ws-1","message":{"author_kind":"user","via":"email"}}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own-mailed-post", "chat.message.created", `{"ws":"ws-1","message":{"author_kind":"bot","via":"email"}}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own-bot-post", "chat.message.created", `{"ws":"ws-1","message":{"author_kind":"bot","via":"CI"}}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own-imported", "chat.message.created", `{"ws":"ws-1","message":{"author_kind":"external","via":"slack"}}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own-ask", "chat.message.created", `{"ws":"ws-1","message":{"author_kind":"agent","via":"ask"}}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own-ask-reply", "chat.message.created", `{"ws":"ws-1","message":{"author_kind":"agent","via":"ask_reply"}}`, now.Add(2*time.Second))
	setup.seedEvent(t, "ev-own", "ticket.created", `{"ws":"ws-1"}`, now.Add(3*time.Second))

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var got []string
	for range 2 {
		var ev automations.Frame
		require.NoError(t, wsjson.Read(ctx, conn, &ev))
		got = append(got, ev.EventID)
		require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeSuccess}))
	}
	assert.Equal(t, []string{"ev-instance", "ev-own"}, got, "another workspace's event, a members-only one, a reply by email, a bot's mailed post, a post through a bot's webhook, an imported message and an agent's ask or its reply are skipped; an instance-level one reaches every workspace")
}

func TestDialinHandler_Reenabled_SkipsEventsFromWhileDisabled(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})

	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, false)
	require.NoError(t, err)
	now := time.Now()
	setup.seedEvent(t, "ev-while-off", "ticket.created", `{}`, now)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	setup.seedEvent(t, "ev-after-on", "ticket.created", `{}`, now.Add(time.Second))

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var ev automations.Frame
	require.Error(t, wsjson.Read(ctx, conn, &ev), "each switch drops the connection")
	conn = dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	assert.Equal(t, "ev-after-on", ev.EventID, "an event published while the automation was off must never be delivered")
}

func TestDialinHandler_UnsubscribedTopic_NoDelivery(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	now := time.Now()
	setup.seedEvent(t, "ev-1", "doc.created", `{}`, now)
	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, now.Add(time.Second))

	var f automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &f))
	assert.Equal(t, "ev-2", f.EventID, "an event on an unsubscribed topic is skipped, the next subscribed one is delivered")
}

// TestDialinHandler_CrashMidRun_RedeliveredOnReconnect is the reconnect/
// cursor-resume regression: a run that never reports a terminal frame
// because the connection dies must not advance the cursor, so the very same
// event is redelivered once the automation reconnects (ADR 0046).
func TestDialinHandler_CrashMidRun_RedeliveredOnReconnect(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)

	conn1 := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{"id":"t1"}`, time.Now())

	var ev1 automations.Frame
	require.NoError(t, wsjson.Read(context.Background(), conn1, &ev1))
	require.Equal(t, "ev-1", ev1.EventID)

	require.NoError(t, wsjson.Write(context.Background(), conn1, automations.Frame{Type: automations.FrameRunStarted, RunID: ev1.RunID}))
	// The connection dies mid-run, no close handshake: no run_finished/
	// run_crashed ever arrives, exactly like a killed automation process.
	require.NoError(t, conn1.CloseNow())

	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	require.Eventually(t, func() bool {
		runs, err := store.AutomationRuns.ListByAutomation(context.Background(), created.ID, 10)
		return err == nil && len(runs) == 1 && runs[0].Outcome == automations.RunOutcomeCrash
	}, 2*time.Second, 10*time.Millisecond)

	// The cursor must not have advanced past ev-1: reconnecting redelivers it.
	conn2 := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	var ev2 automations.Frame
	require.NoError(t, wsjson.Read(context.Background(), conn2, &ev2))
	assert.Equal(t, "ev-1", ev2.EventID, "the crashed event must be redelivered, not skipped")

	require.NoError(t, wsjson.Write(context.Background(), conn2, automations.Frame{Type: automations.FrameRunStarted, RunID: ev2.RunID}))
	require.NoError(t, wsjson.Write(context.Background(), conn2, automations.Frame{Type: automations.FrameRunFinished, RunID: ev2.RunID, Outcome: automations.OutcomeSuccess}))

	require.Eventually(t, func() bool {
		runs, err := store.AutomationRuns.ListByAutomation(context.Background(), created.ID, 10)
		return err == nil && len(runs) == 2
	}, 2*time.Second, 10*time.Millisecond)
}

// A step stored before a crash comes back on the redelivered event and is never overwritten; a failed one runs again.
// The event behind the crashed one is not the automation's, so nothing but the cursor would move for it. A call the
// automation made holds up the closing connection, which leaves its delivery the time to go on.
func TestDialinHandler_CrashMidRun_AnUnheardEventBehindIt_StillRedelivers(t *testing.T) {
	db, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	var dh *automations.DialinHandler
	crashed, calling, release := make(chan struct{}), make(chan struct{}, 1), make(chan struct{})
	var automationID string
	now := func() time.Time {
		select {
		case <-crashed:
		default:
			return time.Now()
		}
		select {
		case calling <- struct{}{}:
			go dh.HeldTo(automationID)
		default:
			<-release
		}
		return time.Now()
	}
	dh = automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: store.AutomationRuns,
		Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond, Scope: payloadScope{}, Now: now,
	})
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	setup := &dialinSetup{db: db, svc: svc, dh: dh, srv: srv}
	created, token, err := svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	automationID = created.ID
	_, err = svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	announce := automations.Frame{Subscriptions: []string{"ticket.created"}}
	require.NoError(t, dialAnnounce(t, setup.wsURL(token), announce).CloseNow())
	setup.seedEvent(t, "ev-1", "ticket.created", `{"ws":"ws-1"}`, time.Now().Add(time.Second))
	setup.seedEvent(t, "ev-2", "ticket.created", `{"ws":"ws-other"}`, time.Now().Add(2*time.Second))

	conn := dialAnnounce(t, setup.wsURL(token), announce)
	var first automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &first))
	require.Equal(t, "ev-1", first.EventID)
	close(crashed)
	require.NoError(t, conn.CloseNow())
	lost := func() bool {
		cursor, _, err := store.AutomationCursors.Get(t.Context(), created.ID)
		return err == nil && cursor.ID == "ev-2"
	}
	assert.Never(t, lost, 300*time.Millisecond, 5*time.Millisecond, "the cursor moved past the crashed event")
	close(release)
}

func TestDialinHandler_StepsSurviveCrash_HandedBackOnRedelivery(t *testing.T) {
	setup := newDialinSetup(t)
	ctx := context.Background()
	created, token, err := setup.svc.Create(ctx, "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(ctx, "owner", created.ID, true)
	require.NoError(t, err)
	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	steps := func() []automations.Step {
		list, err := store.AutomationRuns.ListSteps(ctx, created.ID, "ev-1")
		require.NoError(t, err)
		return list
	}

	conn1 := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())
	var ev1 automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn1, &ev1))
	assert.Empty(t, ev1.Steps)

	require.NoError(t, wsjson.Write(ctx, conn1, automations.Frame{Type: automations.FrameStepFinished, RunID: "not-this-run", Name: "post", Outcome: automations.OutcomeSuccess, Payload: json.RawMessage(`1`)}))
	require.NoError(t, wsjson.Write(ctx, conn1, automations.Frame{Type: automations.FrameStepFinished, RunID: ev1.RunID, Name: "post", Outcome: automations.OutcomeSuccess, Payload: json.RawMessage(`{"n":1}`), Attempts: 2}))
	require.NoError(t, wsjson.Write(ctx, conn1, automations.Frame{Type: automations.FrameStepFinished, RunID: ev1.RunID, Name: "flaky", Outcome: automations.OutcomeFailure, Error: "boom"}))
	require.Eventually(t, func() bool { return len(steps()) == 2 }, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, conn1.CloseNow())

	conn2 := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	var ev2 automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn2, &ev2))
	require.Equal(t, "ev-1", ev2.EventID)
	assert.Equal(t, map[string]json.RawMessage{"post": json.RawMessage(`{"n":1}`)}, ev2.Steps, "only the done step is handed back")

	require.NoError(t, wsjson.Write(ctx, conn2, automations.Frame{Type: automations.FrameStepFinished, RunID: ev2.RunID, Name: "post", Outcome: automations.OutcomeSuccess, Payload: json.RawMessage(`{"n":2}`)}))
	require.NoError(t, wsjson.Write(ctx, conn2, automations.Frame{Type: automations.FrameStepFinished, RunID: ev2.RunID, Name: "flaky", Outcome: automations.OutcomeSuccess, Payload: json.RawMessage(`true`)}))
	require.NoError(t, wsjson.Write(ctx, conn2, automations.Frame{Type: automations.FrameRunFinished, RunID: ev2.RunID, Outcome: automations.OutcomeSuccess}))
	require.Eventually(t, func() bool {
		runs, err := store.AutomationRuns.ListByAutomation(ctx, created.ID, 10)
		return err == nil && len(runs) == 2
	}, 2*time.Second, 10*time.Millisecond)

	runs := automations.NewRunsService(store.AutomationRuns, store.Automations, allowAllPerm{})
	run, err := runs.Get(ctx, "owner", created.ID, ev2.RunID)
	require.NoError(t, err)
	require.Len(t, run.Steps, 2)
	byName := map[string]automations.Step{run.Steps[0].Name: run.Steps[0], run.Steps[1].Name: run.Steps[1]}
	assert.JSONEq(t, `{"n":1}`, string(byName["post"].Result), "a done step is never overwritten")
	assert.Equal(t, ev1.RunID, byName["post"].RunID)
	assert.Equal(t, 2, byName["post"].Attempts)
	assert.Equal(t, automations.StepDone, byName["flaky"].Status, "a failed step runs again and can finish")
	assert.Empty(t, byName["flaky"].Error)

	n, err := runs.Cleanup(ctx, -time.Minute)
	require.NoError(t, err)
	assert.Equal(t, int64(4), n, "two runs and their two steps")
	assert.Empty(t, steps(), "steps follow the run retention")
}

// A run past its length cap fails, moves past its event and loses its connection, so a stuck or sleeping handler can't
// hold the automation's queue; the hello tells the SDK this server stores steps.
func TestDialinHandler_AStepMayStart_OnlyInTheRunInFlight(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now().Add(time.Second))
	var ev automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &ev))

	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameStepStarted, RunID: "an-earlier-run", Name: "charge"}))
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameStepStarted, RunID: ev.RunID, Name: "charge"}))

	var answer automations.Frame
	require.NoError(t, wsjson.Read(t.Context(), conn, &answer))
	assert.Equal(t, automations.Frame{Type: automations.FrameStepGo, RunID: ev.RunID, Name: "charge"}, answer, "the earlier run's step gets no answer")
}

func TestDialinHandler_RunPastLengthCap_FailsAndDropsConnection(t *testing.T) {
	ctx := context.Background()
	db, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: store.AutomationRuns,
		Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond, MaxRunLength: 100 * time.Millisecond,
	})
	svc.SetConnectionRegistry(dh)
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	setup := &dialinSetup{db: db, svc: svc, dh: dh, srv: srv}
	created, token, err := svc.Create(ctx, "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(ctx, "owner", created.ID, true)
	require.NoError(t, err)

	conn, _, err := websocket.Dial(ctx, setup.wsURL(token), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, wsjson.Write(ctx, conn, automations.Frame{Type: automations.FrameAnnounce, Name: "x", Subscriptions: []string{"ticket.created"}}))
	var hello automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &hello))
	assert.Equal(t, []string{automations.FeatureSteps, automations.FeaturePings, automations.FeatureStepGo}, hello.Features)

	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())
	var ev automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	require.Error(t, readClosedByServer(t, conn))

	runs, err := store.AutomationRuns.ListByAutomation(ctx, created.ID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, automations.RunOutcomeFailure, runs[0].Outcome)
	assert.Contains(t, runs[0].Error, "run went past")
	cursor, _, err := store.AutomationCursors.Get(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, "ev-1", cursor.ID, "a run past its cap is not delivered again")
}

// TestDialinHandler_AHandlerThatThrows_IsNotHandedTheSameEventAgain: a thrown error is a failed run, and the connection
// that reported it goes on to the next event.
func TestDialinHandler_AHandlerThatThrows_IsNotHandedTheSameEventAgain(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)
	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	next := func() automations.Frame {
		var ev automations.Frame
		require.NoError(t, wsjson.Read(t.Context(), conn, &ev))
		return ev
	}

	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now().Add(-2*time.Minute))
	threw := next()
	require.Equal(t, "ev-1", threw.EventID)
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameRunCrashed, RunID: threw.RunID, Error: "Error: 502"}))
	runsRepo := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef")).AutomationRuns
	require.Eventually(t, func() bool {
		runs, err := runsRepo.ListByAutomation(t.Context(), created.ID, 10)
		return err == nil && len(runs) == 1 && runs[0].Outcome == automations.RunOutcomeFailure && runs[0].Error == "Error: 502"
	}, 5*time.Second, 5*time.Millisecond, "a thrown error is a failed run with its message")

	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, time.Now().Add(-time.Minute))
	assert.Equal(t, "ev-2", next().EventID, "the event whose handler threw does not come again")
}

// Handed out again, the event would bring the same frame and the same closed connection, once a second without end.
func TestDialinHandler_AFrameTheServerCannotTake_FailsTheRunAndIsNotHandedOutAgain(t *testing.T) {
	tests := []struct {
		name  string
		frame func(runID string) string
		why   string
	}{
		{"over the size limit", func(runID string) string {
			return `{"type":"run_log","run_id":"` + runID + `","log":"` + strings.Repeat("x", 3<<20) + `"}`
		}, "over 2 MB"},
		{"not a report", func(runID string) string {
			return `{"type":"run_finished","run_id":"` + runID + `","outcome":"maybe"}`
		}, "cannot read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := newDialinSetup(t)
			created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
			require.NoError(t, err)
			_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
			require.NoError(t, err)
			announce := automations.Frame{Subscriptions: []string{"ticket.created"}}
			conn := dialAnnounce(t, setup.wsURL(token), announce)
			setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now().Add(time.Second))
			setup.seedEvent(t, "ev-2", "ticket.created", `{}`, time.Now().Add(2*time.Second))
			var first automations.Frame
			require.NoError(t, wsjson.Read(t.Context(), conn, &first))

			require.NoError(t, conn.Write(t.Context(), websocket.MessageText, []byte(tt.frame(first.RunID))))
			_ = readClosedByServer(t, conn) //nolint:errcheck // the helper already asserts the read failed

			var next automations.Frame
			require.NoError(t, wsjson.Read(t.Context(), dialAnnounce(t, setup.wsURL(token), announce), &next))
			assert.Equal(t, "ev-2", next.EventID)
			runs, err := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef")).AutomationRuns.ListByAutomation(t.Context(), created.ID, 10)
			require.NoError(t, err)
			require.NotEmpty(t, runs)
			assert.Equal(t, automations.RunOutcomeFailure, runs[len(runs)-1].Outcome)
			assert.Contains(t, runs[len(runs)-1].Error, tt.why)
		})
	}
}

func TestDialinHandler_RunFinishedFailure_StillAdvancesCursor(t *testing.T) {
	// A caught exception/falsy return is a clean, reported failure —
	// the event was fully processed, so it must not be redelivered forever.
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())

	var ev automations.Frame
	require.NoError(t, wsjson.Read(context.Background(), conn, &ev))
	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: ev.RunID, Outcome: automations.OutcomeFailure}))

	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	require.Eventually(t, func() bool {
		cursor, ok, err := store.AutomationCursors.Get(context.Background(), created.ID)
		return err == nil && ok && cursor.ID == "ev-1"
	}, 2*time.Second, 10*time.Millisecond, "a reported failure still advances the cursor past the event")
}

func TestDialinHandler_UnexpectedFrameFromAutomation_LoggedNotFatal(t *testing.T) {
	setup := newDialinSetup(t)
	_, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{})
	// A second announce is not one of the expected inbound types post-
	// handshake; dispatchFrame reports and continues rather than closing.
	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "again"}))
	// Connection should still be alive: closing it now should be a clean
	// client-initiated close, not an already-dead one.
	require.NoError(t, conn.Close(websocket.StatusNormalClosure, ""))
}

func TestDialinHandler_RevokeWhileConnected_DisconnectsSocket(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{})

	_, err = setup.svc.RevokeToken(context.Background(), "owner", created.ID)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var f automations.Frame
	err = wsjson.Read(ctx, conn, &f)
	require.Error(t, err, "a revoked token must force-close the live connection")
}

func TestDialinHandler_SwitchOffWhileConnected_DisconnectsSocket(t *testing.T) {
	setup := newDialinSetup(t)
	created, token, err := setup.svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{})

	_, err = setup.svc.SetEnabled(t.Context(), "owner", created.ID, false)
	require.NoError(t, err)

	_ = readClosedByServer(t, conn) //nolint:errcheck // the helper already asserts the read failed
}

type fixedSecrets map[string]string

func (s fixedSecrets) AllSecrets(context.Context, string) (map[string]string, error) { return s, nil }

func TestDialinHandler_SwitchedOff_AnnouncesWithoutSecretsUntilSwitchedOn(t *testing.T) {
	_, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: store.AutomationRuns,
		Secrets: fixedSecrets{"API_KEY": "s3cret"}, Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond,
	})
	svc.SetConnectionRegistry(dh)
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/?token="
	created, token, err := svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.UpdateConfigValues(t.Context(), "owner", created.ID, json.RawMessage(`{"status":"done"}`))
	require.NoError(t, err)
	hello := func(conn *websocket.Conn) automations.Frame {
		require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "PR notifier", Subscriptions: []string{"ticket.created"}}))
		var f automations.Frame
		require.NoError(t, wsjson.Read(t.Context(), conn, &f))
		require.Equal(t, automations.FrameHello, f.Type)
		return f
	}

	conn, _, err := websocket.Dial(t.Context(), url+token, nil)
	require.NoError(t, err, "a new automation is off, and its code must still be able to dial in")
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	off := hello(conn)
	assert.JSONEq(t, `{"status":"done"}`, string(off.ConfigValues))
	assert.Empty(t, off.Secrets, "a switched-off automation is never handed the workspace's secrets")
	got, err := svc.Get(t.Context(), "owner", created.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"ticket.created"}, got.Subscriptions, "the announce registers its code")

	_, err = svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var f automations.Frame
	require.Error(t, wsjson.Read(ctx, conn, &f), "switching on drops the connection so it reconnects with its secrets")

	conn, _, err = websocket.Dial(t.Context(), url+token, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, map[string]string{"API_KEY": "s3cret"}, hello(conn).Secrets, "the same token works again")
}

type unreadSecrets struct{ err error }

func (s unreadSecrets) AllSecrets(context.Context, string) (map[string]string, error) {
	return nil, s.err
}

// Handed no secrets, a handler fails on its event, and a failure settles the event for good.
// unsavedCursors is a first dial-in whose place in the log can't be stored.
type unsavedCursors struct{}

func (unsavedCursors) Get(context.Context, string) (automations.Cursor, bool, error) {
	return automations.Cursor{}, false, nil
}

func (unsavedCursors) Set(context.Context, string, automations.Cursor) error {
	return errors.New("database is locked")
}

func TestDialinHandler_SecretsThatCannotBeRead_SendTheAutomationAwayBeforeAnyEvent(t *testing.T) {
	_, store := newTestStore(t)
	sentAwayAtDialin(t, store, automations.DialinConfig{Cursors: store.AutomationCursors, Secrets: unreadSecrets{errors.New("database is locked")}})
}

func TestDialinHandler_APlaceInTheLogThatCannotBeSaved_SendsTheAutomationAwayBeforeAnyEvent(t *testing.T) {
	_, store := newTestStore(t)
	sentAwayAtDialin(t, store, automations.DialinConfig{Cursors: unsavedCursors{}})
}

func sentAwayAtDialin(t *testing.T, store *storage.Store, cfg automations.DialinConfig) {
	t.Helper()
	svc := automations.NewService(store.Automations, allowAllPerm{})
	cfg.Repo, cfg.EventLog, cfg.Runs = store.Automations, store.AutomationEventLog, store.AutomationRuns
	cfg.Logger, cfg.PollInterval = testutil.DiscardLogger(), 10*time.Millisecond
	srv := httptest.NewServer(automations.NewDialinHandler(svc, cfg))
	t.Cleanup(srv.Close)
	created, token, err := svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)

	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/?token="+token, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "PR notifier", Subscriptions: []string{"ticket.created"}}))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var f automations.Frame
	err = wsjson.Read(ctx, conn, &f)
	assert.Equal(t, websocket.StatusTryAgainLater, websocket.CloseStatus(err), "got %+v, %v", f, err)
}

func TestDialinHandler_CloseAll_ClosesEveryLiveConnection(t *testing.T) {
	setup := newDialinSetup(t)
	_, token1, err := setup.svc.Create(context.Background(), "owner", "ws-1", "a", []string{"tickets:read"})
	require.NoError(t, err)
	_, token2, err := setup.svc.Create(context.Background(), "owner", "ws-1", "b", []string{"tickets:read"})
	require.NoError(t, err)

	conn1 := dialAnnounce(t, setup.wsURL(token1), automations.Frame{})
	conn2 := dialAnnounce(t, setup.wsURL(token2), automations.Frame{})

	setup.dh.CloseAll("shutdown")

	_ = readClosedByServer(t, conn1) //nolint:errcheck // the helper already asserts the read failed
	_ = readClosedByServer(t, conn2) //nolint:errcheck // the helper already asserts the read failed
}

func TestDialinHandler_AnnounceBlankAfterTrim_ClosesConnection(t *testing.T) {
	// The wire-level Frame.Validate only rejects an empty string; SyncFromCode
	// applies TrimSpace and rejects whitespace-only names, so an
	// otherwise-well-formed announce can still fail sync (a different branch
	// than "no announce frame at all").
	setup := newDialinSetup(t)
	_, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conn, _, err := websocket.Dial(context.Background(), setup.wsURL(token), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") }) //nolint:errcheck // a close error says nothing about what the test checks

	require.NoError(t, wsjson.Write(context.Background(), conn, automations.Frame{Type: automations.FrameAnnounce, Name: "   "}))

	err = readClosedByServer(t, conn)
	assert.Equal(t, websocket.StatusPolicyViolation, websocket.CloseStatus(err))
}

func TestDialinHandler_NewConnectionReplacesOld(t *testing.T) {
	setup := newDialinSetup(t)
	_, token, err := setup.svc.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conn1 := dialAnnounce(t, setup.wsURL(token), automations.Frame{})
	dialAnnounce(t, setup.wsURL(token), automations.Frame{})

	_ = readClosedByServer(t, conn1) //nolint:errcheck // the helper already asserts the read failed
}

func TestDialinHandler_ServeHTTP_UnknownOrMissingToken_Refuses(t *testing.T) {
	for name, query := range map[string]string{"an unknown token": "?token=bogus", "no token": ""} {
		t.Run(name, func(t *testing.T) {
			setup := newDialinSetup(t)
			resp, err := http.Get(setup.srv.URL + "/" + query)
			require.NoError(t, err)
			defer func() { require.NoError(t, resp.Body.Close()) }()
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		})
	}
}

// heldSteps holds the first step save part-way, as a busy store does. Once released it still lets a read of the steps
// that is already on its way go first, so a delivery that did not wait for the save shows.
type heldSteps struct {
	automations.RunsRepo
	entered, release, listed chan struct{}
	once, onceListed         sync.Once
}

func (h *heldSteps) SaveStep(ctx context.Context, automationID, eventID string, step automations.Step) error {
	h.once.Do(func() {
		close(h.entered)
		<-h.release
		select {
		case <-h.listed:
		case <-time.After(300 * time.Millisecond):
		}
	})
	return h.RunsRepo.SaveStep(ctx, automationID, eventID, step)
}

func (h *heldSteps) ListSteps(ctx context.Context, automationID, eventID string) ([]automations.Step, error) {
	steps, err := h.RunsRepo.ListSteps(ctx, automationID, eventID)
	select {
	case <-h.entered:
		h.onceListed.Do(func() { close(h.listed) })
	default:
	}
	return steps, err
}

// Replays a bug path of docs/verification/durable-steps: a step frame the server is still storing when a second host dials in.
func TestDialinHandler_AStepStillBeingStoredIsHandedToTheConnectionThatReplacesIt(t *testing.T) {
	db, store := newTestStore(t)
	held := &heldSteps{RunsRepo: store.AutomationRuns, entered: make(chan struct{}), release: make(chan struct{}), listed: make(chan struct{})}
	svc := automations.NewService(store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: held,
		Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond,
	})
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	setup := &dialinSetup{db: db, svc: svc, dh: dh, srv: srv}
	ctx := context.Background()
	created, token, err := svc.Create(ctx, "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(ctx, "owner", created.ID, true)
	require.NoError(t, err)

	first := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())
	var ev1 automations.Frame
	require.NoError(t, wsjson.Read(ctx, first, &ev1))
	require.NoError(t, wsjson.Write(ctx, first, automations.Frame{Type: automations.FrameStepFinished, RunID: ev1.RunID, Name: "charge", Outcome: automations.OutcomeSuccess, Payload: json.RawMessage(`{"id":7}`)}))
	<-held.entered

	second := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	close(held.release)
	var ev2 automations.Frame
	require.NoError(t, wsjson.Read(ctx, second, &ev2))
	require.Equal(t, "ev-1", ev2.EventID)
	assert.Equal(t, map[string]json.RawMessage{"charge": json.RawMessage(`{"id":7}`)}, ev2.Steps,
		"the event waits for the replaced connection's last frame, so a stored step is handed back and not run again")
}

// What the code prints or fails with is stored masked; a step's result is stored as it came, since a redelivery hands it back.
func TestDialinHandler_RunLogsAndErrorsStoredMasked_StepResultKept(t *testing.T) {
	setup := newDialinSetup(t)
	ctx := context.Background()
	created, token, err := setup.svc.Create(ctx, "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = setup.svc.SetEnabled(ctx, "owner", created.ID, true)
	require.NoError(t, err)
	store := storage.New(setup.db, []byte("0123456789abcdef0123456789abcdef"))
	secret := "ghp_" + strings.Repeat("a", 36)

	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now())
	var ev automations.Frame
	require.NoError(t, wsjson.Read(ctx, conn, &ev))
	for _, f := range []automations.Frame{
		{Type: automations.FrameStepFinished, RunID: ev.RunID, Name: "fetch", Outcome: automations.OutcomeSuccess, Payload: json.RawMessage(`{"token":"` + secret + `"}`)},
		{Type: automations.FrameStepFinished, RunID: ev.RunID, Name: "flaky", Outcome: automations.OutcomeFailure, Error: "refused " + secret},
		{Type: automations.FrameRunLog, RunID: ev.RunID, Log: "using " + secret + "\n"},
		{Type: automations.FrameRunCrashed, RunID: ev.RunID, Error: "denied " + secret},
	} {
		require.NoError(t, wsjson.Write(ctx, conn, f))
	}

	var runs []automations.Run
	require.Eventually(t, func() bool {
		runs, err = store.AutomationRuns.ListByAutomation(ctx, created.ID, 10)
		return err == nil && len(runs) == 1
	}, 2*time.Second, 10*time.Millisecond)
	assert.Contains(t, runs[0].Logs, "using ")
	assert.NotContains(t, runs[0].Logs, secret)
	assert.Contains(t, runs[0].Error, "denied ")
	assert.NotContains(t, runs[0].Error, secret)

	steps, err := store.AutomationRuns.ListSteps(ctx, created.ID, "ev-1")
	require.NoError(t, err)
	require.Len(t, steps, 2)
	byName := map[string]automations.Step{steps[0].Name: steps[0], steps[1].Name: steps[1]}
	assert.Contains(t, string(byName["fetch"].Result), secret, "a redelivery must get the result the code stored")
	assert.NotContains(t, byName["flaky"].Error, secret)
}

// An automation tells an idle connection from a vanished server by the pings, so one that is switched off gets them too.
func TestDialinHandler_AnIdleConnection_IsPinged(t *testing.T) {
	_, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: store.AutomationRuns,
		Logger: testutil.DiscardLogger(), PingInterval: 5 * time.Millisecond,
	})
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	_, token, err := svc.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conn := dialAnnounce(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/?token="+token, automations.Frame{})
	for range 2 {
		var frame automations.Frame
		require.NoError(t, wsjson.Read(t.Context(), conn, &frame))
		assert.Equal(t, automations.Frame{Type: automations.FramePing}, frame)
	}
}

// A rotated secret must not wait for the connection to drop, which can take weeks.
func TestDialinHandler_SecretsAndConfigChangedWhileConnected_ArriveBeforeTheNextEvent(t *testing.T) {
	db, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	secrets := automations.NewSecretsService(store.AutomationSecrets, allowAllPerm{})
	dh := automations.NewDialinHandler(svc, automations.DialinConfig{
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog, Runs: store.AutomationRuns,
		Secrets: secrets, Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond,
	})
	srv := httptest.NewServer(dh)
	t.Cleanup(srv.Close)
	setup := &dialinSetup{db: db, svc: svc, dh: dh, srv: srv}
	created, token, err := svc.Create(t.Context(), "owner", "workspace-default", "x", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = svc.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	require.NoError(t, secrets.Set(t.Context(), "owner", "workspace-default", "API_KEY", "old"))
	conn := dialAnnounce(t, setup.wsURL(token), automations.Frame{Subscriptions: []string{"ticket.created"}})

	require.NoError(t, secrets.Set(t.Context(), "owner", "workspace-default", "API_KEY", "new"))
	_, err = svc.UpdateConfigValues(t.Context(), "owner", created.ID, json.RawMessage(`{"status":"done"}`))
	require.NoError(t, err)
	setup.seedEvent(t, "ev-1", "ticket.created", `{}`, time.Now().Add(time.Second))
	setup.seedEvent(t, "ev-2", "ticket.created", `{}`, time.Now().Add(2*time.Second))

	var got []automations.Frame
	for range 3 {
		var f automations.Frame
		require.NoError(t, wsjson.Read(t.Context(), conn, &f))
		got = append(got, f)
		if f.Type == automations.FrameEvent {
			require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: f.RunID, Outcome: automations.OutcomeSuccess}))
		}
		if len(got) == 1 {
			require.Equal(t, automations.FrameHello, f.Type, "the event came with what the automation held before the change")
		}
	}
	assert.Equal(t, map[string]string{"API_KEY": "new"}, got[0].Secrets)
	assert.JSONEq(t, `{"status":"done"}`, string(got[0].ConfigValues))
	assert.Equal(t, []string{"ev-1", "ev-2"}, []string{got[1].EventID, got[2].EventID}, "and is told once")
}
