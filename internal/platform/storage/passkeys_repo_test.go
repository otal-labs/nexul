package storage

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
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

// While single sign-on is the only way in, nothing takes the last passkey that still works from the instance Owners
// (ADR 0186); one made on an old domain is no way in. With another working one, each change goes through.
func TestSingleSignOnOnly_KeepsAWorkingInstanceOwnerPasskey(t *testing.T) {
	t.Parallel()
	losses := map[string]func(ctx context.Context, s *Store) error{
		"deleting it": func(ctx context.Context, s *Store) error { return s.Passkeys.DeletePasskey(ctx, "u-bob", "pk-bob") },
		"disabling its Owner": func(ctx context.Context, s *Store) error {
			return s.Users.SetAccountStatus(ctx, "u-bob", auth.AccountDisabled)
		},
		"removing its Owner": func(ctx context.Context, s *Store) error {
			return s.Users.SetAccountStatus(ctx, "u-bob", auth.AccountRemoved)
		},
		"moving its Owner's sign-in away": func(ctx context.Context, s *Store) error {
			return s.SSO.MoveSignIn(ctx, "u-bob", "u-alice", "u-dana")
		},
		"moving the instance to another domain": func(ctx context.Context, s *Store) error {
			_, err := s.Settings.Set(ctx, "https://nexul.example.org")
			return err
		},
	}
	for name, lose := range losses {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
			passkey := func(id, userID, domain string) {
				require.NoError(t, s.Passkeys.InsertPasskey(ctx, &auth.Passkey{ID: id, UserID: userID, RPID: domain, Credential: []byte(`{}`), CreatedAt: time.Unix(1, 0)}))
			}
			passkey("pk-bob", "u-bob", "nexul.example.com")
			passkey("pk-old", "u-dana", "old.example.com")
			require.NoError(t, s.SSO.Set(ctx, sso.Settings{IssuerURL: "https://login.example.com", ClientID: "c", Only: true}, eventbus.OutboxEvent{ID: "e-only", Topic: sso.TopicChanged, Payload: sso.ChangedEvent{}}))

			err = lose(ctx, s)
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.True(t, strings.HasPrefix(err.Error(), "conflict: single sign-on is the only way in"), "a person reads this: %s", err)
			kept, err := s.Passkeys.GetPasskey(ctx, "pk-bob")
			require.NoError(t, err)
			assert.Equal(t, "u-bob", kept.UserID)
			bob, err := s.Users.GetUserByID(ctx, "u-bob")
			require.NoError(t, err)
			assert.Equal(t, auth.AccountActive, bob.AccountStatus)

			passkey("pk-dana", "u-dana", "nexul.example.com")
			passkey("pk-next", "u-dana", "nexul.example.org")
			require.NoError(t, lose(ctx, s))
		})
	}
}
