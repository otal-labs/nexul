package secretscan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// Gate checks the caller's project permissions.
type Gate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
}

// Repos answers which project a repository is attached to.
type Repos interface {
	ProjectOf(ctx context.Context, owner, repo string) (string, error)
}

// Diffs reads what a push changed through the git host, as the workspace's connection (ADR 0017).
type Diffs interface {
	Compare(ctx context.Context, owner, repo, base, head string) ([]FileDiff, error)
}

// Desk files the one quiet ticket a push with a held value gets; no auto play starts on it.
type Desk interface {
	File(ctx context.Context, projectID, title, body string) (string, error)
}

// Deps are the Service's seams; Gate may be nil in tests, which leaves the calls ungated.
type Deps struct {
	Repo  Repo
	Repos Repos
	Diffs Diffs
	Desk  Desk
	Gate  Gate
	Now   func() time.Time
	// Queue is how many pushes may wait while one is read; past it a push is dropped and counted. Zero is 16.
	Queue int
}

// Service records the secrets pushes add.
type Service struct {
	d      Deps
	pushes chan Push
}

// New builds the Service; Run reads what HandlePush queues.
func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Queue == 0 {
		d.Queue = 16
	}
	return &Service{d: d, pushes: make(chan Push, d.Queue)}
}

func (s *Service) require(ctx context.Context, projectID string, action permissions.Action) error {
	if s.d.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.d.Gate.RequireProject(ctx, projectID, action)
}

// Settings lists a project's scans, one per repository the scan was ever turned on for, with each one's open
// findings counted for a reader who may see them.
func (s *Service) Settings(ctx context.Context, projectID string) ([]Setting, error) {
	if err := s.require(ctx, projectID, permissions.RepositoriesRead); err != nil {
		return nil, err
	}
	all, err := s.d.Repo.ListSettings(ctx, projectID)
	if err != nil || s.require(ctx, projectID, permissions.RepositoriesFindings) != nil {
		return all, err
	}
	open, err := s.d.Repo.OpenCounts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for i := range all {
		n := open[all[i].Owner+"/"+all[i].Repo]
		all[i].Open = &n
	}
	return all, nil
}

// Set turns one of the project's repositories' scan on or off; only an Owner holds the right until a role is given it.
func (s *Service) Set(ctx context.Context, projectID, owner, repo string, enabled bool) (Setting, error) {
	if err := s.require(ctx, projectID, permissions.RepositoriesScan); err != nil {
		return Setting{}, err
	}
	owner, repo = strings.TrimSpace(owner), strings.TrimSpace(repo)
	attachedTo, err := s.d.Repos.ProjectOf(ctx, owner, repo)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && attachedTo != projectID) {
		return Setting{}, fmt.Errorf("%w: %s/%s is not a repository of this project; project_get lists them", apperrs.ErrInvalid, owner, repo)
	}
	if err != nil {
		return Setting{}, err
	}
	if _, host := repohost.Split(owner); host != "" {
		return Setting{}, fmt.Errorf("%w: pushes are scanned on GitHub only, and this repository is on %s", apperrs.ErrInvalid, host)
	}
	current, err := s.d.Repo.GetSetting(ctx, owner, repo)
	if errors.Is(err, apperrs.ErrNotFound) {
		current, err = Setting{Owner: owner, Repo: repo}, nil
	}
	if err != nil {
		return Setting{}, err
	}
	current.ProjectID, current.Enabled = projectID, enabled
	if err := s.d.Repo.PutSetting(ctx, current, actorID(ctx), s.d.Now().UTC(), changed(projectID, owner, repo)); err != nil {
		return Setting{}, err
	}
	return current, nil
}

// Findings pages one repository's findings, newest first; dismissed ones too when asked.
func (s *Service) Findings(ctx context.Context, projectID, owner, repo string, dismissed bool, w paging.Window) ([]Finding, int, error) {
	if err := s.require(ctx, projectID, permissions.RepositoriesFindings); err != nil {
		return nil, 0, err
	}
	items, total, err := s.d.Repo.Findings(ctx, projectID, owner, repo, dismissed, w.Clamped())
	for i := range items {
		items[i].Advice = advice(items[i].Kind)
	}
	return items, total, err
}

// Dismiss sets a finding aside with why; a later push never brings it back, since it is kept per commit and line.
func (s *Service) Dismiss(ctx context.Context, projectID, id, reason string) (Finding, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return Finding{}, fmt.Errorf("%w: a dismissal needs a reason of 1 to 500 characters, such as a test fixture or already rotated", apperrs.ErrInvalid)
	}
	return s.setDismissal(ctx, projectID, id, &Dismissal{ByID: actorID(ctx), Reason: reason, At: s.d.Now().UTC()})
}

// Restore puts a dismissed finding back in the open list.
func (s *Service) Restore(ctx context.Context, projectID, id string) (Finding, error) {
	return s.setDismissal(ctx, projectID, id, nil)
}

func (s *Service) setDismissal(ctx context.Context, projectID, id string, d *Dismissal) (Finding, error) {
	if err := s.require(ctx, projectID, permissions.RepositoriesFindings); err != nil {
		return Finding{}, err
	}
	f, err := s.d.Repo.GetFinding(ctx, id)
	if err == nil && f.ProjectID != projectID {
		err = fmt.Errorf("finding %s: %w", id, apperrs.ErrNotFound)
	}
	if err != nil {
		return Finding{}, err
	}
	if err := s.d.Repo.SetDismissal(ctx, id, d, changed(projectID, f.Owner, f.Repo)); err != nil {
		return Finding{}, err
	}
	f, err = s.d.Repo.GetFinding(ctx, id)
	f.Advice = advice(f.Kind)
	return f, err
}

func changed(projectID, owner, repo string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{ProjectID: projectID, Owner: owner, Repo: repo}}
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
