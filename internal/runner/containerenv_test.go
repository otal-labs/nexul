package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

const theToken = "nxst_0123456789012345678901234567890123456789abc"

type fakeContainerEnv struct {
	env   map[string]string
	err   error
	asked int
}

func (f *fakeContainerEnv) ContainerEnv(context.Context, string) (map[string]string, error) {
	f.asked++
	return f.env, f.err
}

// A build must never see what only the containers get: not in its arguments, nor in the folder an image copies.
func TestShellExecutor_Build_ContainerEnvReachesTheContainersAndNoBuild(t *testing.T) {
	for _, strategy := range []string{"compose", "run"} {
		for name, env := range map[string]map[string]string{"with an env": {"A": "1"}, "with none": nil} {
			t.Run(strategy+" "+name, func(t *testing.T) {
				req := buildRequest(t, "d1")
				req.Strategy, req.Env, req.ContainerEnv = strategy, env, map[string]string{"NEXUL_STACK_TOKEN": theToken}
				req.ComposePath, req.Dockerfile = "docker-compose.yml", "Dockerfile"
				checkout := filepath.Join(req.StackRoot, "stacks", req.StackSlug, "repo")
				require.NoError(t, os.MkdirAll(filepath.Join(checkout, ".git"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(checkout, "Dockerfile"), []byte("FROM scratch\nARG NEXUL_STACK_TOKEN\n"), 0o600))
				// What an earlier deploy left, in a file its repository committed for everyone to read.
				dotenv := filepath.Join(checkout, ".env")
				require.NoError(t, os.WriteFile(dotenv, []byte("SHIPPED=1\n"+containerEnvMark+"NEXUL_STACK_TOKEN=nxst_old\n"), 0o644)) //nolint:gosec // as git checks a file out
				// The compose file was in another folder then, and a container keeps data of its own that nobody else may read.
				elsewhere, data := filepath.Join(checkout, "deploy", ".env"), filepath.Join(checkout, "data")
				require.NoError(t, os.MkdirAll(filepath.Dir(elsewhere), 0o755))
				require.NoError(t, os.WriteFile(elsewhere, []byte("A=1\n"+containerEnvMark+"NEXUL_STACK_TOKEN=nxst_older\n"), 0o600))
				require.NoError(t, os.Mkdir(data, 0o000))
				t.Cleanup(func() { _ = os.Chmod(data, 0o755) }) //nolint:errcheck,gosec // so the test's folder can be removed
				built, started := "", false
				cmd := &fakeCmd{}
				run := func(ctx context.Context, dir string, logf func(string), cmdName string, args ...string) error {
					line := strings.Join(args, " ")
					onDisk, err := os.ReadFile(dotenv)
					require.NoError(t, err)
					if cmdName == "docker" && (strings.HasSuffix(line, " build") || args[0] == "build") {
						moved, err := os.ReadFile(elsewhere)
						require.NoError(t, err)
						built = line + string(onDisk) + string(moved)
					}
					if strings.Contains(line, " up -d") {
						started = strings.Contains(string(onDisk), "NEXUL_STACK_TOKEN="+theToken+"\n")
					}
					if args[0] == "run" {
						started = strings.Contains(line, "-e NEXUL_STACK_TOKEN="+theToken)
						logf("the app says " + theToken)
					}
					return cmd.run(ctx, dir, logf, cmdName, args...)
				}
				rec := &frameRecorder{}
				newTestExecutor(run).Build(t.Context(), req, rec.send)

				require.Equal(t, DeployStatusHealthy, rec.last().Status, rec.last().Error)
				require.NotEmpty(t, built)
				assert.NotContains(t, built, "nxst_", "a build sees no token, this deploy's or an earlier one's")
				assert.Contains(t, built, "A=1", "and everything else in a .env of the repository stays")
				assert.True(t, started, "its containers start with it")
				assert.NotContains(t, rec.logText(LogPhaseDeploy)+rec.logText(LogPhaseBuild), theToken)
				if strategy != "compose" {
					return
				}
				text, err := os.ReadFile(dotenv)
				require.NoError(t, err)
				assert.Equal(t, name == "with none", strings.Contains(string(text), "SHIPPED=1"), "the repository's own file is kept when the stack sets nothing")
				assert.NotContains(t, string(text), "nxst_old")
				info, err := os.Stat(dotenv)
				require.NoError(t, err)
				assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

				newTestExecutor(run).removeEnvFiles(req.StackRoot, req.StackSlug)
				text, _ = os.ReadFile(dotenv) //nolint:errcheck // gone when Nexul wrote all of it
				assert.NotContains(t, string(text), theToken, "a deleted stack leaves none behind")
				assert.Equal(t, name == "with none", string(text) == "SHIPPED=1\n")
			})
		}
	}
}

// A stack without access deploys as it did before there was any.
func TestWriteComposeEnv_LeavesAFolderNamedEnvAlone(t *testing.T) {
	checkout := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(checkout, ".env"), 0o755))
	require.NoError(t, writeComposeEnv(checkout, DeployRequestedEvent{ComposePath: "docker-compose.yml"}))
}

func TestShellExecutor_Deploy_ContainerEnvStaysOutOfItsLogAndErrors(t *testing.T) {
	run := func(_ context.Context, _ string, logf func(string), _ string, args ...string) error {
		if args[0] == "run" {
			logf(strings.Join(args, " "))
			return errors.New("docker " + strings.Join(args, " ") + ": exit status 125")
		}
		return nil
	}
	rec := &frameRecorder{}
	newTestExecutor(run).Deploy(t.Context(), DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Image: "acme/web:1", Strategy: "run", StackSlug: "web",
		ContainerEnv: map[string]string{"NEXUL_STACK_TOKEN": theToken}}, rec.send)
	assert.Equal(t, DeployStatusFailed, rec.last().Status)
	assert.Contains(t, rec.last().Error, "***")
	assert.NotContains(t, rec.last().Error+rec.logText(LogPhaseDeploy), theToken)
}

func TestHandler_Dispatch_ContainerEnv(t *testing.T) {
	dispatch := func(t *testing.T, version string, envs *fakeContainerEnv) ([]DeployStatusChangedEvent, *Handler) {
		t.Helper()
		bus := newFakeBus()
		h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.ContainerEnvs = envs })
		c := newTestConn()
		c.version = version
		h.conns[c.id] = c
		require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Service: "web", Image: "acme/web:1", Strategy: "run", StackSlug: "web"})}))
		h.dispatchPending(t.Context(), c)
		return statusEvents(t, bus), h
	}
	for _, v := range []string{"", "v0.3.124-beta"} {
		got, _ := dispatch(t, v, &fakeContainerEnv{env: map[string]string{"NEXUL_STACK_TOKEN": theToken}})
		require.Len(t, got, 1, "a runner that would drop it fails the deploy, whose old container goes on")
		assert.Contains(t, got[0].Error, "too old to hand the stack its Nexul token")
		assert.NotContains(t, got[0].Error, theToken)
	}
	got, _ := dispatch(t, "v0.3.125-beta", &fakeContainerEnv{err: errors.New("database is locked")})
	assert.Empty(t, got)
	_, h := dispatch(t, "v0.3.125-beta", &fakeContainerEnv{err: errors.New("database is locked")})
	assert.Len(t, h.Queue(), 1, "a token that could not be made is tried again")
}
