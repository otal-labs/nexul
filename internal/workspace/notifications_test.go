package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

var notifFixedNow = time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)

// fakeNotifRepo is an in-memory NotificationRepo mirroring the storage layer's transactional-outbox contract: the event is only enqueued if at least one row was newly inserted.
type fakeNotifRepo struct {
	mu        sync.Mutex
	notifs    map[string]*Notification
	byUser    map[string][]*Notification
	outbox    []eventbus.OutboxEvent
	createErr error
	listErr   error
	countErr  error
	markErr   error
	deleteErr error
	cutoffs   [][2]time.Time
}

func newFakeNotifRepo() *fakeNotifRepo {
	return &fakeNotifRepo{notifs: map[string]*Notification{}, byUser: map[string][]*Notification{}}
}

func (f *fakeNotifRepo) CreateMany(_ context.Context, ns []*Notification, tell ...Tell) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	var news []*Notification
	for _, n := range ns {
		if _, ok := f.notifs[n.ID]; ok {
			continue // idempotent: same source event already created it
		}
		f.notifs[n.ID] = n
		f.byUser[n.UserID] = append(f.byUser[n.UserID], n)
		news = append(news, n)
	}
	for _, events := range tell {
		if len(news) > 0 {
			f.outbox = append(f.outbox, events(news)...)
		}
	}
	return nil
}

func (f *fakeNotifRepo) Reword(_ context.Context, userID string, kind Kind, subjectType SubjectType, subjectID, from, to string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var newest *Notification
	for _, n := range f.byUser[userID] {
		if n.Kind == kind && n.SubjectType == subjectType && n.SubjectID == subjectID && (newest == nil || !n.CreatedAt.Before(newest.CreatedAt)) {
			newest = n
		}
	}
	if newest == nil || newest.SubjectTitle != from {
		return nil
	}
	newest.SubjectTitle = to
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeNotifRepo) PeopleNotifiedSince(_ context.Context, kind Kind, subjectType SubjectType, subjectID string, since time.Time) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for userID, notices := range f.byUser {
		for _, n := range notices {
			if n.Kind == kind && n.SubjectType == subjectType && n.SubjectID == subjectID && !n.CreatedAt.Before(since) {
				out = append(out, userID)
			}
		}
	}
	return out, nil
}

func (f *fakeNotifRepo) CloseNotice(_ context.Context, n *Notification, from Kind, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var newest *Notification
	for _, have := range f.byUser[n.UserID] {
		if (have.Kind == from || have.Kind == n.Kind) && have.SubjectType == n.SubjectType && have.SubjectID == n.SubjectID && (newest == nil || !have.CreatedAt.Before(newest.CreatedAt)) {
			newest = have
		}
	}
	if newest == nil || newest.Kind != from {
		return nil
	}
	newest.ID, newest.Kind, newest.SubjectTitle, newest.Read = n.ID, n.Kind, n.SubjectTitle, false
	f.outbox = append(f.outbox, evts...)
	return nil
}

// create is a test-only convenience for seeding a single notification row outside of a fan-out.
func (f *fakeNotifRepo) create(t *testing.T, n *Notification) {
	t.Helper()
	require.NoError(t, f.CreateMany(context.Background(), []*Notification{n}))
}

// pushItems returns the rows named by every notification.push_requested event enqueued so far.
func (f *fakeNotifRepo) pushItems() []NotificationPushItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []NotificationPushItem
	for _, evt := range f.outbox {
		if e, ok := evt.Payload.(NotificationPushRequestedEvent); ok {
			out = append(out, e.Notifications...)
		}
	}
	return out
}

// createdEvents returns every notification.created payload enqueued so far.
func (f *fakeNotifRepo) createdEvents() []NotificationCreatedEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []NotificationCreatedEvent
	for _, evt := range f.outbox {
		if e, ok := evt.Payload.(NotificationCreatedEvent); ok {
			out = append(out, e)
		}
	}
	return out
}

// topics returns the topics of every outbox event enqueued so far.
func (f *fakeNotifRepo) topics() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.outbox))
	for _, evt := range f.outbox {
		out = append(out, evt.Topic)
	}
	return out
}

// inWorkspace mirrors the storage filter: an empty workspaceID spans every workspace.
func inWorkspace(n *Notification, workspaceID string) bool {
	return workspaceID == "" || n.WorkspaceID == workspaceID
}

func (f *fakeNotifRepo) Page(_ context.Context, userID string, filter InboxFilter, reach *permissions.InboxReach, w paging.Window) ([]*Notification, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	var all []*Notification
	for _, n := range f.byUser[userID] {
		if inWorkspace(n, filter.WorkspaceID) && (!filter.UnreadOnly || !n.Read) && inReach(reach, n) {
			all = append(all, n)
		}
	}
	return all[min(w.Offset, len(all)):min(w.Offset+w.Limit, len(all))], len(all), nil
}

// inReach mirrors the part of the storage filter the fake's rows know: their workspace and project.
func inReach(reach *permissions.InboxReach, n *Notification) bool {
	return reach == nil || (n.WorkspaceID == "" || slices.Contains(reach.WorkspaceIDs, n.WorkspaceID)) && (n.ProjectID == "" || slices.Contains(reach.ProjectIDs, n.ProjectID))
}

func (f *fakeNotifRepo) UnreadByWorkspace(_ context.Context, userID, workspaceID string, reach *permissions.InboxReach) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.countErr != nil {
		return nil, f.countErr
	}
	out := map[string]int{}
	for _, notif := range f.byUser[userID] {
		if !notif.Read && inWorkspace(notif, workspaceID) && inReach(reach, notif) {
			out[notif.WorkspaceID]++
		}
	}
	return out, nil
}

func (f *fakeNotifRepo) MarkRead(_ context.Context, userID, id string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markErr != nil {
		return f.markErr
	}
	n, ok := f.notifs[id]
	if !ok || n.UserID != userID {
		return apperrs.ErrNotFound
	}
	n.Read = true
	return nil
}

func (f *fakeNotifRepo) MarkUnread(_ context.Context, userID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markErr != nil {
		return f.markErr
	}
	n, ok := f.notifs[id]
	if !ok || n.UserID != userID {
		return apperrs.ErrNotFound
	}
	n.Read = false
	return nil
}

func (f *fakeNotifRepo) MarkAllRead(_ context.Context, userID, workspaceID string, reach *permissions.InboxReach, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markErr != nil {
		return f.markErr
	}
	for _, n := range f.byUser[userID] {
		if inWorkspace(n, workspaceID) && inReach(reach, n) {
			n.Read = true
		}
	}
	return nil
}

// DeleteExpired records each pass's cutoffs (read before, created before); deleteErr fails one pass, then clears.
func (f *fakeNotifRepo) DeleteExpired(_ context.Context, readBefore, createdBefore time.Time) (int64, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cutoffs = append(f.cutoffs, [2]time.Time{readBefore, createdBefore})
	if err := f.deleteErr; err != nil {
		f.deleteErr = nil
		return 0, 0, err
	}
	return 1, 1, nil
}

func (f *fakeNotifRepo) cleanupPasses() [][2]time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][2]time.Time(nil), f.cutoffs...)
}

func (f *fakeNotifRepo) notifsFor(userID string) []*Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Notification(nil), f.byUser[userID]...)
}

// fakeNotifUsers resolves recipients for notification generation tests.
type fakeNotifUsers struct {
	mu      sync.Mutex
	byLogin map[string]*User
	list    []*User
	zones   map[string]string
	err     error
}

func newFakeNotifUsers(users ...*User) *fakeNotifUsers {
	f := &fakeNotifUsers{byLogin: map[string]*User{}}
	for _, u := range users {
		f.byLogin[strings.ToLower(u.Login)] = u
		f.list = append(f.list, u)
	}
	return f
}

func (f *fakeNotifUsers) GetUserByLogin(_ context.Context, login string) (*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	u, ok := f.byLogin[strings.ToLower(login)]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return u, nil
}

func (f *fakeNotifUsers) ListUsers(_ context.Context) ([]*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return append([]*User(nil), f.list...), nil
}

func (f *fakeNotifUsers) Timezones(context.Context, []string) (map[string]string, error) {
	return f.zones, f.err
}

func (f *fakeNotifUsers) NameForUserID(ctx context.Context, userID string) (string, error) {
	return f.LoginForUserID(ctx, userID)
}

func (f *fakeNotifUsers) LoginForUserID(_ context.Context, userID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.list {
		if u.ID == userID {
			return u.Login, nil
		}
	}
	return "", apperrs.ErrNotFound
}

// fakeMemberStore is a WorkspaceMemberStore stub mapping workspace id to member user ids, for memory.updated
// fan-out tests.
type fakeMemberStore struct {
	byWorkspace map[string][]string
	err         error
}

func (f *fakeMemberStore) ListMemberUserIDs(_ context.Context, workspaceID string) ([]string, error) {
	return f.byWorkspace[workspaceID], f.err
}

// fakeProjects is a ProjectReader stub mapping project id to its workspace.
type fakeProjects struct {
	workspaceOf map[string]string
	err         error
}

