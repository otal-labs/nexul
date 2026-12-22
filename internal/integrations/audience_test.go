package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
)

var errDisk = errors.New("disk I/O error")

// answers is what each installer hears of an event: the payload, nothing for "", or errDisk for "unread".
type answers struct {
	mu sync.Mutex
	of map[string]string
}

func (a *answers) set(installer, answer string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.of[installer] = answer
}

func (a *answers) Shown(_ context.Context, installerID string, _ eventbus.Event) (json.RawMessage, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch answer := a.of[installerID]; answer {
	case "":
		return nil, false, nil
	case "unread":
		return nil, false, errDisk
	default:
		return json.RawMessage(answer), true, nil
	}
}

// installed is one install for each installer, subscribed to ticket.created, posting to url.
func installed(t *testing.T, svc *Service, url string, installers ...string) map[string]*Install {
	t.Helper()
	out := map[string]*Install{}
	for _, who := range installers {
		_, _, install, err := svc.Install(onDevice(t.Context()), who, "relay", TrustCommunity, url, []Scope{ScopeEventsRead})
		require.NoError(t, err)
		require.NoError(t, svc.Subscribe(onDevice(t.Context()), who, install.ID, "ticket.created"))
		out[who] = install
	}
	return out
}

func deliveryOf(t *testing.T, f *fakeData, install *Install) *Delivery {
	t.Helper()
	ds, err := (&fakeDeliveryStore{d: f}).ListByInstall(t.Context(), install.ID)
	require.NoError(t, err)
	if len(ds) == 0 {
		return nil
	}
	require.Len(t, ds, 1)
	return ds[0]
}

func TestWebhooks_AnInstallersFailedRead_WaitsWithoutHoldingUpTheOthers(t *testing.T) {
	var mu sync.Mutex
	posted := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var env deliveryEnvelope
		mu.Lock()
		defer mu.Unlock()
		if json.NewDecoder(r.Body).Decode(&env) == nil {
			posted = append(posted, string(env.Data))
		}
	}))
	defer srv.Close()
	f := newFakeData()
	svc := newTestServiceWithOwner(f, true)
	says := &answers{of: map[string]string{"alice": `{"n":"alice"}`, "bob": "unread"}}
	svc.SetAudience(says, nil)
	installs := installed(t, svc, srv.URL, "bob", "carol", "alice")

	require.NoError(t, NewFanoutHandler(svc).HandleEvent(t.Context(), eventbus.Event{ID: "ev-1", Topic: "ticket.created", Payload: json.RawMessage(`{"n":"all"}`)}))
	assert.Nil(t, deliveryOf(t, f, installs["carol"]), "nothing is kept of an event its installer may not read")
	relay := NewRelay(&fakeDeliveryStore{d: f}, RelayConfig{Client: srv.Client(), Release: svc.Release, MaxAttempts: 2, BackoffMax: time.Nanosecond})
	for range 5 {
		require.NoError(t, relay.FlushOnce(t.Context()))
	}
	assert.Equal(t, []string{`{"n":"alice"}`}, posted)
	waiting := deliveryOf(t, f, installs["bob"])
	assert.Equal(t, DeliveryFailed, waiting.Status)
	assert.Zero(t, waiting.Attempts, "a read that failed uses up no attempt, however often")
	assert.NotContains(t, waiting.LastError, "disk", "the server's own failure stays in its log")

	says.set("bob", `{"n":"bob"}`)
	require.NoError(t, relay.FlushOnce(t.Context()))
	assert.Equal(t, []string{`{"n":"alice"}`, `{"n":"bob"}`}, posted)
}

func TestFanout_AnInstallThatCannotBeRead_LeavesTheOthersTheirsAndComesAgain(t *testing.T) {
	f := newFakeData()
	svc := newTestServiceWithOwner(f, true)
	installs := installed(t, svc, "https://hooks.example.com", "alice", "bob", "carol")
	delete(f.installs, installs["bob"].ID)

	err := NewFanoutHandler(svc).HandleEvent(t.Context(), eventbus.Event{ID: "ev-1", Topic: "ticket.created", Payload: json.RawMessage(`{}`)})

	require.Error(t, err, "so the bus tries the event again")
	assert.NotNil(t, deliveryOf(t, f, installs["alice"]))
	assert.NotNil(t, deliveryOf(t, f, installs["carol"]))
}

// A delivery queued before is decided on as it is sent, by what holds then.
func TestRelease_WhatHoldsAsItIsSent_DecidesAQueuedDelivery(t *testing.T) {
	stored := eventbus.Event{ID: "ev-1", Topic: "ticket.created", Payload: json.RawMessage(`{"n":"whole"}`)}
	now := time.Now()
	for name, tt := range map[string]struct {
		change func(install *Install, says *answers)
		want   string
	}{
		"still theirs to read":          {func(*Install, *answers) {}, ""},
		"no longer theirs to read":      {func(_ *Install, says *answers) { says.set("alice", "") }, refusedAudience},
		"the installer's account ended": {func(i *Install, _ *answers) { i.InstallerInactive = true }, refusedInstaller},
		"the integration was revoked":   {func(i *Install, _ *answers) { i.RevokedAt = &now }, refusedRevoked},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeData()
			svc := newTestServiceWithOwner(f, true)
			says := &answers{of: map[string]string{"alice": `{"n":"part"}`}}
			svc.SetAudience(everyone{}, nil)
			install := installed(t, svc, "https://hooks.example.com", "alice")["alice"]
			require.NoError(t, NewFanoutHandler(svc).HandleEvent(t.Context(), stored))
			svc.SetAudience(says, nil)
			tt.change(f.installs[install.ID], says)
			d := *deliveryOf(t, f, install)

			refused, err := svc.Release(t.Context(), &d)

			require.NoError(t, err)
			assert.Equal(t, tt.want, refused)
			if tt.want == "" {
				assert.Contains(t, string(d.Payload), `"data":{"n":"part"}`, "only what they may read of it goes out")
				assert.Equal(t, webhooksig.Sign(install.WebhookSecret, d.Payload), d.Signature)
			}
		})
	}
}

func TestSubscribe_ATopicThatDoesNotExist_IsRefusedWithTheNearestOnes(t *testing.T) {
	svc := newTestServiceWithOwner(newFakeData(), true)
	install := installed(t, svc, "https://hooks.example.com", "alice")["alice"]
	for typed, meant := range map[string]string{"ticket.create": "ticket.created", "tickets.deleted": "ticket.deleted", "message.created": "chat.message.created"} {
		err := svc.Subscribe(onDevice(t.Context()), "alice", install.ID, typed)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, "did you mean "+meant)
	}
	subs, err := svc.ListSubscriptions(t.Context(), "alice", install.ID)
	require.NoError(t, err)
	assert.Len(t, subs, 1)
}
