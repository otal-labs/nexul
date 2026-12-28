package deploy

import (
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// Topics the deploy domain publishes onto the bus; shapes mirror the runner's contracts (ADR 0017).
// Topic strings keep their original "service.*" names so existing bus consumers keep matching.
const (
	TopicDeployRequested       = "deploy.requested"
	TopicDeployCancelRequested = "deploy.cancel_requested"
	TopicDeployStatusChanged   = "deploy.status_changed"
	TopicDeployRetried         = "deploy.retried"
	// TopicDeployUpdated fires from the same transaction as the write it announces, so a reader who refetches
	// on it never sees the record from before the change; the first one is the deploy being made.
	TopicDeployUpdated = "deploy.updated"
	TopicStackCreated  = "service.created"
	TopicStackUpdated  = "service.updated"
	TopicStackDeleted  = "service.deleted"
	// TopicSecretsChanged is a stack's secrets changing in the secrets manager since its last deploy, found by its runner's secret check.
	TopicSecretsChanged = "service.secrets_changed"
	// TopicServiceStatusChanged is a service somebody stopped by hand, or started again after that; no outage opens.
	TopicServiceStatusChanged = "service.status_changed"
	// TopicContainerStopped opens an outage; a restart loop raises it once, at its first crash.
	TopicContainerStopped = "service.container_stopped"
	// TopicContainerRecovered closes an outage once the container has stayed running.
	TopicContainerRecovered = "service.container_recovered"
	// TopicDegradedStarted opens a degraded episode: a container has been unhealthy for two minutes. TopicDegradedEnded closes it.
	TopicDegradedStarted = "service.degraded_started"
	TopicDegradedEnded   = "service.degraded_ended"
	// TopicErrorRateCrossed opens an error-rate episode: the stack's share of 5xx answers went over its rule.
	TopicErrorRateCrossed = "stack.error_rate_crossed"
	// TopicErrorRateRecovered closes it once every minute of a window has stayed under the limit.
	TopicErrorRateRecovered = "stack.error_rate_recovered"
	// TopicCheckFailed opens a check's episode: its probes failed FailuresToOpen times in a row, or a heartbeat was missed.
	TopicCheckFailed = "stack.check_failed"
	// TopicCheckRecovered closes it once probes passed SuccessesToClose times in a row, or a heartbeat pinged again.
	TopicCheckRecovered = "stack.check_recovered"
	// TopicCertificateExpiring is a check's certificate coming within 21 days of expiry, and again within 7.
	TopicCertificateExpiring = "stack.check_certificate_expiring"
	// TopicCheckSwitchedOff is an uptime check switching itself off because its hostname no longer routes to its stack.
	TopicCheckSwitchedOff = "stack.check_switched_off"
	// TopicCrashNoticesLost is a crash notice dropped because the channel or the bot the stack names can't take it any more.
	TopicCrashNoticesLost = "stack.crash_notices_lost"
	// TopicJobsChanged is a stack's jobs added, changed or removed, or a run of one starting; only open pages follow it.
	TopicJobsChanged = "stack.jobs_changed"
	// TopicJobSucceeded and TopicJobFailed are a run of a stack's job ending (ADR 0361).
	TopicJobSucceeded = "stack.job_succeeded"
	TopicJobFailed    = "stack.job_failed"
	// TopicDatabaseChanged is a database's backup setting, a dump or a restore standing otherwise; only open pages follow it.
	TopicDatabaseChanged = "stack.database_changed"
	// TopicDatabaseBackupFailed is a dump that was not made, or did not reach the bucket, sent once however many follow it, and
	// TopicDatabaseRestored a restore that ended, well or not (ADR 0505).
	TopicDatabaseBackupFailed = "stack.database_backup_failed"
	TopicDatabaseRestored     = "stack.database_restored"
	// TopicStackSlept is an idle branch copy going to sleep, TopicStackWoke one starting again, and TopicStackWakeFailed one
	// that could not be started when it was asked for (ADR 0420).
	TopicStackSlept      = "stack.slept"
	TopicStackWoke       = "stack.woke"
	TopicStackWakeFailed = "stack.wake_failed"
	// TopicScanCompleted is a scan of a stack's images ending, TopicFindingsChanged one starting or being asked for, or a finding
	// accepted or taken back, and TopicScansSwitched scanning turned on or off for the instance (ADR 0545).
	TopicScanCompleted   = "stack.scan_completed"
	TopicFindingsChanged = "stack.findings_changed"
	TopicScansSwitched   = "instance.image_scans_changed"
	// TopicChecksPaused is the episodes of unreachable uptime checks being held back because the server itself seems unable
	// to reach them (ADR 0360), and TopicChecksResumed the end of that.
	TopicChecksPaused  = "instance.checks_paused"
	TopicChecksResumed = "instance.checks_resumed"
	// TopicChecksChanged is a stack's checks added, changed or removed, or one's status flipping; only open pages follow it.
	TopicChecksChanged = "stack.checks_changed"
	// TopicWatchingChanged is a person turning their own notices for a stack on or off.
	TopicWatchingChanged = "stack.watching_changed"
	// TopicWaitingPushChanged is a push that began to wait on a stack, took an older one's place, or waits no longer.
	TopicWaitingPushChanged = "stack.waiting_push_changed"
	// TopicRunbooksChanged is a doc linked to or unlinked from a stack as a runbook, or a linked one archived, trashed,
	// restored, moved or renamed; only open pages follow it.
	TopicRunbooksChanged = "stack.runbooks_changed"
	// TopicOwnershipChanged is a stack's owner, owner rules or CODEOWNERS switch changing; only open pages follow it.
	TopicOwnershipChanged = "stack.ownership_changed"
	// TopicOnCallChanged is a project's on-call rotation turned on or off, or given another role.
	TopicOnCallChanged = "stack.on_call_changed"
	// TopicOnCallPaged is one page to whoever is on call, for the services of a stack that are down (ADR 0390).
	TopicOnCallPaged = "stack.on_call_paged"
	// TopicOnCallOver tells who was paged that every service of the stack that paged them is back.
	TopicOnCallOver = "stack.on_call_over"
	// TopicOnCallAssigned tells people a role put them on call, once when it goes on call and once when they are given it.
	TopicOnCallAssigned = "stack.on_call_assigned"
	// TopicOnCallHandover is a week one person on call asks another to take, and what came of it (ADR 0579).
	TopicOnCallHandover = "stack.on_call_handover"
	// TopicOnCallEmpty tells whoever set a rotation that nobody is on it any more, once until somebody is again.
	TopicOnCallEmpty = "stack.on_call_empty"
	// TopicEpisodeAcknowledged and TopicEpisodeUnacknowledged are a person taking up an open episode, or letting it go.
	TopicEpisodeAcknowledged   = "stack.episode_acknowledged"
	TopicEpisodeUnacknowledged = "stack.episode_unacknowledged"
	// TopicRuleFailing is a stack starting to fail a scorecard rule it passed at its last look.
	TopicRuleFailing = "stack.rule_failing"
	// TopicCampaignChanged is a project's campaign for a scorecard rule switched on or off, or given another play.
	TopicCampaignChanged = "stack.campaign_changed"
	// TopicStatusPageChanged is a project's status page saved, switched on or off, or an incident's summary changed.
	TopicStatusPageChanged = "stack.status_page_changed"
	// TopicEpisodeRetrospective is a resolved episode's retrospective written into a doc; only open pages follow it.
	TopicEpisodeRetrospective = "stack.episode_retrospective_written"
	// TopicDeployLog is consumed, not published: the runner domain streams output batches on it.
	TopicDeployLog = "deploy.log"
)

// Topics returns every topic the deploy domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicDeployRequested, Payload: DeployRequestedEvent{}},
		{Name: TopicDeployCancelRequested, Payload: DeployCancelRequestedEvent{}},
		{Name: TopicDeployRetried, Payload: DeployRetriedEvent{}},
		{Name: TopicDeployUpdated, Payload: DeployUpdatedEvent{}},
		{Name: TopicWatchingChanged, Payload: WatchingChangedEvent{}, Description: "A person turned their own notices for a stack on or off."},
		{Name: TopicStackCreated, Payload: StackEvent{}},
		{Name: TopicStackUpdated, Payload: StackEvent{}},
		{Name: TopicStackDeleted, Payload: StackDeletedEvent{}},
		{Name: TopicSecretsChanged, Payload: SecretsChangedEvent{}},
		{Name: TopicServiceStatusChanged, Payload: ServiceStatusChangedEvent{}},
		{Name: TopicContainerStopped, Payload: OutageEvent{}},
		{Name: TopicContainerRecovered, Payload: OutageEvent{}},
		{Name: TopicDegradedStarted, Payload: DegradedEvent{}, Description: "A container's Docker healthcheck has said unhealthy for two minutes while it runs, outside a deploy."},
		{Name: TopicDegradedEnded, Payload: DegradedEvent{}, Description: "That container is healthy again, or was stopped, crashed or was replaced."},
		{Name: TopicErrorRateCrossed, Payload: ErrorRateEvent{}},
		{Name: TopicErrorRateRecovered, Payload: ErrorRateEvent{}},
		{Name: TopicRunbooksChanged, Payload: RunbooksChangedEvent{}},
		{Name: TopicWaitingPushChanged, Payload: WaitingPushChangedEvent{}},
		{Name: TopicOwnershipChanged, Payload: OwnershipChangedEvent{}},
		{Name: TopicOnCallChanged, Payload: OnCallChangedEvent{}},
		{Name: TopicOnCallPaged, Payload: OnCallPagedEvent{}},
		{Name: TopicOnCallOver, Payload: OnCallOverEvent{}},
		{Name: TopicOnCallAssigned, Payload: OnCallAssignedEvent{}},
		{Name: TopicOnCallHandover, Payload: OnCallHandoverEvent{}},
		{Name: TopicOnCallEmpty, Payload: OnCallEmptyEvent{}},
		{Name: TopicEpisodeAcknowledged, Payload: EpisodeAckEvent{}},
		{Name: TopicEpisodeUnacknowledged, Payload: EpisodeAckEvent{}},
		{Name: TopicEpisodeRetrospective, Payload: EpisodeAckEvent{}},
		{Name: TopicCheckFailed, Payload: CheckEvent{}},
		{Name: TopicCheckRecovered, Payload: CheckEvent{}},
		{Name: TopicCertificateExpiring, Payload: CertificateEvent{}},
		{Name: TopicCheckSwitchedOff, Payload: CheckOffEvent{}},
		{Name: TopicCrashNoticesLost, Payload: CrashNoticesLostEvent{}, Description: "A stack's crash notice was dropped, because its channel or bot was deleted or the bot may no longer post there."},
		{Name: TopicChecksPaused, Payload: ChecksPauseEvent{}},
		{Name: TopicChecksResumed, Payload: ChecksPauseEvent{}},
		{Name: TopicChecksChanged, Payload: ChecksChangedEvent{}},
		{Name: TopicJobsChanged, Payload: JobsChangedEvent{}},
		{Name: TopicJobSucceeded, Payload: JobRunEvent{}},
		{Name: TopicJobFailed, Payload: JobRunEvent{}},
		{Name: TopicDatabaseChanged, Payload: DatabaseChangedEvent{}},
		{Name: TopicDatabaseBackupFailed, Payload: DatabaseBackupFailedEvent{}},
		{Name: TopicDatabaseRestored, Payload: DatabaseRestoredEvent{}},
		{Name: TopicStackSlept, Payload: StackSleepEvent{}},
		{Name: TopicStackWoke, Payload: StackSleepEvent{}},
		{Name: TopicStackWakeFailed, Payload: StackSleepEvent{}},
		{Name: TopicScanCompleted, Payload: ScanCompletedEvent{}, Description: "A scan of a stack's images for known vulnerabilities ended."},
		{Name: TopicFindingsChanged, Payload: FindingsChangedEvent{}, Description: "A stack's image scan started or was asked for, or one of its findings was accepted or taken back."},
		{Name: TopicScansSwitched, Payload: ScansSwitchedEvent{}, Description: "Scanning stacks' images for known vulnerabilities was turned on or off for the instance."},
		{Name: TopicStatsSampled, Payload: StatsSampledEvent{}},
		{Name: TopicStatusPageChanged, Payload: StatusPageChangedEvent{}},
		{Name: TopicRuleFailing, Payload: RuleFailingEvent{}},
		{Name: TopicCampaignChanged, Payload: CampaignChangedEvent{}},
	}
}

