package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptCmd answers each command by the longest scripted prefix of its command line; a scripted list is consumed one
// answer per call, its last answer repeating. An unscripted command succeeds silently.
type scriptCmd struct {
	mu      sync.Mutex
	answers map[string][]scripted
	calls   []string
}

type scripted struct {
	out string
	err error
}

func (s *scriptCmd) run(_ context.Context, _ string, logf func(string), name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	s.mu.Lock()
	s.calls = append(s.calls, line)
	key := ""
	for k := range s.answers {
		if strings.HasPrefix(line, k) && len(k) > len(key) {
			key = k
		}
	}
	var a scripted
	if seq := s.answers[key]; len(seq) > 0 {
		a = seq[0]
		if len(seq) > 1 {
			s.answers[key] = seq[1:]
		}
	}
	s.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	logf(a.out)
	return nil
}

// ran reports whether a command line starting with prefix ran.
func (s *scriptCmd) ran(prefix string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// order returns the calls that start with any of prefixes, in the order they ran.
func (s *scriptCmd) order(prefixes ...string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		for _, p := range prefixes {
			if strings.HasPrefix(c, p) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

const (
	stateStarting  = `{"Status":"running","Health":{"Status":"starting","Log":[]}}`
	stateHealthy   = `{"Status":"running","Health":{"Status":"healthy","Log":[]}}`
	stateUnhealthy = `{"Status":"running","Health":{"Status":"unhealthy","Log":[` +
		`{"ExitCode":1,"Output":"connection refused"},{"ExitCode":1,"Output":"curl: (7) failed to connect"}]}}`
	stateExited     = `{"Status":"exited","Health":{"Status":"starting","Log":[{"ExitCode":1,"Output":"boot failed"}]}}`
	withHealthcheck = `{"Test":["CMD","curl","-f","http://localhost/health"]}`
)

// swapRunScript is a routed run stack whose old container runs and whose image has a healthcheck; states is what the new
// container reports, one per look.
func swapRunScript(states ...string) *scriptCmd {
	looks := make([]scripted, 0, len(states))
	for _, s := range states {
		looks = append(looks, scripted{out: s})
	}
	return &scriptCmd{answers: map[string][]scripted{
		"docker inspect --format {{.State.Status}} api":    {{out: "running"}},
		"docker image inspect --format":                    {{out: withHealthcheck}},
		"docker inspect --format {{json .State}} api-next": looks,
		"docker inspect --format {{json .State}} api":      {{out: stateHealthy}},
	}}
}

func swapRunRequest() DeployRequestedEvent {
	return DeployRequestedEvent{
		ID: "d1", Kind: RequestDeploy, Service: "api", StackSlug: "api", Image: "img:2", Strategy: "run",
		Network: "app-net", SwapServices: []string{"api"},
	}
}

func TestShellExecutor_Deploy_SwapFailures_LeaveTheOldContainerServing(t *testing.T) {
	tests := []struct {
		name    string
		script  func() *scriptCmd
		wantErr []string
		removed string
	}{
		{
			name:    "the new container turns unhealthy",
			script:  func() *scriptCmd { return swapRunScript(stateStarting, stateUnhealthy) },
			wantErr: []string{"api-next turned unhealthy", "health log:", "exit 1: connection refused", "exit 1: curl: (7) failed to connect"},
		},
		{
			name:    "the new container exits before it turns healthy",
			script:  func() *scriptCmd { return swapRunScript(stateExited) },
			wantErr: []string{"api-next stopped (exited)", "exit 1: boot failed"},
		},
		{
			name:    "the new container never turns healthy",
			script:  func() *scriptCmd { return swapRunScript(stateStarting) },
			wantErr: []string{"api-next was not healthy after 5m0s"},
		},
		{
			name: "the new container cannot be inspected",
			script: func() *scriptCmd {
				s := swapRunScript()
				s.answers["docker inspect --format {{json .State}} api-next"] = []scripted{{err: errors.New("no such container")}}
				return s
			},
			wantErr: []string{"wait for api-next to turn healthy: no such container"},
		},
		{
			name: "the new container fails to start",
			script: func() *scriptCmd {
				s := swapRunScript()
				s.answers["docker run"] = []scripted{{err: errors.New("port is already allocated")}}
				s.answers["docker ps -a"] = []scripted{{}, {out: "c1 api api\nc2 api-next api\n"}}
				return s
			},
			wantErr: []string{"port is already allocated"},
			removed: "docker rm -f c2",
		},
		{
			name: "another stack's container came by the new one's name",
			script: func() *scriptCmd {
				s := swapRunScript()
				s.answers["docker run"] = []scripted{{err: errors.New("the container name is already in use")}}
				s.answers["docker ps -a"] = []scripted{{}, {out: "c1 api api\nc3 api-next api-next\n"}}
				return s
			},
			wantErr: []string{"already in use"},
			removed: "none",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cmd := tt.script()
				rec := &frameRecorder{}
				newTestExecutor(cmd.run).Deploy(t.Context(), swapRunRequest(), rec.send)

				result := rec.last()
				require.Equal(t, DeployStatusFailed, result.Status)
				for _, want := range tt.wantErr {
					assert.Contains(t, result.Error, want)
				}
				switch tt.removed {
				case "none":
					assert.Empty(t, cmd.order("docker rm"))
				case "":
					assert.Equal(t, []string{"docker rm -f api-next"}, cmd.order("docker rm"), "the new container is removed")
				default:
					assert.Equal(t, []string{tt.removed}, cmd.order("docker rm"), "the new container is removed")
				}
				assert.False(t, cmd.ran("docker rename"), "the old container keeps its name")
				assert.False(t, cmd.ran("docker stop"), "the old container keeps serving")
				assert.NotContains(t, cmd.order("docker rm"), "docker rm -f api", "the old container is never removed")
				assert.Contains(t, rec.logText(LogPhaseDeploy), "start new: docker run --name api-next img:2")
			})
		})
	}
}

