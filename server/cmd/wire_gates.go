package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"net/http"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/presence"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
)

// allowlistGate adapts auth's sign-in allowlist to tenancy's AllowlistGate seam (ADR 0017: tenancy never imports auth).
type allowlistGate struct {
	svc *auth.Service
}

func (g allowlistGate) IsAllowlisted(ctx context.Context, login string) (bool, error) {
	return g.svc.IsLoginAllowlisted(ctx, login)
}

// userLookupGate adapts auth's user lookups to tenancy's UserLookupGate seam (ADR 0017: tenancy never imports auth).
type userLookupGate struct {
	svc *auth.Service
}

func (g userLookupGate) UserIDForLogin(ctx context.Context, login string) (string, bool, error) {
	return g.svc.UserIDForLogin(ctx, login)
}

func (g userLookupGate) LoginForUserID(ctx context.Context, userID string) (string, error) {
	u, err := g.svc.GetUserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return u.Login, nil
}

// accountGate adapts auth's registered accounts to tenancy's AccountGate seam (ADR 0017: tenancy never imports auth).
type accountGate struct {
	svc      *auth.Service
	presence *presence.Keeper
}

// Presence reads online from the live-events sockets, since last_active_at is only written once an hour.
func (g accountGate) Presence(ctx context.Context) (map[string]bool, map[string]time.Time, error) {
	seen, err := g.svc.LastSeen(ctx)
	if err != nil {
		return nil, nil, err
	}
	return g.presence.Online(), seen, nil
}

func (g accountGate) ListAccounts(ctx context.Context) ([]*tenancy.TeamAccount, error) {
	users, err := g.svc.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	providers, err := g.svc.SignInProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*tenancy.TeamAccount, 0, len(users))
	for _, u := range users {
		a := toTeamAccount(u)
		for _, identity := range providers[u.ID] {
			a.Providers = append(a.Providers, string(identity.Provider))
			if identity.Username == "" {
				continue
			}
			if a.Usernames == nil {
				a.Usernames = map[string]string{}
			}
			a.Usernames[string(identity.Provider)] = identity.Username
		}
		out = append(out, a)
	}
	return out, nil
}

func (g accountGate) Account(ctx context.Context, userID string) (*tenancy.TeamAccount, error) {
	u, err := g.svc.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return toTeamAccount(u), nil
}

func (g accountGate) Picture(ctx context.Context, userID string) (string, error) {
	return g.svc.UserPicture(ctx, userID)
}

func toTeamAccount(u *auth.User) *tenancy.TeamAccount {
	status := u.AccountStatus
	if status == "" {
		status = auth.AccountActive
	}
	a := &tenancy.TeamAccount{
		ID: u.ID, Login: u.Login, Name: u.Name, AvatarURL: u.AvatarURL,
		Status: string(status), CreatedAt: u.CreatedAt,
	}
	if u.DisplayName != nil {
		a.DisplayName = *u.DisplayName
	}
	if u.AvatarOverrideURL != nil {
		a.PictureLink = *u.AvatarOverrideURL
	}
	return a
}

// connectorAppSeederGate adapts connectors' app-config store to auth's seam (ADR 0017: auth never imports connectors).
type connectorAppSeederGate struct {
	store connectors.AppConfigStore
}

func (g connectorAppSeederGate) SeedGitHubApp(ctx context.Context, clientID, clientSecret, appSlug string) error {
	return g.store.SetAppConfig(ctx, connectors.AppConfig{
		ConnectorID:  "github",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AppSlug:      appSlug,
	})
}

// githubAppVerifierGate adapts platform/githubapp to auth's seam so Bootstrap never stores an App GitHub doesn't recognise.
type githubAppVerifierGate struct {
	hc *http.Client
}

func (g githubAppVerifierGate) VerifyGitHubApp(ctx context.Context, clientID, clientSecret, appSlug string) error {
	return githubapp.Verify(ctx, g.hc, githubapp.DefaultAPIBase, clientID, clientSecret, appSlug)
}

