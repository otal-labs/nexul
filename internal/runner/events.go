package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// Topics the runner domain publishes onto the bus; deploy.requested is the inverse, consumed not published.
const (
	TopicRunnerConnected    = "runner.connected"
	TopicRunnerDisconnected = "runner.disconnected"
	TopicRunnerHeartbeat    = "runner.heartbeat"
	// TopicPersonalChanged is ephemeral: a personal runner enrolling, connecting, reconnecting, disconnecting or removed, in place of
	// runner.connected and runner.disconnected, which everyone who sees the runner's machine hears (ADR 0146).
	TopicPersonalChanged = "runner.personal_changed"
	// TopicFactsReported is ephemeral and never bridged to a socket: a personal runner's report, for pairing.
	TopicFactsReported  = "runner.facts_reported"
	TopicMachineDeleted = "machine.deleted"
	// TopicMachineUpdated is a machine renamed, given another stack root, or its disk alert or commands switched.
	TopicMachineUpdated = "machine.updated"
	// TopicEnrollmentsChanged is a code that enrolls a runner made or revoked; only open lists of waiting codes follow it.
	TopicEnrollmentsChanged    = "runner.enrollments_changed"
	TopicDeployRequested       = "deploy.requested"
	TopicDeployCancelRequested = "deploy.cancel_requested"
	// TopicStackDeleted is deploy's service.deleted, consumed here to remove a deleted managed stack's containers.
	TopicStackDeleted         = "service.deleted"
	TopicDeployBuildStarted   = "deploy.build_started"
	TopicDeployBuildProgress  = "deploy.build_progress"
	TopicDeployBuildCompleted = "deploy.build_completed"
	TopicDeployDeployProgress = "deploy.deploy_progress"
	TopicDeployLog            = "deploy.log"
	TopicDeployStatusChanged  = "deploy.status_changed"
	// TopicInstanceUpgradeRequested is the Service -> Handler dispatch edge: mirrors
	// deploy.requested's own bus-topic handoff instead of a direct method call, so Run's existing Subscribe
	// loop is the one place inbound work reaches a connection, matching deploy's plumbing exactly.
	TopicInstanceUpgradeRequested = "instance.upgrade_requested"
	TopicInstanceUpgradeChanged   = "instance.upgrade_changed"
	// TopicContainerEvent and TopicContainerStates carry a machine runner's Docker events to the deploy domain. They are
	// an internal edge, not in Topics(): the published contract is the outage events deploy makes of them.
	TopicContainerEvent  = "runner.container_event"
	TopicContainerStates = "runner.container_states"
	// TopicRequestCounts carries a machine runner's proxy router counts to the deploy domain, which knows whose they are.
	TopicRequestCounts = "runner.request_counts"
	// TopicSecretsChanged carries a machine runner's secret check to the deploy domain, which knows whose stacks they are.
	TopicSecretsChanged = "runner.secrets_changed"
	// TopicShellJobChanged names a command on a machine's runner that was queued, started or ended; its output is never in it.
	TopicShellJobChanged = "runner.shell_job_changed"
)

