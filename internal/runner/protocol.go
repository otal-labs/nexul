package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// FrameType discriminates runner protocol frames.
type FrameType string

const (
	FrameHeartbeat      FrameType = "heartbeat"
	FrameAssignBuild    FrameType = "assign_build"
	FrameAssignDeploy   FrameType = "assign_deploy"
	FrameCancel         FrameType = "cancel"
	FrameBuildProgress  FrameType = "build_progress"
	FrameBuildResult    FrameType = "build_result"
	FrameDeployProgress FrameType = "deploy_progress"
	FrameDeployResult   FrameType = "deploy_result"
	// FrameDeployLog (runner -> server) streams a batch of newline-joined output lines from one phase of a
	// deploy job; its ts is unix milliseconds, unlike heartbeat's seconds.
	FrameDeployLog FrameType = "deploy_log"
	// FrameDiscover (server -> runner) and FrameDiscoverResult (runner -> server) are the machine-discovery
	// job pair (spec §3, §8): scan the host's containers and networks for the import wizard.
	FrameDiscover       FrameType = "discover"
	FrameDiscoverResult FrameType = "discover_result"
	// FrameJoinNetworks (server -> runner) asks a gateway container to join docker networks immediately,
	// outside the deploy flow: an exposure created for an already-running stack.
	FrameJoinNetworks FrameType = "join_networks"
	// FrameJoinNetworksResult (runner -> server) reports the outcome; the server treats it as best-effort log
	// fodder, not something it blocks on.
	FrameJoinNetworksResult FrameType = "join_networks_result"
	// FrameGatewayRoutes (server -> runner) replaces the exposure routes in a running proxy gateway's Traefik config, so an
	// exposure change reaches Traefik without redeploying it; FrameGatewayRoutesResult (runner -> server) reports the outcome.
	FrameGatewayRoutes       FrameType = "gateway_routes"
	FrameGatewayRoutesResult FrameType = "gateway_routes_result"
	// FrameStackTeardown (server -> runner) removes a deleted managed stack's containers: its compose project, or its run
	// container, named by stack_slug; FrameStackTeardownResult (runner -> server) reports the outcome.
	FrameStackTeardown       FrameType = "stack_teardown"
	FrameStackTeardownResult FrameType = "stack_teardown_result"
	// FrameUpdate (server -> runner) carries a newer release for the runner to download and swap itself with
	// (upgrade-path spec, "Runner protocol"); sent best-effort right after registerRunner on connect.
	FrameUpdate FrameType = "update"
	// FrameAssignUpgrade (server -> runner) asks the instance runner to start `nexul upgrade` on its host (ADR 0069);
	// FrameUpgradeProgress/FrameUpgradeResult report it, and `started` is the last frame since the server restarts next.
	FrameAssignUpgrade   FrameType = "assign_upgrade"
	FrameUpgradeProgress FrameType = "upgrade_progress"
	FrameUpgradeResult   FrameType = "upgrade_result"
	// FrameUninstall (server -> runner) says the runner was removed: it uninstalls its own service and exits.
	FrameUninstall FrameType = "uninstall"
	// Container logs (ADR 0091): logs_request and logs_cancel go to the runner, logs_chunk and logs_end come back.
	FrameLogsRequest FrameType = "logs_request"
	FrameLogsChunk   FrameType = "logs_chunk"
	FrameLogsEnd     FrameType = "logs_end"
	FrameLogsCancel  FrameType = "logs_cancel"
	// Streams (ADR 0146): harness_dial opens stream id to T3 Code; no frame names a host or port, the runner picks.
	FrameHarnessDial        FrameType = "harness_dial"
	FrameHarnessDialRefused FrameType = "harness_dial_refused"
	// FrameT3PairTokenRequest asks a personal runner to mint a one-time T3 Code pairing token, answered by FrameT3PairToken.
	FrameT3PairTokenRequest FrameType = "t3_pair_token_request"
	FrameT3PairToken        FrameType = "t3_pair_token"
	// FrameGitClone asks a personal runner to clone repo into path with git_token, answered by FrameGitCloneResult.
	FrameGitClone       FrameType = "git_clone"
	FrameGitCloneResult FrameType = "git_clone_result"
	// FrameRestart asks a personal runner to restart itself, answered by FrameRestartResult before it goes.
	FrameRestart       FrameType = "restart"
	FrameRestartResult FrameType = "restart_result"
	// FrameInstallTool asks a personal runner to install tool, git or gh, with its own package manager, answered by
	// FrameInstallToolResult, which sets sudo_password_needed when sudo wants the password the next ask carries;
	// FrameGitIdentity sets git_name and git_email where given, answered by FrameGitIdentityResult.
	FrameInstallTool       FrameType = "install_tool"
	FrameInstallToolResult FrameType = "install_tool_result"
	FrameGitIdentity       FrameType = "git_identity"
	FrameGitIdentityResult FrameType = "git_identity_result"
	// FrameContainerEvent (runner -> server) is one die, oom or start of a container on a machine runner's host, and
	// FrameContainerStates a snapshot of that host's containers sent when the event stream (re)starts, step of total frames, or
	// one container whose health changed, with neither. The runner does not know which containers are Nexul's; the server
	// matches them to stacks.
	FrameContainerEvent  FrameType = "container_event"
	FrameContainerStates FrameType = "container_states"
	// FrameFacts (runner -> server) is a personal runner's report about its computer, on connect and every 6 hours.
	FrameFacts FrameType = "facts"
	// FrameLog (runner -> server) carries a batch of the runner's own log records for the server to relay to the log
	// store; only a machine's runner sends it, and the server stamps where they came from.
	FrameLog FrameType = "log"
	// FrameRequestCounts (runner -> server) carries the requests each proxy router served since the runner's previous
	// read, every 30 seconds; a frame with no counts still says the read worked, and only a machine's runner sends it.
	FrameRequestCounts FrameType = "request_counts"
	// FrameMetricsWanted (server -> runner) asks a machine runner for FrameMachineMetrics, its once-a-minute sample of
	// its host's disk and memory; a runner never asked sends none, so it never trips a server that predates the frame.
	FrameMetricsWanted  FrameType = "metrics_wanted"
	FrameMachineMetrics FrameType = "machine_metrics"
	// FrameSecretsChanged (runner -> server) is a machine runner's secret check finding that secrets changed in the
	// secrets manager since a stack's last deploy: the stacks by slug and the variable names, never a value, a
	// reference or a fingerprint.
	FrameSecretsChanged FrameType = "secrets_changed"
	// Shell jobs on a personal runner: shell_run (server -> runner) runs a command in the computer's shell, shell_cancel
	// stops it, shell_output (runner -> server) carries its lines in the logs_chunk shape, and shell_result says how it ended.
	FrameShellRun    FrameType = "shell_run"
	FrameShellCancel FrameType = "shell_cancel"
	FrameShellOutput FrameType = "shell_output"
	FrameShellResult FrameType = "shell_result"
	// FrameContainerRun (server -> runner) runs script inside container on a machine's runner, for a stack's job (ADR 0361). A
	// shell_cancel stops it; its last lines come back as shell_output and its end as shell_result.
	FrameContainerRun FrameType = "container_run"
	// FrameStackSleep and FrameStackWake (server -> runner) stop and start a branch copy's containers (ADR 0420), answered by
	// FrameStackSleepResult once that is done.
	FrameStackSleep       FrameType = "stack_sleep"
	FrameStackWake        FrameType = "stack_wake"
	FrameStackSleepResult FrameType = "stack_sleep_result"
	// FrameStackStop (server -> runner) stops what a stack that moved to another machine left running (leftstop.go).
	FrameStackStop       FrameType = "stack_stop"
	FrameStackStopResult FrameType = "stack_stop_result"
	// A build on another machine (ADR 0421): image_request (runner -> server) is a deploy's runner asking for its images;
	// image_build (server -> the build machine's runner) builds them, answered by image_built, and image_cancel stops that. The
	// images then go over two streams: image_send opens the builder's and image_load the one the asking runner reads, or says
	// why there is none.
	FrameImageRequest FrameType = "image_request"
	FrameImageBuild   FrameType = "image_build"
	FrameImageBuilt   FrameType = "image_built"
	FrameImageCancel  FrameType = "image_cancel"
	FrameImageSend    FrameType = "image_send"
	FrameImageLoad    FrameType = "image_load"
	// FrameDatabaseDump (server -> runner) saves, loads, moves or removes one dump of a stack's database, as its dump says (ADR
	// 0505), answered by FrameDatabaseDumpResult; a send or a receive is answered on the stream its id names.
	FrameDatabaseDump       FrameType = "database_dump"
	FrameDatabaseDumpResult FrameType = "database_dump_result"
	// FrameBuildPlan (server -> runner) asks how repo at ref would be built without a Dockerfile, and FrameBuildPlanned answers
	// it (ADR 0540).
	FrameBuildPlan    FrameType = "build_plan"
	FrameBuildPlanned FrameType = "build_planned"
	// FrameImageScan (server -> runner) looks the images of a stack's containers up in the list of known vulnerabilities (ADR 0545),
	// answered by FrameImageScanResult; FrameImageScanClear removes the scanner and its list from the machine and has no answer.
	FrameImageScan       FrameType = "image_scan"
	FrameImageScanResult FrameType = "image_scan_result"
	FrameImageScanClear  FrameType = "image_scan_clear"
	// FrameTerminalOpen (server -> runner) opens a terminal: the runner starts its default shell on a pseudo-terminal and opens
	// stream id to carry it (ADR 0212), or answers harness_dial_refused.
	FrameTerminalOpen FrameType = "terminal_open"
	// FrameContainerTerminal (server -> runner) is terminal_open for a shell inside container on a machine's runner (ADR 0480).
	// It is a frame of its own, since an older runner would skip the container on a terminal_open and open its machine's shell.
	FrameContainerTerminal FrameType = "container_terminal"
	// FrameRunRules (server -> runner) asks a personal runner to hold an agent's session to rules, to say what they stopped, or
	// to drop them (ADR 0510), answered by FrameRunRulesResult.
	FrameRunRules       FrameType = "run_rules"
	FrameRunRulesResult FrameType = "run_rules_result"
)