func (g githubAppVerifierGate) VerifyGitHubAppCheck(ctx context.Context, check, clientID, clientSecret, appSlug string) error {
	return githubapp.VerifyCheck(ctx, g.hc, githubapp.DefaultAPIBase, check, clientID, clientSecret, appSlug)
}

// pendingInviteResolverGate adapts tenancy's ResolvePendingInvites to auth's seam (ADR 0017: auth never imports tenancy).
type pendingInviteResolverGate struct {
	svc *tenancy.Service
}

func (g pendingInviteResolverGate) ResolvePendingInvites(ctx context.Context, login, userID string) error {
	return g.svc.ResolvePendingInvites(ctx, login, userID)
}

// defaultWorkspaceGate adapts tenancy's BindDefaultWorkspaceOwner to auth's seam (ADR 0017: auth never imports tenancy).
type defaultWorkspaceGate struct {
	svc *tenancy.Service
}

func (g defaultWorkspaceGate) BindDefaultWorkspaceOwner(ctx context.Context, userID string) error {
	return g.svc.BindDefaultWorkspaceOwner(ctx, userID)
}

// workspaceGate adapts tenancy's Get to workspace's WorkspaceGate seam (ADR 0017); mirrors deployProjectStore's pattern.
type workspaceGate struct {
	svc *tenancy.Service
}

func (g workspaceGate) WorkspaceExists(ctx context.Context, id string) (bool, error) {
	_, err := g.svc.Get(ctx, id)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// roleGate adapts roles' CreateOwnerRole to tenancy's consumer-side RoleGate seam (ADR 0017: tenancy never imports roles).
type roleGate struct {
	svc *roles.Service
}

func (g roleGate) CreateOwnerRole(ctx context.Context, workspaceID string) (string, error) {
	r, err := g.svc.CreateOwnerRole(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	return r.ID, nil
}

// roleNameGate backs the account row's role badge via tenancy's RoleNameGate seam (ADR 0017).
type roleNameGate struct {
	svc *roles.Service
}

func (g roleNameGate) RoleName(ctx context.Context, workspaceID, roleID string) (string, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return "", err
	}
	return r.Name, nil
}

func (g roleNameGate) IsOwnerRole(ctx context.Context, workspaceID, roleID string) (bool, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return false, err
	}
	return r.IsOwnerRole, nil
}

func (g roleNameGate) ShowLockedActions(ctx context.Context, workspaceID, roleID string) (bool, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return false, err
	}
	return r.ShowLockedActions, nil
}

func (g roleNameGate) RolePermissions(ctx context.Context, workspaceID, roleID string) (permissions.Set, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return nil, err
	}
	return r.Permissions, nil
}

// tenancyProjectGate reads a project's workspace from storage and what someone holds inside it from access, for
// tenancy's Project access use-cases (ADR 0017).
type tenancyProjectGate struct {
	projects *storage.ProjectsRepo
	access   *access.Service
}

func (g tenancyProjectGate) ProjectWorkspace(ctx context.Context, projectID string) (string, error) {
	p, err := g.projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	return p.WorkspaceID, nil
}

func (g tenancyProjectGate) ProjectPermissions(ctx context.Context, userID, projectID string) ([]string, bool) {
	return g.access.ProjectPermissions(ctx, userID, projectID)
}

func (g tenancyProjectGate) ProjectActions(ctx context.Context, userID, workspaceID string) ([]tenancy.MeProject, error) {
	held, err := g.access.ProjectActions(ctx, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]tenancy.MeProject, len(held))
	for i, h := range held {
		out[i] = tenancy.MeProject{ProjectID: h.ProjectID, Actions: h.Actions}
	}
	return out, nil
}

func (g tenancyProjectGate) WorkspaceProjects(ctx context.Context, workspaceID string) ([]string, error) {
	projects, err := g.projects.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	return ids, nil
}

// memoriesProjectLookup reads a project's workspace from storage for memories' ProjectLookup seam (ADR 0017), so a
// new memory can denormalize it.
type memoriesProjectLookup struct {
	projects *storage.ProjectsRepo
}

func (g memoriesProjectLookup) WorkspaceForProject(ctx context.Context, projectID string) (string, error) {
	p, err := g.projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	return p.WorkspaceID, nil
}