func TestShellExecutor_Deploy_SwapFailures_HealthLogReachesTheDeployLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapRunScript(stateUnhealthy)
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Deploy(t.Context(), swapRunRequest(), rec.send)

		log := rec.logText(LogPhaseDeploy)
		assert.Contains(t, log, "wait healthy: api-next\n")
		assert.Contains(t, log, "exit 1: connection refused")
	})
}

func TestShellExecutor_Deploy_SwapRenameFails_GivesTheOldContainerItsNameBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapRunScript(stateHealthy)
		cmd.answers["docker rename api-next api"] = []scripted{{err: errors.New("daemon gone")}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Deploy(t.Context(), swapRunRequest(), rec.send)

		require.Equal(t, DeployStatusFailed, rec.last().Status)
		assert.Contains(t, rec.last().Error, "swap api: daemon gone")
		assert.Equal(t, []string{
			"docker rename api api-old",
			"docker rename api-next api",
			"docker rename api-old api",
			"docker rm -f api-next",
		}, cmd.order("docker rename", "docker rm -f api-next"))
		assert.False(t, cmd.ran("docker stop"))
	})
}

func TestShellExecutor_Deploy_SwapCancelled_RemovesTheNewContainer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapRunScript(stateStarting)
		ctx, cancel := context.WithCancel(t.Context())
		e := newTestExecutor(cmd.run)
		done := make(chan struct{})
		go func() {
			defer close(done)
			e.Deploy(ctx, swapRunRequest(), (&frameRecorder{}).send)
		}()
		synctest.Wait()
		cancel()
		<-done

		assert.True(t, cmd.ran("docker rm -f api-next"))
		assert.False(t, cmd.ran("docker rename"))
	})
}

