package deploy_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

type topicBus struct{ topics []string }

func (b *topicBus) Publish(_ context.Context, topic string, payload any) error {
	raw, err := json.Marshal(payload)
	b.topics = append(b.topics, topic+" "+string(raw))
	return err
}

func seedStatsStack(t *testing.T, store *storage.Store, id, slug, machine string, services ...string) {
	t.Helper()
	now := time.Now().UTC()
	require.NoError(t, store.Stacks.Create(t.Context(), &deploy.Stack{
		ID: id, Name: slug, Slug: slug, Machine: machine, Strategy: deploy.StrategyCompose, CreatedAt: now, UpdatedAt: now,
	}))
	for _, name := range services {
		require.NoError(t, store.Services.Create(t.Context(), &deploy.Container{ID: id + "-" + name, StackID: id, Name: name, ContainerName: slug + "-" + name + "-1"}))
	}
}

func machineSample(t *testing.T, machine string, stats ...map[string]any) eventbus.Event {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"machine_id": "m-" + machine, "machine": machine, "sample": map[string]any{"disk_used": 1, "disk_total": 2}, "stats": stats})
	require.NoError(t, err)
	return eventbus.Event{Topic: deploy.TopicRunnerMachineMetrics, Payload: raw}
}

func stat(name string, cpu, mem int64) map[string]any {
	return map[string]any{"name": name, "cpu_millicores": cpu, "memory_used": mem, "memory_limit": 1000}
}

// TestHandleMachineStats_StoresEachServiceOfTheMachinesStacksAndTheReadMarksItsDeploys feeds one machine's minute: a
// service's replicas add up, a container no stack on that machine holds is dropped, each stack gets one live frame, and
// the read returns the series with the deploys of its range.
func TestHandleMachineStats_StoresEachServiceOfTheMachinesStacksAndTheReadMarksItsDeploys(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	bus := &topicBus{}
	svc.SetStats(store.ServiceStats, bus)
	seedStatsStack(t, store, "stack-shop", "shop", "box", "web", "db")
	seedStatsStack(t, store, "stack-blog", "blog", "box", "web")
	seedStatsStack(t, store, "stack-edge", "edge", "edge", "web")
	now := time.Now().UTC()
	for _, d := range []struct {
		id  string
		age time.Duration
	}{{"dep-old", 3 * time.Hour}, {"dep-new", 10 * time.Minute}} {
		require.NoError(t, store.Deploys.Create(t.Context(), &deploy.Deploy{
			ID: d.id, StackID: "stack-shop", Service: "shop", Status: deploy.StatusHealthy, Strategy: deploy.StrategyCompose,
			Ref: "main", CreatedAt: now.Add(-d.age), UpdatedAt: now.Add(-d.age),
		}))
	}

	require.NoError(t, svc.HandleMachineStats(t.Context(), machineSample(t, "box",
		stat("shop-web-1", 500, 100), stat("shop-web-2", 250, 50), stat("shop-db-1", 10, 400),
		stat("blog-web-1", 1, 1), stat("edge-web-1", 7, 7), stat("acme-postgres", 999, 999))))

	assert.Len(t, bus.topics, 2, "one frame per stack written, none per container")
	got, err := svc.StackStatsOf(t.Context(), &deploy.Stack{ID: "stack-shop"}, 1)
	require.NoError(t, err)
	assert.Equal(t, 60, got.StepSeconds)
	require.Len(t, got.Services, 2)
	db, web := got.Services[0], got.Services[1]
	assert.Equal(t, "web", web.Service)
	assert.EqualValues(t, 750, *web.CPUMillicores[len(web.CPUMillicores)-1], "replicas add up")
	assert.EqualValues(t, 150, *web.MemoryUsed[len(web.MemoryUsed)-1])
	assert.EqualValues(t, 2000, web.MemoryLimit)
	assert.EqualValues(t, 400, *db.MemoryUsed[len(db.MemoryUsed)-1])
	assert.Nil(t, db.MemoryUsed[0], "a minute nobody sampled is a gap, not zero")
	require.Len(t, got.Deploys, 1, "only the deploys inside the range are marked")
	assert.Equal(t, "dep-new", got.Deploys[0].ID)
	edge, err := svc.StackStatsOf(t.Context(), &deploy.Stack{ID: "stack-edge"}, 1)
	require.NoError(t, err)
	assert.Empty(t, edge.Services, "a stack on another machine takes nothing from this one's containers")

	week, err := svc.StackStatsOf(t.Context(), &deploy.Stack{ID: "stack-shop"}, 168)
	require.NoError(t, err)
	assert.Equal(t, 30*60, week.StepSeconds, "a week reads 15-minute slots, folded to at most 360 points")
	assert.Len(t, week.Services[0].CPUMillicores, 336)
}

func TestHandleMachineStats_ABadPayloadIsFatalAndAnOldRunnersSampleStoresNothing(t *testing.T) {
	store := openStore(t)
	svc := newService(t, store)
	svc.SetStats(store.ServiceStats, &topicBus{})
	seedStatsStack(t, store, "stack-shop", "shop", "box", "web")

	err := svc.HandleMachineStats(t.Context(), eventbus.Event{Topic: deploy.TopicRunnerMachineMetrics, Payload: []byte(`{"stats":"x"}`)})
	assert.ErrorIs(t, err, apperrs.ErrFatal)
	require.NoError(t, svc.HandleMachineStats(t.Context(), machineSample(t, "box")))
	got, err := svc.StackStatsOf(t.Context(), &deploy.Stack{ID: "stack-shop"}, 24)
	require.NoError(t, err)
	assert.Empty(t, got.Services)
	_, err = svc.StackStatsOf(t.Context(), &deploy.Stack{ID: "stack-shop"}, 169)
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}