// Topics returns every topic the runner domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicRunnerConnected, Payload: RunnerConnectedEvent{}},
		{Name: TopicRunnerDisconnected, Payload: RunnerDisconnectedEvent{}},
		{Name: TopicRunnerHeartbeat, Payload: RunnerHeartbeatEvent{}},
		{Name: TopicPersonalChanged, Payload: PersonalChangedEvent{}},
		{Name: TopicFactsReported, Payload: FactsReportedEvent{}},
		{Name: TopicMachineDeleted, Payload: MachineDeletedEvent{}},
		{Name: TopicMachineUpdated, Payload: MachineUpdatedEvent{}, Description: "A machine was renamed, given another stack root, or its disk alert or commands from Nexul were switched; read the machine for what it is now."},
		{Name: TopicEnrollmentsChanged, Payload: EnrollmentsChangedEvent{}, Description: "A one-time code that enrolls a runner was made or revoked. It never holds the code."},
		{Name: TopicDeployBuildStarted, Payload: BuildStartedEvent{}},
		{Name: TopicDeployBuildProgress, Payload: BuildProgressEvent{}},
		{Name: TopicDeployBuildCompleted, Payload: BuildCompletedEvent{}},
		{Name: TopicDeployDeployProgress, Payload: DeployProgressEvent{}},
		{Name: TopicDeployLog, Payload: DeployLogEvent{}},
		{Name: TopicDeployStatusChanged, Payload: DeployStatusChangedEvent{}},
		{Name: TopicInstanceUpgradeRequested, Payload: InstanceUpgradeRequestedEvent{}},
		{Name: TopicInstanceUpgradeChanged, Payload: Upgrade{}},
		{Name: TopicShellJobChanged, Payload: ShellJobChangedEvent{}},
		{Name: TopicMetricsSampled, Payload: MetricsSampledEvent{}},
		{Name: TopicThresholdCrossed, Payload: ThresholdEvent{}},
		{Name: TopicThresholdRecovered, Payload: ThresholdEvent{}},
	}
}

// ShellJobChangedEvent names a command on a machine's runner and its new status, for whoever holds Run commands on the
// machine; the command line and output are read from the record.
type ShellJobChangedEvent struct {
	JobID     string `json:"job_id" jsonschema:"The command's id."`
	RunnerID  string `json:"runner_id" jsonschema:"The runner it runs on."`
	MachineID string `json:"machine_id" jsonschema:"The machine that runner is on."`
	UserID    string `json:"user_id" jsonschema:"Who ran it."`
	Status    string `json:"status" enum:"queued,running,succeeded,failed,timed_out,cancelled,refused" jsonschema:"queued, running, or how it ended."`
}

// ContainerEvent is one die, oom or start a machine runner saw on its host, before anything knows whose container it is.
type ContainerEvent struct {
	Machine   string `json:"machine"`
	Container string `json:"container"`
	Project   string `json:"project,omitempty"`
	Service   string `json:"service,omitempty"`
	Action    string `json:"action"`
	ExitCode  int    `json:"exit_code,omitempty"`
	// Done is a die that ended a job: see Frame.Done.
	Done bool `json:"done,omitempty"`
	// At is when it happened, in seconds by the machine's clock.
	At int64 `json:"at,omitempty"`
}

// ContainerStatesEvent is a machine runner's report of the containers on its host.
type ContainerStatesEvent struct {
	Machine string           `json:"machine"`
	States  []ContainerState `json:"states"`
	// Step of Total are the frames of one whole report; both zero when States is not all the host has.
	Step  int `json:"step,omitempty"`
	Total int `json:"total,omitempty"`
}

// RequestCountsEvent is one read of a machine's proxy gateways: the requests each router served since the last one.
type RequestCountsEvent struct {
	Machine string        `json:"machine"`
	Counts  []RouterCount `json:"counts"`
	// Partial is that a proxy on the machine did not answer, so Counts leaves out what it served.
	Partial bool `json:"partial,omitempty"`
}

// SecretsChangedReport is one secret check's finding on a machine: its stacks, by slug, and the variable names that changed.
type SecretsChangedReport struct {
	Machine string         `json:"machine"`
	Changes []SecretChange `json:"changes"`
}

// Publisher is the narrow bus seam Service needs to announce upgrade state (ADR 0019); Handler's own Bus
// interface adds Subscribe, which use-cases never need.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// InstanceUpgradeRequestedEvent asks the handler to dispatch assign_upgrade to the connected instance runner.
type InstanceUpgradeRequestedEvent struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// RequestKind selects the assign frame a deploy.requested event becomes.
type RequestKind string

const (
	RequestBuild   RequestKind = "build"
	RequestDeploy  RequestKind = "deploy"
	RequestUpgrade RequestKind = "upgrade"
)

