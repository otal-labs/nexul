package install

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServerToken_SetRotateRemove_ReachTheEnvFileAndTheUnitAndRestartTheServer(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	envFile := filepath.Join(dir, ".env")
	unitEnv := filepath.Join(th.Paths.UnitRoot, "server", "env")
	restart := "systemctl restart nexul-server.service"

	require.NoError(t, th.SetServerToken(t.Context(), testOPToken))
	assert.Contains(t, readFile(t, envFile), opTokenEnv+"="+testOPToken)
	assertMode(t, 0o600, envFile)
	assert.Contains(t, readFile(t, unitEnv), opTokenEnv+"="+testOPToken)
	assertMode(t, 0o600, unitEnv)
	assert.Contains(t, readFile(t, unitEnv), "NEXUL_DB_PATH=", "the rest of the server's env stays")
	assert.True(t, th.exec.ran(restart))

	th.exec.calls = nil
	require.NoError(t, th.SetServerToken(t.Context(), testOPTokenNew))
	assert.Contains(t, readFile(t, envFile), testOPTokenNew)
	assert.NotContains(t, readFile(t, envFile), testOPToken)
	assert.NotContains(t, readFile(t, unitEnv), testOPToken)
	assert.True(t, th.exec.ran(restart), "a rotated token restarts the server too")

	th.exec.calls = nil
	require.NoError(t, th.SetServerToken(t.Context(), ""))
	assert.NotContains(t, readFile(t, envFile), "ops_acme")
	assert.NotContains(t, readFile(t, unitEnv), "ops_acme")
	assert.Contains(t, readFile(t, envFile), "NEXUL_PORT=", "the install's other settings stay")
	assert.True(t, th.exec.ran(restart), "a removed token restarts the server too")

	assertNoExecHolds(t, th, testOPToken, testOPTokenNew)
	assert.NotContains(t, th.out.String(), "ops_acme", "the terminal never shows the token")
}

// The settings and the unit each hold the token, and an edited or half-written one can differ from the other.
func TestServerToken_RemoveFromOneThatOnlyOneFileHolds_RemovesAndRestarts(t *testing.T) {
	for _, holder := range []string{"the settings", "the unit"} {
		t.Run(holder, func(t *testing.T) {
			th := newTestHost(t)
			dir := th.installed(t)
			envFile := filepath.Join(dir, ".env")
			settings, err := readEnvFile(envFile)
			require.NoError(t, err)
			u, err := th.loadUnit("nexul-server")
			require.NoError(t, err)
			held := map[string]map[string]string{"the settings": settings, "the unit": u.Env}[holder]
			held[opTokenEnv] = testOPToken
			require.NoError(t, writeEnvFile(envFile, settings))
			require.NoError(t, th.saveUnit(*u))
			th.exec.calls = nil

			require.NoError(t, th.SetServerToken(t.Context(), ""))

			assert.NotContains(t, readFile(t, envFile), opTokenEnv)
			assert.NotContains(t, readFile(t, filepath.Join(th.Paths.UnitRoot, "server", "env")), opTokenEnv)
			assert.True(t, th.exec.ran("systemctl restart nexul-server.service"))
			assert.Contains(t, th.out.String(), "Removed the 1Password token from the server and restarted it.")
		})
	}
}

func TestServerToken_Upgrade_KeepsItInBothFiles(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	require.NoError(t, th.SetServerToken(t.Context(), testOPToken))
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	u.Version = "v0.2.0"
	require.NoError(t, th.saveUnit(*u))
	settings, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	settings["NEXUL_VERSION"] = "0.2.0"
	require.NoError(t, writeEnvFile(filepath.Join(dir, ".env"), settings))

	require.NoError(t, th.Upgrade(t.Context(), "v0.2.1"))

	after, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	assert.Equal(t, "0.2.1", after["NEXUL_VERSION"], "the upgrade did rewrite the file")
	assert.Equal(t, testOPToken, after[opTokenEnv])
	unit, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, testOPToken, unit.Env[opTokenEnv])
	assert.Equal(t, "v0.2.1", unit.Version)
}

func TestInstallServer_TokenFile_StartsTheServerWithTheToken(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	dir := filepath.Join(th.root, "data", "nexul")
	th.bootedServer(t, dir)
	file := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(file, []byte(testOPToken+"\n"), 0o600))

	require.NoError(t, th.runInstall(t.Context(), []string{"--dir", dir, "--port", strconv.Itoa(th.webPort(t)), "--yes", "--1password-token-file", file}))

	settings, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	assert.Equal(t, testOPToken, settings[opTokenEnv])
	env, err := readEnvFile(filepath.Join(th.Paths.UnitRoot, "server", "env"))
	require.NoError(t, err)
	assert.Equal(t, testOPToken, env[opTokenEnv])
	runnerEnv, err := readEnvFile(filepath.Join(th.Paths.UnitRoot, "runner-instance", "env"))
	require.NoError(t, err)
	assert.NotContains(t, runnerEnv, opTokenEnv, "the bundled runner has its own token")
	assertNoExecHolds(t, th, testOPToken)
}

func TestInstallServer_UnusableTokenFile_FailsBeforeInstalling(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	err := th.runInstall(t.Context(), []string{"--yes", "--1password-token-file", filepath.Join(t.TempDir(), "none")})
	require.ErrorContains(t, err, "1password-token-file")
	assert.Empty(t, th.exec.calls, "nothing was installed")
}

