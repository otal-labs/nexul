package storage

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

func TestPasskeysRepo_KeepsEachPersonsOwn(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, u := range [][3]string{{"u1", "42", "alice"}, {"u2", "43", "bob"}} {
		_, _, err := s.Users.UpsertUser(t.Context(), newTestUser(u[0], u[1], u[2]))
		require.NoError(t, err)
	}
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	p := &auth.Passkey{ID: "cred-1", UserID: "u1", Name: "Firefox on Linux", RPID: "nexul.example.com", Credential: []byte(`{"id":"x"}`), CreatedAt: at}
	added := eventbus.OutboxEvent{ID: "evt-1", Topic: auth.TopicPasskeyAdded, Payload: auth.PasskeyChangedEvent{UserID: "u1", PasskeyID: "cred-1"}}
	require.NoError(t, s.Passkeys.InsertPasskey(t.Context(), p, added))
	assert.ErrorIs(t, s.Passkeys.InsertPasskey(t.Context(), p), apperrs.ErrConflict, "a credential id is stored once")
	assert.Equal(t, []string{auth.TopicPasskeyAdded}, outboxTopicsOf(t, s))

	used := at.Add(time.Hour)
	require.NoError(t, s.Passkeys.UpdatePasskeyUse(t.Context(), "cred-1", []byte(`{"id":"y"}`), used))
	got, err := s.Passkeys.GetPasskey(t.Context(), "cred-1")
	require.NoError(t, err)
	assert.Equal(t, `{"id":"y"}`, string(got.Credential))
	require.NotNil(t, got.LastUsedAt)
	assert.True(t, used.Equal(*got.LastUsedAt))

	assert.ErrorIs(t, s.Passkeys.RenamePasskey(t.Context(), "u2", "cred-1", "Mine"), apperrs.ErrNotFound)
	assert.ErrorIs(t, s.Passkeys.DeletePasskey(t.Context(), "u2", "cred-1"), apperrs.ErrNotFound)
	require.NoError(t, s.Passkeys.RenamePasskey(t.Context(), "u1", "cred-1", "Work laptop"))
	listed, err := s.Passkeys.ListPasskeys(t.Context(), "u1")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "Work laptop", listed[0].Name)
	others, err := s.Passkeys.ListPasskeys(t.Context(), "u2")
	require.NoError(t, err)
	assert.Empty(t, others)

	require.NoError(t, s.Passkeys.DeletePasskey(t.Context(), "u1", "cred-1"))
	_, err = s.Passkeys.GetPasskey(t.Context(), "cred-1")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.ErrorIs(t, s.Passkeys.UpdatePasskeyUse(t.Context(), "cred-1", nil, used), apperrs.ErrNotFound)
}

// onlySSOFixture is an instance on nexul.example.com with two instance Owners who sign in through single sign-on, bob
// holding a passkey that works and dana one made on an old domain, and its saved OpenID Connect provider.
func onlySSOFixture(t *testing.T, only bool) *Store {
	t.Helper()
	s := newTestStore(t)
	ctx := t.Context()
	seedDefaultRoles(t, s)
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-alice", "gh-alice", "alice"))
	require.NoError(t, err)
	for _, owner := range []string{"bob", "dana"} {
		require.NoError(t, s.SSO.Create(ctx, "u-"+owner, sso.Identity{Provider: sso.ProtocolOIDC, Key: "iss#" + owner, Email: owner + "@example.com"}, "role-owner", time.Unix(1, 0)))
	}
	_, err = s.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	addPasskey(t, s, "pk-bob", "u-bob", "nexul.example.com")
	addPasskey(t, s, "pk-old", "u-dana", "old.example.com")
	require.NoError(t, s.SSO.Set(ctx, sso.Settings{IssuerURL: "https://login.example.com", ClientID: "c", ClientSecret: "s", DisplayName: "Acme", JoinRoleID: "role-member", Only: only}))
	return s
}

func addPasskey(t *testing.T, s *Store, id, userID, domain string) {
	t.Helper()
	require.NoError(t, s.Passkeys.InsertPasskey(t.Context(), &auth.Passkey{ID: id, UserID: userID, RPID: domain, Credential: []byte(`{}`), CreatedAt: time.Unix(1, 0)}))
}

