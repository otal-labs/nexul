package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/botwebhook"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/exports"
	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/imports"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/newservice"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/plays/traces"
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
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/voice"
	"github.com/otal-labs/nexul/internal/welcome"
	"github.com/otal-labs/nexul/internal/workspace"
)

// liveAudience checks a live frame against the same read its entity's own fetch runs, so a socket never receives
// what its person could not load.
type liveAudience struct {
	access  *access.Service
	tickets *tickets.Service
	chat    *chat.Service
	deploy  *deploy.Service
	docs    *docs.Service
	// invitations names an invitation's workspaces, for the frames that carry only its id.
	invitations *tenancy.InvitationService
}

func liveAudienceOf(svc *coreServices) liveAudience {
	return liveAudience{access: svc.accessSvc, tickets: svc.ticketsSvc, chat: svc.chatSvc, deploy: svc.deploySvc, docs: svc.docsSvc, invitations: svc.invitationSvc}
}

// liveCheck answers whether the person on ctx may receive the frame it was prepared for.
type liveCheck func(ctx context.Context) bool

// liveRule names for one topic how a frame is checked: it decodes the payload raw once and returns the check each
// person's socket then runs, so what a frame costs does not grow with the people connected.
type liveRule func(a liveAudience, raw json.RawMessage) liveCheck

// Presence and account frames name nobody but an id; the page that receives them refetches through its own checks.
const topicPresenceChanged = "account.presence_changed"

// topicTopologyCanvas is the frame the canvas consumer pushes with one workspace's whole canvas.
const topicTopologyCanvas = "topology"

// directLiveTopics are pushed straight to the hub, not bridged from the bus.
var directLiveTopics = []string{topicPresenceChanged, topicTopologyCanvas, agent.TopicAgentStream, plays.TopicPlayRun}

// bridgedLiveTopics are the bus topics the browser socket bridges onto: every rule's topic that is not direct.
var bridgedLiveTopics = func() []string {
	topics := slices.Sorted(maps.Keys(liveRules))
	return slices.DeleteFunc(topics, func(t string) bool { return slices.Contains(directLiveTopics, t) })
}()

