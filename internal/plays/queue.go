package plays

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// QueueStatus is where a matched auto run stands; queued and dispatching wait, the rest are decided.
type QueueStatus string

const (
	QueueQueued      QueueStatus = "queued"
	QueueDispatching QueueStatus = "dispatching"
	QueueStarted     QueueStatus = "started"
	QueueSkipped     QueueStatus = "skipped"
	QueueDidntRun    QueueStatus = "didnt_run"
	QueueCancelled   QueueStatus = "cancelled"
)

// Why a queued item waits; a decided item's reason is a sentence for the ticket instead. A run none of its person's
// computers can take waits under the harness refusal's own reason (unpaired, expired_token, setup_required, offline,
// no_computer_ready), with WaitingOn naming each computer, until one can.
const (
	ReasonOffline    = "offline"
	ReasonTicketBusy = "ticket busy"
	// ReasonOneAtATime is a run waiting while another holding its lock goes: its auto play's own, or a shared resource.
	ReasonOneAtATime = "one at a time"
)

// QueueItem is one match of an auto play's moment on a ticket or doc, or an automation's runPlay call (ADR 0132),
// queued on the person it runs on and kept once decided, so the target shows it.
type QueueItem struct {
	ID            string       `json:"id"`
	WorkspaceID   string       `json:"workspace_id"`
	ProjectID     string       `json:"project_id"`
	TargetType    TargetType   `json:"target_type" enum:"ticket,doc,stack"`
	TargetID      string       `json:"target_id"`
	PlayID        string       `json:"play_id"`
	PlayLabel     string       `json:"play_label"`
	AutoPlayID    string       `json:"auto_play_id" jsonschema:"The auto play whose moment matched; empty for a run an automation queued."`
	AutomationID  string       `json:"automation_id" jsonschema:"The automation whose runPlay queued the run; empty for an auto play's."`
	PersonID      string       `json:"person_id" jsonschema:"Whose computer the run lands on; empty when there was nobody to run it on."`
	RunOn         RunOn        `json:"run_on" enum:"developer,tester,causer,person,computer"`
	Moment        Moment       `json:"moment" enum:"ticket.unblocked,ticket.entered_stage,ticket.created,ticket.developer_set,ticket.tester_set,ticket.test_failed,ticket.ci_failed,ticket.changes_requested,doc.created,doc.changed,stack.service_crashed,stack.service_recovered,stack.error_rate_crossed,stack.deploy_failed,schedule,automation,ticket.assigned"`
	Priority      Level        `json:"priority" enum:"high,normal,low"`
	Status        QueueStatus  `json:"status" enum:"queued,dispatching,started,skipped,didnt_run,cancelled"`
	Reason        string       `json:"reason" jsonschema:"While queued: ticket busy, paused, one at a time, blocked or goal at its limit for a split goal's piece, or why none of its person's computers can take it (unpaired, expired_token, setup_required, offline, no_computer_ready), or empty until first tried. Once skipped or didn't run: why."`
	TrailID       string       `json:"trail_id" jsonschema:"The run's trail once started, or the failed trail of a run that didn't run."`
	Via           Via          `json:"via" enum:"web,mcp,automation,mention"`
	QueuedAt      time.Time    `json:"queued_at"`
	DecidedAt     *time.Time   `json:"decided_at"`
	NotBefore     time.Time    `json:"not_before" jsonschema:"The item is not tried before this; an offline computer or a setup gap is tried again a minute later."`
	ComputerIDs   []string     `json:"computer_ids" deprecated:"true" jsonschema:"Always []: an auto play runs as a person on their order now (ADR 0197)."`
	ComputerID    string       `json:"computer_id" deprecated:"true" jsonschema:"Always empty: an auto play runs as a person on their order now (ADR 0197)."`
	Service       string       `json:"service" jsonschema:"For a stack moment, the service that went down or came back; empty otherwise."`
	OutageID      string       `json:"outage_id" jsonschema:"For a stack moment, the outage it opened or closed; empty otherwise."`
	DeployID      string       `json:"deploy_id" jsonschema:"For stack.deploy_failed, the deploy that failed; empty otherwise."`
	WaitingOn     []PassedOver `json:"waiting_on,omitempty" jsonschema:"While queued, to its person alone: each of their computers and why it cannot take the run. Never in an event, since a computer is its owner's."`
	SweepID       string       `json:"sweep_id" jsonschema:"The scheduled sweep that queued it; empty for a run a moment or an automation queued."`
	SweepPosition int          `json:"sweep_position" jsonschema:"Its place in its sweep, which orders the sweep's runs within one priority."`
	StartBy       *time.Time   `json:"start_by" jsonschema:"A sweep's run starts by this time or is skipped; null for no limit."`
	Repository    string       `json:"repository" jsonschema:"The repository the run works on, as owner/name: the pull request's for a run an automation queued from a git event; empty for the play's own."`
	PullRequest   int          `json:"pull_request" jsonschema:"For a pull request moment, the number of the pull request in repository; 0 otherwise."`
	HeadSHA       string       `json:"head_sha" jsonschema:"For a pull request moment, the head commit it happened on; the run is skipped once the head moves."`
	// Wake is what a pull request moment hands the run: the failing checks or the review's text; never in an event.
	Wake string `json:"-"`
	// LockKey is what the run holds while it goes, from its auto play's one-at-a-time setting; empty when runs may overlap.
	LockKey string `json:"-"`
	// HeldTo are the ask-first tools of the call whose event queued the run; its run is held to them (ADR 0236).
	HeldTo []string `json:"-"`
	// OwnDevice marks a run a person assigned from their own browser session, which may start on a stranger's ticket.
	OwnDevice bool `json:"-"`
	// GoalID is the split goal whose approval queued the run; empty for any other (ADR 0344).
	GoalID string `json:"-"`
	// PipelineRunID is the pipeline whose step the run is; empty for any other (ADR 0391).
	PipelineRunID string `json:"-"`
	// AttemptsID and Attempt are the press of several attempts the run is one of, and its number (ADR 0402).
	AttemptsID string `json:"-"`
	Attempt    int    `json:"-"`
}

