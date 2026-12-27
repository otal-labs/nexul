package automations

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// byHandPickup is how long a run by hand waits for the event the automation is handling to end.
	byHandPickup = 20 * time.Second
	// byHandWait is how long whoever started it waits for its end: a handler's 30 seconds and some. With the pickup it stays
	// under the minute an MCP client gives a call.
	byHandWait = 35 * time.Second
	// maxInputValue is the longest text a value may be, as for a play's input (ADR 0293).
	maxInputValue = 2000
	// maxRunInputs is the longest declaration of the values code asks for; longer reads as code that takes no run by hand.
	maxRunInputs = 32 << 10
	// shownChoices bounds how many of a choice's options a refusal names.
	shownChoices = 5
)

// ByHandTopic is the event topic a run by hand is stored under, since no event started it; its event id is its own run id.
const ByHandTopic = "manual"

// InputPicker refuses a pick that names no project, channel or status of the workspace the caller on ctx can see.
type InputPicker func(ctx context.Context, pick Pick) error

// Pick is a picker's value: what kind of thing it names, where, and for a status whose project is declared, in which project.
type Pick struct {
	WorkspaceID string
	Kind        PickerKind
	ID          string
	ProjectID   string
}

// PickerKind is what a picker value names, a JSON Schema string's format.
type PickerKind string

const (
	PickProject PickerKind = "project"
	PickChannel PickerKind = "channel"
	PickStatus  PickerKind = "status"
)

// ByHandService runs an automation when a person or their agent asks, with the values its code declares (ADR 0608).
type ByHandService struct {
	automations *Service
	dialin      *DialinHandler
	picks       InputPicker
}

// NewByHandService wires runs by hand over the automations and their live connections.
func NewByHandService(automations *Service, dialin *DialinHandler, picks InputPicker) *ByHandService {
	return &ByHandService{automations: automations, dialin: dialin, picks: picks}
}

// Run starts the automation on the given values and waits for its end; one that takes longer comes back running, and its
// read says how it goes on. Everything refused is refused before the code is handed anything.
func (s *ByHandService) Run(ctx context.Context, actorID, automationID string, given map[string]any) (*Run, error) {
	a, err := s.automations.getChecked(ctx, actorID, automationID, permissions.AutomationsRun)
	if err != nil {
		return nil, err
	}
	// Two automations could start each other without end.
	if actor, _ := identity.ActorFromCtx(ctx); actor.Automation != nil {
		return nil, fmt.Errorf("%w: an automation can't run another by hand; a person or their agent does", apperrs.ErrForbidden)
	}
	if err := refuseRunAs(ctx, a); err != nil {
		return nil, err
	}
	if !a.Runs() {
		return nil, fmt.Errorf("%w: %s", apperrs.ErrConflict, whyNotRunning(a))
	}
	if len(a.RunInputs) == 0 {
		return nil, fmt.Errorf("%w: %s can't be run by hand; its code has no onRun handler", apperrs.ErrConflict, a.Name)
	}
	values, err := s.resolve(ctx, a, given)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("encode the run's values: %w", err)
	}
	kept, _, err := redact.JSON(values)
	if err != nil {
		return nil, fmt.Errorf("mask the run's values: %w", err)
	}
	return s.dialin.runByHand(ctx, a.ID, byHandRun{declared: a.RunInputs, payload: payload, kept: kept, startedBy: actorID, heldTo: eventbus.HeldTo(ctx)})
}

func whyNotRunning(a *Automation) string {
	if a.WorkspaceArchived {
		return "the automation's workspace is archived"
	}
	if a.CreatorInactive {
		return "the account that made the automation is not active"
	}
	return "automation is switched off; switch it on first"
}

// inputSchema is the part of the declared JSON Schema a run's values are checked against.
type inputSchema struct {
	Properties map[string]inputField `json:"properties"`
	Required   []string              `json:"required"`
}

type inputField struct {
	Type      string     `json:"type"`
	Format    PickerKind `json:"format"`
	Default   any        `json:"default"`
	Enum      []string   `json:"enum"`
	ProjectID string     `json:"project_id"`
}

