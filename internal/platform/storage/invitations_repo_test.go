package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

func seedInvitationWorkspace(t *testing.T, s *Store, workspaceID, name, roleID string, owner bool, actorID string) {
	t.Helper()
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace(workspaceID, name)))
	_, _, err := s.Users.UpsertUser(t.Context(), newTestUser(actorID, actorID, actorID))
	require.NoError(t, err)
	role := &roles.Role{ID: roleID, WorkspaceID: workspaceID, Name: "Editors", IsOwnerRole: owner, Permissions: permissions.SetOf(permissions.MembersWrite, permissions.DocsRead), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	require.NoError(t, s.Roles.Create(t.Context(), role))
	require.NoError(t, s.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: actorID, WorkspaceID: workspaceID, RoleID: roleID, CreatedAt: time.Now().UTC()}))
}

func newInvitation(id, actorID, workspaceID, roleID string, createdAt time.Time, lifetime time.Duration) *tenancy.Invitation {
	return &tenancy.Invitation{
		ID: id, InvitedBy: actorID, CreatedAt: createdAt, ExpiresAt: createdAt.Add(lifetime),
		Grants: []*tenancy.InvitationGrant{{WorkspaceID: workspaceID, RoleID: roleID}},
	}
}

func invitationToken(t *testing.T, suffix string) (string, string) {
	t.Helper()
	raw := "4d2f3f29-2a43-4ae7-b2d4-0b6f1a7f4c" + suffix
	hash, err := tenancy.HashInvitationToken(raw)
	require.NoError(t, err)
	return raw, hash
}

func createAcceptanceHandoff(t *testing.T, s *Store, invitationID string, now time.Time, identity tenancy.InvitationIdentity, suffix string) string {
	t.Helper()
	_, stateHash := invitationToken(t, suffix)
	_, acceptanceHash := invitationToken(t, "f"+suffix[1:])
	handoffClock := time.Now().UTC()
	handoff := &auth.OAuthHandoff{ID: "handoff-" + invitationID + "-" + suffix, InvitationID: invitationID, OAuthStateHash: stateHash, Provider: auth.Provider(identity.Provider), CreatedAt: handoffClock, ExpiresAt: handoffClock.Add(10 * time.Minute)}
	require.NoError(t, s.OAuthHandoffs.StartOAuthHandoff(t.Context(), handoff))
	_, err := s.OAuthHandoffs.CompleteOAuthCallback(t.Context(), stateHash, acceptanceHash, auth.OAuthHandoffIdentity{Provider: auth.Provider(identity.Provider), ProviderUserID: identity.ProviderUserID, Login: identity.Login, Name: identity.Name, AvatarURL: identity.AvatarURL}, handoffClock.Add(10*time.Minute), handoffClock)
	require.NoError(t, err)
	return acceptanceHash
}

