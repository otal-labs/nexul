package dns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// TrialWindow is the default time a person has to confirm a change on trial; the instance setting may lengthen it.
const TrialWindow = 60 * time.Second

// The bounds of the window an Owner may set: long enough to reach a browser, short enough to bound a lockout.
const (
	MinTrialWindow = 30 * time.Second
	MaxTrialWindow = 900 * time.Second
)

// TrialSettings is the instance's switch for changes on trial (ADR 0299); off by default.
type TrialSettings struct {
	Enabled       bool      `json:"enabled"`
	WindowSeconds int       `json:"window_seconds"`
	UpdatedBy     string    `json:"updated_by,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
}

// GetTrialSettings returns whether creates go on trial and for how long.
func (s *Service) GetTrialSettings(ctx context.Context) (TrialSettings, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return TrialSettings{}, err
	}
	return s.repo.GetTrialSettings(ctx)
}

var (
	errTrialSettingsOnOwnDevice = fmt.Errorf("%w: an Owner changes this from their own browser session", apperrs.ErrForbidden)
	errConfirmTrialOnOwnDevice  = fmt.Errorf("%w: a person confirms a change in the web or phone app, signed in as themselves", apperrs.ErrForbidden)
)

// SetTrialSettings turns changes on trial on or off. Only an Owner on their own device may: it decides whether
// agents' creates stay. Switching off keeps every trial still in its window, as if that Owner had confirmed each one.
func (s *Service) SetTrialSettings(own identity.OwnDevice, in TrialSettings) (TrialSettings, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return TrialSettings{}, err
	}
	a, _ := identity.ActorFromCtx(ctx)
	if in.WindowSeconds == 0 {
		in.WindowSeconds = int(TrialWindow.Seconds())
	}
	w := time.Duration(in.WindowSeconds) * time.Second
	if w < MinTrialWindow || w > MaxTrialWindow {
		return TrialSettings{}, fmt.Errorf("%w: the window is 30 to 900 seconds", apperrs.ErrInvalid)
	}
	out := TrialSettings{Enabled: in.Enabled, WindowSeconds: in.WindowSeconds, UpdatedBy: a.ID, UpdatedAt: s.now().UTC()}
	changed := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTrialSettingsChanged, Payload: TrialSettingsChangedEvent{Enabled: out.Enabled, WindowSeconds: out.WindowSeconds, ActorID: a.ID}}
	if err := s.repo.SaveTrialSettings(ctx, out, changed); err != nil {
		return TrialSettings{}, fmt.Errorf("save trial settings: %w", err)
	}
	return out, nil
}

// trialWindow is how long a create made now stays on trial; zero when the instance has trials off.
func (s *Service) trialWindow(ctx context.Context, asked bool) (time.Duration, error) {
	if !asked {
		return 0, nil
	}
	st, err := s.repo.GetTrialSettings(ctx)
	if err != nil {
		return 0, fmt.Errorf("read trial settings: %w", err)
	}
	if !st.Enabled {
		return 0, nil
	}
	return time.Duration(st.WindowSeconds) * time.Second, nil
}

// trialIdle is the revert loop's longest sleep with nothing pending; a new trial's commit wakes it sooner.
const trialIdle = time.Hour

// trialRetry is the loop's wait after a revert failed, so a provider outage is retried without spinning.
const trialRetry = 30 * time.Second

// trialGiveUp is how long past its deadline a failing revert is retried before the trial ends as failed.
const trialGiveUp = time.Hour

// Trial states: pending and reverting are open, the other three are final.
const (
	TrialPending   = "pending"
	TrialReverting = "reverting"
	TrialConfirmed = "confirmed"
	TrialReverted  = "reverted"
	TrialFailed    = "failed"
)

// What a revert removes, as RemoveOnTrial names it.
const (
	TrialExposure = "exposure"
	TrialGateway  = "gateway"
)

// Trial is a gateway or exposure created on trial: at Deadline it is removed unless a person confirmed it. Before the
// change neither object existed, so removing the ids it names restores the previous state exactly.
type Trial struct {
	ID         string `json:"id"`
	GatewayID  string `json:"gateway_id,omitempty"`
	ExposureID string `json:"exposure_id,omitempty"`
	// KeepRecord is set when the exposure adopted a DNS record that existed before it, for the audit row to say it stayed.
	KeepRecord bool `json:"-"`
	// KeepStack is set when the gateway's backing stack existed before it; the revert leaves it.
	KeepStack bool `json:"-"`
	// PrevRoute is the tunnel route the hostname had before the exposure, as encodeRoute stores it; the revert puts it back.
	PrevRoute string `json:"-"`
	// Removed lists what the revert has deleted so far, stored with each delete so a restart still knows.
	Removed   string    `json:"-"`
	Label     string    `json:"label"`
	ActorID   string    `json:"actor_id,omitempty"`
	State     string    `json:"state"`
	Deadline  time.Time `json:"deadline"`
	SettledBy string    `json:"settled_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// Left names what a failed revert left in place, for the person deciding to retry it or keep it.
	Left []string `json:"left,omitempty"`
}

