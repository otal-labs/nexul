package docs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var fixedNow = time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)

// fakeRepo is an in-memory docs.Repo for use-case tests.
type fakeRepo struct {
	mu        sync.Mutex
	docs      map[string]*Doc
	trashed   map[string]*Doc
	versions  map[string][]*DocVersion
	folders   []*Folder
	events    []eventbus.OutboxEvent
	createErr error
	getErr    error
	listErr   error
	updateErr error
	commitErr error
	deleteErr error
	searchErr error
	watching  map[string]bool
	// rounds and questions back the clarification methods in clarification_test.go.
	rounds     []*ClarificationRound
	questions  []*ClarificationQuestion
	clarifyErr error
	// changes backs the change request methods in change_requests_test.go.
	changes   map[string]*ChangeRequest
	changeErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{docs: map[string]*Doc{}, trashed: map[string]*Doc{}, versions: map[string][]*DocVersion{}}
}

func (f *fakeRepo) Create(_ context.Context, d *Doc, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	if _, ok := f.docs[d.ID]; ok {
		return apperrs.ErrConflict
	}
	f.docs[d.ID] = d
	f.appendVersion(d)
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (*Doc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	d, ok := f.docs[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return d, nil
}

func (f *fakeRepo) List(_ context.Context) ([]*Doc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]*Doc, 0, len(f.docs))
	for _, d := range f.docs {
		out = append(out, d)
	}
	return out, nil
}

func (f *fakeRepo) ListByProject(_ context.Context, projectID string) ([]*Doc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]*Doc, 0, len(f.docs))
	for _, d := range f.docs {
		if d.ProjectID == projectID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) IDsInProject(ctx context.Context, projectID string, ids []string) ([]string, error) {
	ds, err := f.ListByProject(ctx, projectID)
	var out []string
	for _, d := range ds {
		if slices.Contains(ids, d.ID) {
			out = append(out, d.ID)
		}
	}
	return out, err
}

// Page keeps f's project, folder, archived state, and a substring query, ordered by id, and a search's Read scope;
// the project scope is the storage tests' to cover.
func (f *fakeRepo) Page(ctx context.Context, filter DocFilter, scope DocScope, w paging.Window) ([]*Doc, int, error) {
	if filter.Query != "" && f.searchErr != nil {
		return nil, 0, f.searchErr
	}
	ids, err := f.matching(filter, filter.Query == "" && filter.IncludeArchived)
	if err != nil {
		return nil, 0, err
	}
	if read := scope.Read; read != nil {
		ids = slices.DeleteFunc(ids, func(id string) bool {
			return !slices.Contains(read.Allowed, id) && (slices.Contains(read.Denied, id) || !slices.Contains(read.ProjectIDs, f.docs[id].ProjectID))
		})
	}
	ds, err := f.ListByIDs(ctx, ids[min(w.Offset, len(ids)):min(w.Offset+w.Limit, len(ids))])
	return ds, len(ids), err
}