func (g memoriesProjectLookup) ProjectName(ctx context.Context, projectID string) (string, error) {
	p, err := g.projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	return p.Name, nil
}

// memoriesDocLookup adapts storage to memories' DocLookup seam (ADR 0017); the caller's read is checked through access.
type memoriesDocLookup struct {
	docs     *storage.DocsRepo
	projects *storage.ProjectsRepo
}

func (g memoriesDocLookup) DocForSource(ctx context.Context, docID string) (memories.DocInfo, error) {
	d, err := g.docs.GetByID(ctx, docID)
	if err != nil {
		return memories.DocInfo{}, err
	}
	p, err := g.projects.Get(ctx, d.ProjectID)
	if err != nil {
		return memories.DocInfo{}, err
	}
	return memories.DocInfo{ProjectID: d.ProjectID, WorkspaceID: p.WorkspaceID, Title: d.Title, UpdatedAt: d.UpdatedAt}, nil
}

// memoriesTicketLookup adapts tickets to memories' TicketLookup seam (ADR 0017); Resolve checks the caller's read.
type memoriesTicketLookup struct {
	tickets  *tickets.Service
	projects *storage.ProjectsRepo
}

func (g memoriesTicketLookup) ResolveTicket(ctx context.Context, idOrKey string) (memories.TicketInfo, error) {
	t, err := g.tickets.Resolve(ctx, "", idOrKey)
	if err != nil {
		return memories.TicketInfo{}, err
	}
	p, err := g.projects.Get(ctx, t.ProjectID)
	if err != nil {
		return memories.TicketInfo{}, err
	}
	return memories.TicketInfo{ID: t.ID, Key: fmt.Sprintf("%s-%d", p.Prefix, t.Number), ProjectID: t.ProjectID}, nil
}

// channelGate adapts chat's EnsureGeneralChannel to tenancy's ChannelGate seam (ADR 0017: tenancy never imports chat).
type channelGate struct {
	svc *chat.Service
}

func (g channelGate) CreateGeneralChannel(ctx context.Context, workspaceID, creatorUserID string) error {
	return g.svc.EnsureGeneralChannel(ctx, workspaceID, creatorUserID)
}

// roleMemberGate adapts tenancy's membership read to roles' MemberGate seam (ADR 0017: roles never imports tenancy).
type roleMemberGate struct {
	svc *tenancy.Service
}

func (g roleMemberGate) RequireMember(ctx context.Context, workspaceID, userID string) error {
	_, err := g.svc.Member(ctx, workspaceID, userID)
	return err
}

func (g roleMemberGate) HolderEvents(ctx context.Context, workspaceID, roleID, actorID string) ([]eventbus.OutboxEvent, error) {
	return g.svc.RoleHolderEvents(ctx, workspaceID, roleID, actorID)
}

// workspaceDefaultsGate seeds a workspace's template roles, default plays and automations for tenancy's DefaultsGate
// seam (ADR 0017).
type workspaceDefaultsGate struct {
	plays       *plays.Service
	automations *automations.Seeder
	roles       *roles.Service
}

func (g workspaceDefaultsGate) SeedWorkspaceDefaults(ctx context.Context, workspaceID string) error {
	if err := g.roles.SeedTemplateRoles(ctx, workspaceID); err != nil {
		return err
	}
	if err := g.plays.SeedDefaults(ctx, workspaceID); err != nil {
		return err
	}
	return g.automations.SeedWorkspace(ctx, workspaceID)
}

// clarifyPlayGate answers docs' Clarify check (ADR 0017): See and Run on the workspace's Clarify play, or plays:run
// workspace-wide while the workspace has none.
type clarifyPlayGate struct {
	access   *access.Service
	plays    *storage.PlaysRepo
	projects *storage.ProjectsRepo
}