// RunnerConnectedEvent is published when a runner authenticates and connects.
type RunnerConnectedEvent struct {
	RunnerID   string         `json:"runner_id"`
	Name       string         `json:"name,omitempty"`
	EnrolledBy string         `json:"enrolled_by,omitempty" jsonschema:"Who made the install command the runner enrolled with; empty for one enrolled before it was kept, and for the instance runner."`
	MachineID  string         `json:"machine_id,omitempty" jsonschema:"The machine the runner belongs to; the frame reaches only people who see that machine."`
	Managers   []ManagerState `json:"managers" jsonschema:"The secrets managers the runner reported on this connect, each with its state; empty when it holds no token."`
}

// RunnerDisconnectedEvent is published when a runner disconnects or is dropped for a heartbeat timeout.
type RunnerDisconnectedEvent struct {
	RunnerID   string `json:"runner_id"`
	Reason     string `json:"reason,omitempty"`
	EnrolledBy string `json:"enrolled_by,omitempty" jsonschema:"Who made the install command the runner enrolled with; empty for one enrolled before it was kept, and for the instance runner."`
	MachineID  string `json:"machine_id,omitempty" jsonschema:"The machine the runner belongs to; the frame reaches only people who see that machine."`
}

// MachineUpdatedEvent is the machine.updated payload.
type MachineUpdatedEvent struct {
	MachineID string `json:"machine_id"`
}

func machineUpdated(id string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMachineUpdated, Payload: MachineUpdatedEvent{MachineID: id}}
}

// EnrollmentsChangedEvent is the runner.enrollments_changed payload: whose waiting codes changed.
type EnrollmentsChangedEvent struct {
	UserID     string `json:"user_id" jsonschema:"Who made the code, or whose computer it adds."`
	Machine    string `json:"machine,omitempty" jsonschema:"The machine the code's runner is to join, by name; empty when it names none."`
	ComputerID string `json:"computer_id,omitempty" jsonschema:"Set when the code adds a person's computer; only that person sees such a code."`
}

// enrollmentsChanged tells whoever sees e waiting. The server's own code has no maker and is listed to nobody.
func enrollmentsChanged(e *EnrollmentCode) []eventbus.OutboxEvent {
	userID := cmp.Or(e.OwnerUserID, e.EnrolledBy)
	if userID == "" {
		return nil
	}
	return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicEnrollmentsChanged, Payload: EnrollmentsChangedEvent{UserID: userID, Machine: e.Machine, ComputerID: e.ComputerID}}}
}

// Personal runner states a PersonalChangedEvent reports.
const (
	PersonalEnrolled     = "enrolled"
	PersonalConnected    = "connected"
	PersonalDisconnected = "disconnected"
	// PersonalReconnecting is a dropped runner inside its reconnect grace; disconnected follows if it does not return.
	PersonalReconnecting = "reconnecting"
	PersonalRemoved      = "removed"
)

// PersonalChangedEvent is one of a person's computer's runner changing state; it reaches only its owner.
type PersonalChangedEvent struct {
	RunnerID   string `json:"runner_id"`
	ComputerID string `json:"computer_id" jsonschema:"The computer the runner reaches."`
	UserID     string `json:"user_id" jsonschema:"The person who installed the runner and owns the computer."`
	State      string `json:"state" enum:"enrolled,connected,reconnecting,disconnected,removed"`
	// Hostname is the computer's hostname as its installer reported it, sent only when the runner enrolls.
	Hostname    string `json:"hostname,omitempty" jsonschema:"The computer's hostname as its installer reported it; sent only with state enrolled."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// FactsReportedEvent is a personal runner's report about its computer, as the runner sent it.
type FactsReportedEvent struct {
	RunnerID    string `json:"runner_id"`
	ComputerID  string `json:"computer_id" jsonschema:"The computer the runner reaches."`
	UserID      string `json:"user_id" jsonschema:"The person who owns the computer."`
	Facts       Facts  `json:"facts"`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: a person's computer is never delivered to integrations or automations."`
}

