package automations

import (
	"encoding/json"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// FrameType discriminates the dial-in wire protocol frames (ADR 0046), mirroring internal/runner's protocol shape.
type FrameType string

const (
	// FrameAnnounce is sent right after connecting, carrying the surface SyncFromCode overwrites the record with.
	FrameAnnounce FrameType = "announce"
	// FrameHello answers a successful announce: current config values and
	// workspace secrets, and comes again before an event once either changed.
	FrameHello FrameType = "hello"
	// FramePing carries nothing: an idle connection's silence then means its server is gone (ADR 0046).
	FramePing FrameType = "ping"
	// FrameEvent carries one subscribed event down to the automation.
	FrameEvent FrameType = "event"
	// FrameRun starts a run by hand, its values in the payload; sent only to code that announced run_inputs (ADR 0608).
	FrameRun FrameType = "run"
	// FrameRunStarted/Log/Finished/Crashed report one run back up the
	// connection.
	FrameRunStarted  FrameType = "run_started"
	FrameRunLog      FrameType = "run_log"
	FrameRunFinished FrameType = "run_finished"
	FrameRunCrashed  FrameType = "run_crashed"
	// FrameStepStarted asks whether a step may start, and FrameStepGo says yes. No answer comes on a connection whose server
	// is gone or that no longer has the run, so its host starts no step another one may have done since (ADR 0291).
	FrameStepStarted FrameType = "step_started"
	FrameStepGo      FrameType = "step_go"
	// FrameStepFinished reports one durable step's end, done with its result or failed with its error (ADR 0291).
	FrameStepFinished FrameType = "step_finished"
)

// FeatureSteps on a hello tells an SDK this server stores step results, so it may run steps (ADR 0291).
const FeatureSteps = "steps"

// FeatureStepGo on a hello promises an answer to each step_started of the run in flight.
const FeatureStepGo = "step_go"

// FeaturePings on a hello promises a frame at least every PingInterval, so an SDK may give up on a silent connection.
const FeaturePings = "pings"

// PingInterval is part of the protocol: an SDK counts silence in it, so it may only get shorter.
const PingInterval = 30 * time.Second

// Outcomes carried on a run_finished frame; a handler that threw reports run_crashed instead, a failure with its error.
const (
	OutcomeSuccess = "success"
	OutcomeFailure = "failure"
)

// Frame's Validate enforces per-type requirements before dispatch.
type Frame struct {
	Type          FrameType         `json:"type"`
	Name          string            `json:"name,omitempty"`
	Description   string            `json:"description,omitempty"`
	Subscriptions []string          `json:"subscriptions,omitempty"`
	ConfigSchema  json.RawMessage   `json:"config_schema,omitempty"`
	ConfigValues  json.RawMessage   `json:"config_values,omitempty"`
	Secrets       map[string]string `json:"secrets,omitempty"`
	// RunInputs rides on an announce of code that takes runs by hand: the values it asks for.
	RunInputs json.RawMessage `json:"run_inputs,omitempty"`
	RunID     string          `json:"run_id,omitempty"`
	EventID   string          `json:"event_id,omitempty"`
	Topic     string          `json:"topic,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Log       string          `json:"log,omitempty"`
	Outcome   string          `json:"outcome,omitempty"`
	Error     string          `json:"error,omitempty"`
	// Features rides on a hello: what this server supports; "steps" means it stores durable step results.
	Features []string `json:"features,omitempty"`
	// Steps rides on an event: the done steps' results by name, for a redelivered event to skip.
	Steps map[string]json.RawMessage `json:"steps,omitempty"`
	// Attempts and StartedAt (Unix milliseconds) ride on step_finished.
	Attempts  int   `json:"attempts,omitempty"`
	StartedAt int64 `json:"started_at,omitempty"`
}

// Validate checks the fields required by the frame's type. Unknown types and
// malformed values return ErrInvalid wrapped with context.
func (f *Frame) Validate() error {
	if f.Type == "" {
		return fmt.Errorf("%w: frame type is required", apperrs.ErrInvalid)
	}
	switch f.Type {
	case FrameAnnounce:
		if f.Name == "" {
			return fmt.Errorf("%w: announce requires name", apperrs.ErrInvalid)
		}
	case FrameHello, FramePing:
		// server -> automation; built internally, always valid.
	case FrameEvent:
		if f.RunID == "" || f.EventID == "" || f.Topic == "" {
			return fmt.Errorf("%w: event requires run_id, event_id and topic", apperrs.ErrInvalid)
		}
	case FrameRun, FrameRunStarted, FrameRunLog, FrameRunCrashed:
		if f.RunID == "" {
			return fmt.Errorf("%w: %s requires run_id", apperrs.ErrInvalid, f.Type)
		}
	case FrameStepStarted, FrameStepGo:
		if f.RunID == "" || f.Name == "" {
			return fmt.Errorf("%w: %s requires run_id and a name", apperrs.ErrInvalid, f.Type)
		}
	case FrameRunFinished, FrameStepFinished:
		return f.validateReport()
	default:
		return fmt.Errorf("%w: unknown frame type %q", apperrs.ErrInvalid, f.Type)
	}
	return nil
}

// validateReport checks a run or step report, which names its run and how it ended; a step also names itself.
func (f *Frame) validateReport() error {
	if f.RunID == "" || !oneOf(f.Outcome, OutcomeSuccess, OutcomeFailure) {
		return fmt.Errorf("%w: %s requires run_id and a valid outcome", apperrs.ErrInvalid, f.Type)
	}
	if f.Type == FrameStepFinished && f.Name == "" {
		return fmt.Errorf("%w: step_finished requires a name", apperrs.ErrInvalid)
	}
	return nil
}

// ParseFrame decodes and validates a frame from its JSON wire form.
func ParseFrame(data []byte) (*Frame, error) {
	var f Frame
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("decode frame: %w", err)
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

// Encode validates and serializes the frame.
func (f *Frame) Encode() ([]byte, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encode frame: %w", err)
	}
	return data, nil
}

func oneOf(v string, opts ...string) bool {
	for _, o := range opts {
		if v == o {
			return true
		}
	}
	return false
}