// liveRules names the read each pushed topic takes; a topic without a rule reaches nobody.
var liveRules = map[string]liveRule{
	topicPresenceChanged:                   everyone,
	workspace.TopicNotificationCreated:     recipientFrame,
	workspace.TopicDestinationChanged:      destinationFrame,
	toolservers.TopicChanged:               mcpServersFrame,
	githosts.TopicHostChanged:              workspaceFrame,
	workspace.TopicShippedDigestChanged:    ownFrame,
	workspace.TopicNotificationReadChanged: ownFrame,
	chat.TopicConversationRead:             ownFrame,
	email.TopicPreferenceChanged:           ownFrame,
	email.TopicProjectAddressChanged:       mailAddressFrame,
	calendar.TopicFeedChanged:              ownFrame,
	auth.TopicAccountAdmitted:              everyone,
	auth.TopicAccountDisabled:              everyone,
	auth.TopicAccountReactivated:           everyone,
	auth.TopicAccountRemoved:               everyone,
	auth.TopicAccountRestored:              everyone,
	auth.TopicProfileUpdated:               everyone,
	auth.TopicIdentityLinked:               anywhere(permissions.SignInsMove),
	templates.TopicUpdated:                 everyone,
	auth.TopicAccessReviewSignedOff:        instanceOwnerFrame,
	auth.TopicAccessReviewReminderChanged:  instanceOwnerFrame,
	branding.TopicChanged:                  everyone,

	auth.TopicTokenMinted:            ownFrame,
	auth.TopicTokenRevoked:           ownFrame,
	auth.TopicApprovalRequested:      ownFrame,
	auth.TopicApprovalDecided:        ownFrame,
	auth.TopicSessionCreated:         ownFrame,
	auth.TopicSessionRevoked:         ownFrame,
	auth.TopicIdentityUnlinked:       ownFrame,
	auth.TopicGitHubLinkChanged:      ownFrame,
	auth.TopicPasskeyAdded:           ownFrame,
	auth.TopicPasskeyRemoved:         ownFrame,
	auth.TopicPasskeyRenamed:         ownFrame,
	auth.TopicTokenUpdated:           ownFrame,
	pairing.TopicPlacementChanged:    ownFrame,
	calendar.TopicBookingPageChanged: ownFrame,
	deploy.TopicWatchingChanged:      ownFrame,
	pairing.TopicComputerPaired:      ownFrame,
	pairing.TopicComputerRemoved:     ownFrame,
	pairing.TopicSetupConfirmed:      ownFrame,
	pairing.TopicSetupUnconfirmed:    ownFrame,
	pairing.TopicTunnelRemoved:       ownFrame,
	pairing.TopicSetupTurnChanged:    ownFrame,
	pairing.TopicSetupFinished:       ownFrame,
	pairing.TopicSetupTurnActivity:   ownFrame,
	pairing.TopicHarnessSwitched:     ownFrame,
	runner.TopicPersonalChanged:      ownFrame,
	pairing.TopicFactsChanged:        ownFrame,
	pairing.TopicPairFailed:          ownFrame,
	pairing.TopicPresenceChanged:     ownFrame,
	pairing.TopicSessionsChanged:     ownFrame,
	pairing.TopicTeamSessionsChanged: teamSessionsFrame,
	pairing.TopicShellJobChanged:     computerGrantFrame,
	imports.TopicProgress:            ownFrame,
	exports.TopicCompleted:           ownFrame,
	exports.TopicFailed:              ownFrame,
	access.TopicGrantChanged:         grantFrame,
	access.TopicComputerGrantChanged: computerGrantFrame,

	tenancy.TopicInvitationCreated:      invitationFrame,
	tenancy.TopicInvitationRevoked:      invitationFrame,
	tenancy.TopicInvitationRedeemed:     invitationFrame,
	tenancy.TopicInvitationDeleted:      invitationFrame,
	tenancy.TopicWorkspaceMemberAdded:   memberFrame,
	tenancy.TopicWorkspaceMemberRemoved: memberFrame,
	tenancy.TopicWorkspaceMemberUpdated: memberFrame,
	tenancy.TopicWorkspaceUpdated:       workspaceFrame,
	tenancy.TopicWorkspaceArchived:      archiveFrame,
	tenancy.TopicWorkspaceRestored:      archiveFrame,
	roles.TopicUpdated:                  workspaceFrame,
	welcome.TopicProgressChanged:        welcomeFrame,

	tickets.TopicCreated:                 ticketFrame,
	tickets.TopicUpdated:                 ticketFrame,
	tickets.TopicStatusChanged:           ticketFrame,
	tickets.TopicAssigneeChanged:         ticketFrame,
	tickets.TopicDeveloperChanged:        ticketFrame,
	tickets.TopicTesterChanged:           ticketFrame,
	tickets.TopicDueDateChanged:          ticketFrame,
	tickets.TopicFinished:                ticketFrame,
	tickets.TopicLabelsChanged:           ticketFrame,
	tickets.TopicPositionChanged:         projectTicketsFrame,
	tickets.TopicViewChanged:             ticketViewFrame,
	tickets.TopicFieldChanged:            ticketFrame,
	tickets.TopicFieldsChanged:           projectTicketsFrame,
	tickets.TopicLabelColorsChanged:      projectTicketsFrame,
	tickets.TopicCIReportsChanged:        projectSettingsFrame,
	issuesync.TopicChanged:               projectSettingsFrame,
	tickets.TopicVisualChanged:           projectTicketsFrame,
	tickets.TopicClaimed:                 ticketFrame,
	tickets.TopicClaimReleased:           ticketFrame,
	tickets.TopicClaimExpired:            ticketFrame,
	tickets.TopicDeleted:                 ticketDeletedFrame,
	tickets.TopicLinkCreated:             ticketLinkFrame,
	tickets.TopicLinkDeleted:             ticketLinkFrame,
	tickets.TopicEvidenceChanged:         ticketIDFrame,
	tickets.TopicReleaseCreated:          releaseFrame,
	tickets.TopicReleaseUpdated:          releaseFrame,
	tickets.TopicReleaseShipped:          releaseFrame,
	tickets.TopicReleaseDeleted:          releaseFrame,
	tickets.TopicMerged:                  ticketIDFrame,
	tickets.TopicUnmerged:                ticketIDFrame,
	tickets.TopicMergeProposed:           ticketIDFrame,
	tickets.TopicMergeDismissed:          ticketIDFrame,
	tickets.TopicIntakeFormChanged:       intakeFormFrame,
	workspace.TopicTicketCategoryChanged: ticketIDFrame,
	workspace.TopicTicketProjectChanged:  ticketProjectChangedFrame,

	workspace.TopicCategoryCreated:     boardFrame("category"),
	workspace.TopicCategoryUpdated:     boardFrame("category"),
	workspace.TopicCategoryDeleted:     boardFrame("category"),
	workspace.TopicCategoryReordered:   projectFrame,
	workspace.TopicTicketTypeReordered: projectFrame,
	workspace.TopicStatusReordered:     projectFrame,
	workspace.TopicTicketTypeCreated:   boardFrame("ticket_type"),
	workspace.TopicTicketTypeUpdated:   boardFrame("ticket_type"),
	workspace.TopicTicketTypeDeleted:   boardFrame("ticket_type"),
	workspace.TopicStatusCreated:       boardFrame("status"),
	workspace.TopicStatusUpdated:       boardFrame("status"),
	workspace.TopicStatusDeleted:       boardFrame("status"),
	workspace.TopicProjectSetupChanged: projectFrame,
	workspace.TopicProjectUpdated:      projectFrame,
	workspace.TopicProjectCreated:      projectFrame,
	workspace.TopicProjectDeleted:      workspaceFrame,
	workspace.TopicProjectReordered:    workspaceFrame,
	secretscan.TopicFound:              findingsFrame,
	secretscan.TopicChanged:            repositoriesFrame,
	stacksync.TopicChanged:             stackSyncFrame,
	newservice.TopicChanged:            ownFrame,

	attachments.TopicAdded:   fileFrame,
	attachments.TopicDeleted: fileFrame,

	docs.TopicCreated:                        docFrame,
	docs.TopicUpdated:                        docFrame,
	docs.TopicMoved:                          docFrame,
	docs.TopicDeleted:                        docDeletedFrame,
	docs.TopicTrashed:                        docTrashedFrame,
	docs.TopicRestored:                       docFrame,
	docs.TopicFolderCreated:                  docFolderFrame,
	docs.TopicFolderUpdated:                  docFolderFrame,
	docs.TopicFolderDeleted:                  docFolderDeletedFrame,
	docs.TopicWatchersChanged:                docFrame,
	docs.TopicShareLinkCreated:               shareLinkFrame,
	docs.TopicShareLinkRevoked:               shareLinkFrame,
	docs.TopicClarificationRoundStarted:      docFrame,
	docs.TopicClarificationRoundPosted:       docFrame,
	docs.TopicClarificationRoundEnded:        docFrame,
	docs.TopicClarificationRoundAnswered:     docFrame,
	docs.TopicClarificationAnswerSaved:       docFrame,
	docs.TopicClarificationAnswerCleared:     docFrame,
	docs.TopicClarificationAnythingElseSaved: docFrame,
	docs.TopicClarificationClosed:            docFrame,
	docs.TopicChangeProposed:                 docFrame,
	docs.TopicChangeAccepted:                 docFrame,
	docs.TopicChangeDeclined:                 docFrame,
	docs.TopicMirrorPushFailed:               docsMirrorFrame,
	docs.TopicMirrorChanged:                  docsMirrorFrame,

	memories.TopicCreated:                  memoryFrame,
	memories.TopicUpdated:                  memoryFrame,
	memories.TopicPublished:                memoryFrame,
	memories.TopicReviewChanged:            memoryProjectFrame,
	memories.TopicInterviewTemplateUpdated: workspaceFrame,
	memories.TopicDeleted:                  memoryProjectFrame,
	memories.TopicAnswerSaved:              memoryProjectFrame,
	memories.TopicAnswerCleared:            memoryProjectFrame,
	memories.TopicSourceAdded:              memoryProjectFrame,
	memories.TopicSourceChanged:            memoryProjectFrame,
	memories.TopicSourceRemoved:            memoryProjectFrame,
	memories.TopicDraftSaved:               memoryProjectFrame,
	memories.TopicDraftDismissed:           memoryProjectFrame,
	memories.TopicProposed:                 memoryProposalFrame,
	memories.TopicProposalAccepted:         memoryProposalFrame,
	memories.TopicProposalDismissed:        memoryProposalFrame,

	chat.TopicConversationCreated:           conversationFrame,
	chat.TopicConversationUpdated:           conversationFrame,
	chat.TopicConversationDeleted:           conversationDeletedFrame,
	chat.TopicConversationMembersChanged:    membersChangedFrame,
	chat.TopicMessageCreated:                messageFrame,
	chat.TopicMessageUpdated:                messageFrame,
	chat.TopicMessageDeleted:                conversationFrame,
	chat.TopicMessageReactionsChanged:       conversationFrame,
	chat.TopicScheduledMessageChanged:       ownFrame,
	voice.TopicOccupancyChanged:             conversationFrame,
	transcripts.TopicNotesChanged:           conversationFrame,
	transcripts.TopicNotesReady:             conversationFrame,
	transcripts.TopicSpeechChanged:          instanceOwnerFrame,
	agent.TopicAgentStream:                  conversationFrame,
	plays.TopicPlayRun:                      playRunFrame,
	plays.TopicCreated:                      playFrame,
	plays.TopicUpdated:                      playFrame,
	plays.TopicDeleted:                      playFrame,
	plays.TopicAutoPlayCreated:              autoPlayFrame,
	plays.TopicAutoPlayUpdated:              autoPlayFrame,
	plays.TopicAutoPlayDeleted:              autoPlayFrame,
	plays.TopicAutoPlayLimitsUpdated:        autoPlayFrame,
	plays.TopicQueued:                       playRunFrame,
	plays.TopicQueueUpdated:                 playRunFrame,
	plays.TopicQueueResumed:                 playRunFrame,
	plays.TopicGoalUpdated:                  goalFrame,
	plays.TopicPipelineChanged:              pipelineFrame,
	automations.TopicChanged:                automationFrame,
	integrations.TopicPermissionsChanged:    anywhere(permissions.IntegrationsRead),
	integrations.TopicChanged:               anywhere(permissions.IntegrationsRead),
	connectors.TopicChanged:                 connectorFrame,
	email.TopicSettingsChanged:              mailSettingsFrame,
	auth.TopicSettingsChanged:               everyone,
	integrations.TopicPrivateTargetsChanged: instanceOwnerFrame,
	integrations.TopicDeliveriesRetried:     anywhere(permissions.IntegrationsRead),
	automations.TopicEventSkipped:           skippedEventFrame,
	deadletter.TopicChanged:                 anywhere(permissions.InstanceRead),
	plays.TopicPipelineRunUpdated:           pipelineRunFrame,
	plays.TopicPipelineGateWaiting:          pipelineRunFrame,
	plays.TopicPipelineSentBack:             pipelineRunFrame,
	plays.TopicAttemptsChanged:              attemptsFrame,
	plays.TopicCaseChanged:                  caseFrame,
	plays.TopicSweepStarted:                 sweepFrame,
	plays.TopicSweepFinished:                sweepFrame,
	plays.TopicCapsUpdated:                  autoPlayFrame,
	plays.TopicRulesChanged:                 runRulesFrame,
	plays.TopicCapCrossed:                   autoPlayFrame,
	plays.TopicBreakerTripped:               playRunFrame,
	plays.TopicBreakerReset:                 playRunFrame,
	botwebhook.TopicCreated:                 botwebhookFrame,
	botwebhook.TopicUpdated:                 botwebhookFrame,
	botwebhook.TopicDeleted:                 botwebhookFrame,
	botwebhook.TopicRestored:                botwebhookFrame,
	calendar.TopicMeetingCreated:            recipientFrame,
	calendar.TopicMeetingUpdated:            recipientFrame,
	calendar.TopicMeetingCancelled:          recipientFrame,
	calendar.TopicMeetingRestored:           recipientFrame,
	calendar.TopicMeetingReplied:            recipientFrame,
	calendar.TopicCallNotesSaved:            recipientFrame,

	deploy.TopicStackCreated:           stackFrame,
	deploy.TopicStackUpdated:           stackFrame,
	deploy.TopicStackDeleted:           audienceOnly,
	deploy.TopicSecretsChanged:         outageFrame,
	deploy.TopicServiceStatusChanged:   outageFrame,
	deploy.TopicContainerStopped:       outageFrame,
	deploy.TopicContainerRecovered:     outageFrame,
	deploy.TopicDegradedStarted:        outageFrame,
	deploy.TopicDegradedEnded:          outageFrame,
	deploy.TopicErrorRateCrossed:       outageFrame,
	deploy.TopicErrorRateRecovered:     outageFrame,
	crashintake.TopicGroupCreated:      errorGroupFrame,
	crashintake.TopicGroupUpdated:      errorGroupFrame,
	crashintake.TopicTrackingChanged:   errorGroupFrame,
	deploy.TopicRunbooksChanged:        outageFrame,
	deploy.TopicWaitingPushChanged:     outageFrame,
	deploy.TopicOwnershipChanged:       outageFrame,
	deploy.TopicEpisodeAcknowledged:    outageFrame,
	deploy.TopicOnCallPaged:            outageFrame,
	deploy.TopicOnCallOver:             outageFrame,
	deploy.TopicOnCallAssigned:         campaignFrame,
	deploy.TopicOnCallHandover:         campaignFrame,
	deploy.TopicOnCallEmpty:            campaignFrame,
	deploy.TopicOnCallChanged:          campaignFrame,
	deploy.TopicEpisodeUnacknowledged:  outageFrame,
	deploy.TopicEpisodeRetrospective:   outageFrame,
	crashintake.TopicGroupRegressed:    errorRegressedFrame,
	deploy.TopicCheckFailed:            outageFrame,
	deploy.TopicCheckRecovered:         outageFrame,
	deploy.TopicCertificateExpiring:    outageFrame,
	deploy.TopicChecksChanged:          outageFrame,
	deploy.TopicJobsChanged:            outageFrame,
	deploy.TopicJobSucceeded:           outageFrame,
	deploy.TopicDatabaseChanged:        outageFrame,
	deploy.TopicDatabaseBackupFailed:   outageFrame,
	deploy.TopicDatabaseRestored:       outageFrame,
	deploy.TopicScanCompleted:          outageFrame,
	deploy.TopicFindingsChanged:        outageFrame,
	deploy.TopicScansSwitched:          anywhere(permissions.InstanceRead),
	deploy.TopicStackSlept:             outageFrame,
	deploy.TopicStackWoke:              outageFrame,
	deploy.TopicStackWakeFailed:        outageFrame,
	deploy.TopicJobFailed:              outageFrame,
	deploy.TopicChecksPaused:           anywhere(permissions.StacksRead),
	deploy.TopicChecksResumed:          anywhere(permissions.StacksRead),
	deploy.TopicStatusPageChanged:      statusPageFrame,
	deploy.TopicRuleFailing:            outageFrame,
	deploy.TopicCampaignChanged:        campaignFrame,
	tickets.TopicFeedbackChanged:       feedbackBoardFrame,
	deploy.TopicCheckSwitchedOff:       outageFrame,
	deploy.TopicStatsSampled:           statsFrame,
	deploy.TopicDeployUpdated:          deployFrame,
	runner.TopicDeployBuildStarted:     deployFrame,
	runner.TopicDeployBuildProgress:    deployFrame,
	runner.TopicDeployBuildCompleted:   deployFrame,
	runner.TopicDeployDeployProgress:   deployFrame,
	runner.TopicDeployStatusChanged:    deployFrame,
	runner.TopicRunnerConnected:        runnerFrame,
	runner.TopicRunnerDisconnected:     runnerFrame,
	runner.TopicMetricsSampled:         runnerFrame,
	runner.TopicThresholdCrossed:       runnerFrame,
	runner.TopicThresholdRecovered:     runnerFrame,
	runner.TopicShellJobChanged:        machineShellFrame,
	runner.TopicMachineDeleted:         audienceOnly,
	runner.TopicMachineUpdated:         runnerFrame,
	runner.TopicEnrollmentsChanged:     enrollmentsFrame,
	automations.TopicHostChanged:       automationHostFrame,
	runner.TopicInstanceUpgradeChanged: anywhere(permissions.InstanceRead),
	license.TopicChanged:               anywhere(permissions.InstanceRead),
	license.TopicAutoRefreshChanged:    anywhere(permissions.InstanceRead),
	sso.TopicChanged:                   anywhere(permissions.InstanceRead),
	sso.TopicSAMLChanged:               anywhere(permissions.InstanceRead),
	sso.TopicExpectedChanged:           anywhere(permissions.SignInsMove),
	auditlog.TopicSettingsChanged:      anywhere(permissions.InstanceRead),
	traces.TopicChanged:                anywhere(permissions.InstanceRead),
	backups.TopicStarted:               anywhere(permissions.InstanceRead),
	backups.TopicCompleted:             anywhere(permissions.InstanceRead),
	backups.TopicFailed:                anywhere(permissions.InstanceRead),
	backups.TopicSettingsChanged:       anywhere(permissions.InstanceRead),
	backups.TopicRestoreChanged:        anywhere(permissions.InstanceRead),
	backups.TopicProposalChanged:       anywhere(permissions.InstanceRead),
	searchindex.TopicChanged:           anywhere(permissions.InstanceRead),
	topicTopologyCanvas:                topologyCanvasFrame,
	dns.TopicRecordChanged:             anywhere(permissions.DNSRead),
	dns.TopicTunnelChanged:             anywhere(permissions.DNSRead),
	dns.TopicGatewayChanged:            anywhere(permissions.DNSRead),
	dns.TopicExposureChanged:           anywhere(permissions.DNSRead),
	dns.TopicTrialChanged:              anywhere(permissions.DNSRead),
	dns.TopicTrialSettingsChanged:      anywhere(permissions.DNSRead),

	repository.TopicInstallationAssigned:   installationFrame,
	repository.TopicInstallationUnassigned: installationFrame,
}

