package runner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// busyRunnerRepo is a database that is busy as a runner is marked gone, until its next connection has been reported.
type busyRunnerRepo struct {
	*fakeRunnerRepo
	once  sync.Once
	after func()
}

func (r *busyRunnerRepo) SetConnected(ctx context.Context, id string, connected bool) error {
	if !connected {
		r.once.Do(r.after)
	}
	return r.fakeRunnerRepo.SetConnected(ctx, id, connected)
}

func TestHandler_ARunnerBackBeforeItsEndIsStored_StaysShownConnected(t *testing.T) {
	t.Parallel()
	repo, bus := &busyRunnerRepo{fakeRunnerRepo: newFakeRunnerRepo()}, newFakeBus()
	credential := repo.personal("r-alice", "u-alice", "c-laptop")
	h := newTestHandler(bus, repo, func(c *HandlerConfig) {
		c.ReconnectGrace, c.WriteTimeout, c.HeartbeatInterval = time.Hour, time.Minute, time.Minute
	})
	srv := serveRunners(t, streamMux(h))
	reported := func(n int) func() bool {
		return func() bool { return len(bus.topicEvents(TopicPersonalChanged)) >= n }
	}
	stored := make(chan struct{})
	repo.after = func() {
		defer close(stored)
		again, _, err := dialRunner(t.Context(), srv, credential, "/ws/runner")
		if assert.NoError(t, err) {
			closeBeforeCleanup(t, again, repo.fakeRunnerRepo)
			eventually(t, 20*time.Second, reported(2))
		}
	}
	conn, _, err := dialRunner(t.Context(), srv, credential, "/ws/runner")
	require.NoError(t, err)
	eventually(t, 20*time.Second, reported(1))
	require.NoError(t, conn.CloseNow())
	<-stored

	eventually(t, 20*time.Second, func() bool {
		r, err := repo.GetByID(t.Context(), "r-alice")
		return err == nil && r.Connected
	})
	assert.Never(t, reported(3), 100*time.Millisecond, 5*time.Millisecond, "reconnecting, and gone once the grace is over, although it is there")
	assert.False(t, h.Reconnecting("r-alice"))
}
