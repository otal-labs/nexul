package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// twirpStub is a minimal stub RoomService server for ListRooms/
// ListParticipants, mirroring internal/livekit's own test helper (a
// different package, so it isn't reusable directly).
func twirpStub(t *testing.T, handlers map[string]func() any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[len("/twirp/livekit.RoomService/"):]
		h, ok := handlers[method]
		if !ok {
			t.Fatalf("unexpected twirp method %q", method)
		}
		_, _ = io.ReadAll(r.Body) //nolint:errcheck // the body is drained, not checked
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(h()) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
}

func TestReconcileOnce_PublishesOnlyChangedRooms(t *testing.T) {
	srv := twirpStub(t, map[string]func() any{
		"ListRooms": func() any {
			return map[string]any{"rooms": []map[string]any{{"name": "conv-1", "numParticipants": 1}}}
		},
		"ListParticipants": func() any {
			return map[string]any{"participants": []map[string]any{{"identity": "u-1", "name": "Ada"}}}
		},
	})
	defer srv.Close()

	cred := &fakeCredentials{client: livekit.Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}}
	bus := &fakePublisher{}
	s := NewService(Config{Conversations: &fakeConversations{allRead: true}, Credentials: cred, Users: &fakeUserNames{}, Bus: bus})

	s.reconcileOnce(context.Background(), nil)
	evts := bus.all()
	if len(evts) != 1 {
		t.Fatalf("published events after first reconcile = %+v, want 1 (new room)", evts)
	}
	if evts[0].ConversationID != "conv-1" || len(evts[0].Occupants) != 1 {
		t.Errorf("published event = %+v, want conv-1 with 1 occupant", evts[0])
	}

	// A second reconcile against the same server state is a no-op: no drift, no publish.
	s.reconcileOnce(context.Background(), nil)
	if evts := bus.all(); len(evts) != 1 {
		t.Fatalf("published events after unchanged second reconcile = %+v, want still 1", evts)
	}
}

func TestReconcileOnce_KeepsATrackedRoomTheListingLeftOut(t *testing.T) {
	srv := twirpStub(t, map[string]func() any{
		"ListRooms": func() any { return map[string]any{"rooms": []map[string]any{}} },
		"ListParticipants": func() any {
			return map[string]any{"participants": []map[string]any{{"identity": "u-1", "name": "Ada"}}}
		},
	})
	defer srv.Close()

	cred := &fakeCredentials{client: livekit.Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}}
	bus := &fakePublisher{}
	s := NewService(Config{Conversations: &fakeConversations{allRead: true}, Credentials: cred, Users: &fakeUserNames{}, Bus: bus})
	s.occupancy.join("conv-1", Occupant{Identity: "u-1", Name: "Ada"}, joining{})

	s.reconcileOnce(context.Background(), nil)
	if got := s.occupancy.room("conv-1"); len(got) != 1 {
		t.Fatalf("conv-1 after reconcile = %+v, want Ada kept", got)
	}
	if evts := bus.all(); len(evts) != 0 {
		t.Errorf("published events = %+v, want none (nothing changed)", evts)
	}
}

// TestReconcileOnce_TakesOutWhoeverNoLongerReads: the poll finds a person whose read went while no webhook reached the
// instance; they are taken out and never published as in the call.
func TestReconcileOnce_TakesOutWhoeverNoLongerReads(t *testing.T) {
	var removed []string
	srv := twirpStub(t, map[string]func() any{
		"ListRooms": func() any {
			return map[string]any{"rooms": []map[string]any{{"name": "conv-1", "numParticipants": 2}}}
		},
		"ListParticipants": func() any {
			return map[string]any{"participants": []map[string]any{{"identity": "u-1", "name": "Ada"}, {"identity": "u-gone", "name": "Bo"}}}
		},
		"RemoveParticipant": func() any { removed = append(removed, "u-gone"); return map[string]any{} },
	})
	defer srv.Close()
	cred := &fakeCredentials{client: livekit.Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}}
	bus := &fakePublisher{}
	s := NewService(Config{Conversations: &fakeConversations{readers: map[string]bool{"u-1": true}}, Credentials: cred, Users: &fakeUserNames{}, Bus: bus})

	s.reconcileOnce(context.Background(), nil)
	if len(removed) != 1 {
		t.Fatalf("RemoveParticipant calls = %v, want one for u-gone", removed)
	}
	evts := bus.all()
	if len(evts) != 1 || len(evts[0].Occupants) != 1 || evts[0].Occupants[0].Identity != "u-1" {
		t.Fatalf("published = %+v, want conv-1 with u-1 alone", evts)
	}
}

