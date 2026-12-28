package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/workspace"
)

func TestDeployProjectStore_LinkRepo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, s.Projects.Create(ctx, &workspace.Project{ID: "p-other", WorkspaceID: "workspace-default", Name: "Other", Prefix: "OT", CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	store := deployProjectStore{projects: s.Projects}

	require.NoError(t, store.LinkRepo(ctx, "project-general", "acme", "app"))
	require.NoError(t, store.LinkRepo(ctx, "project-general", "acme", "app"), "re-linking to the same project is a no-op")
	require.NoError(t, store.LinkRepo(ctx, "project-general", "Acme", "App"), "a host's names ignore capitals")

	err := store.LinkRepo(ctx, "p-other", "acme", "app")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrConflict))
	assert.Contains(t, err.Error(), "already belongs to another project")
}

func TestDeployProjectStore_ARepositoryInOtherCapitals_IsTheProjectsOwn(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	withMachineM1(t, f)

	stack, err := f.svc.deploySvc.CreateStack(as(uOwner), deploy.Stack{
		Name: "storefront", ProjectID: pGeneral, Machine: "m1", Strategy: deploy.StrategyRun, DockerNetwork: "net",
		BuildSource: &deploy.BuildSource{RepoOwner: "Acme", RepoName: "App", Branch: "main", Dockerfile: "Dockerfile"},
	}, nil)
	require.NoError(t, err)

	assert.Equal(t, "acme/app", stack.BuildSource.RepoOwner+"/"+stack.BuildSource.RepoName, "the spelling a push finds it by")
}

func TestDeployProjectStore_IsTestsRepo(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	store := deployProjectStore{projects: s.Projects}
	require.NoError(t, store.LinkRepo(ctx, "project-general", "acme", "app"))
	require.NoError(t, s.Projects.AddRepo(ctx, "project-general",
		workspace.RepoRef{Owner: "acme", Name: "e2e", FullName: "acme/e2e", ConnectorID: "github", Role: workspace.RepoRoleTests}))

	tests, err := store.IsTestsRepo(ctx, "acme", "e2e")
	require.NoError(t, err)
	assert.True(t, tests)
	tests, err = store.IsTestsRepo(ctx, "acme", "app")
	require.NoError(t, err)
	assert.False(t, tests, "a linked repository is an app repository")
	tests, err = store.IsTestsRepo(ctx, "acme", "unlinked")
	require.NoError(t, err)
	assert.False(t, tests)
}
