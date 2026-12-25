package deploy_test

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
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
	return hostSample(t, machine, 0, stats...)
}

// hostSample is a runner's sample from a host with memory bytes of memory, 0 for one that reports none.
func hostSample(t *testing.T, machine string, memory int64, stats ...map[string]any) eventbus.Event {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"machine_id": "m-" + machine, "machine": machine, "sample": map[string]any{"disk_used": 1, "disk_total": 2, "memory_total": memory}, "stats": stats})
	require.NoError(t, err)
	return eventbus.Event{Topic: deploy.TopicRunnerMachineMetrics, Payload: raw}
}

func stat(name string, cpu, mem int64) map[string]any {
	return limited(name, cpu, mem, 1000)
}

func limited(name string, cpu, mem, limit int64) map[string]any {
	return map[string]any{"name": name, "cpu_millicores": cpu, "memory_used": mem, "memory_limit": limit}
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
	// The bubble's clock stands still, so the sample is read back in the minute it was stored in.
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().UTC()
		for _, d := range []struct {
			id  string
			age time.Duration
		}{{"dep-old", 3 * time.Hour}, {"dep-new", 10 * time.Minute}} {
			require.NoError(t, store.Deploys.Create(context.Background(), &deploy.Deploy{
				ID: d.id, StackID: "stack-shop", Service: "shop", Status: deploy.StatusHealthy, Strategy: deploy.StrategyCompose,
				Ref: "main", CreatedAt: now.Add(-d.age), UpdatedAt: now.Add(-d.age),
			}))
		}

		require.NoError(t, svc.HandleMachineStats(context.Background(), machineSample(t, "box",
			stat("shop-web-1", 500, 100), stat("shop-web-2", 250, 50), stat("shop-db-1", 10, 400),
			stat("blog-web-1", 1, 1), stat("edge-web-1", 7, 7), stat("acme-postgres", 999, 999))))

		require.Len(t, bus.topics, 1, "one frame for the machine's minute, none per stack or container")
		assert.Contains(t, bus.topics[0], `"stack_ids":["stack-blog","stack-shop"]`)
		got, err := svc.StackStatsOf(context.Background(), &deploy.Stack{ID: "stack-shop"}, 1)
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
		edge, err := svc.StackStatsOf(context.Background(), &deploy.Stack{ID: "stack-edge"}, 1)
		require.NoError(t, err)
		assert.Empty(t, edge.Services, "a stack on another machine takes nothing from this one's containers")

		week, err := svc.StackStatsOf(context.Background(), &deploy.Stack{ID: "stack-shop"}, 168)
		require.NoError(t, err)
		assert.Equal(t, 30*60, week.StepSeconds, "a week reads 15-minute slots, folded to at most 360 points")
		assert.Len(t, week.Services[0].CPUMillicores, 336)
	})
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

// TestHandleMachineStats_ServicesWithNoLimitShareTheHostsMemoryAsTheirCeiling: a container with no limit of its own
// reports the host's memory, so two replicas and two services of one 32 GB host must never read as 64 or 96 GB.
func TestHandleMachineStats_ServicesWithNoLimitShareTheHostsMemoryAsTheirCeiling(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetStats(store.ServiceStats, &topicBus{})
	seedStatsStack(t, store, "stack-shop", "shop", "box", "web", "db")
	const host = 32 << 30
	_, err := db.Exec(`INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) VALUES ('m-box', 'box', '/data', '', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO machine_metrics (machine_id, minute, disk_used, disk_total, memory_used, memory_total) VALUES ('m-box', 60, 1, 2, 1, ?)`, host)
	require.NoError(t, err)

	// The bubble's clock stands still, so the sample is read back in the minute it was stored in.
	synctest.Test(t, func(t *testing.T) {
		require.NoError(t, svc.HandleMachineStats(context.Background(), hostSample(t, "box", host,
			limited("shop-web-1", 100, 20<<30, host), limited("shop-web-2", 100, 20<<30, host), limited("shop-db-1", 10, 4<<30, host),
			limited("shop-db-2", 10, 1<<60, 1<<62))))

		got, err := svc.StackStatsOf(context.Background(), &deploy.Stack{ID: "stack-shop", Machine: "box"}, 1)
		require.NoError(t, err)
		require.Len(t, got.Services, 2)
		db1, web := got.Services[0], got.Services[1]
		assert.EqualValues(t, host, web.MemoryLimit, "two replicas with no limit share one host, not two")
		assert.EqualValues(t, host, *web.MemoryUsed[len(web.MemoryUsed)-1], "and what they use stops at it")
		assert.EqualValues(t, host, db1.MemoryLimit)
		assert.EqualValues(t, 4<<30, *db1.MemoryUsed[len(db1.MemoryUsed)-1], "a replica past the protocol's bounds adds nothing")
		assert.EqualValues(t, host, got.HostMemory, "the read names the host, the ceiling every service shares")
	})
}

// TestServiceStats_AServiceKeepsTwoHoursOfMinutesAndAWeekOfSlots samples one service every 10 minutes for 8 days:
// minutes older than two hours and slots older than a week are gone, and a day reads 15-minute slots.
func TestServiceStats_AServiceKeepsTwoHoursOfMinutesAndAWeekOfSlots(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetStats(store.ServiceStats, &topicBus{})
	seedStatsStack(t, store, "stack-shop", "shop", "box", "web")
	synctest.Test(t, func(t *testing.T) {
		for range 8*24*6 + 1 {
			require.NoError(t, svc.HandleMachineStats(context.Background(), machineSample(t, "box", stat("shop-web-1", 100, 10))))
			time.Sleep(10 * time.Minute)
		}
		day, err := svc.StackStatsOf(context.Background(), &deploy.Stack{ID: "stack-shop"}, 24)
		require.NoError(t, err)
		assert.Equal(t, 15*60, day.StepSeconds, "a day reads slots, not minutes")
		assert.Len(t, day.Services[0].CPUMillicores, 96)
	})
	count := func(grain int) int {
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM service_stats WHERE grain = ?`, grain).Scan(&n))
		return n
	}
	assert.Equal(t, 13, count(60), "a sample every 10 minutes for the last two hours, the newest included")
	assert.Equal(t, 7*96+1, count(900), "one slot every 15 minutes for the last week, the newest included")
}
