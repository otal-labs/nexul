package deploy

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// ProjectStore validates a stack's project and build-source repo against the workspace domain (ADR 0017).
type ProjectStore interface {
	ProjectExists(ctx context.Context, projectID string) (bool, error)
	// AttachedRepo is a repository of the project as it is attached there, whatever capitals it is asked for with; empty when
	// the project has none of that name.
	AttachedRepo(ctx context.Context, projectID, owner, name string) (attachedOwner, attachedName string, err error)
	// LinkRepo attaches a repository to a project; linking one already attached is a no-op.
	LinkRepo(ctx context.Context, projectID, owner, name string) error
	// RepoElsewhere reports whether a repository is attached to a project of another workspace than projectID's.
	RepoElsewhere(ctx context.Context, projectID, owner, name string) (bool, error)
	// IsTestsRepo reports a project's tests repository, which never builds a stack or deploys.
	IsTestsRepo(ctx context.Context, owner, name string) (bool, error)
	// WorkspaceOf is the workspace a project belongs to.
	WorkspaceOf(ctx context.Context, projectID string) (string, error)
}

// GatewayLookup is the dns seam checking a rule's network has a gateway before its hostname template resolves (ADR 0017).
type GatewayLookup interface {
	NetworkHasGateway(ctx context.Context, dockerNetwork string) (bool, error)
	// NetworkHasProxy is whether that gateway is a proxy, which can ask for a sign-in and wake a copy.
	NetworkHasProxy(ctx context.Context, dockerNetwork string) (bool, error)
}

// HostnameRoute sends a hostname to a port of one of a stack's containers.
type HostnameRoute struct {
	Hostname    string
	ContainerID string
	Port        int
}

// ExposureManager is the dns seam for exposing/unexposing a stack's hostnames.
type ExposureManager interface {
	// EnsureExposures routes each of want, the branch rule's own hostname first, through dockerNetwork's gateway. It must be
	// idempotent, and replaces the rule's earlier hostname, not one a person added.
	EnsureExposures(ctx context.Context, stack *Stack, dockerNetwork string, want []HostnameRoute) error
	// HostnamesOf lists the hostnames routed to a stack, oldest first.
	HostnamesOf(ctx context.Context, stackID string) ([]HostnameRoute, error)
	// TunnelHostnames lists the hostnames a tunnel sends to these stacks: their exposures, and a tunnel's own hostname that names one
	// of containers, their names on Docker's networks.
	TunnelHostnames(ctx context.Context, stackIDs, containers []string) ([]string, error)
	// GatewayMachines lists the machines whose proxy gateways route a hostname to these stacks.
	GatewayMachines(ctx context.Context, stackIDs []string) ([]string, error)
	// RemoveExposures releases every hostname routed to a stack, whose containers these are; it can hold several.
	RemoveExposures(ctx context.Context, stack *Stack, containers []*Container) error
}

// GatewayJoin is the dns seam resolving the gateway already serving a stack's own network, so a deploy's
// last step can rejoin it; found is false when no gateway currently serves it.
type GatewayJoin interface {
	GatewayForStackNetwork(ctx context.Context, machine, network string) (gatewayContainer string, found bool, err error)
	// RoutedContainerIDs lists the containers (services.id) some exposure routes a hostname to.
	RoutedContainerIDs(ctx context.Context) ([]string, error)
}

// SecretReaders is the runner seam a deploy with secret references asks which managers a machine's runners can read.
type SecretReaders interface {
	// ManagersOn lists the managers, by scheme, that some deploy runner on the named machine last reported ready or
	// unreachable, online or not (every deploy runner for an empty machine); a runner whose token was rejected, or that
	// holds none, adds nothing.
	ManagersOn(ctx context.Context, machine string) ([]string, error)
}

// Service is the deploy use-case layer (ADR 0019): stacks, their observed containers, deploy executions, and the
// status_changed consumer.
type Service struct {
	repo        Repo
	stacks      StackRepo
	stackTurns  turns.Turns // by stack id: its definition is changed one change after the other
	services    ServiceRepo
	projects    ProjectStore
	gateways    GatewayLookup
	exposures   ExposureManager
	machines    MachineLookup
	readers     SecretReaders
	discoverer  MachineDiscoverer
	adopter     GatewayAdopter
	gatewayJoin GatewayJoin
	logs        LogSource
	shells      ContainerShells
	gate        Gate
	stackMoved  func()
	// stackReaders is who can read a stack; see SetStackReaders.
	stackReaders func(ctx context.Context, stack Stack) ([]string, error)
	now          func() time.Time
	outages      OutageRepo
	desk         TicketDesk
	crashLinks   CrashTicketRepo
	notices      NoticeDesk
	watchers     StackWatchRepo
	requests     *requestState
	stats        *statsState
	errorRates   ErrorRateRepo
	checks       CheckRepo
	probe        Prober
	instanceURL  func(context.Context) (string, error)
	checkWake    chan struct{}
	jobs         JobRepo
	jobRunner    JobRunner
	jobWake      chan struct{}
	// jobsFrom is when this process began to run jobs: one due earlier was missed by no fault of its runner.
	jobsFrom      time.Time
	machineOnline func(machine string) bool
	// logins asks for a sign-in in front of branch copies (ADR 0422).
	logins *previewLogins
	// databases backs up and restores the databases of template stacks (ADR 0505).
	databases *databaseWiring
	// sleeps stops idle branch copies and wakes them (ADR 0420).
	sleeps *sleepWiring
	// left stops what a stack that moved left on its old machine (ADR 0593).
	left *leftWiring
	// scans looks what a stack runs up in the list of known vulnerabilities (ADR 0545).
	scans *scanWiring
	// unanswered and settleFrom are the scheduler's own: the uptime checks nothing answered since episodes were last
	// settled, and when they are first settled after a start.
	unanswered map[string]bool
	settleFrom time.Time
	// outageMu serializes changes of outages and degraded episodes with their timers; recoveries are the waits in flight.
	outageMu   sync.Mutex
	recoveries map[string]*recovery
	// crashed are the containers that crashed during each open outage, by recoveryKey, true once one was started again or stopped by hand.
	crashed map[string]map[string]bool
	// degraded are containers that run while their healthcheck fails (ADR 0601), and reports the whole reports still coming in, by machine.
	degraded DegradedRepo
	reports  map[string]*machineReport
	// containerMarks holds the oom, kill and stop events a following die is read against, by kind, stack and container.
	containerMarks map[string]time.Time
	// runbooks are the docs linked as each stack's steps, and runbookAccess who may read them.
	runbooks      RunbookRepo
	runbookDocs   runbookDocs
	runbookAccess RunbookAccess
	// episodes reads outages and error-rate episodes as timelines, and runAccess which play runs a caller may read.
	episodes  EpisodeRepo
	runAccess RunAccess
	// statusPages are projects' public status pages, and statusCache what strangers last read of each.
	statusPages StatusPageRepo
	statusCache *statusCache
	// savingStatus has a project's status page saved one save after the other, so it never has two addresses.
	savingStatus turns.Turns
	// retros writes an episode's retrospective into a doc.
	retros RetrospectiveDocs
	// ownership picks a new crash or error ticket's developer (ADR 0276); codeOwners caches what CODEOWNERS says.
	ownership  OwnershipRepo
	people     People
	codeOwners *codeOwnersCache
	// catalog derives each stack's scorecard and catalog row (ADR 0292).
	catalog CatalogRepo
	// campaigns keeps each stack's last scorecard and the campaigns over them (ADR 0356); campaignMu files one ticket a stack.
	campaigns      CampaignRepo
	campaignAccess CampaignAccess
	campaignMu     sync.Mutex
	// onCall are projects' on-call rotations and the pages their outages sent (ADR 0390).
	onCall OnCallRepo
	// credentials are stacks' own access to Nexul (ADR 0520).
	credentials CredentialRepo
	// adding has what a limit counts, a workspace's checks and a stack's jobs and runbooks, counted and added one after the other.
	adding turns.Turns
	// pushMu keeps a deploy from ending between a push's look for one under way and the push being kept.
	pushMu sync.Mutex
}

// Gate is the permission check a stack or deploy passes before the caller touches it (the access domain, ADR 0042).
type Gate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	// RequireStack checks action on a stack of projectID through the rules on stackID, a branch deployment's base.
	RequireStack(ctx context.Context, projectID, stackID string, action permissions.Action) error
	RequireAnywhere(ctx context.Context, action permissions.Action) error
	// CallerStacks is what a stack or deploy list in workspaceID, or every one when empty, filters by for action; all is
	// true for every project's stacks.
	CallerStacks(ctx context.Context, workspaceID string, action permissions.Action) (reach permissions.StackReach, all bool, err error)
	// RequireMachine checks a machine action by id; a machine the caller can't see is not found (ADR 0151).
	RequireMachine(ctx context.Context, machineID string, action permissions.Action) error
	// RequireMachineNamed checks a machine a person types by name, answering a machine they can't see as it does a name
	// no machine bears; RequireMachineOfStack checks the one a stack they found carries, not found when they can't see it.
	RequireMachineNamed(ctx context.Context, name string, action permissions.Action) error
	RequireMachineOfStack(ctx context.Context, name string, action permissions.Action) error
	// CallerMachines is the ids of the machines the caller sees, for a list of instance stacks to filter by; all is true
	// when they see every one without asking.
	CallerMachines(ctx context.Context) (machineIDs []string, all bool, err error)
}

// SetGate wires the permission check; unset, only the server's own calls pass.
func (s *Service) SetGate(g Gate) { s.gate = g }

// SetStackMoved wires what runs once a stack has changed project, where other rules decide who reads it.
func (s *Service) SetStackMoved(moved func()) { s.stackMoved = moved }

// SetStackReaders wires who can read a stack: the audience of its deleted event, asked before the delete takes the
// stack's rules with it. Unset, that event's live frame reaches nobody.
func (s *Service) SetStackReaders(readers func(ctx context.Context, stack Stack) ([]string, error)) {
	s.stackReaders = readers
}

// requireIn checks action where a stack lives: its project's workspace, or any workspace for one outside every
// project, the instance's own gateways (ADR 0079).
func (s *Service) requireIn(ctx context.Context, projectID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	if projectID == "" {
		return s.gate.RequireAnywhere(ctx, action)
	}
	return s.gate.RequireProject(ctx, projectID, action)
}

// requireStack checks action on stack: an instance stack anywhere (ADR 0079), a project's through its rules, a branch
// deployment's through its base stack's (ADR 0148).
func (s *Service) requireStack(ctx context.Context, stack *Stack, action permissions.Action) error {
	if s.gate == nil || stack.ProjectID == "" {
		if err := s.requireIn(ctx, stack.ProjectID, action); err != nil {
			return err
		}
		return s.requireInstanceStack(ctx, stack, action)
	}
	return s.gate.RequireStack(ctx, stack.ProjectID, ruleStackID(stack), action)
}

// requireInstanceStack adds what a stack outside every project takes beside its area: seeing it is See on its machine
// and dns:read, and a stack missing either is not found; editing or deploying it is Deploy to and dns:write (ADR 0151).
func (s *Service) requireInstanceStack(ctx context.Context, stack *Stack, action permissions.Action) error {
	if s.gate == nil || stack.ProjectID != "" {
		return nil
	}
	if !reads(action) {
		return s.requireAim(ctx, "", stack.Machine)
	}
	if err := s.gate.RequireMachineOfStack(ctx, stack.Machine, permissions.MachinesSee); err != nil {
		return err
	}
	err := s.gate.RequireAnywhere(ctx, permissions.DNSRead)
	if permissions.Refused(err) {
		return fmt.Errorf("%w: stack %s", apperrs.ErrNotFound, stack.ID)
	}
	return err
}

