package deploy_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
)

// leftRig is the stack api and the machines alpha, beta and gamma it moves between; its runner says it stopped api-web-1.
type leftRig struct {
	t         *testing.T
	store     *storage.Store
	svc       *deploy.Service
	mu        sync.Mutex
	asked     []string
	offline   map[string]bool
	serves    []string
	lookedFor deploy.LeftContainers
	at        time.Time
}

func (r *leftRig) MayShareDocker(context.Context, string, string) bool { return false }

func (r *leftRig) StopLeft(_ context.Context, from, to, _, slug string, age time.Duration) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.offline[from] || r.offline[to] {
		return "", apperrs.ErrConflict
	}
	if age <= 0 {
		return "", apperrs.ErrInvalid
	}
	r.asked = append(r.asked, from+" now on "+to+": "+slug)
	return "stopped api-web-1", nil
}

func newLeftRig(t *testing.T) *leftRig {
	t.Helper()
	r := &leftRig{t: t, store: openStore(t), offline: map[string]bool{}, at: time.Now().Add(-time.Hour)}
	r.svc = newService(t, r.store)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		require.NoError(t, r.store.Machines.Create(t.Context(), &runner.Machine{ID: "m-" + name, Name: name, FirstSeen: r.at, LastSeen: r.at}))
	}
	seedStack(t, r.store)
	r.svc.SetLeftCopies(r.store.LeftCopies, r, func(_ context.Context, _ string, left deploy.LeftContainers) ([]string, error) {
		// Copies on two machines are looked at side by side.
		r.mu.Lock()
		defer r.mu.Unlock()
		r.lookedFor = left
		return r.serves, nil
	})
	return r
}

// deploys moves the stack to machine and ends a deploy there, and returns what its runners were asked meanwhile.
func (r *leftRig) deploys(id, machine string, status deploy.Status, logged ...string) []string {
	r.t.Helper()
	stack, err := r.store.Stacks.GetByID(r.t.Context(), "svc-1")
	require.NoError(r.t, err)
	stack.Machine = machine
	require.NoError(r.t, r.store.Stacks.Update(r.t.Context(), stack))
	r.at = r.at.Add(time.Minute)
	require.NoError(r.t, r.store.Deploys.Create(r.t.Context(), &deploy.Deploy{
		ID: id, StackID: "svc-1", Service: "api", Target: machine, Strategy: deploy.StrategyCompose, Status: deploy.StatusRunning, CreatedAt: r.at, UpdatedAt: r.at,
	}))
	for _, line := range logged {
		require.NoError(r.t, r.store.Deploys.AppendLogLines(r.t.Context(), id, []deploy.LogLine{{TS: r.at.UnixMilli(), Phase: "deploy", Text: line}}))
	}
	require.NoError(r.t, r.svc.HandleStatusChanged(r.t.Context(), busEvent(r.t, deploy.TopicDeployStatusChanged, deploy.DeployStatusChangedEvent{ID: id, Status: string(status)})))
	return r.answered()
}

func (r *leftRig) answered() []string {
	r.svc.WaitForLeftCopies()
	r.mu.Lock()
	defer r.mu.Unlock()
	asked := r.asked
	r.asked = nil
	return asked
}

func (r *leftRig) runnerConnects() []string {
	r.t.Helper()
	require.NoError(r.t, r.svc.StopLeftCopies(r.t.Context()))
	return r.answered()
}

func (r *leftRig) log(id string) string {
	r.t.Helper()
	lines, err := r.store.Deploys.ListLogLines(r.t.Context(), id, 0)
	require.NoError(r.t, err)
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
	}
	return strings.Join(texts, "\n")
}

func TestLeftCopies_TheFirstHealthyDeployElsewhereStopsThem(t *testing.T) {
	r := newLeftRig(t)
	assert.Empty(t, r.deploys("d1", "alpha", deploy.StatusHealthy))
	assert.Empty(t, r.deploys("d2", "beta", deploy.StatusFailed), "the old copy is all that serves")
	assert.Equal(t, []string{"alpha now on beta: api"}, r.deploys("d3", "beta", deploy.StatusHealthy))
	assert.Equal(t, "On alpha, which the stack moved away from: stopped api-web-1.", r.log("d3"))
	assert.Empty(t, r.deploys("d4", "beta", deploy.StatusHealthy), "only the first one")

	assert.Equal(t, []string{"beta now on alpha: api"}, r.deploys("d5", "alpha", deploy.StatusHealthy), "back again")
	assert.Empty(t, r.runnerConnects())
}

