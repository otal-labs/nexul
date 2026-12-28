package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

func seedDefaultRoles(t *testing.T, s *Store) {
	t.Helper()
	now := time.Now().UTC()
	for _, r := range []*roles.Role{
		{ID: "role-owner", WorkspaceID: tenancy.DefaultWorkspaceID, Name: "Owner", IsOwnerRole: true, CreatedAt: now, UpdatedAt: now},
		{ID: "role-member", WorkspaceID: tenancy.DefaultWorkspaceID, Name: "Member", Permissions: permissions.SetOf(permissions.DocsRead), CreatedAt: now, UpdatedAt: now},
	} {
		require.NoError(t, s.Roles.Create(t.Context(), r))
	}
}

func TestSSORepo_Settings_AreSealedAtRestAndRoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	got, err := s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, sso.Settings{}, got, "a fresh instance has no provider")

	want := sso.Settings{
		IssuerURL: "https://login.example.com", ClientID: "client-1", ClientSecret: "op://vault/item/field", DisplayName: "Acme SSO",
		JoinRoleID: "role-member", Only: true, UpdatedBy: "u-1", UpdatedAt: time.Unix(1_000, 0).UTC(),
	}
	evt := eventbus.OutboxEvent{ID: "e1", Topic: sso.TopicChanged, Payload: sso.ChangedEvent{}}
	ownerPasskey(t, s, "owner")
	require.NoError(t, s.SSO.Set(ctx, want, evt))

	got, err = s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	var raw string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT client_secret FROM sso_settings`).Scan(&raw))
	assert.NotContains(t, raw, "vault", "the database holds the secret sealed, so a copied file carries none")

	want.DisplayName = "Acme"
	want.Only = false
	require.NoError(t, s.SSO.Set(ctx, want))
	got, err = s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, got, "a second save replaces the one row")

	require.NoError(t, s.SSO.Delete(ctx, eventbus.OutboxEvent{ID: "e2", Topic: sso.TopicChanged, Payload: sso.ChangedEvent{Removed: true}}))
	got, err = s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, sso.Settings{}, got)
	pending, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	assert.Len(t, pending, 2)
}

func TestSSORepo_TurnOnOnly_EndsEverySessionOutsideSSOButTheKeptUsers(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	for _, u := range []string{"owner", "alice", "bob"} {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(u, "gh-"+u, u))
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	for _, ses := range []auth.Session{
		{ID: "owner-github", UserID: "owner"},
		{ID: "alice-sso", UserID: "alice", SSO: true},
		{ID: "alice-github", UserID: "alice"},
		{ID: "bob-phone", UserID: "bob", Client: auth.ClientPhone},
	} {
		ses.TokenHash, ses.CreatedAt, ses.LastActiveAt, ses.ExpiresAt = ses.ID, now, now, now.Add(time.Hour)
		if ses.Client == "" {
			ses.Client = auth.ClientBrowser
		}
		require.NoError(t, s.Sessions.CreateSession(ctx, &ses))
	}
	st := sso.Settings{IssuerURL: "https://login.example.com", ClientID: "c", ClientSecret: "s", DisplayName: "Acme", JoinRoleID: "r", Only: true}
	ownerPasskey(t, s, "owner")

	require.NoError(t, s.SSO.TurnOnOnly(ctx, st, []string{"owner"}, eventbus.OutboxEvent{ID: "e1", Topic: sso.TopicChanged, Payload: sso.ChangedEvent{Only: true}}))

	got, err := s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.True(t, got.Only)
	left := map[string][]string{}
	for _, u := range []string{"owner", "alice", "bob"} {
		sessions, err := s.Sessions.ListSessionsByUser(ctx, u)
		require.NoError(t, err)
		for _, ses := range sessions {
			left[u] = append(left[u], ses.ID)
		}
	}
	assert.Equal(t, map[string][]string{"owner": {"owner-github"}, "alice": {"alice-sso"}}, left)
	pending, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	revoked := []string{}
	for _, e := range pending {
		if e.Topic == auth.TopicSessionRevoked {
			revoked = append(revoked, string(e.Payload))
		}
	}
	require.Len(t, revoked, 2, "one session.revoked per ended session, beside the settings change")
	assert.Contains(t, revoked[0]+revoked[1], `"session_id":"alice-github"`)
	assert.Contains(t, revoked[0]+revoked[1], `"session_id":"bob-phone"`)
}

func TestSSORepo_Create_AdmitsLikeAnInvitationDoes(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedDefaultRoles(t, s)
	id := sso.Identity{Provider: sso.ProtocolOIDC, Key: "https://login.example.com#sub-1", Email: "alice@example.com", Name: "Alice", AvatarURL: "https://example.com/a.png"}

	require.NoError(t, s.SSO.Create(ctx, "u-alice", id, "role-member", time.Unix(500, 0)))

	acct, err := s.SSO.BySubject(ctx, sso.ProtocolOIDC, id.Key)
	require.NoError(t, err)
	assert.Equal(t, sso.Account{UserID: "u-alice", Status: "active"}, acct)
	user, err := s.Users.GetUserByID(ctx, "u-alice")
	require.NoError(t, err)
	assert.Equal(t, "alice@example.com", user.Login)
	member, err := s.WorkspaceMembers.Member(ctx, tenancy.DefaultWorkspaceID, "u-alice")
	require.NoError(t, err)
	assert.Equal(t, []string{"role-member"}, member.RoleIDs)
	var topics []string
	pending, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	for _, e := range pending {
		topics = append(topics, e.Topic)
	}
	assert.ElementsMatch(t, []string{auth.TopicAccountAdmitted, tenancy.TopicWorkspaceMemberAdded}, topics)
}

func TestSSORepo_Create_ASecondSignInOfTheSameSubject_LeavesNoHalfMadeAccount(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedDefaultRoles(t, s)
	id := sso.Identity{Provider: sso.ProtocolOIDC, Key: "https://login.example.com#sub-1", Email: "alice@example.com"}
	require.NoError(t, s.SSO.Create(ctx, "u-1", id, "role-member", time.Unix(500, 0)))

	err := s.SSO.Create(ctx, "u-2", id, "role-member", time.Unix(600, 0))

	require.ErrorIs(t, err, apperrs.ErrConflict, "two sign-ins racing to make the same person leave one account")
	_, err = s.Users.GetUserByID(ctx, "u-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestSSORepo_ByEmail_MatchesAVerifiedEmailSignInOnly(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	for _, u := range []*auth.Identity{
		{UserID: "u-google", Provider: auth.ProviderGoogle, ProviderUserID: "g1", Login: "Alice@Example.com"},
		{UserID: "u-discord", Provider: auth.ProviderDiscord, ProviderUserID: "d1", Login: "bob@example.com"},
		{UserID: "u-github", Provider: auth.ProviderGitHub, ProviderUserID: "gh1", Login: "carol@example.com"},
	} {
		_, _, err := s.Users.UpsertUser(ctx, u)
		require.NoError(t, err)
	}
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u-discord", auth.AccountDisabled))

	for email, want := range map[string]sso.Account{
		"alice@example.com": {UserID: "u-google", Status: "active"},
		"ALICE@EXAMPLE.COM": {UserID: "u-google", Status: "active"},
		"bob@example.com":   {UserID: "u-discord", Status: "disabled"},
	} {
		got, err := s.SSO.ByEmail(ctx, email)
		require.NoError(t, err, email)
		assert.Equal(t, want, got, email)
	}
	_, err := s.SSO.ByEmail(ctx, "carol@example.com")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a GitHub login is a handle someone chose, not an email the provider verified")
	_, err = s.SSO.ByEmail(ctx, "nobody@example.com")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestSSORepo_Link_LetsTheAccountSignInThroughTheProvider(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-google", Provider: auth.ProviderGoogle, ProviderUserID: "g1", Login: "alice@example.com"})
	require.NoError(t, err)
	id := sso.Identity{Provider: sso.ProtocolOIDC, Key: "https://login.example.com#sub-1", Email: "alice@example.com", Name: "Alice"}

	require.NoError(t, s.SSO.Link(ctx, "u-google", id))

	acct, err := s.SSO.BySubject(ctx, sso.ProtocolOIDC, id.Key)
	require.NoError(t, err)
	assert.Equal(t, "u-google", acct.UserID)
	identities, err := s.Users.ListIdentities(ctx, "u-google")
	require.NoError(t, err)
	assert.Len(t, identities, 2, "the Google sign-in stays")
	_, _, err = s.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-other", Provider: auth.ProviderGoogle, ProviderUserID: "g2", Login: "bob@example.com"})
	require.NoError(t, err)
	require.ErrorIs(t, s.SSO.Link(ctx, "u-other", id), apperrs.ErrConflict, "a subject belongs to one account")
}

func TestSSORepo_CanJoinAs_IsARoleOfTheDefaultWorkspaceThatIsNotItsOwner(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedDefaultRoles(t, s)
	require.NoError(t, s.Workspaces.Create(ctx, newTestWorkspace("ws-2", "Other")))
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-elsewhere", WorkspaceID: "ws-2", Name: "Member", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}))

	for roleID, want := range map[string]bool{"role-member": true, "role-owner": false, "role-elsewhere": false, "role-gone": false} {
		got, err := s.SSO.CanJoinAs(ctx, roleID)
		require.NoError(t, err)
		assert.Equal(t, want, got, roleID)
	}
}

func seedSSOSessions(t *testing.T, s *Store) {
	t.Helper()
	for _, u := range []string{"alice", "bob"} {
		_, _, err := s.Users.UpsertUser(t.Context(), newTestUser(u, "gh-"+u, u))
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	for _, ses := range []auth.Session{
		{ID: "alice-sso-browser", UserID: "alice", SSO: true},
		{ID: "alice-sso-phone", UserID: "alice", SSO: true, Client: auth.ClientPhone},
		{ID: "alice-github", UserID: "alice"},
		{ID: "bob-sso", UserID: "bob", SSO: true},
	} {
		ses.TokenHash, ses.CreatedAt, ses.LastActiveAt, ses.ExpiresAt = ses.ID, now, now, now.Add(time.Hour)
		if ses.Client == "" {
			ses.Client = auth.ClientBrowser
		}
		require.NoError(t, s.Sessions.CreateSession(t.Context(), &ses))
	}
}

func TestSSORepo_Grants_AreSealedAtRestAndRoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "alice", "rt-secret-1", time.Unix(100, 0)))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "alice", "rt-secret-2", time.Unix(200, 0)))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "bob", "rt-bob", time.Unix(300, 0)))

	var raw string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT CAST(refresh_token AS TEXT) FROM sso_grants WHERE user_id = 'alice'`).Scan(&raw))
	assert.NotContains(t, raw, "rt-secret", "the database holds the token sealed")

	got, err := s.SSO.StaleGrants(ctx, time.Unix(250, 0), 50)
	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "alice", RefreshToken: "rt-secret-2"}}, got, "the latest sign-in wins, and a recent check is not stale")

	got, err = s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 1)
	require.NoError(t, err)
	assert.Len(t, got, 1, "the batch is capped")
}

