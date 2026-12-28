package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func eventually(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met within timeout")
}

// fakeRunnerRepo is an in-memory runner.Repo for handler tests.
type fakeRunnerRepo struct {
	mu          sync.Mutex
	runners     map[string]*Runner
	codes       map[string]*EnrollmentCode
	credentials map[string]*Credential
	heartbeats  int
	// outbox is what SetManagers wrote beside the states.
	outbox    []eventbus.OutboxEvent
	createErr error
	listErr   error
	credErr   error
	// machines backs the handler's machine lookups in tests built on this repo.
	machines *fakeMachineRepo
	// owners is who each machine an enrollment created was given to, by machine id.
	owners map[string]string
}

func newFakeRunnerRepo() *fakeRunnerRepo {
	return &fakeRunnerRepo{
		runners: map[string]*Runner{}, codes: map[string]*EnrollmentCode{}, credentials: map[string]*Credential{},
		machines: newFakeMachineRepo(), owners: map[string]string{},
	}
}

// enrolled adds runner id named name on machine (none when empty) and returns its raw credential, as enrollment would.
func (f *fakeRunnerRepo) enrolled(id, name, machine string) string {
	now := time.Now().UTC()
	machineID := ""
	if machine != "" {
		machineID = "m-" + machine
		_ = f.machines.Create(context.Background(), &Machine{ID: machineID, Name: machine, StackRoot: defaultStackRoot, FirstSeen: now, LastSeen: now}) //nolint:errcheck // the in-memory fake never fails
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runners[id] = &Runner{ID: id, Name: name, MachineID: machineID, LastSeen: now, CreatedAt: now}
	raw := "nxr_" + id
	f.credentials[crypto.Digest(raw)] = &Credential{RunnerID: id, RunnerName: name, CreatedAt: now}
	return raw
}

func (f *fakeRunnerRepo) GetByName(_ context.Context, name string) (*Runner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runners {
		if r.Name == name {
			cp := *r
			return &cp, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRunnerRepo) GetByComputer(_ context.Context, computerID string) (*Runner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runners {
		if computerID != "" && r.ComputerID == computerID {
			cp := *r
			return &cp, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

// personal adds a personal runner for computerID owned by userID and returns its raw credential.
func (f *fakeRunnerRepo) personal(id, userID, computerID string) string {
	raw := f.enrolled(id, "computer-"+id, "")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runners[id].OwnerUserID, f.runners[id].ComputerID = userID, computerID
	return raw
}

func (f *fakeRunnerRepo) ListByOwner(_ context.Context, userID string) ([]*Runner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []*Runner
	for _, r := range f.runners {
		if userID != "" && r.OwnerUserID == userID {
			cp := *r
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeRunnerRepo) DeleteComputerEnrollments(_ context.Context, computerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for hash, e := range f.codes {
		if computerID != "" && e.ComputerID == computerID {
			delete(f.codes, hash)
		}
	}
	return nil
}

func (f *fakeRunnerRepo) DeleteOwnerEnrollments(_ context.Context, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for hash, e := range f.codes {
		if userID != "" && e.OwnerUserID == userID {
			delete(f.codes, hash)
		}
	}
	return nil
}

func (f *fakeRunnerRepo) CreateEnrollment(_ context.Context, e *EnrollmentCode, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	cp := *e
	f.codes[e.CodeHash] = &cp
	return nil
}

func (f *fakeRunnerRepo) ListEnrollments(_ context.Context, userID string, now time.Time) ([]*EnrollmentCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*EnrollmentCode
	for _, e := range f.codes {
		mine := e.OwnerUserID == userID || (e.OwnerUserID == "" && e.ComputerID == "" && e.EnrolledBy != "")
		if mine && e.ExpiresAt.After(now) {
			cp := *e
			out = append(out, &cp)
		}
	}
	slices.SortFunc(out, func(a, b *EnrollmentCode) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fakeRunnerRepo) GetEnrollmentByID(_ context.Context, id string, now time.Time) (*EnrollmentCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.codes {
		if e.ID == id && e.ExpiresAt.After(now) {
			cp := *e
			return &cp, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRunnerRepo) RevokeEnrollment(_ context.Context, id string, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for hash, e := range f.codes {
		if e.ID == id {
			delete(f.codes, hash)
			return nil
		}
	}
	return apperrs.ErrNotFound
}

func (f *fakeRunnerRepo) GetEnrollment(_ context.Context, codeHash string, now time.Time) (*EnrollmentCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.codes[codeHash]
	if !ok || !e.ExpiresAt.After(now) {
		return nil, apperrs.ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (f *fakeRunnerRepo) Enroll(ctx context.Context, codeHash string, r *Runner, credentialHash string, now time.Time, created *CreatedMachine) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.codes[codeHash]
	if !ok || !e.ExpiresAt.After(now) {
		return apperrs.ErrNotFound
	}
	for _, existing := range f.runners {
		if existing.Name == r.Name {
			return apperrs.ErrConflict
		}
	}
	if created != nil {
		if err := f.machines.Create(ctx, created.Machine); err != nil {
			return err
		}
		f.owners[created.Machine.ID] = created.Owner
	}
	delete(f.codes, codeHash)
	cp := *r
	f.runners[r.ID] = &cp
	f.credentials[credentialHash] = &Credential{RunnerID: r.ID, RunnerName: r.Name, CreatedAt: now}
	return nil
}

func (f *fakeRunnerRepo) GetCredential(_ context.Context, hash string) (*Credential, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.credErr != nil {
		return nil, f.credErr
	}
	c, ok := f.credentials[hash]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (f *fakeRunnerRepo) Remove(_ context.Context, id string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.runners[id]; !ok {
		return apperrs.ErrNotFound
	}
	delete(f.runners, id)
	for _, c := range f.credentials {
		if c.RunnerID == id {
			c.Revoked = true
		}
	}
	return nil
}

func (f *fakeRunnerRepo) Create(_ context.Context, r *Runner) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	f.runners[r.ID] = r
	return nil
}

func (f *fakeRunnerRepo) GetByID(_ context.Context, id string) (*Runner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runners[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	// Copies, like the SQLite repo: the handler mutates rows through
	// Heartbeat/SetConnected/SetVersion while tests read them.
	cp := *r
	return &cp, nil
}

func (f *fakeRunnerRepo) List(context.Context) ([]*Runner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]*Runner, 0, len(f.runners))
	for _, r := range f.runners {
		if r.OwnerUserID != "" {
			continue
		}
		cp := *r
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeRunnerRepo) ListOn(ctx context.Context, machineIDs []string) ([]*Runner, error) {
	all, err := f.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []*Runner
	for _, r := range all {
		if slices.Contains(machineIDs, r.MachineID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeRunnerRepo) Heartbeat(_ context.Context, id string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runners[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	r.LastSeen = at
	f.heartbeats++
	return nil
}

func (f *fakeRunnerRepo) SetConnected(ctx context.Context, id string, connected bool) error {
	// Mirrors the SQLite repo, whose BeginTx refuses a cancelled ctx before the write starts.
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runners[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	r.Connected = connected
	return nil
}

func (f *fakeRunnerRepo) SetVersion(_ context.Context, id string, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runners[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	r.Version = version
	return nil
}

func (f *fakeRunnerRepo) SetManagers(_ context.Context, id string, managers []ManagerState, events func(prev []ManagerState) []eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runners[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	if events != nil {
		f.outbox = append(f.outbox, events(r.Managers)...)
	}
	r.Managers = managers
	return nil
}

func (f *fakeRunnerRepo) connectedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.runners {
		if r.Connected {
			n++
		}
	}
	return n
}

// fakeMachineRepo is an in-memory runner.MachineRepo for handler/usecase tests.
type fakeMachineRepo struct {
	mu       sync.Mutex
	machines map[string]*Machine
	// dependents are what Dependents reports for every machine; deleted are the events Delete wrote.
	dependents MachineDependents
	deleted    []eventbus.OutboxEvent
	touches    int
}

func newFakeMachineRepo() *fakeMachineRepo {
	return &fakeMachineRepo{machines: map[string]*Machine{}}
}

func (f *fakeMachineRepo) Create(_ context.Context, m *Machine) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *m
	f.machines[m.ID] = &cp
	return nil
}

func (f *fakeMachineRepo) Get(_ context.Context, id string) (*Machine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.machines[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (f *fakeMachineRepo) GetByName(_ context.Context, name string) (*Machine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.machines {
		if m.Name == name {
			cp := *m
			return &cp, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeMachineRepo) List(_ context.Context) ([]*Machine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*Machine, 0, len(f.machines))
	for _, m := range f.machines {
		cp := *m
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeMachineRepo) ListIn(ctx context.Context, ids []string) ([]*Machine, error) {
	all, err := f.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []*Machine
	for _, m := range all {
		if slices.Contains(ids, m.ID) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeMachineRepo) Update(_ context.Context, id string, p MachinePatch, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.machines[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	if p.Name != "" {
		m.Name = p.Name
	}
	if p.StackRoot != "" {
		m.StackRoot = p.StackRoot
	}
	if p.DiskAlert != nil {
		m.DiskAlert = *p.DiskAlert
	}
	return nil
}

func (f *fakeMachineRepo) SetShell(_ context.Context, id string, enabled bool, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.machines[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	m.ShellEnabled = enabled
	return nil
}

func (f *fakeMachineRepo) Touch(_ context.Context, id, reportedHostname string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.machines[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	m.ReportedHostname = reportedHostname
	m.LastSeen = at
	f.touches++
	return nil
}

func (f *fakeMachineRepo) SeenAt(_ context.Context, id string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.machines[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	if at.After(m.LastSeen) {
		m.LastSeen = at
	}
	return nil
}

func (f *fakeMachineRepo) Dependents(context.Context, string) (MachineDependents, error) {
	return f.dependents, nil
}

func (f *fakeMachineRepo) Delete(_ context.Context, m *Machine, _ time.Time, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.machines[m.ID]; !ok {
		return apperrs.ErrNotFound
	}
	delete(f.machines, m.ID)
	f.deleted = append(f.deleted, evt)
	return nil
}

// fakeUpgradeRepo is an in-memory runner.UpgradeRepo for usecase/handler tests.
type fakeUpgradeRepo struct {
	mu        sync.Mutex
	upgrades  map[string]*Upgrade
	createErr error
}

func newFakeUpgradeRepo() *fakeUpgradeRepo {
	return &fakeUpgradeRepo{upgrades: map[string]*Upgrade{}}
}

func (f *fakeUpgradeRepo) Create(_ context.Context, u *Upgrade) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	cp := *u
	f.upgrades[u.ID] = &cp
	return nil
}

func (f *fakeUpgradeRepo) GetByID(_ context.Context, id string) (*Upgrade, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.upgrades[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

// Latest returns the record with the newest CreatedAt; ties (same test-fixture timestamp) return either, which
// tests avoid by giving fixtures distinct timestamps.
func (f *fakeUpgradeRepo) Latest(_ context.Context) (*Upgrade, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var latest *Upgrade
	for _, u := range f.upgrades {
		if latest == nil || u.CreatedAt.After(latest.CreatedAt) {
			latest = u
		}
	}
	if latest == nil {
		return nil, apperrs.ErrNotFound
	}
	cp := *latest
	return &cp, nil
}

func (f *fakeUpgradeRepo) ListUnresolved(_ context.Context) ([]*Upgrade, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Upgrade
	for _, u := range f.upgrades {
		if u.unresolved() {
			cp := *u
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeUpgradeRepo) SetStatus(_ context.Context, id, status, errMsg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.upgrades[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	u.Status = status
	u.Error = errMsg
	u.UpdatedAt = time.Now().UTC()
	return nil
}

// fakeBus records published events and dispatches to subscribed handlers
// synchronously, so handler tests are deterministic.
type fakeBus struct {
	mu         sync.Mutex
	handlers   map[string][]eventbus.Handler
	published  []eventbus.Event
	publishErr error
}

func newFakeBus() *fakeBus {
	return &fakeBus{handlers: map[string][]eventbus.Handler{}}
}

func (f *fakeBus) Publish(ctx context.Context, topic string, payload any) error {
	f.mu.Lock()
	if f.publishErr != nil {
		f.mu.Unlock()
		return f.publishErr
	}
	data, err := json.Marshal(payload)
	if err != nil {
		f.mu.Unlock()
		return err
	}
	ev := eventbus.Event{Topic: topic, Payload: data, Timestamp: time.Now()}
	f.published = append(f.published, ev)
	subs := append([]eventbus.Handler(nil), f.handlers[topic]...)
	f.mu.Unlock()
	// Dispatch outside the lock: a handler that publishes back (e.g. Cancel
	// reporting deploy.status_changed) must not re-enter the mutex.
	for _, h := range subs {
		if err := h(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeBus) Subscribe(_ context.Context, topic string, h eventbus.Handler) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[topic] = append(f.handlers[topic], h)
	return nil
}

func (f *fakeBus) handlerCount(topic string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.handlers[topic])
}

func (f *fakeBus) topicEvents(topic string) []eventbus.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []eventbus.Event
	for _, ev := range f.published {
		if ev.Topic == topic {
			out = append(out, ev)
		}
	}
	return out
}

// fakeEnvLookup is a test double for EnvLookup, keyed by deploy id.
type fakeEnvLookup struct {
	values map[string]map[string]string
	err    error
}

func (f *fakeEnvLookup) ResolveEnv(_ context.Context, deployID string) (map[string]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.values[deployID], nil
}

// fakeExecutor is the client-side Executor whose Build/Deploy behavior is
// pluggable per test. It records the requests it received.
type fakeExecutor struct {
	mu           sync.Mutex
	builds       []DeployRequestedEvent
	deploys      []DeployRequestedEvent
	upgrades     []Frame
	joinCalls    []joinNetworksCall
	routeCalls   []string
	teardowns    []string
	sleeps       []string
	sleepErr     error
	dockerID     string
	sleepGate    chan struct{}
	buildFn      func(ctx context.Context, req DeployRequestedEvent, send func(Frame))
	deployFn     func(ctx context.Context, req DeployRequestedEvent, send func(Frame))
	discoverFn   func(ctx context.Context) (DiscoverReport, error)
	joinNetworks func(ctx context.Context, gatewayContainer string, networks []string, send func(Frame))
	upgradeFn    func(ctx context.Context, req Frame, send func(Frame))
	logsFn       func(ctx context.Context, req Frame, send func(Frame))
	containerRun func(ctx context.Context, req Frame, send func(Frame)) Frame
	uninstalls   []string
	scanStarted  chan []string
	scanGate     chan struct{}
	scanCleaned  chan struct{}
}

func (f *fakeExecutor) BuildImages(context.Context, DeployRequestedEvent, string, func(Frame)) ([]ImageTag, error) {
	return nil, nil
}

func (f *fakeExecutor) DropImages(context.Context, []ImageTag) {}

func (f *fakeExecutor) PlanBuild(context.Context, DeployRequestedEvent) (*RailpackPlan, error) {
	return &RailpackPlan{Version: railpackVersion}, nil
}

func (f *fakeExecutor) SaveImages(context.Context, []ImageTag, io.Writer) error { return nil }

func (f *fakeExecutor) Logs(ctx context.Context, req Frame, send func(Frame)) {
	f.mu.Lock()
	fn := f.logsFn
	f.mu.Unlock()
	if fn == nil {
		send(Frame{Type: FrameLogsEnd, ID: req.ID})
		return
	}
	fn(ctx, req, send)
}

func (f *fakeExecutor) RunInContainer(ctx context.Context, req Frame, send func(Frame)) Frame {
	f.mu.Lock()
	fn := f.containerRun
	f.mu.Unlock()
	if fn == nil {
		return Frame{Type: FrameShellResult, ID: req.ID, Status: ShellStatusSucceeded}
	}
	return fn(ctx, req, send)
}

func (f *fakeExecutor) Uninstall(_ context.Context, kind, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uninstalls = append(f.uninstalls, strings.TrimSpace(kind+" "+name))
	return nil
}

func (f *fakeExecutor) uninstalled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.uninstalls...)
}

func (f *fakeExecutor) Discover(ctx context.Context) (DiscoverReport, error) {
	f.mu.Lock()
	fn := f.discoverFn
	f.mu.Unlock()
	if fn == nil {
		return DiscoverReport{}, nil
	}
	return fn(ctx)
}

type joinNetworksCall struct {
	GatewayContainer string
	Networks         []string
}

func (f *fakeExecutor) Build(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
	f.mu.Lock()
	f.builds = append(f.builds, req)
	fn := f.buildFn
	f.mu.Unlock()
	if fn == nil {
		fn = succeedBuild
	}
	fn(ctx, req, send)
}

func (f *fakeExecutor) Deploy(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
	f.mu.Lock()
	f.deploys = append(f.deploys, req)
	fn := f.deployFn
	f.mu.Unlock()
	if fn == nil {
		fn = succeedDeploy
	}
	fn(ctx, req, send)
}

func (f *fakeExecutor) JoinNetworks(ctx context.Context, gatewayContainer string, networks []string, send func(Frame)) {
	f.mu.Lock()
	f.joinCalls = append(f.joinCalls, joinNetworksCall{GatewayContainer: gatewayContainer, Networks: networks})
	fn := f.joinNetworks
	f.mu.Unlock()
	if fn == nil {
		send(Frame{Type: FrameJoinNetworksResult, GatewayContainer: gatewayContainer, Status: BuildStatusSuccess})
		return
	}
	fn(ctx, gatewayContainer, networks, send)
}

func (f *fakeExecutor) SetRoutes(ctx context.Context, gatewayContainer, routes string, send func(Frame)) {
	f.mu.Lock()
	f.routeCalls = append(f.routeCalls, gatewayContainer+" "+routes)
	f.mu.Unlock()
	send(Frame{Type: FrameGatewayRoutesResult, GatewayContainer: gatewayContainer, Status: BuildStatusSuccess})
}

func (f *fakeExecutor) Teardown(ctx context.Context, req Frame, send func(Frame)) {
	f.mu.Lock()
	f.teardowns = append(f.teardowns, req.Strategy+" "+req.StackSlug)
	f.mu.Unlock()
	send(Frame{Type: FrameStackTeardownResult, StackSlug: req.StackSlug, Status: BuildStatusSuccess})
}

// ScanImages waits until it is stopped or scanGate closes; scanCleaned is what a stopped one leaves to do.
func (f *fakeExecutor) ScanImages(ctx context.Context, containers []string) (ScanReport, error) {
	f.scanStarted <- containers
	select {
	case <-ctx.Done():
		<-f.scanCleaned
		return ScanReport{}, ctx.Err()
	case <-f.scanGate:
		return ScanReport{Images: []imagescan.Image{{Image: "acme/api"}}}, nil
	}
}

func (f *fakeExecutor) ClearScanner(context.Context) {}

// SleepStack and WakeStack record what they were asked, and wait for sleepGate when a test sets one.
func (f *fakeExecutor) SleepStack(_ context.Context, slug, strategy string) error {
	return f.slept("sleep " + strategy + " " + slug)
}

func (f *fakeExecutor) WakeStack(_ context.Context, req Frame) error {
	return f.slept("wake " + req.Strategy + " " + req.StackSlug)
}

func (f *fakeExecutor) DockerID(context.Context) (string, error) { return f.dockerID, nil }

func (f *fakeExecutor) StopLeft(_ context.Context, req Frame) (string, error) {
	return "stopped " + req.StackSlug + "-web-1", f.slept(fmt.Sprintf("stop %s of %s under %s older than %ds", req.StackSlug, req.StackID, req.StackRoot, req.OlderThanSeconds))
}

func (f *fakeExecutor) slept(what string) error {
	if f.sleepGate != nil {
		<-f.sleepGate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sleeps = append(f.sleeps, what)
	return f.sleepErr
}

func (f *fakeExecutor) Upgrade(ctx context.Context, req Frame, send func(Frame)) {
	f.mu.Lock()
	f.upgrades = append(f.upgrades, req)
	fn := f.upgradeFn
	f.mu.Unlock()
	if fn == nil {
		send(Frame{Type: FrameUpgradeResult, ID: req.ID, Status: UpgradeStatusStarted, Log: "helper-id"})
		return
	}
	fn(ctx, req, send)
}

func (f *fakeExecutor) buildIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.builds))
	for _, b := range f.builds {
		out = append(out, b.ID)
	}
	return out
}

func succeedBuild(_ context.Context, req DeployRequestedEvent, send func(Frame)) {
	// A repo-driven build job ends with a deploy_result: the runner builds
	// where it deploys, so build_result is a phase terminal and the deploy
	// result frees the runner.
	send(Frame{Type: FrameBuildProgress, ID: req.ID, Step: 1, Total: 1})
	send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusSuccess})
	send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusHealthy})
}

func succeedDeploy(_ context.Context, req DeployRequestedEvent, send func(Frame)) {
	send(Frame{Type: FrameDeployProgress, ID: req.ID, Phase: DeployPhaseHealthy})
	send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusHealthy})
}

// wsTestServer accepts WebSocket connections and runs serve for each one.
func wsTestServer(t *testing.T, serve func(ctx context.Context, conn *websocket.Conn)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// The handler returns immediately, which cancels r.Context(); the
		// connection itself stays alive, so serve runs on an independent ctx.
		go func() {
			defer func() { _ = conn.CloseNow() }() //nolint:errcheck // server-side handler goroutine outlives the test; the client usually already closed this conn
			serve(context.Background(), conn)
		}()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func wsURL(srv *httptest.Server) string {
	return "ws" + srv.URL[len("http"):]
}

// dialRunner connects to the handler as the runner holding credential, with query as the reported build info.
func dialRunner(ctx context.Context, srv *httptest.Server, credential, query string) (*websocket.Conn, *http.Response, error) {
	return websocket.Dial(ctx, wsURL(srv)+query, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + credential}},
	})
}

func (f *fakeRunnerRepo) heartbeatCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heartbeats
}

func (f *fakeExecutor) Database(context.Context, Frame) Frame { return Frame{} }

func (f *fakeExecutor) SendDump(Frame, io.ReadWriter) error { return nil }

func (f *fakeExecutor) ReceiveDump(Frame, io.ReadWriter) error { return nil }