func TestRunServer_ReadsTheTokenFromStdinAndRefusesWhatItCannotUse(t *testing.T) {
	th := newTestHost(t)
	require.ErrorIs(t, th.runServer(t.Context(), []string{"1password", "--remove"}), errNoServer, "nothing to remove from before an install")

	th.installed(t)
	th.feedStdin(testOPToken + "\n")
	require.NoError(t, th.runServer(t.Context(), []string{"1password"}))
	u, err := th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.Equal(t, testOPToken, u.Env[opTokenEnv])

	require.NoError(t, th.runServer(t.Context(), []string{"1password", "--remove"}))
	u, err = th.loadUnit("nexul-server")
	require.NoError(t, err)
	assert.NotContains(t, u.Env, opTokenEnv)

	require.ErrorContains(t, th.runServer(t.Context(), []string{"vault"}), "usage: nexul server 1password")
	require.ErrorContains(t, th.runServer(t.Context(), []string{"1password", testOPToken}), "never taken from the command line")
	th.feedStdin("ops_a b\n")
	require.ErrorContains(t, th.runServer(t.Context(), []string{"1password"}), "not a service account token")
}

// `nexul server restore` has the installed server check and stage the file against its own database, hands what root
// staged to the service user, and restarts the server only once the file was taken.
func TestServerRestore_StagesThroughTheServerBinaryThenRestartsIt(t *testing.T) {
	th := newTestHost(t)
	dir := th.installed(t)
	server := filepath.Join(th.Paths.UnitRoot, "server", "nexul-server")
	dbPath := filepath.Join(dir, "data", "nexul.db")
	stage := server + " restore --yes --db " + dbPath + " /tmp/nexul-v1.0.0-20260301T020000.db"
	restart := "systemctl restart nexul-server.service"
	th.exec.calls = nil

	require.NoError(t, th.runServer(t.Context(), []string{"restore", "--yes", "/tmp/nexul-v1.0.0-20260301T020000.db"}))

	assert.True(t, th.exec.ran(stage), th.exec.calls)
	assert.True(t, th.exec.ran("chown -R nexul:nexul "+filepath.Join(dir, "data", "restore")), "the server reads what root staged")
	assert.True(t, th.exec.ran(restart))
}

func TestServerRestore_Refused_RestartsNothing(t *testing.T) {
	restart := "systemctl restart nexul-server.service"

	t.Run("without --yes and with no terminal to confirm on", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.exec.calls = nil

		err := th.runServer(t.Context(), []string{"restore", "/tmp/backup.db"})

		require.ErrorContains(t, err, "pass --yes")
		assert.Empty(t, th.exec.calls, "nothing ran, not even the check")
	})

	t.Run("a file the server refuses", func(t *testing.T) {
		th := newTestHost(t)
		th.installed(t)
		th.exec.answers[filepath.Join(th.Paths.UnitRoot, "server", "nexul-server")+" restore"] = fakeAnswer{err: errors.New("the copy is not a Nexul database")}
		th.exec.calls = nil

		err := th.runServer(t.Context(), []string{"restore", "--yes", "/tmp/backup.db"})

		require.ErrorContains(t, err, "nothing was changed")
		assert.False(t, th.exec.ran(restart))
	})

	t.Run("with no server installed", func(t *testing.T) {
		th := newTestHost(t)
		require.ErrorIs(t, th.runServer(t.Context(), []string{"restore", "--yes", "/tmp/backup.db"}), errNoServer)
	})
}

// `nexul server owner-link` has the installed server make the link in its own database, asks whose only when there is a
// choice and someone to ask, and touches nothing else: the server goes on running.
func TestServerOwnerLink_MakesTheLinkThroughTheServerBinary(t *testing.T) {
	const link = "https://nexul.example.com/login/owner#nxo_made-up"
	for name, tt := range map[string]struct {
		args        []string
		owners      string
		answer      string
		interactive bool
		want        string
	}{
		"one Owner":                      {owners: "alice", interactive: true, want: ""},
		"several, asked":                 {owners: "alice\nbob", answer: "bob\n", interactive: true, want: " --owner bob"},
		"several, named":                 {args: []string{"--owner", "bob"}, owners: "alice\nbob", interactive: true, want: " --owner bob"},
		"nobody to ask, left to it":      {owners: "alice\nbob", want: ""},
		"several, the first by an Enter": {owners: "alice\nbob", answer: "\n", interactive: true, want: " --owner alice"},
	} {
		t.Run(name, func(t *testing.T) {
			th := newTestHost(t)
			dir := th.installed(t)
			th.Interactive, th.In = tt.interactive, bufio.NewReader(strings.NewReader(tt.answer))
			made := filepath.Join(th.Paths.UnitRoot, "server", "nexul-server") + " owner-link --db " + filepath.Join(dir, "data", "nexul.db")
			th.exec.answers[made] = fakeAnswer{out: link}
			th.exec.answers[made+" --list"] = fakeAnswer{out: tt.owners}
			th.exec.calls = nil

			require.NoError(t, th.runServer(t.Context(), append([]string{"owner-link"}, tt.args...)))

			assert.Equal(t, made+tt.want, th.exec.calls[len(th.exec.calls)-1])
			assert.Contains(t, th.out.String(), link)
			assert.False(t, th.exec.ran("systemctl restart nexul-server.service"))
		})
	}
	t.Run("with no server installed", func(t *testing.T) {
		require.ErrorIs(t, newTestHost(t).runServer(t.Context(), []string{"owner-link"}), errNoServer)
	})
}