func (f *fakeRepo) matching(filter DocFilter, archived bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var ids []string
	for _, d := range f.docs {
		text := strings.ToLower(d.Title + " " + d.Body)
		if (filter.ProjectID == "" || d.ProjectID == filter.ProjectID) && (filter.FolderID == "" || d.FolderID == filter.FolderID) &&
			(archived || !d.Archived) && strings.Contains(text, strings.ToLower(filter.Query)) {
			ids = append(ids, d.ID)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (f *fakeRepo) ListByIDs(_ context.Context, ids []string) ([]*Doc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*Doc, 0, len(ids))
	for _, id := range ids {
		if d, ok := f.docs[id]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) Update(_ context.Context, d *Doc, _, via string, events SavedEvents) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	if _, ok := f.docs[d.ID]; !ok {
		return apperrs.ErrNotFound
	}
	if d.Accepting != nil {
		if err := f.decide(d.Accepting.RequestID, ChangeAccepted, d.Accepting.DecidedBy, nil); err != nil {
			return err
		}
	}
	d.Version++
	f.docs[d.ID] = d
	f.appendVersion(d)
	f.versions[d.ID][len(f.versions[d.ID])-1].Via = via
	f.events = append(f.events, events.Of(d)...)
	return nil
}

func (f *fakeRepo) Delete(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.trashed[id]; !ok {
		return apperrs.ErrNotFound
	}
	delete(f.trashed, id)
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) GetTrashed(_ context.Context, id string) (*Doc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.trashed[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return d, nil
}

func (f *fakeRepo) GetOrTrashed(ctx context.Context, id string) (*Doc, error) {
	if d, err := f.GetTrashed(ctx, id); err == nil {
		return d, nil
	}
	return f.GetByID(ctx, id)
}

func (f *fakeRepo) Trash(_ context.Context, id, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	d, ok := f.docs[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.DeletedAt, d.DeletedBy = &at, by
	f.trashed[id] = d
	delete(f.docs, id)
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) RestoreFromTrash(_ context.Context, id, folderID string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.trashed[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.FolderID, d.DeletedAt, d.DeletedBy = folderID, nil, ""
	f.docs[id] = d
	delete(f.trashed, id)
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) SetArchived(_ context.Context, id string, archived bool, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.docs[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.Archived = archived
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) SetLocked(_ context.Context, id string, locked bool, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.docs[id]
	if !ok {
		return apperrs.ErrNotFound
	}
	d.Locked = locked
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) Locked(ctx context.Context, id string) (bool, error) {
	d, err := f.GetByID(ctx, id)
	return err == nil && d.Locked, err
}

func (f *fakeRepo) CloseTo(context.Context, DocFilter, DocScope, *meaning.Query) ([]string, error) {
	return nil, nil
}

func (f *fakeRepo) Search(_ context.Context, query string, limit int) ([]SearchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	var out []SearchResult
	for _, d := range f.docs {
		if strings.Contains(strings.ToLower(d.Title), strings.ToLower(query)) || strings.Contains(strings.ToLower(d.Body), strings.ToLower(query)) {
			out = append(out, SearchResult{ID: d.ID, Title: d.Title})
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeRepo) ListVersions(_ context.Context, docID string) ([]*DocVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]*DocVersion(nil), f.versions[docID]...)
	slices.SortFunc(out, func(a, b *DocVersion) int { return b.Version - a.Version })
	return out, nil
}

func (f *fakeRepo) ListVersionSummaries(_ context.Context, docID string) ([]VersionSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []VersionSummary{}
	for _, v := range f.versions[docID] {
		out = append(out, VersionSummary{Version: v.Version, CreatedAt: v.CreatedAt, Name: v.Name, EditorIDs: v.EditorIDs, Via: v.Via})
	}
	slices.SortFunc(out, func(a, b VersionSummary) int { return b.Version - a.Version })
	return out, nil
}

func (f *fakeRepo) GetVersion(_ context.Context, docID string, version int) (*DocVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.versions[docID] {
		if v.Version == version {
			return v, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeRepo) appendVersion(d *Doc) {
	f.versions[d.ID] = append(f.versions[d.ID], &DocVersion{
		DocID: d.ID, Version: d.Version, Title: d.Title, Body: d.Body, CreatedAt: d.UpdatedAt,
	})
}

func (f *fakeRepo) CommitBody(_ context.Context, d *Doc, _ string, events SavedEvents) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.commitErr != nil {
		return f.commitErr
	}
	if _, ok := f.docs[d.ID]; !ok {
		return apperrs.ErrNotFound
	}
	d.Version++
	f.docs[d.ID] = d
	f.events = append(f.events, events.Of(d)...)
	return nil
}

// ListWatchers and SetWatching keep only explicit choices; auto-adds are a storage concern, tested against SQLite.
func (f *fakeRepo) ListWatchers(_ context.Context, docID string) ([]*Watcher, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []*Watcher{}
	for key, on := range f.watching {
		if doc, user, _ := strings.Cut(key, "/"); on && doc == docID {
			out = append(out, &Watcher{UserID: user, Source: WatcherManual})
		}
	}
	return out, nil
}

func (f *fakeRepo) SetWatching(_ context.Context, docID, userID string, watching bool, _ time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.watching == nil {
		f.watching = map[string]bool{}
	}
	f.watching[docID+"/"+userID] = watching
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) CreateNamedVersion(_ context.Context, v *DocVersion) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.docs[v.DocID]; !ok {
		return apperrs.ErrNotFound
	}
	d := f.docs[v.DocID]
	d.Version++
	v.Version, v.Title, v.Body = d.Version, d.Title, d.Body
	f.versions[v.DocID] = append(f.versions[v.DocID], v)
	return nil
}

func (f *fakeRepo) AppendSittingVersion(context.Context, string, []string, time.Time) error {
	return nil
}

func (f *fakeRepo) eventsFor(topic string) []eventbus.OutboxEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []eventbus.OutboxEvent
	for _, e := range f.events {
		if e.Topic == topic {
			out = append(out, e)
		}
	}
	return out
}

func newTestService(repo *fakeRepo) *Service {
	s := NewService(repo, fakeAccess{can: true}, nil)
	s.now = func() time.Time { return fixedNow }
	return s
}

// newDenyService wires a service whose access checker denies every action.
func newDenyService(repo *fakeRepo) *Service {
	s := NewService(repo, fakeAccess{can: false}, nil)
	s.now = func() time.Time { return fixedNow }
	return s
}

// newReadOnlyService wires a service whose access checker allows reading a doc and nothing else.
func newReadOnlyService(repo *fakeRepo) *Service {
	s := NewService(repo, fakeAccess{allow: []permissions.Action{permissions.DocsRead}}, nil)
	s.now = func() time.Time { return fixedNow }
	return s
}

// sessionCtx is testCtx on a person's own browser session, which deleting for good takes.
func sessionCtx() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "user-1", Session: true})
}

// testCtx returns a context carrying a fixed actor for permission checks.
func testCtx() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "user-1"})
}

// fakeAccess is a docs.AccessChecker stub for unit tests.
type fakeAccess struct {
	can bool
	// allow, when set, grants exactly these actions and overrides can.
	allow      []permissions.Action
	canErr     error
	projectErr error
	// projectAllow, when set, makes RequireProject pass only for membership and these actions.
	projectAllow []permissions.Action
	// readable, when set, are the only docs Can allows, whatever else is set.
	readable []string
	// deniedFolders are folders whose own rules refuse every action to the caller, as DocsWith reports them.
	deniedFolders []string
}

func (f fakeAccess) Can(_ context.Context, _, docID string, action permissions.Action) (bool, error) {
	if f.readable != nil {
		return slices.Contains(f.readable, docID), nil
	}
	if f.allow != nil {
		return slices.Contains(f.allow, action), f.canErr
	}
	return f.can, f.canErr
}

func (f fakeAccess) CanDocs(ctx context.Context, userID, _ string, docIDs []string, action permissions.Action) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range docIDs {
		ok, err := f.Can(ctx, userID, id, action)
		if err != nil {
			return nil, err
		}
		out[id] = ok
	}
	return out, nil
}

func (f fakeAccess) CanBeforeTrash(ctx context.Context, userID, docID string, action permissions.Action) bool {
	ok, err := f.Can(ctx, userID, docID, action)
	return ok && err == nil
}

func (f fakeAccess) RefuseDoc(context.Context, string, string, permissions.Action) error {
	return apperrs.ErrForbidden
}

// fakeProjects are the projects the docs tests file docs in.
var fakeProjects = []string{"project-1", "project-2"}

