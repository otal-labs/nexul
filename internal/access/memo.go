package access

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// Memo holds the access reads one request has already made: memberships, overwrites, and where projects and docs
// live, keyed by who and what they are about. Where things live is dropped at the next commit anywhere, and what a
// person holds at the next commit that writes a membership, a role or a rule, so a memo never answers past a write
// that could change it (ADR 0135, ADR 0304).
type Memo struct {
	mu     sync.Mutex
	places memoReads
	people memoReads
	// held is how many answers people keeps, across everyone; past maxHeld they are all dropped.
	held    int
	maxHeld int
}

// maxPeopleReads bounds what a long-lived memo keeps about people: a few answers per person, project and channel.
const maxPeopleReads = 200_000

// memoReads is the answers that one kind of commit drops, valid until fence closes, grouped by whom they are about.
type memoReads struct {
	commits *wake.Broadcast
	fence   <-chan struct{}
	reads   map[string]map[any]memoRead
}

type memoRead struct {
	value any
	err   error
}

type memoKey struct{}

// SetCommits wires the storage commit broadcasts that clear every memo: every for where things live, and people for
// what a person holds, which only a commit writing storage.AccessPeopleWrites can change. Unset, a memo lasts as long
// as its context; with people nil, every clears both.
func (s *Service) SetCommits(every, people *wake.Broadcast) {
	if people == nil {
		people = every
	}
	s.commits, s.peopleCommits = every, people
}

// NewMemo starts an empty memo; install it with WithMemo where a request attaches its actor.
func (s *Service) NewMemo() *Memo {
	return &Memo{places: newMemoReads(s.commits), people: newMemoReads(s.peopleCommits), maxHeld: maxPeopleReads}
}

func newMemoReads(commits *wake.Broadcast) memoReads {
	r := memoReads{commits: commits, reads: map[string]map[any]memoRead{}}
	if commits != nil {
		r.fence = commits.Next()
	}
	return r
}

// WithMemo carries m on ctx, so every access check made with ctx reads each layer at most once.
func WithMemo(ctx context.Context, m *Memo) context.Context {
	return context.WithValue(ctx, memoKey{}, m)
}

// memoized is ctx with a memo, a fresh one when ctx carries none, for a batch that would otherwise read per item.
func (s *Service) memoized(ctx context.Context) context.Context {
	if _, ok := ctx.Value(memoKey{}).(*Memo); ok {
		return ctx
	}
	return WithMemo(ctx, s.NewMemo())
}

// Forget drops everything the memo holds about userID. The live hub calls it when a person's last socket closes, so
// its memo holds only the people connected.
func (m *Memo) Forget(userID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.held -= len(m.people.reads[userID])
	delete(m.people.reads, userID)
}

// Held is how many answers about people the memo keeps.
func (m *Memo) Held() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.held
}

// readsOf is the answers key lives among and whom it is about: a person's roles and rules under their id, a role
// set's rules under none, or where something lives.
func (m *Memo) readsOf(key any) (*memoReads, string) {
	switch k := key.(type) {
	case memberKey:
		return &m.people, k.userID
	case layersKey:
		return &m.people, k.userID
	case overwriteKey:
		return &m.people, k.userID
	case rulesKey:
		return &m.people, k.userID
	case typeRulesKey:
		return &m.people, k.userID
	case membershipKey:
		return &m.people, k.userID
	case roleRulesKey:
		return &m.people, ""
	}
	return &m.places, ""
}

// get returns key's answer and the fence it is valid under, first dropping its kind if a commit that changes it landed.
func (m *Memo) get(key any) (<-chan struct{}, memoRead, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs, who := m.readsOf(key)
	select {
	case <-rs.fence:
		rs.fence = rs.commits.Next()
		m.drop(rs)
	default:
	}
	r, ok := rs.reads[who][key]
	return rs.fence, r, ok
}

// drop empties rs; the caller holds the lock.
func (m *Memo) drop(rs *memoReads) {
	clear(rs.reads)
	if rs == &m.people {
		m.held = 0
	}
}

// put keeps an answer read under fence; one read before a commit the memo has since seen is thrown away.
func (m *Memo) put(fence <-chan struct{}, key any, r memoRead) {
	if r.err != nil && !errors.Is(r.err, apperrs.ErrNotFound) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rs, who := m.readsOf(key)
	if fence != rs.fence {
		return
	}
	if rs == &m.people && m.held >= m.maxHeld {
		m.drop(rs)
	}
	if rs.reads[who] == nil {
		rs.reads[who] = map[any]memoRead{}
	}
	if _, kept := rs.reads[who][key]; !kept && rs == &m.people {
		m.held++
	}
	rs.reads[who][key] = r
}

// remember answers key from ctx's memo, reading it once when absent; a failure other than not found is never kept.
func remember[V any](ctx context.Context, key any, read func() (V, error)) (value V, err error) {
	defer func() { NoteUnread(ctx, err) }()
	m, ok := ctx.Value(memoKey{}).(*Memo)
	if !ok {
		return read()
	}
	fence, r, found := m.get(key)
	if found {
		v, _ := r.value.(V)
		return v, r.err
	}
	v, err := read()
	m.put(fence, key, memoRead{value: v, err: err})
	return v, err
}

