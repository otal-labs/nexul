package runner

import (
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renamed is a server with the machines edge and spare, a runner of each, and their machines' use-cases.
func renamed(t *testing.T, repo Repo, records *fakeRunnerRepo) (*Handler, func(id, name string)) {
	t.Helper()
	records.enrolled("r-edge", "edge-1", "edge")
	records.enrolled("r-spare", "spare-1", "spare")
	for _, name := range []string{"edge", "spare"} {
		require.NoError(t, records.machines.Update(t.Context(), "m-"+name, MachinePatch{StackRoot: "/srv/" + name}))
	}
	h := newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.Machines = records.machines })
	svc := NewService(repo, h).WithMachines(records.machines)
	return h, func(id, name string) {
		_, err := svc.UpdateMachine(t.Context(), id, MachinePatch{Name: name})
		assert.NoError(t, err)
	}
}

func deployTo(id, machine string) DeployRequestedEvent {
	return DeployRequestedEvent{ID: id, Kind: RequestDeploy, Service: id, StackSlug: id, Image: "api:1", Target: machine}
}

func TestHandler_ARenamedMachine_KeepsItsRunner(t *testing.T) {
	repo := newFakeRunnerRepo()
	h, rename := renamed(t, repo, repo)
	srv := serveRunners(t, h)
	dial := func(id string) *websocket.Conn {
		conn, _, err := dialRunner(t.Context(), srv, "nxr_"+id, "?version=dev")
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		return conn
	}
	gets := func(conn *websocket.Conn, id, root string) {
		t.Helper()
		f := readFrame(t, conn, 30*time.Second)
		require.Equal(t, id, f.ID)
		require.Equal(t, root, f.StackRoot)
		require.NoError(t, conn.Write(t.Context(), websocket.MessageText, mustJSON(t, Frame{Type: FrameDeployResult, ID: id, Status: DeployStatusHealthy})))
	}

	h.queue(deployTo("waits-for-an-offline-runner", "edge"))
	rename("m-edge", "north")
	edge := dial("r-edge")
	gets(edge, "waits-for-an-offline-runner", "/srv/edge")

	spare := dial("r-spare")
	eventually(t, 30*time.Second, func() bool { return h.MachineOnline("north") && h.MachineOnline("spare") })
	rename("m-edge", "between")
	rename("m-spare", "north")
	rename("m-edge", "spare")
	assert.False(t, h.MachineOnline("between"))
	for id, to := range map[string]string{"after-a-swap-spare": "spare", "after-a-swap-north": "north"} {
		h.queue(deployTo(id, to))
		h.wakeIdle(to)
	}
	gets(edge, "after-a-swap-spare", "/srv/edge")
	gets(spare, "after-a-swap-north", "/srv/spare")

	rename("m-spare", "between")
	rename("m-edge", "edge")
	h.queue(deployTo("renamed-back", "edge"))
	h.wakeIdle("edge")
	gets(edge, "renamed-back", "/srv/edge")
}

// The name read as the connection opened is old by the time it joins, and nothing would tell it so again.
func TestHandler_AMachineRenamedWhileItsRunnerConnects_KeepsIt(t *testing.T) {
	for _, when := range []string{"before it joins", "as it joins"} {
		t.Run(when, func(t *testing.T) {
			repo := &joinRepo{fakeRunnerRepo: newFakeRunnerRepo()}
			h, rename := renamed(t, repo, repo.fakeRunnerRepo)
			hook := func() { rename("m-edge", "north") }
			repo.before = map[int32]func(){2: hook}
			if when == "as it joins" {
				repo.before, repo.after = nil, map[int32]func(){2: hook}
			}
			conn, _, err := dialRunner(t.Context(), serveRunners(t, h), "nxr_r-edge", "?version=dev")
			require.NoError(t, err)
			defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
			eventually(t, 30*time.Second, func() bool { return h.MachineOnline("north") })
		})
	}
}

// What a runner is at, or is being asked, when its machine is renamed still belongs to that machine.
func TestHandler_MachineRenamed_CarriesWorkInHand(t *testing.T) {
	repo := newFakeRunnerRepo()
	h, rename := renamed(t, repo, repo)
	c := &runnerConn{id: "r-edge", machine: "edge", machineID: "m-edge"}
	other := &runnerConn{id: "r-other", machine: "edge", machineID: "m-edge"}
	h.conns[c.id], h.conns[other.id] = c, other

	h.teardowns[teardownKey{"edge", "shop"}] = &heldTeardown{conn: c, until: time.Now().Add(time.Hour), asked: 1}
	prepared := deployTo("prepared", "edge")
	h.queue(prepared)
	rename("m-edge", "north")
	assert.False(t, h.claim(other, prepared), "its frame was made for the old name")
	now := h.Queue()[0]
	assert.Equal(t, "north", now.Target)
	assert.True(t, h.claim(other, deployTo("prepared", "north")))

	h.queue(deployTo("shop", "north"))
	other.setJob(nil, time.Time{})
	_, _, ok := taken(t, h, other)
	assert.False(t, ok, "another runner still removes the containers of that name")

	c.setJob(&DeployRequestedEvent{ID: "built-elsewhere", Target: "spare", BuildOn: "north"}, time.Now())
	h.deleting[teardownKey{"north", "blog"}] = true
	rename("m-edge", "edge")
	assert.Equal(t, "edge", c.jobSnapshot().BuildOn)
	assert.True(t, h.deleting[teardownKey{"edge", "blog"}], "no deploy takes that name while its stack's end is handled")
	h.letGo(teardownKey{"north", "blog"})
	assert.Empty(t, h.deleting)

	h.queue(deployTo("asked-just-before", "north"))
	queued := h.Queue()
	assert.Equal(t, "edge", queued[len(queued)-1].Target)
}
