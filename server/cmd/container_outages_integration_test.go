package main

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
)

// TestOutages_TheRunnersContainerEventsReachDeploy: a machine runner's die on the bus opens the outage of the stack that
// owns the container, the stack read shows it, and a start followed by a snapshot of the container running ends it.
func TestOutages_TheRunnersContainerEventsReachDeploy(t *testing.T) {
	t.Parallel()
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

	// Events are handled in order, so by the time the stack's outage shows, the stranger's event has been dealt with.
	require.NoError(t, bus.Publish(ctx, runner.TopicContainerEvent, runner.ContainerEvent{Machine: "m1", Container: "stranger", Action: runner.ContainerActionDie, ExitCode: 1}))
	require.NoError(t, bus.Publish(ctx, runner.TopicContainerEvent, runner.ContainerEvent{Machine: "m1", Container: "web", Action: runner.ContainerActionDie, ExitCode: 137}))

	require.Eventually(t, func() bool {
		open, err := svc.deploySvc.OpenOutages(ctx, f.stack)
		return err == nil && len(open) == 1
	}, loopWait, 10*time.Millisecond)
	open, err := svc.deploySvc.OpenOutages(ctx, f.stack)
	require.NoError(t, err)
	assert.Equal(t, "web", open[0].Service)
	assert.Equal(t, 137, open[0].ExitCode)
	assert.Equal(t, 1, outboxCount(t, db, deploy.TopicContainerStopped), "the stranger raised nothing")

	require.NoError(t, bus.Publish(ctx, runner.TopicContainerStates, runner.ContainerStatesEvent{
		Machine: "m1", States: []runner.ContainerState{{Container: "web", State: runner.ContainerStateRunning}},
	}))
	require.Eventually(t, func() bool {
		open, err := svc.deploySvc.OpenOutages(ctx, f.stack)
		return err == nil && len(open) == 0
	}, loopWait, 10*time.Millisecond)
	assert.Equal(t, 1, outboxCount(t, db, deploy.TopicContainerRecovered))
}

// TestDegraded_AnUnhealthyContainerTellsItsWatchersAndPagesNobody: what a machine runner says of a container's health shows on
// the stack and in the catalog and reaches the watchers' inboxes, with no page and no crash ticket though both are on.
func TestDegraded_AnUnhealthyContainerTellsItsWatchersAndPagesNobody(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: "0123456789abcdef0123456789abcdef"}
	svc := wireCoreServices(cfg, store, []byte("0123456789abcdef0123456789abcdef"), bus, logger)
	svc.deploySvc.SetMachineOnline(func(string) bool { return true })
	wireDomainEventSubscriptions(context.Background(), bus, svc)
	f := seedPermFixture(t, db, svc, store)
	ctx := as(uOwner)
	_, err := db.Exec(`UPDATE stacks SET crash_tickets = 1 WHERE id = ?;
		INSERT INTO on_call_rotations (project_id, role_id, set_by, since) SELECT 'project-general', id, ?, 1 FROM roles LIMIT 1`, f.stack, uOwner)
	require.NoError(t, err)

	require.NoError(t, bus.Publish(ctx, runner.TopicContainerStates, runner.ContainerStatesEvent{Machine: "m1", Step: 1, Total: 1, States: []runner.ContainerState{
		{Container: "web", State: runner.ContainerStateRunning, Health: runner.ContainerUnhealthy, HealthMS: 180_000, HealthOutput: "connection refused"},
	}}))
	stack, err := svc.deploySvc.GetStack(ctx, f.stack)
	require.NoError(t, err)
	var open []*deploy.Degraded
	require.Eventually(t, func() bool {
		open, err = svc.deploySvc.OpenDegraded(ctx, stack)
		return err == nil && len(open) == 1
	}, loopWait, 10*time.Millisecond)
	assert.Equal(t, "connection refused", open[0].Output)
	health, err := svc.deploySvc.PageCatalog(ctx, deploy.StackFilter{Health: "degraded"}, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, health.Total)
	_, err = svc.deploySvc.SendPages(ctx)
	require.NoError(t, err)

	relay := outbox.NewRelay(store.Outbox, bus, outbox.RelayConfig{Wake: store.CommitsTo(storage.OutboxRelayWrites...).Next, Logger: logger})
	var relaying sync.WaitGroup
	relayCtx, stop := context.WithCancel(ctx)
	relaying.Go(func() { _ = relay.Run(relayCtx) }) //nolint:errcheck // it returns only once the test cancels its context
	t.Cleanup(func() { stop(); relaying.Wait() })
	require.Eventually(t, func() bool {
		return rowCount(t, db, "notifications WHERE user_id = '"+uOwner+"' AND kind = 'service.degraded_started'") == 1
	}, loopWait, 10*time.Millisecond)
	assert.Zero(t, outboxCount(t, db, deploy.TopicOnCallPaged))
	assert.Zero(t, rowCount(t, db, "stack_crash_tickets"))
}

func rowCount(t *testing.T, db *sql.DB, from string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+from).Scan(&n))
	return n
}

func outboxCount(t *testing.T, db *sql.DB, topic string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM outbox WHERE topic = ?`, topic).Scan(&n))
	return n
}

// TestOutages_FramesReachWhoReadsTheStack: an outage's and a degraded episode's frames reach the people who can load the stack and no one else.
func TestOutages_FramesReachWhoReadsTheStack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	a := liveAudience{access: f.svc.accessSvc, tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, deploy: f.svc.deploySvc}
	for _, topic := range []string{deploy.TopicContainerStopped, deploy.TopicContainerRecovered, deploy.TopicDegradedStarted, deploy.TopicDegradedEnded} {
		ev := deploy.OutageEvent{ProjectID: "project-general", StackID: f.stack, Service: "web"}
		assert.True(t, a.allows(as(uOwner), topic, ev), "%s: the Owner", topic)
		assert.True(t, a.allows(as(uReader), topic, ev), "%s: a role that reads stacks", topic)
		assert.False(t, a.allows(as(uPlain), topic, ev), "%s: a member without stacks:read", topic)
		assert.False(t, a.allows(as(uOwner), topic, deploy.OutageEvent{StackID: "gone"}), "%s: a stack that does not exist", topic)
	}
}
