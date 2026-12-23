package storage

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

var dumpsAt = time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)

func newTestDump(id, stackID string, at time.Time) *deploy.Dump {
	return &deploy.Dump{
		ID: id, StackID: stackID, Engine: "postgres", Machine: "mini", Slug: stackID, File: id + ".dump", Origin: deploy.DumpManual,
		Status: deploy.DumpRunning, StartedBy: "alice", StartedAt: at,
	}
}

// saveDatabase stores st, and dump with it when there is one.
func saveDatabase(t *testing.T, s *Store, st deploy.DatabaseSettings, dump *deploy.Dump) {
	t.Helper()
	require.NoError(t, s.StackDatabases.ChangeSettings(t.Context(), deploy.DatabaseSettings{StackID: st.StackID}, func(kept *deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
		*kept = st
		return dump, nil, nil
	}))
}

func databaseOf(stackID string) deploy.DatabaseSettings {
	return deploy.DatabaseSettings{StackID: stackID, Engine: "postgres", Service: "db", Keep: 7, UpdatedAt: dumpsAt}
}

func dumpIDs(dumps []*deploy.Dump) []string {
	out := []string{}
	for _, d := range dumps {
		out = append(out, d.ID)
	}
	return out
}

func databaseStacks(all []*deploy.DatabaseSettings) []string {
	out := []string{}
	for _, s := range all {
		out = append(out, s.StackID)
	}
	return out
}

func TestStackDatabasesRepo_ChangeSettings_StartsFreshThenChangesWhatIsStored(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	none, err := s.StackDatabases.Settings(t.Context(), "shop")
	require.NoError(t, err)
	assert.Nil(t, none, "a stack with no database has no settings")

	fresh := databaseOf("shop")
	require.NoError(t, s.StackDatabases.ChangeSettings(t.Context(), fresh, func(st *deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
		assert.Equal(t, fresh, *st)
		st.Enabled, st.NextRunAt = true, &dumpsAt
		return nil, []eventbus.OutboxEvent{plainEvent("database.changed")}, nil
	}))
	require.NoError(t, s.StackDatabases.ChangeSettings(t.Context(), fresh, func(st *deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
		assert.True(t, st.Enabled, "the stored row is changed, not the fresh one")
		st.Failing, st.Retried, st.Untidy, st.MissedRunAt = true, true, true, new(dumpsAt.Add(-time.Hour))
		st.Leftovers = []deploy.DatabaseLeftover{{Name: "shop_before", Bytes: 42}}
		return newTestDump("dump-1", "shop", dumpsAt), nil, nil
	}))

	got, err := s.StackDatabases.Settings(t.Context(), "shop")
	require.NoError(t, err)
	want := fresh
	want.Enabled, want.NextRunAt, want.MissedRunAt = true, &dumpsAt, new(dumpsAt.Add(-time.Hour))
	want.Failing, want.Retried, want.Untidy = true, true, true
	want.Leftovers = []deploy.DatabaseLeftover{{Name: "shop_before", Bytes: 42}}
	assert.Equal(t, &want, got)
	dump, err := s.StackDatabases.GetDump(t.Context(), "dump-1")
	require.NoError(t, err)
	assert.Equal(t, newTestDump("dump-1", "shop", dumpsAt), dump)
	assert.Equal(t, []string{"database.changed"}, outboxTopicsOf(t, s))
}

