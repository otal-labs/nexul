package runner

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// Dispatch is the live, connection-scoped state of the WS layer the use-cases read (ADR 0019).
type Dispatch interface {
	// Runners returns the currently connected runners and their running job.
	Runners() []RunnerStatus
	// Queue returns the deploys waiting for a runner, in FIFO order.
	Queue() []QueuedJob
	// Discover asks one idle, connected runner on machine to scan its host, blocking up to timeout (spec §8).
	Discover(ctx context.Context, machine string, timeout time.Duration) (DiscoverReport, error)
	// Uninstall tells a connected runner to remove itself and drops its connection; a no-op when it is offline.
	Uninstall(ctx context.Context, runnerID string)
	// MachineRenamed has the connected runners and the waiting deploys of machine id follow its new name.
	MachineRenamed(id, from, to string)
}

// RunnerStatus pairs a live connection with its running job.
type RunnerStatus struct {
	RunnerID   string
	Name       string
	RunningJob *RunningJob
	// Shell is what the connected runner's own switch reported: ShellOn, ShellOff, or empty from an older runner.
	Shell string
}

// SettingsReader is the consumer-side view of the instance settings the install use-case needs (ADR 0017).
type SettingsReader interface {
	GetInstanceURL(ctx context.Context) (string, error)
}

// InstallConfig wires the instance URL the install commands carry and the release lookups downloads use.
type InstallConfig struct {
	// Settings resolves the instance URL; nil leaves it empty.
	Settings SettingsReader
	// Release wires the GitHub release lookups behind GET /api/runners/download/{target}
	// and the runner's own LatestVersion/Download; also shared with the /api/version handler for one cache.
	Release *release.Client
	// SiteURL serves the install scripts a computer's command fetches; empty is nexul.io.
	SiteURL string
	// ReleaseURL is where those scripts download the release from, when not GitHub's; empty is GitHub's.
	ReleaseURL string
	// TokenKey signs the token a computer's command carries; derived from the instance's secret.
	TokenKey []byte
}

// Service is the runner use-case layer (ADR 0019): runner and queue visibility over the repo + live dispatch state.
type Service struct {
	repo     Repo
	live     Dispatch
	install  InstallConfig
	machines MachineRepo
	renames  sync.Mutex
	managed  ManagedLookup
	tunnels  TunnelDescriber
	upgrades UpgradeRepo
	bus      Publisher
	gate     Gate
	creators CreatorGate
	viewers  ViewerGate
	// automationsHosts lets machine_list show each machine's automations hosts; nil lists none.
	automationsHosts AutomationsHostLister
	// enrollDir holds the bundled runner's enrollment code file while it is not enrolled.
	enrollDir string
	// logs reads the instance's own logs; nil on a server that keeps none.
	logs LogReader
	// license reads the enterprise license instance_get shows; nil on a build that wires none.
	license func(context.Context) (any, error)
	// oldRunMasking reads how far the masking of old runs is; nil on a build that wires none.
	oldRunMasking func(context.Context) (*OldRunMasking, error)
	// sso reads the single sign-on settings instance_get includes; nil on a build that wires none.
	sso func(context.Context) (any, error)
	// saml reads the SAML provider settings instance_get includes; nil on a build that wires none.
	saml func(context.Context) (any, error)
	// branding reads the instance branding instance_get includes; nil on a build that wires none.
	branding func(context.Context) (any, error)
	// audit reads the audit log settings instance_get includes; nil on a build that wires none.
	audit func(context.Context) (any, error)
	email func(context.Context) (any, error)
	// backups reads the backup settings and newest backups instance_get includes; nil on a build that wires none.
	backups     func(context.Context) (any, error)
	searchIndex func(context.Context) (any, error)
	// stylingGuide is how to write branding css, which instance_get returns when asked; empty on a build that wires none.
	stylingGuide string
	// shellJobs, shells and shellQueue run commands on machines' runners (ADR 0209); nil runs none.
	shellJobs  MachineShellJobs
	shells     MachineShells
	shellQueue *shelljob.Queue
	terminals  *shelljob.Terminals
	// openStack answers whether the caller on ctx may open a stack, for what runs in its containers (ADR 0480).
	openStack func(ctx context.Context, stackID string) error
	// readableDeploys is which deploys, by id, the caller may read; nil lets a person read none.
	readableDeploys func(ctx context.Context, ids []string) (map[string]bool, error)
	// metrics stores machines' samples and their disk rule; nil drops samples.
	metrics MetricsRepo
	// now is the clock UpgradeStatus/ResolvePendingUpgrade check the 15-minute timeout against; overridden only
	// in tests to exercise the expiry without sleeping.
	now func() time.Time
}

