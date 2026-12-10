package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/runner"
)

func newTestMachine(id, name string) *runner.Machine {
	now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	return &runner.Machine{ID: id, Name: name, StackRoot: "/data/nexul", ReportedHostname: name, FirstSeen: now, LastSeen: now}
}

func TestMachinesRepo_Create_GetByID_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestMachine("m-1", "prod")
	require.NoError(t, s.Machines.Create(context.Background(), want))

	got, err := s.Machines.Get(context.Background(), "m-1")
	require.NoError(t, err)
	assert.Equal(t, "prod", got.Name)
	assert.Equal(t, "/data/nexul", got.StackRoot)
	assert.Equal(t, "prod", got.ReportedHostname)
}

func TestMachinesRepo_GetByName(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Machines.Create(context.Background(), newTestMachine("m-1", "prod")))

	got, err := s.Machines.GetByName(context.Background(), "prod")
	require.NoError(t, err)
	assert.Equal(t, "m-1", got.ID)

	_, err = s.Machines.GetByName(context.Background(), "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestMachinesRepo_List_OrdersByName(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Machines.Create(context.Background(), newTestMachine("m-2", "staging")))
	require.NoError(t, s.Machines.Create(context.Background(), newTestMachine("m-1", "prod")))

	got, err := s.Machines.List(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "prod", got[0].Name)
	assert.Equal(t, "staging", got[1].Name)
}

// TestMachinesRepo_Update_AppliesThePatchWhole: every field lands in one write, and a name another machine has refuses the
// whole patch, so the disk alert beside it is not switched either.
func TestMachinesRepo_Update_AppliesThePatchWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	require.NoError(t, s.Machines.Create(ctx, newTestMachine("m-1", "prod")))
	require.NoError(t, s.Machines.Create(ctx, newTestMachine("m-2", "staging")))

	require.NoError(t, s.Machines.Update(ctx, "m-1", runner.MachinePatch{Name: "prod-primary", StackRoot: "/srv/data", DiskAlert: new(true)}))
	got, err := s.Machines.Get(ctx, "m-1")
	require.NoError(t, err)
	assert.Equal(t, "prod-primary", got.Name)
	assert.Equal(t, "/srv/data", got.StackRoot)
	assert.True(t, got.DiskAlert)

	err = s.Machines.Update(ctx, "m-2", runner.MachinePatch{Name: "prod-primary", DiskAlert: new(true)})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	got, err = s.Machines.Get(ctx, "m-2")
	require.NoError(t, err)
	assert.Equal(t, "staging", got.Name)
	assert.False(t, got.DiskAlert, "a refused rename takes the switch beside it back")
}

func TestMachinesRepo_Touch_UpdatesLastSeenAndReportedHostname(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Machines.Create(context.Background(), newTestMachine("m-1", "prod")))

	at := time.Date(2026, 9, 10, 15, 0, 0, 0, time.UTC)
	require.NoError(t, s.Machines.Touch(context.Background(), "m-1", "prod.local", at))

	got, err := s.Machines.Get(context.Background(), "m-1")
	require.NoError(t, err)
	assert.Equal(t, at, got.LastSeen)
	assert.Equal(t, "prod.local", got.ReportedHostname)
}

func TestMachinesRepo_DeletingAMachineDeletesItsRules(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	s := New(db, testEncKey)
	ctx := context.Background()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("bob", "bob", "bob"))
	require.NoError(t, err)
	require.NoError(t, s.Machines.Create(ctx, newTestMachine("m-1", "prod")))
	require.NoError(t, s.Machines.Create(ctx, newTestMachine("m-2", "stage")))
	require.NoError(t, s.Access.Set(ctx, "machine", "m-1", "bob", permissions.SetOf(permissions.MachinesSee), nil))
	require.NoError(t, s.Access.Set(ctx, "machine", "m-2", "bob", permissions.SetOf(permissions.MachinesSee), nil))

	_, err = db.Exec(`DELETE FROM machines WHERE id = 'm-1'`)
	require.NoError(t, err)

	_, err = s.Access.Get(ctx, "machine", "m-1", "bob")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a machine's rules go with it")
	_, err = s.Access.Get(ctx, "machine", "m-2", "bob")
	require.NoError(t, err, "another machine's stay")
}
