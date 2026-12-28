package pairing

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// newOrderShareFixture is u1 with their desk, and a client's PC its owner shares with u1 under held.
func newOrderShareFixture(t *testing.T, held permissions.Set) (*placementFixture, *fakeBus) {
	t.Helper()
	bus := &fakeBus{}
	f := newPlacementFixture(t)
	f.svc.bus = bus
	f.add(t, "desk", nil)
	f.add(t, "client-pc", func(c *Computer) { c.UserID = "u-client" })
	f.svc.computerAccess = fakeGate{owner: "u-client", held: map[string]permissions.Set{"u1": held}}
	return f, bus
}

func landsOn(t *testing.T, f *placementFixture) string {
	t.Helper()
	target, err := f.svc.PreviewTarget(t.Context(), "u1", "proj-1", false, "", "")
	require.NoError(t, err)
	return target.Computer.ID
}

func TestAddToOrder_ASharedComputerFirstInTheOrderTakesTheRun(t *testing.T) {
	t.Parallel()
	f, bus := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	assert.Equal(t, "desk", landsOn(t, f), "shared alone, it takes none of their runs")

	require.NoError(t, f.svc.AddToOrder(t.Context(), "u1", "client-pc"))
	assert.Equal(t, "desk", landsOn(t, f), "added last, it waits behind the desk")

	require.NoError(t, f.svc.MoveComputer(t.Context(), "u1", "client-pc", 0))
	assert.Equal(t, "client-pc", landsOn(t, f))
	one := PlacementChangedEvent{UserID: "u1", MembersOnly: true}
	assert.Equal(t, []PlacementChangedEvent{one, one}, bus.placements, "adding and moving each wake the waiting runs")

	require.NoError(t, f.svc.RemoveFromOrder(t.Context(), "u1", "client-pc"))
	assert.Equal(t, "desk", landsOn(t, f))
	require.ErrorIs(t, f.svc.RemoveFromOrder(t.Context(), "u1", "client-pc"), apperrs.ErrNotFound)
}

// Every client shows the order by these places and saves back the whole of it, so a share shown in the wrong one was moved there
// by whoever next moved anything.
func TestListComputers_ASharedComputerKeepsItsPlaceInTheOrder(t *testing.T) {
	t.Parallel()
	f, _ := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	f.repo.sharedWith = map[string][]Computer{"u1": {{ID: "client-pc", UserID: "u-client", Name: "PC", Position: 2, Shared: &SharedComputer{OwnerID: "u-client", InOrder: true}}}}

	cs, err := f.svc.ListComputers(t.Context(), "u1")
	require.NoError(t, err)
	require.Len(t, cs, 2)
	assert.Equal(t, 2, cs[1].Position)
	assert.Empty(t, cs[1].UserID, "and nothing else of its owner's is shown")
}

func TestAddToOrder_NeedsRunAgentsAndSomeoneElsesComputer(t *testing.T) {
	t.Parallel()
	f, _ := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersCommands))

	require.ErrorIs(t, f.svc.AddToOrder(t.Context(), "u1", "client-pc"), apperrs.ErrNotFound, "commands alone never put it in an order")
	require.ErrorIs(t, f.svc.AddToOrder(t.Context(), "u1", "desk"), apperrs.ErrInvalid, "their own is in the order already")
	assert.Empty(t, f.repo.orderShares["u1"])
}

func TestReorderComputers_NamesTheSharedOnesInTheOrderToo(t *testing.T) {
	t.Parallel()
	f, _ := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	require.NoError(t, f.svc.AddToOrder(t.Context(), "u1", "client-pc"))

	require.ErrorIs(t, f.svc.ReorderComputers(t.Context(), "u1", []string{"desk"}), apperrs.ErrInvalid)
	require.NoError(t, f.svc.ReorderComputers(t.Context(), "u1", []string{"client-pc", "desk"}))
	assert.Equal(t, "client-pc", landsOn(t, f))
}

func TestHandleComputerGrantChanged_TakingRunAgentsAwayTakesItOutOfTheOrder(t *testing.T) {
	t.Parallel()
	f, bus := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	require.NoError(t, f.svc.AddToOrder(t.Context(), "u1", "client-pc"))
	require.NoError(t, f.svc.MoveComputer(t.Context(), "u1", "client-pc", 0))
	bus.placements = nil

	f.svc.computerAccess = fakeGate{owner: "u-client", held: map[string]permissions.Set{"u1": permissions.SetOf(permissions.ComputersSee, permissions.ComputersCommands)}}
	assert.Equal(t, "desk", landsOn(t, f), "a share that lost Run agents is passed by at once")
	payload, err := json.Marshal(map[string]any{"computer_id": "client-pc", "user_id": "u1", "permissions": []string{"computers:see", "computers:run_commands"}})
	require.NoError(t, err)
	require.NoError(t, f.svc.HandleComputerGrantChanged(t.Context(), eventbus.Event{Topic: "computer.grant_changed", Payload: payload}))

	assert.Empty(t, f.repo.orderShares["u1"], "and leaves the order for good")
	assert.Equal(t, []PlacementChangedEvent{{UserID: "u1", MembersOnly: true}}, bus.placements)
}