func TestInvitationsRepo_CreateAndGet_DoesNotExposeRawToken(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")

	const rawToken = "4d2f3f29-2a43-4ae7-b2d4-0b6f1a7f4c11"
	tokenHash, err := tenancy.HashInvitationToken(rawToken)
	require.NoError(t, err)
	want := &tenancy.Invitation{
		ID:        "inv-1",
		InvitedBy: "actor",
		CreatedAt: now,
		ExpiresAt: now.Add(7 * 24 * time.Hour),
		Grants: []*tenancy.InvitationGrant{{
			WorkspaceID: "ws-1",
			RoleID:      "role-editor",
		}},
	}

	require.NoError(t, s.Invitations.Create(ctx, want, tokenHash, eventbus.OutboxEvent{ID: "evt-1", Topic: "invitation.created", Payload: map[string]string{"id": want.ID}}))

	var storedHash string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT token_hash FROM invitations WHERE id = ?`, want.ID).Scan(&storedHash))
	assert.NotEqual(t, rawToken, storedHash)
	assert.Equal(t, tokenHash, storedHash)

	got, err := s.Invitations.GetByTokenHash(ctx, tokenHash, now)
	require.NoError(t, err)
	assert.Equal(t, want.ID, got.ID)
	assert.Equal(t, want.ExpiresAt, got.ExpiresAt)
	assert.Equal(t, []string{"role-editor"}, got.Grants[0].RoleIDs)

	_, err = s.Invitations.GetByTokenHash(ctx, rawToken, now)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestInvitationsRepo_List_NamesEveryRoleAGrantGives: a link giving several roles lists each with its name, and one
// whose second role is gone is dropped, as one whose only role is gone always was.
func TestInvitationsRepo_List_NamesEveryRoleAGrantGives(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-viewer", WorkspaceID: "ws-1", Name: "Viewers", Permissions: permissions.SetOf(permissions.DocsRead), CreatedAt: now, UpdatedAt: now}))
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	invitation.Grants[0].RoleIDs = []string{"role-editor", "role-viewer"}
	_, hash := invitationToken(t, "21")
	require.NoError(t, s.Invitations.Create(ctx, invitation, hash))

	listed, err := s.Invitations.List(ctx, "actor", now)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, []*tenancy.TeamRole{{ID: "role-editor", Name: "Editors"}, {ID: "role-viewer", Name: "Viewers"}}, listed[0].Grants[0].Roles)

	require.NoError(t, s.Roles.Delete(ctx, "role-viewer"))
	listed, err = s.Invitations.List(ctx, "actor", now)
	require.NoError(t, err)
	assert.Empty(t, listed)
}

func TestInvitationsRepo_GetByTokenHash_RejectsInvalidTokenShape(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, err := s.Invitations.GetByTokenHash(t.Context(), "not-a-uuid", time.Now())
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestUsersRepo_AccountStatus_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-1", "provider-1", "alice"))
	require.NoError(t, err)

	user, err := s.Users.GetUserByID(ctx, "u-1")
	require.NoError(t, err)
	assert.Equal(t, auth.AccountActive, user.AccountStatus)

	require.NoError(t, s.Users.SetAccountStatus(ctx, "u-1", auth.AccountDisabled))
	user, err = s.Users.GetUserByProvider(ctx, auth.ProviderGitHub, "provider-1")
	require.NoError(t, err)
	assert.Equal(t, auth.AccountDisabled, user.AccountStatus)
}

func TestMigration_PrivateInvitationFoundation_IsPresentAndBackfillsActiveUsers(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'alice', 1, 1)`)
	require.NoError(t, err)
	var status string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT account_status FROM users WHERE id = 'u-1'`).Scan(&status))
	assert.Equal(t, string(auth.AccountActive), status)
	_, err = db.ExecContext(ctx, `UPDATE users SET account_status = 'unknown' WHERE id = 'u-1'`)
	assert.Error(t, err)
	for _, table := range []string{"invitations", "invitation_grants", "allowlist", "workspace_invites"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count))
		assert.Equal(t, 1, count, table)
	}
}

func TestInvitationsRepo_Create_RollsBackOutboxWithInvitation(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	tokenHash, err := tenancy.HashInvitationToken("4d2f3f29-2a43-4ae7-b2d4-0b6f1a7f4c11")
	require.NoError(t, err)
	want := &tenancy.Invitation{ID: "inv-1", InvitedBy: "actor", CreatedAt: now, ExpiresAt: now.Add(time.Hour), Grants: []*tenancy.InvitationGrant{{WorkspaceID: "ws-1", RoleID: "role-editor"}}}

	err = s.Invitations.Create(ctx, want, tokenHash, eventbus.OutboxEvent{ID: "evt-1", Topic: "invitation.created", Payload: make(chan int)})
	require.Error(t, err)

	var count int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invitations`).Scan(&count))
	assert.Zero(t, count)
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&count))
	assert.Zero(t, count)
	assert.False(t, errors.Is(err, apperrs.ErrNotFound))
}

