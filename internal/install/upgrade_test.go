package install

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installed runs a fresh server install into <root>/data/nexul, then forgets its calls and output.
func (th *testHost) installed(t *testing.T) string {
	t.Helper()
	dir := th.serverInstall(t)
	th.out.Reset()
	th.exec.calls = nil
	return dir
}

func TestUpgrade_NothingInstalled_Fails(t *testing.T) {
	th := newTestHost(t)
	require.ErrorContains(t, th.Upgrade(t.Context(), "v0.2.2"), "nexul install")
}

func TestUpgrade_OtherVersion_SwapsTheBinaryAndReruns(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)

	require.NoError(t, th.Upgrade(t.Context(), "0.2.2"))

	self, err := th.Executable()
	require.NoError(t, err)
	assert.Equal(t, "nexul-binary", readFile(t, self))
	assert.Equal(t, []string{self, "upgrade", "--version", "v0.2.2"}, th.reexec)
	assert.False(t, th.exec.ran("systemctl"), "the units are upgraded by the new binary, not this one")
}

func TestUpgrade_ThisVersion_ReplacesEveryUnitsBinaryAndRestartsIt(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	for _, name := range []string{"nexul-server", "nexul-runner-instance", "nexul-automations-instance"} {
		u, err := th.loadUnit(name)
		require.NoError(t, err)
		u.Version = "v0.2.0"
		require.NoError(t, os.WriteFile(u.Exec, []byte("old"), 0o755))
		require.NoError(t, th.saveUnit(*u))
	}
	settings, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	settings["NEXUL_VERSION"] = "0.2.0"
	require.NoError(t, writeEnvFile(filepath.Join(dir, ".env"), settings))

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	opt := th.Paths.UnitRoot
	assert.Equal(t, "nexul-server-binary", readFile(t, filepath.Join(opt, "server", "nexul-server")))
	assert.Equal(t, "nexul-runner-binary", readFile(t, filepath.Join(opt, "runner-instance", "nexul-runner")))
	assert.Equal(t, "nexul-automations-binary", readFile(t, filepath.Join(opt, "automations-instance", "nexul-automations")))
	assert.Equal(t, []string{
		"systemctl restart nexul-server.service",
		"systemctl restart nexul-runner-instance.service",
		"systemctl restart nexul-automations-instance.service",
	}, th.exec.callsTo("systemctl restart"), "OpenObserve's pin did not change, so it keeps running")
	u, err := th.loadUnit("nexul-runner-instance")
	require.NoError(t, err)
	assert.Equal(t, "v0.2.1", u.Version)
	after, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	assert.Equal(t, "0.2.1", after["NEXUL_VERSION"])
	assert.Contains(t, th.out.String(), "Nexul v0.2.1 is running.")
	assert.Nil(t, th.reexec)
}

// On a Mac the server and a computer's runner keep their records in one folder. The computer is its person's: no release has a
// program called nexul-computer, its runner updates itself, and nexul uninstall computer removes it.
func TestServerCommands_AComputerInTheSameFolder_IsLeftAlone(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	dir := filepath.Join(th.Paths.UnitRoot, "computer")
	computer := Unit{Name: computerUnit, Kind: kindComputer, Version: "v0.1.0", Dir: dir, Exec: filepath.Join(dir, "nexul-runner")}
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(computer.Exec, []byte("mine"), 0o755))
	require.NoError(t, th.saveUnit(computer))

	require.NoError(t, th.Status(t.Context()))
	assert.Contains(t, th.out.String(), computerUnit, "status still lists it")
	record := filepath.Join(dir, "unit.json")
	require.NoError(t, os.WriteFile(record, []byte(`{"name":"nexul-comp`), 0o600)) // cut off, which is no reason for the server to stop

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))
	assert.Equal(t, "mine", readFile(t, computer.Exec))
	require.NoError(t, th.Uninstall(t.Context(), true, true))
	assert.Contains(t, th.out.String(), "This computer's own runner stays; remove it with `nexul uninstall computer`.")
	assert.Equal(t, "mine", readFile(t, computer.Exec))
	assert.FileExists(t, record)
	require.ErrorContains(t, th.Uninstall(t.Context(), true, true), "nexul uninstall computer", "with the server gone, it names what is left")
}

