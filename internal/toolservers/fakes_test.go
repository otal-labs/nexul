package toolservers

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// memRepo keeps servers, ticks and calls in memory; a method named in fail answers that error and writes nothing.
type memRepo struct {
	mu      sync.Mutex
	servers map[string]*Server
	ticks   map[string][]Tick
	calls   []Call
	events  []ChangedEvent
	fail    map[string]error
}

func stored(s *Server) *Server {
	c := *s
	c.Tools = slices.Clone(s.Tools)
	if s.SignIn != nil {
		in := *s.SignIn
		if in.Grant != nil {
			g := *in.Grant
			in.Grant = &g
		}
		c.SignIn = &in
	}
	return &c
}

func (m *memRepo) wrote(evts []eventbus.OutboxEvent) {
	for _, e := range evts {
		m.events = append(m.events, e.Payload.(ChangedEvent))
	}
}

func (m *memRepo) Create(_ context.Context, s *Server, evts ...eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail["Create"] != nil {
		return m.fail["Create"]
	}
	m.servers[s.ID] = stored(s)
	m.wrote(evts)
	return nil
}

func (m *memRepo) Update(_ context.Context, id string, change func(*Server) error, evts ...eventbus.OutboxEvent) (*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.servers[id]
	if m.fail["Update"] != nil {
		return nil, m.fail["Update"]
	}
	if s == nil {
		return nil, fmt.Errorf("server %s: %w", id, apperrs.ErrNotFound)
	}
	next := stored(s)
	if err := change(next); err != nil {
		return nil, err
	}
	m.servers[id] = next
	m.wrote(evts)
	return stored(next), nil
}

func (m *memRepo) Delete(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail["Delete"] != nil {
		return m.fail["Delete"]
	}
	delete(m.servers, id)
	m.wrote(evts)
	return nil
}

func (m *memRepo) Get(_ context.Context, id string) (*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.servers[id] == nil {
		return nil, fmt.Errorf("server %s: %w", id, apperrs.ErrNotFound)
	}
	return stored(m.servers[id]), nil
}

func (m *memRepo) where(keep func(*Server) bool) []*Server {
	out := []*Server{}
	for _, id := range slices.Sorted(maps.Keys(m.servers)) {
		if keep(m.servers[id]) {
			out = append(out, stored(m.servers[id]))
		}
	}
	return out
}

func (m *memRepo) List(_ context.Context, workspaceID string) ([]*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.where(func(s *Server) bool { return s.WorkspaceID == workspaceID }), m.fail["List"]
}

// ListOfRun takes a run's id for its play's.
func (m *memRepo) ListOfRun(_ context.Context, trailID string) ([]*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.where(func(s *Server) bool { return s.Enabled && m.lists(trailID, s.ID) }), m.fail["ListOfRun"]
}

func (m *memRepo) ListOfPlay(_ context.Context, playID string) ([]*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.where(func(s *Server) bool { return m.lists(playID, s.ID) }), m.fail["ListOfPlay"]
}

func (m *memRepo) lists(playID, serverID string) bool {
	return slices.ContainsFunc(m.ticks[playID], func(t Tick) bool { return t.ServerID == serverID })
}

func (m *memRepo) Ticks(context.Context, string) ([]Tick, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Tick{}
	for _, play := range slices.Sorted(maps.Keys(m.ticks)) {
		out = append(out, m.ticks[play]...)
	}
	return out, m.fail["Ticks"]
}

func (m *memRepo) TicksOfPlay(_ context.Context, playID string) ([]Tick, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.ticks[playID]), m.fail["TicksOfPlay"]
}

func (m *memRepo) SetTicks(_ context.Context, playID string, ticks []Tick, evts ...eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ticks[playID] = ticks
	m.wrote(evts)
	return nil
}

func (m *memRepo) RecordCall(_ context.Context, _ string, c Call) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, c)
	return m.fail["RecordCall"]
}

func (m *memRepo) Calls(context.Context, string) ([]Call, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.calls), nil
}

// roleGate holds every action but those in lacks, and sees every play but those in hidden or, to change, readOnly.
type roleGate struct {
	lacks            map[permissions.Action]error
	hidden, readOnly string
}

func (g *roleGate) Require(_ context.Context, _ string, a permissions.Action) error {
	return g.lacks[a]
}
func (g *roleGate) RequireAnywhere(_ context.Context, a permissions.Action) error { return g.lacks[a] }
func (g *roleGate) PlaysWith(_ context.Context, _, _ string, a permissions.Action, playIDs []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range playIDs {
		out[id] = id != g.hidden && (a != permissions.PlaysWrite || id != g.readOnly)
	}
	return out
}

