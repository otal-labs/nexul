package stacksync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// hostTimeout bounds one push's read of the file and its comparison.
const hostTimeout = 30 * time.Second

// Gate checks the caller's project permissions.
type Gate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
}

// Repos answers which project a repository is attached to.
type Repos interface {
	ProjectOf(ctx context.Context, owner, repo string) (string, error)
}

// Files reads a file at the head of a repository's default branch.
type Files interface {
	Read(ctx context.Context, owner, repo, path string) ([]byte, error)
}

// Accounts says whether a person may still act at all: a disabled account keeps its roles.
type Accounts interface {
	Active(ctx context.Context, userID string) (bool, error)
}

// Stacks is what the sync reads and changes in deploy and dns, each call as the context's person (ADR 0017).
type Stacks interface {
	// List is the project's base stacks the caller reads, by name.
	List(ctx context.Context, projectID string) ([]Stack, error)
	// Check answers what Save would refuse the edit for, and writes nothing.
	Check(ctx context.Context, projectID string, e Edit) error
	Save(ctx context.Context, projectID string, e Edit) error
	// CheckHostnames answers each ask, in order, for the caller; it writes nothing.
	CheckHostnames(ctx context.Context, asks []HostnameAsk) ([]HostnameAnswer, error)
	// AddHostname refuses when adding it would start anything but starts, which is what the plan said.
	AddHostname(ctx context.Context, ask HostnameAsk, starts string) error
}

// Deps are the Service's seams; Gate may be nil in tests, which leaves the calls ungated.
type Deps struct {
	Repo     Repo
	Repos    Repos
	Files    Files
	Accounts Accounts
	Stacks   Stacks
	Gate     Gate
	// Slug is how deploy turns a stack's name into the one it takes on a machine.
	Slug func(name string) string
	Now  func() time.Time
}

// Service compares each project's stacks with its file, and applies the file when someone asks.
type Service struct {
	d Deps
	// applying lets one apply or comparison through at a time, so neither reads or records stacks another is changing.
	applying sync.Mutex
}

// New builds the Service.
func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

func (s *Service) require(ctx context.Context, projectID string, action permissions.Action) error {
	if s.d.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.d.Gate.RequireProject(ctx, projectID, action)
}

// Get is the project's sync, nil when it has none.
func (s *Service) Get(ctx context.Context, projectID string) (*Sync, error) {
	if err := s.require(ctx, projectID, permissions.StacksRead); err != nil {
		return nil, err
	}
	sy, err := s.d.Repo.Get(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	return &sy, err
}

// Save picks the file and switches its comparison on or off. A push then compares as the person who saved it, so it
// takes their own device.
func (s *Service) Save(own identity.OwnDevice, projectID, owner, repo, path string, enabled bool) (*Sync, error) {
	ctx := own.Context()
	if err := s.require(ctx, projectID, permissions.StacksWrite); err != nil {
		return nil, err
	}
	path, err := cleanPath(path)
	if err != nil {
		return nil, err
	}
	sy := Sync{ProjectID: projectID, Owner: strings.TrimSpace(owner), Repo: strings.TrimSpace(repo), Path: path, Enabled: enabled, UpdatedAt: s.d.Now().UTC()}
	a, _ := identity.ActorFromCtx(ctx)
	sy.EnabledBy = a.ID
	if err := s.attached(ctx, sy); err != nil {
		return nil, err
	}
	if err := s.d.Repo.Put(ctx, sy, changed(ctx, projectID, "saved", 0, 0)); err != nil {
		return nil, err
	}
	return s.Get(ctx, projectID)
}

// attached holds the sync to a repository of its own project, at each use: one detached since may be another's.
func (s *Service) attached(ctx context.Context, sy Sync) error {
	projectID, err := s.d.Repos.ProjectOf(ctx, sy.Owner, sy.Repo)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && projectID != sy.ProjectID) {
		return fmt.Errorf("%w: %s/%s is not a repository of this project", apperrs.ErrInvalid, sy.Owner, sy.Repo)
	}
	return err
}

