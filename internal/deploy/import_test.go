package deploy

import (
	"context"
	"errors"
	"maps"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// fakeMachineLookup is an in-memory deploy.MachineLookup for import tests.
type fakeMachineLookup struct {
	names map[string]string
}

func (f fakeMachineLookup) MachineName(_ context.Context, id string) (string, error) {
	name, ok := f.names[id]
	if !ok {
		return "", apperrs.ErrNotFound
	}
	return name, nil
}

func (f fakeMachineLookup) Machines(context.Context) ([]MachineRef, error) {
	out := make([]MachineRef, 0, len(f.names))
	for id, name := range f.names {
		out = append(out, MachineRef{ID: id, Name: name})
	}
	return out, nil
}

func (f fakeMachineLookup) Named(_ context.Context, name string) (bool, error) {
	return slices.Contains(slices.Collect(maps.Values(f.names)), name), nil
}

func (f fakeMachineLookup) FirstSeen(context.Context, string) (time.Time, error) {
	return time.Time{}, nil
}

// fakeMachineDiscoverer is an in-memory deploy.MachineDiscoverer for import tests.
type fakeMachineDiscoverer struct {
	containers []DiscoveredContainer
	err        error
}

func (f fakeMachineDiscoverer) DiscoverContainers(context.Context, string) ([]DiscoveredContainer, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.containers, nil
}

func newImportTestService(discovered []DiscoveredContainer) (*Service, *fakeStackRepo, *fakeContainerRepo) {
	stacks := newFakeStackRepo()
	containers := newFakeContainerRepo()
	stacks.containers = containers
	s := NewService(newFakeRepo(), stacks, containers, newFakeProjects())
	s.now = func() time.Time { return time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC) }
	s.SetMachineLookup(fakeMachineLookup{names: map[string]string{"m-1": "prod"}})
	s.SetMachineDiscoverer(fakeMachineDiscoverer{containers: discovered})
	return s, stacks, containers
}

func TestImport_CreatesOneStackPerComposeProjectWithObservedFacts(t *testing.T) {
	s, stacks, containers := newImportTestService([]DiscoveredContainer{
		{Name: "myapp-web-1", Project: "myapp", Image: "nginx:latest", Status: "running",
			Networks: []ImportNetwork{{Name: "myapp_default", Address: "172.20.0.2"}}, Ports: []string{"8080:80/tcp"}},
		{Name: "myapp-db-1", Project: "myapp", Image: "postgres:16", Status: "running"},
	})

	result, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID: "proj-1",
		Stacks:    []ImportStackGroup{{Project: "myapp", Containers: []string{"myapp-web-1", "myapp-db-1"}}},
	})
	require.NoError(t, err)
	require.Len(t, result.Stacks, 1)

	stack := result.Stacks[0]
	assert.Equal(t, "myapp", stack.Slug)
	assert.Equal(t, "prod", stack.Machine)
	assert.Equal(t, StrategyCompose, stack.Strategy)
	assert.False(t, stack.Managed, "an imported stack starts unmanaged (issue 08)")
	assert.Equal(t, ErrorRateRule{Percent: 5, Minutes: 5, MinRequests: 20}, stack.ErrorRate, "an imported stack carries the default rule, off")

	stored, err := stacks.GetBySlugAndMachine(context.Background(), "myapp", "prod")
	require.NoError(t, err)
	assert.Equal(t, stack.ID, stored.ID)

	svcs, err := containers.ListByStack(context.Background(), stack.ID)
	require.NoError(t, err)
	require.Len(t, svcs, 2)
	byName := map[string]*Container{}
	for _, c := range svcs {
		byName[c.Name] = c
	}
	web := byName["myapp-web-1"]
	require.NotNil(t, web)
	assert.Equal(t, "nginx:latest", web.Image)
	assert.Equal(t, ServiceStatusRunning, web.Status)
	require.Len(t, web.Networks, 1)
	assert.Equal(t, "172.20.0.2", web.Networks[0].Address)
	assert.Equal(t, []string{"8080:80/tcp"}, web.Ports)
}