// reads is whether action only looks at a stack or a deploy.
func reads(action permissions.Action) bool {
	return action == permissions.StacksRead || action == permissions.StacksLogs || action == permissions.DeploysRead
}

// requireAim takes Deploy to on the machine something is aimed at, and dns:write too for an instance stack, beside the
// stack checks the caller already passed.
func (s *Service) requireAim(ctx context.Context, projectID, machine string) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	if err := s.gate.RequireMachineNamed(ctx, machine, permissions.MachinesDeploy); err != nil {
		return err
	}
	if projectID != "" {
		return nil
	}
	return s.gate.RequireAnywhere(ctx, permissions.DNSWrite)
}

// ruleStackID is the stack whose rules reach stack: its base for a branch deployment, else itself.
func ruleStackID(stack *Stack) string {
	if stack.DerivedFrom != "" {
		return stack.DerivedFrom
	}
	return stack.ID
}

// loadStack fetches a stack the caller may act on with action.
func (s *Service) loadStack(ctx context.Context, id string, action permissions.Action) (*Stack, error) {
	stack, err := s.stacks.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireStack(ctx, stack, action); err != nil {
		return nil, err
	}
	return stack, nil
}

// loadForUpdate fetches the stack an update replaces; the caller needs stacks:write on it, whose own rule beats the
// project's (ADR 0148), and in the project it moves to.
func (s *Service) loadForUpdate(ctx context.Context, stack *Stack) (*Stack, error) {
	existing, err := s.loadStack(ctx, stack.ID, permissions.StacksWrite)
	if err != nil {
		return nil, err
	}
	// What makes a branch copy one is not the caller's to change, nor to leave out.
	stack.DerivedFrom, stack.Branch, stack.RequireLogin = existing.DerivedFrom, existing.Branch, existing.RequireLogin
	if existing.DerivedFrom != "" {
		stack.ProjectID = cmp.Or(stack.ProjectID, existing.ProjectID)
	}
	if err := s.keepStrategy(ctx, existing, stack); err != nil {
		return nil, err
	}
	stack.BranchDeployRules = keepLogins(existing.BranchDeployRules, stack.BranchDeployRules)
	if existing.ProjectID != stack.ProjectID {
		if err := s.requireIn(ctx, stack.ProjectID, permissions.StacksWrite); err != nil {
			return nil, err
		}
	}
	if actor, _ := identity.ActorFromCtx(ctx); len(switchedOff(existing.BranchDeployRules, stack.BranchDeployRules)) > 0 && !actor.OnOwnDevice() {
		return nil, errOpenOnOwnDevice
	}
	if err := s.requireBuildOn(ctx, existing, stack); err != nil {
		return nil, err
	}
	if existing.Machine == stack.Machine {
		return existing, nil
	}
	if err := s.requireAim(ctx, stack.ProjectID, stack.Machine); err != nil {
		return nil, err
	}
	return existing, nil
}

// keepStrategy refuses to turn a stack that has deployed from a single container to compose or back: a deploy or a delete of the
// one kind never removes the containers of the other, which would run on for ever.
func (s *Service) keepStrategy(ctx context.Context, existing, stack *Stack) error {
	if stack.Strategy == existing.Strategy {
		return nil
	}
	started, err := s.repo.HasStarted(ctx, stack.ID)
	if err != nil || !started {
		return err
	}
	return fmt.Errorf("%w: %s, or a branch copy of it, has deployed as %s, and can't change to %s: its old containers would run on beside the new ones. Make a new stack, move the hostnames to it, then delete this one",
		apperrs.ErrConflict, existing.Name, kindName(existing.Strategy), kindName(stack.Strategy))
}

func kindName(st Strategy) string {
	if st == StrategyCompose {
		return "a compose stack"
	}
	return "a single container"
}

// StrategyFixed reports whether keepStrategy would refuse another strategy.
func (s *Service) StrategyFixed(ctx context.Context, stackID string) (bool, error) {
	return s.repo.HasStarted(ctx, stackID)
}

// requireDeploy checks action on a deploy through its stack; a deleted stack's kept history is instance-level.
func (s *Service) requireDeploy(ctx context.Context, stackID string, action permissions.Action) error {
	if identity.Internal(ctx) {
		return nil
	}
	stack, err := s.stacks.GetByID(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.requireIn(ctx, "", action)
	}
	if err != nil {
		return fmt.Errorf("stack %s: %w", stackID, err)
	}
	return s.requireStack(ctx, stack, action)
}

// readsDeploys is whether a caller who reads stack may read its deploys too, a permission of their own; every answer that
// carries one beside the stack asks it.
func (s *Service) readsDeploys(ctx context.Context, stack *Stack) (bool, error) {
	return allowed(s.requireStack(ctx, stack, permissions.DeploysRead))
}

// readableDeploys keeps the deploys the caller may read.
func (s *Service) readableDeploys(ctx context.Context, ds []*Deploy) ([]*Deploy, error) {
	return permissions.Filter(ds, func(d *Deploy) string { return d.StackID }, func(stackID string) error {
		return s.requireDeploy(ctx, stackID, permissions.DeploysRead)
	})
}

// NewService wires the deploy use-cases; GatewayLookup/ExposureManager are set later, breaking a cycle with dns.
func NewService(repo Repo, stacks StackRepo, services ServiceRepo, projects ProjectStore) *Service {
	return &Service{repo: repo, stacks: stacks, services: services, projects: projects, now: time.Now}
}

// SetGatewayLookup wires the dns gateway-existence seam; unset, the gateway check on a hostname template is skipped.
func (s *Service) SetGatewayLookup(g GatewayLookup) { s.gateways = g }

// SetExposureManager wires the dns exposure seam; unset, rules never expose a hostname or clean one up.
func (s *Service) SetExposureManager(e ExposureManager) { s.exposures = e }

// SetMachineLookup wires the runner-domain machine-name seam Import uses; set after runner is constructed (ADR 0017).
func (s *Service) SetMachineLookup(m MachineLookup) { s.machines = m }

// SetSecretReaders wires the runner seam that refuses a deploy no runner on its machine can read the references of;
// unset, no deploy is refused for its references.
func (s *Service) SetSecretReaders(r SecretReaders) { s.readers = r }

// SetMachineDiscoverer wires the runner-domain discovery seam Import uses to fetch fresh observed facts (ADR 0017).
func (s *Service) SetMachineDiscoverer(d MachineDiscoverer) { s.discoverer = d }

// SetGatewayAdopter wires the dns seam Import uses to adopt a discovered cloudflared tunnel as a gateway (ADR 0017).
func (s *Service) SetGatewayAdopter(a GatewayAdopter) { s.adopter = a }

// SetGatewayJoin wires the dns gateway-rejoin seam; unset, a deploy never carries a gateway_container/
// join_networks last step.
func (s *Service) SetGatewayJoin(g GatewayJoin) { s.gatewayJoin = g }

// Deploy triggers a deploy, rejecting a second active one; the runner reports state via status_changed.
func (s *Service) Deploy(ctx context.Context, req DeployRequest) (*Deploy, error) {
	return s.start(ctx, req, "")
}

// start creates the deploy and its deploy.requested row; a retry of retryOf also writes deploy.retried beside it.
func (s *Service) start(ctx context.Context, req DeployRequest, retryOf string) (*Deploy, error) {
	req.normalize()
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("deploy %s: %w", req.StackID, err)
	}
	stack, err := s.loadStack(ctx, req.StackID, permissions.DeploysWrite)
	if err != nil {
		return nil, fmt.Errorf("deploy %s: %w", req.StackID, err)
	}
	if err := req.validateSource(stack); err != nil {
		return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
	}
	if err := errors.Join(s.requireDeployTo(ctx, stack), s.requireNoRestore(stack), stack.requireEnv()); err != nil {
		return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
	}
	if err := s.checkNotTestsRepo(ctx, stack); err != nil {
		return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
	}
	kind, repository := KindDeploy, ""
	if req.Ref != "" {
		if err := s.requireBuild(ctx, stack); err != nil {
			return nil, err
		}
		if err := s.checkRepoIsOurs(ctx, stack); err != nil {
			return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
		}
		kind, repository = KindBuild, stack.BuildSource.repository()
	}
	active, err := s.repo.HasActive(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
	}
	if active {
		return nil, fmt.Errorf("%w: stack %q %w", apperrs.ErrConflict, stack.Name, errDeployActive)
	}
	if err := s.requireReaders(ctx, stack); err != nil {
		return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
	}
	now := s.now().UTC()
	d := &Deploy{
		ID: ids.New(), StackID: stack.ID, ServiceID: stack.ID, Service: stack.Name, Target: stack.Machine,
		Image: req.Image, Ref: req.Ref, Repository: repository, Kind: kind, Status: StatusPending, Strategy: stack.Strategy,
		TriggeredBy: req.TriggeredBy, RuleID: req.RuleID, RuleName: req.RuleName,
		TicketID: req.TicketID, PRNumber: req.PRNumber,
		CreatedAt: now, UpdatedAt: now,
	}
	gatewayContainer, joinNetworks := s.resolveGatewayJoin(ctx, stack)
	requested := req.toEvent(d, stack, gatewayContainer, joinNetworks)
	if err := s.addServices(ctx, stack, &requested); err != nil {
		return nil, fmt.Errorf("deploy %s: %w", stack.Name, err)
	}
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicDeployRequested, Payload: requested}, s.updatedEvent(d, d.Status)}
	if retryOf != "" {
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeployRetried, Payload: DeployRetriedEvent{
			ID: d.ID, RetryOf: retryOf, StackID: stack.ID, Ref: req.Ref, Image: req.Image,
		}})
	}
	evts = append(evts, s.deployOfWaiting(ctx, stack, req.Ref)...)
	if err := s.repo.Create(ctx, d, evts...); err != nil {
		return nil, fmt.Errorf("create deploy: %w", err)
	}
	return d, nil
}

// addServices says which services the runner swaps, or for a template's stack, which are never swapped, the volumes it makes:
// a swap runs two containers on one volume for a while, which a database or an SQLite file does not survive. For a build it
// also names the images to keep.
func (s *Service) addServices(ctx context.Context, stack *Stack, requested *DeployRequestedEvent) error {
	own, err := s.ownContainers(ctx, stack, true)
	if err != nil {
		return err
	}
	requested.OwnContainers = own
	if stack.ComposeFile == "" {
		keep, err := s.rollbackImages(ctx, stack, requested.Ref)
		requested.SwapServices, requested.KeepImages = s.routedServices(ctx, stack), keep
		return err
	}
	volumes, err := s.newVolumes(ctx, stack)
	requested.StackID, requested.NewVolumes = stack.ID, volumes
	return err
}