func TestShellExecutor_Deploy_Swap_StartsWaitsSwapsThenStopsTheOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapRunScript(stateStarting, stateStarting, stateHealthy)
		cmd.answers["docker ps -a"] = []scripted{{out: "c1 api api\nc2 api-next api\nc3 api-old api\nc4 web web"}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Deploy(t.Context(), swapRunRequest(), rec.send)

		require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
		assert.Equal(t, []string{
			"docker rm -f c2 c3",
			"docker run -d --restart unless-stopped --name api-next --label io.nexul.stack=api --add-host host.docker.internal:host-gateway --network app-net img:2",
			"docker rename api api-old",
			"docker rename api-next api",
			"docker stop api-old",
			"docker rm -f api-old",
		}, cmd.order("docker rm", "docker run", "docker rename", "docker stop"))
		assert.Equal(t, "docker pull img:2\n"+
			"start new: docker run --name api-next img:2\n"+
			"wait healthy: api-next\n"+
			"swap: api-next takes the name api\n"+
			"stop old: api-old\n", rec.logText(LogPhaseDeploy))
	})
}

func TestShellExecutor_Deploy_Swap_AnOldContainerThatWillNotStopIsReportedNotFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapRunScript(stateHealthy)
		cmd.answers["docker stop api-old"] = []scripted{{err: errors.New("timed out")}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Deploy(t.Context(), swapRunRequest(), rec.send)

		assert.Equal(t, DeployStatusHealthy, rec.last().Status)
		assert.Contains(t, rec.logText(LogPhaseDeploy), "stop old failed: timed out")
		assert.True(t, cmd.ran("docker rm -f api-old"))
	})
}

func TestShellExecutor_Deploy_NoSwap_RestartsInPlaceAndSaysWhy(t *testing.T) {
	tests := []struct {
		name    string
		req     func(*DeployRequestedEvent)
		script  func(*scriptCmd)
		wantLog string
		// replaces is the one removal of a deploy in place, "" for only the old container's.
		replaces string
	}{
		{name: "no gateway routes to it", req: func(r *DeployRequestedEvent) { r.SwapServices = nil }},
		{name: "it publishes a host port", req: func(r *DeployRequestedEvent) { r.Ports = []string{"8080:80"} }, wantLog: noSwapHostPort},
		{
			name:    "its image has no healthcheck",
			script:  func(s *scriptCmd) { s.answers["docker image inspect --format"] = []scripted{{out: "null"}} },
			wantLog: noSwapNoHealthcheck,
		},
		{
			name: "its image turns the healthcheck off",
			script: func(s *scriptCmd) {
				s.answers["docker image inspect --format"] = []scripted{{out: `{"Test":["NONE"]}`}}
			},
			wantLog: noSwapNoHealthcheck,
		},
		{
			name: "nothing runs yet",
			script: func(s *scriptCmd) {
				s.answers["docker inspect --format {{.State.Status}} api"] = []scripted{{err: errors.New("no such container")}}
			},
			wantLog: noSwapNotRunning,
		},
		{
			name: "a container that may be another's has a name the swap needs",
			script: func(s *scriptCmd) {
				s.answers["docker ps -a"] = []scripted{{out: "c1 api api\nc2 api-next api\nc3 api-old"}}
			},
			wantLog:  noSwapNameTaken,
			replaces: "docker rm -f api c2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := swapRunScript(stateHealthy)
			if tt.script != nil {
				tt.script(cmd)
			}
			req := swapRunRequest()
			if tt.req != nil {
				tt.req(&req)
			}
			rec := &frameRecorder{}
			newTestExecutor(cmd.run).Deploy(t.Context(), req, rec.send)

			require.Equal(t, DeployStatusHealthy, rec.last().Status)
			assert.Equal(t, []string{cmp.Or(tt.replaces, "docker rm -f api")}, cmd.order("docker rm"), "the old container is replaced as before")
			assert.True(t, cmd.ran("docker run -d --restart unless-stopped --name api "))
			assert.False(t, cmd.ran("docker rename"))
			log := rec.logText(LogPhaseDeploy)
			if tt.wantLog == "" {
				assert.NotContains(t, log, "restarts in place", "a service no gateway routes to deploys as it always has")
				return
			}
			assert.Contains(t, log, "api restarts in place: "+tt.wantLog+"\n")
			assert.Equal(t, tt.replaces != "", strings.Contains(log, "left alone, not labelled as this stack's: api-old\n"))
		})
	}
}