// Build and deploy statuses carried by result frames.
const (
	BuildStatusSuccess = "success"
	BuildStatusFailed  = "failed"

	DeployStatusHealthy = "healthy"
	DeployStatusFailed  = "failed"
	// DeployErrorCancelled is the error of a deploy a cancel ended; the deploy domain knows it by this text.
	DeployErrorCancelled = "cancelled"
	// cancelAnswered is the connect query's cancel value of a runner that sends a deploy_result for a cancelled deploy too.
	cancelAnswered = "answered"

	DeployPhasePulling  = "pulling"
	DeployPhaseStarting = "starting"
	DeployPhaseHealthy  = "healthy"

	// Log phases group a deploy_log batch: git clone/fetch, image or compose build, then start and network join.
	LogPhaseCheckout = "checkout"
	LogPhaseBuild    = "build"
	LogPhaseDeploy   = "deploy"

	UpgradeStatusStarted = "started"
	UpgradeStatusFailed  = "failed"

	ContainerActionDie   = "die"
	ContainerActionOOM   = "oom"
	ContainerActionStart = "start"
	ContainerActionKill  = "kill"
	ContainerActionStop  = "stop"

	ContainerStateRunning = "running"
	ContainerStateExited  = "exited"

	// ContainerUnhealthy is a container's health once its healthcheck failed as often as it may; others are healthy and starting.
	ContainerUnhealthy = "unhealthy"

	LogStreamStdout = "stdout"
	LogStreamStderr = "stderr"

	// LogTargetRunner on a logs_request asks for the runner's own log, not a container's.
	LogTargetRunner = "runner"

	// How a shell job ended; failed is a non-zero exit, or a command that could not start when the result has an error.
	ShellStatusSucceeded = "succeeded"
	ShellStatusFailed    = "failed"
	ShellStatusTimedOut  = "timed_out"
	ShellStatusCancelled = "cancelled"
	ShellStatusRefused   = "refused"
)