// ownContainers names what is the stack's own on its machine by our records: its slug, for the container or the whole compose
// project of that name, once a deploy has started it there, and what an import found there. A delete claims only what the records
// say of that very machine, since what it removes by mistake is gone; a deploy, which would refuse what worked before, claims in
// doubt (ADR 0603). Never nil.
func (s *Service) ownContainers(ctx context.Context, stack *Stack, deploying bool) ([]string, error) {
	started, err := s.repo.StartedOn(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	containers, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	was := s.surelyHere
	if deploying {
		was = s.maybeHere
	}
	own := []string{}
	for _, on := range started {
		here, err := was(ctx, stack, on)
		if err != nil {
			return nil, err
		}
		if here {
			own = append(own, stack.Slug)
			break
		}
	}
	// Once a deploy has started some, the containers on record are those, and an import's only where the stack was first.
	if len(started) > 0 && (!deploying || stack.ContainersMachine == "") {
		return own, nil
	}
	names, last := importedNames(stack, containers)
	here, err := was(ctx, stack, StartedOn{Machine: cmp.Or(stack.ContainersMachine, stack.Machine), Last: last})
	if err != nil || !here {
		return own, err
	}
	own = append(own, names...)
	slices.Sort(own)
	return slices.Compact(own), nil
}

// importedNames are what claims the containers an import found, and when they were last seen.
func importedNames(stack *Stack, containers []*Container) (names []string, last time.Time) {
	for _, c := range containers {
		if c.ObservedAt.After(last) {
			last = c.ObservedAt
		}
		if c.ContainerName == "" {
			continue
		}
		names = append(names, c.ContainerName)
		// So compose names what belongs to a project: the import took all of it, and later compose versions name it anew.
		if stack.Strategy == StrategyCompose && (strings.HasPrefix(c.ContainerName, stack.Slug+"-") || strings.HasPrefix(c.ContainerName, stack.Slug+"_")) {
			names = append(names, stack.Slug)
		}
	}
	return names, last
}

// surelyHere reports whether the record is of the machine the stack is on now, by its name and not from before it was enrolled:
// a name can be given to another host once its machine is removed.
func (s *Service) surelyHere(ctx context.Context, stack *Stack, on StartedOn) (bool, error) {
	if on.Machine != stack.Machine || s.machines == nil {
		return on.Machine == stack.Machine, nil
	}
	first, err := s.firstSeen(ctx, stack.Machine)
	return err == nil && !first.After(on.Last), err
}

// maybeHere reports whether the machine the stack was on may be the one it is on now. While the old one is still there, only two
// runners that say they have different Dockers are two hosts. Once it is gone, a machine first seen since is that host enrolled
// again; one that was there beside it is another host, unless the stack never moved, and then it saw its machine renamed before
// deploys followed a rename (0.3.124).
func (s *Service) maybeHere(ctx context.Context, stack *Stack, on StartedOn) (bool, error) {
	if on.Machine == stack.Machine || s.machines == nil {
		return on.Machine == stack.Machine, nil
	}
	named, err := s.machines.Named(ctx, on.Machine)
	if err != nil {
		return false, fmt.Errorf("look for machine %s: %w", on.Machine, err)
	}
	if named {
		return s.left != nil && s.left.runner.MayShareDocker(ctx, on.Machine, stack.Machine), nil
	}
	first, err := s.firstSeen(ctx, stack.Machine)
	return err == nil && (!first.Before(on.Last) || stack.ContainersMachine == ""), err
}

// firstSeen is when machine was enrolled, now for one that is not there.
func (s *Service) firstSeen(ctx context.Context, machine string) (time.Time, error) {
	first, err := s.machines.FirstSeen(ctx, machine)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.now(), nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("look for machine %s: %w", machine, err)
	}
	return first, nil
}

// newVolumes names the volumes a template's stack has never had up on its machine. Docker names them after the slug and a
// delete keeps them, so one that is there already is another stack's data, which the runner must not hand over.
func (s *Service) newVolumes(ctx context.Context, stack *Stack) ([]string, error) {
	last, err := s.repo.LastHealthy(ctx, stack.ID)
	if err == nil && last.Target == stack.Machine {
		return nil, nil
	}
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, err
	}
	t, err := parseServiceTemplate(stack.Template, []byte(stack.ComposeFile))
	if err != nil {
		return nil, err
	}
	for i, v := range t.Volumes {
		t.Volumes[i] = stack.Slug + "_" + v
	}
	return t.Volumes, nil
}

// requireReaders refuses a deploy whose env holds references to a manager no runner on the stack's machine can read, so
// it fails at once instead of waiting for a runner that will never take it.
func (s *Service) requireReaders(ctx context.Context, stack *Stack) error {
	manager, err := s.unreadManager(ctx, stack)
	if err != nil || manager == "" {
		return err
	}
	return fmt.Errorf("%w: %w on %s can read %s references", apperrs.ErrConflict, errNoReader, cmp.Or(stack.Machine, "any machine"), manager)
}

// unreadManager names the first secrets manager of stack's env that no runner on its machine reads, "" for none.
func (s *Service) unreadManager(ctx context.Context, stack *Stack) (string, error) {
	managers := secretref.Schemes(stack.Env)
	if s.readers == nil || len(managers) == 0 {
		return "", nil
	}
	readable, err := s.readers.ManagersOn(ctx, stack.Machine)
	if err != nil {
		return "", fmt.Errorf("secret managers on %s: %w", stack.Machine, err)
	}
	for _, m := range managers {
		if !slices.Contains(readable, m) {
			return secretref.ManagerName(m), nil
		}
	}
	return "", nil
}

// Retry starts a failed deploy again on the commit it built, else its ref or image, with the stack's current settings.
func (s *Service) Retry(ctx context.Context, id, triggeredBy string) (*Deploy, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	failed, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("retry deploy %s: %w", id, err)
	}
	if err := s.requireDeploy(ctx, failed.StackID, permissions.DeploysWrite); err != nil {
		return nil, fmt.Errorf("retry deploy %s: %w", id, err)
	}
	if failed.Status != StatusFailed {
		return nil, fmt.Errorf("%w: deploy %s is %s, only a failed deploy can be retried", apperrs.ErrConflict, id, failed.Status)
	}
	if failed.StackID == "" {
		return nil, fmt.Errorf("%w: the stack of deploy %s was deleted", apperrs.ErrConflict, id)
	}
	if err := s.checkBuiltFromHere(ctx, failed); err != nil {
		return nil, fmt.Errorf("retry deploy %s: %w", id, err)
	}
	req := DeployRequest{StackID: failed.StackID, Image: failed.Image, Ref: cmp.Or(failed.Commit, failed.Ref), TriggeredBy: triggeredBy}
	stack, err := s.stacks.GetByID(ctx, failed.StackID)
	if err != nil {
		return nil, fmt.Errorf("retry deploy %s: %w", id, err)
	}
	if req.Image == "" && req.Ref == "" && stack.ComposeFile == "" {
		return nil, fmt.Errorf("%w: deploy %s did not record what it built; build and deploy a ref of the stack instead", apperrs.ErrConflict, id)
	}
	d, err := s.start(ctx, req, id)
	if err != nil {
		return nil, fmt.Errorf("retry deploy %s: %w", id, err)
	}
	return d, nil
}

// requireBuild takes what a deploy that builds needs beside requireDeployTo: a repository, and Deploy to on the build machine.
func (s *Service) requireBuild(ctx context.Context, stack *Stack) error {
	if stack.BuildSource == nil {
		return fmt.Errorf("%w: stack %q has no build source to build from", apperrs.ErrInvalid, stack.Name)
	}
	if stack.BuildMachine == "" || s.gate == nil {
		return nil
	}
	if err := s.gate.RequireMachineOfStack(ctx, stack.BuildMachine, permissions.MachinesDeploy); err != nil {
		return fmt.Errorf("deploy %s: build on %s: %w", stack.Name, stack.BuildMachine, err)
	}
	return nil
}

// requireBuildOn takes Deploy to on the build machine a stack is given: a build runs the repository's commands there.
func (s *Service) requireBuildOn(ctx context.Context, existing, stack *Stack) error {
	if stack.BuildMachine == "" || (existing != nil && existing.BuildMachine == stack.BuildMachine) {
		return nil
	}
	return s.requireAim(ctx, stack.ProjectID, stack.BuildMachine)
}

// requireDeployTo takes Deploy to on the stack's machine for a deploy a person starts, so taking them off the machine
// stops their next one; the server's own deploys pass. An instance stack took it already in requireStack.
func (s *Service) requireDeployTo(ctx context.Context, stack *Stack) error {
	if s.gate == nil || stack.ProjectID == "" {
		return nil
	}
	return s.gate.RequireMachineOfStack(ctx, stack.Machine, permissions.MachinesDeploy)
}

// requireDeployToOf is requireDeployTo for the stack a deploy ran on; a deleted stack's history has no machine to ask.
func (s *Service) requireDeployToOf(ctx context.Context, stackID string) error {
	stack, err := s.stacks.GetByID(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stack %s: %w", stackID, err)
	}
	return s.requireDeployTo(ctx, stack)
}

// rollbackTarget is the healthy deploy the stack goes back to, refused when it recorded neither an image nor a commit.
func (s *Service) rollbackTarget(ctx context.Context, stackID string) (*Deploy, error) {
	to, err := s.repo.RollbackTarget(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: the stack has no earlier healthy version to roll back to", apperrs.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if to.Image == "" && to.builtCommit() == "" {
		return nil, fmt.Errorf("%w: the last healthy deploy of %s did not record its commit; build and deploy an earlier ref instead", apperrs.ErrConflict, to.Service)
	}
	if err := s.checkBuiltFromHere(ctx, to); err != nil {
		return nil, err
	}
	return to, nil
}

// checkBuiltFromHere refuses to build d's commit again once its stack builds from another repository, which does not have it.
// A deploy that did not record its repository passes: a commit another repository lacks fails to check out, with what runs left alone.
func (s *Service) checkBuiltFromHere(ctx context.Context, d *Deploy) error {
	if d.Repository == "" || d.Image != "" || d.builtCommit() == "" {
		return nil
	}
	stack, err := s.stacks.GetByID(ctx, d.StackID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", d.StackID, err)
	}
	if now := stack.BuildSource.repository(); now != "" && !strings.EqualFold(now, d.Repository) {
		return fmt.Errorf("%w: commit %.7s is of %s, and %s builds from %s now; point it back at %s first, or build and deploy a commit of %s",
			apperrs.ErrConflict, d.builtCommit(), d.Repository, stack.Name, now, d.Repository, now)
	}
	return nil
}

// Rollback deploys the version rollbackTarget names as a normal record, so provenance tracks the acting user: its image, or for a
// stack that builds, its commit built again, since a build's image may be on another machine or gone by now (ADR 0424).
func (s *Service) Rollback(ctx context.Context, stackID, triggeredBy string) (*Deploy, error) {
	if strings.TrimSpace(stackID) == "" {
		return nil, fmt.Errorf("%w: stack is required", apperrs.ErrInvalid)
	}
	stack, err := s.loadStack(ctx, stackID, permissions.DeploysWrite)
	if err != nil {
		return nil, fmt.Errorf("rollback %s: %w", stackID, err)
	}
	to, err := s.rollbackTarget(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("rollback %s: %w", stackID, err)
	}
	if to.Image != "" {
		return s.Deploy(ctx, DeployRequest{StackID: stackID, Image: to.Image, TriggeredBy: triggeredBy})
	}
	req, how := DeployRequest{StackID: stackID, Ref: to.builtCommit(), TriggeredBy: triggeredBy}, "building it again"
	if keepsImages(stack) && !stack.UpdatedAt.After(to.CreatedAt) {
		req.reuseImage, how = to.ID, "starting its image if the machine still has it, else building it again"
	}
	d, err := s.Deploy(ctx, req)
	if err != nil {
		return nil, err
	}
	// A runner that starts the old image builds nothing, so it reports nothing here; one that builds after all overwrites it.
	if req.reuseImage != "" && to.BuiltWith != "" {
		d.BuiltWith = to.BuiltWith
		if err := s.repo.SetBuiltWith(ctx, d.ID, to.BuiltWith); err != nil {
			logging.FromCtx(ctx).Warn("what built a rollback's image not kept", "deploy_id", d.ID, "error", err)
		}
	}
	line := LogLine{TS: s.now().UnixMilli(), Text: fmt.Sprintf("rollback to commit %.7s, which deploy %s ran: %s, with the stack's settings as they are now", d.Ref, to.ID, how)}
	if to.Repository == "" {
		line.Text += fmt.Sprintf("; that deploy did not record its repository, so the commit is looked for in %s", d.Repository)
	}
	if err := s.repo.AppendLogLines(ctx, d.ID, []LogLine{line}); err != nil {
		logging.FromCtx(ctx).Warn("rollback not named in its log", "deploy_id", d.ID, "error", err)
	}
	return d, nil
}

