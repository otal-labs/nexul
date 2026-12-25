package integrations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

type privateStore struct {
	on, byUpgrade bool
	err           error
	by            string
}

func (s *privateStore) PrivateTargets(context.Context) (bool, bool, error) {
	return s.on, s.byUpgrade, s.err
}
func (s *privateStore) SetPrivateTargets(_ context.Context, on bool, by string, _ time.Time, _ ...eventbus.OutboxEvent) error {
	s.on, s.byUpgrade, s.by = on, false, by
	return s.err
}

type ownerIs string

func (o ownerIs) IsInstanceOwner(_ context.Context, userID string) (bool, error) {
	return userID == string(o), nil
}

// Only the Owner reads or changes the switch; a member's own browser session does not do (a token's refusal is the
// handler's, TestConsentRoutes_RefuseATokenBeforeTheUseCase).
func TestPrivateTargets_OnlyTheOwnerChangesIt(t *testing.T) {
	store := &privateStore{}
	p := NewPrivateTargets(store, ownerIs("u-owner"), testDiscardLogger())
	browser := identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u-owner", Session: true}))
	member := identity.WithActor(context.Background(), identity.Actor{ID: "u-member", Session: true})

	_, err := p.Set(identitytest.OwnDevice(member), true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = p.View(member)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.False(t, store.on)

	got, err := p.Set(browser, true)
	require.NoError(t, err)
	assert.True(t, got.Enabled)
	assert.Equal(t, "u-owner", store.by)
	assert.True(t, p.Allowed())
}

// A dial reads the switch each time and allows nothing when it cannot read it.
func TestPrivateTargets_AFailedReadAllowsNothing(t *testing.T) {
	store := &privateStore{on: true, err: errors.New("database is locked")}
	assert.False(t, NewPrivateTargets(store, ownerIs("u-owner"), testDiscardLogger()).Allowed())
}

// An upgrade turns the switch on only for the relay that already posted to the private network: a destination, which
// reached public addresses alone before, still does. Once the Owner sets the switch, off then on, it covers both.
func TestPrivateTargets_AnUpgradeOpensItForTheRelayOnlyUntilTheOwnerSetsIt(t *testing.T) {
	hits := 0
	live := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	t.Cleanup(live.Close)
	store := &privateStore{on: true, byUpgrade: true}
	p := NewPrivateTargets(store, ownerIs("u-owner"), testDiscardLogger())
	relay := NewDeliveryClient(netguard.Outbound(p.Allowed))
	destination := NewDeliveryClient(netguard.Outbound(p.DestinationsAllowed))
	reaches := func(c *http.Client) bool {
		resp, err := c.Post(live.URL, "application/json", nil)
		if err != nil {
			require.ErrorIs(t, err, netguard.ErrRefused)
			return false
		}
		_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
		return true
	}

	view, err := p.View(identity.WithActor(context.Background(), identity.Actor{ID: "u-owner", Session: true}))
	require.NoError(t, err)
	assert.Equal(t, PrivateTargetsSetting{Enabled: true, ByUpgrade: true}, view)
	assert.True(t, reaches(relay), "the relay keeps reaching the receiver it reached before the upgrade")
	assert.False(t, reaches(destination), "a destination reaches no further than before the upgrade")

	owner := identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: "u-owner", Session: true}))
	_, err = p.Set(owner, false)
	require.NoError(t, err)
	assert.False(t, reaches(relay))
	assert.False(t, reaches(destination))
	got, err := p.Set(owner, true)
	require.NoError(t, err)
	assert.Equal(t, PrivateTargetsSetting{Enabled: true}, got)
	assert.True(t, reaches(relay))
	assert.True(t, reaches(destination), "the Owner's own choice covers destinations too")
	assert.Equal(t, 3, hits)
}
