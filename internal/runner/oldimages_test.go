package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const testStackID = "01a2a000-0000-7000-8000-000000000000"

// oldTag is the tag of the image that the stack's n-th deploy built.
func oldTag(n string) string { return "01a2a00" + n + "-0000-7000-8000-000000000000" }

// heldImage is one image on a fake Docker: its names, the stack its label names, and the container that uses it.
type heldImage struct {
	id, owner, container string
	names, digests       []string
}

// imageHost is a Docker that has images; every command that isn't about them goes to fakeCmd.
type imageHost struct {
	fakeCmd
	images  []heldImage
	refuses string // the command, by its first words, that fails
}

func (h *imageHost) run(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
	line, last := name+" "+strings.Join(args, " "), args[len(args)-1]
	if h.refuses != "" && strings.HasPrefix(line, h.refuses) {
		return errors.New(line + `: {"Env":["TOKEN=s3cret"]}` + "\nError response from daemon: no")
	}
	switch {
	case strings.HasPrefix(line, "docker image ls"):
		for _, im := range h.images {
			logf(strings.ReplaceAll(strings.Join(im.names, "\n")+"\n", "api:", ""))
		}
		return nil
	case strings.HasPrefix(line, "docker image inspect"):
		return h.inspectImages(args[4:], logf)
	case strings.HasPrefix(line, "docker ps -a --filter ancestor="):
		for _, im := range h.images {
			if im.container != "" && slices.Contains(args, "ancestor="+im.id) {
				logf(im.container + "\n")
			}
		}
		return nil
	case strings.HasPrefix(line, "docker tag") && !slices.ContainsFunc(h.images, func(im heldImage) bool { return slices.Contains(im.names, args[1]) }):
		return errors.New("No such image: " + last)
	}
	return h.fakeCmd.run(ctx, dir, logf, name, args...)
}

func (h *imageHost) inspectImages(refs []string, logf func(string)) error {
	for _, ref := range refs {
		im := h.images[slices.IndexFunc(h.images, func(im heldImage) bool { return slices.Contains(im.names, ref) })]
		said := map[string]any{"Id": im.id, "RepoTags": im.names, "RepoDigests": im.digests, "Config": map[string]any{}}
		if im.owner != "" {
			said["Config"] = map[string]any{"Labels": map[string]string{builtForLabel: im.owner}}
		}
		raw, err := json.Marshal(said)
		if err != nil {
			return err
		}
		logf(string(raw) + "\n")
	}
	return nil
}

func (h *imageHost) removed() []string {
	out := []string{}
	for _, args := range h.argsFor("docker") {
		if args[0] == "rmi" {
			out = append(out, strings.TrimPrefix(args[len(args)-1], "api:01a2a00")[:1])
		}
	}
	return out
}

// built is the image of the stack's n-th deploy.
func built(n string) heldImage {
	return heldImage{id: "sha256:" + n, owner: testStackID, names: []string{"api:" + oldTag(n)}}
}

func oldImagesRequest(t *testing.T, id string, keep ...string) DeployRequestedEvent {
	t.Helper()
	req := buildRequest(t, oldTag(id))
	req.StackID = testStackID
	for _, k := range keep {
		req.KeepImages = append(req.KeepImages, oldTag(k))
	}
	return req
}

// Deploy 9 came up: images 9, 8 and 7 are the newest three. What becomes of older ones is the case's.
func TestBuild_RemovesOnlyTheStacksOwnOldImages(t *testing.T) {
	t.Parallel()
	with := func(im heldImage, change func(*heldImage)) heldImage { change(&im); return im }
	for name, tc := range map[string]struct {
		older   []heldImage
		keep    []string
		change  func(*DeployRequestedEvent)
		removed []string
	}{
		"older ones go":                          {older: []heldImage{built("6"), built("5")}, removed: []string{"6", "5"}},
		"but the one a rollback would use":       {older: []heldImage{built("6"), built("5")}, keep: []string{"5"}, removed: []string{"6"}},
		"and every name of that one":             {older: []heldImage{built("6"), with(built("6"), func(im *heldImage) { im.names = []string{"api:" + oldTag("4")} })}, keep: []string{"4"}, removed: []string{}},
		"in use, by a stopped container too":     {older: []heldImage{with(built("6"), func(im *heldImage) { im.container = "api-next" }), built("5")}, removed: []string{"5"}},
		"with a name a person gave it":           {older: []heldImage{with(built("6"), func(im *heldImage) { im.names = append(im.names, "api:stable") })}, removed: []string{}},
		"in a registry":                          {older: []heldImage{with(built("6"), func(im *heldImage) { im.digests = []string{"registry.example.com/api@sha256:1"} })}, removed: []string{}},
		"with Docker's own digest for it":        {older: []heldImage{with(built("6"), func(im *heldImage) { im.digests = []string{"api@sha256:6"} })}, removed: []string{"6"}},
		"another stack's, or another instance's": {older: []heldImage{with(built("6"), func(im *heldImage) { im.owner = "01a29999-0000-7000-8000-000000000000" })}, removed: []string{}},
		"from before the label":                  {older: []heldImage{with(built("6"), func(im *heldImage) { im.owner = "" })}, removed: []string{"6"}},
		"from before the label and the stack": {older: []heldImage{{id: "sha256:x", names: []string{"api:01a10000-0000-7000-8000-000000000000"}}},
			removed: []string{}},
		"a tag no deploy gives":                       {older: []heldImage{{id: "sha256:x", names: []string{"api:release"}}}, removed: []string{}},
		"a server that names nothing to keep":         {older: []heldImage{built("6")}, change: func(r *DeployRequestedEvent) { r.KeepImages = nil }, removed: []string{}},
		"a compose stack, whose images have no names": {older: []heldImage{built("6")}, change: func(r *DeployRequestedEvent) { r.Strategy = "compose" }, removed: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			h := &imageHost{images: append([]heldImage{built("9"), built("8"), built("7")}, tc.older...)}
			req := oldImagesRequest(t, "9", append([]string{"8"}, tc.keep...)...)
			if tc.change != nil {
				tc.change(&req)
			}
			rec := &frameRecorder{}
			newTestExecutor(h.run).Build(t.Context(), req, rec.send)
			assert.Equal(t, tc.removed, h.removed())
			for _, n := range tc.removed {
				assert.Contains(t, rec.logText(LogPhaseDeploy), "removed old image api:"+oldTag(n)+"\n")
			}
			frames := rec.lifecycle()
			assert.Equal(t, DeployStatusHealthy, frames[len(frames)-1].Status)
		})
	}
}

