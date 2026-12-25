package deploy

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

type Status string

const (
	StatusPending Status = "pending"
	StatusRunning Status = "running"
	StatusHealthy Status = "healthy"
	StatusFailed  Status = "failed"
)

type Strategy string

const (
	StrategyCompose Strategy = "compose"
	StrategyRun     Strategy = "run"
)

// Kind distinguishes a repo-driven build from a plain image deploy.
type Kind string

const (
	KindDeploy Kind = "deploy"
	KindBuild  Kind = "build"
)

// defaultComposePath is applied to a compose-strategy stack with no explicit compose file.
const defaultComposePath = "docker-compose.yml"

// defaultStackRoot is the checkout root deploy.requested carries; the runner handler swaps in the machine's own at dispatch.
const defaultStackRoot = "/data/nexul"

// DeployFilter narrows a deploy list to one stack (by id or by name), one status, one workspace's projects, or a mix;
// an empty field narrows nothing.
type DeployFilter struct {
	// IDs keeps only these deploys; empty keeps all.
	IDs         []string
	StackID     string
	Service     string
	Status      Status
	WorkspaceID string
}

// DeployScope is what access lets a stack or deploy list show: everything with All, otherwise the stacks in ProjectIDs
// but those in Denied, the stacks in Allowed, and with Anywhere a stack outside every project or a deleted one's
// deploys (ADR 0079), those of an instance stack only on a machine in Machines, the machines the caller sees, or any with AllMachines (ADR 0151).
// Allowed and Denied name base stacks, whose branch deployments follow them (ADR 0148).
type DeployScope struct {
	All        bool
	ProjectIDs []string
	Allowed    []string
	Denied     []string
	Anywhere   bool
	Machines   []string
	// AllMachines is a caller who sees every machine without asking, so Machines is empty.
	AllMachines bool
}