func TestUpgrade_ServerNeverAnswers_FailsNamingTheWayBack(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.2.0"
	require.NoError(t, th.saveUnit(*u))
	th.instance.answer("/", http.StatusBadGateway, "")
	th.instance.answer("/readyz", http.StatusBadGateway, "")
	th.HealthTimeout = 20 * time.Millisecond

	err = th.Upgrade(t.Context(), "v0.2.1")

	require.ErrorContains(t, err, "did not answer")
	require.ErrorContains(t, err, filepath.Join(dir, "data", "backups"))
	require.ErrorContains(t, err, "nexul upgrade --version v0.2.0")
	assert.NotContains(t, th.out.String(), "is running.")
	assert.Empty(t, th.exec.callsTo("systemctl restart nexul-runner"), "the other units wait for a server that answers")
}

func TestUpgrade_ServerUnit_GetsTheLogsLoginAndKeepsItsOtherVariables(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.2.0"
	delete(u.Env, "NEXUL_LOGS_EMAIL")
	delete(u.Env, "NEXUL_LOGS_PASSWORD")
	u.Env["NEXUL_SITE_URL"] = "https://site.example.com"
	require.NoError(t, th.saveUnit(*u))
	settings, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	after, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, "nexul@nexul.local", after.Env["NEXUL_LOGS_EMAIL"])
	assert.Equal(t, settings["NEXUL_LOGS_PASSWORD"], after.Env["NEXUL_LOGS_PASSWORD"])
	assert.Equal(t, "https://site.example.com", after.Env["NEXUL_SITE_URL"])
	runnerUnit, err := th.loadUnit("nexul-runner-instance")
	require.NoError(t, err)
	assert.NotContains(t, runnerUnit.Env, "NEXUL_LOGS_PASSWORD", "only the server reads the logs")
}

func TestUpgrade_ServerUnitSavedWithoutEnv_GetsTheLogsLogin(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.2.0"
	u.Env = nil
	require.NoError(t, th.saveUnit(*u))
	settings, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	after, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, settings["NEXUL_LOGS_PASSWORD"], after.Env["NEXUL_LOGS_PASSWORD"])
	assert.Equal(t, "nexul@nexul.local", after.Env["NEXUL_LOGS_EMAIL"])
}

func TestUpgrade_NewOpenObservePin_ReplacesAndRestartsIt(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	th.OpenObserve = newFakeOpenObserve(t, "v1.0.5")

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	assert.Equal(t, "openobserve-v1.0.5", readFile(t, filepath.Join(th.Paths.UnitRoot, "openobserve", "openobserve")))
	assert.Equal(t, []string{"systemctl restart nexul-openobserve.service"}, th.exec.callsTo("systemctl restart"))
}

func TestUpgrade_FailingDownload_StopsAtThatUnit(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.2.0"
	require.NoError(t, th.saveUnit(*u))
	th.release.checksum = map[string]string{"nexul-server-linux-amd64": strings.Repeat("0", 64)}

	require.ErrorContains(t, th.Upgrade(t.Context(), "v0.2.1"), "nexul-server: checksum mismatch")
	assert.False(t, th.exec.ran("systemctl restart"))
}

func TestUpgrade_ReleaseHostBriefly5xx_RetriesTheDownload(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.1.0"
	require.NoError(t, th.saveUnit(*u))
	th.release.unavailable["nexul-server-linux-amd64"] = downloadAttempts - 1

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))
	assert.Equal(t, "nexul-server-binary", readFile(t, u.Exec))
}

func TestUpgrade_ReleaseHostDown_FailsAfterTheLastAttempt(t *testing.T) {
	th := newTestHost(t)
	th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.1.0"
	require.NoError(t, th.saveUnit(*u))
	th.release.unavailable["nexul-server-linux-amd64"] = downloadAttempts

	require.ErrorContains(t, th.Upgrade(t.Context(), "v0.2.1"), "503 Service Unavailable")
	assert.False(t, th.exec.ran("systemctl restart"))
}

func TestRunUpgrade_Report(t *testing.T) {
	t.Run("a failed upgrade writes its error to the report", func(t *testing.T) {
		th := newTestHost(t)
		report := filepath.Join(t.TempDir(), "upgrade.report")

		require.ErrorContains(t, th.runUpgrade(t.Context(), []string{"--version", "v0.2.1", "--report", report}), "nexul install")
		assert.Contains(t, readFile(t, report), "nothing of Nexul is installed")
	})

	t.Run("a finished upgrade writes an empty report", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		report := filepath.Join(t.TempDir(), "upgrade.report")

		require.NoError(t, th.runUpgrade(t.Context(), []string{"--version", "v0.2.1", "--report", report}))
		assert.Empty(t, readFile(t, report))
	})

	t.Run("a version switch hands the report to the release binary", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		report := filepath.Join(t.TempDir(), "upgrade.report")

		require.NoError(t, th.runUpgrade(t.Context(), []string{"--version", "v0.2.2", "--report", report}))
		self, err := th.Executable()
		require.NoError(t, err)
		assert.Equal(t, []string{self, "upgrade", "--version", "v0.2.2", "--report", report}, th.reexec)
	})
}

