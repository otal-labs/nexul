package install

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// killed is the process ending at a command: nexul handles no signal, so Ctrl-C, a dropped ssh and a reboot all end it so.
type killed struct{}

func survive(fn func() error) (died bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(killed); !ok {
				panic(r)
			}
			died = true
		}
	}()
	return false, fn()
}

// machine stands in for the service manager and the servers it runs: a restart starts whatever binary is in place, the
// new server migrates the database, and the old one answers only on a database from before.
type machine struct {
	*testHost
	t       *testing.T
	server  Unit
	db      string
	broken  bool // the new server never answers
	crashes bool // the new server crashes soon after each start, having answered
	pid     int
	running map[string]string
	owner   string // who the database a rollback put back belongs to
	n       int
	killAt  int
	at      string
}

const (
	oldServer  = "old"
	betaServer = "a beta in between"
	newServer  = "nexul-server-binary"
)

func upgradeMachine(t *testing.T, broken bool) *machine {
	t.Helper()
	th := newTestHost(t)
	u, db := th.serverBefore(t)
	m := &machine{testHost: th, t: t, server: *u, db: db, broken: broken, running: map[string]string{u.Name: oldServer}, owner: "nexul"}
	for _, name := range []string{"nexul-runner-instance", "nexul-automations-instance"} {
		u, err := th.loadUnit(name)
		require.NoError(t, err)
		u.Version = "v0.2.0"
		require.NoError(t, os.WriteFile(u.Exec, []byte("old"), 0o755))
		require.NoError(t, th.saveUnit(*u))
		m.running[name] = "old"
	}
	th.set(u.Exec+".next rehearse", "3 migrations ran on a copy in 0.4s", nil)
	th.answerInMemory()
	th.exec.onRun = m.run
	m.answer()
	return m
}

// answerInMemory leaves nothing but the clock in how long a wait takes, for a test whose clock is virtual: on a real one
// a loaded machine misses a short wait that ends in an answer.
func (th *testHost) answerInMemory() {
	th.HealthTimeout, th.SteadyFor, th.PollInterval = 3*time.Minute, time.Minute, time.Minute
	th.HTTP = &http.Client{Transport: inMemory{release: th.release.handler(), instance: th.instance.handler()}}
}

// inMemory answers a request on the spot, so nothing but the virtual clock decides how long a wait takes.
type inMemory struct{ release, instance http.Handler }