func (g clarifyPlayGate) CanRunClarify(ctx context.Context, userID, projectID string) bool {
	p, err := g.projects.Get(ctx, projectID)
	if err != nil {
		return false
	}
	ps, err := g.plays.List(ctx, p.WorkspaceID)
	if err != nil {
		return false
	}
	for _, play := range ps {
		if play.BuiltinKey == plays.ClarifyKey {
			return g.access.HasPermission(ctx, userID, p.WorkspaceID, permissions.PlaysRead, "play", play.ID) &&
				g.access.HasPermission(ctx, userID, p.WorkspaceID, permissions.PlaysRun, "play", play.ID)
		}
	}
	return g.access.HasPermission(ctx, userID, p.WorkspaceID, permissions.PlaysRun, "", "")
}

// notificationPermissionGate adapts access to workspace notifications' PermissionChecker seam (ADR 0017), so a
// notice only reaches someone who may read its subject.
type notificationPermissionGate struct {
	svc *access.Service
}

func (g notificationPermissionGate) CanInProject(ctx context.Context, userID, projectID string, action permissions.Action) bool {
	return g.svc.CanInProject(ctx, userID, projectID, action)
}

func (g notificationPermissionGate) HasPermission(ctx context.Context, userID, workspaceID string, action permissions.Action) bool {
	return g.svc.HasPermission(ctx, userID, workspaceID, action, "", "")
}

func (g notificationPermissionGate) ProjectsAnywhere(ctx context.Context, userID string, action permissions.Action) (workspaceIDs, projectIDs []string, err error) {
	return g.svc.ProjectsAnywhere(ctx, userID, action)
}

func (g notificationPermissionGate) InboxReach(ctx context.Context, userID string) (permissions.InboxReach, error) {
	return g.svc.InboxReach(ctx, userID)
}

func (g notificationPermissionGate) CanReadDoc(ctx context.Context, userID, docID string) bool {
	ok, err := g.svc.Can(ctx, userID, docID, permissions.DocsRead)
	return err == nil && ok
}

func (g notificationPermissionGate) CanReadStack(ctx context.Context, userID, stackID string) bool {
	return g.svc.CanStack(ctx, userID, stackID, permissions.StacksRead)
}

// memoriesAttachmentsGate adapts attachments' owner-copy API to memories' AttachmentsCopier seam (ADR 0017:
// memories never imports attachments), for Clone.
type memoriesAttachmentsGate struct {
	svc *attachments.Service
}

func (g memoriesAttachmentsGate) ListOwnerIDs(ctx context.Context, memoryID string) ([]string, error) {
	return g.svc.ListOwnerAttachmentIDs(ctx, attachments.Owner{MemoryID: memoryID})
}

func (g memoriesAttachmentsGate) CopyOwnerWithIDs(ctx context.Context, fromMemoryID, toMemoryID string, idMap map[string]string) error {
	return g.svc.CopyAttachmentsWithIDs(ctx, attachments.Owner{MemoryID: fromMemoryID}, attachments.Owner{MemoryID: toMemoryID}, idMap)
}

// docsAttachmentsGate is memoriesAttachmentsGate for docs' Clone, keyed by doc id.
type docsAttachmentsGate struct {
	svc *attachments.Service
}

func (g docsAttachmentsGate) ListOwnerIDs(ctx context.Context, docID string) ([]string, error) {
	return g.svc.ListOwnerAttachmentIDs(ctx, attachments.Owner{DocID: docID})
}

func (g docsAttachmentsGate) CopyOwnerWithIDs(ctx context.Context, fromDocID, toDocID string, idMap map[string]string) error {
	return g.svc.CopyAttachmentsWithIDs(ctx, attachments.Owner{DocID: fromDocID}, attachments.Owner{DocID: toDocID}, idMap)
}

// publicDocFiles reads an attachment for a published doc's site, which checks the doc references it and owns it.
type publicDocFiles struct {
	repo *storage.AttachmentsRepo
}

func (f publicDocFiles) PublicFile(ctx context.Context, id string) (*docs.PublicFile, error) {
	a, err := f.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &docs.PublicFile{DocID: a.DocID, Name: a.Name, ContentType: a.ContentType, Data: a.Data}, nil
}

// ticketSourceDocs adapts docs to tickets' source doc check: the doc must exist and the caller must be able to read it.
type ticketSourceDocs struct {
	svc *docs.Service
}

