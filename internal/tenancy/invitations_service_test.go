package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

type invitationRepoFake struct {
	created      []*Invitation
	listed       []*Invitation
	accepted     []*Invitation
	ended        []*Invitation
	historyErr   error
	historySince time.Time
	byToken      map[string]*Invitation
	byAcceptance map[string]*Invitation
	events       []eventbus.OutboxEvent
	createErr    error
	listErr      error
	previewErr   error
	redeemErr    error
	revokeErr    error
	redeemed     []InvitationIdentity
	projects     []InvitationProject
	projectsErr  error
	projectReads [][]string
	// listCreated keeps a created invitation by its token and lists it only to its creator.
	listCreated bool
	mails       map[string]int
}

func (f *invitationRepoFake) Create(_ context.Context, invitation *Invitation, tokenHash string, events ...eventbus.OutboxEvent) error {
	if f.createErr != nil {
		return f.createErr
	}
	copy := *invitation
	f.created = append(f.created, &copy)
	f.events = append(f.events, events...)
	if f.listCreated {
		f.byToken[tokenHash] = &copy
		f.listed = append(f.listed, &copy)
	}
	return nil
}

func (f *invitationRepoFake) GetByTokenHash(_ context.Context, tokenHash string, _ time.Time) (*Invitation, error) {
	if f.previewErr != nil {
		return nil, f.previewErr
	}
	invitation, ok := f.byToken[tokenHash]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return invitation, nil
}

func (f *invitationRepoFake) GetByAcceptanceHash(_ context.Context, acceptanceHash string, _ time.Time) (*Invitation, error) {
	invitation, ok := f.byAcceptance[acceptanceHash]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return invitation, nil
}

func (f *invitationRepoFake) List(_ context.Context, actorID string, _ time.Time) ([]*Invitation, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.listCreated {
		return slices.DeleteFunc(slices.Clone(f.listed), func(i *Invitation) bool { return i.InvitedBy != actorID }), nil
	}
	return f.listed, nil
}

func (f *invitationRepoFake) History(_ context.Context, _ string, since, _ time.Time) ([]*Invitation, []*Invitation, error) {
	f.historySince = since
	return f.accepted, f.ended, f.historyErr
}

func (f *invitationRepoFake) GrantWorkspaces(context.Context, string) ([]string, error) {
	return nil, nil
}

func (f *invitationRepoFake) Revoke(_ context.Context, _ string, _ string, _ time.Time, events ...eventbus.OutboxEvent) error {
	if f.revokeErr != nil {
		return f.revokeErr
	}
	f.events = append(f.events, events...)
	return nil
}

func (f *invitationRepoFake) Redeem(_ context.Context, _ string, identity InvitationIdentity, _ time.Time, events ...eventbus.OutboxEvent) (*InvitationAdmission, error) {
	if f.redeemErr != nil {
		return nil, f.redeemErr
	}
	f.redeemed = append(f.redeemed, identity)
	f.events = append(f.events, events...)
	return &InvitationAdmission{UserID: identity.ID, Created: true}, nil
}

func (f *invitationRepoFake) ClaimMail(_ context.Context, invitationID string, limit int) error {
	if f.mails == nil {
		f.mails = map[string]int{}
	}
	if f.mails[invitationID] >= limit {
		return apperrs.ErrConflict
	}
	f.mails[invitationID]++
	return nil
}

func (f *invitationRepoFake) ProjectsListingRoles(_ context.Context, roleIDs []string) ([]InvitationProject, error) {
	f.projectReads = append(f.projectReads, roleIDs)
	return f.projects, f.projectsErr
}

type invitationURLFake struct{ url string }

func (f invitationURLFake) InstanceURL(context.Context) string { return f.url }

func newInvitationServiceFixture() (*InvitationService, *invitationRepoFake) {
	repo := &invitationRepoFake{byToken: map[string]*Invitation{}, byAcceptance: map[string]*Invitation{}}
	svc := NewInvitationService(repo, invitationURLFake{url: "https://nexul.example"})
	svc.now = func() time.Time { return time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC) }
	return svc, repo
}

func TestInvitationService_Create_OneTimeURLAndLifetime(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	ctx := t.Context()
	input := CreateInvitationInput{
		Grants:        []*InvitationGrant{{WorkspaceID: "ws-1", RoleID: "role-editor"}},
		ExpiresInDays: 7,
	}

	created, err := svc.Create(ctx, "actor", input)
	require.NoError(t, err)
	require.Len(t, repo.created, 1)
	rawToken := strings.TrimPrefix(created.URL, "https://nexul.example/invite#")
	assert.Equal(t, "https://nexul.example/invite#"+rawToken, created.URL)
	assert.NotEmpty(t, rawToken)
	parsed, err := uuid.Parse(rawToken)
	require.NoError(t, err)
	assert.Equal(t, uuid.Version(4), parsed.Version())
	assert.Equal(t, 7*24*time.Hour, repo.created[0].ExpiresAt.Sub(repo.created[0].CreatedAt))
	assert.NotContains(t, created.URL, repo.created[0].ID)
	assert.Equal(t, "https://nexul.example/invite#"+redact.Masked, redact.Tokens(created.URL), "the link is masked wherever a run prints it")
}

