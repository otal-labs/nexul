package deploy_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// fakeDatabase is a machine's runner and the bucket: it keeps the dumps it is told to save as files by machine, and answers a
// step as fail says.
type fakeDatabase struct {
	mu    sync.Mutex
	away  map[string]bool
	files map[string]map[string]string
	steps []string
	fail  map[string]deploy.DatabaseAnswer
	gone  map[string]bool
	// left is what a look at the machine finds of a restore that broke off.
	left []string
	// looks counts them, and swapping is called as a swap starts.
	looks    int
	swapping func()
	hold     chan struct{}

	bucket     bool
	refuse     error
	objects    map[string]string
	tablesSeen int
	// leaves is that the runner goes away as it loads a file brought over, and stays away.
	leaves bool
	// keeps is that a runner gone as it saved had finished the file.
	keeps bool
}

func newFakeDatabase() *fakeDatabase {
	return &fakeDatabase{away: map[string]bool{}, files: map[string]map[string]string{}, fail: map[string]deploy.DatabaseAnswer{}, gone: map[string]bool{},
		objects: map[string]string{}, tablesSeen: 3}
}

func (f *fakeDatabase) Online(machine string) bool { return !f.away[machine] }

// step names what a script does: the runner itself only ever sees save, load, run and drop.
func step(w deploy.DatabaseWork) string {
	switch {
	case w.Do != "run":
		return w.Do
	case strings.HasPrefix(w.Script, "aside=nexul_replaced_") && strings.Contains(w.Script, "exit 10"):
		return "swap"
	case strings.HasPrefix(w.Script, "aside=nexul_replaced_"):
		return "forget"
	}
	return "tidy"
}

// saw notes a step; the caller holds mu.
func (f *fakeDatabase) saw(name string) {
	if name == "tidy" {
		f.looks++
	}
	if name == "swap" && f.swapping != nil {
		f.swapping()
	}
	if name != "drop" && name != "tidy" {
		f.steps = append(f.steps, name)
	}
}

// goes reports whether the runner is gone before it answers; the caller holds mu.
func (f *fakeDatabase) goes(name string, w deploy.DatabaseWork) bool {
	if f.leaves && name == "load" && strings.HasPrefix(w.File, "restore-") {
		f.away[w.Machine] = true
		return true
	}
	return f.gone[name]
}

func (f *fakeDatabase) Work(_ context.Context, w deploy.DatabaseWork) (deploy.DatabaseAnswer, error) {
	f.mu.Lock()
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.away[w.Machine] {
		return deploy.DatabaseAnswer{}, apperrs.ErrRetryable
	}
	name := step(w)
	f.saw(name)
	if f.files[w.Machine] == nil {
		f.files[w.Machine] = map[string]string{}
	}
	if f.goes(name, w) {
		if name == "save" && f.keeps {
			f.files[w.Machine][w.File] = "dump"
		}
		return deploy.DatabaseAnswer{}, deploy.ErrDatabaseWorkUnknown
	}
	if a, ok := f.fail[name]; ok {
		return a, nil
	}
	if name == "tidy" {
		return deploy.DatabaseAnswer{Prints: f.left}, nil
	}
	if name == "forget" {
		f.left = nil
	}
	switch w.Do {
	case "save":
		f.files[w.Machine][w.File] = "dump"
	case "drop":
		delete(f.files[w.Machine], w.File)
	case "load":
		if f.files[w.Machine][w.File] != "dump" {
			return deploy.DatabaseAnswer{Error: "the dump is cut"}, nil
		}
	}
	return deploy.DatabaseAnswer{Size: 4, SHA256: "sum", Tables: f.tablesSeen}, nil
}

func (f *fakeDatabase) Open(_ context.Context, machine, _, file string) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return io.NopCloser(strings.NewReader(f.files[machine][file])), 4, nil
}