func (f *fakeProjects) Get(_ context.Context, id string) (*Project, error) {
	if f.err != nil {
		return nil, f.err
	}
	ws, ok := f.workspaceOf[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return &Project{ID: id, WorkspaceID: ws}, nil
}

// fakeAccessChecker is a PermissionChecker stub gating memory.updated fan-out by a fixed allow/deny set.
type fakeAccessChecker struct {
	denyUserIDs    map[string]bool
	denyInProject  map[string]bool // "user:project"
	denyStack      map[string]bool // "user:stack"
	denyAction     map[string]bool // "user:action"
	inProjectCalls int
	unread         error // why no check can be read, noted as access notes it
}

func (f *fakeAccessChecker) CanInProject(ctx context.Context, userID, projectID string, action permissions.Action) bool {
	f.inProjectCalls++
	if f.unread != nil {
		permissions.NoteUnread(ctx, f.unread)
		return false
	}
	return !f.denyUserIDs[userID] && !f.denyInProject[userID+":"+projectID] && !f.denyAction[userID+":"+string(action)]
}

func (f *fakeAccessChecker) HasPermission(_ context.Context, userID, _ string, _ permissions.Action) bool {
	return !f.denyUserIDs[userID]
}

func (f *fakeAccessChecker) CanReadDoc(_ context.Context, userID, _ string) bool {
	return !f.denyUserIDs[userID]
}

func (f *fakeAccessChecker) CanReadStack(_ context.Context, userID, stackID string) bool {
	return !f.denyUserIDs[userID] && !f.denyStack[userID+":"+stackID]
}

// notifWorkspaces and notifProjects are every workspace and project the notification tests name.
var (
	notifWorkspaces = []string{"ws-1", "ws-2", "ws-3"}
	notifProjects   = []string{"p-1", "p-2", "p-open", "p-closed", "p-gone"}
)

func (f *fakeAccessChecker) ProjectsAnywhere(_ context.Context, userID string, _ permissions.Action) ([]string, []string, error) {
	if f.denyUserIDs[userID] {
		return []string{}, []string{}, nil
	}
	var projects []string
	for _, projectID := range notifProjects {
		if !f.denyInProject[userID+":"+projectID] {
			projects = append(projects, projectID)
		}
	}
	return notifWorkspaces, projects, nil
}

func (f *fakeAccessChecker) InboxReach(ctx context.Context, userID string) (permissions.InboxReach, error) {
	workspaceIDs, projectIDs, err := f.ProjectsAnywhere(ctx, userID, permissions.Member)
	return permissions.InboxReach{WorkspaceIDs: workspaceIDs, ProjectIDs: projectIDs}, err
}

func newTestNotifService(repo *fakeNotifRepo, users *fakeNotifUsers) *NotificationService {
	return newTestNotifServiceWith(repo, users, nil, &fakeAccessChecker{})
}

func newTestNotifServiceWith(repo *fakeNotifRepo, users *fakeNotifUsers, members WorkspaceMemberStore, access PermissionChecker) *NotificationService {
	s := NewNotificationService(repo, users, members, access, &fakeProjects{workspaceOf: map[string]string{"p-1": "ws-1"}})
	s.now = func() time.Time { return notifFixedNow }
	return s
}

func notifUser(id, login string) *User {
	return &User{ID: id, Login: login}
}

func notifID(i int) string {
	return "n" + strconv.Itoa(i)
}

func mkNotif(id, userID string) *Notification {
	return &Notification{ID: id, UserID: userID, Kind: KindDocCreated, SubjectType: SubjectDoc, SubjectID: "d-1", SubjectTitle: "Spec"}
}

func TestNotifList(t *testing.T) {
	t.Run("empty user id is invalid", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		_, _, err := s.Page(context.Background(), "  ", InboxFilter{}, paging.Window{Limit: 10})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("repo error propagates", func(t *testing.T) {
		repo := newFakeNotifRepo()
		repo.listErr = errors.New("db down")
		s := newTestNotifService(repo, newFakeNotifUsers())
		_, _, err := s.Page(context.Background(), "u1", InboxFilter{}, paging.Window{Limit: 10})
		require.Error(t, err)
		assert.ErrorIs(t, err, repo.listErr)
	})
	t.Run("defaults limit to 50", func(t *testing.T) {
		repo := newFakeNotifRepo()
		for i := 0; i < 60; i++ {
			repo.create(t, &Notification{ID: notifID(i), UserID: "u1"})
		}
		s := newTestNotifService(repo, newFakeNotifUsers())
		ns, _, err := s.Page(context.Background(), "u1", InboxFilter{}, paging.Window{Limit: 0})
		require.NoError(t, err)
		require.Len(t, ns, 50)
	})
}

func TestNotifPage_LeavesOutAProjectTheReaderCannotOpen(t *testing.T) {
	repo := newFakeNotifRepo()
	for i := range 20 {
		repo.create(t, &Notification{ID: notifID(i), UserID: "u1", ProjectID: []string{"p-open", "p-closed"}[i%2]})
	}
	access := &fakeAccessChecker{denyInProject: map[string]bool{"u1:p-closed": true}}
	s := newTestNotifServiceWith(repo, newFakeNotifUsers(), nil, access)

	ns, total, err := s.Page(t.Context(), "u1", InboxFilter{}, paging.Window{Limit: 4})

	require.NoError(t, err)
	assert.Len(t, ns, 4)
	assert.Equal(t, 10, total, "the total counts only what the reader may open")
}

type failingAccess struct{ fakeAccessChecker }

func (failingAccess) ProjectsAnywhere(context.Context, string, permissions.Action) ([]string, []string, error) {
	return nil, nil, errors.New("database is locked")
}

func (failingAccess) InboxReach(context.Context, string) (permissions.InboxReach, error) {
	return permissions.InboxReach{}, errors.New("database is locked")
}

func TestNotifPage_FailsWhenAccessCannotBeRead(t *testing.T) {
	s := newTestNotifServiceWith(newFakeNotifRepo(), newFakeNotifUsers(), nil, &failingAccess{})

	_, _, err := s.Page(t.Context(), "u1", InboxFilter{}, paging.Window{})

	require.Error(t, err)
}

func TestNotifUnreadByWorkspace(t *testing.T) {
	t.Run("empty user id is invalid", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		_, err := s.UnreadByWorkspace(context.Background(), "", "")
		assert.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("counts each workspace apart and leaves fully read ones out", func(t *testing.T) {
		repo := newFakeNotifRepo()
		repo.create(t, &Notification{ID: "n1", UserID: "u1", WorkspaceID: "ws-1"})
		repo.create(t, &Notification{ID: "n2", UserID: "u1", WorkspaceID: "ws-1"})
		repo.create(t, &Notification{ID: "n3", UserID: "u1", WorkspaceID: "ws-2"})
		repo.create(t, &Notification{ID: "n4", UserID: "u1", WorkspaceID: "ws-3"})
		require.NoError(t, repo.MarkRead(context.Background(), "u1", "n4", notifFixedNow))
		s := newTestNotifService(repo, newFakeNotifUsers())
		got, err := s.UnreadByWorkspace(context.Background(), "u1", "")
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"ws-1": 2, "ws-2": 1}, got)
	})
}

func TestNotifMarkRead(t *testing.T) {
	t.Run("empty args are invalid", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := s.MarkRead(context.Background(), " ", "n1")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
		err = s.MarkRead(context.Background(), "u1", "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("missing notification is not found", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := s.MarkRead(context.Background(), "u1", "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
	t.Run("repo error propagates", func(t *testing.T) {
		repo := newFakeNotifRepo()
		repo.markErr = errors.New("db down")
		s := newTestNotifService(repo, newFakeNotifUsers())
		err := s.MarkRead(context.Background(), "u1", "n1")
		require.Error(t, err)
		assert.ErrorIs(t, err, repo.markErr)
	})
}

type fakePublisher struct{ sent []any }

func (f *fakePublisher) Publish(_ context.Context, topic string, payload any) error {
	f.sent = append(f.sent, topic, payload)
	return nil
}

func TestReadMarks_TellThePersonsOtherApps(t *testing.T) {
	ctx := t.Context()
	told := []any{TopicNotificationReadChanged, NotificationReadChangedEvent{UserID: "u1", MembersOnly: true}}
	for name, tt := range map[string]struct {
		mark func(*NotificationService) error
		want []any
	}{
		"read":        {func(s *NotificationService) error { return s.MarkRead(ctx, "u1", "n1") }, told},
		"unread":      {func(s *NotificationService) error { return s.MarkUnread(ctx, "u1", "n1") }, told},
		"all read":    {func(s *NotificationService) error { return s.MarkAllRead(ctx, "u1", "") }, told},
		"not theirs":  {func(s *NotificationService) error { return s.MarkRead(ctx, "u2", "n1") }, nil},
		"not a thing": {func(s *NotificationService) error { return s.MarkUnread(ctx, "u1", "nope") }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo, bus := newFakeNotifRepo(), &fakePublisher{}
			repo.notifs["n1"] = &Notification{ID: "n1", UserID: "u1"}
			assert.Equal(t, tt.want == nil, tt.mark(newTestNotifService(repo, newFakeNotifUsers()).WithBus(bus)) != nil)
			assert.Equal(t, tt.want, bus.sent)
		})
	}
}

func TestNotifMarkAllRead(t *testing.T) {
	t.Run("empty user id is invalid", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := s.MarkAllRead(context.Background(), "", "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("repo error propagates", func(t *testing.T) {
		repo := newFakeNotifRepo()
		repo.markErr = errors.New("db down")
		s := newTestNotifService(repo, newFakeNotifUsers())
		err := s.MarkAllRead(context.Background(), "u1", "")
		require.Error(t, err)
		assert.ErrorIs(t, err, repo.markErr)
	})
}

// TestHandleMemoryProposed tells the people who can decide a proposal, and not a member who may only read memories.
func TestHandleMemoryProposed(t *testing.T) {
	repo := newFakeNotifRepo()
	users := newFakeNotifUsers(notifUser("u1", "alice"), notifUser("u2", "bob"))
	members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
	access := &fakeAccessChecker{denyAction: map[string]bool{"u2:" + string(permissions.MemoriesWrite): true}}
	s := newTestNotifServiceWith(repo, users, members, access)
	payload := map[string]any{"proposal_id": "mp-1", "workspace_id": "ws-1", "project_id": "p-1", "title": "Migrate first", "author_id": "u1", "author_via": "mcp"}

	require.NoError(t, HandleMemoryProposed(context.Background(), s, notifEvFor(t, "memory.proposed", payload)))

	require.Len(t, repo.notifsFor("u1"), 1)
	n := repo.notifsFor("u1")[0]
	assert.Equal(t, []any{KindMemoryProposed, SubjectMemoryProposals, "p-1"}, []any{n.Kind, n.SubjectType, n.SubjectID})
	assert.Equal(t, "Memory proposed by an agent run: Migrate first", n.SubjectTitle)
	assert.Empty(t, repo.notifsFor("u2"), "a reader cannot decide it")
}

// The event is done with once its handler answers without an error, so a fault answered as nobody loses the notice for good.
func TestHandleMemoryUpdated_WhenAccessCannotBeRead_FailsUntilItCan(t *testing.T) {
	repo, access := newFakeNotifRepo(), &fakeAccessChecker{unread: errors.New("disk I/O error")}
	members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
	s := newTestNotifServiceWith(repo, newFakeNotifUsers(notifUser("u1", "bob"), notifUser("u2", "alice")), members, access)
	ev := notifEvFor(t, "memory.updated", map[string]any{
		"memory": map[string]any{"id": "m-1", "workspace_id": "ws-1", "project_id": "p-1", "title": "Deploy quirks", "version": 3}, "author_id": "u1",
	})
	require.ErrorContains(t, HandleMemoryUpdated(t.Context(), s, ev), "disk I/O error")
	assert.Empty(t, repo.notifsFor("u2"))
	access.unread = nil
	require.NoError(t, HandleMemoryUpdated(t.Context(), s, ev))
	assert.Len(t, repo.notifsFor("u2"), 1)
}

func TestHandleMemoryUpdated(t *testing.T) {
	payload := map[string]any{
		"memory":     map[string]any{"id": "m-1", "workspace_id": "ws-1", "title": "Deploy quirks", "version": 3},
		"author_id":  "u1",
		"author_via": "",
	}

	t.Run("skips a member who may not read memories in the memory's project", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"))
		members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
		access := &fakeAccessChecker{denyInProject: map[string]bool{"u2:p-2": true}}
		s := newTestNotifServiceWith(repo, users, members, access)
		hidden := map[string]any{
			"memory":    map[string]any{"id": "m-2", "workspace_id": "ws-1", "project_id": "p-2", "title": "Hidden", "version": 1},
			"author_id": "u1",
		}

		require.NoError(t, HandleMemoryUpdated(context.Background(), s, notifEvFor(t, "memory.updated", hidden)))

		assert.Empty(t, repo.notifsFor("u2"))
	})

	t.Run("fans out to every member with memories:read, excluding the author", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"), notifUser("u3", "bob"))
		members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2", "u3"}}}
		access := &fakeAccessChecker{denyUserIDs: map[string]bool{"u3": true}}
		s := newTestNotifServiceWith(repo, users, members, access)

		require.NoError(t, HandleMemoryUpdated(context.Background(), s, notifEvFor(t, "memory.updated", payload)))

		assert.Empty(t, repo.notifsFor("u1")) // the author never notifies themself
		require.Len(t, repo.notifsFor("u2"), 1)
		n := repo.notifsFor("u2")[0]
		assert.Equal(t, KindMemoryUpdated, n.Kind)
		assert.Equal(t, SubjectMemory, n.SubjectType)
		assert.Equal(t, "m-1", n.SubjectID)
		assert.Equal(t, []NotificationPushItem{{ID: n.ID, UserID: "u2", WorkspaceID: "ws-1"}}, repo.pushItems(), "the push request names the memory's workspace")
		assert.Contains(t, n.SubjectTitle, "Deploy quirks")
		assert.Contains(t, n.SubjectTitle, "v3")
		assert.Contains(t, n.SubjectTitle, "oscar97") // the author's login, resolved from their id
		assert.Empty(t, repo.notifsFor("u3"))         // denied memories:read
	})

	t.Run("author_via mcp is attributed to the Agent", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"))
		members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
		s := newTestNotifServiceWith(repo, users, members, &fakeAccessChecker{})
		mcpPayload := map[string]any{
			"memory":    map[string]any{"id": "m-1", "workspace_id": "ws-1", "title": "Deploy quirks", "version": 2},
			"author_id": "u1", "author_via": "mcp",
		}
		require.NoError(t, HandleMemoryUpdated(context.Background(), s, notifEvFor(t, "memory.updated", mcpPayload)))
		require.Len(t, repo.notifsFor("u2"), 1)
		assert.Contains(t, repo.notifsFor("u2")[0].SubjectTitle, "Agent via oscar97")
	})

	t.Run("no members or access gate wired is a no-op, not a panic", func(t *testing.T) {
		s := NewNotificationService(newFakeNotifRepo(), newFakeNotifUsers(), nil, nil, nil)
		require.NoError(t, HandleMemoryUpdated(context.Background(), s, notifEvFor(t, "memory.updated", payload)))
	})

	t.Run("malformed payload is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandleMemoryUpdated(context.Background(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})

	t.Run("missing memory id is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandleMemoryUpdated(context.Background(), s, notifEvFor(t, "memory.updated", map[string]any{"memory": map[string]any{}}))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
}

func notifEvFor(t *testing.T, topic string, payload any) eventbus.Event {
	t.Helper()
	b, err := json.Marshal(payload)
	require.NoError(t, err)
	return eventbus.Event{ID: "evt-1", Topic: topic, Payload: b}
}

func TestHandleTicketCreated(t *testing.T) {
	t.Run("malformed payload is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandleTicketCreated(context.Background(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("missing ticket id is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", map[string]any{"ticket": map[string]any{}}))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("an imported ticket tells nobody", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		payload := map[string]any{"ticket": map[string]any{
			"id": "t-1", "body": "@oscar97 please triage", "developer": "oscar97", "reporter": map[string]any{"kind": "import", "source": "github"},
		}}
		require.NoError(t, HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload)))
		assert.Empty(t, repo.notifsFor("u1"))
	})
	t.Run("fans out to developer and mentions", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"), notifUser("u3", "lena"))
		s := newTestNotifService(repo, users)
		payload := map[string]any{
			"ticket": map[string]any{
				"id": "t-1", "title": "Fix @alice bug", "body": "@oscar97 please triage", "developer": "oscar97", "tester": "lena",
			},
		}
		require.NoError(t, HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload)))

		oscar := repo.notifsFor("u1")
		require.Len(t, repo.notifsFor("u3"), 1)
		assert.Equal(t, KindTicketAssigned, repo.notifsFor("u3")[0].Kind)
		require.Len(t, oscar, 1)
		assert.Equal(t, KindTicketAssigned, oscar[0].Kind)
		assert.Equal(t, SubjectTicket, oscar[0].SubjectType)
		assert.Equal(t, "t-1", oscar[0].SubjectID)
		assert.Equal(t, "Fix @alice bug", oscar[0].SubjectTitle)
		assert.False(t, oscar[0].Read)
		assert.Equal(t, notifFixedNow, oscar[0].CreatedAt)

		alice := repo.notifsFor("u2")
		require.Len(t, alice, 1)
		assert.Equal(t, KindTicketMentioned, alice[0].Kind)
		assert.Equal(t, "evt-1:u2", alice[0].ID)

		assert.Equal(t, []string{TopicNotificationCreated, TopicNotificationPushRequested}, repo.topics())
		assert.ElementsMatch(t, []NotificationPushItem{{ID: "evt-1:u1", UserID: "u1"}, {ID: "evt-1:u2", UserID: "u2"}, {ID: "evt-1:u3", UserID: "u3"}}, repo.pushItems())
	})
	t.Run("a developer and tester with ids are notified by id, whatever their login reads", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		payload := map[string]any{
			"ticket": map[string]any{"id": "t-1", "title": "Fix", "developer": "old-login", "developer_id": "u1", "tester": "lena", "tester_id": "u3"},
		}
		require.NoError(t, HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload)))
		require.Len(t, repo.notifsFor("u1"), 1)
		require.Len(t, repo.notifsFor("u3"), 1)
	})
	t.Run("unknown people and mentions are skipped", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"))
		s := newTestNotifService(repo, users)
		payload := map[string]any{
			"ticket": map[string]any{"id": "t-1", "title": "@ghost bug", "body": "@nobody", "developer": "ghost", "tester": "phantom"},
		}
		require.NoError(t, HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload)))
		assert.Empty(t, repo.notifsFor("u1"))
		assert.Empty(t, repo.topics())
	})
	t.Run("no recipients is a no-op", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		payload := map[string]any{"ticket": map[string]any{"id": "t-1", "title": "no recipients", "body": ""}}
		require.NoError(t, HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload)))
		assert.Empty(t, repo.notifsFor("u1"))
	})
	t.Run("repo failure propagates as retryable", func(t *testing.T) {
		repo := newFakeNotifRepo()
		repo.createErr = errors.New("db down")
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		payload := map[string]any{"ticket": map[string]any{"id": "t-1", "developer": "oscar97"}}
		err := HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload))
		require.Error(t, err)
		assert.ErrorIs(t, err, repo.createErr)
	})
}

