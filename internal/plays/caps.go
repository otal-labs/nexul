package plays

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Topics the caps publish (ADR 0242).
const (
	TopicCapsUpdated    = "auto_play.caps_updated"
	TopicCapCrossed     = "auto_play.cap_crossed"
	TopicBreakerTripped = "auto_play.breaker_tripped"
	TopicBreakerReset   = "auto_play.breaker_reset"
)

// Bounds on the caps a workspace may set; 0 switches each off.
const (
	MaxMonthlyRuns = 100000
	MinBreakerRuns = 2
	MaxBreakerRuns = 50
	// breakerWindow is how far back a loop breaker counts a play's automatic runs on one target.
	breakerWindow = 24 * time.Hour
	// noticePercent is the share of the monthly cap at which whoever set it hears it is near.
	noticePercent       = 80
	maxBreakerErrorText = 200
)

// RunCaps are a workspace's caps on automatic runs, counted in runs started, never in money (ADR 0242); 0 is off.
type RunCaps struct {
	WorkspaceID string `json:"workspace_id"`
	// MonthlyRuns caps the automatic runs the workspace starts in a calendar month, UTC.
	MonthlyRuns int `json:"monthly_runs" jsonschema:"Automatic runs the workspace may start per calendar month in UTC; 0 for no cap."`
	// BreakerRuns trips a play's loop breaker on a target once it started this many automatic runs there in 24 hours,
	// or its last two there failed with the same error.
	BreakerRuns int `json:"breaker_runs" jsonschema:"Automatic runs one play may start on one target in 24 hours before its loop breaker trips; 0 for no breaker."`
	// UsedThisMonth counts the automatic runs started since MonthStart; read, never stored.
	UsedThisMonth int       `json:"used_this_month" jsonschema:"Automatic runs started since month_start."`
	MonthStart    time.Time `json:"month_start" jsonschema:"The start of the calendar month the cap counts, UTC."`
	UpdatedBy     string    `json:"updated_by" jsonschema:"Who last set the caps; they hear when the month's runs near the cap."`
}

// RunCapsPatch names the caps to change; a nil field keeps its value.
type RunCapsPatch struct {
	MonthlyRuns *int `json:"monthly_runs"`
	BreakerRuns *int `json:"breaker_runs"`
}

// CapCrossedEvent is the auto_play.cap_crossed payload: a workspace's automatic runs this month reached a share of its cap.
type CapCrossedEvent struct {
	WorkspaceID string    `json:"workspace_id"`
	MonthlyRuns int       `json:"monthly_runs" jsonschema:"The monthly cap."`
	Used        int       `json:"used" jsonschema:"Automatic runs started this month, the one that crossed included."`
	Percent     int       `json:"percent" jsonschema:"80 as the month nears the cap, 100 once it reaches it and further automatic runs are refused."`
	MonthStart  time.Time `json:"month_start"`
	People      []string  `json:"people" jsonschema:"Who hears of it: whoever last set the caps while they may still change them; empty leaves it to the instance's Owners."`
}

// Breaker is one play's loop breaker on one target; tripped, it stops the play's automatic runs there until a person
// resets it, while runs people start go ahead.
type Breaker struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	ProjectID   string     `json:"project_id"`
	PlayID      string     `json:"play_id"`
	PlayLabel   string     `json:"play_label"`
	TargetType  TargetType `json:"target_type" enum:"ticket,doc,stack"`
	TargetID    string     `json:"target_id"`
	Tripped     bool       `json:"tripped"`
	Reason      string     `json:"reason" jsonschema:"Why it tripped, such as 5 automatic runs in 24 hours."`
	TrippedAt   time.Time  `json:"tripped_at"`
	ResetBy     string     `json:"reset_by" jsonschema:"Who reset it last; empty until someone has."`
	ResetAt     *time.Time `json:"reset_at"`
}

