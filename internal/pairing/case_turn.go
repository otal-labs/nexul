package pairing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// caseArrives is how long T3 Code may take to make a run's worktree, and with it the thread; one still missing then never comes.
const caseArrives = 10 * time.Minute

// caseReadyLimit bounds the look at a computer before a case's agent starts there.
const caseReadyLimit = 30 * time.Second

// CaseTurn is one agent run of a play's saved case (ADR 0410): Target names one of UserID's own computers.
type CaseTurn struct {
	UserID string
	// ProjectID is the case's project, whose rules hold the run.
	ProjectID string
	Target    ResolvedTarget
	// From is the commit the run's worktree starts from.
	From   string
	Title  string
	Prompt string
}

// ErrCaseAgentGoing is a case's agent that could not be seen to end, so it may still be at work.
var ErrCaseAgentGoing = fmt.Errorf("%w: the agent could not be reached to stop it", apperrs.ErrConflict)

var commitHash = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// caseTarget rechecks the turn's computer, which must be the person's own: they alone agreed to pay for the run.
func (s *Service) caseTarget(ctx context.Context, t CaseTurn) (*ResolvedTarget, error) {
	resolved, err := s.ResolveConfirmedTarget(ctx, t.UserID, t.Target)
	if err != nil {
		return nil, err
	}
	if resolved.Computer.UserID != t.UserID {
		return nil, fmt.Errorf("%w: a case runs only on your own computers", apperrs.ErrForbidden)
	}
	return resolved, nil
}

