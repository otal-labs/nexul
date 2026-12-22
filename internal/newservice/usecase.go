package newservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// runTimeout bounds a run once it has started: it goes on without its caller, so a closed tab leaves no step unrecorded.
	runTimeout = 2 * time.Minute
	// copyTries is how often a new repository is asked for its files, which GitHub copies after it answers.
	copyTries = 20
	// clockSkew is how far GitHub's clock may sit behind ours.
	clockSkew = 2 * time.Minute
	// oursWithin is how long after GitHub was asked a repository can still be what it made of that.
	oursWithin = time.Hour
	// listed is how many runs a person's list holds.
	listed = 20
)

// Gate checks the caller's permissions.
type Gate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// GitHub is GitHub as the caller's own sign-in sees it (ADR 0147).
type GitHub interface {
	// Accounts are the ones the workspace uses, each with whether it lets the App make a repository.
	Accounts(ctx context.Context, workspaceID string) ([]Account, error)
	Source(ctx context.Context, workspaceID, owner, name string) (Source, error)
	// Origin is ErrNotFound for a name nothing holds, or whose holder the caller can't see.
	Origin(ctx context.Context, owner, name string) (Origin, error)
	Create(ctx context.Context, a Answers) error
	// Filled reports whether the repository's files are there yet.
	Filled(ctx context.Context, owner, name string) (bool, error)
}

// Builds is what a run makes in Nexul, each call through the use-case a person's click takes. Each is safe to repeat:
// what an interrupted step made is found, not made again.
type Builds interface {
	Attach(ctx context.Context, projectID, owner, name string) error
	CheckStack(ctx context.Context, projectID string, ask StackAsk) error
	MakeStack(ctx context.Context, projectID string, ask StackAsk) (string, error)
	Deploy(ctx context.Context, stackID string) (string, error)
	CheckHostname(ctx context.Context, ask HostnameAsk) (HostnameAnswer, error)
	AddHostname(ctx context.Context, ask HostnameAsk) error
}

// Deps are the Service's seams; Gate may be nil in tests, which leaves the calls ungated.
type Deps struct {
	Repo   Repo
	GitHub GitHub
	Builds Builds
	Gate   Gate
	// WorkspaceOf is the workspace a project sits in.
	WorkspaceOf func(ctx context.Context, projectID string) (string, error)
	Now         func() time.Time
	// CopyWait is the pause between two looks at a new repository's files; a second by default.
	CopyWait time.Duration
}

// Service starts services from template repositories.
type Service struct {
	d Deps
	// running holds the ids being run, so two presses never make two of anything.
	running sync.Map
}

// New builds the Service.
func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.CopyWait == 0 {
		d.CopyWait = time.Second
	}
	return &Service{d: d}
}

func (s *Service) requireIn(ctx context.Context, projectID string, action permissions.Action) error {
	if s.d.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.d.Gate.RequireProject(ctx, projectID, action)
}

// mayMake takes every right the run's steps take, before any of them, and returns the project's workspace: making a
// repository is projects:create there, as listing repositories to pick from is.
func (s *Service) mayMake(ctx context.Context, projectID string, hostname bool) (string, error) {
	a, _ := identity.ActorFromCtx(ctx)
	if a.Viewer != nil || a.ID == "" {
		return "", errNotThePerson
	}
	if err := refuseMachines(ctx); err != nil {
		return "", err
	}
	for _, action := range []permissions.Action{permissions.ProjectsWrite, permissions.StacksWrite, permissions.DeploysWrite} {
		if err := s.requireIn(ctx, projectID, action); err != nil {
			return "", err
		}
	}
	workspaceID, err := s.d.WorkspaceOf(ctx, projectID)
	if err != nil {
		return "", err
	}
	if s.d.Gate == nil {
		return workspaceID, permissions.Ungated(ctx)
	}
	if err := s.d.Gate.Require(ctx, workspaceID, permissions.ProjectsCreate); err != nil {
		return "", err
	}
	if !hostname {
		return workspaceID, nil
	}
	return workspaceID, s.d.Gate.RequireAnywhere(ctx, permissions.DNSWrite)
}