func (f fakeAccess) DocsWith(ctx context.Context, userID, _ string, action permissions.Action) (permissions.DocReach, error) {
	if f.readable != nil {
		return permissions.DocReach{ProjectIDs: []string{}, Allowed: f.readable}, nil
	}
	inProject := f.projectAllow == nil || slices.Contains(f.projectAllow, action)
	if ok, err := f.Can(ctx, userID, "", action); ok && err == nil && inProject {
		// deniedFolders deny every action but reading, so the folder is still there to be refused on.
		if action == permissions.DocsRead {
			return permissions.DocReach{ProjectIDs: fakeProjects}, nil
		}
		return permissions.DocReach{ProjectIDs: fakeProjects, DeniedFolders: f.deniedFolders}, nil
	}
	return permissions.DocReach{ProjectIDs: []string{}}, nil
}

func (f fakeAccess) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	if f.projectErr != nil {
		return nil, false, nil
	}
	return fakeProjects, false, nil
}

func (f fakeAccess) RequireProject(_ context.Context, _ string, action permissions.Action) error {
	if f.projectAllow != nil && action != permissions.Member && !slices.Contains(f.projectAllow, action) {
		return apperrs.ErrForbidden
	}
	return f.projectErr
}

func TestCreate(t *testing.T) {
	t.Run("creates version 1 and enqueues doc.created", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		d, err := s.Create(testCtx(), "project-1", "Storage Spine", "SQLite + FTS5")
		require.NoError(t, err)
		assert.NotEmpty(t, d.ID)
		assert.Equal(t, "project-1", d.ProjectID)
		assert.Equal(t, 1, d.Version)
		assert.Equal(t, fixedNow, d.CreatedAt)
		assert.Equal(t, fixedNow, d.UpdatedAt)
		created := repo.eventsFor(TopicCreated)
		require.Len(t, created, 1)
		assert.Equal(t, "user-1", created[0].Payload.(CreatedEvent).ActorID, "names the creator so notifications skip them")
	})
}

func TestUpdate(t *testing.T) {
	t.Run("bumps version, records history, enqueues doc.updated", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		created, err := s.Create(testCtx(), "project-1", "title", "body")
		require.NoError(t, err)

		updated, err := s.Update(testCtx(), created.ID, "Renamed", "new body")
		require.NoError(t, err)
		assert.Equal(t, 2, updated.Version)
		assert.Equal(t, "Renamed", updated.Title)
		assert.Equal(t, fixedNow, updated.UpdatedAt)

		vs, err := repo.ListVersions(context.Background(), created.ID)
		require.NoError(t, err)
		require.Len(t, vs, 2)
		assert.Equal(t, 2, vs[0].Version)
		assert.Equal(t, 1, vs[1].Version)
		updatedEvts := repo.eventsFor(TopicUpdated)
		require.Len(t, updatedEvts, 1)
		assert.Equal(t, "user-1", updatedEvts[0].Payload.(UpdatedEvent).ActorID, "names the editor so notifications skip them")
	})
	t.Run("a new body goes through the live session reset, a rename alone does not", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		live := &fakeLive{}
		s.SetLiveSessions(live)
		created, err := s.Create(testCtx(), "project-1", "title", "body")
		require.NoError(t, err)

		_, err = s.Update(testCtx(), created.ID, "title", "new body")
		require.NoError(t, err)
		_, err = s.Update(testCtx(), created.ID, "Renamed", "new body")
		require.NoError(t, err)

		assert.Equal(t, []string{created.ID}, live.resets)
		assert.Len(t, repo.eventsFor(TopicUpdated), 2, "both edits are saved")

		live.err = errors.New("reset failed")
		_, err = s.Update(testCtx(), created.ID, "Renamed", "third body")
		assert.ErrorIs(t, err, live.err)
	})
}

// fakeLive records the rooms reset and runs the fenced write the way the hub does.
type fakeLive struct {
	resets []string
	err    error
}

func (f *fakeLive) Reset(ctx context.Context, docID string, write func(context.Context) error) error {
	if err := write(ctx); err != nil {
		return err
	}
	f.resets = append(f.resets, docID)
	return f.err
}

func TestDelete_MovesTheDocToTheTrash_UntilPurgedOrRestored(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	created, err := s.Create(testCtx(), "project-1", "title", "body")
	require.NoError(t, err)

	require.NoError(t, s.Delete(testCtx(), created.ID))
	_, err = s.Get(testCtx(), created.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a trashed doc reads as gone")
	trashed := repo.eventsFor(TopicTrashed)
	require.Len(t, trashed, 1)
	assert.Equal(t, fixedNow.Add(TrashRetention), trashed[0].Payload.(TrashedEvent).PurgeAt)
	require.ErrorIs(t, s.Delete(testCtx(), created.ID), apperrs.ErrNotFound, "a trashed doc is not deleted twice")

	restored, err := s.RestoreFromTrash(testCtx(), created.ID)
	require.NoError(t, err)
	assert.False(t, restored.FolderGone)
	_, err = s.Get(testCtx(), created.ID)
	require.NoError(t, err)
	require.ErrorIs(t, s.Purge(identitytest.OwnDevice(sessionCtx()), created.ID), apperrs.ErrNotFound, "a live doc is never deleted for good in one step")

	require.NoError(t, s.Delete(testCtx(), created.ID))
	require.NoError(t, s.Purge(identitytest.OwnDevice(sessionCtx()), created.ID))
	deleted := repo.eventsFor(TopicDeleted)
	require.Len(t, deleted, 1)
	assert.Equal(t, DeletedEvent{ID: created.ID, Title: "title", ProjectID: "project-1"}, deleted[0].Payload)
}

// deletesFolderFirst has the doc's folder deleted between the read of it and the restore's own write, which the store refuses.
type deletesFolderFirst struct {
	*fakeRepo
	folderID string
}

func (r *deletesFolderFirst) RestoreFromTrash(ctx context.Context, id, folderID string, evts ...eventbus.OutboxEvent) error {
	if folderID != r.folderID {
		return r.fakeRepo.RestoreFromTrash(ctx, id, folderID, evts...)
	}
	r.folders = slices.DeleteFunc(r.folders, func(f *Folder) bool { return f.ID == folderID })
	return apperrs.ErrInvalid
}

func TestRestoreFromTrash_FolderDeletedMeanwhile_LandsInTheDefaultFolder(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	folder, err := s.CreateFolder(testCtx(), "project-1", "", "Runbooks")
	require.NoError(t, err)
	d, err := s.CreateInFolder(testCtx(), "project-1", folder.ID, "title", "body")
	require.NoError(t, err)
	require.NoError(t, s.Delete(testCtx(), d.ID))
	s.repo = &deletesFolderFirst{repo, folder.ID}

	restored, err := s.RestoreFromTrash(testCtx(), d.ID)
	require.NoError(t, err)
	main, err := repo.DefaultFolder(testCtx(), "project-1")
	require.NoError(t, err)
	assert.Equal(t, main.ID, restored.FolderID)
	assert.True(t, restored.FolderGone)
}

func TestTrash_WithoutTheDeleteBit_IsNotFound(t *testing.T) {
	repo := newFakeRepo()
	d, err := newTestService(repo).Create(testCtx(), "project-1", "t", "b")
	require.NoError(t, err)
	id := d.ID
	require.NoError(t, newTestService(repo).Delete(testCtx(), id))
	s := newReadOnlyService(repo)

	_, err = s.RestoreFromTrash(testCtx(), id)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, s.Purge(identitytest.OwnDevice(sessionCtx()), id), apperrs.ErrNotFound)
}