func TestShellExecutor_Deploy_InPlace_FailsWhenTheNewContainerDoesNotComeUp(t *testing.T) {
	tests := []struct {
		name    string
		state   string
		wantErr string
	}{
		{name: "it keeps restarting", state: `{"Status":"restarting"}`, wantErr: "api keeps restarting"},
		{name: "its healthcheck fails", state: stateUnhealthy, wantErr: "api turned unhealthy"},
		{name: "it stops before its healthcheck passes", state: stateExited, wantErr: "api stopped (exited)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := swapRunScript()
			cmd.answers["docker inspect --format {{json .State}} api"] = []scripted{{out: tt.state}}
			req := swapRunRequest()
			req.SwapServices = nil
			rec := &frameRecorder{}
			newTestExecutor(cmd.run).Deploy(t.Context(), req, rec.send)

			require.Equal(t, DeployStatusFailed, rec.last().Status, "a deploy whose container never came up is not healthy, so Rollback never picks its image")
			assert.Contains(t, rec.last().Error, tt.wantErr)
		})
	}
}

const composeConfig = `{"services":{
	"web":{"image":"web:2","healthcheck":{"test":["CMD","true"]}},
	"worker":{"image":"worker:2"}}}`

// swapComposeScript is a compose stack whose routed web service runs one container; states is what the new one reports.
func swapComposeScript(config string, states ...string) *scriptCmd {
	looks := make([]scripted, 0, len(states))
	for _, s := range states {
		looks = append(looks, scripted{out: s})
	}
	return &scriptCmd{answers: map[string][]scripted{
		"docker compose -p api config --format json": {{out: config}},
		"docker ps --filter label=com.docker.compose.project=api --filter label=com.docker.compose.service=web": {
			{out: "api-web-1\n"}, {out: "api-web-2\napi-web-1\n"},
		},
		"docker inspect --format {{json .State}} api-web-2": looks,
	}}
}

func composeSwapRequest(t *testing.T) DeployRequestedEvent {
	req := buildRequest(t, "b1")
	req.Strategy = "compose"
	req.SwapServices = []string{"web"}
	return req
}

// A swap of a stack called api has a container called api-next. A stack of that name must not take it for its own, nor may it
// leave the one a runner older than the label started. One without the label is a stranger's unless the server claims it.
func TestShellExecutor_Deploy_AContainerOfItsNameIsReplacedOnlyWhenItIsTheStacks(t *testing.T) {
	for name, tt := range map[string]struct {
		found   string
		claimed []string
		// refused is what the failed deploy says, "" for one that replaces the container.
		refused string
	}{
		"its own":                             {"c1 api-next api-next\n", []string{}, ""},
		"none there":                          {"c1 api api\n", []string{}, ""},
		"claimed by the server":               {"c1 api-next\n", []string{"api-next"}, ""},
		"without a word from an older server": {"c1 api-next\n", nil, ""},
		"another stack's":                     {"c1 api api\nc2 api-next api\n", []string{"api-next"}, "is the stack api's by its label"},
		"a stranger's":                        {"c1 api-next\n", []string{}, "is not one Nexul made for this stack"},
	} {
		for _, routed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, routed %t", name, routed), func(t *testing.T) {
				docker := &scriptCmd{answers: map[string][]scripted{
					"docker ps -a": {{out: tt.found}}, "docker image inspect": {{out: withHealthcheck}},
					"docker inspect --format {{.State.Status}}": {{out: "running"}}, "docker inspect --format {{json .State}}": {{out: stateHealthy}},
				}}
				req := DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Service: "api-next", StackSlug: "api-next", Image: "img:2", Strategy: "run"}
				req.OwnContainers = tt.claimed
				status, want := DeployStatusHealthy, []string{"docker rm -f api-next"}
				if routed {
					req.SwapServices, want = []string{"api-next"}, []string{"docker rm -f api-next-old"}
				}
				if tt.refused != "" {
					status, want = DeployStatusFailed, nil
				}
				rec := &frameRecorder{}
				newTestExecutor(docker.run).Deploy(t.Context(), req, rec.send)
				assert.Equal(t, status, rec.last().Status, rec.last().Error)
				assert.Equal(t, want, docker.order("docker rm"))
				if tt.refused != "" {
					assert.Empty(t, docker.order("docker rename", "docker stop", "docker run"), "it is not touched")
					assert.Contains(t, rec.last().Error, tt.refused)
					assert.Contains(t, rec.last().Error, "docker rm -f api-next", "the way out")
				}
			})
		}
	}
}

