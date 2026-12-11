package storage

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
)

func TestSerializer_CommitsOnSuccess(t *testing.T) {
	db := newTestDB(t)

	w := &Serializer{}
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

	w := &Serializer{}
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

	w := &Serializer{}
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

	w := &Serializer{}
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

// TestSerializer_ACommitWakesItsTableWatchesBeforeEveryWaiter: the outbox relay wakes on any commit and publishes the
// live frame the commit caused, which the access memo must then check against the new answer; so the watches a commit
// wakes, the memo's among them, close before the broadcast every waiter shares.
func TestSerializer_ACommitWakesItsTableWatchesBeforeEveryWaiter(t *testing.T) {
	s := newTestStore(t)
	people := s.CommitsTo(AccessPeopleWrites...)
	elsewhere := s.CommitsTo(Writes("outbox"))
	s.w.wrote = map[string]writeOps{"member_roles": opDelete}

	got := s.w.woken()

	require.Len(t, got, 2, "the people watch and every waiter's broadcast; never the outbox watch")
	assert.Same(t, people, got[0], "the people watch first")
	assert.Same(t, &s.w.committed, got[1], "every waiter last")
	assert.NotSame(t, elsewhere, got[0])
}