func (f *fakeDatabase) Put(_ context.Context, machine, _, file, _ string, _ int64, r io.Reader) error {
	b, err := io.ReadAll(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.files[machine] == nil {
		f.files[machine] = map[string]string{}
	}
	// The runner writes over no dump.
	if _, there := f.files[machine][file]; there {
		return fmt.Errorf("%s is there already", file)
	}
	f.files[machine][file] = string(b)
	return err
}

func (f *fakeDatabase) HasBucket(context.Context) (bool, error) { return f.bucket, nil }

func (f *fakeDatabase) PutDump(_ context.Context, file, _ string, _ int64, r io.Reader) (string, error) {
	if f.refuse != nil {
		return "", f.refuse
	}
	b, err := io.ReadAll(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects["databases/"+file] = string(b)
	return "databases/" + file, err
}

func (f *fakeDatabase) OpenDump(_ context.Context, object string) (io.ReadCloser, int64, error) {
	return io.NopCloser(bytes.NewReader([]byte(f.objects[object]))), 4, nil
}

func (f *fakeDatabase) DeleteDump(_ context.Context, object string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, object)
	return nil
}

type dbRig struct {
	t     *testing.T
	store *storage.Store
	svc   *deploy.Service
	db    *fakeDatabase
	now   time.Time
	id    string
}

const dbMachine = "m-1"

// newDatabaseRig is a stack shop-db made from the template, its container running, and nightly backups on, keeping 2.
func newDatabaseRig(t *testing.T, template string) *dbRig {
	t.Helper()
	r := &dbRig{t: t, store: openStore(t), db: newFakeDatabase(), now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	r.svc = newService(t, r.store)
	r.svc.SetGate(allowGate{})
	deploy.SetClock(r.svc, func() time.Time { return r.now })
	r.svc.SetDatabases(t.Context(), r.store.StackDatabases, r.db, r.db)
	stack, _, err := r.svc.CreateStackWithOptions(t.Context(), deploy.Stack{ProjectID: "project-general", Name: "Shop DB", Machine: dbMachine, Template: template}, nil, deploy.CreateStackOptions{})
	require.NoError(t, err)
	r.id = stack.ID
	require.NoError(t, r.store.Services.Upsert(t.Context(), &deploy.Container{ID: "c-db", StackID: r.id, Name: template, ContainerName: "shop-db-" + template + "-1"}))
	keep := 2
	_, err = r.svc.ChangeDatabase(t.Context(), r.id, deploy.DatabaseChange{Enabled: on(), Keep: &keep})
	require.NoError(t, err)
	return r
}

// night moves to the next night's dump and runs it to its end.
func (r *dbRig) night() *deploy.StackDatabase {
	r.t.Helper()
	next := r.view().NextRunAt
	require.NotNil(r.t, next)
	r.now = *next
	r.pass()
	return r.view()
}

func (r *dbRig) pass() time.Duration {
	r.t.Helper()
	wait, err := r.svc.RunDueDatabases(r.t.Context())
	require.NoError(r.t, err)
	deploy.WaitForDatabases(r.svc)
	return wait
}

func (r *dbRig) view() *deploy.StackDatabase {
	r.t.Helper()
	v, err := r.svc.Database(r.t.Context(), r.id)
	require.NoError(r.t, err)
	return v
}

func (r *dbRig) told(topic string) int {
	r.t.Helper()
	pending, err := r.store.Outbox.Unpublished(r.t.Context(), 500)
	require.NoError(r.t, err)
	n := 0
	for _, e := range pending {
		if e.Topic == topic {
			n++
		}
	}
	return n
}

func (r *dbRig) person() identity.OwnDevice {
	r.t.Helper()
	own, ok := identity.OwnDeviceFrom(identity.WithActor(r.t.Context(), identity.Actor{ID: "u-alice", Session: true}))
	require.True(r.t, ok)
	return own
}

func statuses(dumps []*deploy.Dump) (out []string) {
	for _, d := range dumps {
		out = append(out, fmt.Sprintf("%s %s", d.Origin, d.Status))
	}
	return out
}

func TestDatabases_ANightThatFailedKeepsTheGoodOnesAndIsToldOnce(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	r.night()
	good := r.night().Dumps[0].ID
	for _, name := range []string{"the tool failed", "the runner went away", "the database is wiped"} {
		r.db.fail, r.db.gone, r.db.tablesSeen = map[string]deploy.DatabaseAnswer{}, map[string]bool{}, 3
		switch name {
		case "the tool failed":
			r.db.fail["save"] = deploy.DatabaseAnswer{Error: "exit code 1", ExitCode: 1}
		case "the runner went away":
			r.db.gone["save"] = true
		default:
			r.db.tablesSeen = 0
		}
		v := r.night()
		assert.Equal(t, deploy.DumpFailed, v.Dumps[0].Status, name)
		assert.NotEmpty(t, v.Dumps[0].Error, name)
		assert.True(t, v.Failing)
	}
	v := r.view()
	require.Len(t, v.Dumps, 5)
	assert.Equal(t, good, v.Dumps[3].ID)
	assert.Len(t, r.db.files[dbMachine], 2, "an empty database's dump is no backup, so its file does not stay")
	assert.Equal(t, 1, r.told(deploy.TopicDatabaseBackupFailed), "one notice for the whole streak")

	r.db.fail, r.db.gone, r.db.tablesSeen = map[string]deploy.DatabaseAnswer{}, map[string]bool{}, 3
	assert.False(t, r.night().Failing)
	r.db.fail["save"] = deploy.DatabaseAnswer{Error: "exit code 1", ExitCode: 1}
	r.night()
	assert.Equal(t, 2, r.told(deploy.TopicDatabaseBackupFailed), "a new streak is new")
}

// TestDatabases_AMachineOffAtNightIsBackedUpAsItReturns: told once after an hour, however many nights it stays away.
func TestDatabases_AMachineOffAtNightIsBackedUpAsItReturns(t *testing.T) {
	r := newDatabaseRig(t, "mariadb")
	due := *r.view().NextRunAt
	r.db.away[dbMachine] = true
	r.now = due.Add(10 * time.Minute)
	assert.Equal(t, 50*time.Minute, r.pass())
	assert.Empty(t, r.view().Dumps)
	for _, later := range []time.Duration{time.Hour, 2 * time.Hour, 50 * time.Hour} {
		r.now = due.Add(later)
		r.pass()
	}
	v := r.view()
	require.Equal(t, []string{"schedule failed"}, statuses(v.Dumps))
	assert.Contains(t, v.Dumps[0].Error, "missed: no runner on "+dbMachine)
	assert.Equal(t, 1, r.told(deploy.TopicDatabaseBackupFailed))

	r.db.away[dbMachine] = false
	r.pass()
	v = r.view()
	assert.Equal(t, []string{"schedule succeeded", "schedule failed"}, statuses(v.Dumps))
	assert.False(t, v.Failing)
	assert.True(t, v.NextRunAt.After(r.now))
}

// TestDatabases_ADumpStillGoingAtTheNextNight: the one going on is the night's, and no second one starts beside it.
func TestDatabases_ADumpStillGoingAtTheNextNight(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	hold := make(chan struct{})
	r.db.hold = hold
	_, err := r.svc.BackUpDatabase(t.Context(), r.id)
	require.NoError(t, err)
	_, err = r.svc.BackUpDatabase(t.Context(), r.id)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	due := *r.view().NextRunAt
	r.now = due
	_, err = r.svc.RunDueDatabases(t.Context())
	require.NoError(t, err)
	close(hold)
	deploy.WaitForDatabases(r.svc)
	v := r.view()
	assert.Equal(t, []string{"manual succeeded"}, statuses(v.Dumps))
	assert.Equal(t, due.AddDate(0, 0, 1), *v.NextRunAt)
}

func TestDatabases_KeepsTheNewestAndCopiesEachToTheBucket(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	assert.Equal(t, 0, len(r.night().Dumps[0].BucketError))
	assert.False(t, r.view().Dumps[0].InBucket, "without a bucket a dump is on its machine alone")
	r.db.bucket = true
	r.night()
	r.night()
	require.True(t, r.view().Dumps[0].InBucket)
	assert.Len(t, r.db.objects, 2)
	assert.Len(t, r.db.files[dbMachine], 2)

	r.db.refuse = errors.New("s3.internal.example.com said no")
	for range 4 {
		r.night()
	}
	v := r.view()
	assert.Equal(t, 1, r.told(deploy.TopicDatabaseBackupFailed), "a copy that never left the machine is told once")
	assert.NotContains(t, v.Dumps[0].BucketError, "s3.internal.example.com", "where the instance keeps its backups is its Owners' to know")
	require.Len(t, v.Dumps, 3)
	assert.True(t, v.Dumps[2].InBucket, "the newest one that is off the machine outlives newer ones that are not")
}

func TestDatabases_RestoreRefusals(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	dump := r.night().Dumps[0]
	_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "shop-db")
	require.ErrorContains(t, err, "confirm must repeat the stack's name, Shop DB")
	r.db.fail["save"] = deploy.DatabaseAnswer{Error: "x", ExitCode: 1}
	_, err = r.svc.RestoreDatabase(r.person(), r.id, r.night().Dumps[0].ID, "Shop DB")
	require.ErrorContains(t, err, "only a backup that ended well")
	_, err = r.svc.Deploy(t.Context(), deploy.DeployRequest{StackID: r.id, TriggeredBy: "u-alice"})
	require.NoError(t, err)
	_, err = r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.ErrorContains(t, err, "is being deployed")
	assert.NotContains(t, r.db.steps, "load")
}

// TestDatabases_ARestoreThatFailsNeverReachesTheSwap: the live data changes in the last step alone, and only once what is there
// now is backed up.
func TestDatabases_ARestoreThatFailsNeverReachesTheSwap(t *testing.T) {
	bad := deploy.DatabaseAnswer{Error: "exit code 1", ExitCode: 1}
	for _, tt := range []struct {
		name  string
		spoil func(*fakeDatabase)
		steps []string
		want  string
	}{
		{"the database does not take it", func(f *fakeDatabase) { f.fail["load"] = bad }, []string{"load"}, "nothing in it was changed"},
		{"what is there cannot be backed up", func(f *fakeDatabase) { f.fail["save"] = bad }, []string{"load", "save"}, "nothing in it was changed"},
		{"the runner goes away while it loads", func(f *fakeDatabase) { f.gone["load"] = true }, []string{"load"}, "nothing in the database was changed"},
		{"there is no room for both", func(f *fakeDatabase) { f.fail["load"] = deploy.DatabaseAnswer{Error: "x", ExitCode: 67} }, []string{"load"}, "needs 1024 MB free to hold both"},
		{"the swap says it went back", func(f *fakeDatabase) { f.fail["swap"] = deploy.DatabaseAnswer{Error: "x", ExitCode: 10} }, []string{"load", "save", "swap"}, "the data from before the restore is still there"},
		{"the swap never ran", func(f *fakeDatabase) { f.fail["swap"] = deploy.DatabaseAnswer{Error: "x", NeverStarted: true} }, []string{"load", "save", "swap"}, "the data from before the restore is still there"},
		{"the container restarts under the swap", func(f *fakeDatabase) { f.fail["swap"] = deploy.DatabaseAnswer{Error: "x", ExitCode: 137} }, []string{"load", "save", "swap"}, "restore the backup made just before, on 11 December 2026 at 03:"},
		{"the swap ends with a code its caller can give too", func(f *fakeDatabase) { f.fail["swap"] = bad }, []string{"load", "save", "swap"}, "may hold the restored data, the data from before, or some of each"},
		{"the swap runs out of time", func(f *fakeDatabase) { f.fail["swap"] = deploy.DatabaseAnswer{Error: "x"} }, []string{"load", "save", "swap"}, "may hold the restored data, the data from before, or some of each"},
		{"the runner goes away at the swap", func(f *fakeDatabase) { f.gone["swap"] = true }, []string{"load", "save", "swap"}, "may hold the restored data, the data from before, or some of each"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newDatabaseRig(t, "postgres")
			dump := r.night().Dumps[0]
			tt.spoil(r.db)
			r.db.steps = nil
			_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
			require.NoError(t, err)
			deploy.WaitForDatabases(r.svc)
			v := r.view()
			assert.Equal(t, tt.steps, r.db.steps)
			assert.Equal(t, deploy.DumpFailed, v.Last.Status)
			assert.Contains(t, v.Last.Error, tt.want)
			assert.Empty(t, v.Busy)
			assert.Contains(t, r.db.files[dbMachine], dump.File)
			assert.Equal(t, 1, r.told(deploy.TopicDatabaseRestored))
		})
	}
}