// frame prepares a frame once and returns the check each person's socket runs on it.
func (a liveAudience) frame(topic string, payload any) liveCheck {
	if p, ok := payload.(anchorHidden); ok {
		return anchorHiddenFrame(a, json.RawMessage(p))
	}
	if p, ok := payload.(toPeople); ok {
		return func(ctx context.Context) bool { return slices.Contains(p.userIDs, actorID(ctx)) }
	}
	if p, ok := payload.(folderHidden); ok {
		return folderHiddenFrame(a, json.RawMessage(p))
	}
	rule, ok := liveRules[topic]
	if !ok {
		return never
	}
	raw, ok := payload.(json.RawMessage)
	if !ok {
		b, err := json.Marshal(payload)
		if err != nil {
			return never
		}
		raw = b
	}
	return rule(a, raw)
}

func decode(raw json.RawMessage, v any) bool {
	return json.Unmarshal(raw, v) == nil
}

func actorID(ctx context.Context) string {
	actor, _ := identity.ActorFromCtx(ctx)
	return actor.ID
}

func never(context.Context) bool  { return false }
func always(context.Context) bool { return true }

// prepared is a rule that decodes its payload into P once per frame and builds from it the check each person runs.
func prepared[P any](prepare func(a liveAudience, p P) liveCheck) liveRule {
	return func(a liveAudience, raw json.RawMessage) liveCheck {
		var p P
		if !decode(raw, &p) {
			return never
		}
		return prepare(a, p)
	}
}

