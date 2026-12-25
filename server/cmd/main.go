package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	// Meetings repeat in their own timezone, which a Windows or container host may have no database to load (ADR 0168).
	_ "time/tzdata"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/integrations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/version"
)

func main() {
	if len(os.Args) < 2 {
		serve()
		return
	}
	if err := subcommand(os.Args[1], os.Args[2:]); err != nil {
		fail(err)
	}
}

func subcommand(name string, args []string) error {
	switch name {
	case "version", "--version":
		fmt.Println(version.Version)
	case "help", "--help", "-h":
		usage(os.Stdout)
	case "rehearse":
		return rehearseCommand(args, os.Stdout)
	case "rollback":
		return rollbackCommand(args, os.Stdout)
	case "owner-link":
		return ownerLinkCommand(args, os.Stdout)
	case "restore":
		return restoreCommand(args, os.Stdin, os.Stdout)
	default:
		usage(os.Stderr)
		os.Exit(2)
	}
	return nil
}

func usage(w io.Writer) {
	//nolint:errcheck // terminal writes have nowhere to report failure
	_, _ = fmt.Fprint(w, `Usage: nexul-server [version | restore <backup file> | owner-link | rehearse | rollback]

Runs the Nexul server: the web UI, the API, both WebSockets and MCP on NEXUL_HTTP_ADDR.
restore checks a backup file and stages it to replace the database at the next start.
owner-link prints a link that signs an Owner in, once and within 15 minutes, for one who can't sign in; the server may run.
rehearse migrates a copy of the database as this release would at its start, and leaves the database as it was.
rollback puts back the database from before an upgrade this release failed to finish; the server must be stopped.
Installing, upgrading and removing it is the nexul command's job.
`) // best-effort: a closed stdout has nowhere to report to
}

func serve() {
	cfg := mustLoadConfig()
	logger, logRelay, flushLogs, err := logging.NewWithOTLP(context.Background(), cfg.LogLevel, logStore(cfg))
	if err != nil {
		fail(err)
	}
	// A line written with no logger at hand (logging.FromCtx's fallback, a recovered panic) reaches the instance's logs.
	slog.SetDefault(logger)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := flushLogs(ctx); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "flush shipped logs:", err) // best-effort diagnostic; process is exiting regardless
		}
	}()
	logger.Info("server starting", "version", version.Version, "http_addr", cfg.HTTPAddr, "otlp_endpoint", cfg.OTLPEndpoint)

	gate := newStartGate(version.Version)
	httpServer := newHTTPServer(cfg.HTTPAddr, gate, logger)
	logging.Go(logger, "http server", func() { serveHTTP(httpServer) })

	// Held until the process ends, so it covers everything below that touches the database or the files beside it.
	lock, err := storage.LockDatabase(context.Background(), cfg.DBPath, "nexul-server "+version.Version)
	if err != nil {
		fail(err)
	}
	defer func() {
		if err := lock.Release(); err != nil {
			logger.Error("release the database", "error", err)
		}
	}()
	store, encKey, restored := bootstrapStore(cfg, lock, logger, gate)
	gate.say("Starting Nexul's services")
	defer func() {
		if err := store.Close(); err != nil {
			logger.Error("close store", "error", err)
		}
	}()

	bus := bootstrapBus(logger, store)
	defer func() {
		if err := bus.Close(); err != nil {
			logger.Error("close bus", "error", err)
		}
	}()

	svc := wireCoreServices(cfg, store, encKey, bus, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := svc.automationSeeder.Seed(ctx); err != nil {
		fail(fmt.Errorf("seed default automations: %w", err))
	}
	// `nexul install` prints the setup code from this file; it goes away once the first user exists.
	if err := svc.authSvc.WriteSetupCode(ctx); err != nil {
		fail(fmt.Errorf("write setup code: %w", err))
	}

	wireDomainEventSubscriptions(ctx, bus, svc)
	recordRestore(ctx, svc.backupsSvc, restored, logger)
	// stop ends the server as a signal would; its service manager starts it again, which swaps a staged restore in.
	svc.backupsSvc.Start(ctx, stop)
	defer svc.backupsSvc.Close()
	startSecretManagers(ctx, svc.secretManagers, warmSecrets(svc.secretCache, svc.connectorsSvc, svc.authSvc, logger))
	wireIntegrationFanout(ctx, bus, store, svc, logger)
	wsHandler, runnerSvc, runnerHTTP, automationsDialin := startBackgroundWorkers(ctx, cfg, store, bus, svc, logger, logRelay)
	// runner is constructed above, after deploy (wireCoreServices); closing the machine-import cycle here
	// mirrors deploy's own dns seams (SetGatewayLookup/SetExposureManager), just wired one phase later.
	svc.deploySvc.SetMachineLookup(deployMachineLookupAdapter{runner: runnerSvc, machines: store.Machines})
	svc.deploySvc.SetSecretReaders(runnerSvc)
	svc.deploySvc.SetMachineDiscoverer(deployMachineDiscovererAdapter{runner: runnerSvc})
	liveHub, agentHandler := wireLiveHubAndAgent(ctx, bus, store, svc, logger)
	startOutboxRelay(ctx, store, bus, svc, logger)

	gate.open(buildRoutes(cfg, bus, store, svc, wsHandler, runnerSvc, runnerHTTP, automationsDialin, liveHub, agentHandler, logger).Handler)

	if err := wsHandler.Run(ctx); err != nil {
		fail(fmt.Errorf("ws handler: %w", err))
	}
	automationsDialin.CloseAll("shutdown")

	shutdownServer(httpServer)
	logger.Info("server stopped")
}

