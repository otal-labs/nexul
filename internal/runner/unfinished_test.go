package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFinishBuilds_RemovesWhatAKilledRunnersBuildLeft, but nothing from under a build that another runner on the machine has
// under way in the same folder.
func TestFinishBuilds_RemovesWhatAKilledRunnersBuildLeft(t *testing.T) {
	h := newBuildHost(t)
	h.config = `{"services":{"web":{"build":{"context":"."}}}}`
	notes := t.TempDir()
	h.exec.unfinished = unfinishedBuilds{dir: filepath.Join(notes, "one"), log: testLogger()}
	env := filepath.Join(h.exec.stackRoot, "builds", "stack-1", "repo", "deploy", ".env")
	req := DeployRequestedEvent{ID: "d2", Repo: "acme/api", Ref: "main", StackID: "stack-1", StackSlug: "api", Strategy: "compose", ComposePath: "deploy/compose.yml", Env: map[string]string{"KEY": "value"}}

	other := newBuildHost(t)
	other.exec.unfinished = unfinishedBuilds{dir: filepath.Join(notes, "two"), log: testLogger()}
	other.exec.unfinished.begin("d1", buildNote{Folder: filepath.Join(h.exec.stackRoot, "builds", "stack-1"), Env: env})
	var note []byte
	h.onBuild = func(context.Context) error {
		other.exec.FinishBuilds(t.Context())
		assert.FileExists(t, env, "the build under way reads it")
		assert.True(t, other.did("--filter reference=nexul-build-*:d1"), "its own images go all the same")
		var err error
		note, err = os.ReadFile(filepath.Join(notes, "one", "d2"))
		return err
	}
	images, err := h.exec.BuildImages(t.Context(), req, "", func(Frame) {})
	require.NoError(t, err)
	assert.NoFileExists(t, env)
	assert.FileExists(t, filepath.Join(notes, "one", "d2"), "its images are still here")
	h.exec.DropImages(t.Context(), images)
	assert.NoFileExists(t, filepath.Join(notes, "one", "d2"))

	// What a kill in the build would have left.
	require.NoError(t, os.WriteFile(env, []byte("KEY=value\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(notes, "one", "d2"), note, 0o600))
	h.exec.FinishBuilds(t.Context())
	assert.NoFileExists(t, env)
	assert.True(t, h.did("--filter reference=nexul-build-*:d2"))
	assert.NoFileExists(t, filepath.Join(notes, "one", "d2"), "nothing is left to do at the next start")
}