func TestDatabases_ARestoreKeepsWhatItReplacedAndBlocksADeploy(t *testing.T) {
	r := newDatabaseRig(t, "mariadb")
	r.db.bucket = true
	dump := r.night().Dumps[0]
	r.now = r.now.Add(time.Hour)
	r.db.files[dbMachine][dump.File] = "torn" // the bucket's copy makes up for a file that went bad
	hold := make(chan struct{})
	r.db.hold = hold
	r.db.steps = nil
	_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.NoError(t, err)
	_, err = r.svc.Deploy(t.Context(), deploy.DeployRequest{StackID: r.id, TriggeredBy: "u-alice"})
	require.ErrorContains(t, err, "is being restored")
	close(hold)
	deploy.WaitForDatabases(r.svc)

	v := r.view()
	assert.Equal(t, []string{"load", "load", "save", "swap"}, r.db.steps)
	require.Equal(t, deploy.DumpSucceeded, v.Last.Status, v.Last.Error)
	require.Equal(t, []string{"restore succeeded", "schedule succeeded"}, statuses(v.Dumps))
	assert.Equal(t, v.Dumps[0].ID, v.Last.BeforeDumpID)
	assert.True(t, v.Dumps[0].InBucket)
	assert.Len(t, r.db.files[dbMachine], 2, "the copy fetched for the restore does not stay")

	r.db.tablesSeen = 0
	_, err = r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	v = r.view()
	assert.Equal(t, deploy.DumpSucceeded, v.Last.Status, "a database that was wiped is what a restore is for")
	assert.Empty(t, v.Last.BeforeDumpID)
	assert.Len(t, v.Dumps, 2)
}