func (i inMemory) RoundTrip(r *http.Request) (*http.Response, error) {
	h := i.release
	if strings.HasPrefix(r.URL.String(), "http://127.0.0.1") && !strings.HasPrefix(r.URL.Path, "/v") {
		h = i.instance
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

// upgrade runs `nexul upgrade` under a virtual clock and says whether it was killed.
func (m *machine) upgrade() (died bool, err error) {
	synctest.Test(m.t, func(t *testing.T) {
		died, err = survive(func() error { return m.Upgrade(t.Context(), "v0.2.1") })
	})
	return died, err
}

func (m *machine) run(line string) {
	m.n++
	if m.n == m.killAt {
		m.at = strings.ReplaceAll(line, m.root, "")
		panic(killed{})
	}
	if bin, ok := strings.CutSuffix(line, " version"); ok {
		m.set(line, map[string]string{oldServer: "v0.2.0", betaServer: "v0.2.1-beta.1", newServer: "v0.2.1"}[readFile(m.t, bin)], nil)
	}
	if strings.HasSuffix(line, goingBackSuffix+" help") {
		m.set(line, "version | rehearse", nil)
	}
	if bin, _, ok := strings.Cut(line, " rehearse --db "); ok && strings.HasSuffix(bin, goingBackSuffix) {
		m.set(line, "0 migrations ran on a copy", nil)
		if readFile(m.t, m.db) != "a database" {
			m.set(line, "", errors.New("database schema 0290 is newer than this binary (v0.2.0)"))
		}
	}
	if name, ok := strings.CutPrefix(line, "systemctl restart "); ok {
		name = strings.TrimSuffix(name, ".service")
		u, err := m.loadUnit(name)
		require.NoError(m.t, err)
		m.running[name] = readFile(m.t, u.Exec)
		if m.running[name] == newServer {
			require.NoError(m.t, os.WriteFile(m.db, []byte("migrated"), 0o600))
		}
	}
	if strings.HasPrefix(line, "systemctl show --property=MainPID ") {
		if m.crashes && m.running[m.server.Name] == newServer {
			m.pid++
		}
		m.set(line, fmt.Sprintf("MainPID=%d", 100+m.pid), nil)
	}
	if name, ok := strings.CutPrefix(line, "systemctl disable --now "); ok {
		delete(m.running, strings.TrimSuffix(name, ".service"))
	}
	if strings.HasPrefix(line, m.server.Exec+" rollback") {
		require.NotContains(m.t, m.running, m.server.Name, "a rollback under a running server")
		require.NoError(m.t, os.WriteFile(m.db, []byte("a database"), 0o600))
		m.owner = "root"
	}
	if strings.HasPrefix(line, "chown -R nexul:nexul "+m.db) {
		m.owner = "nexul"
	}
	m.answer()
}

// answer has the instance's port say what the server running now would.
func (m *machine) answer() {
	version, up := "v0.2.0", false
	switch m.running[m.server.Name] {
	case oldServer:
		up = readFile(m.t, m.db) == "a database" && m.owner == "nexul"
	case betaServer:
		version, up = "v0.2.1-beta.1", readFile(m.t, m.db) == "used on the beta"
	case newServer:
		version, up = "v0.2.1", !m.broken
	}
	if !up {
		for _, path := range []string{"/", "/readyz", "/api/about"} {
			m.instance.answer(path, http.StatusBadGateway, "")
		}
		return
	}
	m.instance.answer("/readyz", http.StatusOK, `{"ready":true}`)
	m.instance.answer("/api/about", http.StatusOK, fmt.Sprintf(`{"product":"nexul","version":%q}`, version))
}

// assertSettled checks that every service runs wanted, on a record that says so, with nothing left of the way there.
func (m *machine) assertSettled(version string, wanted map[string]string, why string) {
	m.t.Helper()
	assert.Equal(m.t, wanted, m.running, why)
	u, err := m.loadUnit(m.server.Name)
	require.NoError(m.t, err)
	assert.Equal(m.t, version, u.Version, why)
	assert.False(m.t, u.Pending, why)
	assert.Equal(m.t, wanted[m.server.Name], readFile(m.t, u.Exec), why)
	assert.NoFileExists(m.t, u.Exec+previousSuffix, why)
	assert.NoFileExists(m.t, u.Exec+goingBackSuffix, why)
	assert.Equal(m.t, "nexul", m.owner, why)
}

var (
	allNew = map[string]string{"nexul-server": newServer, "nexul-runner-instance": "nexul-runner-binary", "nexul-automations-instance": "nexul-automations-binary"}
	allOld = map[string]string{"nexul-server": oldServer, "nexul-runner-instance": "old", "nexul-automations-instance": "old"}
)

// Every command an upgrade runs is tried as the one it ends at, then every command of the run after that. The run
// nobody ends leaves every service on the new release, or, when the new server never answers, the server and its
// database on the one before. Two kills that leave the machine the same are one case.
func TestUpgrade_KilledAtAnyCommandAndAgain_TheNextRunSettlesIt(t *testing.T) {
	for name, tt := range map[string]struct{ broken, crashes bool }{
		"the new server works": {}, "the new server never answers": {broken: true}, "the new server answers and crashes, each time": {crashes: true},
	} {
		t.Run(name, func(t *testing.T) {
			left := map[string]bool{}
			// run kills the upgrade at each of kills in turn, and settles what that left unless it was settled before.
			run := func(kills ...int) (killedAtAll, isNew bool) {
				m := upgradeMachine(t, tt.broken)
				m.crashes = tt.crashes
				var at []string
				for _, k := range kills {
					m.n, m.killAt = 0, k
					died, _ := m.upgrade() //nolint:errcheck // a killed run returns nothing, and one that ends is not a case
					if !died {
						return false, false
					}
					at = append(at, m.at)
				}
				state := m.state()
				if left[state] {
					return true, false
				}
				left[state] = true
				m.n, m.killAt = 0, 0
				_, err := m.upgrade()
				why := fmt.Sprintf("killed at %q; the next run said: %v\n%s", at, err, m.out)
				if tt.broken || tt.crashes {
					require.ErrorContains(t, err, "v0.2.0 is running again", why)
					m.assertSettled("v0.2.0", allOld, why)
					return true, true
				}
				require.NoError(t, err, why)
				m.assertSettled("v0.2.1", allNew, why)
				return true, true
			}
			for first := 1; ; first++ {
				killed, isNew := run(first)
				if !killed {
					break
				}
				for second := 1; isNew; second++ {
					if killed, _ := run(first, second); !killed {
						break
					}
				}
			}
			assert.Greater(t, len(left), 3, "the kills left nothing to tell apart")
		})
	}
}

// state is what the next run goes by: what runs, whose the database is and what it holds, and each unit's record,
// binaries and service. Two machines differ in their passwords and ports, which it leaves out.
func (m *machine) state() string {
	m.t.Helper()
	units, err := m.loadUnits()
	require.NoError(m.t, err)
	files := []string{m.db}
	state := fmt.Sprintf("%v %s\n", m.running, m.owner)
	for _, u := range units {
		state += fmt.Sprintf("%s %s pending=%t service=%t\n", u.Name, u.Version, u.Pending, fileExists(systemd{m.Host}.path(u)))
		files = append(files, u.Exec, u.Exec+previousSuffix, u.Exec+goingBackSuffix, u.Exec+".next")
	}
	for _, path := range files {
		if fileExists(path) {
			state += strings.TrimPrefix(path, m.root) + ": " + readFile(m.t, path) + "\n"
		}
	}
	return state
}

// Between two commands the files change too: each case is what a kill there leaves.
func TestUpgrade_RunAgainOverWhatAKillBetweenTwoFilesLeft_SettlesIt(t *testing.T) {
	write := func(t *testing.T, path, data string) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte(data), 0o755))
	}
	record := func(t *testing.T, m *machine, version string) {
		t.Helper()
		u := m.server
		u.Version = version
		require.NoError(t, m.saveUnit(u))
	}
	for _, tt := range []struct {
		name   string
		broken bool
		left   func(t *testing.T, m *machine)
		back   bool
	}{
		{name: "the binary before set aside, nothing swapped", left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+previousSuffix, oldServer)
		}},
		{name: "swapped, while the old server still runs and answers", left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+previousSuffix, oldServer)
			write(t, m.server.Exec, newServer)
		}},
		{name: "answering, not recorded", left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+previousSuffix, oldServer)
			write(t, m.server.Exec, newServer)
			m.running["nexul-server"] = newServer
		}},
		{name: "recorded, the binary before not removed", left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+previousSuffix, oldServer)
			write(t, m.server.Exec, newServer)
			m.running["nexul-server"] = newServer
			record(t, m, "v0.2.1")
		}},
		{name: "recorded by an earlier installer before the new server answered, which it never does", broken: true, back: true, left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+previousSuffix, oldServer)
			write(t, m.server.Exec, newServer)
			write(t, m.db, "migrated")
			m.running["nexul-server"] = newServer
			record(t, m, "v0.2.1")
		}},
		{name: "decided to go back, the new server still running", broken: true, back: true, left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+goingBackSuffix, oldServer)
			write(t, m.server.Exec, newServer)
			write(t, m.db, "migrated")
			m.running["nexul-server"] = newServer
		}},
		{name: "the database put back days ago, still root's", broken: true, back: true, left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+goingBackSuffix, oldServer)
			daysAgo := time.Date(1999, time.December, 30, 0, 0, 0, 0, time.UTC) // the virtual clock starts at 2000
			require.NoError(t, os.Chtimes(m.server.Exec+goingBackSuffix, daysAgo, daysAgo))
			write(t, m.server.Exec, newServer)
			delete(m.running, "nexul-server")
			m.owner = "root"
		}},
		{name: "a rollback by an earlier installer, stopped between its renames", broken: true, back: true, left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+previousSuffix, oldServer)
			write(t, m.server.Exec, newServer)
			require.NoError(t, os.Rename(m.db, m.db+".rollback"))
			delete(m.running, "nexul-server")
		}},
		{name: "the old binary back in place, its service not", broken: true, back: true, left: func(t *testing.T, m *machine) {
			t.Helper()
			write(t, m.server.Exec+goingBackSuffix, oldServer)
			delete(m.running, "nexul-server")
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := upgradeMachine(t, tt.broken)
			tt.left(t, m)
			if fileExists(m.db) {
				m.answer()
			}

			_, err := m.upgrade()

			why := fmt.Sprintf("the run said: %v\n%s", err, m.out)
			if tt.back {
				require.ErrorContains(t, err, "v0.2.0 is running again", why)
				m.assertSettled("v0.2.0", allOld, why)
				return
			}
			require.NoError(t, err, why)
			m.assertSettled("v0.2.1", allNew, why)
		})
	}
}