// Remove forgets the file; every stack stays as it is.
func (s *Service) Remove(own identity.OwnDevice, projectID string) error {
	ctx := own.Context()
	if err := s.require(ctx, projectID, permissions.StacksWrite); err != nil {
		return err
	}
	return s.d.Repo.Delete(ctx, projectID, changed(ctx, projectID, "removed", 0, 0))
}

// Export writes the project's stacks as a file, with the names of their variables and no value.
func (s *Service) Export(ctx context.Context, projectID string) (string, error) {
	if err := s.require(ctx, projectID, permissions.StacksRead); err != nil {
		return "", err
	}
	stacks, err := s.d.Stacks.List(ctx, projectID)
	if err != nil {
		return "", err
	}
	return exportFile(stacks)
}

// Plan is what applying the file would do now, as the caller.
func (s *Service) Plan(ctx context.Context, projectID string) (Plan, error) {
	sy, err := s.enabled(ctx, projectID)
	if err != nil {
		return Plan{}, err
	}
	return s.plan(ctx, sy)
}

// enabled is the project's sync for someone who may change its stacks, refused while it is off.
func (s *Service) enabled(ctx context.Context, projectID string) (Sync, error) {
	if err := s.require(ctx, projectID, permissions.StacksWrite); err != nil {
		return Sync{}, err
	}
	sy, err := s.d.Repo.Get(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && !sy.Enabled) {
		return Sync{}, fmt.Errorf("%w: this project's stacks are not compared with a file: a person switches that on in the web app, in the project's settings under Services", apperrs.ErrInvalid)
	}
	return sy, err
}

func (s *Service) plan(ctx context.Context, sy Sync) (Plan, error) {
	if err := s.attached(ctx, sy); err != nil {
		return Plan{}, err
	}
	text, err := s.d.Files.Read(ctx, sy.Owner, sy.Repo, sy.Path)
	if errors.Is(err, apperrs.ErrNotFound) {
		return Plan{}, fmt.Errorf("%w: %s is not on the default branch of %s/%s", apperrs.ErrNotFound, sy.Path, sy.Owner, sy.Repo)
	}
	if err != nil {
		return Plan{}, err
	}
	return s.makePlan(ctx, sy, text)
}

// Apply does what the plan called digest listed, in order, each step as the caller, and stops at the first that fails.
// Anything that moved since that plan refuses it, so nothing is written that nobody saw.
func (s *Service) Apply(ctx context.Context, projectID, digest string) (Applied, error) {
	s.applying.Lock()
	defer s.applying.Unlock()
	// Read before the file, so the result counts for what was asked by then and a push that lands meanwhile is compared.
	sy, err := s.enabled(ctx, projectID)
	if err != nil {
		return Applied{}, err
	}
	p, err := s.plan(ctx, sy)
	if err != nil {
		return Applied{}, err
	}
	if digest == "" || p.Digest != digest {
		return Applied{}, fmt.Errorf("%w: the file or the stacks changed since that plan; read the plan again", apperrs.ErrConflict)
	}
	if p.Blocked {
		return Applied{}, fmt.Errorf("%w: the plan has a change that can't be made, so nothing was applied", apperrs.ErrConflict)
	}
	out := Applied{Done: []Change{}}
	for _, c := range p.Changes {
		if err := s.applyOne(ctx, projectID, c); err != nil {
			why, ok := refusal(err)
			if !ok {
				why = "it failed on the server"
				slog.Default().ErrorContext(ctx, "apply stacks file", "project_id", projectID, "kind", c.Kind, "error", err)
			}
			out.Error = fmt.Sprintf("stopped at %s: %s", c.Stack, why)
			break
		}
		out.Done = append(out.Done, c)
	}
	// What was done is recorded even when the caller has gone.
	ctx = context.WithoutCancel(ctx)
	left, action := len(p.Changes)-len(out.Done), "applied"
	if out.Error != "" {
		action = "failed"
	}
	return out, s.d.Repo.Compared(ctx, sy, s.d.Now().UTC(), left, "", changed(ctx, projectID, action, left, len(out.Done)))
}

