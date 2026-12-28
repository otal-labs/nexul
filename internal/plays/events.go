package plays

import (
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Topics published by the plays domain through the outbox.
const (
	TopicCreated     = "play.created"
	TopicUpdated     = "play.updated"
	TopicDeleted     = "play.deleted"
	TopicRunStarted  = "play.run_started"
	TopicRunWaiting  = "play.run_waiting"
	TopicRunFinished = "play.run_finished"
	TopicRunResumed  = "play.run_resumed"
	TopicRunSteered  = "play.run_steered"

	TopicAutoPlayCreated = "auto_play.created"
	TopicAutoPlayUpdated = "auto_play.updated"
	TopicAutoPlayDeleted = "auto_play.deleted"

	TopicAutoPlayLimitsUpdated = "auto_play.limits_updated"
	TopicQueued                = "play.queued"
	TopicQueueUpdated          = "play.queue_updated"
	TopicQueueResumed          = "play.queue_resumed"
	TopicGoalUpdated           = "play.goal_updated"
	TopicAttemptsChanged       = "play.attempts_changed"
	TopicCaseChanged           = "play.case_changed"

	TopicPipelineChanged     = "pipeline.changed"
	TopicPipelineRunUpdated  = "pipeline.run_updated"
	TopicPipelineGateWaiting = "pipeline.gate_waiting"
	TopicPipelineSentBack    = "pipeline.sent_back"

	TopicSweepStarted  = "auto_play.sweep_started"
	TopicSweepFinished = "auto_play.sweep_finished"
)

// TopicPlayRun is the live-hub topic for trail state and activity; ephemeral, never persisted or catalogued.
const TopicPlayRun = "play.run"

// Topics returns every topic the plays domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicCreated, Payload: CreatedEvent{}},
		{Name: TopicUpdated, Payload: UpdatedEvent{}},
		{Name: TopicDeleted, Payload: DeletedEvent{}},
		{Name: TopicRunStarted, Payload: RunStartedEvent{}},
		{Name: TopicRunWaiting, Payload: RunWaitingEvent{}},
		{Name: TopicRunFinished, Payload: RunFinishedEvent{}},
		{Name: TopicRunResumed, Payload: RunResumedEvent{}, Description: "A run that had failed or been interrupted is going again: new activity on its thread in T3 Code reopened it."},
		{Name: TopicRunSteered, Payload: RunSteeredEvent{}, Description: "Someone handed a running run a message between its steps: its starter, or a teammate the starter let steer it (ADR 0273)."},
		{Name: TopicAutoPlayCreated, Payload: AutoPlayEvent{}},
		{Name: TopicAutoPlayUpdated, Payload: AutoPlayEvent{}},
		{Name: TopicAutoPlayDeleted, Payload: AutoPlayDeletedEvent{}},
		{Name: TopicAutoPlayLimitsUpdated, Payload: AutoPlayLimitsEvent{}, Description: "Never sent now that the daily cap is gone (ADR 0214); kept so the published contract only grows."},
		{Name: TopicQueued, Payload: QueueItem{}, Description: "An auto play's moment matched a ticket or doc: the run waits in its person's queue, or did not run when there was nobody to run it on or they may not run the play."},
		{Name: TopicQueueUpdated, Payload: QueueItem{}, Description: "A queued auto run changed: it waits for another reason, started, was skipped because it no longer matched, did not run, or was cancelled."},
		{Name: TopicQueueResumed, Payload: QueueResumedEvent{}, Description: "Never sent now that the daily cap is gone (ADR 0214); kept so the published contract only grows."},
		{Name: TopicGoalUpdated, Payload: GoalChangedEvent{}, Description: "A split goal's approval to run its pieces was given, changed or withdrawn, or a person agreed to run one of them or took that back."},
		{Name: TopicPipelineChanged, Payload: PipelineChangedEvent{}, Description: "A workspace's pipeline was created, changed or deleted; the ones going on tickets keep the steps they started with."},
		{Name: TopicPipelineRunUpdated, Payload: PipelineRunEvent{}, Description: "A pipeline on a ticket started, moved to another step, stopped, or is over."},
		{Name: TopicPipelineGateWaiting, Payload: PipelineWaitEvent{}, Description: "A pipeline on a ticket reached a gate and waits for a person to approve it or send the work back."},
		{Name: TopicPipelineSentBack, Payload: PipelineWaitEvent{}, Description: "Someone sent a pipeline's work back to an earlier play, which waits for the person whose computer it uses to start it again."},
		{Name: TopicAttemptsChanged, Payload: AttemptsChangedEvent{}, Description: "Someone asked for several attempts at a ticket, kept one of them, or took that back."},
		{Name: TopicCaseChanged, Payload: CaseChangedEvent{}, Description: "A play's case was saved, archived or restored, or a run of it moved on: it started, its check began, or it ended with a result."},
		{Name: TopicSweepStarted, Payload: SweepEvent{}, Description: "A schedule auto play fired: its sweep queued the tickets its conditions held for, up to its cap. An automation can start what the runs need, such as a virtual machine."},
		{Name: TopicSweepFinished, Payload: SweepEvent{}, Description: "Nothing of a sweep waits or works any more: its counts say how its runs ended, and its people hear of it. An automation can stop what the sweep needed."},
		{Name: TopicRulesChanged, Payload: RulesChangedEvent{}, Description: "A rule for agents was added to a workspace or taken off it (ADR 0510)."},
		{Name: TopicCapsUpdated, Payload: RunCaps{}, Description: "A workspace's caps on automatic runs changed: its monthly cap or its loop breaker (ADR 0242)."},
		{Name: TopicCapCrossed, Payload: CapCrossedEvent{}, Description: "A workspace's automatic runs this month reached 80 percent of its monthly cap, or all of it; at the cap further automatic runs do not start."},
		{Name: TopicBreakerTripped, Payload: Breaker{}, Description: "A play's loop breaker tripped on a ticket, doc or stack: its automatic runs there stop until a person resets it."},
		{Name: TopicBreakerReset, Payload: Breaker{}, Description: "A person reset a play's loop breaker on a ticket, doc or stack, so it may start there by itself again."},
	}
}