func TestHandleTicketPersonChanged(t *testing.T) {
	t.Parallel()
	given := func(t *testing.T, to, toID, actor string) *fakeNotifRepo {
		t.Helper()
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "alice"), notifUser("u2", "bob")))
		payload := map[string]any{"ticket": map[string]any{"id": "t-1", "title": "Fix it"}, "to": to, "to_id": toID, "actor": map[string]any{"kind": "user", "user_id": actor}}
		require.NoError(t, HandleTicketPersonChanged(context.Background(), s, notifEvFor(t, "ticket.developer_changed", payload)))
		return repo
	}
	t.Run("tells whoever the ticket was given to, and not the giver", func(t *testing.T) {
		t.Parallel()
		repo := given(t, "bob", "u2", "u1")
		require.Len(t, repo.notifsFor("u2"), 1)
		assert.Equal(t, KindTicketAssigned, repo.notifsFor("u2")[0].Kind)
		assert.Equal(t, "Fix it", repo.notifsFor("u2")[0].SubjectTitle)
		assert.Empty(t, repo.notifsFor("u1"))
	})
	t.Run("says nothing to somebody who took it themselves, and nothing when nobody has it now", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, given(t, "bob", "u2", "u2").notifsFor("u2"))
		assert.Empty(t, given(t, "", "", "u1").topics())
	})
	t.Run("a malformed payload is fatal", func(t *testing.T) {
		t.Parallel()
		err := HandleTicketPersonChanged(context.Background(), newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers()), eventbus.Event{ID: "e1", Payload: []byte(`{`)})
		assert.ErrorIs(t, err, apperrs.ErrFatal)
	})
}

