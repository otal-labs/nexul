package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/botwebhook"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/exports"
	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/gitprovider/gitea"
	"github.com/otal-labs/nexul/internal/imports"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/mcp"
	"github.com/otal-labs/nexul/internal/mcp/composite"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/newservice"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/openapi"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/plays/traces"
	"github.com/otal-labs/nexul/internal/presence"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/templates"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/toolservers"
	"github.com/otal-labs/nexul/internal/topology"
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/welcome"
	"github.com/otal-labs/nexul/internal/workspace"
	"github.com/otal-labs/nexul/server/webui"
)

// pairingPresenceHandler reads the keeper's held-session state for the settings row's status dot — no extra probing.
func pairingPresenceHandler(presenceKeeper *presence.Keeper) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := ""
		if a, ok := identity.ActorFromCtx(r.Context()); ok {
			userID = a.ID
		}
		states := presenceKeeper.Status(userID)
		if states == nil {
			states = map[string]string{}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"computers": states})
	}
}

// liveEventsHandler's socket doubles as the user's harness presence signal for as long as it stays open.
func liveEventsHandler(presenceKeeper *presence.Keeper, liveHub *live.Hub) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userID := currentUserID(r); userID != "" {
			presenceKeeper.Connected(userID)
			defer presenceKeeper.Disconnected(userID)
		}
		liveHub.ServeHTTP(w, r)
	})
}

