package dns

import (
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrial_TheLoopWaitsOnTheDeadlineAndTheCommitNeverOnATick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewService(Config{Repo: newFakeRepo()})
		var passes atomic.Int32
		commit := make(chan struct{})
		go s.RunTrialLoop(t.Context(), func() <-chan struct{} { passes.Add(1); return commit }, slog.New(slog.DiscardHandler))
		time.Sleep(trialIdle - time.Nanosecond)
		synctest.Wait()
		require.Equal(t, int32(1), passes.Load(), "with nothing due the loop sleeps; it does not poll")
		commit <- struct{}{}
		synctest.Wait()
		assert.Equal(t, int32(2), passes.Load(), "a commit wakes it")
	})
}