// NewService wires the runner use-cases over the given repo and dispatch view.
func NewService(repo Repo, live Dispatch) *Service {
	return &Service{repo: repo, live: live, now: time.Now}
}

// ReleaseClient returns the release client wired via InstallConfig, so other adapters (the /api/version handler)
// can share its cache instead of standing up a second one.
func (s *Service) ReleaseClient() *release.Client {
	return s.install.Release
}

// WithInstall attaches the install config and returns the same Service, for chaining onto NewService.
func (s *Service) WithInstall(cfg InstallConfig) *Service {
	s.install = cfg
	return s
}

// WithMachines attaches the machine repo and returns the same Service, for chaining onto NewService.
func (s *Service) WithMachines(machines MachineRepo) *Service {
	s.machines = machines
	return s
}

// WithReadableDeploys wires which deploys a caller may read, so a machine they see names only those of its jobs.
func (s *Service) WithReadableDeploys(readable func(ctx context.Context, ids []string) (map[string]bool, error)) *Service {
	s.readableDeploys = readable
	return s
}

// AutomationsHost is an automations host as machine_list files it under its machine.
type AutomationsHost struct {
	ID        string
	Name      string
	Machine   string
	Version   string
	Connected bool
	LastSeen  time.Time
}

// AutomationsHostLister is the consumer-side slice of the automations hosts machine_list reads (ADR 0017).
type AutomationsHostLister interface {
	ListAutomationsHosts(ctx context.Context) ([]AutomationsHost, error)
}

// WithAutomationsHosts attaches the automations hosts machine_list shows beside each machine's runners.
func (s *Service) WithAutomationsHosts(l AutomationsHostLister) *Service {
	s.automationsHosts = l
	return s
}

// ManagedLookup names the containers stacks on a machine already track, so discovery for the import door can
// leave them out (issue 08: "everything is ticked by default except containers a Nexul stack already
// manages"). Optional; nil means discovery reports everything.
type ManagedLookup interface {
	ListContainerNamesByMachine(ctx context.Context, machine string) ([]string, error)
}

// WithTunnelDescriber lets DiscoverForImport describe discovered cloudflared tunnels through the dns domain (ADR 0017).
func (s *Service) WithTunnelDescriber(d TunnelDescriber) *Service {
	s.tunnels = d
	return s
}

// WithUpgrades attaches the instance-upgrade repo and returns the same Service, for chaining onto NewService.
func (s *Service) WithUpgrades(upgrades UpgradeRepo) *Service {
	s.upgrades = upgrades
	return s
}

// WithBus attaches the event bus UpgradeStatus/RequestUpgrade announce instance.upgrade_changed on, for chaining
// onto NewService.
func (s *Service) WithBus(bus Publisher) *Service {
	s.bus = bus
	return s
}

func (s *Service) WithManaged(managed ManagedLookup) *Service {
	s.managed = managed
	return s
}

// Gate is the permission check runners and machines pass through: the instance areas (the access domain, ADR 0042) and
// each machine's own rules (ADR 0151).
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
	// RequireMachine is not found for a machine the caller can't see, whatever the action.
	RequireMachine(ctx context.Context, machineID string, action permissions.Action) error
	// CallerMachines lists the machines the caller sees; all is true when they see every one without asking.
	CallerMachines(ctx context.Context) (machineIDs []string, all bool, err error)
}

// CreatorGate answers for the person who made an enrollment code, whose rights are read again when the code is used.
type CreatorGate interface {
	HoldsAnywhere(ctx context.Context, userID string, action permissions.Action) (bool, error)
	MachinePermissions(ctx context.Context, userID, machineID string) (permissions.Set, error)
}

// WithGate wires the permission checks; unset, only the server's own calls pass.
func (s *Service) WithGate(g Gate) *Service {
	s.gate = g
	if c, ok := g.(CreatorGate); ok {
		s.creators = c
	}
	if v, ok := g.(ViewerGate); ok {
		s.viewers = v
	}
	return s
}

