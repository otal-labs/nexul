package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/runner"
)

// requestedBus keeps the runner handler's deploy.requested consumer, so a test hands it an outbox row as the relay does.
type requestedBus struct {
	logsBus
	requested eventbus.Handler
}

func (b *requestedBus) Subscribe(_ context.Context, topic string, h eventbus.Handler) error {
	if topic == runner.TopicDeployRequested {
		b.requested = h
	}
	return nil
}

// plainRecords is a DNS provider with no record yet that takes every new one.
type plainRecords struct{ dns.DNSProvider }

func (plainRecords) ListRecords(context.Context, string) ([]dns.Record, error) { return nil, nil }

func (plainRecords) CreateRecord(_ context.Context, _ string, in dns.RecordInput) (*dns.Record, error) {
	return &dns.Record{ID: "rec-" + in.Name, Name: in.Name, Type: in.Type, Content: in.Content}, nil
}

func (plainRecords) DeleteRecord(context.Context, string, string) error { return nil }

// twoStacksNamedAPI seeds alice's stack api on m2, the older one, with a hostname from before exposures named their
// container, and bob's stack api on m1; each machine has a gateway.
func twoStacksNamedAPI(t *testing.T) permFixture {
	t.Helper()
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	for _, s := range []struct {
		id, project, machine, password string
		age                            time.Duration
	}{{"stack-alice", pGeneral, "m2", "alice-password", time.Hour}, {"stack-bob", "", "m1", "bob-password", time.Minute}} {
		at := now.Add(-s.age)
		require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: s.id, ProjectID: s.project, Name: "api", Slug: "api", Machine: s.machine,
			Strategy: deploy.StrategyRun, Env: map[string]string{"DB_PASSWORD": s.password}, CreatedAt: at, UpdatedAt: at}))
		require.NoError(t, f.store.Services.Create(ctx, &deploy.Container{ID: "ctr-" + s.id, StackID: s.id, Name: "api", ContainerName: "api", Status: deploy.ServiceStatusRunning}))
		require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-" + s.machine, Kind: dns.GatewayProxy, Machine: s.machine, DockerNetwork: "edge-" + s.machine,
			ServerAddress: "192.0.2.1", ZoneID: "z1", Zone: "example.com", CreatedAt: now, UpdatedAt: now}))
	}
	require.NoError(t, f.store.DNS.SaveExposure(ctx, dns.Exposure{ID: "exp-alice", GatewayID: "gw-m2", Hostname: "api.example.com", Service: "api", Port: 80, CreatedAt: now, UpdatedAt: now}))
	return f
}

