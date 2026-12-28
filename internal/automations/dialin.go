package automations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// DialinConfig wires the server-side automations WS handler (ADR 0046).
type DialinConfig struct {
	// Repo reads the automation record for delivery decisions; authentication itself goes through Service.
	Repo Repo
	// Cursors persists each automation's delivery position.
	Cursors CursorRepo
	// EventLog is the durable event source deliveries replay from.
	EventLog EventLogReader
	// Runs persists run reports.
	Runs RunsRepo
	// Secrets is pushed to the automation at connect; defaults to NoopSecretsProvider.
	Secrets SecretsProvider
	// Scope holds each event to the automations of the workspace it happened in; nil delivers every event.
	Scope EventScope
	// Audience holds each event to what the automation's creator may read; nil, or no creator, delivers the workspace's.
	Audience EventAudience
	// Logger for lifecycle and failure logs; defaults to slog.Default().
	Logger *slog.Logger
	// PollInterval is the safety-net read of an idle connection, and what moves the cursor of one whose topics stay quiet
	// along the log. Defaults to 5m.
	PollInterval time.Duration
	// RetryInterval is how long a pass that could not be read or stored waits before it is made again, twice as long each
	// time up to PollInterval; defaults to 1s.
	RetryInterval time.Duration
	// Wake returns a channel that closes at the next commit that changes who runs, what they follow or what is replayed
	// to them; every connection reads the log for it. Optional; nil leaves only the fallback poll.
	Wake func() <-chan struct{}
	// Appended returns a channel that closes at the next commit that adds an event to the log; only the connections
	// following its topic read the log for it. Optional; nil leaves new events to Wake and the fallback poll.
	Appended func() <-chan struct{}
	// BatchSize bounds one poll's catch-up read; defaults to 50.
	BatchSize int
	// PingInterval is how often a connection is sent a ping; defaults to the protocol's PingInterval.
	PingInterval time.Duration
	// WriteTimeout bounds each frame write; defaults to 10s.
	WriteTimeout time.Duration
	// ReadLimit caps a single inbound frame; defaults to 2MiB.
	ReadLimit int64
	// MaxRunLength fails a run still going after it and drops the connection, which stops the handler; defaults to the
	// SDK's 6 hours of paused time plus an hour of work (ADR 0291).
	MaxRunLength time.Duration
	// ByHandPickup is how long a run by hand waits for the one going on to end; defaults to 20s.
	ByHandPickup time.Duration
	// ByHandWait is how long whoever started a run by hand waits for its end; defaults to 35s.
	ByHandWait time.Duration
	// Now is the clock what an automation's calls are held to runs out on; defaults to time.Now.
	Now func() time.Time
}

// DialinHandler is the server-side WS endpoint automations dial into (ADR 0046); a new connection replaces the old one.
type DialinHandler struct {
	log *slog.Logger
	svc *Service
	cfg DialinConfig

	tail *logTail

	mu    sync.Mutex
	conns map[string]*automationConn
	// held are the lists each automation's calls are held to, one per event it is handling or reported within heldAfter.
	held map[string][]heldEvent
	// byHand are the runs by hand not stored yet, by run id.
	byHand map[string]liveRun
}

// heldAfter is how long an event's list outlives its report: a call the handler did not wait for arrives on a connection
// of its own, after it.
const heldAfter = 5 * time.Minute

// heldEvent is one event's ask-first list, until the time it ends; zero while the event is being handled.
type heldEvent struct {
	tools []string
	until time.Time
}