// left writes what an upgrade that was cut short ago leaves: the release before under suffix, the new one in place and
// the database migrated by it, with no server running.
func (m *machine) left(suffix string, ago time.Duration) {
	m.t.Helper()
	before := m.server.Exec + suffix
	require.NoError(m.t, os.WriteFile(before, []byte(oldServer), 0o755))
	require.NoError(m.t, os.WriteFile(m.server.Exec, []byte(newServer), 0o755))
	require.NoError(m.t, os.WriteFile(m.db, []byte("migrated"), 0o600))
	at := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC).Add(-ago) // the virtual clock starts at 2000
	require.NoError(m.t, os.Chtimes(before, at, at))
	delete(m.running, m.server.Name)
	m.answer()
}

// Someone who gave up on a slow upgrade, or on one going back, may have worked on the new release for days since: a
// later run that fails must not take that database out of service, nor lose the binary to go back to.
func TestUpgrade_RunAgainLongAfterItWasCutShort_DoesNotGoBackByItself(t *testing.T) {
	for _, suffix := range []string{previousSuffix, goingBackSuffix} {
		t.Run(suffix, func(t *testing.T) {
			m := upgradeMachine(t, true)
			m.left(suffix, 3*24*time.Hour)

			_, err := m.upgrade()

			require.ErrorContains(t, err, "did not go back to v0.2.0 by itself")
			require.ErrorContains(t, err, "run chown nexul:nexul "+m.db+" and run nexul upgrade --version v0.2.0", "root's copy is read-only to the server")
			assert.Empty(t, m.exec.callsTo(m.server.Exec+" rollback"))
			assert.Equal(t, "migrated", readFile(t, m.db))
			assert.Equal(t, oldServer, readFile(t, m.server.Exec+suffix))
			u, err := m.loadUnit(m.server.Name)
			require.NoError(t, err)
			assert.Equal(t, "0.2.1", u.Version, "a released installer told to install v0.2.0 answers \"already\" to a record that says v0.2.0")
		})
	}
}

