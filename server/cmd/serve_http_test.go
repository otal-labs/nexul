package main

import (
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A server that cannot take its port must exit non-zero, so a service manager or script sees the start failed.
func TestServeHTTP_PortTaken_ExitsNonZero(t *testing.T) {
	t.Parallel()
	if os.Getenv("NEXUL_TEST_SERVE_HTTP") == "1" {
		held, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			os.Exit(3)
		}
		serveHTTP(&http.Server{Addr: held.Addr().String()})
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestServeHTTP_PortTaken_ExitsNonZero$")
	cmd.Env = append(os.Environ(), "NEXUL_TEST_SERVE_HTTP=1")
	out, err := cmd.CombinedOutput()

	exit, ok := errors.AsType[*exec.ExitError](err)
	require.True(t, ok, "exited cleanly: %s", out)
	assert.Equal(t, 1, exit.ExitCode())
	assert.Contains(t, string(out), "address already in use")
}