var errNotThePerson = fmt.Errorf("%w: a new service is made and seen only by its person, with their own GitHub sign-in, or by their agent; an automation, an integration or viewing as someone can't", apperrs.ErrForbidden)

// refuseMachines refuses an automation and an integration, which act under their creator's id without being them.
func refuseMachines(ctx context.Context) error {
	if a, _ := identity.ActorFromCtx(ctx); a.Automation != nil || a.Scopes != nil {
		return errNotThePerson
	}
	return nil
}

// Accounts lists the GitHub accounts the caller can make a repository in for the project.
func (s *Service) Accounts(ctx context.Context, projectID string) ([]Account, error) {
	workspaceID, err := s.mayMake(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	return s.d.GitHub.Accounts(ctx, workspaceID)
}

// Start plans the service again and keeps a run of it with every step waiting; Run makes them.
func (s *Service) Start(ctx context.Context, projectID string, a Answers) (Run, error) {
	p, err := s.Plan(ctx, projectID, a)
	if err != nil {
		return Run{}, err
	}
	if p.Blocked {
		return Run{}, fmt.Errorf("%w: %s", apperrs.ErrConflict, p.why())
	}
	actor, _ := identity.ActorFromCtx(ctx)
	now := s.d.Now().UTC()
	r := Run{ID: ids.New(), ProjectID: projectID, UserID: actor.ID, Answers: p.Answers, CreatedAt: now, UpdatedAt: now}
	for _, step := range p.Steps {
		r.Steps = append(r.Steps, Step{Kind: step.Kind, Status: StatusWaiting})
	}
	return r, s.d.Repo.Create(ctx, r, changed(r, "started"))
}

// Get is the caller's own run; anyone else's is not found.
func (s *Service) Get(ctx context.Context, projectID, id string) (Run, error) {
	if err := refuseMachines(ctx); err != nil {
		return Run{}, err
	}
	r, err := s.d.Repo.Get(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if r.ProjectID != projectID || !identity.IsSelf(ctx, r.UserID) {
		return Run{}, fmt.Errorf("%w: new service %s", apperrs.ErrNotFound, id)
	}
	if err := s.requireIn(ctx, projectID, permissions.StacksRead); err != nil {
		return Run{}, err
	}
	return s.settled(r), nil
}

// List is the caller's own unfinished runs in the project, newest first. A finished one goes when its person starts another.
func (s *Service) List(ctx context.Context, projectID string) ([]Run, error) {
	if err := refuseMachines(ctx); err != nil {
		return nil, err
	}
	if err := s.requireIn(ctx, projectID, permissions.StacksRead); err != nil {
		return nil, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	if !identity.IsSelf(ctx, actor.ID) {
		return []Run{}, nil
	}
	runs, err := s.d.Repo.ListUnfinished(ctx, projectID, actor.ID, listed)
	for i := range runs {
		runs[i] = s.settled(runs[i])
	}
	return runs, err
}

// settled shows a step a restart cut short as failed, since nothing is running it any more.
func (s *Service) settled(r Run) Run {
	if _, live := s.running.Load(r.ID); live {
		return r
	}
	for i := range r.Steps {
		if r.Steps[i].Status == StatusRunning {
			r.Steps[i].Status, r.Steps[i].Error = StatusFailed, "it was interrupted; carry on to finish it"
		}
	}
	return r
}

// Dismiss forgets the run. Whatever it made stays: nothing here deletes a repository, a stack or a hostname.
func (s *Service) Dismiss(ctx context.Context, projectID, id string) error {
	r, err := s.Get(ctx, projectID, id)
	if err != nil {
		return err
	}
	if _, busy := s.running.Load(id); busy {
		return errRunning
	}
	return s.d.Repo.Delete(ctx, id, changed(r, "dismissed"))
}

var errRunning = fmt.Errorf("%w: it is running now", apperrs.ErrConflict)

// Run makes every step that is not done, in order, and stops at the first that fails, with the reason on the step.
func (s *Service) Run(ctx context.Context, projectID, id string) (Run, error) {
	if _, busy := s.running.LoadOrStore(id, struct{}{}); busy {
		return Run{}, errRunning
	}
	defer s.running.Delete(id)
	r, err := s.Get(ctx, projectID, id)
	if err != nil {
		return Run{}, err
	}
	if _, err := s.mayMake(ctx, projectID, r.Answers.Hostname != ""); err != nil {
		return Run{}, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout)
	defer cancel()
	for i := range r.Steps {
		step := &r.Steps[i]
		if step.Status == StatusDone {
			continue
		}
		step.Status, step.Error = StatusRunning, ""
		if err := s.save(ctx, &r, "moved"); err != nil {
			return Run{}, err
		}
		if err := s.make(ctx, &r, step); err != nil {
			step.Status, step.Error = StatusFailed, reason(ctx, id, step.Kind, err)
			// The step's own time may be what ran out, and its reason has to be kept all the same.
			keep, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer done()
			return r, s.save(keep, &r, "failed")
		}
		step.Status = StatusDone
	}
	return r, s.save(ctx, &r, "finished")
}

func (s *Service) save(ctx context.Context, r *Run, action string) error {
	r.UpdatedAt = s.d.Now().UTC()
	return s.d.Repo.Save(ctx, *r, changed(*r, action))
}

// reason is what the person reads on a failed step; a failure of ours is logged and says only that.
func reason(ctx context.Context, id, step string, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "it took too long; carry on to try again"
	}
	status, _, message := httpx.Answer(err)
	if status != http.StatusInternalServerError {
		return message
	}
	slog.Default().ErrorContext(ctx, "start a new service", "id", id, "step", step, "error", err)
	return "it failed on the server"
}

func (s *Service) make(ctx context.Context, r *Run, step *Step) error {
	a := r.Answers
	switch step.Kind {
	case StepRepository:
		return s.makeRepository(ctx, r, step)
	case StepAttach:
		if err := s.attach(ctx, r); err != nil {
			return err
		}
		step.Ref = a.repo()
		return nil
	case StepStack:
		src, c, err := s.source(ctx, r.ProjectID, a, a.Owner, a.Name)
		if err != nil {
			return err
		}
		step.Ref, err = s.d.Builds.MakeStack(ctx, r.ProjectID, stackAsk(a, src, c))
		return err
	case StepDeploy:
		id, err := s.d.Builds.Deploy(ctx, r.ref(StepStack))
		step.Ref = id
		return err
	case StepHostname:
		err := s.d.Builds.AddHostname(ctx, HostnameAsk{StackID: r.ref(StepStack), Hostname: a.Hostname, Service: a.Service, Port: a.Port})
		if err != nil {
			return err
		}
		step.Ref = a.Hostname
		return nil
	}
	return fmt.Errorf("unknown step %q", step.Kind)
}

// makeRepository asks GitHub for the repository once. A name that is taken is refused, except by the repository an
// earlier try made whose answer never came back: from the same template, since that try.
func (s *Service) makeRepository(ctx context.Context, r *Run, step *Step) error {
	a := r.Answers
	if step.Ref == "" {
		if err := s.askForRepository(ctx, r); err != nil {
			return err
		}
		step.Ref, r.AskedAt = a.repo(), time.Time{}
		if err := s.save(ctx, r, "moved"); err != nil {
			return err
		}
	}
	for range copyTries {
		filled, err := s.d.GitHub.Filled(ctx, a.Owner, a.Name)
		if err != nil || filled {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.d.CopyWait):
		}
	}
	return fmt.Errorf("%w: %s is made and GitHub is still copying the files into it; carry on in a minute", apperrs.ErrConflict, a.repo())
}

func (s *Service) askForRepository(ctx context.Context, r *Run) error {
	a := r.Answers
	workspaceID, err := s.d.WorkspaceOf(ctx, r.ProjectID)
	if err != nil {
		return err
	}
	if _, why, err := s.account(ctx, workspaceID, a.Owner); err != nil || why != "" {
		return orRefused(err, why)
	}
	held, err := s.holder(ctx, a)
	if err != nil {
		return err
	}
	if held == nil {
		return s.askGitHub(ctx, r)
	}
	if !r.AskedAt.IsZero() && strings.EqualFold(held.From, a.Template) &&
		!held.CreatedAt.Before(r.AskedAt.Add(-clockSkew)) && !held.CreatedAt.After(r.AskedAt.Add(oursWithin)) {
		return nil
	}
	return errTaken(a)
}

// askGitHub stores when it asks before it does, so an answer that is lost still tells our repository from another's.
func (s *Service) askGitHub(ctx context.Context, r *Run) error {
	// The first time stays while it has no clear answer: a repository made then would look older than a later one. Once
	// GitHub has shown none for as long as one could still be ours, the next try is the first.
	first := r.AskedAt.IsZero() || s.d.Now().Sub(r.AskedAt) > oursWithin
	if first {
		r.AskedAt = s.d.Now().UTC()
	}
	if err := s.save(ctx, r, "moved"); err != nil {
		return err
	}
	err := s.d.GitHub.Create(ctx, r.Answers)
	if !first && errors.Is(err, apperrs.ErrConflict) {
		return fmt.Errorf("%w. An earlier try may have made it, and GitHub isn't showing it yet; carry on in a minute", err)
	}
	// A clear no to the first try says the repository is not there. A no to a later one says nothing of the first.
	if first && err != nil && !errors.Is(err, apperrs.ErrRetryable) && ctx.Err() == nil {
		r.AskedAt = time.Time{}
	}
	return err
}

// orRefused is err, or else a refusal for why.
func orRefused(err error, why string) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", apperrs.ErrConflict, why)
}