// resolve checks the given values against what the code declares and fills in its defaults. A value left empty is one not
// given, and one with no default is left out.
func (s *ByHandService) resolve(ctx context.Context, a *Automation, given map[string]any) (map[string]any, error) {
	var schema inputSchema
	if err := json.Unmarshal(a.RunInputs, &schema); err != nil {
		return nil, fmt.Errorf("%w: the values %s asks for can't be read; push its code again with the newest SDK", apperrs.ErrConflict, a.Name)
	}
	names := slices.Sorted(maps.Keys(schema.Properties))
	for _, name := range slices.Sorted(maps.Keys(given)) {
		if !slices.Contains(names, name) {
			return nil, fmt.Errorf("%w: %s asks for no value %q; it asks for %s", apperrs.ErrInvalid, a.Name, name, cmp.Or(strings.Join(names, ", "), "none"))
		}
	}
	out := map[string]any{}
	for _, name := range names {
		field, raw := schema.Properties[name], given[name]
		if raw == nil || raw == "" {
			raw = field.Default
		}
		if raw == nil || raw == "" {
			if slices.Contains(schema.Required, name) {
				return nil, fmt.Errorf("%w: %s is required", apperrs.ErrInvalid, name)
			}
			continue
		}
		value, err := field.value(name, raw)
		if err != nil {
			return nil, err
		}
		if err := s.pick(ctx, a.WorkspaceID, name, field, value); err != nil {
			return nil, err
		}
		out[name] = value
	}
	return out, nil
}

// pick holds a picker's value to what the caller can see: the code acts as its creator, who may see more.
func (s *ByHandService) pick(ctx context.Context, workspaceID, name string, field inputField, value any) error {
	id, isText := value.(string)
	if !isText || !slices.Contains([]PickerKind{PickProject, PickChannel, PickStatus}, field.Format) {
		return nil
	}
	if err := s.picks(ctx, Pick{WorkspaceID: workspaceID, Kind: field.Format, ID: id, ProjectID: field.ProjectID}); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// value is raw as the field's type takes it; a number or yes/no and its text form are the same, as for a play's input.
func (f inputField) value(name string, raw any) (any, error) {
	text, isText := raw.(string)
	switch f.Type {
	case "number", "integer":
		n, ok := raw.(float64)
		if isText {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
			n, ok = parsed, err == nil
		}
		if !ok || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, fmt.Errorf("%w: %s takes a number", apperrs.ErrInvalid, name)
		}
		return n, nil
	case "boolean":
		b, ok := raw.(bool)
		if isText {
			parsed, err := strconv.ParseBool(strings.TrimSpace(text))
			b, ok = parsed, err == nil
		}
		if !ok {
			return nil, fmt.Errorf("%w: %s takes true or false", apperrs.ErrInvalid, name)
		}
		return b, nil
	}
	if len(f.Enum) > 0 && !slices.Contains(f.Enum, text) {
		return nil, fmt.Errorf("%w: %s takes one of its options, such as %s", apperrs.ErrInvalid, name, strings.Join(f.Enum[:min(len(f.Enum), shownChoices)], ", "))
	}
	if !isText || utf8.RuneCountInString(text) > maxInputValue {
		return nil, fmt.Errorf("%w: %s takes text of at most %d characters", apperrs.ErrInvalid, name, maxInputValue)
	}
	return text, nil
}

// byHandRun is a run on its way to the automation's connection.
type byHandRun struct {
	// declared is the run_inputs the values were checked against: a version that dials in meanwhile may ask for others.
	declared  json.RawMessage
	payload   json.RawMessage
	kept      json.RawMessage
	startedBy string
	heldTo    []string
	// taken gets the run once it has started, or why it never did.
	taken chan byHandStart
}

type byHandStart struct {
	run *activeRun
	err error
}

