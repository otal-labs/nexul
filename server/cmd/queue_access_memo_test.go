package main

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
)

// A pass over the queue asks for the same person's access many times, so it reads their roles once. It keeps them no
// longer than the pass: what another process takes away, which tells this one nothing, counts from the next.
func TestQueue_APassReadsAPersonsRolesOnce_AndTheNextPassAgain(t *testing.T) {
	t.Parallel()
	db, st := countedDB(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	store := storage.New(db, key)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: string(key)}
	svc := wireCoreServices(cfg, store, key, bus, logger)
	f := seedPermFixture(t, db, svc, store)
	ctx := t.Context()
	writer, err := store.Roles.Get(ctx, "role-writer")
	require.NoError(t, err)
	writer.Permissions = writer.Permissions.With(permissions.PlaysRead).With(permissions.PlaysRun)
	require.NoError(t, store.Roles.Update(ctx, writer))
	now := time.Now().UTC()
	require.NoError(t, store.Plays.Create(ctx, &plays.Play{ID: guardPlay, WorkspaceID: wsDefault, Label: "Fix it", Type: plays.TypeTicket,
		Instructions: "Do it.", Enabled: true, ExcludedProjectIDs: []string{}, CreatedAt: now, UpdatedAt: now}, plays.Revision{}))
	_, err = store.PlayQueue.EnqueueRun(ctx, &plays.QueueItem{ID: ids.New(), WorkspaceID: wsDefault, ProjectID: pGeneral,
		TargetType: plays.TargetTicket, TargetID: f.ticket.ID, PlayID: guardPlay, PlayLabel: "Fix it",
		PersonID: uWriter, RunOn: plays.RunOnCauser, Moment: plays.MomentTicketAssigned, Priority: plays.LevelNormal,
		Status: plays.QueueQueued, Via: plays.ViaWeb, QueuedAt: now, NotBefore: now})
	require.NoError(t, err)
	becomes := func(want plays.QueueStatus, why string) {
		t.Helper()
		var status plays.QueueStatus
		var reason string
		require.Eventually(t, func() bool {
			require.NoError(t, db.QueryRowContext(ctx, `SELECT status, reason FROM play_queue`).Scan(&status, &reason))
			return status == want && reason != ""
		}, loopWait, 10*time.Millisecond, why)
		t.Logf("%s: %s", status, reason)
	}

	st.Reset()
	wireLiveHubAndAgent(ctx, bus, store, svc, logger)
	becomes(plays.QueueQueued, "the run waits, since its person has no computer")
	roleReads := 0
	for _, text := range st.Texts() {
		if strings.Contains(text, "-- name: ListMemberRoleGrants ") {
			roleReads++
		}
	}
	assert.Equal(t, 1, roleReads, "reads of the person's roles in one pass")

	_, err = db.ExecContext(ctx, `DELETE FROM member_roles WHERE user_id = ?`, uWriter)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE play_queue SET not_before = 0`)
	require.NoError(t, err)
	svc.playsRunner.Kick()
	becomes(plays.QueueDidntRun, "the person may no longer run the play")
}
