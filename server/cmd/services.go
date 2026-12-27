package main

import (
	"context"
	"errors"
	"log/slog"

	"net/http"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/botwebhook"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/collab"
	"github.com/otal-labs/nexul/internal/connectors"
	cfoauth "github.com/otal-labs/nexul/internal/connectors/cloudflare"
	githuboauth "github.com/otal-labs/nexul/internal/connectors/github"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/dns/cloudflare"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/exports"
	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/gitprovider/gitea"
	"github.com/otal-labs/nexul/internal/gitprovider/github"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/imports"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/mcp/outbound"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/newservice"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/turns"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/plays/traces"
	"github.com/otal-labs/nexul/internal/presence"
	"github.com/otal-labs/nexul/internal/push"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/t3client"
	"github.com/otal-labs/nexul/internal/t3clientv2"
	"github.com/otal-labs/nexul/internal/t3rpc"
	"github.com/otal-labs/nexul/internal/templates"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/toolservers"
	"github.com/otal-labs/nexul/internal/topology"
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/voice"
	"github.com/otal-labs/nexul/internal/welcome"
	"github.com/otal-labs/nexul/internal/workspace"
)

// coreServices bundles every wired domain service so later startup phases take one param instead of dozens.
type coreServices struct {
	accessSvc      *access.Service
	docsSvc        *docs.Service
	memoriesSvc    *memories.Service
	attachmentsSvc *attachments.Service
	collabHub      *collab.Hub
	notesHub       *collab.Hub
	ticketsHub     *collab.Hub

	ticketsSvc  *tickets.Service
	mentionsSvc *mentions.Service
	topoSvc     *topology.Service
	deploySvc   *deploy.Service
	reviewSvc   *codereview.Service

	automationsSvc        *automations.Service
	automationVersionsSvc *automations.VersionsService
	automationSecretsSvc  *automations.SecretsService
	automationSeeder      *automations.Seeder
	automationRunsSvc     *automations.RunsService
	automationHostsSvc    *automations.HostsService

	authSvc           *auth.Service
	authHandler       *auth.Handler
	invitationSvc     *tenancy.InvitationService
	invitationHandler *tenancy.InvitationHandler

	secretManagers    *secretref.Managers
	secretCache       *secretref.Cache
	connectorsSvc     *connectors.Service
	connectorsHandler *connectors.Handler

	machines   *storage.MachinesRepo
	dnsSvc     *dns.Service
	dnsHandler *dns.Handler

	pairingSvc     *pairing.Service
	harnesses      harness.Registry
	computers      *runnerComputers
	runRules       *runRules
	presenceKeeper *presence.Keeper
	pairingHandler *pairing.Handler

	rolesSvc *roles.Service
	playsSvc *plays.Service
	// playsRunner is wired in wireLiveHubAndAgent: it needs the agent pipeline, which needs the live hub.
	playsRunner *plays.Runner

	chatSvc             *chat.Service
	botwebhookSvc       *botwebhook.Service
	calendarSvc         *calendar.Service
	crashIntakeSvc      *crashintake.Service
	issueSyncSvc        *issuesync.Service
	secretScanSvc       *secretscan.Service
	stackSyncSvc        *stacksync.Service
	newServiceSvc       *newservice.Service
	importsSvc          *imports.Service
	exportsSvc          *exports.Service
	voiceSvc            *voice.Service
	voiceSweeps         voiceSweeps
	voiceHandler        *voice.Handler
	transcriptsSvc      *transcripts.Service
	workspaceLinks      workspaceLinks
	voiceWebhookHandler *voice.WebhookHandler

	tenancySvc   *tenancy.Service
	workspaceSvc *workspace.Service
	templatesSvc *templates.Service
	licenseSvc   *license.Service
	ssoSvc       *sso.Service
	ssoHandler   *sso.Handler
	brandingSvc  *branding.Service
	auditlogSvc  *auditlog.Service
	emailSvc     *email.Service
	backupsSvc   *backups.Service
	// searchIndexSvc is search by meaning: its one address, the indexing and the query side (ADR 0550).
	searchIndexSvc *searchindex.Service
	traceSvc       *traces.Service

	gitRouter         gitProviderRouter
	repoHooks         repoWebhooks
	repositoryScanner repositoryScanner
	repositorySvc     *repository.Service

	integrationsSvc *integrations.Service
	gitHostsSvc     *githosts.Service
	gitHostEvents   *gitea.Translator
	// privateTargets is the Owner's switch every outbound post a person aims dials by (ADR 0306).
	privateTargets *integrations.PrivateTargets
	mcpServersSvc  *toolservers.Service

	notifSvc   *workspace.NotificationService
	pushSender *push.Sender

	welcomeSvc *welcome.Service
}

