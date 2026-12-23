package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
)

// wireCases gives plays their cases, ending first the runs a restart left with nobody following them.
func wireCases(ctx context.Context, svc *coreServices, store *storage.Store, logger *slog.Logger) {
	svc.playsRunner.SetCases(store.PlayCases, playsCaseAgent{svc: svc.pairingSvc})
	svc.computers.cases.Store(svc.playsRunner)
	if err := svc.playsRunner.EndCaseRunsAfterRestart(ctx); err != nil {
		logger.Error("plays: end the case runs a restart left going", "error", err)
	}
}

// playsCaseAgent runs a play's cases on their person's paired computers (ADR 0410).
type playsCaseAgent struct{ svc *pairing.Service }

func caseTurn(t plays.CaseTurn) pairing.CaseTurn {
	return pairing.CaseTurn{UserID: t.PersonID, ProjectID: t.ProjectID, From: t.From, Title: t.Title, Prompt: t.Prompt, Target: pairing.ResolvedTarget{
		Computer: pairing.Computer{ID: t.Choice.ComputerID}, HarnessProjectID: t.Choice.HarnessProjectID, Worktree: true,
		Provider: t.Choice.Provider, Model: t.Choice.Model, ModelOptions: t.Choice.ModelOptions,
	}}
}

func (a playsCaseAgent) Ready(ctx context.Context, t plays.CaseTurn, base string) (string, error) {
	return a.svc.CaseReady(ctx, caseTurn(t), base)
}

func (a playsCaseAgent) Run(ctx context.Context, t plays.CaseTurn, opening func(sessionID, turnID string) error) (string, error) {
	folder, err := a.svc.RunCase(ctx, caseTurn(t), opening)
	return folder, mayGoOn(err)
}

func (a playsCaseAgent) End(ctx context.Context, t plays.CaseAgentTurn) error {
	return mayGoOn(a.svc.EndCase(ctx, t.PersonID, t.ComputerID, t.SessionID, t.TurnID, t.OpenedAt))
}

// mayGoOn says in plays' own terms that an agent could not be seen to end.
func mayGoOn(err error) error {
	if errors.Is(err, pairing.ErrCaseAgentGoing) {
		return errors.Join(plays.ErrCaseAgentGoing, err)
	}
	return err
}

func (a playsCaseAgent) Check(ctx context.Context, t plays.CaseTurn, folder, command string, limit time.Duration) (plays.CaseCheck, error) {
	job, err := a.svc.CheckCase(ctx, caseTurn(t), folder, command, limit)
	if err != nil {
		return plays.CaseCheck{}, err
	}
	return caseCheck(job, limit), nil
}

// caseCheck reads a verdict off an exit code alone: a command that never ran, was not found or was cut off gives none.
func caseCheck(job *shelljob.Job, limit time.Duration) plays.CaseCheck {
	out := plays.CaseCheck{Output: job.Output}
	switch {
	case job.Status == shelljob.TimedOut:
		out.Reason = fmt.Sprintf("the test command did not end within %s", limit)
	case job.ExitCode == nil:
		out.Reason = "the test command did not run: " + job.Error
	case *job.ExitCode == 126 || *job.ExitCode == 127:
		out.Reason = "the test command was not found in the run's checkout"
	default:
		out.ExitCode = *job.ExitCode
	}
	return out
}
