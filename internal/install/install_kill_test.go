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
	"testing/synctest"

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

// cutShortRunner is a machine on which adding the runner edge ended after its code was spent, and the command for it.
func cutShortRunner(t *testing.T) (*testHost, HostOptions) {
	t.Helper()
	th := newTestHost(t)
	withVersion(t, "v0.2.0")
	kill := true
	th.exec.onRun = func(line string) {
		if kill && line == "systemctl daemon-reload" {
			kill = false
			panic(killed{})
		}
	}
	o := HostOptions{Kind: kindRunner, Name: "edge", Server: th.web.URL, Code: "nxe_once", GitToken: "ghp_first", AllowShell: true}
	died, _ := survive(func() error { return th.InstallHost(t.Context(), o) }) //nolint:errcheck // a killed run returns nothing
	require.True(t, died)
	return th, o
}

// The enrollment code is spent by the time the service is set up, so running the command again must not ask for it.
func TestInstallHost_AgainAfterItWasCutShort_FinishesWithoutEnrollingTwice(t *testing.T) {
	th, o := cutShortRunner(t)

	require.NoError(t, th.InstallHost(t.Context(), o))

	assert.Len(t, th.instance.calls("/api/runners/enroll"), 1)
	assert.True(t, th.exec.ran("systemctl restart nexul-runner-edge.service"))
	require.ErrorContains(t, th.InstallHost(t.Context(), o), "already installed here", "one that is finished is still refused")
}

// The second command is the one that succeeds, so the runner is what that one asks for and nothing of the first.
func TestInstallHost_AgainWithOtherOptions_InstallsWhatTheSecondAsksFor(t *testing.T) {
	th, o := cutShortRunner(t)
	withVersion(t, "v0.2.1")
	o.GitToken, o.AllowShell, o.OnePasswordToken = "", false, "ops_secret"
	require.NoError(t, os.WriteFile(filepath.Join(th.unitDir("nexul-runner-edge"), "nexul-runner"), []byte("the release before"), 0o755))

	require.NoError(t, th.InstallHost(t.Context(), o))

	u, err := th.loadUnit("nexul-runner-edge")
	require.NoError(t, err)
	assert.Equal(t, "ops_secret", u.Env[opTokenEnv])
	assert.NotContains(t, u.Env, "NEXUL_GIT_TOKEN")
	assert.NotContains(t, u.Env, shellEnvKey)
	assert.Equal(t, "v0.2.1", u.Version)
	assert.Equal(t, "nexul-runner-binary", readFile(t, u.Exec))
	assert.False(t, u.Pending)
	assert.Equal(t, "cred-edge", strings.TrimSpace(readFile(t, u.Env["NEXUL_CREDENTIAL_FILE"])))
}

// Only a new enrollment could give these, and the instance the first command was for still holds the host.
func TestInstallHost_AgainForWhatOnlyANewEnrollmentGives_IsRefused(t *testing.T) {
	for want, change := range map[string]func(o *HostOptions){
		"is half installed here, for http://127.0.0.1":      func(o *HostOptions) { o.Server = "https://nexul.example.com" },
		"give the same one, or remove it first with: nexul": func(o *HostOptions) { o.StackRoot = "/srv/stacks" },
	} {
		t.Run(want, func(t *testing.T) {
			th, o := cutShortRunner(t)
			change(&o)

			require.ErrorContains(t, th.InstallHost(t.Context(), o), want)

			assert.False(t, th.exec.ran("systemctl restart nexul-runner-edge.service"))
		})
	}
}