func TestBuild_AnOldImageThatCannotBeRemovedIsALineInTheLog(t *testing.T) {
	t.Parallel()
	for _, refuses := range []string{"docker image ls", "docker image inspect", "docker ps -a --filter ancestor=", "docker rmi"} {
		t.Run(refuses, func(t *testing.T) {
			h := &imageHost{images: []heldImage{built("9"), built("8"), built("7"), built("6")}, refuses: refuses}
			rec := &frameRecorder{}
			newTestExecutor(h.run).Build(t.Context(), oldImagesRequest(t, "9", "8"), rec.send)
			frames := rec.lifecycle()
			assert.Equal(t, DeployStatusHealthy, frames[len(frames)-1].Status)
			assert.Contains(t, rec.logText(LogPhaseDeploy), "Error response from daemon: no")
			assert.NotContains(t, rec.logText(LogPhaseDeploy), "s3cret", "what Docker printed of an image stays out of the log")
		})
	}
}

func TestBuild_ARollbackStartsTheImageThatIsStillThere(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		has    []heldImage
		says   string
		builds bool
	}{
		"still there": {has: []heldImage{built("5")}, says: "is still on this machine: nothing to build"},
		"gone":        {says: "is gone from this machine: building its commit again", builds: true},
	} {
		t.Run(name, func(t *testing.T) {
			h := &imageHost{images: tc.has, fakeCmd: fakeCmd{headOut: sha}}
			req := oldImagesRequest(t, "9", "8")
			req.Ref, req.ReuseImage = sha, oldTag("5")
			rec := &frameRecorder{}
			newTestExecutor(h.run).Build(t.Context(), req, rec.send)

			assert.Contains(t, rec.logText(LogPhaseBuild), "the image api:"+oldTag("5")+" "+tc.says)
			assert.Equal(t, tc.builds, slices.ContainsFunc(h.argsFor("docker"), func(a []string) bool { return a[0] == "build" }))
			assert.Equal(t, tc.builds, len(h.argsFor("git")) > 0, "with the image there, the repository is not needed")
			frames := rec.lifecycle()
			end := frames[len(frames)-1]
			require.Equal(t, DeployStatusHealthy, end.Status)
			assert.Equal(t, sha, end.Commit, "the next rollback tells versions apart by their commit")
		})
	}
}

// TestBuild_ARollbackNeedsNoGitHostWhileItsImageIsThere: the server says why there is nothing to clone with, which only
// matters once the image is gone.
func TestBuild_ARollbackNeedsNoGitHostWhileItsImageIsThere(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		has    []heldImage
		status string
		says   string
	}{
		"still there": {has: []heldImage{built("5")}, status: DeployStatusHealthy},
		"gone":        {status: DeployStatusFailed, says: "gone from this machine, and its commit can't be built again now: GitHub gave no clone token"},
	} {
		t.Run(name, func(t *testing.T) {
			h := &imageHost{images: tc.has, fakeCmd: fakeCmd{headOut: sha}}
			req := oldImagesRequest(t, "9", "8")
			req.Ref, req.ReuseImage, req.NoClone = sha, oldTag("5"), "GitHub gave no clone token"
			rec := &frameRecorder{}
			newTestExecutor(h.run).Build(t.Context(), req, rec.send)

			frames := rec.lifecycle()
			end := frames[len(frames)-1]
			assert.Equal(t, tc.status, end.Status)
			assert.Contains(t, end.Error, tc.says)
			assert.Empty(t, h.argsFor("git"))
		})
	}
}

// TestHandler_buildFrame_ARollbackGoesOutWithoutACloneToken: a git host that is down, or was disconnected, holds up no
// rollback whose image may still be there. A runner that would not look for it is sent nothing, as any other build.
func TestHandler_buildFrame_ARollbackGoesOutWithoutACloneToken(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		says string
	}{
		"the host is down":         {errors.New("dial tcp: refused"), "GitHub gave no clone token"},
		"the host is disconnected": {fmt.Errorf("%w: git.example.com is not connected to this workspace", apperrs.ErrInvalid), "git.example.com is not connected to this workspace"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHandler(newFakeBus(), newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens = fakeGitTokens{err: tc.err} })
			req := DeployRequestedEvent{ID: "b1", Kind: RequestBuild, Repo: "acme/shop", Ref: strings.Repeat("a", 40), ReuseImage: oldTag("5")}
			frame, err := h.buildFrame(t.Context(), req, nil, "v0.3.200-beta")
			require.NoError(t, err)
			assert.Contains(t, frame.NoClone, tc.says)
			assert.Empty(t, frame.GitToken)

			_, err = h.buildFrame(t.Context(), req, nil, lastWithout0125)
			require.Error(t, err, "an older runner would clone without a token")
			req.ReuseImage = ""
			_, err = h.buildFrame(t.Context(), req, nil, "v0.3.200-beta")
			require.Error(t, err, "a build that goes back to nothing waits for its token")
		})
	}
}