// AutoPlayEvent is the payload for auto_play.created and auto_play.updated.
type AutoPlayEvent struct {
	AutoPlay AutoPlay `json:"auto_play"`
}

// AutoPlayDeletedEvent is the auto_play.deleted payload; a play's delete takes its auto plays without one each.
type AutoPlayDeletedEvent struct {
	ID          string `json:"id"`
	PlayID      string `json:"play_id"`
	WorkspaceID string `json:"workspace_id"`
}

// AutoPlayLimitsEvent is the auto_play.limits_updated payload, no longer sent (ADR 0214).
type AutoPlayLimitsEvent struct {
	WorkspaceID         string `json:"workspace_id"`
	DailyCapPerTicket   int    `json:"daily_cap_per_ticket" jsonschema:"How many automatic runs auto plays may start on one ticket per rolling day."`
	RunsAtOncePerPerson int    `json:"runs_at_once_per_person" deprecated:"true" jsonschema:"Always 0: runs at once is set on each computer now, not per person by the workspace."`
}

// CreatedEvent is the payload for play.created; field names are part of the event contract (ADR 0044).
type CreatedEvent struct {
	Play Play `json:"play"`
}

// UpdatedEvent is the payload for play.updated.
type UpdatedEvent struct {
	Play Play `json:"play"`
}

// DeletedEvent is the play.deleted payload; the play is already gone by publish time, identity only.
type DeletedEvent struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	WorkspaceID string `json:"workspace_id"`
}

// RunRef identifies one run in the run events: the trail, the play, the target, and who pressed it.
type RunRef struct {
	TrailID     string     `json:"trail_id"`
	PlayID      string     `json:"play_id"`
	PlayLabel   string     `json:"play_label"`
	TargetType  TargetType `json:"target_type" enum:"ticket,doc,interview,stack"`
	TargetID    string     `json:"target_id"`
	TargetTitle string     `json:"target_title"`
	StarterID   string     `json:"starter_id"`
	Via         Via        `json:"via" enum:"web,mcp,automation,mention"`
	WorkspaceID string     `json:"workspace_id,omitempty"`
}

// RunStartedEvent is the play.run_started payload, written when the harness accepts the turn.
type RunStartedEvent struct {
	RunRef
	HarnessSessionID string `json:"harness_session_id"`
	// Inputs are the run's values for its play's inputs (ADR 0293).
	Inputs map[string]string `json:"inputs,omitempty"`
}