// TestDatabases_ARestartEndsWhatWasRunning says whether the data can have changed.
func TestDatabases_ARestartEndsWhatWasRunning(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	dump := r.night().Dumps[0]
	require.NoError(t, r.store.StackDatabases.StartRestore(t.Context(), &deploy.DatabaseRestore{ID: "r-1", StackID: r.id, DumpID: dump.ID, DumpAt: r.now, Step: "loading", Status: deploy.DumpRunning, StartedBy: "u-alice", StartedAt: r.now}, 20))
	require.NoError(t, r.svc.EndLostDatabaseWork(t.Context()))
	assert.Equal(t, "the server restarted while it ran; nothing in the database was changed", r.view().Last.Error)
}

func TestDatabases_ADeletedStacksDumpsStayThirtyDays(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	r.db.bucket = true
	r.night()
	require.NoError(t, r.svc.DeleteStack(t.Context(), r.id))
	require.NoError(t, r.svc.SweepDatabaseDumps(t.Context()))
	r.now = r.now.Add(29 * 24 * time.Hour)
	require.NoError(t, r.svc.SweepDatabaseDumps(t.Context()))
	assert.Len(t, r.db.files[dbMachine], 1)
	r.now = r.now.Add(2 * 24 * time.Hour)
	require.NoError(t, r.svc.SweepDatabaseDumps(t.Context()))
	assert.Empty(t, r.db.files[dbMachine])
	assert.Empty(t, r.db.objects)
	left, err := r.store.StackDatabases.ListDumps(t.Context(), r.id, 10)
	require.NoError(t, err)
	assert.Empty(t, left)
}