// keepsImages is whether each build of stack leaves an image of its own on the machine: a compose file's services are built
// over the last ones.
func keepsImages(stack *Stack) bool { return stack.Strategy != StrategyCompose }

// rollbackImages names the deploys whose images a rollback would use once a build of ref is up. A branch's commit is known
// only after the checkout: it is new, or the one that runs, so both answers are in it.
func (s *Service) rollbackImages(ctx context.Context, stack *Stack, ref string) ([]string, error) {
	if ref == "" || !keepsImages(stack) {
		return nil, nil
	}
	var keep []string
	add := func(version string) (*Deploy, error) {
		d, err := s.repo.HealthyBeforeVersion(ctx, stack.ID, version)
		if errors.Is(err, apperrs.ErrNotFound) {
			return &Deploy{}, nil
		}
		if err == nil && !slices.Contains(keep, d.ID) {
			keep = append(keep, d.ID)
		}
		return d, err
	}
	newest, err := add("")
	if err != nil || newest.ID == "" {
		return nil, err
	}
	for _, version := range []string{cmp.Or(newest.Image, newest.Commit, newest.Ref), ref} {
		if _, err := add(version); err != nil {
			return nil, err
		}
	}
	return keep, nil
}

// declaredServices resolves the pending Container rows a new stack starts with, keyed by compose service name
// (matching a compose file's own `services:` map); a run stack (or any empty declared map) defaults to exactly
// one container named after the slug.
func declaredServices(stack *Stack, declared map[string]Declared) []Container {
	if len(declared) == 0 {
		declared = map[string]Declared{stack.Slug: {Ports: stack.Ports}}
	}
	if bs := stack.BuildSource; bs != nil && bs.Railpack != nil {
		only := declared[stack.Slug]
		only.Ports = []string{strconv.Itoa(bs.Railpack.Port)}
		declared = map[string]Declared{stack.Slug: only}
	}
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sort.Strings(names) // deterministic order; map iteration isn't.
	out := make([]Container, 0, len(names))
	for _, name := range names {
		out = append(out, Container{
			ID: ids.New(), StackID: stack.ID, Name: name, Declared: declared[name], Status: ServiceStatusPending,
		})
	}
	return out
}

// CreateStack persists a new stack and its pending services, rejecting a duplicate slug per machine,
// and publishes stack.created (still on the "service.created" topic). Renamed from CreateService.
func (s *Service) CreateStack(ctx context.Context, stack Stack, declared map[string]Declared) (*Stack, error) {
	stack = applyStackDefaults(stack)
	if err := stack.Validate(); err != nil {
		return nil, err
	}
	if err := limits.Name("a stack's name", stack.Name, ""); err != nil {
		return nil, err
	}
	if err := s.checkProject(ctx, &stack); err != nil {
		return nil, err
	}
	if err := s.requireCreate(ctx, stack); err != nil {
		return nil, err
	}
	if err := s.checkCrashNotice(ctx, nil, &stack); err != nil {
		return nil, err
	}
	if err := s.requireAim(ctx, stack.ProjectID, stack.Machine); err != nil {
		return nil, err
	}
	if err := s.requireBuildOn(ctx, nil, &stack); err != nil {
		return nil, err
	}
	if err := s.checkBranchDeployRules(ctx, &stack); err != nil {
		return nil, err
	}
	stack.Slug = Slug(stack.Name, dnsLabelMaxLen)
	if err := s.checkSlugUnique(ctx, &stack, ""); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	stack.ID = ids.New()
	stack.Managed = true
	stack.CreatedAt = now
	stack.UpdatedAt = now
	services := declaredServices(&stack, declared)
	evt := eventbus.OutboxEvent{
		ID:      ids.New(),
		Topic:   TopicStackCreated,
		Payload: newStackEvent(stack, services),
	}
	if err := s.stacks.CreateWith(ctx, &stack, services, evt); err != nil {
		return nil, fmt.Errorf("create stack %s: %w", stack.Name, err)
	}
	return &stack, nil
}

// requireCreate takes stacks:write where the new stack goes; a branch deployment's is its base stack's (ADR 0148).
func (s *Service) requireCreate(ctx context.Context, stack Stack) error {
	if stack.DerivedFrom == "" || stack.ProjectID == "" {
		return s.requireIn(ctx, stack.ProjectID, permissions.StacksWrite)
	}
	return s.requireStack(ctx, &stack, permissions.StacksWrite)
}

// GetStack returns a stack by id.
func (s *Service) GetStack(ctx context.Context, id string) (*Stack, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	stack, err := s.loadStack(ctx, id, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", id, err)
	}
	return s.readableBy(ctx, stack)
}

// StackFor returns the stack once the caller holds action on it, for a domain that hangs off a stack (ADR 0017).
func (s *Service) StackFor(ctx context.Context, id string, action permissions.Action) (*Stack, error) {
	return s.loadStack(ctx, id, action)
}

// StackNamed returns the one stack called name the caller reads, the one on machine when several are. A name repeats
// across machines, so several matches left are refused, never picked from.
func (s *Service) StackNamed(ctx context.Context, name, machine string) (*Stack, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("%w: stack name is required", apperrs.ErrInvalid)
	}
	stacks, err := s.stacks.ListByName(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", name, err)
	}
	stacks, err = permissions.Filter(stacks, func(st *Stack) string { return st.ID }, func(id string) error {
		_, err := s.loadStack(ctx, id, permissions.StacksRead)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", name, err)
	}
	if len(stacks) == 0 {
		return nil, fmt.Errorf("%w: stack %s", apperrs.ErrNotFound, name)
	}
	if slices.ContainsFunc(stacks, func(st *Stack) bool { return st.Machine == machine }) {
		stacks = slices.DeleteFunc(stacks, func(st *Stack) bool { return st.Machine != machine })
	}
	if len(stacks) > 1 {
		return nil, fmt.Errorf("%w: more than one stack is named %q; name the container by its service id instead", apperrs.ErrConflict, name)
	}
	return stacks[0], nil
}

// StackOn returns the stack a new one called name would collide with on machine, for the gateway provisioner's retry.
func (s *Service) StackOn(ctx context.Context, name, machine string) (*Stack, error) {
	stack, err := s.stacks.GetBySlugAndMachine(ctx, Slug(name, dnsLabelMaxLen), machine)
	if err != nil {
		return nil, fmt.Errorf("get stack %s on %s: %w", name, machine, err)
	}
	return stack, nil
}

// NameHolder is the stack that has a slug on a machine, with what a deleted stack's teardown must know of it.
type NameHolder struct {
	Stack *Stack
	// LastDeploy is the id of its newest deploy, "" before the first, and Deployed is that one of its deploys has ended.
	LastDeploy string
	Deployed   bool
	// Containers are the names its containers were last seen under.
	Containers []string
}

// HolderOf returns the stack that has slug on machine now, for the runner that is to remove a deleted stack of that name.
func (s *Service) HolderOf(ctx context.Context, slug, machine string) (*NameHolder, error) {
	stack, err := s.stacks.GetBySlugAndMachine(ctx, slug, machine)
	if err != nil {
		return nil, fmt.Errorf("get stack %s on %s: %w", slug, machine, err)
	}
	// A stack has one deploy at a time, so of its two newest only the first can still be under way.
	newest, err := s.repo.ListRecentByStackID(ctx, stack.ID, 2)
	if err != nil {
		return nil, fmt.Errorf("list deploys of stack %s: %w", stack.ID, err)
	}
	containers, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	holder := &NameHolder{Stack: stack}
	for i, d := range newest {
		if i == 0 {
			holder.LastDeploy = d.ID
		}
		holder.Deployed = holder.Deployed || d.Status == StatusHealthy || d.Status == StatusFailed
	}
	for _, c := range containers {
		if c.ContainerName != "" {
			holder.Containers = append(holder.Containers, c.ContainerName)
		}
	}
	return holder, nil
}

// EnvOf returns the environment of the stack a deploy belongs to, for the runner's dispatch.
func (s *Service) EnvOf(ctx context.Context, deployID string) (map[string]string, error) {
	d, err := s.repo.GetByID(ctx, deployID)
	if err != nil {
		return nil, fmt.Errorf("get deploy %s: %w", deployID, err)
	}
	stack, err := s.stacks.GetByID(ctx, d.StackID)
	if err != nil {
		return nil, fmt.Errorf("get stack of deploy %s: %w", deployID, err)
	}
	return stack.Env, stack.requireEnv()
}

// ListStacks returns a project's base stacks; branch deployments list separately, via ListBranchDeployments.
// An empty projectID spans every project, which the workspace-wide topology canvas needs to wire networks and
// hostnames.
func (s *Service) ListStacks(ctx context.Context, projectID string) ([]*Stack, error) {
	return s.ListScopedStacks(ctx, projectID, "")
}

// ListScopedStacks narrows to a project when given, else to a workspace's projects, else lists every base stack the
// caller reads, filtered in SQL (ADR 0140).
func (s *Service) ListScopedStacks(ctx context.Context, projectID, workspaceID string) ([]*Stack, error) {
	projectID, workspaceID = strings.TrimSpace(projectID), strings.TrimSpace(workspaceID)
	if projectID != "" {
		workspaceID = ""
	}
	scope, err := s.listScope(ctx, workspaceID, permissions.StacksRead, projectID == "" && workspaceID == "")
	if err != nil {
		return nil, fmt.Errorf("list stacks: %w", err)
	}
	stacks, err := s.stacks.ListReached(ctx, projectID, workspaceID, scope)
	if err != nil {
		return nil, fmt.Errorf("list stacks: %w", err)
	}
	readable, err := s.readableListBy(ctx, stacks, workspaceID, projectID == "" && workspaceID == "")
	if err != nil {
		return nil, fmt.Errorf("list stacks: %w", err)
	}
	return readable, nil
}

// ListedStack is a stack with its newest deploy, nil for a stack never deployed and for a caller who may not read its deploys.
type ListedStack struct {
	*Stack
	LatestDeploy *Deploy `json:"latest_deploy,omitempty"`
}

// ListStacksWithDeploy is ListScopedStacks with each stack's newest deploy, for the stacks whose deploys the caller reads.
func (s *Service) ListStacksWithDeploy(ctx context.Context, projectID, workspaceID string) ([]ListedStack, error) {
	stacks, err := s.ListScopedStacks(ctx, projectID, workspaceID)
	if err != nil {
		return nil, err
	}
	return s.withLatestDeploys(ctx, stacks, stackFilter(projectID, workspaceID))
}

// withLatestDeploys adds the newest deploy to each of the stacks a list in f answers, where the caller may read its deploys.
func (s *Service) withLatestDeploys(ctx context.Context, stacks []*Stack, f StackFilter) ([]ListedStack, error) {
	scope, err := s.stackScope(ctx, f, permissions.DeploysRead)
	if err != nil && !permissions.Refused(err) {
		return nil, fmt.Errorf("list stacks: %w", err)
	}
	var shown []string
	for _, stack := range stacks {
		if err == nil && scope.covers(stack) {
			shown = append(shown, stack.ID)
		}
	}
	latest := map[string]*Deploy{}
	if len(shown) > 0 {
		if latest, err = s.repo.LatestByStackIDs(ctx, shown); err != nil {
			return nil, fmt.Errorf("list stacks: %w", err)
		}
	}
	out := make([]ListedStack, len(stacks))
	for i, stack := range stacks {
		out[i] = ListedStack{Stack: stack, LatestDeploy: latest[stack.ID]}
	}
	return out, nil
}

