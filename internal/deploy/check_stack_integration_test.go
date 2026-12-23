package deploy_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// noAim may deploy to no machine.
type noAim struct{ allowGate }

func (noAim) RequireMachineNamed(context.Context, string, permissions.Action) error {
	return apperrs.ErrForbidden
}

// TestCheckStack_RefusesWhatTheWriteWould: a plan's answer and the write's are the same for each stack, and asking writes
// nothing.
func TestCheckStack_RefusesWhatTheWriteWould(t *testing.T) {
	t.Parallel()
	stack := func(change func(*deploy.Stack)) deploy.Stack {
		st := deploy.Stack{ProjectID: "project-general", Name: "worker", Machine: "10.0.0.1:22", Strategy: deploy.StrategyCompose, ComposePath: "/srv/worker/docker-compose.yml"}
		change(&st)
		return st
	}
	for name, tc := range map[string]struct {
		stack deploy.Stack
		gate  deploy.Gate
		want  error
	}{
		"a new stack":                      {stack: stack(func(*deploy.Stack) {})},
		"no name":                          {stack: stack(func(s *deploy.Stack) { s.Name = " " }), want: apperrs.ErrInvalid},
		"a name taken on the machine":      {stack: stack(func(s *deploy.Stack) { s.Name = "API" }), want: apperrs.ErrConflict},
		"the name on another machine":      {stack: stack(func(s *deploy.Stack) { s.Name, s.Machine = "api", "10.0.0.2:22" })},
		"a project that is gone":           {stack: stack(func(s *deploy.Stack) { s.ProjectID = "project-gone" }), want: apperrs.ErrInvalid},
		"someone who may not add one":      {stack: stack(func(*deploy.Stack) {}), gate: episodeGate{refused: []permissions.Action{permissions.StacksWrite}}, want: apperrs.ErrForbidden},
		"a machine they can't aim at":      {stack: stack(func(*deploy.Stack) {}), gate: noAim{}, want: apperrs.ErrForbidden},
		"an edit of the stack itself":      {stack: stack(func(s *deploy.Stack) { s.ID, s.Name = "svc-1", "api" })},
		"an edit to one that is gone":      {stack: stack(func(s *deploy.Stack) { s.ID = "svc-gone" }), want: apperrs.ErrNotFound},
		"an edit into a project gone":      {stack: stack(func(s *deploy.Stack) { s.ID, s.ProjectID = "svc-1", "project-gone" }), want: apperrs.ErrInvalid},
		"an edit to a machine with an api": {stack: stack(func(s *deploy.Stack) { s.ID, s.Name, s.Machine = "svc-1", "api", "10.0.0.3:22" }), want: apperrs.ErrConflict},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := openStore(t)
			svc := newService(t, store)
			svc.SetGate(allowGate{})
			seedStack(t, store)
			_, err := svc.CreateStack(signedIn(), deploy.Stack{ProjectID: "project-general", Name: "api", Machine: "10.0.0.3:22", Strategy: deploy.StrategyCompose, ComposePath: "/srv/api/docker-compose.yml"}, nil)
			require.NoError(t, err)
			if tc.gate != nil {
				svc.SetGate(tc.gate)
			}
			before, err := store.Stacks.ListByProject(t.Context(), "project-general")
			require.NoError(t, err)

			require.ErrorIs(t, svc.CheckStack(signedIn(), tc.stack), tc.want)

			after, err := store.Stacks.ListByProject(t.Context(), "project-general")
			require.NoError(t, err)
			assert.Equal(t, before, after)
			write := func() error {
				if tc.stack.ID == "" {
					_, err := svc.CreateStack(signedIn(), tc.stack, nil)
					return err
				}
				_, err := svc.UpdateStack(signedIn(), tc.stack)
				return err
			}
			require.ErrorIs(t, write(), tc.want)
		})
	}
}

func TestCompleteStack_AddsOnlyTheMissingServicesOfAStackNeverDeployed(t *testing.T) {
	t.Parallel()
	store := openStore(t)
	svc := newService(t, store)
	svc.SetGate(allowGate{})
	seedStack(t, store)
	names := func() []string {
		_, byStack, err := svc.ListStacksWithServices(signedIn(), "project-general")
		require.NoError(t, err)
		out := []string{}
		for _, c := range byStack["svc-1"] {
			out = append(out, c.Name)
		}
		return out
	}
	declared := map[string]deploy.Declared{"web": {}, "db": {}}
	require.NoError(t, store.Services.Create(t.Context(), &deploy.Container{ID: "c-web", StackID: "svc-1", Name: "web"}))
	require.NoError(t, svc.CompleteStack(signedIn(), "svc-1", declared))
	require.NoError(t, svc.CompleteStack(signedIn(), "svc-1", declared))
	assert.ElementsMatch(t, []string{"web", "db"}, names())

	_, err := svc.Deploy(signedIn(), deploy.DeployRequest{StackID: "svc-1", Image: "ghcr.io/acme/api:v1"})
	require.NoError(t, err)
	require.NoError(t, svc.CompleteStack(signedIn(), "svc-1", map[string]deploy.Declared{"cache": {}}))
	assert.ElementsMatch(t, []string{"web", "db"}, names(), "a deployed stack has the ones that run")

	require.ErrorIs(t, svc.CompleteStack(signedIn(), "svc-gone", declared), apperrs.ErrNotFound)
	svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksWrite}})
	require.ErrorIs(t, svc.CompleteStack(signedIn(), "svc-1", declared), apperrs.ErrForbidden)
}