func TestHandleTicketStatusChanged(t *testing.T) {
	t.Run("fans out to developer and mentions", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"))
		s := newTestNotifService(repo, users)
		payload := map[string]any{
			"ticket": map[string]any{"id": "t-1", "title": "Fix @alice", "developer": "oscar97"},
		}
		require.NoError(t, HandleTicketStatusChanged(context.Background(), s, notifEvFor(t, "ticket.status_changed", payload)))
		require.Len(t, repo.notifsFor("u1"), 1)
		assert.Equal(t, KindTicketStatus, repo.notifsFor("u1")[0].Kind)
		require.Len(t, repo.notifsFor("u2"), 1)
		assert.Equal(t, KindTicketStatus, repo.notifsFor("u2")[0].Kind)
	})
	t.Run("mention matching the developer or tester is not duplicated", func(t *testing.T) {
		repo := newFakeNotifRepo()
		users := newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"))
		s := newTestNotifService(repo, users)
		payload := map[string]any{
			"ticket": map[string]any{"id": "t-1", "title": "@oscar97 @alice fix", "developer": "oscar97", "tester": "alice"},
		}
		require.NoError(t, HandleTicketStatusChanged(context.Background(), s, notifEvFor(t, "ticket.status_changed", payload)))
		require.Len(t, repo.notifsFor("u1"), 1)
		require.Len(t, repo.notifsFor("u2"), 1)
	})
	t.Run("no people and no mentions is a no-op", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		payload := map[string]any{"ticket": map[string]any{"id": "t-1", "title": "x"}}
		require.NoError(t, HandleTicketStatusChanged(context.Background(), s, notifEvFor(t, "ticket.status_changed", payload)))
		assert.Empty(t, repo.notifsFor("u1"))
	})
}

// fakeDocWatchers maps a doc id to its watchers' user ids.
type fakeDocWatchers struct {
	byDoc map[string][]string
	err   error
}

func (f *fakeDocWatchers) ListDocWatcherIDs(_ context.Context, docID string) ([]string, error) {
	return f.byDoc[docID], f.err
}

// TestHandleDocCreatedAndUpdated covers the handlers' failure and redelivery paths; who is told is checked end to end
// over real storage in server/cmd's doc watcher tests.
func TestHandleDocCreatedAndUpdated(t *testing.T) {
	docPayload := map[string]any{"doc": map[string]any{"id": "d-1", "title": "Spec", "project_id": "p-1"}}
	users := func() *fakeNotifUsers { return newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice")) }
	wsMembers := func() *fakeMemberStore {
		return &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
	}
	watching := func(ids ...string) *fakeDocWatchers { return &fakeDocWatchers{byDoc: map[string][]string{"d-1": ids}} }

	t.Run("malformed payload is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandleDocCreated(context.Background(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
	t.Run("fan-out is idempotent per source event", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifServiceWith(repo, users(), wsMembers(), &fakeAccessChecker{}).WithDocWatchers(watching("u1"))
		ev := notifEvFor(t, "doc.updated", docPayload)
		require.NoError(t, HandleDocUpdated(context.Background(), s, ev))
		require.NoError(t, HandleDocUpdated(context.Background(), s, ev))
		require.Len(t, repo.notifsFor("u1"), 1)
	})
	t.Run("a lock or unlock tells no watcher, the page flips through its live push", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifServiceWith(repo, users(), wsMembers(), &fakeAccessChecker{}).WithDocWatchers(watching("u1"))
		locked := map[string]any{"doc": docPayload["doc"], "actor_id": "u2", "lock_changed": true}
		require.NoError(t, HandleDocUpdated(context.Background(), s, notifEvFor(t, "doc.updated", locked)))
		assert.Empty(t, repo.notifsFor("u1"))
	})
	t.Run("watcher lookup failure propagates so the bus retries", func(t *testing.T) {
		watchers := watching("u1")
		watchers.err = errors.New("db down")
		s := newTestNotifServiceWith(newFakeNotifRepo(), users(), wsMembers(), &fakeAccessChecker{}).WithDocWatchers(watchers)
		err := HandleDocUpdated(context.Background(), s, notifEvFor(t, "doc.updated", docPayload))
		assert.ErrorIs(t, err, watchers.err)
	})
	t.Run("member store failure propagates when the save mentions someone", func(t *testing.T) {
		members := wsMembers()
		members.err = errors.New("db down")
		s := newTestNotifServiceWith(newFakeNotifRepo(), users(), members, &fakeAccessChecker{})
		mentioning := map[string]any{"doc": docPayload["doc"], "mentioned_user_ids": []string{"u2"}}
		err := HandleDocCreated(context.Background(), s, notifEvFor(t, "doc.created", mentioning))
		assert.ErrorIs(t, err, members.err)
	})
}

func TestFanOut_StampsTheSubjectsWorkspace(t *testing.T) {
	t.Run("project lookup failure propagates so the bus retries", func(t *testing.T) {
		repo := newFakeNotifRepo()
		lookupErr := errors.New("db down")
		s := NewNotificationService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")), &fakeMemberStore{}, &fakeAccessChecker{}, &fakeProjects{err: lookupErr})
		payload := map[string]any{"ticket": map[string]any{"id": "t-1", "project_id": "p-1", "developer": "oscar97"}}
		err := HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload))
		require.ErrorIs(t, err, lookupErr)
		assert.Empty(t, repo.notifsFor("u1"))
	})
	t.Run("a project deleted since the event leaves the notification unscoped", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		payload := map[string]any{"ticket": map[string]any{"id": "t-1", "project_id": "p-gone", "developer": "oscar97"}}
		require.NoError(t, HandleTicketCreated(context.Background(), s, notifEvFor(t, "ticket.created", payload)))
		require.Len(t, repo.notifsFor("u1"), 1)
		assert.Empty(t, repo.notifsFor("u1")[0].WorkspaceID)
	})

	tests := []struct {
		name    string
		handle  func(context.Context, *NotificationService, eventbus.Event) error
		topic   string
		body    map[string]any
		project string
	}{
		{"ticket.created", HandleTicketCreated, "ticket.created",
			map[string]any{"ticket": map[string]any{"id": "t-1", "project_id": "p-1", "developer": "alice"}}, "p-1"},
		{"ticket.status_changed", HandleTicketStatusChanged, "ticket.status_changed",
			map[string]any{"ticket": map[string]any{"id": "t-1", "project_id": "p-1", "developer": "alice"}}, "p-1"},
		{"play.run_finished", HandlePlayRunFinished, "play.run_finished",
			map[string]any{"trail_id": "tr-1", "target_type": "ticket", "target_id": "t-1", "starter_id": "u2", "workspace_id": "ws-1", "outcome": "done"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u2", "alice")))
			require.NoError(t, tt.handle(context.Background(), s, notifEvFor(t, tt.topic, tt.body)))
			require.Len(t, repo.notifsFor("u2"), 1)
			assert.Equal(t, "ws-1", repo.notifsFor("u2")[0].WorkspaceID)
			assert.Equal(t, []NotificationPushItem{{ID: "evt-1:u2", UserID: "u2", WorkspaceID: "ws-1"}}, repo.pushItems())
			assert.Equal(t, []NotificationCreatedEvent{{UserIDs: []string{"u2"}, WorkspaceID: "ws-1", ProjectID: tt.project}}, repo.createdEvents(), "the live frame names its recipients and place")
		})
	}
}

func TestFanOut_TheActorIsNeverNotifiedOfTheirOwnAction(t *testing.T) {
	ticket := map[string]any{"id": "t-1", "project_id": "p-1", "title": "Fix @alice", "developer": "oscar97", "tester": "alice"}
	doc := map[string]any{"id": "d-1", "title": "Spec", "project_id": "p-1"}
	selfFiled := maps.Clone(ticket)
	selfFiled["reporter"] = map[string]any{"kind": "user", "login": "oscar97"}
	tests := []struct {
		name   string
		handle func(context.Context, *NotificationService, eventbus.Event) error
		topic  string
		body   map[string]any
	}{
		{"ticket.created by its developer", HandleTicketCreated, "ticket.created",
			map[string]any{"ticket": selfFiled}},
		{"ticket.status_changed moved by its developer", HandleTicketStatusChanged, "ticket.status_changed",
			map[string]any{"ticket": ticket, "actor": map[string]any{"kind": "user", "user_id": "u1"}}},
		{"doc.updated by a watcher", HandleDocUpdated, "doc.updated", map[string]any{"doc": doc, "actor_id": "u1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"u1", "u2"}}}
			s := newTestNotifServiceWith(repo, newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice")), members, &fakeAccessChecker{}).
				WithDocWatchers(&fakeDocWatchers{byDoc: map[string][]string{"d-1": {"u1", "u2"}}})
			require.NoError(t, tt.handle(context.Background(), s, notifEvFor(t, tt.topic, tt.body)))
			assert.Empty(t, repo.notifsFor("u1"), "the actor is not notified")
			assert.Len(t, repo.notifsFor("u2"), 1, "everyone else still is")
			for _, item := range repo.pushItems() {
				assert.NotEqual(t, "u1", item.UserID, "and never pushed to")
			}
		})
	}
}

func TestExtractMentions(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"no mentions", "no tokens here", nil},
		{"single mention", "assign to @oscar97", []string{"oscar97"}},
		{"case-insensitive dedupe", "@Oscar97 and @oscar97", []string{"oscar97"}},
		{"username with hyphen", "cc @jane-doe", []string{"jane-doe"}},
		{"username with underscore, as chat reads it", "cc @jane_doe and @jane", []string{"jane_doe", "jane"}},
		{"no leading dash, trailing dash trimmed", "see @-x and @a-", []string{"a"}},
		{"email-like matches the local part", "mail me at a@b.com", []string{"b"}},
		{"mixed with duplicates", "@a @b @a @c", []string{"a", "b", "c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, extractMentions(tt.in))
		})
	}
}