// TestDatabases_ATokenNeverKeepsLess: switching backups off and keeping fewer lose dumps, so a person does it.
func TestDatabases_ATokenNeverKeepsLess(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	token := identity.WithActor(t.Context(), identity.Actor{ID: "u-alice"})
	for _, in := range []deploy.DatabaseChange{{Enabled: ptr(false)}, {Keep: ptr(1)}} {
		_, err := r.svc.ChangeDatabase(token, r.id, in)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		_, err = r.svc.ChangeDatabase(r.person().Context(), r.id, in)
		require.NoError(t, err)
	}
	_, err := r.svc.ChangeDatabase(token, r.id, deploy.DatabaseChange{Enabled: on(), Keep: ptr(9)})
	require.NoError(t, err)
}

func TestDatabases_ConnectHandsTheStringToAnAppAndNamesNoValue(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	app := seedStack(t, r.store)
	connect := func(in deploy.ConnectInput) (*deploy.Connected, error) {
		return r.svc.ConnectDatabase(t.Context(), r.id, in)
	}
	_, err := connect(deploy.ConnectInput{StackID: app.ID})
	require.ErrorContains(t, err, "containers meet only on one machine")
	app.Machine = dbMachine
	app.Env = map[string]string{"DATABASE_URL": "sqlite:///data"}
	_, err = r.svc.UpdateStack(t.Context(), *app)
	require.NoError(t, err)
	_, err = connect(deploy.ConnectInput{StackID: app.ID})
	require.ErrorIs(t, err, apperrs.ErrConflict)

	made, err := connect(deploy.ConnectInput{StackID: app.ID, Replace: true})
	require.NoError(t, err)
	require.NotNil(t, made.DatabaseDeploy, "the database joins the app's network at its next deploy")
	db, err := r.svc.GetStack(t.Context(), r.id)
	require.NoError(t, err)
	got, err := r.svc.GetStack(t.Context(), app.ID)
	require.NoError(t, err)
	want := "postgresql://app:" + db.Env["POSTGRES_PASSWORD"] + "@shop-db:5432/app"
	assert.Equal(t, want, got.Env["DATABASE_URL"])
	assert.Equal(t, "api_default", db.Env["APP_NETWORK"])
	conn, err := r.svc.DatabaseConnection(r.person(), r.id)
	require.NoError(t, err)
	assert.Equal(t, want, conn.Inside)
	assert.Empty(t, conn.Outside)
	users, _, err := r.svc.DatabaseUsers(t.Context(), r.id)
	require.NoError(t, err)
	assert.Equal(t, []deploy.DatabaseUser{{ID: app.ID, Name: app.Name}}, users)

	pending, err := r.store.Outbox.Unpublished(t.Context(), 500)
	require.NoError(t, err)
	for _, e := range pending {
		assert.NotContains(t, string(e.Payload), db.Env["POSTGRES_PASSWORD"], e.Topic)
	}
	for _, tool := range deploy.MCPTools(r.svc) {
		if tool.Name != "stack_get" {
			continue
		}
		answer, err := tool.Call(t.Context(), []byte(`{"id":"`+r.id+`"}`))
		require.NoError(t, err)
		assert.NotContains(t, fmt.Sprintf("%+v", answer), db.Env["POSTGRES_PASSWORD"])
	}
}

func TestDatabases_AStackWithNoDatabaseHasNone(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	app := seedStack(t, r.store)
	_, err := r.svc.Database(t.Context(), app.ID)
	require.ErrorContains(t, err, "PostgreSQL or MariaDB template")
}

// TestDatabases_AMovedStackIsBackedUpWhereItStillRuns, and once it has deployed on the new machine, which starts empty, a
// backup made on the old one is brought over and restored there.
func TestDatabases_AMovedStackIsBackedUpWhereItStillRuns(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	deployed := func(id, machine string) {
		require.NoError(t, r.store.Deploys.Create(t.Context(), &deploy.Deploy{ID: id, StackID: r.id, ServiceID: r.id, Service: "Shop DB", Target: machine, Kind: deploy.KindDeploy,
			Status: deploy.StatusHealthy, Strategy: deploy.StrategyCompose, CreatedAt: r.now, UpdatedAt: r.now}))
	}
	deployed("dep-1", dbMachine)
	stack, err := r.svc.GetStack(t.Context(), r.id)
	require.NoError(t, err)
	stack.Machine = "m-2"
	_, err = r.svc.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)
	dump := r.night().Dumps[0]
	require.Equal(t, dbMachine, dump.Machine)

	r.now = r.now.Add(time.Hour)
	deployed("dep-2", "m-2")
	_, err = r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	v := r.view()
	require.Equal(t, deploy.DumpSucceeded, v.Last.Status, v.Last.Error)
	assert.Equal(t, "m-2", v.Dumps[0].Machine)
	assert.Len(t, r.db.files["m-2"], 1, "the backup of the new machine's own data, and not the file that was brought over")

	r.db.away[dbMachine] = true
	_, err = r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	assert.Contains(t, r.view().Last.Error, "it is only on "+dbMachine)
}

