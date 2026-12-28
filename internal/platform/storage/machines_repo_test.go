package storage

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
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

// machineNameColumns is every column that names a machine by name, not id; renaming a machine rewrites each.
var machineNameColumns = []string{
	"automation_host_enrollment_codes.machine",
	"automation_hosts.machine",
	"dns_gateways.machine",
	"left_stack_copies.machine",
	"pending_stack_teardowns.machine",
	"runner_enrollment_codes.machine",
	"stack_database_dumps.machine",
	"stacks.build_machine",
	"stacks.containers_machine",
	"stacks.machine",
}

// TestMachineNameColumns_AreAllListed fails on a new column that stores a machine's name, so a rename can't orphan it.
func TestMachineNameColumns_AreAllListed(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	rows, err := db.Query(`SELECT m.name || '.' || c.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND c.name LIKE '%machine%' AND c.name NOT LIKE '%machine_id' ORDER BY 1`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var got []string
	for rows.Next() {
		var col string
		require.NoError(t, rows.Scan(&col))
		got = append(got, col)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, machineNameColumns, got, "a column naming a machine: rename it in MachinesRepo.Update and list it in machineNameColumns")
}

// TestMachinesRepo_Rename_CarriesEveryReferenceAlong: what named the machine names it still, so deploys find its runner
// and the delete guard of ADR 0153 still sees its stacks.
func TestMachinesRepo_Rename_CarriesEveryReferenceAlong(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	require.NoError(t, s.Machines.Create(ctx, newTestMachine("m-1", "prod")))
	stack := newTestStack("svc-1")
	stack.Machine, stack.BuildMachine, stack.ContainersMachine = "prod", "prod", "prod"
	require.NoError(t, s.Stacks.Create(ctx, stack))
	require.NoError(t, s.DNS.SaveGateway(ctx, dns.Gateway{ID: "g-1", Kind: dns.GatewayProxy, DockerNetwork: "edge", Machine: "prod"}))
	require.NoError(t, s.Teardowns.Save(ctx, "prod", teardownFrame("old", "compose")))
	require.NoError(t, s.Runners.CreateEnrollment(ctx, &runner.EnrollmentCode{ID: "e-1", CodeHash: "h-run", Name: "build", Machine: "prod", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	for _, code := range []string{"h-host", "h-waiting"} {
		require.NoError(t, s.AutomationHosts.CreateHostEnrollment(ctx, &automations.HostEnrollmentCode{CodeHash: code, Name: code, Machine: "prod", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	}
	require.NoError(t, s.AutomationHosts.EnrollHost(ctx, "h-host", &automations.Host{ID: "ah-1", Name: "jobs", Machine: "prod", LastSeen: now, CreatedAt: now}, "cred", now))

	require.NoError(t, s.Deploys.Create(ctx, &deploy.Deploy{ID: "d-1", StackID: "svc-1", ServiceID: "svc-1", Service: "api", Target: "prod", Status: deploy.StatusHealthy, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Machines.Create(ctx, newTestMachine("m-3", "edge")))
	require.NoError(t, s.LeftCopies.NoteLeft(ctx, &deploy.Deploy{ID: "d-2", StackID: "svc-1", Target: "edge", CreatedAt: now.Add(time.Minute)}, "api"))
	dumped := deploy.Dump{ID: "d-1", StackID: stack.ID, Engine: "postgres", Machine: "prod", Slug: "api", File: "a.sql.gz", Origin: deploy.DumpManual, Status: deploy.DumpSucceeded, StartedAt: now}
	require.NoError(t, s.StackDatabases.ChangeSettings(ctx, deploy.DatabaseSettings{StackID: stack.ID, Keep: 7}, func(*deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
		return &dumped, nil, nil
	}))

	require.NoError(t, s.Machines.Update(ctx, "m-1", runner.MachinePatch{Name: "prod-primary"}))

	for _, col := range append([]string{"deploys.target"}, machineNameColumns...) {
		table, column, _ := strings.Cut(col, ".")
		var old, renamed int
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FILTER (WHERE `+column+` = 'prod'), COUNT(*) FILTER (WHERE `+column+` = 'prod-primary') FROM `+table).Scan(&old, &renamed))
		assert.Equal(t, [2]int{0, 1}, [2]int{old, renamed}, "%s still names the old machine, or the test seeds no row in it", col)
	}
	dep, err := s.Machines.Dependents(ctx, "prod-primary")
	require.NoError(t, err)
	assert.Equal(t, []string{"api"}, dep.Stacks, "the delete guard asks by the new name")
}

// A teardown names containers alone, so one that outlived its machine would stop what runs under that name on the next one.
func TestMachinesRepo_Delete_ForgetsTheTeardownsThatWaitForIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	prod := newTestMachine("m-1", "prod")
	require.NoError(t, s.Machines.Create(t.Context(), prod))
	require.NoError(t, s.Machines.Create(t.Context(), newTestMachine("m-2", "staging")))
	for _, machine := range []string{"prod", "staging"} {
		require.NoError(t, s.Teardowns.Save(t.Context(), machine, teardownFrame("shop", "compose")))
	}
	require.NoError(t, s.Machines.Delete(t.Context(), prod, time.Now(), eventbus.OutboxEvent{ID: "ev-1", Topic: runner.TopicMachineDeleted, Payload: runner.MachineDeletedEvent{MachineID: "m-1"}}))

	kept, err := s.Teardowns.List(t.Context(), "prod")
	require.NoError(t, err)
	assert.Empty(t, kept)
	kept, err = s.Teardowns.List(t.Context(), "staging")
	require.NoError(t, err)
	assert.Len(t, kept, 1, "another machine's wait on")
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

// Two runners on one machine end in any order, so the last beat of one must not hide a later one of the other.
func TestMachinesRepo_SeenAt_NeverMovesBack(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Machines.Create(t.Context(), newTestMachine("m-1", "prod")))
	at := time.Date(2099, 9, 10, 15, 0, 0, 0, time.UTC)

	for _, seen := range []time.Time{at.Add(-time.Hour), at, at.Add(-time.Minute)} {
		require.NoError(t, s.Machines.SeenAt(t.Context(), "m-1", seen))
	}

	got, err := s.Machines.Get(t.Context(), "m-1")
	require.NoError(t, err)
	assert.Equal(t, at, got.LastSeen)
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
