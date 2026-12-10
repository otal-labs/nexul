package runner_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
)

type metricsFixture struct {
	db  *sql.DB
	svc *runner.Service
	bus *syncBus
}

func newMetricsFixture(t *testing.T, machines ...string) *metricsFixture {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	for _, name := range machines {
		require.NoError(t, store.Machines.Create(t.Context(), &runner.Machine{ID: name, Name: name}))
	}
	bus := &syncBus{handlers: map[string][]eventbus.Handler{}}
	svc := runner.NewService(store.Runners, nil).WithMachines(store.Machines).WithMetrics(store.MachineMetrics).
		WithGate(allowGate{}).WithBus(bus)
	return &metricsFixture{db: db, svc: svc, bus: bus}
}

// sample hands the use-case what a runner on machine sent, as the socket handler publishes it.
func (f *metricsFixture) sample(t *testing.T, machine string, diskPercent int64) {
	t.Helper()
	payload, err := json.Marshal(runner.MachineMetricsEvent{MachineID: machine, Sample: runner.HostSample{DiskUsed: diskPercent, DiskTotal: 100, MemoryUsed: 1, MemoryTotal: 2}})
	require.NoError(t, err)
	require.NoError(t, f.svc.HandleMachineMetrics(context.Background(), eventbus.Event{Topic: runner.TopicMachineMetrics, Payload: payload}))
}

func (f *metricsFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.QueryRow(query, args...).Scan(&n))
	return n
}

func TestHandleMachineMetrics_ABadSampleIsFatalAndAnUnknownMachineIsDropped(t *testing.T) {
	f := newMetricsFixture(t)
	err := f.svc.HandleMachineMetrics(t.Context(), eventbus.Event{Topic: runner.TopicMachineMetrics, Payload: []byte(`{"machine_id":"box"}`)})
	assert.ErrorIs(t, err, apperrs.ErrFatal, "a sample without a disk total can never succeed")

	f.sample(t, "gone", 50)
	assert.Zero(t, f.count(t, `SELECT COUNT(*) FROM machine_metrics`), "a machine deleted while its sample was in flight keeps nothing")
}

// TestMachineMetrics_AMachineKeepsOneRowAMinuteForSevenDays feeds two runners' samples into one machine every hour for
// eight days: the second runner replaces its minute instead of adding a row, and the first day is gone at the end.
func TestMachineMetrics_AMachineKeepsOneRowAMinuteForSevenDays(t *testing.T) {
	f := newMetricsFixture(t, "box", "edge")
	synctest.Test(t, func(t *testing.T) {
		for range 8*24 + 1 {
			f.sample(t, "box", 40)
			f.sample(t, "box", 41)
			time.Sleep(time.Hour)
		}
		f.sample(t, "edge", 10)
	})
	assert.Equal(t, 7*24+1, f.count(t, `SELECT COUNT(*) FROM machine_metrics WHERE machine_id = 'box'`), "a sample an hour for the last 7 days, the newest included")
	assert.Equal(t, 1, f.count(t, `SELECT COUNT(*) FROM machine_metrics WHERE machine_id = 'edge'`), "pruning one machine leaves another alone")
	assert.Equal(t, 41, f.count(t, `SELECT MAX(disk_used) FROM machine_metrics WHERE machine_id = 'box'`), "the later runner's sample replaced the minute")
}