func (s *Service) require(ctx context.Context, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireAnywhere(ctx, action)
}

func (s *Service) requireMachine(ctx context.Context, machineID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireMachine(ctx, machineID, action)
}

// reach is the machines the caller sees: every one for the server and the instance Owner.
type reach struct {
	ids []string
	all bool
}

func (s *Service) reach(ctx context.Context) (reach, error) {
	if s.gate == nil {
		return reach{all: true}, permissions.Ungated(ctx)
	}
	ids, all, err := s.gate.CallerMachines(ctx)
	if err != nil {
		return reach{}, fmt.Errorf("list the machines the caller sees: %w", err)
	}
	return reach{ids: ids, all: all}, nil
}

// visibleMachines lists the machines r reaches; nil without a machine repo.
func (s *Service) visibleMachines(ctx context.Context, r reach) ([]*Machine, error) {
	if s.machines == nil {
		return nil, nil
	}
	if r.all {
		return s.machines.List(ctx)
	}
	return s.machines.ListIn(ctx, r.ids)
}

// ListRunners returns the runners on the machines the caller sees with their presence state and current job.
func (s *Service) ListRunners(ctx context.Context) ([]RunnerView, error) {
	r, err := s.reach(ctx)
	if err != nil {
		return nil, err
	}
	rs, err := s.runnersOf(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("list runners: %w", err)
	}
	running := make(map[string]*RunningJob, len(rs))
	shell := make(map[string]string, len(rs))
	var jobs []string
	for _, st := range s.live.Runners() {
		running[st.RunnerID] = st.RunningJob
		shell[st.RunnerID] = st.Shell
		if st.RunningJob != nil {
			jobs = append(jobs, st.RunningJob.ID)
		}
	}
	readable, err := s.readable(ctx, jobs)
	if err != nil {
		return nil, err
	}
	for id, job := range running {
		if job != nil && !readable(job.ID) {
			running[id] = &RunningJob{Kind: job.Kind, StartedAt: job.StartedAt, OtherStack: true}
		}
	}
	machineNames, err := s.machineNames(ctx, r)
	if err != nil {
		return nil, err
	}
	out := make([]RunnerView, 0, len(rs))
	for _, rn := range rs {
		out = append(out, RunnerView{
			ID:         rn.ID,
			Name:       rn.Name,
			Version:    rn.Version,
			Connected:  rn.Connected,
			LastSeen:   rn.LastSeen,
			RunningJob: running[rn.ID],
			Shell:      shell[rn.ID],
			Machine:    machineNames[rn.MachineID],
			Managers:   rn.Managers,
		})
	}
	return out, nil
}

// ManagersOn lists the managers, by scheme, that some deploy runner on the named machine last reported ready or
// unreachable, online or not; an empty machine means every deploy runner, as a dispatch does. A runner whose token was
// rejected, or that holds none, adds nothing.
func (s *Service) ManagersOn(ctx context.Context, machine string) ([]string, error) {
	rs, err := s.runnersFor(ctx, machine)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rn := range rs {
		for _, ms := range rn.Managers {
			if ms.State == ManagerReady || ms.State == ManagerUnreachable {
				out = append(out, ms.Manager)
			}
		}
	}
	return out, nil
}

// runnersFor lists the deploy runners on the named machine, or every deploy runner for an empty name; none when the
// machine is unknown.
func (s *Service) runnersFor(ctx context.Context, machine string) ([]*Runner, error) {
	if machine == "" {
		rs, err := s.repo.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("list runners: %w", err)
		}
		return rs, nil
	}
	if s.machines == nil {
		return nil, nil
	}
	m, err := s.machines.GetByName(ctx, machine)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("machine %s: %w", machine, err)
	}
	rs, err := s.repo.ListOn(ctx, []string{m.ID})
	if err != nil {
		return nil, fmt.Errorf("runners on %s: %w", machine, err)
	}
	return rs, nil
}

func (s *Service) runnersOf(ctx context.Context, r reach) ([]*Runner, error) {
	if r.all {
		return s.repo.List(ctx)
	}
	return s.repo.ListOn(ctx, r.ids)
}