// wireCoreServices constructs every domain service; order matters since some close cycles via Set*/gateway calls.
func wireCoreServices(cfg *config.Config, store *storage.Store, encKey []byte, bus *inprocess.Bus, logger *slog.Logger) *coreServices {
	accessSvc := access.NewService(store.Access, accessUsers{store.Users})
	attachmentsSvc := attachments.NewService(store.Attachments, accessSvc, memoryAttachmentsAccessGate{memories: store.Memories, access: accessSvc})
	attachmentsSvc.SetTicketAccess(projectEntityGate{access: accessSvc, projects: store.Projects, tickets: store.Tickets})
	docsSvc := docs.NewService(store.Docs, accessSvc, docsAttachmentsGate{svc: attachmentsSvc})
	docsSvc.SetPublishing(docs.Publishing{Repo: store.Docs, Links: store.Docs, Files: publicDocFiles{repo: store.Attachments}, InstanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL})

	// The hub relays/persists Y.js updates and commits via the docs use-case layer (ADR 0017 seam, collab never imports docs).
	collabHub := collab.NewHub(logger, store.Collab, accessSvc, collabDocWriter{docsSvc}, permissions.DocsWrite, permissions.DocsRead)
	docsSvc.SetLiveSessions(collabHub)
	ticketsSvc := tickets.NewService(store.Tickets, store.Statuses, workspaceUserStore{users: store.Users})
	ticketsSvc.SetTicketTypes(store.TicketTypes)
	ticketsSvc.SetGate(accessSvc)
	ticketsSvc.SetViews(store.Tickets)
	ticketsSvc.SetFields(store.Tickets)
	ticketsSvc.SetVisuals(store.Tickets)
	ticketsSvc.SetMerges(store.Tickets)
	ticketsSvc.SetSourceDocs(ticketSourceDocs{svc: docsSvc})
	recordDocs := releaseDocs{
		docs: docsSvc, stored: store.Docs, access: accessSvc, projects: store.Projects, members: workspaceMembersStore{members: store.WorkspaceMembers},
	}
	ticketsSvc.SetReleases(store.Tickets, recordDocs)
	mentionsSvc := mentions.New(mentions.Config{
		Tickets:     mentionTicketSource{repo: store.Tickets},
		Docs:        mentionDocSource{repo: store.Docs},
		Statuses:    mentionStatusSource{repo: store.Statuses},
		Access:      accessSvc,
		Projects:    mentionProjectSource{repo: store.Projects},
		TicketTypes: mentionTicketTypeSource{repo: store.TicketTypes},
	})
	secretManagers := secretref.NewManagers(logger, serverManagerSetups(cfg)...)
	secretCache := secretref.NewCache(secretManagers, nil)
	// Consumers read app configs with references resolved; the connectors service keeps the raw store and never writes a resolved value.
	appConfigs := connectors.ResolvedAppConfigs{AppConfigStore: store.ConnectorAppConfig, Secrets: secretCache}
	secretManagers.SetOnRejected(func(ctx context.Context, scheme string) {
		if err := bus.Publish(ctx, secretref.TopicTokenRejected, secretref.TokenRejectedEvent{Source: secretref.SourceServer, Manager: scheme}); err != nil {
			logger.Warn("bus publish failed", "topic", secretref.TopicTokenRejected, "error", err)
		}
	})
	// Built before dnsSvc since dns's Cloudflare token comes from connectorsSvc; livekit gets a Verifier, not OAuth.
	connectorsRegistry := connectors.Registry()
	wireConnectorOAuth(connectorsRegistry, store, appConfigs)
	connectorsSvc := connectors.NewService(connectors.Config{
		Store:          store.Connectors,
		AppConfigStore: store.ConnectorAppConfig,
		Gate:           accessSvc,
		Active:         activeAccount(store.Users),
		Settings:       dnsSettingsAdapter{store.Settings},
		Registry:       connectorsRegistry,
		Managers:       secretManagers,
		Secrets:        secretCache,
	})
	connectorsHandler := connectors.NewHandler(connectorsSvc)
	emailSvc := email.NewService(email.Config{
		Repo: store.Email, Connector: emailConnectorFields{svc: connectorsSvc}, Gate: accessSvc, Access: accessSvc,
		InstanceURL: instanceURLString(dnsSettingsAdapter{store.Settings}.GetInstanceURL), Logger: logger,
	})
	// One App for both routers, so an installation token minted for a webhook serves the next scan too.
	githubApps := &github.AppCache{Reresolve: secretCache.Refresh}
	githubScope := &githubInstallationScope{appConfigs: appConfigs, projects: store.Projects}
	privateTargets := integrations.NewPrivateTargets(store.PrivateNetwork, accessSvc, logger)
	hosts := &gitHosts{hosts: store.GitHosts, projects: store.Projects, refuse: netguard.Outbound(privateTargets.DestinationsAllowed)}
	repoHooks := repoWebhooks{
		git:         gitProviderRouter{workspace: store.Projects, connectors: connectorsSvc, appConfigs: appConfigs, apps: githubApps, scope: githubScope, hosts: hosts},
		instanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL,
		secret:      githubWebhookSecret(cfg.AuthSecret),
		openPRs:     store.Tickets.ListOpenPRNumbers,
		bus:         bus,
		attached:    store.Projects,
		hostSecret:  gitHostWebhookSecret(cfg.AuthSecret),
		turns:       &turns.Turns{},
	}
	projects := hookedProjects{Repo: store.Projects, hooks: repoHooks, scope: githubScope}
	ticketsSvc.SetPRStates(ticketPRStates{git: repoHooks.git})
	ticketsSvc.SetProjectRepos(projectRepoLookup{projects: store.Projects})
	ticketsSvc.SetPRReviews(ticketPRHost{git: repoHooks.git, gate: projectEntityGate{access: accessSvc, projects: store.Projects, tickets: store.Tickets}}, store.Tickets)
	topoSvc := topology.NewService(store.Topology)
	deploySvc := deploy.NewService(store.Deploys, store.Stacks, store.Services, deployProjectStore{projects: projects})
	topoSvc.SetGate(accessSvc)
	topoSvc.SetScope(topologyScope{stacks: store.Stacks, services: store.Services, dns: store.DNS, access: accessSvc})
	deploySvc.SetGate(accessSvc)
	deploySvc.SetStackReaders(stackReaders(accessSvc, store))
	deploySvc.SetOutageRepo(store.Outages)
	deploySvc.SetErrorRateRepo(store.ErrorRate)
	deploySvc.SetDegradedRepo(store.Degraded)
	deploySvc.SetChecks(store.StackChecks, deploy.NewProber(), dnsSettingsAdapter{store.Settings}.GetInstanceURL)
	deploySvc.SetStatusPages(store.StatusPages)
	ticketsSvc.SetBoards(store.FeedbackBoards, encKey, dnsSettingsAdapter{store.Settings}.GetInstanceURL)
	ticketsSvc.SetBoardMail(emailSvc)
	deploySvc.SetStackWatchRepo(store.StackWatchers)
	runbookReach := runbookAccess{access: accessSvc, projects: store.Projects, members: workspaceMembersStore{members: store.WorkspaceMembers}}
	deploySvc.SetRunbooks(store.StackRunbooks, runbookReach)
	deploySvc.SetCredentials(store.StackCredentials)
	reviewSvc := codereview.NewService(store.CodeReviews)
	reviewSvc.SetGate(projectEntityGate{access: accessSvc, projects: store.Projects, tickets: store.Tickets})
	reviewSvc.SetHeads(reviewHeads{git: repoHooks.git})
	automationsSvc := automations.NewService(store.Automations, accessSvc)
	// DefaultDefinitions supplies the board pair's bundled default automation code.
	automationVersionsSvc := automations.NewVersionsService(store.AutomationVersions, store.Automations, accessSvc)
	automationSecretsSvc := automations.NewSecretsService(store.AutomationSecrets, accessSvc)
	automationsSvc.SetSecrets(automationSecretsSvc)
	automationsSvc.SetEventScopes(eventcatalog.Lacks)
	automationSeeder := automations.NewSeeder(store.Automations, automationVersionsSvc, automations.DefaultDefinitions(), store.EventWorkspaces, tenancy.DefaultWorkspaceID, logger)
	automationRunsSvc := automations.NewRunsService(store.AutomationRuns, store.Automations, accessSvc)
	if cfg.DevLogin {
		logger.Warn("DEV AUTH BYPASS ENABLED — /auth/dev-login mints sessions with no GitHub round trip; never set NEXUL_DEV_LOGIN in production")
	}
	settings := &addressedSettings{SettingsRepo: store.Settings}
	authSvc := auth.NewService(auth.Config{
		Secret:              []byte(cfg.AuthSecret),
		SPAOrigin:           cfg.SPAOrigin,
		Users:               store.Users,
		OAuthHandoffs:       store.OAuthHandoffs,
		Allowlist:           store.Allowlist,
		Settings:            settings,
		PATs:                store.PATs,
		AccessReview:        store.Users,
		ReviewSignOffs:      store.Users,
		Approvals:           store.ToolApprovals,
		OAuthClients:        store.OAuthClients,
		Sessions:            store.Sessions,
		ConnectorApps:       connectorAppSeederGate{store: store.ConnectorAppConfig},
		GitHubApp:           githubAppVerifierGate{hc: &http.Client{Timeout: 15 * time.Second}},
		GitHubManifest:      githubManifestConverter{client: githubapp.ManifestClient{Client: &http.Client{Timeout: 15 * time.Second}}},
		GitHubManifestStore: store.GitHubManifests,
		DevLogin:            cfg.DevLogin,
		SetupCodes:          store.SetupCodes,
		ConnectCodes:        store.ConnectCodes,
		OwnerLinks:          ownerLinks{store: store},
		EnrollDir:           filepath.Join(filepath.Dir(cfg.DBPath), "enroll"),
		Local:               cfg.Local,
		Permissions:         accessSvc,
		Projects:            accessSvc,
		GitHubLinks:         store.GitHubUserLinks,
		Passkeys:            store.Passkeys,
		Secrets:             secretCache,
	})
	authHandler := auth.NewHandler(authSvc)
	invitationSvc := tenancy.NewInvitationService(store.Invitations, authSvc)
	invitationSvc.SetMailer(emailSvc)
	invitationHandler := tenancy.NewInvitationHandler(invitationSvc)
	authSvc.SetInvitationGate(invitationAuthGate{svc: invitationSvc})
	tunnelRouting := &turns.Turns{}
	dnsSvc := dns.NewService(dns.Config{
		Repo: store.DNS,
		NewProvider: func(_ context.Context, token string) (dns.DNSProvider, error) {
			return cloudflare.New(token, cloudflare.WithReresolve(secretCache.Refresh)), nil
		},
		NewTunnelProvider: func(_ context.Context, token, accountID string) (dns.TunnelProvider, error) {
			return cloudflare.New(token, cloudflare.WithAccountID(accountID), cloudflare.WithRouting(tunnelRouting), cloudflare.WithReresolve(secretCache.Refresh)), nil
		},
		NewAccessProvider: func(_ context.Context, token, accountID string) (dns.AccessProvider, error) {
			return cloudflare.New(token, cloudflare.WithAccountID(accountID), cloudflare.WithReresolve(secretCache.Refresh)), nil
		},
		Tokens:         dnsCloudflareTokenAdapter{connectors: connectorsSvc},
		EncryptionKey:  encKey,
		Settings:       dnsSettingsAdapter{store.Settings},
		Provisioner:    dnsProvisioner{deploy: deploySvc},
		Containers:     dnsContainerLookupAdapter{deploy: deploySvc},
		InstanceOrigin: instanceOrigin(cfg.HTTPAddr),
		Placement:      dnsInstancePlacement{runners: store.Runners, machines: store.Machines},
	})
	dnsSvc.SetGate(accessSvc)
	settings.changed = func(ctx context.Context) {
		// The address is saved; a gateway that misses it now gets it with its machine's next connect.
		if err := dnsSvc.SyncAllRoutes(asServer(ctx)); err != nil {
			logger.Warn("gateways not told the instance's new address", "error", err)
		}
	}
	dnsHandler := dns.NewHandler(dnsSvc)
	// deploy needs dns, dns needs deploy's Containers/Provisioner, so neither builds the other in its constructor.
	deploySvc.SetGatewayLookup(deployGatewayLookupAdapter{dns: dnsSvc})
	deploySvc.SetExposureManager(deployExposureAdapter{dns: dnsSvc})
	deploySvc.SetGatewayJoin(deployGatewayJoinAdapter{dns: dnsSvc})
	deploySvc.SetRequestCounts(deployRequestSourcesAdapter{dns: dnsSvc}, store.RequestMinutes)
	deploySvc.SetStats(store.ServiceStats, bus)
	deploySvc.SetGatewayAdopter(deployGatewayAdopterAdapter{dns: dnsSvc})
	// One client per harness kind; the real ones talk to the user's own machines, never reachable in tests.
	computers := &runnerComputers{}
	rules := &runRules{}
	harnessHTTP := harnessHTTPClient(computers)
	var pairingSvc *pairing.Service // constructed below; a harness only moves a computer once requests start flowing
	harnesses := harnessRegistry(t3rpc.Options{Logger: logger, HTTPClient: harnessHTTP}, func(ctx context.Context, s harness.Session, to harness.Kind) error {
		return pairingSvc.SwitchHarness(ctx, s, to)
	})
	var presenceKeeper *presence.Keeper // constructed below; pairing only fires the callback after requests start flowing
	pairingSvc = pairing.NewService(pairing.Config{
		Repo:               store.Pairing,
		Harnesses:          harnesses,
		EncryptionKey:      encKey,
		OnComputersChanged: func(userID string) { presenceKeeper.Refresh(userID) },
		Tunnels:            pairingTunnels{dns: dnsSvc},
		Bus:                bus,
		Tokens:             pairingMCPTokens{auth: authSvc},
		Instance:           dnsSettingsAdapter{store.Settings},
		Projects:           accessSvc,
		Runners:            computers,
		Containers:         computers,
		ComputerAccess:     accessSvc,
		Repositories:       pairingProjectRemotes{projects: store.Projects},
		Cloner:             computers,
		Restarter:          computers,
		Tools:              computers,
		Identities:         pairingGitIdentities{auth: authSvc},
		Shells:             computers,
		RunTokens:          pairingMCPTokens{auth: authSvc},
		Rules:              rules,
		RuleKeeper:         computers,
		TokenKeeper:        computers,
		Active:             activeAccount(store.Users),
	})
	presenceKeeper = presence.New(presence.Config{
		Sessions:  pairingSvc.ActiveSessions,
		Harnesses: harnesses,
		Logger:    logger,
		OnState:   pairingSvc.PublishPresence,
	})
	pairingHandler := pairing.NewHandler(pairingSvc)
	// tenancy and roles need each other, so roles starts with a nil member gate, closed via SetMemberGate below.
	rolesSvc := roles.NewService(store.Roles, nil)
	chatSvc := chat.NewService(store.Chat, chatThreadGate{projectEntityGate{access: accessSvc, projects: store.Projects, tickets: store.Tickets}})
	chatSvc.SetBus(bus)
	// voice never imports chat or connectors directly (ADR 0017); ephemeral occupancy publishes onto bus, not the outbox.
	voiceSvc := voice.NewService(voice.Config{
		Conversations: voiceConversations{svc: chatSvc, repo: store.Chat, users: store.Users},
		Credentials:   voiceCredentials{svc: connectorsSvc, reresolve: secretCache.Refresh},
		Users:         voiceUserNames{users: store.Users},
		Bus:           bus,
	})
	voiceHandler := voice.NewHandler(voiceSvc)
	voiceWebhookHandler := voice.NewWebhookHandler(voiceSvc, voiceCredentials{svc: connectorsSvc, reresolve: secretCache.Refresh}, logger)
	playsSvc := plays.NewService(store.Plays, accessSvc)
	playsSvc.SetComputerAccess(pairingSvc)
	tenancySvc := tenancy.NewService(store.Workspaces, store.WorkspaceMembers, store.WorkspaceInvites, roleGate{svc: rolesSvc}, accessSvc, roleNameGate{svc: rolesSvc}, accessSvc, allowlistGate{svc: authSvc}, userLookupGate{svc: authSvc}, channelGate{svc: chatSvc}, workspaceDefaultsGate{plays: playsSvc, automations: automationSeeder, roles: rolesSvc}, accountGate{svc: authSvc, presence: presenceKeeper})
	tenancySvc.SetProjects(tenancyProjectGate{projects: store.Projects, access: accessSvc})
	rolesSvc.SetMemberGate(roleMemberGate{svc: tenancySvc})
	mentionsSvc.SetPeople(mentionPeopleSource{svc: tenancySvc})
	rolesSvc.SetPermissionGate(accessSvc)
	invitationSvc.SetRoleGrants(roleNameGate{svc: rolesSvc}, accessSvc)
	authSvc.SetDefaultWorkspace(defaultWorkspaceGate{svc: tenancySvc})
	authSvc.SetPendingInviteResolver(pendingInviteResolverGate{svc: tenancySvc})
	workspaceSvc := workspace.NewService(projects, store.Categories, store.TicketTypes, store.Statuses, accessSvc, workspaceGate{svc: tenancySvc})
	repoHooks.repos = workspaceSvc
	workspaceSvc.SetTicketProjects(workspaceTicketProjects{tickets: store.Tickets})
	workspaceSvc.SetShipped(store.Shipped, accessSvc)
	workspaceSvc.SetProjectReaders(projectReaders(accessSvc, store))
	memoriesSvc := memories.NewService(store.Memories, accessSvc, memoriesProjectLookup{projects: store.Projects}, memoriesAttachmentsGate{svc: attachmentsSvc})
	memoriesSvc.SetDocLookup(memoriesDocLookup{docs: store.Docs, projects: store.Projects})
	memoriesSvc.SetTicketLookup(memoriesTicketLookup{tickets: ticketsSvc, projects: store.Projects})
	templatesSvc := wireTemplates(store, accessSvc, memoriesSvc, tenancySvc, playsSvc, workspaceSvc, rolesSvc)
	// HasPermission's role-mask layer needs both roles and tenancy, wired only after the cycle above closes.
	accessSvc.SetRoles(store.WorkspaceMembers)
	accessSvc.SetDocWorkspaces(accessDocWorkspaceResolver{docs: store.Docs})
	accessSvc.SetStackScopes(accessStackScopes{stacks: store.Stacks})
	accessSvc.SetCommits(store.Commits(), store.FenceOn(storage.AccessPeopleWrites...))
	accessSvc.SetScopes(accessScopes{projects: store.Projects, members: store.WorkspaceMembers})
	accessSvc.SetPlayWorkspaces(accessPlayWorkspaceResolver{plays: store.Plays})
	accessSvc.SetRoleWorkspaces(accessRoleWorkspaceResolver{roles: store.Roles})
	accessSvc.SetChannelWorkspaces(accessChannelWorkspaceResolver{chat: store.Chat})
	accessSvc.SetNames(accessNames{store: store})
	accessSvc.SetInstanceAreas(tenancy.DefaultWorkspaceID, connectors.Areas(connectorsRegistry))
	accessSvc.SetComputers(store.Access)
	accessSvc.SetMachines(accessMachines{machines: store.Machines})
	docsSvc.SetClarifyGate(clarifyPlayGate{access: accessSvc, plays: store.Plays, projects: store.Projects})
	docsSvc.SetRunningPlays(store.PlayTrails)
	docsSvc.SetPrivateRuns(store.PlayTrails)
	ticketsSvc.SetRunningPlays(store.PlayTrails)
	// accessSvc.Can already matches chat.DocAccess's shape (ADR 0017 seam), so it wires in directly.
	chatSvc.SetDocAccess(accessSvc)
	chatSvc.SetReviewFolders(docsSvc)
	chatSvc.SetGate(accessSvc)
	chatSvc.SetMembership(membershipGate{members: store.WorkspaceMembers})
	chatSvc.SetStanding(accessSvc)
	chatSvc.SetPullRequests(chatPullRequests{gate: projectEntityGate{access: accessSvc, projects: store.Projects, tickets: store.Tickets}})
	chatSvc.SetTicketRefs(chatTicketRefs{gate: projectEntityGate{access: accessSvc, projects: store.Projects, tickets: store.Tickets}})
	attachmentsSvc.SetConversations(chatAttachmentConversations{svc: chatSvc, gate: accessSvc})
	botwebhookSvc := botwebhook.NewService(botwebhook.Config{
		Repo: store.Botwebhooks, Gate: accessSvc, Conversations: botwebhookConversations{svc: chatSvc}, Instance: dnsSettingsAdapter{store.Settings},
		Poster: botwebhookPoster{svc: chatSvc, users: store.Users}, People: botwebhookPeople{conversations: store.Chat, members: store.WorkspaceMembers, users: authSvc},
		Messages: botwebhookMessages{chat: store.Chat}, Mailbox: botwebhookMailbox{svc: emailSvc}, Files: botwebhookFiles{svc: attachmentsSvc},
	})
	emailSvc.SetChannels(mailChannels{bots: botwebhookSvc})
	calendarSvc := calendar.NewService(calendar.Config{
		Repo: store.Meetings, Gate: accessSvc, Channels: calendarChannels{svc: chatSvc}, Members: workspaceMembersStore{members: store.WorkspaceMembers},
		People: bookingPeople{users: store.Users}, Mailer: bookingMailer{svc: emailSvc},
		BotCheck: bookingBotCheck{svc: connectorsSvc}, InstanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL, BookingKey: crypto.DeriveKey("nexul booking key:" + cfg.AuthSecret),
		Feeds: store.Meetings, Reach: accessSvc,
	})
	transcriptsSvc := transcripts.NewService(transcripts.Config{
		Repo: store.CallTranscripts, Calls: transcriptCalls{credentials: voiceCredentials{svc: connectorsSvc, reresolve: secretCache.Refresh}, log: logger},
		Threads: transcriptThreads{svc: chatSvc}, Meetings: transcriptMeetings{calendar: calendarSvc, chat: chatSvc},
		Users: voiceUserNames{users: store.Users}, Owners: accessSvc, Speech: transcripts.NewSpeechClient(), Secrets: secretCache, Log: logger,
		Summaries: transcriptSummaries{chat: chatSvc, plays: playsSvc, pairing: pairingSvc, tickets: store.Tickets, docs: store.Docs},
	})
	computers.notes.Store(transcriptsSvc)
	mentionsSvc.SetNamed(searchSources(deploySvc, automationsSvc, chatSvc, memoriesSvc, calendarSvc, store, accessSvc))
	// A note's file is its only stored state, so its live rooms keep theirs in memory; readers never join (ADR 0110).
	notesHub := collab.NewHub(logger, collab.NewMemoryStore(), collabNoteRooms{chatSvc}, collabNoteRooms{chatSvc}, permissions.TicketsWrite, permissions.TicketsWrite)
	chatSvc.SetNoteLive(notesHub)
	// A ticket's body is its only stored state, so its live rooms keep theirs in memory like a note's.
	ticketsHub := collab.NewHub(logger, collab.NewMemoryStore(), collabTicketRooms{ticketsSvc}, ticketsSvc, permissions.TicketsWrite, permissions.TicketsRead)
	ticketsSvc.SetLiveSessions(ticketsHub)
	ticketsSvc.SetProjectPeople(ticketProjectPeople{users: userLookupGate{svc: authSvc}, access: accessSvc})
	ticketsSvc.SetSourceMessages(ticketMessages{chat: chatSvc, files: attachmentsSvc, users: store.Users, workspaces: store.Workspaces, projects: store.Projects})
	ticketsSvc.SetTesting(tickets.Testing{
		Stages:  ticketStages{statuses: store.Statuses},
		Threads: ticketThreads{chat: chatSvc, projects: store.Projects},
		Targets: ticketTestTargets{deploy: deploySvc},
		Traces:  attachmentsSvc,
		// A result's screenshots are read as its tester, so one on a ticket they cannot read is no screenshot.
		Screenshots: attachmentsSvc,
	})
	ticketsSvc.SetEvidence(tickets.EvidenceSources{Store: store.Tickets, Checks: ticketChecks{reviews: reviewSvc}})
	ticketsSvc.SetCIReports(store.Tickets)
	ticketsSvc.SetIntake(store.Tickets, intakeDesk{desk: issueDesk{tickets: ticketsSvc, statuses: store.Statuses, types: store.TicketTypes}, files: attachmentsSvc},
		dnsSettingsAdapter{store.Settings}.GetInstanceURL)
	crashDesk := crashTicketDesk{tickets: ticketsSvc, chat: chatSvc, statuses: store.Statuses, types: store.TicketTypes, projects: store.Projects, users: store.Users, merges: store.Tickets}
	deploySvc.SetCrashTickets(crashDesk, store.CrashTickets)
	deploySvc.SetCrashNotices(crashNoticeDesk{chat: chatSvc, bots: botwebhookSvc, tickets: ticketsSvc, projects: store.Projects, workspaces: store.Workspaces, users: store.Users, instance: dnsSettingsAdapter{store.Settings}})
	// gitRouter resolves per-repo since different projects' repos can live on different git hosts.
	gitRouter := gitProviderRouter{workspace: workspaceSvc, connectors: connectorsSvc, appConfigs: appConfigs, apps: githubApps, scope: githubScope, hosts: hosts}
	deploySvc.SetCatalog(store.Stacks)
	deploySvc.SetCampaigns(store.Campaigns, campaignAccess{runbookAccess: runbookReach, plays: store.Plays, who: accessSvc})
	deploySvc.SetOwnership(store.StackOwnership, ownershipPeople{users: userLookupGate{svc: authSvc}, access: accessSvc, repo: store.StackOwnership, projects: store.Projects, members: store.WorkspaceMembers, roles: store.Roles}, codeOwnersReader{git: gitRouter})
	deploySvc.SetOnCall(store.OnCall)
	computers.tokens = cloneTokens{repos: workspaceSvc, access: accessSvc, git: gitRouter}
	docsSvc.SetMirror(store.Docs, docsMirrorTargets{checks: accessSvc, projects: store.Projects, members: workspaceMembersStore{members: store.WorkspaceMembers}}, docs.GitPusher{Remote: docsMirrorRemote(gitRouter), Key: crypto.DeriveKey("nexul docs mirror:" + cfg.AuthSecret)})
	repoScanner := newRepositoryScanner(gitRouter, appConfigs)
	emailSvc.SetDesk(mailDesk{desk: issueDesk{tickets: ticketsSvc, statuses: store.Statuses, types: store.TicketTypes}, files: attachmentsSvc, chat: chatSvc, projects: store.Projects, merges: store.Tickets})
	crashIntakeSvc := crashintake.NewService(
		crashIntakeDesk{tickets: ticketsSvc, statuses: store.Statuses, types: store.TicketTypes, comments: crashDesk, chat: chatSvc, projects: store.Projects},
		crashIntakeNotes{tickets: ticketsSvc, chat: chatSvc, projects: store.Projects, users: store.Users},
		gitRouter, logger).WithErrors(store.ErrorGroups, errorStacks{deploy: deploySvc, deploys: store.Deploys}, dnsSettingsAdapter{store.Settings}.GetInstanceURL)
	importsSvc := imports.NewService(imports.Deps{
		Repo:     store.Imports,
		Owners:   accessSvc,
		Projects: importProjects{projects: store.Projects},
		Board:    importBoard{svc: workspaceSvc},
		People:   importPeople{store: store.Imports, projects: store.Projects, access: accessSvc},
		Desk:     importDesk{tickets: ticketsSvc, chat: chatSvc, attachments: attachmentsSvc, types: store.TicketTypes, projects: store.Projects},
		Shelf:    importShelf{docs: docsSvc, attachments: attachmentsSvc},
		Fit:      richtext.Fit,
		Chat:     importChat{chat: chatSvc},
		Uploads:  filepath.Join(filepath.Dir(cfg.DBPath), "imports"),
		Sources:  importSources(gitRouter, workspaceSvc, store.IssueSync),
		Log:      logger,
	})
	exportsSvc := exports.NewService(exports.Deps{
		Repo: store.ProjectExports, Reader: store.ProjectExports, Gate: accessSvc,
		Dir: filepath.Join(filepath.Dir(cfg.DBPath), "exports"), Log: logger,
	})
	githubPeople := newGitHubPeople(authSvc, appConfigs)
	repositorySvc := repository.NewService(repository.Config{
		Gate:          accessSvc,
		People:        githubPeople,
		Hosts:         hosts,
		Installations: repoScanner,
		Accounts:      repoScanner,
		Store:         store.GitHubInstallations,
	})
	githubScope.repos = repositorySvc
	gitHostsSvc := githosts.NewService(store.GitHosts, accessSvc, hosts)
	integrationsSvc := integrations.NewService(integrations.Config{
		Installs:   store.IntegrationInstalls,
		Tokens:     store.IntegrationTokens,
		Subs:       store.IntegrationSubs,
		Deliveries: store.IntegrationDeliveries,
		Schemas:    store.EventSchemas,
		Audit:      store.Audit,
		Retention:  store.EventRetention,
		// The daily sweep deletes error groups too, so a quiet stack's stale ones go without a loop of their own.
		ErrorRetention:    crashintake.Retention,
		DocTrashRetention: docs.TrashRetention,
		Perms:             accessSvc,
		Owners:            accessSvc,
		Topics:            eventcatalog.Permissions(),
		EventScopes:       eventcatalog.Lacks,
		Events:            store.Outbox,
	})
	// RequireScope is injected as a function value rather than automations importing integrations (ADR 0017 seam rule).
	automationsSvc.SetGateway(integrations.RequireScope, integrations.ResolveScopes)
	// Its own key, derived from the auth secret, signs the tokens host workers dial in with.
	automationHostsSvc := automations.NewHostsService(store.AutomationHosts, store.Automations, crypto.DeriveKey("nexul automations host token key:"+cfg.AuthSecret)).
		WithGate(accessSvc).
		WithInstanceURL(dnsSettingsAdapter{store.Settings}).
		WithEnrollDir(filepath.Join(filepath.Dir(cfg.DBPath), "enroll"))
	automationsSvc.SetHosts(automationHostsSvc)
	automationSeeder.SetHosts(automationHostsSvc)

	notifSvc := workspace.NewNotificationService(store.Notifications, workspaceUserStore{users: store.Users}, workspaceMembersStore{members: store.WorkspaceMembers}, notificationPermissionGate{svc: accessSvc}, store.Projects).
		WithDocWatchers(docWatchersAdapter{repo: store.Docs}).
		WithStackUnwatchers(store.StackWatchers).
		WithTokenAudience(accessSvc).
		WithMailPreferences(mailPreferences{svc: emailSvc}).
		WithDestinations(store.Destinations, accessSvc, destinationPlaces{stacks: store.Stacks, projects: store.Projects}, workspaceLinks{workspaces: store.Workspaces, instance: dnsSettingsAdapter{store.Settings}}, workspace.NewDestinationClient(netguard.Outbound(privateTargets.DestinationsAllowed)), netguard.Outbound(privateTargets.DestinationsAllowed))
	notifSvc.SetTicketProjects(workspaceTicketProjects{tickets: store.Tickets})
	notifSvc.WithThreadSubjects(threadSubjects{chat: store.Chat, tickets: store.Tickets, docs: store.Docs})
	notifSvc.WithShippedDigest(store.Shipped, accessSvc)
	notifSvc.WithBus(bus)
	licenseSvc := license.NewService(store.License, dnsSettingsAdapter{store.Settings}.GetInstanceURL).WithGate(accessSvc)
	brandingSvc := branding.NewService(store.Branding, licenseSvc).WithGate(accessSvc)
	pushSender := push.New(push.Config{
		Tokens:      store.Sessions,
		Workspaces:  pushWorkspaceNamer{workspaces: store.Workspaces},
		Instance:    dnsSettingsAdapter{store.Settings},
		ProductName: brandingSvc.ProductName,
		Logger:      logger,
	})

	welcomeSvc := newWelcomeService(store, authSvc)
	authSvc.SetWelcome(welcomeProgress{svc: welcomeSvc})
	tenancySvc.SetTeamProgress(teamProgress{welcome: welcomeSvc, invitations: store.Invitations})
	ssoSvc := sso.NewService(sso.Config{
		Repo: store.SSO, SAML: store.SSO, Accounts: store.SSO, Moves: store.SSO, Licenses: licenseSvc, Gate: accessSvc, Secrets: secretCache,
		InstanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL, OwnerHasPasskey: authSvc.InstanceOwnerHasPasskey,
		InstanceOwners: accessSvc.InstanceOwners, Secret: []byte(cfg.AuthSecret),
		MayGive: mayGiveJoinRole(tenancySvc),
	})
	authSvc.SetSSOOnly(ssoSvc.OnlySSO)
	auditlogSvc := auditlog.NewService(auditlog.Config{
		Repo: store.AuditSettings, Queue: store.AuditStream, Licenses: licenseSvc, Gate: accessSvc, Secrets: secretCache,
		InstanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL, Changed: store.CommitsTo(storage.AuditStreamingReads...).Next,
	})
	store.SetAuditStreaming(auditlogSvc.Streaming)
	backupsSvc := backups.NewService(backups.Config{
		Repo: store.Backups, Files: store.BackupFiles(cfg.DBPath), Gate: accessSvc, Secrets: secretCache, Token: auth.TokenNameFromCtx, TokenRevoked: authSvc.ProposerGone, Version: version.Version, Log: logger,
	})
	searchIndexSvc := searchindex.NewService(searchindex.Config{Repo: store.SearchIndex, Owners: accessSvc, Secrets: secretCache, Log: logger})
	ticketsSvc.SetMeaning(searchIndexSvc)
	docsSvc.SetMeaning(searchIndexSvc)
	mentionsSvc.SetCloseness(searchCloseness{index: searchIndexSvc, tickets: ticketsSvc, docs: docsSvc})
	out := &coreServices{
		backupsSvc: backupsSvc,
		mcpServersSvc: toolservers.NewService(store.MCPServers, accessSvc, playWorkspaces{store.Plays}, secretCache,
			outbound.New(netguard.Outbound(privateTargets.DestinationsAllowed), logger), dnsSettingsAdapter{store.Settings}.GetInstanceURL),
		searchIndexSvc: searchIndexSvc,
		traceSvc: traces.NewService(traces.Config{
			Repo: store.PlayTraces, Trails: store.PlayTrails, Gate: accessSvc, Store: logStore(cfg), Log: logger,
		}),
		welcomeSvc:     welcomeSvc,
		accessSvc:      accessSvc,
		docsSvc:        docsSvc,
		memoriesSvc:    memoriesSvc,
		attachmentsSvc: attachmentsSvc,
		collabHub:      collabHub,
		notesHub:       notesHub,
		ticketsHub:     ticketsHub,

		ticketsSvc:  ticketsSvc,
		mentionsSvc: mentionsSvc,
		topoSvc:     topoSvc,
		deploySvc:   deploySvc,
		reviewSvc:   reviewSvc,

		automationsSvc:        automationsSvc,
		automationVersionsSvc: automationVersionsSvc,
		automationSecretsSvc:  automationSecretsSvc,
		automationSeeder:      automationSeeder,
		automationRunsSvc:     automationRunsSvc,
		automationHostsSvc:    automationHostsSvc,

		authSvc:           authSvc,
		authHandler:       authHandler,
		invitationSvc:     invitationSvc,
		invitationHandler: invitationHandler,

		secretManagers:    secretManagers,
		secretCache:       secretCache,
		connectorsSvc:     connectorsSvc,
		connectorsHandler: connectorsHandler,
		emailSvc:          emailSvc,

		dnsSvc:     dnsSvc,
		machines:   store.Machines,
		dnsHandler: dnsHandler,

		pairingSvc:     pairingSvc,
		harnesses:      harnesses,
		computers:      computers,
		runRules:       rules,
		presenceKeeper: presenceKeeper,
		pairingHandler: pairingHandler,

		rolesSvc: rolesSvc,
		playsSvc: playsSvc,

		chatSvc:             chatSvc,
		botwebhookSvc:       botwebhookSvc,
		calendarSvc:         calendarSvc,
		importsSvc:          importsSvc,
		exportsSvc:          exportsSvc,
		crashIntakeSvc:      crashIntakeSvc,
		issueSyncSvc:        issuesync.New(issueSyncDeps(store, ticketsSvc, chatSvc, workspaceSvc, accessSvc, gitRouter, appConfigs)),
		stackSyncSvc:        stacksync.New(stackSyncDeps(store, accessSvc, workspaceSvc, gitRouter, deploySvc, dnsSvc)),
		newServiceSvc:       newservice.New(newServiceDeps(store, accessSvc, workspaceSvc, repositorySvc, githubPeople, gitRouter, deploySvc, dnsSvc)),
		secretScanSvc:       secretscan.New(secretScanDeps(store, accessSvc, workspaceSvc, gitRouter, crashDesk)),
		voiceSvc:            voiceSvc,
		transcriptsSvc:      transcriptsSvc,
		workspaceLinks:      workspaceLinks{workspaces: store.Workspaces, instance: dnsSettingsAdapter{store.Settings}},
		voiceSweeps:         voiceSweeps{chat: store.Chat, projects: store.Projects, docs: store.Docs},
		voiceHandler:        voiceHandler,
		voiceWebhookHandler: voiceWebhookHandler,

		tenancySvc:   tenancySvc,
		workspaceSvc: workspaceSvc,
		templatesSvc: templatesSvc,
		licenseSvc:   licenseSvc,
		ssoSvc:       ssoSvc,
		ssoHandler:   sso.NewHandler(ssoSvc, authHandler),
		brandingSvc:  brandingSvc,
		auditlogSvc:  auditlogSvc,

		gitRouter:         gitRouter,
		repoHooks:         repoHooks,
		repositoryScanner: repoScanner,
		repositorySvc:     repositorySvc,

		integrationsSvc: integrationsSvc,
		gitHostsSvc:     gitHostsSvc,
		gitHostEvents: gitea.NewTranslator(gitHostAttachments{RepoMatcher: workspaceSvc, repos: store.Projects, hosts: hosts}, store.Outbox,
			prTicketResolver{repoWorkspace: store.EventWorkspaces, tickets: ticketsSvc, merges: store.Tickets}, gitHostChecks{reviews: reviewSvc}, store.GitHostDeliveries),
		privateTargets: privateTargets,

		notifSvc:   notifSvc,
		pushSender: pushSender,
	}
	// The runner is built after these services, so the episode reads ask it once it exists.
	deploySvc.SetEpisodes(store.Episodes, episodeRuns{svc: out})
	deploySvc.SetRetrospectives(retroDocs{recordDocs})
	docsSvc.SetRetrospectives(docRetrospectives{deploy: deploySvc})
	return out
}