func TestTwoStacksOfOneName_ADeployCarriesItsOwnEnvironment(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	ctx := t.Context()
	bus := &requestedBus{}
	handler := runner.NewHandler(runner.HandlerConfig{Bus: bus, Repo: f.store.Runners, Machines: f.store.Machines,
		Envs: runnerEnvLookupAdapter{deploy: f.svc.deploySvc}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	require.NoError(t, handler.Subscribe(ctx))
	bobs := connectFakeRunner(t, f.store, handler)

	d, err := f.svc.deploySvc.Deploy(as(uOwner), deploy.DeployRequest{StackID: "stack-bob", Image: "bob/api:1"})
	require.NoError(t, err)
	var payload []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? AND json_extract(payload, '$.id') = ?`, deploy.TopicDeployRequested, d.ID).Scan(&payload))
	require.NoError(t, bus.requested(ctx, eventbus.Event{ID: "ev-1", Topic: deploy.TopicDeployRequested, Payload: json.RawMessage(payload)}))

	select {
	case got := <-bobs.assigned:
		assert.Equal(t, d.ID, got.ID)
		assert.Equal(t, map[string]string{"DB_PASSWORD": "bob-password"}, got.Env)
	case <-time.After(loopWait):
		t.Fatal("the runner on m1 was never assigned the deploy")
	}
}

func TestTwoStacksOfOneName_DeletingOneKeepsTheOthersHostname(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	for _, m := range []string{"m1", "m2"} {
		require.NoError(t, f.store.Machines.Create(t.Context(), &runner.Machine{ID: "machine-" + m, Name: m, FirstSeen: time.Now(), LastSeen: time.Now()}))
	}

	require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-bob"))
	_, err := f.store.DNS.GetExposure(t.Context(), "exp-alice")
	require.NoError(t, err, "alice's hostname stays")

	require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-alice"))
	_, err = f.store.DNS.GetExposure(t.Context(), "exp-alice")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "and goes with alice's own stack")
}

func TestTwoStacksOfOneName_ARulesHostnameReplacesOnlyItsOwnStacks(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	ctx := t.Context()
	dnsSvc := dns.NewService(dns.Config{Repo: f.store.DNS, Provider: plainRecords{}, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc}})
	bob, err := f.store.Stacks.GetByID(ctx, "stack-bob")
	require.NoError(t, err)

	for _, hostname := range []string{"old.example.com", "staging.example.com", "staging.example.com"} {
		require.NoError(t, deployExposureAdapter{dns: dnsSvc}.EnsureExposure(ctx, hostname, bob, 8080, "edge-m1"))
	}

	exps, err := f.store.DNS.ListExposures(ctx)
	require.NoError(t, err)
	got := map[string]string{}
	for _, e := range exps {
		got[e.Hostname] = e.GatewayID + " " + e.ServiceID
	}
	assert.Equal(t, map[string]string{"api.example.com": "gw-m2 ", "staging.example.com": "gw-m1 ctr-stack-bob"}, got)
}

func TestTwoStacksOfOneName_AnExposureByNameTakesTheGatewaysMachineOrIsRefused(t *testing.T) {
	t.Parallel()
	f := twoStacksNamedAPI(t)
	dnsSvc := dns.NewService(dns.Config{Repo: f.store.DNS, Provider: plainRecords{}, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc}})
	in := dns.CreateExposureInput{Hostname: "bob.example.com", Service: "api", Port: 8080, ZoneID: "z1", Zone: "example.com"}

	_, err := dnsSvc.CreateExposure(t.Context(), in)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the name alone picks neither")

	in.GatewayID = "gw-m1"
	e, err := dnsSvc.CreateExposure(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, "ctr-stack-bob", e.ServiceID)

	in.Service, in.Hostname, in.GatewayID = "web", "web.example.com", "gw-m2"
	require.NoError(t, f.store.Services.Create(t.Context(), &deploy.Container{ID: "ctr-web", StackID: f.stack, Name: "web", ContainerName: "web"}))
	_, err = dnsSvc.CreateExposure(t.Context(), in)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, `runs on machine "m1", gateway gw-m2 is on "m2"`)
}

// The deploy's end comes after its stack is gone: the cancel the deletion brings, or a result that was on its way. An end
// that cannot land leaves the deploy active for good.
func TestDeleteStack_WhileItDeploys_TheDeployStillEnds(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]runner.DeployStatusChangedEvent{
		"cancelled": {Status: runner.DeployStatusFailed, Error: runner.DeployErrorCancelled},
		"went live": {Status: runner.DeployStatusHealthy, Services: []runner.ObservedService{{Name: "api", ContainerName: "api", Status: "running"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := twoStacksNamedAPI(t)
			ctx := t.Context()
			require.NoError(t, f.store.Machines.Create(ctx, &runner.Machine{ID: "machine-m1", Name: "m1", FirstSeen: time.Now(), LastSeen: time.Now()}))
			d, err := f.svc.deploySvc.Deploy(as(uOwner), deploy.DeployRequest{StackID: "stack-bob", Image: "bob/api:1"})
			require.NoError(t, err)
			require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-bob"))
			end.ID = d.ID
			payload, err := json.Marshal(end)
			require.NoError(t, err)

			ev := eventbus.Event{ID: "ev-end", Payload: payload}
			require.NoError(t, topologyDeployStatusHandler(f.svc.deploySvc, f.svc.topoSvc)(ctx, ev))
			require.NoError(t, exposureReconcileHandler(f.svc.deploySvc, f.svc.dnsSvc)(ctx, ev))
			got, err := f.store.Deploys.GetByID(ctx, d.ID)
			require.NoError(t, err)
			assert.Equal(t, end.Status, string(got.Status))
		})
	}
}
