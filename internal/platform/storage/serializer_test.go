package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

func TestSerializer_CommitsOnSuccess(t *testing.T) {
	db := newTestDB(t)

	w := newSerializer()
	err := w.WithTx(context.Background(), db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(),
			`INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"d1", "title", "body", 1, 1, 1)
		return err
	})
	require.NoError(t, err)

	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM docs`).Scan(&n))
	assert.Equal(t, 1, n)
}

func TestSerializer_RollsBackOnError(t *testing.T) {
	db := newTestDB(t)

	w := newSerializer()
	err := w.WithTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(),
			`INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"d1", "title", "body", 1, 1, 1); err != nil {
			return err
		}
		return fmt.Errorf("boom")
	})
	require.Error(t, err)

	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM docs`).Scan(&n))
	assert.Equal(t, 0, n, "partial write rolled back")
}

func TestSerializer_WithTx_ClosedDB_Error(t *testing.T) {
	db := newTestDB(t)
	require.NoError(t, db.Close())

	w := newSerializer()
	err := w.WithTx(context.Background(), db, func(tx *sql.Tx) error {
		return nil
	})
	require.Error(t, err)
}

func TestSerializer_ConcurrentWrites(t *testing.T) {
	s := newTestStore(t)

	const workers = 20
	var wg sync.WaitGroup
	errs := make([]error, workers)
	now := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d := &docs.Doc{ID: fmt.Sprintf("doc-%d", i), Title: "t", Body: "b", Version: 1, CreatedAt: now, UpdatedAt: now}
			errs[i] = s.Docs.Create(context.Background(), d)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		require.NoError(t, err, "worker %d", i)
	}
	got, err := s.Docs.List(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, workers)
}

// A deferred transaction that reads first fails at once when it upgrades past another writer; busy_timeout never applies.
func TestSerializer_ReadThenWrite_BesideAnUnserializedWriter_NeverLocked(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES ('d0', 't', 'b', 1, 1, 1)`)
	require.NoError(t, err)

	w := newSerializer()
	var wg sync.WaitGroup
	errs := make(chan error, 1200)
	for g := range 4 {
		wg.Go(func() {
			for i := range 150 {
				errs <- w.WithTx(ctx, db, func(tx *sql.Tx) error {
					var n int
					if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM docs`).Scan(&n); err != nil {
						return err
					}
					_, err := tx.ExecContext(ctx, `INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES (?, 't', 'b', 1, 1, 1)`, fmt.Sprintf("d-%d-%d", g, i))
					return err
				})
			}
		})
		wg.Go(func() {
			for i := range 150 {
				_, err := db.ExecContext(ctx, `UPDATE docs SET title = ? WHERE id = 'd0'`, fmt.Sprintf("t-%d-%d", g, i))
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

func TestStore_Commits_WakeEveryWaiterAfterACommitNotARollback(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	insert := func(id string, fail error) error {
		return s.w.WithTx(ctx, s.db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES (?, 't', 'b', 1, 1, 1)`, id); err != nil {
				return err
			}
			return fail
		})
	}
	woken := func(ch <-chan struct{}) bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}

	first, second := s.Commits().Next(), s.Commits().Next()
	require.Error(t, insert("d-rolled-back", fmt.Errorf("boom")))
	assert.False(t, woken(first), "a rollback wakes nobody")

	require.NoError(t, insert("d-1", nil))
	assert.True(t, woken(first), "a commit wakes the first waiter")
	assert.True(t, woken(second), "a commit wakes the second waiter too")
	assert.False(t, woken(s.Commits().Next()), "a waiter that arrives after the commit waits for the next one")
}

// TestSerializer_ACommitWakesEveryFenceBeforeAnyLoop: the outbox relay wakes on its own table's watch and publishes the
// live frame the commit caused, which the access memo must check against the new answer, both where things live (every
// commit) and what a person holds; so both close first, in whatever order they were wired.
func TestSerializer_ACommitWakesEveryFenceBeforeAnyLoop(t *testing.T) {
	s := newTestStore(t)
	relay := s.CommitsTo(OutboxRelayWrites...)
	people := s.FenceOn(AccessPeopleWrites...)
	s.CommitsTo(Writes("scheduled_messages"))
	s.w.wrote = map[string]writeOps{"member_roles": opDelete, "outbox": opInsert}

	got := s.w.woken()

	require.Len(t, got, 3, "never the scheduled messages' watch")
	assert.Same(t, s.Commits(), got[0])
	assert.Same(t, people, got[1])
	assert.Same(t, relay, got[2])
}

// A caller queued behind a transaction waiting out SQLITE_BUSY lets a virtual clock run, so the wait ends.
func TestSerializer_AQueuedCallerLetsABusyWaitOnAVirtualClockEnd(t *testing.T) {
	// A reverted fix hangs the bubble for good; fail in a minute with every goroutine's stack instead of at -timeout.
	stuck := time.AfterFunc(time.Minute, func() { panic("the queued WithTx never got the lock") })
	defer stuck.Stop()
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		db := newTestDB(t)
		w := newSerializer()
		insert := func(id string) func(*sql.Tx) error {
			return func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `INSERT INTO docs (id, title, body, version, created_at, updated_at) VALUES (?, 't', 'b', 1, 1, 1)`, id)
				return err
			}
		}
		other, err := db.Conn(ctx)
		require.NoError(t, err)
		_, err = other.ExecContext(ctx, `BEGIN IMMEDIATE`)
		require.NoError(t, err)
		held := make(chan error, 1)
		go func() { held <- w.WithTx(ctx, db, insert("held")) }()
		time.Sleep(time.Millisecond)
		_, err = other.ExecContext(ctx, `COMMIT`)
		require.NoError(t, err)
		require.NoError(t, other.Close())

		require.NoError(t, w.WithTx(ctx, db, insert("queued")))
		require.NoError(t, <-held)
	})
}

// Somebody deletes the ticket or the project between the look and the write. It answered "internal error" for every write that
// forgot to say so itself.
func TestSerializer_AWriteNamingWhatWasDeletedMeanwhile_IsAConflictThatShowsNoSQL(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	err := s.Tickets.LinkBranch(t.Context(), "gone", tickets.BranchLink{Owner: "acme", Repo: "web", Branch: "main"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.NotContains(t, err.Error(), "constraint")

	unique := s.w.WithTx(t.Context(), s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `INSERT INTO workspaces SELECT * FROM workspaces LIMIT 1`)
		return err
	})
	require.ErrorContains(t, unique, "UNIQUE", "another constraint is not about something gone")
	assert.NotErrorIs(t, unique, apperrs.ErrConflict)
}