// harnessRegistry holds one client per kind; a protocol-1 computer whose T3 Code moved on switches through moved (ADR 0113).
func harnessRegistry(opts t3rpc.Options, moved func(ctx context.Context, s harness.Session, to harness.Kind) error) harness.Registry {
	v2 := t3clientv2.NewHarness(opts)
	return harness.Registry{
		harness.KindT3Code:   harness.Forward(t3client.NewHarness(opts), v2, moved),
		harness.KindT3CodeV2: v2,
	}
}

// activeAccount says whether an account may still act; one that is gone may not.
func activeAccount(users *storage.UsersRepo) func(context.Context, string) (bool, error) {
	return func(ctx context.Context, userID string) (bool, error) {
		u, err := users.GetUserByID(ctx, userID)
		if errors.Is(err, apperrs.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return u.AccountStatus == "" || u.AccountStatus == auth.AccountActive, nil
	}
}

// wireConnectorOAuth attaches OAuth clients/verifiers to registry entries that need one; others keep the nil default.
func wireConnectorOAuth(registry []connectors.Connector, store *storage.Store, appConfigs connectors.AppConfigStore) {
	for i, c := range registry {
		if c.ID == "github" {
			registry[i].OAuth = githuboauth.New("github", appConfigs, dnsSettingsAdapter{store.Settings}, nil)
		}
		if c.ID == "cloudflare" {
			registry[i].OAuth = cfoauth.New("cloudflare", appConfigs, dnsSettingsAdapter{store.Settings}, nil)
			registry[i].Verify = cfoauth.NewTokenVerifier(nil)
		}
		if c.ID == "livekit" {
			registry[i].Verify = livekitVerifier{}
		}
		if c.ID == emailConnector {
			registry[i].Verify = emailVerifier{}
		}
		if c.ID == turnstileConnector {
			registry[i].Verify = turnstileVerifier{}
		}
	}
}