// TestDiskRule_OpensAndClosesOneEpisodeOverItsWindow walks the rule: off, nothing happens; on, ten minutes in a row over
// 85% open one episode and more do not open another; a missing minute holds it; ten minutes under close it; switching
// the rule off ends an open one quietly.
func TestDiskRule_OpensAndClosesOneEpisodeOverItsWindow(t *testing.T) {
	f := newMetricsFixture(t, "box")
	ctx := context.Background()
	events := func(topic string) int {
		return f.count(t, `SELECT COUNT(*) FROM outbox WHERE topic = ?`, topic)
	}
	minutes := func(n int, percent int64) {
		for range n {
			f.sample(t, "box", percent)
			time.Sleep(time.Minute)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		minutes(12, 95)
		assert.Zero(t, events(runner.TopicThresholdCrossed), "the rule is off until someone turns it on")

		_, err := f.svc.UpdateMachine(ctx, "box", runner.MachinePatch{DiskAlert: new(true)})
		require.NoError(t, err)
		time.Sleep(time.Minute)
		minutes(9, 95)
		m, err := f.svc.GetMachine(ctx, "box")
		require.NoError(t, err)
		assert.Nil(t, m.DiskAlertSince, "nine minutes over since a missing one is one short")
		minutes(1, 95)
		minutes(5, 96)
		assert.Equal(t, 1, events(runner.TopicThresholdCrossed), "an open episode never opens again")
		m, err = f.svc.GetMachine(ctx, "box")
		require.NoError(t, err)
		require.NotNil(t, m.DiskAlertSince)

		time.Sleep(time.Minute)
		minutes(9, 50)
		assert.Zero(t, events(runner.TopicThresholdRecovered), "a window with a missing minute closes nothing")
		minutes(1, 50)
		assert.Equal(t, 1, events(runner.TopicThresholdRecovered))

		minutes(10, 95)
		require.Equal(t, 2, events(runner.TopicThresholdCrossed))
		m, err = f.svc.UpdateMachine(ctx, "box", runner.MachinePatch{DiskAlert: new(false)})
		require.NoError(t, err)
		assert.Nil(t, m.DiskAlertSince, "switching off ends the episode")
		assert.Equal(t, 1, events(runner.TopicThresholdRecovered), "with no recovery sent: the disk did not recover")
	})

	var payload runner.ThresholdEvent
	var raw []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? ORDER BY created_at LIMIT 1`, runner.TopicThresholdCrossed).Scan(&raw))
	require.NoError(t, json.Unmarshal(raw, &payload))
	assert.Equal(t, "box", payload.MachineName)
	assert.Equal(t, 95.0, payload.UsedPercent)
	assert.Equal(t, runner.DiskLimitPercent, payload.LimitPercent)
}

// TestMachineMetrics_ReadsTheRangeAsSlotsOfTheirWorstMinute: a day is a slot a minute with the gaps left null, a week
// is folded into slots of seven minutes each holding its highest reading, and a range past a week is refused.
func TestMachineMetrics_ReadsTheRangeAsSlotsOfTheirWorstMinute(t *testing.T) {
	f := newMetricsFixture(t, "box")
	ctx := context.Background()
	synctest.Test(t, func(t *testing.T) {
		f.sample(t, "box", 30)
		time.Sleep(2 * time.Minute)
		f.sample(t, "box", 60)
		time.Sleep(time.Minute)
		f.sample(t, "box", 40)

		day, err := f.svc.MachineMetrics(ctx, "box", 24)
		require.NoError(t, err)
		require.Len(t, day.DiskUsedPercent, 24*60)
		tail := day.DiskUsedPercent[len(day.DiskUsedPercent)-4:]
		assert.Equal(t, []*float64{new(30.0), nil, new(60.0), new(40.0)}, tail)
		assert.Equal(t, 50.0, *day.MemoryUsedPercent[len(day.MemoryUsedPercent)-1])
		assert.Equal(t, int64(40), day.Latest.DiskUsed)
		assert.Equal(t, time.Now().UTC().Truncate(time.Minute).Add(time.Minute), day.From.Add(time.Duration(len(day.DiskUsedPercent))*time.Minute), "the last slot is the current minute")

		week, err := f.svc.MachineMetrics(ctx, "box", 7*24)
		require.NoError(t, err)
		assert.Equal(t, 7*60, week.StepSeconds)
		assert.Len(t, week.DiskUsedPercent, 24*60)
		assert.Equal(t, 60.0, *week.DiskUsedPercent[len(week.DiskUsedPercent)-1], "a slot reads its worst minute")
	})
	_, err := f.svc.MachineMetrics(ctx, "box", 7*24+1)
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.svc.MachineMetrics(ctx, "ghost", 24)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestMachineMetricsHTTP_ReadsTheChartAndSwitchesTheRule drives the two routes the web app uses.
func TestMachineMetricsHTTP_ReadsTheChartAndSwitchesTheRule(t *testing.T) {
	f := newMetricsFixture(t, "box")
	f.sample(t, "box", 70)
	srv := httptest.NewServer(runner.NewHTTPHandler(f.svc).Routes())
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/machines/box/metrics?hours=week")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	req, err := http.NewRequest(http.MethodPatch, srv.URL+"/api/machines/box", strings.NewReader(`{"disk_alert":true}`))
	require.NoError(t, err)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	var m runner.Machine
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&m))
	require.NoError(t, resp.Body.Close())
	assert.True(t, m.DiskAlert)
	assert.Equal(t, "box", m.Name, "a patch of the switch alone keeps the name")

	resp, err = http.Get(srv.URL + "/api/machines/box/metrics")
	require.NoError(t, err)
	var chart runner.MachineMetrics
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&chart))
	require.NoError(t, resp.Body.Close())
	assert.Len(t, chart.DiskUsedPercent, 24*60, "a day when the query names no range")
	assert.Equal(t, 70.0, *chart.DiskUsedPercent[len(chart.DiskUsedPercent)-1])
	assert.True(t, chart.DiskAlert)
}