func TestStackDatabasesRepo_WritesThatAreRefusedLeaveEverythingAsItWas(t *testing.T) {
	t.Parallel()
	refused := errors.New("the caller said no")
	change := func(stackID string, dump *deploy.Dump, evts []eventbus.OutboxEvent, err error) func(*testing.T, *Store) error {
		return func(t *testing.T, s *Store) error {
			return s.StackDatabases.ChangeSettings(t.Context(), databaseOf(stackID), func(st *deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
				st.Keep = 99
				return dump, evts, err
			})
		}
	}
	tests := []struct {
		name  string
		write func(*testing.T, *Store) error
		want  error
	}{
		{"settings the caller refuses", change("shop", nil, nil, refused), refused},
		{"settings of a stack that is gone", change("gone", nil, nil, nil), apperrs.ErrConflict},
		{"settings with a dump whose id is taken", change("shop", newTestDump("dump-1", "shop", dumpsAt), nil, nil), apperrs.ErrConflict},
		{"settings whose event cannot be kept", change("shop", nil, []eventbus.OutboxEvent{unstorable()}, nil), nil},
		{"a dump's end whose event cannot be kept", func(t *testing.T, s *Store) error {
			d := newTestDump("dump-1", "shop", dumpsAt)
			d.Status = deploy.DumpFailed
			return s.StackDatabases.SaveDump(t.Context(), d, func(st *deploy.DatabaseSettings) []eventbus.OutboxEvent {
				st.Keep = 99
				return []eventbus.OutboxEvent{unstorable()}
			})
		}, nil},
		{"a dump's end in no state there is", func(t *testing.T, s *Store) error {
			d := newTestDump("dump-1", "shop", dumpsAt)
			d.Status = "paused"
			return s.StackDatabases.SaveDump(t.Context(), d, func(*deploy.DatabaseSettings) []eventbus.OutboxEvent {
				t.Error("the settings follow only a dump that was saved")
				return nil
			})
		}, apperrs.ErrConflict},
		{"a restore under an id that is taken", func(t *testing.T, s *Store) error {
			return s.StackDatabases.StartRestore(t.Context(), newTestRestore("restore-1", dumpsAt), 5)
		}, apperrs.ErrConflict},
		{"a restore whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.StackDatabases.StartRestore(t.Context(), newTestRestore("restore-2", dumpsAt.Add(time.Hour)), 1, unstorable())
		}, nil},
		{"a restore's step whose event cannot be kept", func(t *testing.T, s *Store) error {
			x := newTestRestore("restore-1", dumpsAt)
			x.Step = "swap"
			return s.StackDatabases.SaveRestore(t.Context(), x, unstorable())
		}, nil},
		{"a restore's step in no state there is", func(t *testing.T, s *Store) error {
			x := newTestRestore("restore-1", dumpsAt)
			x.Status = "paused"
			return s.StackDatabases.SaveRestore(t.Context(), x)
		}, apperrs.ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			seedStackForContainers(t, s, "shop")
			require.NoError(t, s.StackDatabases.StartRestore(t.Context(), newTestRestore("restore-1", dumpsAt), 5))
			saveDatabase(t, s, databaseOf("shop"), newTestDump("dump-1", "shop", dumpsAt))

			err := tt.write(t, s)

			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			st, err := s.StackDatabases.Settings(t.Context(), "shop")
			require.NoError(t, err)
			assert.Equal(t, new(databaseOf("shop")), st)
			dumps, err := s.StackDatabases.ListDumps(t.Context(), "shop", 10)
			require.NoError(t, err)
			assert.Equal(t, []*deploy.Dump{newTestDump("dump-1", "shop", dumpsAt)}, dumps)
			last, err := s.StackDatabases.LastRestore(t.Context(), "shop")
			require.NoError(t, err)
			assert.Equal(t, newTestRestore("restore-1", dumpsAt), last)
			assert.Empty(t, outboxTopicsOf(t, s))
		})
	}
}