func TestSSORepo_ConfirmGrant_BumpsTheCheckAndRotatesOnlyWhenAskedTo(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "alice", "rt-1", time.Unix(100, 0)))

	require.NoError(t, s.SSO.ConfirmGrant(ctx, "alice", "", time.Unix(200, 0)))
	got, err := s.SSO.StaleGrants(ctx, time.Unix(300, 0), 50)
	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "alice", RefreshToken: "rt-1"}}, got)
	stale, err := s.SSO.StaleGrants(ctx, time.Unix(200, 0), 50)
	require.NoError(t, err)
	assert.Empty(t, stale, "checked_at moved to 200")

	require.NoError(t, s.SSO.ConfirmGrant(ctx, "alice", "rt-2", time.Unix(250, 0)))
	got, err = s.SSO.StaleGrants(ctx, time.Unix(300, 0), 50)
	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "alice", RefreshToken: "rt-2"}}, got)
}

func TestSSORepo_RefuseGrant_EndsOnlyThatUsersSSOSessionsAndDeletesTheGrant(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "alice", "rt-alice", time.Unix(100, 0)))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "bob", "rt-bob", time.Unix(100, 0)))

	ended, err := s.SSO.RefuseGrant(ctx, "alice")

	require.NoError(t, err)
	assert.Equal(t, 2, ended)
	left := map[string][]string{}
	for _, u := range []string{"alice", "bob"} {
		sessions, err := s.Sessions.ListSessionsByUser(ctx, u)
		require.NoError(t, err)
		for _, ses := range sessions {
			left[u] = append(left[u], ses.ID)
		}
	}
	assert.Equal(t, map[string][]string{"alice": {"alice-github"}, "bob": {"bob-sso"}}, left, "a session not started through SSO and another user's stay")
	grants, err := s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)
	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "bob", RefreshToken: "rt-bob"}}, grants)
	pending, err := s.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	var revoked string
	for _, e := range pending {
		require.Equal(t, auth.TopicSessionRevoked, e.Topic)
		revoked += string(e.Payload)
	}
	assert.Len(t, pending, 2, "one session.revoked per ended session")
	assert.Contains(t, revoked, `"session_id":"alice-sso-browser"`)
	assert.Contains(t, revoked, `"session_id":"alice-sso-phone"`)
}