func TestSearch(t *testing.T) {
	t.Run("defaults limit when not given", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		_, err := s.Create(testCtx(), "project-1", "migration runner", "body")
		require.NoError(t, err)
		results, err := s.Search(testCtx(), "runner", 0)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, "migration runner", results[0].Title)
	})
	t.Run("a huge limit reads the shared max", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		for i := range paging.MaxLimit + 1 {
			_, err := s.Create(testCtx(), "project-1", fmt.Sprintf("runner %d", i), "body")
			require.NoError(t, err)
		}
		results, err := s.Search(testCtx(), "runner", 1_000_000)
		require.NoError(t, err)
		assert.Len(t, results, paging.MaxLimit)
	})
}

func TestListVersionsAndGetVersion(t *testing.T) {
	t.Run("lists versions newest first and fetches one", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		created, err := s.Create(testCtx(), "project-1", "v1", "one")
		require.NoError(t, err)
		_, err = s.Update(testCtx(), created.ID, "v2", "two")
		require.NoError(t, err)

		vs, err := s.ListVersions(testCtx(), created.ID)
		require.NoError(t, err)
		require.Len(t, vs, 2)
		assert.Equal(t, 2, vs[0].Version, "newest first")

		v, err := s.GetVersion(testCtx(), created.ID, 1)
		require.NoError(t, err)
		assert.Equal(t, "v1", v.Title)
	})
}

