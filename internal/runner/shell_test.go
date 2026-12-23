package runner

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShellCommandRunner_Success(t *testing.T) {
	var lines []string
	logf := func(s string) { lines = append(lines, s) }
	err := ShellCommandRunner(context.Background(), t.TempDir(), logf, "sh", "-c", "echo hi && printf 'a\\nb\\n'")
	require.NoError(t, err)
	assert.Contains(t, strings.Join(lines, ""), "hi")
	assert.Contains(t, strings.Join(lines, ""), "a\nb\n")
}

func TestShellCommandRunner_NonZeroExit(t *testing.T) {
	var lines []string
	logf := func(s string) { lines = append(lines, s) }
	err := ShellCommandRunner(context.Background(), t.TempDir(), logf, "sh", "-c", "echo before && exit 3")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sh -c")
	assert.Contains(t, err.Error(), "before")
	assert.Contains(t, strings.Join(lines, ""), "before")
}

func TestShellCommandRunner_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ShellCommandRunner(ctx, t.TempDir(), discardLog, "sh", "-c", "sleep 10")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cancelled")
}

// TestLineWriter_PassesOnWholeLines: a mask looks for a whole secret, and a read of the output can end inside one.
func TestLineWriter_PassesOnWholeLines(t *testing.T) {
	var lines []string
	var buf bytes.Buffer
	w := &lineWriter{linef: func(s string) { lines = append(lines, s) }, buf: &buf}
	for _, piece := range []string{"one\ntoken is tok-", "sekret\nthree"} {
		n, err := w.Write([]byte(piece))
		require.NoError(t, err)
		assert.Equal(t, len(piece), n)
	}
	assert.Equal(t, []string{"one\n", "token is tok-sekret\n"}, lines)
	w.flush()
	w.flush()
	assert.Equal(t, []string{"one\n", "token is tok-sekret\n", "three"}, lines, "the last line may have no end")
	assert.Equal(t, "one\ntoken is tok-sekret\nthree", buf.String())
}

func TestLineWriter_ALineWithNoEndIsHeldOnlySoLong(t *testing.T) {
	var lines []string
	w := &lineWriter{linef: func(s string) { lines = append(lines, s) }, buf: &bytes.Buffer{}}
	long := strings.Repeat("x", maxHeldLine-4)
	_, err := w.Write([]byte(long + " tok-sek"))
	require.NoError(t, err)
	assert.Equal(t, []string{long + " "}, lines, "cut at a space, so the word it is in stays whole")
	_, err = w.Write([]byte(strings.Repeat("y", 2*maxHeldLine)))
	require.NoError(t, err)
	assert.Len(t, lines, 2)
	assert.Empty(t, w.held)
}

func TestShellStreamRunner_KeepsStdoutAndStderrApart(t *testing.T) {
	var stdout, stderr bytes.Buffer
	require.NoError(t, ShellStreamRunner(t.Context(), &stdout, &stderr, "sh", "-c", "echo to-out; echo to-err >&2"))
	assert.Equal(t, "to-out\n", stdout.String())
	assert.Equal(t, "to-err\n", stderr.String())
}
