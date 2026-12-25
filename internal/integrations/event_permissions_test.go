package integrations

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

type theOwner string

func (o theOwner) IsInstanceOwner(_ context.Context, userID string) (bool, error) {
	return userID == string(o), nil
}

// upgraded is an install of alice's that holds tickets:read alone and was subscribed to docs as well before its
// permissions said anything about events.
func upgraded(t *testing.T) (*fakeData, *Service, *Install) {
	t.Helper()
	f := newFakeData()
	svc := newTestServiceWithOwner(f, true)
	svc.cfg.Owners = theOwner("olivia")
	_, _, install, err := svc.Install(onDevice(t.Context()), "alice", "relay", TrustCommunity, "https://hooks.example.com", []Scope{ScopeTicketsRead})
	require.NoError(t, err)
	for _, topic := range []string{"doc.created", "ticket.created"} {
		require.NoError(t, svc.cfg.Subs.Add(t.Context(), Subscription{InstallID: install.ID, Topic: topic}))
	}
	return f, svc, install
}

func TestSubscribe_AnEventItsPermissionsDoNotCover_IsRefusedNamingTheOneMissing(t *testing.T) {
	_, svc, install := upgraded(t)
	err := svc.Subscribe(onDevice(t.Context()), "alice", install.ID, "deploy.requested")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	require.ErrorContains(t, err, "relay needs deploys:read to hear deploy.requested")
	require.NoError(t, svc.Subscribe(onDevice(t.Context()), "alice", install.ID, "ticket.deleted"))
}

// What it is no longer sent is named on the install, and comes back with the permission from the next event on; one
// queued while it held a permission follows what it holds as it is sent.
func TestPermissions_SayWhichEventsAnInstallHears(t *testing.T) {
	f, svc, install := upgraded(t)
	hears := func(event, topic string) bool {
		require.NoError(t, NewFanoutHandler(svc).HandleEvent(t.Context(), eventbus.Event{ID: event, Topic: topic, Payload: json.RawMessage(`{}`)}))
		for _, d := range f.deliveries {
			if d.EventID == event {
				return true
			}
		}
		return false
	}
	assert.True(t, hears("ev-1", "ticket.created"))
	assert.False(t, hears("ev-2", "doc.created"))
	got, err := svc.GetInstall(t.Context(), "alice", install.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"doc.created", "ticket.created"}, got.Topics)
	assert.Equal(t, []UnheardTopic{{Topic: "doc.created", Needs: ScopeDocsRead}}, got.Unheard)

	got, err = svc.SetScopes(onDevice(t.Context()), "alice", install.ID, []Scope{ScopeDocsWrite})
	require.NoError(t, err)
	assert.Equal(t, []Scope{ScopeDocsWrite, ScopeDocsRead}, got.Scopes, "a write brings its read")
	assert.Equal(t, []UnheardTopic{{Topic: "ticket.created", Needs: ScopeTicketsRead}}, got.Unheard)
	assert.True(t, hears("ev-3", "doc.created"))
	assert.False(t, hears("ev-4", "ticket.created"))

	for _, d := range f.deliveries {
		refused, err := svc.Release(t.Context(), d)
		require.NoError(t, err)
		assert.Equal(t, d.Topic == "ticket.created", refused != "", "%s: %s", d.Topic, refused)
	}
	require.Len(t, f.announced, 1)
	assert.Equal(t, PermissionsChangedEvent{InstallID: install.ID, Scopes: got.Scopes, ActorID: "alice"}, f.announced[0].Payload)
}

// An event nobody named a permission for is held back from an install that holds every one, also when it was queued.
func TestPermissions_AnEventMissingFromTheTable_IsNotSent(t *testing.T) {
	f, svc, install := upgraded(t)
	f.installs[install.ID].Scopes = everyKind
	require.NoError(t, svc.cfg.Subs.Add(t.Context(), Subscription{InstallID: install.ID, Topic: "ticket.unnamed"}))
	require.NoError(t, NewFanoutHandler(svc).HandleEvent(t.Context(), eventbus.Event{ID: "ev-1", Topic: "ticket.unnamed", Payload: json.RawMessage(`{}`)}))
	assert.Empty(t, f.deliveries)
	refused, err := svc.Release(t.Context(), &Delivery{InstallID: install.ID, EventID: "ev-1", Topic: "ticket.unnamed", Payload: []byte(`{"data":{}}`)})
	require.NoError(t, err)
	assert.Equal(t, refusedUnnamed, refused)
}

// Its token acts as whoever added it, so nobody else but the Owner hands that token more.
func TestSetScopes_OnlyWhoAddedItOrTheOwner(t *testing.T) {
	f, svc, install := upgraded(t)
	set := func(who string, scopes ...Scope) error {
		_, err := svc.SetScopes(onDevice(t.Context()), who, install.ID, scopes)
		return err
	}
	require.ErrorIs(t, set("mallory", ScopeDocsRead), apperrs.ErrForbidden)
	require.ErrorIs(t, set("alice"), apperrs.ErrInvalid, "none at all")
	require.ErrorIs(t, set("alice", "bogus:read"), apperrs.ErrInvalid)
	assert.Equal(t, []Scope{ScopeTicketsRead}, f.installs[install.ID].Scopes)
	assert.Empty(t, f.announced)
	require.NoError(t, set("alice", ScopeDocsRead, identity.ScopesAsBefore), "what an old token's list reads as")
	assert.Equal(t, []Scope{ScopeDocsRead}, f.installs[install.ID].Scopes, "saving takes the mark away")
	require.NoError(t, set("olivia", ScopeDocsRead))
	require.NoError(t, svc.RevokeInstall(t.Context(), "alice", install.ID))
	require.ErrorIs(t, set("alice", ScopeTicketsRead), apperrs.ErrNotFound, "a removed one stays as it was")

	denied := newTestServiceWithOwner(f, false)
	_, err := denied.SetScopes(onDevice(t.Context()), "alice", install.ID, []Scope{ScopeDocsRead})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "without integrations:write")
}