// TrialChangedEvent is the dns.trial_changed payload.
type TrialChangedEvent struct {
	TrialID    string    `json:"trial_id"`
	GatewayID  string    `json:"gateway_id,omitempty"`
	ExposureID string    `json:"exposure_id,omitempty"`
	Label      string    `json:"label,omitempty"`
	Deadline   time.Time `json:"deadline"`
	Action     string    `json:"action" enum:"pending,reverting,confirmed,reverted,failed" jsonschema:"What became of the change; reverting is a failed revert someone had tried again."`
}

// TopicTrialChanged is published when a change goes on trial, is confirmed, is reverted, or its revert failed or is tried again.
const TopicTrialChanged = "dns.trial_changed"

// TopicTrialSettingsChanged is trials switched on or off for the instance, or given another window.
const TopicTrialSettingsChanged = "dns.trial_settings_changed"

// TrialSettingsChangedEvent is the dns.trial_settings_changed payload.
type TrialSettingsChangedEvent struct {
	Enabled       bool   `json:"enabled"`
	WindowSeconds int    `json:"window_seconds" jsonschema:"How long a change stays on trial."`
	ActorID       string `json:"actor_id,omitempty"`
}

func (s *Service) trialEvent(t Trial, action string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTrialChanged, Payload: TrialChangedEvent{
		TrialID: t.ID, GatewayID: t.GatewayID, ExposureID: t.ExposureID, Label: t.Label, Deadline: t.Deadline, Action: action,
	}}
}

// newTrial is the trial a create asks for when the instance has trials on as it starts; nil otherwise. The write that
// saves the create decides whether it applies, so a switch flipped off in between starts none.
func (s *Service) newTrial(ctx context.Context, asked bool, gatewayID, exposureID, label string) (*Trial, error) {
	window, err := s.trialWindow(ctx, asked)
	if err != nil || window == 0 {
		return nil, err
	}
	a, _ := identity.ActorFromCtx(ctx)
	now := s.now().UTC()
	return &Trial{
		ID: ids.New(), GatewayID: gatewayID, ExposureID: exposureID, Label: label, ActorID: a.ID,
		State: TrialPending, Deadline: now.Add(window).Truncate(time.Second), CreatedAt: now,
	}, nil
}

// ListTrials returns the changes still on trial or being reverted, and those whose revert failed with what it left,
// soonest deadline first.
func (s *Service) ListTrials(ctx context.Context) ([]*Trial, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	ts, err := s.repo.ListTrialsToShow(ctx)
	if err != nil {
		return nil, fmt.Errorf("list trials: %w", err)
	}
	for _, t := range ts {
		if t.State != TrialFailed {
			continue
		}
		e, g := s.leftBy(ctx, t)
		if e != nil {
			t.Left = append(t.Left, "exposure "+e.Hostname)
		}
		if g != nil {
			t.Left = append(t.Left, "gateway on "+g.Machine)
		}
	}
	return ts, nil
}