func TestStackDatabasesRepo_Due_AreTheEnabledOnesPastTheirTime(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, ok, err := s.StackDatabases.NextDue(t.Context(), dumpsAt)
	require.NoError(t, err)
	assert.False(t, ok)
	for id, at := range map[string]time.Time{"b-now": dumpsAt, "a-late": dumpsAt.Add(-time.Minute), "c-soon": dumpsAt.Add(time.Hour), "d-off": dumpsAt.Add(-time.Hour)} {
		seedStackForContainers(t, s, id)
		st := databaseOf(id)
		st.Enabled, st.NextRunAt, st.Untidy = id != "d-off", new(at), id == "d-off" || id == "b-now"
		saveDatabase(t, s, st, nil)
	}

	due, err := s.StackDatabases.Due(t.Context(), dumpsAt)
	require.NoError(t, err)
	assert.Equal(t, []string{"a-late", "b-now"}, databaseStacks(due))
	next, ok, err := s.StackDatabases.NextDue(t.Context(), dumpsAt)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, dumpsAt.Add(time.Hour), next)
	untidy, err := s.StackDatabases.Untidy(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"b-now", "d-off"}, databaseStacks(untidy), "one with backups off is tidied too")
}

func TestStackDatabasesRepo_SaveDump_EndsItAndChangesTheSettingsWithIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	saveDatabase(t, s, databaseOf("shop"), newTestDump("dump-1", "shop", dumpsAt))
	running, err := s.StackDatabases.RunningDumps(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"dump-1"}, dumpIDs(running))

	done := newTestDump("dump-1", "shop", dumpsAt)
	done.Status, done.EndedAt, done.Object, done.BucketError = deploy.DumpSucceeded, new(dumpsAt.Add(time.Minute)), "shop/dump-1", "slow"
	done.Says, done.SizeBytes, done.DataBytes, done.SHA256, done.Tables = []string{"one warning"}, 10, 20, "abc", 3
	require.NoError(t, s.StackDatabases.SaveDump(t.Context(), done, func(st *deploy.DatabaseSettings) []eventbus.OutboxEvent {
		st.Failing = true
		return []eventbus.OutboxEvent{plainEvent("dump.ended")}
	}))

	got, err := s.StackDatabases.GetDump(t.Context(), "dump-1")
	require.NoError(t, err)
	assert.Equal(t, done, got)
	st, err := s.StackDatabases.Settings(t.Context(), "shop")
	require.NoError(t, err)
	assert.True(t, st.Failing)
	assert.Equal(t, []string{"dump.ended"}, outboxTopicsOf(t, s))
	running, err = s.StackDatabases.RunningDumps(t.Context())
	require.NoError(t, err)
	assert.Empty(t, running)
}