func (g ticketSourceDocs) RequireReadable(ctx context.Context, docID string) error {
	_, err := g.ProjectOf(ctx, docID)
	return err
}

func (g ticketSourceDocs) ProjectOf(ctx context.Context, docID string) (string, error) {
	d, err := g.svc.Get(ctx, docID)
	if err != nil {
		return "", err
	}
	return d.ProjectID, nil
}

// membershipGate adapts tenancy's raw membership store to chat's membership seam (a DM's participants), ADR 0017.
type membershipGate struct {
	members *storage.WorkspaceMembersRepo
}

func (g membershipGate) IsMember(ctx context.Context, userID, workspaceID string) (bool, error) {
	_, err := g.members.Member(ctx, workspaceID, userID)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (g membershipGate) MemberIDs(ctx context.Context, workspaceID string) ([]string, error) {
	members, err := g.members.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	return ids, nil
}

// chatThreadGate checks a ticket thread through its ticket's project and an interview thread through its project.
type chatThreadGate struct {
	projectEntityGate
}

func (g chatThreadGate) RequireProject(ctx context.Context, projectID string, action permissions.Action) error {
	return g.access.RequireProject(ctx, projectID, action)
}

// TicketProjects is the projects RequireTickets lets a thread's ticket through in, for a list that filters in SQL.
func (g chatThreadGate) TicketProjects(ctx context.Context, action permissions.Action) ([]string, bool, error) {
	if identity.Internal(ctx) {
		return nil, true, nil
	}
	return g.access.CallerProjects(ctx, action)
}

// chatAttachmentConversations lets attachments read a conversation-owned file through reading the conversation, and its
// bot managers remove a file mail left there.
type chatAttachmentConversations struct {
	svc  *chat.Service
	gate *access.Service
}

func (g chatAttachmentConversations) RequireFileManager(ctx context.Context, conversationID string) error {
	c, err := g.svc.GetConversation(ctx, conversationID)
	if err != nil {
		return err
	}
	return g.gate.Require(ctx, c.WorkspaceID, permissions.BotwebhookWrite)
}

func (g chatAttachmentConversations) RequireRead(ctx context.Context, conversationID string) error {
	_, err := g.svc.GetConversation(ctx, conversationID)
	return err
}

func (g chatAttachmentConversations) IsNoteFile(ctx context.Context, conversationID, attachmentID string) (bool, error) {
	return g.svc.IsNoteFile(ctx, conversationID, attachmentID)
}

// memoryAttachmentsAccessGate checks a memory's file through its project for attachments' MemoryAccessChecker
// seam (ADR 0017, ADR 0099); the actor comes from ctx, the same one attachments read the user id from.
type memoryAttachmentsAccessGate struct {
	memories *storage.MemoriesRepo
	access   *access.Service
}

func (g memoryAttachmentsAccessGate) Can(ctx context.Context, _, memoryID string, action permissions.Action) (bool, error) {
	m, err := g.memories.GetByID(ctx, memoryID)
	if err != nil {
		return false, err
	}
	err = g.access.RequireProject(ctx, m.ProjectID, action)
	if permissions.Refused(err) {
		return false, nil
	}
	return err == nil, err
}

// githubManifestConverter adapts the generated credentials without returning them through an HTTP response.
type githubManifestConverter struct {
	client githubapp.ManifestClient
}

func (g githubManifestConverter) Convert(ctx context.Context, code string) (auth.GitHubAppCredentials, error) {
	app, err := g.client.Convert(ctx, code)
	if err != nil {
		return auth.GitHubAppCredentials{}, err
	}
	return auth.GitHubAppCredentials{ClientID: app.ClientID, ClientSecret: app.ClientSecret, Slug: app.Slug, PrivateKey: app.PrivateKey}, nil
}

// mayGiveJoinRole holds the role a first single sign-on gives to what the caller choosing it may give anyone.
func mayGiveJoinRole(svc *tenancy.Service) func(context.Context, string) error {
	return func(ctx context.Context, roleID string) error {
		actor, _ := identity.ActorFromCtx(ctx)
		return svc.RequireGivable(ctx, actor.ID, tenancy.DefaultWorkspaceID, []string{roleID})
	}
}