func TestHandlePlayRunFinished(t *testing.T) {
	payload := func(targetType, outcome string, stalled bool) map[string]any {
		return map[string]any{
			"trail_id": "tr-1", "play_id": "play-1", "play_label": "Fix with AI", "target_type": targetType,
			"target_id": "t-1", "target_title": "NEX-12", "starter_id": "u1", "via": "web", "outcome": outcome, "stalled": stalled,
		}
	}
	tests := []struct {
		name       string
		targetType string
		outcome    string
		stalled    bool
		wantType   SubjectType
		wantTitle  string
	}{
		{"done on a ticket", "ticket", "done", false, SubjectTicket, "Fix with AI finished on NEX-12"},
		{"failed on a ticket", "ticket", "failed", false, SubjectTicket, "Fix with AI failed on NEX-12"},
		{"stalled on a ticket", "ticket", "failed", true, SubjectTicket, "Fix with AI stalled on NEX-12"},
		{"interrupted on a doc", "doc", "interrupted", false, SubjectDoc, "Fix with AI interrupted on NEX-12"},
		{"done on an interview", "interview", "done", false, SubjectInterview, "Fix with AI finished on NEX-12"},
		{"done on a stack", "stack", "done", false, SubjectStack, "Fix with AI finished on NEX-12"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice")))

			require.NoError(t, HandlePlayRunFinished(context.Background(), s, notifEvFor(t, "play.run_finished", payload(tt.targetType, tt.outcome, tt.stalled))))

			require.Len(t, repo.notifsFor("u1"), 1, "exactly one notification for the starter")
			n := repo.notifsFor("u1")[0]
			assert.Equal(t, KindPlayRunFinished, n.Kind)
			assert.Equal(t, tt.wantType, n.SubjectType)
			assert.Equal(t, "t-1", n.SubjectID)
			assert.Equal(t, tt.wantTitle, n.SubjectTitle)
			assert.Empty(t, repo.notifsFor("u2"), "nobody but the starter is told")
		})
	}

	t.Run("missing starter is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandlePlayRunFinished(context.Background(), s, notifEvFor(t, "play.run_finished", map[string]any{"trail_id": "tr-1"}))
		require.ErrorIs(t, err, apperrs.ErrFatal)
	})
}

func TestHandlePlayRunResumed(t *testing.T) {
	payload := func(was string) map[string]any {
		return map[string]any{
			"trail_id": "tr-1", "play_label": "Fix with AI", "target_type": "ticket", "target_id": "t-1",
			"target_title": "NEX-12", "starter_id": "u1", "workspace_id": "ws-1", "outcome": was, "was": was,
		}
	}
	setup := func(t *testing.T, ended string, stalled ...bool) (*fakeNotifRepo, *NotificationService) {
		repo := newFakeNotifRepo()
		s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97")))
		p := payload(ended)
		p["stalled"] = len(stalled) > 0
		require.NoError(t, HandlePlayRunFinished(context.Background(), s, notifEvFor(t, "play.run_finished", p)))
		return repo, s
	}

	t.Run("a stalled notice reads resumed", func(t *testing.T) {
		repo, s := setup(t, "failed", true)
		require.Equal(t, "Fix with AI stalled on NEX-12", repo.notifsFor("u1")[0].SubjectTitle)

		require.NoError(t, HandlePlayRunResumed(context.Background(), s, notifEvFor(t, "play.run_resumed", payload("failed"))))

		require.Len(t, repo.notifsFor("u1"), 1)
		assert.Equal(t, "Fix with AI resumed on NEX-12", repo.notifsFor("u1")[0].SubjectTitle, "the resumed event cannot tell a stall, so both titles are looked for")
	})

	t.Run("missing starter is fatal", func(t *testing.T) {
		s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
		err := HandlePlayRunResumed(context.Background(), s, notifEvFor(t, "play.run_resumed", map[string]any{"trail_id": "tr-1"}))
		require.ErrorIs(t, err, apperrs.ErrFatal)
	})

	for _, was := range []string{"failed", "interrupted"} {
		t.Run(was+" notice reads resumed", func(t *testing.T) {
			repo, s := setup(t, was)
			before := len(repo.topics())

			require.NoError(t, HandlePlayRunResumed(context.Background(), s, notifEvFor(t, "play.run_resumed", payload(was))))

			require.Len(t, repo.notifsFor("u1"), 1, "the notice is edited, not joined by another")
			assert.Equal(t, "Fix with AI resumed on NEX-12", repo.notifsFor("u1")[0].SubjectTitle)
			assert.Equal(t, []string{TopicNotificationCreated}, repo.topics()[before:], "the inbox refetches, and nothing pushes to the phone again")
		})
	}

	t.Run("a finished notice stays", func(t *testing.T) {
		repo, s := setup(t, "done")
		require.NoError(t, HandlePlayRunResumed(context.Background(), s, notifEvFor(t, "play.run_resumed", payload("done"))))
		assert.Equal(t, "Fix with AI finished on NEX-12", repo.notifsFor("u1")[0].SubjectTitle)
	})
}

func TestHandlePlayRunWaiting(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice")))
	payload := map[string]any{
		"trail_id": "tr-1", "play_id": "play-1", "play_label": "Fix with AI", "target_type": "ticket",
		"target_id": "t-1", "target_title": "NEX-12", "starter_id": "u1", "via": "web",
	}
	require.NoError(t, HandlePlayRunWaiting(context.Background(), s, notifEvFor(t, "play.run_waiting", payload)))

	require.Len(t, repo.notifsFor("u1"), 1)
	n := repo.notifsFor("u1")[0]
	assert.Equal(t, KindPlayRunWaiting, n.Kind)
	assert.Equal(t, SubjectTicket, n.SubjectType)
	assert.Equal(t, "Fix with AI needs your answer on NEX-12", n.SubjectTitle)
	assert.Empty(t, repo.notifsFor("u2"))

	payload["reminder"] = true
	reminder := notifEvFor(t, "play.run_waiting", payload)
	reminder.ID = "evt-2"
	before := len(repo.topics())
	require.NoError(t, HandlePlayRunWaiting(context.Background(), s, reminder))
	titles := []string{}
	for _, n := range repo.notifsFor("u1") {
		titles = append(titles, n.SubjectTitle)
	}
	assert.ElementsMatch(t, []string{"Fix with AI needs your answer on NEX-12", "Fix with AI still needs your answer on NEX-12"}, titles,
		"the reminder is an inbox item of its own beside the first")
	assert.Contains(t, repo.topics()[before:], TopicNotificationPushRequested, "so it reaches the phone again")

	payload["waits_for"] = "laptop"
	away := notifEvFor(t, "play.run_waiting", payload)
	away.ID = "evt-3"
	require.NoError(t, HandlePlayRunWaiting(context.Background(), s, away))
	titles = titles[:0]
	for _, n := range repo.notifsFor("u1") {
		titles = append(titles, n.SubjectTitle)
	}
	assert.Contains(t, titles, "Fix with AI still waits for laptop on NEX-12", "an answered run asks for no answer")

	err := HandlePlayRunWaiting(context.Background(), s, notifEvFor(t, "play.run_waiting", map[string]any{"trail_id": "tr-1"}))
	require.ErrorIs(t, err, apperrs.ErrFatal)
}

type finishedSends struct {
	DestinationRepo
	drops atomic.Int64
}

func (f *finishedSends) DeleteFinishedBefore(context.Context, time.Time) (int64, error) {
	return f.drops.Add(1), nil
}

func TestNotificationRunCleanupLoop_RunsAMinuteAfterStartThenDaily_SurvivingAFailedPass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo := newFakeNotifRepo()
		repo.deleteErr = errors.New("database is locked")
		s := NewNotificationService(repo, nil, nil, nil, nil)
		sends := &finishedSends{}
		s.dest = &destinations{repo: sends}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		start := time.Now()
		go func() {
			s.RunCleanupLoop(ctx, slog.New(slog.DiscardHandler))
			close(done)
		}()

		synctest.Wait()
		assert.Empty(t, repo.cleanupPasses(), "nothing is deleted while the server is still starting")

		time.Sleep(time.Minute)
		synctest.Wait()
		passes := repo.cleanupPasses()
		require.Len(t, passes, 1, "the first pass runs shortly after start, not a day later")
		assert.EqualValues(t, 1, sends.drops.Load(), "finished sends are dropped though the inbox could not be")
		firstRun := start.Add(time.Minute)
		assert.Equal(t, firstRun.Add(-90*24*time.Hour), passes[0][0], "read notifications are kept 90 days after they were read")
		assert.Equal(t, firstRun.Add(-180*24*time.Hour), passes[0][1], "every notification is kept 180 days after it was sent")

		time.Sleep(24 * time.Hour)
		synctest.Wait()
		assert.Len(t, repo.cleanupPasses(), 2, "a failed pass does not stop the next day's")

		cancel()
		<-done
	})
}