func TestService_Refusals_ChangeNothing(t *testing.T) {
	errDown := errors.New("db down")
	readOnly := func(repo *fakeRepo) *Service { return newReadOnlyService(repo) }
	tests := []struct {
		name string
		svc  func(repo *fakeRepo) *Service
		seed func(repo *fakeRepo)
		call func(s *Service, id string) error
		want error
	}{
		{"create without a title", nil, nil, func(s *Service, _ string) error { _, err := s.Create(testCtx(), "project-1", "  ", "body"); return err }, apperrs.ErrInvalid},
		{"create without a project", nil, nil, func(s *Service, _ string) error { _, err := s.Create(testCtx(), "  ", "title", "body"); return err }, apperrs.ErrInvalid},
		{"create without an actor", nil, nil, func(s *Service, _ string) error {
			_, err := s.Create(context.Background(), "project-1", "title", "body")
			return err
		}, apperrs.ErrUnauthorized},
		{"create when the repo fails", nil, func(r *fakeRepo) { r.createErr = errDown }, func(s *Service, _ string) error {
			_, err := s.Create(testCtx(), "project-1", "title", "body")
			return err
		}, errDown},
		{"get without an id", nil, nil, func(s *Service, _ string) error { _, err := s.Get(testCtx(), " "); return err }, apperrs.ErrInvalid},
		{"get a missing doc", nil, nil, func(s *Service, _ string) error { _, err := s.Get(testCtx(), "nope"); return err }, apperrs.ErrNotFound},
		{"get when the repo fails", nil, func(r *fakeRepo) { r.getErr = errDown }, func(s *Service, id string) error { _, err := s.Get(testCtx(), id); return err }, errDown},
		{"update without an id", nil, nil, func(s *Service, _ string) error { _, err := s.Update(testCtx(), "", "title", "body"); return err }, apperrs.ErrInvalid},
		{"update without a title", nil, nil, func(s *Service, id string) error { _, err := s.Update(testCtx(), id, " ", "body"); return err }, apperrs.ErrInvalid},
		{"update a missing doc", nil, nil, func(s *Service, _ string) error { _, err := s.Update(testCtx(), "nope", "title", "body"); return err }, apperrs.ErrNotFound},
		{"update when the repo fails", nil, func(r *fakeRepo) { r.updateErr = errDown }, func(s *Service, id string) error {
			_, err := s.Update(testCtx(), id, "new title", "new body")
			return err
		}, errDown},
		{"delete without an id", nil, nil, func(s *Service, _ string) error { return s.Delete(testCtx(), "") }, apperrs.ErrInvalid},
		{"delete a missing doc", nil, nil, func(s *Service, _ string) error { return s.Delete(testCtx(), "nope") }, apperrs.ErrNotFound},
		{"delete when the repo fails", nil, func(r *fakeRepo) { r.deleteErr = errDown }, func(s *Service, id string) error { return s.Delete(testCtx(), id) }, errDown},
		{"search for a blank query", nil, nil, func(s *Service, _ string) error { _, err := s.Search(testCtx(), "  ", 10); return err }, apperrs.ErrInvalid},
		{"search when the repo fails", nil, func(r *fakeRepo) { r.searchErr = errDown }, func(s *Service, _ string) error { _, err := s.Search(testCtx(), "sqlite", 10); return err }, errDown},
		{"list versions without a doc", nil, nil, func(s *Service, _ string) error { _, err := s.ListVersions(testCtx(), " "); return err }, apperrs.ErrInvalid},
		{"get version zero", nil, nil, func(s *Service, id string) error { _, err := s.GetVersion(testCtx(), id, 0); return err }, apperrs.ErrInvalid},
		{"get a missing version", nil, nil, func(s *Service, id string) error { _, err := s.GetVersion(testCtx(), id, 9); return err }, apperrs.ErrNotFound},
		{"list a project's docs without a project", nil, nil, func(s *Service, _ string) error { _, err := s.ListByProject(testCtx(), " "); return err }, apperrs.ErrInvalid},
		{"list a project's docs when the repo fails", nil, func(r *fakeRepo) { r.listErr = errDown }, func(s *Service, _ string) error { _, err := s.ListByProject(testCtx(), "project-1"); return err }, errDown},
		{"commit without an id", nil, nil, func(s *Service, _ string) error { return commitLive(s, testCtx(), " ", "T", `{"type":"doc"}`) }, apperrs.ErrInvalid},
		{"commit to a missing doc", nil, nil, func(s *Service, _ string) error { return commitLive(s, testCtx(), "nope", "T", `{"type":"doc"}`) }, apperrs.ErrNotFound},
		{"commit when the repo fails", nil, func(r *fakeRepo) { r.commitErr = errDown }, func(s *Service, id string) error { return commitLive(s, testCtx(), id, "T", `{"type":"doc"}`) }, errDown},
		{"name a version without a doc", nil, nil, func(s *Service, _ string) error { _, err := s.CreateNamedVersion(testCtx(), " ", "v1"); return err }, apperrs.ErrInvalid},
		{"name a version without a name", nil, nil, func(s *Service, id string) error { _, err := s.CreateNamedVersion(testCtx(), id, "  "); return err }, apperrs.ErrInvalid},
		{"name a version of a missing doc", nil, nil, func(s *Service, _ string) error { _, err := s.CreateNamedVersion(testCtx(), "nope", "v1"); return err }, apperrs.ErrNotFound},
		{"name a version without an actor", nil, nil, func(s *Service, id string) error {
			_, err := s.CreateNamedVersion(context.Background(), id, "v1")
			return err
		}, apperrs.ErrUnauthorized},
		{"name a version without the edit bit", readOnly, nil, func(s *Service, id string) error { _, err := s.CreateNamedVersion(testCtx(), id, "v1"); return err }, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			created, err := newTestService(repo).Create(testCtx(), "project-1", "Spec", "**bold**")
			require.NoError(t, err)
			s := newTestService(repo)
			if tt.svc != nil {
				s = tt.svc(repo)
			}
			if tt.seed != nil {
				tt.seed(repo)
			}
			require.ErrorIs(t, tt.call(s, created.ID), tt.want)
		})
	}
}

func TestEnforcement_Deny(t *testing.T) {
	created := func(t *testing.T, repo *fakeRepo) string {
		t.Helper()
		d, err := newTestService(repo).Create(testCtx(), "project-1", "t", "b")
		require.NoError(t, err)
		return d.ID
	}
	tests := []struct {
		name string
		svc  func(*fakeRepo) *Service
		call func(s *Service, id string) error
		want error
	}{
		{"get without read is not found", newDenyService, func(s *Service, id string) error { _, err := s.Get(testCtx(), id); return err }, apperrs.ErrNotFound},
		{"versions without read are not found", newDenyService, func(s *Service, id string) error { _, err := s.ListVersions(testCtx(), id); return err }, apperrs.ErrNotFound},
		{"an edit of a doc they can't read is not found", newDenyService, func(s *Service, id string) error {
			_, err := s.Update(testCtx(), id, "new", "body")
			return err
		}, apperrs.ErrNotFound},
		{"update without edit is forbidden", newReadOnlyService, func(s *Service, id string) error {
			_, err := s.Update(testCtx(), id, "new", "body")
			return err
		}, apperrs.ErrForbidden},
		{"delete without delete is forbidden", newReadOnlyService, func(s *Service, id string) error { return s.Delete(testCtx(), id) }, apperrs.ErrForbidden},
		{"archive without the archive bit is forbidden", newReadOnlyService, func(s *Service, id string) error { _, err := s.Archive(testCtx(), id); return err }, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			id := created(t, repo)
			require.ErrorIs(t, tt.call(tt.svc(repo), id), tt.want)
		})
	}
}

func TestArchiveRestore(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	created, err := s.Create(testCtx(), "project-1", "t", "b")
	require.NoError(t, err)

	archived, err := s.Archive(testCtx(), created.ID)
	require.NoError(t, err)
	assert.True(t, archived.Archived)
	assert.NotEmpty(t, repo.eventsFor(TopicUpdated))

	restored, err := s.Restore(testCtx(), created.ID)
	require.NoError(t, err)
	assert.False(t, restored.Archived)
}