// ownerPasskey makes userID an instance Owner with a passkey that works, which turning single sign-on only on needs.
func ownerPasskey(t *testing.T, s *Store, userID string) {
	t.Helper()
	_, _, err := s.Users.UpsertUser(t.Context(), newTestUser(userID, "gh-"+userID, userID))
	require.NoError(t, err)
	makeOwner(t, s, userID, "workspace-default")
	_, err = s.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	addPasskey(t, s, "pk-"+userID, userID, "nexul.example.com")
}

func switchOff(t *testing.T, s *Store) {
	t.Helper()
	st, err := s.SSO.Get(t.Context())
	require.NoError(t, err)
	st.Only = false
	require.NoError(t, s.SSO.Set(t.Context(), st))
}

// While single sign-on is the only way in, nothing takes the last passkey that still works from the instance Owners
// (ADR 0186); one made on an old domain is no way in. What each refusal says to do lets the change through.
func TestSingleSignOnOnly_KeepsAWorkingInstanceOwnerPasskey(t *testing.T) {
	t.Parallel()
	danaAddsOne := func(t *testing.T, s *Store) { addPasskey(t, s, "pk-dana", "u-dana", "nexul.example.com") }
	for name, tt := range map[string]struct {
		lose   func(ctx context.Context, s *Store) error
		wayOut string
		take   func(t *testing.T, s *Store)
	}{
		"deleting it": {func(ctx context.Context, s *Store) error { return s.Passkeys.DeletePasskey(ctx, "u-bob", "pk-bob") }, "add another one, or", danaAddsOne},
		"disabling its Owner": {func(ctx context.Context, s *Store) error {
			return s.Users.SetAccountStatus(ctx, "u-bob", auth.AccountDisabled)
		}, "another instance Owner needs one, or", danaAddsOne},
		"removing its Owner": {func(ctx context.Context, s *Store) error {
			return s.Users.SetAccountStatus(ctx, "u-bob", auth.AccountRemoved)
		}, "another instance Owner needs one, or", danaAddsOne},
		"moving its Owner's sign-in away": {func(ctx context.Context, s *Store) error {
			return s.SSO.MoveSignIn(ctx, "u-bob", "u-alice", "u-dana")
		}, "another instance Owner needs one, or", danaAddsOne},
		"moving the instance to another domain": {func(ctx context.Context, s *Store) error {
			_, err := s.Settings.Set(ctx, "https://nexul.example.org")
			return err
		}, "that works; turn off Only single sign-on first", switchOff},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := onlySSOFixture(t, true)
			ctx := t.Context()

			err := tt.lose(ctx, s)
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.True(t, strings.HasPrefix(err.Error(), "conflict: single sign-on is the only way in"), "a person reads this: %s", err)
			assert.Contains(t, err.Error(), tt.wayOut)
			_, err = s.Passkeys.GetPasskey(ctx, "pk-bob")
			require.NoError(t, err)
			bob, err := s.Users.GetUserByID(ctx, "u-bob")
			require.NoError(t, err)
			assert.Equal(t, auth.AccountActive, bob.AccountStatus)

			tt.take(t, s)
			require.NoError(t, tt.lose(ctx, s))
		})
	}
}

