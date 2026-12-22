package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/runner"
)

// busyDispatch has one runner at work and one job waiting.
type busyDispatch struct {
	fakeUpgradeDispatch
	queue []runner.QueuedJob
}

func (d busyDispatch) Queue() []runner.QueuedJob { return d.queue }

// Seeing a machine shows that its runner is busy and that something waits, but names only a deploy the person may read:
// any other keeps its kind, its machine and its time, over HTTP and MCP alike.
func TestMachineJobs_AStackThePersonMayNotRead_IsNotNamed(t *testing.T) {
	t.Parallel()
	f := machinesFixture(t)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	stack := newStackOn(t, f, "m1")
	d, err := f.svc.deploySvc.Deploy(as(uOwner), deploy.DeployRequest{StackID: stack.ID, Image: "api:1"})
	require.NoError(t, err)
	require.NoError(t, f.store.Runners.Create(ctx, &runner.Runner{ID: "r-1", Name: "edge", MachineID: machineM1, Connected: true, LastSeen: now, CreatedAt: now}))
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "stack", []string{stack.ID}, access.Targets{UserIDs: []string{uHosting}}, []permissions.Action{permissions.DeploysRead}, access.StateDeny))

	running := &runner.RunningJob{ID: d.ID, Kind: runner.RequestDeploy, Service: stack.Name, TriggeredBy: uOwner, StartedAt: now}
	waiting := runner.QueuedJob{ID: d.ID, Kind: runner.RequestBuild, Service: stack.Name, Target: "m1", TriggeredBy: uOwner, RequestedAt: now}
	svc := runner.NewService(f.store.Runners, busyDispatch{fakeUpgradeDispatch{runners: []runner.RunnerStatus{{RunnerID: "r-1", RunningJob: running}}}, []runner.QueuedJob{waiting}}).
		WithMachines(f.store.Machines).WithGate(f.svc.accessSvc).WithReadableDeploys(f.svc.deploySvc.ReadableIDs)

	for user, reads := range map[string]bool{uOwner: true, uShipper: true, uHosting: false} {
		wantRunning, wantWaiting := running, waiting
		if !reads {
			wantRunning = &runner.RunningJob{Kind: runner.RequestDeploy, StartedAt: now, OtherStack: true}
			wantWaiting = runner.QueuedJob{Kind: runner.RequestBuild, Target: "m1", RequestedAt: now, OtherStack: true}
		}
		runners, err := svc.ListRunners(as(user))
		require.NoError(t, err)
		require.Len(t, runners, 1, user)
		assert.Equal(t, wantRunning, runners[0].RunningJob, user)
		queue, err := svc.ListQueue(as(user))
		require.NoError(t, err)
		assert.Equal(t, []runner.QueuedJob{wantWaiting}, queue, user)

		out, err := tool(t, runner.MCPTools(svc), "machine_list").Call(as(user), json.RawMessage(`{}`))
		require.NoError(t, err)
		answer, err := json.Marshal(out)
		require.NoError(t, err)
		for _, secret := range []string{stack.Name, d.ID, uOwner} {
			assert.Equal(t, reads, strings.Contains(string(answer), secret), "%s sees %q in machine_list", user, secret)
		}
	}
}
