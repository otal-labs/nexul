package githosts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

var errStore = errors.New("disk full")

// memRepo keeps hosts in memory; a method named in fail answers that error and writes nothing.
type memRepo struct {
	hosts  map[string]*Host
	events []HostChangedEvent
	fail   map[string]error
}

func (m *memRepo) wrote(evts []eventbus.OutboxEvent) {
	for _, e := range evts {
		m.events = append(m.events, e.Payload.(HostChangedEvent))
	}
}

func (m *memRepo) Create(_ context.Context, h *Host, evts ...eventbus.OutboxEvent) error {
	if m.fail["Create"] != nil {
		return m.fail["Create"]
	}
	row := *h
	m.hosts[h.ID] = &row
	m.wrote(evts)
	return nil
}

func (m *memRepo) Update(_ context.Context, id string, change func(*Host), evts ...eventbus.OutboxEvent) (*Host, error) {
	if m.fail["Update"] != nil {
		return nil, m.fail["Update"]
	}
	change(m.hosts[id])
	m.wrote(evts)
	row := *m.hosts[id]
	return &row, nil
}

func (m *memRepo) Delete(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	delete(m.hosts, id)
	m.wrote(evts)
	return nil
}

func (m *memRepo) Get(_ context.Context, id string) (*Host, error) {
	if m.hosts[id] == nil {
		return nil, fmt.Errorf("git host %s: %w", id, apperrs.ErrNotFound)
	}
	row := *m.hosts[id]
	return &row, nil
}

func (m *memRepo) GetByKey(_ context.Context, workspaceID, key string) (*Host, error) {
	for _, h := range m.hosts {
		if h.WorkspaceID == workspaceID && h.Key == key {
			return h, nil
		}
	}
	if m.fail["GetByKey"] != nil {
		return nil, m.fail["GetByKey"]
	}
	return nil, apperrs.ErrNotFound
}

func (m *memRepo) List(_ context.Context, workspaceID string) ([]*Host, error) {
	out := []*Host{}
	for _, h := range m.hosts {
		if h.WorkspaceID == workspaceID {
			row := *h
			out = append(out, &row)
		}
	}
	return out, m.fail["List"]
}

func (m *memRepo) RepoCounts(context.Context, string) (map[string]int, error) {
	return map[string]int{"git.example.com": 3}, m.fail["RepoCounts"]
}

// lacking holds every action but the ones in it.
type lacking map[permissions.Action]error

func (g lacking) Require(_ context.Context, _ string, a permissions.Action) error { return g[a] }

// prober answers as a Forgejo, and keeps the hosts it was asked with.
type prober struct {
	err   error
	asked []Host
}

func (p *prober) Probe(_ context.Context, h Host) (Identity, error) {
	p.asked = append(p.asked, h)
	return Identity{Kind: KindForgejo, Version: "15.0.1", Account: "bot"}, p.err
}

const (
	token      = "githosts-test-token-0123"
	cloneToken = "githosts-test-clone-4567"
)

func newService(t *testing.T) (*Service, *memRepo, lacking, *prober) {
	t.Helper()
	repo := &memRepo{fail: map[string]error{}, hosts: map[string]*Host{
		"h-1": {ID: "h-1", WorkspaceID: "w-1", Key: "git.example.com", Address: "https://git.example.com", Kind: KindGitea, Token: token, CloneToken: cloneToken, ConnectedBy: "u-alice"},
		"h-2": {ID: "h-2", WorkspaceID: "w-2", Key: "git.example.org", Address: "https://git.example.org", Token: "other"},
	}}
	gate, there := lacking{}, &prober{}
	return NewService(repo, gate, there), repo, gate, there
}

var bob = identity.Actor{ID: "u-bob", Session: true}

func own(t *testing.T) identity.OwnDevice {
	t.Helper()
	return identitytest.OwnDevice(identity.WithActor(t.Context(), bob))
}

func TestService_RefusesWhoMayNotAndCallsNoHost(t *testing.T) {
	t.Parallel()
	next := "new"
	for name, use := range map[string]func(*Service) error{
		"connect": func(s *Service) error {
			_, err := s.Connect(own(t), "w-1", Input{Address: "https://git.example.net", Token: token})
			return err
		},
		"update":     func(s *Service) error { _, err := s.Update(own(t), "h-1", Patch{Token: &next}); return err },
		"check":      func(s *Service) error { _, err := s.Check(own(t), "h-1"); return err },
		"disconnect": func(s *Service) error { return s.Disconnect(own(t), "h-1") },
	} {
		for _, refused := range []error{apperrs.ErrForbidden, apperrs.ErrNotFound} {
			s, repo, gate, there := newService(t)
			gate[permissions.GitHostsWrite] = refused
			require.ErrorIs(t, use(s), refused, name)
			assert.Empty(t, there.asked, name)
			assert.Empty(t, repo.events, name)
			assert.Equal(t, token, repo.hosts["h-1"].Token, name)
		}
		s, _, _, _ := newService(t)
		s.gate = nil
		require.ErrorIs(t, use(s), apperrs.ErrForbidden, "%s with no gate wired", name)
	}
	s, _, _, _ := newService(t)
	require.ErrorIs(t, s.Disconnect(own(t), "h-gone"), apperrs.ErrNotFound)
}

