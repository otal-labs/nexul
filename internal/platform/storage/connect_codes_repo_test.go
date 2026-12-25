package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestConnectCodesRepo(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		setup   func(t *testing.T, s *Store)
		hash    string
		at      time.Time
		want    string
		wantSSO bool
		wantErr error
	}{
		{"unknown hash is not found", func(*testing.T, *Store) {}, "h1", now, "", false, apperrs.ErrNotFound},
		{"stored hash names its user before expiry", func(t *testing.T, s *Store) {
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", false, now, now.Add(2*time.Minute)))
		}, "h1", now, "u1", false, nil},
		{"a code issued from a single sign-on session keeps its mark", func(t *testing.T, s *Store) {
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", true, now, now.Add(2*time.Minute)))
		}, "h1", now, "u1", true, nil},
		{"expired hash is not found", func(t *testing.T, s *Store) {
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", false, now, now.Add(2*time.Minute)))
		}, "h1", now.Add(2 * time.Minute), "", false, apperrs.ErrNotFound},
		{"a newer code replaces the user's earlier one", func(t *testing.T, s *Store) {
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", false, now, now.Add(2*time.Minute)))
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h2", "", false, now, now.Add(2*time.Minute)))
		}, "h1", now, "", false, apperrs.ErrNotFound},
		{"another user's code survives a replace", func(t *testing.T, s *Store) {
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u2", "h2", "", false, now, now.Add(2*time.Minute)))
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", false, now, now.Add(2*time.Minute)))
		}, "h2", now, "u2", false, nil},
		{"consuming is single use", func(t *testing.T, s *Store) {
			require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", false, now, now.Add(2*time.Minute)))
			_, _, err := s.ConnectCodes.ConsumeConnectCode(t.Context(), "h1", now)
			require.NoError(t, err)
		}, "h1", now, "", false, apperrs.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			_, _, err := s.Users.UpsertUser(t.Context(), newTestUser("u1", "42", "oscar97"))
			require.NoError(t, err)
			_, _, err = s.Users.UpsertUser(t.Context(), newTestUser("u2", "43", "other"))
			require.NoError(t, err)
			tt.setup(t, s)
			got, sso, err := s.ConnectCodes.ConsumeConnectCode(t.Context(), tt.hash, tt.at)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantSSO, sso)
		})
	}
}

// TestConnectCodesRepo_ACodeOfASessionSignedOutMeanwhile_IsNotStored: the request was let in before the sign-out and stores after.
func TestConnectCodesRepo_ACodeOfASessionSignedOutMeanwhile_IsNotStored(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	now := time.Now()
	mustCreateUser(t, s, "u1", "alice")
	for _, id := range []string{"laptop", "desk"} {
		require.NoError(t, s.Sessions.CreateSession(t.Context(), &auth.Session{ID: id, UserID: "u1", TokenHash: id, Client: auth.ClientBrowser, CreatedAt: now, LastActiveAt: now, ExpiresAt: now.Add(time.Hour)}))
	}
	require.NoError(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "of the desk", "desk", false, now, now.Add(time.Minute)))
	require.NoError(t, s.Sessions.DeleteSession(t.Context(), "laptop", "u1"))

	require.ErrorIs(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "of the laptop", "laptop", false, now, now.Add(time.Minute)), apperrs.ErrUnauthorized)

	_, _, err := s.ConnectCodes.ConsumeConnectCode(t.Context(), "of the laptop", now)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, _, err = s.ConnectCodes.ConsumeConnectCode(t.Context(), "of the desk", now)
	require.NoError(t, err, "the refused one replaced nothing")
}

func TestConnectCodesRepo_ErrorPaths(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	now := time.Now()
	err := s.ConnectCodes.ReplaceConnectCode(t.Context(), "nobody", "h1", "", false, now, now.Add(time.Minute))
	require.Error(t, err, "a code needs a user row")

	require.NoError(t, s.Close())
	require.Error(t, s.ConnectCodes.ReplaceConnectCode(t.Context(), "u1", "h1", "", false, now, now))
	_, _, err = s.ConnectCodes.ConsumeConnectCode(t.Context(), "h1", now)
	require.Error(t, err)
}