// holder is the repository already at the name, nil when it is free. GitHub answers a renamed repository's old name with
// the renamed one, which leaves the old name free.
func (s *Service) holder(ctx context.Context, a Answers) (*Origin, error) {
	o, err := s.d.GitHub.Origin(ctx, a.Owner, a.Name)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(o.FullName, a.repo()) {
		return nil, nil
	}
	return &o, nil
}

func errTaken(a Answers) error {
	return fmt.Errorf("%w: %s is on GitHub already. Pick another name, or add that repository as a service the usual way", apperrs.ErrConflict, a.repo())
}

// attach links the new repository to the project. One the App can't open yet is an account that picks its repositories.
func (s *Service) attach(ctx context.Context, r *Run) error {
	a := r.Answers
	err := s.d.Builds.Attach(ctx, r.ProjectID, a.Owner, a.Name)
	if !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	workspaceID, wsErr := s.d.WorkspaceOf(ctx, r.ProjectID)
	if wsErr != nil {
		return err
	}
	accounts, listErr := s.d.GitHub.Accounts(ctx, workspaceID)
	at := slices.IndexFunc(accounts, func(acc Account) bool { return strings.EqualFold(acc.Login, a.Owner) })
	if listErr != nil || at < 0 || accounts[at].ManageURL == "" {
		return err
	}
	return fmt.Errorf("%w: %s is made, but the GitHub App can't open it: %s picks which repositories the App sees. Add it at %s, then carry on",
		apperrs.ErrConflict, a.repo(), a.Owner, accounts[at].ManageURL)
}

func changed(r Run, action string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{
		ID: r.ID, ProjectID: r.ProjectID, UserID: r.UserID, Action: action, Done: r.done(), Steps: len(r.Steps),
	}}
}