func TestHandleDocClarificationNotices(t *testing.T) {
	round := func(extra map[string]any) map[string]any {
		out := map[string]any{"doc": map[string]any{"id": "d-1", "title": "Spec", "project_id": "p-1"}, "round": 2, "started_by": "u1", "actor_id": "u1"}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	users := func() *fakeNotifUsers {
		return newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice"), notifUser("u3", "bob"))
	}
	service := func(repo *fakeNotifRepo, access *fakeAccessChecker, watching ...string) *NotificationService {
		return newTestNotifServiceWith(repo, users(), nil, access).WithDocWatchers(&fakeDocWatchers{byDoc: map[string][]string{"d-1": watching}})
	}

	t.Run("malformed payloads are fatal", func(t *testing.T) {
		s := service(newFakeNotifRepo(), &fakeAccessChecker{})
		bad := eventbus.Event{ID: "e1", Payload: []byte(`{`)}
		assert.ErrorIs(t, HandleDocQuestionsPosted(context.Background(), s, bad), apperrs.ErrFatal)
		assert.ErrorIs(t, HandleDocRoundAnswered(context.Background(), s, bad), apperrs.ErrFatal)
		assert.ErrorIs(t, HandleDocRoundAnswered(context.Background(), s, notifEvFor(t, "doc.clarification.round_answered", map[string]any{"doc": map[string]any{"id": "d-1"}})), apperrs.ErrFatal, "no starter")
	})
	t.Run("a round that found no gaps or asked nothing tells nobody", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := service(repo, &fakeAccessChecker{}, "u2")
		require.NoError(t, HandleDocQuestionsPosted(context.Background(), s, notifEvFor(t, "doc.clarification.round_posted", round(map[string]any{"no_gaps": true}))))
		require.NoError(t, HandleDocQuestionsPosted(context.Background(), s, notifEvFor(t, "doc.clarification.round_posted", round(map[string]any{"question_count": 0}))))
		assert.Empty(t, repo.notifsFor("u2"))
	})
	t.Run("the starter is never told of their own round, though they watch the doc", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := service(repo, &fakeAccessChecker{}, "u1", "u2")
		require.NoError(t, HandleDocQuestionsPosted(context.Background(), s, notifEvFor(t, "doc.clarification.round_posted", round(map[string]any{"question_count": 3}))))
		assert.Empty(t, repo.notifsFor("u1"))
		assert.Len(t, repo.notifsFor("u2"), 1)
	})
	t.Run("a watcher who cannot open the doc gets nothing", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := service(repo, &fakeAccessChecker{denyUserIDs: map[string]bool{"u3": true}}, "u2", "u3")
		require.NoError(t, HandleDocQuestionsPosted(context.Background(), s, notifEvFor(t, "doc.clarification.round_posted", round(map[string]any{"question_count": 1}))))
		assert.Empty(t, repo.notifsFor("u3"))
		got := repo.notifsFor("u2")
		require.Len(t, got, 1)
		assert.Equal(t, KindDocQuestionsAsked, got[0].Kind)
		assert.Equal(t, SubjectDoc, got[0].SubjectType)
		assert.Equal(t, "d-1", got[0].SubjectID)
		assert.Equal(t, "New questions on Spec", got[0].SubjectTitle)
	})
	t.Run("watcher lookup failure propagates so the bus retries", func(t *testing.T) {
		watchers := &fakeDocWatchers{err: errors.New("db down")}
		s := newTestNotifServiceWith(newFakeNotifRepo(), users(), nil, &fakeAccessChecker{}).WithDocWatchers(watchers)
		err := HandleDocQuestionsPosted(context.Background(), s, notifEvFor(t, "doc.clarification.round_posted", round(map[string]any{"question_count": 1})))
		assert.ErrorIs(t, err, watchers.err)
	})
	t.Run("the starter hears the last answer, once per event", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := service(repo, &fakeAccessChecker{}, "u2")
		ev := notifEvFor(t, "doc.clarification.round_answered", round(map[string]any{"actor_id": "u2"}))
		require.NoError(t, HandleDocRoundAnswered(context.Background(), s, ev))
		require.NoError(t, HandleDocRoundAnswered(context.Background(), s, ev))
		got := repo.notifsFor("u1")
		require.Len(t, got, 1)
		assert.Equal(t, KindDocQuestionsAnswered, got[0].Kind)
		assert.Equal(t, "Questions answered on Spec", got[0].SubjectTitle)
		assert.Empty(t, repo.notifsFor("u2"), "watchers are not told an answer landed")
	})
	t.Run("the starter answering their own round is not told", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := service(repo, &fakeAccessChecker{})
		require.NoError(t, HandleDocRoundAnswered(context.Background(), s, notifEvFor(t, "doc.clarification.round_answered", round(nil))))
		assert.Empty(t, repo.notifsFor("u1"))
	})
	t.Run("a starter who can no longer open the doc is not told", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := service(repo, &fakeAccessChecker{denyUserIDs: map[string]bool{"u1": true}})
		require.NoError(t, HandleDocRoundAnswered(context.Background(), s, notifEvFor(t, "doc.clarification.round_answered", round(map[string]any{"actor_id": "u2"}))))
		assert.Empty(t, repo.notifsFor("u1"))
	})
}

// TestHandleComputerMoveRequested_TellsTheOwnerOnceInTheirFirstWorkspace: the move notice is one notification for the
// computer's owner alone, in the first workspace they joined, opening Computers; a redelivery adds none.
func TestHandleComputerMoveRequested_TellsTheOwnerOnceInTheirFirstWorkspace(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "alice"), notifUser("u2", "bob")))
	ev := notifEvFor(t, "computer.move_requested", map[string]any{"computer_id": "c-laptop", "user_id": "u1", "members_only": true})

	require.NoError(t, HandleComputerMoveRequested(context.Background(), s, ev))
	require.NoError(t, HandleComputerMoveRequested(context.Background(), s, ev))

	require.Len(t, repo.notifsFor("u1"), 1)
	n := repo.notifsFor("u1")[0]
	assert.Equal(t, KindComputerMove, n.Kind)
	assert.Equal(t, SubjectComputer, n.SubjectType)
	assert.Equal(t, "c-laptop", n.SubjectID)
	assert.Equal(t, "Move your computers to the Nexul app", n.SubjectTitle)
	assert.Equal(t, "ws-1", n.WorkspaceID)
	assert.Empty(t, repo.notifsFor("u2"))

	err := HandleComputerMoveRequested(context.Background(), s, notifEvFor(t, "computer.move_requested", map[string]any{"computer_id": "c-laptop"}))
	require.ErrorIs(t, err, apperrs.ErrFatal)
	err = HandleComputerMoveRequested(context.Background(), s, eventbus.Event{ID: "e2", Payload: []byte(`{`)})
	require.ErrorIs(t, err, apperrs.ErrFatal)
	s = newTestNotifServiceWith(newFakeNotifRepo(), newFakeNotifUsers(), nil, &failingAccess{})
	require.Error(t, HandleComputerMoveRequested(context.Background(), s, ev), "a workspace that cannot be read is retried")
}

func TestHandleSweepFinished_TellsEachPersonItsRunsWentOutAsOnce(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers(notifUser("u1", "oscar97"), notifUser("u2", "alice")))
	payload := map[string]any{
		"sweep":  map[string]any{"id": "sw-1", "workspace_id": "ws-1", "play_label": "Fix with AI", "counts": map[string]any{"finished": 4, "asked": 1, "skipped": 1}},
		"people": []string{"u1", "u2"},
	}

	require.NoError(t, HandleSweepFinished(t.Context(), s, notifEvFor(t, "auto_play.sweep_finished", payload)))

	for _, id := range []string{"u1", "u2"} {
		require.Len(t, repo.notifsFor(id), 1)
		n := repo.notifsFor(id)[0]
		assert.Equal(t, KindSweepFinished, n.Kind)
		assert.Equal(t, SubjectSweep, n.SubjectType)
		assert.Equal(t, "sw-1", n.SubjectID)
		assert.Equal(t, "Fix with AI swept 6 tickets: 4 finished, 1 asked, 1 skipped", n.SubjectTitle)
	}
}

// fakeTokenAudience answers who manages each machine, by name and by id, and who owns the instance.
type fakeTokenAudience struct {
	managers map[string][]string
	byID     map[string][]string
	owners   []string
	projects map[string][]string
}

func (f fakeTokenAudience) ProjectManagers(_ context.Context, projectID string) ([]string, error) {
	return f.projects[projectID], nil
}

func (f fakeTokenAudience) MachineManagers(_ context.Context, name string) ([]string, error) {
	return f.managers[name], nil
}

func (f fakeTokenAudience) MachineManagersByID(_ context.Context, machineID string) ([]string, error) {
	return f.byID[machineID], nil
}

func (f fakeTokenAudience) InstanceOwners(context.Context) ([]string, error) { return f.owners, nil }