// CapsRepo persists the caps and the breakers, and counts the queue's started runs they read.
type CapsRepo interface {
	// RunCaps returns workspaceID's caps, all 0 when it never set any.
	RunCaps(ctx context.Context, workspaceID string) (RunCaps, error)
	// SetRunCaps saves caps; a breaker switched off un-trips the workspace's breakers in the same write.
	SetRunCaps(ctx context.Context, caps RunCaps, at time.Time, evts ...eventbus.OutboxEvent) error
	// NoteCapCrossed writes evt once per month and share: only when no notice of percent or more went out since monthStart.
	NoteCapCrossed(ctx context.Context, workspaceID string, percent int, monthStart time.Time, evt eventbus.OutboxEvent) error
	// CountStarted counts workspaceID's queued runs that started at or after since.
	CountStarted(ctx context.Context, workspaceID string, since time.Time) (int, error)
	// CountStartedOnTarget counts playID's queued runs on the target that started at or after since.
	CountStartedOnTarget(ctx context.Context, playID string, targetType TargetType, targetID string, since time.Time) (int, error)
	// LastStartedOutcomes returns the state and error of playID's newest two queued runs on the target started at or after since.
	LastStartedOutcomes(ctx context.Context, playID string, targetType TargetType, targetID string, since time.Time) ([]Trail, error)
	// GetBreaker returns playID's breaker on the target, ErrNotFound when it never tripped there.
	GetBreaker(ctx context.Context, playID string, targetType TargetType, targetID string) (*Breaker, error)
	GetBreakerByID(ctx context.Context, id string) (*Breaker, error)
	ListTrippedBreakers(ctx context.Context, targetType TargetType, targetID string) ([]*Breaker, error)
	SaveBreaker(ctx context.Context, b *Breaker, evts ...eventbus.OutboxEvent) error
}

// monthStart is the first instant of t's calendar month in UTC.
func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// GetRunCaps returns a workspace's caps with this month's count (autoplays:read).
func (r *Runner) GetRunCaps(ctx context.Context, workspaceID string) (RunCaps, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if err := r.requireWorkspace(ctx, workspaceID, permissions.AutoplaysRead); err != nil {
		return RunCaps{}, err
	}
	return r.readCaps(ctx, workspaceID)
}

func (r *Runner) readCaps(ctx context.Context, workspaceID string) (RunCaps, error) {
	caps, err := r.queue.RunCaps(ctx, workspaceID)
	if err != nil {
		return RunCaps{}, fmt.Errorf("get the run caps of workspace %s: %w", workspaceID, err)
	}
	caps.WorkspaceID, caps.MonthStart = workspaceID, monthStart(r.now())
	caps.UsedThisMonth, err = r.queue.CountStarted(ctx, workspaceID, caps.MonthStart)
	if err != nil {
		return RunCaps{}, fmt.Errorf("count the automatic runs of workspace %s: %w", workspaceID, err)
	}
	return caps, nil
}