func TestLock_RefusesTitleAndBodyEditsUntilUnlocked(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	d := mustDoc(t, s, "project-1", "Spec", "body")

	locked, err := s.Lock(testCtx(), d.ID)
	require.NoError(t, err)
	assert.True(t, locked.Locked)
	updated := repo.eventsFor(TopicUpdated)
	require.Len(t, updated, 1)
	assert.True(t, updated[0].Payload.(UpdatedEvent).Doc.Locked, "the doc.updated push tells open editors to go read-only")
	assert.True(t, updated[0].Payload.(UpdatedEvent).LockChanged, "a lock is no edit to tell watchers of")

	_, err = s.Update(testCtx(), d.ID, "Renamed", "new body")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorIs(t, commitLive(s, testCtx(), d.ID, "Renamed", "new body"), apperrs.ErrConflict)
	got, err := s.Get(testCtx(), d.ID)
	require.NoError(t, err)
	assert.Equal(t, "Spec", got.Title)
	assert.Equal(t, 1, got.Version, "a refused edit saves nothing")

	clone, err := s.Clone(testCtx(), d.ID, "")
	require.NoError(t, err)
	assert.False(t, clone.Locked, "a clone of a locked doc comes out editable")

	_, err = s.Unlock(testCtx(), d.ID)
	require.NoError(t, err)
	assert.True(t, repo.eventsFor(TopicUpdated)[1].Payload.(UpdatedEvent).LockChanged, "nor an unlock")
	got, err = s.Update(testCtx(), d.ID, "Renamed", "new body")
	require.NoError(t, err)
	assert.Equal(t, "Renamed", got.Title)
	assert.False(t, repo.eventsFor(TopicUpdated)[2].Payload.(UpdatedEvent).LockChanged, "an edit is one")
}

func TestLock_NeedsDocsLock(t *testing.T) {
	repo := newFakeRepo()
	d := mustDoc(t, newTestService(repo), "project-1", "Spec", "body")
	writer := NewService(repo, fakeAccess{allow: []permissions.Action{permissions.DocsRead, permissions.DocsWrite}}, nil)
	locker := NewService(repo, fakeAccess{allow: []permissions.Action{permissions.DocsRead, permissions.DocsLock}}, nil)

	_, err := writer.Lock(testCtx(), d.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "docs:write alone no longer locks")
	assert.False(t, repo.docs[d.ID].Locked)
	_, err = locker.Lock(testCtx(), d.ID)
	require.NoError(t, err)
	_, err = writer.Unlock(testCtx(), d.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "nor unlocks")
	assert.True(t, repo.docs[d.ID].Locked)
	_, err = locker.Unlock(testCtx(), d.ID)
	require.NoError(t, err)
	assert.False(t, repo.docs[d.ID].Locked)
}

func TestLockForPlay_LocksWithoutDocsLockAndOnlyOnce(t *testing.T) {
	repo := newFakeRepo()
	d := mustDoc(t, newTestService(repo), "project-1", "Spec", "body")
	reader := newDenyService(repo)

	changed, err := reader.LockForPlay(testCtx(), d.ID)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.True(t, repo.docs[d.ID].Locked, "starting a doc play locks the doc whatever the starter's bits")
	updated := repo.eventsFor(TopicUpdated)
	require.Len(t, updated, 1)
	assert.True(t, updated[0].Payload.(UpdatedEvent).Doc.Locked, "the lock reaches open pages like any other")
	assert.Equal(t, "user-1", updated[0].Payload.(UpdatedEvent).ActorID, "the starter is the one who locked it")
	assert.True(t, updated[0].Payload.(UpdatedEvent).LockChanged, "a play's lock is no edit to tell watchers of")

	changed, err = reader.LockForPlay(testCtx(), d.ID)
	require.NoError(t, err)
	assert.False(t, changed, "an already locked doc is left as it is")
	assert.Len(t, repo.eventsFor(TopicUpdated), 1)

	_, err = reader.LockForPlay(testCtx(), "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestList_Disclosure(t *testing.T) {
	t.Run("openable docs carry can_open", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		_, err := s.Create(testCtx(), "project-1", "t", "b")
		require.NoError(t, err)
		items, err := s.List(testCtx())
		require.NoError(t, err)
		require.Len(t, items, 1)
		assert.True(t, items[0].CanOpen)
	})
	t.Run("a doc they can't read is left out", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		_, err := s.Create(testCtx(), "project-1", "secret title", "secret body")
		require.NoError(t, err)
		items, err := newDenyService(repo).List(testCtx())
		require.NoError(t, err)
		assert.Empty(t, items)
	})
}

func TestListByProject(t *testing.T) {
	t.Run("returns only docs in the given project", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		inProject, err := s.Create(testCtx(), "project-1", "In project", "b")
		require.NoError(t, err)
		_, err = s.Create(testCtx(), "project-2", "Other project", "b")
		require.NoError(t, err)

		items, err := s.ListByProject(testCtx(), "project-1")
		require.NoError(t, err)
		require.Len(t, items, 1)
		assert.Equal(t, inProject.ID, items[0].ID)
		assert.Equal(t, "project-1", items[0].ProjectID)
	})
}

func TestSearch_FiltersUnreadable(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	_, err := s.Create(testCtx(), "project-1", "Storage Spine", "SQLite")
	require.NoError(t, err)
	_, err = s.Create(testCtx(), "project-1", "Top Secret", "SQLite")
	require.NoError(t, err)
	found, err := s.Search(testCtx(), "sqlite", 10)
	require.NoError(t, err)
	require.Len(t, found, 2, "the same search finds both for someone who can read them")

	deny := newDenyService(repo)
	results, err := deny.Search(testCtx(), "sqlite", 10)
	require.NoError(t, err)
	assert.Empty(t, results)
}