// machineNames resolves the id of every machine r reaches to its name in one pass; without a machine repo it is empty,
// so a runner list still renders without machine names.
func (s *Service) machineNames(ctx context.Context, r reach) (map[string]string, error) {
	ms, err := s.visibleMachines(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("list machines: %w", err)
	}
	out := make(map[string]string, len(ms))
	for _, m := range ms {
		out[m.ID] = m.Name
	}
	return out, nil
}

// readable tells which of the jobs, by deploy id, the caller may read; the server reads all.
func (s *Service) readable(ctx context.Context, jobs []string) (func(id string) bool, error) {
	if identity.Internal(ctx) {
		return func(string) bool { return true }, nil
	}
	if s.readableDeploys == nil || len(jobs) == 0 {
		return func(string) bool { return false }, nil
	}
	allowed, err := s.readableDeploys(ctx, jobs)
	if err != nil {
		return nil, fmt.Errorf("deploys the caller may read: %w", err)
	}
	return func(id string) bool { return allowed[id] }, nil
}

// ListQueue returns the deploys waiting for a runner on a machine the caller sees, FIFO order; a deploy aimed at no
// machine in particular is the server's and the instance Owner's to see. One they may not read keeps its place in the
// line, its kind, its machine and since when it waits, and nothing that says whose it is.
func (s *Service) ListQueue(ctx context.Context) ([]QueuedJob, error) {
	r, err := s.reach(ctx)
	if err != nil {
		return nil, err
	}
	queue := slices.Clone(s.live.Queue())
	if !r.all {
		names, err := s.machineNames(ctx, r)
		if err != nil {
			return nil, err
		}
		seen := make(map[string]bool, len(names))
		for _, name := range names {
			seen[name] = true
		}
		queue = slices.DeleteFunc(queue, func(j QueuedJob) bool { return !seen[j.Target] })
	}
	ids := make([]string, len(queue))
	for i, j := range queue {
		ids[i] = j.ID
	}
	readable, err := s.readable(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, j := range queue {
		if !readable(j.ID) {
			queue[i] = QueuedJob{Kind: j.Kind, Target: j.Target, RequestedAt: j.RequestedAt, OtherStack: true}
		}
	}
	return queue, nil
}

// ListMachines returns the machines the caller sees.
func (s *Service) ListMachines(ctx context.Context) ([]*Machine, error) {
	r, err := s.reach(ctx)
	if err != nil {
		return nil, err
	}
	return s.visibleMachines(ctx, r)
}

// ListMachineViews is ListMachines with what the caller holds on each, from the memo the request carries so the rules
// are read once however many machines there are. The server and a caller with no gate hold every machine action.
func (s *Service) ListMachineViews(ctx context.Context) ([]MachineView, error) {
	ms, err := s.ListMachines(ctx)
	if err != nil {
		return nil, err
	}
	actor, checked := identity.ActorFromCtx(ctx)
	out := make([]MachineView, 0, len(ms))
	for _, m := range ms {
		held := permissions.SetOf(permissions.MachineActions...)
		if checked && s.creators != nil {
			var err error
			held, err = s.creators.MachinePermissions(ctx, actor.ID, m.ID)
			if errors.Is(err, apperrs.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read what %s holds on machine %s: %w", actor.ID, m.Name, err)
			}
		}
		out = append(out, MachineView{Machine: m, Actions: held})
	}
	return out, nil
}

// listAutomationsHosts is the hosts machine_list files under each machine of r; the hosts service already leaves out the
// ones on machines the caller can't see.
func (s *Service) listAutomationsHosts(ctx context.Context, r reach, machines []MachineView) ([]AutomationsHost, error) {
	if s.automationsHosts == nil {
		return nil, nil
	}
	hosts, err := s.automationsHosts.ListAutomationsHosts(ctx)
	if permissions.Refused(err) {
		return nil, nil
	}
	if err != nil || r.all {
		return hosts, err
	}
	names := make(map[string]bool, len(machines))
	for _, m := range machines {
		names[m.Name] = true
	}
	return slices.DeleteFunc(slices.Clone(hosts), func(h AutomationsHost) bool { return !names[h.Machine] }), nil
}

// GetMachine returns one machine by id; one the caller can't see is not found.
func (s *Service) GetMachine(ctx context.Context, id string) (*Machine, error) {
	if s.machines == nil {
		return nil, fmt.Errorf("%w: machines are not configured", apperrs.ErrConflict)
	}
	if err := s.requireMachine(ctx, id, permissions.MachinesSee); err != nil {
		return nil, err
	}
	return s.machines.Get(ctx, id)
}

// UpdateMachine applies a patch to a machine in one write, so a refused field leaves the others as they were.
func (s *Service) UpdateMachine(ctx context.Context, id string, p MachinePatch) (*Machine, error) {
	if s.machines == nil {
		return nil, fmt.Errorf("%w: machines are not configured", apperrs.ErrConflict)
	}
	if err := s.requireMachine(ctx, id, permissions.MachinesWrite); err != nil {
		return nil, err
	}
	// One at a time, so the live side hears of renames in the order they were stored.
	s.renames.Lock()
	defer s.renames.Unlock()
	before, err := s.machines.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("update machine %s: %w", id, err)
	}
	from := before.Name
	if err := s.machines.Update(ctx, id, p, machineUpdated(id)); err != nil {
		return nil, fmt.Errorf("update machine %s: %w", id, err)
	}
	if p.Name != "" && p.Name != from {
		s.live.MachineRenamed(id, from, p.Name)
	}
	return s.machines.Get(ctx, id)
}

