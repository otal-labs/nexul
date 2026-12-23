//go:build unix

package osfile

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const asRootEnv = "NEXUL_TEST_OSFILE_AS_ROOT"

// `nexul install --dir` can be pointed at a folder a person owns, and root's settings in it hold the server's secrets.
// Root is a user namespace's here, so the test needs no rights of its own.
func TestWriteFile_RootInAPersonsFolder_LeavesTheOwnerAndModeAsTheyWere(t *testing.T) {
	const alice = 1000
	if os.Getenv(asRootEnv) == "" {
		// Ubuntu makes the namespace and then refuses its root everything, so the probe gives a file away.
		if out, err := exec.Command("unshare", "--map-auto", "--map-root-user", "chown", "1000", t.TempDir()).CombinedOutput(); err != nil {
			t.Skipf("this machine has no user namespaces whose root may give a file away: %s", out)
		}
		cmd := exec.Command("unshare", "--map-auto", "--map-root-user", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1")
		cmd.Env = append(os.Environ(), asRootEnv+"=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return
	}
	for _, tt := range []struct {
		name     string
		there    bool
		uid      int
		mode     os.FileMode
		wantMode os.FileMode
	}{
		{name: "a new file is root's", uid: 0, wantMode: 0o600},
		{name: "root's stays root's", there: true, uid: 0, mode: 0o600, wantMode: 0o600},
		{name: "alice's stays alice's", there: true, uid: alice, mode: 0o640, wantMode: 0o640},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".env")
			if tt.there {
				require.NoError(t, os.WriteFile(path, []byte("old"), tt.mode))
				require.NoError(t, os.Chown(path, tt.uid, tt.uid))
			}
			require.NoError(t, os.Chown(dir, alice, alice))

			require.NoError(t, WriteFile(path, []byte("new"), 0o600))

			info, err := os.Stat(path)
			require.NoError(t, err)
			st, ok := info.Sys().(*syscall.Stat_t)
			require.True(t, ok)
			assert.Equal(t, uint32(tt.uid), st.Uid)
			assert.Equal(t, uint32(tt.uid), st.Gid)
			assert.Equal(t, tt.wantMode, info.Mode().Perm())
		})
	}
}