func TestInvitationsRepo_Redeem_NewUserIsAtomicAndWritesOutbox(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "12")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))

	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}, "18")
	admission, err := s.Invitations.Redeem(ctx, acceptanceHash, tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}, now, eventbus.OutboxEvent{ID: "evt-redeemed", Topic: "invitation.redeemed", Payload: map[string]string{"invitation_id": invitation.ID}})
	require.NoError(t, err)
	assert.True(t, admission.Created)

	user, err := s.Users.GetUserByProvider(ctx, auth.ProviderGitHub, "provider-new")
	require.NoError(t, err)
	assert.Equal(t, "user-new", user.ID)
	member, err := s.WorkspaceMembers.Member(ctx, "ws-1", "user-new")
	require.NoError(t, err)
	assert.Equal(t, []string{"role-editor"}, member.RoleIDs, "the link's role, as a set of one")
	var rules int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM permission_overwrites WHERE user_id = ?`, "user-new").Scan(&rules))
	assert.Zero(t, rules, "an invitation gives nothing per person")
	_, err = s.Invitations.GetByTokenHash(ctx, tokenHash, now)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)

	var outboxCount int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE id = ?`, "evt-redeemed").Scan(&outboxCount))
	assert.Equal(t, 1, outboxCount)
}

// TestInvitationsRepo_Redeem_RefusesAnExistingAccount is the backstop behind sign-in's refusal: a handoff that names an
// identity with an account, active or not, never redeems, and the link stays unused for the person it was meant for.
func TestInvitationsRepo_Redeem_RefusesAnExistingAccount(t *testing.T) {
	for _, status := range []auth.AccountStatus{auth.AccountActive, auth.AccountDisabled} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			ctx := t.Context()
			now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
			seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
			seedInvitationWorkspace(t, s, "ws-2", "Globex", "role-globex", false, "actor")
			_, _, err := s.Users.UpsertUser(ctx, newTestUser("user-existing", "provider-existing", "existing"))
			require.NoError(t, err)
			require.NoError(t, s.Users.SetAccountStatus(ctx, "user-existing", status))
			_, tokenHash := invitationToken(t, "13")
			invitation := newInvitation("inv-1", "actor", "ws-2", "role-globex", now, 24*time.Hour)
			require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
			identity := tenancy.InvitationIdentity{ID: "user-fresh", Provider: "github", ProviderUserID: "provider-existing", Login: "existing"}
			acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, identity, "19")

			_, err = s.Invitations.Redeem(ctx, acceptanceHash, identity, now)
			require.ErrorIs(t, err, tenancy.ErrExistingAccount)
			var redeemedAt sql.NullInt64
			require.NoError(t, s.db.QueryRowContext(ctx, `SELECT redeemed_at FROM invitations WHERE id = ?`, invitation.ID).Scan(&redeemedAt))
			assert.False(t, redeemedAt.Valid, "the link stays unused")
			_, err = s.WorkspaceMembers.RoleIDFor(ctx, "ws-2", "user-existing")
			assert.ErrorIs(t, err, apperrs.ErrNotFound, "the account gains no workspace")
		})
	}
}