func TestRunUpgrade_Detach_StartsATransientUnit(t *testing.T) {
	th := newTestHost(t)
	require.NoError(t, th.runUpgrade(t.Context(), []string{"--detach", "--version", "v0.2.2"}))

	calls := th.exec.callsTo("systemd-run")
	require.Len(t, calls, 1)
	self, err := th.Executable()
	require.NoError(t, err)
	assert.Regexp(t, `^systemd-run --unit nexul-upgrade-[a-z2-7]{8} --collect --quiet `+regexp.QuoteMeta(self)+` upgrade --version v0.2.2 --yes$`, calls[0])
	assert.Contains(t, th.out.String(), "journalctl -u nexul-upgrade-")
}

func TestUninstall(t *testing.T) {
	t.Run("nothing installed", func(t *testing.T) {
		th := newTestHost(t)
		require.ErrorContains(t, th.Uninstall(t.Context(), false, true), "not installed")
	})

	t.Run("without a terminal and without --yes nothing is removed", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		require.ErrorContains(t, th.Uninstall(t.Context(), false, false), "--yes")
		assert.Empty(t, th.exec.calls)
	})

	t.Run("answering no cancels", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.Interactive = true
		th.In = bufio.NewReader(strings.NewReader("n\n"))
		require.ErrorContains(t, th.Uninstall(t.Context(), false, false), "cancelled")
		assert.Empty(t, th.exec.calls)
	})

	t.Run("removes every unit, hosts first, and keeps the install directory", func(t *testing.T) {
		th := newTestHost(t)
		dir := th.installed(t)
		th.Interactive = true
		th.In = bufio.NewReader(strings.NewReader("y\n"))

		require.NoError(t, th.Uninstall(t.Context(), false, false))

		assert.Equal(t, []string{
			"systemctl disable --now nexul-automations-instance.service",
			"systemctl disable --now nexul-runner-instance.service",
			"systemctl disable --now nexul-openobserve.service",
			"systemctl disable --now nexul-server.service",
		}, th.exec.callsTo("systemctl disable"))
		assert.Len(t, th.instance.calls("/api/runners/self/remove"), 1)
		assert.Len(t, th.instance.calls("/api/automation-hosts/self/remove"), 1)
		units, err := th.loadUnits()
		require.NoError(t, err)
		assert.Empty(t, units)
		assert.NoDirExists(t, th.Paths.UnitRoot)
		assert.NoFileExists(t, filepath.Join(th.Paths.Sudoers, "nexul-automations-instance"))
		assert.NoFileExists(t, filepath.Join(th.Paths.BinDir, "nexul"))
		assert.NoFileExists(t, th.Paths.Config)
		assert.FileExists(t, filepath.Join(dir, ".env"))
		assert.Contains(t, th.out.String(), "nexul install --dir "+dir)
		assert.False(t, th.exec.ran("userdel"), "kept data keeps its owner")
	})

	t.Run("purge deletes the install directory", func(t *testing.T) {
		th := newTestHost(t)
		dir := th.installed(t)
		require.NoError(t, th.runUninstall(t.Context(), []string{"--purge", "--yes"}))
		assert.NoDirExists(t, dir)
		assert.Contains(t, th.out.String(), "DELETES "+dir)
		assert.True(t, th.exec.ran("userdel nexul"), "the service user goes with the data it owned")
	})

	t.Run("purge with the service user already gone still succeeds", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.set("id -u nexul", "", errors.New("no such user"))
		require.NoError(t, th.runUninstall(t.Context(), []string{"--purge", "--yes"}))
		assert.False(t, th.exec.ran("userdel"))
		assert.Contains(t, th.out.String(), "nexul, not present")
	})

	t.Run("a failing userdel is reported", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.set("userdel nexul", "", errors.New("user nexul is currently used by process 42"))
		require.ErrorContains(t, th.runUninstall(t.Context(), []string{"--purge", "--yes"}), "remove the nexul user")
	})

	t.Run("a remote runner alone is removed without a server install", func(t *testing.T) {
		th := newTestHost(t)
		th.hostInstalled(t, kindRunner, "edge")
		require.NoError(t, th.Uninstall(t.Context(), false, true))
		assert.NoFileExists(t, filepath.Join(th.Paths.Services, "nexul-runner-edge.service"))
		assert.Contains(t, th.out.String(), "Files ........... removed")
	})

	t.Run("a failing daemon-reload stops before the directory goes", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.set("systemctl daemon-reload", "", errors.New("bus down"))
		require.ErrorContains(t, th.Uninstall(t.Context(), false, true), "bus down")
		assert.DirExists(t, filepath.Join(th.Paths.UnitRoot, "automations-instance"))
	})
}