type Deploy struct {
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`
	// StackID is the deploying stack's id.
	StackID string `json:"stack_id"`
	// ServiceID is a deprecated alias for StackID, kept on the wire for one release so existing consumers keep working.
	ServiceID string   `json:"service_id,omitempty"`
	Service   string   `json:"service"`
	Target    string   `json:"target"`
	Image     string   `json:"image"`
	Status    Status   `json:"status"`
	Strategy  Strategy `json:"strategy"`
	// Address is the container's address on its docker network, reported by the runner at start.
	Address string `json:"address,omitempty"`
	Ref     string `json:"ref,omitempty"`
	// Commit is empty until the runner reports it, and for an image deploy.
	Commit string `json:"commit,omitempty"`
	// Repository is the owner/name a build was started from; empty for an image and for a deploy from before it was kept.
	Repository string `json:"repository,omitempty"`
	// BuiltWith is empty but for a stack set to build without a Dockerfile: "railpack <version>", or "dockerfile" when the
	// commit had one, which goes first.
	BuiltWith string `json:"built_with,omitempty"`
	// TriggeredBy/RuleID/RuleName/TicketID/PRNumber record who/what triggered the deploy.
	TriggeredBy string    `json:"triggered_by,omitempty"`
	RuleID      string    `json:"rule_id,omitempty"`
	RuleName    string    `json:"rule_name,omitempty"`
	TicketID    string    `json:"ticket_id,omitempty"`
	PRNumber    int       `json:"pr_number,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// fullCommit is a git commit in full; a deploy a push started has it as its ref.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// builtCommit is the commit d built, "" when it recorded none: a branch it was asked for has moved on since.
func (d *Deploy) builtCommit() string {
	if d.Commit == "" && fullCommit.MatchString(d.Ref) {
		return d.Ref
	}
	return d.Commit
}

// LogLine is one line of a deploy's checkout, build, or deploy output; TS is unix milliseconds and Seq is the
// insertion order that breaks ties between lines stamped in the same millisecond.
type LogLine struct {
	Seq   int64  `json:"seq"`
	TS    int64  `json:"ts"`
	Phase string `json:"phase"`
	Text  string `json:"text"`
}

// DeployRequest is the input to Service.Deploy: the stack plus a pre-built Image or a Ref to build from.
type DeployRequest struct {
	StackID string `json:"stack_id"`
	// ServiceID is a deprecated alias for StackID, accepted so callers on the old field name keep working.
	ServiceID string `json:"service_id,omitempty"`
	Image     string `json:"image,omitempty"`
	Ref       string `json:"ref,omitempty"`
	// TriggeredBy/RuleID/RuleName/TicketID/PRNumber record who/what started this deploy.
	TriggeredBy string `json:"triggered_by,omitempty"`
	RuleID      string `json:"rule_id,omitempty"`
	RuleName    string `json:"rule_name,omitempty"`
	TicketID    string `json:"ticket_id,omitempty"`
	PRNumber    int    `json:"pr_number,omitempty"`
	// reuseImage is the deploy a rollback goes back to, when what it built is still what its commit would build.
	reuseImage string
}

// WaitingPush is the newest push of a stack that came while DeployID, a deploy of the stack, was under way.
type WaitingPush struct {
	StackID  string
	Ref      string
	RuleName string
	DeployID string
	// Missed is that it waited while its workspace was archived, WorkspaceArchived that it still does.
	Missed            bool
	WorkspaceArchived bool
	Since             time.Time
}

// normalize folds the deprecated ServiceID alias into StackID; called once, at the top of Service.Deploy.
func (r *DeployRequest) normalize() {
	if r.StackID == "" {
		r.StackID = r.ServiceID
	}
}

// Validate rejects a request missing the stack.
func (r DeployRequest) Validate() error {
	if strings.TrimSpace(r.StackID) == "" {
		return fmt.Errorf("%w: stack is required", apperrs.ErrInvalid)
	}
	return nil
}

// validateSource holds a deploy to what its stack deploys: a template's compose file alone, any other an image or a ref.
func (r DeployRequest) validateSource(stack *Stack) error {
	named := strings.TrimSpace(r.Image) != "" || strings.TrimSpace(r.Ref) != ""
	if stack.ComposeFile == "" && !named {
		return fmt.Errorf("%w: image or ref is required", apperrs.ErrInvalid)
	}
	if stack.ComposeFile != "" && named {
		return fmt.Errorf("%w: stack %q was made from a template and deploys its compose file; send neither image nor ref", apperrs.ErrInvalid, stack.Name)
	}
	return nil
}

// dnsLabelMaxLen fits both a DNS label (RFC 1035) and a container name with the base stack name.
const dnsLabelMaxLen = 63

// nameToken matches a lowercase Docker/DNS-safe token, the shape a rule's explicit NameSuffix must satisfy.
var nameToken = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// Slug converts arbitrary text into a deterministic, DNS/Docker-safe token; maxLen caps it for a container/DNS name.
// Used both for a branch deploy's clone suffix and for a stack's slug, derived once from its name at creation.
func Slug(text string, maxLen int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if maxLen > 0 && len(s) > maxLen {
		s = strings.Trim(s[:maxLen], "-")
	}
	return s
}

// BranchDeployRule maps a branch pattern to a network, hostname template, and clone suffix (DerivesClone/CloneSuffix).
type BranchDeployRule struct {
	Pattern          string `json:"pattern"`
	DockerNetwork    string `json:"docker_network"`
	HostnameTemplate string `json:"hostname_template,omitempty"`
	NameSuffix       string `json:"name_suffix,omitempty"`
	// Port is the container port HostnameTemplate exposes; required whenever HostnameTemplate is set.
	Port int `json:"port,omitempty"`
	// ExposeAll gives a copy a hostname for each service the stack exposes, not only the one on Port.
	ExposeAll bool `json:"expose_all,omitempty"`
	// Overrides replace the base stack's env values in this rule's branch deployments only.
	Overrides map[string]string `json:"overrides,omitempty"`
	// SleepAfterMinutes stops each copy of this rule once its hostnames saw no request for that long, until the next one
	// (ADR 0420); 0 is never.
	// RequireLogin lets only a signed-in person who may read the stack through to this rule's copies (ADR 0422).
	RequireLogin bool `json:"require_login,omitempty" jsonschema:"True when a copy of this rule opens only for a signed-in member who may read the stack."`
	// LoginUnsaid is that a save left RequireLogin out, which then keeps the stored rule's; it is never stored.
	LoginUnsaid       bool `json:"-"`
	SleepAfterMinutes int  `json:"sleep_after_minutes,omitempty" jsonschema:"Idle minutes until a copy of this rule sleeps; absent for never."`
}

// Validate rejects a rule that cannot be evaluated or saved.
func (r BranchDeployRule) Validate() error {
	if strings.TrimSpace(r.Pattern) == "" {
		return fmt.Errorf("%w: branch deploy rule pattern is required", apperrs.ErrInvalid)
	}
	if strings.Count(r.Pattern, "*") > 1 {
		return fmt.Errorf("%w: branch deploy rule pattern %q must have at most one wildcard", apperrs.ErrInvalid, r.Pattern)
	}
	if idx := strings.IndexByte(r.Pattern, '*'); idx >= 0 && idx != len(r.Pattern)-1 {
		return fmt.Errorf("%w: branch deploy rule pattern %q must use a single trailing wildcard", apperrs.ErrInvalid, r.Pattern)
	}
	if strings.TrimSpace(r.DockerNetwork) == "" {
		return fmt.Errorf("%w: branch deploy rule %q requires a docker network", apperrs.ErrInvalid, r.Pattern)
	}
	if r.NameSuffix != "" {
		if r.IsWildcard() {
			return fmt.Errorf("%w: wildcard branch deploy rule %q always uses the branch slug; leave name suffix empty", apperrs.ErrInvalid, r.Pattern)
		}
		if !nameToken.MatchString(r.NameSuffix) {
			return fmt.Errorf("%w: branch deploy rule name suffix %q must be lowercase alphanumeric with hyphens", apperrs.ErrInvalid, r.NameSuffix)
		}
	}
	if r.HostnameTemplate != "" && r.Port <= 0 {
		return fmt.Errorf("%w: branch deploy rule %q's hostname template requires a port", apperrs.ErrInvalid, r.Pattern)
	}
	if r.ExposeAll && (r.HostnameTemplate == "" || !r.DerivesClone()) {
		return fmt.Errorf("%w: branch deploy rule %q can expose every service only on its own copy, with a hostname template", apperrs.ErrInvalid, r.Pattern)
	}
	if err := errors.Join(r.validateSleep(), r.validateLogin()); err != nil {
		return err
	}
	return r.validateOverrides()
}

// validateOverrides rejects overrides on an in-place rule, whose deployment is the base stack itself.
func (r BranchDeployRule) validateOverrides() error {
	if len(r.Overrides) == 0 {
		return nil
	}
	if !r.DerivesClone() {
		return fmt.Errorf("%w: branch deploy rule %q deploys the base stack in place, so it cannot override its settings; set a name suffix or edit the base stack's env", apperrs.ErrInvalid, r.Pattern)
	}
	for k := range r.Overrides {
		if strings.TrimSpace(k) == "" {
			return fmt.Errorf("%w: branch deploy rule %q has an override with an empty key", apperrs.ErrInvalid, r.Pattern)
		}
	}
	return checkReferences(r.Overrides)
}

// checkReferences rejects the first malformed secret reference among env values, in name order.
func checkReferences(env map[string]string) error {
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if err := secretref.Check(k, env[k]); err != nil {
			return err
		}
	}
	return nil
}