// SetRunCaps changes a workspace's caps (workspaces:write); a raised cap lets refused work queue again as it recurs.
func (r *Runner) SetRunCaps(ctx context.Context, workspaceID string, patch RunCapsPatch) (RunCaps, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if err := r.requireWorkspace(ctx, workspaceID, permissions.WorkspacesWrite); err != nil {
		return RunCaps{}, err
	}
	if patch.MonthlyRuns == nil && patch.BreakerRuns == nil {
		return RunCaps{}, fmt.Errorf("%w: send monthly_runs, breaker_runs, or both", apperrs.ErrInvalid)
	}
	if m := patch.MonthlyRuns; m != nil && (*m < 0 || *m > MaxMonthlyRuns) {
		return RunCaps{}, fmt.Errorf("%w: monthly_runs is 0 for no cap, or 1 to %d", apperrs.ErrInvalid, MaxMonthlyRuns)
	}
	if b := patch.BreakerRuns; b != nil && *b != 0 && (*b < MinBreakerRuns || *b > MaxBreakerRuns) {
		return RunCaps{}, fmt.Errorf("%w: breaker_runs is 0 for no breaker, or %d to %d", apperrs.ErrInvalid, MinBreakerRuns, MaxBreakerRuns)
	}
	defer r.changingCaps.Take(workspaceID)()
	caps, err := r.queue.RunCaps(ctx, workspaceID)
	if err != nil {
		return RunCaps{}, fmt.Errorf("get the run caps of workspace %s: %w", workspaceID, err)
	}
	caps.WorkspaceID, caps.UpdatedBy = workspaceID, identity.ActorID(ctx)
	if patch.MonthlyRuns != nil {
		caps.MonthlyRuns = *patch.MonthlyRuns
	}
	if patch.BreakerRuns != nil {
		caps.BreakerRuns = *patch.BreakerRuns
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCapsUpdated, Payload: caps}
	if err := r.queue.SetRunCaps(ctx, caps, r.now().UTC(), evt); err != nil {
		return RunCaps{}, fmt.Errorf("set the run caps of workspace %s: %w", workspaceID, err)
	}
	r.Kick()
	return r.readCaps(ctx, workspaceID)
}

func (r *Runner) requireWorkspace(ctx context.Context, workspaceID string, action permissions.Action) error {
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if r.queue == nil {
		return fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	return allowed(ctx, r.perm, identity.ActorID(ctx), workspaceID, action, "", "", fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action))
}

// capCheck is what the caps decided for one queued run: why it may not start, or the count its start crosses from.
type capCheck struct {
	refused string
	caps    RunCaps
	used    int
}

// checkCaps reads the caps for a run at the front of the queue; an error holds the run, so a cap never fails open.
func (r *Runner) checkCaps(ctx context.Context, it *QueueItem, now time.Time) (capCheck, error) {
	caps, err := r.queue.RunCaps(ctx, it.WorkspaceID)
	if err != nil {
		return capCheck{}, fmt.Errorf("get the run caps of workspace %s: %w", it.WorkspaceID, err)
	}
	c := capCheck{caps: caps}
	if caps.MonthlyRuns > 0 {
		start := monthStart(now)
		if c.used, err = r.queue.CountStarted(ctx, it.WorkspaceID, start); err != nil {
			return capCheck{}, fmt.Errorf("count the automatic runs of workspace %s: %w", it.WorkspaceID, err)
		}
		if c.used >= caps.MonthlyRuns {
			c.refused = fmt.Sprintf("the workspace's cap of %d automatic runs a month is reached; it counts again from %s, "+
				"or someone who can change the workspace raises it under Agent, Limits", caps.MonthlyRuns, start.AddDate(0, 1, 0).Format("2 January"))
			return c, nil
		}
	}
	if caps.BreakerRuns > 0 {
		c.refused, err = r.checkBreaker(ctx, it, caps.BreakerRuns, now)
	}
	return c, err
}

// checkBreaker trips or reads it's play's loop breaker on its target and says why it stops the run, "" when it doesn't.
func (r *Runner) checkBreaker(ctx context.Context, it *QueueItem, limit int, now time.Time) (string, error) {
	b, err := r.queue.GetBreaker(ctx, it.PlayID, it.TargetType, it.TargetID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", fmt.Errorf("get the loop breaker of play %s on %s %s: %w", it.PlayID, it.TargetType, it.TargetID, err)
	}
	if b != nil && b.Tripped {
		return breakerText(b), nil
	}
	since := now.Add(-breakerWindow)
	if b != nil && b.ResetAt != nil && b.ResetAt.After(since) {
		since = *b.ResetAt
	}
	why, err := r.loopReason(ctx, it, limit, since)
	if err != nil || why == "" {
		return "", err
	}
	if b == nil {
		b = &Breaker{ID: ids.New(), WorkspaceID: it.WorkspaceID, ProjectID: it.ProjectID, PlayID: it.PlayID, TargetType: it.TargetType, TargetID: it.TargetID}
	}
	b.PlayLabel, b.Tripped, b.Reason, b.TrippedAt = it.PlayLabel, true, why, now
	if err := r.queue.SaveBreaker(ctx, b, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicBreakerTripped, Payload: *b}); err != nil {
		return "", fmt.Errorf("trip the loop breaker of play %s on %s %s: %w", it.PlayID, it.TargetType, it.TargetID, err)
	}
	return breakerText(b), nil
}