// requestUserID prefers the session/PAT user over an integration-scoped actor; an empty id fails the caller's check.
func requestUserID(r *http.Request) string {
	if u := auth.UserFromCtx(r.Context()); u != nil {
		return u.ID
	}
	if a, ok := identity.ActorFromCtx(r.Context()); ok {
		return a.ID
	}
	return ""
}

// requireUserID puts the request's user id in context for the handlers that read identity.UserID, and 401s without one.
func requireUserID(next http.Handler) http.Handler {
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := requestUserID(r)
		if userID == "" {
			httpx.WriteError(w, apperrs.ErrUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(identity.WithUserID(r.Context(), userID)))
	})
	return httpx.WithRoutes(wrapped, httpx.RoutesOf(next))
}

// resolveAuditActor prefers a token identity over a user id; unauthenticated requests aren't audited.
func resolveAuditActor(ctx context.Context) integrations.AuditActor {
	if a := automations.AutomationFromCtx(ctx); a != nil {
		return integrations.AuditActor{Type: "automation", ID: a.ID, TokenID: a.TokenPrefix, Via: "automation"}
	}
	if use := deploy.CredentialFromCtx(ctx); use != nil {
		return integrations.AuditActor{Type: "stack", ID: use.StackID, TokenID: use.TokenID, Via: "stack"}
	}
	if ia := integrations.IntegrationFromCtx(ctx); ia != nil {
		return integrations.AuditActor{Type: "integration", ID: ia.Install.ID, TokenID: ia.Token.ID, Via: "integration"}
	}
	if u := auth.UserFromCtx(ctx); u != nil {
		via := auth.ViaFromCtx(ctx)
		return integrations.AuditActor{Type: "user", ID: u.ID, Via: via.Kind, ViaComputerID: via.ComputerID, ViaTrailID: via.TrailID}
	}
	return integrations.AuditActor{}
}

// currentUserID reads the user id RequireAuth already resolved into the request context.
func currentUserID(r *http.Request) string {
	if u := auth.UserFromCtx(r.Context()); u != nil {
		return u.ID
	}
	return ""
}

// serveHTTP exits non-zero when the server cannot serve, such as a port another program holds, so whatever started it
// sees the start failed.
func serveHTTP(srv *http.Server) {
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fail(fmt.Errorf("serve http on %s: %w", srv.Addr, err))
	}
}

// mountGateway registers both the exact prefix and its trailing-slash subtree; a bare path alone 307s to the slash.
func mountGateway(mux *httpx.ServeMux, prefix string, h http.Handler) {
	if prefix == "/api" || strings.HasPrefix(prefix, "/api/") {
		if httpx.RoutesOf(h) == nil {
			panic("API gateway handlers must expose tracked routes")
		}
	}
	mux.Mount(prefix, h)
}

// mountExact serves each of h's own routes at its exact pattern, for a handler whose paths lie under a prefix another
// one holds: the more specific pattern wins.
func mountExact(mux *httpx.ServeMux, h http.Handler) {
	routes := httpx.RoutesOf(h)
	if len(routes) == 0 {
		panic("API gateway handlers must expose tracked routes")
	}
	for _, route := range routes {
		mux.Handle(route.Method+" "+route.Path, h)
	}
}

// withIdentity attaches the user as the acting identity so permission checks (docs, access) see who is calling.
func withIdentity(next http.Handler) http.Handler { return attachIdentity(next, false) }

// withMCPIdentity is withIdentity for the MCP endpoint, which serves a session's bearer like any token: its calls are
// marked as an agent's, so none passes for a person deciding on their own device.
func withMCPIdentity(next http.Handler) http.Handler { return attachIdentity(next, true) }

func attachIdentity(next http.Handler, overMCP bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A setup pass acts for the server during first run: auth confines it to the setup routes, and nobody is a member yet.
		if u := auth.UserFromCtx(r.Context()); u != nil && u.ID != auth.SetupUserID {
			via := auth.ViaFromCtx(r.Context())
			r = r.WithContext(identity.WithActor(r.Context(), identity.Actor{
				ID: u.ID, Viewer: auth.ViewerFromCtx(r.Context()), Grant: auth.GrantFromCtx(r.Context()), Toolset: string(auth.ToolsetFromCtx(r.Context())),
				WritesMemories: auth.WritesMemoriesFromCtx(r.Context()),
				Session:        auth.SessionFromCtx(r.Context()) != nil, MCP: overMCP, Projects: auth.ProjectsFromCtx(r.Context()),
				Run: via.Kind == "run", Trail: via.TrailID,
			}))
		}
		next.ServeHTTP(w, r)
	})
}

// withAccessMemo gives each API request its own memo of access reads, so a list reads each permission layer once
// however many rows it checks (ADR 0135).
func withAccessMemo(a *access.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(access.WithMemo(r.Context(), a.NewMemo())))
	})
}

func fail(err error) {
	_, _ = fmt.Fprintln(os.Stderr, "nexul:", err) // best-effort diagnostic; exit code carries the real result
	os.Exit(1)
}
