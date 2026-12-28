package runner

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestFrame_Encode(t *testing.T) {
	tests := []struct {
		name string
		got  func() Frame
		want string
	}{
		{
			name: "assign_build wire shape",
			got: func() Frame {
				return Frame{Type: FrameAssignBuild, ID: "build-123", Repo: "org/app", Ref: "main", Steps: []string{"go build"}}
			},
			want: `{"type":"assign_build","id":"build-123","repo":"org/app","ref":"main","steps":["go build"]}`,
		},
		{
			name: "assign_deploy wire shape",
			got: func() Frame {
				return Frame{Type: FrameAssignDeploy, ID: "deploy-456", Service: "api", Image: "ghcr.io/org/api:1.0", Env: map[string]string{"PORT": "8080"}}
			},
			want: `{"type":"assign_deploy","id":"deploy-456","service":"api","image":"ghcr.io/org/api:1.0","env":{"PORT":"8080"}}`,
		},
		{
			name: "cancel wire shape",
			got: func() Frame {
				return Frame{Type: FrameCancel, ID: "build-123"}
			},
			want: `{"type":"cancel","id":"build-123"}`,
		},
		{
			name: "heartbeat wire shape",
			got: func() Frame {
				return Frame{Type: FrameHeartbeat, TS: 1700000000}
			},
			want: `{"type":"heartbeat","ts":1700000000}`,
		},
		{
			name: "uninstall wire shape",
			got: func() Frame {
				return Frame{Type: FrameUninstall}
			},
			want: `{"type":"uninstall"}`,
		},
		{
			name: "build_progress wire shape",
			got: func() Frame {
				return Frame{Type: FrameBuildProgress, ID: "build-123", Step: 2, Total: 5, Log: "ok"}
			},
			want: `{"type":"build_progress","id":"build-123","step":2,"total":5,"log":"ok"}`,
		},
		{
			name: "build_result wire shape",
			got: func() Frame {
				return Frame{Type: FrameBuildResult, ID: "build-123", Status: BuildStatusSuccess, Artifacts: []string{"bin/api"}}
			},
			want: `{"type":"build_result","id":"build-123","status":"success","artifacts":["bin/api"]}`,
		},
		{
			name: "deploy_progress wire shape",
			got: func() Frame {
				return Frame{Type: FrameDeployProgress, ID: "deploy-456", Phase: DeployPhasePulling, Log: "pulling..."}
			},
			want: `{"type":"deploy_progress","id":"deploy-456","phase":"pulling","log":"pulling..."}`,
		},
		{
			name: "deploy_result wire shape",
			got: func() Frame {
				return Frame{Type: FrameDeployResult, ID: "deploy-456", Status: DeployStatusFailed, Error: "no space"}
			},
			want: `{"type":"deploy_result","id":"deploy-456","status":"failed","error":"no space"}`,
		},
		{
			name: "deploy_log wire shape",
			got: func() Frame {
				return Frame{Type: FrameDeployLog, ID: "deploy-456", Phase: LogPhaseCheckout, Log: "line1\nline2", TS: 1695379028112}
			},
			want: `{"type":"deploy_log","id":"deploy-456","ts":1695379028112,"log":"line1\nline2","phase":"checkout"}`,
		},
		{
			name: "assign_deploy carries the gateway join step",
			got: func() Frame {
				return Frame{Type: FrameAssignDeploy, ID: "deploy-456", Service: "api", Image: "ghcr.io/org/api:1.0", GatewayContainer: "gw", JoinNetworks: []string{"api_default"}}
			},
			want: `{"type":"assign_deploy","id":"deploy-456","service":"api","image":"ghcr.io/org/api:1.0","gateway_container":"gw","join_networks":["api_default"]}`,
		},
		{
			name: "join_networks wire shape",
			got: func() Frame {
				return Frame{Type: FrameJoinNetworks, GatewayContainer: "gw", JoinNetworks: []string{"net1", "net2"}}
			},
			want: `{"type":"join_networks","gateway_container":"gw","join_networks":["net1","net2"]}`,
		},
		{
			name: "join_networks_result wire shape",
			got: func() Frame {
				return Frame{Type: FrameJoinNetworksResult, GatewayContainer: "gw", Status: BuildStatusFailed, Error: "not found"}
			},
			want: `{"type":"join_networks_result","gateway_container":"gw","status":"failed","error":"not found"}`,
		},
		{
			name: "update wire shape",
			got: func() Frame {
				return Frame{Type: FrameUpdate, Version: "v0.2.0", URL: "https://instance/api/runners/download/linux-amd64?version=v0.2.0", Sha256: "abc123"}
			},
			want: `{"type":"update","version":"v0.2.0","url":"https://instance/api/runners/download/linux-amd64?version=v0.2.0","sha256":"abc123"}`,
		},
		{
			name: "container_event wire shape",
			got: func() Frame {
				return Frame{Type: FrameContainerEvent, Container: "shop-web-1", Project: "shop", Service: "web", Action: ContainerActionDie, ExitCode: 137, TS: 1700000000}
			},
			want: `{"type":"container_event","ts":1700000000,"container":"shop-web-1","service":"web","project":"shop","action":"die","exit_code":137}`,
		},
		{
			name: "request_counts wire shape",
			got: func() Frame {
				return Frame{Type: FrameRequestCounts, Counts: []RouterCount{{Router: "nexul-e1@docker", Requests: 12, Errors: 2}}}
			},
			want: `{"type":"request_counts","counts":[{"router":"nexul-e1@docker","requests":12,"errors":2}]}`,
		},
		{
			name: "container_states wire shape",
			got: func() Frame {
				return Frame{Type: FrameContainerStates, States: []ContainerState{{Container: "shop-web-1", Project: "shop", Service: "web", State: ContainerStateExited, ExitCode: 1, OOM: true, FinishedAt: 1700000000}}}
			},
			want: `{"type":"container_states","states":[{"container":"shop-web-1","project":"shop","service":"web","state":"exited","exit_code":1,"oom":true,"finished_at":1700000000}]}`,
		},
		{
			name: "logs_request wire shape",
			got: func() Frame {
				return Frame{Type: FrameLogsRequest, ID: "l1", Container: "shop-web-1", Tail: 200, Follow: true}
			},
			want: `{"type":"logs_request","id":"l1","container":"shop-web-1","tail":200,"follow":true}`,
		},
		{
			name: "logs_request for the runner's own log wire shape",
			got: func() Frame {
				return Frame{Type: FrameLogsRequest, ID: "l1", Target: LogTargetRunner, Tail: 200, Follow: true}
			},
			want: `{"type":"logs_request","id":"l1","target":"runner","tail":200,"follow":true}`,
		},
		{
			name: "logs_request with masking wire shape",
			got: func() Frame {
				return Frame{Type: FrameLogsRequest, ID: "l1", Container: "shop-web-1", Mask: true}
			},
			want: `{"type":"logs_request","id":"l1","container":"shop-web-1","mask":true}`,
		},
		{
			name: "logs_chunk wire shape",
			got: func() Frame {
				return Frame{Type: FrameLogsChunk, ID: "l1", Lines: []ContainerLogLine{{TS: "2026-09-30T10:00:00.5Z", Stream: LogStreamStderr, Line: "boom"}}}
			},
			want: `{"type":"logs_chunk","id":"l1","lines":[{"ts":"2026-09-30T10:00:00.5Z","stream":"stderr","line":"boom"}]}`,
		},
		{
			name: "logs_end wire shape",
			got: func() Frame {
				return Frame{Type: FrameLogsEnd, ID: "l1", Error: "No such container: shop-web-1"}
			},
			want: `{"type":"logs_end","id":"l1","error":"No such container: shop-web-1"}`,
		},
		{
			name: "logs_cancel wire shape",
			got: func() Frame {
				return Frame{Type: FrameLogsCancel, ID: "l1"}
			},
			want: `{"type":"logs_cancel","id":"l1"}`,
		},
		{
			name: "harness_dial wire shape",
			got: func() Frame {
				return Frame{Type: FrameHarnessDial, ID: "s1"}
			},
			want: `{"type":"harness_dial","id":"s1"}`,
		},
		{
			name: "harness_dial_refused wire shape",
			got: func() Frame {
				return Frame{Type: FrameHarnessDialRefused, ID: "s1", Error: "T3 Code is not running"}
			},
			want: `{"type":"harness_dial_refused","id":"s1","error":"T3 Code is not running"}`,
		},
		{
			name: "t3_pair_token wire shape",
			got: func() Frame {
				return Frame{Type: FrameT3PairToken, ID: "p1", Token: "tok"}
			},
			want: `{"type":"t3_pair_token","id":"p1","token":"tok"}`,
		},
		{
			name: "facts wire shape",
			got: func() Frame {
				return Frame{Type: FrameFacts, Facts: &Facts{Hostname: "alice-laptop", T3: T3Facts{State: T3Answering, Port: 3773, Version: "0.0.34"}}}
			},
			want: `{"type":"facts","facts":{"hostname":"alice-laptop","t3":{"state":"answering","port":3773,"version":"0.0.34"}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := tt.got()
			assert.JSONEq(t, tt.want, string(encoded(t, g)))
		})
	}
}

func TestFrame_Encode_Invalid(t *testing.T) {
	tests := []struct {
		name string
		f    Frame
	}{
		{name: "missing type", f: Frame{}},
		{name: "unknown type", f: Frame{Type: "nuke"}},
		{name: "assign_build missing ref", f: Frame{Type: FrameAssignBuild, ID: "b1", Repo: "r"}},
		{name: "assign_deploy missing image", f: Frame{Type: FrameAssignDeploy, ID: "d1", Service: "s"}},
		{name: "cancel missing id", f: Frame{Type: FrameCancel}},
		{name: "build_progress step zero", f: Frame{Type: FrameBuildProgress, ID: "b1", Step: 0, Total: 1}},
		{name: "build_progress step exceeds total", f: Frame{Type: FrameBuildProgress, ID: "b1", Step: 3, Total: 2}},
		{name: "build_result bad status", f: Frame{Type: FrameBuildResult, ID: "b1", Status: "meh"}},
		{name: "deploy_progress bad phase", f: Frame{Type: FrameDeployProgress, ID: "d1", Phase: "draining"}},
		{name: "deploy_result bad status", f: Frame{Type: FrameDeployResult, ID: "d1", Status: "running"}},
		{name: "deploy_log missing id", f: Frame{Type: FrameDeployLog, Phase: LogPhaseBuild, Log: "x"}},
		{name: "deploy_log empty log", f: Frame{Type: FrameDeployLog, ID: "d1", Phase: LogPhaseBuild}},
		{name: "deploy_log bad phase", f: Frame{Type: FrameDeployLog, ID: "d1", Phase: "pulling", Log: "x"}},
		{name: "join_networks missing gateway_container", f: Frame{Type: FrameJoinNetworks, JoinNetworks: []string{"net1"}}},
		{name: "join_networks missing networks", f: Frame{Type: FrameJoinNetworks, GatewayContainer: "gw"}},
		{name: "gateway_routes missing gateway_container", f: Frame{Type: FrameGatewayRoutes, GatewayRoutes: "{}"}},
		{name: "gateway_routes missing routes", f: Frame{Type: FrameGatewayRoutes, GatewayContainer: "gw"}},
		{name: "gateway_routes_result missing gateway_container", f: Frame{Type: FrameGatewayRoutesResult, Status: BuildStatusSuccess}},
		{name: "join_networks_result missing gateway_container", f: Frame{Type: FrameJoinNetworksResult, Status: BuildStatusSuccess}},
		{name: "stack_teardown missing stack_slug", f: Frame{Type: FrameStackTeardown, Strategy: "compose"}},
		{name: "stack_teardown slug that would read as a docker flag", f: Frame{Type: FrameStackTeardown, StackSlug: "-f", Strategy: "run"}},
		{name: "stack_teardown slug with a path", f: Frame{Type: FrameStackTeardown, StackSlug: "../web", Strategy: "run"}},
		{name: "stack_teardown bad strategy", f: Frame{Type: FrameStackTeardown, StackSlug: "web", Strategy: "swarm"}},
		{name: "stack_teardown_result missing stack_slug", f: Frame{Type: FrameStackTeardownResult, Status: BuildStatusSuccess}},
		{name: "update missing url", f: Frame{Type: FrameUpdate, Version: "v0.2.0"}},
		{name: "update missing version", f: Frame{Type: FrameUpdate, URL: "https://instance/download"}},
		{name: "logs_request missing container", f: Frame{Type: FrameLogsRequest, ID: "l1"}},
		{name: "logs_request negative tail", f: Frame{Type: FrameLogsRequest, ID: "l1", Container: "web", Tail: -1}},
		{name: "logs_request unknown target", f: Frame{Type: FrameLogsRequest, ID: "l1", Container: "web", Target: "host"}},
		{name: "logs_request for the runner naming a container", f: Frame{Type: FrameLogsRequest, ID: "l1", Target: LogTargetRunner, Container: "web"}},
		{name: "logs_request for the runner masking", f: Frame{Type: FrameLogsRequest, ID: "l1", Target: LogTargetRunner, Mask: true}},
		{name: "logs_chunk without lines", f: Frame{Type: FrameLogsChunk, ID: "l1"}},
		{name: "logs_chunk bad stream", f: Frame{Type: FrameLogsChunk, ID: "l1", Lines: []ContainerLogLine{{Stream: "stdin", Line: "x"}}}},
		{name: "logs_end missing id", f: Frame{Type: FrameLogsEnd}},
		{name: "logs_cancel missing id", f: Frame{Type: FrameLogsCancel}},
		{name: "harness_dial missing id", f: Frame{Type: FrameHarnessDial}},
		{name: "harness_dial_refused missing id", f: Frame{Type: FrameHarnessDialRefused, Error: "refused"}},
		{name: "harness_dial_refused missing error", f: Frame{Type: FrameHarnessDialRefused, ID: "s1"}},
		{name: "t3_pair_token_request missing id", f: Frame{Type: FrameT3PairTokenRequest}},
		{name: "t3_pair_token with neither token nor error", f: Frame{Type: FrameT3PairToken, ID: "p1"}},
		{name: "t3_pair_token with both token and error", f: Frame{Type: FrameT3PairToken, ID: "p1", Token: "tok", Error: "refused"}},
		{name: "container_event missing container", f: Frame{Type: FrameContainerEvent, Action: ContainerActionDie}},
		{name: "container_event with destroy, which is not forwarded", f: Frame{Type: FrameContainerEvent, Container: "web", Action: "destroy"}},
		{name: "container_event with an action nobody asked for", f: Frame{Type: FrameContainerEvent, Container: "web", Action: "exec_start"}},
		{name: "container_states without states", f: Frame{Type: FrameContainerStates}},
		{name: "container_states entry without a container", f: Frame{Type: FrameContainerStates, States: []ContainerState{{State: ContainerStateRunning}}}},
		{name: "container_states entry in a state nobody reports", f: Frame{Type: FrameContainerStates, States: []ContainerState{{Container: "web", State: "paused"}}}},
		{name: "request_counts entry without a router", f: Frame{Type: FrameRequestCounts, Counts: []RouterCount{{Requests: 1}}}},
		{name: "request_counts entry with a negative count", f: Frame{Type: FrameRequestCounts, Counts: []RouterCount{{Router: "r", Requests: -1}}}},
		{name: "request_counts entry with more errors than requests", f: Frame{Type: FrameRequestCounts, Counts: []RouterCount{{Router: "r", Requests: 1, Errors: 2}}}},
		{name: "machine_metrics without a sample", f: Frame{Type: FrameMachineMetrics}},
		{name: "machine_metrics with no disk total", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{}}},
		{name: "machine_metrics using more disk than it has", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskUsed: 2, DiskTotal: 1}}},
		{name: "machine_metrics using more memory than it has", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskTotal: 1, MemoryUsed: 1}}},
		{name: "machine_metrics with more containers than the cap", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskTotal: 1}, Stats: make([]ContainerStat, MaxContainerStats+1)}},
		{name: "machine_metrics with a container named past the bound", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskTotal: 1}, Stats: []ContainerStat{{Name: strings.Repeat("a", 129), MemoryLimit: 1}}}},
		{name: "machine_metrics with a container over its memory limit", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskTotal: 1}, Stats: []ContainerStat{{Name: "web", MemoryUsed: 2, MemoryLimit: 1}}}},
		{name: "machine_metrics with a container limit past 1 PiB", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskTotal: 1}, Stats: []ContainerStat{{Name: "web", MemoryUsed: 1, MemoryLimit: math.MaxInt64}}}},
		{name: "machine_metrics with a container past the CPU bound", f: Frame{Type: FrameMachineMetrics, Metrics: &HostSample{DiskTotal: 1}, Stats: []ContainerStat{{Name: "web", CPUMillicores: 1024*1000 + 1, MemoryLimit: 1}}}},
		{name: "secrets_changed without stacks", f: Frame{Type: FrameSecretsChanged}},
		{name: "secrets_changed entry without a slug", f: Frame{Type: FrameSecretsChanged, SecretChanges: []SecretChange{{Variables: []string{"A"}}}}},
		{name: "secrets_changed entry without variables", f: Frame{Type: FrameSecretsChanged, SecretChanges: []SecretChange{{Slug: "api"}}}},
		{name: "secrets_changed entry with an empty variable name", f: Frame{Type: FrameSecretsChanged, SecretChanges: []SecretChange{{Slug: "api", Variables: []string{""}}}}},
		{name: "facts missing its report", f: Frame{Type: FrameFacts}},
		{name: "facts with an unknown T3 Code state", f: Frame{Type: FrameFacts, Facts: &Facts{T3: T3Facts{State: "asleep"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.f.Validate()
			require.Error(t, err)
			assert.True(t, errors.Is(err, apperrs.ErrInvalid))
		})
	}
}

func TestParseFrame(t *testing.T) {
	t.Run("valid frames round-trip", func(t *testing.T) {
		frames := []Frame{
			{Type: FrameHeartbeat, TS: 1700000000},
			{Type: FrameUninstall},
			{Type: FrameAssignBuild, ID: "b1", Repo: "org/app", Ref: "main"},
			{Type: FrameCancel, ID: "b1"},
			{Type: FrameBuildProgress, ID: "b1", Step: 1, Total: 2, Log: "x"},
			{Type: FrameBuildResult, ID: "b1", Status: BuildStatusFailed, Error: "boom"},
			{Type: FrameDeployLog, ID: "d1", Phase: LogPhaseDeploy, Log: "docker pull img\n", TS: 1695379028112},
			{Type: FrameJoinNetworks, GatewayContainer: "gw", JoinNetworks: []string{"net1"}},
			{Type: FrameJoinNetworksResult, GatewayContainer: "gw", Status: BuildStatusSuccess},
			{Type: FrameGatewayRoutes, GatewayContainer: "gw", GatewayRoutes: `{"routers":{},"services":{}}`},
			{Type: FrameGatewayRoutesResult, GatewayContainer: "gw", Status: BuildStatusSuccess},
			{Type: FrameStackTeardown, StackSlug: "web", Strategy: "compose"},
			{Type: FrameStackTeardown, StackSlug: "cloudflared-edge"},
			{Type: FrameStackTeardownResult, StackSlug: "web", Status: BuildStatusSuccess},
			{Type: FrameUpdate, Version: "v0.2.0", URL: "https://instance/download", Sha256: "abc123"},
			{Type: FrameLogsRequest, ID: "l1", Target: LogTargetRunner, Tail: 5, Follow: true},
			{Type: FrameLogsRequest, ID: "l2", Container: "web", Mask: true},
			{Type: FrameContainerEvent, Container: "web", Action: ContainerActionKill},
			{Type: FrameContainerEvent, Container: "web", Action: ContainerActionStop},
		}
		for _, want := range frames {
			got, err := ParseFrame(encoded(t, want))
			require.NoError(t, err)
			assert.Equal(t, want, *got)
		}
	})

	t.Run("malformed json", func(t *testing.T) {
		_, err := ParseFrame([]byte(`{"type":`))
		require.Error(t, err)
	})

	t.Run("rejects invalid status on read", func(t *testing.T) {
		_, err := ParseFrame([]byte(`{"type":"build_result","id":"b1","status":"nope"}`))
		require.Error(t, err)
	})
}

func TestParseFrame_ExtraFieldsIgnored(t *testing.T) {
	got, err := ParseFrame([]byte(`{"type":"heartbeat","runner_id":"r-1","ts":1,"wat":"ignored"}`))
	require.NoError(t, err)
	assert.Equal(t, int64(1), got.TS)
}

// encoded is a valid frame as it goes over the wire.
func encoded(t *testing.T, f Frame) []byte {
	t.Helper()
	require.NoError(t, f.Validate())
	data, err := json.Marshal(f)
	require.NoError(t, err)
	return data
}
