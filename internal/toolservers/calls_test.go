package toolservers

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// oneServer is a repo of one server that every run and every person reaches.
type oneServer struct {
	Repo
	srv *Server
}

func (o *oneServer) copied() *Server {
	s := *o.srv
	return &s
}
func (o *oneServer) Get(context.Context, string) (*Server, error) { return o.copied(), nil }
func (o *oneServer) ListOfRun(context.Context, string) ([]*Server, error) {
	return []*Server{o.copied()}, nil
}
func (o *oneServer) RecordCall(context.Context, string, Call) error { return nil }
func (o *oneServer) Update(_ context.Context, _ string, change func(*Server) error, _ ...eventbus.OutboxEvent) (*Server, error) {
	if err := change(o.srv); err != nil {
		return nil, err
	}
	return o.copied(), nil
}

type openGate struct{ Gate }

func (openGate) Require(context.Context, string, permissions.Action) error { return nil }

// unlisted is a server whose list cannot be read while broken.
type unlisted struct {
	Dialer
	broken       bool
	lists, calls int
	onList       func()
}

func (u *unlisted) Dial(context.Context, Target) (Session, error) { return u, nil }
func (u *unlisted) Close()                                        {}
func (u *unlisted) Call(context.Context, string, []byte) (Answer, error) {
	u.calls++
	return Answer{Text: "ok"}, nil
}

func (u *unlisted) Tools(context.Context) ([]Offer, error) {
	u.lists++
	if u.onList != nil {
		u.onList()
	}
	if u.broken {
		return nil, &Failure{Why: "answered with HTTP 500"}
	}
	return []Offer{offer("find", "Finds.")}, nil
}

func TestCallTool_AListThatCannotBeReadGivesNoMoreTimeAndIsLeftAlone(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	srv := &Server{ID: "s-1", Name: "sentry", Enabled: true, CheckedAt: now.Add(-time.Hour)}
	srv.merge([]Offer{offer("find", "Finds.")})
	require.NoError(t, srv.choose(choices(srv, true)))
	there := &unlisted{broken: true}
	s := NewService(&oneServer{srv: srv}, openGate{}, nil, nil, there, nil)
	s.now = func() time.Time { return now }
	call := func() error {
		_, _, err := s.CallTool(t.Context(), "tr-1", "outside_sentry_find", nil)
		return err
	}

	v, err := s.Check(identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})), "s-1")
	require.NoError(t, err)
	assert.Equal(t, "answered with HTTP 500", v.LastError)
	assert.Equal(t, now.Add(-time.Hour), srv.CheckedAt, "a failed check is no look")

	require.ErrorContains(t, call(), "HTTP 500")
	for range 5 {
		require.ErrorContains(t, call(), "asked again within a minute")
	}
	assert.Equal(t, 2, there.lists, "the check and one call")
	assert.Zero(t, there.calls)

	key := "new-key-0123"
	_, err = s.Update(identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})), "s-1", Patch{Key: &key})
	require.NoError(t, err)
	require.ErrorContains(t, call(), "HTTP 500", "a new key is tried at once")
	assert.Equal(t, 3, there.lists)

	now = now.Add(2 * time.Minute)
	gone, cancel := context.WithCancel(t.Context())
	there.onList = cancel
	_, _, err = s.CallTool(gone, "tr-1", "outside_sentry_find", nil)
	require.Error(t, err)
	there.onList, there.broken = nil, false
	require.NoError(t, call())
	require.NoError(t, call())
	assert.Equal(t, 5, there.lists, "a caller that went away holds nobody up, and a list just read is good for the next call")
	assert.Equal(t, 2, there.calls)
}

// Its key lost with the auth secret it was sealed with, a server that needs none for some tools would answer all the same.
func TestCallTool_AServerWhoseKeyIsLostIsNotCalled(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	srv := &Server{ID: "s-1", Name: "sentry", Enabled: true, CheckedAt: now, Lost: true}
	srv.merge([]Offer{offer("find", "Finds.")})
	require.NoError(t, srv.choose(choices(srv, true)))
	there := &unlisted{}
	s := NewService(&oneServer{srv: srv}, openGate{}, nil, nil, there, nil)
	s.now = func() time.Time { return now }

	_, _, err := s.CallTool(t.Context(), "tr-1", "outside_sentry_find", nil)
	require.ErrorContains(t, err, "remove it and add it again")
	assert.Zero(t, there.calls)
}

func TestListed_OnlyToolsNamedWithTheKeyIsNoList(t *testing.T) {
	srv := &Server{ID: "s-1", Name: "sentry", Key: "find"}
	_, err := NewService(&oneServer{srv: srv}, openGate{}, nil, nil, &unlisted{}, nil).offers(t.Context(), srv)
	require.ErrorContains(t, err, "lists no tools", "or it would drop every choice a person made")
}

func TestSlot_IsBoundedForAServerAWorkspaceAndTheInstance(t *testing.T) {
	s := NewService(nil, nil, nil, nil, nil, nil)
	at := func(workspace, server int) *Server {
		return &Server{ID: fmt.Sprintf("s-%d-%d", workspace, server), WorkspaceID: fmt.Sprintf("w-%d", workspace)}
	}
	var releases []func()
	take := func(srv *Server, n int) {
		t.Helper()
		for range n {
			release, ok := s.slot(srv)
			require.True(t, ok)
			releases = append(releases, release)
		}
	}
	refused := func(srv *Server, why string) {
		t.Helper()
		_, ok := s.slot(srv)
		assert.False(t, ok, why)
	}
	take(at(1, 1), maxAtOnce)
	refused(at(1, 1), "one server")
	take(at(1, 2), maxPerWorkspace-maxAtOnce)
	refused(at(1, 3), "one workspace")
	take(at(2, 1), maxAtOnce)
	take(at(2, 2), maxAtOnce)
	refused(at(3, 1), "the instance")
	for _, release := range releases {
		release()
	}
	assert.Empty(t, s.busy)
	take(at(3, 1), 1)
}

func TestCheck_OnABusyInstanceIsRefusedNotTheServersFault(t *testing.T) {
	srv := &Server{ID: "s-1", WorkspaceID: "w-1", Name: "sentry"}
	s := NewService(&oneServer{srv: srv}, openGate{}, nil, nil, &unlisted{}, nil)
	for range maxAtOnce {
		_, ok := s.slot(srv)
		require.True(t, ok)
	}
	_, err := s.Check(identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})), "s-1")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Empty(t, srv.LastError)
}

func TestMayHaveRun_TellsAnAgentNotToRepeatACallThatWrites(t *testing.T) {
	assert.ErrorContains(t, mayHaveRun(&Failure{Why: "did not answer in time"}), "may already have run")
	assert.ErrorContains(t, mayHaveRun(&Failure{Why: "answered with too much", TooMuch: true}), "ask for less")
	assert.Equal(t, "refused the key", mayHaveRun(&Failure{Why: "refused the key", Unauthorized: true}).Error(), "that one never ran")
}