// Discover resolves machineID to its name and asks the live dispatch layer to run a discover job (spec §8).
func (s *Service) Discover(ctx context.Context, machineID string) (DiscoverReport, error) {
	_, report, err := s.discover(ctx, machineID)
	return report, err
}

// DiscoverUnmanaged is Discover minus the containers a stack on the machine already tracks: what the import
// door lists. Import itself uses Discover, since the containers it adopts are unmanaged until it writes them.
func (s *Service) DiscoverUnmanaged(ctx context.Context, machineID string) (DiscoverReport, error) {
	machine, report, err := s.discover(ctx, machineID)
	if err != nil || s.managed == nil {
		return report, err
	}
	names, err := s.managed.ListContainerNamesByMachine(ctx, machine)
	if err != nil {
		return DiscoverReport{}, fmt.Errorf("list managed containers on machine %s: %w", machine, err)
	}
	tracked := make(map[string]bool, len(names))
	for _, n := range names {
		tracked[n] = true
	}
	kept := report.Containers[:0]
	for _, c := range report.Containers {
		if !tracked[c.Name] {
			kept = append(kept, c)
		}
	}
	report.Containers = kept
	return report, nil
}

// DiscoverForImport is what the import door renders: unmanaged containers grouped, with every recognised
// cloudflared gateway described through the provider so hostnames already routed to this machine are visible
// before anything is adopted. A describe failure (no Cloudflare connector, unknown tunnel) is carried on the
// row as TunnelError rather than failing the whole scan.
func (s *Service) DiscoverForImport(ctx context.Context, machineID string) (GroupedDiscovery, error) {
	if err := s.requireMachine(ctx, machineID, permissions.MachinesWrite); err != nil {
		return GroupedDiscovery{}, err
	}
	report, err := s.DiscoverUnmanaged(ctx, machineID)
	if err != nil {
		return GroupedDiscovery{}, err
	}
	grouped := GroupDiscovery(report)
	if s.tunnels == nil {
		return grouped, nil
	}
	for i := range grouped.Gateways {
		g := &grouped.Gateways[i]
		if g.TunnelID == "" {
			continue
		}
		info, err := s.tunnels.DescribeTunnel(ctx, g.TunnelID)
		if err != nil {
			g.TunnelError = err.Error()
			continue
		}
		g.Tunnel = info
	}
	return grouped, nil
}

func (s *Service) discover(ctx context.Context, machineID string) (string, DiscoverReport, error) {
	if s.machines == nil {
		return "", DiscoverReport{}, fmt.Errorf("%w: machines are not configured", apperrs.ErrConflict)
	}
	m, err := s.machines.Get(ctx, machineID)
	if err != nil {
		return "", DiscoverReport{}, fmt.Errorf("get machine %s: %w", machineID, err)
	}
	report, err := s.live.Discover(ctx, m.Name, discoverTimeout)
	if err != nil {
		return "", DiscoverReport{}, fmt.Errorf("discover on machine %s: %w", m.Name, err)
	}
	return m.Name, report, nil
}

// instanceURL reads the configured instance URL, or "" when no Settings reader is wired (local/dev composition).
func (s *Service) instanceURL(ctx context.Context) (string, error) {
	if s.install.Settings == nil {
		return "", nil
	}
	return s.install.Settings.GetInstanceURL(ctx)
}