// ApplyOverrides returns base's env with the rule's overrides on top; base itself is never modified.
func (r BranchDeployRule) ApplyOverrides(base map[string]string) map[string]string {
	if len(r.Overrides) == 0 {
		return base
	}
	env := make(map[string]string, len(base)+len(r.Overrides))
	maps.Copy(env, base)
	maps.Copy(env, r.Overrides)
	return env
}

// IsWildcard reports whether the pattern ends in a single trailing wildcard.
func (r BranchDeployRule) IsWildcard() bool { return strings.HasSuffix(r.Pattern, "*") }

// Matches reports whether branch satisfies the rule's pattern.
func (r BranchDeployRule) Matches(branch string) bool {
	if !r.IsWildcard() {
		return r.Pattern == branch
	}
	return strings.HasPrefix(branch, strings.TrimSuffix(r.Pattern, "*"))
}

// DerivesClone reports whether the rule spawns a derived stack record vs. redeploying the base stack in place.
func (r BranchDeployRule) DerivesClone() bool {
	return r.IsWildcard() || r.NameSuffix != ""
}

// CloneSuffix returns the "<base>-<suffix>" a derived clone is named with; only meaningful if DerivesClone.
func (r BranchDeployRule) CloneSuffix(branch string) string {
	if r.IsWildcard() {
		return Slug(branch, dnsLabelMaxLen)
	}
	return r.NameSuffix
}