// MachineDeletedEvent is a machine going.
type MachineDeletedEvent struct {
	MachineID string `json:"machine_id"`
	Name      string `json:"name"`
	// UserIDs is part of the published contract and stays empty: who saw the machine is the event's audience, which never
	// leaves the server (eventbus.ToPeople).
	UserIDs []string `json:"user_ids" jsonschema:"Always empty; it named the people who saw the machine."`
}

func personalChanged(r *Runner, state, hostname string) PersonalChangedEvent {
	return PersonalChangedEvent{RunnerID: r.ID, ComputerID: r.ComputerID, UserID: r.OwnerUserID, State: state, Hostname: hostname, MembersOnly: true}
}

// HandleAccountClosed is the account.disabled and account.removed consumer: the account's personal runners are
// revoked, and reactivating the account later brings none back.
func (s *Service) HandleAccountClosed(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if p.AccountID == "" {
		return apperrs.Fatal(fmt.Errorf("%w: %s names no account", apperrs.ErrInvalid, ev.Topic))
	}
	s.stopShells(ctx, func(job shelljob.Job) bool { return job.RequesterID == p.AccountID }, "access revoked")
	return s.RevokePersonalRunners(ctx, p.AccountID)
}

// RunnerHeartbeatEvent carries a runner's liveness pulse.
type RunnerHeartbeatEvent struct {
	RunnerID string `json:"runner_id"`
	TS       int64  `json:"ts"`
}