// TestHandleTokenRejected_TellsOnlyWhoCanSetANewToken: a runner's or host's rejected token reaches the people who manage
// its machine, the server's reaches the instance Owner, each is told once with the command that sets a new token, and a
// redelivery adds none.
func TestHandleTokenRejected_TellsOnlyWhoCanSetANewToken(t *testing.T) {
	tests := []struct {
		name    string
		payload secretref.TokenRejectedEvent
		told    []string
		title   string
	}{
		{"a runner", secretref.TokenRejectedEvent{Source: secretref.SourceRunner, Name: "build-box-1", Machine: "build-box", Manager: "op"}, []string{"u1", "u2"},
			"The runner build-box-1's 1Password token was rejected. Set a new one with `nexul runner 1password build-box-1`."},
		{"an automations host", secretref.TokenRejectedEvent{Source: secretref.SourceHost, Name: "edge-1", Machine: "build-box", Manager: "op", Workspace: "acme"}, []string{"u1", "u2"},
			"The automations host edge-1's 1Password token for workspace acme was rejected. Set a new one with `nexul automations 1password edge-1 --workspace acme`."},
		{"the server", secretref.TokenRejectedEvent{Source: secretref.SourceServer, Manager: "op"}, []string{"u3"},
			"The server's 1Password token was rejected. Set a new one with `nexul server 1password`."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newTestNotifService(repo, newFakeNotifUsers()).WithTokenAudience(fakeTokenAudience{managers: map[string][]string{"build-box": {"u1", "u2"}}, owners: []string{"u3"}})
			ev := notifEvFor(t, secretref.TopicTokenRejected, tt.payload)

			require.NoError(t, HandleTokenRejected(t.Context(), s, ev))
			require.NoError(t, HandleTokenRejected(t.Context(), s, ev))

			for _, id := range []string{"u1", "u2", "u3", "u4"} {
				if !slices.Contains(tt.told, id) {
					assert.Empty(t, repo.notifsFor(id), id)
					continue
				}
				require.Len(t, repo.notifsFor(id), 1, id)
				n := repo.notifsFor(id)[0]
				assert.Equal(t, KindTokenRejected, n.Kind)
				assert.Equal(t, SubjectSecretsManager, n.SubjectType)
				assert.Equal(t, tt.payload.Source+":"+tt.payload.Name, n.SubjectID)
				assert.Equal(t, tt.title, n.SubjectTitle)
			}
		})
	}
}

func TestHandleTokenRejected_AMalformedEventIsFatal(t *testing.T) {
	s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
	require.ErrorIs(t, HandleTokenRejected(t.Context(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)}), apperrs.ErrFatal)
	require.ErrorIs(t, HandleTokenRejected(t.Context(), s, notifEvFor(t, secretref.TopicTokenRejected, map[string]any{"name": "x"})), apperrs.ErrFatal)
}

// TestHandleMachineThreshold_TellsTheMachinesManagersOnce: a disk crossing and its recovery reach only the people who
// manage the machine the event names by id, not whichever machine bears its name now, each once however often the event
// is delivered, and a malformed event is fatal.
func TestHandleMachineThreshold_TellsTheMachinesManagersOnce(t *testing.T) {
	repo := newFakeNotifRepo()
	audience := fakeTokenAudience{byID: map[string][]string{"m-1": {"u1"}}, managers: map[string][]string{"build-box": {"u2"}}, owners: []string{"u3"}}
	s := newTestNotifService(repo, newFakeNotifUsers()).WithTokenAudience(audience)
	payload := map[string]any{"machine_id": "m-1", "machine_name": "build-box", "metric": "disk", "used_percent": 91.25, "limit_percent": 85, "window_minutes": 10}

	for _, topic := range []string{"machine.threshold_crossed", "machine.threshold_recovered"} {
		ev := notifEvFor(t, topic, payload)
		ev.ID = topic
		require.NoError(t, HandleMachineThreshold(t.Context(), s, ev))
		require.NoError(t, HandleMachineThreshold(t.Context(), s, ev))
	}

	assert.Empty(t, repo.notifsFor("u3"), "the instance Owner who does not manage the machine hears nothing")
	assert.Empty(t, repo.notifsFor("u2"), "the managers of another machine that took the name since hear nothing")
	got := map[Kind]string{}
	for _, n := range repo.notifsFor("u1") {
		assert.Equal(t, SubjectMachine, n.SubjectType)
		assert.Equal(t, "m-1", n.SubjectID)
		got[n.Kind] = n.SubjectTitle
	}
	assert.Equal(t, map[Kind]string{
		KindMachineThreshold: "Disk on build-box at 91.3%, over 85% for 10 minutes",
		KindMachineRecovered: "Disk on build-box is back under 85%",
	}, got)
	assert.Len(t, repo.notifsFor("u1"), 2)

	require.ErrorIs(t, HandleMachineThreshold(t.Context(), s, notifEvFor(t, "machine.threshold_crossed", map[string]any{"machine_id": "m-1"})), apperrs.ErrFatal)
}

// A backup nobody watches fails in the Owners' inboxes, and a restore tells every Owner but the one who asked: applied
// with where the replaced database is, refused with why. A restore still being prepared tells nobody.
func TestHandleBackupAndRestoreEvents_TellTheInstanceOwners(t *testing.T) {
	const name = "nexul-v1.0.0-20260301T020000.db"
	tests := []struct {
		name    string
		handle  func(context.Context, *NotificationService, eventbus.Event) error
		payload map[string]any
		kind    Kind
		told    []string
		title   string
	}{
		{"a failed backup", HandleBackupFailed, map[string]any{"name": name, "error": "upload the copy: Access Denied."}, KindBackupFailed, []string{"u1", "u2"},
			"Backup " + name + " failed: upload the copy: Access Denied."},
		{"an applied restore", HandleRestoreChanged, map[string]any{"name": name, "state": "applied", "kept_as": "nexul-v1.0.0-20260302T101500.db", "requested_by": "u1"}, KindRestoreChanged, []string{"u2"},
			"This instance was restored from " + name + ". The database from before is kept as nexul-v1.0.0-20260302T101500.db in the backups directory."},
		{"a refused restore", HandleRestoreChanged, map[string]any{"name": name, "state": "failed", "error": "the staged copy changed after it was checked"}, KindRestoreChanged, []string{"u1", "u2"},
			"Restoring from " + name + " was refused and nothing changed: the staged copy changed after it was checked"},
		{"a restore still being prepared", HandleRestoreChanged, map[string]any{"name": name, "state": "preparing", "requested_by": "u1"}, KindRestoreChanged, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newTestNotifService(repo, newFakeNotifUsers()).WithTokenAudience(fakeTokenAudience{owners: []string{"u1", "u2"}})
			ev := notifEvFor(t, "instance.event", tt.payload)

			require.NoError(t, tt.handle(t.Context(), s, ev))
			require.NoError(t, tt.handle(t.Context(), s, ev))

			for _, id := range []string{"u1", "u2", "u3"} {
				if !slices.Contains(tt.told, id) {
					assert.Empty(t, repo.notifsFor(id), id)
					continue
				}
				require.Len(t, repo.notifsFor(id), 1, id)
				n := repo.notifsFor(id)[0]
				assert.Equal(t, tt.kind, n.Kind)
				assert.Equal(t, SubjectBackups, n.SubjectType)
				assert.Equal(t, name, n.SubjectID)
				assert.Equal(t, tt.title, n.SubjectTitle)
			}
		})
	}
}

// TestHandleChecksPaused_TellsTheInstanceOwnersOnce: held alerts reach every Owner and nobody else, once however
// often the event is delivered, with how many hostnames did not answer.
func TestHandleChecksPaused_TellsTheInstanceOwnersOnce(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers()).WithTokenAudience(fakeTokenAudience{owners: []string{"u1", "u2"}})
	require.ErrorIs(t, HandleChecksPaused(t.Context(), s, notifEvFor(t, "instance.checks_paused", map[string]any{})), apperrs.ErrFatal)
	ev := notifEvFor(t, "instance.checks_paused", map[string]any{"hostnames": 4, "unreachable": 3})

	require.NoError(t, HandleChecksPaused(t.Context(), s, ev))
	require.NoError(t, HandleChecksPaused(t.Context(), s, ev))

	assert.Empty(t, repo.notifsFor("u3"))
	for _, id := range []string{"u1", "u2"} {
		require.Len(t, repo.notifsFor(id), 1, id)
		n := repo.notifsFor(id)[0]
		assert.Equal(t, KindChecksPaused, n.Kind)
		assert.Equal(t, SubjectInstance, n.SubjectType)
		assert.Contains(t, n.SubjectTitle, "3 of 4 did not answer")
	}
}

// TestHandleMailDropped_TellsTheProjectsManagersOnce: a dropped-mail notice reaches who may change the project, once
// however often it is delivered, naming the cap and nothing from the mail.
func TestHandleMailDropped_TellsTheProjectsManagersOnce(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers()).WithTokenAudience(fakeTokenAudience{projects: map[string][]string{"p-1": {"u1", "u2"}}})
	ev := notifEvFor(t, "mail.dropped", map[string]any{"project_id": "p-1", "reason": "this project already received 60 mails in the last hour"})

	require.NoError(t, HandleMailDropped(t.Context(), s, ev))
	require.NoError(t, HandleMailDropped(t.Context(), s, ev))

	assert.Empty(t, repo.notifsFor("u3"))
	for _, id := range []string{"u1", "u2"} {
		require.Len(t, repo.notifsFor(id), 1, id)
		n := repo.notifsFor(id)[0]
		assert.Equal(t, KindMailDropped, n.Kind)
		assert.Equal(t, SubjectMailAddress, n.SubjectType)
		assert.Equal(t, "p-1", n.SubjectID)
		assert.Equal(t, "Mail to this project's address was dropped: this project already received 60 mails in the last hour. Its Mail card counts what this hour dropped.", n.SubjectTitle)
	}
	require.ErrorIs(t, HandleMailDropped(t.Context(), s, notifEvFor(t, "mail.dropped", map[string]any{"reason": "x"})), apperrs.ErrFatal)
}