// WatchingChangedEvent is the stack.watching_changed payload.
type WatchingChangedEvent struct {
	UserID   string `json:"user_id" jsonschema:"The person whose notices these are."`
	StackID  string `json:"stack_id"`
	Watching bool   `json:"watching" jsonschema:"Whether they get the stack's notices now."`
}

// DeployUpdatedEvent is the deploy.updated payload: the record's status or its log changed.
type DeployUpdatedEvent struct {
	ID      string `json:"id"`
	Status  string `json:"status" enum:"pending,running,healthy,failed"`
	StackID string `json:"stack_id" jsonschema:"The deploying stack's id."`
	// CreatedAt lets a page that lists deploys from a moment on tell a deploy it will never show from a new one.
	CreatedAt time.Time `json:"created_at,omitzero" jsonschema:"When the deploy was asked for."`
}

// DatabaseChangedEvent is the stack.database_changed payload.
type DatabaseChangedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The stack the database is of."`
}

// DatabaseBackupFailedEvent is the stack.database_backup_failed payload; what the database itself said is left out of it.
type DatabaseBackupFailedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The stack the database is of."`
	StackName   string `json:"stack_name" jsonschema:"The stack's name."`
	DumpID      string `json:"dump_id" jsonschema:"The backup."`
	// OnlyOnMachine is a dump that was made and did not reach the bucket.
	OnlyOnMachine bool      `json:"only_on_machine" jsonschema:"True when the backup was made and is on the machine, and only its copy to the instance's bucket failed."`
	Error         string    `json:"error" jsonschema:"Why, in Nexul's words."`
	StartedAt     time.Time `json:"started_at" jsonschema:"When it started, or was due."`
}