// Frame is the flat JSON wire message of the runner protocol; per-type field requirements are enforced by Validate.
type Frame struct {
	Type     FrameType         `json:"type"`
	ID       string            `json:"id,omitempty"`
	Repo     string            `json:"repo,omitempty"`
	Ref      string            `json:"ref,omitempty"`
	Steps    []string          `json:"steps,omitempty"`
	Service  string            `json:"service,omitempty"`
	Image    string            `json:"image,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Strategy string            `json:"strategy,omitempty"`
	Network  string            `json:"network,omitempty"`
	Ports    []string          `json:"ports,omitempty"`
	Mounts   []string          `json:"mounts,omitempty"`
	Command  []string          `json:"command,omitempty"`
	// GitToken authenticates the clone for this build only; it rides the runner socket, never the event bus or logs.
	GitToken string `json:"git_token,omitempty"`
	// ContainerEnv is what the stack's containers get beside Env and no build ever sees, such as the stack's Nexul token.
	ContainerEnv map[string]string `json:"container_env,omitempty"`
	// GitURL is what to clone when Repo is not GitHub's (ADR 0525), and GitCACert the PEM its server is checked against.
	GitURL    string `json:"git_url,omitempty"`
	GitCACert string `json:"git_ca_cert,omitempty"`
	// NoClone is why Repo can't be cloned now, on a rollback whose image may still be on the machine.
	NoClone string `json:"no_clone,omitempty"`
	// Dockerfile and ComposePath are repo-relative paths into the checkout; ComposePath is also the compose
	// project's `-f` flag for the compose strategy.
	Dockerfile  string `json:"dockerfile,omitempty"`
	ComposePath string `json:"compose_path,omitempty"`
	// Railpack builds the checkout without a Dockerfile, and is what a build_plan plans with; BuildPlan is the answer to that.
	Railpack  *RailpackBuild `json:"railpack,omitempty"`
	BuildPlan *RailpackPlan  `json:"build_plan,omitempty"`
	// ComposeFile is the text of the compose file itself, for a deploy with no checkout to find it in.
	ComposeFile string `json:"compose_file,omitempty"`
	// NewVolumes are volumes the stack with StackID has never had up here, so one that exists is someone else's.
	NewVolumes []string `json:"new_volumes,omitempty"`
	StackID    string   `json:"stack_id,omitempty"`
	// KeepImages and ReuseImage are the built images a rollback would use, and the one this deploy goes back to (oldimages.go).
	KeepImages []string `json:"keep_images,omitempty"`
	ReuseImage string   `json:"reuse_image,omitempty"`
	// StackSlug names the compose project / run container (`-p`/`--name`) and the checkout under StackRoot. A container_run
	// or container_terminal with one refuses a container that is another stack's; an older server sends none.
	StackSlug string `json:"stack_slug,omitempty"`
	// DockerID on a stack_stop is the Docker the stack runs on now, where nothing may be stopped, and on its result the runner's
	// own; containers no older than OlderThanSeconds are not from before the move.
	DockerID         string `json:"docker_id,omitempty"`
	OlderThanSeconds int64  `json:"older_than_seconds,omitempty"`
	// StackRoot is the machine-wide checkout root; the checkout lives at "<StackRoot>/stacks/<StackSlug>/repo".
	StackRoot string   `json:"stack_root,omitempty"`
	TS        int64    `json:"ts,omitempty"`
	Step      int      `json:"step,omitempty"`
	Total     int      `json:"total,omitempty"`
	Log       string   `json:"log,omitempty"`
	Status    string   `json:"status,omitempty"`
	Artifacts []string `json:"artifacts,omitempty"`
	Phase     string   `json:"phase,omitempty"`
	Error     string   `json:"error,omitempty"`
	// Address is the primary container's address on its docker network, kept for consumers that haven't moved
	// onto Services yet; derived from the same observation report.
	Address string `json:"address,omitempty"`
	// Services is the deploy_result observation report: one entry per container the stack started.
	Services []ObservedService `json:"services,omitempty"`
	// ServicesPartial is that Services leaves out a container the runner could not read. Runners older than it never say so.
	ServicesPartial bool `json:"services_partial,omitempty"`
	// OldServes is that a failed deploy never took the old version down, which goes on running. A runner older than it never says so.
	OldServes bool   `json:"old_serves,omitempty"`
	Commit    string `json:"commit,omitempty"`
	// BuiltWith is a deploy_result's DeployStatusChangedEvent.BuiltWith.
	BuiltWith string `json:"built_with,omitempty"`
	// Containers and Networks carry a discover_result's report for the import wizard.
	Containers []DiscoveredContainer `json:"containers,omitempty"`
	Networks   []NetworkInfo         `json:"networks,omitempty"`
	// GatewayContainer/JoinNetworks: on an assign frame, the deploy's last step joins the gateway onto the stack's
	// networks; on a join_networks frame they are the whole request.
	GatewayContainer string   `json:"gateway_container,omitempty"`
	JoinNetworks     []string `json:"join_networks,omitempty"`
	// BuildOn is an assign_build's build machine, when that is not the runner's own.
	BuildOn string `json:"build_on,omitempty"`
	// DeployID, Images and Platform carry a build on another machine: the deploy it is for, what was built, and what the images
	// must run on, such as linux/amd64.
	DeployID string     `json:"deploy_id,omitempty"`
	Images   []ImageTag `json:"images,omitempty"`
	Platform string     `json:"platform,omitempty"`
	// SwapServices names, on an assign frame, the services a gateway routes to, each swapped when it can run twice.
	SwapServices []string `json:"swap_services,omitempty"`
	// OwnContainers is, on an assign frame, DeployRequestedEvent.OwnContainers, and on a stack_teardown what of it may go.
	OwnContainers []string `json:"own_containers,omitzero"`
	// Upstreams are a stack_wake's services a gateway routes to, as container:port.
	Upstreams []string `json:"upstreams,omitempty"`
	// GatewayRoutes is a gateway_routes frame's file-provider fragment: the http.routers and http.services to merge into the
	// gateway's base config.
	GatewayRoutes string `json:"gateway_routes,omitempty"`
	// Version, URL and Sha256 carry an update frame: the release the runner should fetch and swap itself with.
	Version string `json:"version,omitempty"`
	URL     string `json:"url,omitempty"`
	Sha256  string `json:"sha256,omitempty"`
	// Container, Tail and Follow carry a logs_request; Lines a logs_chunk. Target is empty for a container's logs;
	// Mask asks the runner to hide the container's own env values in them.
	Container string             `json:"container,omitempty"`
	Target    string             `json:"target,omitempty"`
	Mask      bool               `json:"mask,omitempty"`
	Tail      int                `json:"tail,omitempty"`
	Follow    bool               `json:"follow,omitempty"`
	Lines     []ContainerLogLine `json:"lines,omitempty"`
	// Path is where a git_clone lands on the computer; its result names the folder with ~ expanded.
	Path string `json:"path,omitempty"`
	// Tool names the tool an install_tool installs, and the one a git_clone_result found missing.
	Tool string `json:"tool,omitempty"`
	// SudoPassword is the person's sudo password with an install_tool that needs one; it is never logged or kept.
	SudoPassword string `json:"sudo_password,omitempty"`
	// SudoPasswordNeeded marks an install_tool_result whose sudo asked for a password: none was sent, or it was wrong.
	SudoPasswordNeeded bool `json:"sudo_password_needed,omitempty"`
	// GitName and GitEmail carry a git_identity: the global user.name and user.email to set, each only where given.
	GitName  string `json:"git_name,omitempty"`
	GitEmail string `json:"git_email,omitempty"`
	// Token carries a t3_pair_token's one-time T3 Code pairing token; it is never logged.
	Token string `json:"token,omitempty"`
	// Facts carries a facts frame's report.
	Facts *Facts `json:"facts,omitempty"`
	// Project is a container's compose project, Action its Docker event and ExitCode the exit code a die carried;
	// they ride a container_event beside Container, Service and TS (unix seconds).
	Project  string `json:"project,omitempty"`
	Action   string `json:"action,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
	// Done is, on a die, that the container is a job that finished: it exited 0 and Docker restarts it only when it fails.
	Done bool `json:"done,omitempty"`
	// States carries a container_states snapshot.
	States []ContainerState `json:"states,omitempty"`
	// Records carries a log frame's batch.
	Records []logging.Record `json:"records,omitempty"`
	// Counts carries a request_counts frame's per-router deltas.
	Counts []RouterCount `json:"counts,omitempty"`
	// Partial is that a proxy on the host did not answer, so Counts leaves out what it served.
	Partial bool `json:"partial,omitempty"`
	// Metrics carries a machine_metrics frame's sample.
	Metrics *HostSample `json:"metrics,omitempty"`
	// StatsWanted on a metrics_wanted asks for Stats, each container's CPU and memory, beside every machine_metrics.
	StatsWanted bool            `json:"stats_wanted,omitempty"`
	Stats       []ContainerStat `json:"stats,omitempty"`
	// ScanContainers names an image_scan's containers. ScanReport is its answer, gzipped JSON of a ScanReport, and Interrupted
	// that the scan gave way to a deploy and is worth asking for again.
	ScanContainers []string `json:"scan_containers,omitempty"`
	ScanReport     []byte   `json:"scan_report,omitempty"`
	Interrupted    bool     `json:"interrupted,omitempty"`
	// SecretChanges carries a secrets_changed frame's stacks.
	SecretChanges []SecretChange `json:"secret_changes,omitempty"`
	// Shell, Script, Cwd and TimeoutSeconds carry a shell_run: the shell (empty for the computer's default), the command
	// line, the folder it starts in (empty for the home folder) and how long it may run.
	Shell          string `json:"shell,omitempty"`
	Script         string `json:"script,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	TimeoutSeconds int    `json:"timeout,omitempty"`
	// Switched on a container_run is that a person asked for it, so the runner's own commands switch must be on (ADR 0480).
	Switched bool `json:"switched,omitempty"`
	// Truncated on a shell_result is that earlier lines of the output were left out.
	Truncated bool `json:"truncated,omitempty"`
	// Dump carries a database_dump's work and its result's answer.
	Dump *Dump `json:"dump,omitempty"`
	// Cols and Rows carry a terminal_open's or a container_terminal's size.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
	// RunRules carries a run_rules frame's ask and its result's answer.
	RunRules *RunRules `json:"run_rules,omitempty"`
}

// The bounds a secrets_changed frame is held to, so a runner cannot make the server hold an unbounded notice.
const (
	maxSecretChangeStacks = 1000
	maxSecretChangeNames  = 500
	maxSecretNameLen      = 256
)

// The bounds a machine_metrics frame's container stats are held to: the containers one frame may carry, a name's
// length, a CPU reading (1,024 cores) and a memory limit (1 PiB), so 64 of them never overflow a sum.
const (
	MaxContainerStats      = 64
	maxContainerNameLen    = 128
	maxContainerMillicores = 1024 * 1000
	maxContainerMemory     = 1 << 50
)

// ContainerStat is one container's CPU, in thousandths of a core, and its memory in use and the most it may use, in
// bytes; the limit is the host's memory for a container with none of its own.
type ContainerStat struct {
	Name          string `json:"name"`
	CPUMillicores int64  `json:"cpu_millicores"`
	MemoryUsed    int64  `json:"memory_used"`
	MemoryLimit   int64  `json:"memory_limit"`
}

// SecretChange is one stack whose variables changed in the secrets manager: its slug on the machine and their names.
type SecretChange struct {
	Slug      string   `json:"slug"`
	Variables []string `json:"variables"`
}

// ContainerState is one container in a container_states snapshot. State is running, or exited for a container that
// is down; only a running container, one that exited non-zero or was OOM-killed, one somebody stopped and a finished job are reported.
type ContainerState struct {
	Container  string `json:"container"`
	Project    string `json:"project,omitempty"`
	Service    string `json:"service,omitempty"`
	State      string `json:"state"`
	ExitCode   int    `json:"exit_code,omitempty"`
	OOM        bool   `json:"oom,omitempty"`
	FinishedAt int64  `json:"finished_at,omitempty"`
	// UpMS is how long a running one had been up when it was read.
	UpMS int64 `json:"up_ms,omitempty"`
	// Stopped is an exited one that somebody stopped. It goes out with exit code 0 whatever its process left with: a server
	// from before this takes that for a job that finished, and one that hears of a state it does not know hangs up.
	Stopped bool `json:"stopped,omitempty"`
	// Done is an exited one that is a job that finished, as on a container_event. Also with exit code 0, for the same reason.
	Done bool `json:"done,omitempty"`
	// Health is a running one's, empty without a healthcheck; HealthMS is how long it had been unhealthy when it was read, and
	// HealthOutput the start of what its last healthcheck printed. A runner older than them never says so.
	Health       string `json:"health,omitempty"`
	HealthMS     int64  `json:"health_ms,omitempty"`
	HealthOutput string `json:"health_output,omitempty"`
}

// ContainerLogLine is one line a container printed: Docker's RFC 3339 timestamp, stdout or stderr, and the text.
type ContainerLogLine struct {
	TS     string `json:"ts"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

// ObservedService is one observed container in a deploy_result's report; named
// Observed- (not Service) to avoid clashing with the runner-domain use-case type Service in this same package.
type ObservedService struct {
	// Name is the compose service label, or the slug for a run stack's single container.
	Name          string `json:"name"`
	ContainerName string `json:"container_name"`
	Image         string `json:"image,omitempty"`
	// Status is one of running|healthy|exited, derived from docker inspect's State.Status and State.Health.Status.
	Status   string            `json:"status"`
	Networks []ObservedNetwork `json:"networks,omitempty"`
	// Ports are published bindings as "host:container/proto" and network-only ports as "container/proto".
	Ports []string `json:"ports,omitempty"`
	// Healthcheck says whether the container has a healthcheck, which is what lets a deploy swap it.
	Healthcheck *bool `json:"healthcheck,omitempty"`
	// Done says that it is a job that finished: see Frame.Done.
	Done bool `json:"done,omitempty"`
}

// ObservedNetwork is one docker network a reported container joined, with its address on it.
type ObservedNetwork struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	// GatewayContainer/JoinNetworks carry a network-join step: on assign_deploy, the deploy's last step
	// (guarded on GatewayContainer being set); on join_networks/join_networks_result, a standalone request.
	GatewayContainer string   `json:"gateway_container,omitempty"`
	JoinNetworks     []string `json:"join_networks,omitempty"`
}