func TestSSORepo_RefuseGrant_ForAUserWithNoSSOSessions_StillDeletesTheGrant(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	require.NoError(t, s.Sessions.DeleteOtherSessions(ctx, "bob", "none"))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "bob", "rt-bob", time.Unix(100, 0)))
	require.NoError(t, s.ConnectCodes.ReplaceConnectCode(ctx, "bob", "code-bob", "", true, time.Unix(100, 0), time.Unix(220, 0)))

	ended, err := s.SSO.RefuseGrant(ctx, "bob")

	require.NoError(t, err)
	assert.Equal(t, 0, ended)
	_, _, err = s.ConnectCodes.ConsumeConnectCode(ctx, "code-bob", time.Unix(101, 0))
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a phone it signed in would have no grant left to be checked by")
	grants, err := s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)
	require.NoError(t, err)
	assert.Empty(t, grants)
}

func TestSSORepo_Delete_DropsEveryGrantWithTheSettings(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "alice", "rt-alice", time.Unix(100, 0)))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "bob", "rt-bob", time.Unix(100, 0)))

	require.NoError(t, s.SSO.Delete(ctx))

	grants, err := s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)
	require.NoError(t, err)
	assert.Empty(t, grants)
}

func TestSSORepo_Set_KeepsGrantsOnlyForTheProviderAndClientThatGaveThem(t *testing.T) {
	t.Parallel()
	st := sso.Settings{IssuerURL: "https://login.example.com", ClientID: "c", ClientSecret: "s", DisplayName: "Acme", JoinRoleID: "role-member"}
	set := func(ctx context.Context, s *Store, st sso.Settings) error { return s.SSO.Set(ctx, st) }
	only := func(ctx context.Context, s *Store, st sso.Settings) error { return s.SSO.TurnOnOnly(ctx, st, nil) }
	for name, tt := range map[string]struct {
		change func(*sso.Settings)
		save   func(ctx context.Context, s *Store, st sso.Settings) error
		kept   int
	}{
		"another provider":              {change: func(st *sso.Settings) { st.IssuerURL = "https://id.example.com" }, save: set},
		"another client of the same":    {change: func(st *sso.Settings) { st.ClientID = "c2" }, save: set},
		"another, and the only way in":  {change: func(st *sso.Settings) { st.ClientID, st.Only = "c2", true }, save: only},
		"a new secret and another name": {change: func(st *sso.Settings) { st.ClientSecret, st.DisplayName = "s2", "Acme login" }, save: set, kept: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			ctx := t.Context()
			seedSSOSessions(t, s)
			ownerPasskey(t, s, "owner")
			require.NoError(t, s.SSO.Set(ctx, st))
			require.NoError(t, s.SSO.SaveGrant(ctx, st, "alice", "rt-alice", time.Unix(100, 0)))
			next := st
			tt.change(&next)

			require.NoError(t, tt.save(ctx, s, next))

			grants, err := s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)
			require.NoError(t, err)
			assert.Len(t, grants, tt.kept)
		})
	}
}