func TestImport_StandaloneContainer_CreatesStackOfOne(t *testing.T) {
	s, stacks, containers := newImportTestService([]DiscoveredContainer{
		{Name: "redis-standalone", Image: "redis:7", Status: "running"},
	})

	result, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID:  "proj-1",
		Standalone: []string{"redis-standalone"},
	})
	require.NoError(t, err)
	require.Len(t, result.Stacks, 1)
	assert.Equal(t, "redis-standalone", result.Stacks[0].Slug)

	stored, err := stacks.GetBySlugAndMachine(context.Background(), "redis-standalone", "prod")
	require.NoError(t, err)
	svcs, err := containers.ListByStack(context.Background(), stored.ID)
	require.NoError(t, err)
	require.Len(t, svcs, 1)
	assert.Equal(t, "redis:7", svcs[0].Image)
}

// Gateways are only echoed back as "recognised, not adopted" (issue 08, ticket 14: dns owns gateway records).
// fakeGatewayAdopter records the adoption it was asked for and answers with a fixed outcome.
type fakeGatewayAdopter struct {
	in  *AdoptGatewayInput
	out *AdoptedGateway
	err error
}

func (f *fakeGatewayAdopter) AdoptTunnelGateway(_ context.Context, in AdoptGatewayInput) (*AdoptedGateway, error) {
	f.in = &in
	if f.err != nil {
		return nil, f.err
	}
	return f.out, nil
}

func TestImport_Gateway_AdoptedAsStackAndHandedToDNSWithTargets(t *testing.T) {
	s, stacks, containers := newImportTestService([]DiscoveredContainer{
		{Name: "hello-api", Image: "hello", Status: "running", Networks: []ImportNetwork{{Name: "app_default", Address: "10.0.0.2"}}},
		{Name: "cloudflared-local", Image: "cloudflare/cloudflared:latest", Status: "running", TunnelID: "tun-1",
			Networks: []ImportNetwork{{Name: "app_default"}, {Name: "other_default"}}},
	})
	adopter := &fakeGatewayAdopter{out: &AdoptedGateway{GatewayID: "gw-1", Exposed: []string{"api.example.com"}, Unmatched: []string{"web.example.com"}}}
	s.SetGatewayAdopter(adopter)

	result, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID:  "proj-1",
		Standalone: []string{"hello-api"},
		Gateways:   []string{"cloudflared-local"},
	})
	require.NoError(t, err)
	require.Len(t, result.Stacks, 2, "the gateway container is adopted as a stack-of-one so the canvas has a node for it")
	require.Len(t, result.Gateways, 1)
	assert.Equal(t, GatewayAdoption{Name: "cloudflared-local", GatewayID: "gw-1", Exposed: []string{"api.example.com"}, Unmatched: []string{"web.example.com"}}, result.Gateways[0])

	gwStack, err := stacks.GetBySlugAndMachine(context.Background(), "cloudflared-local", "prod")
	require.NoError(t, err)
	gwRows, err := containers.ListByStack(context.Background(), gwStack.ID)
	require.NoError(t, err)
	apiStack, err := stacks.GetBySlugAndMachine(context.Background(), "hello-api", "prod")
	require.NoError(t, err)
	apiRows, err := containers.ListByStack(context.Background(), apiStack.ID)
	require.NoError(t, err)

	require.NotNil(t, adopter.in)
	assert.Equal(t, "tun-1", adopter.in.TunnelID)
	assert.Equal(t, "prod", adopter.in.Machine)
	assert.Equal(t, gwRows[0].ID, adopter.in.ServiceID, "the gateway backs onto the adopted cloudflared row")
	assert.Equal(t, []string{"app_default", "other_default"}, adopter.in.Networks)
	assert.Equal(t, apiRows[0].ID, adopter.in.Targets["hello-api"], "routes resolve by container name to a services.id")
}

func TestImport_Gateway_FailuresLandOnTheRow(t *testing.T) {
	s, _, _ := newImportTestService([]DiscoveredContainer{
		{Name: "cf-no-token", Image: "cloudflare/cloudflared:latest", Status: "running"},
		{Name: "cf-broken", Image: "cloudflare/cloudflared:latest", Status: "running", TunnelID: "tun-2"},
	})
	s.SetGatewayAdopter(&fakeGatewayAdopter{err: errors.New("invalid: Cloudflare is not connected")})

	result, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID: "proj-1",
		Gateways:  []string{"cf-no-token", "cf-broken"},
	})
	require.NoError(t, err, "a gateway that cannot be adopted must not fail the import")
	require.Len(t, result.Gateways, 2)
	assert.Contains(t, result.Gateways[0].Error, "no tunnel token")
	assert.Contains(t, result.Gateways[1].Error, "Cloudflare is not connected")
	assert.Len(t, result.Stacks, 2, "the containers themselves are still adopted")
}