// frameValidators maps each frame type to the check for the fields it requires.
var frameValidators = map[FrameType]func(*Frame) error{
	FrameHeartbeat:           (*Frame).validateNothing,
	FrameAssignBuild:         (*Frame).validateAssignBuild,
	FrameAssignDeploy:        (*Frame).validateAssignDeploy,
	FrameCancel:              (*Frame).validateCancel,
	FrameBuildProgress:       (*Frame).validateBuildProgress,
	FrameBuildResult:         (*Frame).validateBuildResult,
	FrameDeployProgress:      (*Frame).validateDeployProgress,
	FrameDeployResult:        (*Frame).validateDeployResult,
	FrameDeployLog:           (*Frame).validateDeployLog,
	FrameDiscover:            (*Frame).validateDiscover,
	FrameDiscoverResult:      (*Frame).validateDiscoverResult,
	FrameJoinNetworks:        (*Frame).validateJoinNetworks,
	FrameJoinNetworksResult:  (*Frame).validateJoinNetworksResult,
	FrameGatewayRoutes:       (*Frame).validateGatewayRoutes,
	FrameGatewayRoutesResult: (*Frame).validateGatewayRoutesResult,
	FrameStackTeardown:       (*Frame).validateStackTeardown,
	FrameStackTeardownResult: (*Frame).validateStackTeardownResult,
	FrameUpdate:              (*Frame).validateUpdate,
	FrameAssignUpgrade:       (*Frame).validateAssignUpgrade,
	FrameUpgradeProgress:     (*Frame).validateUpgradeProgress,
	FrameUpgradeResult:       (*Frame).validateUpgradeResult,
	FrameUninstall:           (*Frame).validateNothing,
	FrameLogsRequest:         (*Frame).validateLogsRequest,
	FrameLogsChunk:           (*Frame).validateLogsChunk,
	FrameLogsEnd:             (*Frame).validateID,
	FrameLogsCancel:          (*Frame).validateID,
	FrameHarnessDial:         (*Frame).validateID,
	FrameHarnessDialRefused:  (*Frame).validateHarnessDialRefused,
	FrameT3PairTokenRequest:  (*Frame).validateID,
	FrameT3PairToken:         (*Frame).validateT3PairToken,
	FrameGitClone:            (*Frame).validateGitClone,
	FrameGitCloneResult:      (*Frame).validateGitCloneResult,
	FrameRestart:             (*Frame).validateID,
	FrameRestartResult:       (*Frame).validateID,
	FrameInstallTool:         (*Frame).validateInstallTool,
	FrameInstallToolResult:   (*Frame).validateID,
	FrameGitIdentity:         (*Frame).validateGitIdentity,
	FrameGitIdentityResult:   (*Frame).validateID,
	FrameFacts:               (*Frame).validateFacts,
	FrameContainerEvent:      (*Frame).validateContainerEvent,
	FrameContainerStates:     (*Frame).validateContainerStates,
	FrameLog:                 (*Frame).validateLog,
	FrameRequestCounts:       (*Frame).validateRequestCounts,
	FrameMachineMetrics:      (*Frame).validateMachineMetrics,
	FrameMetricsWanted:       (*Frame).validateNothing,
	FrameSecretsChanged:      (*Frame).validateSecretsChanged,
	FrameShellRun:            (*Frame).validateShellRun,
	FrameShellCancel:         (*Frame).validateID,
	FrameContainerRun:        (*Frame).validateContainerRun,
	FrameStackSleep:          (*Frame).validateStackTeardown,
	FrameStackWake:           (*Frame).validateStackTeardown,
	FrameStackSleepResult:    (*Frame).validateID,
	FrameStackStop:           (*Frame).validateStackTeardown,
	FrameStackStopResult:     (*Frame).validateID,
	FrameImageRequest:        (*Frame).validateID,
	FrameImageBuild:          (*Frame).validateImageBuild,
	FrameImageBuilt:          (*Frame).validateID,
	FrameImageCancel:         (*Frame).validateDeployID,
	FrameImageSend:           (*Frame).validateID,
	FrameImageLoad:           (*Frame).validateDeployID,
	FrameBuildPlan:           (*Frame).validateBuildPlan,
	FrameBuildPlanned:        (*Frame).validateID,
	FrameShellOutput:         (*Frame).validateLogsChunk,
	FrameShellResult:         (*Frame).validateShellResult,
	FrameTerminalOpen:        (*Frame).validateTerminalOpen,
	FrameContainerTerminal:   (*Frame).validateContainerTerminal,
	FrameRunRules:            (*Frame).validateRunRules,
	FrameRunRulesResult:      (*Frame).validateID,
	FrameDatabaseDump:        (*Frame).validateDatabaseDump,
	FrameDatabaseDumpResult:  (*Frame).validateID,
	FrameImageScan:           (*Frame).validateImageScan,
	FrameImageScanResult:     (*Frame).validateID,
	FrameImageScanClear:      (*Frame).validateNothing,
}