func TestSSORepo_StaleGrants_ACorruptedTokenComesBackEmptyAndDropGrantDeletesIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "alice", "rt-alice", time.Unix(100, 0)))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "bob", "rt-bob", time.Unix(200, 0)))
	_, err := s.db.ExecContext(ctx, `UPDATE sso_grants SET refresh_token = CAST('not-sealed' AS BLOB) WHERE user_id = 'alice'`)
	require.NoError(t, err)

	got, err := s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)

	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "alice"}, {UserID: "bob", RefreshToken: "rt-bob"}}, got)
	require.NoError(t, s.SSO.DropGrant(ctx, "alice"))
	got, err = s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)
	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "bob", RefreshToken: "rt-bob"}}, got)
	sessions, err := s.Sessions.ListSessionsByUser(ctx, "alice")
	require.NoError(t, err)
	assert.Len(t, sessions, 3, "dropping a grant ends no session")
}

func TestSSORepo_MoveSignIn_JoinsTheDuplicateOntoTheExistingAccount(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedDefaultRoles(t, s)
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-alice", "gh-alice", "alice"))
	require.NoError(t, err)
	id := sso.Identity{Provider: sso.ProtocolOIDC, Key: "https://login.example.com#sub-1", Email: "alice@example.com"}
	require.NoError(t, s.SSO.Create(ctx, "u-dup", id, "role-member", time.Unix(500, 0)))
	require.NoError(t, s.SSO.SaveGrant(ctx, sso.Settings{}, "u-dup", "refresh-1", time.Unix(500, 0)))
	now := time.Now().UTC()
	for _, ses := range []auth.Session{{ID: "dup-sso", UserID: "u-dup", SSO: true}, {ID: "alice-github", UserID: "u-alice"}} {
		ses.TokenHash, ses.CreatedAt, ses.LastActiveAt, ses.ExpiresAt, ses.Client = ses.ID, now, now, now.Add(time.Hour), auth.ClientBrowser
		require.NoError(t, s.Sessions.CreateSession(ctx, &ses))
	}
	before := outboxTopics(t, s)

	require.NoError(t, s.SSO.MoveSignIn(ctx, "u-dup", "u-alice", "u-owner"))

	acct, err := s.SSO.BySubject(ctx, sso.ProtocolOIDC, id.Key)
	require.NoError(t, err)
	assert.Equal(t, sso.Account{UserID: "u-alice", Status: "active"}, acct, "the next sign-in through the provider lands on the existing account")
	grants, err := s.SSO.StaleGrants(ctx, time.Unix(1_000, 0), 10)
	require.NoError(t, err)
	assert.Equal(t, []sso.StoredGrant{{UserID: "u-alice", RefreshToken: "refresh-1"}}, grants, "the provider keeps being re-checked for the person")
	dup, err := s.Users.GetUserByID(ctx, "u-dup")
	require.NoError(t, err)
	assert.Equal(t, auth.AccountDisabled, dup.AccountStatus, "the duplicate is kept, with what it made")
	left, err := s.Sessions.ListSessionsByUser(ctx, "u-dup")
	require.NoError(t, err)
	assert.Empty(t, left)
	kept, err := s.Sessions.ListSessionsByUser(ctx, "u-alice")
	require.NoError(t, err)
	assert.Len(t, kept, 1)
	assert.Equal(t, append(before, auth.TopicIdentityLinked, auth.TopicAccountDisabled, auth.TopicSessionRevoked), outboxTopics(t, s))
}

