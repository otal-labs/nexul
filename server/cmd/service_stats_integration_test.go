package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
)

// TestServiceStats_AMachineRunnersSampleReachesTheStacksStatsForItsReadersOnly: the sample a runner's socket publishes
// lands in the stack whose container it names, and the stack's stats route shows it to whoever reads the stack.
func TestServiceStats_AMachineRunnersSampleReachesTheStacksStatsForItsReadersOnly(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		db := migrated.DB(t)
		store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
		t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
		cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: "0123456789abcdef0123456789abcdef"}
		svc := wireCoreServices(cfg, store, []byte("0123456789abcdef0123456789abcdef"), bus, logger)
		wireDomainEventSubscriptions(context.Background(), bus, svc)
		f := seedPermFixture(t, db, svc, store)
		ctx := context.Background()
		require.NoError(t, store.Services.Create(ctx, &deploy.Container{ID: "c-web", StackID: f.stack, Name: "web", ContainerName: "web"}))
		h := deploy.NewHandler(svc.deploySvc).Routes()
		get := func(user string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/stacks/"+f.stack+"/stats?hours=1", nil).WithContext(as(user)))
			return rec
		}

		require.NoError(t, bus.Publish(ctx, runner.TopicMachineMetrics, runner.MachineMetricsEvent{
			MachineID: "m-m1", Machine: "m1", Sample: runner.HostSample{DiskUsed: 1, DiskTotal: 2},
			Stats: []runner.ContainerStat{{Name: "web", CPUMillicores: 420, MemoryUsed: 64 << 20, MemoryLimit: 1 << 30}},
		}))

		synctest.Wait()
		rec := get(uReader)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var stats deploy.StackStats
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stats))
		require.Len(t, stats.Services, 1)
		cpu := stats.Services[0].CPUMillicores
		require.NotNil(t, cpu[len(cpu)-1], "the sample lands in the current minute")
		assert.EqualValues(t, 420, *cpu[len(cpu)-1])
		assert.NotEqual(t, http.StatusOK, get(uPlain).Code, "a member who cannot read the stack cannot read its stats")
	})
}