func TestInvitationsRepo_Redeem_InvalidGrantRollsBackNewUser(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	seedInvitationWorkspace(t, s, "ws-2", "Beta", "role-manager", false, "actor")
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-reviewer", WorkspaceID: "ws-2", Name: "Reviewers", CreatedAt: now, UpdatedAt: now}))
	_, tokenHash := invitationToken(t, "14")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	invitation.Grants = append(invitation.Grants, &tenancy.InvitationGrant{WorkspaceID: "ws-2", RoleID: "role-reviewer"})
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	require.NoError(t, s.Roles.Delete(ctx, "role-reviewer"))

	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}, "20")
	_, err := s.Invitations.Redeem(ctx, acceptanceHash, tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}, now)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.Users.GetUserByProvider(ctx, auth.ProviderGitHub, "provider-new")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.WorkspaceMembers.RoleIDFor(ctx, "ws-1", "user-new")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	var expiresAt int64
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT expires_at FROM invitations WHERE id = ?`, invitation.ID).Scan(&expiresAt))
	assert.Equal(t, now.Unix(), expiresAt, "the link ends where it failed and stays on record")
}

func TestInvitationsRepo_Redeem_ConcurrentConsumptionHasOneWinner(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "15")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	firstIdentity := tenancy.InvitationIdentity{ID: "user-1", Provider: "github", ProviderUserID: "provider-1", Login: "one"}
	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, firstIdentity, "21")

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, identity := range []tenancy.InvitationIdentity{
		firstIdentity,
		{ID: "user-2", Provider: "github", ProviderUserID: "provider-2", Login: "two"},
	} {
		wg.Go(func() {
			_, err := s.Invitations.Redeem(ctx, acceptanceHash, identity, now)
			results <- err
		})
	}
	wg.Wait()
	close(results)

	winners := 0
	for err := range results {
		if err == nil {
			winners++
			continue
		}
		assert.ErrorIs(t, err, apperrs.ErrNotFound)
	}
	assert.Equal(t, 1, winners)
}

func TestInvitationsRepo_GetByTokenHash_ExpiredLinkIsRefusedAndKeptOnRecord(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, oneDayHash := invitationToken(t, "16")
	_, sevenDayHash := invitationToken(t, "17")
	require.NoError(t, s.Invitations.Create(ctx, newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 24*time.Hour), oneDayHash))
	require.NoError(t, s.Invitations.Create(ctx, newInvitation("inv-2", "actor", "ws-1", "role-editor", now, 7*24*time.Hour), sevenDayHash))

	_, err := s.Invitations.GetByTokenHash(ctx, oneDayHash, now.Add(24*time.Hour))
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	var expiredCount int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invitations WHERE token_hash = ?`, oneDayHash).Scan(&expiredCount))
	assert.Equal(t, 1, expiredCount, "the Invitations tab lists it as expired")
	got, err := s.Invitations.GetByTokenHash(ctx, sevenDayHash, now.Add(6*24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, "inv-2", got.ID)
}

func TestInvitationsRepo_EndingALinkWhoseRoleIsGone_WritesDeletionEvent(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-reviewer", WorkspaceID: "ws-1", Name: "Reviewer", CreatedAt: now, UpdatedAt: now}))
	_, tokenHash := invitationToken(t, "33")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-reviewer", now, 24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	require.NoError(t, s.Roles.Delete(ctx, "role-reviewer"))
	_, err := s.Invitations.GetByTokenHash(ctx, tokenHash, now.Add(time.Hour))
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	var topic string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT topic FROM outbox WHERE topic = ? ORDER BY created_at DESC LIMIT 1`, tenancy.TopicInvitationDeleted).Scan(&topic))
	assert.Equal(t, tenancy.TopicInvitationDeleted, topic)
}

// Ending a link is for good: whoever holds it must be invited again. So a creator's standing that could not be read ends
// none, and the link works once it can be.
func TestInvitationsRepo_WhenTheCreatorsStandingCannotBeRead_TheLinkOutlivesIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx, now := t.Context(), time.Now().UTC()
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-lead", false, "actor")
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-reviewer", WorkspaceID: "ws-1", Name: "Reviewer", CreatedAt: now, UpdatedAt: now}))
	_, tokenHash := invitationToken(t, "35")
	require.NoError(t, s.Invitations.Create(ctx, newInvitation("inv-1", "actor", "ws-1", "role-reviewer", now, 24*time.Hour), tokenHash))
	alice := tenancy.InvitationIdentity{ID: "user-alice", Provider: "github", ProviderUserID: "71", Login: "alice"}
	acceptance := createAcceptanceHandoff(t, s, "inv-1", now, alice, "36")

	setPermissions := func(raw string) string {
		var was string
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT permissions FROM roles WHERE id = 'role-lead'`).Scan(&was))
		_, err := s.db.ExecContext(ctx, `UPDATE roles SET permissions = ? WHERE id = 'role-lead'`, raw)
		require.NoError(t, err)
		return was
	}
	readable := setPermissions("{")
	for name, use := range map[string]func() error{
		"opened":   func() error { _, err := s.Invitations.GetByTokenHash(ctx, tokenHash, now); return err },
		"accepted": func() error { _, err := s.Invitations.Redeem(ctx, acceptance, alice, now); return err },
	} {
		err := use()
		require.ErrorContains(t, err, "decode role permissions", name)
		require.NotErrorIs(t, err, apperrs.ErrNotFound, name)
	}
	setPermissions(readable)
	admitted, err := s.Invitations.Redeem(ctx, acceptance, alice, now)
	require.NoError(t, err)
	assert.True(t, admitted.Created)
}