func TestStackDatabasesRepo_DumpsOutliveTheirStackUntilTheyExpire(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog"} {
		seedStackForContainers(t, s, id)
		saveDatabase(t, s, databaseOf(id), newTestDump(id+"-1", id, dumpsAt))
		saveDatabase(t, s, databaseOf(id), newTestDump(id+"-2", id, dumpsAt))
	}
	newest, err := s.StackDatabases.ListDumps(t.Context(), "shop", 1)
	require.NoError(t, err)
	assert.Equal(t, []string{"shop-2"}, dumpIDs(newest))
	require.NoError(t, s.Stacks.Delete(t.Context(), "shop"))

	late := newTestDump("shop-1", "shop", dumpsAt)
	late.Status = deploy.DumpSucceeded
	require.NoError(t, s.StackDatabases.SaveDump(t.Context(), late, func(*deploy.DatabaseSettings) []eventbus.OutboxEvent {
		t.Error("a deleted stack has no settings to change")
		return nil
	}))
	got, err := s.StackDatabases.GetDump(t.Context(), "shop-1")
	require.NoError(t, err)
	assert.Equal(t, deploy.DumpSucceeded, got.Status, "a dump that ends after its stack is still ended")

	until := dumpsAt.Add(24 * time.Hour)
	expired, err := s.StackDatabases.ExpiredDumps(t.Context(), dumpsAt, until)
	require.NoError(t, err)
	assert.Empty(t, expired, "a deleted stack's dumps get their time first")
	expired, err = s.StackDatabases.ExpiredDumps(t.Context(), until, until.Add(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []string{"shop-1", "shop-2"}, dumpIDs(expired), "a later pass does not move the date, and a live stack's never expire")

	require.NoError(t, s.StackDatabases.DeleteDump(t.Context(), "shop-1"))
	_, err = s.StackDatabases.GetDump(t.Context(), "shop-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func newTestRestore(id string, at time.Time) *deploy.DatabaseRestore {
	return &deploy.DatabaseRestore{ID: id, StackID: "shop", DumpID: "dump-1", DumpAt: dumpsAt, Step: "check", Status: deploy.DumpRunning, StartedBy: "alice", StartedAt: at}
}

func TestStackDatabasesRepo_Restores_KeepTheNewestAndMarkTheDatabaseToTidy(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	saveDatabase(t, s, databaseOf("shop"), nil)
	none, err := s.StackDatabases.LastRestore(t.Context(), "shop")
	require.NoError(t, err)
	assert.Nil(t, none)
	for i, id := range []string{"restore-1", "restore-2", "restore-3"} {
		require.NoError(t, s.StackDatabases.StartRestore(t.Context(), newTestRestore(id, dumpsAt.Add(time.Duration(i)*time.Hour)), 2, plainEvent(id)))
	}
	st, err := s.StackDatabases.Settings(t.Context(), "shop")
	require.NoError(t, err)
	assert.True(t, st.Untidy)
	running, err := s.StackDatabases.RunningRestores(t.Context())
	require.NoError(t, err)
	require.Len(t, running, 2, "the oldest makes room")
	assert.Equal(t, "restore-2", running[0].ID)

	done := newTestRestore("restore-3", dumpsAt.Add(2*time.Hour))
	done.BeforeDumpID, done.Step, done.Status, done.Error = "dump-0", "swap", deploy.DumpFailed, "no space"
	done.Says, done.EndedAt = []string{"disk full"}, new(dumpsAt.Add(3*time.Hour))
	require.NoError(t, s.StackDatabases.SaveRestore(t.Context(), done, plainEvent("ended")))
	dropped := newTestRestore("restore-1", dumpsAt)
	require.NoError(t, s.StackDatabases.SaveRestore(t.Context(), dropped, plainEvent("dropped")))

	last, err := s.StackDatabases.LastRestore(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, done, last)
	assert.ElementsMatch(t, []string{"restore-1", "restore-2", "restore-3", "ended"}, outboxTopicsOf(t, s), "a restore no longer kept says nothing")
}

func TestStackDatabasesRepo_AListThatCannotBeReadIsAnErrorNotAnEmptyList(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	st := databaseOf("shop")
	st.Enabled, st.NextRunAt = true, &dumpsAt
	saveDatabase(t, s, st, newTestDump("dump-1", "shop", dumpsAt))
	require.NoError(t, s.StackDatabases.StartRestore(t.Context(), newTestRestore("restore-1", dumpsAt), 5))
	_, err := s.db.ExecContext(t.Context(), `UPDATE stack_databases SET leftovers = '{'; UPDATE stack_database_dumps SET says = '{'; UPDATE stack_database_restores SET says = '{'`)
	require.NoError(t, err)

	reads := map[string]func() error{
		"settings":         func() error { return ign(s.StackDatabases.Settings(t.Context(), "shop")) },
		"due":              func() error { return ign(s.StackDatabases.Due(t.Context(), dumpsAt)) },
		"dump":             func() error { return ign(s.StackDatabases.GetDump(t.Context(), "dump-1")) },
		"dumps":            func() error { return ign(s.StackDatabases.ListDumps(t.Context(), "shop", 5)) },
		"last restore":     func() error { return ign(s.StackDatabases.LastRestore(t.Context(), "shop")) },
		"running restores": func() error { return ign(s.StackDatabases.RunningRestores(t.Context())) },
		"a change": func() error {
			return s.StackDatabases.ChangeSettings(t.Context(), st, func(*deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
				t.Error("what cannot be read is not written over")
				return nil, nil, nil
			})
		},
	}
	for name, read := range reads {
		require.ErrorIs(t, read(), apperrs.ErrInvalid, name)
	}
}