// PageStacks reads one window of the base stacks the caller reads in f, filtered and paged in SQL (ADR 0140).
func (s *Service) PageStacks(ctx context.Context, f StackFilter, w paging.Window) ([]*Stack, int, error) {
	scope, err := s.stackScope(ctx, f, permissions.StacksRead)
	if err != nil {
		return nil, 0, fmt.Errorf("list stacks: %w", err)
	}
	stacks, total, err := s.stacks.Page(ctx, f, scope, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list stacks: %w", err)
	}
	readable, err := s.readableListBy(ctx, stacks, f.WorkspaceID, f.ProjectID == "" && f.WorkspaceID == "")
	if err != nil {
		return nil, 0, fmt.Errorf("list stacks: %w", err)
	}
	return readable, total, nil
}

func (s *Service) stackScope(ctx context.Context, f StackFilter, action permissions.Action) (DeployScope, error) {
	return s.listScope(ctx, f.WorkspaceID, action, f.ProjectID == "" && f.WorkspaceID == "")
}

func baseStacks(stacks []*Stack) []*Stack {
	out := make([]*Stack, 0, len(stacks))
	for _, stack := range stacks {
		if stack.DerivedFrom == "" {
			out = append(out, stack)
		}
	}
	return out
}

// ListBranchDeployments returns a base stack's live branch deployments, the accessor its API response attaches.
func (s *Service) ListBranchDeployments(ctx context.Context, baseStackID string) ([]*Stack, error) {
	if strings.TrimSpace(baseStackID) == "" {
		return nil, fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	base, err := s.loadStack(ctx, baseStackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("list branch deployments for %s: %w", baseStackID, err)
	}
	stacks, err := s.stacks.ListByDerivedFrom(ctx, baseStackID)
	if err != nil {
		return nil, fmt.Errorf("list branch deployments for %s: %w", baseStackID, err)
	}
	readable, err := s.readableBranchesBy(ctx, base, stacks)
	if err != nil {
		return nil, fmt.Errorf("list branch deployments for %s: %w", baseStackID, err)
	}
	return readable, nil
}

// BranchDeployment is a copy of a stack with the hostnames that reach it, the rule's own first, and its sleep when its
// rule lets it.
type BranchDeployment struct {
	*Stack
	Hostnames []string    `json:"hostnames,omitempty"`
	Sleep     *StackSleep `json:"sleep,omitempty"`
}

// BranchDeploymentsWithHostnames is ListBranchDeployments with each copy's hostnames and sleep.
func (s *Service) BranchDeploymentsWithHostnames(ctx context.Context, baseStackID string) ([]BranchDeployment, error) {
	copies, err := s.ListBranchDeployments(ctx, baseStackID)
	if err != nil {
		return nil, err
	}
	hostnames, err := s.hostnamesByStack(ctx, copies)
	if err != nil {
		return nil, fmt.Errorf("hostnames of the branch deployments of %s: %w", baseStackID, err)
	}
	sleeps, err := s.sleepsOf(ctx, baseStackID, copies)
	if err != nil {
		return nil, err
	}
	out := make([]BranchDeployment, len(copies))
	for i, c := range copies {
		out[i] = BranchDeployment{Stack: c, Hostnames: hostnames[c.ID], Sleep: sleeps[c.ID]}
	}
	return out, nil
}

// OrphanedCopies pages the branch copies whose stack is gone, which no stack's page lists; DeleteStack removes one.
func (s *Service) OrphanedCopies(ctx context.Context, f StackFilter, w paging.Window) ([]BranchDeployment, int, error) {
	f.Orphaned = true
	copies, total, err := s.PageStacks(ctx, f, w)
	if err != nil {
		return nil, 0, err
	}
	hostnames, err := s.hostnamesByStack(ctx, copies)
	if err != nil {
		return nil, 0, fmt.Errorf("hostnames of the copies whose stack is gone: %w", err)
	}
	out := make([]BranchDeployment, len(copies))
	for i, c := range copies {
		out[i] = BranchDeployment{Stack: c, Hostnames: hostnames[c.ID]}
	}
	return out, total, nil
}

// UpdateStackReadAt is UpdateStack for a caller who sends the stack whole as they read it at readAt: it is refused once
// someone saved it after that, since every field they left alone would go back. A zero readAt skips the check.
func (s *Service) UpdateStackReadAt(ctx context.Context, stack Stack, readAt time.Time) (*Stack, error) {
	defer s.stackTurn(stack.ID)()
	if !readAt.IsZero() {
		existing, err := s.loadStack(ctx, stack.ID, permissions.StacksWrite)
		if err != nil {
			return nil, fmt.Errorf("update stack %s: %w", stack.ID, err)
		}
		// Stored to the second, while the answer to a save carries its fraction.
		if existing.UpdatedAt.Unix() != readAt.Unix() {
			return nil, fmt.Errorf("%w: someone else just changed this stack; look at it as it is now and save again", apperrs.ErrConflict)
		}
	}
	return s.updateStack(ctx, stack)
}

// ChangeStack changes a stack the caller may write as change makes it of what is stored now. A save writes every field, so
// two changes made of the same read would each take the other's back; here the second waits and reads what the first left.
func (s *Service) ChangeStack(ctx context.Context, id string, change func(cur Stack) (Stack, error)) (*Stack, error) {
	defer s.stackTurn(id)()
	// Read for a write, so the values of its variables come with it: a masked read saved back would empty them.
	cur, err := s.loadStack(ctx, id, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("update stack %s: %w", id, err)
	}
	next, err := change(*cur)
	if err != nil {
		return nil, err
	}
	return s.updateStack(ctx, next)
}

// stackTurn holds a stack's definition for one change at a time until the function it returns is called.
func (s *Service) stackTurn(id string) (done func()) {
	return s.stackTurns.Take(id)
}

// UpdateStack validates and persists a definition change and publishes stack.updated via the outbox.
func (s *Service) UpdateStack(ctx context.Context, stack Stack) (*Stack, error) {
	defer s.stackTurn(stack.ID)()
	return s.updateStack(ctx, stack)
}

func (s *Service) updateStack(ctx context.Context, stack Stack) (*Stack, error) {
	if strings.TrimSpace(stack.ID) == "" {
		return nil, fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	stack = applyStackDefaults(stack)
	if err := stack.Validate(); err != nil {
		return nil, err
	}
	existing, err := s.loadForUpdate(ctx, &stack)
	if err != nil {
		return nil, fmt.Errorf("update stack %s: %w", stack.ID, err)
	}
	if err := limits.Name("a stack's name", stack.Name, existing.Name); err != nil {
		return nil, err
	}
	stack.BuildSource = stack.BuildSource.keepingRailpack(existing.BuildSource, stack.Strategy)
	if err := s.linkNewRepo(ctx, existing, &stack); err != nil {
		return nil, err
	}
	if err := s.checkProject(ctx, &stack); err != nil {
		return nil, err
	}
	if err := s.checkBranchDeployRules(ctx, &stack); err != nil {
		return nil, err
	}
	if err := cmp.Or(s.checkCrashNotice(ctx, existing, &stack), s.checkCredentialVariable(ctx, &stack)); err != nil {
		return nil, err
	}
	if err := s.changeErrorRate(ctx, existing, &stack); err != nil {
		return nil, err
	}
	// Slug is derived once at creation and never re-derived from a later name change (spec §2).
	stack.Slug = existing.Slug
	if err := s.checkSlugUnique(ctx, &stack, stack.ID); err != nil {
		return nil, err
	}
	if err := s.keepStored(ctx, existing, &stack); err != nil {
		return nil, err
	}
	evt := eventbus.OutboxEvent{
		ID:      ids.New(),
		Topic:   TopicStackUpdated,
		Payload: newStackEvent(stack, nil),
	}
	if err := s.saveStack(ctx, existing, &stack, evt); err != nil {
		return nil, fmt.Errorf("update stack %s: %w", stack.ID, err)
	}
	if s.stackMoved != nil && stack.ProjectID != existing.ProjectID {
		s.stackMoved()
	}
	return &stack, errors.Join(s.nameOpenTunnels(ctx, &stack), s.dropUnwantedPushes(ctx, existing, &stack))
}

// saveStack saves a definition with what its rules mean for the copies that run: those that are to ask for a sign-in do so
// before the rule says it, and those that no longer do only once it does.
func (s *Service) saveStack(ctx context.Context, existing, stack *Stack, evt eventbus.OutboxEvent) (err error) {
	closing, opening, err := s.loginChanges(ctx, existing, stack)
	if err != nil {
		return err
	}
	if err := s.closeCopies(ctx, closing); err != nil {
		return err
	}
	// Whatever comes of the save, and also when the caller has gone: a copy closed in the database alone is open.
	defer func() {
		if told := s.tellClosedCopies(context.WithoutCancel(ctx), existing, stack, opening); told != nil {
			err = errors.Join(err, fmt.Errorf("the gateway was not told which copies ask for a sign-in; save again: %w", told))
		}
	}()
	if err := s.stacks.Update(ctx, stack, evt); err != nil {
		return err
	}
	if len(opening) > 0 {
		if _, err := s.stacks.SetRequireLogin(ctx, stackIDs(opening), false); err != nil {
			return err
		}
	}
	// A push that read the old rules may have made a copy since the first look.
	late, _, err := s.loginChanges(ctx, existing, stack)
	if err != nil {
		return err
	}
	if err := s.closeCopies(ctx, late); err != nil {
		return err
	}
	s.sleepRulesChanged(ctx, existing, stack)
	return nil
}

// keepStored fills what an update never sets itself, from the stack it replaces.
func (s *Service) keepStored(ctx context.Context, existing, stack *Stack) error {
	stack.Managed = existing.Managed || stack.BuildSource != nil
	stack.Template, stack.ComposeFile = existing.Template, existing.ComposeFile
	if stack.BuildSource != nil {
		stack.Template, stack.ComposeFile = "", ""
	}
	stack.CreatedAt = existing.CreatedAt
	stack.UpdatedAt = s.now().UTC()
	stack.EnvLost = existing.EnvLost && stack.Env == nil // an empty list is one saved with none on purpose
	stack.RulesLost = existing.RulesLost && len(stack.BranchDeployRules) == 0
	var err error
	stack.ContainersMachine, err = s.containersMachine(ctx, existing, stack.Machine)
	return err
}

// linkNewRepo links the repository a stack has just been given to its project.
func (s *Service) linkNewRepo(ctx context.Context, existing, stack *Stack) error {
	bs := stack.BuildSource
	if existing.BuildSource != nil || bs == nil || bs.RepoOwner == "" || bs.RepoName == "" || s.projects == nil {
		return nil
	}
	if err := s.projects.LinkRepo(ctx, stack.ProjectID, bs.RepoOwner, bs.RepoName); err != nil {
		return fmt.Errorf("link repository %s/%s: %w", bs.RepoOwner, bs.RepoName, err)
	}
	return nil
}

// DeleteStack releases every hostname the stack holds from the tunnel/DNS first, then tears down the
// definition; deploy history is kept, its services are dropped. A managed stack's containers are removed by its
// machine's runner, which hears of the delete on service.deleted. Its branch copies go first: they are listed and torn down
// only through it.
func (s *Service) DeleteStack(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	defer s.stackTurn(id)()
	stack, err := s.loadStack(ctx, id, permissions.StacksDelete)
	if err != nil {
		return fmt.Errorf("delete stack %s: %w", id, err)
	}
	if err := s.deleteCopies(ctx, stack); err != nil {
		return err
	}
	services, err := s.services.ListByStack(ctx, id)
	if err != nil {
		return fmt.Errorf("list services for stack %s: %w", id, err)
	}
	serviceIDs := make([]string, len(services))
	for i, svc := range services {
		serviceIDs[i] = svc.ID
	}
	own, err := s.ownContainers(ctx, stack, false)
	if err != nil {
		return fmt.Errorf("delete stack %s: %w", id, err)
	}
	var payload any = StackDeletedEvent{
		ID: stack.ID, Name: stack.Name, ServiceIDs: serviceIDs, ProjectID: stack.ProjectID,
		Machine: stack.Machine, Slug: stack.Slug, Strategy: stack.Strategy, Managed: stack.Managed,
		OwnContainers: own,
	}
	if s.stackReaders != nil {
		readers, err := s.stackReaders(ctx, *stack)
		if err != nil {
			return fmt.Errorf("who reads stack %s: %w", stack.Name, err)
		}
		payload = eventbus.ToPeople(payload, readers)
	}
	var jobRuns []string
	if s.jobs != nil {
		if jobRuns, err = s.jobs.RunningOf(ctx, id); err != nil {
			return err
		}
	}
	// Once its hostnames are released the stack goes too, whether or not whoever asked still waits; last, so that none is
	// given to it in between.
	ctx = context.WithoutCancel(ctx)
	if s.exposures != nil {
		if err := s.exposures.RemoveExposures(ctx, stack, services); err != nil {
			return fmt.Errorf("remove exposures for stack %s: %w", stack.Name, err)
		}
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStackDeleted, Payload: payload}
	if err := s.stacks.Delete(ctx, id, evt); err != nil {
		return fmt.Errorf("delete stack %s: %w", id, err)
	}
	s.stopJobRuns(ctx, jobRuns)
	if err := s.services.DeleteByStack(ctx, id); err != nil {
		return fmt.Errorf("delete services for stack %s: %w", id, err)
	}
	return nil
}

// deleteCopies deletes a stack's branch copies. Callers hold the stack's turn, in which a push makes a copy.
func (s *Service) deleteCopies(ctx context.Context, stack *Stack) error {
	copies, err := s.stacks.ListByDerivedFrom(ctx, stack.ID)
	if err != nil {
		return fmt.Errorf("list the branch copies of %s: %w", stack.Name, err)
	}
	for _, c := range copies {
		if err := s.DeleteStack(ctx, c.ID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return fmt.Errorf("delete the branch copy %s: %w", c.Name, err)
		}
	}
	return nil
}

// ListServices returns a stack's observed containers.
func (s *Service) ListServices(ctx context.Context, stackID string) ([]*Container, error) {
	if strings.TrimSpace(stackID) == "" {
		return nil, fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	if _, err := s.loadStack(ctx, stackID, permissions.StacksRead); err != nil {
		return nil, fmt.Errorf("list services for stack %s: %w", stackID, err)
	}
	svcs, err := s.services.ListByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list services for stack %s: %w", stackID, err)
	}
	return svcs, nil
}

// GetService returns one observed container by id.
func (s *Service) GetService(ctx context.Context, id string) (*Container, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: service id is required", apperrs.ErrInvalid)
	}
	svc, err := s.services.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get service %s: %w", id, err)
	}
	if _, err := s.loadStack(ctx, svc.StackID, permissions.StacksRead); err != nil {
		return nil, fmt.Errorf("get service %s: %w", id, err)
	}
	return svc, nil
}

