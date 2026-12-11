package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/logstore"
	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
)

// startBackgroundWorkers builds the runner handler and subscribes it, and starts the loops; startOutboxRelay comes after.
func startBackgroundWorkers(ctx context.Context, cfg *config.Config, store *storage.Store, bus *inprocess.Bus, svc *coreServices, logger *slog.Logger, logRelay *logging.Relay) (wsHandler *runner.Handler, runnerSvc *runner.Service, runnerHTTP *runner.HTTPHandler, automationsDialin *automations.DialinHandler) {
	// The sole occupancy feed on localhost/dev, where LiveKit's webhook can't reach back to this instance.
	go svc.voiceSvc.RunReconciliation(ctx, logger)
	go svc.voiceSvc.RunSweeps(ctx, logger)
	go svc.repoHooks.ensureAll(ctx, store.Projects.ListAllRepos, logger)
	// Pairing through a tunnel is retired: whatever tunnels are left go from Cloudflare, retried on every boot until none is.
	go func() {
		if err := svc.pairingSvc.RetireTunnels(ctx); err != nil {
			logger.Warn("computer tunnels not retired", "error", err)
		}
	}()
	// Each owner of a computer still on a tunnel or an address is told once to move it; its receipt keeps restarts quiet.
	if err := svc.pairingSvc.AnnounceMoves(ctx); err != nil {
		logger.Warn("move notices not sent", "error", err)
	}

	wsHandler = runner.NewHandler(runner.HandlerConfig{
		Bus:       bus,
		Repo:      store.Runners,
		Machines:  store.Machines,
		Upgrades:  store.InstanceUpgrades,
		Teardowns: store.Teardowns,
		Envs:      runnerEnvLookupAdapter{deploy: svc.deploySvc},
		GitTokens: svc.gitRouter,
		Logger:    logger,
		Logs:      logRelay,
		Metrics:   true,
	})
	if err := wsHandler.Subscribe(ctx); err != nil {
		fail(fmt.Errorf("subscribe runner handler: %w", err))
	}
	svc.computers.handler.Store(wsHandler)
	// dns can only join a connected runner's gateway once the WS handler exists (workers start after core services).
	svc.dnsSvc.SetRunnerJoin(dnsRunnerJoinAdapter{handler: wsHandler})
	svc.deploySvc.SetLogSource(deployLogSourceAdapter{handler: wsHandler})
	releaseClient := release.New(release.Config{
		TokenSource: func(ctx context.Context) (string, error) {
			return svc.connectorsSvc.AccessToken(ctx, "github")
		},
	})
	runnerSvc = runner.NewService(store.Runners, wsHandler).WithMachines(store.Machines).WithManaged(store.Services).WithTunnelDescriber(runnerTunnelDescriberAdapter{dns: svc.dnsSvc}).WithInstall(runner.InstallConfig{
		Settings:   dnsSettingsAdapter{store.Settings},
		Release:    releaseClient,
		SiteURL:    cfg.SiteURL,
		ReleaseURL: cfg.ReleaseURL,
		TokenKey:   crypto.DeriveKey("nexul computer enrollment token key:" + cfg.AuthSecret),
	}).WithUpgrades(store.InstanceUpgrades).WithBus(bus).WithGate(svc.accessSvc).
		WithEnrollDir(filepath.Join(filepath.Dir(cfg.DBPath), "enroll")).
		WithAutomationsHosts(runnerAutomationsHostsAdapter{svc: svc.automationHostsSvc}).
		WithLicense(func(ctx context.Context) (any, error) { return svc.licenseSvc.Status(ctx) }).
		WithSSO(func(ctx context.Context) (any, error) { return svc.ssoSvc.View(ctx) }).
		WithSAML(func(ctx context.Context) (any, error) { return svc.ssoSvc.SAMLView(ctx) }).
		WithBranding(func(ctx context.Context) (any, error) { return svc.brandingSvc.Get(ctx) }).
		WithAudit(func(ctx context.Context) (any, error) { return svc.auditlogSvc.View(ctx) }).
		WithEmail(func(ctx context.Context) (any, error) {
			st, err := svc.emailSvc.Settings(ctx)
			if errors.Is(err, apperrs.ErrForbidden) {
				return nil, nil
			}
			return st, err
		}).
		WithBackups(func(ctx context.Context) (any, error) { return svc.backupsSvc.Summary(ctx) }).
		WithStylingGuide(branding.StylingGuide()).
		WithShells(store.ShellJobs, wsHandler).
		WithMetrics(store.MachineMetrics)
	// A sample replaces its minute, so a redelivery changes nothing and needs no dedupe receipt.
	mustSubscribe(ctx, bus, "runner.machine_metrics", runner.TopicMachineMetrics, "", runnerSvc.HandleMachineMetrics, inprocess.WithoutDedupe())
	if cfg.LogsURL != nil {
		runnerSvc.WithLogs(logstore.New(logstore.Config{URL: cfg.LogsURL, Email: cfg.LogsEmail, Password: cfg.LogsPassword}))
	}
	svc.computers.svc.Store(runnerSvc)
	// `nexul install` enrolls the bundled runner from this file; it goes away once that runner is enrolled.
	if err := runnerSvc.WriteInstanceEnrollment(ctx); err != nil {
		fail(fmt.Errorf("write instance runner enrollment: %w", err))
	}
	// The update frame needs the same settings reader and release client, only available once runnerSvc exists.
	wsHandler.SetUpdateSource(dnsSettingsAdapter{store.Settings}, releaseClient)
	runnerHTTP = runner.NewHTTPHandler(runnerSvc)
	resolvePendingUpgrade(ctx, runnerSvc, logger)

	// SetConnectionRegistry closes the Service<->DialinHandler cycle so a revoked token force-drops a live connection.
	automationsDialin = automations.NewDialinHandler(svc.automationsSvc, automations.DialinConfig{
		Repo:     store.Automations,
		Cursors:  store.AutomationCursors,
		EventLog: store.AutomationEventLog,
		Runs:     store.AutomationRuns,
		Secrets:  svc.automationSecretsSvc,
		Scope:    automationScope{lookup: store.EventWorkspaces},
		Wake:     store.CommitsTo(storage.DialinWrites...).Next,
		Logger:   logger,
	})
	svc.automationsSvc.SetConnectionRegistry(automationsDialin)
	svc.automationHostsSvc.WithLogs(logRelay)
	svc.automationHostsSvc.SetConnectionRegistry(automationsDialin)
	// `nexul install` enrolls the bundled automations host from this file; it goes away once that host is enrolled.
	if err := svc.automationHostsSvc.WriteInstanceEnrollment(ctx); err != nil {
		fail(fmt.Errorf("write instance automations host enrollment: %w", err))
	}
	go automations.RunCleanupLoop(ctx, svc.automationRunsSvc, 30*24*time.Hour, time.Hour, logger)
	go svc.notifSvc.RunCleanupLoop(ctx, logger)
	go svc.ssoSvc.RunRecheckLoop(ctx, time.Hour, logger)
	go svc.licenseSvc.RunRefreshLoop(ctx, 6*time.Hour, logger)
	go svc.traceSvc.Run(ctx)
	go svc.ssoSvc.RunSAMLRefreshLoop(ctx, time.Hour, logger)
	go svc.deploySvc.RunRequestCounts(ctx, logger)
	go svc.deploySvc.RunChecks(ctx, logger)
	go svc.integrationsSvc.RunAuditRetention(ctx, svc.auditlogSvc.RetentionDays, logger)
	go svc.auditlogSvc.NewRelay(store.CommitsTo(storage.AuditStreamWrites...).Next, logger).Run(ctx)
	go svc.notifSvc.RunDestinationRelay(ctx, store.CommitsTo(storage.DestinationRelayWrites...).Next, logger)
	go svc.pairingSvc.RunShellUpkeep(ctx, logger)
	go svc.secretScanSvc.Run(ctx, logger)
	go docs.RunSettleLoop(ctx, store.Docs, store.CommitsTo(storage.SettleWrites...).Next, logger)
	go svc.docsSvc.RunMirrorLoop(ctx, store.CommitsTo(storage.DocsMirrorWrites...).Next, logger)
	go svc.dnsSvc.RunTrialLoop(ctx, store.CommitsTo(storage.TrialWrites...).Next, logger)
	go svc.calendarSvc.RunReminderLoop(ctx, store.CommitsTo(storage.ReminderWrites...).Next, logger)
	go svc.emailSvc.RunMissedLoop(ctx, store.CommitsTo(storage.MissedMailWrites...).Next, logger)
	go svc.notifSvc.RunShippedDigestLoop(ctx, store.CommitsTo(storage.ShippedDigestWrites...).Next, logger)
	go svc.ticketsSvc.RunClaimExpiry(ctx, store.CommitsTo(storage.ClaimExpiryWrites...).Next, logger)
	go svc.chatSvc.RunScheduleLoop(ctx, store.CommitsTo(storage.ScheduleWrites...).Next, logger)
	go svc.issueSyncSvc.RunSweepLoop(ctx, store.CommitsTo(storage.IssueSweepWrites...).Next, logger)
	go svc.importsSvc.Run(ctx, store.CommitsTo(storage.ImportWrites...).Next)
	go svc.exportsSvc.Run(ctx, store.CommitsTo(storage.ExportWrites...).Next)
	go svc.issueSyncSvc.RunPushLoop(ctx, store.CommitsTo(storage.IssuePushWrites...).Next, logger)

	return wsHandler, runnerSvc, runnerHTTP, automationsDialin
}

// startOutboxRelay is the last of the boot wiring: a row relayed before its consumer subscribed reaches nobody and is
// marked published, so every subscription comes first. Deploys the last process was carrying end before it starts.
func startOutboxRelay(ctx context.Context, store *storage.Store, bus *inprocess.Bus, svc *coreServices, logger *slog.Logger) {
	if err := svc.deploySvc.RecoverAfterRestart(ctx); err != nil {
		logger.Error("recover deploys after restart", "error", err)
	}
	revoked, err := svc.authSvc.RevokeRunPATs(ctx)
	if err != nil {
		logger.Error("revoke run tokens the last process left", "error", err)
	}
	if revoked > 0 {
		logger.Info("revoked run tokens the last process left", "count", revoked)
	}
	relay := outbox.NewRelay(store.Outbox, bus, outbox.RelayConfig{Wake: store.CommitsTo(storage.OutboxRelayWrites...).Next, Logger: logger})
	go func() {
		if err := relay.Run(ctx); err != nil {
			logger.Error("outbox relay stopped", "error", err)
		}
	}()
}
