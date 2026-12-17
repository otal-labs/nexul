package wake_test

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/wake"
)

func TestBroadcast_Next_AfterANotifyWaitsForTheNextOne(t *testing.T) {
	var b wake.Broadcast
	b.Notify()

	ch := b.Next()
	select {
	case <-ch:
		t.Fatal("a notify before Next must not wake it")
	default:
	}

	b.Notify()
	<-ch
}

func TestBroadcast_ConcurrentWaitersAllWake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b wake.Broadcast
		var woken sync.WaitGroup
		var n int
		var mu sync.Mutex
		for range 5 {
			ch := b.Next()
			woken.Go(func() {
				<-ch
				mu.Lock()
				n++
				mu.Unlock()
			})
		}
		synctest.Wait()
		b.Notify()
		woken.Wait()
		assert.Equal(t, 5, n)
	})
}

func TestSleep_ANegativeWaitEndsOnlyOnACommitOrTheContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b wake.Broadcast
		ctx, cancel := context.WithCancel(t.Context())
		woke := make(chan bool, 2)
		go func() { woke <- wake.Sleep(ctx, -1, b.Next()) }()
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		require.Empty(t, woke, "no clock ends it")

		b.Notify()
		assert.True(t, <-woke)

		go func() { woke <- wake.Sleep(ctx, time.Minute, b.Next()) }()
		time.Sleep(time.Minute)
		assert.True(t, <-woke, "a wait ends when it passes")

		go func() { woke <- wake.Sleep(ctx, -1, b.Next()) }()
		cancel()
		assert.False(t, <-woke, "a cancelled context reports false")
	})
}
