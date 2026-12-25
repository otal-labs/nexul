package runner

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestInspectService_SaysWhichExitedContainerIsAJobThatFinished: the deploy that fixed a job is what ends the job's outage.
func TestInspectService_SaysWhichExitedContainerIsAJobThatFinished(t *testing.T) {
	for _, tt := range []struct {
		name, inspect string
		want          bool
	}{
		{"a job that exited 0", `{"HostConfig":{"RestartPolicy":{"Name":"on-failure"}},"State":{"Status":"exited","ExitCode":0}}`, true},
		{"a job that failed", `{"HostConfig":{"RestartPolicy":{"Name":"on-failure"}},"State":{"Status":"exited","ExitCode":1}}`, false},
		{"a job that runs", `{"HostConfig":{"RestartPolicy":{"Name":"on-failure"}},"State":{"Status":"running","ExitCode":0}}`, false},
		{"a service that exited 0", `{"HostConfig":{"RestartPolicy":{"Name":"no"}},"State":{"Status":"exited","ExitCode":0}}`, false},
	} {
		cmd := &fakeCmd{inspectOut: tt.inspect}
		got, err := newTestExecutor(cmd.run).inspectService(t.Context(), containerRef{name: "seed", containerName: "shop-seed-1"})
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.want, got.Done, tt.name)
	}
}

func TestContainerPorts_DedupesHostAddressBindings(t *testing.T) {
	var res inspectResult
	res.NetworkSettings.Ports = map[string][]struct {
		HostPort string `json:"HostPort"`
	}{
		"80/tcp":  {{HostPort: "8099"}, {HostPort: "8099"}},
		"443/tcp": {{HostPort: ""}},
	}
	assert.Equal(t, []string{"443/tcp", "8099:80/tcp"}, containerPorts(res))
}

func TestContainerPorts_UnpublishedPort_ReportsContainerPortOnly(t *testing.T) {
	var res inspectResult
	res.NetworkSettings.Ports = map[string][]struct {
		HostPort string `json:"HostPort"`
	}{
		"3000/tcp": nil,
		"53/udp":   {},
	}
	assert.Equal(t, []string{"3000/tcp", "53/udp"}, containerPorts(res))
}
