package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/topology"
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/voice"
	"github.com/otal-labs/nexul/internal/workspace"
)

// pushesRunnersMayClone drops a push to a repository a runner could not clone (no project links it, its installation
// is not assigned to the project's workspace, or GitHub refuses it), so it queues no build that fails at dispatch.
func pushesRunnersMayClone(git gitProviderRouter, next eventbus.Handler) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var p gitprovider.PushEvent
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return next(ctx, ev)
		}
		err := git.mayClone(ctx, p.Owner, p.Repo)
		if permissions.Refused(err) || errors.Is(err, apperrs.ErrInvalid) || errors.Is(err, apperrs.ErrUnauthorized) {
			logging.FromCtx(ctx).Debug("push ignored: no runner may clone the repository", "repo", p.Owner+"/"+p.Repo, "reason", err)
			return nil
		}
		if err != nil {
			return err
		}
		return next(ctx, ev)
	}
}

// mustSubscribe registers a fan-out handler, exiting on failure like every other startup wiring step.
func mustSubscribe(ctx context.Context, bus *inprocess.Bus, consumer, topic, note string, h eventbus.Handler, opts ...inprocess.SubscribeOption) {
	if err := bus.SubscribeWithConsumer(ctx, consumer, topic, h, opts...); err != nil {
		fail(fmt.Errorf("subscribe %s%s: %w", topic, note, err))
	}
}

// mustSubscribeInOrder is mustSubscribe for topics whose events the handler takes in the order they were written.
func mustSubscribeInOrder(ctx context.Context, bus *inprocess.Bus, consumer string, topics []string, note string, h eventbus.Handler, opts ...inprocess.SubscribeOption) {
	if err := bus.SubscribeInOrder(ctx, consumer, topics, h, opts...); err != nil {
		fail(fmt.Errorf("subscribe %v%s: %w", topics, note, err))
	}
}

// handledBy is a domain's handler function bound to the service it works on.
func handledBy[S any](svc S, handle func(context.Context, S, eventbus.Event) error) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error { return handle(ctx, svc, ev) }
}

// routesOnConnectHandler has dns re-send the proxy routes of the machine a runner just connected on.
func routesOnConnectHandler(machines *storage.MachinesRepo, dnsSvc *dns.Service) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e runner.RunnerConnectedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", runner.TopicRunnerConnected, err))
		}
		if e.MachineID == "" {
			return nil
		}
		m, err := machines.Get(ctx, e.MachineID)
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return dnsSvc.SyncMachineRoutes(ctx, m.Name)
	}
}

// exposureReconcileHandler hands dns the containers a healthy deploy started, read off the event itself so it
// never races the consumer that writes the same report into the services table.
func exposureReconcileHandler(deploySvc *deploy.Service, dnsSvc *dns.Service) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e deploy.DeployStatusChangedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", deploy.TopicDeployStatusChanged, err))
		}
		if deploy.Status(e.Status) != deploy.StatusHealthy {
			return nil
		}
		d, err := deploySvc.Get(ctx, e.ID)
		if err != nil {
			return err
		}
		if d.StackID == "" {
			return nil
		}
		stack, err := deploySvc.GetStack(ctx, d.StackID)
		if err != nil {
			return err
		}
		containers, err := deploySvc.ListServices(ctx, d.StackID)
		if err != nil {
			return err
		}
		left, err := dnsSvc.ReconcileExposures(ctx, runningTargets(stack, containers, e))
		if len(left) > 0 {
			d.Status = deploy.StatusHealthy // as the event has it: another consumer may not have written it yet
			err = errors.Join(err, deploySvc.SayAfter(ctx, d, strings.Join(left, "; ")+"."))
		}
		return err
	}
}

// runningTargets is each container of a healthy deploy as it runs now: its reported name and networks, or, when
// the runner sent no report at all, the name and network it was started with.
func runningTargets(stack *deploy.Stack, containers []*deploy.Container, e deploy.DeployStatusChangedEvent) []dns.ExposureTarget {
	report := make(map[string]deploy.ObservedService, len(e.Services))
	for _, o := range e.Services {
		report[o.Name] = o
	}
	guessed := deploy.GuessedService(stack, containers, e)
	out := make([]dns.ExposureTarget, 0, len(containers))
	for _, c := range containers {
		t := exposureTargetFor(stack, c)
		o, reported := report[c.Name]
		if !reported && guessed != "" {
			o, reported = report[guessed], true
		}
		if len(e.Services) > 0 && !reported {
			continue
		}
		if reported && o.Status != string(deploy.ServiceStatusRunning) && o.Status != string(deploy.ServiceStatusHealthy) {
			continue
		}
		if reported {
			t.Name, t.Networks = o.ContainerName, networkNames(o.Networks)
		}
		t.Running, t.Placeholder = true, false
		out = append(out, *t)
	}
	return out
}

// wireOnCallSubscriptions tells people about pages and weeks, and follows who is on each rotation.
func wireOnCallSubscriptions(ctx context.Context, bus *inprocess.Bus, svc *coreServices) {
	mustSubscribe(ctx, bus, "notifications", deploy.TopicOnCallPaged, "", handledBy(svc.notifSvc, workspace.HandleOnCallPaged))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicOnCallOver, "", handledBy(svc.notifSvc, workspace.HandleOnCallOver))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicOnCallAssigned, "", handledBy(svc.notifSvc, workspace.HandleOnCallAssigned))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicOnCallHandover, "", handledBy(svc.notifSvc, workspace.HandleOnCallHandover))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicOnCallEmpty, "", handledBy(svc.notifSvc, workspace.HandleOnCallEmpty))
	mustSubscribe(ctx, bus, "deploy.on_call", deploy.TopicOnCallChanged, "", svc.deploySvc.HandleOnCallChanged)
	for _, topic := range []string{
		roles.TopicUpdated, access.TopicGrantChanged, tenancy.TopicWorkspaceMemberAdded, tenancy.TopicWorkspaceMemberUpdated, tenancy.TopicWorkspaceMemberRemoved,
		auth.TopicAccountDisabled, auth.TopicAccountRemoved, auth.TopicAccountReactivated, auth.TopicAccountRestored,
	} {
		mustSubscribe(ctx, bus, "deploy.on_call_empty", topic, " for a rotation nobody is on", svc.deploySvc.HandleRotaChanged)
	}
	for _, topic := range []string{tenancy.TopicWorkspaceMemberAdded, tenancy.TopicWorkspaceMemberUpdated} {
		mustSubscribe(ctx, bus, "deploy.on_call", topic, " for who a role puts on call", svc.deploySvc.HandleRolesGiven)
	}
}