// A runner that has worked for months is pending too while another command restarts it. Its command from Add runner, as
// the web app shows it, then only finishes that restart. One that asks for something else is refused, as on any runner
// that is there already; a record an earlier release wrote has neither mark, so it is always such a runner.
func TestInstallHost_AgainOnAWorkingRunnerWhoseRestartWasCutShort_KeepsItsSettings(t *testing.T) {
	add := HostOptions{Kind: kindRunner, Name: "edge", Code: "nxe_once"}
	for _, tt := range []struct {
		name    string
		cut     func(t *testing.T, th *testHost) error
		change  func(o *HostOptions)
		refused bool
	}{
		{name: "a new token", cut: func(t *testing.T, th *testHost) error { return th.SetRunnerToken(t.Context(), "edge", "ops_new") }},
		{name: "an upgrade", cut: func(t *testing.T, th *testHost) error {
			withVersion(t, "v0.2.1")
			return th.Upgrade(t.Context(), "v0.2.1")
		}},
		{name: "another git token", cut: func(t *testing.T, th *testHost) error { return th.SetRunnerToken(t.Context(), "edge", "ops_new") },
			change: func(o *HostOptions) { o.GitToken = "ghp_other" }, refused: true},
		{name: "another instance", cut: func(t *testing.T, th *testHost) error { return th.SetRunnerToken(t.Context(), "edge", "ops_new") },
			change: func(o *HostOptions) { o.Server = "https://nexul.example.com" }, refused: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			withVersion(t, "v0.2.0")
			full := add
			full.Server, full.GitToken, full.OnePasswordToken, full.AllowShell = th.web.URL, "ghp_private", "ops_old", true
			require.NoError(t, th.InstallHost(t.Context(), full))
			kill := true
			th.exec.onRun = func(line string) {
				if kill && strings.HasPrefix(line, "systemctl restart nexul-runner-edge") {
					kill = false
					panic(killed{})
				}
			}
			died, _ := survive(func() error { return tt.cut(t, th) }) //nolint:errcheck // a killed run returns nothing
			require.True(t, died)
			before, err := th.loadUnit("nexul-runner-edge")
			require.NoError(t, err)
			again := add
			again.Server = th.web.URL
			if tt.change != nil {
				tt.change(&again)
			}
			th.exec.calls = nil

			err = th.InstallHost(t.Context(), again)

			after, lerr := th.loadUnit("nexul-runner-edge")
			require.NoError(t, lerr)
			assert.Equal(t, before.Env, after.Env)
			assert.Equal(t, before.Version, after.Version)
			assert.Equal(t, tt.refused, after.Pending)
			assert.Equal(t, !tt.refused, th.exec.ran("systemctl restart nexul-runner-edge"))
			if tt.refused {
				require.ErrorContains(t, err, "already installed here")
				return
			}
			require.NoError(t, err)
		})
	}
}

// The install ended while the service manager was starting the runner, so its record still says half made. It works from
// then on, and what its person does next keeps it that way.
func TestInstallHost_AgainOnARunnerThatRunsButWasNeverRecordedDone_KeepsItsSettings(t *testing.T) {
	for _, shellOnFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("nexul shell on first: %t", shellOnFirst), func(t *testing.T) {
			th, o := cutShortRunner(t)
			th.set("systemctl is-active nexul-runner-edge.service", "active", nil)
			if shellOnFirst {
				require.NoError(t, th.runShellSwitch(t.Context(), []string{"on", "edge"}))
				u, err := th.loadUnit("nexul-runner-edge")
				require.NoError(t, err)
				assert.False(t, u.Installing || u.Pending, "it has restarted on its settings")
			}
			o.GitToken, o.AllowShell = "", false

			err := th.InstallHost(t.Context(), o)

			u, lerr := th.loadUnit("nexul-runner-edge")
			require.NoError(t, lerr)
			assert.Equal(t, "ghp_first", u.Env["NEXUL_GIT_TOKEN"])
			assert.Equal(t, shellOn, u.Env[shellEnvKey])
			if shellOnFirst {
				require.ErrorContains(t, err, "already installed here")
				return
			}
			require.NoError(t, err)
			assert.False(t, u.Installing || u.Pending)
		})
	}
}

