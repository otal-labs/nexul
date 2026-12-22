package osfile

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func atOnce(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

const holdEnv = "NEXUL_TEST_HOLD_LOCK"

// The holder is killed, so nothing of its own lets go of the lock.
func TestAcquire_HolderKilled_TheLockIsFree(t *testing.T) {
	if path := os.Getenv(holdEnv); path != "" {
		_, err := Acquire(atOnce(t), path, "a server")
		require.NoError(t, err)
		_, err = os.Stdout.WriteString("held\n")
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, os.Stdin)
		require.NoError(t, err)
		return
	}
	path := filepath.Join(t.TempDir(), "lock")
	cmd := exec.Command(os.Args[0], "-test.run=^TestAcquire_HolderKilled_TheLockIsFree$")
	cmd.Env = append(os.Environ(), holdEnv+"="+path)
	_, err := cmd.StdinPipe() // open until Wait, so the child stands still
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "held\n", line)
	var held *HeldError
	_, err = Acquire(atOnce(t), path, "another")
	require.ErrorAs(t, err, &held)
	assert.Contains(t, held.By, "a server (pid ")

	require.NoError(t, cmd.Process.Kill())
	require.Error(t, cmd.Wait())

	lock, err := Acquire(atOnce(t), path, "another")
	require.NoError(t, err)
	require.NoError(t, lock.Release())
}

// Root takes these locks in folders a service owns, where the service could have left a link to any file.
func TestAcquire_ALinkInPlaceOfTheLock_IsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a file of root's")
	require.NoError(t, os.WriteFile(target, []byte("kept"), 0o600))
	path := filepath.Join(dir, "lock")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("links need a right this account lacks: %v", err)
	}

	_, err := Acquire(atOnce(t), path, "a command")

	require.Error(t, err)
	body, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "kept", string(body))
}

func TestRename_AFileAlreadyThere_IsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	require.NoError(t, os.WriteFile(src, []byte("new"), 0o600))
	require.NoError(t, os.WriteFile(dst, []byte("old"), 0o600))

	require.ErrorIs(t, Rename(src, dst), os.ErrExist)

	body, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "old", string(body))
	require.NoError(t, os.Remove(dst))
	require.NoError(t, Rename(src, dst))
	assert.NoFileExists(t, src)
}
