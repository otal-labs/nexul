package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

const (
	rootTestEnv    = "NEXUL_TEST_AS_ROOT_DB" // the inner process, root in a user namespace, and the database it copies
	rootCommandEnv = "NEXUL_TEST_AS_ROOT_COMMAND"
	serverUID      = 1000
)

// nexul runs these commands as root on a data folder that is the server's own. Whatever its user leaves there, a
// command must not read, write or change a file for that user that they could not reach themselves, and must leave
// nothing they cannot open. Root is a user namespace's here, so the test needs no rights of its own.
func TestRootCommands_InAFolderTheServerOwns_ReachOnlyWhatItsUserCan(t *testing.T) {
	t.Parallel()
	if os.Getenv(rootCommandEnv) != "" {
		require.NoError(t, subcommand(os.Args[len(os.Args)-1], commandArgs()))
		return
	}
	if db := os.Getenv(rootTestEnv); db != "" {
		asRoot(t, db)
		return
	}
	asNamespaceRoot := func(name string, args ...string) *exec.Cmd {
		return exec.Command("unshare", append([]string{"--map-auto", "--map-root-user", name}, args...)...)
	}
	// Ubuntu makes the namespace and then refuses its root everything, so the probe gives a file away.
	if out, err := asNamespaceRoot("chown", "1000", t.TempDir()).CombinedOutput(); err != nil {
		t.Skipf("this machine has no user namespaces whose root may give a file away: %s", out)
	}
	db := filepath.Join(t.TempDir(), "nexul.db")
	migrated.Copy(t, db)
	dir, err := os.MkdirTemp("", "nexul-root-test-")
	require.NoError(t, err)
	t.Cleanup(func() { // some of it belongs to the namespace's other user
		out, err := asNamespaceRoot("rm", "-rf", dir).CombinedOutput()
		assert.NoError(t, err, string(out))
	})
	cmd := asNamespaceRoot(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), rootTestEnv+"="+db, "TMPDIR="+dir)

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
}

func commandArgs() []string {
	return filepath.SplitList(os.Getenv(rootCommandEnv))
}

func asRoot(t *testing.T, db string) {
	const secret = "only root may read this"
	tests := []struct {
		name    string
		command string
		args    func(data, outside string) []string
		plant   func(t *testing.T, data, outside string)
		wantErr string
	}{
		{name: "a rollback whose marker names a link", command: "rollback", wantErr: "permission denied", plant: func(t *testing.T, data, outside string) {
			t.Helper()
			require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(data, "backups", "nexul-v1-20260301T020000.db")))
			require.NoError(t, os.WriteFile(filepath.Join(data, "backups", "upgrade-in-progress"), []byte("nexul-v1-20260301T020000.db\n1\n"), 0o644))
		}},
		{name: "a restore of a link in the folder", command: "restore", wantErr: "permission denied", plant: func(t *testing.T, data, outside string) {
			t.Helper()
			require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(data, "backups", "newest.db")))
		}, args: func(data, _ string) []string { return []string{filepath.Join(data, "backups", "newest.db")} }},
		{name: "a restore of root's own link into the folder, to one there", command: "restore", wantErr: "permission denied", plant: func(t *testing.T, data, outside string) {
			t.Helper()
			require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(data, "backups", "newest.db")))
			require.NoError(t, os.Symlink(filepath.Join(data, "backups"), filepath.Join(outside, "backups")))
		}, args: func(_, outside string) []string { return []string{filepath.Join(outside, "backups", "newest.db")} }},
		{name: "a restore of a file only root can read", command: "restore", args: func(_, outside string) []string {
			return []string{filepath.Join(outside, "backup.db")}
		}},
		{name: "a rehearsal", command: "rehearse"},
		{name: "a rollback with nothing to undo", command: "rollback"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, err := os.MkdirTemp("", "instance-")
			require.NoError(t, err)
			// Open to all like any temporary folder: a coverage build writes its counts there as the command exits.
			require.NoError(t, os.Chmod(filepath.Dir(root), 0o777|os.ModeSticky))
			require.NoError(t, os.Chmod(root, 0o755))
			data, outside := filepath.Join(root, "data"), filepath.Join(root, "outside")
			require.NoError(t, os.MkdirAll(filepath.Join(data, "backups"), 0o755))
			require.NoError(t, os.MkdirAll(outside, 0o755))
			body, err := os.ReadFile(db)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(data, "nexul.db"), body, 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(outside, "backup.db"), body, 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte(secret), 0o600))
			if tt.plant != nil {
				tt.plant(t, data, outside)
			}
			eachFile(t, data, func(path string, _ fs.FileInfo) { require.NoError(t, os.Lchown(path, serverUID, serverUID)) })
			args := []string{"--db", filepath.Join(data, "nexul.db")}
			if tt.command == "restore" {
				args = append(args, "--yes")
			}
			if tt.args != nil {
				args = append(args, tt.args(data, outside)...)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestRootCommands_InAFolderTheServerOwns_ReachOnlyWhatItsUserCan$", "-test.count=1", tt.command)
			cmd.Env = append(os.Environ(), rootCommandEnv+"="+strings.Join(args, string(filepath.ListSeparator)))

			out, err := cmd.CombinedOutput()

			if tt.wantErr == "" {
				require.NoError(t, err, string(out))
			}
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, string(out), tt.wantErr)
			}
			eachFile(t, data, func(path string, info fs.FileInfo) {
				st, ok := info.Sys().(*syscall.Stat_t)
				require.True(t, ok)
				assert.Equal(t, uint32(serverUID), st.Uid, "%s belongs to the server's user", path)
				if !info.Mode().IsRegular() {
					return
				}
				held, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.NotContains(t, string(held), secret, path)
			})
			info, err := os.Stat(filepath.Join(outside, "secret"))
			require.NoError(t, err)
			assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
		})
	}
}

func eachFile(t *testing.T, dir string, visit func(path string, info fs.FileInfo)) {
	t.Helper()
	require.NoError(t, filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err == nil {
			visit(path, info)
		}
		return err
	}))
}