// TestDatabases_ASwapThatBrokeOffLeavesTheOldDataForAPerson: it is listed with its size, a later restore neither takes its name
// nor removes it, and once the runner is back what is only rubbish goes by itself.
func TestDatabases_ASwapThatBrokeOffLeavesTheOldDataForAPerson(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	dump := r.night().Dumps[0]
	restore := func() {
		_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
		require.NoError(t, err)
		deploy.WaitForDatabases(r.svc)
	}
	r.db.gone["swap"], r.db.gone["tidy"] = true, true
	r.db.left = []string{"nexul_replaced_ab12cd34 5000", "a line of something else"}
	deploy.DatabasesWoken(r.svc)
	restore()
	require.Empty(t, r.view().Leftovers)
	assert.True(t, deploy.DatabasesWoken(r.svc), "the loop looks again soon, not at the next night")

	r.db.gone = map[string]bool{}
	assert.Equal(t, time.Minute, r.pass())
	left := []deploy.DatabaseLeftover{{Name: "nexul_replaced_ab12cd34", Bytes: 5000}}
	assert.Equal(t, left, r.view().Leftovers)
	restore()
	assert.Equal(t, deploy.DumpSucceeded, r.view().Last.Status)
	assert.Equal(t, left, r.view().Leftovers)
	assert.NotContains(t, r.db.steps, "forget")

	_, err := r.svc.RemoveDatabaseLeftover(r.person(), r.id, "nexul_replaced_00000000")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	v, err := r.svc.RemoveDatabaseLeftover(r.person(), r.id, left[0].Name)
	require.NoError(t, err)
	assert.Empty(t, v.Leftovers)
	assert.Empty(t, v.Busy)
}

// TestDatabases_AFileBroughtOverForARestoreThatBrokeOffIsNotInTheWay: left on the machine, it had every later restore of that
// backup refused, and took its room for good.
func TestDatabases_AFileBroughtOverForARestoreThatBrokeOffIsNotInTheWay(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	r.db.bucket = true
	dump := r.night().Dumps[0]
	delete(r.db.files[dbMachine], dump.File)
	restore := func() *deploy.DatabaseRestore {
		_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
		require.NoError(t, err)
		deploy.WaitForDatabases(r.svc)
		return r.view().Last
	}
	breakOff := func() {
		r.db.leaves = true
		require.Equal(t, deploy.DumpFailed, restore().Status)
		require.Len(t, r.db.files[dbMachine], 1, "the runner went away before it could be removed")
		r.db.leaves, r.db.away = false, map[string]bool{}
	}
	breakOff()
	last := restore()
	require.Equal(t, deploy.DumpSucceeded, last.Status, last.Error)

	r.db.files[dbMachine] = map[string]string{}
	breakOff()
	r.now = r.now.Add(time.Hour)
	r.pass()
	assert.Empty(t, r.db.files[dbMachine], "nor does it stay when nobody tries again")
}

// TestDatabases_AFailedDumpsFileGoes, which a runner that lost its connection as it finished may have kept.
func TestDatabases_AFailedDumpsFileGoes(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	r.db.gone["save"], r.db.keeps = true, true
	require.Equal(t, deploy.DumpFailed, r.night().Dumps[0].Status)
	r.pass() // the first clean-up may have come with the night's dump
	assert.Empty(t, r.db.files[dbMachine])
}

func TestDatabases_DumpsMadeByHandPushNoNightlyOneOut(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	r.night()
	r.night()
	for range 4 {
		r.now = r.now.Add(time.Minute)
		_, err := r.svc.BackUpDatabase(t.Context(), r.id)
		require.NoError(t, err)
		deploy.WaitForDatabases(r.svc)
	}
	assert.Equal(t, []string{"manual succeeded", "manual succeeded", "schedule succeeded", "schedule succeeded"}, statuses(r.view().Dumps))
}

// TestDatabases_AClockThatWentBackRemovesNoNewDump: the newest is the one stored last.
func TestDatabases_AClockThatWentBackRemovesNoNewDump(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	r.night()
	r.night()
	r.now = r.now.AddDate(0, 0, -30)
	made, err := r.svc.BackUpDatabase(t.Context(), r.id)
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	require.NoError(t, r.store.StackDatabases.ChangeSettings(t.Context(), deploy.DatabaseSettings{StackID: r.id}, func(d *deploy.DatabaseSettings) (*deploy.Dump, []eventbus.OutboxEvent, error) {
		at := r.now
		d.NextRunAt = &at
		return nil, nil, nil
	}))
	r.pass()
	v := r.view()
	require.Len(t, v.Dumps, 3)
	assert.Equal(t, []any{deploy.DumpScheduled, r.now}, []any{v.Dumps[0].Origin, v.Dumps[0].StartedAt})
	assert.Equal(t, made.ID, v.Dumps[1].ID)
}

