package deploy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// No deploy or delete of a compose stack removes a single container of its name, nor the other way round, so what a stack
// started would run on for ever once it changed.
func TestUpdateStack_TheStrategyIsFixedOnceSomethingHasStarted(t *testing.T) {
	deployed := func(ended deploy.Status, logged ...deploy.LogLine) func(*testing.T, *storage.Store, *deploy.Service, *deploy.Stack) {
		return func(t *testing.T, store *storage.Store, svc *deploy.Service, stack *deploy.Stack) {
			d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stack.ID, Image: "web:1"})
			require.NoError(t, err)
			require.NoError(t, store.Deploys.AppendLogLines(t.Context(), d.ID, logged))
			if ended != "" {
				require.NoError(t, store.Deploys.UpdateStatus(t.Context(), d.ID, ended))
			}
		}
	}
	for name, tt := range map[string]struct {
		before func(*testing.T, *storage.Store, *deploy.Service, *deploy.Stack)
		fixed  bool
	}{
		"never deployed":                     {func(*testing.T, *storage.Store, *deploy.Service, *deploy.Stack) {}, false},
		"a deploy that failed at its build":  {deployed(deploy.StatusFailed, deploy.LogLine{Phase: "build", Text: "docker run is not a build step"}), false},
		"one that failed with its container": {deployed(deploy.StatusFailed, deploy.LogLine{Phase: "deploy", Text: "docker run --name web web:1"}), true},
		"one that failed with its project":   {deployed(deploy.StatusFailed, deploy.LogLine{Phase: "deploy", Text: "docker compose -p web up -d --remove-orphans"}), true},
		"a deploy under way":                 {deployed(""), true},
		"a healthy one":                      {deployed(deploy.StatusHealthy), true},
		"only a branch copy has deployed": {func(t *testing.T, store *storage.Store, svc *deploy.Service, stack *deploy.Stack) {
			made := *stack
			made.ID, made.Name, made.Slug, made.DerivedFrom, made.Branch = "", "web-feature", "", stack.ID, "feature"
			branchCopy, err := svc.CreateStack(t.Context(), made, nil)
			require.NoError(t, err)
			deployed(deploy.StatusHealthy)(t, store, svc, branchCopy)
		}, true},
	} {
		for from, to := range map[deploy.Strategy]deploy.Strategy{deploy.StrategyRun: deploy.StrategyCompose, deploy.StrategyCompose: deploy.StrategyRun} {
			t.Run(name+", from "+string(from), func(t *testing.T) {
				store := openStore(t)
				svc := newService(t, store)
				stack, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: "project-general", Machine: "prod-1", Name: "web", Strategy: from, DockerNetwork: "web"}, nil)
				require.NoError(t, err)
				tt.before(t, store, svc, stack)

				fixed, err := svc.StrategyFixed(t.Context(), stack.ID)
				require.NoError(t, err)
				assert.Equal(t, tt.fixed, fixed, "the browser says so before anybody tries")
				changed := *stack
				changed.Strategy = to
				_, err = svc.UpdateStack(t.Context(), changed)
				stored, readErr := svc.GetStack(t.Context(), stack.ID)
				require.NoError(t, readErr)
				if !tt.fixed {
					require.NoError(t, err)
					assert.Equal(t, to, stored.Strategy)
					return
				}
				require.ErrorIs(t, err, apperrs.ErrConflict)
				require.ErrorContains(t, err, "Make a new stack, move the hostnames to it, then delete this one")
				assert.Equal(t, from, stored.Strategy)
				changed.Strategy, changed.Ports = from, []string{"8080:80"}
				_, err = svc.UpdateStack(t.Context(), changed)
				require.NoError(t, err, "anything else still changes")
			})
		}
	}
}