// Re-import matches the existing stack and container by name, updates observed facts, and never deletes.
func TestImport_ReImport_UpdatesObservedFactsWithoutDuplicating(t *testing.T) {
	s, stacks, containers := newImportTestService([]DiscoveredContainer{
		{Name: "myapp-web-1", Project: "myapp", Image: "nginx:1.25", Status: "running"},
	})
	first, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID: "proj-1",
		Stacks:    []ImportStackGroup{{Project: "myapp", Containers: []string{"myapp-web-1"}}},
	})
	require.NoError(t, err)
	firstStackID := first.Stacks[0].ID

	svcsBefore, err := containers.ListByStack(context.Background(), firstStackID)
	require.NoError(t, err)
	require.Len(t, svcsBefore, 1)
	firstContainerID := svcsBefore[0].ID

	// Second discovery run reports a new image tag on the same container name.
	s.discoverer = fakeMachineDiscoverer{containers: []DiscoveredContainer{
		{Name: "myapp-web-1", Project: "myapp", Image: "nginx:1.26", Status: "running"},
	}}
	second, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID: "proj-1",
		Stacks:    []ImportStackGroup{{Project: "myapp", Containers: []string{"myapp-web-1"}}},
	})
	require.NoError(t, err)
	require.Len(t, second.Stacks, 1)
	assert.Equal(t, firstStackID, second.Stacks[0].ID, "re-import must reuse the same stack, not duplicate it")

	all, err := stacks.ListByProject(context.Background(), "proj-1")
	require.NoError(t, err)
	assert.Len(t, all, 1, "re-import must never create a duplicate stack")

	svcsAfter, err := containers.ListByStack(context.Background(), firstStackID)
	require.NoError(t, err)
	require.Len(t, svcsAfter, 1, "re-import must never create a duplicate container")
	assert.Equal(t, firstContainerID, svcsAfter[0].ID)
	assert.Equal(t, "nginx:1.26", svcsAfter[0].Image)
}

// A machine is shared by projects, so what another project's stack has there is never taken into this one, by the stack's
// name or by a container's, and a refused import leaves nothing behind.
func TestImport_TakesNothingAnotherProjectHas(t *testing.T) {
	project := func(project string, names ...string) ImportStackGroup {
		return ImportStackGroup{Project: project, Containers: names}
	}
	tests := []struct {
		name string
		req  ImportRequest
		want error
	}{
		{"its stack's name", ImportRequest{Stacks: []ImportStackGroup{project("free", "free-1"), project("api", "new-1")}}, apperrs.ErrConflict},
		{"its stack's name, by a lone container", ImportRequest{Standalone: []string{"api"}}, apperrs.ErrConflict},
		{"its container, in a stack of another name", ImportRequest{Stacks: []ImportStackGroup{project("mine", "api-web-1")}}, apperrs.ErrConflict},
		{"its container, alone", ImportRequest{Standalone: []string{"api-web-1"}}, apperrs.ErrConflict},
		{"its container, as a gateway", ImportRequest{Gateways: []string{"api-web-1"}}, apperrs.ErrConflict},
		{"the instance's gateway, into a project", ImportRequest{Standalone: []string{"edge"}}, apperrs.ErrConflict},
		{"the instance's gateway, as a gateway again", ImportRequest{Gateways: []string{"edge"}}, nil},
		{"its own container and stack again", ImportRequest{Stacks: []ImportStackGroup{project("own", "own-1")}}, nil},
		{"a closed copy's container, in a stack of another name", ImportRequest{Stacks: []ImportStackGroup{project("mine", "shop-x-web-1")}}, apperrs.ErrConflict},
		{"a closed copy's container, alone", ImportRequest{Standalone: []string{"shop-x-web-1"}}, apperrs.ErrConflict},
		{"a closed copy that has not reported yet, in a stack of another name", ImportRequest{Stacks: []ImportStackGroup{project("mine", "shop-x")}}, apperrs.ErrConflict},
		{"a closed copy's container into the copy", ImportRequest{Stacks: []ImportStackGroup{project("shop-x", "shop-x-web-1")}}, nil},
		{"the names another machine's stack has", ImportRequest{Stacks: []ImportStackGroup{project("far", "far-1")}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, stacks, containers := newImportTestService(nil)
			for _, st := range []Stack{
				{ID: "s-api", ProjectID: "proj-2", Name: "api", Slug: "api", Machine: "prod"}, {ID: "s-edge", Name: "edge", Slug: "edge", Machine: "prod"},
				{ID: "s-own", ProjectID: "proj-1", Name: "own", Slug: "own", Machine: "prod"}, {ID: "s-far", ProjectID: "proj-2", Name: "far", Slug: "far", Machine: "staging"},
				{ID: "s-copy", ProjectID: "proj-1", Name: "shop-x", Slug: "shop-x", Machine: "prod", DerivedFrom: "s-shop", RequireLogin: true},
			} {
				require.NoError(t, stacks.Create(t.Context(), &st))
			}
			for stack, name := range map[string]string{"s-api": "api-web-1", "s-edge": "edge", "s-own": "own-1", "s-far": "far-1", "s-copy": "shop-x-web-1"} {
				require.NoError(t, containers.Upsert(t.Context(), &Container{ID: "c-" + name, StackID: stack, Name: name, ContainerName: name}))
			}
			tt.req.ProjectID = "proj-1"

			_, err := s.Import(t.Context(), "m-1", tt.req)

			require.ErrorIs(t, err, tt.want)
			if tt.want == nil {
				return
			}
			all, err := stacks.ListByProject(t.Context(), "")
			require.NoError(t, err)
			assert.Len(t, all, 5, "no stack is made before the refusal")
			theirs, err := containers.ListByStack(t.Context(), "s-api")
			require.NoError(t, err)
			assert.Len(t, theirs, 1)
		})
	}
}

