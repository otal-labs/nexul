package runner

import (
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

type Runner struct {
	ID        string
	Name      string
	Version   string
	LastSeen  time.Time
	Connected bool
	CreatedAt time.Time
	// MachineID is the machine this runner belongs to (issue 05); empty until its first connect resolves one.
	MachineID string
	// OwnerUserID and ComputerID make a personal runner (ADR 0146); both empty on a deploy runner.
	OwnerUserID string
	ComputerID  string
	// EnrolledBy is who made the install command a deploy runner enrolled with; empty from before, and for instance.
	EnrolledBy string
	// Managers is each secrets manager's state as the runner last reported it on connect; empty when it holds no token.
	Managers []ManagerState
}

// The secrets manager states a runner reports are the ones every process reports (ADR 0181).
const (
	ManagerReady         = secretref.ManagerReady
	ManagerTokenRejected = secretref.ManagerTokenRejected
	ManagerUnreachable   = secretref.ManagerUnreachable
)

// ManagerState is one secrets manager's state on a runner.
type ManagerState = secretref.ManagerState

// Personal reports whether the runner belongs to a person's computer, which never takes deploy work.
func (r *Runner) Personal() bool {
	return r.OwnerUserID != "" || r.ComputerID != ""
}

// RunnerView is the product-facing runner record; running_job is always present, null when idle for a stable contract.
type RunnerView struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Version    string      `json:"version"`
	Connected  bool        `json:"connected"`
	LastSeen   time.Time   `json:"last_seen"`
	RunningJob *RunningJob `json:"running_job"`
	// Shell is whether the connected runner's own switch lets it run commands: ShellOn or ShellOff; empty while it is
	// offline or from a runner older than the report.
	Shell string `json:"shell,omitempty"`
	// Machine is the name of the machine this runner belongs to (issue 05); empty if unresolved.
	Machine string `json:"machine,omitempty"`
	// Managers is the secrets managers the runner reported, each with its state; empty when it holds no token.
	Managers []ManagerState `json:"managers"`
}

// RunningJob is the job a runner is executing right now, or nil when idle.
type RunningJob struct {
	ID      string      `json:"id"`
	Kind    RequestKind `json:"kind"`
	Service string      `json:"service,omitempty"`
	// TriggeredBy is who started the job; StartedAt is when the hub assigned it to this runner.
	TriggeredBy string    `json:"triggered_by,omitempty"`
	StartedAt   time.Time `json:"started_at,omitzero"`
	// OtherStack is a deploy the caller may not read: the runner is busy, and nothing says with whose.
	OtherStack bool `json:"other_stack,omitempty"`
}