// DeployRequestedEvent is the deploy.requested payload; fields match what assign frames need.
type DeployRequestedEvent struct {
	ID       string            `json:"id"`
	Kind     RequestKind       `json:"kind"`
	Repo     string            `json:"repo,omitempty"`
	Ref      string            `json:"ref,omitempty"`
	Steps    []string          `json:"steps,omitempty"`
	Service  string            `json:"service,omitempty"`
	Target   string            `json:"target,omitempty"`
	Image    string            `json:"image,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Strategy string            `json:"strategy,omitempty"`
	// Network is the container's docker network (run strategy).
	Network string `json:"network,omitempty"`
	// Ports are host->container mappings for the run strategy (e.g. "80:80").
	Ports []string `json:"ports,omitempty"`
	// Mounts are host->container bind mounts for the run strategy.
	Mounts []string `json:"mounts,omitempty"`
	// Command replaces the image's default command for the run strategy.
	Command []string `json:"command,omitempty"`
	// GitToken is set on the runner from the assign frame and never serialized back out.
	GitToken string `json:"-"`
	// ContainerEnv is set on the runner from the assign frame, as GitToken is: only what starts the containers reads it.
	ContainerEnv map[string]string `json:"-"`
	// GitURL and GitCACert come with GitToken for a repository on a connected host.
	GitURL    string `json:"-"`
	GitCACert string `json:"-"`
	// NoClone is why there is nothing to clone with, which only a rollback whose image is gone needs.
	NoClone string `json:"-"`
	// Dockerfile is a repo-relative path, carried so a build job can build from the checkout.
	Dockerfile string `json:"dockerfile,omitempty"`
	// Railpack, when set, builds a checkout that has no Dockerfile of its own (ADR 0540).
	Railpack *RailpackBuild `json:"railpack,omitempty"`
	// ComposePath is the compose file's path relative to the checkout; also the compose project's `-f` flag.
	ComposePath string `json:"compose_path,omitempty"`
	// ComposeFile is the whole compose file of a stack with no repository; the runner writes it out itself (ADR 0370).
	ComposeFile string `json:"compose_file,omitempty"`
	// NewVolumes are volumes the stack with StackID has never had up here, so one that exists is someone else's.
	NewVolumes []string `json:"new_volumes,omitempty"`
	StackID    string   `json:"stack_id,omitempty"`
	// KeepImages are the deploys whose built images stay whatever their age, since a rollback would use them, and ReuseImage the
	// one whose image this deploy starts instead of building, when it is still there (ADR 0575).
	KeepImages []string `json:"keep_images,omitempty"`
	ReuseImage string   `json:"reuse_image,omitempty"`
	// BuildOn is the machine that builds a repo-driven deploy's images, when that is not Target.
	BuildOn string `json:"build_on,omitempty"`
	// remote is how the runner that runs the stack gets them; nil builds here.
	remote remoteBuild
	// StackSlug names the compose project / run container and the checkout under StackRoot.
	StackSlug string `json:"stack_slug,omitempty"`
	// StackRoot is the machine-wide checkout root the persistent checkout lives under.
	StackRoot string `json:"stack_root,omitempty"`
	// GatewayContainer/JoinNetworks carry this deploy's last step: join the gateway onto JoinNetworks;
	// empty GatewayContainer skips it.
	GatewayContainer string   `json:"gateway_container,omitempty"`
	JoinNetworks     []string `json:"join_networks,omitempty"`
	// SwapServices are the services a gateway routes to: each one that can run twice and has a healthcheck is swapped.
	SwapServices []string `json:"swap_services,omitempty"`
	// OwnContainers are the containers here that are the stack's by the server's records, its slug standing for the whole of a
	// compose project (ADR 0603). Nil is a server that does not say, whose deploys replace what has the stack's name.
	OwnContainers []string `json:"own_containers,omitzero"`
	// TriggeredBy is who started the deploy; RequestedAt is when it was created.
	TriggeredBy string    `json:"triggered_by,omitempty"`
	RequestedAt time.Time `json:"requested_at,omitzero"`
	// SecretManagers are the managers whose references the deploy's env holds; only a runner ready for each takes it.
	SecretManagers []string `json:"secret_managers,omitempty"`
	// failingFor is how long the handler has tried in vain to prepare it, and failedAt when it last did.
	// failingSince is the first of the tries in vain, retryAt the time the last one said to wait for, and said what the
	// deploy's log was last told about it.
	failingFor                      time.Duration
	failedAt, failingSince, retryAt time.Time
	said                            string
}

// StackDeletedEvent is the slice of the service.deleted payload the runner acts on.
type StackDeletedEvent struct {
	Machine  string `json:"machine,omitempty"`
	Slug     string `json:"slug,omitempty"`
	Strategy string `json:"strategy,omitempty"`
	Managed  bool   `json:"managed,omitempty"`
	// OwnContainers is DeployRequestedEvent.OwnContainers.
	OwnContainers []string `json:"own_containers,omitzero"`
}

// DeployCancelRequestedEvent's terminal state reports via deploy.status_changed, not this event.
type DeployCancelRequestedEvent struct {
	ID string `json:"id"`
}

// RunningJob builds the live job view for a runner that took this request at startedAt.
func (r DeployRequestedEvent) RunningJob(startedAt time.Time) *RunningJob {
	return &RunningJob{ID: r.ID, Kind: r.Kind, Service: r.Service, TriggeredBy: r.TriggeredBy, StartedAt: startedAt}
}

// Queued builds the queue view entry for a request waiting for a runner.
func (r DeployRequestedEvent) Queued() QueuedJob {
	return QueuedJob{ID: r.ID, Kind: r.Kind, Service: r.Service, Target: r.Target, TriggeredBy: r.TriggeredBy, RequestedAt: r.RequestedAt}
}

// fits reports whether r may run on c: a job fits any idle connected deploy runner whose machine name equals the
// stack's machine (Target) and is ready for every manager the env holds references to; an empty machine still fits any
// deploy runner, and never a personal one.
func (r DeployRequestedEvent) fits(c *runnerConn) bool {
	return !c.personal && (r.Target == "" || r.Target == c.on()) && c.reads(r.SecretManagers)
}

// toFrame converts the request into an assign frame; env is real values from EnvLookup, never the redacted r.Env.
func (r DeployRequestedEvent) toFrame(env map[string]string) (Frame, error) {
	switch r.Kind {
	case RequestBuild:
		return Frame{
			Type:          FrameAssignBuild,
			ID:            r.ID,
			Repo:          r.Repo,
			Ref:           r.Ref,
			Steps:         r.Steps,
			Service:       r.Service,
			Env:           env,
			Strategy:      r.Strategy,
			Network:       r.Network,
			Ports:         r.Ports,
			Mounts:        r.Mounts,
			Command:       r.Command,
			Dockerfile:    r.Dockerfile,
			Railpack:      r.Railpack,
			ComposePath:   r.ComposePath,
			StackSlug:     r.StackSlug,
			StackRoot:     r.StackRoot,
			SwapServices:  r.SwapServices,
			OwnContainers: r.OwnContainers,
			BuildOn:       r.BuildOn,
			StackID:       r.StackID,
			KeepImages:    r.KeepImages,
			ReuseImage:    r.ReuseImage,
		}, nil
	case RequestDeploy:
		return Frame{
			Type:             FrameAssignDeploy,
			ID:               r.ID,
			Service:          r.Service,
			Image:            r.Image,
			Env:              env,
			Strategy:         r.Strategy,
			ComposePath:      r.ComposePath,
			ComposeFile:      r.ComposeFile,
			NewVolumes:       r.NewVolumes,
			StackID:          r.StackID,
			Network:          r.Network,
			Ports:            r.Ports,
			Mounts:           r.Mounts,
			Command:          r.Command,
			StackSlug:        r.StackSlug,
			StackRoot:        r.StackRoot,
			GatewayContainer: r.GatewayContainer,
			JoinNetworks:     r.JoinNetworks,
			SwapServices:     r.SwapServices,
			OwnContainers:    r.OwnContainers,
			Railpack:         r.Railpack,
		}, nil
	default:
		return Frame{}, fmt.Errorf("%w: unknown deploy.requested kind %q", apperrs.ErrInvalid, r.Kind)
	}
}

// BuildStartedEvent marks the first build step (the build lifecycle begins).
type BuildStartedEvent struct {
	ID    string `json:"id"`
	Total int    `json:"total"`
	Log   string `json:"log,omitempty"`
}

// BuildProgressEvent carries per-step build progress.
type BuildProgressEvent struct {
	ID    string `json:"id"`
	Step  int    `json:"step"`
	Total int    `json:"total"`
	Log   string `json:"log,omitempty"`
}

// BuildCompletedEvent is the terminal build state.
type BuildCompletedEvent struct {
	ID        string   `json:"id"`
	Status    string   `json:"status"`
	Artifacts []string `json:"artifacts,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// DeployProgressEvent carries the pull/start/health phases of a deploy.
type DeployProgressEvent struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
	Log   string `json:"log,omitempty"`
}