// perPerson is a rule that decodes its payload into P once per frame and asks check about each person.
func perPerson[P any](check func(ctx context.Context, a liveAudience, p P) bool) liveRule {
	return prepared(func(a liveAudience, p P) liveCheck {
		return func(ctx context.Context) bool { return check(ctx, a, p) }
	})
}

// passes is a check's yes. A read that failed is no, and noted for a caller who asks what the no rests on.
func passes(ctx context.Context, err error) bool {
	permissions.NoteUnread(ctx, err)
	return err == nil
}

// readsRow reads the row a frame names for the first person whose check reaches it and answers everyone from that
// read; a row that cannot be read reaches nobody.
func readsRow(load func(context.Context, string) (func(context.Context) error, error), id string) liveCheck {
	var (
		check  func(context.Context) error
		loaded bool
	)
	return func(ctx context.Context) bool {
		if !loaded {
			var err error
			check, err = load(ctx, id)
			permissions.NoteUnread(ctx, err)
			loaded = true
		}
		return check != nil && passes(ctx, check(ctx))
	}
}

type userPayload struct {
	UserID string `json:"user_id"`
}

type workspacePayload struct {
	WorkspaceID string `json:"workspace_id"`
}

type projectPayload struct {
	ProjectID string `json:"project_id"`
}

func everyone(liveAudience, json.RawMessage) liveCheck { return always }

var ownFrame = perPerson(func(ctx context.Context, _ liveAudience, p userPayload) bool {
	return p.UserID != "" && p.UserID == actorID(ctx)
})

// computerGrantFrame reaches a computer's owner and the person its rule names, and nobody else (ADR 0148).
var computerGrantFrame = perPerson(func(ctx context.Context, _ liveAudience, p struct {
	OwnerID string `json:"owner_id"`
	UserID  string `json:"user_id"`
}) bool {
	me := actorID(ctx)
	return me != "" && (p.OwnerID == me || p.UserID == me)
})

// teamSessionsFrame reaches whoever may read the session it is about, by the rule of pairing's TeamSessions (ADR 0485).
var teamSessionsFrame = perPerson(func(ctx context.Context, a liveAudience, p pairing.TeamSessionsChangedEvent) bool {
	for _, projectID := range p.ProjectIDs {
		if a.access.RequireProject(ctx, projectID, permissions.Member) != nil {
			return false
		}
	}
	return len(p.ProjectIDs) > 0 && (p.TicketProjectID == "" || a.access.RequireProject(ctx, p.TicketProjectID, permissions.TicketsRead) == nil)
})

// recipientFrame reaches only the people whose inbox the frame names, or who saw the machine it says went.
var recipientFrame = perPerson(func(ctx context.Context, _ liveAudience, p struct {
	UserIDs []string `json:"user_ids"`
}) bool {
	return slices.Contains(p.UserIDs, actorID(ctx))
})

// manageAction is what writing the rules on each entity takes there.
var manageAction = map[string]permissions.Action{
	"doc": permissions.PermissionsWrite, "folder": permissions.PermissionsWrite, "play": permissions.PlaysWrite, "stack": permissions.StacksWrite,
}

