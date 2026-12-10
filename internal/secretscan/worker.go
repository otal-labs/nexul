package secretscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// scanTimeout bounds one push's host call and scan, so a slow host holds the queue for no longer.
const scanTimeout = 30 * time.Second

// HandlePush is the git.push consumer: a push to the default branch of a repository with the scan on is queued for
// Run, or dropped and counted when the queue is full; nothing is read here, so the bus never waits on the git host.
func (s *Service) HandlePush(ctx context.Context, ev eventbus.Event) error {
	var p Push
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicPush, err))
	}
	if p.DefaultBranch == "" || p.Branch != p.DefaultBranch || p.SHA == "" {
		return nil
	}
	sy, err := s.d.Repo.GetSetting(ctx, p.Owner, p.Repo)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && !sy.Enabled) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.Trim(p.Before, "0") == "" {
		return s.d.Repo.Skip(ctx, p.Owner, p.Repo, "a new branch's first push has nothing to compare with")
	}
	select {
	case s.pushes <- p:
		return nil
	default:
		return s.d.Repo.Skip(ctx, p.Owner, p.Repo, fmt.Sprintf("the instance was busy: %d pushes were already waiting", cap(s.pushes)))
	}
}

// Run reads each queued push until ctx ends; it waits on the queue, never polls.
func (s *Service) Run(ctx context.Context, log *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-s.pushes:
			if err := s.Scan(ctx, p); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "secret scan failed", "repo", p.Owner+"/"+p.Repo, "commit", p.SHA, "error", err)
			}
		}
	}
}

// Scan reads what one push added in a single host call and records each secret in it; a host that fails or is slow
// skips the push with its reason, which the repository's row shows.
func (s *Service) Scan(ctx context.Context, p Push) error {
	sy, err := s.d.Repo.GetSetting(ctx, p.Owner, p.Repo)
	// Detached or turned off while the push waited: nothing to read.
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && !sy.Enabled) {
		return nil
	}
	if err != nil {
		return err
	}
	readCtx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	diffs, err := s.d.Diffs.Compare(readCtx, p.Owner, p.Repo, p.Before, p.SHA)
	if err != nil {
		return errors.Join(err, s.d.Repo.Skip(ctx, p.Owner, p.Repo, "the git host did not give the push's changes"))
	}
	got := scanDiffs(diffs)
	if got.unread > 0 {
		if err := s.d.Repo.Skip(ctx, p.Owner, p.Repo, fmt.Sprintf("files left unread: %d, binary, too large, or past the budget of %d files and %d KiB", got.unread, maxFiles, maxTotal>>10)); err != nil {
			return err
		}
	}
	now := s.d.Now().UTC()
	for i := range got.found {
		f := &got.found[i]
		f.ID, f.ProjectID, f.Owner, f.Repo, f.Commit, f.FoundAt = ids.New(), sy.ProjectID, p.Owner, p.Repo, p.SHA, now
	}
	ev := FoundEvent{ProjectID: sy.ProjectID, Owner: p.Owner, Repo: p.Repo, Commit: p.SHA}
	fresh, err := s.d.Repo.Record(ctx, sy, p.SHA, now, got.found, func(fresh []Finding) eventbus.OutboxEvent {
		ev.Found, ev.Held = len(fresh), heldCount(fresh)
		return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFound, Payload: ev}
	})
	if err != nil || heldCount(fresh) == 0 || s.d.Desk == nil {
		return err
	}
	// Reading the push again finds nothing fresh to file for, so a ticket that fails is counted where the row shows it.
	if _, err := s.d.Desk.File(ctx, sy.ProjectID, heldTitle(p), heldBody(p, fresh)); err != nil {
		return errors.Join(err, s.d.Repo.Skip(ctx, p.Owner, p.Repo, "a ticket for a secret this instance holds could not be filed; its findings are listed"))
	}
	return nil
}

func heldCount(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if f.Held {
			n++
		}
	}
	return n
}

// heldTitle and heldBody name the repository, commit and kind, never a file or a line: the ticket reaches every reader
// of the project, and only those who may see findings see where.
func heldTitle(p Push) string {
	return fmt.Sprintf("Rotate a secret pushed to %s/%s", p.Owner, p.Repo)
}

func heldBody(p Push, fresh []Finding) string {
	short := p.SHA
	if len(short) > 12 {
		short = short[:12]
	}
	return fmt.Sprintf("A push to %s/%s's %s branch (commit %s) added %d value(s) this instance holds: a connector credential, "+
		"a token it made, or a secret in a stack's environment. Change each where Nexul keeps it; removing the line leaves it in git history.\n\n"+
		"The repository's findings, under it in this project's settings, name the file and line to whoever may see secret findings; dismiss each once it is rotated.",
		p.Owner, p.Repo, p.Branch, short, heldCount(fresh))
}