// buildRoutes wires the HTTP gateway (ADR 0019), the runner and browser WebSockets, the MCP HTTP transport, and the web UI on one listener.
func buildRoutes(cfg *config.Config, bus *inprocess.Bus, store *storage.Store, svc *coreServices, wsHandler *runner.Handler, runnerSvc *runner.Service, runnerHTTP *runner.HTTPHandler, automationsDialin *automations.DialinHandler, liveHub *live.Hub, agentHandler *agent.Handler, logger *slog.Logger) *http.Server {
	apiMux := httpx.NewServeMux()
	mountGateway(apiMux, "/api/docs", docs.NewHandler(svc.docsSvc).Routes())
	mountGateway(apiMux, "/api/memories", memories.NewHandler(svc.memoriesSvc).Routes())
	mountGateway(apiMux, "/api/templates", templates.NewHandler(svc.templatesSvc).Routes())
	mountGateway(apiMux, "/api/attachments", attachments.NewHandler(svc.attachmentsSvc).Routes())
	ticketsHandler := tickets.NewHandler(svc.ticketsSvc)
	mountGateway(apiMux, "/api/tickets", ticketsHandler.Routes())
	mountGateway(apiMux, "/api/ticket-views", ticketsHandler.ViewRoutes())
	mountGateway(apiMux, "/api/ticket-fields", ticketsHandler.FieldRoutes())
	mountGateway(apiMux, "/api/visual", ticketsHandler.VisualRoutes())
	mountGateway(apiMux, "/api/releases", ticketsHandler.ReleaseRoutes())
	mountGateway(apiMux, "/api/crash-reports", crashintake.NewHandler(svc.crashIntakeSvc).Routes())
	errorRoutes := crashintake.NewTrackingHandler(svc.crashIntakeSvc).Routes()
	mountGateway(apiMux, "/api/error-groups", errorRoutes)
	mountGateway(apiMux, "/api/imports", imports.NewHandler(svc.importsSvc).Routes())
	mountGateway(apiMux, "/api/exports", exports.NewHandler(svc.exportsSvc).Routes())
	mountGateway(apiMux, "/api/topology", topology.NewHandler(svc.topoSvc).Routes())
	deployHandler := deploy.NewHandler(svc.deploySvc).Routes()
	mountGateway(apiMux, "/api/deploys", deployHandler)
	mountGateway(apiMux, "/api/stacks", deployHandler)
	mountGateway(apiMux, "/api/previews", deployHandler)
	// Exact patterns, more specific than the "/api/stacks/" subtree the deploy domain claimed above.
	apiMux.Handle("GET /api/stacks/{id}/errors", errorRoutes)
	apiMux.Handle("PUT /api/stacks/{id}/errors", errorRoutes)
	mountGateway(apiMux, "/api/reviews", codereview.NewHandler(svc.reviewSvc).Routes())
	repoGate := projectEntityGate{access: svc.accessSvc, projects: store.Projects, tickets: store.Tickets}
	changeContext := changeContextReader{tickets: svc.ticketsSvc, docs: svc.docsSvc, workspace: svc.workspaceSvc, memories: svc.memoriesSvc}
	mountGateway(apiMux, "/api/repos", gitprovider.NewHandler(svc.gitRouter, repoGate).WithChangeContext(changeContext).Routes())
	mountGateway(apiMux, "/api/repositories", repository.NewHandler(svc.repositorySvc).Routes())
	mountGateway(apiMux, "/api/permissions", access.NewHandler(svc.accessSvc).Routes())
	mentionsRoutes := mentions.NewHandler(svc.mentionsSvc).Routes()
	mountGateway(apiMux, "/api/mentions", mentionsRoutes)
	mountGateway(apiMux, "/api/search", mentionsRoutes)
	workspaceHandler := workspace.NewHandler(svc.workspaceSvc).Routes()
	workspaceRoutes := requireUserID(workspaceHandler)
	mountGateway(apiMux, "/api/projects", workspaceRoutes)
	// Exact pattern, more specific than the "/api/projects/" subtree: what project_get answers, read by the same function.
	projectReader := composite.NewProjectReader(svc.workspaceSvc, svc.ticketsSvc, svc.docsSvc, svc.issueSyncSvc, svc.emailSvc, secretScanReader(svc.secretScanSvc), svc.deploySvc)
	apiMux.Handle("GET /api/projects/{id}/detail", requireUserID(projectDetailHandler(projectReader)))
	mountGateway(apiMux, "/api/categories", workspaceRoutes)
	mountGateway(apiMux, "/api/ticket-types", workspaceRoutes)
	mountGateway(apiMux, "/api/statuses", workspaceRoutes)
	// Not behind requireUserID: a shipped default automation has no creator, and the use-case holds it to its workspace (ADR 0095).
	apiMux.Handle("GET /api/statuses", workspaceHandler)
	tenancyHandler := tenancy.NewHandler(svc.tenancySvc)
	mountGateway(apiMux, "/api/workspaces", requireUserID(tenancyHandler.Routes()))
	mountGateway(apiMux, "/api/team", requireUserID(tenancyHandler.TeamRoutes()))
	mountGateway(apiMux, "/api/people", requireUserID(tenancyHandler.PeopleRoutes()))
	// An exact pattern, more specific than the "/api/projects/" subtree the workspace domain claimed above.
	apiMux.Handle("GET /api/projects/{projectID}/people", requireUserID(tenancyHandler.ProjectPeopleRoutes()))
	mountExact(apiMux, requireUserID(issuesync.NewHandler(svc.issueSyncSvc).Routes()))
	mountExact(apiMux, requireUserID(secretscan.NewHandler(svc.secretScanSvc).Routes()))
	mountExact(apiMux, requireUserID(stacksync.NewHandler(svc.stackSyncSvc).Routes()))
	mountExact(apiMux, requireUserID(newservice.NewHandler(svc.newServiceSvc).Routes()))
	mountGateway(apiMux, "/api/invitations", requireUserID(svc.invitationHandler.Routes()))
	mountGateway(apiMux, "/api/email", requireUserID(email.NewHandler(svc.emailSvc).Routes()))
	emailRoutes := requireUserID(email.NewHandler(svc.emailSvc).Routes())
	apiMux.Handle("GET /api/projects/{id}/mail-address", emailRoutes)
	apiMux.Handle("PUT /api/projects/{id}/mail-address", emailRoutes)
	mountExact(apiMux, requireUserID(ticketsHandler.CIRoutes()))
	boardRoutes := ticketsHandler.Routes()
	apiMux.Handle("GET /api/projects/{id}/feedback-board", boardRoutes)
	apiMux.Handle("PUT /api/projects/{id}/feedback-board", boardRoutes)
	apiMux.Handle("PUT /api/projects/{id}/feedback-board/requests/{request_id}", boardRoutes)
	apiMux.Handle("POST /api/projects/{id}/feedback-board/requests/{request_id}/ticket", boardRoutes)
	mountExact(apiMux, requireUserID(ticketsHandler.IntakeRoutes()))
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/roles", requireUserID(roles.NewHandler(svc.rolesSvc).Routes()))
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/access", access.NewHandler(svc.accessSvc).GridRoutes())
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/plays", plays.NewHandler(svc.playsSvc).Routes())
	mountGateway(apiMux, "/api/plays", plays.NewRunHandler(svc.playsRunner, projectTargets{tickets: svc.ticketsSvc, docs: svc.docsSvc}).Routes())
	mountExact(apiMux, plays.NewHistoryHandler(svc.playsSvc).Routes())
	automationDryRuns := newAutomationDryRuns(svc, store)
	automationsByHand := automations.NewByHandService(svc.automationsSvc, automationsDialin, automationPicks(svc))
	mountGateway(apiMux, "/api/automations", automations.NewHandler(svc.automationsSvc).WithVersions(svc.automationVersionsSvc).WithDryRuns(automationDryRuns).WithByHand(automationsByHand).Routes())
	mountGateway(apiMux, "/api/automation-secrets", automations.NewSecretsHandler(svc.automationSecretsSvc).Routes())
	automationHostsHTTP := automations.NewHostsHandler(svc.automationHostsSvc).WithDryRuns(automationDryRuns)
	mountGateway(apiMux, "/api/automation-hosts", automationHostsHTTP.Routes())
	mountExact(apiMux, automations.NewRunsHandler(svc.automationRunsSvc).Routes())
	mountGateway(apiMux, "/api/auth", svc.authHandler.ProtectedRoutes())
	mountGateway(apiMux, "/api/setup", svc.authHandler.SetupRoutes())
	runnerRoutes := runnerHTTP.Routes()
	mountGateway(apiMux, "/api/runners", runnerRoutes)
	// Machines live in the runner domain (issue 05); registered as exact patterns since /api/machines/{id}/import
	// (deploy domain, below) shares the prefix.
	apiMux.Handle("GET /api/machines", runnerRoutes)
	apiMux.Handle("PATCH /api/machines/{id}", runnerRoutes)
	apiMux.Handle("DELETE /api/machines/{id}", runnerRoutes)
	apiMux.Handle("POST /api/machines/{id}/discover", runnerRoutes)
	apiMux.Handle("GET /api/machines/{id}/commands", runnerRoutes)
	apiMux.Handle("GET /api/machines/{id}/metrics", runnerRoutes)
	apiMux.Handle("PUT /api/machines/{id}/shell", runnerRoutes)
	apiMux.Handle("POST /api/machines/{id}/import", deployHandler)
	apiMux.Handle("GET /api/machines/deployable", deployHandler)
	// Exact patterns, more specific than the "/api/projects/" subtree the workspace domain claims.
	apiMux.Handle("GET /api/projects/{id}/campaigns", deployHandler)
	apiMux.Handle("GET /api/projects/{id}/on-call", deployHandler)
	apiMux.Handle("PUT /api/projects/{id}/on-call", deployHandler)
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		apiMux.Handle(method+" /api/projects/{id}/on-call/weeks/{week}/offer", deployHandler)
	}
	apiMux.Handle("GET /api/workspaces/{workspaceID}/on-call", deployHandler)
	apiMux.Handle("PUT /api/projects/{id}/campaigns/{rule}", deployHandler)
	apiMux.Handle("GET /api/projects/{id}/status-page", deployHandler)
	apiMux.Handle("PUT /api/projects/{id}/status-page", deployHandler)
	apiMux.Handle("PUT /api/projects/{id}/status-page/incidents/{incident_id}", deployHandler)
	mountGateway(apiMux, "/api/dns", svc.dnsHandler.Routes())
	mountGateway(apiMux, "/api/pairing", svc.pairingHandler.Routes())
	mountGateway(apiMux, "/api/me", welcome.NewHandler(svc.welcomeSvc).Routes())
	apiMux.HandleFunc("GET /api/pairing/presence", pairingPresenceHandler(svc.presenceKeeper))
	mountGateway(apiMux, "/api/connectors", requireUserID(svc.connectorsHandler.Routes()))
	mountGateway(apiMux, "/api/notifications", workspace.NewNotificationHandler(svc.notifSvc, currentUserID).Routes())
	destinationRoutes := workspace.NewDestinationHandler(svc.notifSvc).Routes()
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/notification-destinations", destinationRoutes)
	mountGateway(apiMux, "/api/notification-destinations", destinationRoutes)
	mcpServerRoutes := toolservers.NewHandler(svc.mcpServersSvc).Routes()
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/mcp-servers", mcpServerRoutes)
	mountGateway(apiMux, "/api/mcp-servers", mcpServerRoutes)
	gitHostRoutes := githosts.NewHandler(svc.gitHostsSvc).Routes()
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/git-hosts", gitHostRoutes)
	mountGateway(apiMux, "/api/git-hosts", gitHostRoutes)
	mountGateway(apiMux, "/api/chat", requireUserID(chat.NewHandler(svc.chatSvc, svc.ticketsSvc).Routes()))
	mountGateway(apiMux, "/api/voice", requireUserID(svc.voiceHandler.Routes()))
	mountExact(apiMux, transcripts.NewHandler(svc.transcriptsSvc).Routes())
	botwebhookRoutes := botwebhook.NewHandler(svc.botwebhookSvc).Routes()
	mountGateway(apiMux, "/api/conversations", botwebhookRoutes)
	mountGateway(apiMux, "/api/botwebhooks", botwebhookRoutes)
	calendarHandler := calendar.NewHandler(svc.calendarSvc)
	calendarRoutes := calendarHandler.Routes()
	mountGateway(apiMux, "/api/workspaces/{workspaceID}/meetings", calendarRoutes)
	mountGateway(apiMux, "/api/meetings", calendarRoutes)
	mountGateway(apiMux, "/api/booking-page", calendarHandler.BookingRoutes())
	mountGateway(apiMux, "/api/calendar-feed", calendarHandler.FeedRoutes())
	mountGateway(apiMux, "/api/agent", agentHandler.Routes())
	integrationsRoutes := integrations.NewHandler(svc.integrationsSvc).Routes()
	mountGateway(apiMux, "/api/integrations", integrationsRoutes)
	mountGateway(apiMux, "/api/events", integrationsRoutes)
	mountGateway(apiMux, "/api/audit", integrationsRoutes)
	// The web UI's console errors and uncaught exceptions ride the server's logger into the same sinks (ADR 0008).
	apiMux.Handle("POST /api/logs", logging.BrowserHandler(logger, currentUserID))
	apiMux.HandleFunc("GET /api/version", versionHandler(runnerSvc))
	apiMux.HandleFunc("GET /api/instance/upgrade", instanceUpgradeGetHandler(runnerSvc))
	apiMux.HandleFunc("POST /api/instance/upgrade", instanceUpgradePostHandler(runnerSvc))
	apiMux.HandleFunc("GET /api/instance/logs", instanceLogsHandler(runnerSvc))
	mountExact(apiMux, license.NewHandler(svc.licenseSvc).Routes())
	mountExact(apiMux, traces.NewHandler(svc.traceSvc).Routes())
	mountExact(apiMux, deploy.NewHandler(svc.deploySvc).ScanSwitchRoutes())
	mountExact(apiMux, integrations.NewPrivateTargetsHandler(svc.privateTargets).Routes())
	mountExact(apiMux, deadletter.NewHandler(deadletter.NewService(store.DeadLetters, bus, svc.accessSvc, svc.accessSvc, payloadReader(svc, store))).Routes())
	mountExact(apiMux, svc.ssoHandler.Routes())
	mountExact(apiMux, branding.NewHandler(svc.brandingSvc).Routes())
	mountExact(apiMux, auditlog.NewHandler(svc.auditlogSvc).Routes())
	mountExact(apiMux, backups.NewHandler(svc.backupsSvc).Routes())
	mountExact(apiMux, searchindex.NewHandler(svc.searchIndexSvc).Routes())

	spec := openapi.New(openapi.Info{Title: "Nexul API", Version: "v1"})
	spec.AddSecuritySchemes()

	mcpOptions := mcp.RegistryOptions{
		Docs:          svc.docsSvc,
		Attachments:   svc.attachmentsSvc,
		Memories:      svc.memoriesSvc,
		Templates:     svc.templatesSvc,
		Tickets:       svc.ticketsSvc,
		Topology:      svc.topoSvc,
		Deploy:        svc.deploySvc,
		Reviews:       svc.reviewSvc,
		Workspace:     svc.workspaceSvc,
		IssueSync:     svc.issueSyncSvc,
		SecretScan:    svc.secretScanSvc,
		StackSync:     svc.stackSyncSvc,
		NewService:    svc.newServiceSvc,
		Notifications: svc.notifSvc,
		Git:           svc.gitRouter,
		ChangeContext: changeContext,
		GitGate:       repoGate,
		Repository:    svc.repositorySvc,
		Runner:        runnerSvc,
		License:       svc.licenseSvc,
		SSO:           svc.ssoSvc,
		Branding:      svc.brandingSvc,
		AuditLog:      svc.auditlogSvc,
		Email:         svc.emailSvc,
		Backups:       svc.backupsSvc,
		PlayTraces:    svc.traceSvc,
		ImageScans:    svc.deploySvc,
		Hosts: map[string]composite.HostKind{
			"runner":      runnerHostKind{svc: runnerSvc},
			"automations": automationsHostKind{svc: svc.automationHostsSvc},
			"machine":     machineHostKind{svc: runnerSvc},
		},
		DNS:                svc.dnsSvc,
		Automations:        svc.automationsSvc,
		AutomationRuns:     svc.automationRunsSvc,
		AutomationVersions: svc.automationVersionsSvc,
		AutomationSecrets:  svc.automationSecretsSvc,
		AutomationDryRuns:  automationDryRuns,
		AutomationsByHand:  automationsByHand,
		Access:             svc.accessSvc,
		Auth:               svc.authSvc,
		Invitations:        svc.invitationSvc,
		Workspaces:         svc.tenancySvc,
		Roles:              svc.rolesSvc,
		Mentions:           svc.mentionsSvc,
		Chat:               svc.chatSvc,
		Botwebhooks:        svc.botwebhookSvc,
		Errors:             svc.crashIntakeSvc,
		Imports:            svc.importsSvc,
		Exports:            svc.exportsSvc,
		Calendar:           svc.calendarSvc,
		Transcripts:        svc.transcriptsSvc,
		Plays:              svc.playsSvc,
		PlayRuns:           svc.playsRunner,
		Pairing:            svc.pairingSvc,
		DeadLetter:         store.DeadLetters,
		DeadLetterReads:    payloadReader(svc, store),
		Deliveries:         svc.integrationsSvc,
		Publisher:          bus,
		Logger:             logger,
		InstanceURL:        dnsSettingsAdapter{store.Settings}.GetInstanceURL,
		Audit:              svc.integrationsSvc.AuditTool(resolveAuditActor),
		Gate:               svc.authSvc.Gate,
		Outside:            svc.mcpServersSvc,
	}
	// A token asking before any tool asks before every outside one (auth's gate knows none of them), so one name is
	// enough for someone who wants to be asked about those alone.
	svc.authSvc.SetAskableTools(append(mcp.AskableTools(mcpOptions), outsideToolsName))
	mcpServer := mcp.New(mcpOptions)

	httpMux := httpx.NewServeMux()
	// A route with no session reads a code or a token, so its body is capped before anyone is known (the larger ones,
	// such as mail and CI reports, set their own cap).
	stranger := func(h http.Handler) http.Handler { return httpx.LimitBody(httpx.StrangerBody, h) }
	authPublic := stranger(svc.authHandler.Routes())
	mountGateway(httpMux, "/auth", authPublic)
	httpMux.Handle("/auth/connectors/", svc.connectorsHandler.PublicRoutes())
	ssoPublic := svc.ssoHandler.PublicRoutes()
	httpMux.Handle("GET /auth/oidc", ssoPublic)
	httpMux.Handle("GET /auth/oidc/callback", ssoPublic)
	httpMux.Handle("GET /api/auth/sso", ssoPublic)
	httpMux.Handle("GET /auth/saml", ssoPublic)
	httpMux.Handle("POST /auth/saml/acs", ssoPublic)
	httpMux.Handle("GET /auth/saml/metadata", ssoPublic)
	// A machine holds no session: these authenticate with an enrollment code or the runner's own credential.
	runnerPublic := stranger(runnerHTTP.PublicRoutes())
	httpMux.Handle("GET /api/runners/download/{target}", runnerPublic)
	httpMux.Handle("POST /api/runners/enroll", runnerPublic)
	httpMux.Handle("POST /api/runners/self/remove", runnerPublic)
	automationHostsPublic := stranger(automationHostsHTTP.PublicRoutes())
	httpMux.Handle("POST /api/automation-hosts/enroll", automationHostsPublic)
	httpMux.Handle("POST /api/automation-hosts/self/remove", automationHostsPublic)
	httpMux.Handle("GET /api/automation-hosts/self/assignments", automationHostsPublic)
	httpMux.Handle("POST /api/automation-hosts/self/logs", automationHostsPublic)
	httpMux.Handle("POST /api/automation-hosts/self/managers", automationHostsPublic)
	// Without stranger's cap, since a report holds logs and bodies: the handler reads none of it before it knows the host.
	httpMux.Handle("POST /api/automation-hosts/self/dry-runs/{id}", automationHostsHTTP.PublicRoutes())
	httpMux.Handle("GET /api/automation-hosts/self/workspace", automationHostsPublic)
	viewAs := withViewAs(svc.tenancySvc, svc.authSvc)
	userAuth := func(h http.Handler) http.Handler { return svc.authSvc.RequireAuth(viewAs(withIdentity(h))) }
	// Without this, these fall through to the /api/ catch-all below and 401 before reaching the handler.
	httpMux.HandleFunc("GET /api/about", aboutHandler)
	// nexul upgrade polls it from the host to tell a server that reads its migrated database from one that only serves pages.
	httpMux.HandleFunc("GET /readyz", readyHandler(store.Ready, logger))
	// Every route a stranger reaches with no credential shares one gate: one budget per address, one ceiling, uncached
	// and unindexed answers, and a body capped and read whole before it holds a place (ADR 0255, ADR 0270).
	publicGate := publicweb.NewGate()
	// A browser uploads a crash report without the page's credentials, so the route checks none (ADR 0198).
	httpMux.Handle("POST /api/browser-reports", publicGate.WrapUpload(logging.MaxBrowserBody, logging.CrashReportHandler(logger).ServeHTTP))
	// An outside job pings its heartbeat check with only the token in the path (ADR 0240).
	heartbeats := deploy.NewHeartbeatHandler(svc.deploySvc)
	httpMux.Handle("GET /api/heartbeats/{token}", heartbeats)
	httpMux.Handle("POST /api/heartbeats/{token}", heartbeats)
	// A calendar app fetches a person's feed with no session: the secret in the path is the credential (ADR 0264).
	httpMux.Handle("GET /api/calendar-feeds/{file}", calendar.NewFeedHandler(svc.calendarSvc))
	// Visitors book without an account; a booking's own link carries its token in the body, never the path (ADR 0217).
	bookingPublic := calendar.NewHandler(svc.calendarSvc).PublicBookingRoutes()
	httpMux.Handle("GET /api/booking-pages/{slug}", publicGate.Wrap(bookingPublic.ServeHTTP))
	httpMux.Handle("POST /api/booking-pages/{slug}/bookings", publicGate.WrapUpload(calendar.PublicBody, bookingPublic.ServeHTTP))
	httpMux.Handle("POST /api/bookings/{id}/view", publicGate.WrapUpload(calendar.PublicBody, bookingPublic.ServeHTTP))
	httpMux.Handle("POST /api/bookings/{id}/cancel", publicGate.WrapUpload(calendar.PublicBody, bookingPublic.ServeHTTP))
	httpMux.Handle("POST /api/bookings/{id}/reschedule", publicGate.WrapUpload(calendar.PublicBody, bookingPublic.ServeHTTP))
	// A doc site and a status page are for anyone: no session, cookie or audit of the signed-in API reaches them.
	httpMux.Handle("/pub/", docs.NewPublicHandler(svc.docsSvc, publicGate, logger).Routes())
	// A sleeping branch copy's gateway sends its visitors here; the request wakes it and gets the waiting page (ADR 0420).
	asleep := deploy.NewAsleepHandler(svc.deploySvc, publicGate, logger).Routes()
	httpMux.Handle(deploy.AsleepPath+"{container}", asleep)
	httpMux.Handle(deploy.AsleepPath+"{container}/{proof}", asleep)
	// A preview's gateway asks here before it lets a visitor through, and the visitor's browser is let in here (ADR 0422).
	previewLogin := deploy.NewPreviewLoginHandler(svc.deploySvc, publicGate, logger).Routes()
	httpMux.Handle(deploy.PreviewLoginPath+"{container}/{host}", previewLogin)
	httpMux.Handle(deploy.PreviewEnterRoute+"{container}/{host}", previewLogin)
	httpMux.Handle("GET /pub/status/{site}", deploy.NewStatusPageHandler(svc.deploySvc, publicGate, logger).Routes())
	// An agent on a computer reads its install steps with only the one-time token in the path (ADR 0295).
	httpMux.Handle("GET "+runner.ComputerStepsPath+"{token}", publicGate.Wrap(runnerPublic.ServeHTTP))
	// A feedback board takes a stranger's posts too, so its writes spend the same gate as every public read (ADR 0287).
	httpMux.Handle("/pub/feedback/", tickets.NewBoardHandler(svc.ticketsSvc, publicGate, logger).Routes())
	// A stranger's report through a project's intake form files a ticket the same gate admits (ADR 0300).
	intakeHandler := tickets.NewIntakeHandler(svc.ticketsSvc, publicGate, logger).Routes()
	httpMux.Handle("GET /pub/intake/{site}", intakeHandler)
	httpMux.Handle("POST /pub/intake/{site}", intakeHandler)
	httpMux.Handle("GET /pub/intake/{site}/widget.js", intakeHandler)
	brandingPublic := branding.NewHandler(svc.brandingSvc).PublicRoutes()
	httpMux.Handle("GET /api/branding", brandingPublic)
	httpMux.Handle("GET /api/branding/logo", brandingPublic)
	httpMux.Handle("GET /api/auth/bootstrap-status", authPublic)
	httpMux.Handle("POST /api/setup/unlock", authPublic)
	httpMux.Handle("POST /api/auth/connect-codes/exchange", authPublic)
	httpMux.Handle("POST /api/auth/owner-links/redeem", authPublic)
	httpMux.Handle("POST /api/auth/passkeys/login/start", authPublic)
	httpMux.Handle("POST /api/auth/passkeys/login/finish", authPublic)
	// Bootstrap lives on the public mux but needs the setup pass, so only session/PAT/pass auth wraps it.
	httpMux.Handle("POST /api/auth/bootstrap", userAuth(authPublic))
	httpMux.Handle("POST /api/auth/bootstrap/verify", userAuth(authPublic))
	httpMux.Handle("POST /api/invitations/preview", stranger(svc.invitationHandler.PublicRoutes()))
	// Whoever a missed-item mail reached turns it off from its link, signed in or not.
	httpMux.Handle("POST /api/email/unsubscribe", stranger(email.NewHandler(svc.emailSvc).PublicRoutes()))
	// A mail relay holds no session: each mail is signed with the inbound secret instead (ADR 0243).
	httpMux.Handle("POST /api/inbound-email", email.NewHandler(svc.emailSvc).PublicRoutes())
	// CI sends its test reports with a project's report token alone, never a session (ADR 0280).
	httpMux.Handle("POST /api/ci-reports", ticketsHandler.CIReportRoutes())
	httpMux.Handle("POST /api/invitations/oauth", authPublic)
	httpMux.Handle("POST /api/invitations/acceptance", authPublic)
	httpMux.Handle("POST /api/invitations/redeem", authPublic)
	// A stack's token, then automation tokens, then integration tokens, then session/PAT/setup pass — one audit-logged
	// handler underneath all.
	audited := rejectViewAsOffSession(svc.integrationsSvc.AuditLog(resolveAuditActor, apiMux))
	httpMux.Handle("/api/", httpx.Compress(withAccessMemo(svc.accessSvc, svc.deploySvc.CredentialGateway(httpx.RoutesOf(apiMux),
		svc.automationsSvc.RequireAutomation(
			func(h http.Handler) http.Handler { return svc.integrationsSvc.RequireIntegration(userAuth, h) }, audited),
		audited,
	))))
	httpMux.Handle("/ws/events", svc.authSvc.RequireWS(withIdentity(liveEventsHandler(svc.presenceKeeper, liveHub))))
	httpMux.Handle("GET /ws/collab/{id}", svc.authSvc.RequireWS(withIdentity(svc.collabHub)))
	httpMux.Handle("GET /ws/collab/notes/{id}", svc.authSvc.RequireWS(withIdentity(svc.notesHub)))
	httpMux.Handle("GET /ws/collab/tickets/{id}", svc.authSvc.RequireWS(withIdentity(svc.ticketsHub)))
	httpMux.Handle("GET /ws/stacks/{id}/services/{name}/logs", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(deploy.NewHandler(svc.deploySvc).LogsSocket))))
	httpMux.Handle("GET /ws/pairing/computers/{id}/containers/{name}/logs", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(svc.pairingHandler.ContainerLogsSocket))))
	httpMux.Handle("GET /ws/pairing/computers/{id}/runner/logs", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(svc.pairingHandler.RunnerLogsSocket))))
	httpMux.Handle("GET /ws/pairing/commands/{jobID}/output", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(svc.pairingHandler.CommandOutputSocket))))
	httpMux.Handle("GET /ws/runners/commands/{jobID}/output", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(runnerHTTP.CommandOutputSocket))))
	httpMux.Handle("GET /ws/pairing/terminals/{jobID}", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(svc.pairingHandler.TerminalSocket))))
	httpMux.Handle("GET /ws/runners/terminals/{jobID}", svc.authSvc.RequireWS(withIdentity(http.HandlerFunc(runnerHTTP.TerminalSocket))))
	httpMux.Handle("/ws/automations", automationsDialin)
	httpMux.Handle("/ws/runner", wsHandler)
	// A computer's stream authenticates with the runner's own credential, like /ws/runner.
	httpMux.HandleFunc("GET /api/runners/streams/{id}", wsHandler.ServeStream)
	httpMux.Handle("/mcp", httpx.Compress(svc.authSvc.RequireMCPAuth(withMCPIdentity(mcpServer))))
	oauthRoutes := svc.authHandler.OAuthRoutes()
	for _, path := range auth.OAuthPaths {
		httpMux.Handle(path, oauthRoutes)
	}
	// Any other discovery probe, such as OpenID's, gets a clean 404, not the web app's HTML.
	httpMux.Handle("/.well-known/", http.NotFoundHandler())
	httpMux.Handle("/hooks/github", githubWebhooks(cfg.AuthSecret, store, svc.ticketsSvc, svc.workspaceSvc))
	httpMux.Handle("POST "+gitea.HookPath, gitHostWebhooks(cfg.AuthSecret, store, svc.gitRouter.hosts))
	httpMux.Handle("/hooks/livekit", svc.voiceWebhookHandler)
	// The token in the path is the credential, so the route stays outside the audit middleware, which records raw paths.
	httpMux.Handle("POST /api/botwebhooks/{id}/{token}", botwebhook.NewExecuteHandler(svc.botwebhookSvc, logger).Routes())
	// Sentry SDKs post here with the DSN's key, which is the credential, so it sits outside the signed-in gateway.
	httpMux.Handle("POST /api/{number}/envelope/{$}", crashintake.NewEnvelopeHandler(svc.crashIntakeSvc).Routes())
	mountLogsProxy(httpMux, cfg.LogsURL, logger)
	routes := append(httpx.RoutesOf(apiMux), httpx.RoutesOf(httpMux)...)
	registerOpenAPIRoutes(spec, routes)
	httpMux.Handle("/openapi.json", spec.Handler())
	httpMux.Handle("/swagger", spec.Handler())
	httpMux.Handle("/", webui.Handler(webui.Assets(), svc.brandingSvc.Index))
	bounded := httpx.BodyDeadline(httpx.BodyGrace, logging.Observe(logger, httpMux, quietRoutes...))
	return newHTTPServer(cfg.HTTPAddr, httpx.TrustProxies(cfg.TrustedProxies, bounded), logger)
}