// DatabaseRestoredEvent is the stack.database_restored payload.
type DatabaseRestoredEvent struct {
	WorkspaceID string    `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string    `json:"project_id" jsonschema:"The stack's project."`
	StackID     string    `json:"stack_id" jsonschema:"The stack the database is of."`
	StackName   string    `json:"stack_name" jsonschema:"The stack's name."`
	RestoreID   string    `json:"restore_id" jsonschema:"The restore."`
	Succeeded   bool      `json:"succeeded" jsonschema:"False when it failed; error then says what is left."`
	Error       string    `json:"error,omitempty" jsonschema:"Why it failed, in Nexul's words."`
	BackupAt    time.Time `json:"backup_at" jsonschema:"When the backup it put back was made."`
	StartedBy   string    `json:"started_by" jsonschema:"Who restored it."`
}

// The ways a scan ends.
const (
	ScanSucceeded = "succeeded"
	ScanFailed    = "failed"
)

// ScanCompletedEvent is the stack.scan_completed payload. It names vulnerabilities by their public ids and never a package: an
// image a stranger made names those.
type ScanCompletedEvent struct {
	WorkspaceID    string   `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID      string   `json:"project_id" jsonschema:"The stack's project."`
	StackID        string   `json:"stack_id" jsonschema:"The stack whose images were scanned."`
	StackName      string   `json:"stack_name" jsonschema:"The stack's name."`
	Status         string   `json:"status" enum:"succeeded,failed" jsonschema:"Failed when no image could be scanned; the findings from before then stay."`
	Error          string   `json:"error,omitempty" jsonschema:"One of two fixed sentences on why it failed; never the scanner's own words."`
	Open           int      `json:"open" jsonschema:"The findings nobody accepted."`
	Critical       int      `json:"critical" jsonschema:"Those of them that are critical."`
	Fixable        int      `json:"fixable" jsonschema:"Those of them a newer version fixes."`
	NewCritical    int      `json:"new_critical" jsonschema:"The critical findings with a fix that no earlier scan told of; each is counted in one scan only."`
	NewCriticalIDs []string `json:"new_critical_ids" jsonschema:"Up to five of their ids, such as CVE-2026-0001."`
}