// checkProject also requires the build source's repo to belong to the project, if one is set, and gives it that spelling.
func (s *Service) checkProject(ctx context.Context, stack *Stack) error {
	if s.projects == nil || stack.ProjectID == "" {
		return nil
	}
	ok, err := s.projects.ProjectExists(ctx, stack.ProjectID)
	if err != nil {
		return fmt.Errorf("check project %s: %w", stack.ProjectID, err)
	}
	if !ok {
		return fmt.Errorf("%w: project %s does not exist", apperrs.ErrInvalid, stack.ProjectID)
	}
	if bs := stack.BuildSource; bs != nil && bs.RepoOwner != "" {
		owner, name, err := s.projects.AttachedRepo(ctx, stack.ProjectID, bs.RepoOwner, bs.RepoName)
		if err != nil {
			return fmt.Errorf("check repo %s/%s: %w", bs.RepoOwner, bs.RepoName, err)
		}
		if owner == "" {
			return fmt.Errorf("%w: repository %s/%s is not in project %s", apperrs.ErrInvalid, bs.RepoOwner, bs.RepoName, stack.ProjectID)
		}
		// A push finds the stacks of its repository by the spelling they hold.
		attached := *bs
		attached.RepoOwner, attached.RepoName = owner, name
		stack.BuildSource = &attached
	}
	return s.checkNotTestsRepo(ctx, stack)
}

// checkNotTestsRepo keeps a tests repository from ever building a stack or deploying.
func (s *Service) checkNotTestsRepo(ctx context.Context, stack *Stack) error {
	bs := stack.BuildSource
	if s.projects == nil || bs == nil || bs.RepoOwner == "" {
		return nil
	}
	tests, err := s.projects.IsTestsRepo(ctx, bs.RepoOwner, bs.RepoName)
	if err != nil {
		return fmt.Errorf("check repo %s/%s: %w", bs.RepoOwner, bs.RepoName, err)
	}
	if tests {
		return fmt.Errorf("%w: repository %s/%s is a tests repository and is never deployed", apperrs.ErrInvalid, bs.RepoOwner, bs.RepoName)
	}
	return nil
}

// checkRepoIsOurs refuses a build from a repository that was detached and is another workspace's now: the clone is let
// through as whoever it belongs to, so the stack would run that workspace's code.
func (s *Service) checkRepoIsOurs(ctx context.Context, stack *Stack) error {
	bs := stack.BuildSource
	if s.projects == nil || stack.ProjectID == "" || bs == nil || bs.RepoOwner == "" {
		return nil
	}
	elsewhere, err := s.projects.RepoElsewhere(ctx, stack.ProjectID, bs.RepoOwner, bs.RepoName)
	if err != nil {
		return fmt.Errorf("check repo %s/%s: %w", bs.RepoOwner, bs.RepoName, err)
	}
	if elsewhere {
		return fmt.Errorf("%w: repository %s/%s belongs to another workspace now; give the stack a repository of its own project", apperrs.ErrInvalid, bs.RepoOwner, bs.RepoName)
	}
	return nil
}

// CreateStackOptions are the wizard's extras on stack creation: link the build repository to the project first,
// and enqueue the first deploy at the given ref (default: the build source's branch) once the stack exists.
type CreateStackOptions struct {
	LinkRepository bool
	Deploy         bool
	Ref            string
	TriggeredBy    string
}

// CreateStackWithOptions is one wizard step server-side: link, create, deploy. Linking before creating is what
// lets a fresh repository pass CreateStack's repo-in-project check.
func (s *Service) CreateStackWithOptions(ctx context.Context, in Stack, declared map[string]Declared, opts CreateStackOptions) (*Stack, *Deploy, error) {
	if in.Template != "" {
		var err error
		if in, declared, err = fillFromTemplate(in); err != nil {
			return nil, nil, err
		}
	}
	if err := in.Validate(); err != nil {
		return nil, nil, err
	}
	if opts.LinkRepository && in.BuildSource != nil && in.BuildSource.RepoOwner != "" {
		// Linking changes the project, so the machine is checked before it, not after.
		if err := s.requireAim(ctx, in.ProjectID, in.Machine); err != nil {
			return nil, nil, err
		}
		if err := s.projects.LinkRepo(ctx, in.ProjectID, in.BuildSource.RepoOwner, in.BuildSource.RepoName); err != nil {
			return nil, nil, fmt.Errorf("link repository %s/%s: %w", in.BuildSource.RepoOwner, in.BuildSource.RepoName, err)
		}
	}
	stack, err := s.CreateStack(ctx, in, declared)
	if err != nil {
		return nil, nil, err
	}
	if !opts.Deploy {
		return stack, nil, nil
	}
	ref := opts.Ref
	if ref == "" && stack.BuildSource != nil {
		ref = stack.BuildSource.Branch
	}
	d, err := s.Deploy(ctx, DeployRequest{StackID: stack.ID, Ref: ref, TriggeredBy: opts.TriggeredBy})
	if err != nil {
		return stack, nil, fmt.Errorf("first deploy of %s: %w", stack.Name, err)
	}
	return stack, d, nil
}

// checkBranchDeployRules rejects a hostname template whose docker network has no gateway to ever satisfy it.
func (s *Service) checkBranchDeployRules(ctx context.Context, stack *Stack) error {
	if err := s.checkLoginGateways(ctx, stack); err != nil {
		return err
	}
	if s.gateways == nil {
		return nil
	}
	for _, r := range stack.BranchDeployRules {
		if r.HostnameTemplate == "" {
			continue
		}
		ok, err := s.gateways.NetworkHasGateway(ctx, r.DockerNetwork)
		if err != nil {
			return fmt.Errorf("check gateway for network %s: %w", r.DockerNetwork, err)
		}
		if !ok {
			return fmt.Errorf("%w: branch deploy rule %q's network %q has no gateway to expose %q",
				apperrs.ErrInvalid, r.Pattern, r.DockerNetwork, r.HostnameTemplate)
		}
	}
	return nil
}

// resolveGatewayJoin looks up whether a gateway already serves stack's own network, so the deploy's last step
// can rejoin it; a lookup failure just skips the step, since it must never block a
// deploy the same way a routing nicety shouldn't.
func (s *Service) resolveGatewayJoin(ctx context.Context, stack *Stack) (string, []string) {
	if s.gatewayJoin == nil {
		return "", nil
	}
	network := stack.DefaultNetwork()
	if network == "" {
		return "", nil
	}
	container, found, err := s.gatewayJoin.GatewayForStackNetwork(ctx, stack.Machine, network)
	if err != nil || !found {
		return "", nil
	}
	return container, []string{network}
}

// routedServices names the stack's services a gateway routes to, the ones a deploy swaps; a failed lookup swaps
// nothing, so the deploy restarts them as before instead of failing.
func (s *Service) routedServices(ctx context.Context, stack *Stack) []string {
	if s.gatewayJoin == nil {
		return nil
	}
	routed, err := s.gatewayJoin.RoutedContainerIDs(ctx)
	if err != nil || len(routed) == 0 {
		return nil
	}
	containers, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil
	}
	var names []string
	for _, c := range containers {
		if slices.Contains(routed, c.ID) {
			names = append(names, c.Name)
		}
	}
	return names
}

// checkSlugUnique rejects a duplicate (machine, slug) pair; excludingID lets an update keep its own slug.
func (s *Service) checkSlugUnique(ctx context.Context, stack *Stack, excludingID string) error {
	existing, err := s.stacks.GetBySlugAndMachine(ctx, stack.Slug, stack.Machine)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("check stack slug %s: %w", stack.Slug, err)
	}
	if existing.ID == excludingID {
		return nil
	}
	return fmt.Errorf("%w: stack name %q already exists on machine %s", apperrs.ErrConflict, stack.Name, stack.Machine)
}