// wireDomainEventSubscriptions must run before wireIntegrationFanout starts the outbox relay.
func wireDomainEventSubscriptions(ctx context.Context, bus *inprocess.Bus, svc *coreServices) {
	// These dedupe via processed_events; PR merge/close completion is owned by tickets, which evaluates ticket.finished.
	mustSubscribe(ctx, bus, "tickets.link_pr", gitprovider.TopicPROpened, "", handledBy[gitprovider.TicketLinker](ticketLinker{svc: svc.ticketsSvc}, gitprovider.HandlePROpened))
	// It asks no host: what needs one is queued per host. A replayed failure must reach the queue again, and a delivery is
	// queued and recorded once however often it comes, so there is no receipt.
	mustSubscribe(ctx, bus, "githosts.deliveries", gitprovider.TopicProviderEvent, "", svc.gitHostEvents.Handle, inprocess.WithoutDedupe())
	mustSubscribe(ctx, bus, "codereview.mirror", gitprovider.TopicPROpened, "", handledBy(svc.reviewSvc, codereview.HandlePROpened))
	mustSubscribe(ctx, bus, "codereview.mirror", gitprovider.TopicPRSynchronized, "", handledBy(svc.reviewSvc, codereview.HandlePRSynchronized))
	mustSubscribe(ctx, bus, "codereview.mirror", gitprovider.TopicPRReviewSubmitted, "", handledBy(svc.reviewSvc, codereview.HandlePRReviewSubmitted))
	mustSubscribe(ctx, bus, "tickets.complete", gitprovider.TopicPRMerged, "", svc.ticketsSvc.HandlePRMerged)
	mustSubscribe(ctx, bus, "codereview.mirror", gitprovider.TopicPRMerged, "", handledBy(svc.reviewSvc, codereview.HandlePRMerged))
	mustSubscribe(ctx, bus, "tickets.open", gitprovider.TopicPROpened, "", svc.ticketsSvc.HandlePROpened)
	mustSubscribe(ctx, bus, "tickets.close", gitprovider.TopicPRClosed, "", svc.ticketsSvc.HandlePRClosed)
	mustSubscribe(ctx, bus, "tickets.detach_moved", workspace.TopicTicketProjectChanged, "", svc.ticketsSvc.HandleProjectChanged)
	mustSubscribe(ctx, bus, "codereview.mirror", gitprovider.TopicPRClosed, "", handledBy(svc.reviewSvc, codereview.HandlePRClosed))
	mustSubscribe(ctx, bus, "tickets.evidence", tickets.TopicTestPassed, "", svc.ticketsSvc.HandleTestResult)
	mustSubscribe(ctx, bus, "tickets.evidence", tickets.TopicTestFailed, "", svc.ticketsSvc.HandleTestResult)
	mustSubscribe(ctx, bus, "tickets.evidence", chat.TopicMessageCreated, "", svc.ticketsSvc.HandleNotePosted)
	mustSubscribe(ctx, bus, "tickets.evidence", chat.TopicMessageDeleted, "", svc.ticketsSvc.HandleMessageDeleted)
	mustSubscribe(ctx, bus, "tickets.evidence", codereview.TopicChecksChanged, "", svc.ticketsSvc.HandleChecksChanged)
	mustSubscribe(ctx, bus, "tickets.evidence", codereview.TopicStatusChanged, " so a review's move reaches the ticket's lanes", svc.ticketsSvc.HandleChecksChanged)
	mustSubscribe(ctx, bus, "codereview.mirror", gitprovider.TopicCheckRun, "", handledBy(svc.reviewSvc, codereview.HandleCheckRun))

	mustSubscribe(ctx, bus, "issuesync.issue", gitprovider.TopicIssue, "", svc.issueSyncSvc.HandleIssueEvent)
	mustSubscribe(ctx, bus, "issuesync.comment", gitprovider.TopicIssueComment, "", svc.issueSyncSvc.HandleCommentEvent)
	for _, topic := range []string{tickets.TopicUpdated, tickets.TopicStatusChanged, tickets.TopicDeveloperChanged, tickets.TopicLabelsChanged} {
		mustSubscribe(ctx, bus, "issuesync.push."+topic, topic, "", svc.issueSyncSvc.HandleTicketEvent)
	}
	mustSubscribe(ctx, bus, "issuesync.merge."+tickets.TopicMerged, tickets.TopicMerged, "", svc.issueSyncSvc.HandleMergeEvent)
	mustSubscribe(ctx, bus, "issuesync.merge."+tickets.TopicUnmerged, tickets.TopicUnmerged, "", svc.issueSyncSvc.HandleMergeEvent)
	mustSubscribe(ctx, bus, "issuesync.push."+chat.TopicMessageCreated, chat.TopicMessageCreated, "", svc.issueSyncSvc.HandleMessageEvent)
	mustSubscribe(ctx, bus, "issuesync.push."+chat.TopicMessageUpdated, chat.TopicMessageUpdated, "", svc.issueSyncSvc.HandleMessageEvent)
	mustSubscribe(ctx, bus, "issuesync.push."+chat.TopicMessageDeleted, chat.TopicMessageDeleted, "", svc.issueSyncSvc.HandleMessageDeletedEvent)

	// deploy owns these directly: branch deploy rules are service config, not automation code.
	mustSubscribe(ctx, bus, "deploy.branch_push", gitprovider.TopicPush, "", pushesRunnersMayClone(svc.gitRouter, svc.deploySvc.HandlePush))
	mustSubscribe(ctx, bus, "deploy.codeowners_push", gitprovider.TopicPush, "", svc.deploySvc.HandleCodeOwnersPush)
	// Queued, never read here: a push waits for the scan worker, so the bus never waits on the git host.
	mustSubscribe(ctx, bus, "secretscan.push", gitprovider.TopicPush, "", svc.secretScanSvc.HandlePush)
	// Noted, never read here: the comparison waits on the row, so the bus never waits on the git host.
	mustSubscribe(ctx, bus, "stacksync.push", gitprovider.TopicPush, "", svc.stackSyncSvc.HandlePush)
	mustSubscribe(ctx, bus, "deploy.branch_teardown", gitprovider.TopicBranchDeleted, "", svc.deploySvc.HandleBranchDeleted)

	// Stack lifecycle events drive the auto-managed nodes; consumers are idempotent (see the handlers' own docs above).
	mustSubscribe(ctx, bus, "topology.auto_manage", deploy.TopicStackCreated, "", topologyStackCreatedHandler(svc.topoSvc))
	mustSubscribe(ctx, bus, "topology.auto_manage", deploy.TopicStackUpdated, "", topologyStackUpdatedHandler(svc.deploySvc, svc.topoSvc))
	mustSubscribe(ctx, bus, "topology.auto_manage", deploy.TopicStackDeleted, "", topologyStackDeletedHandler(svc.topoSvc))

	// Deploy terminal states drive the anchored node's badge.
	mustSubscribe(ctx, bus, "deploy.live_status", deploy.TopicDeployStatusChanged, "", topologyDeployStatusHandler(svc.deploySvc, svc.topoSvc))
	serviceStatus := topologyServiceStatusHandler(svc.deploySvc, svc.topoSvc)
	mustSubscribe(ctx, bus, "topology.service_status", deploy.TopicServiceStatusChanged, "", serviceStatus)
	mustSubscribe(ctx, bus, "topology.service_status", deploy.TopicContainerStopped, "", serviceStatus)
	mustSubscribe(ctx, bus, "topology.service_status", deploy.TopicContainerRecovered, "", serviceStatus)
	mustSubscribe(ctx, bus, "topology.service_status", deploy.TopicDegradedStarted, "", serviceStatus)
	mustSubscribe(ctx, bus, "topology.service_status", deploy.TopicDegradedEnded, "", serviceStatus)
	mustSubscribe(ctx, bus, "deploy.log", deploy.TopicDeployLog, "", svc.deploySvc.HandleLog)
	// A machine runner's Docker events and reconnect snapshots become service outages and degraded episodes.
	mustSubscribe(ctx, bus, "deploy.container_event", deploy.TopicRunnerContainerEvent, "", svc.deploySvc.HandleContainerEvent)
	mustSubscribe(ctx, bus, "deploy.container_states", deploy.TopicRunnerContainerStates, "", svc.deploySvc.HandleContainerStates)
	// A machine runner's proxy router counts become the stacks' minutes.
	mustSubscribe(ctx, bus, "deploy.request_counts", deploy.TopicRunnerRequestCounts, "", svc.deploySvc.HandleRequestCounts)
	// A minute's stats keep each measure's higher value, so a redelivery changes nothing and needs no dedupe receipt.
	mustSubscribe(ctx, bus, "deploy.service_stats", deploy.TopicRunnerMachineMetrics, "", svc.deploySvc.HandleMachineStats, inprocess.WithoutDedupe())
	// A runner that connects may be the one a due job waits for.
	mustSubscribe(ctx, bus, "deploy.jobs_wake", runner.TopicRunnerConnected, "", func(context.Context, eventbus.Event) error {
		svc.deploySvc.WakeJobs()
		svc.deploySvc.WakeDatabases()
		return nil
	}, inprocess.WithoutDedupe())
	mustSubscribe(ctx, bus, "deploy.scans_wake", runner.TopicRunnerConnected, "", func(context.Context, eventbus.Event) error {
		svc.deploySvc.WakeScans()
		return nil
	}, inprocess.WithoutDedupe())
	// Or the one of a machine that a stack moved away from while it was offline.
	mustSubscribe(ctx, bus, "deploy.left_copies", runner.TopicRunnerConnected, "", func(ctx context.Context, _ eventbus.Event) error {
		return svc.deploySvc.StopLeftCopies(ctx)
	}, inprocess.WithoutDedupe())
	// Or the one that reads the secrets of a stack whose push waits.
	mustSubscribe(ctx, bus, "deploy.waiting_pushes", runner.TopicRunnerConnected, "", func(ctx context.Context, _ eventbus.Event) error {
		return svc.deploySvc.DeployWaitingPushes(ctx)
	}, inprocess.WithoutDedupe())
	mustSubscribe(ctx, bus, "deploy.waiting_pushes", tenancy.TopicWorkspaceRestored, " for a push that waited meanwhile", func(ctx context.Context, _ eventbus.Event) error {
		return svc.deploySvc.DeployWaitingPushes(ctx)
	})
	// A machine runner's secret check puts a changed-secret notice on the stacks it names.
	mustSubscribe(ctx, bus, "deploy.secrets_changed", deploy.TopicRunnerSecretsChanged, "", svc.deploySvc.HandleSecretsChanged)
	// A stack with crash tickets switched on files a ticket per crashed service, then comments on repeats and recoveries.
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicContainerStopped, "", svc.deploySvc.HandleContainerStopped)
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicContainerRecovered, "", svc.deploySvc.HandleContainerRecovered)
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicErrorRateCrossed, "", svc.deploySvc.HandleErrorRateCrossed)
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicErrorRateRecovered, "", svc.deploySvc.HandleErrorRateRecovered)
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicCheckFailed, "", svc.deploySvc.HandleCheckFailed)
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicCheckRecovered, "", svc.deploySvc.HandleCheckRecovered)
	mustSubscribe(ctx, bus, "deploy.crash_tickets", deploy.TopicCertificateExpiring, "", svc.deploySvc.HandleCertificateExpiring)
	// A linked doc that leaves its stacks' runbooks, or comes back, shows on their open pages.
	mustSubscribe(ctx, bus, "deploy.runbooks", docs.TopicUpdated, "", svc.deploySvc.HandleRunbookDocChange)
	mustSubscribe(ctx, bus, "deploy.runbooks", docs.TopicTrashed, "", svc.deploySvc.HandleRunbookDocChange)
	mustSubscribe(ctx, bus, "deploy.runbooks", docs.TopicRestored, "", svc.deploySvc.HandleRunbookDocChange)
	mustSubscribe(ctx, bus, "deploy.runbooks", docs.TopicMoved, "", svc.deploySvc.HandleRunbookDocChange)
	// Every event that can turn a scorecard rule looks at its stacks again; a rule that starts failing says so.
	for _, topic := range []string{
		deploy.TopicStackCreated, deploy.TopicStackUpdated, deploy.TopicOwnershipChanged, deploy.TopicRunbooksChanged, deploy.TopicChecksChanged,
		deploy.TopicCheckSwitchedOff, deploy.TopicStatusPageChanged, docs.TopicUpdated, docs.TopicTrashed, docs.TopicRestored, docs.TopicMoved, roles.TopicUpdated,
	} {
		mustSubscribe(ctx, bus, "deploy.scorecards", topic, "", svc.deploySvc.HandleScorecardChange)
	}
	mustSubscribe(ctx, bus, "deploy.campaigns", deploy.TopicCampaignChanged, "", svc.deploySvc.HandleCampaignChanged)
	mustSubscribe(ctx, bus, "deploy.campaigns", deploy.TopicRuleFailing, "", svc.deploySvc.HandleRuleFailing)
	// A healthy deploy settles its containers' exposures: an exposure made mid-deploy would otherwise wait for the next one.
	mustSubscribe(ctx, bus, "dns.exposure_reconcile", deploy.TopicDeployStatusChanged, "", exposureReconcileHandler(svc.deploySvc, svc.dnsSvc))

	// A runner that was away missed every route push meanwhile, so its machine's proxy gateways get theirs again.
	mustSubscribe(ctx, bus, "dns.routes_on_connect", runner.TopicRunnerConnected, "", routesOnConnectHandler(svc.machines, svc.dnsSvc))

	// Notification IDs derive from the source event, so redeliveries are idempotent.
	mustSubscribe(ctx, bus, "notifications", tickets.TopicCreated, "", handledBy(svc.notifSvc, workspace.HandleTicketCreated))
	mustSubscribe(ctx, bus, "notifications", tickets.TopicUpdated, "", handledBy(svc.notifSvc, workspace.HandleTicketUpdated))
	mustSubscribe(ctx, bus, "notifications", tickets.TopicStatusChanged, "", handledBy(svc.notifSvc, workspace.HandleTicketStatusChanged))
	for _, topic := range []string{tickets.TopicDeveloperChanged, tickets.TopicTesterChanged} {
		mustSubscribe(ctx, bus, "notifications", topic, "", handledBy(svc.notifSvc, workspace.HandleTicketPersonChanged))
	}
	// A feedback request whose ticket ships, itself or through the ticket it was merged into, queues its visitors' mail.
	mustSubscribe(ctx, bus, "tickets.feedback_shipped", tickets.TopicStatusChanged, "", svc.ticketsSvc.HandleTicketShipped)
	mustSubscribe(ctx, bus, "tickets.feedback_shipped", tickets.TopicMerged, "", svc.ticketsSvc.HandleTicketShipped)
	mustSubscribe(ctx, bus, "notifications", docs.TopicCreated, "", handledBy(svc.notifSvc, workspace.HandleDocCreated))
	mustSubscribe(ctx, bus, "notifications", docs.TopicUpdated, "", handledBy(svc.notifSvc, workspace.HandleDocUpdated))
	mustSubscribe(ctx, bus, "notifications", docs.TopicClarificationRoundPosted, "", handledBy(svc.notifSvc, workspace.HandleDocQuestionsPosted))
	mustSubscribe(ctx, bus, "notifications", docs.TopicClarificationRoundAnswered, "", handledBy(svc.notifSvc, workspace.HandleDocRoundAnswered))
	for _, topic := range []string{docs.TopicChangeProposed, docs.TopicChangeAccepted, docs.TopicChangeDeclined} {
		mustSubscribe(ctx, bus, "notifications", topic, "", handledBy(svc.notifSvc, workspace.HandleDocChange))
	}
	mustSubscribe(ctx, bus, "notifications", memories.TopicUpdated, "", handledBy(svc.notifSvc, workspace.HandleMemoryUpdated))
	mustSubscribe(ctx, bus, "notifications", memories.TopicProposed, "", handledBy(svc.notifSvc, workspace.HandleMemoryProposed))
	mustSubscribe(ctx, bus, "notifications", plays.TopicRunFinished, "", handledBy(svc.notifSvc, workspace.HandlePlayRunFinished))
	mustSubscribe(ctx, bus, "notifications", plays.TopicRunResumed, "", handledBy(svc.notifSvc, workspace.HandlePlayRunResumed))
	mustSubscribe(ctx, bus, "notifications", plays.TopicRunWaiting, "", handledBy(svc.notifSvc, workspace.HandlePlayRunWaiting))
	mustSubscribe(ctx, bus, "notifications", plays.TopicSweepFinished, "", handledBy(svc.notifSvc, workspace.HandleSweepFinished))
	mustSubscribe(ctx, bus, "notifications", plays.TopicCapCrossed, "", handledBy(svc.notifSvc, workspace.HandleCapCrossed))
	for _, topic := range []string{calendar.TopicMeetingCreated, calendar.TopicMeetingUpdated, calendar.TopicMeetingRestored} {
		mustSubscribe(ctx, bus, "notifications", topic, "", handledBy(svc.notifSvc, workspace.HandleMeetingChanged))
	}
	for _, topic := range []string{calendar.TopicMeetingCreated, calendar.TopicMeetingUpdated, calendar.TopicMeetingCancelled, calendar.TopicMeetingRestored} {
		mustSubscribe(ctx, bus, "booking-mail", topic, "", svc.calendarSvc.HandleBookingMail)
		mustSubscribe(ctx, bus, "booking-member-mail", topic, "", svc.calendarSvc.HandleBookingMemberMail)
	}
	mustSubscribe(ctx, bus, "notifications", calendar.TopicMeetingCancelled, "", handledBy(svc.notifSvc, workspace.HandleMeetingCancelled))
	mustSubscribe(ctx, bus, "notifications", calendar.TopicReminderDue, "", handledBy(svc.notifSvc, workspace.HandleMeetingReminder))
	mustSubscribe(ctx, bus, "notifications", calendar.TopicDueDateReminder, "", handledBy(svc.notifSvc, workspace.HandleDueDateReminder))
	mustSubscribe(ctx, bus, "notifications", pairing.TopicMoveRequested, "", handledBy(svc.notifSvc, workspace.HandleComputerMoveRequested))

	mustSubscribe(ctx, bus, "notifications", email.TopicMailDropped, "", handledBy(svc.notifSvc, workspace.HandleMailDropped))
	mustSubscribe(ctx, bus, "notifications", secretscan.TopicFound, "", handledBy(svc.notifSvc, workspace.HandleSecretsFound))
	mustSubscribe(ctx, bus, "notifications", docs.TopicMirrorPushFailed, "", handledBy(svc.notifSvc, workspace.HandleDocsMirrorFailed))
	mustSubscribe(ctx, bus, "notifications", backups.TopicFailed, "", handledBy(svc.notifSvc, workspace.HandleBackupFailed))
	mustSubscribe(ctx, bus, "notifications", auth.TopicAccessReviewDue, "", handledBy(svc.notifSvc, workspace.HandleAccessReviewDue))
	mustSubscribe(ctx, bus, "notifications", backups.TopicRestoreChanged, "", handledBy(svc.notifSvc, workspace.HandleRestoreChanged))
	mustSubscribe(ctx, bus, "notifications", backups.TopicProposalChanged, "", handledBy(svc.notifSvc, workspace.HandleBackupProposed))
	mustSubscribe(ctx, bus, "notifications", secretref.TopicTokenRejected, "", handledBy(svc.notifSvc, workspace.HandleTokenRejected))

	mustSubscribe(ctx, bus, "notifications", chat.TopicMessageCreated, "", handledBy(svc.notifSvc, workspace.HandleAgentAsked))
	mustSubscribe(ctx, bus, "notifications.mentions", chat.TopicMessageCreated, "", handledBy(svc.notifSvc, workspace.HandleMessagePosted))
	mustSubscribe(ctx, bus, "notifications.mentions", chat.TopicMessageUpdated, "", handledBy(svc.notifSvc, workspace.HandleMessageEdited))
	mustSubscribe(ctx, bus, "notifications", auth.TopicApprovalRequested, "", handledBy(svc.notifSvc, workspace.HandleApprovalRequested))

	mustSubscribe(ctx, bus, "notifications", deploy.TopicContainerStopped, "", handledBy(svc.notifSvc, workspace.HandleServiceStopped))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicContainerRecovered, "", handledBy(svc.notifSvc, workspace.HandleServiceRecovered))

	mustSubscribe(ctx, bus, "notifications", deploy.TopicDegradedStarted, "", handledBy(svc.notifSvc, workspace.HandleDegradedStarted))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicDegradedEnded, "", handledBy(svc.notifSvc, workspace.HandleDegradedEnded))

	wireOnCallSubscriptions(ctx, bus, svc)
	mustSubscribe(ctx, bus, "notifications", automations.TopicEventSkipped, "", handledBy(svc.notifSvc, workspace.HandleAutomationSkipped))
	for _, topic := range []string{plays.TopicPipelineGateWaiting, plays.TopicPipelineSentBack} {
		mustSubscribe(ctx, bus, "notifications", topic, "", handledBy(svc.notifSvc, workspace.HandlePipelineWaiting))
	}

	mustSubscribe(ctx, bus, "notifications", deploy.TopicErrorRateCrossed, "", handledBy(svc.notifSvc, workspace.HandleErrorRateCrossed))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicScanCompleted, "", handledBy(svc.notifSvc, workspace.HandleScanCompleted))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicErrorRateRecovered, "", handledBy(svc.notifSvc, workspace.HandleErrorRateRecovered))

	for _, topic := range []string{deploy.TopicCheckFailed, deploy.TopicCheckRecovered, deploy.TopicCertificateExpiring, deploy.TopicCheckSwitchedOff} {
		mustSubscribe(ctx, bus, "notifications", topic, "", handledBy(svc.notifSvc, workspace.HandleCheckAlert))
	}

	mustSubscribe(ctx, bus, "notifications", deploy.TopicCrashNoticesLost, "", handledBy(svc.notifSvc, workspace.HandleCrashNoticesLost))
	// Withdrawing again finds nothing, so a stack's every save needs no dedupe record.
	mustSubscribe(ctx, bus, "notifications.stack", deploy.TopicStackUpdated, "", handledBy(svc.notifSvc, workspace.HandleStackChanged), inprocess.WithoutDedupe())

	mustSubscribe(ctx, bus, "notifications", deploy.TopicDatabaseBackupFailed, "", handledBy(svc.notifSvc, workspace.HandleStackDatabase))
	mustSubscribe(ctx, bus, "notifications", deploy.TopicDatabaseRestored, "", handledBy(svc.notifSvc, workspace.HandleStackDatabase))

	mustSubscribe(ctx, bus, "notifications", deploy.TopicChecksPaused, "", handledBy(svc.notifSvc, workspace.HandleChecksPaused))

	for _, topic := range []string{runner.TopicThresholdCrossed, runner.TopicThresholdRecovered} {
		mustSubscribe(ctx, bus, "notifications", topic, "", handledBy(svc.notifSvc, workspace.HandleMachineThreshold))
	}

	// These only queue the sends, which their own relay makes; the queue's unique (destination, event) row is the receipt,
	// so a processed-events row per event, one per log batch for deploy.updated, buys nothing.
	for _, topic := range []string{deploy.TopicDeployUpdated, deploy.TopicContainerStopped, deploy.TopicErrorRateCrossed, deploy.TopicCheckFailed, plays.TopicRunWaiting} {
		mustSubscribe(ctx, bus, "notifications.destinations", topic, "", handledBy(svc.notifSvc, workspace.HandleDestinationAlert), inprocess.WithoutDedupe())
	}

	mustSubscribe(ctx, bus, "notifications", workspace.TopicDestinationChanged, "", handledBy(svc.notifSvc, workspace.HandleDestinationChanged))

	mustSubscribe(ctx, bus, "voice.close_room", chat.TopicConversationDeleted, "", voiceRoomCloseHandler(svc.voiceSvc))
	mustSubscribe(ctx, bus, "voice.huddle_line", voice.TopicHuddleEnded, "", huddleLineHandler(svc.chatSvc))
	mustSubscribe(ctx, bus, "transcripts.line", transcripts.TopicNotesReady, "", transcriptLineHandler(svc.chatSvc, svc.workspaceLinks))
	mustSubscribe(ctx, bus, "transcripts.summary", transcripts.TopicNotesReady, "", svc.transcriptsSvc.HandleReady)
	mustSubscribe(ctx, bus, "voice.close_ticket_rooms", tickets.TopicDeleted, "", voiceGoneRoomsHandler(svc.voiceSvc))
	mustSubscribe(ctx, bus, "voice.close_doc_rooms", docs.TopicDeleted, "", voiceGoneRoomsHandler(svc.voiceSvc))
	mustSubscribe(ctx, bus, "voice.remove_from_call", chat.TopicConversationMembersChanged, "", voiceCallRemoveHandler(svc.voiceSvc))
	for _, topic := range voiceAccessTopics {
		mustSubscribe(ctx, bus, "voice.sweep_calls."+topic, topic, "", voiceAccessSweepHandler(svc.voiceSvc, svc.voiceSweeps))
	}

	subscribeWelcome(ctx, bus, svc.welcomeSvc)

	// A computer added without a name takes the hostname its runner reports when it enrolls.
	mustSubscribe(ctx, bus, "pairing.computer_name", runner.TopicPersonalChanged, "", svc.pairingSvc.HandleRunnerChanged)
	mustSubscribe(ctx, bus, "pairing.through_runner", runner.TopicFactsReported, "", svc.pairingSvc.HandleFactsReported)
	// A share that loses Run commands stops its person's commands there; one that loses Run agents leaves their order.
	mustSubscribe(ctx, bus, "pairing.commands_access", access.TopicComputerGrantChanged, "", svc.pairingSvc.HandleComputerGrantChanged)
	// A computer rule ends for good once its two people share no workspace or either account closes (ADR 0148).
	for _, topic := range []string{tenancy.TopicWorkspaceMemberRemoved, auth.TopicAccountDisabled, auth.TopicAccountRemoved} {
		mustSubscribe(ctx, bus, "access.end_computer_rules", topic, "", svc.accessSvc.HandleMembershipEnded)
	}
	// An archived workspace's automations drop their connections, and again on a restore.
	mustSubscribe(ctx, bus, "automations.workspace_archived", tenancy.TopicWorkspaceArchived, "", svc.automationsSvc.HandleWorkspaceArchived)
	mustSubscribe(ctx, bus, "automations.workspace_restored", tenancy.TopicWorkspaceRestored, "", svc.automationsSvc.HandleWorkspaceRestored)
	// An automation acts as whoever made it, and an import as whoever started it, so both end with their account.
	for _, topic := range []string{auth.TopicAccountDisabled, auth.TopicAccountRemoved} {
		mustSubscribe(ctx, bus, "automations.creator_closed", topic, "", svc.automationsSvc.HandleAccountClosed)
		mustSubscribe(ctx, bus, "imports.starter_closed", topic, "", svc.importsSvc.HandleAccountClosed)
	}
	// A disabled or removed account's agent turns stop, its computers lose their runners, which uninstall themselves, and
	// its commands on machines stop.
	for _, topic := range []string{auth.TopicAccountDisabled, auth.TopicAccountRemoved} {
		mustSubscribe(ctx, bus, "runner.revoke_personal", topic, "", svc.computers.HandleAccountClosed)
	}

	// Pushes leave the request path here: the outbox event names the rows, the sender posts to Expo per phone.
	mustSubscribe(ctx, bus, "push.notifications", workspace.TopicNotificationPushRequested, "", svc.pushSender.HandleNotificationPushRequested)
}