func TestStatus(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		th := newTestHost(t)
		require.ErrorContains(t, th.Status(t.Context()), "not installed")
	})
	t.Run("a non-root user on a server is told to use sudo, not shown a permission error", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.Getuid = func() int { return 1000 }
		require.ErrorContains(t, th.Status(t.Context()), "run this as root")
	})
	t.Run("lists every unit with its kind, state and version", func(t *testing.T) {
		th := newTestHost(t)
		dir := th.installed(t)
		th.set("systemctl is-active", "active", nil)
		th.set("systemctl is-active nexul-runner-instance.service", "failed", nil)

		require.NoError(t, th.Status(t.Context()))

		out := th.out.String()
		assert.Contains(t, out, "Directory   "+dir)
		assert.Contains(t, out, "Setup code  nxs_setup\n")
		assert.Regexp(t, `server\s+nexul-server\s+active\s+v0.2.1`, out)
		assert.Regexp(t, `logs\s+nexul-openobserve\s+active\s+v1.0.4`, out)
		assert.Regexp(t, `runner\s+nexul-runner-instance\s+failed\s+v0.2.1`, out)
		assert.Regexp(t, `automations\s+nexul-automations-instance\s+active\s+v0.2.1`, out)
	})
	t.Run("an instance with an owner has no setup code to show", func(t *testing.T) {
		th := newTestHost(t)
		dir := th.installed(t)
		require.NoError(t, os.Remove(setupCodePath(dir)))

		require.NoError(t, th.Status(t.Context()))

		assert.NotContains(t, th.out.String(), "Setup code")
	})
	t.Run("a manager with nothing to say reports unknown", func(t *testing.T) {
		th := newTestHost(t)
		th.hostInstalled(t, kindRunner, "edge")
		require.NoError(t, th.Status(t.Context()))
		assert.Regexp(t, `runner\s+nexul-runner-edge\s+unknown`, th.out.String())
		assert.NotContains(t, th.out.String(), "Directory")
	})
}

