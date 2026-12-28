package automations

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// RunOutcome is the terminal state of one delivery attempt.
type RunOutcome string

const (
	RunOutcomeSuccess RunOutcome = "success"
	RunOutcomeFailure RunOutcome = "failure"
	RunOutcomeCrash   RunOutcome = "crash"
	// RunOutcomeRunning is a run by hand that has not ended, told to whoever started it and never stored.
	RunOutcomeRunning RunOutcome = "running"
)

// maxRunLogBytes caps captured run logs at 1MB.
const maxRunLogBytes = 1 << 20

// Run is one delivery attempt's report; a redelivered crash makes a second Run row for the same EventID.
type Run struct {
	ID           string     `json:"id"`
	AutomationID string     `json:"automation_id"`
	EventTopic   string     `json:"event_topic"`
	EventID      string     `json:"event_id"`
	Outcome      RunOutcome `json:"outcome"`
	Error        string     `json:"error,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   time.Time  `json:"finished_at,omitzero"`
	DurationMS   int64      `json:"duration_ms"`
	Logs         string     `json:"logs"`
	CreatedAt    time.Time  `json:"created_at"`
	// StartedBy is the account that ran it by hand and Inputs the values they gave, secrets masked; empty for an event's run.
	StartedBy string          `json:"started_by,omitempty"`
	Inputs    json.RawMessage `json:"inputs,omitempty"`
	// Steps are its event's durable steps, shared by every run of that event; only a single run's read fills them.
	Steps []Step `json:"steps,omitempty"`
}

// StepStatus is how a durable step ended; a step still running has no row.
type StepStatus string

const (
	StepDone   StepStatus = "done"
	StepFailed StepStatus = "failed"
)

// Caps on what one event's steps may store (ADR 0291); an automation keeps at most MaxStepsPerAutomation steps of its
// earlier events besides the current one's, so its steps hold at most about 36 MB.
const (
	MaxStepsPerEvent      = 100
	MaxStepsPerAutomation = 1000
	maxStepResult         = 32 << 10
	maxStepNameLength     = 200
	maxStepError          = 4 << 10
)

// Step is one durable step of an event's handler: a done step's result is handed back instead of running it again.
type Step struct {
	Name       string          `json:"name"`
	RunID      string          `json:"run_id"`
	Status     StepStatus      `json:"status"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	Attempts   int             `json:"attempts"`
	StartedAt  time.Time       `json:"started_at"`
	FinishedAt time.Time       `json:"finished_at"`
}

// RunsRepo persists run reports; implementation lives in internal/platform/storage.
type RunsRepo interface {
	Create(ctx context.Context, r *Run) error
	// Settle stores the run that settled its event and moves the automation's cursor past it, in one transaction.
	Settle(ctx context.Context, r *Run, cursor Cursor) error
	// Skip stores a failed run about ev, ev as a failed event, and the cursor past it, in one transaction; told is written
	// with the first event skipped since the automation last handled one, and nil starts no such streak.
	Skip(ctx context.Context, r *Run, ev LogEvent, letter deadletter.DeadLetter, told *eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*Run, error)
	ListByAutomation(ctx context.Context, automationID string, limit int) ([]Run, error)
	// ListFailedByAutomation is ListByAutomation narrowed to failure and crash.
	ListFailedByAutomation(ctx context.Context, automationID string, limit int) ([]Run, error)
	// DeleteOlderThan removes at most limit runs and limit steps that finished before the cutoff, in one write.
	DeleteOlderThan(ctx context.Context, before time.Time, limit int) (int64, error)
	// SaveStep stores a step unless it is already done; ErrInvalid when the event already holds MaxStepsPerEvent others.
	SaveStep(ctx context.Context, automationID, eventID string, step Step) error
	ListSteps(ctx context.Context, automationID, eventID string) ([]Step, error)
}

// validateStep refuses a step the caps don't allow before it reaches the store.
func validateStep(s Step) error {
	if s.Name == "" || utf8.RuneCountInString(s.Name) > maxStepNameLength {
		return fmt.Errorf("%w: a step name is 1 to %d characters", apperrs.ErrInvalid, maxStepNameLength)
	}
	if len(s.Result) > maxStepResult {
		return fmt.Errorf("%w: step %q result is over %d bytes", apperrs.ErrInvalid, s.Name, maxStepResult)
	}
	if s.Status != StepDone && s.Status != StepFailed {
		return fmt.Errorf("%w: step status %q", apperrs.ErrInvalid, s.Status)
	}
	return nil
}

// appendCappedLog appends chunk to buf, discarding anything beyond maxRunLogBytes.
func appendCappedLog(buf, chunk string) string {
	if len(buf) >= maxRunLogBytes {
		return buf
	}
	room := maxRunLogBytes - len(buf)
	if len(chunk) > room {
		chunk = chunk[:room]
	}
	return buf + chunk
}

// RunsService is the read-side use-case for run history, kept separate from the CRUD gateway.
type RunsService struct {
	repo        RunsRepo
	automations Repo
	perm        PermissionGate
	// inFlight is a run by hand that has not ended; nil until SetInFlight wires it.
	inFlight func(automationID, runID string) *Run
}