type mailerFake struct {
	sent []mail.Message
	err  error
}

func (m *mailerFake) Send(_ context.Context, msg mail.Message) error {
	m.sent = append(m.sent, msg)
	return m.err
}

func TestInvitationService_Send_MailsTheLinkOnlyToWhoHoldsItAndMayManageIt(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	repo.listCreated = true
	mailer := &mailerFake{}
	svc.SetMailer(mailer)
	ctx := t.Context()
	grants := []*InvitationGrant{{WorkspaceID: "ws-1", RoleID: "role-editor"}}
	first, err := svc.Create(ctx, "alice", CreateInvitationInput{Grants: grants})
	require.NoError(t, err)
	second, err := svc.Create(ctx, "alice", CreateInvitationInput{Grants: grants})
	require.NoError(t, err)
	token := strings.TrimPrefix(first.URL, "https://nexul.example/invite#")

	_, err = svc.Create(ctx, "alice", CreateInvitationInput{Grants: grants, Email: "bob"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a bad address creates no link")
	_, err = svc.Create(ctx, "alice", CreateInvitationInput{Grants: grants, Email: strings.Repeat("a", 243) + "@example.com"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "nor does one longer than mail can carry")
	require.ErrorIs(t, svc.Send(ctx, "alice", first.Invitation.ID, uuid.NewString(), "bob@example.com"), apperrs.ErrNotFound, "a token that is not the link's")
	require.ErrorIs(t, svc.Send(ctx, "alice", second.Invitation.ID, token, "bob@example.com"), apperrs.ErrNotFound, "another invitation's token")
	_, err = svc.Create(ctx, "mallory", CreateInvitationInput{Grants: grants})
	require.NoError(t, err)
	require.ErrorIs(t, svc.Send(ctx, "mallory", first.Invitation.ID, token, "bob@example.com"), apperrs.ErrNotFound, "someone who manages only another invitation")
	assert.Empty(t, mailer.sent)

	require.NoError(t, svc.Send(ctx, "alice", first.Invitation.ID, token, "Bob <bob@example.com>"))
	require.Len(t, mailer.sent, 1)
	assert.Equal(t, "bob@example.com", mailer.sent[0].To)
	assert.Equal(t, "invitation."+first.Invitation.ID, mailer.sent[0].ID)
	assert.Contains(t, mailer.sent[0].Text, first.URL)

	mailer.err = fmt.Errorf("%w: email is off", apperrs.ErrInvalid)
	created, err := svc.Create(ctx, "alice", CreateInvitationInput{Grants: grants, Email: "bob@example.com"})
	require.NoError(t, err, "a failed send keeps the invitation")
	assert.NotEmpty(t, created.URL)
	assert.Equal(t, "email is off", created.EmailError)
	assert.Empty(t, created.EmailedTo)
}

func TestInvitationService_Create_OmittedLifetimeDefaultsToSevenDays(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	_, err := svc.Create(t.Context(), "actor", CreateInvitationInput{Grants: []*InvitationGrant{{WorkspaceID: "ws-1", RoleID: "role-editor"}}})
	require.NoError(t, err)
	require.Len(t, repo.created, 1)
	assert.Equal(t, 7*24*time.Hour, repo.created[0].ExpiresAt.Sub(repo.created[0].CreatedAt))
}

func TestInvitationService_Create_RejectsUnsupportedLifetime(t *testing.T) {
	t.Parallel()
	svc, _ := newInvitationServiceFixture()
	_, err := svc.Create(t.Context(), "actor", CreateInvitationInput{Grants: []*InvitationGrant{{WorkspaceID: "ws-1", RoleID: "role-editor"}}, ExpiresInDays: 2})
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestInvitationService_Preview_HidesPermissionOverwrites(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	invitation := &Invitation{ID: "inv-1", ExpiresAt: svc.now().Add(24 * time.Hour), Grants: []*InvitationGrant{{WorkspaceID: "ws-1", WorkspaceName: "Acme", RoleID: "role-editor", RoleName: "Editor", Roles: []*TeamRole{{ID: "role-editor", Name: "Editor"}, {ID: "role-client", Name: "Client"}}, Allow: permissions.SetOf(permissions.DocsRead), Deny: permissions.SetOf(permissions.DocsDelete)}}}
	repo.byToken["token-hash"] = invitation

	preview, err := svc.Preview(t.Context(), "4d2f3f29-2a43-4ae7-b2d4-0b6f1a7f4c11")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Nil(t, preview)

	preview, err = svc.previewHash(t.Context(), "token-hash")
	require.NoError(t, err)
	require.Len(t, preview.Grants, 1)
	assert.Equal(t, "Acme", preview.Grants[0].WorkspaceName)
	assert.Equal(t, "Editor", preview.Grants[0].RoleName)
	assert.Equal(t, []*TeamRole{{ID: "role-editor", Name: "Editor"}, {ID: "role-client", Name: "Client"}}, preview.Grants[0].Roles)
}

func TestInvitationService_AcceptanceAndRedeem_UseGenericInvalidErrors(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	acceptanceHash := strings.Repeat("a", 64)
	repo.byAcceptance[acceptanceHash] = &Invitation{ID: "inv-1", ExpiresAt: svc.now().Add(time.Hour), Grants: []*InvitationGrant{{WorkspaceID: "ws-1", WorkspaceName: "Acme", RoleID: "role-editor", RoleName: "Editor"}}}
	repo.redeemErr = apperrs.ErrNotFound

	_, err := svc.AcceptanceFromHash(t.Context(), acceptanceHash)
	require.NoError(t, err)
	_, err = svc.Redeem(t.Context(), acceptanceHash, InvitationIdentity{ID: "u-1", Provider: "github", ProviderUserID: "p-1"})
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.NotContains(t, err.Error(), "acceptance-hash")
}

func TestInvitationService_Events_CarryNoCredential(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	created, err := svc.Create(t.Context(), "actor", CreateInvitationInput{Grants: []*InvitationGrant{{WorkspaceID: "ws-1", RoleID: "role-editor"}}, ExpiresInDays: 1})
	require.NoError(t, err)
	require.NoError(t, svc.Revoke(t.Context(), "actor", created.Invitation.ID))
	for _, event := range repo.events {
		payload, err := json.Marshal(event.Payload)
		require.NoError(t, err)
		assert.NotContains(t, strings.ToLower(string(payload)), "token")
		assert.NotContains(t, strings.ToLower(string(payload)), "hash")
	}
}

func TestInvitationService_List_PropagatesRepositoryError(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	repo.listErr = errors.New("storage down")
	_, err := svc.List(t.Context(), "actor")
	assert.ErrorIs(t, err, repo.listErr)
	repo.listErr, repo.historyErr = nil, errors.New("history gone")
	_, err = svc.List(t.Context(), "actor")
	assert.ErrorIs(t, err, repo.historyErr)
}

func TestInvitationService_List_ReachesBackThirtyDaysForAcceptedAndEndedLinks(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	repo.listed, repo.accepted, repo.ended = []*Invitation{{ID: "open"}}, []*Invitation{{ID: "taken"}}, []*Invitation{{ID: "gone"}}
	got, err := svc.List(t.Context(), "actor")
	require.NoError(t, err)
	assert.Equal(t, &InvitationList{Invitations: repo.listed, Accepted: repo.accepted, Ended: repo.ended}, got)
	assert.Equal(t, svc.now().Add(-30*24*time.Hour), repo.historySince)
}

func TestInvitationService_GrantProjects_ReadsEveryRoleOnceAndGroupsByWorkspace(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	repo.projects = []InvitationProject{{WorkspaceID: "ws-1", ID: "p-1", Name: "Website relaunch"}, {WorkspaceID: "ws-2", ID: "p-2", Name: "Billing API"}, {WorkspaceID: "ws-1", ID: "p-3", Name: "Mobile app"}}
	invitation := &Invitation{Grants: []*InvitationGrant{{WorkspaceID: "ws-1", RoleIDs: []string{"r-client", "r-reviewer"}}, {WorkspaceID: "ws-2", RoleID: "r-junior"}}}

	got, err := svc.GrantProjects(t.Context(), invitation)

	require.NoError(t, err)
	assert.Equal(t, [][]string{{"r-client", "r-reviewer", "r-junior"}}, repo.projectReads)
	assert.Equal(t, []InvitationProject{repo.projects[0], repo.projects[2]}, got["ws-1"])
	assert.Equal(t, []InvitationProject{repo.projects[1]}, got["ws-2"])
}

func TestInvitationService_GrantProjects_ReadFails_ReturnsTheError(t *testing.T) {
	t.Parallel()
	svc, repo := newInvitationServiceFixture()
	repo.projectsErr = errors.New("disk gone")

	_, err := svc.GrantProjects(t.Context(), &Invitation{Grants: []*InvitationGrant{{WorkspaceID: "ws-1", RoleID: "r-client"}}})

	require.ErrorIs(t, err, repo.projectsErr)
}

func TestInvitationService_InstanceName_IsTheHostOfItsURL(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]string{"https://nexul.example.com/": "nexul.example.com", "https://nexul.example.com:8443": "nexul.example.com:8443", "": ""} {
		svc := NewInvitationService(&invitationRepoFake{}, invitationURLFake{url: url})
		assert.Equal(t, want, svc.InstanceName(t.Context()), url)
	}
}