func TestList_OnlyWhoMayChangeAHostReadsItsAccount(t *testing.T) {
	t.Parallel()
	s, repo, gate, _ := newService(t)
	hosts, err := s.List(t.Context(), "w-1")
	require.NoError(t, err)
	require.Len(t, hosts, 1, "another workspace's stays out")
	require.NotNil(t, hosts[0].Access)
	assert.Equal(t, 3, hosts[0].Access.Repositories)
	assert.True(t, hosts[0].Access.HasCloneToken)
	assert.False(t, hosts[0].Access.HasCACert)
	told, err := json.Marshal(hosts)
	require.NoError(t, err)
	assert.NotContains(t, string(told), token)
	assert.NotContains(t, string(told), cloneToken)

	gate[permissions.GitHostsWrite] = apperrs.ErrForbidden
	hosts, err = s.List(t.Context(), "w-1")
	require.NoError(t, err)
	assert.Nil(t, hosts[0].Access)
	gate[permissions.GitHostsWrite] = errStore
	_, err = s.List(t.Context(), "w-1")
	require.ErrorIs(t, err, errStore, "a check that failed is no refusal")
	gate[permissions.Member] = apperrs.ErrNotFound
	_, err = s.List(t.Context(), "w-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	clear(gate)
	for _, read := range []string{"List", "RepoCounts"} {
		repo.fail = map[string]error{read: errStore}
		_, err = s.List(t.Context(), "w-1")
		require.ErrorIs(t, err, errStore, read)
	}
}

func TestConnect_RefusesBeforeAnyTokenLeaves(t *testing.T) {
	t.Parallel()
	good := Input{Address: "https://git.example.net", Token: token}
	for name, tc := range map[string]struct {
		change func(*Input)
		fail   string
		want   error
	}{
		"no token":                 {func(in *Input) { in.Token = " " }, "", apperrs.ErrInvalid},
		"a token of two lines":     {func(in *Input) { in.Token = "a\nb" }, "", apperrs.ErrInvalid},
		"a token of two words":     {func(in *Input) { in.CloneToken = "a b" }, "", apperrs.ErrInvalid},
		"a token past the limit":   {func(in *Input) { in.Token = strings.Repeat("x", maxCredential+1) }, "", apperrs.ErrInvalid},
		"a certificate too long":   {func(in *Input) { in.CACert = strings.Repeat("x", maxCert+1) }, "", apperrs.ErrInvalid},
		"an address with a login":  {func(in *Input) { in.Address = "https://bot:pass@git.example.net" }, "", apperrs.ErrInvalid},
		"a host connected here":    {func(in *Input) { in.Address = "https://git.example.com" }, "", apperrs.ErrConflict},
		"a row that can't be read": {func(*Input) {}, "GetByKey", errStore},
	} {
		s, repo, _, there := newService(t)
		if tc.fail != "" {
			repo.fail[tc.fail] = errStore
		}
		in := good
		tc.change(&in)
		_, err := s.Connect(own(t), "w-1", in)
		require.ErrorIs(t, err, tc.want, name)
		assert.Empty(t, there.asked, name)
		assert.Len(t, repo.hosts, 2, name)
	}

	s, repo, _, there := newService(t)
	there.err = apperrs.ErrUnauthorized
	_, err := s.Connect(own(t), "w-1", good)
	require.ErrorIs(t, err, apperrs.ErrUnauthorized, "a token the host does not take")
	there.err, repo.fail["Create"] = nil, apperrs.ErrConflict
	_, err = s.Connect(own(t), "w-1", good)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Len(t, repo.hosts, 2)
	assert.Empty(t, repo.events)
}

func TestConnect_KeepsWhatTheHostSaysOfItselfAndMasksItsTokens(t *testing.T) {
	t.Parallel()
	s, repo, _, _ := newService(t)
	const fresh = "githosts-connect-token-89"
	h, err := s.Connect(own(t), "w-1", Input{Address: "https://git.example.org/", Token: " " + fresh + " "})
	require.NoError(t, err, "another workspace's connection does not hold the address")
	saved := repo.hosts[h.ID]
	assert.Equal(t, KindForgejo, saved.Kind)
	assert.Equal(t, "bot", saved.Account)
	assert.Equal(t, fresh, saved.Token)
	assert.Equal(t, fresh, saved.BuildToken(), "builds clone with it while there is no other")
	assert.Equal(t, "u-bob", saved.ConnectedBy)
	assert.Equal(t, "git.example.org", saved.Key)
	assert.Equal(t, "15.0.1", h.Access.Version)
	assert.Equal(t, []HostChangedEvent{{ID: h.ID, WorkspaceID: "w-1", Host: "git.example.org"}}, repo.events)
	masked, _ := redact.Secrets("cloned with " + fresh)
	assert.NotContains(t, masked, fresh)
}

func TestUpdate_ATokenTheHostRefusesLeavesTheOldOne(t *testing.T) {
	t.Parallel()
	s, repo, _, there := newService(t)
	next, none := "githosts-next-token-0123", ""
	there.err = apperrs.ErrUnauthorized
	_, err := s.Update(own(t), "h-1", Patch{Token: &next})
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	require.Len(t, there.asked, 1)
	assert.Equal(t, next, there.asked[0].Token)
	there.err = nil
	_, err = s.Update(own(t), "h-1", Patch{Token: &none})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "the main token is replaced, never cleared")
	repo.fail["Update"] = errStore
	_, err = s.Update(own(t), "h-1", Patch{Token: &next})
	require.ErrorIs(t, err, errStore)
	assert.Equal(t, token, repo.hosts["h-1"].Token)
	assert.Equal(t, "u-alice", repo.hosts["h-1"].ConnectedBy)
	repo.fail = map[string]error{}

	h, err := s.Update(own(t), "h-1", Patch{CloneToken: &none})
	require.NoError(t, err)
	assert.False(t, h.Access.HasCloneToken)
	assert.Equal(t, token, repo.hosts["h-1"].Token, "a field left out keeps its value")
	assert.Equal(t, token, repo.hosts["h-1"].BuildToken())
	assert.Equal(t, "u-bob", repo.hosts["h-1"].ConnectedBy)
	assert.Equal(t, KindForgejo, repo.hosts["h-1"].Kind)
}