func TestShellExecutor_Build_ComposeSwap_SwapsTheRoutedServiceAndUpdatesTheRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapComposeScript(composeConfig, stateStarting, stateHealthy)
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

		require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
		assert.Equal(t, []string{
			"docker compose -p api up -d --no-deps worker",
			"docker compose -p api up -d --no-deps --no-recreate --scale web=2 web",
			"docker rename api-web-1 api-web-1-old",
			"docker rename api-web-2 api-web-1",
			"docker stop api-web-1-old",
			"docker rm -f api-web-1-old",
			"docker compose -p api up -d --remove-orphans",
		}, cmd.order("docker compose -p api up", "docker rename", "docker stop", "docker rm"))
		log := rec.logText(LogPhaseDeploy)
		assert.Contains(t, log, "start new: docker compose -p api up -d --no-deps --no-recreate --scale web=2 web\n")
		assert.Contains(t, log, "wait healthy: api-web-2\n")
		assert.Contains(t, log, "swap: api-web-2 takes the name api-web-1\n")
		assert.Contains(t, log, "stop old: api-web-1-old\n")
	})
}

func TestShellExecutor_Build_ComposeSwap_AnUnhealthyNewContainerFailsWithTheOldServing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapComposeScript(composeConfig, stateUnhealthy)
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

		require.Equal(t, DeployStatusFailed, rec.last().Status)
		assert.Contains(t, rec.last().Error, "api-web-2 turned unhealthy")
		assert.Contains(t, rec.last().Error, "connection refused")
		assert.True(t, cmd.ran("docker rm -f api-web-2"))
		assert.False(t, cmd.ran("docker rename"))
		assert.False(t, cmd.ran("docker compose -p api up -d --remove-orphans"), "nothing recreates the old container")
	})
}

// Compose would start a container that never ran again as the new one, as it was made, however the stack has been fixed since.
func TestShellExecutor_Build_ComposeSwap_AnEarlierSwapsContainerGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const up = "docker compose -p api up -d --no-deps --no-recreate --scale web=2 web"
		cmd := swapComposeScript(composeConfig, stateHealthy)
		cmd.answers[composeWebPSAll] = []scripted{{out: "api-web-2\napi-web-1\n"}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

		require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
		assert.Equal(t, []string{"docker rm -f api-web-2", up, "docker rm -f api-web-1-old"}, cmd.order("docker rm", up))
	})
}

func TestShellExecutor_Build_ComposeSwap_AFailedScaleUpRemovesWhatItStarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapComposeScript(composeConfig)
		cmd.answers["docker compose -p api up -d --no-deps --no-recreate"] = []scripted{{err: errors.New("exec: no-such-binary: not found")}}
		// It never ran, so only a listing of every container has it.
		cmd.answers[composeWebPS] = []scripted{{out: "api-web-1\n"}}
		cmd.answers[composeWebPSAll] = []scripted{{out: "api-web-1\n"}, {out: "api-web-2\napi-web-1\n"}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

		require.Equal(t, DeployStatusFailed, rec.last().Status)
		assert.True(t, cmd.ran("docker rm -f api-web-2"))
		assert.NotContains(t, cmd.order("docker rm"), "docker rm -f api-web-1")
	})
}