// Queue is a target's auto runs as its page shows them: every item newest first, and what stops them.
type Queue struct {
	Items []*QueueItem `json:"items"`
	// Breakers are the target's tripped loop breakers, each stopping one play's automatic runs there (ADR 0242).
	Breakers []*Breaker `json:"breakers"`
}

// QueueResumedEvent is the play.queue_resumed payload, no longer sent (ADR 0214).
type QueueResumedEvent struct {
	WorkspaceID string     `json:"workspace_id"`
	ProjectID   string     `json:"project_id"`
	TargetType  TargetType `json:"target_type" enum:"ticket,doc,stack"`
	TargetID    string     `json:"target_id"`
	ResumedBy   string     `json:"resumed_by"`
	ResumedAt   time.Time  `json:"resumed_at"`
}

// GetQueue returns a target's queue, under the gate of its trails; of a ticket they don't read, the caller's own runs.
func (r *Runner) GetQueue(ctx context.Context, targetType TargetType, targetID string) (*Queue, error) {
	f, workspaceID, err := r.queueTarget(ctx, targetType, targetID)
	if err != nil {
		return nil, err
	}
	targetID = strings.TrimSpace(targetID)
	items, err := r.queue.ListQueueByTarget(ctx, targetType, targetID)
	if err != nil {
		return nil, fmt.Errorf("list the queue of %s %s: %w", targetType, targetID, err)
	}
	items, err = r.seenItems(ctx, workspaceID, items)
	if err != nil {
		return nil, err
	}
	reads, err := r.readsTarget(ctx, workspaceID, targetType, f)
	if err != nil {
		return nil, err
	}
	if !reads {
		return &Queue{Items: items, Breakers: []*Breaker{}}, nil
	}
	breakers, err := r.trippedBreakers(ctx, workspaceID, targetType, targetID)
	if err != nil {
		return nil, err
	}
	return &Queue{Items: items, Breakers: breakers}, nil
}

// QueuePage is one window of a target's queue, how many items it holds in all, and every breaker tripped there.
type QueuePage struct {
	Items    []*QueueItem
	Total    int
	Breakers []*Breaker
}