// rememberEach is remember for many keys of one kind, reading every missing one in a single call.
func rememberEach[V any](ctx context.Context, ids []string, key func(id string) any, read func(missing []string) (map[string]V, error)) (values map[string]V, err error) {
	defer func() { NoteUnread(ctx, err) }()
	m, ok := ctx.Value(memoKey{}).(*Memo)
	if !ok {
		return read(ids)
	}
	out := make(map[string]V, len(ids))
	var missing []string
	var fence <-chan struct{}
	for _, id := range ids {
		f, r, found := m.get(key(id))
		fence = f
		if !found {
			missing = append(missing, id)
			continue
		}
		if v, ok := r.value.(V); ok && r.err == nil {
			out[id] = v
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	got, err := read(missing)
	if err != nil {
		return nil, err
	}
	for _, id := range missing {
		v, ok := got[id]
		if !ok {
			m.put(fence, key(id), memoRead{err: apperrs.ErrNotFound})
			continue
		}
		out[id] = v
		m.put(fence, key(id), memoRead{value: v})
	}
	return out, nil
}

// The memo's keys, one type per kind of read, so two kinds never share an entry.
type (
	memberKey     struct{ workspaceID, userID string }
	layersKey     struct{ userID, workspaceID, projectID string }
	overwriteKey  struct{ resourceType, resourceID, userID string }
	roleRulesKey  struct{ resourceType, resourceID, roleIDs string }
	rulesKey      struct{ resourceType, resourceID, userID string }
	typeRulesKey  struct{ resourceType, userID string }
	projectKey    struct{ projectID string }
	docKey        struct{ docID string }
	docRulesKey   struct{ docID, userID string }
	folderKey     struct{ folderID string }
	stackKey      struct{ stackID string }
	channelKey    struct{ channelID string }
	playKey       struct{ playID string }
	membershipKey struct{ userID string }
	machineIDsKey struct{}
	// workspaceProjectsKey is a workspace's projects, which a list asks for once per action it filters by.
	workspaceProjectsKey struct{ workspaceID string }
	// projectsAheadKey says readProjectsAhead has read for a person; any commit drops it, as it does where things live.
	projectsAheadKey struct{ userID string }
)

func (s *Service) memberRole(ctx context.Context, workspaceID, userID string) (RoleInfo, error) {
	if pinned, viewing := viewedWorkspace(ctx); viewing && workspaceID != pinned {
		return RoleInfo{}, fmt.Errorf("%w: workspace %s", apperrs.ErrNotFound, workspaceID)
	}
	return remember(ctx, memberKey{workspaceID, userID}, func() (RoleInfo, error) {
		return s.roles.MemberRole(ctx, workspaceID, userID)
	})
}

// layerRules is the rules reaching userID on each of projectIDs, by name or through roleIDs, read only for the projects
// asked about: one for a single check, the workspace's for a list. What the request has not read yet comes in one
// statement for the person and one for the role set, which everyone holding the same roles shares.
func (s *Service) layerRules(ctx context.Context, userID, workspaceID string, roleIDs, projectIDs []string) (map[string]*Rules, error) {
	projects := make(map[string]*Rules, len(projectIDs))
	if len(projectIDs) == 0 {
		return projects, nil
	}
	own, err := rememberEach(ctx, projectIDs, func(id string) any { return overwriteKey{resourceTypeProject, id, userID} }, func(missing []string) (map[string]*Overwrite, error) {
		return s.repo.OwnRules(ctx, userID, missing)
	})
	if err != nil {
		return nil, fmt.Errorf("rules of %s in workspace %s: %w", userID, workspaceID, err)
	}
	roles := map[string][]*Overwrite{}
	if len(roleIDs) > 0 {
		held := strings.Join(roleIDs, "\x00")
		roles, err = rememberEach(ctx, projectIDs, func(id string) any { return roleRulesKey{resourceTypeProject, id, held} }, func(missing []string) (map[string][]*Overwrite, error) {
			return s.repo.RoleRules(ctx, resourceTypeProject, missing, roleIDs)
		})
	}
	if err != nil {
		return nil, fmt.Errorf("rules for the roles of %s in workspace %s: %w", userID, workspaceID, err)
	}
	for _, id := range projectIDs {
		if own[id] != nil || len(roles[id]) > 0 {
			projects[id] = &Rules{Person: own[id], Roles: roles[id]}
		}
	}
	return projects, nil
}

// roleIDsIn is every role userID holds in workspaceID; none when the membership can't be read.
func (s *Service) roleIDsIn(ctx context.Context, userID, workspaceID string) []string {
	if s.roles == nil {
		return nil
	}
	info, err := s.memberRole(ctx, workspaceID, userID)
	if err != nil {
		return nil
	}
	return info.roleIDs()
}

// rules is the rules on one entity reaching userID; a failed read refuses, so a Deny is never dropped.
func (s *Service) rules(ctx context.Context, resourceType, resourceID, userID string) *Rules {
	got, err := s.rulesOn(ctx, resourceType, []string{resourceID}, userID)
	if err != nil {
		logging.FromCtx(ctx).Error("read access rules", "resource_type", resourceType, "resource_id", resourceID, "err", err)
		return unreadRules(resourceType, resourceID)
	}
	return got[resourceID]
}

// rulesOn is the rules reaching userID on each of resourceIDs that has any: theirs and their roles', in one read.
func (s *Service) rulesOn(ctx context.Context, resourceType string, resourceIDs []string, userID string) (map[string]*Rules, error) {
	key := func(id string) any { return rulesKey{resourceType, id, userID} }
	return rememberEach(ctx, resourceIDs, key, func(missing []string) (map[string]*Rules, error) {
		return s.repo.Rules(ctx, resourceType, missing, userID)
	})
}
