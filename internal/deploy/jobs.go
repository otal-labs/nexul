package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/cron"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// JobRunStatus is where a run of a job stands.
type JobRunStatus string

const (
	JobRunning   JobRunStatus = "running"
	JobSucceeded JobRunStatus = "succeeded"
	JobFailed    JobRunStatus = "failed"
)

// The bounds a stack's jobs live in (ADR 0361).
const (
	// MaxStackJobs caps a stack's jobs.
	MaxStackJobs = 20
	// JobRunRetention is how long a run is kept, a deleted job's included.
	JobRunRetention = 30 * 24 * time.Hour
	// jobTimeout is the longest a run may take before it is stopped.
	jobTimeout = shelljob.MaxTimeout
	// jobOutputLines and jobOutputBytes are the most of a run's output kept, its end; jobOutputsKept is how many of a job's
	// newest runs keep theirs, so a job every minute cannot fill the database with a month of logs.
	jobOutputLines = 200
	jobOutputBytes = 32 << 10
	jobOutputsKept = 100
	maxJobCommand  = 4000
)

// ErrJobUnchanged is what a change to a job returns to leave the row as it was.
var ErrJobUnchanged = errors.New("job unchanged")

// StackJob runs a command in a container of its stack on a cron schedule.
type StackJob struct {
	ID        string     `json:"id"`
	StackID   string     `json:"stack_id"`
	Name      string     `json:"name"`
	Cron      string     `json:"cron"`
	Timezone  string     `json:"timezone"`
	Service   string     `json:"service"`
	Command   string     `json:"command"`
	Enabled   bool       `json:"enabled"`
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	// Blocked is why the job does not run though it is on, set only when a stack's jobs are listed.
	Blocked   string    `json:"blocked,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// LastRun is its newest run, set only when a stack's jobs are listed.
	LastRun *JobRun `json:"last_run,omitempty"`
	// WorkspaceArchived is read with the due jobs only: nobody can open an archived workspace to stop its job.
	WorkspaceArchived bool `json:"-"`
}

// JobRun is one run of a job.
type JobRun struct {
	ID      string       `json:"id"`
	StackID string       `json:"stack_id"`
	JobID   string       `json:"job_id"`
	JobName string       `json:"job_name"`
	Service string       `json:"service"`
	Status  JobRunStatus `json:"status"`
	// ExitCode is absent while it runs and when the command never ended by itself; Error then says why.
	ExitCode   *int       `json:"exit_code,omitempty"`
	Error      string     `json:"error,omitempty"`
	DurationMS int64      `json:"duration_ms"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	// Output is the end of what it printed, read one run at a time; OutputWithheld is that the caller may not read it.
	Output         string `json:"output,omitempty"`
	OutputWithheld bool   `json:"output_withheld,omitempty"`
}

// JobInput is a new job, or a change to one: nil fields keep their value.
type JobInput struct {
	Name     *string `json:"name,omitempty" jsonschema:"A label."`
	Cron     *string `json:"cron,omitempty" jsonschema:"Five fields, such as 0 2 * * *."`
	Timezone *string `json:"timezone,omitempty" jsonschema:"IANA; UTC by default."`
	Service  *string `json:"service,omitempty" jsonschema:"From services."`
	Command  *string `json:"command,omitempty" jsonschema:"For sh in its container."`
	Enabled  *bool   `json:"enabled,omitempty" jsonschema:"Starts false."`
}

// JobsChangedEvent is the stack.jobs_changed payload: a stack's jobs were added, changed or removed, or a run started.
type JobsChangedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The stack whose jobs changed."`
}