// Each write that can store the switch as on asks for a working passkey itself: the use-case asked before it, and a save
// made from an older read of the settings carries the switch back on.
func TestSingleSignOnOnly_AWriteThatTurnsItOn_NeedsAWorkingInstanceOwnerPasskey(t *testing.T) {
	t.Parallel()
	oidc := sso.Settings{IssuerURL: "https://login.example.com", ClientID: "c", ClientSecret: "s", DisplayName: "Acme Login", JoinRoleID: "role-member", Only: true}
	saml := sso.SAMLSettings{DisplayName: "Acme Login", JoinRoleID: "role-member", Only: true}
	keep := []string{"u-bob", "u-dana"}
	for name, turnOn := range map[string]func(ctx context.Context, s *Store) error{
		"OpenID Connect, turned on":    func(ctx context.Context, s *Store) error { return s.SSO.TurnOnOnly(ctx, oidc, keep) },
		"OpenID Connect, a stale save": func(ctx context.Context, s *Store) error { return s.SSO.Set(ctx, oidc) },
		"SAML, turned on":              func(ctx context.Context, s *Store) error { return s.SSO.TurnOnSAMLOnly(ctx, saml, keep) },
		"SAML, a stale save":           func(ctx context.Context, s *Store) error { return s.SSO.SetSAML(ctx, saml) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := onlySSOFixture(t, false)
			ctx := t.Context()
			require.NoError(t, s.Passkeys.DeletePasskey(ctx, "u-bob", "pk-bob"))

			require.ErrorIs(t, turnOn(ctx, s), apperrs.ErrConflict)
			on, err := s.SSO.q.CountSingleSignOnOnly(ctx)
			require.NoError(t, err)
			assert.Zero(t, on, "the switch stays off")

			addPasskey(t, s, "pk-new", "u-bob", "nexul.example.com")
			require.NoError(t, turnOn(ctx, s))
			_, err = s.db.ExecContext(ctx, `DELETE FROM user_passkeys`)
			require.NoError(t, err)
			require.NoError(t, turnOn(ctx, s), "a save of settings already on is not held back")
		})
	}
}

type licenseOn bool

func (l licenseOn) Enabled(context.Context, license.Feature) bool          { return bool(l) }
func (l licenseOn) Unlocks(context.Context, license.Feature) (bool, error) { return bool(l), nil }

type openGate struct{}

func (openGate) RequireAnywhere(context.Context, permissions.Action) error { return nil }

func onlySSOService(s *Store, licensed bool, owners func(context.Context) error) *sso.Service {
	return sso.NewService(sso.Config{
		Repo: s.SSO, SAML: s.SSO, Accounts: s.SSO, Licenses: licenseOn(licensed), Gate: openGate{}, Secret: []byte("secret"),
		InstanceURL:     func(context.Context) (string, error) { return "https://nexul.example.com", nil },
		OwnerHasPasskey: func(context.Context) (bool, error) { return true, nil },
		InstanceOwners:  func(ctx context.Context) ([]string, error) { return []string{"u-bob"}, owners(ctx) },
	})
}

// The last passkey goes after the use-case checked for one and before it saves, so the save is refused.
func TestSingleSignOnOnly_ThePasskeyGoesWhileItIsTurnedOn_StaysOff(t *testing.T) {
	t.Parallel()
	s := onlySSOFixture(t, false)
	on := true
	svc := onlySSOService(s, true, func(ctx context.Context) error { return s.Passkeys.DeletePasskey(ctx, "u-bob", "pk-bob") })

	_, err := svc.Update(identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: "u-bob", Session: true})), sso.Patch{Only: &on})

	require.ErrorIs(t, err, apperrs.ErrConflict)
	st, err := s.SSO.Get(t.Context())
	require.NoError(t, err)
	assert.False(t, st.Only)
}

// With the license lapsed the stored switch still holds the last passkey, and turning it off, as the refusal says to,
// works.
func TestSingleSignOnOnly_LicenseLapsed_TheSwitchStillTurnsOff(t *testing.T) {
	t.Parallel()
	s := onlySSOFixture(t, true)
	ctx, off := t.Context(), false
	svc := onlySSOService(s, false, func(context.Context) error { return nil })
	only, err := svc.OnlySSO(ctx)
	require.NoError(t, err)
	require.False(t, only)
	require.ErrorContains(t, s.Passkeys.DeletePasskey(ctx, "u-bob", "pk-bob"), "turn off Only single sign-on first")

	_, err = svc.Update(identitytest.OwnDevice(identity.WithActor(ctx, identity.Actor{ID: "u-bob", Session: true})), sso.Patch{Only: &off})
	require.NoError(t, err)

	require.NoError(t, s.Passkeys.DeletePasskey(ctx, "u-bob", "pk-bob"))
	st, err := s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "https://login.example.com", st.IssuerURL, "the provider's setup stays")
}