// InstallDownloadURL: the instance URL's scheme+host if set (same origin, unlike the WS port), else the request's.
func InstallDownloadURL(instanceURL, requestHost string, requestTLS bool) string {
	if instanceURL != "" {
		if u, err := url.Parse(instanceURL); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + "/api/runners/download"
		}
	}
	scheme := "http"
	if requestTLS {
		scheme = "https"
	}
	return scheme + "://" + requestHost + "/api/runners/download"
}

// upgradeResolveWindow bounds how long a pending/started record may sit unresolved before it fails; nothing confirms
// the services survived their own restart, so the booted version is the only signal, checked lazily and at boot.
const upgradeResolveWindow = 15 * time.Minute

// RefreshReleases makes the next release lookup ask GitHub instead of the cache, for a release published moments ago.
func (s *Service) RefreshReleases() {
	if s.install.Release != nil {
		s.install.Release.Refresh()
	}
}

// UpgradeStatus reports the running version, the channel's newest release, and whether an upgrade can start now;
// it needs instance:read.
func (s *Service) UpgradeStatus(ctx context.Context) (UpgradeStatus, error) {
	if err := s.require(ctx, permissions.InstanceRead); err != nil {
		return UpgradeStatus{}, err
	}
	status, err := s.upgradeStatus(ctx)
	if err != nil || s.oldRunMasking == nil {
		return status, err
	}
	status.OldRunMasking, err = s.oldRunMasking(ctx)
	return status, err
}

// upgradeStatus also lazily resolves the latest upgrade record, so a stuck upgrade fails without waiting for a reboot.
func (s *Service) upgradeStatus(ctx context.Context) (UpgradeStatus, error) {
	latest, err := s.latestUpgrade(ctx)
	if err != nil {
		return UpgradeStatus{}, err
	}
	status := UpgradeStatus{Version: version.Version, Channel: version.Channel(), Upgrade: latest}
	rel, relErr := s.install.Release.Latest(ctx, version.Channel())
	if rel != nil {
		status.Latest = &LatestRelease{Version: rel.Tag, URL: rel.URL}
		status.UpdateAvailable = version.Newer(rel.Tag, version.Version)
	}
	status.CanUpgrade, status.Reason = s.canUpgrade(rel, relErr, latest)
	return status, nil
}

// canUpgrade is the spec's reason precedence, checked in order; the first blocking condition wins.
func (s *Service) canUpgrade(rel *release.Release, relErr error, latest *Upgrade) (bool, string) {
	if !version.IsRelease() {
		return false, "dev build"
	}
	if relErr != nil || rel == nil {
		return false, "release lookup failed"
	}
	if !version.Newer(rel.Tag, version.Version) {
		return false, "already on the newest release"
	}
	if latest.unresolved() {
		return false, "an upgrade is already in progress"
	}
	c, ok := s.instanceRunner()
	if !ok {
		return false, "instance runner is not connected"
	}
	if c.RunningJob != nil {
		return false, "instance runner is busy"
	}
	return true, ""
}

// instanceRunner returns the live status of the connected runner named instance, if there is one.
func (s *Service) instanceRunner() (RunnerStatus, bool) {
	for _, r := range s.live.Runners() {
		if r.Name == instanceRunnerName {
			return r, true
		}
	}
	return RunnerStatus{}, false
}

// latestUpgrade fetches the most recent record and applies the resolution rule; nil, nil when none exists yet.
func (s *Service) latestUpgrade(ctx context.Context) (*Upgrade, error) {
	if s.upgrades == nil {
		return nil, nil
	}
	u, err := s.upgrades.Latest(ctx)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get latest instance upgrade: %w", err)
	}
	return s.resolveOne(ctx, u)
}

// resolveOne applies the boot/lazy resolution rule to one record: a match on the running version completes it;
// anything else unresolved past upgradeResolveWindow fails it with the journal hint. An already-resolved
// record, or one still within the window, passes through unchanged.
func (s *Service) resolveOne(ctx context.Context, u *Upgrade) (*Upgrade, error) {
	if !u.unresolved() {
		return u, nil
	}
	if u.ToVersion == version.Version {
		return s.transitionUpgrade(ctx, u, UpgradeStatusCompleted, "")
	}
	if s.now().Sub(u.UpdatedAt) > upgradeResolveWindow {
		msg := fmt.Sprintf("instance is still on %s; run nexul upgrade on the host to see why", version.Version)
		return s.transitionUpgrade(ctx, u, UpgradeStatusFailed, msg)
	}
	return u, nil
}