// grantFrame reaches the person whose rule changed, or the holders of the role it names, and whoever manages the rules
// it changed: a doc's or a play's, a machine's Manage holders and the instance Owner, or for Project access the project's workspace.
var grantFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	UserID       string `json:"user_id"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	RoleID       string `json:"role_id"`
}) bool {
	if p.UserID != "" && p.UserID == actorID(ctx) {
		return true
	}
	if holds, err := a.access.HoldsRole(ctx, actorID(ctx), p.RoleID); holds && err == nil {
		return true
	}
	switch p.ResourceType {
	case "project":
		return a.access.RequireProject(ctx, p.ResourceID, permissions.ProjectsAccess) == nil
	case "doc", "folder", "play", "stack":
		manages, _, err := a.access.Decide(ctx, actorID(ctx), p.ResourceType, p.ResourceID, manageAction[p.ResourceType])
		return err == nil && manages
	case "channel":
		return a.access.ManagesRules(ctx, actorID(ctx), p.ResourceType, p.ResourceID)
	case "workspace":
		return a.access.Require(ctx, p.ResourceID, permissions.Member) == nil
	case "instance_area":
		owner, err := a.access.OwnsInstance(ctx, actorID(ctx))
		return err == nil && owner
	case "machine":
		return a.access.RequireMachine(ctx, p.ResourceID, permissions.MachinesWrite) == nil
	}
	return false
})

// instanceOwnerFrame reaches the instance Owners alone.
var instanceOwnerFrame = perPerson(func(ctx context.Context, a liveAudience, _ struct{}) bool {
	owner, err := a.access.OwnsInstance(ctx, actorID(ctx))
	return err == nil && owner
})

var memberFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	UserID      string `json:"user_id"`
	WorkspaceID string `json:"workspace_id"`
}) bool {
	return p.UserID == actorID(ctx) || a.access.Require(ctx, p.WorkspaceID, permissions.Member) == nil
})

// invitationFrame reaches whoever the invitation list shows it to: those who manage members in every workspace it grants.
var invitationFrame = prepared(func(a liveAudience, p struct {
	InvitationID string `json:"invitation_id"`
}) liveCheck {
	return readsRow(func(ctx context.Context, id string) (func(context.Context) error, error) {
		granted, err := a.invitations.GrantWorkspaces(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(granted) == 0 {
			return nil, apperrs.ErrNotFound
		}
		return func(ctx context.Context) error {
			for _, workspaceID := range granted {
				if err := a.access.Require(ctx, workspaceID, permissions.MembersWrite); err != nil {
					return err
				}
			}
			return nil
		}, nil
	}, p.InvitationID)
})

// welcomeFrame reaches the person and whoever sees them on Team: accounts:read anywhere, or members:write in a
// workspace they are in.
var welcomeFrame = perPerson(func(ctx context.Context, a liveAudience, p userPayload) bool {
	if p.UserID == "" {
		return false
	}
	if p.UserID == actorID(ctx) || a.access.RequireAnywhere(ctx, permissions.AccountsRead) == nil {
		return true
	}
	workspaceIDs, err := a.access.WorkspacesOf(ctx, p.UserID)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(workspaceIDs, func(id string) bool { return a.access.Require(ctx, id, permissions.MembersWrite) == nil })
})

// destinationFrame reaches whoever may read the workspace's notification destinations.
var destinationFrame = perPerson(func(ctx context.Context, a liveAudience, p workspacePayload) bool {
	return a.access.Require(ctx, p.WorkspaceID, permissions.DestinationsRead) == nil
})

// mcpServersFrame reaches whoever reads the workspace's plays, as the list of its servers does.
var mcpServersFrame = perPerson(func(ctx context.Context, a liveAudience, p workspacePayload) bool {
	return a.access.Require(ctx, p.WorkspaceID, permissions.PlaysRead) == nil
})

// workspaceFrame carries what only the workspace's members may see, such as its new name and slug.
var workspaceFrame = perPerson(func(ctx context.Context, a liveAudience, p workspacePayload) bool {
	return a.access.Require(ctx, p.WorkspaceID, permissions.Member) == nil
})

// archiveFrame reaches the members it names, whom an archived workspace no longer resolves, and whoever holds the restore.
func archiveFrame(a liveAudience, raw json.RawMessage) liveCheck {
	recipient, restorer := recipientFrame(a, raw), anywhere(permissions.InstanceWrite)(a, raw)
	return func(ctx context.Context) bool { return recipient(ctx) || restorer(ctx) }
}

// runnerFrame reaches whoever sees the machine the runner belongs to; a frame naming none reaches nobody.
var runnerFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	MachineID string `json:"machine_id"`
}) bool {
	return p.MachineID != "" && a.access.RequireMachine(ctx, p.MachineID, permissions.MachinesSee) == nil
})

// enrollmentsFrame reaches whoever the list of waiting codes shows the code to: the person it is of, and for a machine
// runner's code the instance Owner and who manages the machine it names.
var enrollmentsFrame = perPerson(func(ctx context.Context, a liveAudience, p runner.EnrollmentsChangedEvent) bool {
	if p.UserID != "" && p.UserID == actorID(ctx) {
		return true
	}
	return p.ComputerID == "" && onMachineNamed(ctx, a, p.Machine, permissions.MachinesWrite)
})

// automationHostFrame reaches whoever the list of automations hosts shows the host to.
var automationHostFrame = perPerson(func(ctx context.Context, a liveAudience, p automations.HostChangedEvent) bool {
	return onMachineNamed(ctx, a, p.Machine, permissions.MachinesSee)
})

// onMachineNamed is the instance Owner for any name, known or not, and anyone else by the machine's rules.
func onMachineNamed(ctx context.Context, a liveAudience, name string, action permissions.Action) bool {
	owner, err := a.access.OwnsInstance(ctx, actorID(ctx))
	if passes(ctx, err) && owner {
		return true
	}
	return name != "" && passes(ctx, a.access.RequireMachineNamed(ctx, name, action))
}

// machineShellFrame reaches whoever holds Run commands on the machine a command ran on.
var machineShellFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	MachineID string `json:"machine_id"`
}) bool {
	return p.MachineID != "" && a.access.RequireMachine(ctx, p.MachineID, permissions.MachinesShell) == nil
})

var topologyCanvasFrame = perPerson(func(ctx context.Context, a liveAudience, p workspacePayload) bool {
	return p.WorkspaceID != "" && a.access.Require(ctx, p.WorkspaceID, permissions.TopologyRead) == nil
})

// installationFrame reaches who may create projects in the workspace: the installations card names those workspaces
// as using an account.
var installationFrame = perPerson(func(ctx context.Context, a liveAudience, p workspacePayload) bool {
	return p.WorkspaceID != "" && a.access.Require(ctx, p.WorkspaceID, permissions.ProjectsCreate) == nil
})

func anywhere(action permissions.Action) liveRule {
	return func(a liveAudience, _ json.RawMessage) liveCheck {
		return func(ctx context.Context) bool { return a.access.RequireAnywhere(ctx, action) == nil }
	}
}

// connectorFrame reaches whoever the list of connectors shows this one to; each is an area of its own.
var connectorFrame = perPerson(func(ctx context.Context, a liveAudience, p connectors.ChangedEvent) bool {
	return p.ConnectorID != "" && a.access.RequireArea(ctx, permissions.ConnectorAreaKey(p.ConnectorID), permissions.ConnectorsRead) == nil
})

// mailSettingsFrame reaches whoever may read the mail settings, which are the email connector's.
var mailSettingsFrame = perPerson(func(ctx context.Context, a liveAudience, _ struct{}) bool {
	return a.access.RequireArea(ctx, permissions.ConnectorAreaKey("email"), permissions.ConnectorsRead) == nil
})

var ticketFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	Ticket projectPayload `json:"ticket"`
}) bool {
	return a.access.RequireProject(ctx, p.Ticket.ProjectID, permissions.TicketsRead) == nil
})

var ticketLinkFrame = prepared(func(a liveAudience, p struct {
	Link struct {
		TicketID string `json:"ticket_id"`
	} `json:"link"`
}) liveCheck {
	return readsTicket(a, p.Link.TicketID)
})

var ticketIDFrame = prepared(func(a liveAudience, p struct {
	TicketID string `json:"ticket_id"`
}) liveCheck {
	return readsTicket(a, p.TicketID)
})

// ticketProjectChangedFrame reaches whoever reads tickets in the project the ticket left or the one it joined, since each board changes; the frame names ids only.
var ticketProjectChangedFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	ProjectID         string `json:"project_id"`
	PreviousProjectID string `json:"previous_project_id"`
}) bool {
	readsIn := func(projectID string) bool {
		return projectID != "" && a.access.RequireProject(ctx, projectID, permissions.TicketsRead) == nil
	}
	return readsIn(p.ProjectID) || readsIn(p.PreviousProjectID)
})

// projectTicketsFrame reaches whoever reads the project's tickets, whose board holds the one the frame names.
var projectTicketsFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.TicketsRead) == nil
})

// ticketDeletedFrame carries the gone ticket's title, which a reader of its project's tickets saw on the board.
var ticketDeletedFrame = projectTicketsFrame

func readsTicket(a liveAudience, id string) liveCheck {
	return readsRow(a.tickets.ReadCheck, id)
}

// ticketViewFrame reaches a private view's owner alone, and a shared one's project as GET /api/ticket-views does.
var ticketViewFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	projectPayload
	OwnerID string `json:"owner_id"`
	Shared  bool   `json:"shared"`
}) bool {
	if !p.Shared && (p.OwnerID == "" || p.OwnerID != actorID(ctx)) {
		return false
	}
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.TicketsRead) == nil
})

// boardFrame reads a project's columns, types, or categories, which every member who may open it sees.
func boardFrame(key string) liveRule {
	return func(a liveAudience, raw json.RawMessage) liveCheck {
		var p projectPayload
		if decodeKey(raw, key, &p) != nil {
			return never
		}
		return func(ctx context.Context) bool {
			return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.Member) == nil
		}
	}
}

// releaseFrame reaches whoever may read the release's project's tickets, as GET /api/releases/{id} does, and when it
// names a ticket that joined or left, only those who may also open that ticket.
var releaseFrame = prepared(func(a liveAudience, p struct {
	Release  projectPayload `json:"release"`
	TicketID string         `json:"ticket_id"`
}) liveCheck {
	readsNamed := func(context.Context) bool { return true }
	if p.TicketID != "" {
		readsNamed = readsTicket(a, p.TicketID)
	}
	return func(ctx context.Context) bool {
		return p.Release.ProjectID != "" && a.access.RequireProject(ctx, p.Release.ProjectID, permissions.TicketsRead) == nil && readsNamed(ctx)
	}
})

// projectSettingsFrame reaches whoever may read the project's settings, as its CI reports and issue syncs are read.
var projectSettingsFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.ProjectsRead) == nil
})

// findingsFrame counts what a push added, which only who may see the project's findings learns.
var findingsFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.RepositoriesFindings) == nil
})

// repositoriesFrame names a repository whose scan switch or findings changed, for whoever reads its row to refetch.
var repositoriesFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.RepositoriesRead) == nil
})

// stackSyncFrame tells whoever reads the project's stacks that its file was compared, applied or set up again.
var stackSyncFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.StacksRead) == nil
})

// projectFrame reaches whoever may open the project, the people whose sidebar lists it.
var projectFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.Member) == nil
})

var docFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	Doc struct {
		ID string `json:"id"`
	} `json:"doc"`
}) bool {
	return readsDoc(ctx, a, p.Doc.ID)
})

// fileFrame reads the ticket or the doc a file is on, as its list of files does.
var fileFrame = prepared(func(a liveAudience, p struct {
	TicketID string `json:"ticket_id"`
	DocID    string `json:"doc_id"`
}) liveCheck {
	if p.DocID == "" {
		return readsTicket(a, p.TicketID)
	}
	return func(ctx context.Context) bool { return readsDoc(ctx, a, p.DocID) }
})

// docDeletedFrame names the gone doc by id alone: its rules went with it, so nobody can tell who saw its title.
var docDeletedFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.DocsRead) == nil
})

// docsMirrorFrame names at most the repository and the error, which a reader of the project's docs sees on the mirror's card.
var docsMirrorFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.DocsRead) == nil
})

// folderPayload is the folder a doc.folder frame is about.
type folderPayload struct {
	Folder struct {
		ID        string `json:"id"`
		ProjectID string `json:"project_id"`
	} `json:"folder"`
}

// docFolderFrame carries a folder's name, so it reaches whoever the project's folder list shows it to.
var docFolderFrame = prepared(func(a liveAudience, p folderPayload) liveCheck {
	return readsRow(func(ctx context.Context, id string) (func(context.Context) error, error) {
		return a.docs.SeesFolder(ctx, p.Folder.ProjectID, id)
	}, p.Folder.ID)
})

// docFolderDeletedFrame reaches the readers of the project's docs, who each held some of what the folder held; the
// frame names the folder by id alone, since its rules went with it.
var docFolderDeletedFrame = perPerson(func(ctx context.Context, a liveAudience, p folderPayload) bool {
	return p.Folder.ProjectID != "" && a.access.RequireProject(ctx, p.Folder.ProjectID, permissions.DocsRead) == nil
})

// folderHidden is a moved folder's frame without its name, for the project's docs readers who do not see it where it is
// now: the move may be what took it from them, and their lists must drop it.
type folderHidden json.RawMessage

// MarshalJSON sends the frame as the object it is.
func (p folderHidden) MarshalJSON() ([]byte, error) { return p, nil }

func folderHiddenFrame(a liveAudience, raw json.RawMessage) liveCheck {
	reads, sees := docFolderDeletedFrame(a, raw), docFolderFrame(a, raw)
	return func(ctx context.Context) bool { return reads(ctx) && !sees(ctx) }
}

// docFrames is what a doc.deleted or a doc.folder event pushes, its names kept to who may read them; ok is false for
// any other topic.
func docFrames(topic string, raw json.RawMessage) (frames []any, ok bool) {
	switch topic {
	case docs.TopicDeleted:
		return without[struct {
			ID        string `json:"id"`
			ProjectID string `json:"project_id"`
		}](raw), true
	case docs.TopicFolderDeleted:
		return without[folderMoved](raw), true
	case docs.TopicFolderUpdated:
		var p folderMoved
		if !decode(raw, &p) || p.PreviousParentID == nil || *p.PreviousParentID == p.Folder.ParentID {
			return []any{raw}, true
		}
		hidden, err := json.Marshal(p)
		if err != nil {
			return []any{raw}, true
		}
		return []any{raw, folderHidden(hidden)}, true
	}
	return nil, false
}

// folderMoved is a doc.folder payload's ids, everything in it that names nothing.
type folderMoved struct {
	Folder struct {
		ID        string `json:"id"`
		ProjectID string `json:"project_id"`
		ParentID  string `json:"parent_id"`
	} `json:"folder"`
	PreviousParentID *string `json:"previous_parent_id,omitempty"`
	MovedToFolderID  string  `json:"moved_to_folder_id,omitempty"`
}

// without is raw cut down to T's fields, or no frame when it cannot be read.
func without[T any](raw json.RawMessage) []any {
	var kept T
	if !decode(raw, &kept) {
		return nil
	}
	return []any{kept}
}

// shareLinkFrame reaches the doc's readers, who see its live links in its menu; the frame never holds a link's secret.
var shareLinkFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	Link struct {
		DocID string `json:"doc_id"`
	} `json:"link"`
}) bool {
	return readsDoc(ctx, a, p.Link.DocID)
})

func readsDoc(ctx context.Context, a liveAudience, id string) bool {
	ok, err := a.access.Can(ctx, actorID(ctx), id, permissions.DocsRead)
	return err == nil && ok
}

// docTrashedFrame reaches whoever could read the doc before it was trashed, to drop it, and whoever may delete it, whose
// trash it joins; anyone else learns nothing, not even its id.
var docTrashedFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	ID string `json:"id"`
}) bool {
	ok, err := a.access.Can(ctx, actorID(ctx), p.ID, permissions.DocsDelete)
	return (err == nil && ok) || a.access.ReadBeforeTrash(ctx, actorID(ctx), p.ID)
})

var memoryFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	Memory projectPayload `json:"memory"`
}) bool {
	return a.access.RequireProject(ctx, p.Memory.ProjectID, permissions.MemoriesRead) == nil
})

// memoryProjectFrame reads a memories frame's top-level project; a frame without one reaches nobody.
var memoryProjectFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.MemoriesRead) == nil
})

// memoryProposalFrame reaches the people who decide proposals: memories:write in the frame's project.
var memoryProposalFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.MemoriesWrite) == nil
})

// conversationFrame covers every chat-shaped payload: a conversation, a message, or a bare conversation id.
var conversationFrame = prepared(func(a liveAudience, p struct {
	ConversationID string `json:"conversation_id"`
	Conversation   struct {
		ID string `json:"id"`
	} `json:"conversation"`
	Message struct {
		ConversationID string `json:"conversation_id"`
	} `json:"message"`
}) liveCheck {
	return readsRow(a.chat.ReadCheck, p.ConversationID+p.Conversation.ID+p.Message.ConversationID)
})

// messageFrame is conversationFrame, plus docs:read on the doc for a doc comment, whose anchor quotes the doc.
var messageFrame = prepared(func(a liveAudience, p struct {
	Message struct {
		ConversationID string `json:"conversation_id"`
		Anchor         string `json:"anchor"`
	} `json:"message"`
}) liveCheck {
	if p.Message.Anchor != "" {
		return readsRow(a.chat.CommentReadCheck, p.Message.ConversationID)
	}
	return readsRow(a.chat.ReadCheck, p.Message.ConversationID)
})

// anchorHidden is a doc comment's frame without its anchor, sent beside the full frame to readers of the thread who
// don't read the doc, the view HTTP gives them; its Go type, not its wire shape, routes it.
type anchorHidden json.RawMessage

func (p anchorHidden) MarshalJSON() ([]byte, error) { return p, nil }

// toPeople is the frame of an event that names its audience, which decides alone who gets it and is not in it.
type toPeople struct {
	payload json.RawMessage
	userIDs []string
}

// MarshalJSON sends the event's payload.
func (p toPeople) MarshalJSON() ([]byte, error) { return p.payload, nil }

// audienceOnly is the rule of a topic whose events name their audience: one that names none reaches nobody.
func audienceOnly(liveAudience, json.RawMessage) liveCheck { return never }

// liveFrames is what one bus event pushes: the event, for a doc comment also its anchor-hidden copy, and docFrames.
func liveFrames(ev eventbus.Event) []any {
	topic, raw := ev.Topic, ev.Payload
	// A deleted project's frame goes to the whole workspace without its id: the Access page lists projects its reader can't open.
	if topic == workspace.TopicProjectDeleted {
		return without[workspacePayload](raw)
	}
	if ev.Audience != nil {
		return []any{toPeople{payload: raw, userIDs: ev.Audience}}
	}
	if frames, ok := docFrames(topic, raw); ok {
		return frames
	}
	frames := []any{raw}
	var p struct {
		Message struct {
			Anchor string `json:"anchor"`
		} `json:"message"`
	}
	if topic != chat.TopicMessageCreated && topic != chat.TopicMessageUpdated || !decode(raw, &p) || p.Message.Anchor == "" {
		return frames
	}
	var event, message map[string]json.RawMessage
	if !decode(raw, &event) || !decode(event["message"], &message) {
		return frames
	}
	delete(message, "anchor")
	m, err := json.Marshal(message)
	if err != nil {
		return frames
	}
	event["message"] = m
	hidden, err := json.Marshal(event)
	if err != nil {
		return frames
	}
	return append(frames, anchorHidden(hidden))
}

// anchorHiddenFrame reaches exactly the thread's readers whom messageFrame's anchored check leaves out.
func anchorHiddenFrame(a liveAudience, raw json.RawMessage) liveCheck {
	var p struct {
		Message struct {
			ConversationID string `json:"conversation_id"`
		} `json:"message"`
	}
	if !decode(raw, &p) {
		return never
	}
	reads, readsDoc := readsRow(a.chat.ReadCheck, p.Message.ConversationID), readsRow(a.chat.CommentReadCheck, p.Message.ConversationID)
	return func(ctx context.Context) bool { return reads(ctx) && !readsDoc(ctx) }
}

// conversationDeletedFrame reaches whoever could read the channel before it went: a private one's members and the Owner.
var conversationDeletedFrame = perPerson(func(ctx context.Context, a liveAudience, p chat.ConversationDeletedEvent) bool {
	return a.chat.ReadsDeleted(ctx, p)
})

// membersChangedFrame reaches the channel's readers and the people it removed, who can no longer read it.
func membersChangedFrame(a liveAudience, raw json.RawMessage) liveCheck {
	var p chat.ConversationMembersChangedEvent
	if !decode(raw, &p) {
		return never
	}
	reads := conversationFrame(a, raw)
	return func(ctx context.Context) bool { return slices.Contains(p.RemovedUserIDs, actorID(ctx)) || reads(ctx) }
}

// botwebhookFrame reaches whoever lists the bot's conversation's bots: botwebhook:read and a read of the conversation.
func botwebhookFrame(a liveAudience, raw json.RawMessage) liveCheck {
	var p workspacePayload
	if !decode(raw, &p) {
		return never
	}
	reads := conversationFrame(a, raw)
	return func(ctx context.Context) bool {
		return a.access.Require(ctx, p.WorkspaceID, permissions.BotwebhookRead) == nil && reads(ctx)
	}
}

// playRunFrame reaches whoever reads the run's target and its trail: the run's starter, or someone who can see its play. A
// ticket's run also reaches the person it is of in its project, who reads it without reading the ticket (ADR 0148).
var playRunFrame = prepared(func(a liveAudience, p struct {
	TargetType  plays.TargetType `json:"target_type"`
	TargetID    string           `json:"target_id"`
	PlayID      string           `json:"play_id"`
	StarterID   string           `json:"starter_id"`
	PersonID    string           `json:"person_id"`
	ProjectID   string           `json:"project_id"`
	WorkspaceID string           `json:"workspace_id"`
}) liveCheck {
	readsTarget := playRunTarget(a, p.TargetType, p.TargetID)
	return func(ctx context.Context) bool {
		actor := actorID(ctx)
		started := actor != "" && actor == p.StarterID
		if p.PlayID != "" && !started && !a.access.HasPermission(ctx, actor, p.WorkspaceID, permissions.PlaysRead, "play", p.PlayID) {
			return false
		}
		if readsTarget(ctx) {
			return true
		}
		mine := started || actor != "" && actor == p.PersonID
		return mine && p.TargetType == plays.TargetTicket && p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.Member) == nil
	}
})

// goalFrame reaches whoever reads the goal's ticket.
var goalFrame = prepared(func(a liveAudience, p plays.GoalChangedEvent) liveCheck {
	return playRunTarget(a, plays.TargetTicket, p.GoalID)
})

// pipelineFrame reaches whoever reads the workspace's plays, as its pipelines do.
var pipelineFrame = perPerson(func(ctx context.Context, a liveAudience, p plays.PipelineChangedEvent) bool {
	return p.WorkspaceID != "" && a.access.Require(ctx, p.WorkspaceID, permissions.PlaysRead) == nil
})

// skippedEventFrame reaches whoever reads the automation's runs, where the skipped event is.
var skippedEventFrame = perPerson(func(ctx context.Context, a liveAudience, p automations.EventSkippedEvent) bool {
	return p.WorkspaceID != "" && a.access.Require(ctx, p.WorkspaceID, permissions.AutomationsRead) == nil
})

// automationFrame reaches whoever reads the workspace's automations.
var automationFrame = perPerson(func(ctx context.Context, a liveAudience, p automations.ChangedEvent) bool {
	return p.WorkspaceID != "" && a.access.Require(ctx, p.WorkspaceID, permissions.AutomationsRead) == nil
})

// runRulesFrame reaches whoever reads the workspace's plays, whose runs its rules hold, and of a project's rule only the
// people in it, who are the ones the list shows it to.
var runRulesFrame = perPerson(func(ctx context.Context, a liveAudience, p plays.RulesChangedEvent) bool {
	return p.WorkspaceID != "" && a.access.Require(ctx, p.WorkspaceID, permissions.PlaysRead) == nil &&
		(p.ProjectID == "" || a.access.RequireProject(ctx, p.ProjectID, permissions.Member) == nil)
})

// pipelineRunFrame reaches whoever reads the ticket the pipeline is on.
var pipelineRunFrame = prepared(func(a liveAudience, p plays.PipelineRunEvent) liveCheck {
	return playRunTarget(a, plays.TargetTicket, p.TicketID)
})

// attemptsFrame reaches whoever reads the ticket.
var attemptsFrame = prepared(func(a liveAudience, p plays.AttemptsChangedEvent) liveCheck {
	return playRunTarget(a, plays.TargetTicket, p.TicketID)
})

// caseFrame reaches whoever can see the play and reads the tickets of the case's project.
var caseFrame = perPerson(func(ctx context.Context, a liveAudience, p plays.CaseChangedEvent) bool {
	return a.access.HasPermission(ctx, actorID(ctx), p.WorkspaceID, permissions.PlaysRead, "play", p.PlayID) &&
		a.access.RequireProject(ctx, p.ProjectID, permissions.TicketsRead) == nil
})

// playRunTarget is the check that a person reads what a run is on: a doc, an interview's project, a stack, or a ticket.
func playRunTarget(a liveAudience, targetType plays.TargetType, id string) liveCheck {
	if targetType == plays.TargetDoc {
		return func(ctx context.Context) bool { return readsDoc(ctx, a, id) }
	}
	if targetType == plays.TargetInterview {
		return func(ctx context.Context) bool {
			return a.access.RequireProject(ctx, id, permissions.MemoriesRead) == nil
		}
	}
	if targetType == plays.TargetStack {
		return func(ctx context.Context) bool {
			_, err := a.deploy.GetStack(ctx, id)
			return passes(ctx, err)
		}
	}
	return readsTicket(a, id)
}

// playFrame reaches whoever can see the play (plays:read on it).
var playFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Play        struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id"`
	} `json:"play"`
}) bool {
	id, workspaceID := p.ID+p.Play.ID, p.WorkspaceID+p.Play.WorkspaceID
	if workspaceID == "" {
		return false
	}
	return a.access.HasPermission(ctx, actorID(ctx), workspaceID, permissions.PlaysRead, "play", id)
})

