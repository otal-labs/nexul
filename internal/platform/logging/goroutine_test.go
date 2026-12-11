package logging

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lockedBuffer is a log sink a goroutine writes while the test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestGo_APanicIsLoggedWithItsStackAndTheProcessLives(t *testing.T) {
	var logs lockedBuffer
	done := make(chan struct{})
	Go(slog.New(slog.NewJSONHandler(&logs, nil)), "relay", func() {
		defer close(done)
		panic("boom")
	})
	<-done
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), `"goroutine":"relay"`) }, time.Second, 5*time.Millisecond)
	assert.Contains(t, logs.String(), `"panic":"boom"`)
	assert.Contains(t, logs.String(), "goroutine_test.go")
}

func TestRecover_GuardsAWaitGroupsFunction(t *testing.T) {
	var logs lockedBuffer
	var wg sync.WaitGroup
	wg.Go(func() {
		defer Recover(slog.New(slog.NewJSONHandler(&logs, nil)), "fetch")
		var items []int
		_ = items[len(items)]
	})
	wg.Wait()
	assert.Contains(t, logs.String(), "index out of range")
}

func TestLoop_RunsAgainAfterAPanicWithAGrowingPauseAndStopsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs lockedBuffer
		var runs atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		Loop(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), "sweep", func(ctx context.Context) {
			if runs.Add(1) < 3 {
				panic("bad row")
			}
			<-ctx.Done()
		})
		synctest.Wait()
		assert.Equal(t, int32(1), runs.Load())
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Equal(t, int32(2), runs.Load())
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Equal(t, int32(2), runs.Load(), "the second pause is twice the first")
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Equal(t, int32(3), runs.Load())
		assert.Equal(t, 2, strings.Count(logs.String(), `"goroutine":"sweep"`))
		cancel()
		synctest.Wait()
	})
}

func TestLoop_EndsWhenItsFunctionReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		Loop(t.Context(), slog.New(slog.DiscardHandler), "once", func(context.Context) { runs.Add(1) })
		synctest.Wait()
		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, int32(1), runs.Load())
	})
}