// PageQueue is one window of GetQueue, the plays the caller sees and whose runs applied in SQL (ADR 0140).
func (r *Runner) PageQueue(ctx context.Context, targetType TargetType, targetID string, w paging.Window) (*QueuePage, error) {
	f, workspaceID, err := r.queueTarget(ctx, targetType, targetID)
	if err != nil {
		return nil, err
	}
	targetID = strings.TrimSpace(targetID)
	queued, err := r.queue.QueuePlaysOnTarget(ctx, targetType, targetID)
	if err != nil {
		return nil, fmt.Errorf("list the plays queued on %s %s: %w", targetType, targetID, err)
	}
	seen, err := r.seenPlays(ctx, workspaceID, queued)
	if err != nil {
		return nil, err
	}
	reads, err := r.readsTarget(ctx, workspaceID, targetType, f)
	if err != nil {
		return nil, err
	}
	onlyOf := ""
	if !reads {
		onlyOf = actorID(ctx)
	}
	if !reads && onlyOf == "" {
		return &QueuePage{Items: []*QueueItem{}, Breakers: []*Breaker{}}, nil
	}
	items, total, err := r.queue.PageQueueByTarget(ctx, targetType, targetID, seen, onlyOf, w.Clamped())
	if err != nil {
		return nil, fmt.Errorf("page the queue of %s %s: %w", targetType, targetID, err)
	}
	if !reads {
		return &QueuePage{Items: ownersOnly(ctx, items), Total: total, Breakers: []*Breaker{}}, nil
	}
	breakers, err := r.trippedBreakers(ctx, workspaceID, targetType, targetID)
	if err != nil {
		return nil, err
	}
	return &QueuePage{Items: ownersOnly(ctx, items), Total: total, Breakers: breakers}, nil
}