func TestImport_MissingProjectID_ReturnsInvalid(t *testing.T) {
	s, _, _ := newImportTestService(nil)
	_, err := s.Import(context.Background(), "m-1", ImportRequest{})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrInvalid))
}

func TestImport_Unconfigured_ReturnsConflict(t *testing.T) {
	s := NewService(newFakeRepo(), newFakeStackRepo(), newFakeContainerRepo(), newFakeProjects())
	_, err := s.Import(context.Background(), "m-1", ImportRequest{ProjectID: "proj-1"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrConflict))
}

func TestImport_UnknownMachine_Errors(t *testing.T) {
	s, _, _ := newImportTestService(nil)
	_, err := s.Import(context.Background(), "missing", ImportRequest{ProjectID: "proj-1"})
	require.Error(t, err)
}

// adoptedEvents returns the payloads of every service.created event the stack repo enqueued.
func adoptedEvents(t *testing.T, stacks *fakeStackRepo) []StackEvent {
	t.Helper()
	var out []StackEvent
	for _, evt := range stacks.outbox {
		if evt.Topic != TopicStackCreated {
			continue
		}
		payload, ok := evt.Payload.(StackEvent)
		require.True(t, ok, "service.created payload must be a StackEvent")
		out = append(out, payload)
	}
	return out
}

func TestImport_PublishesStackCreatedWithAdoptedRows(t *testing.T) {
	s, stacks, containers := newImportTestService([]DiscoveredContainer{
		{Name: "myapp-web-1", Project: "myapp", Image: "nginx:1.25", Status: "running", Networks: []ImportNetwork{{Name: "myapp_default", Address: "172.20.0.2"}}},
		{Name: "myapp-db-1", Project: "myapp", Image: "postgres:16", Status: "exited"},
	})
	res, err := s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID: "proj-1",
		Stacks:    []ImportStackGroup{{Project: "myapp", Containers: []string{"myapp-web-1", "myapp-db-1"}}},
	})
	require.NoError(t, err)

	events := adoptedEvents(t, stacks)
	require.Len(t, events, 1, "one service.created per adopted stack, published after the rows exist")
	assert.Equal(t, res.Stacks[0].ID, events[0].Stack.ID)
	require.Len(t, events[0].Services, 2, "the payload must carry the adopted containers, or the topology anchors nothing")

	rows, err := containers.ListByStack(context.Background(), res.Stacks[0].ID)
	require.NoError(t, err)
	byID := map[string]*Container{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	for _, svc := range events[0].Services {
		stored, ok := byID[svc.ID]
		require.True(t, ok, "payload ids must be the stored row ids")
		assert.Equal(t, stored.Status, svc.Status)
		assert.Equal(t, stored.Networks, svc.Networks)
	}
}