// TestHandleSecretsFound_TellsManagersWhoMaySeeFindings: a push's secrets reach the project's managers who may see its
// findings, never a manager without that right, and the notice counts without naming a file.
func TestHandleSecretsFound_TellsManagersWhoMaySeeFindings(t *testing.T) {
	repo := newFakeNotifRepo()
	access := &fakeAccessChecker{denyAction: map[string]bool{"u2:" + string(permissions.RepositoriesFindings): true}}
	s := newTestNotifServiceWith(repo, newFakeNotifUsers(), nil, access).WithTokenAudience(fakeTokenAudience{projects: map[string][]string{"p-1": {"u1", "u2"}}})
	ev := notifEvFor(t, "secret_scan.found", map[string]any{"project_id": "p-1", "owner": "acme", "repo": "app", "commit": "c0ffee", "found": 2, "held": 1})

	require.NoError(t, HandleSecretsFound(t.Context(), s, ev))
	require.NoError(t, HandleSecretsFound(t.Context(), s, ev))

	require.Len(t, repo.notifsFor("u1"), 1)
	n := repo.notifsFor("u1")[0]
	assert.Equal(t, []any{KindSecretsFound, SubjectSecretFindings, "p-1"}, []any{n.Kind, n.SubjectType, n.SubjectID})
	assert.Equal(t, "A push to acme/app added 1 secret(s) this instance holds; rotate them. Its findings list where.", n.SubjectTitle)
	assert.Empty(t, repo.notifsFor("u2"), "a manager who may not see findings is not told where to look")
	require.ErrorIs(t, HandleSecretsFound(t.Context(), s, notifEvFor(t, "secret_scan.found", map[string]any{"project_id": "p-1"})), apperrs.ErrFatal)
}

// TestHandleDocsMirrorFailed_TellsWhoSetItUpWhileTheyReadTheDocs: a docs mirror's failed push reaches the person who
// set it up, once however often it is delivered, and nobody once they may no longer read the project's docs.
func TestHandleDocsMirrorFailed_TellsWhoSetItUpWhileTheyReadTheDocs(t *testing.T) {
	repo := newFakeNotifRepo()
	access := &fakeAccessChecker{denyAction: map[string]bool{"u2:" + string(permissions.DocsRead): true}}
	s := newTestNotifServiceWith(repo, newFakeNotifUsers(), nil, access)
	ev := notifEvFor(t, "doc.mirror.push_failed", map[string]any{"project_id": "p-1", "repository": "acme/app", "path": "docs", "error": "remote hung up", "updated_by": "u1"})

	require.NoError(t, HandleDocsMirrorFailed(t.Context(), s, ev))
	require.NoError(t, HandleDocsMirrorFailed(t.Context(), s, ev))

	require.Len(t, repo.notifsFor("u1"), 1)
	n := repo.notifsFor("u1")[0]
	assert.Equal(t, []any{KindDocsMirrorFailed, SubjectDocsMirror, "p-1"}, []any{n.Kind, n.SubjectType, n.SubjectID})
	assert.Equal(t, "Docs in git could not push to acme/app: remote hung up", n.SubjectTitle)
	assert.Empty(t, repo.notifsFor("u3"))

	gone := notifEvFor(t, "doc.mirror.push_failed", map[string]any{"project_id": "p-1", "repository": "acme/app", "error": "x", "updated_by": "u2"})
	require.NoError(t, HandleDocsMirrorFailed(t.Context(), s, gone))
	assert.Empty(t, repo.notifsFor("u2"), "who lost the project's docs learns nothing of its repository")
	require.ErrorIs(t, HandleDocsMirrorFailed(t.Context(), s, notifEvFor(t, "doc.mirror.push_failed", map[string]any{"updated_by": "u1"})), apperrs.ErrFatal)
}

func TestHandleBackupProposed_TellsTheOwnersAndTheTokensPersonOnceItWaits(t *testing.T) {
	t.Parallel()
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers()).WithTokenAudience(fakeTokenAudience{owners: []string{"u1", "u2"}})
	send := func(state, by string) {
		ev := notifEvFor(t, "instance.backup_proposal_changed", map[string]any{"proposal_id": "p-1", "state": state, "proposed_by": by, "token_name": "laptop"})
		require.NoError(t, HandleBackupProposed(t.Context(), s, ev))
	}

	send("approved", "u1")
	send("dismissed", "u1")
	assert.Empty(t, repo.notifsFor("u1"), "a decision needs nobody any more")

	send("waiting", "u1")
	send("waiting", "u3")
	for _, id := range []string{"u1", "u2", "u3"} {
		require.Len(t, repo.notifsFor(id), 1, id)
		n := repo.notifsFor(id)[0]
		assert.Equal(t, KindBackupProposed, n.Kind)
		assert.Equal(t, SubjectBackups, n.SubjectType)
		assert.Equal(t, "The token “laptop” proposed a change to the backup settings. Nothing changes until you approve it.", n.SubjectTitle)
	}
}

func TestHandleBackupAndRestoreEvents_AMalformedEventIsFatal(t *testing.T) {
	s := newTestNotifService(newFakeNotifRepo(), newFakeNotifUsers())
	for _, handle := range []func(context.Context, *NotificationService, eventbus.Event) error{HandleBackupFailed, HandleRestoreChanged, HandleBackupProposed} {
		require.ErrorIs(t, handle(t.Context(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)}), apperrs.ErrFatal)
		require.ErrorIs(t, handle(t.Context(), s, notifEvFor(t, "instance.event", map[string]any{"state": "applied"})), apperrs.ErrFatal)
	}
}

func TestHandleDocChange_WatchersHearOfANewRequestAndTheProposerOfItsOutcome(t *testing.T) {
	change := func(state, actor string) eventbus.Event {
		return notifEvFor(t, "doc.change_"+state, map[string]any{
			"doc": map[string]any{"id": "d-1", "title": "Runbook", "project_id": "p-1"}, "change_request_id": "c-1",
			"state": state, "proposed_by": "u1", "actor_id": actor,
		})
	}
	service := func(repo *fakeNotifRepo) *NotificationService {
		users := newFakeNotifUsers(notifUser("u1", "carol"), notifUser("u2", "alice"), notifUser("u3", "bob"))
		return newTestNotifServiceWith(repo, users, nil, &fakeAccessChecker{}).WithDocWatchers(&fakeDocWatchers{byDoc: map[string][]string{"d-1": {"u1", "u2", "u3"}}})
	}

	t.Run("a payload without its proposer is fatal", func(t *testing.T) {
		ev := notifEvFor(t, "doc.change_proposed", map[string]any{"doc": map[string]any{"id": "d-1"}})
		assert.ErrorIs(t, HandleDocChange(context.Background(), service(newFakeNotifRepo()), ev), apperrs.ErrFatal)
	})
	t.Run("a new request tells each watcher but its proposer once", func(t *testing.T) {
		repo := newFakeNotifRepo()
		ev := change("open", "u1")
		require.NoError(t, HandleDocChange(context.Background(), service(repo), ev))
		require.NoError(t, HandleDocChange(context.Background(), service(repo), ev))
		assert.Empty(t, repo.notifsFor("u1"))
		got := repo.notifsFor("u2")
		require.Len(t, got, 1)
		assert.Equal(t, KindDocChangeProposed, got[0].Kind)
		assert.Equal(t, "Change requested on Runbook", got[0].SubjectTitle)
	})
	t.Run("an outcome tells only the proposer, and not when they decided it", func(t *testing.T) {
		repo := newFakeNotifRepo()
		require.NoError(t, HandleDocChange(context.Background(), service(repo), change("declined", "u2")))
		assert.Empty(t, repo.notifsFor("u3"))
		got := repo.notifsFor("u1")
		require.Len(t, got, 1)
		assert.Equal(t, KindDocChangeDecided, got[0].Kind)
		assert.Equal(t, "Change declined on Runbook", got[0].SubjectTitle)

		repo = newFakeNotifRepo()
		require.NoError(t, HandleDocChange(context.Background(), service(repo), change("accepted", "u1")))
		assert.Empty(t, repo.notifsFor("u1"))
	})
}

// TestHandleAgentAsked_TellsOnlyTheMemberAsked: a new ask alerts its member once however often it is delivered, while
// an ordinary message, an ask's later states and its reply tell nobody (ADR 0302).
func TestHandleAgentAsked_TellsOnlyTheMemberAsked(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newTestNotifService(repo, newFakeNotifUsers())
	msg := func(via, status string) map[string]any {
		m := map[string]any{"id": "m-" + via + status, "conversation_id": "c-1", "author_id": "u1", "author_kind": "agent", "via": via}
		if status != "" {
			m["ask"] = map[string]any{"target_id": "u2", "status": status}
		}
		return map[string]any{"workspace_id": "ws-1", "message": m}
	}
	ask := notifEvFor(t, "chat.message.created", msg("ask", "asked"))
	require.NoError(t, HandleAgentAsked(t.Context(), s, ask))
	require.NoError(t, HandleAgentAsked(t.Context(), s, ask))
	for _, quiet := range []map[string]any{msg("", ""), msg("ask", "accepted"), msg("ask_reply", "")} {
		require.NoError(t, HandleAgentAsked(t.Context(), s, notifEvFor(t, "chat.message.created", quiet)))
	}

	got := repo.notifsFor("u2")
	require.Len(t, got, 1)
	assert.Equal(t, []any{KindAgentAsked, SubjectConversation, "c-1", "ws-1"}, []any{got[0].Kind, got[0].SubjectType, got[0].SubjectID, got[0].WorkspaceID})
	assert.Empty(t, repo.notifsFor("u1"), "the asker is not told of their own ask")
	require.ErrorIs(t, HandleAgentAsked(t.Context(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)}), apperrs.ErrFatal)
}