func TestCreate_NormalizesBodyToCanonicalRichText(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)

	t.Run("markdown body converts to structured JSON", func(t *testing.T) {
		d, err := s.Create(testCtx(), "project-1", "Spec", "# Title\n\nBody **bold**")
		require.NoError(t, err)
		require.True(t, richtext.IsStructured(d.Body), "stored body must be canonical rich text")
		md := richtext.ToMarkdown(d.Body)
		assert.Equal(t, "# Title\n\nBody **bold**", md)
	})
	t.Run("structured body passes through", func(t *testing.T) {
		body := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`
		d, err := s.Create(testCtx(), "project-1", "Spec", body)
		require.NoError(t, err)
		assert.Equal(t, body, d.Body)
	})
}

func TestExportMarkdown(t *testing.T) {
	t.Run("exports structured doc as markdown", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		d, err := s.Create(testCtx(), "project-1", "Spec", "**bold** text")
		require.NoError(t, err)
		md, err := s.ExportMarkdown(testCtx(), d.ID)
		require.NoError(t, err)
		assert.Equal(t, "**bold** text", md)
	})
	t.Run("legacy markdown body passes through", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		// Simulate a pre-ws-23 row by writing markdown straight into the repo.
		legacy := &Doc{ID: "legacy-1", Title: "Old", Body: "plain markdown", Version: 1}
		require.NoError(t, repo.Create(testCtx(), legacy))
		md, err := s.ExportMarkdown(testCtx(), "legacy-1")
		require.NoError(t, err)
		assert.Equal(t, "plain markdown", md)
	})
	t.Run("missing doc is not found", func(t *testing.T) {
		s := newTestService(newFakeRepo())
		_, err := s.ExportMarkdown(testCtx(), "nope")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestImportMarkdown(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)

	d, err := s.CreateInFolder(testCtx(), "project-1", "", "Imported", "# From markdown")
	require.NoError(t, err)
	require.True(t, richtext.IsStructured(d.Body))
	assert.Equal(t, 1, d.Version)
	assert.NotEmpty(t, repo.eventsFor(TopicCreated))
}

// commitLive is CommitCollab for a test that asks only whether the whole commit was taken.
func commitLive(s *Service, ctx context.Context, id, title, body string) error {
	_, err := s.CommitCollab(ctx, id, title, body)
	return err
}

func TestCommitCollab(t *testing.T) {
	newDoc := func(t *testing.T, s *Service, repo *fakeRepo) *Doc {
		t.Helper()
		d, err := s.Create(testCtx(), "project-1", "Spec", "**bold**")
		require.NoError(t, err)
		return d
	}
	t.Run("empty title keeps the current title — commits carry it only from the client that renamed", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		created, err := s.Create(testCtx(), "project-1", "Original title", `{"type":"doc"}`)
		require.NoError(t, err)
		require.NoError(t, commitLive(s, testCtx(), created.ID, "  ", `{"type":"doc","content":[]}`))
		got, err := s.Get(testCtx(), created.ID)
		require.NoError(t, err)
		assert.Equal(t, "Original title", got.Title)
	})
	t.Run("a body past the limit is refused, and one that is shortened is saved even while it is still over", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		d := newDoc(t, s, repo)
		paragraph := func(n int) string {
			return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("a", n) + `"}]}]}`
		}
		require.ErrorIs(t, commitLive(s, testCtx(), d.ID, "", paragraph(limits.TextBytes)), apperrs.ErrInvalid)
		repo.docs[d.ID].Body = paragraph(limits.TextBytes + 50)
		require.NoError(t, commitLive(s, testCtx(), d.ID, "", paragraph(limits.TextBytes+20)))
		require.ErrorIs(t, commitLive(s, testCtx(), d.ID, "", paragraph(limits.TextBytes+30)), apperrs.ErrInvalid)
	})
	t.Run("writes converged body without a version row and fires doc.updated", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		d := newDoc(t, s, repo)
		before := len(repo.versions[d.ID])

		body := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"merged"}]}]}`
		require.NoError(t, commitLive(s, testCtx(), d.ID, "Spec v2", body))

		got, err := s.Get(testCtx(), d.ID)
		require.NoError(t, err)
		assert.Equal(t, "Spec v2", got.Title)
		assert.Equal(t, body, got.Body)
		assert.Equal(t, 2, got.Version, "revision counter advances")
		assert.Len(t, repo.versions[d.ID], before, "no heavyweight version row per commit")
		commits := repo.eventsFor(TopicUpdated)
		require.NotEmpty(t, commits)
		assert.Equal(t, "user-1", commits[len(commits)-1].Payload.(UpdatedEvent).ActorID, "names the committing editor")
	})
}

func TestCreateNamedVersion(t *testing.T) {
	seed := func(t *testing.T, s *Service, repo *fakeRepo) *Doc {
		t.Helper()
		d, err := s.Create(testCtx(), "project-1", "Spec", "**bold**")
		require.NoError(t, err)
		return d
	}
	t.Run("captures current state with name author and timestamp", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestService(repo)
		d := seed(t, s, repo)
		baseVersion := d.Version

		v, err := s.CreateNamedVersion(testCtx(), d.ID, "MVP cut")
		require.NoError(t, err)
		assert.Equal(t, d.ID, v.DocID)
		assert.Equal(t, baseVersion+1, v.Version, "named rows take a fresh version key (PK doc_id+version)")
		assert.Equal(t, "MVP cut", v.Name)
		assert.Equal(t, "user-1", v.AuthorID)
		assert.Equal(t, fixedNow, v.CreatedAt)

		vs, err := s.ListVersions(testCtx(), d.ID)
		require.NoError(t, err)
		require.Len(t, vs, 2)
		assert.Equal(t, "MVP cut", vs[0].Name)
		assert.Equal(t, "user-1", vs[0].AuthorID)

		got, err := s.Get(testCtx(), d.ID)
		require.NoError(t, err)
		assert.Equal(t, v.Version, got.Version, "doc counter advances to the named row's key")
	})
}

// fakeCopier is a docs.AttachmentsCopier that records the id map each clone's attachments were copied under.
type fakeCopier struct {
	owned  map[string][]string
	copied map[string]map[string]string
}

func (f *fakeCopier) ListOwnerIDs(_ context.Context, docID string) ([]string, error) {
	return f.owned[docID], nil
}

func (f *fakeCopier) CopyOwnerWithIDs(_ context.Context, _, toDocID string, idMap map[string]string) error {
	f.copied[toDocID] = idMap
	return nil
}

func TestClone_InItsOwnProject_CopiesBodyAndAttachmentsUnderACopyTitle(t *testing.T) {
	copier := &fakeCopier{owned: map[string][]string{}, copied: map[string]map[string]string{}}
	s := NewService(newFakeRepo(), fakeAccess{can: true}, copier)
	s.now = func() time.Time { return fixedNow }
	source, err := s.Create(testCtx(), "project-1", "Spec", `{"type":"doc","content":[{"type":"image","attrs":{"src":"/api/attachments/att-1"}}]}`)
	require.NoError(t, err)
	copier.owned[source.ID] = []string{"att-1"}

	clone, err := s.Clone(testCtx(), source.ID, "")
	require.NoError(t, err)

	assert.NotEqual(t, source.ID, clone.ID)
	assert.Equal(t, "project-1", clone.ProjectID)
	assert.Equal(t, "Spec (copy)", clone.Title)
	assert.Equal(t, "user-1", clone.CreatedBy)
	copied := copier.copied[clone.ID]["att-1"]
	require.NotEmpty(t, copied, "the source's attachment is copied under the clone")
	assert.Contains(t, clone.Body, "/api/attachments/"+copied)
	assert.NotContains(t, clone.Body, "att-1", "the clone never points at the source's attachment")
}

func TestRestoreVersion_SavesTheOldTextAsANewVersionOnTop(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	live := &fakeLive{}
	s.SetLiveSessions(live)
	d := mustDoc(t, s, "project-1", "First title", "first body")
	_, err := s.Update(testCtx(), d.ID, "Second title", "second body")
	require.NoError(t, err)
	live.resets = nil

	restored, err := s.RestoreVersion(testCtx(), d.ID, 1)
	require.NoError(t, err)

	assert.Equal(t, 3, restored.Version, "a restore adds a version, it never rewinds")
	assert.Equal(t, "First title", restored.Title)
	assert.Contains(t, restored.Body, "first body")
	vs, err := s.ListVersions(testCtx(), d.ID)
	require.NoError(t, err)
	require.Len(t, vs, 3)
	assert.Contains(t, vs[1].Body, "second body", "the version it replaced stays in the history")
	assert.Equal(t, []string{d.ID}, live.resets, "open editors follow through the session reset")
	assert.Len(t, repo.eventsFor(TopicUpdated), 2, "a restore publishes what a save publishes")
}

func TestRestoreVersion_Refusals_ChangeNothing(t *testing.T) {
	tests := []struct {
		name    string
		svc     func(*fakeRepo) *Service
		lock    bool
		version int
		wantErr error
	}{
		{"a reader without write", newReadOnlyService, false, 1, apperrs.ErrForbidden},
		{"a locked doc", newTestService, true, 1, apperrs.ErrConflict},
		{"a missing version", newTestService, false, 9, apperrs.ErrNotFound},
		{"a version below one", newTestService, false, 0, apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			writer := newTestService(repo)
			d := mustDoc(t, writer, "project-1", "First", "one")
			_, err := writer.Update(testCtx(), d.ID, "Second", "two")
			require.NoError(t, err)
			if tt.lock {
				_, err = writer.Lock(testCtx(), d.ID)
				require.NoError(t, err)
			}

			_, err = tt.svc(repo).RestoreVersion(testCtx(), d.ID, tt.version)

			require.ErrorIs(t, err, tt.wantErr)
			got, err := writer.Get(testCtx(), d.ID)
			require.NoError(t, err)
			assert.Equal(t, 2, got.Version)
			assert.Equal(t, "Second", got.Title)
		})
	}
}

func TestUpdate_MarkdownEditOfASizedTable_KeepsItsSizes(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	sized := `{"type":"doc","content":[{"type":"table","content":[` +
		`{"type":"tableRow","content":[{"type":"tableHeader","attrs":{"colwidth":[180]},"content":[{"type":"paragraph","content":[{"type":"text","text":"Item"}]}]}]},` +
		`{"type":"tableRow","attrs":{"rowheight":64},"content":[{"type":"tableCell","attrs":{"colwidth":[180]},"content":[{"type":"paragraph","content":[{"type":"text","text":"Bolts"}]}]}]}]}]}`
	created, err := s.Create(testCtx(), "project-1", "Stock", sized)
	require.NoError(t, err)

	updated, err := s.Update(testCtx(), created.ID, "Stock", "| Item |\n| --- |\n| Nuts |")
	require.NoError(t, err)
	assert.Contains(t, updated.Body, `"attrs":{"colwidth":[180]},"content":[{"type":"paragraph","content":[{"type":"text","text":"Nuts"}]}]`)
	assert.Contains(t, updated.Body, `"attrs":{"rowheight":64}`)
}

func TestGet_ACheckThatCannotBeRead_IsAFaultNotAMissingDoc(t *testing.T) {
	repo := newFakeRepo()
	require.NoError(t, repo.Create(testCtx(), &Doc{ID: "d-1", ProjectID: "p-1", Title: "Plan"}))
	require.NoError(t, repo.CreateFolder(testCtx(), &Folder{ID: "f-1", ProjectID: "p-1", Name: "Plans"}))
	s := NewService(repo, fakeAccess{canErr: errors.New("read access: disk I/O error"), projectAllow: []permissions.Action{permissions.DocsRead}}, nil)
	for name, read := range map[string]func() error{
		"a doc":                  func() error { _, err := s.Get(testCtx(), "d-1"); return err },
		"the list":               func() error { _, err := s.ListByProject(testCtx(), "p-1"); return err },
		"the folders of a guest": func() error { _, err := s.ListFolders(testCtx(), "p-1"); return err },
	} {
		err := read()
		require.ErrorContains(t, err, "disk I/O error", name)
		assert.False(t, permissions.Refused(err), "%s: %v", name, err)
	}
}
