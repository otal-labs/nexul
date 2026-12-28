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
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/logstore"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
)

// startBackgroundWorkers builds the runner handler and subscribes it, and starts the loops; startOutboxRelay comes after.
func startBackgroundWorkers(ctx context.Context, cfg *config.Config, store *storage.Store, bus *inprocess.Bus, svc *coreServices, logger *slog.Logger, logRelay *logging.Relay) (wsHandler *runner.Handler, runnerSvc *runner.Service, runnerHTTP *runner.HTTPHandler, automationsDialin *automations.DialinHandler) {
	// The sole occupancy feed on localhost/dev, where LiveKit's webhook can't reach back to this instance.
	logging.Loop(ctx, logger, "voiceSvc.RunReconciliation", func(ctx context.Context) { svc.voiceSvc.RunReconciliation(ctx, logger) })
	logging.Loop(ctx, logger, "voiceSvc.RunSweeps", func(ctx context.Context) { svc.voiceSvc.RunSweeps(ctx, logger) })
	logging.Loop(ctx, logger, "transcriptsSvc.Run", func(ctx context.Context) { svc.transcriptsSvc.Run(ctx) })
	logging.Loop(ctx, logger, "repoHooks.ensureAll", func(ctx context.Context) { svc.repoHooks.ensureAll(ctx, store.Projects.ListAllRepos, logger) })
	logging.Loop(ctx, logger, "mask old runs", func(ctx context.Context) { store.OldRunMasking.Run(ctx, time.Minute, logger) })
	// Pairing through a tunnel is retired: whatever tunnels are left go from Cloudflare, retried on every boot until none is.
	logging.Loop(ctx, logger, "retire computer tunnels", func(ctx context.Context) {
		if err := svc.pairingSvc.RetireTunnels(ctx); err != nil {
			logger.Warn("computer tunnels not retired", "error", err)
		}
	})
	// Each owner of a computer still on a tunnel or an address is told once to move it; its receipt keeps restarts quiet.
	if err := svc.pairingSvc.AnnounceMoves(ctx); err != nil {
		logger.Warn("move notices not sent", "error", err)
	}

	wsHandler = runner.NewHandler(runner.HandlerConfig{
		Bus:           bus,
		Repo:          store.Runners,
		Machines:      store.Machines,
		Upgrades:      store.InstanceUpgrades,
		Teardowns:     store.Teardowns,
		Envs:          runnerEnvLookupAdapter{deploy: svc.deploySvc},
		ContainerEnvs: runnerEnvLookupAdapter{deploy: svc.deploySvc},
		MaskHealth:    svc.deploySvc.MaskHealthOutput,
		GitTokens:     svc.gitRouter,
		Logger:        logger,
		Logs:          logRelay,
		Metrics:       true,
	})
	if err := wsHandler.Subscribe(ctx); err != nil {
		fail(fmt.Errorf("subscribe runner handler: %w", err))
	}
	svc.computers.handler.Store(wsHandler)
	// dns can only join a connected runner's gateway once the WS handler exists (workers start after core services).
	svc.dnsSvc.SetRunnerJoin(dnsRunnerJoinAdapter{handler: wsHandler})
	svc.deploySvc.SetLogSource(deployLogSourceAdapter{handler: wsHandler})
	svc.deploySvc.SetJobs(store.StackJobs, stackJobRunner{handler: wsHandler})
	svc.deploySvc.SetDatabases(ctx, store.StackDatabases, databaseRunner{wsHandler}, svc.backupsSvc)
	svc.deploySvc.SetScans(store.StackScans, imageScanner{wsHandler})
	svc.deploySvc.SetLeftCopies(store.LeftCopies, wsHandler, func(ctx context.Context, machine string, left deploy.LeftContainers) ([]string, error) {
		return svc.dnsSvc.ServedOn(ctx, machine, dns.LeftContainers(left))
	})
	svc.deploySvc.SetMachineOnline(wsHandler.MachineOnline)
	svc.repositorySvc.SetPlanner(buildPlanner{access: svc.accessSvc, git: svc.gitRouter, runners: wsHandler})
	wireCopyRoutes(svc, store, stackSleeper{wsHandler}, cfg.AuthSecret)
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
		WithInstanceSettings(runner.InstanceSettings{
			License:  func(ctx context.Context) (any, error) { return svc.licenseSvc.Status(ctx) },
			SSO:      func(ctx context.Context) (any, error) { return svc.ssoSvc.View(ctx) },
			SAML:     func(ctx context.Context) (any, error) { return svc.ssoSvc.SAMLView(ctx) },
			Branding: func(ctx context.Context) (any, error) { return svc.brandingSvc.Get(ctx) },
			Audit:    func(ctx context.Context) (any, error) { return svc.auditlogSvc.View(ctx) },
			Email: func(ctx context.Context) (any, error) {
				st, err := svc.emailSvc.Settings(ctx)
				if errors.Is(err, apperrs.ErrForbidden) {
					return nil, nil
				}
				return st, err
			},
			Backups: func(ctx context.Context) (any, error) { return svc.backupsSvc.Summary(ctx) },
			SearchIndex: func(ctx context.Context) (any, error) {
				v, err := svc.searchIndexSvc.View(ctx)
				if errors.Is(err, apperrs.ErrForbidden) {
					return nil, nil
				}
				return v, err
			},
		}).
		WithOldRunMasking(store.OldRunMasking.Status).
		WithStylingGuide(branding.StylingGuide()).
		WithShells(store.ShellJobs, wsHandler).
		WithStacks(func(ctx context.Context, stackID string) error {
			_, err := svc.deploySvc.StackFor(ctx, stackID, permissions.StacksRead)
			return err
		}).
		WithMetrics(store.MachineMetrics).
		WithReadableDeploys(svc.deploySvc.ReadableIDs)
	// A sample replaces its minute, so a redelivery changes nothing and needs no dedupe receipt.
	mustSubscribe(ctx, bus, "runner.machine_metrics", runner.TopicMachineMetrics, "", runnerSvc.HandleMachineMetrics, inprocess.WithoutDedupe())
	if cfg.LogsURL != nil {
		runnerSvc.WithLogs(logstore.New(logstore.Config{URL: cfg.LogsURL, Email: cfg.LogsEmail, Password: cfg.LogsPassword}))
	}
	svc.computers.svc.Store(runnerSvc)
	svc.deploySvc.SetContainerShells(runnerSvc)
	logging.Loop(ctx, logger, "runnerSvc.RunShellAccess", func(ctx context.Context) {
		runnerSvc.RunShellAccess(ctx, store.CommitsTo(storage.ShellAccessWrites...).Next)
	})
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
		Audience: automationAudienceOf(svc, store),
		Wake:     store.CommitsTo(storage.DialinWrites...).Next,
		Appended: store.CommitsTo(storage.EventLogWrites...).Next,
		Logger:   logger,
	})
	svc.automationsSvc.SetConnectionRegistry(automationsDialin)
	svc.automationRunsSvc.SetInFlight(automationsDialin.InFlight)
	svc.automationHostsSvc.WithLogs(logRelay)
	svc.automationHostsSvc.SetConnectionRegistry(automationsDialin)
	// `nexul install` enrolls the bundled automations host from this file; it goes away once that host is enrolled.
	if err := svc.automationHostsSvc.WriteInstanceEnrollment(ctx); err != nil {
		fail(fmt.Errorf("write instance automations host enrollment: %w", err))
	}
	logging.Loop(ctx, logger, "automations.RunCleanupLoop", func(ctx context.Context) {
		automations.RunCleanupLoop(ctx, svc.automationRunsSvc, 30*24*time.Hour, time.Hour, logger)
	})
	logging.Loop(ctx, logger, "notifSvc.RunCleanupLoop", func(ctx context.Context) { svc.notifSvc.RunCleanupLoop(ctx, logger) })
	logging.Loop(ctx, logger, "ssoSvc.RunRecheckLoop", func(ctx context.Context) { svc.ssoSvc.RunRecheckLoop(ctx, time.Hour, logger) })
	logging.Loop(ctx, logger, "licenseSvc.RunRefreshLoop", func(ctx context.Context) { svc.licenseSvc.RunRefreshLoop(ctx, 6*time.Hour, logger) })
	logging.Loop(ctx, logger, "searchIndexSvc.Run", func(ctx context.Context) {
		svc.searchIndexSvc.Run(ctx, store.CommitsTo(storage.SearchIndexWrites...).Next)
	})
	logging.Loop(ctx, logger, "traceSvc.Run", func(ctx context.Context) { svc.traceSvc.Run(ctx) })
	logging.Loop(ctx, logger, "ssoSvc.RunSAMLRefreshLoop", func(ctx context.Context) { svc.ssoSvc.RunSAMLRefreshLoop(ctx, time.Hour, logger) })
	logging.Loop(ctx, logger, "deploySvc.RunRequestCounts", func(ctx context.Context) {
		svc.deploySvc.RunRequestCounts(ctx, store.CommitsTo(storage.RequestCountWrites...).Next, logger)
	})
	// The first look after an upgrade only records where each stack stands; a later start catches what changed meanwhile.
	if err := svc.deploySvc.LookAtScorecards(ctx, deploy.ScorecardScope{}); err != nil {
		logger.Warn("couldn't look at the stacks' scorecards", "error", err)
	}
	logging.Loop(ctx, logger, "deploySvc.RunChecks", func(ctx context.Context) { svc.deploySvc.RunChecks(ctx, logger) })
	logging.Loop(ctx, logger, "deploySvc.RunJobs", func(ctx context.Context) { svc.deploySvc.RunJobs(ctx, logger) })
	logging.Loop(ctx, logger, "deploySvc.RunDatabaseBackups", func(ctx context.Context) { svc.deploySvc.RunDatabaseBackups(ctx, logger) })
	logging.Loop(ctx, logger, "deploySvc.RunScans", func(ctx context.Context) { svc.deploySvc.RunScans(ctx, logger) })
	logging.Loop(ctx, logger, "deploySvc.RunPages", func(ctx context.Context) {
		svc.deploySvc.RunPages(ctx, store.CommitsTo(storage.PageWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "integrationsSvc.RunAuditRetention", func(ctx context.Context) {
		svc.integrationsSvc.RunAuditRetention(ctx, svc.auditlogSvc.RetentionDays, logger)
	})
	logging.Loop(ctx, logger, "auditlogSvc.NewRelay", func(ctx context.Context) {
		svc.auditlogSvc.NewRelay(store.CommitsTo(storage.AuditStreamWrites...).Next, logger).Run(ctx)
	})
	logging.Loop(ctx, logger, "notifSvc.RunDestinationRelay", func(ctx context.Context) {
		svc.notifSvc.RunDestinationRelay(ctx, store.CommitsTo(storage.DestinationRelayWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "pairingSvc.RunShellUpkeep", func(ctx context.Context) { svc.pairingSvc.RunShellUpkeep(ctx, logger) })
	logging.Loop(ctx, logger, "secretScanSvc.Run", func(ctx context.Context) { svc.secretScanSvc.Run(ctx, logger) })
	logging.Loop(ctx, logger, "stackSyncSvc.Run", func(ctx context.Context) {
		svc.stackSyncSvc.Run(ctx, store.CommitsTo(storage.StackSyncWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "gitHostEvents.Run", func(ctx context.Context) {
		svc.gitHostEvents.Run(ctx, store.CommitsTo(storage.GitHostDeliveryWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "docs.RunSettleLoop", func(ctx context.Context) {
		docs.RunSettleLoop(ctx, store.Docs, store.CommitsTo(storage.SettleWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "docsSvc.RunMirrorLoop", func(ctx context.Context) {
		svc.docsSvc.RunMirrorLoop(ctx, store.CommitsTo(storage.DocsMirrorWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "dnsSvc.RunTrialLoop", func(ctx context.Context) {
		svc.dnsSvc.RunTrialLoop(ctx, store.CommitsTo(storage.TrialWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "calendarSvc.RunReminderLoop", func(ctx context.Context) {
		svc.calendarSvc.RunReminderLoop(ctx, store.CommitsTo(storage.ReminderWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "emailSvc.RunMissedLoop", func(ctx context.Context) {
		svc.emailSvc.RunMissedLoop(ctx, store.CommitsTo(storage.MissedMailWrites...).Next, store.CommitsTo(storage.Writes("connector_credentials")).Next, logger)
	})
	logging.Loop(ctx, logger, "notifSvc.RunShippedDigestLoop", func(ctx context.Context) {
		svc.notifSvc.RunShippedDigestLoop(ctx, store.CommitsTo(storage.ShippedDigestWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "authSvc.RunAccessReviewReminderLoop", func(ctx context.Context) {
		svc.authSvc.RunAccessReviewReminderLoop(ctx, store.CommitsTo(storage.AccessReviewReminderWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "ticketsSvc.RunBoardLinks", func(ctx context.Context) { svc.ticketsSvc.RunBoardLinks(ctx, logger) })
	logging.Loop(ctx, logger, "ticketsSvc.RunBoardMail", func(ctx context.Context) {
		svc.ticketsSvc.RunBoardMail(ctx, store.CommitsTo(storage.BoardMailWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "ticketsSvc.RunVisualSweep", func(ctx context.Context) { svc.ticketsSvc.RunVisualSweep(ctx, logger) })
	logging.Loop(ctx, logger, "ticketsSvc.RunClaimExpiry", func(ctx context.Context) {
		svc.ticketsSvc.RunClaimExpiry(ctx, store.CommitsTo(storage.ClaimExpiryWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "chatSvc.RunScheduleLoop", func(ctx context.Context) {
		svc.chatSvc.RunScheduleLoop(ctx, store.CommitsTo(storage.ScheduleWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "issueSyncSvc.RunSweepLoop", func(ctx context.Context) {
		svc.issueSyncSvc.RunSweepLoop(ctx, store.CommitsTo(storage.IssueSweepWrites...).Next, logger)
	})
	logging.Loop(ctx, logger, "importsSvc.Run", func(ctx context.Context) { svc.importsSvc.Run(ctx, store.CommitsTo(storage.ImportWrites...).Next) })
	logging.Loop(ctx, logger, "exportsSvc.Run", func(ctx context.Context) { svc.exportsSvc.Run(ctx, store.CommitsTo(storage.ExportWrites...).Next) })
	logging.Loop(ctx, logger, "issueSyncSvc.RunPushLoop", func(ctx context.Context) {
		svc.issueSyncSvc.RunPushLoop(ctx, store.CommitsTo(storage.IssuePushWrites...).Next, logger)
	})

	return wsHandler, runnerSvc, runnerHTTP, automationsDialin
}

// startOutboxRelay is the last of the boot wiring: a row relayed before its consumer subscribed reaches nobody and is
// marked published, so every subscription comes first. Deploys the last process was carrying end before it starts.
func startOutboxRelay(ctx context.Context, store *storage.Store, bus *inprocess.Bus, svc *coreServices, logger *slog.Logger) {
	if err := svc.deploySvc.RecoverAfterRestart(ctx); err != nil {
		logger.Error("recover deploys after restart", "error", err)
	}
	revoked, err := svc.authSvc.RevokeRunPATs(ctx, runGoesOn(store))
	if err != nil {
		logger.Error("revoke run tokens the last process left", "error", err)
	}
	if revoked > 0 {
		logger.Info("revoked run tokens the last process left", "count", revoked)
	}
	relay := outbox.NewRelay(store.Outbox, bus, outbox.RelayConfig{Wake: store.CommitsTo(storage.OutboxRelayWrites...).Next, Behind: bus.Behind, Together: liveLanes(), Logger: logger})
	logging.Loop(ctx, logger, "outbox relay", func(ctx context.Context) {
		if err := relay.Run(ctx); err != nil {
			logger.Error("outbox relay stopped", "error", err)
		}
	})
}

// runGoesOn is whether a play run is still going, whose token a restart must leave it (ADR 0606).
func runGoesOn(store *storage.Store) func(ctx context.Context, trailID string) (bool, error) {
	return func(ctx context.Context, trailID string) (bool, error) {
		t, err := store.PlayTrails.GetTrail(ctx, trailID)
		if errors.Is(err, apperrs.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return t.State.Active(), nil
	}
}