func (s *Service) applyOne(ctx context.Context, projectID string, c Change) error {
	if c.Kind == KindHostname {
		return s.d.Stacks.AddHostname(ctx, c.ask, c.Starts)
	}
	return s.d.Stacks.Save(ctx, projectID, c.edit)
}

// push is the part of a git.push event the sync reads.
type push struct {
	Owner         string `json:"owner"`
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	SHA           string `json:"sha"`
	DefaultBranch string `json:"default_branch"`
}

// HandlePush notes a push to the default branch for Run. A fork's push names the fork, and any other branch is a
// proposal, so neither is read.
func (s *Service) HandlePush(ctx context.Context, ev eventbus.Event) error {
	var p push
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicPush, err))
	}
	if p.DefaultBranch == "" || p.Branch != p.DefaultBranch || p.SHA == "" {
		return nil
	}
	return s.d.Repo.Pushed(ctx, p.Owner, p.Repo, p.SHA)
}

// Run compares each sync a push or a save asked for, after every commit that wake names.
func (s *Service) Run(ctx context.Context, wake func() <-chan struct{}, log *slog.Logger) {
	for {
		committed := wake()
		if err := s.CompareWaiting(ctx); err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, "compare stacks with their files", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-committed:
		}
	}
}

// CompareWaiting compares every waiting sync once; one that fails keeps its reason on its row and waits for the next push.
func (s *Service) CompareWaiting(ctx context.Context) error {
	waiting, err := s.d.Repo.Waiting(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, sy := range waiting {
		errs = append(errs, s.compare(ctx, sy))
	}
	return errors.Join(errs...)
}

// compare reads as the person who switched the sync on, with what they may do now, and applies nothing.
func (s *Service) compare(ctx context.Context, sy Sync) error {
	s.applying.Lock()
	defer s.applying.Unlock()
	read, cancel := context.WithTimeout(identity.WithActor(ctx, identity.Actor{ID: sy.EnabledBy}), hostTimeout)
	defer cancel()
	may, err := s.mayStill(read, sy)
	if err != nil {
		return err
	}
	if !may {
		return s.d.Repo.Stop(ctx, sy, "Switched off: the person who switched it on may no longer change this project's stacks. Someone who may can switch it on again.",
			changed(ctx, sy.ProjectID, "stopped", 0, 0))
	}
	p, err := s.plan(read, sy)
	if err == nil {
		return s.d.Repo.Compared(ctx, sy, s.d.Now().UTC(), len(p.Changes), "", changed(ctx, sy.ProjectID, "compared", len(p.Changes), 0))
	}
	why, ok := refusal(err)
	if !ok {
		why = "The file could not be read from the git host. The next push tries again."
		slog.Default().WarnContext(ctx, "read stacks file", "project_id", sy.ProjectID, "error", err)
	}
	return s.d.Repo.Compared(ctx, sy, s.d.Now().UTC(), 0, why, changed(ctx, sy.ProjectID, "failed", 0, 0))
}

func (s *Service) mayStill(ctx context.Context, sy Sync) (bool, error) {
	active, err := s.d.Accounts.Active(ctx, sy.EnabledBy)
	if err != nil || !active {
		return false, err
	}
	err = s.require(ctx, sy.ProjectID, permissions.StacksWrite)
	if permissions.Refused(err) {
		return false, nil
	}
	return err == nil, err
}

func changed(ctx context.Context, projectID, action string, differences, applied int) eventbus.OutboxEvent {
	a, _ := identity.ActorFromCtx(ctx)
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{
		ProjectID: projectID, Action: action, Differences: differences, Applied: applied, ActorID: a.ID,
	}}
}