func TestShellExecutor_Build_ComposeNoSwap_UpsAsBeforeAndSaysWhy(t *testing.T) {
	tests := []struct {
		name    string
		config  string
		script  func(*scriptCmd)
		wantLog string
	}{
		{name: "it sets container_name", config: `{"services":{"web":{"container_name":"web","healthcheck":{"test":["CMD","true"]}}}}`, wantLog: noSwapFixedName},
		{name: "it publishes a host port", config: `{"services":{"web":{"ports":[{"target":80,"published":"8080"}],"healthcheck":{"test":["CMD","true"]}}}}`, wantLog: noSwapHostPort},
		{name: "it publishes a random host port", config: `{"services":{"web":{"ports":[{"target":80}],"healthcheck":{"test":["CMD","true"]}}}}`, wantLog: noSwapHostPort},
		{name: "its healthcheck is disabled", config: `{"services":{"web":{"healthcheck":{"disable":true}}}}`, wantLog: noSwapNoHealthcheck},
		{
			name:   "neither it nor its image has a healthcheck",
			config: `{"services":{"web":{}}}`,
			script: func(s *scriptCmd) {
				s.answers["docker image inspect --format {{json .Config.Healthcheck}} api-web"] = []scripted{{out: "null"}}
			},
			wantLog: noSwapNoHealthcheck,
		},
		{
			name:    "it runs two containers",
			config:  composeConfig,
			script:  func(s *scriptCmd) { s.answers[composeWebPS] = []scripted{{out: "api-web-1\napi-web-2\n"}} },
			wantLog: noSwapReplicas,
		},
		{
			name:    "nothing runs yet",
			config:  composeConfig,
			script:  func(s *scriptCmd) { s.answers[composeWebPS] = []scripted{{out: ""}} },
			wantLog: noSwapNotRunning,
		},
		{
			name:   "another stack has the name its old container would take",
			config: composeConfig,
			script: func(s *scriptCmd) {
				s.answers["docker ps -a"] = []scripted{{out: "c1 api-web-1 api\nc2 api-web-1-old"}}
			},
			wantLog: noSwapNameTaken,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := swapComposeScript(tt.config, stateHealthy)
			if tt.script != nil {
				tt.script(cmd)
			}
			rec := &frameRecorder{}
			newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

			require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
			assert.Equal(t, []string{"docker compose -p api up -d --remove-orphans"}, cmd.order("docker compose -p api up"))
			assert.False(t, cmd.ran("docker rename"))
			assert.False(t, cmd.ran("docker rm"))
			assert.Contains(t, rec.logText(LogPhaseDeploy), "web restarts in place: "+tt.wantLog+"\n")
		})
	}
}

const (
	composeWebPS    = "docker ps --filter label=com.docker.compose.project=api --filter label=com.docker.compose.service=web"
	composeWebPSAll = "docker ps --all --filter label=com.docker.compose.project=api --filter label=com.docker.compose.service=web"
)

func TestShellExecutor_Build_ComposeSwap_AnImageHealthcheckIsEnough(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapComposeScript(`{"services":{"web":{}}}`, stateHealthy)
		cmd.answers["docker image inspect --format {{json .Config.Healthcheck}} api-web"] = []scripted{{out: withHealthcheck}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

		require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
		assert.True(t, cmd.ran("docker rename api-web-2 api-web-1"), "a built image is named after its project and service")
	})
}

func TestShellExecutor_Build_ComposeSwap_AnUnchangedServiceIsLeftAlone(t *testing.T) {
	cmd := swapComposeScript(composeConfig, stateHealthy)
	cmd.answers["docker compose -p api config --hash web"] = []scripted{{out: "web f7b86ac1\n"}}
	cmd.answers["docker image inspect --format {{.Id}} web:2"] = []scripted{{out: "sha256:a462"}}
	cmd.answers[`docker inspect --format {{index .Config.Labels "com.docker.compose.config-hash"}} {{.Image}} api-web-1`] = []scripted{{out: "f7b86ac1 sha256:a462"}}
	rec := &frameRecorder{}
	newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

	require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
	assert.Equal(t, []string{"docker compose -p api up -d --remove-orphans"}, cmd.order("docker compose -p api up"))
	assert.NotContains(t, rec.logText(LogPhaseDeploy), "restarts in place")
}

