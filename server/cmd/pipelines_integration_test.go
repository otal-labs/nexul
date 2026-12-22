package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// TestPipeline_OnATicketMovedToAnotherWorkspaceIsItsPeoplesToCancel: none of its plays run there and it keeps every other
// pipeline off the ticket, so whoever may change the ticket where it is now ends it.
func TestPipeline_OnATicketMovedToAnotherWorkspaceIsItsPeoplesToCancel(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	owner, now := as(uOwner), time.Now()
	globex, err := f.svc.tenancySvc.Create(owner, uOwner, "Globex")
	require.NoError(t, err)
	shop, err := f.svc.workspaceSvc.Create(owner, globex.ID, "Shop", "SHOP", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: "role-shop", WorkspaceID: globex.ID, Name: "Shop", Permissions: permissions.SetOf(permissions.TicketsRead, permissions.TicketsWrite), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: uOutsider, WorkspaceID: globex.ID, RoleID: "role-shop", CreatedAt: now}))
	seedRow(t, f.db, "permission_overwrites", map[string]any{"resource_type": "project", "resource_id": shop.ID, "target": "role", "role_id": "role-shop", "allow": `["projects:open"]`, "deny": `[]`})
	seedRow(t, f.db, "pipeline_runs", map[string]any{"id": "run-1", "pipeline_id": "p-1", "name": "Ship it", "workspace_id": "workspace-default", "ticket_id": f.ticket.ID, "person_id": uWriter,
		"steps": `[{"kind":"gate","name":"Look"}]`, "state": "waiting"})
	runner := plays.NewRunner(plays.RunnerConfig{
		Plays: f.store.Plays, Trails: f.store.PlayTrails, Queue: f.store.PlayQueue, Pipelines: f.store.Pipelines, Roles: gateRoles{f.store.Roles}, Perm: f.svc.accessSvc, Facts: playsFacts{store: f.store},
		Targets:  playsTargetReader{tickets: f.svc.ticketsSvc, workspace: f.svc.workspaceSvc},
		Projects: playsProjectLookup{memoriesProjectLookup{projects: f.store.Projects}}, Threads: playsThreads{svc: f.svc.chatSvc},
	})
	_, err = runner.CancelPipeline(identitytest.OwnDevice(signedIn(uOutsider)), "run-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "before the move the ticket is not theirs to see")

	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, f.ticket.ID, shop.ID))
	run, err := runner.PipelineOn(signedIn(uOutsider), f.ticket.ID)
	require.NoError(t, err)
	assert.True(t, run.CanDecide, "a gate that names no role is decided by whoever may change the ticket")
	run, err = runner.CancelPipeline(identitytest.OwnDevice(signedIn(uOutsider)), "run-1")
	require.NoError(t, err)
	assert.Equal(t, plays.PipelineCancelled, run.State)
}