// NewDialinHandler wires the server-side automations dial-in handler.
func NewDialinHandler(svc *Service, cfg DialinConfig) *DialinHandler {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Minute
	}
	if cfg.RetryInterval <= 0 {
		cfg.RetryInterval = time.Second
	}
	if cfg.Wake == nil {
		cfg.Wake = func() <-chan struct{} { return nil }
	}
	if cfg.Appended == nil {
		cfg.Appended = func() <-chan struct{} { return nil }
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 50
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = PingInterval
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	if cfg.ReadLimit <= 0 {
		cfg.ReadLimit = 2 << 20
	}
	if cfg.MaxRunLength <= 0 {
		cfg.MaxRunLength = 7 * time.Hour
	}
	if cfg.ByHandPickup <= 0 {
		cfg.ByHandPickup = byHandPickup
	}
	if cfg.ByHandWait <= 0 {
		cfg.ByHandWait = byHandWait
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Secrets == nil {
		cfg.Secrets = NoopSecretsProvider{}
	}
	return &DialinHandler{log: cfg.Logger, svc: svc, cfg: cfg, tail: newLogTail(cfg.EventLog, cfg.Appended), conns: make(map[string]*automationConn), held: make(map[string][]heldEvent), byHand: make(map[string]liveRun)}
}

// automationConn is one live dial-in connection: at most one run in flight, so delivery is strictly sequential.
type automationConn struct {
	id string // automation id
	ws *websocket.Conn

	writeMu sync.Mutex

	// told is the hello it was sent last: written before delivery starts, and by the delivery loop alone after that.
	told Frame

	runMu  sync.Mutex
	active *activeRun

	// gone closes once this connection and every one it replaced have stored their last frame and recorded their run.
	gone chan struct{}

	// byHand hands the delivery loop a run someone started, which it takes between two events.
	byHand chan byHandRun
}

// activeRun tracks the run in flight on a connection until a terminal frame or a dead connection resolves it.
type activeRun struct {
	id         string
	eventTopic string
	eventID    string
	cursor     Cursor // the log position this event occupies
	startedAt  time.Time
	logs       string
	// settled is whether the run was reported, not cut off; written before done closes.
	settled bool
	done    chan struct{}
	// byHand marks a run someone started: no event waits on it, so it moves no cursor and is never delivered again.
	byHand    bool
	startedBy string
	inputs    json.RawMessage
	// ended is the run by hand as stored, set under the connection's runMu.
	ended *Run
}

// Disconnect force-drops a live connection so a revoked token stops working immediately, even mid-connection.
func (h *DialinHandler) Disconnect(automationID, reason string) {
	h.mu.Lock()
	c, ok := h.conns[automationID]
	h.mu.Unlock()
	if !ok {
		return
	}
	h.log.Info("automation connection force-closed", "automation_id", automationID, "reason", reason)
	_ = c.ws.CloseNow() //nolint:errcheck // force-closing: the read loop sees the close and ends the connection
}

// HeldTo is what the automation's calls are held to now: every list of an event it handles or just reported, since a call
// does not say which event it is about.
func (h *DialinHandler) HeldTo(automationID string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, e := range h.stillHeld(automationID) {
		out = append(out, e.tools...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// stillHeld drops the automation's lists that have ended and returns the rest. Called under mu.
func (h *DialinHandler) stillHeld(automationID string) []heldEvent {
	now := h.cfg.Now()
	kept := slices.DeleteFunc(h.held[automationID], func(e heldEvent) bool { return !e.until.IsZero() && !now.Before(e.until) })
	h.held[automationID] = kept
	if len(kept) == 0 {
		delete(h.held, automationID)
	}
	return kept
}

// hold holds the automation's calls to an event it is about to be handed. A hold to one doc is the play run's own that
// wrote the event: a run on anything else could do nothing under it (ADR 0343).
func (h *DialinHandler) hold(automationID string, list []string) {
	tools := slices.DeleteFunc(slices.Clone(list), func(e string) bool { return strings.HasPrefix(e, eventbus.HeldDoc) })
	h.mu.Lock()
	defer h.mu.Unlock()
	kept := h.stillHeld(automationID)
	if len(tools) > 0 {
		h.held[automationID] = append(kept, heldEvent{tools: tools})
	}
}

// letGo starts the end of the list of the event the automation just stopped handling.
func (h *DialinHandler) letGo(automationID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	until := h.cfg.Now().Add(heldAfter)
	for i, e := range h.held[automationID] {
		if e.until.IsZero() {
			h.held[automationID][i].until = until
		}
	}
}

// CloseAll drops every live connection as the server shuts down, and stores how far each had read: the server that starts
// next may ship code that follows a new topic.
func (h *DialinHandler) CloseAll(reason string) {
	h.mu.Lock()
	conns := make([]*automationConn, 0, len(h.conns))
	for _, c := range h.conns {
		conns = append(conns, c)
	}
	h.mu.Unlock()
	for _, c := range conns {
		h.log.Info("automation connection force-closed", "automation_id", c.id, "reason", reason)
		_ = c.ws.CloseNow() //nolint:errcheck // force-closing: the read loop sees the close and ends the connection
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for id, at := range h.tail.read() {
		h.storePlace(ctx, id, at)
	}
}

// ServeHTTP authenticates and upgrades an automation connection, then owns it until it disconnects.
func (h *DialinHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	automation, err := h.svc.AuthenticateDialin(r.Context(), token)
	if err != nil {
		httpx.WriteError(w, refusal(err))
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		h.log.Warn("automation websocket upgrade failed", "error", err)
		return
	}
	conn.SetReadLimit(h.cfg.ReadLimit)
	h.handleConn(r.Context(), automation.ID, token, conn)
}

func (h *DialinHandler) handleConn(ctx context.Context, automationID, token string, ws *websocket.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := &automationConn{id: automationID, ws: ws, gone: make(chan struct{}), byHand: make(chan byHandRun)}

	h.mu.Lock()
	old := h.conns[automationID]
	h.conns[automationID] = c
	h.mu.Unlock()
	replaced := make(chan struct{})
	close(replaced)
	if old != nil {
		_ = old.ws.CloseNow() //nolint:errcheck // the replaced connection's read loop sees the close and ends it
		replaced = old.gone
	}
	// Listed until the ones it replaced are done too: the next connection waits for the one it finds here.
	defer func() {
		<-replaced
		h.removeConn(c)
		close(c.gone)
	}()

	// A token revoked or replaced since it was checked found no connection to drop.
	if _, err := h.svc.AuthenticateDialin(ctx, token); err != nil {
		h.log.Info("automation token ended while it connected", "automation_id", automationID, "error", err)
		_ = ws.Close(websocket.StatusPolicyViolation, "token no longer valid") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}

	h.log.Info("automation connected", "automation_id", automationID)

	// The wire protocol opens with an announce frame; anything else is refused outright.
	var raw json.RawMessage
	if err := wsjson.Read(ctx, ws, &raw); err != nil {
		h.log.Warn("automation announce read failed", "automation_id", automationID, "error", err)
		return
	}
	frame, err := ParseFrame(raw)
	if err != nil || frame.Type != FrameAnnounce {
		h.log.Warn("automation did not announce first", "automation_id", automationID, "error", err)
		_ = ws.Close(websocket.StatusPolicyViolation, "expected announce frame") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}
	h.keepPlace(ctx, c)
	automation, err := h.svc.SyncFromCode(ctx, automationID, frame.Name, frame.Description, frame.Subscriptions, frame.ConfigSchema, frame.RunInputs)
	if err != nil {
		h.log.Warn("automation sync from code failed", "automation_id", automationID, "error", err)
		_ = ws.Close(websocket.StatusPolicyViolation, "invalid announce") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}

	if unheard := h.svc.unheard(automation); len(unheard) > 0 {
		h.log.Warn("automation subscribes to events its scopes don't cover, so it isn't sent them", "automation_id", automationID, "events", unheard)
	}

	// Establish the cursor before delivery so a new automation starts at "now" instead of replaying all history.
	if err := h.ensureCursor(ctx, automationID); err != nil {
		// With none stored, delivery would start at the first event of the log; the automation dials in again by itself.
		h.log.Warn("initialize automation cursor failed", "automation_id", automationID, "error", err)
		_ = ws.Close(websocket.StatusTryAgainLater, "place in the event log could not be read") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}

	err = h.sayHello(ctx, c, automation)
	if errors.Is(err, errSecretsUnread) {
		// Without them a handler fails on each event, which settles it for good; the automation dials in again by itself.
		_ = ws.Close(websocket.StatusTryAgainLater, "secrets could not be read") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}
	if err != nil {
		h.log.Warn("automation hello send failed", "automation_id", automationID, "error", err)
		return
	}

	logging.Go(h.log, "automation pings", func() { h.pingLoop(ctx, c) })

	// Switching on or restoring drops this connection, so one that did not run at hello never delivers.
	if automation.Runs() {
		logging.Go(h.log, "automation delivery", func() { h.deliverAfter(ctx, c, replaced) })
	}
	h.readLoop(ctx, c)
}

// pingLoop lets the automation tell an idle connection from one whose server vanished without closing it. It is a frame
// because a WebSocket client in a script never sees the protocol's own pings.
func (h *DialinHandler) pingLoop(ctx context.Context, c *automationConn) {
	ticker := time.NewTicker(h.cfg.PingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := h.sendFrame(ctx, c, Frame{Type: FramePing}); err != nil {
			return
		}
	}
}

// deliverAfter starts delivery once the replaced connection is done: a step frame or a run report it was still storing
// must be in the store before the event's steps and the cursor are read for this one, or a stored step runs again.
func (h *DialinHandler) deliverAfter(ctx context.Context, c *automationConn, replaced <-chan struct{}) {
	select {
	case <-ctx.Done():
		return
	case <-replaced:
	}
	h.deliverLoop(ctx, c)
}

var errSecretsUnread = errors.New("the workspace's secrets could not be read")

// sayHello hands the automation its config values and secrets, unless they are what it was handed last. Secrets that can't
// be read leave it with the ones it has; one that has none yet gets errSecretsUnread.
func (h *DialinHandler) sayHello(ctx context.Context, c *automationConn, a *Automation) error {
	secrets, err := h.secretsFor(ctx, a)
	if err != nil {
		h.log.Warn("load workspace secrets failed", "automation_id", a.ID, "error", err)
	}
	if err != nil && c.told.Type != FrameHello {
		return errSecretsUnread
	}
	if err != nil {
		secrets = c.told.Secrets
	}
	hello := Frame{Type: FrameHello, ConfigValues: a.ConfigValues, Secrets: secrets, Features: []string{FeatureSteps, FeaturePings, FeatureStepGo}}
	if c.told.Type == FrameHello && maps.Equal(c.told.Secrets, secrets) && bytes.Equal(c.told.ConfigValues, a.ConfigValues) {
		return nil
	}
	if err := h.sendFrame(ctx, c, hello); err != nil {
		return err
	}
	c.told = hello
	return nil
}

// secretsFor withholds the workspace's secrets from an automation that does not run, which may only announce its code.
func (h *DialinHandler) secretsFor(ctx context.Context, a *Automation) (map[string]string, error) {
	if !a.Runs() {
		return map[string]string{}, nil
	}
	return h.cfg.Secrets.AllSecrets(ctx, a.WorkspaceID)
}

// readLoop drains run frames until the peer closes; a run left in flight is a crash with the cursor unadvanced (ADR 0046).
// One that sent what the server can't take would send it again on every delivery, so it is a failure and its event settled.
func (h *DialinHandler) readLoop(ctx context.Context, c *automationConn) {
	outcome, why := RunOutcomeCrash, "connection closed"
	defer func() {
		if a := c.detachActiveAny(); a != nil {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			h.recordRun(cleanupCtx, c.id, a, outcome, why, "")
			cancel()
		}
		_ = c.ws.Close(websocket.StatusNormalClosure, "") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
	}()
	for {
		var raw json.RawMessage
		if err := wsjson.Read(ctx, c.ws, &raw); err != nil {
			if errors.Is(err, websocket.ErrMessageTooBig) {
				outcome, why = RunOutcomeFailure, fmt.Sprintf("the run sent over %d MB in one log line or error, so it was ended", h.cfg.ReadLimit>>20)
			}
			return
		}
		frame, err := ParseFrame(raw)
		if err != nil {
			outcome, why = RunOutcomeFailure, "the run sent a report the server cannot read, so it was ended: "+err.Error()
			h.log.Warn("invalid frame from automation", "automation_id", c.id, "error", err)
			_ = c.ws.Close(websocket.StatusPolicyViolation, "invalid frame") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
			return
		}
		if err := h.dispatchFrame(ctx, c, *frame); err != nil {
			h.log.Warn("automation frame dispatch failed", "automation_id", c.id, "type", frame.Type, "error", err)
		}
	}
}

// dispatchFrame reports an unknown/mismatched run id, but doesn't fail the connection over it.
func (h *DialinHandler) dispatchFrame(ctx context.Context, c *automationConn, f Frame) error {
	switch f.Type {
	case FrameRunStarted:
		return c.touchActive(f.RunID)
	case FrameRunLog:
		return c.appendActiveLog(f.RunID, f.Log)
	case FrameRunFinished:
		a, err := c.detachActive(f.RunID)
		if err != nil {
			return err
		}
		h.recordRun(ctx, c.id, a, RunOutcome(f.Outcome), "", f.Log)
		return nil
	case FrameRunCrashed:
		a, err := c.detachActive(f.RunID)
		if err != nil {
			return err
		}
		// The handler ran and threw, so its event is settled: delivered again, a handler that writes and then throws would
		// wake itself with its own write, without end.
		h.recordRun(ctx, c.id, a, RunOutcomeFailure, f.Error, f.Log)
		return nil
	case FrameStepStarted:
		if _, err := c.activeEvent(f.RunID); err != nil {
			return err
		}
		return h.sendFrame(ctx, c, Frame{Type: FrameStepGo, RunID: f.RunID, Name: f.Name})
	case FrameStepFinished:
		return h.saveStep(ctx, c, f)
	default:
		return fmt.Errorf("%w: unexpected frame type %q from automation", apperrs.ErrInvalid, f.Type)
	}
}

// saveStep stores a step of the run in flight against its event, so a redelivery of that event hands the result back.
func (h *DialinHandler) saveStep(ctx context.Context, c *automationConn, f Frame) error {
	eventID, err := c.activeEvent(f.RunID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	step := Step{Name: f.Name, RunID: f.RunID, Status: StepDone, Attempts: max(f.Attempts, 1), StartedAt: now, FinishedAt: now}
	if f.StartedAt > 0 {
		step.StartedAt = time.UnixMilli(f.StartedAt).UTC()
	}
	if f.Outcome == OutcomeSuccess {
		step.Result = f.Payload
	}
	if f.Outcome != OutcomeSuccess {
		step.Status = StepFailed
		step.Error = redact.Tokens(strings.ToValidUTF8(f.Error[:min(len(f.Error), maxStepError)], ""))
	}
	if err := validateStep(step); err != nil {
		return err
	}
	return h.cfg.Runs.SaveStep(ctx, c.id, eventID, step)
}

// doneSteps is the done steps' results by name, which a redelivered event skips.
func (h *DialinHandler) doneSteps(ctx context.Context, automationID, eventID string) (map[string]json.RawMessage, error) {
	steps, err := h.cfg.Runs.ListSteps(ctx, automationID, eventID)
	if err != nil {
		return nil, err
	}
	done := map[string]json.RawMessage{}
	for _, s := range steps {
		if s.Status == StepDone {
			done[s.Name] = s.Result
		}
	}
	return done, nil
}

// recordRun persists a report. A run the automation reported moves the cursor past its event, whatever its outcome; a
// crash, whose connection died before any report, keeps it so the reconnect redelivers (ADR 0046).
func (h *DialinHandler) recordRun(ctx context.Context, automationID string, a *activeRun, outcome RunOutcome, errMsg, finalLog string) {
	now := time.Now().UTC()
	run := &Run{
		ID:           a.id,
		AutomationID: automationID,
		EventTopic:   a.eventTopic,
		EventID:      a.eventID,
		Outcome:      outcome,
		Error:        redact.Tokens(errMsg),
		StartedAt:    a.startedAt,
		FinishedAt:   now,
		DurationMS:   now.Sub(a.startedAt).Milliseconds(),
		Logs:         redact.Tokens(appendCappedLog(a.logs, finalLog)),
		CreatedAt:    now,
		StartedBy:    a.startedBy,
		Inputs:       a.inputs,
	}
	a.settled = outcome == RunOutcomeSuccess || outcome == RunOutcomeFailure
	if a.settled && !a.byHand {
		h.settleRun(ctx, run, a.cursor)
	} else if err := h.cfg.Runs.Create(ctx, run); err != nil {
		h.log.Warn("persist automation run failed", "automation_id", automationID, "run_id", a.id, "error", err)
	}
	h.letGo(automationID)
	if a.byHand {
		h.endByHand(run, a)
	}
	close(a.done)
}

// settleRun stores the run and moves the cursor past its event in one write: a restart between two writes would
// deliver a settled event again. A run row that cannot be stored still moves the cursor, so the event is not stuck.
func (h *DialinHandler) settleRun(ctx context.Context, run *Run, cursor Cursor) {
	err := h.cfg.Runs.Settle(ctx, run, cursor)
	if err == nil {
		return
	}
	h.log.Warn("persist automation run failed", "automation_id", run.AutomationID, "run_id", run.ID, "error", err)
	if err := h.cfg.Cursors.Set(ctx, run.AutomationID, cursor); err != nil {
		h.log.Warn("persist automation cursor failed", "automation_id", run.AutomationID, "error", err)
	}
}

// passEnd is how a pass over the log ended.
type passEnd int

const (
	// passDone read all there was.
	passDone passEnd = iota
	// passFull went through a whole batch, so more may wait.
	passFull
	// passFailed stopped at something that could not be read or stored, and nothing else will bring it back.
	passFailed
	// passClosed found the connection closing.
	passClosed
)

// deliverLoop delivers matching events one at a time, waiting for each run's report before the next. It reads at
// start, again at once after a full batch, by itself after a pass that failed, and whenever waitForWork says so.
func (h *DialinHandler) deliverLoop(ctx context.Context, c *automationConn) {
	h.tail.join(ctx, c)
	defer h.tail.leave(c)
	ticker := time.NewTicker(h.cfg.PollInterval)
	defer ticker.Stop()
	again := retry{first: h.cfg.RetryInterval, last: h.cfg.PollInterval}
	for {
		// Taken before the pass, so whatever is committed during it wakes the wait after it.
		changed, appended := h.cfg.Wake(), h.cfg.Appended()
		end := h.deliverPending(ctx, c)
		if end == passClosed {
			return
		}
		if end == passFailed {
			h.tail.failed(c)
			again.wait()
		}
		if end != passFailed {
			again.over()
		}
		if end == passFull {
			continue
		}
		if !h.waitForWork(ctx, c, changed, appended, ticker.C, &again) {
			return
		}
	}
}

// retry times a failed pass being made again by itself. Only its own firing doubles the wait: an event also has the pass
// made again, and a busy log would otherwise have the last event of an outage wait for minutes after it.
type retry struct {
	first, last, next time.Duration
	at                <-chan time.Time
}

// wait sets the timer, unless one runs already.
func (r *retry) wait() {
	if r.at != nil {
		return
	}
	r.next = max(r.next, r.first)
	r.at = time.After(r.next)
}

func (r *retry) fired() { r.at, r.next = nil, min(2*r.next, r.last) }

func (r *retry) over() { r.at, r.next = nil, 0 }

// waitForWork blocks until the log is to be read again: an event on a topic the automation follows was added, changed
// closed, it is time for the fallback or a retry, or a run by hand was started and ended. False means the connection is
// closing.
func (h *DialinHandler) waitForWork(ctx context.Context, c *automationConn, changed, appended <-chan struct{}, poll <-chan time.Time, again *retry) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-poll:
			return true
		case <-again.at:
			again.fired()
			return true
		case <-changed:
			return true
		case job := <-c.byHand:
			return h.startByHand(ctx, c, job)
		case <-appended:
		}
		appended = h.cfg.Appended()
		if h.tail.due(ctx, c) {
			return true
		}
	}
}

// deliverPending delivers what the log holds past the cursor.
func (h *DialinHandler) deliverPending(ctx context.Context, c *automationConn) passEnd {
	h.tail.passing(c)
	automation, err := h.cfg.Repo.Get(ctx, c.id)
	if err != nil {
		h.log.Warn("automation lookup failed during delivery", "automation_id", c.id, "error", err)
		return passFailed
	}
	h.tail.listens(c, automation.Subscriptions)
	if !automation.Runs() {
		return passDone
	}
	cursor, _, err := h.cfg.Cursors.Get(ctx, c.id)
	if err != nil {
		h.log.Warn("load automation cursor failed", "automation_id", c.id, "error", err)
		return passFailed
	}
	// Read before the log: a match committed after this point is past the settled position.
	settled, hasSettled, err := h.cfg.EventLog.Settled(ctx, cursor)
	if err != nil {
		h.log.Warn("read settled log position failed", "automation_id", c.id, "error", err)
		return passFailed
	}
	replays, err := h.cfg.EventLog.Replays(ctx, c.id, h.cfg.BatchSize)
	if err != nil {
		h.log.Warn("read replayed events failed", "automation_id", c.id, "error", err)
		return passFailed
	}
	if end := h.deliverBatch(ctx, c, automation, replays); end != passDone {
		return end
	}
	events, err := h.cfg.EventLog.After(ctx, automation.Subscriptions, cursor, h.cfg.BatchSize)
	if err != nil {
		h.log.Warn("read event log failed", "automation_id", c.id, "error", err)
		return passFailed
	}
	if len(events) == 0 && hasSettled {
		if err := h.cfg.Cursors.Move(ctx, c.id, settled); err != nil {
			h.log.Warn("persist automation cursor failed", "automation_id", c.id, "error", err)
		}
		return passDone
	}
	end := h.deliverBatch(ctx, c, automation, events)
	if end == passDone && (len(events) == h.cfg.BatchSize || len(replays) == h.cfg.BatchSize) {
		return passFull
	}
	return end
}

// hears is hears, asked again up to readTries of an event that can't be read. Any other failure, a database that is away
// or a server that is stopping, is returned at once and the event waits. A replay it does not hear is errReplayUnheard.
func (h *DialinHandler) hears(ctx context.Context, a *Automation, ev *LogEvent) (bool, error) {
	if !slices.Contains(a.Subscriptions, ev.Topic) {
		return false, unheard(*ev, "it no longer follows "+ev.Topic)
	}
	var err error
	for range readTries {
		var heard bool
		if heard, err = hears(ctx, h.cfg.Scope, h.cfg.Audience, a, ev); errors.Is(err, ErrUnreadable) {
			continue
		}
		if err == nil && !heard {
			err = unheard(*ev, "what it is about is gone, or whoever made the automation may not read it")
		}
		return heard, err
	}
	return false, err
}

// unheard is why a replay goes back to the failed events, and nil for any other event, which is just not the automation's.
func unheard(ev LogEvent, why string) error {
	if !ev.Replay {
		return nil
	}
	return fmt.Errorf("%w: %s", errReplayUnheard, why)
}

// skip goes on past an event that can't be read, or a replay it does not hear, keeping it as a failed event of this
// automation's alone. Its people are told of the first only: whoever replayed one finds it back in the list.
func (h *DialinHandler) skip(ctx context.Context, a *Automation, ev LogEvent, cause error) error {
	now := time.Now().UTC()
	reason := redact.Tokens(cause.Error())
	run := &Run{
		ID: ids.New(), AutomationID: a.ID, EventTopic: ev.Topic, EventID: ev.ID, Outcome: RunOutcomeFailure,
		Error: "Skipped, and kept in the failed events: " + reason, StartedAt: now, FinishedAt: now, CreatedAt: now,
	}
	letter := deadletter.DeadLetter{
		ID: ev.ID + ":" + a.ID, Topic: ev.Topic, Payload: ev.Payload, Error: fmt.Sprintf("skipped by the automation %q: %s", a.Name, reason),
		Attempts: readTries, AutomationID: a.ID, EventID: ev.ID,
	}
	told := &eventbus.OutboxEvent{ID: ids.New(), Topic: TopicEventSkipped, Payload: EventSkippedEvent{
		WorkspaceID: a.WorkspaceID, AutomationID: a.ID, Name: a.Name, EventID: ev.ID, EventTopic: ev.Topic,
	}}
	if errors.Is(cause, errReplayUnheard) {
		told, letter.Attempts = nil, 1
	}
	if err := h.cfg.Runs.Skip(ctx, run, ev, letter, told); err != nil {
		return err
	}
	h.log.Warn("an automation skipped an event", "automation_id", a.ID, "topic", ev.Topic, "event_id", ev.ID, "error", cause)
	return nil
}

// deliverBatch delivers events in order, skipping those the automation doesn't hear past the cursor.
// passDone means every event was delivered or skipped.
func (h *DialinHandler) deliverBatch(ctx context.Context, c *automationConn, a *Automation, events []LogEvent) passEnd {
	for _, ev := range events {
		// Someone waits on a run by hand, so it goes before the events still to come.
		if !h.takeByHand(ctx, c) {
			return passClosed
		}
		// Re-read per event: a disable or archive mid-batch must hold even if the host never stops its worker.
		now, runs := h.running(ctx, c.id)
		if !runs {
			return passFailed
		}
		hears, err := h.hears(ctx, a, &ev)
		if errors.Is(err, ErrUnreadable) || errors.Is(err, errReplayUnheard) {
			if err := h.skip(ctx, a, ev, err); err != nil {
				h.log.Warn("skip an event failed", "automation_id", c.id, "topic", ev.Topic, "event_id", ev.ID, "error", err)
				return passFailed
			}
			continue
		}
		if err != nil {
			h.log.Error("an automation waits at an event the server cannot tell it may hear", "automation_id", c.id, "topic", ev.Topic, "event_id", ev.ID, "error", err)
			return passFailed
		}
		if !hears {
			if err := h.cfg.Cursors.Set(ctx, c.id, Cursor{CreatedAt: ev.CreatedAt, ID: ev.ID}); err != nil {
				h.log.Warn("persist automation cursor failed", "automation_id", c.id, "error", err)
				return passFailed
			}
			continue
		}
		// Without the stored steps a redelivery would repeat their side effects, so a failed read waits for the next pass.
		steps, err := h.doneSteps(ctx, c.id, ev.ID)
		if err != nil {
			h.log.Warn("load automation steps failed", "automation_id", c.id, "event_id", ev.ID, "error", err)
			return passFailed
		}
		// A secret replaced after a leak, or a changed setting, holds from the next event and not from the next reconnect.
		if err := h.sayHello(ctx, c, now); err != nil {
			h.log.Warn("automation hello send failed", "automation_id", c.id, "error", err)
			return passClosed
		}
		if !h.deliverOne(ctx, c, ev, steps) {
			return passClosed
		}
	}
	return passDone
}

// hears reports whether a hears ev, and leaves in ev the payload it hears: one that happened in its workspace or is
// instance-level, and whose subject its creator may read and its scopes cover. A shipped default has no creator and hears its workspace.
func hears(ctx context.Context, scope EventScope, audience EventAudience, a *Automation, ev *LogEvent) (bool, error) {
	in, err := inScope(ctx, scope, a.WorkspaceID, *ev)
	if err != nil || !in || audience == nil || a.CreatedBy == "" {
		return in, err
	}
	shown, ok, err := audience.Shown(ctx, a.CreatedBy, a.Scopes, *ev)
	if err != nil {
		return false, fmt.Errorf("read what the automation's creator may see: %w", err)
	}
	// A check cut short by the closing connection says no; the event stays for the next one.
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if ok {
		ev.Payload = shown
	}
	return ok, nil
}

// inScope reports whether ev happened in workspaceID or is instance-level; a members-only event, and a message no
// member wrote, reach no automation.
func inScope(ctx context.Context, scope EventScope, workspaceID string, ev LogEvent) (bool, error) {
	if !json.Valid(ev.Payload) {
		return false, fmt.Errorf("%w: it is not JSON", ErrUnreadable)
	}
	if eventbus.MembersOnly(ev.Payload) || strangerMessage(ev.Payload) {
		return false, nil
	}
	if scope == nil {
		return true, nil
	}
	workspaceIDs, every, err := scope.Workspaces(ctx, ev.Topic, ev.Payload)
	if err != nil {
		return false, err
	}
	return every || slices.Contains(workspaceIDs, workspaceID), nil
}

// strangerMessage is a message event whose message no member wrote, mailed in or imported, so no automation acts on it.
func strangerMessage(payload []byte) bool {
	var p struct {
		Message struct {
			AuthorKind string `json:"author_kind"`
			Via        string `json:"via"`
		} `json:"message"`
	}
	return json.Unmarshal(payload, &p) == nil && fence.StrangerMessage(p.Message.AuthorKind, p.Message.Via)
}

// running is the automation as it is now, and whether it still runs.
func (h *DialinHandler) running(ctx context.Context, automationID string) (*Automation, bool) {
	a, err := h.cfg.Repo.Get(ctx, automationID)
	return a, err == nil && a.Runs()
}

// ensureCursor writes a row even if zero, so a later connect never mistakes itself for the first (ADR 0046).
func (h *DialinHandler) ensureCursor(ctx context.Context, automationID string) error {
	_, ok, err := h.cfg.Cursors.Get(ctx, automationID)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	return h.SkipBacklog(ctx, automationID)
}

// keepPlace stores how far the connection before c had read, as c's code may follow something new: it hears of a new topic
// from then on, not from where a quiet cursor was left (ADR 0046).
func (h *DialinHandler) keepPlace(ctx context.Context, c *automationConn) {
	h.storePlace(ctx, c.id, h.tail.follow(c))
}

func (h *DialinHandler) storePlace(ctx context.Context, automationID string, at Cursor) {
	if at.ID == "" {
		return
	}
	if err := h.cfg.Cursors.Move(ctx, automationID, at); err != nil {
		h.log.Warn("persist automation cursor failed", "automation_id", automationID, "error", err)
	}
}

// SkipBacklog moves the automation's cursor to the newest event, so nothing published before now is delivered.
func (h *DialinHandler) SkipBacklog(ctx context.Context, automationID string) error {
	latest, _, err := h.cfg.EventLog.Latest(ctx)
	if err != nil {
		return err
	}
	return h.cfg.Cursors.Move(ctx, automationID, latest)
}

// deliverOne sends one event, blocking until its run resolves; false means the connection is closing.
func (h *DialinHandler) deliverOne(ctx context.Context, c *automationConn, ev LogEvent, steps map[string]json.RawMessage) bool {
	a := &activeRun{
		id:         ids.New(),
		eventTopic: ev.Topic,
		eventID:    ev.ID,
		cursor:     Cursor{CreatedAt: ev.CreatedAt, ID: ev.ID},
		startedAt:  time.Now().UTC(),
		done:       make(chan struct{}),
	}
	return h.deliver(ctx, c, a, ev.HeldTo, Frame{Type: FrameEvent, RunID: a.id, EventID: ev.ID, Topic: ev.Topic, Payload: ev.Payload, Steps: steps})
}

// deliver sends the frame that starts a run, its automation's calls held to heldTo, and blocks until the run resolves;
// false means the connection is closing.
func (h *DialinHandler) deliver(ctx context.Context, c *automationConn, a *activeRun, heldTo []string, frame Frame) bool {
	c.setActive(a)
	h.hold(c.id, heldTo)
	if err := h.sendFrame(ctx, c, frame); err != nil {
		h.log.Warn("run send failed", "automation_id", c.id, "type", frame.Type, "error", err)
		h.unsent(c)
		return false
	}
	timer := time.NewTimer(h.cfg.MaxRunLength)
	defer timer.Stop()
	select {
	case <-a.done:
		// Going on past an event whose run was cut off would move the cursor over it, and lose it.
		return a.settled
	case <-ctx.Done():
		// The read loop records a run it finds; one started by hand as it ended is still there, with someone waiting on it.
		if a.byHand {
			h.unsent(c)
		}
		return false
	case <-timer.C:
		h.endOverlongRun(ctx, c, a)
		return false
	}
}

// unsent drops a run whose connection closed under it, unless the read loop recorded it: its event comes again, and a run
// by hand is stored as cut off.
func (h *DialinHandler) unsent(c *automationConn) {
	cut := c.detachActiveAny()
	if cut == nil || !cut.byHand {
		h.letGo(c.id)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.recordRun(ctx, c.id, cut, RunOutcomeCrash, "connection closed", "")
}

// endOverlongRun fails a run past MaxRunLength, advancing past its event so it isn't delivered again, and drops the
// connection so the SDK stops the handler.
func (h *DialinHandler) endOverlongRun(ctx context.Context, c *automationConn, a *activeRun) {
	if _, err := c.detachActive(a.id); err == nil {
		h.recordRun(ctx, c.id, a, RunOutcomeFailure, fmt.Sprintf("run went past %s", h.cfg.MaxRunLength), "")
	}
	h.log.Warn("automation run went past its length cap", "automation_id", c.id, "run_id", a.id)
	_ = c.ws.Close(websocket.StatusPolicyViolation, "run went past its length cap") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
}

// sendFrame writes one frame under the write timeout; writeMu serializes the delivery loop and the hello handshake.
func (h *DialinHandler) sendFrame(ctx context.Context, c *automationConn, f Frame) error {
	ctx, cancel := context.WithTimeout(ctx, h.cfg.WriteTimeout)
	defer cancel()
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return wsjson.Write(ctx, c.ws, f)
}

func (h *DialinHandler) removeConn(c *automationConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[c.id] == c {
		delete(h.conns, c.id)
	}
}

func (c *automationConn) setActive(a *activeRun) {
	c.runMu.Lock()
	c.active = a
	c.runMu.Unlock()
}

// touchActive records the automation's own reported start time for the
// named run; a run_started for anything else is a protocol violation.
func (c *automationConn) touchActive(runID string) error {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.active == nil || c.active.id != runID {
		return fmt.Errorf("%w: run_started for unknown run %s", apperrs.ErrInvalid, runID)
	}
	c.active.startedAt = time.Now().UTC()
	return nil
}

// activeEvent is the event id of the named run in flight; a step for anything else is a protocol violation.
func (c *automationConn) activeEvent(runID string) (string, error) {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.active == nil || c.active.id != runID {
		return "", fmt.Errorf("%w: a step of unknown run %s", apperrs.ErrInvalid, runID)
	}
	return c.active.eventID, nil
}

func (c *automationConn) appendActiveLog(runID, chunk string) error {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.active == nil || c.active.id != runID {
		return fmt.Errorf("%w: run_log for unknown run %s", apperrs.ErrInvalid, runID)
	}
	c.active.logs = appendCappedLog(c.active.logs, chunk)
	return nil
}

// detachActive clears and returns the active run if it matches runID, or an
// error if a terminal frame references anything else.
func (c *automationConn) detachActive(runID string) (*activeRun, error) {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.active == nil || c.active.id != runID {
		return nil, fmt.Errorf("%w: run report for unknown run %s", apperrs.ErrInvalid, runID)
	}
	a := c.active
	c.active = nil
	return a, nil
}

// detachActiveAny clears and returns whatever run is active, used on disconnect with no report to match against.
func (c *automationConn) detachActiveAny() *activeRun {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	a := c.active
	c.active = nil
	return a
}
