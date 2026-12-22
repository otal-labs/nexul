package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// saved is what `docker save` gives for an image of the containerd store: its blobs, then the index that names its manifest.
func saved(t *testing.T, index string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, f := range [][2]string{{"blobs/sha256/c1", "layer"}, {"index.json", index}, {"oci-layout", "{}"}} {
		require.NoError(t, w.WriteHeader(&tar.Header{Name: f[0], Mode: 0o600, Size: int64(len(f[1]))}))
		_, err := w.Write([]byte(f[1]))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return out.Bytes()
}

// TestDeploy_AFailedPullOnTheContainerdStore: that store gives every image a digest under its own name, a local build too, and only
// what it saves says whether a registry gave it.
func TestDeploy_AFailedPullOnTheContainerdStore(t *testing.T) {
	const here = `{"manifests":[{"digest":"sha256:c1","annotations":{"io.containerd.image.name":"docker.io/library/api:1"}}]}`
	const pulled = `{"manifests":[{"digest":"sha256:c1","annotations":{"containerd.io/distribution.source.ghcr.io":"acme/api"}}]}`
	for name, tt := range map[string]struct {
		save    []byte
		saveErr error
		want    string
	}{
		"built here":                     {save: saved(t, here), want: DeployStatusHealthy},
		"pulled once":                    {save: saved(t, pulled), want: DeployStatusFailed},
		"no index in it":                 {save: saved(t, `{}`), want: DeployStatusFailed},
		"it breaks off before the index": {save: saved(t, here)[:700], saveErr: assert.AnError, want: DeployStatusFailed},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := &fakeCmd{failNext: 1, err: assert.AnError, stdout: "sha256:c1 api@sha256:c1"}
			e := newTestExecutor(cmd.run)
			e.pipe = func(_ context.Context, _ io.Reader, out io.Writer, _ string, args ...string) error {
				assert.Equal(t, []string{"save", "--", "api:1"}, args)
				if _, err := out.Write(tt.save); err != nil {
					return err
				}
				return tt.saveErr
			}
			rec := &frameRecorder{}
			e.Deploy(t.Context(), DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, StackSlug: "api", Image: "api:1", Strategy: "run"}, rec.send)
			assert.Equal(t, tt.want, rec.last().Status)
		})
	}
}