// quietRoutes get no line for an ordinary request (ADR 0595): the readiness probe, the log store's own pages, and the
// web app's files.
var quietRoutes = []string{"GET /readyz", "/openobserve/", "/"}

func newHTTPServer(addr string, handler http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		// A kept-alive connection with no next request is closed; a socket or a streamed answer is never idle by this.
		IdleTimeout: 2 * time.Minute,
		// What net/http itself reports, such as a superfluous WriteHeader, reaches the instance's logs, not stderr alone.
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

// shutdownServer gives the HTTP server a bounded window to drain (graceful shutdown).
func shutdownServer(httpServer *http.Server) {
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdown) //nolint:errcheck // past the window the process exits and drops what is left
}

// registerOpenAPIRoutes adds mounted operations and applies the maintained summaries.
func registerOpenAPIRoutes(spec *openapi.Spec, routes []httpx.Route) {
	spec.RegisterMountedRoutes(routes)
	spec.SetTagDescription("auth", "Identity, onboarding, settings, members")
	spec.SetTagDescription("setup", "First run: setup code unlock, instance URL, public address")
	spec.SetTagDescription("docs", "Documents and version history")
	spec.SetTagDescription("attachments", "Files attached to docs and tickets")
	spec.SetTagDescription("tickets", "Tickets and status transitions")
	spec.SetTagDescription("deploys", "Deploy requests and history")
	spec.SetTagDescription("topology", "Topology canvas")
	spec.SetTagDescription("reviews", "Code review records")
	spec.SetTagDescription("repos", "Git provider repos and PRs")
	spec.SetTagDescription("repositories", "Repository scan: deployable candidates from a repo's tree")
	spec.SetTagDescription("permissions", "Document permission grants")
	spec.SetTagDescription("mentions", "Cross-reference mentions and live chips")
	spec.SetTagDescription("projects", "Workspace projects")
	spec.SetTagDescription("workspaces", "Workspaces and membership")
	spec.SetTagDescription("roles", "Workspace roles and permission masks")
	spec.SetTagDescription("automations", "First-party event-driven automations: identity, config, and scoped tokens")
	spec.SetTagDescription("runners", "Runner fleet: enrollment, visibility, and removal")
	spec.SetTagDescription("automation-hosts", "Automations hosts: enrollment, assignments, and removal")
	spec.SetTagDescription("machines", "Machines runners belong to, discovery, and import")
	spec.SetTagDescription("dns", "DNS zones, records, service hostnames, tunnels")
	spec.SetTagDescription("notifications", "Notification inbox")
	spec.SetTagDescription("chat", "Workspace conversations, messages, and unread state")
	spec.SetTagDescription("voice", "Voice channel join tokens and live occupancy")
	spec.SetTagDescription("botwebhooks", "Bots: a conversation's webhook posters, their URLs, deletion, and restore")
	spec.SetTagDescription("calendar", "The workspace calendar: meetings, their invitees and replies, repeats, cancelling and restoring, and booking pages")
	spec.SetTagDescription("agent", "The @Agent chat pipeline's stop control")
	spec.SetTagDescription("integrations", "Integration installs, subscriptions, deliveries")
	spec.SetTagDescription("events", "Published event-schema catalog")
	spec.SetTagDescription("audit", "Audit log, and its enterprise retention and stream settings")
	spec.SetTagDescription("logs", "The instance's logs: the browser log relay into the server's sinks, and reading them back")
	spec.SetTagDescription("sso", "Sign in through the instance's one identity provider, OpenID Connect or SAML, an enterprise feature")
	spec.SetTagDescription("branding", "The instance's own look: product name, logo, accent and an imported VS Code theme, shown only while a license key unlocks it")
	spec.SetTagDescription("license", "The instance's enterprise license key, checked offline against the key built into the binary")
	spec.SetTagDescription("version", "Build version, channel, and update check")
	spec.SetTagDescription("templates", "Instance templates, and cloning or resetting a template at any layer")

	spec.Register("GET", "/api/auth/me", "Current user + onboarding state", "auth")
	spec.Register("POST", "/api/browser-reports", "Log the crash reports a browser uploads for a tab it killed as unresponsive or out of memory, with its JavaScript call stack (public, rate limited)", "logs")
	spec.Register("POST", "/api/logs", "Relay a batch of browser log records (console errors, uncaught exceptions)", "logs")
	spec.Register("GET", "/api/about", "Public: the product name and this build's version, so a client can confirm the address is a Nexul server new enough for it", "version")
	spec.Register("GET", "/api/version", "This build's version, channel, the channel's latest release, and the release notes since this build; ?refresh=1 skips the release cache", "version")
	spec.Register("GET", "/api/instance/upgrade", "Needs instance:read: running version, latest release, and whether an upgrade can start now; ?refresh=1 skips the release cache", "version")
	spec.Register("POST", "/api/instance/upgrade", "Needs instance:write: upgrade the instance to the channel's newest release", "version")
	spec.Register("GET", "/api/instance/logs", "Needs logs:read: the instance's own logs, newest first, filtered by ?source, ?level, ?since, ?until, ?trace_id, ?name and ?text; ?limit (1 to 500, default 100) and ?offset page them, and the until a page returns pins the next one; ?group=patterns counts alike lines as patterns, with ids and numbers masked, rather than listing them; ?group=outliers ranks the fields whose values set failed requests and tool calls apart from the others, or with ?slower_than (such as 500ms) the slow ones", "logs")
	spec.Register("GET", "/api/instance/branding", "Needs instance:read: the saved branding and whether the license key lets it show", "branding")
	spec.Register("PATCH", "/api/instance/branding", "Needs instance:write and a key unlocking branding: product_name, accent (#rrggbb), theme_file (a VS Code color theme's text) or remove_theme; omitted fields keep their value", "branding")
	spec.Register("DELETE", "/api/instance/branding", "Needs instance:write: remove all branding, the logo included", "branding")
	spec.Register("PUT", "/api/instance/branding/logo", "Needs instance:write and a key unlocking branding: the request body is the image, PNG, JPEG, WebP or SVG up to 512 KB", "branding")
	spec.Register("DELETE", "/api/instance/branding/logo", "Needs instance:write: remove the logo", "branding")
	spec.Register("GET", "/api/branding", "Public: the look the web app paints, empty while no key unlocks branding", "branding")
	spec.Register("GET", "/api/branding/logo", "Public: the instance's logo, served sandboxed", "branding")
	spec.Register("GET", "/api/instance/audit", "Needs instance:read: the audit log settings, days kept and the stream destination, and whether the license unlocks them; the stream secret is never returned", "audit")
	spec.Register("PUT", "/api/instance/audit", "Needs instance:write and a license key unlocking audit: retention_days (45 to 1095), stream_url (https), stream_secret (or a secret reference; one is made and returned once as new_secret when none is saved) and stream_enabled; omitted fields keep their value, an empty stream_url removes the destination", "audit")
	spec.Register("DELETE", "/api/instance/audit", "Needs instance:write: remove the audit log settings; rows go back to being kept 45 days and the stream stops", "audit")
	spec.Register("POST", "/api/instance/audit/stream/test", "Needs instance:write and a license key unlocking audit: post one signed sample row to the body's stream_url and stream_secret, or the saved ones, and return the receiver's status; nothing is queued or stored", "audit")
	spec.Register("POST", "/api/instance/audit/stream/retry", "Needs instance:write and a license key unlocking audit: return every dead delivery to pending, for the stream to send again", "audit")
	spec.Register("POST", "/api/instance/audit/stream/rotate-secret", "Needs instance:write and a license key unlocking audit: replace the stream's signing secret with a new one, returned once as new_secret", "audit")
	spec.Register("GET", "/api/instance/license", "Needs instance:read: the enterprise license key's state, who it is for, what it unlocks and when it expires", "license")
	spec.Register("PUT", "/api/instance/license", "Needs instance:write: paste a license key; one for another instance address, with a bad signature or already expired is refused with the reason", "license")
	spec.Register("GET", "/api/instance/sso", "Needs instance:read: the single sign-on provider's settings, whether the license unlocks it and whether its button shows; the client secret is never returned", "sso")
	spec.Register("PUT", "/api/instance/sso", "Needs instance:write and a license key unlocking sso: save the provider; a provider that cannot be reached, a secret reference that does not resolve or only_sso with no Owner passkey is refused with the reason", "sso")
	spec.Register("DELETE", "/api/instance/sso", "Needs instance:write: remove the provider; its button goes and the other sign-in methods come back", "sso")
	spec.Register("POST", "/api/instance/sso/verify", "Needs instance:write and a license key unlocking sso: run one check of the form, issuer or secret; stores nothing", "sso")
	spec.Register("POST", "/api/instance/sso/move", "Needs sign_ins:move, a license key unlocking sso and your own session: move single sign-on from from_account_id, an account whose only sign-in it is, onto to_account_id; the first is disabled and signed out", "sso")
	spec.Register("GET", "/api/auth/sso", "Public: whether the sign-in page shows the single sign-on button, its name, its protocol (oidc or saml), and whether it is the only sign-in", "sso")
	spec.Register("GET", "/api/instance/saml", "Needs instance:read: the SAML provider's settings, what was read from its metadata, and the values the provider registers for this instance; the private key is never returned", "sso")
	spec.Register("PUT", "/api/instance/saml", "Needs instance:write and a license key unlocking sso: save the SAML provider from its metadata URL or XML; refused while an OpenID Connect provider is saved, and for metadata naming no entity id, single sign-on URL or signing certificate", "sso")
	spec.Register("DELETE", "/api/instance/saml", "Needs instance:write: remove the SAML provider; its button goes and the other sign-in methods come back", "sso")
	spec.Register("POST", "/api/instance/saml/verify", "Needs instance:write and a license key unlocking sso: run one check of the form, metadata or email; stores nothing", "sso")
	spec.Register("POST", "/api/instance/saml/rotate", "Needs instance:write: make Nexul a new SAML certificate, sign requests with it, and publish the old one beside it until retired; refused while an old one is still published", "sso")
	spec.Register("POST", "/api/instance/saml/retire", "Needs instance:write: stop publishing the SAML certificate a rotation replaced; with none to retire, changes nothing", "sso")
	spec.Register("PUT", "/api/instance/license/auto-refresh", "Needs instance:write: turn on or off fetching the next license key from cloud.nexul.io about 7 days before this one expires; the request sends the key and nothing else, and the setting is off until turned on", "license")
	spec.Register("GET", "/api/instance/image-scans", "Needs instance:read: whether the images stacks run are scanned for known vulnerabilities, once a day and after each deploy", "stacks")
	spec.Register("PUT", "/api/instance/image-scans", "Needs instance:write: turn that on or off; on, each machine downloads the scanner and a 4 GB list of known vulnerabilities, and off, removes them again; off until turned on", "stacks")
	spec.Register("GET", "/api/instance/play-traces", "Needs instance:read: whether ended play runs go to the instance's log store as traces, and how many were sent or dropped since the server started", "plays")
	spec.Register("GET", "/api/instance/private-network-targets", "Owner only: whether integration webhooks and notification destinations may post to a private network or this host; link-local and the cloud metadata service are never reachable", "integrations")
	spec.Register("GET", "/api/instance/failed-events", "Needs instance:read: events a handler gave up on or an automation could not read, newest first, each with why; offset and limit page them", "instance")
	spec.Register("POST", "/api/instance/failed-events/{id}/replay", "Needs instance:write: send a failed event again, to the handlers that did not finish it or the automation that skipped it", "instance")
	spec.Register("DELETE", "/api/instance/failed-events", "Owner only, from a browser session: delete failed events for good, the ones named by id or, with through, that one and every one listed after it", "instance")
	spec.Register("PUT", "/api/instance/private-network-targets", "Owner only, from a browser session: allow or refuse integration webhooks and notification destinations posting to a private network or this host; off on a fresh install", "integrations")
	spec.Register("GET", "/api/instance/search-index", "Owner only: the address search by meaning sends ticket and doc text and every search to, whether it answers, and how many tickets and docs are indexed, wait or were refused; the key is never returned", "search")
	spec.Register("PUT", "/api/instance/search-index", "Owner only, from a browser session: save the address, model and key once the address answers; another address or model sends every ticket and doc again", "search")
	spec.Register("DELETE", "/api/instance/search-index", "Owner only, from a browser session: turn search by meaning off and delete the address, its key and every vector", "search")
	spec.Register("POST", "/api/instance/search-index/test", "Owner only, from a browser session: send one word to the address as typed and answer with the vector's size and how long it took; stores nothing", "search")
	spec.Register("PUT", "/api/instance/play-traces", "Needs instance:write: turn on or off sending each ended play run to the instance's log store as one trace of its turns and tool calls, without any of their text; off until turned on", "plays")
	spec.Register("DELETE", "/api/instance/license", "Needs instance:write: remove the license key; the enterprise features stop and their data stays", "license")
	spec.Register("POST", "/api/auth/tokens", "Mint a personal access token", "auth")
	spec.Register("GET", "/api/auth/tokens", "List personal access tokens", "auth")
	spec.Register("DELETE", "/api/auth/tokens/{id}", "Revoke a personal access token", "auth")
	spec.Register("PATCH", "/api/auth/tokens/{id}", "Set a personal access token's ask-first MCP tools", "auth")
	spec.Register("POST", "/api/auth/tokens/{id}/deny-waiting", "Deny every call of the token still waiting on an approval", "auth")
	spec.Register("GET", "/api/auth/access-review/sign-offs", "Owner only: who signed off each access review and when, newest first", "auth")
	spec.Register("POST", "/api/auth/access-review/sign-offs", "Owner only, from a browser session: record that you finished an access review now", "auth")
	spec.Register("GET", "/api/auth/access-review/reminder", "Owner only: whether every Owner is reminded of the access review each month", "auth")
	spec.Register("PUT", "/api/auth/access-review/reminder", "Owner only, from a browser session: turn the monthly access review reminder on or off; off until someone does", "auth")
	spec.Register("GET", "/api/auth/approvals", "List the caller's approvals of gated tool calls, newest first; waiting=true keeps the waiting ones", "auth")
	spec.Register("GET", "/api/auth/approvals/{id}", "Get one of the caller's approvals with the call's tool and exact arguments", "auth")
	spec.Register("POST", "/api/auth/approvals/{id}/approve", "Approve a waiting tool call once; only its token's owner, signed in to a device", "auth")
	spec.Register("POST", "/api/auth/approvals/{id}/deny", "Deny a waiting tool call with an optional reason the agent is told", "auth")
	spec.Register("GET", "/api/auth/github-link", "Whether the caller's own GitHub sign-in lists their repositories: connected, reconnect, or none", "auth")
	spec.Register("DELETE", "/api/auth/github-link", "Forget the caller's GitHub token, so no repositories list for them; session only", "auth")
	spec.Register("POST", "/api/auth/socket-tickets", "A ticket that opens one of the caller's live sockets in the next 30 seconds, sent as ?ticket= so the credential never sits in a socket's address; spent on use", "auth")
	spec.Register("POST", "/api/auth/connect-codes", "Issue a two-minute connect code for the phone app; session only, a personal access token is refused", "auth")
	spec.Register("POST", "/api/auth/connect-codes/exchange", "Public: trade a connect code and the phone's model for a phone session and the server version; 429 after five wrong codes from one address in ten minutes", "auth")
	spec.Register("GET", "/api/auth/passkeys", "The caller's passkeys, and whether this address can make one (https or localhost only); session only", "auth")
	spec.Register("POST", "/api/auth/passkeys/start", "Begin adding a passkey: the browser's creation options and a five-minute ceremony id; session only", "auth")
	spec.Register("POST", "/api/auth/passkeys", "Finish adding a passkey: verify the browser's new credential for the ceremony and store it; session only", "auth")
	spec.Register("PATCH", "/api/auth/passkeys/{id}", "Rename one of the caller's passkeys; session only", "auth")
	spec.Register("DELETE", "/api/auth/passkeys/{id}", "Remove one of the caller's passkeys; session only", "auth")
	spec.Register("POST", "/api/auth/passkeys/login/start", "Public: begin a passkey sign-in; the options let the browser offer any passkey it holds for this domain", "auth")
	spec.Register("POST", "/api/auth/owner-links/redeem", "Public: trade the token of a sign-in link nexul server owner-link made for a session of its Owner; once, within 15 minutes; 429 after five wrong ones from one address in ten minutes", "auth")
	spec.Register("POST", "/api/auth/passkeys/login/finish", "Public: finish a passkey sign-in with the browser's assertion and get a session token; an expired or reused ceremony is refused", "auth")
	spec.Register("GET", "/api/docs", "List docs", "docs")
	spec.Register("POST", "/api/docs", "Create a doc", "docs")
	spec.Register("GET", "/api/docs/search", "Search docs", "docs")
	spec.Register("GET", "/api/docs/{id}", "Get a doc", "docs")
	spec.Register("PUT", "/api/docs/{id}", "Update a doc", "docs")
	spec.Register("DELETE", "/api/docs/{id}", "Delete a doc", "docs")
	spec.Register("GET", "/api/docs/{id}/history", "The doc's versions newest first, without bodies: version, created_at, name, editor_ids, via and whether it is the current one; changes is always empty (docs:read)", "docs")
	spec.Register("POST", "/api/docs/{id}/versions/{version}/restore", "Save an old version's title and body as a new version on top, after saving the open editing sitting; a locked doc refuses it (docs:write)", "docs")
	spec.Register("POST", "/api/docs/{id}/versions", "Snapshot the doc as a named milestone version", "docs")
	spec.Register("GET", "/api/docs/{id}/watchers", "List the people who get the doc's change notifications, and whether you are one", "docs")
	spec.Register("PUT", "/api/docs/{id}/watchers/me", "Watch the doc: get its change notifications (docs:read)", "docs")
	spec.Register("DELETE", "/api/docs/{id}/watchers/me", "Stop watching the doc; your own later edits do not start it again (docs:read)", "docs")
	spec.Register("GET", "/api/docs/{id}/clarification", "The doc's clarification: its rounds of questions with their answers, whether a round is running, and whether it is closed (docs:read)", "docs")
	spec.Register("PUT", "/api/docs/{id}/clarification/questions/{questionId}", "Answer or skip one of the doc's questions; a locked doc still takes answers (docs:write)", "docs")
	spec.Register("DELETE", "/api/docs/{id}/clarification/questions/{questionId}", "Make one of the doc's questions unanswered again (docs:write)", "docs")
	spec.Register("PUT", "/api/docs/{id}/clarification/rounds/{round}/anything-else", "Save or clear a round's Anything else? text (docs:write)", "docs")
	spec.Register("POST", "/api/docs/{id}/clarification/close", "Close the doc's clarification; a new Clarify via AI round reopens it (docs:write and plays:run on that play)", "docs")
	spec.Register("POST", "/api/docs/{id}/lock", "Lock the doc read-only: its title and body refuse edits until unlocked (docs:write)", "docs")
	spec.Register("POST", "/api/docs/{id}/unlock", "Unlock the doc so its title and body can be edited again (docs:write)", "docs")
	spec.Register("POST", "/api/attachments", "Upload a file to a doc or ticket (multipart: file, doc_id|ticket_id)", "attachments")
	spec.Register("GET", "/api/attachments", "List a doc or ticket's attachments", "attachments")
	spec.Register("GET", "/api/attachments/{id}", "Download an attachment", "attachments")
	spec.Register("GET", "/api/attachments/{id}/trace", "Read a Playwright trace attachment's steps", "attachments")
	spec.Register("DELETE", "/api/attachments/{id}", "Delete an attachment", "attachments")
	spec.Register("GET", "/api/tickets", "List tickets", "tickets")
	spec.Register("GET", "/api/ticket-views", "The caller's saved views of ?project_id= and the ones shared there, each with mine and can_edit (tickets:read); GET /api/tickets?view_id= runs one, paged", "tickets")
	spec.Register("POST", "/api/ticket-views", "Save a board filter as a named view of a project: {project_id, name, shared, filter} (tickets:read; shared needs tickets:write)", "tickets")
	spec.Register("PATCH", "/api/ticket-views/{id}", "Rename, share or unshare a saved view, or replace its filter; omitted fields keep their value (its owner, or projects:write for a shared view)", "tickets")
	spec.Register("DELETE", "/api/ticket-views/{id}", "Delete a saved view for everyone who sees it (its owner, or projects:write for a shared view)", "tickets")
	spec.Register("GET", "/api/ticket-fields", "The custom fields of ?project_id='s tickets; ?removed=true lists the removed ones too (tickets:read)", "tickets")
	spec.Register("POST", "/api/ticket-fields", "Add a custom field to a project's tickets: {project_id, name, kind (text, choice or date), options for a choice} (projects:write)", "tickets")
	spec.Register("PATCH", "/api/ticket-fields/{id}", "Rename a custom field, replace a choice's options, or hide it with its values (removed: true) and bring both back (removed: false); omitted fields keep their value (projects:write)", "tickets")
	spec.Register("GET", "/api/tickets/{id}/fields", "The custom fields a ticket holds a value in", "tickets")
	spec.Register("PATCH", "/api/tickets/{id}/fields", "Set a ticket's value in one custom field: {field (its id or name), value}; an empty value clears it (tickets:write)", "tickets")
	spec.Register("GET", "/api/visual/pages", "The pages ?project_id='s visual check lists (tickets:read)", "tickets")
	spec.Register("PUT", "/api/visual/pages", "Replace the pages a project's visual check lists: {project_id, pages: [paths such as /settings]}, 20 at most; one left out keeps its baselines for 30 days (projects:write)", "tickets")
	spec.Register("GET", "/api/visual/pictures/{id}", "A visual check's picture, as image/png (tickets:read in its project)", "tickets")
	spec.Register("DELETE", "/api/visual/baselines/{id}", "Undo the newest approval of a page and width, which brings the baseline before it back; only a person signed in as themselves (tickets:write)", "tickets")
	spec.Register("GET", "/api/tickets/{id}/visual", "A ticket's visual check: the pages and widths to picture, and each picture handed over beside its baseline", "tickets")
	spec.Register("POST", "/api/tickets/{id}/visual", "Hand over a page's picture (multipart: path, width of 768, 1024 or 1440, file: a PNG of at most 4 MiB); it replaces the ticket's last one of that page and width (tickets:write)", "tickets")
	spec.Register("POST", "/api/tickets/{id}/visual/approve", "Make a ticket's picture the baseline: {path, width, picture_id, baseline_id: the baseline it replaces, empty for none}; only a person signed in as themselves (tickets:write)", "tickets")
	spec.Register("GET", "/api/releases", "One page of ?project_id='s releases, newest first; ?archived=true lists the archived ones (tickets:read)", "tickets")
	spec.Register("POST", "/api/releases", "Add a planned release to a project: {project_id, name, date} (tickets:write)", "tickets")
	spec.Register("GET", "/api/releases/{id}", "Get a release (tickets:read in its project)", "tickets")
	spec.Register("PATCH", "/api/releases/{id}", "Rename, re-date, ship or unship, archive or restore a release: {name, date, state, archived}; omitted fields keep their value (tickets:write)", "tickets")
	spec.Register("GET", "/api/releases/{id}/tickets", "One page of the release's tickets the caller may read, each with its developer and pull requests", "tickets")
	spec.Register("POST", "/api/releases/{id}/notes", "List the release's tickets with their pull requests into a new doc of its project and link it, leaving out the tickets not every reader of the doc may open, counted in left_out; refused while that doc exists (tickets:write, docs:write)", "tickets")
	spec.Register("GET", "/api/tickets/{id}/release", "The release a ticket is in, or null", "tickets")
	spec.Register("PUT", "/api/tickets/{id}/release", "Put a ticket in a release of its workspace, or take it out with an empty release_id (tickets:write on both)", "tickets")
	spec.Register("POST", "/api/tickets", "Create a ticket", "tickets")
	spec.Register("GET", "/api/tickets/{id}", "Get a ticket by id, or by key with ?workspace= naming its workspace", "tickets")
	spec.Register("PATCH", "/api/tickets/{id}/status", "Transition a ticket's status", "tickets")
	spec.Register("GET", "/api/tickets/{id}/history", "The ticket's description versions, and its field changes, newest first and without bodies: versions carry version, created_at, name, editor_ids, via and whether they are the current one; changes carry id, field, from, to, actor and created_at (tickets:read)", "tickets")
	spec.Register("GET", "/api/tickets/{id}/versions/{version}", "One kept description version of the ticket, with its body (tickets:read)", "tickets")
	spec.Register("POST", "/api/tickets/{id}/versions/{version}/restore", "Save a kept description version as the ticket's description, a new version on top (tickets:write)", "tickets")
	spec.Register("POST", "/api/crash-reports", "File or note a crash report a bot posted", "tickets")
	spec.Register("GET", "/api/deploys", "List deploys", "deploys")
	spec.Register("POST", "/api/deploys", "Trigger a deploy", "deploys")
	spec.Register("GET", "/api/deploys/{id}", "Get a deploy", "deploys")
	spec.Register("GET", "/api/deploys/{id}/log", "Get a deploy's timestamped output lines", "deploys")
	spec.Register("POST", "/api/deploys/{id}/cancel", "Cancel a pending/running deploy", "deploys")
	spec.Register("POST", "/api/deploys/{id}/retry", "Start a failed deploy again on the commit it built, with the stack's current settings", "deploys")
	spec.Register("GET", "/api/topology", "Get a workspace's topology canvas; ?workspace= names it, the first workspace when absent", "topology")
	spec.Register("PUT", "/api/topology", "Replace a workspace's topology canvas; ?workspace= names it, the first workspace when absent", "topology")
	spec.Register("GET", "/api/reviews", "List code reviews", "reviews")
	spec.Register("GET", "/api/reviews/{id}", "Get a code review", "reviews")
	spec.Register("GET", "/api/repos/{owner}/{repo}/prs", "List pull requests", "repos")
	spec.Register("GET", "/api/repos/{owner}/{repo}/prs/{number}/diff", "A pull request's changed files with their unified diffs at its head commit, at most 300 files, 200 KB a file and 1 MB in all; cut marks what was left out (repos:read and repos:code, which shows source code)", "repos")
	spec.Register("GET", "/api/projects/{id}/new-services", "The caller's own unfinished services being started from a template repository, newest first (stacks:read)", "projects")
	spec.Register("GET", "/api/projects/{id}/new-services/accounts", "The GitHub accounts the project's workspace uses that the caller can make a repository in, each with whether it lets the App and where that is given", "projects")
	spec.Register("POST", "/api/projects/{id}/new-services/plan", "What starting a service from a template repository would make, and what stands in the way; makes nothing: {template, owner, name, public, machine, path, hostname, service, port}", "projects")
	spec.Register("POST", "/api/projects/{id}/new-services", "Keep those answers as a new service with every step waiting (projects:create, projects:write, stacks:write, deploys:write, Deploy to on the machine, and dns:write for a hostname)", "projects")
	spec.Register("GET", "/api/projects/{id}/new-services/{new_service_id}", "One of the caller's own services being started, with its steps", "projects")
	spec.Register("POST", "/api/projects/{id}/new-services/{new_service_id}/run", "Make the steps that are not done, in order, stopping at the first that fails with its reason", "projects")
	spec.Register("DELETE", "/api/projects/{id}/new-services/{new_service_id}", "Forget a service being started; what it made stays", "projects")
	spec.Register("POST", "/api/repositories/scan", "Scan a repository's tree for deployable candidates", "repositories")
	spec.Register("GET", "/api/workspaces/{workspaceID}/git-hosts", "List the Gitea and Forgejo hosts the workspace connected; their account and use only with git_hosts:write, a token never", "repositories")
	spec.Register("POST", "/api/workspaces/{workspaceID}/git-hosts", "Connect a Gitea or Forgejo (git_hosts:write, signed in as yourself): address, token of its bot account, clone_token for builds and ca_cert, checked with the host before they are stored", "repositories")
	spec.Register("PATCH", "/api/git-hosts/{id}", "Replace a git host's token, clone_token or ca_cert (git_hosts:write, signed in as yourself); the address stays", "repositories")
	spec.Register("POST", "/api/git-hosts/{id}/check", "Call a git host with its stored tokens and answer what is wrong, if anything (git_hosts:write)", "repositories")
	spec.Register("DELETE", "/api/git-hosts/{id}", "Disconnect a git host and forget its tokens (git_hosts:write); its repositories stay attached and stop working", "repositories")
	spec.Register("GET", "/api/repositories", "List the repositories the caller's own GitHub account can open where the App is installed, or with ?host= those a git host the workspace connected lists; ?workspace_id= checks projects:create there, ?q= (3 or more characters) keeps those whose owner/name contains it, ?refresh=1 skips the one-minute cache; 403 github_not_connected or github_reconnect without a live GitHub sign-in", "repositories")
	spec.Register("GET", "/api/repositories/installations", "List the GitHub App's installations the caller's own GitHub account sees, with the caller's workspaces that use each", "repositories")
	spec.Register("GET", "/api/repositories/install-url", "GitHub's page for installing the App on another account; installing links it to no workspace", "repositories")
	spec.Register("PUT", "/api/repositories/installations/{account}/workspaces/{workspaceID}", "Refused since installations are linked by attaching a repository; kept for older clients", "repositories")
	spec.Register("DELETE", "/api/repositories/installations/{account}/workspaces/{workspaceID}", "Detach an account from a workspace, so background work there stops reading its repositories as the App", "repositories")
	spec.Register("GET", "/api/permissions", "List document permission grants", "permissions")
	spec.Register("GET", "/api/permissions/catalog", "List the permission grid roles, tokens, and grants share", "permissions")
	spec.Register("GET", "/api/permissions/explain", "Explain a person's, or with role_id a role's, permissions on a doc, play, or project and what decided each", "permissions")
	spec.Register("GET", "/api/workspaces/{workspaceID}/access", "Read a workspace's Access page: the roles and people each project lists, the roles each public channel is hidden from (Owner only), and its one-time setup state", "permissions")
	spec.Register("PUT", "/api/workspaces/{workspaceID}/access", "Save the Access page in one write: who each named project lists, which roles each named public channel is hidden from, and finish to end the one-time setup", "permissions")
	spec.Register("GET", "/api/mentions/search", "Search mention targets for the @ picker", "mentions")
	spec.Register("POST", "/api/mentions/resolve", "Resolve mention references to live chips", "mentions")
	spec.Register("GET", "/api/search", "Search one workspace for everything the caller can open: tickets, docs, pull requests, stacks, automations, channels, and memories, title hits before body hits; kind narrows to one; meaning=later answers by words at once, meaning=wait waits longer for what is close in meaning", "mentions")
	spec.Register("GET", "/api/projects", "List projects", "projects")
	spec.Register("GET", "/api/projects/{id}/detail", "Get a project with every part the caller may read, as project_get gives it; omitted names the parts left out", "projects")
	spec.Register("POST", "/api/projects", "Create a project", "projects")
	spec.Register("GET", "/api/workspaces", "List the caller's workspaces", "workspaces")
	spec.Register("POST", "/api/workspaces", "Create a workspace; needs workspaces:create in any workspace", "workspaces")
	spec.Register("GET", "/api/workspaces/archived", "List the archived workspaces, newest archive first; needs instance:write, the instance Owner's", "workspaces")
	spec.Register("POST", "/api/workspaces/{workspaceID}/archive", "Archive a workspace: it leaves every list, search and live frame for its members until the instance Owner restores it; needs workspaces:delete there", "workspaces")
	spec.Register("POST", "/api/workspaces/{workspaceID}/restore", "Restore an archived workspace for everyone who was in it; needs instance:write, the instance Owner's", "workspaces")
	spec.Register("POST", "/api/workspaces/{workspaceID}/members/{userID}/view-as", "Check the caller may view Nexul as this member, read only, and name them: needs members:view_as, a member who is not an Owner, and roles that give nothing the caller could not give. Other requests then carry X-View-As-User and X-View-As-Workspace; the audit row of this call records who viewed as whom", "workspaces")
	spec.Register("GET", "/api/workspaces/{workspaceID}/people", "List a workspace's people: id, login, display name, picture; any member may read it", "workspaces")
	spec.Register("GET", "/api/people/{userID}/avatar", "Get a person's uploaded picture; the URL comes from the people list", "workspaces")
	spec.Register("GET", "/api/workspaces/{workspaceID}/roles", "List a workspace's roles", "roles")
	spec.Register("POST", "/api/workspaces/{workspaceID}/roles", "Create a custom role", "roles")
	spec.Register("GET", "/api/workspaces/{workspaceID}/roles/{roleID}", "Get a role", "roles")
	spec.Register("PATCH", "/api/workspaces/{workspaceID}/roles/{roleID}", "Rename a role or change its permission mask", "roles")
	spec.Register("DELETE", "/api/workspaces/{workspaceID}/roles/{roleID}", "Delete a custom role", "roles")
	spec.Register("POST", "/api/workspaces/{workspaceID}/roles/{roleID}/clone", "Clone a custom role into another workspace", "roles")
	spec.Register("GET", "/api/automations", "List automations", "automations")
	spec.Register("POST", "/api/automations", "Create a Custom automation and mint its scoped token", "automations")
	spec.Register("GET", "/api/automations/{id}", "Get an automation", "automations")
	spec.Register("PATCH", "/api/automations/{id}/config", "Replace an automation's config values", "automations")
	spec.Register("PATCH", "/api/automations/{id}/enabled", "Enable or disable an automation", "automations")
	spec.Register("DELETE", "/api/automations/{id}", "Delete an automation", "automations")
	spec.Register("POST", "/api/automations/{id}/token", "Rotate an automation's token", "automations")
	spec.Register("DELETE", "/api/automations/{id}/token", "Revoke an automation's token", "automations")
	spec.Register("PATCH", "/api/automations/{id}/host", "Place an automation on an automations host, which takes Deploy to on its machine (null: the instance host)", "automations")
	spec.Register("GET", "/api/automations/{id}/history", "The automation's code versions newest first, without code: version (the sequence), created_at, name (the push message), editor_ids (the pusher), status, and whether it is the active one; changes is always empty (automations:read)", "automations")
	spec.Register("GET", "/api/automation-hosts", "List the automations hosts on the machines the caller sees", "automation-hosts")
	spec.Register("POST", "/api/automation-hosts/enrollments", "Mint a one-time automations host enrollment code and its install commands; Manage on the machine it names, and the instance Owner for a new machine or none", "automation-hosts")
	spec.Register("POST", "/api/automation-hosts/enroll", "Trade an enrollment code for the automations host's own credential (public)", "automation-hosts")
	spec.Register("DELETE", "/api/automation-hosts/{id}", "Needs Manage on the host's machine: remove an automations host, revoking its credential", "automation-hosts")
	spec.Register("POST", "/api/automation-hosts/self/remove", "Remove the automations host whose credential is the bearer token", "automation-hosts")
	spec.Register("GET", "/api/automation-hosts/self/assignments", "The enabled automations placed on the calling host, each with its worker's token; ?version= records the host's build (host credential)", "automation-hosts")
	spec.Register("POST", "/api/automation-hosts/self/logs", "Relay a batch of the calling host's own log records to the log store, stamped with the host's name, machine and version (host credential)", "automation-hosts")
	spec.Register("POST", "/api/automation-hosts/self/managers", "Replace the secrets managers the calling host holds tokens for, each with its workspace id, manager (its reference scheme) and state: ready, token rejected or unreachable (host credential)", "automation-hosts")
	spec.Register("GET", "/api/automation-hosts/self/workspace", "The id of the workspace ?slug= names, and each workspace with automations placed on the calling host (host credential)", "automation-hosts")
	spec.Register("GET", "/api/runners", "List the runners on the machines the caller sees", "runners")
	spec.Register("POST", "/api/runners/enrollments", "Mint a one-time runner enrollment code and its install commands; Manage on the machine it names, or Add machines for a new one", "runners")
	spec.Register("GET", "/api/runners/enrollments", "List the unused enrollment codes you may revoke: your own, those of machines you manage, and every one for the instance Owner", "runners")
	spec.Register("DELETE", "/api/runners/enrollments/{id}", "Revoke an unused enrollment code you made or manage the machine of; one you may not revoke is not found", "runners")
	spec.Register("POST", "/api/runners/enroll", "Trade an enrollment code for the runner's own credential (public)", "runners")
	spec.Register("DELETE", "/api/runners/{id}", "Needs Manage on the runner's machine: remove a runner, revoking its credential", "runners")
	spec.Register("POST", "/api/runners/self/remove", "Remove the runner whose credential is the bearer token", "runners")
	spec.Register("GET", "/api/runners/download/{target}", "Download the runner binary for a target (runner credential)", "runners")
	spec.Register("GET", "/api/runners/latest-version", "Latest published runner version", "runners")
	spec.Register("GET", "/api/machines", "List the machines the caller sees", "machines")
	spec.Register("PATCH", "/api/machines/{id}", "Needs Manage on the machine: rename it or change its stack root", "machines")
	spec.Register("DELETE", "/api/machines/{id}", "Needs Delete on the machine: refused, naming each, while a stack or gateway targets it or a runner on it is connected", "machines")
	spec.Register("POST", "/api/machines/{id}/discover", "Needs Manage on the machine: scan its containers and networks", "machines")
	spec.Register("POST", "/api/machines/{id}/import", "Adopt ticked discovery selections as unmanaged stacks", "machines")
	spec.Register("GET", "/api/machines/deployable", "List the machines the caller may Deploy to, the choices for where a stack runs", "machines")
	spec.Register("GET", "/api/dns/zones", "List DNS zones", "dns")
	spec.Register("GET", "/api/dns/service-hostnames", "List service hostnames", "dns")
	spec.Register("POST", "/api/dns/tunnels", "Create a Cloudflare tunnel", "dns")
	spec.Register("GET", "/api/dns/tunnels", "List Cloudflare tunnels", "dns")
	spec.Register("POST", "/api/dns/tunnels/{tunnelID}/route", "Route a hostname into a tunnel", "dns")
	spec.Register("POST", "/api/dns/tunnels/{tunnelID}/rotate", "Rotate tunnel credentials", "dns")
	spec.Register("DELETE", "/api/dns/tunnels/{tunnelID}", "Delete a tunnel", "dns")
	spec.Register("POST", "/api/dns/gateways", "Create a gateway (tunnel or proxy)", "dns")
	spec.Register("POST", "/api/dns/instance-proxy", "Route a domain to this server through Traefik with Let's Encrypt", "dns")
	spec.Register("GET", "/api/dns/resolve", "Resolve a domain's current addresses", "dns")
	spec.Register("GET", "/api/dns/gateways", "List gateways", "dns")
	spec.Register("DELETE", "/api/dns/gateways/{gatewayID}", "Delete a gateway", "dns")
	spec.Register("POST", "/api/dns/exposures", "Route a hostname through a gateway to a container", "dns")
	spec.Register("GET", "/api/dns/exposures", "List exposures", "dns")
	spec.Register("DELETE", "/api/dns/exposures/{exposureID}", "Remove an exposure", "dns")
	spec.Register("GET", "/api/dns/trials", "List gateway and exposure changes still on trial, and those whose revert failed with what it left", "dns")
	spec.Register("GET", "/api/dns/trial-settings", "Whether gateway and exposure creates go on trial", "dns")
	spec.Register("PUT", "/api/dns/trial-settings", "Turn changes on trial on or off (Owner, browser session only)", "dns")
	spec.Register("POST", "/api/dns/trials/{trialID}/confirm", "Keep a change on trial, or what its failed revert left (own session, web or phone)", "dns")
	spec.Register("POST", "/api/dns/trials/{trialID}/revert", "Retry a change's failed revert", "dns")
	spec.Register("GET", "/api/connectors", "List connectors and their connection status", "connectors")
	spec.Register("GET", "/api/connectors/managers", "Needs connectors:read on any connector: the secrets managers the server holds a token for, each as its reference scheme and a state (ready, token rejected or unreachable)", "connectors")
	spec.Register("GET", "/api/connectors/{id}/oauth/start", "Start a connector's OAuth consent flow", "connectors")
	spec.Register("POST", "/api/connectors/{id}/disconnect", "Disconnect a connector", "connectors")
	spec.Register("GET", "/api/notifications", "List the notification inbox", "notifications")
	spec.Register("GET", "/api/workspaces/{workspaceID}/mcp-servers", "List a workspace's MCP servers outside Nexul and which plays list them (plays:read); addresses and tools only for whoever may change them, a key never", "plays")
	spec.Register("POST", "/api/workspaces/{workspaceID}/mcp-servers", "Add an MCP server outside Nexul once it answers, with its key or a secret reference (plays:servers and plays:write, on your own device); its tools stay off until saved", "plays")
	spec.Register("PATCH", "/api/mcp-servers/{id}", "Switch an outside MCP server on or off, or replace its key (plays:servers and plays:write, on your own device)", "plays")
	spec.Register("DELETE", "/api/mcp-servers/{id}", "Remove an outside MCP server and its key (plays:servers and plays:write, on your own device); a play that lists it says so at its next run", "plays")
	spec.Register("POST", "/api/mcp-servers/{id}/check", "Read an outside MCP server's tools now; last_error says why it could not (plays:servers and plays:write, on your own device)", "plays")
	spec.Register("POST", "/api/mcp-servers/{id}/sign-in", "Start the browser sign-in of an outside MCP server and return the page to open (plays:servers and plays:write, on your own device)", "plays")
	spec.Register("POST", "/api/mcp-servers/sign-in", "Finish a sign-in with the code, state and iss the server sent back, as the person who started it (plays:servers and plays:write, on your own device)", "plays")
	spec.Register("PUT", "/api/mcp-servers/{id}/tools", "Choose the tools runs may use, each with the hash of the text you read; 409 when it changed since (plays:servers and plays:write, on your own device)", "plays")
	spec.Register("PUT", "/api/workspaces/{workspaceID}/mcp-servers/plays/{playID}", "Replace the outside MCP servers a play's runs may use (plays:write on the play, on your own device)", "plays")
	spec.Register("GET", "/api/workspaces/{workspaceID}/notification-destinations", "List a workspace's notification destinations, each with its last delivery, never its URL or secret (destinations:read)", "notifications")
	spec.Register("POST", "/api/workspaces/{workspaceID}/notification-destinations", "Add a Slack, Discord or signed webhook destination for chosen events (destinations:write); a webhook's server-made signing secret is returned once as new_secret", "notifications")
	spec.Register("GET", "/api/notification-destinations", "The notification destinations that stop when the account owner_id is disabled or removed: by name where you may read them, the rest counted (accounts:write, accounts:delete or sign_ins:move)", "notifications")
	spec.Register("PATCH", "/api/notification-destinations/{id}", "Change a destination's name, URL, events, project or enabled (destinations:write)", "notifications")
	spec.Register("DELETE", "/api/notification-destinations/{id}", "Delete a destination with its delivery log (destinations:write)", "notifications")
	spec.Register("POST", "/api/notification-destinations/{id}/test", "Send a destination a test message now and return the result (destinations:write)", "notifications")
	spec.Register("GET", "/api/notification-destinations/{id}/deliveries", "A destination's last 50 sends, newest first (destinations:read)", "notifications")
	spec.Register("GET", "/api/chat/conversations", "List the caller's conversations in a workspace", "chat")
	spec.Register("POST", "/api/chat/channels", "Create a channel, public or private", "chat")
	spec.Register("POST", "/api/chat/dms", "Create a direct-message conversation", "chat")
	spec.Register("POST", "/api/chat/tickets/{ticketID}/thread", "Get or lazily create a ticket's thread", "chat")
	spec.Register("GET", "/api/chat/tickets/thread-status", "Batch-check which tickets have a thread", "chat")
	spec.Register("GET", "/api/chat/conversations/{id}/messages", "List a conversation's messages", "chat")
	spec.Register("POST", "/api/chat/conversations/{id}/messages", "Post a message", "chat")
	spec.Register("PATCH", "/api/chat/messages/{id}", "Edit a message (author only)", "chat")
	spec.Register("DELETE", "/api/chat/messages/{id}", "Delete a message (author only)", "chat")
	spec.Register("PUT", "/api/chat/messages/{id}/note", "Replace a note's markdown file, resetting its live editing room", "chat")
	spec.Register("GET", "/api/chat/conversations/{id}/scheduled-messages", "List your own scheduled messages in a conversation", "chat")
	spec.Register("POST", "/api/chat/conversations/{id}/scheduled-messages", "Schedule a message to post later, once or on a repeat", "chat")
	spec.Register("PATCH", "/api/chat/scheduled-messages/{id}", "Change your scheduled message", "chat")
	spec.Register("DELETE", "/api/chat/scheduled-messages/{id}", "Cancel your scheduled message", "chat")
	spec.Register("POST", "/api/chat/scheduled-messages/{id}/send", "Post your scheduled message now", "chat")
	spec.Register("POST", "/api/chat/conversations/{id}/read", "Mark a conversation read", "chat")
	spec.Register("GET", "/api/chat/unread", "Unread message counts by conversation; one with nothing unread is left out", "chat")
	spec.Register("POST", "/api/chat/voice-channels", "Create a voice channel", "chat")
	spec.Register("PATCH", "/api/chat/conversations/{id}", "Rename a channel or voice channel", "chat")
	spec.Register("DELETE", "/api/chat/conversations/{id}", "Delete a channel or voice channel and its messages", "chat")
	spec.Register("PUT", "/api/chat/conversations/{id}/private", "Make a channel private, keeping the named members, or public", "chat")
	spec.Register("POST", "/api/chat/conversations/{id}/members", "Add members to a private channel", "chat")
	spec.Register("DELETE", "/api/chat/conversations/{id}/members/{userID}", "Remove a member from a private channel", "chat")
	spec.Register("POST", "/api/chat/conversations/{id}/leave", "Leave a private channel", "chat")
	spec.Register("GET", "/api/workspaces/{workspaceID}/meetings", "The caller's meetings between ?from and ?to (RFC 3339, at most 62 days apart) and each time they take place", "calendar")
	spec.Register("POST", "/api/workspaces/{workspaceID}/meetings", "Create a meeting the caller organises (calendar:write); its invitees are told", "calendar")
	spec.Register("GET", "/api/meetings/{id}", "One meeting the caller organises or is invited to, with its invitees and their replies", "calendar")
	spec.Register("PATCH", "/api/meetings/{id}", "Change, cancel or restore a meeting, or with slot and scope one occurrence or it and every later one (the organiser with calendar:write, or calendar:delete)", "calendar")
	spec.Register("PUT", "/api/meetings/{id}/reply", "Accept or decline a meeting the caller is invited to", "calendar")
	spec.Register("PUT", "/api/meetings/{id}/call-notes", "Write a meeting's call notes and the tickets and docs they link, as its organiser or an invitee; slot names a started occurrence of a repeating meeting", "calendar")
	spec.Register("GET", "/api/conversations/{id}/botwebhooks", "List a conversation's bots (botwebhook:read); URLs only with botwebhook:write; ?deleted=true lists the deleted ones (botwebhook:write)", "botwebhooks")
	spec.Register("POST", "/api/conversations/{id}/botwebhooks", "Create a bot with a name and an avatar (botwebhook:write); ten live bots per conversation", "botwebhooks")
	spec.Register("PATCH", "/api/botwebhooks/{id}", "Rename a bot, change or clear its avatar, regenerate its URL, or restore it with a new URL via deleted false (botwebhook:write)", "botwebhooks")
	spec.Register("DELETE", "/api/botwebhooks/{id}", "Delete a bot: its URL stops working at once and its messages stay (botwebhook:delete)", "botwebhooks")
	spec.Register("GET", "/api/botwebhooks/{id}/avatar", "A bot's own avatar, to anyone who reads its conversation", "botwebhooks")
	spec.Register("POST", "/api/botwebhooks/{id}/{token}", "Post as a bot with Discord's execute-webhook JSON; the token is the credential; ?wait=true returns the message", "botwebhooks")
	spec.Register("POST", "/api/voice/{conversationID}/token", "Mint a LiveKit join token for a voice channel", "voice")
	spec.Register("POST", "/api/voice/{conversationID}/listen", "Mint a hidden, receive-only LiveKit token so the lobby shows who is speaking", "voice")
	spec.Register("POST", "/api/voice/{conversationID}/leave", "Leave a voice channel (removes optimistic presence)", "voice")
	spec.Register("GET", "/api/voice/occupancy", "Current voice channel occupancy", "voice")
	spec.Register("GET", "/api/call-notes/{conversationID}", "Whether notes are on in a conversation's call, and where you stand in them", "voice")
	spec.Register("POST", "/api/call-notes/{conversationID}", "Switch notes on in a call you are in", "voice")
	spec.Register("DELETE", "/api/call-notes/{conversationID}", "Switch a call's notes off", "voice")
	spec.Register("POST", "/api/call-notes/{conversationID}/seen", "Say your page shows the notice; your speech is included 15 seconds later", "voice")
	spec.Register("POST", "/api/call-notes/{conversationID}/opt-out", "Leave yourself out of a call's notes for the rest of the call", "voice")
	spec.Register("GET", "/api/transcripts", "List the call transcripts of a conversation or a meeting", "voice")
	spec.Register("GET", "/api/transcripts/{id}", "Read a call transcript", "voice")
	spec.Register("DELETE", "/api/transcripts/{id}", "Delete a call transcript", "voice")
	spec.Register("POST", "/api/transcripts/{id}/summary", "Write a call's summary on your own computer", "voice")
	spec.Register("DELETE", "/api/transcripts/{id}/summary", "Stop the summary being written", "voice")
	spec.Register("GET", "/api/instance/speech-service", "Where speech is turned into text", "voice")
	spec.Register("PUT", "/api/instance/speech-service", "Set where speech is turned into text", "voice")
	spec.Register("DELETE", "/api/instance/speech-service", "Remove it, which switches call notes off", "voice")
	spec.Register("POST", "/api/instance/speech-service/test", "Send a second of silence to an address and say whether text came back", "voice")
	spec.Register("POST", "/api/agent/conversations/{id}/interrupt", "Stop the in-flight agent turn on a conversation", "agent")
	spec.Register("POST", "/api/agent/conversations/{id}/answer", "Answer the question the agent turn on a conversation is waiting on", "agent")
	spec.Register("POST", "/api/agent/conversations/{id}/secret", "Save or decline the secret the agent turn on a conversation asked for", "agent")
	spec.Register("POST", "/api/agent/conversations/{id}/steer", "Hand a message whose agent turn waits in the queue to the turn under way", "agent")
	spec.Register("POST", "/api/integrations", "Install an integration (mint scoped token)", "integrations")
	spec.Register("GET", "/api/integrations", "List integration installs", "integrations")
	spec.Register("GET", "/api/integrations/scopes", "List grantable token scopes with labels", "integrations")
	spec.Register("GET", "/api/integrations/{id}", "Get an integration install", "integrations")
	spec.Register("PATCH", "/api/integrations/{id}", "Replace what an integration's token may do, which is also which kinds of events it hears", "integrations")
	spec.Register("DELETE", "/api/integrations/{id}", "Revoke an integration install", "integrations")
	spec.Register("POST", "/api/integrations/{id}/subscriptions", "Subscribe to a topic", "integrations")
	spec.Register("GET", "/api/integrations/{id}/subscriptions", "List subscriptions", "integrations")
	spec.Register("DELETE", "/api/integrations/{id}/subscriptions/{topic}", "Unsubscribe from a topic", "integrations")
	spec.Register("GET", "/api/integrations/{id}/deliveries", "List webhook deliveries", "integrations")
	spec.Register("POST", "/api/integrations/{id}/deliveries/retry", "Send its failed deliveries again", "integrations")
	spec.Register("GET", "/api/events/catalog", "Published event-schema catalog", "events")
	spec.Register("GET", "/api/templates", "List every instance template, the code default where none was edited; any signed-in member", "templates")
	spec.Register("GET", "/api/templates/{kind}", "Get one template; ?key= names a play or ticket type, ?scope= with workspace_id or project_id reads it below the instance", "templates")
	spec.Register("PUT", "/api/templates/{kind}", "Needs templates:write: replace an instance template's text; a role body with no key adds a template role", "templates")
	spec.Register("DELETE", "/api/templates/{kind}", "Needs templates:write: reset an instance template to its code default; ?key= names a play or ticket type", "templates")
	spec.Register("POST", "/api/templates/clone", "Copy a template's text from one layer over another; read where the source lives, write where the target does", "templates")
	spec.Register("POST", "/api/templates/reset", "Reset a template at a layer: the instance to its code default, a workspace or project to the instance's text", "templates")
	spec.Register("POST", "/api/templates/delete", "Needs templates:write: delete a role template the instance added; the shipped ones only reset", "templates")
	spec.Register("GET", "/api/audit", "Audit log: changes made through the API and over MCP, kept 45 days or as long as the enterprise retention setting says; reads are not recorded", "audit")
	spec.Register("GET", "/api/audit/verify", "Needs audit:read: check up to 1000 rows of the audit hash chain from its start or ?after=, naming the first row that does not follow; next continues", "audit")
	spec.Register("GET", "/api/audit/proof", "Needs audit:read: a zip of every chained audit row with verify.py, which checks the chain offline", "audit")
}

// githubWebhooks is the /hooks/github receiver, built here alone so its tests run what the route serves.
func githubWebhooks(authSecret string, store *storage.Store, ticketsSvc *tickets.Service, repos gitprovider.RepoMatcher) *gitprovider.WebhookHandler {
	return gitprovider.NewWebhookHandler(githubWebhookSecret(authSecret), store.Outbox).
		WithTicketResolver(prTicketResolver{repoWorkspace: store.EventWorkspaces, tickets: ticketsSvc, merges: store.Tickets}).
		WithRepoMatcher(repos)
}
