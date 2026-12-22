package runner

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Many pieces of work write to a runner's one connection. When the time of one is up, or a browser's request ends, its frame
// still goes out and the connection stays the others'.
func TestRunnerConnection_OneCallersEndIsNotTheConnections(t *testing.T) {
	over, end := context.WithCancel(context.Background())
	end()
	c, peer := openConn(t, "prod")
	h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
	client := newTestClient("ws://server/ws/runner", &fakeExecutor{})
	for name, tt := range map[string]struct {
		send func(ctx context.Context)
		read *websocket.Conn
	}{
		"the server's": {send: func(ctx context.Context) { assert.NoError(t, h.sendFrame(ctx, c, Frame{Type: FrameHeartbeat})) }, read: peer},
		"the runner's": {send: func(ctx context.Context) {
			assert.NoError(t, client.writeFrame(ctx, peer, Frame{Type: FrameHeartbeat}))
		}, read: c.ws},
	} {
		t.Run(name, func(t *testing.T) {
			go func() {
				for range 50 {
					tt.send(over)
				}
			}()
			for range 50 {
				require.Equal(t, FrameHeartbeat, readFrame(t, tt.read, 5*time.Second).Type)
			}
		})
	}
}
