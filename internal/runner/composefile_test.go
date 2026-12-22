package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func composeFileRequest(root string) DeployRequestedEvent {
	return DeployRequestedEvent{
		ID: "d-1", Kind: RequestDeploy, Service: "Shop DB", Strategy: "compose", ComposePath: "docker-compose.yml", ComposeFile: "services: {}\n",
		StackSlug: "shop-db", StackRoot: root, Env: map[string]string{"POSTGRES_PASSWORD": "s3cret"},
	}
}

func TestAssignDeploy_CarriesAComposeFileInPlaceOfAnImage(t *testing.T) {
	frame, err := composeFileRequest("/data/nexul").toFrame(nil)
	require.NoError(t, err)
	require.NoError(t, frame.Validate())
	assert.NotEmpty(t, frame.ComposeFile)
	frame.ComposeFile = ""
	require.Error(t, frame.Validate())
}

func TestShellExecutor_Deploy_AComposeFileIsWrittenAndUppedWithNoCheckoutOrImagePull(t *testing.T) {
	cmd := &fakeCmd{}
	rec := &frameRecorder{}
	req := composeFileRequest(t.TempDir())
	newTestExecutor(cmd.run).Deploy(t.Context(), req, rec.send)

	assert.Equal(t, DeployStatusHealthy, rec.last().Status)
	assert.Empty(t, cmd.argsFor("git"))
	assert.Contains(t, cmd.argsFor("docker"), []string{"compose", "-p", "shop-db", "-f", "compose.yaml", "up", "-d", "--remove-orphans"})
	dir := filepath.Join(req.StackRoot, "stacks", "shop-db", "template")
	for name, want := range map[string]string{"compose.yaml": req.ComposeFile, ".env": "POSTGRES_PASSWORD=s3cret\n"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
	}
	assert.NotContains(t, rec.logText(LogPhaseDeploy), "s3cret")
}

func TestShellExecutor_Deploy_AComposeFileThatCannotBeWrittenFailsTheDeploy(t *testing.T) {
	root := filepath.Join(t.TempDir(), "taken")
	require.NoError(t, os.WriteFile(root, nil, 0o600))
	for name, req := range map[string]DeployRequestedEvent{"its folder is a file": composeFileRequest(root), "no stack root": composeFileRequest("")} {
		t.Run(name, func(t *testing.T) {
			cmd, rec := &fakeCmd{}, &frameRecorder{}
			newTestExecutor(cmd.run).Deploy(t.Context(), req, rec.send)
			assert.Equal(t, DeployStatusFailed, rec.last().Status)
			assert.NotEmpty(t, rec.last().Error)
			assert.Empty(t, cmd.argsFor("docker"))
		})
	}
}

func TestHandler_Dispatch_AComposeFileFailsAtOnceOnARunnerThatWouldIgnoreIt(t *testing.T) {
	for _, v := range []string{"", "v0.3.40-beta", lastWithoutComposeFile} {
		t.Run("version "+v, func(t *testing.T) {
			bus := newFakeBus()
			h := newTestHandler(bus, newFakeRunnerRepo())
			c := newTestConn()
			c.version = v
			h.conns[c.id] = c
			require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, composeFileRequest(""))}))
			h.dispatchPending(t.Context(), c)
			assert.Empty(t, h.Queue())
			got := statusEvents(t, bus)
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Error, "too old to deploy a template")
		})
	}
}