// TestAssignedRun_ASharedComputerRefusingAutoPlays_PassesItOver: nobody at a shared computer chose an assigned run, so its
// owner's switch holds for it; the assigner's own computer with the same switch still takes it, as they chose it.
func TestAssignedRun_ASharedComputerRefusingAutoPlays_PassesItOver(t *testing.T) {
	t.Parallel()
	f, _ := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	require.NoError(t, f.svc.AddToOrder(t.Context(), "u1", "client-pc"))
	require.NoError(t, f.svc.MoveComputer(t.Context(), "u1", "client-pc", 0))
	for _, id := range []string{"client-pc", "desk"} {
		c := f.repo.computers[id]
		c.AutoPlaysOff = true
		f.repo.computers[id] = c
	}

	assigned, err := f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Assigned: true})
	require.NoError(t, err)
	assert.Equal(t, "desk", assigned.Computer.ID, "the assigner's own computer takes it")
	assert.Equal(t, []PassOver{{ComputerID: "client-pc", Name: "client-pc", Why: PassOverNoAutoPlays, Text: "client-pc takes no auto plays"}}, assigned.PassedOver)

	pressed, err := f.svc.PreviewRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1"})
	require.NoError(t, err)
	assert.Equal(t, "client-pc", pressed.Computer.ID, "a run someone presses still goes first in the order")
}

func TestListsProject_AComputerSharedForRuns_SaysWhenAFolderIsGone(t *testing.T) {
	t.Parallel()
	f, _ := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	f.exch.ListProjectsFn = listsT3Projects("t3-kept", "t3-gone")
	f.exch.GoneFolders = map[string]bool{"t3-gone": true}

	gone, err := f.svc.ListsProject(t.Context(), "u1", "client-pc", "t3-gone")
	require.NoError(t, err, "a run there starts through the share, so its folder is checked through it too")
	assert.False(t, gone)
	kept, err := f.svc.ListsProject(t.Context(), "u1", "client-pc", "t3-kept")
	require.NoError(t, err)
	assert.True(t, kept)

	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) { return nil, errBoom }
	_, err = f.svc.ListsProject(t.Context(), "u1", "client-pc", "t3-kept")
	require.Error(t, err, "a computer that does not answer says nothing about its folders")
}

// TestHandler_Resolve_SaysWhetherTheComputerIsShared: the presence map lists the caller's own computers only, so a client
// needs to know which answer it covers; the flag says no more of the computer than that.
func TestHandler_Resolve_SaysWhetherTheComputerIsShared(t *testing.T) {
	t.Parallel()
	f, _ := newOrderShareFixture(t, permissions.SetOf(permissions.ComputersSee, permissions.ComputersAgents))
	stop := func(id string) {
		c := f.repo.computers[id]
		c.Facts.T3.State = "not_running"
		f.repo.computers[id] = c
	}
	resolve := func() map[string]any {
		rec := doRequest(NewHandler(f.svc).Routes(), http.MethodGet, "/api/pairing/resolve?project_id=proj-1", "u1", nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "u-client", "it never says whose the computer is")
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return map[string]any{"ok": body["ok"], "computer_id": body["computer_id"], "reason": body["reason"], "shared": body["shared"]}
	}

	assert.Equal(t, map[string]any{"ok": true, "computer_id": "desk", "reason": nil, "shared": false}, resolve())
	stop("desk")
	assert.Equal(t, map[string]any{"ok": false, "computer_id": nil, "reason": "offline", "shared": false}, resolve(), "their own computer alone")

	require.NoError(t, f.svc.AddToOrder(t.Context(), "u1", "client-pc"))
	assert.Equal(t, map[string]any{"ok": true, "computer_id": "client-pc", "reason": nil, "shared": true}, resolve())
	stop("client-pc")
	assert.Equal(t, map[string]any{"ok": false, "computer_id": nil, "reason": "no_computer_ready", "shared": true}, resolve(), "both away")
	delete(f.repo.computers, "desk")
	assert.Equal(t, map[string]any{"ok": false, "computer_id": nil, "reason": "offline", "shared": true}, resolve(), "the shared one alone")
}
