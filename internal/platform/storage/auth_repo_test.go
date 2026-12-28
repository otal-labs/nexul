package storage

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/still"
)

func newTestUser(id, providerID, login string) *auth.Identity {
	return &auth.Identity{
		UserID:         id,
		Provider:       auth.ProviderGitHub,
		ProviderUserID: providerID,
		Login:          login,
		Name:           "Name " + login,
		AvatarURL:      "https://avatar/" + login,
	}
}

func TestUsersRepo_UpsertUser_Create(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	u, created, err := s.Users.UpsertUser(context.Background(), newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, "oscar97", u.Login)
	assert.False(t, u.CreatedAt.IsZero())
}

func TestUsersRepo_CreateFirstUser_WritesAdmissionEventAtomically(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	u, err := s.Users.CreateFirstUser(ctx, newTestUser("u1", "42", "first"), eventbus.OutboxEvent{ID: "account-admitted", Topic: auth.TopicAccountAdmitted, Payload: map[string]string{"account_id": "u1"}})
	require.NoError(t, err)
	assert.Equal(t, "u1", u.ID)
	entries, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "account-admitted", entries[0].ID)
	_, err = s.Users.CreateFirstUser(ctx, newTestUser("u2", "43", "second"))
	assert.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestUsersRepo_UpsertUser_UpdatesProviderFieldsNotFlags(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, _, err := s.Users.UpsertUser(context.Background(), newTestUser("u1", "42", "old-login"))
	require.NoError(t, err)
	require.NoError(t, s.Users.MarkFirstLoginDone(context.Background(), "u1"))

	renamed := newTestUser("", "42", "new-login")
	renamed.Name = "Renamed"
	u, created, err := s.Users.UpsertUser(context.Background(), renamed)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, "new-login", u.Login)
	assert.Equal(t, "Renamed", u.Name)
	assert.True(t, u.FirstLoginDone, "re-login must not reset onboarding flag")

	byKey, err := s.Users.GetUserByProvider(context.Background(), auth.ProviderGitHub, "42")
	require.NoError(t, err)
	assert.Equal(t, "u1", byKey.ID, "provider key is stable across login renames")
}

func makeOwner(t *testing.T, s *Store, userID, workspaceID string) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), `INSERT OR IGNORE INTO workspaces (id, name, created_at, updated_at) VALUES (?, ?, 1, 1)`, workspaceID, workspaceID)
	require.NoError(t, err)
	_, err = s.db.ExecContext(t.Context(), `INSERT OR IGNORE INTO roles (id, workspace_id, name, is_owner_role, created_at, updated_at, permissions) VALUES (?, ?, 'Owner', 1, 1, 1, '[]')`, "owner-"+workspaceID, workspaceID)
	require.NoError(t, err)
	_, err = s.db.ExecContext(t.Context(), `INSERT INTO workspace_members (user_id, workspace_id, created_at) VALUES (?, ?, 1)`, userID, workspaceID)
	require.NoError(t, err)
	_, err = s.db.ExecContext(t.Context(), `INSERT INTO member_roles (user_id, workspace_id, role_id, created_at) VALUES (?, ?, ?, 1)`, userID, workspaceID, "owner-"+workspaceID)
	require.NoError(t, err)
}

func TestUsersRepo_ListActiveOwnerIDs(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	owners, err := s.Users.ListActiveOwnerIDs(ctx)
	require.NoError(t, err)
	assert.Empty(t, owners, "no owner before the owner wizard")

	for _, id := range []string{"u1", "u2", "u3"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(id, id, id))
		require.NoError(t, err)
	}
	makeOwner(t, s, "u1", "workspace-default")
	makeOwner(t, s, "u2", "ws-2")
	makeOwner(t, s, "u2", "workspace-default")
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u2", auth.AccountDisabled))

	owners, err = s.Users.ListActiveOwnerIDs(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"u1"}, owners, "a disabled Owner and a plain account are left out")
}

