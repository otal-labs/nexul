package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
)

func newDNSWireStore(t *testing.T) *storage.Store {
	t.Helper()
	return storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
}

// A fresh instance has no project, and its gateway stack needs none.
func TestDNSProvisioner_RetryUpdatesTheStack(t *testing.T) {
	t.Parallel()
	s := newDNSWireStore(t)
	deploySvc := deploy.NewService(s.Deploys, s.Stacks, s.Services, deployProjectStore{projects: s.Projects})
	prov := dnsProvisioner{deploy: deploySvc}
	spec := dns.AgentSpec{
		Target: "box", Name: "nexul-proxy", Strategy: "run", DockerNetwork: "nexul_proxy",
		Image: "traefik:v3", Ports: []string{"80:80"}, Env: map[string]string{"A": "1"},
	}

	first, err := prov.Provision(t.Context(), spec)
	require.NoError(t, err)
	spec.Env = map[string]string{"A": "2"}
	spec.Mounts = []string{"nexul-traefik-acme:/letsencrypt"}
	second, err := prov.Provision(t.Context(), spec)
	require.NoError(t, err, "a deploy still pending is not an error")

	assert.Equal(t, first.ServiceID, second.ServiceID)
	stack, err := deploySvc.GetStack(t.Context(), first.ServiceID)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"A": "2"}, stack.Env)
	assert.Equal(t, []string{"nexul-traefik-acme:/letsencrypt"}, stack.Mounts)
	assert.Empty(t, stack.ProjectID)
}

// A gateway named after a project's stack must not take that stack over: only the instance's own stacks are reused.
func TestDNSProvisioner_AProjectsStackOfTheSameNameIsRefused(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO projects (id, name, position, workspace_id, created_at, updated_at) VALUES ('p-1', 'Shop', 5, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	deploySvc := deploy.NewService(s.Deploys, s.Stacks, s.Services, deployProjectStore{projects: s.Projects})
	api, err := deploySvc.CreateStack(t.Context(), deploy.Stack{ProjectID: "p-1", Name: "api", Machine: "box", Strategy: "run", DockerNetwork: "shop_default", Ports: []string{"8080:8080"}}, nil)
	require.NoError(t, err)

	_, err = dnsProvisioner{deploy: deploySvc}.Provision(t.Context(), dns.AgentSpec{
		Target: "box", Name: "api", Strategy: "run", DockerNetwork: "acme_net", Image: "traefik:v3", Ports: []string{"80:80"},
	})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	kept, err := deploySvc.GetStack(t.Context(), api.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"8080:8080"}, kept.Ports, "the project's stack is left as it was")
}

// A gateway of one name on two machines is two stacks: a retry on the second machine finds the second.
func TestDNSProvisioner_ARetryReusesTheStackOnItsOwnMachine(t *testing.T) {
	t.Parallel()
	s := newDNSWireStore(t)
	prov := dnsProvisioner{deploy: deploy.NewService(s.Deploys, s.Stacks, s.Services, deployProjectStore{projects: s.Projects})}
	spec := dns.AgentSpec{Target: "box", Name: "nexul-proxy", Strategy: "run", DockerNetwork: "nexul_proxy", Image: "traefik:v3"}
	first, err := prov.Provision(t.Context(), spec)
	require.NoError(t, err)

	spec.Target = "other-box"
	second, err := prov.Provision(t.Context(), spec)
	require.NoError(t, err)
	retried, err := prov.Provision(t.Context(), spec)
	require.NoError(t, err)

	assert.NotEqual(t, first.ServiceID, second.ServiceID)
	assert.Equal(t, second.ServiceID, retried.ServiceID)
}

func TestDNSInstancePlacement(t *testing.T) {
	t.Parallel()
	t.Run("no instance runner is invalid", func(t *testing.T) {
		s := newDNSWireStore(t)
		_, err := dnsInstancePlacement{runners: s.Runners, machines: s.Machines}.InstanceMachine(t.Context())
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("an instance runner that never connected is invalid", func(t *testing.T) {
		s := newDNSWireStore(t)
		require.NoError(t, s.Runners.Create(t.Context(), &runner.Runner{ID: "r1", Name: "instance", CreatedAt: time.Now()}))
		_, err := dnsInstancePlacement{runners: s.Runners, machines: s.Machines}.InstanceMachine(t.Context())
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("the instance runner's machine", func(t *testing.T) {
		s := newDNSWireStore(t)
		require.NoError(t, s.Machines.Create(t.Context(), &runner.Machine{ID: "m1", Name: "box", FirstSeen: time.Now(), LastSeen: time.Now()}))
		require.NoError(t, s.Runners.Create(t.Context(), &runner.Runner{ID: "r1", Name: "instance", MachineID: "m1", CreatedAt: time.Now()}))
		p := dnsInstancePlacement{runners: s.Runners, machines: s.Machines}
		machine, err := p.InstanceMachine(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "box", machine)
	})
}
