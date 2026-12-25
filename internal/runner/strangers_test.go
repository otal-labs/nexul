package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const projectPS = "docker ps -a --filter label=com.docker.compose.project=api --format"

// A compose project is told from another by its name alone, so somebody else's named api would be taken over by the stack's up
// and removed by its teardown.
func TestShellExecutor_AComposeProjectOfItsNameIsTouchedOnlyWhenItIsTheStacks(t *testing.T) {
	for name, tt := range map[string]struct {
		found             string
		claimed           []string
		refused, tornDown bool
	}{
		"nothing there":                                      {"", []string{}, false, true},
		"a failed first deploy's":                            {"api-web-1|False|/srv/nexul/stacks/api/repo/deploy\n", []string{}, false, true},
		"a template's":                                       {"api-web-1|False|/srv/nexul/stacks/api/template\n", []string{}, false, true},
		"up here before":                                     {"api-web-1|False|/home/alice/api\n", []string{"api"}, false, true},
		"imported, with a service since":                     {"web|False|/home/alice/api\napi-db-1|False|/home/alice/api\n", []string{"web"}, false, true},
		"from a server that does not say":                    {"api-web-1|False|/home/alice/api\n", nil, false, true},
		"a stranger's":                                       {"api-web-1|False|/home/alice/api\n", []string{}, true, false},
		"another stack's folder":                             {"api-web-1|False|/srv/nexul/stacks/api-2/repo\n", []string{}, true, false},
		"imported, with a service that did not change since": {"api-db-1|False|/home/alice/api\napi-web-1|False|/srv/nexul/stacks/api/repo\n", []string{}, false, true},
		"a command somebody ran, and nothing of the stack's": {"api-web-run-1|True|/home/alice/api\n", []string{}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			docker := &scriptCmd{answers: map[string][]scripted{projectPS: {{out: tt.found}}}}
			req := buildRequest(t, "b1")
			req.Strategy, req.OwnContainers = "compose", tt.claimed
			rec := &frameRecorder{}
			newTestExecutor(docker.run).Build(t.Context(), req, rec.send)
			assert.Equal(t, !tt.refused, docker.ran("docker compose -p api up"), rec.last().Error)
			if tt.refused {
				assert.Equal(t, DeployStatusFailed, rec.last().Status)
				assert.Contains(t, rec.last().Error, "a compose project named api that Nexul did not start")
			}

			docker = &scriptCmd{answers: map[string][]scripted{projectPS: {{out: tt.found}}}}
			newTestExecutor(docker.run).Teardown(t.Context(), Frame{StackSlug: "api", Strategy: "compose", OwnContainers: tt.claimed}, rec.send)
			assert.Equal(t, tt.tornDown, docker.ran("docker compose -p api down --remove-orphans"))
			assert.Empty(t, docker.order("docker rm"))
			assert.Equal(t, !tt.tornDown, strings.Contains(rec.last().Log, "left alone"), "a delete says what it left")
		})
	}
}

// Servers and runners are updated one at a time. The frame goes over the wire as each pair writes and reads it: an older server
// leaves own_containers out, an older runner does not know it, and both replace what has the stack's name as they always did.
func TestOwnContainers_EveryPairOfServerAndRunner(t *testing.T) {
	for name, tt := range map[string]struct {
		oldServer, oldRunner bool
		want                 string
	}{
		"both new":                   {want: DeployStatusFailed},
		"an older server":            {oldServer: true, want: DeployStatusHealthy},
		"an older runner":            {oldRunner: true, want: DeployStatusHealthy},
		"an older server and runner": {oldServer: true, oldRunner: true, want: DeployStatusHealthy},
	} {
		t.Run(name, func(t *testing.T) {
			// deploy.requested as the deploy domain writes it, for a stack that was never up on the machine.
			event := map[string]any{"id": "d1", "kind": "deploy", "service": "api", "stack_slug": "api", "image": "img:2", "strategy": "run", "own_containers": []string{}}
			if tt.oldServer {
				delete(event, "own_containers")
			}
			var req DeployRequestedEvent
			require.NoError(t, json.Unmarshal(mustJSON(t, event), &req))
			f, err := req.toFrame(nil)
			require.NoError(t, err)
			raw, err := f.Encode()
			require.NoError(t, err)
			var wire map[string]any
			require.NoError(t, json.Unmarshal(raw, &wire))
			_, says := wire["own_containers"]
			require.Equal(t, !tt.oldServer, says, "claiming nothing is not the same as not saying: %s", raw)
			if tt.oldRunner {
				delete(wire, "own_containers")
			}

			results := make(chan Frame, 1)
			srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
				_ = wsjson.Write(ctx, conn, wire) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
				for {
					var got Frame
					if err := wsjson.Read(ctx, conn, &got); err != nil {
						return
					}
					if got.Type == FrameDeployResult {
						results <- got
						return
					}
				}
			})
			docker := &scriptCmd{answers: map[string][]scripted{
				"docker ps -a": {{out: "c1 api\n"}}, "docker inspect --format {{json .State}}": {{out: `{"Status":"running"}`}},
			}}
			runClient(t, newTestClient(wsURL(srv), newTestExecutor(docker.run)))
			select {
			case got := <-results:
				assert.Equal(t, tt.want, got.Status, got.Error)
			case <-time.After(30 * time.Second):
				t.Fatal("no deploy_result")
			}
			assert.Equal(t, tt.want == DeployStatusHealthy, docker.ran("docker rm -f api"))
		})
	}
}
