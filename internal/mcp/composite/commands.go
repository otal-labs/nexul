package composite

import (
	"context"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// maxCommandTimeout caps a command an agent runs, which it waits for in one tool call.
const maxCommandTimeout = 5 * time.Minute

// ComputerCommands runs commands on paired computers: the pairing use-cases.
type ComputerCommands interface {
	RunCommand(ctx context.Context, userID, computerID string, in shelljob.Input) (*shelljob.Job, error)
	WaitShellJob(ctx context.Context, userID, jobID string) (*shelljob.Job, error)
}

// MachineCommands runs commands on machines' runners: the runner use-cases.
type MachineCommands interface {
	RunCommand(ctx context.Context, runnerID string, in shelljob.Input) (*shelljob.Job, error)
	WaitShellJob(ctx context.Context, jobID string) (*shelljob.Job, error)
}

// StackCommands runs commands inside stacks' containers, recorded with their machines' (ADR 0480): the deploy use-cases.
type StackCommands interface {
	RunCommand(ctx context.Context, stackID, service string, in shelljob.Input) (*shelljob.Job, error)
}

// CommandTools returns command_run, which reaches a computer, a machine's runner (ADR 0209) or a stack's container.
func CommandTools(computers ComputerCommands, machines MachineCommands, stacks StackCommands) []mcptool.Tool {
	return []mcptool.Tool{commandRunTool(computers, machines, stacks)}
}

type commandRunIn struct {
	ComputerID     string `json:"computer_id,omitempty" jsonschema:"From computer_list."`
	RunnerID       string `json:"runner_id,omitempty" jsonschema:"In place of computer_id: a machine's runner, from machine_list."`
	StackID        string `json:"stack_id,omitempty" jsonschema:"In place of computer_id: a stack; runs in service's container."`
	Service        string `json:"service,omitempty" jsonschema:"One of the stack's services."`
	Command        string `json:"command" jsonschema:"The command line, run by bash -c (else sh; sh in a container), or on Windows by pwsh -Command (else Windows PowerShell). It gets no input."`
	Shell          string `json:"shell,omitempty" enum:"bash,sh,pwsh,powershell" jsonschema:"Not in a container: a shell other than the default."`
	Cwd            string `json:"cwd,omitempty" jsonschema:"Not in a container: the folder it starts in, such as ~/code/app, else home."`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Seconds until it is killed, 1 to 300, else 60."`
}

// commandResult is a command as an agent reads it back: how it ended and the end of its output.
type commandResult struct {
	JobID           string `json:"job_id"`
	Status          string `json:"status"`
	ExitCode        *int   `json:"exit_code,omitempty"`
	Error           string `json:"error,omitempty"`
	Output          string `json:"output"`
	OutputTruncated bool   `json:"output_truncated,omitempty"`
}

func commandRunTool(computers ComputerCommands, machines MachineCommands, stacks StackCommands) mcptool.Tool {
	return mcptool.New("command_run", "Run command",
		"Runs one command on one of your computers, or one shared with you by computers:run_commands, through its "+
			"Nexul app as the person it runs as; with runner_id, on a machine's runner, as its user "+
			"(root on Linux); or, with stack_id, in a stack's container. The last two take machines:shell there. It waits "+
			"for the end. Returns status (succeeded, failed, timed_out, cancelled, or refused when the computer or runner "+
			"turned commands off), exit_code, and the last 64 KB of stdout and stderr interleaved. Each is "+
			"recorded with who ran it; computer_list or machine_list with id and commands reads it.",
		mcptool.Hints{},
		func(ctx context.Context, in commandRunIn) (any, error) {
			if err := in.namesOnePlace(); err != nil {
				return nil, err
			}
			timeout := time.Duration(in.TimeoutSeconds) * time.Second
			if timeout > maxCommandTimeout {
				return nil, fmt.Errorf("%w: timeout_seconds is at most %d over MCP", apperrs.ErrInvalid, int(maxCommandTimeout/time.Second))
			}
			cmd := shelljob.Input{Command: in.Command, Shell: in.Shell, Cwd: in.Cwd, Timeout: timeout, Adapter: shelljob.AdapterMCP}
			job, err := runCommand(ctx, computers, machines, stacks, in, cmd)
			if err != nil {
				return nil, err
			}
			job.TailForAgent()
			return commandResult{
				JobID: job.ID, Status: job.Status, ExitCode: job.ExitCode, Error: job.Error, Output: job.Output,
				OutputTruncated: job.OutputTruncated,
			}, nil
		}).With(mcptool.Needs("service", "stack_id"))
}

// namesOnePlace refuses a call that names no place to run, or two, so a command never runs elsewhere than meant.
func (in commandRunIn) namesOnePlace() error {
	named := 0
	for _, id := range []string{in.ComputerID, in.RunnerID, in.StackID} {
		if id != "" {
			named++
		}
	}
	if named != 1 {
		return fmt.Errorf("%w: name one of computer_id, runner_id and stack_id", apperrs.ErrInvalid)
	}
	if (in.StackID == "") != (in.Service == "") {
		return fmt.Errorf("%w: stack_id and service go together: the service whose container it runs in", apperrs.ErrInvalid)
	}
	return nil
}

// runCommand starts the command where in names and waits for it to end.
func runCommand(ctx context.Context, computers ComputerCommands, machines MachineCommands, stacks StackCommands, in commandRunIn, cmd shelljob.Input) (*shelljob.Job, error) {
	if in.ComputerID == "" {
		run := func() (*shelljob.Job, error) { return machines.RunCommand(ctx, in.RunnerID, cmd) }
		if in.StackID != "" {
			run = func() (*shelljob.Job, error) { return stacks.RunCommand(ctx, in.StackID, in.Service, cmd) }
		}
		job, err := run()
		if err != nil {
			return nil, err
		}
		wait, cancel := waitFor(ctx, job)
		defer cancel()
		return machines.WaitShellJob(wait, job.ID)
	}
	a, _ := identity.ActorFromCtx(ctx)
	job, err := computers.RunCommand(ctx, a.ID, in.ComputerID, cmd)
	if err != nil {
		return nil, err
	}
	wait, cancel := waitFor(ctx, job)
	defer cancel()
	return computers.WaitShellJob(wait, a.ID, job.ID)
}

// waitFor bounds the wait for job to its timeout and the grace its runner has to answer.
func waitFor(ctx context.Context, job *shelljob.Job) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, time.Duration(job.TimeoutSeconds)*time.Second+shelljob.AnswerGrace)
}