// HostnameLabel slugs the part a wildcard matched (feature/dot.test under feature/* is dot-test), else the whole branch.
func (r BranchDeployRule) HostnameLabel(branch string) string {
	if r.IsWildcard() {
		if label := Slug(strings.TrimPrefix(branch, strings.TrimSuffix(r.Pattern, "*")), dnsLabelMaxLen); label != "" {
			return label
		}
	}
	return Slug(branch, dnsLabelMaxLen)
}

// BuildSource is the repo-backed build config on a stack; RepoOwner/RepoName alone redeploys the last image.
type BuildSource struct {
	RepoOwner   string `json:"repo_owner,omitempty"`
	RepoName    string `json:"repo_name,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Dockerfile  string `json:"dockerfile,omitempty"`
	ComposePath string `json:"compose_path,omitempty"`
	// Railpack, when set, builds a repository that has neither file (ADR 0540).
	Railpack *RailpackBuild `json:"railpack,omitempty"`
}

// Buildable reports how to build is set, vs. an "image-only" source matching branch-deploy pushes only.
func (bs *BuildSource) Buildable() bool {
	return bs != nil && (bs.Dockerfile != "" || bs.ComposePath != "" || bs.Railpack != nil)
}

// repository is the owner/name it builds from, empty when it names none.
func (bs *BuildSource) repository() string {
	if bs == nil || bs.RepoOwner == "" || bs.RepoName == "" {
		return ""
	}
	return bs.RepoOwner + "/" + bs.RepoName
}

// Stack is a deploy stack definition: a workload on one machine, with a strategy, owned by one project or, for
// the instance's own infrastructure like a gateway, by no project. A stack owns the observed Container rows its
// deploys started.
type Stack struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	// Slug is derived once from Name at creation (lowercase, [a-z0-9-], runs collapsed, trimmed); unique per Machine.
	// It is the compose project name and the default network is "<slug>_default"; a run stack's container is "<slug>".
	Slug string `json:"slug"`
	// Machine names the machine whose runner pool dispatch routes this stack to.
	Machine string `json:"machine"`
	// ContainersMachine is where an imported stack's containers were left when it moved before its first deploy (ADR 0480).
	ContainersMachine string `json:"-"`
	// BuildMachine names the machine that builds a repo-driven stack's images and hands them over; empty builds on Machine.
	BuildMachine string   `json:"build_machine,omitempty" jsonschema:"The machine that builds its images, when that is not the one it runs on."`
	Strategy     Strategy `json:"strategy"`
	// ComposePath is the compose file's path relative to the repo (compose strategy only); defaults to docker-compose.yml.
	ComposePath string            `json:"compose_path,omitempty"`
	Env         map[string]string `json:"env,omitempty" jsonschema:"Environment variables. Only someone who can write the stack is sent the values; an event and a reader's read carry the keys with empty values."`
	// EnvMasked is set when the env and rule override values were emptied for this read; never stored.
	EnvMasked bool `json:"env_masked,omitempty" jsonschema:"True when the values of env and of the branch deploy rules' overrides were withheld, so every value is empty and only the keys are real."`
	// DockerNetwork is the network the container joins (run strategy only; compose reads its own).
	DockerNetwork string `json:"docker_network,omitempty"`
	// Ports are host→container mappings for the run strategy, used by entry-path services like a reverse proxy.
	Ports []string `json:"ports,omitempty"`
	// Mounts are host→container bind mounts for the run strategy, used by entry-path services needing host access.
	Mounts []string `json:"mounts,omitempty"`
	// Command overrides the image's default command for the run strategy (cloudflared needs `tunnel run`).
	Command []string `json:"command,omitempty"`
	// Template names the bundled service template the stack was made from; it goes once a repository is attached.
	Template string `json:"template,omitempty" jsonschema:"The bundled service template the stack was made from, such as postgres; empty for any other stack."`
	// ComposeFile is that template's compose file as it was then, which each deploy sends the runner (ADR 0370).
	ComposeFile string `json:"-"`
	// BuildSource, when set, makes this a repo-driven stack.
	BuildSource *BuildSource `json:"build_source,omitempty"`
	// BranchDeployRules only apply on a base stack; a clone never carries its own rules.
	BranchDeployRules []BranchDeployRule `json:"branch_deploy_rules,omitempty"`
	// EnvLost and RulesLost are set when Env or BranchDeployRules reads empty because it was sealed under another auth
	// secret, as after a restore without the old one; the stored value stays until a new one is saved over it.
	EnvLost   bool `json:"-"`
	RulesLost bool `json:"-"`
	// DerivedFrom is the base stack's id for a branch deployment's clone; empty for a base stack.
	DerivedFrom string `json:"derived_from,omitempty"`
	// Branch is the source branch this clone tracks; empty unless DerivedFrom is set.
	Branch string `json:"branch,omitempty"`
	// RequireLogin is a branch copy's own, set from its rule alone, so that removing the rule leaves a copy closed.
	RequireLogin bool `json:"require_login,omitempty" jsonschema:"True for a branch deployment whose hostnames ask for a Nexul sign-in first."`
	// Managed is false until a build source is attached (UpdateStack flips it) — an unmanaged stack has no repo to build or deploy from.
	Managed bool `json:"managed"`
	// CrashTickets opens a ticket in the stack's project when one of its services crashes; only a stack with a project may switch it on.
	CrashTickets bool `json:"crash_tickets,omitempty" jsonschema:"True when a service crashing opens a ticket in the stack's project."`
	// CrashNoticeConversationID is the channel a crash, an error-rate episode and their recoveries are posted to.
	CrashNoticeConversationID string `json:"crash_notice_conversation_id,omitempty" jsonschema:"The channel of the stack's workspace that each crash, error-rate episode and recovery is posted to; empty posts nowhere."`
	// CrashNoticeBotID is the bot of that conversation the notices post as; empty posts them as the instance.
	CrashNoticeBotID string `json:"crash_notice_bot_id,omitempty" jsonschema:"A bot of that conversation the notices post as; empty posts them as the instance."`
	// ErrorRate is the stack's error-rate rule; a stack that predates it, or a client that omits it, gets the defaults, off.
	ErrorRate ErrorRateRule `json:"error_rate" jsonschema:"The stack's error-rate rule: off until switched on."`
	// SecretsChanged names the variables a runner's secret check found changed in the secrets manager since the stack's last deploy; never stored by a stack write.
	SecretsChanged []string  `json:"secrets_changed,omitempty" jsonschema:"The names of the variables whose secret changed in the secrets manager since the last deploy, so the stack needs a redeploy; names only, never a value or a reference. The next successful deploy, retry or rollback clears it."`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// The error-rate rule's defaults and the bounds its numbers are held to.
const (
	defaultErrorPercent     = 5.0
	defaultErrorMinutes     = 5
	defaultErrorMinRequests = 20
	// maxErrorMinutes is the longest window a rule reads, the hour of counts a stack page shows.
	maxErrorMinutes     = requestWindowMinutes
	maxErrorMinRequests = 1_000_000
)

// ErrorRateRule trips when the share of 5xx answers over the last Minutes minutes is above Percent with at least
// MinRequests requests, and ends once each of those minutes has stayed at or under it.
type ErrorRateRule struct {
	Enabled     bool    `json:"enabled" jsonschema:"True when the rule is watching the stack."`
	Percent     float64 `json:"percent" jsonschema:"The share of 5xx answers, in percent, above which the rule trips; 5 by default." minimum:"0.1" maximum:"100"`
	Minutes     int     `json:"minutes" jsonschema:"How many minutes the share is read over, and how long it must stay under the limit to recover; 5 by default." minimum:"1" maximum:"60"`
	MinRequests int     `json:"min_requests" jsonschema:"The fewest requests in those minutes for the rule to trip, so a single failure at night wakes nobody; 20 by default." minimum:"1"`
}

// WithDefaults fills a number left at zero with its default; zero is never a stored rule number.
func (r ErrorRateRule) WithDefaults() ErrorRateRule {
	if r.Percent == 0 {
		r.Percent = defaultErrorPercent
	}
	if r.Minutes == 0 {
		r.Minutes = defaultErrorMinutes
	}
	if r.MinRequests == 0 {
		r.MinRequests = defaultErrorMinRequests
	}
	return r
}

// Validate holds the rule's numbers to sane bounds.
func (r ErrorRateRule) Validate() error {
	if r.Percent < 0.1 || r.Percent > 100 {
		return fmt.Errorf("%w: the error-rate limit must be between 0.1 and 100 percent", apperrs.ErrInvalid)
	}
	if r.Minutes < 1 || r.Minutes > maxErrorMinutes {
		return fmt.Errorf("%w: the error-rate window must be between 1 and %d minutes", apperrs.ErrInvalid, maxErrorMinutes)
	}
	if r.MinRequests < 1 || r.MinRequests > maxErrorMinRequests {
		return fmt.Errorf("%w: the error-rate request floor must be between 1 and %d requests", apperrs.ErrInvalid, maxErrorMinRequests)
	}
	return nil
}

// validateAlerts holds crash tickets and notices to a stack in a project, and a notice bot to its conversation.
func (s *Stack) validateAlerts() error {
	if s.CrashTickets && strings.TrimSpace(s.ProjectID) == "" {
		return fmt.Errorf("%w: crash tickets need a stack in a project, since the ticket is opened there", apperrs.ErrInvalid)
	}
	if s.CrashNoticeConversationID != "" && strings.TrimSpace(s.ProjectID) == "" {
		return fmt.Errorf("%w: crash notices need a stack in a project, since the conversation is in its workspace", apperrs.ErrInvalid)
	}
	if s.CrashNoticeBotID != "" && s.CrashNoticeConversationID == "" {
		return fmt.Errorf("%w: a crash notice bot needs the conversation it posts in", apperrs.ErrInvalid)
	}
	return nil
}

// DefaultNetwork returns the docker network the stack's own containers join: DockerNetwork for a run
// stack, or compose's own project network ("<slug>_default") for a compose stack (spec §2).
func (s *Stack) DefaultNetwork() string {
	if s.Strategy == StrategyRun {
		return s.DockerNetwork
	}
	return s.Slug + "_default"
}

// Validate enforces the stack contract.
func (s *Stack) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("%w: stack name is required", apperrs.ErrInvalid)
	}
	if err := s.validateAlerts(); err != nil {
		return err
	}
	if err := s.ErrorRate.WithDefaults().Validate(); err != nil {
		return err
	}
	if s.BuildSource != nil && strings.TrimSpace(s.ProjectID) == "" {
		return fmt.Errorf("%w: a stack that builds from a repository belongs to that repository's project", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(s.Machine) == "" {
		return fmt.Errorf("%w: machine is required", apperrs.ErrInvalid)
	}
	if err := s.validateStrategy(); err != nil {
		return err
	}
	if err := s.validateBuildSource(); err != nil {
		return err
	}
	if s.BuildMachine != "" && s.BuildSource == nil {
		return fmt.Errorf("%w: a build machine is for a stack that builds from a repository", apperrs.ErrInvalid)
	}
	if err := checkReferences(s.Env); err != nil {
		return err
	}
	return s.validateBranchDeployRules()
}

func (s *Stack) validateBuildSource() error {
	bs := s.BuildSource
	if bs == nil {
		return nil
	}
	if strings.TrimSpace(bs.RepoOwner) == "" || strings.TrimSpace(bs.RepoName) == "" {
		return fmt.Errorf("%w: build source requires a repository", apperrs.ErrInvalid)
	}
	if bs.Railpack == nil {
		return nil
	}
	return bs.Railpack.Validate()
}

// validateStrategy checks the fields the chosen deploy Strategy requires.
func (s *Stack) validateStrategy() error {
	switch s.Strategy {
	case StrategyCompose:
		// ComposePath defaults to docker-compose.yml (applyStackDefaults), so nothing further is required here.
	case StrategyRun:
		if strings.TrimSpace(s.DockerNetwork) == "" {
			return fmt.Errorf("%w: docker network is required for the run strategy", apperrs.ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: unsupported deploy strategy %q", apperrs.ErrInvalid, s.Strategy)
	}
	return nil
}

// validateBranchDeployRules rejects a wildcard rule on a stack with no build source to deploy from.
func (s *Stack) validateBranchDeployRules() error {
	for _, r := range s.BranchDeployRules {
		if err := r.Validate(); err != nil {
			return err
		}
		if r.IsWildcard() && s.BuildSource == nil {
			return fmt.Errorf("%w: wildcard branch deploy rule %q requires the stack to have a build source", apperrs.ErrInvalid, r.Pattern)
		}
	}
	return nil
}

// ServiceStatus is a container's observed lifecycle state.
type ServiceStatus string

const (
	ServiceStatusPending ServiceStatus = "pending"
	ServiceStatusRunning ServiceStatus = "running"
	ServiceStatusHealthy ServiceStatus = "healthy"
	ServiceStatusExited  ServiceStatus = "exited"
	ServiceStatusStopped ServiceStatus = "stopped"
)

// Declared is the compose/run parse's view of a service, before anything has been observed running.
type Declared struct {
	Image   string   `json:"image,omitempty"`
	Build   string   `json:"build,omitempty"`
	Ports   []string `json:"ports,omitempty"`
	EnvKeys []string `json:"env_keys,omitempty"`
}

// Network is one docker network a container joined, with its address on it (reported by the runner).
type Network struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// Container is one observed container belonging to a Stack: a compose service, or a run stack's single
// container. This is the domain's "service" entity in spec vocabulary and on the wire (JSON, HTTP routes);
// it is named Container in Go to avoid clashing with the use-case type Service in this same package.
// Created pending at stack creation from the parse (Declared); updated from every observation report.
type Container struct {
	ID      string `json:"id"`
	StackID string `json:"stack_id"`
	// Name is the compose service name; a run stack's single service is named after the stack's slug.
	Name          string        `json:"name"`
	Declared      Declared      `json:"declared"`
	ContainerName string        `json:"container_name,omitempty"`
	Image         string        `json:"image,omitempty"`
	Status        ServiceStatus `json:"status"`
	Networks      []Network     `json:"networks,omitempty"`
	Ports         []string      `json:"ports,omitempty"`
	ObservedAt    time.Time     `json:"observed_at,omitempty"`
	// Healthcheck is whether the container has a healthcheck, which a deploy needs to swap it; nil until a runner says.
	Healthcheck *bool `json:"healthcheck,omitempty"`
	// StoppedAt is when someone stopped it by hand, by its machine's clock, zero otherwise. Status reads stopped meanwhile, and
	// what it was before once it is started again.
	StoppedAt time.Time `json:"-"`
}