func TestSSORepo_MoveSignIn_RefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		from, to string
		want     error
	}{
		{"from an account that signs in another way too", "u-both", "u-alice", apperrs.ErrInvalid},
		{"from an account with no single sign-on", "u-alice", "u-bob", apperrs.ErrInvalid},
		{"onto an account that already has one", "u-dup", "u-both", apperrs.ErrConflict},
		{"onto a removed account", "u-dup", "u-gone", apperrs.ErrInvalid},
		{"from an unknown account", "u-ghost", "u-alice", apperrs.ErrNotFound},
		{"from the only instance Owner while another workspace has its own", "u-sole", "u-alice", apperrs.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			ctx := t.Context()
			seedDefaultRoles(t, s)
			for _, u := range []string{"alice", "bob", "both", "gone"} {
				_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-"+u, "gh-"+u, u))
				require.NoError(t, err)
			}
			require.NoError(t, s.Users.SetAccountStatus(ctx, "u-gone", auth.AccountRemoved))
			require.NoError(t, s.SSO.Create(ctx, "u-dup", sso.Identity{Provider: sso.ProtocolOIDC, Key: "iss#dup", Email: "dup@example.com"}, "role-member", time.Unix(500, 0)))
			require.NoError(t, s.SSO.Link(ctx, "u-both", sso.Identity{Provider: sso.ProtocolOIDC, Key: "iss#both", Email: "both@example.com"}))
			require.NoError(t, s.SSO.Create(ctx, "u-sole", sso.Identity{Provider: sso.ProtocolOIDC, Key: "iss#sole", Email: "sole@example.com"}, "role-owner", time.Unix(500, 0)))
			makeOwner(t, s, "u-bob", "ws-2")
			before := outboxTopics(t, s)

			err := s.SSO.MoveSignIn(ctx, tc.from, tc.to, "u-owner")

			require.ErrorIs(t, err, tc.want)
			acct, err := s.SSO.BySubject(ctx, sso.ProtocolOIDC, "iss#dup")
			require.NoError(t, err)
			assert.Equal(t, sso.Account{UserID: "u-dup", Status: "active"}, acct)
			assert.Equal(t, before, outboxTopics(t, s))
		})
	}
}