// LiveKit Cloud's listing lags, and a lobby nobody talks in is as easily left out of it as a call. A listener forgotten
// that way would keep listening after losing the channel.
func TestReconcileOnce_ALobbyListenerInARoomTheListingLeavesOut_IsAskedAboutAndKept(t *testing.T) {
	there := []map[string]any{{"identity": "listen:u-1", "name": "Listener"}}
	srv := twirpStub(t, map[string]func() any{
		"ListRooms":        func() any { return map[string]any{} },
		"ListParticipants": func() any { return map[string]any{"participants": there} },
	})
	t.Cleanup(srv.Close)
	now := time.Unix(1_000, 0)
	s := NewService(Config{Conversations: &fakeConversations{allRead: true}, Users: &fakeUserNames{}, Bus: &fakePublisher{}, Now: func() time.Time { return now },
		Credentials: &fakeCredentials{client: livekit.Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}}})
	s.occupancy.join("conv-1", Occupant{Identity: "listen:u-1"}, joining{at: now})

	now = now.Add(2 * connectGrace)
	s.reconcileOnce(t.Context(), nil)
	assert.Equal(t, map[string][]string{"conv-1": {"u-1"}}, s.occupancy.connected())

	there = nil
	now = now.Add(2 * connectGrace)
	s.reconcileOnce(t.Context(), nil)
	assert.Empty(t, s.occupancy.connected(), "one who left is forgotten")
}

// NEXUL-505: the reconciliation used to read the LiveKit connector every 30 s, whoever was in a call.
func TestRunReconciliation_ReadsTheConnectorAtStartAndOnlyWhileAnyoneIsInACall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cred := &fakeCredentials{err: errors.New("no LiveKit connector")}
		s := NewService(Config{Conversations: &fakeConversations{allRead: true}, Credentials: cred, Users: &fakeUserNames{}, Bus: &fakePublisher{}})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.RunReconciliation(ctx, slog.New(slog.DiscardHandler))
		after := func(d time.Duration) int32 {
			time.Sleep(d)
			synctest.Wait()
			return cred.asked.Load()
		}

		assert.Equal(t, int32(1), after(0), "one pass at start finds the calls a restart forgot")
		assert.Equal(t, int32(1), after(time.Hour), "nobody in a call reads nothing")

		s.occupancy.join("conv-1", Occupant{Identity: "u-1", Name: "Ada"}, joining{})
		assert.Equal(t, int32(1), after(pollInterval-time.Nanosecond), "a join waits a full interval")
		assert.Equal(t, int32(2), after(time.Nanosecond), "a call is reconciled every interval")
		assert.Equal(t, int32(3), after(pollInterval))

		s.occupancy.leave("conv-1", "u-1")
		assert.Equal(t, int32(4), after(pollInterval), "the interval already started ends in one more pass")
		assert.Equal(t, int32(4), after(time.Hour), "an empty call reads nothing again")
	})
}

func TestReconcileOnce_CredentialsThatCannotBeRead_AreLoggedAndNoneIsQuiet(t *testing.T) {
	for _, tc := range []struct {
		err   error
		lines int
	}{{errors.New("database is locked"), 1}, {fmt.Errorf("%w: livekit manual credentials not configured", apperrs.ErrNotFound), 0}} {
		var logs bytes.Buffer
		s := NewService(Config{Conversations: &fakeConversations{}, Credentials: &fakeCredentials{err: tc.err}, Users: &fakeUserNames{}, Bus: &fakePublisher{}})
		s.reconcileOnce(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)))
		if got := strings.Count(logs.String(), "level=WARN"); got != tc.lines {
			t.Errorf("%v: %d warnings, want %d: %s", tc.err, got, tc.lines, logs.String())
		}
	}
}

// One room LiveKit fails to answer for used to end the pass, so whoever left another call stayed listed in it.
func TestReconcileOnce_ARoomThatCannotBeRead_StaysAsItWasAndTheOthersAreStillReconciled(t *testing.T) {
	for _, listed := range [][]map[string]any{{}, {{"name": "conv-lobby"}, {"name": "conv-stuck"}, {"name": "conv-left"}}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Room string `json:"room"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck // an unread body names no room and fails the test below
			if body.Room == "conv-stuck" || body.Room == "conv-lobby" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"rooms": listed}) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		now := time.Unix(1_000, 0)
		bus := &fakePublisher{}
		s := NewService(Config{Conversations: &fakeConversations{allRead: true}, Users: &fakeUserNames{}, Bus: bus, Now: func() time.Time { return now },
			Credentials: &fakeCredentials{client: livekit.Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}}})
		s.occupancy.join("conv-lobby", Occupant{Identity: "listen:u-1"}, joining{at: now})
		s.occupancy.join("conv-stuck", Occupant{Identity: "u-2", Name: "Ada"}, joining{at: now})
		s.occupancy.join("conv-left", Occupant{Identity: "u-3", Name: "Bo"}, joining{at: now})

		now = now.Add(2 * connectGrace)
		s.reconcileOnce(t.Context(), slog.New(slog.DiscardHandler))
		srv.Close()
		assert.Equal(t, map[string][]string{"conv-lobby": {"u-1"}, "conv-stuck": {"u-2"}}, s.occupancy.connected())
		assert.Len(t, bus.all(), 1, "only the call somebody left has changed")
	}
}