// SetInFlight wires the runs by hand still going, so whoever started one can read it before it ends.
func (s *RunsService) SetInFlight(inFlight func(automationID, runID string) *Run) {
	s.inFlight = inFlight
}

// NewRunsService wires the run-history use-cases over the given repo and
// permission gate.
func NewRunsService(repo RunsRepo, automations Repo, perm PermissionGate) *RunsService {
	return &RunsService{repo: repo, automations: automations, perm: perm}
}

// ListByAutomation returns the automation's run history, newest first; failedOnly keeps failures and crashes.
func (s *RunsService) ListByAutomation(ctx context.Context, actorID, automationID string, failedOnly bool, limit int) ([]Run, error) {
	if _, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsRead); err != nil {
		return nil, err
	}
	list := s.repo.ListByAutomation
	if failedOnly {
		list = s.repo.ListFailedByAutomation
	}
	runs, err := list(ctx, automationID, paging.Window{Limit: limit}.Clamped().Limit)
	if err != nil {
		return nil, fmt.Errorf("list runs for automation %s: %w", automationID, err)
	}
	return runs, nil
}

// Get returns one run's full report; it 404s on a mismatched automation, so run ids can't be probed by guessing.
func (s *RunsService) Get(ctx context.Context, actorID, automationID, runID string) (*Run, error) {
	if _, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsRead); err != nil {
		return nil, err
	}
	run, err := s.read(ctx, automationID, runID)
	if err != nil {
		return nil, fmt.Errorf("get run %s: %w", runID, err)
	}
	if run.AutomationID != automationID {
		return nil, fmt.Errorf("get run %s: %w", runID, apperrs.ErrNotFound)
	}
	run.Steps, err = s.repo.ListSteps(ctx, automationID, run.EventID)
	if err != nil {
		return nil, fmt.Errorf("list steps of run %s: %w", runID, err)
	}
	maskRun(run)
	return run, nil
}

// read is the run as it goes on, else as stored: a run leaves the first only once it is in the second.
func (s *RunsService) read(ctx context.Context, automationID, runID string) (*Run, error) {
	if s.inFlight != nil {
		if run := s.inFlight(automationID, runID); run != nil {
			return run, nil
		}
	}
	return s.repo.Get(ctx, runID)
}

// maskRun hides secrets in what the automation's code wrote. Step results are stored as they came, since a
// redelivery hands them back to the code, so they are masked here on the way out; logs and errors were masked on the
// way in, and again here for rows stored before that.
func maskRun(run *Run) {
	run.Logs, run.Error = redact.Tokens(run.Logs), redact.Tokens(run.Error)
	for i := range run.Steps {
		run.Steps[i].Error = redact.Tokens(run.Steps[i].Error)
		if masked, n := redact.Secrets(string(run.Steps[i].Result)); n > 0 {
			run.Steps[i].Result = json.RawMessage(masked)
		}
	}
}

// cleanupBatch bounds one retention write, so the pass never holds the writer for one unbounded delete.
const cleanupBatch = 500

// Cleanup deletes rows older than retention in batches; no permission check, it runs from a background loop, not a request.
func (s *RunsService) Cleanup(ctx context.Context, retention time.Duration) (int64, error) {
	before := time.Now().Add(-retention)
	var total int64
	for {
		n, err := s.repo.DeleteOlderThan(ctx, before, cleanupBatch)
		total += n
		if err != nil {
			return total, fmt.Errorf("cleanup automation runs: %w", err)
		}
		if n < cleanupBatch {
			return total, nil
		}
	}
}

// RunsHandler adapts run history to the HTTP/JSON gateway (ADR 0019).
type RunsHandler struct {
	svc *RunsService
}

// NewRunsHandler wires the run-history REST gateway over the given service.
func NewRunsHandler(svc *RunsService) *RunsHandler {
	return &RunsHandler{svc: svc}
}

// runsOutcomeFailed is the outcome filter that lists failures and crashes together.
const runsOutcomeFailed = "failed"

// Routes returns the run-history REST endpoints, both gated on automations:read.
func (h *RunsHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/automations/{id}/runs", h.list)
	mux.HandleFunc("GET /api/automations/{id}/runs/{runID}", h.get)
	return mux
}

func (h *RunsHandler) list(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit")) //nolint:errcheck // not a number reads as the default size
	outcome := r.URL.Query().Get("outcome")
	if outcome != "" && outcome != runsOutcomeFailed {
		httpx.WriteError(w, fmt.Errorf("outcome %q: only %q filters runs: %w", outcome, runsOutcomeFailed, apperrs.ErrInvalid))
		return
	}
	runs, err := h.svc.ListByAutomation(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), outcome == runsOutcomeFailed, limit)
	httpx.Reply(w, http.StatusOK, runs, err)
}

func (h *RunsHandler) get(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.Get(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), r.PathValue("runID"))
	httpx.Reply(w, http.StatusOK, run, err)
}

// RunCleanupLoop deletes run rows older than retention on interval until ctx is cancelled, the retention pass.
func RunCleanupLoop(ctx context.Context, svc *RunsService, retention, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := svc.Cleanup(ctx, retention)
			if err != nil {
				log.Warn("automation run retention cleanup failed", "error", err)
				continue
			}
			if n > 0 {
				log.Info("automation run retention cleanup", "deleted", n)
			}
		}
	}
}