// wireIntegrationFanout subscribes the fan-out per topic, starts the delivery relay, and publishes the catalog.
func wireIntegrationFanout(ctx context.Context, bus *inprocess.Bus, store *storage.Store, svc *coreServices, logger *slog.Logger) {
	svc.integrationsSvc.SetAudience(integrationAudience{automationAudienceOf(svc, store)}, payloadReader(svc, store))
	fanout := integrations.NewFanoutHandler(svc.integrationsSvc)
	for _, topic := range eventcatalog.AllTopics() {
		// Delivery rows are unique per (install, event, topic) and a redelivery's insert is a no-op, so no dedupe record.
		mustSubscribe(ctx, bus, "integrations.fanout", topic, "", fanout.HandleEvent, inprocess.WithoutDedupe())
	}
	deliveryRelay := integrations.NewRelay(store.IntegrationDeliveries, integrations.RelayConfig{
		Wake: store.CommitsTo(storage.WebhookRelayWrites...).Next, Logger: logger,
		Release: svc.integrationsSvc.Release,
		Client:  integrations.NewDeliveryClient(netguard.Outbound(svc.privateTargets.Allowed)),
	})
	logging.Loop(ctx, logger, "integration delivery relay", func(ctx context.Context) {
		if err := deliveryRelay.Run(ctx); err != nil {
			logger.Error("integration delivery relay stopped", "error", err)
		}
	})
	if err := svc.integrationsSvc.PublishCatalog(ctx, eventcatalog.Schemas()); err != nil {
		fail(fmt.Errorf("publish event schema catalog: %w", err))
	}
}