// autoPlayFrame reaches whoever reads the workspace's auto plays and can see the auto play's play; the workspace and
// play are top level on a delete, nested otherwise, and a limits frame names no play.
var autoPlayFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	WorkspaceID string `json:"workspace_id"`
	PlayID      string `json:"play_id"`
	AutoPlay    struct {
		WorkspaceID string `json:"workspace_id"`
		PlayID      string `json:"play_id"`
	} `json:"auto_play"`
}) bool {
	workspaceID, playID := p.WorkspaceID+p.AutoPlay.WorkspaceID, p.PlayID+p.AutoPlay.PlayID
	if workspaceID == "" || a.access.Require(ctx, workspaceID, permissions.AutoplaysRead) != nil {
		return false
	}
	return playID == "" || a.access.HasPermission(ctx, actorID(ctx), workspaceID, permissions.PlaysRead, "play", playID)
})

// stackPayload is what decides who reads a stack.
type stackPayload struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	DerivedFrom string `json:"derived_from"`
	Machine     string `json:"machine"`
}

// requireStackRead checks the caller reads the stack: through its rules, a branch deployment's base stack's; an instance
// stack's readers see its machine and read dns (ADR 0151).
func requireStackRead(ctx context.Context, gate *access.Service, p stackPayload) error {
	if p.ProjectID != "" {
		return gate.RequireStack(ctx, p.ProjectID, cmp.Or(p.DerivedFrom, p.ID), permissions.StacksRead)
	}
	if err := gate.RequireAnywhere(ctx, permissions.StacksRead); err != nil {
		return err
	}
	if err := gate.RequireAnywhere(ctx, permissions.DNSRead); err != nil {
		return err
	}
	return gate.RequireMachineOfStack(ctx, p.Machine, permissions.MachinesSee)
}

var stackFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	Stack stackPayload `json:"stack"`
}) bool {
	return passes(ctx, requireStackRead(ctx, a.access, p.Stack))
})

// stackReaders asks requireStackRead for everyone who might pass it, before a delete takes the stack's rules with it: the
// members of its project's workspace, or every account for an instance stack.
func stackReaders(gate *access.Service, store *storage.Store) func(context.Context, deploy.Stack) ([]string, error) {
	return func(ctx context.Context, stack deploy.Stack) ([]string, error) {
		candidates, err := stackCandidates(ctx, store, stack.ProjectID)
		if err != nil {
			return nil, err
		}
		payload := stackPayload{ID: stack.ID, ProjectID: stack.ProjectID, DerivedFrom: stack.DerivedFrom, Machine: stack.Machine}
		return whoPasses(ctx, gate, candidates, stack.ID, func(ctx context.Context) error { return requireStackRead(ctx, gate, payload) })
	}
}

// projectReaders is stackReaders for a project: the members of its workspace who may open it.
func projectReaders(gate *access.Service, store *storage.Store) func(context.Context, workspace.Project) ([]string, error) {
	return func(ctx context.Context, p workspace.Project) ([]string, error) {
		candidates, err := workspaceMembersStore{members: store.WorkspaceMembers}.ListMemberUserIDs(ctx, p.WorkspaceID)
		if err != nil {
			return nil, err
		}
		return whoPasses(ctx, gate, candidates, p.ID, func(ctx context.Context) error { return gate.RequireProject(ctx, p.ID, permissions.Member) })
	}
}

