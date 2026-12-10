package integrations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

type privateStore struct {
	on  bool
	err error
	by  string
}

func (s *privateStore) PrivateTargets(context.Context) (bool, error) { return s.on, s.err }
func (s *privateStore) SetPrivateTargets(_ context.Context, on bool, by string, _ time.Time) error {
	s.on, s.by = on, by
	return s.err
}

type ownerIs string

func (o ownerIs) IsInstanceOwner(_ context.Context, userID string) (bool, error) {
	return userID == string(o), nil
}

// Only the Owner reads or changes the switch, and changes it only from a browser session: a token, even the Owner's,
// is refused, since allowing posts into the server's own network is a person's decision.
func TestPrivateTargets_OnlyTheOwnerChangesItFromTheirBrowser(t *testing.T) {
	store := &privateStore{}
	p := NewPrivateTargets(store, ownerIs("u-owner"), testDiscardLogger())
	browser := identity.WithActor(context.Background(), identity.Actor{ID: "u-owner", Session: true})
	token := identity.WithActor(context.Background(), identity.Actor{ID: "u-owner"})
	member := identity.WithActor(context.Background(), identity.Actor{ID: "u-member"})

	_, err := p.Set(member, true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = p.View(member)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = p.Set(token, true)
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