func TestDatabases_ANightThatMetADeployIsTriedOnceMore(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	due := *r.view().NextRunAt
	require.NoError(t, r.store.Deploys.Create(t.Context(), &deploy.Deploy{ID: "dep-1", StackID: r.id, ServiceID: r.id, Service: "Shop DB", Target: dbMachine, Kind: deploy.KindDeploy,
		Status: deploy.StatusRunning, Strategy: deploy.StrategyCompose, CreatedAt: due, UpdatedAt: due}))
	r.now = due
	assert.Equal(t, time.Minute, r.pass())
	assert.Empty(t, r.view().Dumps, "a deploy going on is waited for")

	require.NoError(t, r.store.Deploys.UpdateStatus(t.Context(), "dep-1", deploy.StatusHealthy))
	r.now = due.Add(2 * time.Minute)
	r.db.fail["save"] = deploy.DatabaseAnswer{Error: "exit code 137", ExitCode: 137}
	r.pass()
	v := r.view()
	require.Equal(t, []string{"schedule failed"}, statuses(v.Dumps))
	assert.Equal(t, r.now.Add(10*time.Minute), *v.NextRunAt)
	assert.Zero(t, r.told(deploy.TopicDatabaseBackupFailed), "nobody is told while it is tried again")

	r.night()
	assert.Equal(t, 1, r.told(deploy.TopicDatabaseBackupFailed))
	assert.True(t, r.view().NextRunAt.After(due.Add(20*time.Hour)), "one more try a night")
}

// TestDatabases_ADeletedStackLosesNoDumpToADumpStillRunning: the delete said how many stay for 30 days.
func TestDatabases_ADeletedStackLosesNoDumpToADumpStillRunning(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	keep := 20
	_, err := r.svc.ChangeDatabase(t.Context(), r.id, deploy.DatabaseChange{Keep: &keep})
	require.NoError(t, err)
	for range 9 {
		r.night()
	}
	hold := make(chan struct{})
	r.db.hold = hold
	_, err = r.svc.BackUpDatabase(t.Context(), r.id)
	require.NoError(t, err)
	require.NoError(t, r.svc.DeleteStack(t.Context(), r.id))
	close(hold)
	deploy.WaitForDatabases(r.svc)
	left, err := r.store.StackDatabases.ListDumps(t.Context(), r.id, 50)
	require.NoError(t, err)
	assert.Len(t, left, 10)
}

// noDeployTo refuses Deploy to on one machine.
type noDeployTo struct {
	allowGate
	machine string
}

func (g noDeployTo) RequireMachineOfStack(_ context.Context, name string, _ permissions.Action) error {
	if name == g.machine {
		return apperrs.ErrForbidden
	}
	return nil
}

// TestDatabases_NamingAnotherMachineOpensNothingOnThisOne: until the stack deploys there its database is still on the old one.
func TestDatabases_NamingAnotherMachineOpensNothingOnThisOne(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	require.NoError(t, r.store.Deploys.Create(t.Context(), &deploy.Deploy{ID: "dep-1", StackID: r.id, ServiceID: r.id, Service: "Shop DB", Target: dbMachine, Kind: deploy.KindDeploy,
		Status: deploy.StatusHealthy, Strategy: deploy.StrategyCompose, CreatedAt: r.now, UpdatedAt: r.now}))
	dump := r.night().Dumps[0]
	stack, err := r.svc.GetStack(t.Context(), r.id)
	require.NoError(t, err)
	stack.Machine = "m-2"
	r.svc.SetGate(noDeployTo{machine: dbMachine})
	_, err = r.svc.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)

	_, dumping := r.svc.BackUpDatabase(t.Context(), r.id)
	_, restoring := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	_, changing := r.svc.ChangeDatabase(t.Context(), r.id, deploy.DatabaseChange{Enabled: on()})
	_, showing := r.svc.DatabaseConnection(r.person(), r.id)
	_, connecting := r.svc.ConnectDatabase(t.Context(), r.id, deploy.ConnectInput{StackID: "svc-1"})
	for _, err := range []error{dumping, restoring, changing, showing, connecting} {
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	}

	stack.ProjectID = ""
	require.NoError(t, r.store.Stacks.Update(t.Context(), stack))
	r.db.steps = nil
	_, dumping = r.svc.BackUpDatabase(t.Context(), r.id)
	_, restoring = r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	_, showing = r.svc.DatabaseConnection(r.person(), r.id)
	for _, err := range []error{dumping, restoring, showing} {
		require.ErrorIs(t, err, apperrs.ErrForbidden, "a stack outside every project")
	}
	assert.Empty(t, r.db.steps)
}

func TestDatabaseUsers_MatchAWholePasswordAndNeverAPartOfOne(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	db, err := r.svc.GetStack(t.Context(), r.id)
	require.NoError(t, err)
	secret := db.Env["POSTGRES_PASSWORD"]
	app := seedStack(t, r.store)
	for value, uses := range map[string]bool{
		secret: true, "postgresql://app:" + secret + "@10.0.0.1:5433/app": true, "postgresql://app:other@shop-db:5432/app": true,
		"x" + secret: false, "https://example.com/?k=" + secret: false, "postgresql://app:" + secret + "1@db:5432/app": false,
	} {
		app.Env = map[string]string{"V": value}
		_, err := r.svc.UpdateStack(t.Context(), *app)
		require.NoError(t, err)
		users, _, err := r.svc.DatabaseUsers(t.Context(), r.id)
		require.NoError(t, err)
		assert.Equal(t, uses, len(users) == 1, value)
	}
}

