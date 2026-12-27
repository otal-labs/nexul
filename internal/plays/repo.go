package plays

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Repo is the consumer-side persistence contract for plays; implemented in internal/platform/storage.
type Repo interface {
	// Create and Update write rev (the play's history) in the save's own transaction.
	Create(ctx context.Context, p *Play, rev Revision, evts ...eventbus.OutboxEvent) error
	// Get returns a play by id regardless of workspace; the use-case checks WorkspaceID so a lookup
	// across workspaces reports not found instead of leaking another workspace's play.
	Get(ctx context.Context, id string) (*Play, error)
	List(ctx context.Context, workspaceID string) ([]*Play, error)
	// GetByLabel finds a workspace's play by its label, which is unique there ignoring case.
	GetByLabel(ctx context.Context, workspaceID, label string) (*Play, error)
	Update(ctx context.Context, p *Play, rev Revision, evts ...eventbus.OutboxEvent) error
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// AutomationNamesByLabel names workspaceID's automations whose active or pending code holds label in quotes, ignoring ASCII case.
	AutomationNamesByLabel(ctx context.Context, workspaceID, label string) ([]string, error)
	// RunHealth reads each of playIDs' runs inside scope, counting Runs7d and Failed7d from since.
	RunHealth(ctx context.Context, playIDs []string, scope RunScope, since time.Time) (map[string]RunHealth, error)
	// RunStats reads playID's runs inside scope over the 7 and 30 days before now, in one statement.
	RunStats(ctx context.Context, playID string, scope RunScope, now time.Time) (RunStats, error)
	AutoPlayRepo
	HistoryRepo
}