// EnrollmentCode is a stored one-time code: bound to the runner name it enrolls and, optionally, its machine; a
// personal code is bound to its person and computer instead (ADR 0146).
type EnrollmentCode struct {
	// ID names the code to its maker; the hash never leaves the server.
	ID          string
	CodeHash    string
	Name        string
	Machine     string
	OwnerUserID string
	ComputerID  string
	// EnrolledBy is who made the code, copied to the runner it enrolls.
	EnrolledBy string
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

// Personal reports whether the code enrolls a personal runner.
func (e *EnrollmentCode) Personal() bool {
	return e.OwnerUserID != "" || e.ComputerID != ""
}

// Credential is a runner's stored credential; a removed runner's stays behind revoked.
type Credential struct {
	RunnerID   string
	RunnerName string
	CreatedAt  time.Time
	Revoked    bool
}

// Enrollment is a freshly minted code with the one-line install commands that carry it; a computer's code travels
// inside its signed Token instead.
type Enrollment struct {
	ID        string          `json:"id"`
	Code      string          `json:"code"`
	Token     string          `json:"token,omitempty"`
	ExpiresAt time.Time       `json:"expires_at"`
	Commands  InstallCommands `json:"commands"`
	// StepsURL is a computer's install written out for an agent there, behind the same one-time token (ADR 0295).
	StepsURL string `json:"steps_url,omitempty"`
}

// InstallCommands are the rendered installer one-liners, one per shell.
type InstallCommands struct {
	Unix    string `json:"unix"`
	Windows string `json:"windows"`
	// Foreground is a computer's unix command for a host with no systemd; only a computer's enrollment carries one.
	Foreground string `json:"foreground,omitempty"`
}

// EnrollRequest is what a machine's installer sends to trade a code for a credential.
type EnrollRequest struct {
	// Token is a computer's signed enrollment token, from `nexul install computer`, in place of Code.
	Token     string `json:"token,omitempty"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Version   string `json:"version"`
	StackRoot string `json:"stack_root"`
	Machine   string `json:"machine"`
}

// Enrolled is the new runner's record and its credential, returned exactly once.
type Enrolled struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Machine    string `json:"machine,omitempty"`
	Credential string `json:"credential"`
}

// QueuedJob is a deploy waiting for a runner; it mirrors deploy.requested's identity for correlation.
type QueuedJob struct {
	ID      string      `json:"id"`
	Kind    RequestKind `json:"kind"`
	Service string      `json:"service,omitempty"`
	Target  string      `json:"target,omitempty"`
	// RequestedAt is when the deploy was created, which is when it began to wait; TriggeredBy is who started it.
	RequestedAt time.Time `json:"requested_at,omitzero"`
	TriggeredBy string    `json:"triggered_by,omitempty"`
	// OtherStack is a deploy the caller may not read: something waits on the machine, and nothing says whose.
	OtherStack bool `json:"other_stack,omitempty"`
}

// instanceRunnerName names the bundled runner beside the server; upgrades dispatch to it, never to a pool.
const instanceRunnerName = "instance"

// Upgrade statuses beyond UpgradeStatusStarted/UpgradeStatusFailed (protocol.go, shared with the result frame).
const (
	UpgradeStatusPending   = "pending"
	UpgradeStatusCompleted = "completed"
)

// Upgrade is one instance-upgrade record: written pending before dispatch, resolved to
// completed/failed by ResolvePendingUpgrade or UpgradeStatus's lazy check once the instance is back up.
type Upgrade struct {
	ID          string `json:"id"`
	FromVersion string `json:"from_version"`
	ToVersion   string `json:"to_version"`
	Status      string `json:"status" enum:"pending,started,completed,failed"`
	Error       string `json:"error"`
	RequestedBy string `json:"requested_by"`
	// RunnerID is the instance runner's id when the upgrade was requested.
	RunnerID  string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// unresolved reports whether u is still pending or started — "an upgrade is already in progress".
func (u *Upgrade) unresolved() bool {
	return u != nil && (u.Status == UpgradeStatusPending || u.Status == UpgradeStatusStarted)
}

// LatestRelease is the channel's newest release, as GET /api/instance/upgrade and GET /api/version both report it.
type LatestRelease struct {
	Version string `json:"version"`
	URL     string `json:"url"`
}

// UpgradeStatus is the GET /api/instance/upgrade response: the facts row plus whether an upgrade can start now.
type UpgradeStatus struct {
	Version         string         `json:"version"`
	Channel         string         `json:"channel"`
	Latest          *LatestRelease `json:"latest"`
	UpdateAvailable bool           `json:"update_available"`
	CanUpgrade      bool           `json:"can_upgrade"`
	// Reason is non-empty exactly when CanUpgrade is false.
	Reason  string   `json:"reason"`
	Upgrade *Upgrade `json:"upgrade"`
	// OldRunMasking is nil on an instance with no runs from before Nexul masked their secrets.
	OldRunMasking *OldRunMasking `json:"old_run_masking,omitempty"`
}

// OldRunMasking is how far the one pass that hides secrets in old runs, agent replies and Nexul's own lines about a failed run has come (ADR 0573).
type OldRunMasking struct {
	Done          bool `json:"done"`
	RowsChecked   int  `json:"rows_checked"`
	RowsChanged   int  `json:"rows_changed"`
	SecretsMasked int  `json:"secrets_masked"`
	// RowsSkipped are the rows that could not be written, left as they were; the log names each.
	RowsSkipped int        `json:"rows_skipped"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
}

// UpgradeBlockedError is RequestUpgrade's can_upgrade-is-false outcome; it wraps apperrs.ErrConflict so the
// HTTP adapter's generic error mapping still lands on 409, while Reason carries the body the spec wants.
type UpgradeBlockedError struct {
	Reason string
}

func (e *UpgradeBlockedError) Error() string { return e.Reason }
func (e *UpgradeBlockedError) Unwrap() error { return apperrs.ErrConflict }