// FindingsChangedEvent is the stack.findings_changed payload.
type FindingsChangedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The stack whose findings changed."`
}

// ScansSwitchedEvent is the instance.image_scans_changed payload.
type ScansSwitchedEvent struct {
	Enabled   bool   `json:"enabled" jsonschema:"Whether images are scanned now."`
	ChangedBy string `json:"changed_by" jsonschema:"The account that switched it."`
}

// StackSleepEvent is the stack.slept, stack.woke and stack.wake_failed payload.
type StackSleepEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The branch copy."`
	StackName   string `json:"stack_name" jsonschema:"The copy's name."`
	BaseStackID string `json:"base_stack_id" jsonschema:"The stack it is a copy of."`
	Branch      string `json:"branch" jsonschema:"The branch it was deployed for."`
	Error       string `json:"error,omitempty" jsonschema:"Why it could not be woken; only with stack.wake_failed."`
}

// DeployRetriedEvent is the deploy.retried payload: a failed deploy was started again as a new one.
type DeployRetriedEvent struct {
	ID      string `json:"id" jsonschema:"The new deploy's id."`
	RetryOf string `json:"retry_of" jsonschema:"The failed deploy that was retried."`
	StackID string `json:"stack_id" jsonschema:"The deploying stack's id."`
	Ref     string `json:"ref,omitempty" jsonschema:"The commit the new deploy builds, else the ref it was asked for; empty for an image redeploy."`
	Image   string `json:"image,omitempty" jsonschema:"The image the new deploy redeploys; empty for a build."`
}

// DeployCancelRequestedEvent asks the runner to stop a queued or running job.
type DeployCancelRequestedEvent struct {
	ID string `json:"id"`
}