// RetryTrial runs a failed revert again: it moves the trial back to reverting, and the revert loop, which that commit
// wakes, removes what is left or ends it failed once more, so a retry and the loop never revert one trial together.
func (s *Service) RetryTrial(ctx context.Context, trialID string) (*Trial, error) {
	if err := s.require(ctx, permissions.DNSDelete); err != nil {
		return nil, err
	}
	if strings.TrimSpace(trialID) == "" {
		return nil, fmt.Errorf("%w: trial id is required", apperrs.ErrInvalid)
	}
	t, err := s.repo.GetTrial(ctx, trialID)
	if err != nil {
		return nil, fmt.Errorf("get trial %s: %w", trialID, err)
	}
	if t.State != TrialFailed {
		return nil, fmt.Errorf("%w: only a change whose revert failed can be retried", apperrs.ErrConflict)
	}
	a, _ := identity.ActorFromCtx(ctx)
	if err := s.repo.SettleTrial(ctx, t.ID, TrialFailed, TrialReverting, a.ID, s.now().UTC(), "dns trial revert retried "+t.ID, s.trialEvent(*t, TrialReverting)); err != nil {
		return nil, fmt.Errorf("retry trial %s: %w", t.ID, err)
	}
	t.State, t.SettledBy = TrialReverting, a.ID
	return t, nil
}

// ConfirmTrial keeps a change on trial, or what a failed revert left, which opens its gateway again. Only a person in their own web or phone session may: a working session is the
// proof the change did not cut the instance off, which a token or an agent cannot give.
func (s *Service) ConfirmTrial(own identity.OwnDevice, trialID string) (*Trial, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	a, _ := identity.ActorFromCtx(ctx)
	if strings.TrimSpace(trialID) == "" {
		return nil, fmt.Errorf("%w: trial id is required", apperrs.ErrInvalid)
	}
	t, err := s.repo.GetTrial(ctx, trialID)
	if err != nil {
		return nil, fmt.Errorf("get trial %s: %w", trialID, err)
	}
	now := s.now().UTC()
	onTrial := t.State == TrialPending && now.Before(t.Deadline)
	if !onTrial && t.State != TrialFailed {
		return nil, fmt.Errorf("%w: this change is no longer on trial", apperrs.ErrConflict)
	}
	if err := s.repo.SettleTrial(ctx, t.ID, t.State, TrialConfirmed, a.ID, now, "dns trial kept "+t.ID, s.trialEvent(*t, "confirmed")); err != nil {
		return nil, fmt.Errorf("confirm trial %s: %w", t.ID, err)
	}
	t.State, t.SettledBy = TrialConfirmed, a.ID
	return t, nil
}

// RunTrialLoop reverts each trial at its deadline; it reads the next deadline from the store, so a restart resumes
// the countdown, and a commit (a new trial or a confirm) wakes it to read again.
func (s *Service) RunTrialLoop(ctx context.Context, commits func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := commits()
		wait, err := s.RevertDueTrials(ctx)
		if err != nil {
			logger.Error("revert dns trials", "error", err)
		}
		if !wake.Sleep(ctx, wait, committed) {
			return
		}
	}
}

// RevertDueTrials removes every unconfirmed change whose deadline passed and returns how long until the next one, or
// until the retry of one that failed. A revert still failing an hour past its deadline ends the trial as failed.
func (s *Service) RevertDueTrials(ctx context.Context) (time.Duration, error) {
	now := s.now().UTC()
	due, err := s.repo.DueTrials(ctx, now)
	if err != nil {
		return trialRetry, fmt.Errorf("list due trials: %w", err)
	}
	var errs []error
	for _, t := range due {
		err := s.revertTrial(ctx, t)
		if err != nil && now.After(t.Deadline.Add(trialGiveUp)) {
			err = s.failTrial(ctx, t, err)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("revert trial %s: %w", t.ID, err))
		}
	}
	next, ok, err := s.repo.NextTrialDeadline(ctx, now)
	if err != nil {
		return trialRetry, errors.Join(append(errs, fmt.Errorf("next trial deadline: %w", err))...)
	}
	wait := trialIdle
	if ok {
		wait = max(next.Sub(now), 0)
	}
	if len(errs) > 0 {
		wait = min(wait, trialRetry)
	}
	return wait, errors.Join(errs...)
}