// QueuedForPlay returns what waits for a play, in queue order, where the caller may open the project (autoplays:read); on a
// ticket they don't read, only what is theirs.
func (r *Runner) QueuedForPlay(ctx context.Context, playID string) ([]*QueueItem, error) {
	playID = strings.TrimSpace(playID)
	if playID == "" {
		return nil, fmt.Errorf("%w: play id is required", apperrs.ErrInvalid)
	}
	if r.queue == nil {
		return nil, fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	play, err := r.plays.Get(ctx, playID)
	if err != nil {
		return nil, fmt.Errorf("get play %s: %w", playID, err)
	}
	actor := actorID(ctx)
	if err := allowed(ctx, r.perm, actor, play.WorkspaceID, permissions.PlaysRead, resourceTypePlay, play.ID, fmt.Errorf("get play %s: %w", playID, apperrs.ErrNotFound)); err != nil {
		return nil, err
	}
	if err := allowed(ctx, r.perm, actor, play.WorkspaceID, permissions.AutoplaysRead, "", "", fmt.Errorf("%w: %s required", apperrs.ErrForbidden, permissions.AutoplaysRead)); err != nil {
		return nil, err
	}
	projectIDs, all, err := r.perm.CallerProjects(ctx, permissions.Member)
	if err != nil {
		return nil, fmt.Errorf("list the projects the caller may open: %w", err)
	}
	items, err := r.queue.ListQueuedByPlay(ctx, play.ID, ProjectScope{All: all, ProjectIDs: projectIDs})
	if err != nil {
		return nil, fmt.Errorf("list the queued runs of play %s: %w", play.ID, err)
	}
	return r.seenItems(ctx, play.WorkspaceID, items)
}

// QueuedInWorkspace returns what waits for any play of a workspace, in queue order, in the projects the caller may open
// and of the plays they can see (autoplays:read), so a plays list reads every play's queue in one request.
func (r *Runner) QueuedInWorkspace(ctx context.Context, workspaceID string) ([]*QueueItem, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if r.queue == nil {
		return nil, fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	if err := allowed(ctx, r.perm, actorID(ctx), workspaceID, permissions.AutoplaysRead, "", "", fmt.Errorf("%w: %s required", apperrs.ErrForbidden, permissions.AutoplaysRead)); err != nil {
		return nil, err
	}
	projectIDs, all, err := r.perm.CallerProjects(ctx, permissions.Member)
	if err != nil {
		return nil, fmt.Errorf("list the projects the caller may open: %w", err)
	}
	items, err := r.queue.ListQueuedByWorkspace(ctx, workspaceID, ProjectScope{All: all, ProjectIDs: projectIDs})
	if err != nil {
		return nil, fmt.Errorf("list the queued runs of workspace %s: %w", workspaceID, err)
	}
	return r.seenItems(ctx, workspaceID, items)
}

// CancelQueued drops a queued item before it starts: the person it runs on or an autoplays:write holder may.
func (r *Runner) CancelQueued(ctx context.Context, id string) (*QueueItem, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: queue item id is required", apperrs.ErrInvalid)
	}
	it, err := r.queuedItem(ctx, id)
	if err != nil {
		return nil, err
	}
	actor := actorID(ctx)
	if actor != it.PersonID && !r.perm.HasPermission(ctx, actor, it.WorkspaceID, permissions.AutoplaysWrite, "", "") {
		return nil, fmt.Errorf("%w: only the person it runs on or an %s holder can cancel a queued run", apperrs.ErrForbidden, permissions.AutoplaysWrite)
	}
	if it.Status != QueueQueued {
		return nil, fmt.Errorf("%w: the run is %s, not queued", apperrs.ErrConflict, it.Status)
	}
	// Before the cancel: a run cancelled with its yes still standing would be queued again.
	if it.GoalID != "" && r.goals != nil {
		if err := r.goals.Refuse(ctx, it.GoalID, it.TargetID, it.PersonID); err != nil {
			return nil, err
		}
	}
	if err := r.decide(ctx, it, QueueQueued, QueueCancelled, "cancelled by "+r.login(ctx, actor)); err != nil {
		return nil, err
	}
	r.Kick()
	return it, nil
}

// queuedItem reads a queue item whose target and play the caller can see; any other is not found.
func (r *Runner) queuedItem(ctx context.Context, id string) (*QueueItem, error) {
	it, err := r.queue.GetQueueItem(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get queue item %s: %w", id, err)
	}
	_, workspaceID, err := r.queueTarget(ctx, it.TargetType, it.TargetID)
	if err != nil {
		return nil, err
	}
	seen, err := r.seenItems(ctx, workspaceID, []*QueueItem{it})
	if err == nil && len(seen) == 0 {
		err = apperrs.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get queue item %s: %w", id, err)
	}
	return it, nil
}

// readsTarget is whether the caller reads what f is of, for a ticket; a doc or a stack asks no more than queueTarget did.
func (r *Runner) readsTarget(ctx context.Context, workspaceID string, targetType TargetType, f Facts) (bool, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) (bool, error) {
		return targetType != TargetTicket || r.perm.HasPermission(ctx, actorID(ctx), workspaceID, permissions.TicketsRead, resourceTypeProject, f.ProjectID), nil
	})
}

// seenItems keeps the items of plays the caller can see on tickets they read, or theirs on any, from one read of the rules.
func (r *Runner) seenItems(ctx context.Context, workspaceID string, items []*QueueItem) ([]*QueueItem, error) {
	playIDs := make([]string, 0, len(items))
	for _, it := range items {
		playIDs = append(playIDs, it.PlayID)
	}
	return permissions.ToldOf(ctx, func(ctx context.Context) ([]*QueueItem, error) {
		sees := r.perm.PlaysWith(ctx, actorID(ctx), workspaceID, permissions.PlaysRead, playIDs)
		readsTicket := r.ticketReader(ctx, ownersOf(items, queueOwner))
		return ownersOnly(ctx, slices.DeleteFunc(slices.Clone(items), func(it *QueueItem) bool { return !sees[it.PlayID] || !readsTicket(queueOwner(it)) })), nil
	})
}

// isPerson reports the caller as userID themselves, or their agent: an automation carries its creator's id and is neither.
func isPerson(ctx context.Context, userID string) bool {
	a, _ := identity.ActorFromCtx(ctx)
	return a.Automation == nil && identity.IsSelf(ctx, userID)
}

