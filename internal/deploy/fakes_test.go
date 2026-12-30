package deploy

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// fakeRepo is an in-memory deploy.Repo for use-case tests.
type fakeRepo struct {
	mu        sync.Mutex
	stored    map[string]*Deploy
	outbox    []eventbus.OutboxEvent
	createErr error
	getErr    error
	updateErr error
	appendErr error
	cancelErr error
	logs      map[string][]LogLine
	// pageScope and pageFilter are what the last Page call was given.
	pageScope  DeployScope
	pageFilter DeployFilter
	waiting    map[string]WaitingPush
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{stored: map[string]*Deploy{}, logs: map[string][]LogLine{}, waiting: map[string]WaitingPush{}}
}

func seedDeploy(t *testing.T, repo *fakeRepo, d *Deploy) {
	t.Helper()
	require.NoError(t, repo.Create(t.Context(), d))
}

func (f *fakeRepo) Create(_ context.Context, d *Deploy, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	if _, ok := f.stored[d.ID]; ok {
		return apperrs.ErrConflict
	}
	f.stored[d.ID] = d
	if f.waiting[d.StackID].Ref == d.Ref {
		delete(f.waiting, d.StackID)
	}
	f.outbox = append(f.outbox, evts...)
	return nil
}

// CancelRequested enqueues a deploy.cancel_requested outbox row, mirroring
// the storage implementation's no-local-write shape.
func (f *fakeRepo) CancelRequested(_ context.Context, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancelErr != nil {
		return f.cancelErr
	}
	f.outbox = append(f.outbox, evt)
	return nil
}

// of returns the last outbox event enqueued for a topic.
func (f *fakeRepo) of(topic string) eventbus.OutboxEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var evt eventbus.OutboxEvent
	for _, e := range f.outbox {
		if e.Topic == topic {
			evt = e
		}
	}
	return evt
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	d, ok := f.stored[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return d, nil
}

