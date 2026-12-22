package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// Owning a workspace never gives an instance permission (ADR 0151), so a link made while its creator held one admits
// nobody once they lost it, at whichever step of accepting it that happens.
func TestInvitation_CreatorLostTheInstancePermissionItGives_AdmitsNobody(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	ctx, now := t.Context(), time.Now()
	_, err := c.store.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	require.NoError(t, c.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "ws-beta", Name: "Beta", Slug: "beta", CreatedAt: now, UpdatedAt: now}))
	for _, r := range []*roles.Role{
		{ID: "beta-owner", WorkspaceID: "ws-beta", Name: "Owner", IsOwnerRole: true, CreatedAt: now, UpdatedAt: now},
		{ID: "beta-desk", WorkspaceID: "ws-beta", Name: "Desk", Permissions: grant("accounts:read", "accounts:write"), CreatedAt: now, UpdatedAt: now},
	} {
		require.NoError(t, c.store.Roles.Create(ctx, r))
	}
	require.NoError(t, c.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-alice", WorkspaceID: "ws-beta", RoleID: "beta-owner", CreatedAt: now}))
	accounts := func(state string) {
		require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", "instance_area", []string{"accounts"}, access.Targets{UserIDs: []string{"u-alice"}},
			[]permissions.Action{permissions.AccountsRead, permissions.AccountsWrite}, state))
	}
	accounts(access.StateAllow)
	link, err := c.svc.invitationSvc.Create(as("u-alice"), "u-alice", tenancy.CreateInvitationInput{Grants: []*tenancy.InvitationGrant{{WorkspaceID: "ws-beta", RoleID: "beta-desk"}}})
	require.NoError(t, err)
	token := link.URL[strings.LastIndex(link.URL, "#")+1:]
	acceptance, err := tenancy.HashInvitationToken("4d2f3f29-2a43-4ae7-b2d4-0b6f1a7f4c01")
	require.NoError(t, err)
	state := strings.Repeat("a", 64)
	require.NoError(t, c.store.OAuthHandoffs.StartOAuthHandoff(ctx, &auth.OAuthHandoff{ID: "handoff-1", InvitationID: link.Invitation.ID, OAuthStateHash: state, Provider: auth.ProviderGitHub, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	_, err = c.store.OAuthHandoffs.CompleteOAuthCallback(ctx, state, acceptance, auth.OAuthHandoffIdentity{Provider: auth.ProviderGitHub, ProviderUserID: "sam", Login: "sam"}, now.Add(time.Hour), now)
	require.NoError(t, err)
	redeem := func() (*tenancy.InvitationAdmission, error) {
		return c.svc.invitationSvc.Redeem(ctx, acceptance, tenancy.InvitationIdentity{ID: "u-sam", Provider: string(auth.ProviderGitHub), ProviderUserID: "sam", Login: "sam"})
	}

	stopped := func() string {
		list, err := c.svc.invitationSvc.List(as("u-alice"), "u-alice")
		require.NoError(t, err)
		require.Len(t, list.Invitations, 1)
		return list.Invitations[0].Stopped
	}
	require.Empty(t, stopped())

	accounts(access.StateFallback)
	_, err = c.svc.invitationSvc.Preview(ctx, token)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "opening the link")
	_, err = redeem()
	require.ErrorIs(t, err, apperrs.ErrNotFound, "accepting it after signing in")
	_, err = c.store.Users.GetUserByID(ctx, "u-sam")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "no account is made")
	assert.Equal(t, "whoever made it no longer holds accounts:read, accounts:write, which its roles give", stopped(), "who manages the link is told why")
	err = c.svc.invitationSvc.Send(as("u-alice"), "u-alice", link.Invitation.ID, token, "sam@example.com")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "accounts:write")
	require.ErrorIs(t, c.svc.invitationSvc.Send(as("u-carol"), "u-carol", link.Invitation.ID, token, "sam@example.com"), apperrs.ErrNotFound, "someone who does not manage it learns nothing")

	accounts(access.StateAllow)
	assert.Empty(t, stopped())
	_, err = c.db.Exec(`UPDATE users SET account_status = 'disabled' WHERE id = 'u-alice'`)
	require.NoError(t, err)
	assert.Equal(t, "the account that made it is not active", stopped())
	_, err = c.db.Exec(`UPDATE users SET account_status = 'active' WHERE id = 'u-alice'`)
	require.NoError(t, err)
	admitted, err := redeem()
	require.NoError(t, err, "the link works once its creator may give the role again")
	assert.Equal(t, []string{"ws-beta"}, admitted.WorkspaceIDs)
}