// ownersOnly leaves why each computer can't take a run to the person whose computers they are (ADR 0165).
func ownersOnly(ctx context.Context, items []*QueueItem) []*QueueItem {
	for _, it := range items {
		if !isPerson(ctx, it.PersonID) {
			it.WaitingOn = nil
		}
	}
	return items
}

// queueTarget reads a ticket or doc for the queue's surfaces and checks the caller may read its trails.
func (r *Runner) queueTarget(ctx context.Context, targetType TargetType, targetID string) (Facts, string, error) {
	targetID = strings.TrimSpace(targetID)
	if (targetType != TargetTicket && targetType != TargetDoc && targetType != TargetStack) || targetID == "" {
		return Facts{}, "", fmt.Errorf("%w: target type (ticket, doc, or stack) and target id are required", apperrs.ErrInvalid)
	}
	if r.queue == nil || r.facts == nil {
		return Facts{}, "", fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	f, err := r.facts.Facts(ctx, targetType, targetID)
	if err != nil {
		return Facts{}, "", fmt.Errorf("get %s %s: %w", targetType, targetID, err)
	}
	workspaceID, err := r.projects.WorkspaceForProject(ctx, f.ProjectID)
	if err != nil {
		return Facts{}, "", fmt.Errorf("resolve workspace for project %s: %w", f.ProjectID, err)
	}
	if err := allowed(ctx, r.perm, actorID(ctx), workspaceID, permissions.Member, resourceTypeProject, f.ProjectID, fmt.Errorf("get %s %s: %w", targetType, targetID, apperrs.ErrNotFound)); err != nil {
		return Facts{}, "", err
	}
	if err := r.requireThread(ctx, workspaceID, targetType, targetID); err != nil {
		return Facts{}, "", err
	}
	return f, workspaceID, nil
}

// ticketTarget is queueTarget for what a ticket's page shows of its own: its pipeline, with what people wrote at its gates,
// and its attempts. Only whoever reads the ticket is told of them.
func (r *Runner) ticketTarget(ctx context.Context, ticketID string) (Facts, string, error) {
	f, workspaceID, err := r.queueTarget(ctx, TargetTicket, ticketID)
	if err != nil {
		return Facts{}, "", err
	}
	if err := allowed(ctx, r.perm, actorID(ctx), workspaceID, permissions.TicketsRead, resourceTypeProject, f.ProjectID, fmt.Errorf("get %s %s: %w", TargetTicket, strings.TrimSpace(ticketID), apperrs.ErrNotFound)); err != nil {
		return Facts{}, "", err
	}
	return f, workspaceID, nil
}

// decide moves it from one status to another with reason, publishing the change; ErrConflict when it already moved on.
func (r *Runner) decide(ctx context.Context, it *QueueItem, from, to QueueStatus, reason string) error {
	return r.move(ctx, it, from, to, reason, true)
}

// move is decide with the event optional, for the dispatcher's own steps nobody needs to hear about.
func (r *Runner) move(ctx context.Context, it *QueueItem, from, to QueueStatus, reason string, announce bool) error {
	prev := *it
	it.Status, it.Reason, it.DecidedAt = to, reason, nil
	if to != QueueQueued && to != QueueDispatching {
		it.WaitingOn = nil
	}
	if to != QueueQueued {
		now := r.now().UTC()
		it.DecidedAt = &now
	}
	var evts []eventbus.OutboxEvent
	if announce {
		evts = append(evts, r.queueEvent(TopicQueueUpdated, it))
	}
	err := r.queue.MoveQueueItem(ctx, it, from, evts...)
	if err != nil {
		*it = prev
		return fmt.Errorf("move queue item %s to %s: %w", it.ID, to, err)
	}
	if to == QueueCancelled || to == QueueSkipped || to == QueueDidntRun {
		r.endAttempts(ctx, it.AttemptsID)
	}
	return nil
}

// queueEvent carries the item without what its computers are: everyone who can see the play hears of it.
func (r *Runner) queueEvent(topic string, it *QueueItem) eventbus.OutboxEvent {
	payload := *it
	payload.WaitingOn = nil
	payload.ComputerIDs, payload.ComputerID = []string{}, ""
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: payload}
}
