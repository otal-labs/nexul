package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

var sleptAt = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

// seedCopy stores a branch copy of base on machine, with one container.
func seedCopy(t *testing.T, s *Store, id, base, machine string) {
	t.Helper()
	st := newTestStack(id)
	st.Name, st.Slug, st.DerivedFrom, st.Branch, st.Machine = id, id, base, "feature/"+id, machine
	require.NoError(t, s.Stacks.Create(t.Context(), st))
	require.NoError(t, s.Services.Create(t.Context(), newTestContainer("c-"+id, id)))
}

func sleepOf(t *testing.T, s *Store, stackID string) *deploy.SleepState {
	t.Helper()
	got, err := s.StackSleep.SleepOf(t.Context(), stackID)
	require.NoError(t, err)
	return got
}

func TestStackSleepRepo_ACopySleepsAndWakesInOrder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	seedCopy(t, s, "copy", "shop", "mini")
	assert.Nil(t, sleepOf(t, s, "copy"), "a copy nobody asked for yet has no state")
	hour := func(n int) time.Time { return sleptAt.Add(time.Duration(n) * time.Hour) }
	fall := func(idleSince time.Time) (bool, error) {
		return s.StackSleep.FallAsleep(t.Context(), "copy", idleSince, hour(2), plainEvent("copy.asleep"))
	}
	wake := func(at, stale, retry time.Time) (bool, error) {
		return s.StackSleep.StartWaking(t.Context(), "copy", at, stale, retry)
	}
	fail := func() (bool, error) {
		return s.StackSleep.WakeFailed(t.Context(), "copy", "no such image", plainEvent("copy.failed"))
	}
	awake := func() (bool, error) {
		return s.StackSleep.Awake(t.Context(), "copy", hour(5), plainEvent("copy.awake"))
	}
	require.NoError(t, s.StackSleep.NoteRequests(t.Context(), []string{"copy"}, hour(1)))
	steps := []struct {
		name  string
		do    func() (bool, error)
		want  bool
		state deploy.SleepState
	}{
		{"it was asked for since", func() (bool, error) { return fall(hour(0)) }, false, deploy.SleepState{LastRequestAt: hour(1)}},
		{"one that is awake is not woken", func() (bool, error) { return wake(hour(3), hour(3), hour(3)) }, false, deploy.SleepState{LastRequestAt: hour(1)}},
		{"one that is awake cannot fail to wake", fail, false, deploy.SleepState{LastRequestAt: hour(1)}},
		{"it falls asleep", func() (bool, error) { return fall(hour(1)) }, true, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2))}},
		{"it sleeps already", func() (bool, error) { return fall(hour(1)) }, false, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2))}},
		{"it starts to wake", func() (bool, error) { return wake(hour(3), hour(2), hour(2)) }, true, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2)), WakingAt: new(hour(3))}},
		{"it is waking already", func() (bool, error) { return wake(hour(4), hour(3), hour(4)) }, false, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2)), WakingAt: new(hour(3))}},
		{"it does not start", fail, true, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2)), WakingAt: new(hour(3)), Error: "no such image"}},
		{"the first reason stays", fail, false, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2)), WakingAt: new(hour(3)), Error: "no such image"}},
		{"it is tried again after the wait for a failed one", func() (bool, error) { return wake(hour(4), hour(0), hour(4)) }, true, deploy.SleepState{LastRequestAt: hour(1), AsleepAt: new(hour(2)), WakingAt: new(hour(4)), Error: "no such image"}},
		{"it is awake", awake, true, deploy.SleepState{LastRequestAt: hour(5)}},
		{"it is awake already", awake, false, deploy.SleepState{LastRequestAt: hour(5)}},
	}
	for _, step := range steps {
		if step.name == "it is awake" {
			assert.ElementsMatch(t, []string{"copy.asleep", "copy.failed"}, outboxTopicsOf(t, s), "a step that changed nothing says nothing")
			_, err := s.db.ExecContext(t.Context(), `DELETE FROM outbox`)
			require.NoError(t, err)
		}
		changed, err := step.do()
		require.NoError(t, err, step.name)
		assert.Equal(t, step.want, changed, step.name)
		assert.Equal(t, &step.state, sleepOf(t, s, "copy"), step.name)
	}
	assert.Equal(t, []string{"copy.awake"}, outboxTopicsOf(t, s))
}