func outboxTopics(t *testing.T, s *Store) []string {
	t.Helper()
	pending, err := s.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	topics := []string{}
	for _, e := range pending {
		topics = append(topics, e.Topic)
	}
	return topics
}

// A sign-in that began on one provider ends after another was saved. Its token must not stay, or the next recheck sends it to
// the new provider; nor may it replace the one the same person got there meanwhile.
func TestSSORepo_SaveGrant_KeepsOnlyTheSavedProvidersToken(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedSSOSessions(t, s)
	before := sso.Settings{IssuerURL: "https://id.example.com", ClientID: "acme", ClientSecret: "s-1", DisplayName: "Acme", JoinRoleID: "role-1", UpdatedAt: time.Unix(100, 0)}
	moved, renamed := before, before
	moved.IssuerURL = "https://login.example.com"
	renamed.ClientID = "acme-2"
	kept := func() []sso.StoredGrant {
		got, err := s.SSO.StaleGrants(ctx, time.Unix(1000, 0), 50)
		require.NoError(t, err)
		return got
	}
	for name, after := range map[string]sso.Settings{"another provider": moved, "another client": renamed} {
		require.NoError(t, s.SSO.Set(ctx, before))
		require.NoError(t, s.SSO.SaveGrant(ctx, before, "alice", "rt-before", time.Unix(200, 0)))
		assert.Len(t, kept(), 1, name)

		require.NoError(t, s.SSO.Set(ctx, after))
		require.NoError(t, s.SSO.SaveGrant(ctx, before, "alice", "rt-late", time.Unix(300, 0)))
		assert.Empty(t, kept(), name)

		require.NoError(t, s.SSO.SaveGrant(ctx, after, "alice", "rt-after", time.Unix(400, 0)))
		require.NoError(t, s.SSO.SaveGrant(ctx, before, "alice", "rt-late", time.Unix(500, 0)))
		assert.Equal(t, []sso.StoredGrant{{UserID: "alice", RefreshToken: "rt-after"}}, kept(), name)
	}

	require.NoError(t, s.SSO.Delete(ctx))
	require.NoError(t, s.SSO.SaveGrant(ctx, before, "alice", "rt-late", time.Unix(600, 0)))
	assert.Empty(t, kept(), "single sign-on was removed meanwhile")
}