// loopReason says why it's play looks stuck on its target since since: too many runs, or the same failure twice.
func (r *Runner) loopReason(ctx context.Context, it *QueueItem, limit int, since time.Time) (string, error) {
	n, err := r.queue.CountStartedOnTarget(ctx, it.PlayID, it.TargetType, it.TargetID, since)
	if err != nil {
		return "", fmt.Errorf("count the automatic runs of play %s on %s %s: %w", it.PlayID, it.TargetType, it.TargetID, err)
	}
	if n >= limit {
		return fmt.Sprintf("%d automatic runs in 24 hours", n), nil
	}
	last, err := r.queue.LastStartedOutcomes(ctx, it.PlayID, it.TargetType, it.TargetID, since)
	if err != nil {
		return "", fmt.Errorf("read the last runs of play %s on %s %s: %w", it.PlayID, it.TargetType, it.TargetID, err)
	}
	if len(last) == 2 && last[0].State == TrailFailed && last[1].State == TrailFailed && sameFailure(last[0].LastError, last[1].LastError) {
		return "its last two automatic runs failed the same way: " + clip(last[0].LastError, maxBreakerErrorText), nil
	}
	return "", nil
}

// sameFailure compares two errors without their numbers and anything from " (" on, which carry ids and reset times.
func sameFailure(a, b string) bool {
	a, b = failureShape(a), failureShape(b)
	return a != "" && a == b
}

func failureShape(s string) string {
	if i := strings.Index(s, " ("); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return -1
		}
		return r
	}, s))
}

func breakerText(b *Breaker) string {
	return fmt.Sprintf("the loop breaker stopped %s on this %s (%s); reset it under Plays on the %s to let it start by itself again",
		b.PlayLabel, b.TargetType, b.Reason, b.TargetType)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// noticeCap tells whoever set the monthly cap, once a month per share, that used runs reached 80 percent of it or all
// of it; they no longer holding workspaces:write leaves the notice to the instance's Owners.
func (r *Runner) noticeCap(ctx context.Context, workspaceID string, caps RunCaps, used int, now time.Time) {
	limit := caps.MonthlyRuns
	percent := 0
	if limit > 0 && used*100 >= limit*noticePercent {
		percent = noticePercent
	}
	if limit > 0 && used >= limit {
		percent = 100
	}
	if percent == 0 {
		return
	}
	people := []string{}
	checked, unread := permissions.WithUnread(ctx)
	if caps.UpdatedBy != "" && r.perm.HasPermission(checked, caps.UpdatedBy, workspaceID, permissions.WorkspacesWrite, "", "") {
		people = append(people, caps.UpdatedBy)
	}
	// The notice goes out once a month, so it waits for the next run rather than leave out who set the cap.
	if err := unread(); err != nil {
		r.log.Error("plays: read who the cap notice is for", "workspace", workspaceID, "error", err)
		return
	}
	start := monthStart(now)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCapCrossed, Payload: CapCrossedEvent{
		WorkspaceID: workspaceID, MonthlyRuns: limit, Used: used, Percent: percent, MonthStart: start, People: people,
	}}
	if err := r.queue.NoteCapCrossed(ctx, workspaceID, percent, start, evt); err != nil {
		r.log.Error("plays: record the cap notice", "workspace", workspaceID, "error", err)
	}
}