func TestInvitationsRepo_GetByAcceptanceHash_StorageErrorIsNotInvalidInvitation(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.db.Close())
	_, err := s.Invitations.GetByAcceptanceHash(t.Context(), strings.Repeat("a", 64), time.Now().UTC())
	require.Error(t, err)
	assert.False(t, errors.Is(err, apperrs.ErrNotFound))
}

func TestInvitationsRepo_Revoke_UnauthorizedCallerCannotCleanupExpiredInvitation(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "owner")
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("intruder", "intruder-provider", "intruder"))
	require.NoError(t, err)
	_, tokenHash := invitationToken(t, "34")
	require.NoError(t, s.Invitations.Create(ctx, newInvitation("inv-1", "owner", "ws-1", "role-editor", now, 24*time.Hour), tokenHash))

	err = s.Invitations.Revoke(ctx, "intruder", "inv-1", now.Add(48*time.Hour))
	assert.ErrorIs(t, err, apperrs.ErrForbidden)
	var count int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invitations WHERE id = 'inv-1'`).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestInvitationsRepo_Revoke_UnauthorizedCallerCannotCleanupInvalidGrant(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-manager", false, "owner")
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-reviewer", WorkspaceID: "ws-1", Name: "Reviewer", CreatedAt: now, UpdatedAt: now}))
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("intruder", "intruder-provider", "intruder"))
	require.NoError(t, err)
	_, tokenHash := invitationToken(t, "35")
	invitation := newInvitation("inv-1", "owner", "ws-1", "role-reviewer", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	require.NoError(t, s.Roles.Delete(ctx, "role-reviewer"))

	err = s.Invitations.Revoke(ctx, "intruder", "inv-1", now)
	assert.ErrorIs(t, err, apperrs.ErrForbidden)
	var count int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invitations WHERE id = 'inv-1'`).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestInvitationsRepo_List_IsBoundedToOneHundredManageableInvitations(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "owner")
	for i := range 101 {
		raw := fmt.Sprintf("4d2f3f29-2a43-4ae7-b2d4-0b6f1a7f4c%02x", i)
		tokenHash, err := tenancy.HashInvitationToken(raw)
		require.NoError(t, err)
		invitation := newInvitation(fmt.Sprintf("inv-%03d", i), "owner", "ws-1", "role-editor", now.Add(time.Duration(i)*time.Second), 7*24*time.Hour)
		require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	}
	invitations, err := s.Invitations.List(ctx, "owner", now)
	require.NoError(t, err)
	assert.Len(t, invitations, 100)
}