// The default workspace's Owner alone holds the instance (ADR 0151), so an Owner of another workspace is no stand-in.
func TestUsersRepo_SetAccountStatus_LastActiveInstanceOwner_IsRejectedAtomically(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"u1", "u2"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(id, id, id))
		require.NoError(t, err)
	}
	makeOwner(t, s, "u1", "workspace-default")
	makeOwner(t, s, "u2", "ws-2")

	for _, status := range []auth.AccountStatus{auth.AccountDisabled, auth.AccountRemoved} {
		require.ErrorIs(t, s.Users.SetAccountStatus(ctx, "u1", status), apperrs.ErrConflict, status)
		user, err := s.Users.GetUserByID(ctx, "u1")
		require.NoError(t, err)
		assert.Equal(t, auth.AccountActive, user.AccountStatus)
	}
	got, err := CheckInvariants(ctx, s.db, false)
	require.NoError(t, err)
	assert.Empty(t, got)

	_, err = s.db.ExecContext(ctx, `UPDATE users SET account_status = 'disabled' WHERE id = 'u1'`)
	require.NoError(t, err)
	got, err = CheckInvariants(ctx, s.db, false)
	require.NoError(t, err)
	names := make([]string, 0, len(got))
	for _, v := range got {
		names = append(names, v.Name)
	}
	assert.Contains(t, names, "instance_has_owner", "a workspace of its own does not make u2 the instance's Owner")
}

func TestUsersRepo_SetAccountStatus_AllowsChangingWhenAnotherInstanceOwnerIsActive(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"u1", "u2"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(id, id, id))
		require.NoError(t, err)
		makeOwner(t, s, id, "workspace-default")
	}
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u1", auth.AccountDisabled))
	owners, err := s.Users.ListActiveOwnerIDs(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"u2"}, owners)
}

func TestUsersRepo_SetAccountStatus_RemovedCleansAccessAndWritesEvent(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "1", "owner"))
	require.NoError(t, err)
	_, _, err = s.Users.UpsertUser(ctx, newTestUser("u2", "2", "member"))
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO workspaces (id, name, created_at, updated_at) VALUES ('ws-remove', 'Remove', 1, 1);
INSERT INTO roles (id, workspace_id, name, is_owner_role, created_at, updated_at, permissions) VALUES ('role-remove', 'ws-remove', 'Member', 0, 1, 1, '[]');
INSERT INTO workspace_members (user_id, workspace_id, created_at) VALUES ('u2', 'ws-remove', 1);
INSERT INTO member_roles (user_id, workspace_id, role_id, created_at) VALUES ('u2', 'ws-remove', 'role-remove', 1)`)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at) VALUES ('workspace', 'ws-remove', 'person', 'u2', '[]', '[]', 1, 1)`)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at) VALUES ('pat-remove', 'u2', 'x', 'hash-remove', 'dep_x', 1)`)
	require.NoError(t, err)
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u2", auth.AccountRemoved, eventbus.OutboxEvent{ID: "account-remove", Topic: auth.TopicAccountRemoved, Payload: map[string]string{"account_id": "u2"}}))
	var n int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspace_members WHERE user_id = 'u2'`).Scan(&n))
	assert.Zero(t, n)
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM member_roles WHERE user_id = 'u2'`).Scan(&n))
	assert.Zero(t, n, "their roles go with their memberships")
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM permission_overwrites WHERE user_id = 'u2'`).Scan(&n))
	assert.Zero(t, n)
	var revoked sql.NullInt64
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT revoked_at FROM personal_access_tokens WHERE id = 'pat-remove'`).Scan(&revoked))
	assert.True(t, revoked.Valid)
	user, err := s.Users.GetUserByID(ctx, "u2")
	require.NoError(t, err)
	assert.Equal(t, auth.AccountRemoved, user.AccountStatus)
	entries, err := s.Outbox.Unpublished(ctx, 20)
	require.NoError(t, err)
	var found bool
	for _, entry := range entries {
		if entry.ID == "account-remove" {
			found = true
		}
	}
	assert.True(t, found)
}

// A direct message keeps both its people, as when someone is removed from one workspace.
func TestUsersRepo_SetAccountStatus_RemovedLeavesNoPrivateChannelSeatToComeBackTo(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"u1", "u2"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(id, id, id))
		require.NoError(t, err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('acme', 'Acme', 'acme', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, private, created_by, created_at, updated_at) VALUES
    ('private', 'workspace-default', 'channel', 'salaries', 1, 'u1', 1, 1), ('voice', 'acme', 'voice_channel', 'board', 1, 'u1', 1, 1), ('dm', 'acme', 'dm', '', 0, 'u1', 1, 1);
INSERT INTO conversation_participants (conversation_id, user_id, created_at)
SELECT c.id, u.id, 1 FROM conversations c, users u WHERE c.id IN ('private', 'voice', 'dm') AND u.id IN ('u1', 'u2')`)
	require.NoError(t, err)

	require.NoError(t, s.Users.SetAccountStatus(ctx, "u2", auth.AccountRemoved))
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u2", auth.AccountActive))

	assert.Equal(t, []string{"dm u1", "dm u2", "private u1", "voice u1"},
		upgradeColumn(t, s.db, `SELECT conversation_id || ' ' || user_id FROM conversation_participants WHERE conversation_id IN ('private', 'voice', 'dm') ORDER BY 1`))
}