// projectFolder is where the turn's T3 project lives on its computer.
func (s *Service) projectFolder(ctx context.Context, t CaseTurn) (string, error) {
	projects, err := s.ListProjects(ctx, t.UserID, t.Target.Computer.ID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(projects, func(p harness.Project) bool { return p.ID == t.Target.HarnessProjectID })
	if i < 0 || projects[i].Path == "" {
		return "", fmt.Errorf("%w: the project's folder is not in T3 Code on this computer", apperrs.ErrConflict)
	}
	return projects[i].Path, nil
}

// CaseReady reads the commit a case's runs start from: base, or with "" the one the project's folder is at now, whatever
// branch it is on. Reading it runs git there, which shows that the computer takes commands before an agent spends anything.
func (s *Service) CaseReady(ctx context.Context, t CaseTurn, base string) (string, error) {
	if _, err := s.caseTarget(ctx, t); err != nil {
		return "", err
	}
	folder, err := s.projectFolder(ctx, t)
	if err != nil {
		return "", err
	}
	missing := "the project's folder has no commit to start a run from"
	if base != "" {
		missing = "commit " + base + " is not in the project's folder on this computer; fetch it there"
	}
	job, err := s.runAndWait(ctx, t, folder, `git rev-parse --verify --quiet "`+cmp.Or(base, "HEAD")+`^{commit}"`, caseReadyLimit)
	if err != nil {
		return "", err
	}
	if job.ExitCode == nil {
		return "", fmt.Errorf("%w: git could not run in the project's folder on this computer: %s", apperrs.ErrConflict, job.Error)
	}
	commit := strings.TrimSpace(job.Output)
	if job.Status != shelljob.Succeeded || !commitHash.MatchString(commit) {
		return "", fmt.Errorf("%w: %s", apperrs.ErrConflict, missing)
	}
	return commit, nil
}

func (s *Service) runAndWait(ctx context.Context, t CaseTurn, folder, command string, limit time.Duration) (*shelljob.Job, error) {
	job, err := s.RunCommand(ctx, t.UserID, t.Target.Computer.ID, shelljob.Input{Command: command, Cwd: folder, Timeout: limit})
	if err != nil {
		return nil, err
	}
	s.shellQueue.Wait(ctx, job.ID)
	if ctx.Err() != nil {
		s.shellQueue.Cancel(context.WithoutCancel(ctx), job.ID, "the case's run was stopped")
		return nil, context.Cause(ctx)
	}
	return s.GetShellJob(ctx, t.UserID, job.ID)
}

// RunCase has an agent work through the turn's prompt in a new worktree of t.From, on a token of its own that only reads
// Nexul, and returns the worktree's folder. opening hears the agent's session and turn before the prompt goes out, and an
// error from it calls the agent off. Its own error is ErrCaseAgentGoing unless the agent is known to be over.
func (s *Service) RunCase(ctx context.Context, t CaseTurn, opening func(sessionID, turnID string) error) (string, error) {
	// With no commit to branch from T3 Code works in the project's own folder, over whatever the person has there.
	if t.From == "" {
		return "", fmt.Errorf("%w: a case's run needs a commit to start from", apperrs.ErrInvalid)
	}
	resolved, err := s.caseTarget(ctx, t)
	if err != nil {
		return "", err
	}
	client, err := s.client(resolved.Computer.Kind)
	if err != nil {
		return "", err
	}
	teller, ok := client.(harness.FolderTeller)
	if !ok {
		return "", fmt.Errorf("%w: T3 Code on this computer cannot say where a run worked; update it", apperrs.ErrConflict)
	}
	home, err := s.projectFolder(ctx, t)
	if err != nil {
		return "", err
	}
	ctx, callOff := context.WithCancelCause(ctx)
	defer callOff(nil)
	target := harness.Target{
		Session: resolved.Computer.Session(), ProjectID: resolved.HarnessProjectID, Provider: resolved.Provider, Model: resolved.Model,
		ModelOptions: resolved.ModelOptions, Worktree: true, BaseRef: t.From, TurnID: ids.New(),
	}
	turnID, opened := target.TurnID, time.Time{}
	target.Opening = func(sessionID string) {
		target.SessionID, opened = sessionID, s.now()
		if sessionID == "" {
			return
		}
		if err := opening(sessionID, turnID); err != nil {
			callOff(err)
		}
	}
	held, err := s.HoldRun(ctx, "", t.ProjectID, resolved.Computer, &target, false)
	if err != nil {
		return "", err
	}
	agentDone := true
	defer func() { held.End(ctx, agentDone) }()
	closeRun, err := s.OpenGuestRun(ctx, t.UserID, resolved.Computer, client, &target, mcptool.ToolsetReadOnly)
	if err != nil {
		return "", err
	}
	defer closeRun(context.WithoutCancel(ctx))
	if err := s.followCase(ctx, client, &target, t, held); err != nil {
		if target.SessionID == "" {
			return "", err
		}
		if endErr := s.EndCase(ctx, t.UserID, t.Target.Computer.ID, target.SessionID, turnID, opened); endErr != nil {
			agentDone = false
			err = errors.Join(ErrCaseAgentGoing, endErr, err)
		}
		return "", err
	}
	return caseFolder(ctx, client, teller, target, home)
}

// caseFolder is the worktree a run's agent worked in, whose thread is then put away.
func caseFolder(ctx context.Context, client harness.Client, teller harness.FolderTeller, target harness.Target, home string) (string, error) {
	folder, err := teller.SessionFolder(ctx, target)
	if err != nil {
		return "", fmt.Errorf("ask T3 Code where the run worked: %w", err)
	}
	// Without a worktree the check would run on the person's own checkout, and say nothing of the run.
	if folder == "" || filepath.Clean(folder) == filepath.Clean(home) {
		return "", fmt.Errorf("%w: T3 Code started the run in the project's own folder, not a fresh checkout", apperrs.ErrConflict)
	}
	if err := client.Settle(ctx, target); err != nil {
		logging.FromCtx(ctx).Warn("settle a case's thread", "session", target.SessionID, "error", err)
	}
	return folder, nil
}

// followCase starts the turn and reads it to its end; an error may leave the agent going.
func (s *Service) followCase(ctx context.Context, client harness.Client, target *harness.Target, t CaseTurn, held *HeldRun) error {
	started, err := client.StartTurn(ctx, *target, t.Title, harness.TurnPrompts{Full: t.Prompt, Incremental: t.Prompt})
	if err != nil {
		return errors.Join(context.Cause(ctx), err)
	}
	target.SessionID = started.SessionID
	for {
		select {
		case u, ok := <-started.Updates:
			if !ok {
				return fmt.Errorf("%w: T3 Code closed the run without a result", apperrs.ErrConflict)
			}
			if u.Question != nil || u.Secret != nil {
				return fmt.Errorf("%w: the agent stopped to ask a question, and nobody answers a case's run", apperrs.ErrConflict)
			}
			if u.Activity != nil {
				if _, err := held.Check(ctx, *u.Activity); err != nil {
					return fmt.Errorf("%w: %w", apperrs.ErrConflict, err)
				}
			}
			if u.Terminal == nil {
				continue
			}
			if u.Terminal.State != harness.TurnDone {
				return fmt.Errorf("%w: the agent's turn ended %s: %s", apperrs.ErrConflict, u.Terminal.State, strings.TrimSpace(u.Terminal.LastError))
			}
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// EndCase stops the agent of a case's turn, opened then, whatever became of ctx: nil once it is known to be over, and
// ErrCaseAgentGoing while it may not be. A computer that was removed has nothing left to ask.
func (s *Service) EndCase(ctx context.Context, userID, computerID, sessionID, turnID string, opened time.Time) error {
	ctx = context.WithoutCancel(ctx)
	err := s.takeBackCase(ctx, userID, computerID, sessionID, turnID, opened)
	if errors.Is(err, ErrCaseAgentGoing) {
		// The try took minutes: a thread that was still to come is over by now, and the computer may have been removed.
		err = s.takeBackCase(ctx, userID, computerID, sessionID, turnID, opened)
	}
	return err
}

func (s *Service) takeBackCase(ctx context.Context, userID, computerID, sessionID, turnID string, opened time.Time) error {
	c, err := s.sessionComputer(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	client, err := s.client(c.Kind)
	if err != nil {
		return err
	}
	target := harness.Target{Session: c.Session(), SessionID: sessionID, TurnID: turnID, Worktree: s.now().Sub(opened) < caseArrives}
	ctx, cancel := context.WithTimeout(ctx, harness.TakeBackWithin(target))
	defer cancel()
	if _, err := client.TakeBack(ctx, target); err != nil && !errors.Is(err, harness.ErrSessionGone) {
		logging.FromCtx(ctx).Warn("stop a case's agent", "session", sessionID, "error", err)
		return ErrCaseAgentGoing
	}
	return nil
}

// CheckCase runs command in folder on the turn's computer and returns how it ended.
func (s *Service) CheckCase(ctx context.Context, t CaseTurn, folder, command string, limit time.Duration) (*shelljob.Job, error) {
	return s.runAndWait(ctx, t, folder, command, limit)
}