func TestOAuthHandoffs_StateBoundAcceptance_IsolatedAndHashed(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "22")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	first := tenancy.InvitationIdentity{ID: "user-1", Provider: "github", ProviderUserID: "provider-1", Login: "one"}
	second := tenancy.InvitationIdentity{ID: "user-2", Provider: "google", ProviderUserID: "provider-2", Login: "two"}
	firstAcceptance := createAcceptanceHandoff(t, s, invitation.ID, now, first, "23")
	secondAcceptance := createAcceptanceHandoff(t, s, invitation.ID, now, second, "24")

	assert.NotEqual(t, firstAcceptance, secondAcceptance)
	row, err := s.OAuthHandoffs.GetOAuthHandoffByAcceptanceHash(ctx, firstAcceptance, now)
	require.NoError(t, err)
	assert.Equal(t, first.ProviderUserID, row.ProviderUserID)
	assert.NotContains(t, row.AcceptanceHash, "4d2f3f29")
	var storedState, storedAcceptance sql.NullString
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT oauth_state_hash, acceptance_hash FROM invitation_oauth_handoffs WHERE id = ?`, row.ID).Scan(&storedState, &storedAcceptance))
	assert.False(t, storedState.Valid)
	assert.Equal(t, firstAcceptance, storedAcceptance.String)
}

func TestInvitationsRepo_Redeem_ConsumeBeforeWriteRollsBackOnOutboxFailure(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "27")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	identity := tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}
	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, identity, "28")

	_, err := s.Invitations.Redeem(ctx, acceptanceHash, identity, now, eventbus.OutboxEvent{ID: "bad", Topic: "invitation.redeemed", Payload: make(chan int)})
	require.Error(t, err)
	var redeemedAt sql.NullInt64
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT redeemed_at FROM invitations WHERE id = ?`, invitation.ID).Scan(&redeemedAt))
	assert.False(t, redeemedAt.Valid)
	_, err = s.Users.GetUserByProvider(ctx, auth.ProviderGitHub, identity.ProviderUserID)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.WorkspaceMembers.RoleIDFor(ctx, "ws-1", identity.ID)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestInvitationsRepo_Redeem_RetainsReceiptAndRetriesSameIdentity(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "29")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	identity := tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}
	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, identity, "30")

	first, err := s.Invitations.Redeem(ctx, acceptanceHash, identity, now)
	require.NoError(t, err)
	second, err := s.Invitations.Redeem(ctx, acceptanceHash, identity, now)
	require.NoError(t, err)
	assert.Equal(t, first.UserID, second.UserID)
	assert.False(t, second.Created)
	var redeemedAt sql.NullInt64
	var redeemedBy string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT redeemed_at, redeemed_by FROM invitations WHERE id = ?`, invitation.ID).Scan(&redeemedAt, &redeemedBy))
	assert.True(t, redeemedAt.Valid)
	assert.Equal(t, identity.ID, redeemedBy)
	active, err := s.Invitations.List(ctx, "actor", now)
	require.NoError(t, err)
	assert.Empty(t, active)
}

func TestInvitationsRepo_Redeem_DifferentIdentityCannotUseCompletedHandoff(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "31")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	identity := tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}
	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, identity, "32")
	require.NoError(t, func() error { _, err := s.Invitations.Redeem(ctx, acceptanceHash, identity, now); return err }())

	_, err := s.Invitations.Redeem(ctx, acceptanceHash, tenancy.InvitationIdentity{ID: "other", Provider: "github", ProviderUserID: "other-provider", Login: "other"}, now)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

// Disabling the inviter between opening the link and accepting it admits nobody, and leaves the link working once they
// are active again.
func TestInvitationsRepo_InviterDisabledAfterTheLinkWasOpened_AdmitsNobodyUntilActive(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "actor")
	_, tokenHash := invitationToken(t, "33")
	invitation := newInvitation("inv-1", "actor", "ws-1", "role-editor", now, 7*24*time.Hour)
	require.NoError(t, s.Invitations.Create(ctx, invitation, tokenHash))
	identity := tenancy.InvitationIdentity{ID: "user-new", Provider: "github", ProviderUserID: "provider-new", Login: "new-user"}
	acceptanceHash := createAcceptanceHandoff(t, s, invitation.ID, now, identity, "34")

	require.NoError(t, s.Users.SetAccountStatus(ctx, "actor", auth.AccountDisabled))
	_, err := s.Invitations.GetByAcceptanceHash(ctx, acceptanceHash, now)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.Invitations.Redeem(ctx, acceptanceHash, identity, now)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	require.NoError(t, s.Users.SetAccountStatus(ctx, "actor", auth.AccountActive))
	admitted, err := s.Invitations.Redeem(ctx, acceptanceHash, identity, now)
	require.NoError(t, err)
	assert.True(t, admitted.Created)
}

// seedInvitationHistory: bob took alice's link two days ago and lena's yesterday; alice revoked one link 12 hours
// ago, one lapsed two days ago, one lapsed 44 days ago, and one is still open.
func seedInvitationHistory(t *testing.T) (*Store, time.Time) {
	t.Helper()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	day := 24 * time.Hour
	seedInvitationWorkspace(t, s, "ws-1", "Acme", "role-editor", false, "alice")
	seedInvitationWorkspace(t, s, "ws-2", "Globex", "role-globex", false, "lena")
	links := []struct {
		invitation *tenancy.Invitation
		suffix     string
	}{
		{newInvitation("inv-taken", "alice", "ws-1", "role-editor", now.Add(-3*day), 7*day), "40"},
		{newInvitation("inv-lena", "lena", "ws-2", "role-globex", now.Add(-3*day), 7*day), "41"},
		{newInvitation("inv-revoked", "alice", "ws-1", "role-editor", now.Add(-day), 7*day), "42"},
		{newInvitation("inv-lapsed", "alice", "ws-1", "role-editor", now.Add(-3*day), day), "43"},
		{newInvitation("inv-old", "alice", "ws-1", "role-editor", now.Add(-45*day), day), "44"},
		{newInvitation("inv-open", "alice", "ws-1", "role-editor", now, 7*day), "45"},
	}
	for _, l := range links {
		_, hash := invitationToken(t, l.suffix)
		require.NoError(t, s.Invitations.Create(ctx, l.invitation, hash))
	}
	bob := tenancy.InvitationIdentity{ID: "user-bob", Provider: "github", ProviderUserID: "provider-bob", Login: "bob"}
	_, err := s.Invitations.Redeem(ctx, createAcceptanceHandoff(t, s, "inv-taken", now, bob, "46"), bob, now.Add(-2*day))
	require.NoError(t, err)
	// A second link taken by an existing account, as one could be before existing accounts were turned away.
	_, err = s.db.ExecContext(ctx, `UPDATE invitations SET redeemed_at = ?, redeemed_by = ? WHERE id = ?`, now.Add(-day).Unix(), bob.ID, "inv-lena")
	require.NoError(t, err)
	require.NoError(t, s.Invitations.Revoke(ctx, "alice", "inv-revoked", now.Add(-12*time.Hour)))
	return s, now
}

func invitationIDs(list []*tenancy.Invitation) []string {
	out := make([]string, 0, len(list))
	for _, inv := range list {
		out = append(out, inv.ID)
	}
	return out
}

func TestInvitationsRepo_History_ListsTheLinksAcceptedOrEndedInTheWindowThatTheActorManages(t *testing.T) {
	t.Parallel()
	s, now := seedInvitationHistory(t)
	since := now.Add(-30 * 24 * time.Hour)

	accepted, ended, err := s.Invitations.History(t.Context(), "alice", since, now)
	require.NoError(t, err)
	assert.Equal(t, []string{"inv-taken"}, invitationIDs(accepted), "lena's link is in a workspace alice doesn't manage")
	require.NotNil(t, accepted[0].RedeemedAt)
	assert.Equal(t, now.Add(-48*time.Hour), *accepted[0].RedeemedAt)
	assert.Equal(t, "user-bob", accepted[0].RedeemedBy)
	assert.Equal(t, "role-editor", accepted[0].Grants[0].RoleID)
	assert.Equal(t, []string{"inv-revoked", "inv-lapsed"}, invitationIDs(ended), "newest first, the 44-day-old one left out")
	assert.Equal(t, now.Add(-12*time.Hour), ended[0].ExpiresAt, "a revoked link ends when it was revoked")

	open, err := s.Invitations.List(t.Context(), "alice", now)
	require.NoError(t, err)
	assert.Equal(t, []string{"inv-open"}, invitationIDs(open))

	accepted, ended, err = s.Invitations.History(t.Context(), "carol", since, now)
	require.NoError(t, err)
	assert.Empty(t, accepted, "carol manages no workspace")
	assert.Empty(t, ended)
}

func TestInvitationsRepo_Joins_IsTheFirstLinkEachPersonAccepted(t *testing.T) {
	t.Parallel()
	s, now := seedInvitationHistory(t)

	joins, err := s.Invitations.Joins(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]*tenancy.Joined{"user-bob": {InvitedBy: "alice", AcceptedAt: now.Add(-48 * time.Hour)}}, joins)
}

func TestInvitationsRepo_ClaimMail_StopsAtTheLimitAndSaysWhy(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1);
		INSERT INTO invitations (id, token_hash, invited_by, created_at, expires_at) VALUES ('inv-1', 'hash-1', 'alice', 1, 99999999999)`)
	require.NoError(t, err)

	for range 3 {
		require.NoError(t, s.Invitations.ClaimMail(ctx, "inv-1", 3))
	}
	err = s.Invitations.ClaimMail(ctx, "inv-1", 3)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "already mailed 3 times")
}
