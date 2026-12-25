package runner

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// swapNote is a compose service's swap under way, kept in a file by its stack's slug until the swap is over. A run stack's
// containers say whose they are by a label; compose gives none of ours, so only the note tells a swap's second container
// from one a person made or renamed by hand.
type swapNote struct {
	// Name is what the gateway sends to: the old container's name, which the new one takes.
	Name string `json:"name"`
	// Old and New are the containers' ids, and NewName the name the new one starts under.
	Old     string `json:"old"`
	New     string `json:"new"`
	NewName string `json:"new_name"`
}

// noteSwap notes the swap of old for next, and returns what forgets it once it is over.
func (e *ShellExecutor) noteSwap(ctx context.Context, slug, old, next string) (over func()) {
	if e.unfinishedSwaps == "" || !slugPattern.MatchString(slug) {
		return func() {}
	}
	path := filepath.Join(e.unfinishedSwaps, slug)
	out, err := e.output(ctx, "docker", "inspect", "--format", "{{.Id}}", old, next)
	ids := strings.Fields(out)
	if err == nil && len(ids) != 2 {
		err = errors.New("docker named no two containers")
	}
	var raw []byte
	if err == nil {
		raw, err = json.Marshal(swapNote{Name: old, Old: ids[0], New: ids[1], NewName: next})
	}
	if err == nil {
		err = os.MkdirAll(e.unfinishedSwaps, 0o700)
	}
	if err == nil {
		err = os.WriteFile(path, raw, 0o600)
	}
	if err != nil {
		e.log.Warn("swap not noted; if the runner is killed, the second container stays until the next deploy", "stack", slug, "error", err)
	}
	return func() { e.forgetSwap(path) }
}

func (e *ShellExecutor) forgetSwap(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		e.log.Warn("note of a finished swap not removed", "path", path, "error", err)
	}
}

// FinishComposeSwaps leaves one container of each compose service whose swap this runner was killed in. Call it before the
// runner takes jobs. One Docker does not answer for is looked at again at the next start.
func (e *ShellExecutor) FinishComposeSwaps(ctx context.Context) {
	if e.unfinishedSwaps == "" {
		return
	}
	notes, err := os.ReadDir(e.unfinishedSwaps)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		e.log.Warn("no look for swaps an earlier runner was killed in", "error", err)
	}
	for _, n := range notes {
		path := filepath.Join(e.unfinishedSwaps, n.Name())
		if err := e.finishComposeSwap(ctx, n.Name(), path); err != nil {
			e.log.Warn("half done swap not finished", "stack", n.Name(), "error", err)
			continue
		}
		e.forgetSwap(path)
	}
}

// finishComposeSwap goes on from where the containers are. Where one is gone or has a name the swap did not give it, somebody
// has been at them since, and both stay.
func (e *ShellExecutor) finishComposeSwap(ctx context.Context, slug, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var note swapNote
	if err := json.Unmarshal(raw, &note); err != nil {
		e.log.Warn("note of a half done swap unreadable; its second container stays until the next deploy", "stack", slug, "error", err)
		return nil
	}
	ctx, cancel := cleanupCtx(ctx)
	defer cancel()
	out, err := e.output(ctx, "docker", "ps", "-a", "--no-trunc", "--format", "{{.ID}} {{.Names}}")
	if err != nil {
		return err
	}
	names := map[string]string{}
	for line := range strings.Lines(out) {
		id, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		names[id] = name
	}
	retired := note.Name + "-old"
	switch [2]string{names[note.Old], names[note.New]} {
	case [2]string{note.Name, note.NewName}:
		if st, err := e.containerHealth(ctx, note.Old); err != nil || st.Status != "running" {
			return err // the new one may be the only version that works
		}
		e.log.Info("removing the new container of a swap an earlier runner was killed in", "stack", slug, "container", note.NewName)
		e.removeContainer(ctx, note.New)
		return nil
	case [2]string{retired, note.NewName}:
		if slices.Contains(slices.Collect(maps.Values(names)), note.Name) {
			return nil
		}
		if err := e.cmd(ctx, "", discardLog, "docker", "rename", note.New, note.Name); err != nil {
			return err
		}
	case [2]string{retired, note.Name}:
	default:
		return nil
	}
	e.log.Info("finishing the swap an earlier runner was killed in", "stack", slug, "container", note.Name)
	e.stopOld(ctx, note.Old, func(line string) { e.log.Info("stop old", "stack", slug, "output", strings.TrimSpace(line)) })
	return nil
}