func TestResolveTarget(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/otal-labs/nexul/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name": "v0.2.3"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case "/repos/otal-labs/nexul/releases":
			_, _ = w.Write([]byte(`[{"tag_name": "v0.2.4-beta.2", "prerelease": true}]`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(api.Close)

	tests := []struct {
		name    string
		version string
		flag    string
		want    string
	}{
		{"the flag wins", "v0.2.1", "0.1.0", "v0.1.0"},
		{"a stable install follows stable", "v0.2.1", "", "v0.2.3"},
		{"a beta install follows beta", "v0.2.1-beta.1", "", "v0.2.4-beta.2"},
		{"a dev build follows stable", "dev", "", "v0.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.ReleaseAPI = api.URL
			withVersion(t, tt.version)
			got, err := th.resolveTarget(t.Context(), tt.flag)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("an unreachable API is an error naming the channel", func(t *testing.T) {
		th := newTestHost(t)
		th.ReleaseAPI = api.URL + "/nowhere"
		withVersion(t, "v0.2.1")
		_, err := th.resolveTarget(t.Context(), "")
		require.ErrorContains(t, err, "newest stable release")
	})
}

// serverBefore leaves an installed server on v0.2.0 with a database, the way an instance stands before an upgrade.
func (th *testHost) serverBefore(t *testing.T) (*Unit, string) {
	t.Helper()
	dir := th.installed(t)
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.2.0"
	require.NoError(t, os.WriteFile(u.Exec, []byte("old"), 0o755))
	require.NoError(t, th.saveUnit(*u))
	db := filepath.Join(dir, "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(db), 0o755))
	require.NoError(t, os.WriteFile(db, []byte("a database"), 0o600))
	th.set(u.Exec+".next help", "Usage: nexul-server [version | restore <backup file> | rehearse | rollback]", nil)
	return u, db
}

func TestUpgrade_RehearsalFails_LeavesTheRunningReleaseServing(t *testing.T) {
	th := newTestHost(t)
	u, db := th.serverBefore(t)
	th.set(u.Exec+".next rehearse", "", errors.New("apply migration 0288_board_slots: boom"))

	err := th.Upgrade(t.Context(), "v0.2.1")

	require.ErrorContains(t, err, "could not migrate a copy of the database: apply migration 0288_board_slots: boom")
	require.ErrorContains(t, err, "Nothing was changed; v0.2.0 is still running")
	assert.Contains(t, th.exec.calls, u.Exec+".next rehearse --db "+db)
	assert.Equal(t, "old", readFile(t, u.Exec))
	assert.NoFileExists(t, u.Exec+".next")
	assert.Empty(t, th.exec.callsTo("systemctl"), "nothing was stopped or restarted")
	after, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, "v0.2.0", after.Version)
}

func TestUpgrade_NewServerNeverAnswers_GoesBackToTheReleaseBefore(t *testing.T) {
	th := newTestHost(t)
	u, db := th.serverBefore(t)
	th.set(u.Exec+".next rehearse", "3 migrations ran on a copy in 0.4s", nil)
	th.set(u.Exec+" rollback", "put back the database from before the upgrade", nil)
	th.instance.answer("/", http.StatusBadGateway, "")
	th.instance.answer("/readyz", http.StatusBadGateway, "")
	th.answerInMemory()
	th.exec.onRun = func(line string) {
		if strings.HasPrefix(line, u.Exec+" rollback") {
			th.instance.answer("/", http.StatusOK, "") // the release from before answers on the database from before
			th.instance.answer("/readyz", http.StatusOK, `{"ready":true}`)
		}
	}

	var err error
	synctest.Test(t, func(t *testing.T) { err = th.Upgrade(t.Context(), "v0.2.1") })

	require.ErrorContains(t, err, "did not answer")
	require.ErrorContains(t, err, "Rolled back: v0.2.0 is running again (put back the database from before the upgrade)")
	assert.Equal(t, "old", readFile(t, u.Exec), "the release from before is back in place")
	rollback := th.exec.callsTo(u.Exec + " rollback")
	require.Len(t, rollback, 1, "the new release undoes its own migrations")
	assert.Contains(t, rollback[0], " --db "+db+" --since ", "since the swap, so a snapshot its start took counts")
	assert.Contains(t, th.exec.calls, "chown -R nexul:nexul "+db, "the database root put back stays the server's")
	assert.Equal(t, []string{"systemctl restart nexul-server.service", "systemctl restart nexul-server.service"},
		th.exec.callsTo("systemctl restart"), "the new server, then the old one; the other units were never touched")
	after, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, "v0.2.0", after.Version)
	assert.NotContains(t, th.out.String(), "is running.")
}

func TestUpgrade_NewServerServesPagesButNeverReady_GoesBackToTheReleaseBefore(t *testing.T) {
	th := newTestHost(t)
	u, _ := th.serverBefore(t)
	th.set(u.Exec+".next rehearse", "3 migrations ran on a copy in 0.4s", nil)
	th.set(u.Exec+" rollback", "put back the database from before the upgrade", nil)
	th.instance.answer("/readyz", http.StatusServiceUnavailable, `{"ready":false,"reason":"the database schema is behind this release"}`)
	th.answerInMemory()
	th.exec.onRun = func(line string) {
		if strings.HasPrefix(line, u.Exec+" rollback") {
			th.instance.answer("/readyz", http.StatusOK, "<!doctype html>") // the release from before serves its page there
		}
	}

	var err error
	synctest.Test(t, func(t *testing.T) { err = th.Upgrade(t.Context(), "v0.2.1") })

	require.ErrorContains(t, err, "(not ready: the database schema is behind this release)")
	require.ErrorContains(t, err, "Rolled back: v0.2.0 is running again (put back the database from before the upgrade)")
	assert.Equal(t, "old", readFile(t, u.Exec), "the release from before is back in place")
	require.Len(t, th.exec.callsTo(u.Exec+" rollback"), 1)
	after, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, "v0.2.0", after.Version)
}

func TestUpgrade_OldServerWillNotStop_DatabaseNotSwappedUnderIt(t *testing.T) {
	th := newTestHost(t)
	u, _ := th.serverBefore(t)
	th.set(u.Exec+".next rehearse", "3 migrations ran on a copy in 0.4s", nil)
	th.set("systemctl is-active nexul-server.service", "active", nil)
	th.instance.answer("/", http.StatusBadGateway, "")
	th.instance.answer("/readyz", http.StatusBadGateway, "")
	th.HealthTimeout = 50 * time.Millisecond

	err := th.Upgrade(t.Context(), "v0.2.1")

	require.ErrorContains(t, err, "nexul-server did not stop, and its database cannot be swapped under it")
	assert.Empty(t, th.exec.callsTo(u.Exec+" rollback"))
}

func TestUpgrade_Rehearsed_SaysSoAndKeepsNoSpareBinary(t *testing.T) {
	th := newTestHost(t)
	u, _ := th.serverBefore(t)
	th.set(u.Exec+".next rehearse", "3 migrations ran on a copy in 0.4s", nil)

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	assert.Contains(t, th.out.String(), "v0.2.1, rehearsed: 3 migrations ran on a copy in 0.4s")
	assert.Equal(t, "nexul-server-binary", readFile(t, u.Exec))
	assert.NoFileExists(t, u.Exec+".previous")
	assert.Empty(t, th.exec.callsTo(u.Exec+" rollback"))
}

func TestUpgrade_DiskTooFull_RefusedBeforeAnythingChanges(t *testing.T) {
	th := newTestHost(t)
	u, _ := th.serverBefore(t)
	th.DiskFree = func(string) (int64, error) { return 10 << 20, nil }

	err := th.Upgrade(t.Context(), "v0.2.1")

	require.ErrorContains(t, err, "the upgrade needs 64 MB free")
	require.ErrorContains(t, err, "10 MB is free")
	assert.Equal(t, "old", readFile(t, u.Exec))
	assert.NoFileExists(t, u.Exec+".next", "nothing was downloaded")
	assert.Empty(t, th.exec.callsTo("systemctl"))
}

// The snapshot, the rehearsal and the database an upgrade that fails sets aside all go into the backups folder.
func TestUpgrade_BackupsOnAnotherDiskThatIsFull_RefusedBeforeAnythingChanges(t *testing.T) {
	th := newTestHost(t)
	u, db := th.serverBefore(t)
	backups := filepath.Join(filepath.Dir(db), "backups")
	require.NoError(t, os.MkdirAll(backups, 0o755))
	th.DiskFree = func(path string) (int64, error) {
		if path == backups {
			return 10 << 20, nil
		}
		return 1 << 40, nil
	}

	err := th.Upgrade(t.Context(), "v0.2.1")

	require.ErrorContains(t, err, "free in "+backups)
	assert.Equal(t, "old", readFile(t, u.Exec))
	assert.Empty(t, th.exec.callsTo("systemctl"))
}

// Someone at the host and the web app's button can both start one.
func TestUpgrade_WhileAnotherRuns_IsRefusedAndTheFirstFinishes(t *testing.T) {
	th := newTestHost(t)
	u, _ := th.serverBefore(t)
	var second error
	th.exec.onRun = func(line string) {
		if strings.HasPrefix(line, u.Exec+".next rehearse") {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			second = th.Upgrade(ctx, "v0.2.1")
		}
	}

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	require.ErrorContains(t, second, "nexul upgrade (pid ")
	require.ErrorContains(t, second, "is changing this machine's services")
	assert.Equal(t, "nexul-server-binary", readFile(t, u.Exec))
	assert.Len(t, th.exec.callsTo("systemctl restart nexul-server"), 1)
}

// `nexul upgrade v0.2.0` would go to the newest release instead, and `nexul uninstall` with its kind mistyped would
// remove every service on the machine.
func TestUpgradeAndUninstall_AnArgumentTheyDoNotTake_IsRefused(t *testing.T) {
	for _, args := range [][]string{{"upgrade", "v0.2.0"}, {"upgrade", "--detach", "v0.2.0"}, {"uninstall", "--yes", "runer", "edge"}, {"uninstall", "runer", "edge"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			th := newTestHost(t)
			th.installed(t)
			th.exec.calls = nil

			run := map[string]func(context.Context, []string) error{"upgrade": th.runUpgrade, "uninstall": th.runUninstall}[args[0]]
			err := run(t.Context(), args[1:])

			require.ErrorContains(t, err, "unexpected argument")
			assert.Empty(t, th.exec.calls)
			u, lerr := th.loadUnit("nexul-server")
			require.NoError(t, lerr)
			assert.NotNil(t, u)
		})
	}
}