func TestImport_ReImport_PublishesOnlyNewlyAdoptedContainers(t *testing.T) {
	s, stacks, _ := newImportTestService([]DiscoveredContainer{
		{Name: "myapp-web-1", Project: "myapp", Image: "nginx:1.25", Status: "running"},
	})
	req := ImportRequest{
		ProjectID: "proj-1",
		Stacks:    []ImportStackGroup{{Project: "myapp", Containers: []string{"myapp-web-1"}}},
	}
	_, err := s.Import(context.Background(), "m-1", req)
	require.NoError(t, err)

	// Same selection again: nothing new was adopted, so no event.
	_, err = s.Import(context.Background(), "m-1", req)
	require.NoError(t, err)
	require.Len(t, adoptedEvents(t, stacks), 1)

	// A container that joined the compose project since: only it rides the event.
	s.discoverer = fakeMachineDiscoverer{containers: []DiscoveredContainer{
		{Name: "myapp-web-1", Project: "myapp", Image: "nginx:1.25", Status: "running"},
		{Name: "myapp-worker-1", Project: "myapp", Image: "myapp/worker", Status: "running"},
	}}
	_, err = s.Import(context.Background(), "m-1", ImportRequest{
		ProjectID: "proj-1",
		Stacks:    []ImportStackGroup{{Project: "myapp", Containers: []string{"myapp-web-1", "myapp-worker-1"}}},
	})
	require.NoError(t, err)
	events := adoptedEvents(t, stacks)
	require.Len(t, events, 2)
	require.Len(t, events[1].Services, 1)
	assert.Equal(t, "myapp-worker-1", events[1].Services[0].Name)
}

// TestImport_RefusesContainersGroupedByHand: a runner would take none of them for the stack's own.
func TestImport_RefusesContainersGroupedByHand(t *testing.T) {
	s, stacks, _ := newImportTestService([]DiscoveredContainer{
		{Name: "shop-web-1", Project: "shop", Status: "running"},
		{Name: "lonely", Status: "running"},
	})
	for name, want := range map[string]string{"shop-web-1": `in the compose project "shop"`, "lonely": "import it as standalone"} {
		_, err := s.Import(t.Context(), "m-1", ImportRequest{ProjectID: "proj-1", Stacks: []ImportStackGroup{{Project: "mine", Containers: []string{name}}}})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, want)
	}
	_, err := stacks.GetBySlugAndMachine(t.Context(), "mine", "prod")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "nothing is written")
}

// yieldingContainers lets another caller go on while an import saves what it found.
type yieldingContainers struct{ *fakeContainerRepo }

func (y yieldingContainers) Upsert(ctx context.Context, c *Container) error {
	runtime.Gosched()
	return y.fakeContainerRepo.Upsert(ctx, c)
}

// TestImport_WhileTheStackIsChanged_KeepsTheChange: an import of one more container saves the whole stack, so a variable set at
// that moment must be in what it saves.
func TestImport_WhileTheStackIsChanged_KeepsTheChange(t *testing.T) {
	for range 50 {
		s, stacks, containers := newImportTestService([]DiscoveredContainer{
			{Name: "shop-web-1", Project: "shop", Image: "nginx:latest", Status: "running"},
			{Name: "shop-db-1", Project: "shop", Image: "postgres:16", Status: "running"},
		})
		projects := newFakeProjects()
		projects.exists["proj-1"] = true
		s.projects = projects
		adopt := func(name string) (*ImportResult, error) {
			return s.Import(t.Context(), "m-1", ImportRequest{ProjectID: "proj-1", Stacks: []ImportStackGroup{{Project: "shop", Containers: []string{name}}}})
		}
		first, err := adopt("shop-web-1")
		require.NoError(t, err)
		id := first.Stacks[0].ID
		s.services = yieldingContainers{containers}
		var wg sync.WaitGroup
		wg.Go(func() {
			_, err := adopt("shop-db-1")
			assert.NoError(t, err)
		})
		wg.Go(func() {
			_, err := s.ChangeStack(t.Context(), id, func(cur Stack) (Stack, error) {
				cur.Env = map[string]string{"KEY": "value"}
				return cur, nil
			})
			assert.NoError(t, err)
		})
		wg.Wait()
		got, err := stacks.GetByID(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, map[string]string{"KEY": "value"}, got.Env, "the variable answered as saved")
	}
}