// DeployRequestedEvent is resolved from the stack; the runner ignores fields it doesn't need (ADR 0017).
// Wire field names are unchanged from the ServiceDef era: the runner protocol (internal/runner) decodes this
// independently and is out of this ticket's scope, so the JSON tags stay put even where the Go field renamed.
type DeployRequestedEvent struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind" enum:"build,deploy"`
	Service  string            `json:"service,omitempty"`
	Target   string            `json:"target,omitempty"`
	Image    string            `json:"image,omitempty"`
	Env      map[string]string `json:"env,omitempty" jsonschema:"Deploy environment keys; values are always empty strings. The deploy domain redacts them before publish, so every consumer of this event, not just webhook delivery, only ever sees keys."`
	Strategy string            `json:"strategy,omitempty"`
	Repo     string            `json:"repo,omitempty"`
	Ref      string            `json:"ref,omitempty"`
	// ComposePath is the stack's compose file, relative to the checkout.
	ComposePath string `json:"compose_path,omitempty"`
	// ComposeFile is a template stack's whole compose file, which the runner writes and ups with no checkout.
	ComposeFile string `json:"compose_file,omitempty" jsonschema:"The compose file of a stack made from a service template, deployed with no repository; its values stay in env."`
	// NewVolumes and StackID go with ComposeFile until the stack has come up on its machine: a volume of that name is not its own.
	NewVolumes []string `json:"new_volumes,omitempty" jsonschema:"The Docker volumes a stack made from a service template makes on this machine for the first time; the runner refuses the deploy when another stack left one of that name."`
	StackID    string   `json:"stack_id,omitempty" jsonschema:"The deploying stack's id, sent with new_volumes and with every build."`
	// KeepImages and ReuseImage name deploys: a built image is tagged with the id of the deploy that built it.
	KeepImages []string `json:"keep_images,omitempty" jsonschema:"The deploys whose built images the runner keeps whatever their age, since a rollback would go back to them."`
	ReuseImage string   `json:"reuse_image,omitempty" jsonschema:"The deploy a rollback goes back to, whose built image is started if the machine still has it and built again if not."`
	// BuildOn is the machine that builds the images, when that is not Target; the runner on Target asks for them.
	BuildOn string   `json:"build_on,omitempty" jsonschema:"The machine that builds the images, when that is not the one the stack runs on."`
	Network string   `json:"network,omitempty"`
	Ports   []string `json:"ports,omitempty"`
	Mounts  []string `json:"mounts,omitempty"`
	Command []string `json:"command,omitempty"`
	// Dockerfile is the repo-relative file a run-strategy build builds from the cloned checkout.
	Dockerfile string `json:"dockerfile,omitempty"`
	// Railpack builds the checkout when it has no Dockerfile.
	Railpack *RailpackBuild `json:"railpack,omitempty" jsonschema:"How a stack with no Dockerfile is built; absent for any other."`
	// StackSlug names the compose project / run container and the checkout under StackRoot.
	StackSlug string `json:"stack_slug,omitempty"`
	// StackRoot is the machine-wide checkout root; the runner handler replaces it with the machine's own setting at dispatch.
	StackRoot string `json:"stack_root,omitempty"`
	// GatewayContainer/JoinNetworks make this deploy's last step "docker network connect" the gateway serving
	// this stack onto JoinNetworks, so a compose stack that recreates its network on every deploy stays
	// reachable; empty GatewayContainer skips the step entirely.
	GatewayContainer string   `json:"gateway_container,omitempty"`
	JoinNetworks     []string `json:"join_networks,omitempty"`
	SwapServices     []string `json:"swap_services,omitempty" jsonschema:"The services a gateway routes to, which the runner swaps with no downtime when each can run twice and has a healthcheck."`
	// OwnContainers is never nil from a server that knows it, which tells its request from an older one's (ADR 0603).
	OwnContainers []string  `json:"own_containers,omitzero" jsonschema:"The containers on the target machine that are the stack's own by Nexul's records, its slug among them once it has been up there. The runner replaces no other that does not show it is the stack's; without the field it replaces whatever has the stack's name."`
	TriggeredBy   string    `json:"triggered_by,omitempty" jsonschema:"Who started the deploy; empty when nobody did."`
	RequestedAt   time.Time `json:"requested_at,omitzero" jsonschema:"When the deploy was created; absent on a deploy requested before this field existed."`
	// SecretManagers names each manager whose references the stack's env holds, so only a runner ready for each takes the deploy.
	SecretManagers []string `json:"secret_managers,omitempty" jsonschema:"The secrets managers, named by the scheme of their references, that the deploy's environment holds references to; only a runner ready for each takes the deploy."`
}

// DeployStatusChangedEvent is the deploy.status_changed payload: a deploy's terminal state, reported by the runner.
type DeployStatusChangedEvent struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
	Address string `json:"address,omitempty"`
	// Commit is the commit the runner checked out; empty when the deploy failed before the checkout finished.
	Commit string `json:"commit,omitempty"`
	// BuiltWith is what built a stack set to build without a Dockerfile.
	BuiltWith string `json:"built_with,omitempty"`
	// Services is the observation report: one entry per container
	// the stack started, reconciled into the services table by HandleStatusChanged.
	Services []ObservedService `json:"services,omitempty"`
	// ServicesPartial is that Services leaves out a container the runner could not read. Runners older than it never say so,
	// and their reports are taken as whole.
	ServicesPartial bool `json:"services_partial,omitempty"`
	// OldServes is that a failed deploy never took the old version down, which goes on running; unsaid by an older runner.
	OldServes bool `json:"old_serves,omitempty"`
}