// Restoring a removed account restores none of the access its removal took: its browser sessions, connect codes and
// calendar feed end with the removal, so the person signs in again.
func TestUsersRepo_SetAccountStatus_RemovedEndsSessionsARestoreCannotRevive(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u2", "2", "member"))
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO sessions (id, user_id, token_hash, client, created_at, last_active_at, expires_at)
VALUES ('ses-laptop', 'u2', 'hash-laptop', 'browser', 1, 1, 4102444800);
INSERT INTO connect_codes (code_hash, user_id, created_at, expires_at) VALUES ('code-phone', 'u2', 1, 4102444800);
INSERT INTO calendar_feeds (user_id, secret_hash, created_at) VALUES ('u2', 'feed-secret', 1)`)
	require.NoError(t, err)
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u2", auth.AccountRemoved))
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u2", auth.AccountActive))
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM sessions WHERE user_id = 'u2'`), "a restored account signs in afresh")
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM connect_codes WHERE user_id = 'u2'`), "a code to connect a phone ends too")
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM calendar_feeds WHERE user_id = 'u2'`), "the calendar feed's secret link ends too")
}

func TestUsersRepo_SetProfileOverride_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)

	name := "Oscar"
	avatar := "data:image/png;base64,aGVsbG8="
	require.NoError(t, s.Users.SetProfileOverride(ctx, "u1", &name, &avatar))

	u, err := s.Users.GetUserByID(ctx, "u1")
	require.NoError(t, err)
	require.NotNil(t, u.DisplayName)
	require.NotNil(t, u.AvatarOverrideURL)
	assert.Equal(t, name, *u.DisplayName)
	assert.Equal(t, still.PersonLink("u1", avatar), *u.AvatarOverrideURL, "a person is read with their picture's link")
	stored, err := s.Users.GetUserPicture(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, avatar, stored)
	// Provider-sourced columns are untouched by the override.
	assert.Equal(t, "oscar97", u.Login)
	assert.Equal(t, "Name oscar97", u.Name)
}

func TestUsersRepo_SetProfileOverride_ClearsWithNil(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)
	name := "Oscar"
	require.NoError(t, s.Users.SetProfileOverride(ctx, "u1", &name, nil))

	require.NoError(t, s.Users.SetProfileOverride(ctx, "u1", nil, nil))
	u, err := s.Users.GetUserByID(ctx, "u1")
	require.NoError(t, err)
	assert.Nil(t, u.DisplayName)
	assert.Nil(t, u.AvatarOverrideURL)
}

