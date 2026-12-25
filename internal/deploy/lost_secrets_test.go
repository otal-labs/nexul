package deploy_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// An instance restored without its old auth-secret file has stacks whose variables no longer open. They stay on the page
// and can be edited, but nothing starts without its variables until they are entered again.
func TestAStackWhoseVariablesAreLost_OpensAndIsEdited_ButDeploysOnlyOnceTheyAreEnteredAgain(t *testing.T) {
	t.Parallel()
	ctx, db := t.Context(), migrated.DB(t)
	before := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	variables := map[string]string{"API_KEY": "acme-api-key-0001"}
	rules := []deploy.BranchDeployRule{{Pattern: "feature/*", Overrides: map[string]string{"REGION": "eu"}}}
	stack := seedStack(t, before)
	stack.Env, stack.BranchDeployRules = variables, rules
	require.NoError(t, before.Stacks.Update(ctx, stack))
	svc := newService(t, storage.New(db, []byte("fedcba9876543210fedcba9876543210")))
	image := deploy.DeployRequest{StackID: stack.ID, Image: "ghcr.io/acme/api:v1"}

	listed, err := svc.ListStacks(ctx, stack.ProjectID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Empty(t, listed[0].Env)

	_, err = svc.Deploy(ctx, image)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	require.ErrorContains(t, err, "enter them again")
	_, err = svc.ServiceLogs(ctx, stack.ID, "api", 10, false)
	require.ErrorContains(t, err, "enter them again", "the values a line may hold could not be masked")

	renamed := *listed[0]
	renamed.Name = "api two"
	renamed.EnvLost, renamed.RulesLost = false, false // as the browser sends a stack back
	_, err = svc.UpdateStack(ctx, renamed)
	require.NoError(t, err)
	stored, err := before.Stacks.GetByID(ctx, stack.ID)
	require.NoError(t, err)
	assert.Equal(t, "api two", stored.Name)
	assert.Equal(t, variables, stored.Env, "the old auth-secret file, once back, still opens them")
	assert.Equal(t, "eu", stored.BranchDeployRules[0].Overrides["REGION"])

	tools := deploy.MCPTools(svc)
	update := tools[slices.IndexFunc(tools, func(tool mcptool.Tool) bool { return tool.Name == "stack_update" })]
	_, err = update.Call(ctx, json.RawMessage(`{"id":"`+stack.ID+`","env":{"set":{"LOG":"debug"}}}`))
	require.ErrorContains(t, err, "enter them again", "a patch would have stored LOG as all it has")

	renamed.Env = map[string]string{}
	_, err = svc.UpdateStack(ctx, renamed)
	require.NoError(t, err)
	emptied, err := svc.GetStack(ctx, stack.ID)
	require.NoError(t, err)
	assert.False(t, emptied.EnvLost, "saved with none on purpose, it runs with none")
	require.NoError(t, before.Stacks.Update(ctx, stored))

	renamed.Env = map[string]string{"API_KEY": "acme-api-key-0002"}
	_, err = svc.UpdateStack(ctx, renamed)
	require.NoError(t, err)
	d, err := svc.Deploy(ctx, image)
	require.NoError(t, err)
	env, err := svc.EnvOf(ctx, d.ID)
	require.NoError(t, err)
	assert.Equal(t, renamed.Env, env)
}