func TestUpgrade_RunAgainLongAfterARollbackWasCutShort_FinishesTheUpgradeWhenItCan(t *testing.T) {
	m := upgradeMachine(t, false)
	m.left(goingBackSuffix, 3*24*time.Hour)

	_, err := m.upgrade()

	require.NoError(t, err)
	assert.Empty(t, m.exec.callsTo(m.server.Exec+" rollback"))
	m.assertSettled("v0.2.1", allNew, m.out.String())
}

// Without this, the next time the server is down for a moment `nexul upgrade` would take the old upgrade up again.
func TestInstall_OverAnUpgradeThatWasCutShort_ForgetsItOnceTheServerAnswers(t *testing.T) {
	for _, broken := range []bool{false, true} {
		t.Run(fmt.Sprintf("the new server never answers: %t", broken), func(t *testing.T) {
			m := upgradeMachine(t, broken)
			withVersion(t, "v0.2.1")
			for _, suffix := range []string{previousSuffix, goingBackSuffix} {
				m.left(suffix, time.Minute)
			}
			var err error
			synctest.Test(t, func(t *testing.T) { err = m.Install(t.Context(), Options{Yes: true}) })

			require.Equal(t, broken, err != nil, "%v", err)
			assert.Equal(t, broken, fileExists(m.server.Exec+previousSuffix))
			assert.Equal(t, broken, fileExists(m.server.Exec+goingBackSuffix))
		})
	}
}

