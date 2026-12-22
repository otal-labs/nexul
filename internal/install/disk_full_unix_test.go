//go:build unix

package install

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const diskFullEnv = "NEXUL_TEST_DISK_FULL_ROOT"

// A full disk is the everyday way a write stops halfway. A process of its own runs into a file size limit instead,
// which fails its writes the same way without failing every other test's.
func TestRecords_ADiskThatIsFull_KeepsWhatTheyReplace(t *testing.T) {
	if root := os.Getenv(diskFullEnv); root != "" {
		h := &Host{Paths: Paths{Config: filepath.Join(root, "etc", "nexul.conf"), UnitRoot: filepath.Join(root, "opt")}}
		u, err := h.loadUnit("nexul-server")
		require.NoError(t, err)
		signal.Ignore(syscall.SIGXFSZ)
		var room syscall.Rlimit
		require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &room))
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 0, Max: room.Max}))
		unitErr, versionErr := h.saveUnit(*u), h.recordVersion("v9.9.9")
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &room)) // a coverage build writes its counts as it exits
		require.Error(t, unitErr)
		require.Error(t, versionErr)
		return
	}
	th := newTestHost(t)
	dir := th.installed(t)
	before, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	cmd := exec.Command(os.Args[0], "-test.run=^TestRecords_ADiskThatIsFull_KeepsWhatTheyReplace$", "-test.count=1")
	cmd.Env = append(os.Environ(), diskFullEnv+"="+th.root)

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
	after, err := readEnvFile(filepath.Join(dir, ".env"))
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.NoError(t, th.Upgrade(t.Context(), "v0.2.1"), "once there is room again")
}