func TestUsersRepo_SetProfileOverride_MissingUser(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	name := "Oscar"
	err := s.Users.SetProfileOverride(context.Background(), "ghost", &name, nil)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestUsersRepo_UpsertUser_NeverTouchesProfileOverride is the important
// regression test for the optional manual profile override: a manual
// override must survive every future GitHub sign-in without any change to
// the sync logic, because UpsertUser's INSERT/UPDATE never reference
// display_name/avatar_override_url.
func TestUsersRepo_UpsertUser_NeverTouchesProfileOverride(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u1", "42", "oscar97"))
	require.NoError(t, err)

	name := "Manual Name"
	avatar := "data:image/png;base64,aGVsbG8="
	require.NoError(t, s.Users.SetProfileOverride(ctx, "u1", &name, &avatar))

	// Simulate a re-login: UpsertUser is called again with fresh
	// provider-sourced data, exactly like Service.Login does.
	relogin := newTestUser("", "42", "oscar97")
	relogin.Name = "Renamed On GitHub"
	relogin.AvatarURL = "https://avatar/renamed"
	u, created, err := s.Users.UpsertUser(ctx, relogin)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, "Renamed On GitHub", u.Name, "provider-sourced name still syncs")

	require.NotNil(t, u.DisplayName, "manual override must survive a re-login")
	require.NotNil(t, u.AvatarOverrideURL, "manual override must survive a re-login")
	assert.Equal(t, name, *u.DisplayName)
	assert.Equal(t, still.PersonLink("u1", avatar), *u.AvatarOverrideURL, "a person is read with their picture's link")
	stored, err := s.Users.GetUserPicture(ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, avatar, stored)
}

