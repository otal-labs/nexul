package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// lastFrames is what each of users is sent for the newest event of topic, by user, as the live hub would send it.
func lastFrames(t *testing.T, f permFixture, topic string, users ...string) map[string]string {
	t.Helper()
	var raw json.RawMessage
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, topic).Scan(&raw))
	a := liveAudience{access: f.svc.accessSvc, tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, deploy: f.svc.deploySvc, docs: f.svc.docsSvc}
	out := map[string]string{}
	payload, audience := eventbus.SplitAudience(raw)
	for _, frame := range liveFrames(eventbus.Event{Topic: topic, Payload: payload, Audience: audience}) {
		check := a.frame(topic, frame)
		sent, err := json.Marshal(frame)
		require.NoError(t, err)
		for _, user := range users {
			if check(as(user)) {
				out[user] += string(sent)
			}
		}
	}
	return out
}

// TestStackDeletedFrame_ReachesWhoeverReadTheStack: the rules go with the stack, so its event names its readers: not
// someone in another workspace, not someone a rule on the stack kept out, and also someone only a rule let in.
func TestStackDeletedFrame_ReachesWhoeverReadTheStack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, now := t.Context(), time.Now()
	require.NoError(t, f.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "ws-beta", Name: "Beta", Slug: "beta", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-beta", WorkspaceID: "ws-beta", Name: "Viewer", Permissions: grant("stacks:read"), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: uOutsider, WorkspaceID: "ws-beta", RoleID: "role-beta", CreatedAt: now}))
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-shop", ProjectID: pGeneral, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Access.Set(ctx, "stack", "stack-shop", uReader, nil, grant("stacks:read")))
	require.NoError(t, f.store.Access.Set(ctx, "stack", "stack-shop", uPlain, grant("stacks:read"), nil))

	require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-shop"))

	sent := lastFrames(t, f, deploy.TopicStackDeleted, uOwner, uPlain, uOverwrite, uReader, uOutsider)
	for _, user := range []string{uOwner, uPlain, uOverwrite} {
		assert.Contains(t, sent[user], "stack-shop", user)
	}
	assert.Empty(t, sent[uReader], "a rule on the stack kept them out")
	assert.Empty(t, sent[uOutsider], "someone in another workspace")
}

