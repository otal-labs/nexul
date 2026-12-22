package toolservers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	s := NewService(&oneServer{srv: srv}, openGate{}, nil, nil, there)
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

func TestListed_OnlyToolsNamedWithTheKeyIsNoList(t *testing.T) {
	srv := &Server{ID: "s-1", Name: "sentry", Key: "find"}
	_, err := NewService(&oneServer{srv: srv}, openGate{}, nil, nil, &unlisted{}).offers(t.Context(), srv)
	require.ErrorContains(t, err, "lists no tools", "or it would drop every choice a person made")
}

func TestSlot_IsBoundedForOneServerAndForAll(t *testing.T) {
	s := NewService(nil, nil, nil, nil, nil)
	var last func()
	for i := range maxInAll {
		release, ok := s.slot(string(rune('a' + i/maxAtOnce)))
		require.True(t, ok, i)
		last = release
	}
	_, ok := s.slot("z")
	assert.False(t, ok)
	last()
	_, ok = s.slot("a")
	assert.False(t, ok, "its own are all taken")
	_, ok = s.slot("z")
	assert.True(t, ok)
}