func TestAllowlistRepo_Add_Remove_Contains_List(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	require.NoError(t, s.Allowlist.Add(ctx, "alice"))
	require.NoError(t, s.Allowlist.Add(ctx, "bob"))

	t.Run("duplicate add conflicts", func(t *testing.T) {
		err := s.Allowlist.Add(ctx, "alice")
		require.ErrorIs(t, err, apperrs.ErrConflict)
	})

	t.Run("contains", func(t *testing.T) {
		ok, err := s.Allowlist.Contains(ctx, "alice")
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = s.Allowlist.Contains(ctx, "nobody")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("list sorted", func(t *testing.T) {
		got, err := s.Allowlist.List(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{"alice", "bob"}, got)
	})

	t.Run("remove", func(t *testing.T) {
		require.NoError(t, s.Allowlist.Remove(ctx, "alice"))
		ok, err := s.Allowlist.Contains(ctx, "alice")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("remove absent member", func(t *testing.T) {
		err := s.Allowlist.Remove(ctx, "ghost")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestSettingsRepo_Get_Defaults(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	st, err := s.Settings.Get(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "", st.InstanceURL)
	assert.Equal(t, 1, st.SettingsVersion)
}

func TestSettingsRepo_Set_BumpsVersion(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	st, err := s.Settings.Set(ctx, "https://deploy.example.com")
	require.NoError(t, err)
	assert.Equal(t, "https://deploy.example.com", st.InstanceURL)
	assert.Equal(t, 2, st.SettingsVersion)

	got, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "https://deploy.example.com", got.InstanceURL)
	assert.Equal(t, 2, got.SettingsVersion)

	st, err = s.Settings.Set(ctx, "https://new.example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, st.SettingsVersion)
}

// TestSettingsRepo_SetProviderOAuth_RoundTrip proves the GitHub OAuth App
// client ID/secret (T1) round-trip through SetProviderOAuth/Get, that the
// secret is genuinely encrypted at rest (not merely round-tripped), and that
// SetProviderOAuth does not disturb the instance URL / settings version.
func TestSettingsRepo_SetProviderOAuth_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	before, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	assert.False(t, before.Configured())
	assert.Equal(t, "", before.GitHubOAuthClientID)
	assert.Equal(t, "", before.GitHubOAuthClientSecret)

	_, err = s.Settings.Set(ctx, "https://deploy.example.com")
	require.NoError(t, err)

	const clientID = "Iv1.client-id-123"
	const clientSecret = "super-secret-value"

	st, err := s.Settings.SetProviderOAuth(ctx, auth.ProviderGitHub, clientID, clientSecret)
	require.NoError(t, err)
	assert.Equal(t, clientID, st.GitHubOAuthClientID)
	assert.Equal(t, clientSecret, st.GitHubOAuthClientSecret)
	assert.True(t, st.Configured())
	assert.Equal(t, "https://deploy.example.com", st.InstanceURL, "instance url untouched")

	got, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, clientID, got.GitHubOAuthClientID)
	assert.Equal(t, clientSecret, got.GitHubOAuthClientSecret)
	assert.True(t, got.Configured())

	// Verify the secret is genuinely encrypted at rest: the raw column must
	// not contain the plaintext.
	var rawSecret string
	require.NoError(t, s.db.QueryRowContext(ctx,
		`SELECT github_oauth_client_secret FROM instance_settings WHERE id = 1`).Scan(&rawSecret))
	assert.NotEqual(t, clientSecret, rawSecret, "secret must not be stored as plaintext")
	assert.NotEmpty(t, rawSecret)
}

// TestSettingsRepo_SetGoogleOAuth_RoundTrip mirrors the GitHub case for the
// optional second provider (ADR 0040): encrypted at rest, independent of the GitHub
// columns, and clearable back to "not offered".
func TestSettingsRepo_SetGoogleOAuth_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Settings.SetProviderOAuth(ctx, auth.ProviderGitHub, "gh-id", "gh-secret")
	require.NoError(t, err)

	st, err := s.Settings.SetProviderOAuth(ctx, auth.ProviderGoogle, "g-id", "g-secret")
	require.NoError(t, err)
	assert.True(t, st.ProviderConfigured(auth.ProviderGoogle))
	assert.Equal(t, "gh-id", st.GitHubOAuthClientID, "github columns untouched")
	assert.Equal(t, "gh-secret", st.GitHubOAuthClientSecret)

	got, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "g-id", got.GoogleOAuthClientID)
	assert.Equal(t, "g-secret", got.GoogleOAuthClientSecret)

	var rawSecret string
	require.NoError(t, s.db.QueryRowContext(ctx,
		`SELECT google_oauth_client_secret FROM instance_settings WHERE id = 1`).Scan(&rawSecret))
	assert.NotEqual(t, "g-secret", rawSecret, "secret must not be stored as plaintext")

	_, err = s.Settings.SetProviderOAuth(ctx, auth.ProviderGoogle, "", "")
	require.NoError(t, err)
	got, err = s.Settings.Get(ctx)
	require.NoError(t, err)
	assert.False(t, got.ProviderConfigured(auth.ProviderGoogle))
	assert.True(t, got.Configured(), "clearing google leaves github alone")
}

func TestSettingsRepo_SetProviderOAuth_Discord(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.Settings.SetProviderOAuth(ctx, auth.ProviderDev, "x", "y")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "a dev login has no credentials to store")

	st, err := s.Settings.SetProviderOAuth(ctx, auth.ProviderDiscord, "d-id", "d-secret")
	require.NoError(t, err)
	assert.True(t, st.ProviderConfigured(auth.ProviderDiscord))
	assert.False(t, st.ProviderConfigured(auth.ProviderGoogle))

	got, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "d-secret", got.DiscordOAuthClientSecret)
	var raw string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT discord_oauth_client_secret FROM instance_settings WHERE id = 1`).Scan(&raw))
	assert.NotEqual(t, "d-secret", raw)
}