// DeployLogEvent mirrors the runner's deploy.log payload independently (ADR 0017): a batch of newline-joined
// output lines from one phase, stamped in unix milliseconds when the runner flushed it.
type DeployLogEvent struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
	Log   string `json:"log"`
	TS    int64  `json:"ts"`
}

// lines splits the batch into rows; the trailing newline every streamed line carries never becomes an empty row.
func (e DeployLogEvent) lines() []LogLine {
	text := strings.TrimSuffix(e.Log, "\n")
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	out := make([]LogLine, 0, len(parts))
	for _, p := range parts {
		out = append(out, LogLine{TS: e.TS, Phase: e.Phase, Text: p})
	}
	return out
}

// ObservedService is one container in a deploy_result's observation report; mirrors runner.Service
// independently (ADR 0017: deploy never imports runner).
type ObservedService struct {
	Name          string    `json:"name"`
	ContainerName string    `json:"container_name"`
	Image         string    `json:"image,omitempty"`
	Status        string    `json:"status"`
	Networks      []Network `json:"networks,omitempty"`
	Ports         []string  `json:"ports,omitempty"`
	Healthcheck   *bool     `json:"healthcheck,omitempty" jsonschema:"Whether the container has a healthcheck; absent from a runner too old to say."`
	Done          bool      `json:"done,omitempty" jsonschema:"True for a job that finished: it exited 0 and Docker restarts it only when it fails."`
}

// StackEvent is the shared stack.created/stack.updated payload (still published on the "service.*" topics).
// Services is only populated on creation, so topology can anchor one node per pending container without a
// second round trip.
type StackEvent struct {
	Stack    Stack       `json:"stack"`
	Services []Container `json:"services,omitempty"`
}

// newStackEvent builds the payload with the env and rule override values emptied: a bus event is no place for a secret.
func newStackEvent(stack Stack, services []Container) StackEvent {
	return StackEvent{Stack: stack.withoutEnvValues(), Services: services}
}

// StackDeletedEvent is the stack.deleted payload; consumers drop their own state keyed on the stack id.
// ServiceIDs carries the stack's container ids at the moment of deletion, since the rows themselves are
// already gone by the time a subscriber (e.g. topology, dropping their nodes) sees this event.
// Renamed from ServiceDeletedEvent.
type StackDeletedEvent struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ServiceIDs []string `json:"service_ids,omitempty"`
	// ProjectID is empty for an instance stack, which belongs to no workspace.
	ProjectID string `json:"project_id,omitempty"`
	// Machine, Slug, Strategy and Managed say what the machine's runner removes: a managed stack's compose project or
	// run container. An unmanaged stack's containers were started by someone else and are left running.
	Machine  string   `json:"machine,omitempty"`
	Slug     string   `json:"slug,omitempty"`
	Strategy Strategy `json:"strategy,omitempty" enum:"compose,run"`
	Managed  bool     `json:"managed,omitempty"`
	// OwnContainers is what DeployRequestedEvent.OwnContainers is, for the teardown.
	OwnContainers []string `json:"own_containers,omitzero" jsonschema:"The containers on the machine that were the stack's own by Nexul's records. The runner removes no other that does not show it was the stack's."`
}

// SecretsChangedEvent is the service.secrets_changed payload: the stack's runner found secrets that changed in the
// secrets manager since the stack's last deploy. It names variables only, never a value or a reference.
type SecretsChangedEvent struct {
	ProjectID string   `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	StackID   string   `json:"stack_id" jsonschema:"The stack whose secrets changed."`
	StackName string   `json:"stack_name" jsonschema:"The stack's name."`
	Variables []string `json:"variables" jsonschema:"The names of every variable of the stack whose secret changed since its last deploy, sorted; a redeploy picks the new values up and clears them."`
}

// ServiceStatusChangedEvent is the service.status_changed payload.
type ServiceStatusChangedEvent struct {
	StackID   string `json:"stack_id" jsonschema:"The stack the service belongs to."`
	ServiceID string `json:"service_id" jsonschema:"The service's id."`
	Service   string `json:"service" jsonschema:"The service's name in the stack."`
	Stopped   bool   `json:"stopped" jsonschema:"True when somebody stopped its container on the machine; false when it was started again."`
}

// WaitingPushChangedEvent is the stack.waiting_push_changed payload: which stack to read again, never the commit, since
// deploys have a permission of their own.
type WaitingPushChangedEvent struct {
	StackID   string `json:"stack_id" jsonschema:"The stack whose waiting push changed; its deploys say which commit waits now, if any."`
	ProjectID string `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
}