// liveAudienceMemo is the hub's audience over one memo shared across frames: an agent stream checks the same people
// at token rate, and a commit that could change an answer drops it, so no frame is checked against an answer a write
// has changed (ADR 0135, ADR 0304). The hub tells the memo of each person whose last socket closed.
func liveAudienceMemo(svc *coreServices) (live.Audience, *access.Memo) {
	audience, memo := liveAudienceOf(svc), svc.accessSvc.NewMemo()
	return func(topic string, payload any) func(context.Context) bool {
		check := audience.frame(topic, payload)
		return func(ctx context.Context) bool { return check(access.WithMemo(ctx, memo)) }
	}, memo
}

// wireLiveHubAndAgent builds the browser live-events hub and wires the @Agent chat pipeline that publishes to it.
func wireLiveHubAndAgent(ctx context.Context, bus *inprocess.Bus, store *storage.Store, svc *coreServices, logger *slog.Logger) (*live.Hub, *agent.Handler) {
	// The hub is generic; a topic reaches it by getting an audience rule.
	liveHub := live.New(logger)
	audience, memo := liveAudienceMemo(svc)
	liveHub.SetAudience(audience)
	liveHub.SetGone(memo.Forget)
	// A reply being written goes out whole, over and over, so a socket that opens gets it with the next one.
	liveHub.SetPassing(agent.TopicAgentStream)
	svc.authSvc.SetLiveMark(liveHub.Mark)
	watchOpenSockets(ctx, bus, store, svc, logger)
	for _, topics := range liveLanes() {
		mustSubscribeInOrder(ctx, bus, "live.push", topics, " for live push", func(ctx context.Context, ev eventbus.Event) error {
			for _, frame := range liveFrames(ev) {
				if err := liveHub.Publish(ctx, ev.Topic, frame); err != nil {
					return err
				}
			}
			return nil
		}, inprocess.WithoutDedupe()) // in-memory frames only: a duplicate after a crash reaches no socket
	}

	// Live-only and naming nobody: open Team pages refetch, which applies the Team's own scoping to who is online.
	svc.presenceKeeper.SetOnlineChanged(func(string) {
		//nolint:errcheck // A nil payload cannot fail to marshal, and a failed write already drops that browser.
		_ = liveHub.Publish(ctx, topicPresenceChanged, nil)
	})

	// In-progress reply text pushes to liveHub as ephemeral frames; only the final reply is durable, via PostAgentReply.
	agentSvc := agent.NewService(agent.Config{
		Shutdown:      ctx.Done(),
		Conversations: agentConversations{svc: svc.chatSvc, projects: svc.workspaceSvc},
		Targets:       svc.pairingSvc,
		Harnesses:     svc.harnesses,
		Tickets:       agentTicketReader{svc: svc.ticketsSvc, projects: store.Projects, statuses: store.Statuses},
		Docs:          agentDocReader{svc: svc.docsSvc, repo: store.Docs},
		Users:         agentUserReader{users: store.Users},
		Memories:      agentMemories{svc: svc.memoriesSvc},
		Attachments:   agentAttachmentReader{svc: svc.attachmentsSvc},
		Templates:     svc.templatesSvc,
		Live:          liveHub,
		Logger:        logger,
	})
	mustSubscribe(ctx, bus, "agent.mention", chat.TopicMessageCreated, " for agent pipeline", agentSvc.HandleMessageCreated)
	mustSubscribe(ctx, bus, "agent.shared_runs", access.TopicComputerGrantChanged, " to stop a turn whose computer share ended", agentSvc.HandleComputerGrantChanged)
	mustSubscribe(ctx, bus, "agent.settle", tickets.TopicStatusChanged, " to settle a done ticket's harness session", agentSvc.HandleTicketStatusChanged)
	mustSubscribe(ctx, bus, "agent.settle", docs.TopicClarificationClosed, " to settle a clarified doc's harness session", agentSvc.HandleClarificationClosed)
	svc.computers.turns.Store(agentSvc)
	agentHandler := agent.NewHandler(agentSvc)
	// A play run is an Agent turn with a trail (ADR 0055), so the runner sits on the same pipeline the mentions use.
	svc.playsRunner = plays.NewRunner(plays.RunnerConfig{
		Shutdown:  ctx.Done(),
		Plays:     store.Plays,
		Trails:    store.PlayTrails,
		Perm:      svc.accessSvc,
		Targets:   playsTargetReader{tickets: svc.ticketsSvc, docs: svc.docsSvc, workspace: svc.workspaceSvc, deploy: svc.deploySvc},
		Docs:      svc.docsSvc,
		Rounds:    svc.docsSvc,
		Releases:  playsReleaseNotes{tickets: svc.ticketsSvc, docs: svc.docsSvc},
		Goals:     store.Goals,
		Pipelines: store.Pipelines,
		Roles:     gateRoles{store.Roles},
		Attempts:  store.Attempts,
		Projects:  playsProjectLookup{memoriesProjectLookup{projects: store.Projects}},
		Harness:   playsHarnessResolver{svc: svc.pairingSvc},
		Memories:  playsMemoryReader{svc: svc.memoriesSvc},
		Threads:   playsThreads{svc: svc.chatSvc},
		Turns:     agentSvc,
		Live:      liveHub,
		Users:     agentUserReader{users: store.Users},
		Links:     playsLinkReader{tickets: svc.ticketsSvc},
		Answers:   playsInterviewAnswers{svc: svc.memoriesSvc},
		Checkouts: playsCheckouts{svc: svc.pairingSvc},
		Outside:   playsOutsideServers{svc: svc.mcpServersSvc},
		Queue:     store.PlayQueue,
		Facts:     playsFacts{store: store},
		Logger:    logger,
		// One pass and no longer, so what another process takes away counts from the next one.
		PerPass: func(ctx context.Context) context.Context { return access.WithMemo(ctx, svc.accessSvc.NewMemo()) },

		PullRequests: playsPullRequests{store: store},
		Stacks:       playsStackReader{deploy: svc.deploySvc},

		Background: agentSvc,

		Retrospectives: playsRetrospectives{deploy: svc.deploySvc, docs: svc.docsSvc, access: svc.accessSvc},
	})
	svc.playsRunner.SetRules(store.RunRules)
	svc.runRules.runner.Store(svc.playsRunner)
	svc.playsRunner.SetAskReader(playsRunAsks{store: store, auth: svc.authSvc})
	wireCases(ctx, svc, store, logger)
	mustSubscribe(ctx, bus, "plays.cases", workspace.TopicProjectDeleted, " to stop its cases' agents", svc.playsRunner.HandleProjectDeleted)
	mustSubscribe(ctx, bus, "plays.cases", tenancy.TopicWorkspaceArchived, " to stop its cases' agents", svc.playsRunner.HandleWorkspaceArchived)
	mustSubscribe(ctx, bus, "plays.cases", pairing.TopicComputerRemoved, " to end the case runs left on it", svc.playsRunner.HandleComputerRemoved)
	svc.chatSvc.SetAskCaps(svc.playsRunner.AskCaps)
	svc.playsSvc.SetRunner(svc.playsRunner)
	// Before the runs, whose turns write to the marker these are kept in, and before any session update, which could take a cut
	// turn's own work for news.
	if err := agentSvc.ResumeTurnsAfterRestart(ctx); err != nil {
		logger.Error("agent: resume the chat turns a restart cut off", "error", err)
	}
	if err := svc.playsRunner.ResumeRunsAfterRestart(ctx); err != nil {
		logger.Error("plays: resume runs after restart", "error", err)
	}
	// A turn answering an ask is not followed again after a restart, so the ask would wait out its 15 minutes.
	if err := svc.chatSvc.FailInterruptedAsks(ctx); err != nil {
		logger.Error("chat: end the asks a restart left unanswered", "error", err)
	}
	svc.pairingSvc.SetShutdown(ctx.Done())
	if err := svc.pairingSvc.EndSetupTurnsAfterRestart(ctx); err != nil {
		logger.Error("pairing: end the setup turns a restart left running", "error", err)
	}
	// News on a harness thread nobody here watches is caught up: a play's trail first, else a plain turn (ADR 0127).
	agentSvc.SetFollower(svc.playsRunner)
	agentSvc.SetContinuer(svc.playsRunner)
	svc.presenceKeeper.SetOnSession(func(userID, computerID string, u harness.SessionUpdate) {
		svc.pairingSvc.NoteSession(userID, computerID, u)
		agentSvc.OnSessionUpdate(userID, computerID, u)
	})
	mustSubscribe(ctx, bus, "agent.background", pairing.TopicPresenceChanged, " to forget a dropped computer's background work", agentSvc.HandlePresenceChanged)

	// A moment an auto play waits for queues its run; a run ending frees a slot in someone's queue (ADR 0132).
	for _, topic := range plays.MomentTopics {
		// A failed deploy queues one row per deploy, so a receipt per log batch of deploy.updated buys nothing.
		var opts []inprocess.SubscribeOption
		if topic == deploy.TopicDeployUpdated {
			opts = append(opts, inprocess.WithoutDedupe())
		}
		mustSubscribe(ctx, bus, "plays.auto_match", topic, " for auto plays", svc.playsRunner.HandleAutoPlayMoment, opts...)
	}
	mustSubscribe(ctx, bus, "plays.queue", plays.TopicRunFinished, " for the run queue", svc.playsRunner.HandleSlotsFreed)
	// A blocker clearing, a new developer or a released claim may free a goal's next piece.
	for _, topic := range plays.GoalTopics {
		mustSubscribe(ctx, bus, "plays.goals", topic, " for the run queue", svc.playsRunner.HandleSlotsFreed)
	}
	mustSubscribe(ctx, bus, "pairing.run_tokens", plays.TopicRunFinished, " for the run's own token", endRunTokens(svc.pairingSvc, store.PlayTrails))
	mustSubscribe(ctx, bus, "plays.traces", plays.TopicRunFinished, " for play traces", svc.traceSvc.HandleRunFinished)
	// A run stopping on a question lets go of its one-at-a-time lock and may close its sweep.
	mustSubscribe(ctx, bus, "plays.queue_waiting", plays.TopicRunWaiting, " for the run queue", svc.playsRunner.HandleSlotsFreed)
	// A call waiting on its starter's approval is the starter's wait, not a stalled run; a redelivery only notes it again.
	for _, topic := range []string{auth.TopicApprovalRequested, auth.TopicApprovalDecided} {
		mustSubscribe(ctx, bus, "plays.approvals", topic, " for a run's silence window", svc.playsRunner.HandleApproval, inprocess.WithoutDedupe())
	}
	// A paired computer or a finished setup may close the gap a person's queued runs wait on.
	for _, topic := range plays.ComputerTopics {
		mustSubscribe(ctx, bus, "plays.queue_computer", topic, " for the run queue", svc.playsRunner.HandleComputerChanged)
	}
	// A saved play's needs may now match another computer, so its queued runs look again.
	mustSubscribe(ctx, bus, "plays.queue_play", plays.TopicUpdated, " for the run queue", svc.playsRunner.HandlePlayUpdated)
	// A switched-off or deleted auto play lets go of the runs it still has queued.
	for _, topic := range plays.AutoPlayOffTopics {
		mustSubscribe(ctx, bus, "plays.queue_auto_play", topic, " for the run queue", svc.playsRunner.HandleAutoPlayOff)
	}
	// An edited auto play's computers and picker carry over to the runs it still has queued.
	mustSubscribe(ctx, bus, "plays.queue_auto_play_computers", plays.TopicAutoPlayUpdated, " for the run queue", svc.playsRunner.HandleAutoPlayPersonChanged)
	// After ResumeRunsAfterRestart, so the active trails each person's slot is counted against are accurate.
	logging.Loop(ctx, logger, "playsRunner.RunQueue", func(ctx context.Context) { svc.playsRunner.RunQueue(ctx) })
	// A schedule auto play sweeps its tickets when its cron comes round (ADR 0179).
	for _, topic := range plays.ScheduleTopics {
		mustSubscribe(ctx, bus, "plays.schedules", topic, " for the scheduler", svc.playsRunner.HandleScheduleChanged)
	}
	logging.Loop(ctx, logger, "playsRunner.RunSchedules", func(ctx context.Context) { svc.playsRunner.RunSchedules(ctx) })
	// A question left unanswered reminds its starter after an hour and stops its run after a day (ADR 0256).
	logging.Loop(ctx, logger, "playsRunner.RunQuestions", func(ctx context.Context) { svc.playsRunner.RunQuestions(ctx) })

	mustSubscribe(ctx, bus, "topology.live_canvas", topology.TopicUpdated, " for live push", topologyLiveHandler(store.Workspaces, liveHub.Publish))

	return liveHub, agentHandler
}