func TestLeftCopies_AnOfflineMachineGetsItWhenItIsBack(t *testing.T) {
	r := newLeftRig(t)
	r.deploys("d1", "alpha", deploy.StatusHealthy)
	r.offline["alpha"] = true
	assert.Empty(t, r.deploys("d2", "beta", deploy.StatusHealthy))
	assert.Contains(t, r.log("d2"), "the old copy goes on running for now")
	said := r.log("d2")
	assert.Empty(t, r.runnerConnects())
	assert.Equal(t, said, r.log("d2"), "said once, however many runners connect")

	assert.Empty(t, r.deploys("d3", "alpha", deploy.StatusFailed))
	r.offline["alpha"] = false
	assert.Empty(t, r.runnerConnects(), "the stack has moved back by then")

	assert.ElementsMatch(t, []string{"alpha now on gamma: api", "beta now on gamma: api"}, r.deploys("d4", "gamma", deploy.StatusHealthy))
	assert.Empty(t, r.runnerConnects())
}

func TestLeftCopies_WhatStillServesOrIsAnothersGoesOn(t *testing.T) {
	r := newLeftRig(t)
	r.deploys("d1", "alpha", deploy.StatusHealthy)
	r.serves = []string{"shop.example.com"}
	assert.Empty(t, r.deploys("d2", "beta", deploy.StatusHealthy))
	assert.Contains(t, r.log("d2"), "visitors still reach it there: shop.example.com")
	assert.Equal(t, deploy.LeftContainers{StackID: "svc-1", Names: []string{"api"}, Prefix: "api-"}, r.lookedFor, "with no container known, any name that may be the stack's counts")
	r.serves = nil

	other := &deploy.Stack{ID: "svc-2", ProjectID: "project-general", Name: "api", Slug: "api", Machine: "alpha", Strategy: deploy.StrategyRun, CreatedAt: r.at, UpdatedAt: r.at}
	require.NoError(t, r.store.Stacks.Create(t.Context(), other))
	assert.Empty(t, r.runnerConnects())
	assert.Contains(t, r.log("d2"), "another stack there is named api now")
	left, err := r.store.LeftCopies.ListLeft(t.Context())
	require.NoError(t, err)
	assert.Empty(t, left)
}

// unreadNames stands for a store that can't say which stack has a name on a machine.
type unreadNames struct{ deploy.StackRepo }

func (unreadNames) GetBySlugAndMachine(context.Context, string, string) (*deploy.Stack, error) {
	return nil, apperrs.Retryable(errors.New("database is locked"))
}

// What is stopped is found by its name, and that may be another stack's by now.
func TestLeftCopies_NothingIsStoppedWhileTheNamesHolderCannotBeRead(t *testing.T) {
	r := newLeftRig(t)
	served := func(context.Context, string, deploy.LeftContainers) ([]string, error) { return nil, nil }
	r.deploys("d1", "alpha", deploy.StatusHealthy)
	reads := r.svc
	r.svc = deploy.NewService(r.store.Deploys, unreadNames{r.store.Stacks}, r.store.Services, &testProjects{store: r.store})
	r.svc.SetLeftCopies(r.store.LeftCopies, r, served)
	assert.Empty(t, r.deploys("d2", "beta", deploy.StatusHealthy))
	r.svc = reads
	assert.Equal(t, []string{"alpha now on beta: api"}, r.runnerConnects())
}

// TestLeftCopies_AMachineWhereNothingStartedIsLeftAlone: a deploy whose build or pull failed there left no container.
func TestLeftCopies_AMachineWhereNothingStartedIsLeftAlone(t *testing.T) {
	r := newLeftRig(t)
	r.deploys("d1", "alpha", deploy.StatusFailed, "docker pull ghcr.io/acme/api:1", "Error: a compose file cannot start up here")
	assert.Empty(t, r.deploys("d2", "beta", deploy.StatusHealthy))
	for i, step := range []string{"docker run --name api acme/api", "docker compose -p api -f compose.yaml up -d --remove-orphans", "start new: docker run --name api-next acme/api"} {
		id := string(rune('a' + i))
		r.deploys(id+"1", "alpha", deploy.StatusFailed, step)
		assert.Equal(t, []string{"alpha now on beta: api"}, r.deploys(id+"2", "beta", deploy.StatusHealthy), step)
	}
}

func TestLeftCopies_WhatIsLookedForInRoutesNamesEveryContainer(t *testing.T) {
	r := newLeftRig(t)
	for _, c := range []*deploy.Container{{ID: "c-web", StackID: "svc-1", Name: "web", ContainerName: "api-web-1", Ports: []string{"8080:80/tcp", "9090/tcp"}}, {ID: "c-db", StackID: "svc-1", Name: "db"}} {
		require.NoError(t, r.store.Services.Create(t.Context(), c))
	}
	r.deploys("d1", "alpha", deploy.StatusHealthy)
	r.deploys("d2", "beta", deploy.StatusHealthy)
	got := r.lookedFor
	assert.ElementsMatch(t, []string{"c-web", "c-db"}, got.RowIDs)
	assert.ElementsMatch(t, []string{"api", "api-web-1"}, got.Names)
	assert.ElementsMatch(t, []string{"api-web-", "api-db-"}, got.Replicas)
	assert.ElementsMatch(t, []string{"web", "db"}, got.Services)
	assert.Equal(t, []string{"8080"}, got.HostPorts)
	assert.Empty(t, got.Prefix)
}