// Whatever stops the second run before it touches anything, the server is still down on a half-made upgrade.
func TestUpgrade_RunAgainWithoutRoomOrRelease_SaysWhatStateTheServerIsIn(t *testing.T) {
	for name, stop := range map[string]func(m *machine){
		"no room":    func(m *machine) { m.DiskFree = func(string) (int64, error) { return 1 << 20, nil } },
		"no release": func(m *machine) { delete(m.release.files, "nexul-server-linux-amd64") },
	} {
		t.Run(name, func(t *testing.T) {
			m := upgradeMachine(t, true)
			m.left(previousSuffix, 10*time.Minute)
			stop(m)

			_, err := m.upgrade()

			require.ErrorContains(t, err, "v0.2.1 is in place, but the server does not answer as it")
			require.ErrorContains(t, err, "nexul upgrade --version v0.2.0")
			assert.NotContains(t, err.Error(), "nothing was changed")
		})
	}
}

// Both the release and the database are back, but the server stays down: told to install that release once more, an
// installer must not call it done, and this one then clears the note from the record.
func TestUpgrade_WentBackToAServerThatIsDownToo_CanBeMadeAgainByHand(t *testing.T) {
	m := upgradeMachine(t, true)
	m.left(previousSuffix, 10*time.Minute)
	require.NoError(t, os.WriteFile(m.server.Exec+previousSuffix, []byte(betaServer), 0o755)) // it answers on no rolled-back database
	_, err := m.upgrade()
	require.ErrorContains(t, err, "Went back to v0.2.1-beta.1")
	u, err := m.loadUnit(m.server.Name)
	require.NoError(t, err)
	require.Equal(t, "0.2.1-beta.1", u.Version)

	require.NoError(t, os.WriteFile(m.db, []byte("used on the beta"), 0o600))
	withVersion(t, "v0.2.1-beta.1")
	delete(m.running, m.server.Name)
	synctest.Test(t, func(t *testing.T) { _, err = m.upgradeServer(t.Context(), *u, "v0.2.1-beta.1") })

	require.NoError(t, err)
	assert.Equal(t, betaServer, m.running[m.server.Name])
	u, err = m.loadUnit(m.server.Name)
	require.NoError(t, err)
	assert.Equal(t, "v0.2.1-beta.1", u.Version)
	assert.False(t, u.Pending)
}

