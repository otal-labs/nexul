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
	const notOurs = "left running, since Nexul did not start them for this stack before it moved: "
	tests := map[string]struct {
		ps, ran []string
		said    string
	}{
		"nothing of the name runs": {ps: []string{"1|other-web-1|" + old + "||other|web|False||/srv/nexul/stacks/other/repo", "2|shop-api|" + old + "|shop-api|||||"}},
		"a compose stack": {
			ps:   []string{"1|shop-web-1|" + old + "||shop|web|False||" + ours, "2|shop-web-2|" + old + "||shop|web|False||" + ours, "3|shop-db-1|" + old + "||shop|db|False||" + ours},
			ran:  []string{"docker compose -p shop stop web db"},
			said: "stopped shop-web-1, shop-web-2, shop-db-1; nothing was removed",
		},
		"a single container, with what a swap left": {
			ps:   []string{"1|shop|" + old + "|shop|||||", "2|shop-old|" + old + "|shop|||||"},
			ran:  []string{"docker stop 1 2"},
			said: "stopped shop, shop-old; nothing was removed",
		},
		"what somebody else started under the name": {
			ps: []string{
				"1|shop|" + old + "||||||", "2|shop-web-1|" + old + "||shop|web|False||/home/alice/shop", "3|shop-web-2|" + old + "||shop|web|False||" + ours,
				"4|shop-run-1|" + old + "||shop|tool|True||" + ours, "5|shop-db-1|" + old + "||shop|db|False||" + ours,
			},
			ran:  []string{"docker compose -p shop stop db"},
			said: "stopped shop-db-1; nothing was removed; " + notOurs + "shop, shop-web-1, shop-run-1, shop-web-2",
		},
		"a service template, and a single container of an image built for the stack": {
			ps:   []string{"1|shop-db-1|" + old + "||shop|db|False||/srv/nexul/stacks/shop/template", "2|shop|" + old + "|shop||||stack-1|"},
			ran:  []string{"docker compose -p shop stop db", "docker stop 2"},
			said: "stopped shop-db-1, shop; nothing was removed",
		},
		"a project run by hand from a folder like it": {
			ps: []string{
				"1|shop-web-1|" + old + "||shop|web|False||/opt/stacks/shop", "2|shop-a-1|" + old + "||shop|a|False||/opt/stacks/shop/repo", "3|shop-b-1|" + old + "||shop|b|False||/srv/nexul-old/stacks/shop/repo",
				"4|shop-c-1|" + old + "||shop|c|False||/backup/srv/nexul/stacks/shop/repo", "5|shop-d-1|" + old + "||shop|d|False||/srv/nexul/stacks/shop", "6|shop-e-1|" + old + "||shop|e|False||/srv/nexul/stacks/shop/repo-old",
				"7|shop-f-1|" + old + "||shop|f|False||/srv/nexul/stacks/shop/repo/../../../../../home/alice", "8|shop-g-1|" + old + "||shop|g|False||", "9|shop-h-1|" + old + "||shop|h|False||/srv/nexul/stacks/shop/template/more",
			},
			said: notOurs + "shop-web-1, shop-a-1, shop-b-1, shop-c-1, shop-d-1, shop-e-1, shop-f-1, shop-g-1, shop-h-1",
		},
		"the label alone, or on an image built for another stack": {
			ps:   []string{"1|alices-test|" + old + "|shop|||||", "2|shop|" + old + "|shop||||stack-2|"},
			said: notOurs + "alices-test, shop",
		},
		"made after the move, or no one can say when": {
			ps:   []string{"1|shop|" + young + "|shop|||||", "2|shop-old|soon|shop|||||"},
			said: notOurs + "shop, shop-old",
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
			f := Frame{StackSlug: "shop", StackID: "stack-1", StackRoot: "/srv/nexul", OlderThanSeconds: 24 * 60 * 60}
			said, err := e.StopLeft(t.Context(), f)
			require.NoError(t, err)
			assert.Equal(t, tc.ran, ran)
			assert.Equal(t, tc.said, said)

			ran, f.StackRoot = nil, ""
			_, err = e.StopLeft(t.Context(), f)
			require.ErrorContains(t, err, "the folder this machine keeps its stacks in is not known")
			assert.Empty(t, ran)
		})
	}
}

// TestHandler_StopLeft_StopsNothingOnTheDockerTheStackRunsOn: two machine names can be one Docker, where the containers of that
// name are the new ones; a runner that can't say which Docker it uses is taken for that one.
func TestHandler_StopLeft_StopsNothingOnTheDockerTheStackRunsOn(t *testing.T) {
	exec := &fakeExecutor{dockerID: "one"}
	h := connectLogsRunner(t, exec)
	h.connOnMachine("m1").version = "v9.0.0"
	// The runner's heartbeat reads the handler's repository from here on, so the machine changes under its lock.
	machines, ok := h.cfg.Machines.(*fakeMachineRepo)
	require.True(t, ok)
	machines.mu.Lock()
	machines.machines["m-m1"].StackRoot = ""
	machines.mu.Unlock()
	_, err := h.StopLeft(t.Context(), "m1", "m1", "stack-1", "shop", time.Hour)
	require.ErrorContains(t, err, "the folder m1 keeps its stacks in is not known")
	require.NoError(t, machines.Update(t.Context(), "m-m1", MachinePatch{StackRoot: "/srv/nexul"}))

	said, err := h.StopLeft(t.Context(), "m1", "m1", "stack-1", "shop", time.Hour)
	require.NoError(t, err)
	assert.Equal(t, "nothing was stopped, since it is the same Docker as m1", said)

	left, err := h.askStackStop(t.Context(), "m1", Frame{StackSlug: "shop", StackID: "stack-1", StackRoot: "/srv/nexul", DockerID: "two", OlderThanSeconds: 60})
	require.NoError(t, err)
	assert.Equal(t, "stopped shop-web-1", left.Log)
	exec.mu.Lock()
	assert.Equal(t, []string{"stop shop of stack-1 under /srv/nexul older than 60s"}, exec.sleeps)
	exec.dockerID = ""
	exec.mu.Unlock()
	_, err = h.StopLeft(t.Context(), "m1", "m1", "stack-1", "shop", time.Hour)
	require.ErrorIs(t, err, apperrs.ErrConflict)

	h.connOnMachine("m1").version = lastWithoutStackStop
	_, err = h.StopLeft(t.Context(), "m1", "m1", "stack-1", "shop", time.Hour)
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestHandler_MayShareDocker_IsRuledOutOnlyByTwoRunnersThatSaySo(t *testing.T) {
	repo := newFakeRunnerRepo()
	h, srv := newIntegrationHandler(t, newFakeBus(), repo)
	for machine, docker := range map[string]string{"old": "one", "again": "one", "other": "two", "mute": ""} {
		runClient(t, NewClient(ClientConfig{
			URL: srv.URL, Credential: repo.enrolled("r-"+machine, machine, machine), Name: machine, Logger: testLogger(), Executor: &fakeExecutor{dockerID: docker},
			HeartbeatInterval: time.Second, ConnectTimeout: time.Second, BackoffBase: 5 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
		}))
		eventually(t, 30*time.Second, func() bool { return h.connOnMachine(machine) != nil })
		h.connOnMachine(machine).version = "v9.0.0"
	}
	for now, want := range map[string]bool{"again": true, "other": false, "mute": true, "offline": true} {
		assert.Equal(t, want, h.MayShareDocker(t.Context(), "old", now), now)
	}
}