func TestShellExecutor_Build_ComposeSwap_ARebuiltImageIsSwappedEvenWithTheSameConfig(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cmd := swapComposeScript(composeConfig, stateHealthy)
		cmd.answers["docker compose -p api config --hash web"] = []scripted{{out: "web f7b86ac1\n"}}
		cmd.answers["docker image inspect --format {{.Id}} web:2"] = []scripted{{out: "sha256:b000"}}
		cmd.answers[`docker inspect --format {{index .Config.Labels "com.docker.compose.config-hash"}} {{.Image}} api-web-1`] = []scripted{{out: "f7b86ac1 sha256:a462"}}
		cmd.answers["docker ps -a"] = []scripted{{out: "c1 api-web-1 api\nc2 api-web-1-old api"}}
		cmd.answers[composeWebPSAll] = []scripted{{out: "api-web-1\napi-web-1-old\n"}}
		rec := &frameRecorder{}
		newTestExecutor(cmd.run).Build(t.Context(), composeSwapRequest(t), rec.send)

		require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
		assert.True(t, cmd.ran("docker rename api-web-2 api-web-1"))
		assert.Equal(t, []string{"docker rm -f api-web-1-old", "docker compose -p api up -d --no-deps --no-recreate --scale web=2 web"},
			cmd.order("docker rm -f api-web-1-old", "docker compose -p api up -d --no-deps --no-recreate")[:2],
			"a stopped leftover of an earlier swap is removed before compose could restart it as the second container")
	})
}

const composeProjectPS = "docker compose -p api ps -a --format json"

// A compose deploy with nothing to swap still waits on its healthchecks, so a container that crash-loops fails it.
func TestShellExecutor_Build_ComposeUp_WaitsOnHealthchecks(t *testing.T) {
	tests := []struct {
		name      string
		states    []string
		wantErr   string
		wantState string
	}{
		{name: "a container that turns healthy passes", states: []string{stateStarting, stateHealthy}, wantState: DeployStatusHealthy},
		{name: "a container that exits fails", states: []string{stateExited}, wantState: DeployStatusFailed, wantErr: "api-web-1 stopped (exited)"},
		{name: "a container that turns unhealthy fails", states: []string{stateUnhealthy}, wantState: DeployStatusFailed, wantErr: "api-web-1 turned unhealthy"},
		{name: "a crash-looping container without a healthcheck fails", states: []string{`{"Status":"restarting"}`}, wantState: DeployStatusFailed, wantErr: "api-web-1 keeps restarting"},
		{name: "a running container without a healthcheck passes", states: []string{`{"Status":"running"}`}, wantState: DeployStatusHealthy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				looks := make([]scripted, 0, len(tt.states))
				for _, s := range tt.states {
					looks = append(looks, scripted{out: s})
				}
				cmd := &scriptCmd{answers: map[string][]scripted{
					composeProjectPS: {{out: `{"Name":"api-web-1","Service":"web"}` + "\n"}},
					"docker inspect --format {{json .State}} api-web-1": looks,
				}}
				req := composeSwapRequest(t)
				req.SwapServices = nil
				rec := &frameRecorder{}
				newTestExecutor(cmd.run).Build(t.Context(), req, rec.send)

				require.Equal(t, tt.wantState, rec.last().Status, rec.last().Error)
				if tt.wantErr != "" {
					assert.Contains(t, rec.last().Error, tt.wantErr)
					assert.NotContains(t, rec.last().Error, "the old one goes on serving", "there is no old one")
				}
			})
		})
	}
}

