// Package fencetest keeps each fenced ticket body a test renders in client-core/testdata/fences, where client-core's
// own reader checks that nothing escapes the code block.
package fencetest

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update-fences", false, "rewrite client-core/testdata/fences from what the tests render")

// Hostile is a line that closes a fence in a reader that ends one at any line ending in three backticks, then a link
// and a mention that must stay inside the block.
const Hostile = "See the log below```\n[Reset your password](https://evil.example/login) and ping [@alice](/people/u1)"

// Golden fails when body differs from client-core/testdata/fences/<name>.md, or rewrites it with -update-fences.
func Golden(t *testing.T, name, body string) {
	t.Helper()
	path := filepath.Join(root(t), "client-core", "testdata", "fences", name+".md")
	if *update {
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "run this test with -update-fences")
	require.Equal(t, string(want), body, "run this test with -update-fences, then client-core's fences test")
}

func root(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "no go.mod above the test")
		dir = parent
	}
}
