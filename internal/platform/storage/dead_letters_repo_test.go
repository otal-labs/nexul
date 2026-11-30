package storage

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
)

func newTestDeadLetter(id string) deadletter.DeadLetter {
	return deadletter.DeadLetter{ID: id, Topic: "doc.created", Payload: []byte(`{}`), Error: "handler panic", Attempts: 3}
}

func TestDeadLettersRepo_Put_Get_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestDeadLetter("dl-1")
	require.NoError(t, s.DeadLetters.Put(context.Background(), want))

	got, err := s.DeadLetters.Get(context.Background(), "dl-1")
	require.NoError(t, err)
	assert.Equal(t, "doc.created", got.Topic)
	assert.Equal(t, []byte(`{}`), got.Payload)
	assert.Equal(t, "handler panic", got.Error)
	assert.Equal(t, 3, got.Attempts)
	assert.False(t, got.CreatedAt.IsZero())
}

func TestDeadLettersRepo_List_PagesCoverEveryLetterOnce(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	var want []string
	for i := range 7 {
		id := fmt.Sprintf("dl-%d", i)
		want = append(want, id)
		require.NoError(t, s.DeadLetters.Put(context.Background(), newTestDeadLetter(id)))
	}

	got := pageAll(t, 3, func(offset, limit int) ([]string, int) {
		page, err := s.DeadLetters.List(context.Background(), limit, offset)
		require.NoError(t, err)
		total, err := s.DeadLetters.Count(context.Background())
		require.NoError(t, err)
		ids := make([]string, len(page))
		for i, dl := range page {
			ids[i] = dl.ID
		}
		return ids, total
	})

	assert.ElementsMatch(t, want, got, "letters stored in the same second still page in a stable order")
}

func TestDeadLettersRepo_Delete_RemovesLetter(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.DeadLetters.Put(context.Background(), newTestDeadLetter("dl-1")))
	require.NoError(t, s.DeadLetters.Delete(context.Background(), "dl-1"))
	_, err := s.DeadLetters.Get(context.Background(), "dl-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestDeadLettersRepo_Put_ASecondFailureOfTheSameEventKeepsOneLetter(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.DeadLetters.Put(ctx, newTestDeadLetter("dl-1")))
	again := newTestDeadLetter("dl-1")
	again.Error = "still failing"
	require.NoError(t, s.DeadLetters.Put(ctx, again))

	got, err := s.DeadLetters.Get(ctx, "dl-1")
	require.NoError(t, err)
	assert.Equal(t, "still failing", got.Error)
}

func TestDeadLettersRepo_Requeue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	published := func(t *testing.T, s *Store, id string) int {
		var p int
		require.NoError(t, s.db.QueryRow(`SELECT published FROM outbox WHERE id = ?`, id).Scan(&p))
		return p
	}
	t.Run("a relayed event goes back to its outbox row", func(t *testing.T) {
		s := newTestStore(t)
		_, err := s.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published) VALUES ('dl-1', 'doc.created', '{}', 1, 1)`)
		require.NoError(t, err)
		require.NoError(t, s.DeadLetters.Put(ctx, newTestDeadLetter("dl-1")))

		requeued, err := s.DeadLetters.Requeue(ctx, "dl-1")
		require.NoError(t, err)
		assert.True(t, requeued)
		assert.Equal(t, 0, published(t, s, "dl-1"))
		_, err = s.DeadLetters.Get(ctx, "dl-1")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("a row still being delivered refuses", func(t *testing.T) {
		s := newTestStore(t)
		_, err := s.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published) VALUES ('dl-1', 'doc.created', '{}', 1, 0)`)
		require.NoError(t, err)
		require.NoError(t, s.DeadLetters.Put(ctx, newTestDeadLetter("dl-1")))

		_, err = s.DeadLetters.Requeue(ctx, "dl-1")
		require.ErrorIs(t, err, apperrs.ErrConflict)
		_, err = s.DeadLetters.Get(ctx, "dl-1")
		require.NoError(t, err)
	})
	t.Run("an event without an outbox row is left alone", func(t *testing.T) {
		s := newTestStore(t)
		require.NoError(t, s.DeadLetters.Put(ctx, newTestDeadLetter("dl-1")))

		requeued, err := s.DeadLetters.Requeue(ctx, "dl-1")
		require.NoError(t, err)
		assert.False(t, requeued)
		_, err = s.DeadLetters.Get(ctx, "dl-1")
		require.NoError(t, err)
	})
	t.Run("a missing letter is not found", func(t *testing.T) {
		_, err := newTestStore(t).DeadLetters.Requeue(ctx, "nope")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}