// TestDatabases_AServerThatStopsDuringASwapStillNamesTheBackup: its own context is over by then, and the backup is what the
// person needs to know of.
func TestDatabases_AServerThatStopsDuringASwapStillNamesTheBackup(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	dump := r.night().Dumps[0]
	server, stop := context.WithCancel(t.Context())
	defer stop()
	r.svc.SetDatabases(server, r.store.StackDatabases, r.db, r.db)
	r.db.swapping, r.db.gone["swap"] = stop, true
	_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	v := r.view()
	require.NotEmpty(t, v.Last.BeforeDumpID)
	assert.Contains(t, v.Last.Error, "restore the backup made just before, on 11 December 2026 at 03:")
}

// TestDatabases_TheBackupBeforeABrokenRestoreOutlivesLaterTries, as long as the database that restore set aside is there.
func TestDatabases_TheBackupBeforeABrokenRestoreOutlivesLaterTries(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	dump := r.night().Dumps[0]
	restore := func() {
		r.now = r.now.Add(time.Minute)
		_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
		require.NoError(t, err)
		deploy.WaitForDatabases(r.svc)
	}
	r.db.fail["swap"] = deploy.DatabaseAnswer{Error: "x", ExitCode: 137}
	r.db.gone["tidy"] = true
	restore()
	before := r.view().Last.BeforeDumpID
	r.db.fail, r.db.gone = map[string]deploy.DatabaseAnswer{}, map[string]bool{}
	r.db.left = []string{"nexul_replaced_" + before[len(before)-8:] + " 5000"}
	kept := func() (ids []string) {
		for _, d := range r.view().Dumps {
			if d.Origin == deploy.DumpBeforeRestore {
				ids = append(ids, d.ID)
			}
		}
		return ids
	}
	for range 5 {
		restore()
	}
	assert.Len(t, kept(), 4)
	assert.Contains(t, kept(), before)

	r.db.left = nil
	restore()
	assert.Len(t, kept(), 3)
	assert.NotContains(t, kept(), before)
}

// TestDatabases_AContainerThatStaysStoppedIsLookedAtLessAndLess, and at once again when it is seen to run.
func TestDatabases_AContainerThatStaysStoppedIsLookedAtLessAndLess(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	dump := r.night().Dumps[0]
	r.db.gone["swap"], r.db.gone["tidy"] = true, true
	_, err := r.svc.RestoreDatabase(r.person(), r.id, dump.ID, "Shop DB")
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	r.db.looks = 0
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		wait := r.pass()
		assert.Equal(t, want*time.Minute, wait)
		r.now = r.now.Add(wait - time.Second)
		assert.Equal(t, time.Second, r.pass(), "not before its time")
		r.now = r.now.Add(time.Second)
	}
	assert.Equal(t, 8, r.db.looks)

	r.db.gone = map[string]bool{}
	_, err = r.svc.BackUpDatabase(t.Context(), r.id)
	require.NoError(t, err)
	deploy.WaitForDatabases(r.svc)
	r.pass()
	assert.Equal(t, 9, r.db.looks)
}

// TestDatabase_NamesItselfOnlyToWhoReadsItsVariables: the name is a value of the stack's environment, which a reader who may
// not change the stack is sent empty everywhere else.
func TestDatabase_NamesItselfOnlyToWhoReadsItsVariables(t *testing.T) {
	t.Parallel()
	r := newDatabaseRig(t, "postgres")
	stack, err := r.svc.GetStack(t.Context(), r.id)
	require.NoError(t, err)
	stack.Env = map[string]string{"POSTGRES_USER": "acme-admin", "POSTGRES_DB": "acme_orders", "POSTGRES_PASSWORD": "made-up-password"}
	_, err = r.svc.UpdateStack(t.Context(), *stack)
	require.NoError(t, err)
	assert.Equal(t, "acme_orders", r.view().Name)

	r.svc.SetGate(refusingGate{refused: map[permissions.Action]bool{permissions.StacksWrite: true}})
	read := r.view()
	assert.Empty(t, read.Name)
	assert.Equal(t, "postgres", read.Engine, "the rest of its backups stay theirs to read")
}

func TestRunDatabaseBackups_ANightPlannedWhileTheClockRanAhead_IsPlannedAgain(t *testing.T) {
	r := newDatabaseRig(t, "postgres")
	rightNow, tonight := r.now, *r.view().NextRunAt
	r.now = rightNow.AddDate(3, 0, 0)
	r.pass()
	r.now = rightNow
	require.True(t, r.view().NextRunAt.After(tonight.AddDate(2, 0, 0)))

	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		r.svc.RunDatabaseBackups(ctx, slog.New(slog.DiscardHandler))
	}()
	assert.Eventually(t, func() bool { return r.view().NextRunAt.Equal(tonight) }, 30*time.Second, 5*time.Millisecond)
	stop()
	<-ended
}