// HandleStatusChanged is the status_changed consumer that lands the runner's terminal state on the recorded deploy.
func (s *Service) HandleStatusChanged(ctx context.Context, ev eventbus.Event) error {
	var p DeployStatusChangedEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse deploy.status_changed: %w", err))
	}
	status := Status(p.Status)
	if status != StatusHealthy && status != StatusFailed {
		return apperrs.Fatal(fmt.Errorf("%w: unknown deploy status %q", apperrs.ErrInvalid, p.Status))
	}
	if p.Error != "" {
		if err := s.logFailure(ctx, p); err != nil {
			return err
		}
	}
	if err := s.recordCheckout(ctx, p, status); err != nil {
		return err
	}
	// The containers land before the status, whose frame has open pages read them; one that can't still leaves the deploy ended.
	var unreconciled error
	if len(p.Services) > 0 {
		unreconciled = s.reconcileServices(ctx, p)
	}
	if err := s.transition(ctx, p.ID, status); err != nil {
		return err
	}
	if unreconciled != nil {
		return fmt.Errorf("reconcile services for deploy %s: %w", p.ID, unreconciled)
	}
	if status == StatusHealthy {
		s.endOutagesAfterDeploy(ctx, p)
		s.clearSecretsChanged(ctx, p.ID)
		s.awakeAfterDeploy(ctx, p.ID)
		s.scanAfter(ctx, p.ID)
		if err := s.stopLeftAfter(ctx, p.ID); err != nil {
			return errors.Join(err, s.deployPushBehind(ctx, p.ID))
		}
	}
	return s.deployPushBehind(ctx, p.ID)
}

// logFailure writes why the deploy failed as its log's last line, once: a later step that fails has the event come again.
func (s *Service) logFailure(ctx context.Context, p DeployStatusChangedEvent) error {
	line := LogLine{TS: s.now().UnixMilli(), Text: "deploy failed: " + p.Error}
	lines, err := s.repo.ListLogLines(ctx, p.ID, 0)
	if err != nil {
		return fmt.Errorf("read deploy %s log: %w", p.ID, err)
	}
	if slices.ContainsFunc(lines, func(l LogLine) bool { return l.Text == line.Text }) {
		return nil
	}
	if err := s.repo.AppendLogLines(ctx, p.ID, []LogLine{line}); err != nil {
		return fmt.Errorf("append deploy %s log: %w", p.ID, err)
	}
	return nil
}

// recordCheckout stores the commit and address the runner reported, before the status lands so that write is the
// deploy's last; a redelivered event for a deploy already in that status leaves updated_at, its live time, alone (ADR 0237).
func (s *Service) recordCheckout(ctx context.Context, p DeployStatusChangedEvent, to Status) error {
	cur, err := s.repo.GetByID(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("land deploy %s status: %w", p.ID, err)
	}
	if cur.Status == to {
		return nil
	}
	if p.Commit != "" {
		if err := s.repo.SetCommit(ctx, p.ID, p.Commit); err != nil {
			return fmt.Errorf("set deploy %s commit: %w", p.ID, err)
		}
	}
	if p.BuiltWith != "" {
		if err := s.repo.SetBuiltWith(ctx, p.ID, p.BuiltWith); err != nil {
			return fmt.Errorf("set what built deploy %s: %w", p.ID, err)
		}
	}
	if p.Address != "" {
		if err := s.repo.SetAddress(ctx, p.ID, p.Address); err != nil {
			return fmt.Errorf("set deploy %s address: %w", p.ID, err)
		}
	}
	if p.OldServes {
		if err := s.repo.SetOldServes(ctx, p.ID); err != nil {
			return fmt.Errorf("set that deploy %s left the old version up: %w", p.ID, err)
		}
	}
	return nil
}

// endOutagesAfterDeploy is best-effort: a healthy deploy has already landed, and the next runner snapshot settles
// whatever this misses.
func (s *Service) endOutagesAfterDeploy(ctx context.Context, p DeployStatusChangedEvent) {
	if s.outages == nil {
		return
	}
	d, err := s.repo.GetByID(ctx, p.ID)
	if err != nil {
		slog.Warn("outages after deploy: get deploy failed", "deploy_id", p.ID, "error", err)
		return
	}
	if err := s.recoverAfterDeploy(ctx, d.StackID, p); err != nil {
		slog.Warn("outages after deploy failed", "deploy_id", p.ID, "stack_id", d.StackID, "error", err)
	}
}

// HandleLog is the deploy.log consumer: one row per line of the runner's batch, all stamped with the batch's
// phase and time. A missing deploy is fatal, since the row is written before deploy.requested ever leaves the outbox.
func (s *Service) HandleLog(ctx context.Context, ev eventbus.Event) error {
	var p DeployLogEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse deploy.log: %w", err))
	}
	if p.ID == "" {
		return apperrs.Fatal(fmt.Errorf("%w: deploy.log requires id", apperrs.ErrInvalid))
	}
	lines := p.lines()
	if len(lines) == 0 {
		return nil
	}
	cur, err := s.repo.GetByID(ctx, p.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return apperrs.Fatal(fmt.Errorf("append deploy %s log: %w", p.ID, err))
	}
	if err != nil {
		return fmt.Errorf("append deploy %s log: %w", p.ID, err)
	}
	err = s.repo.AppendLogLines(ctx, p.ID, lines, s.updatedEvent(cur, cur.Status))
	if errors.Is(err, apperrs.ErrNotFound) {
		return apperrs.Fatal(fmt.Errorf("append deploy %s log: %w", p.ID, err))
	}
	if err != nil {
		return fmt.Errorf("append deploy %s log: %w", p.ID, err)
	}
	return nil
}

// Log returns a deploy's output after line seq after (0 for all of it), never nil, so an empty log serialises as [].
func (s *Service) Log(ctx context.Context, id string, after int64) ([]LogLine, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	lines, err := s.repo.ListLogLines(ctx, id, after)
	if err != nil {
		return nil, fmt.Errorf("list deploy %s log: %w", id, err)
	}
	return lines, nil
}

// LogTail returns the newest limit lines of a deploy's output, oldest first and never nil, with the log's full length.
func (s *Service) LogTail(ctx context.Context, id string, limit int) ([]LogLine, int, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, 0, err
	}
	lines, total, err := s.repo.ListLogTail(ctx, id, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("list deploy %s log tail: %w", id, err)
	}
	return lines, total, nil
}

// reconcileServices lands the runner's observation report onto the deploying stack's containers (spec §4 step 3):
// upsert by (stack, name) with the observed facts, and mark any existing container missing from the report as
// stopped — never deleted, save a compose stack's never-run placeholder, which becomes the report's one service. Declared
// (the compose parse's own data) is preserved from the existing row; the report only ever carries what docker observed.
func (s *Service) reconcileServices(ctx context.Context, p DeployStatusChangedEvent) error {
	d, err := s.repo.GetByID(ctx, p.ID)
	if err != nil {
		return err
	}
	if d.StackID == "" {
		return nil // the stack was deleted meanwhile, its services with it
	}
	if to := Status(p.Status); d.Status != to && !CanTransition(d.Status, to) {
		return nil // the deploy ended otherwise, which transition refuses with the reason
	}
	existing, err := s.services.ListByStack(ctx, d.StackID)
	if err != nil {
		return err
	}
	stack, err := s.stacks.GetByID(ctx, d.StackID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", d.StackID, err)
	}
	if name := GuessedService(stack, existing, p); name != "" {
		if err := s.services.Rename(ctx, existing[0].ID, name); err != nil {
			return fmt.Errorf("name placeholder service %s: %w", existing[0].Name, err)
		}
		existing[0].Name = name
	}
	byName := make(map[string]*Container, len(existing))
	for _, c := range existing {
		byName[c.Name] = c
	}
	now := s.now().UTC()
	seen := make(map[string]bool, len(p.Services))
	for _, o := range p.Services {
		seen[o.Name] = true
		c := &Container{
			ID: ids.New(), StackID: d.StackID, Name: o.Name,
			ContainerName: o.ContainerName, Image: o.Image, Status: ServiceStatus(o.Status),
			Networks: o.Networks, Ports: o.Ports, ObservedAt: now, Healthcheck: o.Healthcheck,
		}
		if prev, ok := byName[o.Name]; ok {
			c.ID = prev.ID
			c.Declared = prev.Declared
		}
		if err := s.services.Upsert(ctx, c); err != nil {
			return fmt.Errorf("upsert service %s: %w", o.Name, err)
		}
	}
	return s.retireUnseen(ctx, stack, existing, seen, now)
}

// GuessedService names the one service a report shows when the stack's only container is still its placeholder: that service
// is what the row stood for, however many replicas it has. Empty otherwise, and for a report that is not whole, where
// another service may be missing.
func GuessedService(stack *Stack, containers []*Container, p DeployStatusChangedEvent) string {
	if len(containers) != 1 || !IsPlaceholder(stack, containers[0]) || p.ServicesPartial || len(p.Services) == 0 {
		return ""
	}
	name := p.Services[0].Name
	if slices.ContainsFunc(p.Services, func(o ObservedService) bool { return o.Name != name }) {
		return ""
	}
	return name
}

// IsPlaceholder reports whether c is the row declaredServices guesses for a compose stack created without its parsed
// services; it never runs as a container, so a report without it proves it a guess.
func IsPlaceholder(stack *Stack, c *Container) bool {
	return stack.Strategy == StrategyCompose && c.Name == stack.Slug && c.ContainerName == ""
}

// retireUnseen marks each container missing from a report as stopped, and drops a compose stack's never-run placeholder,
// unless a hostname is routed to it: with several services in the report nobody can say which one was meant, and the row is
// where that hostname is seen, moved and released.
func (s *Service) retireUnseen(ctx context.Context, stack *Stack, existing []*Container, seen map[string]bool, now time.Time) error {
	for _, c := range existing {
		if seen[c.Name] {
			continue
		}
		if IsPlaceholder(stack, c) {
			routed, err := s.isRouted(ctx, c.ID)
			if err != nil {
				return err
			}
			if routed {
				continue
			}
			if err := s.services.Delete(ctx, c.ID); err != nil {
				return fmt.Errorf("drop placeholder service %s: %w", c.Name, err)
			}
			continue
		}
		if c.Status == ServiceStatusStopped && c.StoppedAt.IsZero() {
			continue
		}
		stopped := *c
		stopped.Status = ServiceStatusStopped
		stopped.ObservedAt = now
		if err := s.services.Upsert(ctx, &stopped); err != nil {
			return fmt.Errorf("mark service %s stopped: %w", c.Name, err)
		}
	}
	return nil
}

func (s *Service) isRouted(ctx context.Context, containerID string) (bool, error) {
	if s.gatewayJoin == nil {
		return false, nil
	}
	routed, err := s.gatewayJoin.RoutedContainerIDs(ctx)
	if err != nil {
		return false, fmt.Errorf("list routed services: %w", err)
	}
	return slices.Contains(routed, containerID), nil
}

// transition validates and applies a single state-machine step.
func (s *Service) transition(ctx context.Context, id string, to Status) error {
	cur, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("transition deploy %s: %w", id, err)
	}
	if !CanTransition(cur.Status, to) {
		if cur.Status == to {
			// Already in the target state: a redelivered status event must be a no-op, not an error (at-least-once bus).
			return nil
		}
		return fmt.Errorf("%w: cannot transition deploy %s from %s to %s", apperrs.ErrInvalid, id, cur.Status, to)
	}
	if err := s.repo.UpdateStatus(ctx, id, to, s.updatedEvent(cur, to)); err != nil {
		return fmt.Errorf("transition deploy %s: %w", id, err)
	}
	return nil
}

// updatedEvent is the deploy.updated outbox row a status or log write commits alongside itself.
func (s *Service) updatedEvent(d *Deploy, status Status) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeployUpdated, Payload: DeployUpdatedEvent{ID: d.ID, Status: string(status), StackID: d.StackID, CreatedAt: d.CreatedAt}}
}