// RunbooksChangedEvent is the stack.runbooks_changed payload: which stack to read again, never which doc, since a doc
// may be closed to some who read the stack.
type RunbooksChangedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The stack's project."`
	StackID   string `json:"stack_id" jsonschema:"The stack whose runbooks changed; stack_get lists the ones you can open."`
}

// OwnershipChangedEvent is the stack.ownership_changed payload: which stack to read again.
type OwnershipChangedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The stack's project."`
	StackID   string `json:"stack_id" jsonschema:"The stack whose ownership changed; stack_get reads it."`
}

// OnCallChangedEvent is the stack.on_call_changed payload.
type OnCallChangedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The rotation's project; project_get reads it."`
	RoleID    string `json:"role_id" jsonschema:"The workspace role on call now; empty when the rotation was turned off."`
	ActorID   string `json:"actor_id" jsonschema:"Who changed it."`
}

// OnCallPagedEvent is the stack.on_call_paged payload.
type OnCallPagedEvent struct {
	WorkspaceID string   `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string   `json:"project_id" jsonschema:"The stack's project."`
	StackID     string   `json:"stack_id" jsonschema:"The stack whose services are down."`
	StackName   string   `json:"stack_name" jsonschema:"The stack's name."`
	UserID      string   `json:"user_id" jsonschema:"Who was paged: the person whose week it is."`
	Services    []string `json:"services" jsonschema:"The services that are down and that nobody has acknowledged."`
	Reason      string   `json:"reason,omitempty" jsonschema:"How the service died, such as exit 137, when one is down."`
	Page        int      `json:"page" jsonschema:"1 for the first page; it goes again every 5 minutes, and a service that crashes again within half an hour goes on counting."`
	Last        bool     `json:"last" jsonschema:"True when no more follow: an outage pages for an hour at most."`
}

// OnCallOverEvent is the stack.on_call_over payload.
type OnCallOverEvent struct {
	WorkspaceID string    `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string    `json:"project_id" jsonschema:"The stack's project."`
	StackID     string    `json:"stack_id" jsonschema:"The stack that is back."`
	StackName   string    `json:"stack_name" jsonschema:"The stack's name."`
	UserID      string    `json:"user_id" jsonschema:"Who was paged last."`
	Service     string    `json:"service" jsonschema:"The service that came back last."`
	Removed     bool      `json:"removed,omitempty" jsonschema:"True when a deploy took that service out of the stack instead."`
	Finished    bool      `json:"finished,omitempty" jsonschema:"True when it was a job that then ran to its end instead."`
	Since       time.Time `json:"since" jsonschema:"Since when something on the stack that paged was down without a break; everyone paged since hears it is over."`
}

// OnCallAssignedEvent is the stack.on_call_assigned payload.
type OnCallAssignedEvent struct {
	WorkspaceID string            `json:"workspace_id" jsonschema:"The workspace of the rotation's project."`
	ProjectID   string            `json:"project_id" jsonschema:"The rotation's project."`
	Role        string            `json:"role" jsonschema:"The role on call."`
	ActorID     string            `json:"actor_id" jsonschema:"Who put the role on call, or gave it to the person."`
	People      []OnCallFirstWeek `json:"people" jsonschema:"Each person now on call."`
}

// OnCallEmptyEvent is the stack.on_call_empty payload: a crash in the project pages nobody until somebody is on call again.
type OnCallEmptyEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the rotation's project."`
	ProjectID   string `json:"project_id" jsonschema:"The rotation's project."`
	Role        string `json:"role" jsonschema:"The role on call, which nobody holds who can open the project's stacks; empty when it was deleted."`
	SetBy       string `json:"set_by" jsonschema:"Who put the role on call."`
}

// OnCallHandoverEvent is the stack.on_call_handover payload.
type OnCallHandoverEvent struct {
	WorkspaceID string    `json:"workspace_id" jsonschema:"The workspace of the rotation's project."`
	ProjectID   string    `json:"project_id" jsonschema:"The rotation's project; project_get reads who has each week."`
	What        string    `json:"what" enum:"asked,accepted,refused,withdrawn,unanswered,void,returned" jsonschema:"asked, and then accepted, refused, withdrawn or unanswered; void when a change in who holds the role ended the request; returned when the person who had accepted is off the rotation and the week goes back to the usual turn."`
	FromID      string    `json:"from_id" jsonschema:"Who asked. For returned, who had taken the week."`
	ToID        string    `json:"to_id" jsonschema:"Who was asked. For returned, who had given the week away."`
	HeldBy      string    `json:"held_by,omitempty" jsonschema:"Who has the week now, when it changed hands."`
	SetBy       string    `json:"set_by,omitempty" jsonschema:"Who put the role on call, when the week changed hands."`
	StartsAt    time.Time `json:"starts_at" jsonschema:"When the week starts."`
	EndsAt      time.Time `json:"ends_at" jsonschema:"When the week ends."`
}

