package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// folderLock is held on a build's folder while something is built in it: runners on one machine share those folders.
const folderLock = "lock"

// lookForBuild is how long a starting runner tries for the lock of a folder before it takes it for one in use.
const lookForBuild = 200 * time.Millisecond

// unfinishedBuilds notes each build of images that go to another machine, by its deploy's id, for as long as something of it
// is on this one: a file per build. One that is there when the runner starts is of a build it was killed in.
type unfinishedBuilds struct {
	dir string
	log *slog.Logger
}

// buildNote is where a build writes the stack's variables; one that writes none, or only loads the images, has no folder.
type buildNote struct {
	Folder string `json:"folder,omitempty"`
	Env    string `json:"env,omitempty"`
}

func (u unfinishedBuilds) path(deployID string) string { return filepath.Join(u.dir, deployID) }

func (u unfinishedBuilds) begin(deployID string, note buildNote) {
	if u.dir == "" || !slugPattern.MatchString(deployID) {
		return
	}
	raw, err := json.Marshal(note)
	if err == nil {
		err = os.MkdirAll(u.dir, 0o700)
	}
	if err == nil {
		err = os.WriteFile(u.path(deployID), raw, 0o600)
	}
	if err != nil {
		u.log.Warn("build not noted; nothing cleans up after it if the runner is killed", "deploy_id", deployID, "error", err)
	}
}

func (u unfinishedBuilds) end(deployID string) {
	if u.dir == "" || !slugPattern.MatchString(deployID) {
		return
	}
	if err := os.Remove(u.path(deployID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		u.log.Warn("note of a finished build not removed", "deploy_id", deployID, "error", err)
	}
}

// FinishBuilds removes what builds for another machine left here when their runner was killed: the .env with the stack's
// variables, and the images. Call it before the runner takes jobs. What fails is tried again at the next start.
func (e *ShellExecutor) FinishBuilds(ctx context.Context) {
	if e.unfinished.dir == "" {
		return
	}
	notes, err := os.ReadDir(e.unfinished.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		e.log.Warn("no look for what killed builds left", "error", err)
	}
	for _, n := range notes {
		if err := e.finishBuild(ctx, n.Name()); err != nil {
			e.log.Warn("what a killed build left is not all removed", "deploy_id", n.Name(), "error", err)
			continue
		}
		e.log.Info("removed what a build left whose runner was killed", "deploy_id", n.Name())
		e.unfinished.end(n.Name())
	}
}

func (e *ShellExecutor) finishBuild(ctx context.Context, deployID string) error {
	raw, err := os.ReadFile(e.unfinished.path(deployID))
	if err != nil {
		return err
	}
	var note buildNote
	if err := json.Unmarshal(raw, &note); err != nil && len(raw) > 0 {
		e.log.Warn("note of a killed build unreadable; its variables may still be there", "deploy_id", deployID, "error", err)
	}
	return errors.Join(note.removeEnv(ctx), e.removeBuildsImages(ctx, deployID))
}

// removeEnv leaves the file to a build that another runner has under way in the folder: that one wrote it anew, and removes
// it as it ends.
func (n buildNote) removeEnv(ctx context.Context) error {
	if n.Env == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookForBuild)
	defer cancel()
	held, err := osfile.Acquire(ctx, filepath.Join(n.Folder, folderLock), "a starting runner")
	if by := (*osfile.HeldError)(nil); errors.As(err, &by) || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = held.Release() }() //nolint:errcheck // the lock goes with the process at the latest
	if err := os.Remove(n.Env); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove its variables: %w", err)
	}
	return nil
}

// removeBuildsImages takes off the names only the one build gave: each has its deploy's id.
func (e *ShellExecutor) removeBuildsImages(ctx context.Context, deployID string) error {
	ctx, cancel := cleanupCtx(ctx)
	defer cancel()
	out, err := e.output(ctx, "docker", "image", "ls", "--filter", "reference="+buildPrefix+"*:"+deployID, "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil {
		return fmt.Errorf("look for its images: %w", err)
	}
	if out == "" {
		return nil
	}
	if err := e.cmd(ctx, "", discardLog, "docker", append([]string{"rmi", "--"}, strings.Fields(out)...)...); err != nil {
		return fmt.Errorf("remove its images: %w", err)
	}
	return nil
}