// The upgrade to the beta was cut short at its last step and the beta has served since: the next upgrade starts from the
// beta, so when it fails it goes back to that and not to the release from before it.
func TestUpgrade_AfterOneCutShortThatServedSince_GoesBackToWhatServed(t *testing.T) {
	m := upgradeMachine(t, true)
	require.NoError(t, os.WriteFile(m.server.Exec+previousSuffix, []byte(oldServer), 0o755))
	require.NoError(t, os.WriteFile(m.server.Exec, []byte(betaServer), 0o755))
	require.NoError(t, os.WriteFile(m.db, []byte("used on the beta"), 0o600))
	m.running["nexul-server"] = betaServer
	m.answer()

	_, err := m.upgrade()

	require.ErrorContains(t, err, "Went back to v0.2.1-beta.1") // the fake rollback's database is not the beta's, so it stays down
	assert.Equal(t, betaServer, readFile(t, m.server.Exec))
}

// A server recorded on the target that does not answer is not "running", whatever its record says.
func TestUpgrade_AlreadyOnTheTargetButDown_SaysSo(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	th.instance.answer("/", http.StatusBadGateway, "")
	th.instance.answer("/readyz", http.StatusBadGateway, "")
	th.HealthTimeout = 5 * time.Millisecond

	err := th.Upgrade(t.Context(), "v0.2.1")

	require.ErrorContains(t, err, "v0.2.1 is installed, but the server did not answer")
	assert.NotContains(t, th.out.String(), "is running.")
}

func TestUpgrade_ARestartThatFailsOnce_IsRetriedByTheNextRun(t *testing.T) {
	m := upgradeMachine(t, false)
	restart := "systemctl restart nexul-runner-instance"
	m.set(restart, "", errors.New("Job for nexul-runner-instance.service timed out"))
	_, err := m.upgrade()
	require.Error(t, err)
	m.set(restart, "", nil)
	delete(m.running, "nexul-runner-instance")

	_, err = m.upgrade()

	require.NoError(t, err)

	assert.Equal(t, allNew, m.running)
}

// The holder keeps a removed token until it restarts, so a removal cut short before that is not done.
func TestRemoveToken_KilledBeforeTheRestart_TheNextRunRestartsTheHolder(t *testing.T) {
	for name, tt := range map[string]struct {
		unit        string
		set, remove func(t *testing.T, th *testHost) error
	}{
		"a runner's": {"nexul-runner-instance",
			func(t *testing.T, th *testHost) error {
				return th.SetRunnerToken(t.Context(), "instance", "ops_secret")
			},
			func(t *testing.T, th *testHost) error { return th.SetRunnerToken(t.Context(), "instance", "") }},
		"the server's": {"nexul-server",
			func(t *testing.T, th *testHost) error { return th.SetServerToken(t.Context(), "ops_secret") },
			func(t *testing.T, th *testHost) error { return th.SetServerToken(t.Context(), "") }},
		"an automations host's": {"nexul-automations-instance",
			func(_ *testing.T, th *testHost) error {
				u, err := th.loadUnit("nexul-automations-instance")
				if err != nil {
					return err
				}
				u.Env[workspaceTokenEnv("ws-1")] = "ops_secret"
				return th.saveUnit(*u)
			},
			func(t *testing.T, th *testHost) error { return th.RemoveAutomationsToken(t.Context(), "instance") }},
	} {
		t.Run(name, func(t *testing.T) {
			th := newTestHost(t)
			th.installed(t)
			require.NoError(t, tt.set(t, th))
			held := "never restarted"
			kill := true
			th.exec.onRun = func(line string) {
				if kill {
					kill = false
					panic(killed{})
				}
				if line == "systemctl restart "+tt.unit+".service" {
					held = readFile(t, filepath.Join(th.Paths.UnitRoot, strings.TrimPrefix(tt.unit, "nexul-"), "env"))
				}
			}
			died, _ := survive(func() error { return tt.remove(t, th) }) //nolint:errcheck // a killed run returns nothing
			require.True(t, died)

			require.NoError(t, tt.remove(t, th))

			assert.NotEqual(t, "never restarted", held)
			assert.NotContains(t, held, "ops_secret")
		})
	}
}
