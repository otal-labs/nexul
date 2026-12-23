package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestShellExecutor_StopLeft_TouchesOnlyWhatNexulStartedBeforeTheMove: everything else that has the stack's name is named and
// goes on running, and nothing is ever removed.
func TestShellExecutor_StopLeft_TouchesOnlyWhatNexulStartedBeforeTheMove(t *testing.T) {
	old, young := time.Now().Add(-48*time.Hour).Format("2006-01-02 15:04:05 -0700 MST"), time.Now().Add(-time.Hour).Format("2006-01-02 15:04:05 -0700 MST")
	const ours = "/srv/nexul/stacks/shop/repo/deploy"
	tests := map[string]struct {
		ps, ran []string
		said    string
	}{
		"nothing of the name runs": {ps: []string{"1|other-web-1|" + old + "||other|web|False|/srv/nexul/stacks/other/repo", "2|shop-api|" + old + "|shop-api||||"}},
		"a compose stack": {
			ps:   []string{"1|shop-web-1|" + old + "||shop|web|False|" + ours, "2|shop-web-2|" + old + "||shop|web|False|" + ours, "3|shop-db-1|" + old + "||shop|db|False|" + ours},
			ran:  []string{"docker compose -p shop stop web db"},
			said: "stopped shop-web-1, shop-web-2, shop-db-1; nothing was removed",
		},
		"a single container, with what a swap left": {
			ps:   []string{"1|shop|" + old + "|shop||||", "2|shop-old|" + old + "|shop||||"},
			ran:  []string{"docker stop 1 2"},
			said: "stopped shop, shop-old; nothing was removed",
		},
		"what somebody else started under the name": {
			ps: []string{
				"1|shop|" + old + "|||||", "2|shop-web-1|" + old + "||shop|web|False|/home/alice/shop", "3|shop-web-2|" + old + "||shop|web|False|" + ours,
				"4|shop-run-1|" + old + "||shop|tool|True|" + ours, "5|shop-db-1|" + old + "||shop|db|False|" + ours,
			},
			ran:  []string{"docker compose -p shop stop db"},
			said: "stopped shop-db-1; nothing was removed; left running, since Nexul did not start them for this stack before it moved: shop, shop-web-1, shop-run-1, shop-web-2",
		},
		"made after the move, or no one can say when": {
			ps:   []string{"1|shop|" + young + "|shop||||", "2|shop-old|soon|shop||||"},
			said: "left running, since Nexul did not start them for this stack before it moved: shop, shop-old",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var ran []string
			e := newTestExecutor(func(_ context.Context, _ string, logf func(string), name string, args ...string) error {
				line := name + " " + strings.Join(args, " ")
				if strings.HasPrefix(line, "docker ps") {
					logf(strings.Join(tc.ps, "\n"))
					return nil
				}
				ran = append(ran, line)
				return nil
			})
			said, err := e.StopLeft(t.Context(), "shop", 24*time.Hour)
			require.NoError(t, err)
			assert.Equal(t, tc.ran, ran)
			assert.Equal(t, tc.said, said)
		})
	}
}

// TestHandler_StopLeft_StopsNothingOnTheDockerTheStackRunsOn: two machine names can be one Docker, where the containers of that
// name are the new ones; a runner that can't say which Docker it uses is taken for that one.
func TestHandler_StopLeft_StopsNothingOnTheDockerTheStackRunsOn(t *testing.T) {
	exec := &fakeExecutor{dockerID: "one"}
	h := connectLogsRunner(t, exec)
	h.connOnMachine("m1").version = "v9.0.0"

	said, err := h.StopLeft(t.Context(), "m1", "m1", "shop", time.Hour)
	require.NoError(t, err)
	assert.Equal(t, "nothing was stopped, since it is the same Docker as m1", said)

	left, err := h.askStackStop(t.Context(), "m1", Frame{StackSlug: "shop", DockerID: "two", OlderThanSeconds: 60})
	require.NoError(t, err)
	assert.Equal(t, "stopped shop-web-1", left.Log)
	exec.mu.Lock()
	assert.Equal(t, []string{"stop shop 1m0s"}, exec.sleeps)
	exec.dockerID = ""
	exec.mu.Unlock()
	_, err = h.StopLeft(t.Context(), "m1", "m1", "shop", time.Hour)
	require.ErrorIs(t, err, apperrs.ErrConflict)

	h.connOnMachine("m1").version = lastWithoutStackStop
	_, err = h.StopLeft(t.Context(), "m1", "m1", "shop", time.Hour)
	require.ErrorIs(t, err, apperrs.ErrConflict)
}