// RunWaitingEvent is the play.run_waiting payload, written when the turn stops on a question to the starter, and
// once more as a reminder while it stays unanswered.
type RunWaitingEvent struct {
	RunRef
	Reminder bool `json:"reminder,omitempty" jsonschema:"true when the run has waited an hour and its starter is reminded; the question is the one already announced."`
	// WaitsFor is set on the reminder of a run whose answer waits for its computer.
	WaitsFor string `json:"waits_for,omitempty" jsonschema:"The computer an answered run waits for to go on, on a reminder; empty while the run waits for its answer."`
}

// RunResumedEvent is the play.run_resumed payload; Was is how the run had ended before it went on.
type RunResumedEvent struct {
	RunRef
	Was TrailState `json:"was" enum:"failed,interrupted"`
}

// RunSteeredEvent is the play.run_steered payload; the message itself stays in the thread and on the trail.
type RunSteeredEvent struct {
	RunRef
	SteererID string `json:"steerer_id" jsonschema:"Who sent the message."`
	Teammate  bool   `json:"teammate" jsonschema:"true when the sender is not the run's starter."`
}

// RunFinishedEvent is the play.run_finished payload; Outcome is done, failed, or interrupted.
type RunFinishedEvent struct {
	RunRef
	Outcome        TrailState `json:"outcome" enum:"done,failed,interrupted"`
	LastError      string     `json:"last_error,omitempty"`
	ReplyMessageID string     `json:"reply_message_id,omitempty"`
	Stalled        bool       `json:"stalled,omitempty" jsonschema:"True when the run failed because its harness sent nothing for the whole silence window, rather than reporting an error."`
	// Usage is absent unless the harness counted every token up to the run's last reply (ADR 0605).
	Usage *harness.TokenUsage `json:"usage,omitempty" jsonschema:"Every token up to the run's last reply; absent when its harness did not count all of them. input_tokens includes cached ones."`
}

// RunFrame is TopicPlayRun's payload: the trail's current state plus its latest step, and the step that changed when it is an
// earlier one.
type RunFrame struct {
	TrailID    string         `json:"trail_id"`
	PlayID     string         `json:"play_id"`
	TargetType TargetType     `json:"target_type"`
	TargetID   string         `json:"target_id"`
	State      TrailState     `json:"state"`
	Activity   *ActivityEntry `json:"activity"`
	// Changed is the earlier step a call that finished out of order just replaced, which Activity does not show.
	Changed   *ActivityEntry `json:"changed,omitempty"`
	Question  *TrailQuestion `json:"question"`
	EndedAt   *time.Time     `json:"ended_at"`
	LastError string         `json:"last_error"`
	// StarterID is who the frame always reaches, as a starter always reads their run.
	StarterID string `json:"starter_id"`
	// TeammatesSteer is whether the run's starter lets teammates steer it (ADR 0273).
	TeammatesSteer bool `json:"teammates_steer"`
	// Usage is Trail.Usage, so a page that follows the run by its frames shows the count as it ends.
	Usage *harness.TokenUsage `json:"usage,omitempty"`
	// ProjectID and WorkspaceID place the run, so a client refetches only that project's and workspace's views.
	ProjectID   string `json:"project_id"`
	WorkspaceID string `json:"workspace_id"`
}

func runRef(t *Trail, targetTitle string) RunRef {
	return RunRef{
		TrailID: t.ID, PlayID: t.PlayID, PlayLabel: t.PlayLabel, TargetType: t.TargetType, TargetID: t.TargetID,
		TargetTitle: targetTitle, StarterID: t.StarterID, Via: t.Via, WorkspaceID: t.WorkspaceID,
	}
}

func runFrame(t *Trail) RunFrame {
	var activity *ActivityEntry
	if len(t.Activity) > 0 {
		last := t.Activity[len(t.Activity)-1]
		activity = &last
	}
	return RunFrame{
		TrailID: t.ID, PlayID: t.PlayID, TargetType: t.TargetType, TargetID: t.TargetID,
		State: t.State, Activity: activity, Changed: t.changedEarlier, Question: t.Question, EndedAt: t.EndedAt, LastError: t.LastError,
		StarterID: t.StarterID, ProjectID: t.ProjectID, WorkspaceID: t.WorkspaceID, TeammatesSteer: t.TeammatesSteer, Usage: t.Usage,
	}
}