func TestInstallHost_OtherSettingsForAnInstalledRunner_SaysHowToChangeEach(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	o := HostOptions{Kind: kindRunner, Name: "edge", Server: th.web.URL, Code: "nxe_once"}
	require.NoError(t, th.InstallHost(t.Context(), o))
	remove := "remove it first with: nexul uninstall runner edge"
	for want, change := range map[string]func(o *HostOptions){
		"; change its 1Password token with: nexul runner 1password edge": func(o *HostOptions) { o.OnePasswordToken = "ops_new" },
		"; let it run commands with: nexul shell on edge":                func(o *HostOptions) { o.AllowShell = true },
		"; its git token changes only by adding it again; " + remove:     func(o *HostOptions) { o.GitToken = "ghp_new" },
		"; its stack root changes only by adding it again; " + remove:    func(o *HostOptions) { o.StackRoot = "/srv/stacks" },
		"already installed here; " + remove:                              func(*HostOptions) {},
		"already installed here, for " + th.web.URL + "; " + remove:      func(o *HostOptions) { o.Server = "https://nexul.example.com" },
	} {
		again := o
		change(&again)

		err := th.InstallHost(t.Context(), again)

		require.Error(t, err)
		assert.True(t, strings.HasSuffix(err.Error(), want), "%v\nwant: %s", err, want)
	}
}

// leftCredential is what an install that ended between the credential and the first record leaves of the host.
func (th *testHost) leftCredential(t *testing.T, unit string) string {
	t.Helper()
	left := credentialPath(th.unitDir(unit))
	require.NoError(t, os.MkdirAll(filepath.Dir(left), 0o755))
	require.NoError(t, os.WriteFile(left, []byte("left behind\n"), 0o600))
	return left
}

const leftoverNote = "An earlier install of edge was cut short; if edge is still listed in the instance you first added it to, remove it there."

// Nothing says which instance a credential without a record is from, so none may get it.
func TestInstallHost_ACredentialWithoutARecord_IsDeletedAndSentNowhere(t *testing.T) {
	for _, enrolls := range []int{http.StatusOK, http.StatusUnauthorized} {
		t.Run(fmt.Sprintf("the new enrollment answers %d", enrolls), func(t *testing.T) {
			th := newTestHost(t)
			withVersion(t, "v0.2.1")
			left := th.leftCredential(t, "nexul-runner-edge")
			if enrolls != http.StatusOK {
				th.instance.answer("/api/runners/enroll", enrolls, "")
			}

			err := th.InstallHost(t.Context(), HostOptions{Kind: kindRunner, Name: "edge", Server: th.web.URL, Code: "nxe_new"})

			assert.Empty(t, th.instance.calls("/api/runners/self/remove"))
			assert.Contains(t, th.out.String(), leftoverNote, "said whatever comes of the new install")
			if enrolls != http.StatusOK {
				require.Error(t, err)
				assert.NoFileExists(t, left)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "cred-edge", strings.TrimSpace(readFile(t, left)))
		})
	}
}

// An automations host's folder is its service's user's, who could leave a link there to a file of root's.
func TestInstallHost_ALinkInPlaceOfTheLeftoverCredential_LosesOnlyTheLink(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	other := filepath.Join(th.root, "a file of root's")
	require.NoError(t, os.WriteFile(other, []byte("kept"), 0o600))
	left := credentialPath(th.unitDir("nexul-automations-jobs"))
	require.NoError(t, os.MkdirAll(filepath.Dir(left), 0o755))
	if err := os.Symlink(other, left); err != nil {
		t.Skipf("links need a right this account lacks: %v", err)
	}

	require.NoError(t, th.InstallHost(t.Context(), HostOptions{Kind: kindAutomations, Name: "jobs", Server: th.web.URL, Code: "nxe_new"}))

	assert.Equal(t, "kept", readFile(t, other))
	info, err := os.Lstat(left)
	require.NoError(t, err)
	assert.True(t, info.Mode().IsRegular())
}

func TestUninstall_Purge_DeletesALeftoverCredentialAndSaysSo(t *testing.T) {
	for _, purge := range []bool{false, true} {
		t.Run(fmt.Sprintf("purge: %t", purge), func(t *testing.T) {
			th := newTestHost(t)
			th.installed(t)
			left := th.leftCredential(t, "nexul-runner-edge")

			require.NoError(t, th.Uninstall(t.Context(), purge, true))

			assert.Equal(t, !purge, fileExists(left))
			assert.Equal(t, purge, strings.Contains(th.out.String(), leftoverNote+"\n  removed\n  Files "))
			assert.Equal(t, !purge, fileExists(filepath.Dir(left)))
		})
	}
}

