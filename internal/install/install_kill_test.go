package install

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// killer ends the process at its killAt-th step and counts them.
type killer struct {
	n, killAt int
	at        string
}

func (k *killer) step(what string) {
	k.n++
	if k.n == k.killAt {
		k.at = what
		panic(killed{})
	}
}

// newInstance answers as an instance just installed: it writes a bundled host's code at each start while that host is
// not enrolled, and takes each code once.
func (th *testHost) newInstance(t *testing.T, dir string) (started func()) {
	t.Helper()
	enrolled := map[string]bool{}
	codeFile := func(kind string) string { return filepath.Join(dir, "data", "enroll", kind+"-instance") }
	th.web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := kindRunner
		if strings.HasPrefix(r.URL.Path, "/api/automation-hosts") {
			kind = kindAutomations
		}
		if !strings.HasSuffix(r.URL.Path, "/enroll") {
			return
		}
		if enrolled[kind] {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enrolled[kind] = true
		assert.NoError(t, os.Remove(codeFile(kind)))
		assert.NoError(t, json.NewEncoder(w).Encode(enrollResponse{ID: "i", Name: "instance", Credential: "cred"}))
	}))
	t.Cleanup(th.web.Close)
	return func() {
		require.NoError(t, os.MkdirAll(filepath.Dir(codeFile(kindRunner)), 0o700))
		require.NoError(t, os.WriteFile(setupCodePath(dir), []byte("nxs_setup\n"), 0o600))
		for _, kind := range []string{kindRunner, kindAutomations} {
			if !enrolled[kind] {
				require.NoError(t, os.WriteFile(codeFile(kind), []byte("code\n"), 0o600))
			}
		}
	}
}

// Every command an install runs is tried as the one it ends at. The same command again leaves every service running
// and every record settled.
func TestInstall_KilledAtAnyCommand_TheNextRunFinishesIt(t *testing.T) {
	withVersion(t, "v0.2.1")
	services := []string{"nexul-automations-instance", "nexul-openobserve", "nexul-runner-instance", "nexul-server"}
	run := func(killAt int) (steps int) {
		th := newTestHost(t)
		dir := filepath.Join(th.root, "data", "nexul")
		serverStarted := th.newInstance(t, dir)
		k := &killer{killAt: killAt}
		running := map[string]bool{}
		th.exec.onRun = func(line string) {
			k.step(line)
			if name, ok := strings.CutPrefix(line, "systemctl restart "); ok {
				name = strings.TrimSuffix(name, ".service")
				running[name] = true
				th.set("systemctl is-active "+name, "active", nil)
			}
			if line == "systemctl restart nexul-server.service" {
				serverStarted()
			}
		}
		install := func() error {
			return th.Install(t.Context(), Options{Dir: dir, Port: th.webPort(t), Yes: true})
		}
		died, err := survive(install)
		if died {
			k.killAt = 0
			err = install()
		}
		why := fmt.Sprintf("killed at %q; the output:\n%s", strings.ReplaceAll(k.at, th.root, ""), th.out)
		require.NoError(t, err, why)
		for _, name := range services {
			assert.True(t, running[name], "%s was never started, %s", name, why)
			u, err := th.loadUnit(name)
			require.NoError(t, err)
			assert.False(t, u.Pending, "%s, %s", name, why)
		}
		if killAt > k.n {
			return -1
		}
		return k.n
	}
	total := run(0)
	require.Greater(t, total, 15)
	for at := 1; at <= total; at++ {
		run(at)
	}
}

// Every command and every change of owner of Add a computer is tried as the one it ends at. The same command again
// leaves the runner started, able to remove itself, and its files its person's.
func TestInstallComputer_KilledAnywhere_TheNextRunFinishesIt(t *testing.T) {
	type outcome struct{ Started, RemovesItself, OwnsItsFiles, Settled bool }
	run := func(killAt int) (steps int) {
		th := newTestHost(t)
		th.sudoFromAlice(t)
		k := &killer{killAt: killAt}
		var got outcome
		inner := th.exec.onRun
		th.exec.onRun = func(line string) {
			k.step(line)
			switch line {
			case "systemctl restart nexul-computer.service":
				got.Started = true
				th.set("systemctl is-active nexul-computer.service", "active", nil)
			case "systemctl enable --now " + cleanupUnit + ".path":
				got.RemovesItself = true
			}
			inner(line)
		}
		chown := th.Chown
		th.Chown = func(path string, uid, gid int) error {
			k.step("chown " + path)
			return chown(path, uid, gid)
		}
		died, err := survive(func() error { return th.installComputer(t) })
		if died {
			k.killAt = 0
			err = th.installComputer(t)
		}
		why := fmt.Sprintf("killed at %q; the output:\n%s", strings.ReplaceAll(k.at, th.root, ""), th.out)
		require.NoError(t, err, why)
		dir := filepath.Join(th.Home, ".local", "share", "nexul", "computer")
		got.OwnsItsFiles = th.chowned[filepath.Join(dir, "credential")] == "1000:1000" && th.chowned[dir] == "1000:1000"
		var u Unit
		require.NoError(t, json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "unit.json"))), &u))
		got.Settled = !u.Pending
		assert.Equal(t, outcome{true, true, true, true}, got, why)
		return k.n
	}
	total := run(0)
	require.Greater(t, total, 10)
	for at := 1; at <= total; at++ {
		run(at)
	}
}

// An install cut short before it started a host marked nothing on that host's record until now, so what the service
// manager says counts too.
func TestInstall_AgainWithABundledHostNotRunning_StartsIt(t *testing.T) {
	th := newTestHost(t)
	th.serverInstall(t)
	th.set("systemctl is-active nexul-runner-instance.service", "inactive", nil)
	th.set("systemctl is-active nexul-automations-instance.service", "active", nil)
	th.exec.calls = nil

	require.NoError(t, th.Install(t.Context(), Options{Yes: true}))

	assert.True(t, th.exec.ran("systemctl restart nexul-runner-instance.service"))
	assert.False(t, th.exec.ran("systemctl restart nexul-automations-instance.service"), "one that runs is left alone")
	assert.Len(t, th.instance.calls("/api/runners/enroll"), 1)
}

// The enrollment code is spent by the time the service is set up, so running the command again must not ask for it.
func TestInstallHost_AgainAfterItWasCutShort_FinishesWithoutEnrollingTwice(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	kill := true
	th.exec.onRun = func(line string) {
		if kill && line == "systemctl daemon-reload" {
			kill = false
			panic(killed{})
		}
	}
	o := HostOptions{Kind: kindRunner, Name: "edge", Server: th.web.URL, Code: "nxe_once"}
	died, _ := survive(func() error { return th.InstallHost(t.Context(), o) }) //nolint:errcheck // a killed run returns nothing
	require.True(t, died)

	require.NoError(t, th.InstallHost(t.Context(), o))

	assert.Len(t, th.instance.calls("/api/runners/enroll"), 1)
	assert.True(t, th.exec.ran("systemctl restart nexul-runner-edge.service"))
	require.ErrorContains(t, th.InstallHost(t.Context(), o), "already installed here", "one that is finished is still refused")
}