// transitionUpgrade persists a status change and announces it; the returned record reflects the write.
func (s *Service) transitionUpgrade(ctx context.Context, u *Upgrade, status, errMsg string) (*Upgrade, error) {
	if err := s.upgrades.SetStatus(ctx, u.ID, status, errMsg); err != nil {
		return nil, fmt.Errorf("set instance upgrade %s status: %w", u.ID, err)
	}
	updated := *u
	updated.Status = status
	updated.Error = errMsg
	updated.UpdatedAt = s.now().UTC()
	s.publish(ctx, TopicInstanceUpgradeChanged, &updated)
	return &updated, nil
}

// RequestUpgrade starts an upgrade to the channel's newest release: upgradeStatus is the single source of the
// can_upgrade decision, so RequestUpgrade re-runs it rather than duplicating the reason precedence. A pending
// record is written, then instance.upgrade_requested asks Handler.Run's subscription to dispatch assign_upgrade
// — the same bus-topic handoff deploy.requested already uses, so dispatch has one entry point, not two.
func (s *Service) RequestUpgrade(ctx context.Context, actor string) (Upgrade, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return Upgrade{}, err
	}
	status, err := s.upgradeStatus(ctx)
	if err != nil {
		return Upgrade{}, err
	}
	if !status.CanUpgrade {
		return Upgrade{}, &UpgradeBlockedError{Reason: status.Reason}
	}
	instance, _ := s.instanceRunner()
	now := s.now().UTC()
	u := &Upgrade{
		ID:          ids.New(),
		FromVersion: version.Version,
		ToVersion:   status.Latest.Version,
		Status:      UpgradeStatusPending,
		RequestedBy: actor,
		RunnerID:    instance.RunnerID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.upgrades.Create(ctx, u); err != nil {
		return Upgrade{}, fmt.Errorf("create instance upgrade: %w", err)
	}
	s.publish(ctx, TopicInstanceUpgradeChanged, u)
	s.publish(ctx, TopicInstanceUpgradeRequested, InstanceUpgradeRequestedEvent{ID: u.ID, Version: u.ToVersion})
	return *u, nil
}

// ResolvePendingUpgrade applies the boot-time resolution to every unresolved record (server/cmd/bootstrap.go,
// called after migrations): the instance may have restarted on the new version, or the update may have failed
// silently, and the booted version is the only signal either way.
func (s *Service) ResolvePendingUpgrade(ctx context.Context) error {
	if s.upgrades == nil {
		return nil
	}
	pending, err := s.upgrades.ListUnresolved(ctx)
	if err != nil {
		return fmt.Errorf("list unresolved instance upgrades: %w", err)
	}
	for _, u := range pending {
		if u.Status == UpgradeStatusStarted && u.FromVersion == version.Version && u.ToVersion != version.Version {
			// Only a start sees this: the release the upgrade began from booting again means the upgrade went back.
			msg := fmt.Sprintf("the upgrade to %s did not come up, and the instance is back on %s; the upgrade's output on the host says why", u.ToVersion, version.Version)
			if _, err := s.transitionUpgrade(ctx, u, UpgradeStatusFailed, msg); err != nil {
				return err
			}
			continue
		}
		if _, err := s.resolveOne(ctx, u); err != nil {
			return err
		}
	}
	// A restart of the release left behind while the upgrade was still rehearsing failed the record above; the
	// release it went to starting after all is the upgrade landing.
	last, err := s.upgrades.Latest(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the latest instance upgrade: %w", err)
	}
	if last.Status == UpgradeStatusFailed && last.ToVersion == version.Version {
		_, err = s.transitionUpgrade(ctx, last, UpgradeStatusCompleted, "")
	}
	return err
}

// publish is best-effort: a live-push miss never fails the use-case that triggered it, since the HTTP/MCP
// response already carries the fresh state the event would have announced.
func (s *Service) publish(ctx context.Context, topic string, payload any) {
	if s.bus == nil {
		return
	}
	_ = s.bus.Publish(ctx, topic, payload) //nolint:errcheck // the in-process bus fails only once closed at shutdown
}