func (f *fakeRepo) List(_ context.Context) ([]*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*Deploy, 0, len(f.stored))
	for _, d := range f.stored {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b *Deploy) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (f *fakeRepo) ListByService(_ context.Context, service string) ([]*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Deploy
	for _, d := range f.stored {
		if d.Service == service {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListByStackID(_ context.Context, stackID string) ([]*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Deploy
	for _, d := range f.stored {
		if d.StackID == stackID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListRecentByStackID(ctx context.Context, stackID string, limit int) ([]*Deploy, error) {
	all, err := f.ListByStackID(ctx, stackID)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(all, func(a, b *Deploy) int { return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), strings.Compare(b.ID, a.ID)) })
	return all[:min(len(all), limit)], nil
}

func (f *fakeRepo) LatestByStackIDs(ctx context.Context, stackIDs []string) (map[string]*Deploy, error) {
	out := map[string]*Deploy{}
	for _, id := range stackIDs {
		recent, err := f.ListRecentByStackID(ctx, id, 1)
		if err != nil {
			return nil, err
		}
		for _, d := range recent {
			out[id] = d
		}
	}
	return out, nil
}

func (f *fakeRepo) ListByStatus(_ context.Context, status Status) ([]*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Deploy
	for _, d := range f.stored {
		if d.Status == status {
			out = append(out, d)
		}
	}
	return out, nil
}

// Page keeps the deploys of f's stack and status newest first; it records scope rather than applying it, which the
// storage tests cover against real SQL.
func (f *fakeRepo) Page(_ context.Context, filter DeployFilter, scope DeployScope, w paging.Window) ([]*Deploy, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pageScope, f.pageFilter = scope, filter
	var out []*Deploy
	for _, d := range f.stored {
		if (filter.StackID == "" || d.StackID == filter.StackID) && (filter.Status == "" || d.Status == filter.Status) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b *Deploy) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out[min(w.Offset, len(out)):min(w.Offset+w.Limit, len(out))], len(out), nil
}

func (f *fakeRepo) HasActive(_ context.Context, stackID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.stored {
		if d.StackID == stackID && (d.Status == StatusPending || d.Status == StatusRunning) {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) HealthyAt(_ context.Context, stackID string, at time.Time) (*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var newest *Deploy
	for _, d := range f.stored {
		if d.StackID == stackID && d.Status == StatusHealthy && !d.UpdatedAt.After(at) && (newest == nil || d.UpdatedAt.After(newest.UpdatedAt)) {
			newest = d
		}
	}
	if newest == nil {
		return nil, apperrs.ErrNotFound
	}
	return newest, nil
}

// RollbackTarget is LastHealthy here; the rule for the version that is up is the query's, and its test runs on the store.
func (f *fakeRepo) RollbackTarget(ctx context.Context, stackID string) (*Deploy, error) {
	return f.LastHealthy(ctx, stackID)
}

func (f *fakeRepo) HealthyBeforeVersion(ctx context.Context, stackID, _ string) (*Deploy, error) {
	return f.LastHealthy(ctx, stackID)
}

// StartedOn leaves out failed deploys that got as far as their containers, a rule of the query's.
func (f *fakeRepo) StartedOn(_ context.Context, stackID string) ([]StartedOn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []StartedOn
	for _, d := range f.stored {
		if d.StackID == stackID && d.Status == StatusHealthy {
			out = append(out, StartedOn{Machine: d.Target, Last: d.CreatedAt})
		}
	}
	return out, nil
}

// HasStarted leaves out copies and failed deploys that got as far as their containers: those rules are the query's.
func (f *fakeRepo) HasStarted(_ context.Context, stackID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.stored {
		if d.StackID == stackID && d.Status != StatusFailed {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) LastHealthy(_ context.Context, stackID string) (*Deploy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var newest *Deploy
	for _, d := range f.stored {
		if d.StackID != stackID || d.Status != StatusHealthy {
			continue
		}
		if newest == nil || d.CreatedAt.After(newest.CreatedAt) {
			newest = d
		}
	}
	if newest == nil {
		return nil, apperrs.ErrNotFound
	}
	return newest, nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, id string, status Status, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	d, ok := f.stored[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.Status = status
	d.UpdatedAt = time.Now().UTC()
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (*fakeRepo) SetOldServes(context.Context, string) error { return nil }

func (f *fakeRepo) SetAddress(_ context.Context, id, address string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.stored[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.Address = address
	d.UpdatedAt = time.Now().UTC()
	return nil
}

func (f *fakeRepo) SetBuiltWith(_ context.Context, id, builtWith string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.stored[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.BuiltWith = builtWith
	return nil
}

func (f *fakeRepo) SetCommit(_ context.Context, id, commit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.stored[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.Commit = commit
	return nil
}

func (f *fakeRepo) AppendLogLines(_ context.Context, id string, lines []LogLine, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.appendErr != nil {
		return f.appendErr
	}
	if _, ok := f.stored[id]; !ok {
		return apperrs.ErrNotFound
	}
	for _, l := range lines {
		l.Seq = int64(len(f.logs[id]) + 1)
		f.logs[id] = append(f.logs[id], l)
	}
	f.outbox = append(f.outbox, evts...)
	return nil
}

// updatedEvents decodes every deploy.updated outbox row, in the order enqueued.
func (f *fakeRepo) updatedEvents() []DeployUpdatedEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []DeployUpdatedEvent
	for _, e := range f.outbox {
		if e.Topic != TopicDeployUpdated {
			continue
		}
		out = append(out, e.Payload.(DeployUpdatedEvent))
	}
	return out
}

func (f *fakeRepo) ListLogLines(_ context.Context, id string, after int64) ([]LogLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []LogLine{}
	for _, l := range f.logs[id] {
		if l.Seq > after {
			out = append(out, l)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListLogTail(_ context.Context, id string, limit int) ([]LogLine, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.logs[id]
	return append([]LogLine{}, all[max(0, len(all)-limit):]...), len(all), nil
}

// fakeStackRepo is an in-memory deploy.StackRepo for use-case tests.
type fakeStackRepo struct {
	mu     sync.Mutex
	stored map[string]*Stack
	// containers is where CreateWith puts a stack's containers.
	containers *fakeContainerRepo
	createErr  error
	getErr     error
	updateErr  error
	deleteErr  error
	listErr    error
	outbox     []eventbus.OutboxEvent
}

func newFakeStackRepo() *fakeStackRepo {
	return &fakeStackRepo{stored: map[string]*Stack{}}
}

func (f *fakeStackRepo) Create(_ context.Context, stack *Stack, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	if _, ok := f.stored[stack.ID]; ok {
		return apperrs.ErrConflict
	}
	cp := *stack
	f.stored[stack.ID] = &cp
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeStackRepo) CreateWith(ctx context.Context, stack *Stack, containers []Container, evts ...eventbus.OutboxEvent) error {
	if err := f.Create(ctx, stack, evts...); err != nil {
		return err
	}
	for _, c := range containers {
		if err := f.containers.Create(ctx, &c); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeStackRepo) GetByID(_ context.Context, id string) (*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	stack, ok := f.stored[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *stack
	return &cp, nil
}

func (f *fakeStackRepo) SetRequireLogin(_ context.Context, ids []string, on bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		f.stored[id].RequireLogin = on
	}
	return ids, nil
}

func (f *fakeStackRepo) ListByIDs(ctx context.Context, ids []string) ([]*Stack, error) {
	var out []*Stack
	for _, id := range ids {
		if st, err := f.GetByID(ctx, id); err == nil {
			out = append(out, st)
		}
	}
	return out, nil
}

func (f *fakeStackRepo) GetBySlugAndMachine(_ context.Context, slug, machine string) (*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, stack := range f.stored {
		if stack.Slug == slug && stack.Machine == machine {
			cp := *stack
			return &cp, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeStackRepo) ListByName(_ context.Context, name string) ([]*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Stack
	for _, stack := range f.stored {
		if stack.Name == name {
			cp := *stack
			out = append(out, &cp)
		}
	}
	return out, nil
}

// ListReached keeps the base stacks scope reaches; workspaces are tested over real storage.
func (f *fakeStackRepo) ListReached(ctx context.Context, projectID, workspaceID string, scope DeployScope) ([]*Stack, error) {
	if workspaceID != "" {
		return nil, errors.New("fakeStackRepo has no projects; workspace listing is tested over real storage")
	}
	all, err := f.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := []*Stack{}
	for _, st := range all {
		inProject := slices.Contains(scope.ProjectIDs, st.ProjectID) && !slices.Contains(scope.Denied, st.ID)
		reached := scope.All || (st.ProjectID == "" && scope.Anywhere) || inProject || slices.Contains(scope.Allowed, st.ID)
		if st.DerivedFrom == "" && reached {
			out = append(out, st)
		}
	}
	slices.SortFunc(out, func(a, b *Stack) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Page pages ListReached; the filters are tested over real storage.
func (f *fakeStackRepo) Page(ctx context.Context, q StackFilter, scope DeployScope, w paging.Window) ([]*Stack, int, error) {
	all, err := f.ListReached(ctx, q.ProjectID, q.WorkspaceID, scope)
	start := min(w.Offset, len(all))
	return all[start:min(start+w.Limit, len(all))], len(all), err
}

func (f *fakeStackRepo) ListByProject(_ context.Context, projectID string) ([]*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []*Stack
	for _, stack := range f.stored {
		if projectID == "" || stack.ProjectID == projectID {
			cp := *stack
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeStackRepo) ListByBuildRepo(_ context.Context, owner, name string) ([]*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Stack
	for _, stack := range f.stored {
		if stack.DerivedFrom != "" || stack.BuildSource == nil {
			continue
		}
		if stack.BuildSource.RepoOwner == owner && stack.BuildSource.RepoName == name {
			cp := *stack
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeStackRepo) ListByDerivedFrom(_ context.Context, baseStackID string) ([]*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Stack
	for _, stack := range f.stored {
		if stack.DerivedFrom == baseStackID {
			cp := *stack
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeStackRepo) ListWithErrorRate(context.Context) ([]*Stack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Stack
	for _, st := range f.stored {
		if st.ErrorRate.Enabled {
			cp := *st
			out = append(out, &cp)
		}
	}
	slices.SortFunc(out, func(a, b *Stack) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fakeStackRepo) Update(_ context.Context, stack *Stack, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	if _, ok := f.stored[stack.ID]; !ok {
		return apperrs.ErrNotFound
	}
	cp := *stack
	f.stored[stack.ID] = &cp
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeStackRepo) SetSecretsChanged(_ context.Context, id string, names []string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	stack, ok := f.stored[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	stack.SecretsChanged = names
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeStackRepo) CrashNoticesLost(_ context.Context, _ *Stack, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeStackRepo) Delete(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.stored[id]; !ok {
		return apperrs.ErrNotFound
	}
	delete(f.stored, id)
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeStackRepo) topics() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.outbox))
	for _, evt := range f.outbox {
		out = append(out, evt.Topic)
	}
	return out
}

// fakeContainerRepo is an in-memory deploy.ServiceRepo (containers) for use-case tests.
type fakeContainerRepo struct {
	mu     sync.Mutex
	stored map[string]*Container
	// reads counts container listings, each one statement in storage.
	reads int
	// onUpsert runs ahead of each upsert.
	onUpsert func()
}

func newFakeContainerRepo() *fakeContainerRepo {
	return &fakeContainerRepo{stored: map[string]*Container{}}
}

func (f *fakeContainerRepo) Create(_ context.Context, svc *Container) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *svc
	f.stored[svc.ID] = &cp
	return nil
}

func (f *fakeContainerRepo) Upsert(_ context.Context, svc *Container) error {
	if f.onUpsert != nil {
		f.onUpsert()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.stored {
		if existing.StackID == svc.StackID && existing.Name == svc.Name {
			cp := *svc
			cp.ID = existing.ID
			f.stored[existing.ID] = &cp
			return nil
		}
	}
	cp := *svc
	f.stored[svc.ID] = &cp
	return nil
}

func (f *fakeContainerRepo) SetStopped(_ context.Context, id string, at time.Time, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored[id].StoppedAt = at
	return nil
}

func (f *fakeContainerRepo) Rename(_ context.Context, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if svc, ok := f.stored[id]; ok {
		svc.Name = name
	}
	return nil
}

func (f *fakeContainerRepo) ListByStack(_ context.Context, stackID string) ([]*Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	var out []*Container
	for _, svc := range f.stored {
		if svc.StackID == stackID {
			cp := *svc
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeContainerRepo) ListByStacks(_ context.Context, stackIDs []string) ([]*Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	var out []*Container
	for _, svc := range f.stored {
		if slices.Contains(stackIDs, svc.StackID) {
			cp := *svc
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeContainerRepo) Get(_ context.Context, id string) (*Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	svc, ok := f.stored[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	cp := *svc
	return &cp, nil
}

func (f *fakeContainerRepo) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.stored, id)
	return nil
}

func (f *fakeContainerRepo) DeleteByStack(_ context.Context, stackID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, svc := range f.stored {
		if svc.StackID == stackID {
			delete(f.stored, id)
		}
	}
	return nil
}

// fakeProjects is an in-memory deploy.ProjectStore for use-case tests.
type fakeProjects struct {
	exists   map[string]bool
	repos    map[string][]string // projectID -> "owner/name"
	tests    map[string]bool     // "owner/name" attached as a tests repository
	repoErr  error
	testsErr error
	// workspaceErr fails the workspace lookup an outage event needs.
	workspaceErr error
}

func newFakeProjects() *fakeProjects {
	return &fakeProjects{exists: map[string]bool{}, repos: map[string][]string{}, tests: map[string]bool{}}
}

func (f *fakeProjects) ProjectExists(_ context.Context, projectID string) (bool, error) {
	return f.exists[projectID], nil
}

// WorkspaceOf puts every project in ws-1, the workspace outage events name.
func (f *fakeProjects) WorkspaceOf(context.Context, string) (string, error) {
	return "ws-1", f.workspaceErr
}

func (f *fakeProjects) LinkRepo(_ context.Context, projectID, owner, name string) error {
	if f.repoErr != nil {
		return f.repoErr
	}
	full := owner + "/" + name
	for _, r := range f.repos[projectID] {
		if r == full {
			return nil
		}
	}
	f.repos[projectID] = append(f.repos[projectID], full)
	return nil
}

func (f *fakeProjects) RepoElsewhere(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (f *fakeProjects) IsTestsRepo(_ context.Context, owner, name string) (bool, error) {
	if f.testsErr != nil {
		return false, f.testsErr
	}
	return f.tests[owner+"/"+name], nil
}

func (f *fakeProjects) AttachedRepo(_ context.Context, projectID, owner, name string) (string, string, error) {
	if f.repoErr != nil {
		return "", "", f.repoErr
	}
	for _, r := range f.repos[projectID] {
		if strings.EqualFold(r, owner+"/"+name) {
			attachedOwner, attachedName, _ := strings.Cut(r, "/")
			return attachedOwner, attachedName, nil
		}
	}
	return "", "", nil
}

func (f *fakeRepo) Orphaned(context.Context) ([]*Deploy, error) { return nil, nil }

func (f *fakeRepo) DropEndedRequests(context.Context) error { return nil }

func (f *fakeRepo) KeepPush(_ context.Context, p WaitingPush, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waiting[p.StackID] = p
	return nil
}

func (f *fakeRepo) WaitingPush(_ context.Context, stackID string) (*WaitingPush, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.waiting[stackID]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return &p, nil
}

func (f *fakeRepo) StacksWithWaitingPush(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.waiting)), nil
}

func (f *fakeRepo) DropPush(_ context.Context, stackID string, _ ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.waiting, stackID)
	return nil
}