// TestStackDeletedFrame_HeldForASocketStillOpening_KeepsItsAudience: a stack's deleted frame held for sockets still opening reaches its former reader
// and not someone a rule kept out, who gets only the next frame; neither is sent the list.
func TestStackDeletedFrame_HeldForASocketStillOpening_KeepsItsAudience(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	now := time.Now()
	require.NoError(t, f.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "stack-shop", ProjectID: pGeneral, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Access.Set(t.Context(), "stack", "stack-shop", uReader, nil, grant("stacks:read")))
	hub := live.New(nil)
	audience, _ := liveAudienceMemo(f.svc)
	hub.SetAudience(audience)
	mark := hub.Mark(time.Minute)

	require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-shop"))
	var stored json.RawMessage
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ?`, deploy.TopicStackDeleted).Scan(&stored))
	require.Contains(t, string(stored), uOverwrite, "the server's own copy names the readers")
	payload, people := eventbus.SplitAudience(stored)
	for _, frame := range liveFrames(eventbus.Event{Topic: deploy.TopicStackDeleted, Payload: payload, Audience: people}) {
		require.NoError(t, hub.Publish(t.Context(), deploy.TopicStackDeleted, frame))
	}
	require.NoError(t, hub.Publish(t.Context(), auth.TopicAccountRestored, nil))

	first := func(user string) string {
		srv := httptest.NewServer(opensockettest.Hold(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hub.ServeHTTP(w, r.WithContext(live.WithMark(identity.WithActor(r.Context(), identity.Actor{ID: user}), mark)))
		})))
		t.Cleanup(srv.Close)
		ctx, cancel := context.WithTimeout(t.Context(), loopWait)
		defer cancel()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		_, data, err := conn.Read(ctx)
		require.NoError(t, err)
		return string(data)
	}
	for _, user := range []string{uOwner, uOverwrite} {
		got := first(user)
		assert.Contains(t, got, "stack-shop", user)
		assert.NotContains(t, got, "_audience", user)
		assert.NotContains(t, got, uOverwrite, user)
	}
	for _, user := range []string{uReader, uPlain, uOutsider} {
		assert.NotContains(t, first(user), "stack-shop", user)
	}
}

// TestStackDeleted_ADeadLetterHoldsNoReaderAndItsReplayStillFindsThem: a consumer that fails leaves a dead letter without the list, and its replay
// still finds the audience, so the readers hear of it and nobody else does.
func TestStackDeleted_ADeadLetterHoldsNoReaderAndItsReplayStillFindsThem(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	now := time.Now()
	require.NoError(t, f.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "stack-shop", ProjectID: pGeneral, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-shop"))

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: log, DeadLetterStore: f.store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	seen, fail := make(chan eventbus.Event, 20), make(chan bool, 1)
	fail <- true
	require.NoError(t, bus.Subscribe(t.Context(), deploy.TopicStackDeleted, func(_ context.Context, ev eventbus.Event) error {
		seen <- ev
		select {
		case <-fail:
			fail <- true
			return errors.New("down")
		default:
			return nil
		}
	}))
	relay := outbox.NewRelay(f.store.Outbox, bus, outbox.RelayConfig{Wake: f.store.CommitsTo(storage.OutboxRelayWrites...).Next, Logger: log})
	go func() { _ = relay.Run(t.Context()) }() //nolint:errcheck // it ends with the test's context

	var id string
	require.Eventually(t, func() bool {
		return f.db.QueryRow(`SELECT id FROM dead_letters WHERE topic = ?`, deploy.TopicStackDeleted).Scan(&id) == nil
	}, loopWait, 20*time.Millisecond)
	dls, err := f.store.DeadLetters.List(t.Context(), 10, 0)
	require.NoError(t, err)
	raw, err := json.Marshal(dls)
	require.NoError(t, err)
	assert.Contains(t, string(dls[0].Payload), "stack-shop")
	assert.NotContains(t, string(dls[0].Payload), "_audience")
	assert.NotContains(t, string(raw), uOverwrite)

	<-fail
	for len(seen) > 0 {
		<-seen
	}
	require.Eventually(t, func() bool { return deadletter.Replay(t.Context(), f.store.DeadLetters, bus, id) == nil }, loopWait, 20*time.Millisecond)
	select {
	case ev := <-seen:
		assert.Contains(t, ev.Audience, uOverwrite, "a replay keeps who hears of it")
		assert.NotContains(t, string(ev.Payload), uOverwrite)
		sent, err := json.Marshal(ev)
		require.NoError(t, err)
		assert.NotContains(t, string(sent), uOverwrite)
	case <-time.After(loopWait):
		t.Fatal("no replay")
	}
}

// TestStackDeleted_ItsReadersNeverLeaveTheServer: the event names them to pick who hears of it, and nothing that hands
// the event on may show them: not a member's own frame, a webhook's body, or what an automation is sent.
func TestStackDeleted_ItsReadersNeverLeaveTheServer(t *testing.T) {
	t.Parallel()
	c := newSocketCast(t)
	ctx, now := t.Context(), time.Now()
	require.NoError(t, c.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-shop", ProjectID: c.project, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	own := identitytest.OwnDevice(signedIn("u-bob"))
	_, _, install, err := c.svc.integrationsSvc.Install(own, "u-bob", "ci", integrations.TrustCommunity, "https://example.com/hook", []integrations.Scope{"stacks:read"})
	require.NoError(t, err)
	require.NoError(t, c.svc.integrationsSvc.Subscribe(own, "u-bob", install.ID, deploy.TopicStackDeleted))
	feed := c.dial(t, "/ws/events?", c.everyBits)

	require.NoError(t, c.svc.deploySvc.DeleteStack(as("u-bob"), "stack-shop"))

	sent := map[string]string{}
	for !strings.Contains(sent["the live frame"], "stack-shop") {
		readCtx, cancel := context.WithTimeout(ctx, loopWait)
		_, frame, err := feed.Read(readCtx)
		cancel()
		require.NoError(t, err)
		sent["the live frame"] = string(frame)
	}
	require.Eventually(t, func() bool {
		var body string
		err := c.db.QueryRowContext(ctx, `SELECT payload FROM integration_deliveries WHERE topic = ?`, deploy.TopicStackDeleted).Scan(&body)
		sent["the webhook"] = body
		return err == nil
	}, loopWait, 10*time.Millisecond)
	logged, err := c.store.AutomationEventLog.After(ctx, []string{deploy.TopicStackDeleted}, automations.Cursor{}, 10)
	require.NoError(t, err)
	require.Len(t, logged, 1)
	sent["the automation"] = string(logged[0].Payload)

	for to, body := range sent {
		assert.Contains(t, body, "stack-shop", to)
		for _, private := range []string{"_audience", "user_ids", "u-bob", "u-carol"} {
			assert.NotContains(t, body, private, to)
		}
	}
}

// TestDocFrames_NameNothingToWhoCannotSeeIt: a folder a rule hides, and a doc in it, reach a reader's socket without a
// name at any step, and a folder moved out of their sight still tells their list to drop it.
func TestDocFrames_NameNothingToWhoCannotSeeIt(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	board, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Board only")
	require.NoError(t, err)
	require.NoError(t, f.store.Access.SetRole(ctx, "folder", board.ID, "role-reader", nil, grant("docs:read")))
	plans, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Layoff plans")
	require.NoError(t, err)
	doc, err := f.svc.docsSvc.CreateInFolder(as(uOwner), pGeneral, plans.ID, "Severance", `{"type":"doc","content":[]}`)
	require.NoError(t, err)
	frames := func(topic string) (owner, reader string) {
		t.Helper()
		sent := lastFrames(t, f, topic, uOwner, uReader)
		return sent[uOwner], sent[uReader]
	}

	name := "Layoffs 2027"
	_, err = f.svc.docsSvc.RenameFolder(as(uOwner), plans.ID, name)
	require.NoError(t, err)
	owner, reader := frames(docs.TopicFolderUpdated)
	assert.Contains(t, owner, name)
	assert.Contains(t, reader, name, "they still see the folder")

	_, err = f.svc.docsSvc.MoveFolder(as(uOwner), plans.ID, board.ID)
	require.NoError(t, err)
	owner, reader = frames(docs.TopicFolderUpdated)
	assert.Contains(t, owner, name)
	assert.Contains(t, reader, plans.ID, "their list must drop it")
	assert.NotContains(t, strings.ToLower(reader), "layoff")

	name = "Layoffs, final"
	_, err = f.svc.docsSvc.RenameFolder(as(uOwner), plans.ID, name)
	require.NoError(t, err)
	_, reader = frames(docs.TopicFolderUpdated)
	assert.Empty(t, reader, "a folder they no longer see was renamed")

	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), doc.ID))
	require.NoError(t, f.svc.docsSvc.Purge(identitytest.OwnDevice(signedIn(uOwner)), doc.ID))
	owner, reader = frames(docs.TopicDeleted)
	assert.Contains(t, owner, doc.ID)
	assert.NotContains(t, reader, "Severance")

	require.NoError(t, f.svc.docsSvc.DeleteFolder(as(uOwner), plans.ID))
	owner, reader = frames(docs.TopicFolderDeleted)
	assert.Contains(t, owner, plans.ID)
	assert.Contains(t, owner, board.ID, "where its docs went")
	assert.NotContains(t, strings.ToLower(reader), "layoff")
}
