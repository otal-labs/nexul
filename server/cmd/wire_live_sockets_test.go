package main

import (
	"context"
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
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// fakeHolders answers which sign-ins are live from a set, counting how often it is asked.
type fakeHolders struct {
	asked int
	ended map[string]bool
	err   error
}

func (f *fakeHolders) LiveSocketHolders(_ context.Context, ids []string, _ time.Time) (map[string]bool, error) {
	f.asked++
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = !f.ended[id]
	}
	return out, nil
}

// gatedHub is a hub behind a socket gate, with three sockets open on three sessions.
func gatedHub(t *testing.T) (*live.Hub, *fakeHolders, *wake.Broadcast) {
	t.Helper()
	hub := live.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	holders, commits := &fakeHolders{ended: map[string]bool{}}, &wake.Broadcast{}
	hub.SetAudience(func(string, any) func(context.Context) bool { return func(context.Context) bool { return true } })
	hub.SetBeforeFrame(newSocketGate(hub, holders, commits, slog.New(slog.NewTextHandler(io.Discard, nil))).beforeFrame)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithActor(r.Context(), identity.Actor{ID: "u-" + r.URL.Query().Get("session")})
		hub.ServeHTTP(w, r.WithContext(live.WithCredential(ctx, r.URL.Query().Get("session"))))
	}))
	t.Cleanup(srv.Close)
	for _, session := range []string{"session-1", "session-2", "session-3"} {
		conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"?session="+session, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	}
	require.Eventually(t, func() bool { return len(hub.Sockets()) == 3 }, loopWait, 5*time.Millisecond)
	return hub, holders, commits
}

// TestSocketGate_AsksOnceAfterACommitThatCouldEndASignInAndNeverOtherwise: the gate runs before every frame, at token
// rate during an agent's reply, so it reads nothing until such a commit lands, then one statement for every socket.
func TestSocketGate_AsksOnceAfterACommitThatCouldEndASignInAndNeverOtherwise(t *testing.T) {
	t.Parallel()
	hub, holders, commits := gatedHub(t)
	for range 20 {
		require.NoError(t, hub.Publish(t.Context(), "ticket.updated", nil))
	}
	require.Zero(t, holders.asked, "no account, session or token changed")

	holders.ended["session-2"] = true
	commits.Notify()
	for range 20 {
		require.NoError(t, hub.Publish(t.Context(), "ticket.updated", nil))
	}

	assert.Equal(t, 1, holders.asked, "one read for every socket, once")
	assert.ElementsMatch(t, []live.Socket{{UserID: "u-session-1", Credential: "session-1"}, {UserID: "u-session-3", Credential: "session-3"}}, hub.Sockets())
}

func TestSocketGate_ClosesEverySocketWhenTheSignInsCannotBeRead(t *testing.T) {
	t.Parallel()
	hub, holders, commits := gatedHub(t)
	holders.err = errors.New("database is locked")
	commits.Notify()

	require.NoError(t, hub.Publish(t.Context(), "ticket.updated", nil))

	assert.Empty(t, hub.Sockets(), "a sign-in that cannot be checked is not kept open")
}

// A removed account's sockets stay closed even when it is restored before any frame went out: restoring it revives
// no session, so the gate's next read finds none and the person signs in again.
func TestSocketGate_ARemovedAccountRestoredBeforeTheNextFrameKeepsNoSocket(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := migrated.Store(t)
	_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-alice", Provider: auth.ProviderGitHub, ProviderUserID: "alice", Login: "alice"})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, store.Sessions.CreateSession(ctx, &auth.Session{ID: "ses-laptop", UserID: "u-alice", Client: auth.ClientBrowser,
		CreatedAt: now, LastActiveAt: now, ExpiresAt: now.Add(time.Hour), TokenHash: "hash-laptop"}))
	hub := live.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	commits := &wake.Broadcast{}
	hub.SetAudience(func(string, any) func(context.Context) bool { return func(context.Context) bool { return true } })
	hub.SetBeforeFrame(newSocketGate(hub, store.Sessions, commits, slog.New(slog.NewTextHandler(io.Discard, nil))).beforeFrame)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeHTTP(w, r.WithContext(live.WithCredential(identity.WithActor(r.Context(), identity.Actor{ID: "u-alice"}), "ses-laptop")))
	}))
	t.Cleanup(srv.Close)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	require.Eventually(t, func() bool { return len(hub.Sockets()) == 1 }, loopWait, 5*time.Millisecond)

	require.NoError(t, store.Users.SetAccountStatus(ctx, "u-alice", auth.AccountRemoved))
	require.NoError(t, store.Users.SetAccountStatus(ctx, "u-alice", auth.AccountActive))
	commits.Notify()
	require.NoError(t, hub.Publish(ctx, "ticket.updated", nil))

	assert.Empty(t, hub.Sockets(), "the socket ended with the session the removal ended")
}
