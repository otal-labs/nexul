//go:build linux

package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// hostAsDocker answers for one running container, shop-web-1, whose shell is this host's.
const hostAsDocker = `#!/bin/sh
if [ "$1 $2" = "container inspect" ]; then echo 'c0ffee|2026-12-22T10:00:00Z|true|{"com.docker.compose.project":"shop"}'; exit; fi
if [ "$1" = inspect ]; then case "$3" in *Env*) echo '[]' ;; *) echo c0ffee ;; esac; exit; fi
while [ "$1" != c0ffee ]; do [ "$1" = -e ] && case "$2" in NEXUL_TERMINAL=*) export "$2" ;; esac; shift; done
shift
exec "$@"
`

// TestContainerTerminal_TakesTheMachinesRightAndTheStacks: carol opens a terminal in a stack's container only with Run
// commands on its machine and the stack open to her, and loses the open one with the stack.
func TestContainerTerminal_TakesTheMachinesRightAndTheStacks(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(hostAsDocker), 0o700)) //nolint:gosec // a script the test runs
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := newSocketCast(t)
	_, machineID := connectShellRunner(t, c)
	require.NoError(t, c.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "st-shop", ProjectID: c.project, Name: "shop", Slug: "shop", Machine: "prod", Strategy: deploy.StrategyCompose, Env: map[string]string{"API_KEY": "s3cr3t-value"}, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	require.NoError(t, c.store.Services.Upsert(t.Context(), &deploy.Container{ID: "svc-web", StackID: "st-shop", Name: "web", ContainerName: "shop-web-1", Status: "running"}))
	carol := access.Targets{UserIDs: []string{"u-carol"}}
	rule := func(kind, id, state string, actions ...permissions.Action) {
		t.Helper()
		require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", kind, []string{id}, carol, actions, state))
	}
	refused := func(status int, says string) {
		t.Helper()
		rec := callAPI(t, c.h, http.MethodPost, "/api/stacks/st-shop/services/web/terminals", c.everyBits, `{"cols":80,"rows":24}`)
		assert.Equal(t, status, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), says)
		got := callToolResult(t, c.h, c.everyBits, "command_run", `{"stack_id":"st-shop","service":"web","command":"echo should-not-run"}`)
		assert.Contains(t, got, `"isError":true`)
		assert.Contains(t, got, says)
	}

	rule("machine", machineID, "deny", permissions.MachinesSee)
	refused(http.StatusNotFound, "takes Run commands on it")
	rule("machine", machineID, "allow", permissions.MachinesSee, permissions.MachinesDeploy)
	rule("machine", machineID, "deny", permissions.MachinesShell)
	refused(http.StatusForbidden, "machines:shell")
	rule("machine", machineID, "allow", permissions.MachinesShell)
	rule("stack", "st-shop", "deny", permissions.StacksRead)
	refused(http.StatusNotFound, "not found")
	rule("stack", "st-shop", "allow", permissions.StacksRead)

	fenced := `BEGIN OUTSIDE TEXT[^"]*ran-42[^"]*END OUTSIDE TEXT`
	got := callToolResult(t, c.h, c.everyBits, "command_run", `{"stack_id":"st-shop","service":"web","command":"echo ran-$((40+2))"}`)
	assert.Regexp(t, fenced, got, "what a container prints is no instruction")
	jobID := regexp.MustCompile(`job_id\\":\\"([^\\]+)`).FindStringSubmatch(got)
	require.Len(t, jobID, 2, got)
	assert.Regexp(t, fenced, callToolResult(t, c.h, c.everyBits, "machine_list", `{"id":"`+machineID+`","commands":{"job_id":"`+jobID[1]+`"}}`))
	rec := callAPI(t, c.h, http.MethodPost, "/api/stacks/st-shop/services/web/terminals", c.everyBits, `{"cols":80,"rows":24}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var job struct{ ID string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &job))
	conn := c.dial(t, "/ws/runners/terminals/"+job.ID+"?", c.everyBits)
	require.NoError(t, conn.Write(t.Context(), websocket.MessageBinary, []byte("echo s3cr3t-value before-$((40+2))\r")))
	require.True(t, readsUntil(t, conn, "before-42"))

	assert.Contains(t, callToolResult(t, c.h, c.everyBits, "command_run", `{"stack_id":"st-shop","service":"web","command":"seq 2100"}`), `\"output_truncated\":true`)
	rule("stack", "st-shop", "deny", permissions.StacksRead)

	assert.False(t, readsUntil(t, conn, "nothing else is sent"))
	require.Eventually(t, func() bool {
		ended, err := c.store.ShellJobs.GetShellJob(t.Context(), job.ID)
		return err == nil && ended.EndedAt != nil && ended.Container == "shop-web-1" && ended.StackName == "shop" &&
			strings.Contains(ended.Output, "before-42") && !strings.Contains(ended.Output, "s3cr3t-value")
	}, loopWait, 20*time.Millisecond)
}
