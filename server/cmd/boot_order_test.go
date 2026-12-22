package main

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// A deploy requested before a restart is relayed at boot; the runner handler must be listening by then, or the
// event goes to nobody and the deploy stays pending.
func TestBoot_TheRunnerHandlerListensBeforeTheRelayRuns(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'api', 'api', 'box', 'run', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, created_at, updated_at) VALUES ('d-1', 's-1', 'api', 'box', 'api:1', 'pending', 'run', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published) VALUES ('row-1', 'deploy.requested', ?, unixepoch(), 0)`,
		[]byte(`{"id":"d-1","kind":"deploy","service":"api","image":"api:1"}`))
	require.NoError(t, err)

	ctx := t.Context()
	key := []byte("0123456789abcdef0123456789abcdef")
	store := storage.New(db, key)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: string(key)}
	svc := wireCoreServices(cfg, store, key, bus, logger)
	wireDomainEventSubscriptions(ctx, bus, svc)
	wsHandler, _, _, _ := startBackgroundWorkers(ctx, cfg, store, bus, svc, logger, nil)
	go func() { _ = outbox.NewRelay(store.Outbox, bus, outbox.RelayConfig{Logger: logger}).Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context

	require.Eventually(t, func() bool {
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(1) FROM outbox WHERE id = 'row-1' AND published = 1`).Scan(&n))
		return n == 1
	}, loopWait, 10*time.Millisecond)
	queued := wsHandler.Queue()
	require.Len(t, queued, 1)
	require.Equal(t, "d-1", queued[0].ID)
}
