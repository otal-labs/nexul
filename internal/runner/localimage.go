package runner

import (
	"archive/tar"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// registrySource starts the label containerd gives what it fetched from or pushed to a registry, and `docker save` keeps.
const registrySource = "containerd.io/distribution.source."

// builtHere says that the image is on this machine and no registry ever had it; false when that is not certain.
func (e *ShellExecutor) builtHere(ctx context.Context, image string) bool {
	out, err := e.output(ctx, "docker", "image", "inspect", "--format", "{{.Id}}{{range .RepoDigests}} {{.}}{{end}}", image)
	if err != nil || out == "" {
		return false
	}
	id, digests, _ := strings.Cut(out, " ")
	// Docker's own image store gives a digest, never the image's id, only to what a registry had. The containerd store, the
	// default of a new Docker, gives every image one, which is its id.
	for _, d := range strings.Fields(digests) {
		if !strings.HasSuffix(d, "@"+id) {
			return false
		}
	}
	return digests == "" || e.savedWithoutSource(ctx, image)
}

// savedWithoutSource reads the image as `docker save` gives it, for the index at its end that names where each manifest came from.
func (e *ShellExecutor) savedWithoutSource(ctx context.Context, image string) bool {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	r, w := io.Pipe()
	defer r.Close() //nolint:errcheck // closing the reading end of a pipe never fails
	logging.Go(e.log, "read a saved image", func() {
		w.CloseWithError(e.pipe(ctx, nil, w, "docker", "save", "--", image))
	})
	files := tar.NewReader(r)
	for {
		f, err := files.Next()
		if err != nil {
			return false
		}
		if f.Name != "index.json" {
			continue
		}
		var index struct {
			Manifests []struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"manifests"`
		}
		if json.NewDecoder(io.LimitReader(files, 1<<20)).Decode(&index) != nil || len(index.Manifests) == 0 {
			return false
		}
		for _, m := range index.Manifests {
			for key := range m.Annotations {
				if strings.HasPrefix(key, registrySource) {
					return false
				}
			}
		}
		return true
	}
}