// JobRunEvent is the stack.job_succeeded and stack.job_failed payload; it never carries the command or its output.
type JobRunEvent struct {
	WorkspaceID string    `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string    `json:"project_id" jsonschema:"The stack's project."`
	StackID     string    `json:"stack_id" jsonschema:"The stack the job is on."`
	StackName   string    `json:"stack_name" jsonschema:"The stack's name."`
	JobID       string    `json:"job_id" jsonschema:"The job."`
	JobName     string    `json:"job_name" jsonschema:"The job's label."`
	RunID       string    `json:"run_id" jsonschema:"The run that ended."`
	Service     string    `json:"service" jsonschema:"The service whose container it ran in."`
	ExitCode    *int      `json:"exit_code,omitempty" jsonschema:"The command's exit code; absent when it never ended by itself."`
	Error       string    `json:"error,omitempty" jsonschema:"Why it did not run or was stopped."`
	StartedAt   time.Time `json:"started_at" jsonschema:"When the run started."`
	DurationMS  int64     `json:"duration_ms" jsonschema:"How long it took, in milliseconds."`
}

// JobRepo is the persistence contract for jobs and their runs; each write carries its events in the same transaction.
type JobRepo interface {
	CreateJob(ctx context.Context, j *StackJob, evts ...eventbus.OutboxEvent) error
	GetJob(ctx context.Context, id string) (*StackJob, error)
	// ListJobs is a stack's jobs oldest first, each with its last run.
	ListJobs(ctx context.Context, stackID string) ([]*StackJob, error)
	// UpdateJob reads the job inside one write transaction, with whether a run of it is going, and stores what change left
	// with the run and events it returns; ErrJobUnchanged from change stores nothing. ErrNotFound when the job is gone.
	UpdateJob(ctx context.Context, id string, change func(j *StackJob, running bool) (*JobRun, []eventbus.OutboxEvent, error)) (*StackJob, error)
	// DeleteJob removes the job and keeps its runs.
	DeleteJob(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// DueJobs are the switched-on jobs due by now, soonest first; NextJobDue is when the soonest due after now is, ok false
	// with none.
	DueJobs(ctx context.Context, now time.Time) ([]*StackJob, error)
	NextJobDue(ctx context.Context, now time.Time) (time.Time, bool, error)
	// FinishRun stores a running run's end and drops the output of the job's runs past keepOutputs; a run that already
	// ended, or went with its stack, is left as it is and writes no event.
	FinishRun(ctx context.Context, r *JobRun, keepOutputs int, evts ...eventbus.OutboxEvent) error
	GetRun(ctx context.Context, id string) (*JobRun, error)
	// ListRuns pages a stack's runs newest first without their output, one job's when jobID is set.
	ListRuns(ctx context.Context, stackID, jobID string, w paging.Window) ([]*JobRun, int, error)
	// RunningBefore are the runs still going that started before at; RunningOf the ids of a stack's.
	RunningBefore(ctx context.Context, at time.Time) ([]*JobRun, error)
	RunningOf(ctx context.Context, stackID string) ([]string, error)
	PruneRuns(ctx context.Context, before time.Time) error
}

// JobRunner is the runner seam that runs a command in a running container on its machine.
type JobRunner interface {
	// Online reports whether a runner on machine is connected.
	Online(machine string) bool
	RunInContainer(ctx context.Context, in shelljob.Container, run shelljob.Run, sink shelljob.Sink) error
	// StopRun asks the runner to stop the run; its end still arrives through the sink.
	StopRun(ctx context.Context, runID string) error
}

// SetJobs wires job storage and the runner that runs them; unset, a stack has no jobs.
func (s *Service) SetJobs(repo JobRepo, runner JobRunner) {
	s.jobs, s.jobRunner = repo, runner
	s.jobWake = make(chan struct{}, 1)
	s.jobsFrom = s.now().UTC()
}

// WakeJobs wakes the scheduler: a job was added or changed, or a runner connected that a due one waits for.
func (s *Service) WakeJobs() {
	if s.jobs == nil {
		return
	}
	select {
	case s.jobWake <- struct{}{}:
	default:
	}
}

func (s *Service) requireJobs() error {
	if s.jobs == nil {
		return fmt.Errorf("%w: jobs are not available on this server", apperrs.ErrInvalid)
	}
	return nil
}

// ListJobs is a stack's jobs, oldest first, each with its last run.
func (s *Service) ListJobs(ctx context.Context, stackID string) ([]*StackJob, error) {
	if err := s.requireJobs(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	jobs, err := s.jobs.ListJobs(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	moved, err := s.movedFrom(ctx, stack)
	if err != nil {
		return nil, err
	}
	blocked := ""
	if moved != "" {
		blocked = fmt.Sprintf("The stack moved from %s to %s and has not deployed there yet.", moved, stack.Machine)
	}
	if moved == "" && !s.jobRunner.Online(stack.Machine) {
		blocked = fmt.Sprintf("No runner on %s is connected. A job due meanwhile waits %d minutes for it, then counts as missed.", stack.Machine, int(jobLate.Minutes()))
	}
	// A command may hold a password someone typed, so only who may change it reads it, as with a check's query.
	withheld := permissions.Refused(s.requireStack(ctx, stack, permissions.StacksWrite))
	for _, j := range jobs {
		if withheld {
			j.Command = ""
		}
		j.Blocked = blocked
	}
	return jobs, nil
}

// movedFrom is the machine a stack still runs on when it was moved to another and has not deployed there, else "". One
// that Nexul never deployed runs where it was imported, which ContainersMachine keeps once it moved, and one whose old machine is no machine's name saw it renamed:
// deploys from before they followed a rename name it as it was called then.
func (s *Service) movedFrom(ctx context.Context, stack *Stack) (string, error) {
	last, err := s.repo.LastHealthy(ctx, stack.ID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", fmt.Errorf("last deploy of stack %s: %w", stack.ID, err)
	}
	from := stack.ContainersMachine
	if err == nil && last != nil {
		from = last.Target
	}
	if from == "" || from == stack.Machine {
		return "", nil
	}
	if s.machines == nil {
		return from, nil
	}
	named, err := s.machines.Named(ctx, from)
	if err != nil {
		return "", fmt.Errorf("look for machine %s: %w", from, err)
	}
	if !named {
		return "", nil
	}
	return from, nil
}

// containersMachine is what a stack saved with machine keeps of where its containers are: the machine an import found them
// on, from its first move until a deploy says where they are.
func (s *Service) containersMachine(ctx context.Context, existing *Stack, machine string) (string, error) {
	if existing.ContainersMachine != "" || existing.Machine == machine {
		return existing.ContainersMachine, nil
	}
	containers, err := s.services.ListByStack(ctx, existing.ID)
	if err != nil {
		return "", fmt.Errorf("containers of stack %s: %w", existing.ID, err)
	}
	if !slices.ContainsFunc(containers, func(c *Container) bool { return c.ContainerName != "" }) {
		return "", nil
	}
	return existing.Machine, nil
}

// ListJobRuns pages a stack's runs newest first, one job's when jobID is set; a deleted job's runs stay listed.
func (s *Service) ListJobRuns(ctx context.Context, stackID, jobID string, w paging.Window) ([]*JobRun, int, error) {
	if err := s.requireJobs(); err != nil {
		return nil, 0, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, 0, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	return s.jobs.ListRuns(ctx, stack.ID, jobID, w.Clamped())
}

// GetJobRun is one run with its output, which takes the right to read the stack's logs.
func (s *Service) GetJobRun(ctx context.Context, stackID, runID string) (*JobRun, error) {
	if err := s.requireJobs(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	run, err := s.jobs.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.StackID != stack.ID {
		return nil, fmt.Errorf("%w: job run %s", apperrs.ErrNotFound, runID)
	}
	err = s.requireStack(ctx, stack, permissions.StacksLogs)
	if permissions.Refused(err) {
		run.Output, run.OutputWithheld = "", true
		return run, nil
	}
	return run, err
}

// jobStack is the stack a caller may change the jobs of: a job runs a command with the stack's environment, as changing
// the stack's command and deploying it does, so it takes the same rights (ADR 0361).
func (s *Service) jobStack(ctx context.Context, stackID string) (*Stack, error) {
	if err := s.requireJobs(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if err := s.requireStack(ctx, stack, permissions.DeploysWrite); err != nil {
		return nil, fmt.Errorf("jobs of %s: %w", stack.Name, err)
	}
	if err := s.requireDeployTo(ctx, stack); err != nil {
		return nil, fmt.Errorf("jobs of %s: %w", stack.Name, err)
	}
	return stack, nil
}

// CreateJob adds a job to a stack, switched off unless the input switches it on.
func (s *Service) CreateJob(ctx context.Context, stackID string, in JobInput) (*StackJob, error) {
	stack, err := s.jobStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	defer s.adding.Take(stack.ID)()
	kept, err := s.jobs.ListJobs(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	if len(kept) >= MaxStackJobs {
		return nil, fmt.Errorf("%w: a stack keeps at most %d jobs; remove one first", apperrs.ErrInvalid, MaxStackJobs)
	}
	now := s.now().UTC()
	j := &StackJob{ID: ids.New(), StackID: stack.ID, Timezone: "UTC", CreatedAt: now, UpdatedAt: now}
	services, err := s.serviceNames(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	if err := applyJobInput(j, in, services, now); err != nil {
		return nil, err
	}
	evt, err := s.jobsChanged(ctx, stack)
	if err != nil {
		return nil, err
	}
	if err := s.jobs.CreateJob(ctx, j, evt); err != nil {
		return nil, err
	}
	s.WakeJobs()
	return j, nil
}

// UpdateJob changes a job of the stack; a run already going keeps what it started with.
func (s *Service) UpdateJob(ctx context.Context, stackID, jobID string, in JobInput) (*StackJob, error) {
	stack, err := s.jobStack(ctx, stackID)
	if err != nil {
		return nil, err
	}
	services, err := s.serviceNames(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	evt, err := s.jobsChanged(ctx, stack)
	if err != nil {
		return nil, err
	}
	j, err := s.jobs.UpdateJob(ctx, jobID, func(j *StackJob, _ bool) (*JobRun, []eventbus.OutboxEvent, error) {
		if j.StackID != stack.ID {
			return nil, nil, fmt.Errorf("%w: job %s", apperrs.ErrNotFound, jobID)
		}
		now := s.now().UTC()
		if err := applyJobInput(j, in, services, now); err != nil {
			return nil, nil, err
		}
		j.UpdatedAt = now
		return nil, []eventbus.OutboxEvent{evt}, nil
	})
	if err != nil {
		return nil, err
	}
	s.WakeJobs()
	return j, nil
}

// DeleteJob removes a job; its runs stay until they age out, and one already going ends by itself.
func (s *Service) DeleteJob(ctx context.Context, stackID, jobID string) error {
	stack, err := s.jobStack(ctx, stackID)
	if err != nil {
		return err
	}
	j, err := s.jobs.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	if j.StackID != stack.ID {
		return fmt.Errorf("%w: job %s", apperrs.ErrNotFound, jobID)
	}
	evt, err := s.jobsChanged(ctx, stack)
	if err != nil {
		return err
	}
	return s.jobs.DeleteJob(ctx, j.ID, evt)
}

func (s *Service) serviceNames(ctx context.Context, stackID string) ([]string, error) {
	containers, err := s.services.ListByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list services of stack %s: %w", stackID, err)
	}
	names := make([]string, 0, len(containers))
	for _, c := range containers {
		names = append(names, c.Name)
	}
	return names, nil
}

// applyJobInput overlays the fields in sets, validates the result and works out when the job is next due.
func applyJobInput(j *StackJob, in JobInput, services []string, now time.Time) error {
	unnamed, stored := in.Name == nil && j.Name == defaultJobName(j), j.Cron
	set(&j.Name, in.Name)
	set(&j.Cron, in.Cron)
	set(&j.Timezone, in.Timezone)
	set(&j.Service, in.Service)
	set(&j.Command, in.Command)
	set(&j.Enabled, in.Enabled)
	j.Name, j.Cron, j.Timezone = strings.TrimSpace(j.Name), strings.Join(strings.Fields(j.Cron), " "), strings.TrimSpace(j.Timezone)
	if strings.TrimSpace(j.Command) == "" || utf8.RuneCountInString(j.Command) > maxJobCommand || strings.ContainsRune(j.Command, 0) {
		return fmt.Errorf("%w: a job needs a command, at most %d characters", apperrs.ErrInvalid, maxJobCommand)
	}
	if j.Name == "" || unnamed {
		j.Name = defaultJobName(j)
	}
	if len([]rune(j.Name)) > 80 {
		return fmt.Errorf("%w: a job's name is at most 80 characters", apperrs.ErrInvalid)
	}
	// A switched-off job keeps a service a later deploy removed, so it can still be edited or removed.
	if (in.Service != nil || j.Enabled) && !slices.Contains(services, j.Service) {
		return fmt.Errorf("%w: a job runs in one of the stack's services (%s)", apperrs.ErrInvalid, serviceList(services))
	}
	next, err := j.nextRun(now)
	if err != nil {
		return err
	}
	if err := cron.CheckSaved(j.Cron, stored); err != nil {
		return err
	}
	j.NextRunAt = nil
	if j.Enabled {
		j.NextRunAt = &next
	}
	return nil
}

// defaultJobName says what runs when and never the command, which may hold a password: a name goes into events.
func defaultJobName(j *StackJob) string {
	if r := []rune(j.Service + ", " + j.Cron); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return j.Service + ", " + j.Cron
}

func serviceList(services []string) string {
	if len(services) == 0 {
		return "it has none yet; deploy it first"
	}
	return strings.Join(services, ", ")
}

// nextRun is the first time after now the job's schedule names, in its timezone.
func (j *StackJob) nextRun(now time.Time) (time.Time, error) {
	spec, err := cron.Parse(j.Cron)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(j.Timezone)
	if err != nil || j.Timezone == "" || j.Timezone == "Local" {
		return time.Time{}, fmt.Errorf("%w: timezone %q is not an IANA zone such as Europe/London", apperrs.ErrInvalid, j.Timezone)
	}
	next := spec.Next(now.In(loc))
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("%w: schedule %q never fires", apperrs.ErrInvalid, j.Cron)
	}
	return next.UTC(), nil
}

func (s *Service) jobsChanged(ctx context.Context, stack *Stack) (eventbus.OutboxEvent, error) {
	place, err := s.checkPlace(ctx, stack)
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicJobsChanged, Payload: JobsChangedEvent(place)}, err
}