// whoPasses is the candidates check lets through, each asked as themselves, before the thing called id is deleted. A read
// that fails fails the delete, which can be tried again: whoever it left out would never hear of it.
func whoPasses(ctx context.Context, gate *access.Service, candidates []string, id string, check func(context.Context) error) ([]string, error) {
	ctx, unread := permissions.WithUnread(access.WithMemo(ctx, gate.NewMemo()))
	readers := []string{}
	for _, userID := range candidates {
		if passes(ctx, check(identity.WithActor(ctx, identity.Actor{ID: userID}))) {
			readers = append(readers, userID)
		}
		if err := unread(); err != nil {
			return nil, fmt.Errorf("read whether %s could see %s: %w", userID, id, err)
		}
	}
	return readers, nil
}

func stackCandidates(ctx context.Context, store *storage.Store, projectID string) ([]string, error) {
	if projectID != "" {
		p, err := store.Projects.Get(ctx, projectID)
		if err != nil {
			return nil, fmt.Errorf("get project %s: %w", projectID, err)
		}
		return workspaceMembersStore{members: store.WorkspaceMembers}.ListMemberUserIDs(ctx, p.WorkspaceID)
	}
	users, err := store.Users.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	out := make([]string, len(users))
	for i, u := range users {
		out[i] = u.ID
	}
	return out, nil
}

// outageFrame reaches whoever reads the stack an outage, an error-rate or degraded episode or a changed secret is on, through the same read the stack's own fetch runs.
var outageFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	StackID string `json:"stack_id"`
}) bool {
	_, err := a.deploy.GetStack(ctx, p.StackID)
	return passes(ctx, err)
})

// intakeFormFrame reaches whoever reads the project's tickets, as the form's settings do.
var intakeFormFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.TicketsRead) == nil
})

// mailAddressFrame reaches whoever may read the project's mail address, which takes projects:write.
var mailAddressFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.ProjectsWrite) == nil
})

// statusPageFrame reaches whoever reads the project's stacks, as the page's settings do.
var statusPageFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.StacksRead) == nil
})

// campaignFrame reaches whoever reads the project's stacks, as its campaigns and its on-call rotation do.
var campaignFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.StacksRead) == nil
})

// feedbackBoardFrame reaches whoever reads the project's tickets, as the board's requests do.
var feedbackBoardFrame = perPerson(func(ctx context.Context, a liveAudience, p projectPayload) bool {
	return p.ProjectID != "" && a.access.RequireProject(ctx, p.ProjectID, permissions.TicketsRead) == nil
})

// statsFrame reaches whoever reads one of the machine's stacks it names, checked through the stack's own read and
// stopping at the first, so one frame a machine a minute costs about one read per person.
var statsFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	StackIDs []string `json:"stack_ids"`
}) bool {
	return slices.ContainsFunc(p.StackIDs, func(id string) bool {
		_, err := a.deploy.GetStack(ctx, id)
		return passes(ctx, err)
	})
})

// errorGroupFrame reaches whoever reads the stack's errors, which takes stacks:logs as its container logs do.
var errorGroupFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	StackID string `json:"stack_id"`
}) bool {
	_, err := a.deploy.StackFor(ctx, p.StackID, permissions.StacksLogs)
	return passes(ctx, err)
})

// errorRegressedFrame also takes deploys:read, since it names the deploy the group came back under.
var errorRegressedFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	StackID string `json:"stack_id"`
}) bool {
	for _, action := range []permissions.Action{permissions.StacksLogs, permissions.DeploysRead} {
		if _, err := a.deploy.StackFor(ctx, p.StackID, action); !passes(ctx, err) {
			return false
		}
	}
	return true
})

var deployFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	ID string `json:"id"`
}) bool {
	_, err := a.deploy.Get(ctx, p.ID)
	return passes(ctx, err)
})

// sweepFrame reaches whoever can see the sweep's play, as its digest does.
var sweepFrame = perPerson(func(ctx context.Context, a liveAudience, p struct {
	Sweep struct {
		PlayID      string `json:"play_id"`
		WorkspaceID string `json:"workspace_id"`
	} `json:"sweep"`
}) bool {
	return p.Sweep.WorkspaceID != "" && a.access.HasPermission(ctx, actorID(ctx), p.Sweep.WorkspaceID, permissions.PlaysRead, "play", p.Sweep.PlayID)
})