// onePlace is a workspace every play but p-elsewhere is in.
type onePlace struct{}

func (onePlace) WorkspaceOfPlay(_ context.Context, playID string) (string, error) {
	switch playID {
	case "p-gone":
		return "", fmt.Errorf("play %s: %w", playID, apperrs.ErrNotFound)
	case "p-elsewhere":
		return "w-2", nil
	}
	return "w-1", nil
}

// vault resolves references to what it holds, and counts the stale ones it is told of.
type vault struct {
	held  map[string]string
	stale []string
}

func (v *vault) Read(_ context.Context, stored string) (string, error) {
	if v.held[stored] == "" {
		return "", fmt.Errorf("no such item")
	}
	return v.held[stored], nil
}

func (v *vault) Value(ctx context.Context, stored string) (string, error) {
	if len(stored) < 5 || stored[:5] != "op://" {
		return stored, nil
	}
	return v.Read(ctx, stored)
}

func (v *vault) Refresh(_ context.Context, stale string) (string, bool) {
	v.stale = append(v.stale, stale)
	return "", false
}

// outside is the server at the other end: what it lists and answers, and what reached it.
type outside struct {
	mu      sync.Mutex
	offers  []Offer
	answer  Answer
	dialErr func(Target) error
	callErr error

	signIn    func(app SignIn) (PendingSignIn, error)
	refresh   func(Grant) (Grant, error)
	dialled   []Target
	called    []string
	refreshed int
	revoked   []string
}

func (o *outside) Dial(_ context.Context, t Target) (Session, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.dialled = append(o.dialled, t)
	if o.dialErr != nil {
		if err := o.dialErr(t); err != nil {
			return nil, err
		}
	}
	return o, nil
}
func (o *outside) Tools(context.Context) ([]Offer, error) { return o.offers, nil }
func (o *outside) Call(_ context.Context, tool string, args []byte) (Answer, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.called = append(o.called, tool+" "+string(args))
	return o.answer, o.callErr
}
func (o *outside) Close() {}
func (o *outside) SignIn(_ context.Context, _, _ string, app SignIn) (PendingSignIn, error) {
	return o.signIn(app)
}

func (o *outside) Refresh(_ context.Context, g Grant) (Grant, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.refreshed++
	return o.refresh(g)
}

func (o *outside) Revoke(_ context.Context, g Grant) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.revoked = append(o.revoked, g.Access)
}

var noon = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type fixture struct {
	*Service
	repo  *memRepo
	gate  *roleGate
	vault *vault
	far   *outside
	clock time.Time
}

// newFixture is a workspace w-1 with the servers given, and a server at the other end that offers find.
func newFixture(t *testing.T, servers ...*Server) *fixture {
	t.Helper()
	f := &fixture{
		repo: &memRepo{servers: map[string]*Server{}, ticks: map[string][]Tick{}, fail: map[string]error{}},
		gate: &roleGate{lacks: map[permissions.Action]error{}}, vault: &vault{held: map[string]string{}},
		far: &outside{offers: []Offer{offer("find", "Finds.")}}, clock: noon,
	}
	for _, s := range servers {
		f.repo.servers[s.ID] = s
	}
	f.Service = NewService(f.repo, f.gate, onePlace{}, f.vault, f.far, func(context.Context) (string, error) { return "https://nexul.example.com/", nil })
	f.now = func() time.Time { return f.clock }
	return f
}

// ready is a server of w-1 whose one tool, find, a person read and switched on, checked just now.
func ready(t *testing.T, id, name string, change ...func(*Server)) *Server {
	t.Helper()
	s := &Server{ID: id, WorkspaceID: "w-1", Name: name, URL: "https://" + name + ".example.com/mcp", Header: authorization, Enabled: true, CheckedAt: noon}
	s.merge([]Offer{offer("find", "Finds.")})
	require.NoError(t, s.choose(choices(s, true)))
	for _, c := range change {
		c(s)
	}
	return s
}

func signedIn(g Grant) func(*Server) {
	return func(s *Server) {
		s.SignIn, s.SignedInBy, s.SignedInAt = &SignIn{Issuer: g.Issuer, Grant: &g}, "u-alice", noon
	}
}

func as(t *testing.T, userID string) identity.OwnDevice {
	t.Helper()
	return identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: userID, Session: true}))
}