// runByHand hands a run to the automation's live connection, between two events, and waits for its end. It is never
// delivered again: whoever started it sees it was cut off, and starts another.
func (h *DialinHandler) runByHand(ctx context.Context, automationID string, job byHandRun) (*Run, error) {
	h.mu.Lock()
	c := h.conns[automationID]
	h.mu.Unlock()
	if c == nil {
		return nil, fmt.Errorf("%w: the automation is not connected; is its automations host running?", apperrs.ErrConflict)
	}
	job.taken = make(chan byHandStart, 1)
	pickup := time.NewTimer(h.cfg.ByHandPickup)
	defer pickup.Stop()
	select {
	case c.byHand <- job:
	case <-c.gone:
		return nil, errByHandLost
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-pickup.C:
		return nil, fmt.Errorf("%w: the automation is busy with another run, so this one did not start; try again when that one ends", apperrs.ErrConflict)
	}
	start := <-job.taken
	if start.err != nil {
		return nil, start.err
	}
	var err error
	wait := time.NewTimer(h.cfg.ByHandWait)
	defer wait.Stop()
	select {
	case <-start.run.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-wait.C:
	}
	run := c.report(start.run)
	if run.Steps, err = h.cfg.Runs.ListSteps(ctx, automationID, run.EventID); err != nil {
		h.log.Warn("list steps of a run by hand failed", "automation_id", automationID, "run_id", run.ID, "error", err)
	}
	maskRun(run)
	return run, nil
}

var errByHandLost = fmt.Errorf("%w: the automation's connection closed, so the run did not start; try again once it is back", apperrs.ErrConflict)

// takeByHand runs what waits to be run by hand; false means the connection is closing.
func (h *DialinHandler) takeByHand(ctx context.Context, c *automationConn) bool {
	for {
		select {
		case job := <-c.byHand:
			if !h.startByHand(ctx, c, job) {
				return false
			}
		default:
			return true
		}
	}
}

// startByHand delivers one run by hand; false means the connection is closing.
func (h *DialinHandler) startByHand(ctx context.Context, c *automationConn, job byHandRun) bool {
	now, err := h.cfg.Repo.Get(ctx, c.id)
	if err != nil {
		job.taken <- byHandStart{err: fmt.Errorf("read automation %s to run it: %w", c.id, err)}
		return true
	}
	if !now.Runs() {
		job.taken <- byHandStart{err: fmt.Errorf("%w: %s", apperrs.ErrConflict, whyNotRunning(now))}
		return true
	}
	if !bytes.Equal(now.RunInputs, job.declared) {
		job.taken <- byHandStart{err: fmt.Errorf("%w: the automation's code changed as the run was to start, so it did not; look at what it asks for now and run it again", apperrs.ErrConflict)}
		return true
	}
	if err := h.sayHello(ctx, c, now); err != nil {
		job.taken <- byHandStart{err: errByHandLost}
		return false
	}
	id := ids.New()
	a := &activeRun{
		id: id, eventTopic: ByHandTopic, eventID: id, startedAt: time.Now().UTC(), done: make(chan struct{}),
		byHand: true, startedBy: job.startedBy, inputs: job.kept,
	}
	h.mu.Lock()
	h.byHand[id] = liveRun{conn: c, run: a}
	h.mu.Unlock()
	job.taken <- byHandStart{run: a}
	return h.deliver(ctx, c, a, job.heldTo, Frame{Type: FrameRun, RunID: id, Payload: job.payload})
}

// liveRun is a run by hand that has not been stored yet.
type liveRun struct {
	conn *automationConn
	run  *activeRun
}

// InFlight is the run by hand with this id while it goes on, nil once it is stored; the read of an ended one never misses.
func (h *DialinHandler) InFlight(automationID, runID string) *Run {
	h.mu.Lock()
	live, ok := h.byHand[runID]
	h.mu.Unlock()
	if !ok || live.conn.id != automationID {
		return nil
	}
	return live.conn.report(live.run)
}

// endByHand makes a stored run by hand what its report says from now on.
func (h *DialinHandler) endByHand(run *Run, a *activeRun) {
	h.mu.Lock()
	live := h.byHand[a.id]
	delete(h.byHand, a.id)
	h.mu.Unlock()
	live.conn.runMu.Lock()
	defer live.conn.runMu.Unlock()
	a.ended = run
}

// report is a run by hand as it stands: ended, or running with its logs so far.
func (c *automationConn) report(a *activeRun) *Run {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if a.ended != nil {
		ended := *a.ended
		return &ended
	}
	now := time.Now().UTC()
	return &Run{
		ID: a.id, AutomationID: c.id, EventTopic: a.eventTopic, EventID: a.eventID, Outcome: RunOutcomeRunning,
		StartedAt: a.startedAt, DurationMS: now.Sub(a.startedAt).Milliseconds(), Logs: redact.Tokens(a.logs),
		CreatedAt: a.startedAt, StartedBy: a.startedBy, Inputs: a.inputs,
	}
}