func TestStackSleepRepo_AChangeWhoseEventCannotBeKeptIsNotMade(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	require.NoError(t, s.StackSleep.NoteRequests(t.Context(), []string{"shop"}, sleptAt))
	_, err := s.StackSleep.FallAsleep(t.Context(), "shop", sleptAt, sleptAt, unstorable())
	require.Error(t, err)
	assert.Equal(t, &deploy.SleepState{LastRequestAt: sleptAt}, sleepOf(t, s, "shop"))

	require.ErrorIs(t, s.StackSleep.NoteRequests(t.Context(), []string{"shop", "gone"}, sleptAt.Add(time.Hour)), apperrs.ErrConflict)
	assert.Equal(t, &deploy.SleepState{LastRequestAt: sleptAt}, sleepOf(t, s, "shop"), "one stack that is gone keeps the whole note out")
}

func TestStackSleepRepo_Awake_GivesItsHeartbeatsTheirTimeAgain(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	seedStackForContainers(t, s, "blog")
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO stack_checks (id, stack_id, kind, name, interval_seconds, grace_seconds, enabled, next_run_at, created_at, updated_at) VALUES
('beat', 'shop', 'heartbeat', 'Beat', 60, 30, 1, 1, 1, 1), ('off', 'shop', 'heartbeat', 'Off', 60, 30, 0, 1, 1, 1),
('http', 'shop', 'http', 'Page', 60, 30, 1, 1, 1, 1), ('other', 'blog', 'heartbeat', 'Beat', 60, 30, 1, 1, 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, s.StackSleep.NoteRequests(t.Context(), []string{"shop"}, sleptAt))
	_, err = s.StackSleep.FallAsleep(t.Context(), "shop", sleptAt, sleptAt)
	require.NoError(t, err)
	_, err = s.StackSleep.Awake(t.Context(), "shop", sleptAt)
	require.NoError(t, err)

	for id, want := range map[string]time.Time{"beat": sleptAt.Add(90 * time.Second), "off": time.Unix(1, 0), "http": time.Unix(1, 0), "other": time.Unix(1, 0)} {
		c, err := s.StackChecks.GetCheck(t.Context(), id)
		require.NoError(t, err)
		require.NotNil(t, c.NextRunAt, id)
		assert.True(t, want.Equal(*c.NextRunAt), id)
	}
}

func TestStackSleepRepo_ReadsOfCopies(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	require.NoError(t, s.Services.Create(t.Context(), newTestContainer("c-shop", "shop")))
	seedCopy(t, s, "copy-a", "shop", "mini")
	seedCopy(t, s, "copy-b", "shop", "mini")
	seedCopy(t, s, "copy-c", "blog", "other")
	_, err := s.Stacks.SetRequireLogin(t.Context(), []string{"copy-b"}, true)
	require.NoError(t, err)
	require.NoError(t, s.StackSleep.NoteRequests(t.Context(), []string{"copy-b", "copy-c", "shop"}, sleptAt))
	for _, id := range []string{"copy-b", "copy-c"} {
		_, err := s.StackSleep.FallAsleep(t.Context(), id, sleptAt, sleptAt)
		require.NoError(t, err)
	}
	a := deploy.CopyState{StackID: "copy-a", BaseID: "shop", Branch: "feature/copy-a"}
	b := deploy.CopyState{StackID: "copy-b", BaseID: "shop", Branch: "feature/copy-b", RequireLogin: true, SleepState: &deploy.SleepState{LastRequestAt: sleptAt, AsleepAt: &sleptAt}}

	on, err := s.StackSleep.CopiesOn(t.Context(), "mini")
	require.NoError(t, err)
	assert.Equal(t, []deploy.CopyState{a, b}, on)
	of, err := s.StackSleep.CopiesOfContainers(t.Context(), []string{"c-copy-a", "c-copy-b", "c-shop", "c-gone"})
	require.NoError(t, err)
	assert.Equal(t, map[string]deploy.CopyState{"c-copy-a": a, "c-copy-b": b}, of, "a base stack is no copy")
	asleep, err := s.StackSleep.AsleepAmong(t.Context(), []string{"copy-a", "copy-b", "shop"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"copy-b": true}, asleep)
}

func TestStackSleepRepo_ForgetAwake_StartsOneStacksAwakeCopiesOver(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	seedCopy(t, s, "awake", "shop", "mini")
	seedCopy(t, s, "asleep", "shop", "mini")
	seedCopy(t, s, "other", "blog", "mini")
	require.NoError(t, s.StackSleep.NoteRequests(t.Context(), []string{"awake", "asleep", "other"}, sleptAt))
	_, err := s.StackSleep.FallAsleep(t.Context(), "asleep", sleptAt, sleptAt)
	require.NoError(t, err)

	require.NoError(t, s.StackSleep.ForgetAwake(t.Context(), "shop"))

	assert.Nil(t, sleepOf(t, s, "awake"))
	assert.NotNil(t, sleepOf(t, s, "asleep"), "one that sleeps still has to be woken")
	assert.NotNil(t, sleepOf(t, s, "other"))
}