// trippedBreakers returns the target's tripped breakers on plays the caller can see.
func (r *Runner) trippedBreakers(ctx context.Context, workspaceID string, targetType TargetType, targetID string) ([]*Breaker, error) {
	list, err := r.queue.ListTrippedBreakers(ctx, targetType, targetID)
	if err != nil {
		return nil, fmt.Errorf("list the loop breakers on %s %s: %w", targetType, targetID, err)
	}
	playIDs := make([]string, 0, len(list))
	for _, b := range list {
		playIDs = append(playIDs, b.PlayID)
	}
	sees, err := playsWith(ctx, r.perm, identity.ActorID(ctx), workspaceID, permissions.PlaysRead, playIDs)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(b *Breaker) bool { return !sees[b.PlayID] }), nil
}

// ResetBreaker lets a tripped breaker's play start by itself on its target again; its ticket's developer or an
// autoplays:write holder may.
func (r *Runner) ResetBreaker(ctx context.Context, id string) (*Breaker, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: breaker id is required", apperrs.ErrInvalid)
	}
	if r.queue == nil {
		return nil, fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	b, err := r.queue.GetBreakerByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get loop breaker %s: %w", id, err)
	}
	f, workspaceID, err := r.queueTarget(ctx, b.TargetType, b.TargetID)
	if err != nil {
		return nil, err
	}
	actor := identity.ActorID(ctx)
	err = permissions.Told(ctx, func(ctx context.Context) error {
		reads, err := r.readsTarget(ctx, workspaceID, b.TargetType, f)
		if err != nil {
			return err
		}
		if !reads || !r.perm.HasPermission(ctx, actor, workspaceID, permissions.PlaysRead, resourceTypePlay, b.PlayID) {
			return fmt.Errorf("get loop breaker %s: %w", id, apperrs.ErrNotFound)
		}
		if (actor == "" || actor != f.Developer) && !r.perm.HasPermission(ctx, actor, workspaceID, permissions.AutoplaysWrite, "", "") {
			return fmt.Errorf("%w: only the ticket's developer or an %s holder can reset a loop breaker", apperrs.ErrForbidden, permissions.AutoplaysWrite)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !b.Tripped {
		return nil, fmt.Errorf("%w: the loop breaker of %s here is not tripped", apperrs.ErrConflict, b.PlayLabel)
	}
	now := r.now().UTC()
	b.Tripped, b.ResetBy, b.ResetAt = false, actor, &now
	if err := r.queue.SaveBreaker(ctx, b, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicBreakerReset, Payload: *b}); err != nil {
		return nil, fmt.Errorf("reset loop breaker %s: %w", id, err)
	}
	r.Kick()
	return b, nil
}

// warnTripped tells whoever pressed a play whose breaker is tripped on the target, in its thread, that their run goes
// ahead while its automatic runs stay stopped; the text, or "" when no breaker is tripped.
func (r *Runner) warnTripped(ctx context.Context, trail *Trail) string {
	if r.queue == nil {
		return ""
	}
	b, err := r.queue.GetBreaker(ctx, trail.PlayID, trail.TargetType, trail.TargetID)
	if err != nil || !b.Tripped {
		return ""
	}
	text := fmt.Sprintf("The loop breaker on %s here is tripped (%s). This run you started goes ahead; automatic runs stay stopped until someone resets it under Plays.", b.PlayLabel, b.Reason)
	if err := r.threads.PostSystemMessage(ctx, trail.ConversationID, trail.StarterID, text); err != nil {
		r.log.Error("plays: post the tripped breaker's warning", "trail", trail.ID, "error", err)
	}
	return text
}

// AskCaps is the server's seam for chat's agent-to-agent asks (ADR 0302): the caps and this month's count, which
// includes the asks people agreed to, unchecked since the ask's own use-case checks its caller.
func (r *Runner) AskCaps(ctx context.Context, workspaceID string) (monthly, breaker, used int, err error) {
	caps, err := r.readCaps(ctx, workspaceID)
	return caps.MonthlyRuns, caps.BreakerRuns, caps.UsedThisMonth, err
}