// DeployLogEvent is one deploy_log batch: newline-joined output lines from one phase, TS in unix milliseconds.
type DeployLogEvent struct {
	ID    string `json:"id"`
	Phase string `json:"phase" enum:"checkout,build,deploy"`
	Log   string `json:"log"`
	TS    int64  `json:"ts"`
}

// DeployStatusChangedEvent is the terminal deploy state; the runner is the only entity that observes container health.
type DeployStatusChangedEvent struct {
	ID      string `json:"id"`
	Status  string `json:"status" enum:"pending,running,healthy,failed"`
	Error   string `json:"error,omitempty"`
	Address string `json:"address,omitempty"`
	// Commit is the commit the runner checked out; empty when the deploy failed before the checkout finished.
	Commit string `json:"commit,omitempty"`
	// BuiltWith says what built a stack that is set to build without a Dockerfile: "railpack <version>", or "dockerfile" when
	// the commit has one after all.
	BuiltWith string `json:"built_with,omitempty"`
	// Services is the observation report (spec §4 step 3), one entry per container the stack started.
	Services []ObservedService `json:"services,omitempty"`
	// ServicesPartial is that Services leaves out a container the runner could not read.
	ServicesPartial bool `json:"services_partial,omitempty"`
	// OldServes is that a failed deploy never took the old version down, which goes on running.
	OldServes bool `json:"old_serves,omitempty"`
}