func TestCheck_AnswersWhatIsWrongNowAndWritesNothing(t *testing.T) {
	t.Parallel()
	s, repo, _, there := newService(t)
	h, err := s.Check(own(t), "h-1")
	require.NoError(t, err)
	assert.Equal(t, "bot", h.Access.Account)
	there.err = apperrs.ErrRetryable
	_, err = s.Check(own(t), "h-1")
	require.ErrorIs(t, err, apperrs.ErrRetryable)
	assert.Empty(t, repo.events)
	assert.Equal(t, KindGitea, repo.hosts["h-1"].Kind)
}

func TestHandler_AWriteIsAPersonsOnTheirOwnDeviceAlone(t *testing.T) {
	t.Parallel()
	writes := []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, "/api/workspaces/w-1/git-hosts", `{"address":"https://git.example.net","token":"` + token + `"}`, http.StatusCreated},
		{http.MethodPatch, "/api/git-hosts/h-1", `{"clone_token":""}`, http.StatusOK},
		{http.MethodPost, "/api/git-hosts/h-1/check", "", http.StatusOK},
		{http.MethodDelete, "/api/git-hosts/h-1", "", http.StatusNoContent},
	}
	s, repo, _, there := newService(t)
	send := func(who identity.Actor, method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		NewHandler(s).Routes().ServeHTTP(w, httptest.NewRequestWithContext(identity.WithActor(t.Context(), who), method, path, strings.NewReader(body)))
		return w
	}
	for name, who := range map[string]identity.Actor{
		"a personal token": {ID: "u-bob"}, "an agent's sign-in": {ID: "u-bob", Session: true, Grant: "g-1"}, "a call over MCP": {ID: "u-bob", Session: true, MCP: true},
		"viewing as someone": {ID: "u-bob", Session: true, Viewer: &identity.ViewerRef{}},
	} {
		for _, req := range writes {
			assert.Equal(t, http.StatusForbidden, send(who, req.method, req.path, req.body).Code, "%s: %s %s", name, req.method, req.path)
		}
	}
	assert.Empty(t, there.asked)
	assert.Empty(t, repo.events)

	assert.Equal(t, http.StatusOK, send(identity.Actor{ID: "u-bob"}, http.MethodGet, "/api/workspaces/w-1/git-hosts", "").Code, "a token may read")
	for _, req := range writes {
		if req.body != "" {
			assert.Equal(t, http.StatusBadRequest, send(bob, req.method, req.path, `{"`).Code, "%s %s with half a body", req.method, req.path)
		}
		w := send(bob, req.method, req.path, req.body)
		assert.Equal(t, req.status, w.Code, "%s %s", req.method, req.path)
		assert.NotContains(t, w.Body.String(), token)
	}
	assert.NotContains(t, repo.hosts, "h-1")
	assert.True(t, repo.events[len(repo.events)-1].Removed)
}