// revertTrial claims the trial first, so a confirm can no longer win, then removes what the change created and
// nothing else: what existed before it and a gateway something else now routes through stay. A claim whose deletes
// failed stays reverting and is retried.
func (s *Service) revertTrial(ctx context.Context, t *Trial) error {
	if t.State == TrialPending {
		won, err := s.repo.ClaimTrial(ctx, t.ID, s.now().UTC())
		if err != nil || !won {
			return err
		}
	}
	if err := s.removeTrialExposure(ctx, t); err != nil {
		return err
	}
	kept := keptFromBefore(t)
	if t.GatewayID != "" {
		why, err := s.removeTrialGateway(ctx, t)
		if err != nil {
			return err
		}
		if why != "" {
			kept = append(kept, why)
		}
	}
	return s.endRevert(ctx, t, TrialReverted, "kept: "+strings.Join(kept, ", "), len(kept) > 0)
}

// keptFromBefore is what the trial noted at create as existing before it, which no pass of its revert removes; read
// from the trial, so a pass that began after a restart says it too.
func keptFromBefore(t *Trial) []string {
	var kept []string
	if t.KeepRecord {
		kept = append(kept, "its DNS record, which existed before it")
	}
	if t.PrevRoute != "" {
		kept = append(kept, "the tunnel route "+t.Label+" had before it")
	}
	if t.KeepStack {
		kept = append(kept, "the gateway's stack, which existed before it")
	}
	return kept
}