// ErrUnknownFrame marks a frame type this build does not know: a newer peer's, to skip rather than end the connection over.
var ErrUnknownFrame = errors.New("unknown frame type")

// shortened is f with its texts cut, for one the server would close the connection over.
func (f Frame) shortened() Frame {
	const most = 8 << 10
	f.Error, _ = cutToWire(f.Error, most)
	f.Log, _ = cutToWire(f.Log, most)
	if f.BuildPlan != nil {
		f.BuildPlan, f.Error = nil, "Railpack's answer about the repository is too long to send"
	}
	return f
}

// Validate checks the fields required by the frame's type; unknown types and malformed values return ErrInvalid.
func (f *Frame) Validate() error {
	if f.Type == "" {
		return fmt.Errorf("%w: frame type is required", apperrs.ErrInvalid)
	}
	validate, ok := frameValidators[f.Type]
	if !ok {
		return fmt.Errorf("%w: %w %q", apperrs.ErrInvalid, ErrUnknownFrame, f.Type)
	}
	return validate(f)
}

// validateNothing accepts frames whose type is the whole message: the connection already names the runner.
func (f *Frame) validateNothing() error {
	return nil
}

func (f *Frame) validateAssignBuild() error {
	if f.ID == "" || f.Repo == "" || f.Ref == "" {
		return fmt.Errorf("%w: assign_build requires id, repo and ref", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateAssignDeploy() error {
	if f.ID == "" || f.Service == "" || (f.Image == "" && f.ComposeFile == "") {
		return fmt.Errorf("%w: assign_deploy requires id, service and an image or a compose file", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateCancel() error {
	if f.ID == "" {
		return fmt.Errorf("%w: cancel requires id", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateBuildProgress() error {
	if f.ID == "" || f.Step < 1 || f.Total < f.Step {
		return fmt.Errorf("%w: build_progress requires id and 1 <= step <= total", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateBuildResult() error {
	if f.ID == "" || !oneOf(f.Status, BuildStatusSuccess, BuildStatusFailed) {
		return fmt.Errorf("%w: build_result requires id and a valid status", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateDeployProgress() error {
	if f.ID == "" || !oneOf(f.Phase, DeployPhasePulling, DeployPhaseStarting, DeployPhaseHealthy) {
		return fmt.Errorf("%w: deploy_progress requires id and a valid phase", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateDeployResult() error {
	if f.ID == "" || !oneOf(f.Status, DeployStatusHealthy, DeployStatusFailed) {
		return fmt.Errorf("%w: deploy_result requires id and a valid status", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateDeployLog() error {
	if f.ID == "" || f.Log == "" || !oneOf(f.Phase, LogPhaseCheckout, LogPhaseBuild, LogPhaseDeploy) {
		return fmt.Errorf("%w: deploy_log requires id, log and a valid phase", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateDiscover() error {
	if f.ID == "" {
		return fmt.Errorf("%w: discover requires id", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateJoinNetworks() error {
	if f.GatewayContainer == "" || len(f.JoinNetworks) == 0 {
		return fmt.Errorf("%w: join_networks requires gateway_container and at least one network", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateDiscoverResult() error {
	if f.ID == "" {
		return fmt.Errorf("%w: discover_result requires id", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateJoinNetworksResult() error {
	if f.GatewayContainer == "" {
		return fmt.Errorf("%w: join_networks_result requires gateway_container", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateGatewayRoutes() error {
	if f.GatewayContainer == "" || f.GatewayRoutes == "" {
		return fmt.Errorf("%w: gateway_routes requires gateway_container and gateway_routes", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateGatewayRoutesResult() error {
	if f.GatewayContainer == "" {
		return fmt.Errorf("%w: gateway_routes_result requires gateway_container", apperrs.ErrInvalid)
	}
	return nil
}

// slugPattern is what a stack slug is derived to; the teardown refuses anything else because the slug reaches docker's argv.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func (f *Frame) validateStackTeardown() error {
	if !slugPattern.MatchString(f.StackSlug) {
		return fmt.Errorf("%w: stack_teardown requires a stack_slug of lowercase letters, digits and hyphens", apperrs.ErrInvalid)
	}
	if f.Strategy != "" && f.Strategy != "compose" && f.Strategy != "run" {
		return fmt.Errorf("%w: stack_teardown strategy must be compose or run", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateDeployID() error {
	if f.DeployID == "" {
		return fmt.Errorf("%w: %s requires a deploy_id", apperrs.ErrInvalid, f.Type)
	}
	return nil
}

func (f *Frame) validateImageBuild() error {
	if f.ID == "" || f.DeployID == "" || f.Repo == "" || f.Ref == "" {
		return fmt.Errorf("%w: image_build requires id, deploy_id, repo and ref", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateImageScan() error {
	if f.ID == "" || len(f.ScanContainers) == 0 || len(f.ScanContainers) > imagescan.MaxContainers {
		return fmt.Errorf("%w: image_scan requires id and 1..%d containers", apperrs.ErrInvalid, imagescan.MaxContainers)
	}
	return nil
}

func (f *Frame) validateStackTeardownResult() error {
	if f.StackSlug == "" {
		return fmt.Errorf("%w: stack_teardown_result requires stack_slug", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateUpdate() error {
	if f.Version == "" || f.URL == "" {
		return fmt.Errorf("%w: update requires version and url", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateAssignUpgrade() error {
	if f.ID == "" || f.Version == "" {
		return fmt.Errorf("%w: assign_upgrade requires id and version", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateUpgradeProgress() error {
	if f.ID == "" || f.Log == "" {
		return fmt.Errorf("%w: upgrade_progress requires id and log", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateUpgradeResult() error {
	if f.ID == "" || !oneOf(f.Status, UpgradeStatusStarted, UpgradeStatusFailed) {
		return fmt.Errorf("%w: upgrade_result requires id and a valid status", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateLogsRequest() error {
	if f.ID == "" || f.Tail < 0 {
		return fmt.Errorf("%w: logs_request requires id and a tail of zero or more", apperrs.ErrInvalid)
	}
	if f.Target == LogTargetRunner && (f.Container != "" || f.Mask) {
		return fmt.Errorf("%w: a logs_request for the runner's own log names no container and masks nothing", apperrs.ErrInvalid)
	}
	if f.Target != "" && f.Target != LogTargetRunner {
		return fmt.Errorf("%w: logs_request target %q", apperrs.ErrInvalid, f.Target)
	}
	if f.Target == "" && f.Container == "" {
		return fmt.Errorf("%w: logs_request requires a container", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateLogsChunk() error {
	if f.ID == "" || len(f.Lines) == 0 {
		return fmt.Errorf("%w: %s requires id and lines", apperrs.ErrInvalid, f.Type)
	}
	for _, l := range f.Lines {
		if !oneOf(l.Stream, LogStreamStdout, LogStreamStderr) {
			return fmt.Errorf("%w: %s line stream %q", apperrs.ErrInvalid, f.Type, l.Stream)
		}
	}
	return nil
}

func (f *Frame) validateHarnessDialRefused() error {
	if f.ID == "" || f.Error == "" {
		return fmt.Errorf("%w: harness_dial_refused requires id and error", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateT3PairToken() error {
	if f.ID == "" || (f.Token == "") == (f.Error == "") {
		return fmt.Errorf("%w: t3_pair_token requires id and either token or error", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateBuildPlan() error {
	if f.ID == "" || f.Repo == "" || f.Ref == "" {
		return fmt.Errorf("%w: build_plan requires id, repo and ref", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateGitClone() error {
	if f.ID == "" || f.Repo == "" || f.Path == "" {
		return fmt.Errorf("%w: git_clone requires id, repo and path", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateGitCloneResult() error {
	if f.ID == "" || (f.Path == "") == (f.Error == "") {
		return fmt.Errorf("%w: git_clone_result requires id and either path or error", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateFacts() error {
	if f.Facts == nil || !oneOf(f.Facts.T3.State, T3Answering, T3NotRunning, T3Missing, T3NotLoopback, T3Installing) {
		return fmt.Errorf("%w: facts requires facts with a valid T3 Code state", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateContainerEvent() error {
	if f.Container == "" || !oneOf(f.Action, ContainerActionDie, ContainerActionOOM, ContainerActionStart, ContainerActionKill, ContainerActionStop) {
		return fmt.Errorf("%w: container_event requires container and a die, oom, start, kill or stop action", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateContainerStates() error {
	if len(f.States) == 0 {
		return fmt.Errorf("%w: container_states requires states", apperrs.ErrInvalid)
	}
	for _, st := range f.States {
		if st.Container == "" || !oneOf(st.State, ContainerStateRunning, ContainerStateExited) {
			return fmt.Errorf("%w: container_states entry %q needs a container and a running or exited state", apperrs.ErrInvalid, st.Container)
		}
	}
	return nil
}

func (f *Frame) validateLog() error {
	if len(f.Records) == 0 || len(f.Records) > logging.MaxBatch {
		return fmt.Errorf("%w: log requires 1..%d records", apperrs.ErrInvalid, logging.MaxBatch)
	}
	return nil
}

func (f *Frame) validateRequestCounts() error {
	for _, rc := range f.Counts {
		if rc.Router == "" || rc.Requests < 0 || rc.Errors < 0 || rc.Errors > rc.Requests {
			return fmt.Errorf("%w: request_counts entry %q needs a router and 0 <= errors <= requests", apperrs.ErrInvalid, rc.Router)
		}
	}
	return nil
}

func (f *Frame) validateMachineMetrics() error {
	m := f.Metrics
	if m == nil || m.DiskTotal <= 0 || m.DiskUsed < 0 || m.DiskUsed > m.DiskTotal || m.MemoryUsed < 0 || m.MemoryUsed > m.MemoryTotal {
		return fmt.Errorf("%w: machine_metrics needs a disk total above 0 and each used amount within its total", apperrs.ErrInvalid)
	}
	if len(f.Stats) > MaxContainerStats {
		return fmt.Errorf("%w: machine_metrics carries at most %d containers", apperrs.ErrInvalid, MaxContainerStats)
	}
	if slices.ContainsFunc(f.Stats, outOfBounds) {
		return fmt.Errorf("%w: a container stat needs a name of 1 to %d bytes, CPU within %d millicores and memory within a limit of 1 byte to 1 PiB",
			apperrs.ErrInvalid, maxContainerNameLen, maxContainerMillicores)
	}
	return nil
}

func outOfBounds(c ContainerStat) bool {
	return c.Name == "" || len(c.Name) > maxContainerNameLen || c.CPUMillicores < 0 || c.CPUMillicores > maxContainerMillicores ||
		c.MemoryLimit <= 0 || c.MemoryLimit > maxContainerMemory || c.MemoryUsed < 0 || c.MemoryUsed > c.MemoryLimit
}

func (f *Frame) validateSecretsChanged() error {
	if len(f.SecretChanges) == 0 || len(f.SecretChanges) > maxSecretChangeStacks {
		return fmt.Errorf("%w: secrets_changed requires 1..%d stacks", apperrs.ErrInvalid, maxSecretChangeStacks)
	}
	for _, c := range f.SecretChanges {
		if c.Slug == "" || len(c.Variables) == 0 || len(c.Variables) > maxSecretChangeNames {
			return fmt.Errorf("%w: secrets_changed entry %q needs a slug and 1..%d variables", apperrs.ErrInvalid, c.Slug, maxSecretChangeNames)
		}
		for _, v := range c.Variables {
			if v == "" || len(v) > maxSecretNameLen {
				return fmt.Errorf("%w: secrets_changed entry %q has a variable name outside 1..%d characters", apperrs.ErrInvalid, c.Slug, maxSecretNameLen)
			}
		}
	}
	return nil
}

func (f *Frame) validateID() error {
	if f.ID == "" {
		return fmt.Errorf("%w: %s requires id", apperrs.ErrInvalid, f.Type)
	}
	return nil
}

// ParseFrame decodes and validates a frame; the single deserialization entry point on both sides.
func ParseFrame(data []byte) (*Frame, error) {
	var f Frame
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("decode frame: %w", err)
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

// Encode validates and serializes the frame, so protocol bugs surface at the call site, not on the peer.
func (f *Frame) Encode() ([]byte, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encode frame: %w", err)
	}
	return data, nil
}

func oneOf(v string, opts ...string) bool {
	for _, o := range opts {
		if v == o {
			return true
		}
	}
	return false
}

func (f *Frame) validateInstallTool() error {
	if f.ID == "" || f.Tool == "" {
		return fmt.Errorf("%w: install_tool requires id and tool", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateGitIdentity() error {
	if f.ID == "" || (f.GitName == "" && f.GitEmail == "") {
		return fmt.Errorf("%w: git_identity requires id and git_name or git_email", apperrs.ErrInvalid)
	}
	return nil
}

// Shells a shell_run may name; empty is the computer's default (bash, else sh, or pwsh, else powershell on Windows).
var shellNames = []string{"", "bash", "sh", "pwsh", "powershell"}

func (f *Frame) validateShellRun() error {
	if f.ID == "" || strings.TrimSpace(f.Script) == "" {
		return fmt.Errorf("%w: shell_run requires id and script", apperrs.ErrInvalid)
	}
	if !slices.Contains(shellNames, f.Shell) {
		return fmt.Errorf("%w: shell_run shell %q", apperrs.ErrInvalid, f.Shell)
	}
	if f.TimeoutSeconds < 1 || f.TimeoutSeconds > MaxShellTimeoutSeconds {
		return fmt.Errorf("%w: shell_run timeout must be 1 to %d seconds", apperrs.ErrInvalid, MaxShellTimeoutSeconds)
	}
	return nil
}

func (f *Frame) validateContainerRun() error {
	if f.Container == "" || strings.HasPrefix(f.Container, "-") {
		return fmt.Errorf("%w: container_run requires a container", apperrs.ErrInvalid)
	}
	return f.validateShellRun()
}

func (f *Frame) validateShellResult() error {
	if f.ID == "" || !oneOf(f.Status, ShellStatusSucceeded, ShellStatusFailed, ShellStatusTimedOut, ShellStatusCancelled, ShellStatusRefused) {
		return fmt.Errorf("%w: shell_result requires id and a status", apperrs.ErrInvalid)
	}
	return nil
}

func (f *Frame) validateContainerTerminal() error {
	if f.Container == "" || strings.HasPrefix(f.Container, "-") {
		return fmt.Errorf("%w: container_terminal requires a container", apperrs.ErrInvalid)
	}
	return f.validateTerminalOpen()
}

func (f *Frame) validateTerminalOpen() error {
	if f.ID == "" {
		return fmt.Errorf("%w: terminal_open requires id", apperrs.ErrInvalid)
	}
	if f.Cols < 1 || f.Cols > 1000 || f.Rows < 1 || f.Rows > 1000 {
		return fmt.Errorf("%w: terminal_open size must be 1 to 1000 columns and rows", apperrs.ErrInvalid)
	}
	return nil
}