// Cancel's terminal state still arrives via status_changed, not from this call.
func (s *Service) Cancel(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("cancel deploy %s: %w", id, err)
	}
	if err := s.requireDeploy(ctx, d.StackID, permissions.DeploysWrite); err != nil {
		return fmt.Errorf("cancel deploy %s: %w", id, err)
	}
	if err := s.requireDeployToOf(ctx, d.StackID); err != nil {
		return fmt.Errorf("cancel deploy %s: %w", id, err)
	}
	switch d.Status {
	case StatusPending, StatusRunning:
	default:
		return fmt.Errorf("%w: deploy %s is %s, cannot cancel", apperrs.ErrConflict, id, d.Status)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeployCancelRequested, Payload: DeployCancelRequestedEvent{ID: id}}
	if err := s.repo.CancelRequested(ctx, evt); err != nil {
		return fmt.Errorf("enqueue deploy.cancel_requested: %w", err)
	}
	return nil
}

// Get returns a deploy by id.
func (s *Service) Get(ctx context.Context, id string) (*Deploy, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get deploy %s: %w", id, err)
	}
	if err := s.requireDeploy(ctx, d.StackID, permissions.DeploysRead); err != nil {
		return nil, fmt.Errorf("get deploy %s: %w", id, err)
	}
	return d, nil
}

// List returns all deploys, oldest first.
func (s *Service) List(ctx context.Context) ([]*Deploy, error) {
	ds, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deploys: %w", err)
	}
	return s.readableDeploys(ctx, ds)
}

// ListByService returns the deploy history for one stack name, newest first.
func (s *Service) ListByService(ctx context.Context, service string) ([]*Deploy, error) {
	if strings.TrimSpace(service) == "" {
		return nil, fmt.Errorf("%w: stack is required", apperrs.ErrInvalid)
	}
	ds, err := s.repo.ListByService(ctx, service)
	if err != nil {
		return nil, fmt.Errorf("list deploys for %s: %w", service, err)
	}
	return s.readableDeploys(ctx, ds)
}

// ListByStackID returns the deploy history for one stack id, newest first.
func (s *Service) ListByStackID(ctx context.Context, stackID string) ([]*Deploy, error) {
	if strings.TrimSpace(stackID) == "" {
		return nil, fmt.Errorf("%w: stack is required", apperrs.ErrInvalid)
	}
	if err := s.requireDeploy(ctx, stackID, permissions.DeploysRead); err != nil {
		return nil, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	ds, err := s.repo.ListByStackID(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	return ds, nil
}

// LastHealthyBefore returns the deploy that was live on d's stack when d started, the commit a failure is diffed
// against; ErrNotFound when none was.
func (s *Service) LastHealthyBefore(ctx context.Context, d *Deploy) (*Deploy, error) {
	if err := s.requireDeploy(ctx, d.StackID, permissions.DeploysRead); err != nil {
		return nil, fmt.Errorf("last healthy deploy before %s: %w", d.ID, err)
	}
	return s.repo.HealthyAt(ctx, d.StackID, d.CreatedAt)
}

// RecentByStackID returns the stack's newest limit deploys, newest first, reading no more than that.
func (s *Service) RecentByStackID(ctx context.Context, stackID string, limit int) ([]*Deploy, error) {
	if strings.TrimSpace(stackID) == "" {
		return nil, fmt.Errorf("%w: stack is required", apperrs.ErrInvalid)
	}
	if err := s.requireDeploy(ctx, stackID, permissions.DeploysRead); err != nil {
		return nil, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	ds, err := s.repo.ListRecentByStackID(ctx, stackID, limit)
	if err != nil {
		return nil, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	return ds, nil
}

// StackDeployPage is one window of a stack's deploy history, how many deploys status keeps, and the stack's last
// healthy deploy, which may sit on a later page.
type StackDeployPage struct {
	Items       []*Deploy `json:"items"`
	Total       int       `json:"total"`
	LastHealthy *Deploy   `json:"last_healthy"`
	// RollbackTo is what Rollback goes back to, nil when there is nothing it can.
	RollbackTo *Deploy `json:"rollback_to"`
	// RollbackRefused is why there is a version to go back to and Rollback can't.
	RollbackRefused string `json:"rollback_refused,omitempty"`
	// WaitingPush is the push the stack deploys next by itself, nil when none waits.
	WaitingPush *WaitingPushView `json:"waiting_push"`
}

// PageStackDeploys returns one window of a stack's deploys, newest first, and its last healthy deploy from an indexed
// lookup, so neither needs the whole history read.
func (s *Service) PageStackDeploys(ctx context.Context, stackID string, status Status, w paging.Window) (StackDeployPage, error) {
	if strings.TrimSpace(stackID) == "" {
		return StackDeployPage{}, fmt.Errorf("%w: stack is required", apperrs.ErrInvalid)
	}
	ds, total, err := s.PageDeploys(ctx, DeployFilter{StackID: stackID, Status: status}, w)
	if err != nil {
		return StackDeployPage{}, err
	}
	last, err := s.repo.LastHealthy(ctx, stackID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return StackDeployPage{}, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	to, err := s.rollbackTarget(ctx, stackID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) && !errors.Is(err, apperrs.ErrConflict) {
		return StackDeployPage{}, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	page := StackDeployPage{Items: ds, Total: total, LastHealthy: last, RollbackTo: to}
	if errors.Is(err, apperrs.ErrConflict) {
		page.RollbackRefused = httpx.Message(err)
	}
	if page.WaitingPush, err = s.waitingPushOf(ctx, stackID); err != nil {
		return StackDeployPage{}, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
	}
	return page, nil
}

// ListByStatus returns deploys in one state, newest first.
func (s *Service) ListByStatus(ctx context.Context, status Status) ([]*Deploy, error) {
	switch status {
	case StatusPending, StatusRunning, StatusHealthy, StatusFailed:
	default:
		return nil, fmt.Errorf("%w: unknown deploy status %q", apperrs.ErrInvalid, status)
	}
	ds, err := s.repo.ListByStatus(ctx, status)
	if err != nil {
		return nil, fmt.Errorf("list deploys with status %s: %w", status, err)
	}
	return s.readableDeploys(ctx, ds)
}

// PageDeploys returns one window of the deploys f keeps that the caller may read, newest first, and how many there are;
// the read is filtered in SQL, so the total counts only what the pages hold (ADR 0140).
func (s *Service) PageDeploys(ctx context.Context, f DeployFilter, w paging.Window) ([]*Deploy, int, error) {
	switch f.Status {
	case "", StatusPending, StatusRunning, StatusHealthy, StatusFailed:
	default:
		return nil, 0, fmt.Errorf("%w: unknown deploy status %q", apperrs.ErrInvalid, f.Status)
	}
	scope, err := s.deployScope(ctx, f.StackID, f.WorkspaceID)
	if err != nil {
		return nil, 0, err
	}
	ds, total, err := s.repo.Page(ctx, f, scope, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list deploys: %w", err)
	}
	return ds, total, nil
}

// ReadableIDs is which of the deploys ids names the caller may read, as a deploy list decides it, in one read.
func (s *Service) ReadableIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	scope, err := s.deployScope(ctx, "", "")
	if permissions.Refused(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	ds, _, err := s.repo.Page(ctx, DeployFilter{IDs: ids}, scope, paging.Window{Limit: len(ids)})
	if err != nil {
		return nil, fmt.Errorf("list deploys: %w", err)
	}
	for _, d := range ds {
		out[d.ID] = true
	}
	return out, nil
}

// deployScope is what a deploy list may show: one readable stack's whole history, or across stacks what the caller
// reads where each stack lives (ADR 0087), in one workspace when named; the instance's own stacks belong to none.
func (s *Service) deployScope(ctx context.Context, stackID, workspaceID string) (DeployScope, error) {
	if stackID != "" {
		if err := s.requireDeploy(ctx, stackID, permissions.DeploysRead); err != nil {
			return DeployScope{}, fmt.Errorf("list deploys for stack %s: %w", stackID, err)
		}
		return DeployScope{All: true}, nil
	}
	scope, err := s.listScope(ctx, workspaceID, permissions.DeploysRead, workspaceID == "")
	if err != nil {
		return DeployScope{}, fmt.Errorf("list deploys: %w", err)
	}
	return scope, nil
}

// listScope is what a stack or deploy list in workspaceID, or every one, shows the caller for action: the projects and
// stacks access reaches, and with instance the instance's own stacks when they hold it anywhere (ADR 0079, ADR 0148).
func (s *Service) listScope(ctx context.Context, workspaceID string, action permissions.Action, instance bool) (DeployScope, error) {
	if identity.Internal(ctx) {
		return DeployScope{All: true}, nil
	}
	if s.gate == nil {
		return DeployScope{All: permissions.Ungated(ctx) == nil}, nil
	}
	reach, all, err := s.gate.CallerStacks(ctx, workspaceID, action)
	if err != nil {
		return DeployScope{}, err
	}
	scope := DeployScope{All: all, ProjectIDs: reach.ProjectIDs, Allowed: reach.Allowed, Denied: reach.Denied}
	if !instance {
		return scope, nil
	}
	anywhere := s.gate.RequireAnywhere(ctx, action)
	if anywhere != nil && !permissions.Refused(anywhere) {
		return DeployScope{}, anywhere
	}
	scope.Anywhere = anywhere == nil
	if !scope.Anywhere {
		return scope, nil
	}
	// An instance stack also takes dns:read and its machine's See; a deleted stack's deploys have neither to check.
	scope.Machines = []string{}
	dns := s.gate.RequireAnywhere(ctx, permissions.DNSRead)
	if dns != nil && !permissions.Refused(dns) {
		return DeployScope{}, dns
	}
	if dns != nil {
		return scope, nil
	}
	if scope.Machines, scope.AllMachines, err = s.gate.CallerMachines(ctx); err != nil {
		return DeployScope{}, err
	}
	return scope, nil
}

// applyStackDefaults fills the compose-strategy default compose path so a stack always carries a concrete value.
func applyStackDefaults(stack Stack) Stack {
	stack = trimNoticeTarget(stack)
	stack.EnvMasked = false
	stack.ErrorRate = stack.ErrorRate.WithDefaults()
	stack.RequireLogin = stack.RequireLogin && stack.DerivedFrom != ""
	if stack.Strategy == StrategyCompose && strings.TrimSpace(stack.ComposePath) == "" {
		stack.ComposePath = defaultComposePath
	}
	stack.BuildSource = stack.BuildSource.withRailpackDefaults(stack.Strategy)
	stack.BuildMachine = strings.TrimSpace(stack.BuildMachine)
	if stack.BuildMachine == stack.Machine {
		stack.BuildMachine = ""
	}
	return stack
}

// RecoverAfterRestart fails each deploy the last process was carrying, since its queue, its cancel and its runner's
// job died with that process, drops the requests still waiting for deploys that have ended, and starts the pushes that
// waited for one. It runs at boot,
// before the outbox relay starts.
func (s *Service) RecoverAfterRestart(ctx context.Context) error {
	orphans, err := s.repo.Orphaned(ctx)
	if err != nil {
		return err
	}
	for _, d := range orphans {
		line := LogLine{TS: s.now().UnixMilli(), Text: "deploy failed: the server restarted before it finished"}
		if err := s.repo.AppendLogLines(ctx, d.ID, []LogLine{line}); err != nil {
			return fmt.Errorf("recover deploy %s: %w", d.ID, err)
		}
		if err := s.transition(ctx, d.ID, StatusFailed); err != nil {
			return fmt.Errorf("recover deploy %s: %w", d.ID, err)
		}
	}
	if err := s.repo.DropEndedRequests(ctx); err != nil {
		return err
	}
	return s.DeployWaitingPushes(ctx)
}