// AutoPlayRepo persists a play's auto plays, which go with their play.
type AutoPlayRepo interface {
	CreateAutoPlay(ctx context.Context, a *AutoPlay, evts ...eventbus.OutboxEvent) error
	GetAutoPlay(ctx context.Context, id string) (*AutoPlay, error)
	// ListAutoPlays returns the auto plays of every play named in one read, each play's oldest first.
	ListAutoPlays(ctx context.Context, playIDs []string) ([]*AutoPlay, error)
	UpdateAutoPlay(ctx context.Context, a *AutoPlay, evts ...eventbus.OutboxEvent) error
	DeleteAutoPlay(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// ListEnabledAutoPlays returns a workspace's switched-on auto plays waiting for moment, oldest first.
	ListEnabledAutoPlays(ctx context.Context, workspaceID string, moment Moment) ([]*AutoPlay, error)
	// ListEnabledScheduleAutoPlays returns every switched-on schedule auto play outside an archived workspace, oldest first.
	ListEnabledScheduleAutoPlays(ctx context.Context) ([]*AutoPlay, error)
	// LastSweeps returns each named auto play's latest sweep; one that never swept is absent.
	LastSweeps(ctx context.Context, autoPlayIDs []string) (map[string]*Sweep, error)
}

// QueueRepo persists the run queue (ADR 0132): one row per match of an auto play, kept once decided.
type QueueRepo interface {
	// EnqueueRun inserts it with evts, or writes nothing and reports false while the same auto play already waits on the target.
	EnqueueRun(ctx context.Context, it *QueueItem, evts ...eventbus.OutboxEvent) (bool, error)
	// EnqueueAssigned queues it unless a run waits or goes on its ticket or a live claim is held there, in one statement.
	EnqueueAssigned(ctx context.Context, it *QueueItem, evts ...eventbus.OutboxEvent) (bool, error)
	GetQueueItem(ctx context.Context, id string) (*QueueItem, error)
	// MoveQueueItem saves it's status, reason, trail, and times if the row is still in status from, reading its pick back.
	MoveQueueItem(ctx context.Context, it *QueueItem, from QueueStatus, evts ...eventbus.OutboxEvent) error
	// RepointQueueItem saves it's person and computers, clears what it waited on, and makes it due at it.NotBefore, if the
	// row is still queued; otherwise ErrConflict.
	RepointQueueItem(ctx context.Context, it *QueueItem, evts ...eventbus.OutboxEvent) error
	// ListQueueByTarget returns a target's items, newest first.
	ListQueueByTarget(ctx context.Context, targetType TargetType, targetID string) ([]*QueueItem, error)
	// QueuePlaysOnTarget is the plays with an item on a target, which the plays bound.
	QueuePlaysOnTarget(ctx context.Context, targetType TargetType, targetID string) ([]string, error)
	// PageQueueByTarget pages a target's items of playIDs, of onlyOf alone when it names a person, newest first, and counts
	// every match.
	PageQueueByTarget(ctx context.Context, targetType TargetType, targetID string, playIDs []string, onlyOf string, w paging.Window) ([]*QueueItem, int, error)
	// ListQueuedByTargets returns the queued items on any of the given targets, highest priority then oldest first.
	ListQueuedByTargets(ctx context.Context, targetType TargetType, targetIDs []string) ([]*QueueItem, error)
	// ListQueuedByPlay returns a play's queued items in the projects of scope, highest priority then oldest first.
	ListQueuedByPlay(ctx context.Context, playID string, scope ProjectScope) ([]*QueueItem, error)
	// ListQueuedByWorkspace returns a workspace's queued items in the projects of scope, in the same order.
	ListQueuedByWorkspace(ctx context.Context, workspaceID string, scope ProjectScope) ([]*QueueItem, error)
	QueueDispatchRepo
	SweepRepo
	CapsRepo
}

// QueueDispatchRepo is what the queue's dispatcher reads.
type QueueDispatchRepo interface {
	// QueuedPeople returns everyone with a queued item due by now.
	QueuedPeople(ctx context.Context, now time.Time) ([]string, error)
	// ListDue returns a person's queued items due by now, highest priority then oldest first.
	ListDue(ctx context.Context, personID string, now time.Time) ([]*QueueItem, error)
	// NextNotBefore is the earliest not_before of a queued item still held back after now; false when there is none.
	NextNotBefore(ctx context.Context, after time.Time) (time.Time, bool, error)
	// QueuedSince reports whether autoPlayID queued, or started, a run on the target at or after since.
	QueuedSince(ctx context.Context, autoPlayID string, targetType TargetType, targetID string, since time.Time) (bool, error)
	// WakePerson makes every queued item of personID due now, for a change to their computers that may close a setup gap.
	WakePerson(ctx context.Context, personID string, now time.Time) error
	// WakePlay makes every queued item of playID due now, for a saved play whose needs may now match another computer.
	WakePlay(ctx context.Context, playID string, now time.Time) error
	// RecoverDispatching settles items a crash left dispatching: started when their trail exists, queued again otherwise.
	RecoverDispatching(ctx context.Context) error
}

// TrailRepo is the consumer-side persistence contract for trails; implemented in internal/platform/storage.
type TrailRepo interface {
	// CreateTrail and UpdateTrail write the given outbox events in the trail's own transaction (ADR 0044).
	CreateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error
	GetTrail(ctx context.Context, id string) (*Trail, error)
	// UpdateTrail persists the run's moving parts: state, session, activity, and the terminal fields.
	UpdateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error
	// ClaimTrail moves the trail from state from to state to; false when it had already left from.
	ClaimTrail(ctx context.Context, id string, from, to TrailState) (bool, error)
	// ListTrailsByTarget returns newest first.
	ListTrailsByTarget(ctx context.Context, targetType TargetType, targetID string) ([]*Trail, error)
	// TrailPlaysOnTarget maps each workspace a target's runs are in to the plays that ran there, which the plays bound.
	TrailPlaysOnTarget(ctx context.Context, targetType TargetType, targetID string) (map[string][]string, error)
	// PageTrailsByTarget pages the runs f lets through, newest first, and counts every match.
	PageTrailsByTarget(ctx context.Context, f TargetRuns, w paging.Window) ([]*Trail, int, error)
	// ListActiveTrailsByTargets returns the starting, running, or waiting trails on any of the given targets.
	ListActiveTrailsByTargets(ctx context.Context, targetType TargetType, targetIDs []string) ([]*Trail, error)
	// TicketPlaces maps each of ticketIDs that still exists to where it is now.
	TicketPlaces(ctx context.Context, ticketIDs []string) (map[string]TicketPlace, error)
	// ListRunTargets returns the targets of a type with an active trail or a queued run, in every project.
	ListRunTargets(ctx context.Context, targetType TargetType) ([]string, error)
	// ListRunningTrails returns the starting or running trails across every workspace.
	ListRunningTrails(ctx context.Context) ([]*Trail, error)
	// ListCutTrails returns the trails across every workspace a restart has to take up: the starting and running ones, and the
	// waiting ones whose Stop the harness had yet to confirm.
	ListCutTrails(ctx context.Context) ([]*Trail, error)
	// ListEndedTrailsWithRunningRound returns the ended trails whose Clarify round still reads as running.
	ListEndedTrailsWithRunningRound(ctx context.Context) ([]*Trail, error)
	// ListRecentTrails returns the trails across every workspace that have a thread and are going, or ended at since or
	// later.
	ListRecentTrails(ctx context.Context, since time.Time) ([]*Trail, error)
	// ListAnsweredWaiting returns the runs whose answer is kept until what they share is free, longest asked first.
	ListAnsweredWaiting(ctx context.Context) ([]*Trail, error)
	// ListWaitingQuestions returns every run waiting on a question nobody has answered, or on a computer to take the answer
	// to, across every workspace.
	ListWaitingQuestions(ctx context.Context) ([]WaitingQuestion, error)
	// MarkQuestionReminded records the reminder of a run still waiting on the question asked at askedAt, with evt in the
	// same transaction; false when the run moved on or was already reminded of it, and evt is then not written.
	MarkQuestionReminded(ctx context.Context, trailID string, askedAt, at time.Time, evt eventbus.OutboxEvent) (bool, error)
	// LatestTrailForChoices returns the starter's newest trail of one play in one project, ErrNotFound when none.
	LatestTrailForChoices(ctx context.Context, starterID, playID, projectID string) (*Trail, error)
	// LatestTrailInConversation returns the newest trail that ran in a conversation, ErrNotFound when none.
	LatestTrailInConversation(ctx context.Context, conversationID string) (*Trail, error)
	// RecordMemoryRead notes the run read memoryID at at, when it is a memory of projectID; a repeat read changes nothing.
	RecordMemoryRead(ctx context.Context, trailID, projectID, memoryID string, at time.Time) error
	// ListMemoryReads returns the memories the run read, in read order.
	ListMemoryReads(ctx context.Context, trailID string) ([]FoundMemory, error)
	// ListPlayRuns pages a play's runs inside scope, newest first, or with waiting its waiting runs, oldest first, and
	// counts every match.
	ListPlayRuns(ctx context.Context, playID string, scope RunScope, waiting bool, w paging.Window) ([]PlayRun, int, error)
}

// PermissionGate is the consumer-side slice of access's HasPermission check (ADR 0017); resourceType and
// resourceID are empty for a workspace-wide check and name a play or doc for a per-resource overwrite.
type PermissionGate interface {
	HasPermission(ctx context.Context, userID, workspaceID string, action permissions.Action, resourceType, resourceID string) bool
	// PlaysWith is which of playIDs userID holds action on, each play's rules included, from one read of them.
	PlaysWith(ctx context.Context, userID, workspaceID string, action permissions.Action, playIDs []string) map[string]bool
	// CallerProjects lists the projects the caller on ctx may act in with action, so a list filters in SQL (ADR 0140).
	CallerProjects(ctx context.Context, action permissions.Action) (projectIDs []string, all bool, err error)
	// DocsWith is what a list filters docs by in SQL for action: a doc passes exactly when a per-doc check would.
	DocsWith(ctx context.Context, userID, projectID string, action permissions.Action) (permissions.DocReach, error)
}

// ProjectScope is the projects a list may return rows from: all of them, or those named.
type ProjectScope struct {
	All        bool
	ProjectIDs []string
}

// TargetRuns is what a page of one target's runs lists: Mine's own runs and those of Plays, in the projects of Projects
// or in none, narrowed to PlayID when it is set.
type TargetRuns struct {
	TargetType TargetType
	TargetID   string
	PlayID     string
	Mine       string
	Plays      []string
	Projects   ProjectScope
	Tickets    *TicketRuns
}

// TicketPlace is the project a ticket is in and that project's workspace.
type TicketPlace struct {
	WorkspaceID, ProjectID string
}

// TicketRuns narrows the runs on tickets to those now in one of ProjectIDs, beside the runs Mine started on any.
type TicketRuns struct {
	ProjectIDs []string
	Mine       string
}

// RunScope is the runs a list may show: those in its projects, of those on a doc only the ones Docs reaches, and of those
// on a ticket only the ones Tickets lets through; a nil Docs or Tickets leaves them to the projects alone.
type RunScope struct {
	ProjectScope
	Docs    *permissions.DocReach
	Tickets *TicketRuns
}