func TestUninstall_Purge_LeavesOtherFoldersWithACredential(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	others := []string{th.leftCredential(t, "my-files"), th.leftCredential(t, "computer"), th.leftCredential(t, "runner_x")}
	outside := filepath.Join(th.root, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(credentialPath(outside), []byte("theirs"), 0o600))
	if err := os.Symlink(outside, filepath.Join(th.Paths.UnitRoot, "runner-link")); err != nil {
		t.Skipf("links need a right this account lacks: %v", err)
	}

	require.NoError(t, th.Uninstall(t.Context(), true, true))

	for _, path := range append(others, credentialPath(outside)) {
		assert.FileExists(t, path)
	}
}

// Two commands for one name, from two instances: the record's address and the credential must be of one of them.
func TestInstallHost_WhileAnotherCommandRuns_IsRefused(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	th.answerInMemory()
	release, err := th.onlyOne(t.Context(), "nexul install runner")
	require.NoError(t, err)
	defer release()

	synctest.Test(t, func(t *testing.T) {
		err = th.InstallHost(t.Context(), HostOptions{Kind: kindRunner, Name: "edge", Server: th.web.URL, Code: "nxe_once"})
	})

	require.ErrorContains(t, err, "is changing this machine's services; run this again when it is done")
	assert.Empty(t, th.instance.calls("/api/runners/enroll"))
}

// The credential goes to the address the host was added with, and no further.
func TestUninstallHost_AnInstanceThatRedirects_IsNotTold(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			asked := 0
			elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
			t.Cleanup(elsewhere.Close)
			from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL, status) }))
			t.Cleanup(from.Close)
			th := newTestHost(t)

			told, err := th.dropHost(t.Context(), kindRunner, from.URL, "nxr_edge")

			require.ErrorContains(t, err, fmt.Sprintf("it answered %d", status))
			assert.Empty(t, told)
			assert.Zero(t, asked)
		})
	}
}

// An automations host cut short before its files were its own is finished by whichever command comes next, and is a
// working one from then on.
func TestUpgrade_AHalfMadeHost_IsFinished(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.0")
	kill := true
	th.exec.onRun = func(line string) {
		if kill && strings.HasPrefix(line, "chown -R nexul:nexul "+th.unitDir("nexul-automations-edge")) {
			kill = false
			panic(killed{})
		}
	}
	died, _ := survive(func() error { //nolint:errcheck // a killed run returns nothing
		return th.InstallHost(t.Context(), HostOptions{Kind: kindAutomations, Name: "edge", Server: th.web.URL, Code: "nxe_once"})
	})
	require.True(t, died)
	th.exec.calls = nil
	withVersion(t, "v0.2.1")

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	assert.True(t, th.exec.ran("chown -R nexul:nexul "+th.unitDir("nexul-automations-edge")))
	assert.FileExists(t, th.sudoersPath("edge"))
	u, err := th.loadUnit("nexul-automations-edge")
	require.NoError(t, err)
	assert.False(t, u.Installing)
}

func TestInstallComputer_AgainWithNoShell_TurnsCommandsOff(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	require.NoError(t, th.installComputer(t))
	th.set("systemctl is-active nexul-computer.service", "active", nil)
	th.exec.calls = nil

	require.NoError(t, th.runInstall(t.Context(), []string{"computer", "--no-shell", "--token", computerToken(t, th.web.URL+"/")}))

	u, err := th.loadUnit(computerUnit)
	require.NoError(t, err)
	assert.Equal(t, shellOff, u.Env[shellEnvKey])
	assert.True(t, th.exec.ran("systemctl restart nexul-computer.service"), "the runner reads it when it starts")
}

func TestInstallHost_CredentialCannotBeWritten_TellsTheInstance(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	require.NoError(t, os.MkdirAll(filepath.Join(th.unitDir("nexul-runner-edge"), "credential.tmp", "x"), 0o755)) // stands for a full disk

	require.Error(t, th.InstallHost(t.Context(), HostOptions{Kind: kindRunner, Name: "edge", Server: th.web.URL, Code: "nxe_once"}))

	assert.Len(t, th.instance.calls("/api/runners/self/remove"), 1, "it would keep a runner nobody holds the credential of")
}
