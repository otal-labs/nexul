package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestDeploy_ARepositoryThatWentToAnotherWorkspaceBuildsNoStackHere: the clone token is minted for whoever the repository
// belongs to now, so a stack left naming it would run another workspace's code. In the same workspace it goes on.
func TestDeploy_ARepositoryThatWentToAnotherWorkspaceBuildsNoStackHere(t *testing.T) {
	parallel(t)
	f := newArchiveFixture(t)
	withMachineM1(t, f.permFixture)
	d, owner := f.svc.deploySvc, as(uOwner)
	shop := workspace.RepoRef{Owner: "acme", Name: "shop", FullName: "acme/shop", ConnectorID: "github", Role: workspace.RepoRoleApp}
	attach := func(projectID string) {
		t.Helper()
		require.NoError(t, f.store.Projects.AddRepo(t.Context(), projectID, shop))
	}
	attach(pGeneral)
	stack, err := d.CreateStack(owner, deploy.Stack{
		ProjectID: pGeneral, Name: "storefront", Machine: "m1", Strategy: deploy.StrategyCompose, ComposePath: "compose.yml",
		BuildSource:       &deploy.BuildSource{RepoOwner: "acme", RepoName: "shop", Branch: "main", ComposePath: "compose.yml"},
		BranchDeployRules: []deploy.BranchDeployRule{{Pattern: "main", DockerNetwork: "edge"}},
	}, nil)
	require.NoError(t, err)
	push := func(sha string) {
		t.Helper()
		payload, err := json.Marshal(deploy.PushTrigger{Owner: "acme", Repo: "shop", Branch: "main", SHA: sha})
		require.NoError(t, err)
		require.NoError(t, d.HandlePush(t.Context(), eventbus.Event{ID: "ev-" + sha, Payload: payload}))
	}
	built := func() int {
		t.Helper()
		var n int
		require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM deploys WHERE stack_id = ?`, stack.ID).Scan(&n))
		_, err := f.db.Exec(`UPDATE deploys SET status = 'healthy' WHERE stack_id = ?`, stack.ID)
		require.NoError(t, err)
		return n
	}
	push("s1")
	require.Equal(t, 1, built())

	other, err := f.svc.workspaceSvc.Create(owner, wsDefault, "Shop", "SHOP", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Projects.RemoveRepo(t.Context(), "acme", "shop"))
	attach(other.ID)
	push("s2")
	require.Equal(t, 2, built(), "another project of the workspace")

	require.NoError(t, f.store.Projects.RemoveRepo(t.Context(), "acme", "shop"))
	attach(f.ticket.ProjectID)
	push("s3")
	assert.Equal(t, 2, built(), "a push to what is another workspace's now")
	_, err = d.Deploy(owner, deploy.DeployRequest{StackID: stack.ID, Ref: "main"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "acme/shop belongs to another workspace now")
	assert.Equal(t, 2, built())
}