// removeTrialExposure removes the exposure the trial made, unless it is already gone.
func (s *Service) removeTrialExposure(ctx context.Context, t *Trial) error {
	if t.ExposureID == "" {
		return nil
	}
	release, err := s.holdProvider(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	e, err := s.repo.GetExposure(ctx, t.ExposureID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get exposure %s: %w", t.ExposureID, err)
	}
	_, err = s.removeExposure(ctx, e, exposureRemoval{trialID: t.ID, prevRoute: t.PrevRoute})
	return err
}

// endRevert ends a claimed trial with the audit row that says what its revert removed, read back from the trial so a
// pass that began after a restart still names what an earlier pass deleted.
func (s *Service) endRevert(ctx context.Context, t *Trial, state, rest string, withRest bool) error {
	cur, err := s.repo.GetTrial(ctx, t.ID)
	if err != nil {
		return fmt.Errorf("get trial %s: %w", t.ID, err)
	}
	verb, action := "reverted", "reverted"
	if state == TrialFailed {
		verb, action = "revert failed", "failed"
	}
	audit := fmt.Sprintf("dns trial %s %s, created by %s; removed: %s", verb, t.ID, orNone(t.ActorID), orNone(cur.Removed))
	if withRest {
		audit += "; " + rest
	}
	return s.repo.SettleTrial(ctx, t.ID, TrialReverting, state, "", s.now().UTC(), audit, s.trialEvent(*t, action))
}

// failTrial ends a trial whose revert kept failing, so nothing is retried forever: the audit row says what is still
// there and why, and a gateway it left stays closed to new exposures.
func (s *Service) failTrial(ctx context.Context, t *Trial, cause error) error {
	var left []string
	e, g := s.leftBy(ctx, t)
	if e != nil {
		left = append(left, "exposure "+e.ID)
	}
	if g != nil {
		left = append(left, "gateway "+g.ID)
	}
	reason := []rune(cause.Error())
	rest := fmt.Sprintf("left: %s; reason: %s", orNone(strings.Join(left, ", ")), string(reason[:min(len(reason), 300)]))
	return s.endRevert(ctx, t, TrialFailed, rest, true)
}

// leftBy is the exposure and the gateway the trial made that are still there; one that cannot be read counts as gone.
func (s *Service) leftBy(ctx context.Context, t *Trial) (*Exposure, *Gateway) {
	var e *Exposure
	var g *Gateway
	if t.ExposureID != "" {
		e, _ = s.repo.GetExposure(ctx, t.ExposureID) //nolint:errcheck // only names what a failed trial left; one that cannot be read counts as gone, as leftBy says
	}
	if t.GatewayID != "" {
		g, _ = s.repo.GetGateway(ctx, t.GatewayID) //nolint:errcheck // only names what a failed trial left; one that cannot be read counts as gone, as leftBy says
	}
	return e, g
}

func orNone(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

// removeTrialGateway removes the gateway the trial provisioned, or keeps it and says why when an exposure the trial
// did not make routes through it. A stack that existed before the gateway is left.
func (s *Service) removeTrialGateway(ctx context.Context, t *Trial) (string, error) {
	g, err := s.repo.GetGateway(ctx, t.GatewayID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get gateway %s: %w", t.GatewayID, err)
	}
	exps, err := s.repo.ListExposuresByGateway(ctx, t.GatewayID)
	if err != nil {
		return "", fmt.Errorf("list exposures for gateway %s: %w", t.GatewayID, err)
	}
	for _, e := range exps {
		if e.ID != t.ExposureID {
			return fmt.Sprintf("gateway %s, which exposure %s (%s) routes through", g.ID, e.ID, e.Hostname), nil
		}
	}
	if !t.KeepStack {
		if err := s.deprovisionGateway(ctx, g); err != nil {
			return "", err
		}
	}
	evt := s.gatewayEvent(GatewayChangedEvent{GatewayID: g.ID, Kind: g.Kind, DockerNetwork: g.DockerNetwork, Action: "deleted"})
	if err := s.repo.RemoveOnTrial(ctx, t.ID, TrialGateway, g.ID, evt); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", fmt.Errorf("delete gateway %s: %w", g.ID, err)
	}
	return "", nil
}

// openTrialFor is the pending or reverting trial that made the gateway or the exposure, nil when none did.
func (s *Service) openTrialFor(ctx context.Context, gatewayID, exposureID string) (*Trial, error) {
	ts, err := s.repo.ListOpenTrials(ctx)
	if err != nil {
		return nil, fmt.Errorf("list trials: %w", err)
	}
	for _, t := range ts {
		if (gatewayID != "" && t.GatewayID == gatewayID) || (exposureID != "" && t.ExposureID == exposureID) {
			return t, nil
		}
	}
	return nil, nil
}

// revertNow reverts a pending trial at once, for a delete of what it made: what existed before is put back, as at the
// deadline, and the audit row says what went. A trial whose revert is already under way refuses the delete. One that
// fails half way is handed to the revert loop at once, whatever became of the request.
func (s *Service) revertNow(ctx context.Context, t *Trial) error {
	if t == nil {
		return nil
	}
	if t.State != TrialPending {
		return fmt.Errorf("%w: this change on trial is being reverted; it is gone in a moment", apperrs.ErrConflict)
	}
	won, err := s.repo.ClaimTrial(ctx, t.ID, latest(s.now().UTC(), t.Deadline))
	if err != nil {
		return fmt.Errorf("claim trial %s: %w", t.ID, err)
	}
	if !won {
		return fmt.Errorf("%w: this change on trial was kept or reverted a moment ago; read it again", apperrs.ErrConflict)
	}
	t.State = TrialReverting
	if err := s.revertTrial(ctx, t); err != nil {
		return errors.Join(err, s.repo.BringTrialForward(context.WithoutCancel(ctx), t.ID, s.now().UTC()))
	}
	return nil
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// closedGateways is the gateways no new exposure may use: on trial, so they may go, or left by a failed revert.
func (s *Service) closedGateways(ctx context.Context) (map[string]bool, error) {
	gatewayIDs, err := s.repo.ListClosedGatewayIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways on trial: %w", err)
	}
	out := make(map[string]bool, len(gatewayIDs))
	for _, id := range gatewayIDs {
		out[id] = true
	}
	return out, nil
}