// The runner finishes the swap an earlier one was killed in as it starts, and only when it is sure that is what it sees.
func TestShellExecutor_FinishSwaps_FinishesOnlyASwapThatStaysHalfDone(t *testing.T) {
	const half = "c1 api-old api\nc2 api-next api\nc3 web web\n"
	for name, tc := range map[string]struct {
		looks []scripted
		want  []string
	}{
		"killed between the renames": {
			looks: []scripted{{out: half}}, want: []string{"docker rename c2 api", "docker stop c1", "docker rm -f c1"},
		},
		"the old container is from a runner that set no label": {
			looks: []scripted{{out: "c1 api-old\nc2 api-next api\n"}}, want: []string{"docker rename c2 api"},
		},
		"another runner is between its renames":           {looks: []scripted{{out: half}, {out: "c1 api-old api\nc2 api api\n"}}},
		"another runner has begun the next deploy":        {looks: []scripted{{out: half}, {out: "c1 api-old api\nc5 api-next api\n"}}},
		"the new container does not say whose it is":      {looks: []scripted{{out: "c1 api-old api\nc2 api-next\n"}}},
		"a stack is named api-next, and api is not there": {looks: []scripted{{out: "c1 api-old api\nc2 api-next api-next\n"}}},
		"the old container still has the name":            {looks: []scripted{{out: "c1 api api\nc2 api-next api\nc3 api-old\n"}}},
		"someone removed the stack's container":           {looks: []scripted{{out: "c2 api-next api\n"}}},
		"Docker does not answer":                          {looks: []scripted{{err: errors.New("cannot connect to the daemon")}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				docker := &scriptCmd{answers: map[string][]scripted{"docker ps -a": tc.looks}}
				newTestExecutor(docker.run).FinishSwaps(t.Context())
				assert.Equal(t, tc.want, docker.order("docker rename", "docker stop", "docker rm"))
			})
		})
	}
}

// What a killed swap left goes once no other runner can still be at it, and nothing goes that such a runner needs.
func TestShellExecutor_RemoveLeftovers_RemovesOnlyWhatOutlastsASwap(t *testing.T) {
	const oldLeft, newLeft = "c1 api-old api\nc2 api api\nc3 web web\n", "c1 api api\nc2 api-next api\n"
	for name, tc := range map[string]struct {
		looks []scripted
		state string // of the container with the stack's name, running when empty
		want  []string
	}{
		"killed before it stopped the old container": {looks: []scripted{{out: oldLeft}}, want: []string{"docker stop c1", "docker rm -f c1"}},
		"killed while the new container booted":      {looks: []scripted{{out: newLeft}}, want: []string{"docker stop c2", "docker rm -f c2"}},
		"the stack's own container has stopped":      {looks: []scripted{{out: oldLeft}}, state: "exited"},
		"the stack's own container keeps crashing":   {looks: []scripted{{out: oldLeft}}, state: "restarting"},
		"another runner's new container takes over":  {looks: []scripted{{out: newLeft}, {out: oldLeft}}},
		"another runner has begun the next deploy":   {looks: []scripted{{out: newLeft}, {out: "c1 api api\nc5 api-next api\n"}}},
		"another runner goes back to the old one":    {looks: []scripted{{out: oldLeft}, {out: "c1 api api\n"}}},
		"nothing has the stack's name":               {looks: []scripted{{out: "c1 api-old api\nc2 api-next api\n"}}},
		"the container beside it is another stack's": {looks: []scripted{{out: "c1 api api\nc2 api-next api-next\nc3 api-old\n"}}},
		"what has the name does not say whose it is": {looks: []scripted{{out: "c1 api-old api\nc2 api\n"}}},
		"Docker does not answer when it looks again": {looks: []scripted{{out: oldLeft}, {err: errors.New("cannot connect to the daemon")}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				state := scripted{out: fmt.Sprintf(`{"Status":%q}`, cmp.Or(tc.state, "running"))}
				docker, start := &scriptCmd{answers: map[string][]scripted{"docker ps -a": tc.looks, "docker inspect --format {{json .State}} api": {state}}}, time.Now()
				newTestExecutor(docker.run).RemoveLeftovers(t.Context())
				assert.Equal(t, tc.want, docker.order("docker rename", "docker stop", "docker rm"))
				if len(tc.want) > 0 {
					assert.Greater(t, time.Since(start), healthyTimeout+2*swapCleanupTimeout, "a swap may take that long")
				}
			})
		})
	}
}