// OnCallFirstWeek is a person on call and the start of the first week that is theirs, this one's when they have it now.
type OnCallFirstWeek struct {
	UserID   string    `json:"user_id"`
	StartsAt time.Time `json:"starts_at"`
}

// RuleFailingEvent is the stack.rule_failing payload. The instance's backups rule is never one: it covers every stack.
type RuleFailingEvent struct {
	WorkspaceID string        `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string        `json:"project_id" jsonschema:"The stack's project."`
	StackID     string        `json:"stack_id" jsonschema:"The stack that started failing the rule."`
	StackName   string        `json:"stack_name" jsonschema:"The stack's name."`
	Rule        ScorecardRule `json:"rule" enum:"owner,runbook,health_check,crash_tickets,error_rate,status_page" jsonschema:"The rule it passed before and fails now."`
}

// CampaignChangedEvent is the stack.campaign_changed payload.
type CampaignChangedEvent struct {
	ProjectID string        `json:"project_id" jsonschema:"The campaign's project."`
	Rule      ScorecardRule `json:"rule" enum:"owner,runbook,health_check,crash_tickets,error_rate,status_page" jsonschema:"The scorecard rule it files tickets for."`
	Enabled   bool          `json:"enabled" jsonschema:"Whether it files tickets now."`
	ActorID   string        `json:"actor_id" jsonschema:"Who changed it."`
}

// EpisodeAckEvent is the stack.episode_acknowledged, stack.episode_unacknowledged and
// stack.episode_retrospective_written payload; never the retrospective's doc, which may be closed to some stack readers.
type EpisodeAckEvent struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	StackID   string `json:"stack_id" jsonschema:"The stack the episode is on."`
	EpisodeID string `json:"episode_id" jsonschema:"The outage or error-rate episode; stack_get with episode reads it."`
	ActorID   string `json:"actor_id" jsonschema:"The person who acknowledged it, withdrew the acknowledgement or wrote its retrospective."`
}

// PushTrigger mirrors gitprovider's PushEvent wire shape so deploy never imports gitprovider (ADR 0017).
type PushTrigger struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	SHA    string `json:"sha"`
	// Before is the branch's head before the push.
	Before string `json:"before"`

	// at is when the bus published the event, zero when nobody said. A retry keeps it; a replay from the failed events gets a
	// new one, so that deploys again.
	at time.Time
}

// BranchDeletedTrigger mirrors gitprovider's BranchDeletedEvent wire shape (ADR 0017).
type BranchDeletedTrigger struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// toEvent builds the deploy.requested payload; a Ref deploy (kind build) also carries the repo/ref.
// gatewayContainer/joinNetworks are resolved by the caller (a dns seam), since deploy never imports dns (ADR 0017).
func (r DeployRequest) toEvent(d *Deploy, stack *Stack, gatewayContainer string, joinNetworks []string) DeployRequestedEvent {
	kind := "deploy"
	if r.Ref != "" {
		kind = "build"
	}
	ev := DeployRequestedEvent{
		ID:      d.ID,
		Kind:    kind,
		Service: stack.Name,
		Target:  stack.Machine,
		Image:   r.Image,
		// Names only: deploy.requested goes over the bus, no safe place for a secret.
		Env:              blankValues(stack.Env),
		Strategy:         string(stack.Strategy),
		Ref:              r.Ref,
		ComposePath:      stack.ComposePath,
		Network:          stack.DockerNetwork,
		Ports:            stack.Ports,
		Mounts:           stack.Mounts,
		Command:          stack.Command,
		StackSlug:        stack.Slug,
		StackRoot:        defaultStackRoot,
		GatewayContainer: gatewayContainer,
		JoinNetworks:     joinNetworks,
		TriggeredBy:      d.TriggeredBy,
		RequestedAt:      d.CreatedAt,
		SecretManagers:   secretref.Schemes(stack.Env),
	}
	if stack.ComposeFile != "" {
		ev.ComposeFile = composeFor(stack.ComposeFile, stack.Env)
	}
	if bs := stack.BuildSource; bs != nil {
		ev.Repo = bs.RepoOwner + "/" + bs.RepoName
		ev.Dockerfile, ev.Railpack = bs.Dockerfile, bs.Railpack
		if kind == string(KindBuild) {
			ev.BuildOn, ev.StackID, ev.ReuseImage = stack.BuildMachine, stack.ID, r.reuseImage
		}
	}
	return ev
}
