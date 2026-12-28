package install

import (
	"os/user"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShellSwitch_SetsTheComputersOwnOptInAndRestartsItsRunner(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	require.NoError(t, th.runInstall(t.Context(), []string{"computer", "--no-shell", "--token", computerToken(t, th.web.URL+"/")}))
	envFile := filepath.Join(th.Home, ".local", "share", "nexul", "computer", "env")
	env, err := readEnvFile(envFile)
	require.NoError(t, err)
	assert.Equal(t, "off", env["NEXUL_SHELL"], "--no-shell installs it with commands off")

	before := len(th.exec.callsTo("systemctl"))
	require.NoError(t, th.runShellSwitch(t.Context(), []string{"on"}))
	calls := th.exec.callsTo("systemctl")
	require.Greater(t, len(calls), before)
	assert.Equal(t, "systemctl restart nexul-computer.service", calls[len(calls)-1])
	env, err = readEnvFile(envFile)
	require.NoError(t, err)
	assert.NotContains(t, env, "NEXUL_SHELL")
	assert.Contains(t, th.out.String(), "Commands from Nexul are on on this computer; its runner restarted.")

	require.NoError(t, th.runShellSwitch(t.Context(), []string{"off"}))
	env, err = readEnvFile(envFile)
	require.NoError(t, err)
	assert.Equal(t, "off", env["NEXUL_SHELL"])
	assert.Equal(t, "personal", env["NEXUL_RUNNER_MODE"], "the rest of the unit is kept")
}

// TestShellSwitch_ReachesAnInstallWithNoService: it asked for sudo and refused root, so in a container the switch that is
// the person's own was out of reach.
func TestShellSwitch_ReachesAnInstallWithNoService(t *testing.T) {
	for name, tc := range map[string]struct {
		uid  int
		sudo string
	}{
		"as an ordinary account": {uid: 1000},
		"as root, with no sudo":  {uid: 0},
		"with sudo all the same": {uid: 0, sudo: "alice"},
	} {
		t.Run(name, func(t *testing.T) {
			th := newTestHost(t)
			th.noSystemd(t)
			u := foregroundInstallOnDisk(t, th)
			th.Getuid = func() int { return tc.uid }
			t.Setenv("SUDO_USER", tc.sudo)
			if tc.sudo != "" {
				root := t.TempDir()
				th.CurrentUser = func() (*user.User, error) {
					return &user.User{Username: "root", Uid: "0", Gid: "0", HomeDir: root}, nil
				}
			}

			require.NoError(t, th.runShellSwitch(t.Context(), []string{"off"}))

			env, err := readEnvFile(filepath.Join(u.Dir, "env"))
			require.NoError(t, err)
			assert.Equal(t, "off", env["NEXUL_SHELL"])
			assert.Equal(t, th.web.URL, env["NEXUL_SERVER_URL"], "the rest of the unit is kept")
			require.NoError(t, th.runShellSwitch(t.Context(), []string{"on"}))
			env, err = readEnvFile(filepath.Join(u.Dir, "env"))
			require.NoError(t, err)
			assert.NotContains(t, env, "NEXUL_SHELL")
			assert.Empty(t, th.exec.calls, "no service to restart")
		})
	}
}

func TestShellSwitch_RefusesWhatItCannotDo(t *testing.T) {
	th := newTestHost(t)
	require.ErrorContains(t, th.runShellSwitch(t.Context(), []string{"maybe"}), "usage: nexul shell on|off")
	require.ErrorContains(t, th.runShellSwitch(t.Context(), nil), "usage")
	th.sudoFromAlice(t)
	require.ErrorContains(t, th.runShellSwitch(t.Context(), []string{"off"}), "no Nexul runner installed")
}

func TestShellSwitch_ARunnersOptInIsOnlyItsOperators(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.2.1")
	require.NoError(t, th.runInstall(t.Context(), []string{"runner", "--server", th.web.URL, "--name", "edge", "--code", "nxe_code", "--allow-shell"}))
	envFile := filepath.Join(th.Paths.UnitRoot, "runner-edge", "env")
	env, err := readEnvFile(envFile)
	require.NoError(t, err)
	assert.Equal(t, "on", env["NEXUL_SHELL"], "--allow-shell installs it with commands on")

	require.NoError(t, th.runShellSwitch(t.Context(), []string{"off", "edge"}))
	env, err = readEnvFile(envFile)
	require.NoError(t, err)
	assert.NotContains(t, env, "NEXUL_SHELL")
	assert.Equal(t, "edge", env["NEXUL_RUNNER_NAME"], "the rest of the unit is kept")
	calls := th.exec.callsTo("systemctl")
	assert.Equal(t, "systemctl restart nexul-runner-edge.service", calls[len(calls)-1])
	assert.Contains(t, th.out.String(), "Commands from Nexul are off on the runner edge; it restarted.")

	require.NoError(t, th.runShellSwitch(t.Context(), []string{"on", "edge"}))
	env, err = readEnvFile(envFile)
	require.NoError(t, err)
	assert.Equal(t, "on", env["NEXUL_SHELL"])

	require.ErrorContains(t, th.runShellSwitch(t.Context(), []string{"on", "other"}), `no runner named "other"`)
	require.ErrorContains(t, th.runShellSwitch(t.Context(), []string{"on", "edge", "extra"}), "usage")
}
