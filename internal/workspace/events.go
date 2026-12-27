package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// TopicNotificationCreated is published by the workspace capability after it fans out new notifications (ws-26).
const TopicNotificationCreated = "notification.created"

// TopicNotificationPushRequested names the new rows and their recipients for the push sender; never bridged to the browser.
const TopicNotificationPushRequested = "notification.push_requested"

// TopicNotificationReadChanged is ephemeral: a person marked notices read or unread, so their other tabs and phone follow.
// Like a conversation read, it is never stored.
const TopicNotificationReadChanged = "notification.read_changed"

// TopicDestinationChanged names a notification destination added, changed, removed or sent to, so its settings page
// refetches (ADR 0227).
const TopicDestinationChanged = "notification.destination_changed"

// TopicShippedDigestChanged is a person's weekly shipped digest turned on or off, so their other devices show the switch.
const TopicShippedDigestChanged = "notification.shipped_digest_changed"

// Category topics (ws-15); web refetches the board's swimlanes and filter bar via WS push when categories change.
const (
	TopicCategoryCreated = "category.created"
	TopicCategoryUpdated = "category.updated"
	TopicCategoryDeleted = "category.deleted"
	// TopicCategoryReordered is one drag of a project's categories, so every open board shows the lanes in the new order.
	TopicCategoryReordered = "category.reordered"
)

// TicketType topics (ws-15) refetch the filter bar's type dimension via WS push.
const (
	TopicTicketTypeCreated   = "ticket_type.created"
	TopicTicketTypeUpdated   = "ticket_type.updated"
	TopicTicketTypeDeleted   = "ticket_type.deleted"
	TopicTicketTypeReordered = "ticket_type.reordered"
)

// Status topics update every swimlane via WS push when a status column changes.
const (
	TopicStatusCreated   = "status.created"
	TopicStatusUpdated   = "status.updated"
	TopicStatusDeleted   = "status.deleted"
	TopicStatusReordered = "status.reordered"
)

// TopicTicketCategoryChanged re-renders the board's swimlane via WS push.
const TopicTicketCategoryChanged = "ticket.category_changed"

// TopicTicketProjectChanged names a ticket that moved between projects, so the board it left and the board it joined both refresh.
const TopicTicketProjectChanged = "ticket.project_changed"

// TopicProjectSetupChanged flips the project's sidebar between Continue setup and its pages (ADR 0143).
const TopicProjectSetupChanged = "project.setup_changed"

// Project topics keep every open sidebar's list of projects as the server has it.
const (
	TopicProjectCreated = "project.created"
	// TopicProjectUpdated is a project's name, icon or first prefix changed, so every page showing it follows.
	TopicProjectUpdated   = "project.updated"
	TopicProjectDeleted   = "project.deleted"
	TopicProjectReordered = "project.reordered"
)

// Topics returns every topic the workspace domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicNotificationCreated, Payload: NotificationCreatedEvent{}},
		{Name: TopicNotificationPushRequested, Payload: NotificationPushRequestedEvent{}},
		{Name: TopicNotificationReadChanged, Payload: NotificationReadChangedEvent{}, Description: "A person marked notices in their inbox read or unread. It reaches that person's own open apps alone; integrations and automations never receive it."},
		{Name: TopicDestinationChanged, Payload: DestinationChangedEvent{}},
		{Name: TopicShippedDigestChanged, Payload: ShippedDigestChangedEvent{}, Description: "A person turned their weekly shipped digest on or off."},
		{Name: TopicCategoryCreated, Payload: CategoryEvent{}},
		{Name: TopicCategoryUpdated, Payload: CategoryEvent{}},
		{Name: TopicCategoryDeleted, Payload: CategoryEvent{}},
		{Name: TopicCategoryReordered, Payload: CategoryReorderedEvent{}, Description: "A project's categories were put in a new order by hand."},
		{Name: TopicTicketTypeCreated, Payload: TicketTypeEvent{}},
		{Name: TopicTicketTypeUpdated, Payload: TicketTypeEvent{}},
		{Name: TopicTicketTypeDeleted, Payload: TicketTypeEvent{}},
		{Name: TopicTicketTypeReordered, Payload: TicketTypeReorderedEvent{}, Description: "A project's ticket types were put in a new order by hand."},
		{Name: TopicStatusReordered, Payload: StatusReorderedEvent{}, Description: "A project's columns were put in a new order by hand."},
		{Name: TopicStatusCreated, Payload: StatusEvent{}},
		{Name: TopicStatusUpdated, Payload: StatusEvent{}},
		{Name: TopicStatusDeleted, Payload: StatusEvent{}},
		{Name: TopicTicketCategoryChanged, Payload: TicketCategoryChangedEvent{}},
		{Name: TopicTicketProjectChanged, Payload: TicketProjectChangedEvent{}},
		{Name: TopicProjectSetupChanged, Payload: ProjectSetupChangedEvent{}},
		{Name: TopicProjectUpdated, Payload: ProjectUpdatedEvent{}, Description: "A project was renamed, its icon changed, it got its prefix, a repository was attached to it or removed, or where its tests live changed; saving all as they were publishes nothing."},
		{Name: TopicProjectCreated, Payload: ProjectCreatedEvent{}},
		{Name: TopicProjectDeleted, Payload: ProjectDeletedEvent{}, Description: "An empty project was deleted. A browser's live frame leaves out project_id, since it also reaches members who could not open the project."},
		{Name: TopicProjectReordered, Payload: ProjectReorderedEvent{}, Description: "Someone put the workspace's projects in a new order; read the list for it, since each person sees only the projects they may open."},
	}
}

// ShippedDigestChangedEvent names whose weekly shipped digest was switched.
type ShippedDigestChangedEvent struct {
	UserID string `json:"user_id" jsonschema:"The person whose digest changed."`
	On     bool   `json:"on" jsonschema:"Whether they get the digest now."`
}

// CategoryEvent is the payload for category.created/updated/deleted.
type CategoryEvent struct {
	Category Category `json:"category"`
}

// CategoryReorderedEvent is the payload for category.reordered.
type CategoryReorderedEvent struct {
	ProjectID   string   `json:"project_id"`
	CategoryIDs []string `json:"category_ids" jsonschema:"Every category of the project, in its new order."`
	ActorID     string   `json:"actor_id,omitempty" jsonschema:"The user who moved them; empty for an automation."`
}

// TicketTypeReorderedEvent is the payload for ticket_type.reordered.
type TicketTypeReorderedEvent struct {
	ProjectID     string   `json:"project_id"`
	TicketTypeIDs []string `json:"ticket_type_ids" jsonschema:"Every ticket type of the project, in its new order."`
	ActorID       string   `json:"actor_id,omitempty" jsonschema:"The user who moved them; empty for an automation."`
}

// StatusReorderedEvent is the payload for status.reordered.
type StatusReorderedEvent struct {
	ProjectID string   `json:"project_id"`
	StatusIDs []string `json:"status_ids" jsonschema:"Every column of the project, in its new order."`
	ActorID   string   `json:"actor_id,omitempty" jsonschema:"The user who moved them; empty for an automation."`
}

// TicketTypeEvent is the payload for ticket_type.created/updated/deleted.
type TicketTypeEvent struct {
	TicketType TicketType `json:"ticket_type"`
}

// StatusEvent is the payload for status.created/updated/deleted.
type StatusEvent struct {
	Status Status `json:"status"`
	// PreviousKind is set on status.updated, so a reader can tell whether the column's stage moved.
	PreviousKind StatusKind `json:"previous_kind,omitempty" jsonschema:"On status.updated, the column's stage before the change."`
}

// ProjectSetupChangedEvent is the payload for project.setup_changed: the project's finished flag and step marks after the
// change. The frame reaches every member who may open the project, so the service id and environment key names (which
// need stacks:read) are left out and a client reads them from the project.
type ProjectSetupChangedEvent struct {
	ProjectID   string       `json:"project_id"`
	WorkspaceID string       `json:"workspace_id"`
	Setup       ProjectSetup `json:"setup"`
}

// ProjectUpdatedEvent is the payload for project.updated: what every member who may open the project sees in its header.
type ProjectUpdatedEvent struct {
	ProjectID   string      `json:"project_id"`
	WorkspaceID string      `json:"workspace_id"`
	Name        string      `json:"name"`
	Icon        ProjectIcon `json:"icon" jsonschema:"The project's icon; empty for the default one."`
	Prefix      string      `json:"prefix" jsonschema:"The letters its ticket keys start with; empty until it has one."`
	UpdatedAt   time.Time   `json:"updated_at"`
	ActorID     string      `json:"actor_id,omitempty" jsonschema:"The user who made the change; empty for an automation."`
	// Repositories names no repository: who may read those is asked where they are listed.
	Repositories bool `json:"repositories,omitempty" jsonschema:"True when a repository was attached or removed, or where its tests live changed."`
}

// ProjectCreatedEvent is the payload for project.created.
type ProjectCreatedEvent struct {
	ProjectID   string      `json:"project_id"`
	WorkspaceID string      `json:"workspace_id"`
	Name        string      `json:"name"`
	Prefix      string      `json:"prefix"`
	Icon        ProjectIcon `json:"icon" jsonschema:"The project's icon; empty for the default one."`
	ActorID     string      `json:"actor_id,omitempty" jsonschema:"The user who made it; empty for an automation."`
}

// ProjectDeletedEvent is the payload for project.deleted.
type ProjectDeletedEvent struct {
	ProjectID   string `json:"project_id,omitempty"`
	WorkspaceID string `json:"workspace_id"`
	ActorID     string `json:"actor_id,omitempty" jsonschema:"The user who deleted it; empty for an automation."`
}

// ProjectReorderedEvent is the payload for project.reordered.
type ProjectReorderedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ActorID     string `json:"actor_id,omitempty" jsonschema:"The user who moved them; empty for an automation."`
}

// TicketCategoryChangedEvent is the payload for ticket.category_changed.
type TicketCategoryChangedEvent struct {
	TicketID   string `json:"ticket_id"`
	CategoryID string `json:"category_id"`
	ProjectID  string `json:"project_id,omitempty" jsonschema:"The ticket's project."`
}

// TicketProjectChangedEvent is the payload for ticket.project_changed.
type TicketProjectChangedEvent struct {
	TicketID          string `json:"ticket_id"`
	ProjectID         string `json:"project_id" jsonschema:"The project the ticket moved into."`
	PreviousProjectID string `json:"previous_project_id" jsonschema:"The project the ticket moved out of."`
}

// NotificationCreatedEvent names the new notices' recipients and place; the live socket delivers it to the recipients alone.
type NotificationCreatedEvent struct {
	UserIDs     []string `json:"user_ids" jsonschema:"The people whose inbox gained or lifted a notice."`
	WorkspaceID string   `json:"workspace_id" jsonschema:"The workspace whose inbox holds the notices; empty for a subject that belongs to no workspace."`
	ProjectID   string   `json:"project_id,omitempty" jsonschema:"The subject's project, when it has one."`
}

// NotificationReadChangedEvent is the payload for notification.read_changed; it names no notice, since a client rereads its
// inbox and count together.
type NotificationReadChangedEvent struct {
	UserID      string `json:"user_id" jsonschema:"The person whose inbox changed, the only one it reaches."`
	MembersOnly bool   `json:"members_only" jsonschema:"Always true: what a person has read is never delivered to integrations or automations."`
}

// DestinationChangedEvent is the payload for notification.destination_changed; it names the destination, never its URL.
type DestinationChangedEvent struct {
	ID          string `json:"id" jsonschema:"The destination that changed."`
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace it belongs to."`
	Removed     bool   `json:"removed,omitempty" jsonschema:"True when it was deleted."`
	OwnerClosed bool   `json:"owner_closed,omitempty" jsonschema:"True when it was switched off because the account that set it up was disabled or removed."`
}

// HandleDestinationChanged tells a workspace's people a destination went quiet with the account that set it up.
func HandleDestinationChanged(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its id or workspace", func(e DestinationChangedEvent) bool { return e.ID != "" && e.WorkspaceID != "" }, svc.onDestinationChanged)
}

// NotificationPushRequestedEvent is the payload for notification.push_requested: ids only, the phone fetches the content.
type NotificationPushRequestedEvent struct {
	Notifications []NotificationPushItem `json:"notifications"`
}

// NotificationPushItem is one new inbox row; WorkspaceID is empty when the subject is not workspace-scoped.
type NotificationPushItem struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	// Page is a page to whoever is on call, which a phone rings for at once.
	Page bool `json:"page,omitempty"`
}

// ticketCreatedEvent is declared consumer-side so this package stays decoupled from tickets (ADR 0017).
type ticketCreatedEvent struct {
	Ticket           ticketRef `json:"ticket"`
	MentionedUserIDs []string  `json:"mentioned_user_ids"`
}

// ticketUpdatedEvent mirrors ticket.updated: a title, body, or source doc edit and the people it newly mentions.
type ticketUpdatedEvent struct {
	Ticket           ticketRef `json:"ticket"`
	ActorID          string    `json:"actor_id"`
	MentionedUserIDs []string  `json:"mentioned_user_ids"`
}

// ticketStatusChangedEvent mirrors ticket.status_changed.
type ticketStatusChangedEvent struct {
	Ticket ticketRef `json:"ticket"`
	Actor  struct {
		UserID string `json:"user_id"`
	} `json:"actor"`
}

// ticketPersonChangedEvent mirrors ticket.developer_changed and ticket.tester_changed; an empty To is nobody.
type ticketPersonChangedEvent struct {
	Ticket ticketRef `json:"ticket"`
	To     string    `json:"to"`
	ToID   string    `json:"to_id"`
	Actor  struct {
		UserID string `json:"user_id"`
	} `json:"actor"`
}

// ticketRef is the slice of a ticket the generation rules need.
type ticketRef struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Developer   string `json:"developer"`
	DeveloperID string `json:"developer_id"`
	Tester      string `json:"tester"`
	TesterID    string `json:"tester_id"`
	Reporter    struct {
		Kind         string `json:"kind"`
		Login        string `json:"login"`
		AutomationID string `json:"automation_id"`
	} `json:"reporter"`
}

// importedTicketKind is the reporter kind of a ticket an import filed, which tells nobody (ADR 0201).
const importedTicketKind = "import"

// strangerReporterKinds file tickets whose @names a stranger typed: a received mail, an intake form's report and a
// feedback board's request (ADR 0243, ADR 0300).
var strangerReporterKinds = map[string]bool{"email": true, "form": true, "public": true}

// textMentions are the logins written as @login in the title or body, none for a ticket a stranger wrote or a deployed
// stack filed, which may pass on what its own visitors typed (ADR 0520).
func (t ticketRef) textMentions() []string {
	if strangerReporterKinds[t.Reporter.Kind] || strings.HasPrefix(t.Reporter.AutomationID, identity.StackAutomation) {
		return nil
	}
	return extractMentions(t.Title + " " + t.Body)
}

// serviceOutageEvent mirrors the deploy domain's service.container_stopped and service.container_recovered payloads.
type serviceOutageEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	StackID     string `json:"stack_id"`
	StackName   string `json:"stack_name"`
	Service     string `json:"service"`
	ExitCode    int    `json:"exit_code"`
	OOM         bool   `json:"oom"`
	Removed     bool   `json:"removed"`
	Finished    bool   `json:"finished"`
}

func (e serviceOutageEvent) stack() stackNotice {
	return stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}
}

// degradedEvent mirrors the deploy domain's service.degraded_started and service.degraded_ended payloads.
type degradedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	StackID     string `json:"stack_id"`
	StackName   string `json:"stack_name"`
	Service     string `json:"service"`
	EndedBy     string `json:"ended_by"`
}

func (e degradedEvent) stack() stackNotice {
	return stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}
}

// onCallPagedEvent mirrors the deploy domain's stack.on_call_paged payload.
type onCallPagedEvent struct {
	WorkspaceID string   `json:"workspace_id"`
	ProjectID   string   `json:"project_id"`
	StackID     string   `json:"stack_id"`
	StackName   string   `json:"stack_name"`
	UserID      string   `json:"user_id"`
	Services    []string `json:"services"`
	Reason      string   `json:"reason"`
	Page        int      `json:"page"`
	Last        bool     `json:"last"`
}

// onCallOverEvent mirrors the deploy domain's stack.on_call_over payload.
type onCallOverEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	StackID     string `json:"stack_id"`
	StackName   string `json:"stack_name"`
	UserID      string `json:"user_id"`
	Service     string `json:"service"`
	Removed     bool   `json:"removed"`
	Finished    bool   `json:"finished"`
	// Since is when what was down without a break went down; zero in an event written before it was carried.
	Since time.Time `json:"since"`
}

// onCallHandoverEvent mirrors the deploy domain's stack.on_call_handover payload.
type onCallHandoverEvent struct {
	ProjectID string    `json:"project_id"`
	What      string    `json:"what"`
	FromID    string    `json:"from_id"`
	ToID      string    `json:"to_id"`
	HeldBy    string    `json:"held_by"`
	SetBy     string    `json:"set_by"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
}

// onCallAssignedEvent mirrors the deploy domain's stack.on_call_assigned payload.
type onCallAssignedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Role        string `json:"role"`
	ActorID     string `json:"actor_id"`
	People      []struct {
		UserID   string    `json:"user_id"`
		StartsAt time.Time `json:"starts_at"`
	} `json:"people"`
}

// pipelineWaitEvent mirrors the plays domain's pipeline.gate_waiting and pipeline.sent_back payloads.
type pipelineWaitEvent struct {
	TicketID    string   `json:"ticket_id"`
	ProjectID   string   `json:"project_id"`
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	StepName    string   `json:"step_name"`
	Ticket      string   `json:"ticket"`
	By          string   `json:"by"`
	UserIDs     []string `json:"user_ids"`
}

// errorRateEvent mirrors the deploy domain's stack.error_rate_crossed and stack.error_rate_recovered payloads.
type errorRateEvent struct {
	WorkspaceID   string  `json:"workspace_id"`
	ProjectID     string  `json:"project_id"`
	StackID       string  `json:"stack_id"`
	StackName     string  `json:"stack_name"`
	PeakPercent   float64 `json:"peak_percent"`
	LimitPercent  float64 `json:"limit_percent"`
	WindowMinutes int     `json:"window_minutes"`
}

func (e errorRateEvent) stack() stackNotice {
	return stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}
}

// scanCompletedEvent mirrors the deploy domain's stack.scan_completed payload.
type scanCompletedEvent struct {
	WorkspaceID    string   `json:"workspace_id"`
	ProjectID      string   `json:"project_id"`
	StackID        string   `json:"stack_id"`
	StackName      string   `json:"stack_name"`
	NewCritical    int      `json:"new_critical"`
	NewCriticalIDs []string `json:"new_critical_ids"`
}

func (e scanCompletedEvent) stack() stackNotice {
	return stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}
}

// checkEvent mirrors the deploy domain's stack.check_failed and stack.check_recovered payloads.
type checkEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	StackID     string `json:"stack_id"`
	StackName   string `json:"stack_name"`
	CheckName   string `json:"check_name"`
	Hostname    string `json:"hostname"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	StatusCode  int    `json:"status_code"`
}

func (e checkEvent) stack() stackNotice {
	return stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}
}

// outcome words the check's newest result as the deploy domain does: up, down with its code, or not reached.
func (e checkEvent) outcome() string {
	switch {
	case e.Kind == "heartbeat" && e.Status == "down":
		return "no ping came in time"
	case e.Status == "down":
		return fmt.Sprintf("down (%d)", e.StatusCode)
	case e.Status == "unreachable":
		return "could not be reached"
	}
	return "up"
}

// databaseEvent mirrors the deploy domain's stack.database_backup_failed and stack.database_restored payloads.
type databaseEvent struct {
	WorkspaceID   string    `json:"workspace_id"`
	ProjectID     string    `json:"project_id"`
	StackID       string    `json:"stack_id"`
	StackName     string    `json:"stack_name"`
	OnlyOnMachine bool      `json:"only_on_machine"`
	Succeeded     bool      `json:"succeeded"`
	Error         string    `json:"error"`
	BackupAt      time.Time `json:"backup_at"`
}

func (e databaseEvent) text(kind Kind) string {
	switch {
	case kind == KindDatabaseBackupFailed && e.OnlyOnMachine:
		return fmt.Sprintf("The backup of %s is only on its own machine: %s", e.StackName, e.Error)
	case kind == KindDatabaseBackupFailed:
		return fmt.Sprintf("The backup of %s failed: %s", e.StackName, e.Error)
	case !e.Succeeded:
		return fmt.Sprintf("The restore of %s failed: %s", e.StackName, e.Error)
	}
	return fmt.Sprintf("%s was restored to its backup of %s", e.StackName, e.BackupAt.UTC().Format("2 January 2006, 15:04 UTC"))
}

// certificateEvent mirrors the deploy domain's stack.check_certificate_expiring payload.
type certificateEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	StackID     string `json:"stack_id"`
	StackName   string `json:"stack_name"`
	Hostname    string `json:"hostname"`
	DaysLeft    int    `json:"days_left"`
}

// machineThresholdEvent mirrors the runner domain's machine.threshold_crossed and machine.threshold_recovered payloads.
type machineThresholdEvent struct {
	MachineID     string  `json:"machine_id"`
	MachineName   string  `json:"machine_name"`
	UsedPercent   float64 `json:"used_percent"`
	LimitPercent  float64 `json:"limit_percent"`
	WindowMinutes int     `json:"window_minutes"`
}

// docEvent mirrors the docs domain's doc.created / doc.updated payloads.
type docEvent struct {
	Doc              docRef   `json:"doc"`
	ActorID          string   `json:"actor_id"`
	MentionedUserIDs []string `json:"mentioned_user_ids"`
	LockChanged      bool     `json:"lock_changed"`
}

// docRef is the slice of a doc the generation rules need.
type docRef struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
}

// docQuestionsPostedEvent mirrors the docs domain's doc.clarification.round_posted payload.
type docQuestionsPostedEvent struct {
	Doc           docRef `json:"doc"`
	StartedBy     string `json:"started_by"`
	QuestionCount int    `json:"question_count"`
	NoGaps        bool   `json:"no_gaps"`
}

// docRoundAnsweredEvent mirrors the docs domain's doc.clarification.round_answered payload.
type docRoundAnsweredEvent struct {
	Doc       docRef `json:"doc"`
	StartedBy string `json:"started_by"`
	ActorID   string `json:"actor_id"`
}

// docChangeEvent mirrors the docs domain's doc.change_proposed, doc.change_accepted and doc.change_declined payloads.
type docChangeEvent struct {
	Doc        docRef `json:"doc"`
	State      string `json:"state"`
	ProposedBy string `json:"proposed_by"`
	ActorID    string `json:"actor_id"`
}

// memoryUpdatedEvent mirrors the memories domain's memory.updated payload.
type memoryUpdatedEvent struct {
	Memory    memoryRef `json:"memory"`
	AuthorID  string    `json:"author_id"`
	AuthorVia string    `json:"author_via"`
}

// memoryRef is the slice of a memory the generation rules need.
type memoryRef struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Title       string `json:"title"`
	Version     int    `json:"version"`
}

// memoryProposedEvent mirrors the memories domain's memory.proposed payload.
type memoryProposedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Title       string `json:"title"`
	AuthorID    string `json:"author_id"`
	AuthorVia   string `json:"author_via"`
}

// playRunFinishedEvent mirrors the plays domain's run payloads; Was is play.run_resumed's alone.
type playRunFinishedEvent struct {
	TrailID     string `json:"trail_id"`
	PlayLabel   string `json:"play_label"`
	TargetType  string `json:"target_type"`
	TargetID    string `json:"target_id"`
	TargetTitle string `json:"target_title"`
	StarterID   string `json:"starter_id"`
	WorkspaceID string `json:"workspace_id"`
	Outcome     string `json:"outcome"`
	Was         string `json:"was"`
	// Reminder marks a play.run_waiting sent again while the question stays unanswered.
	Reminder bool `json:"reminder"`
	// WaitsFor is the computer an answered run waits for, on such a reminder.
	WaitsFor string `json:"waits_for"`
	// Stalled marks a play.run_finished whose silence window failed the run.
	Stalled bool `json:"stalled"`
}

// readEvent reads ev's payload as T. One that does not parse, or lacks what has looks for, is the same on every try.
func readEvent[T any](ev eventbus.Event, needs string, has func(T) bool) (T, error) {
	var e T
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return e, apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if !has(e) {
		return e, apperrs.Fatal(fmt.Errorf("%s missing %s", ev.Topic, needs))
	}
	return e, nil
}

// onEvent hands what readEvent reads to notify, under ev's id so a redelivery notifies nobody twice.
func onEvent[T any](ctx context.Context, ev eventbus.Event, needs string, has func(T) bool, notify func(context.Context, T) error) error {
	e, err := readEvent(ev, needs, has)
	if err != nil {
		return err
	}
	return notify(CtxWithEventKey(ctx, ev.ID), e)
}

func namesRunAndStarter(e playRunFinishedEvent) bool { return e.TrailID != "" && e.StarterID != "" }

// HandlePlayRunFinished notifies the run's starter once per terminal outcome, linking to the target.
func HandlePlayRunFinished(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "trail id or starter", namesRunAndStarter, svc.onPlayRunFinished)
}

// HandlePlayRunResumed rewords the starter's failed or interrupted notice once the run is going again.
func HandlePlayRunResumed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "trail id or starter", namesRunAndStarter, svc.onPlayRunResumed)
}

// HandlePlayRunWaiting tells the starter their run stopped on a question, linking to the target.
func HandlePlayRunWaiting(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "trail id or starter", namesRunAndStarter, svc.onPlayRunWaiting)
}

// computerMoveEvent mirrors the pairing domain's computer.move_requested payload.
type computerMoveEvent struct {
	ComputerID string `json:"computer_id"`
	UserID     string `json:"user_id"`
}

// HandleComputerMoveRequested tells a computer's owner, once, to move their computers to the Nexul app.
func HandleComputerMoveRequested(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "computer or owner", func(e computerMoveEvent) bool { return e.ComputerID != "" && e.UserID != "" })
	if err != nil {
		return err
	}
	return svc.onComputerMoveRequested(CtxWithEventKey(ctx, ev.ID), e.UserID, e.ComputerID)
}

// HandleTicketCreated notifies the developer, the tester, and every user @-mentioned in the title or body.
func HandleTicketCreated(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "ticket id", func(e ticketCreatedEvent) bool { return e.Ticket.ID != "" })
	if err != nil {
		return err
	}
	if e.Ticket.Reporter.Kind == importedTicketKind {
		return nil
	}
	return svc.onTicketCreated(CtxWithEventKey(ctx, ev.ID), e.Ticket, e.MentionedUserIDs)
}

// HandleTicketUpdated tells each person an edit newly @-mentions, never the editor.
func HandleTicketUpdated(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "ticket id", func(e ticketUpdatedEvent) bool { return e.Ticket.ID != "" }, svc.onTicketUpdated)
}

// HandleTicketStatusChanged notifies the developer, the tester, and @-mentioned users of that ticket, never the mover.
func HandleTicketStatusChanged(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "ticket id", func(e ticketStatusChangedEvent) bool { return e.Ticket.ID != "" })
	if err != nil {
		return err
	}
	return svc.onTicketStatusChanged(CtxWithEventKey(ctx, ev.ID), e.Ticket, e.Actor.UserID)
}

// HandleTicketPersonChanged tells whoever a ticket was given to, as its developer or tester, unless they took it themselves.
func HandleTicketPersonChanged(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "ticket id", func(e ticketPersonChangedEvent) bool { return e.Ticket.ID != "" }, svc.onTicketPersonChanged)
}

// HandleServiceStopped tells the stack's watchers a service went down.
func HandleServiceStopped(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack id", func(e serviceOutageEvent) bool { return e.StackID != "" }, svc.onServiceStopped)
}

// HandleServiceRecovered tells the stack's watchers the service has stayed up.
func HandleServiceRecovered(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack id", func(e serviceOutageEvent) bool { return e.StackID != "" }, svc.onServiceRecovered)
}

// HandleDegradedStarted tells the stack's watchers a container has been unhealthy for a while.
func HandleDegradedStarted(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack id", func(e degradedEvent) bool { return e.StackID != "" }, svc.onDegradedStarted)
}

// HandleDegradedEnded tells the stack's watchers that is over.
func HandleDegradedEnded(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack id", func(e degradedEvent) bool { return e.StackID != "" }, svc.onDegradedEnded)
}

// HandleOnCallPaged pages the person whose week it is.
func HandleOnCallPaged(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack, user or services", func(e onCallPagedEvent) bool { return e.StackID != "" && e.UserID != "" && len(e.Services) > 0 }, svc.onOnCallPaged)
}

// HandleOnCallOver turns the page's notice into one saying the stack is back.
func HandleOnCallOver(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack or user", func(e onCallOverEvent) bool { return e.StackID != "" && e.UserID != "" }, svc.onOnCallOver)
}

// onCallEmptyEvent mirrors the deploy domain's stack.on_call_empty payload.
type onCallEmptyEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Role        string `json:"role"`
	SetBy       string `json:"set_by"`
}

// HandleOnCallEmpty tells whoever set a rotation that nobody is on it any more.
func HandleOnCallEmpty(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "project", func(e onCallEmptyEvent) bool { return e.ProjectID != "" }, svc.onOnCallEmpty)
}

// automationSkippedEvent mirrors the automations domain's automation.event_skipped payload.
type automationSkippedEvent struct {
	WorkspaceID  string `json:"workspace_id"`
	AutomationID string `json:"automation_id"`
	Name         string `json:"name"`
	EventTopic   string `json:"event_topic"`
}

// HandleAutomationSkipped tells whoever may change an automation that it skipped an event it could not read.
func HandleAutomationSkipped(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "automation or workspace", func(e automationSkippedEvent) bool { return e.AutomationID != "" && e.WorkspaceID != "" }, svc.onAutomationSkipped)
}

// HandleOnCallHandover tells who a handed-over week concerns: the two people, and once it changed hands whoever set the rotation.
func HandleOnCallHandover(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "project", func(e onCallHandoverEvent) bool { return e.ProjectID != "" }, svc.onOnCallHandover)
}

// HandleOnCallAssigned tells each person a role put on call when their first week is.
func HandleOnCallAssigned(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "project", func(e onCallAssignedEvent) bool { return e.ProjectID != "" }, svc.onOnCallAssigned)
}

// HandlePipelineWaiting tells whoever a pipeline waits for: a gate's deciders, or whose plays were sent back. The title
// says it all, since a phone app from before pipelines opens the ticket and shows nothing else of it.
func HandlePipelineWaiting(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "ticket id", func(e pipelineWaitEvent) bool { return e.TicketID != "" })
	if err != nil {
		return err
	}
	kind, title := KindPipelineGate, fmt.Sprintf("%s waits for your approval at %s: %s", e.Name, e.StepName, e.Ticket)
	if ev.Topic == string(KindPipelineSentBack) {
		kind, title = KindPipelineSentBack, fmt.Sprintf("%s sent %s back at %s; start it again when you agree: %s", e.By, e.Name, e.StepName, e.Ticket)
	}
	n := notice{subjectType: SubjectTicket, subjectID: e.TicketID, subjectTitle: title, workspaceID: e.WorkspaceID, projectID: e.ProjectID}
	return svc.fanOutByUserID(ctx, ev.ID, n, kind, e.UserIDs)
}

// HandleErrorRateCrossed tells the stack's watchers its 5xx share went over the rule.
func HandleErrorRateCrossed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := parseErrorRate(ev)
	if err != nil {
		return err
	}
	return svc.onErrorRateCrossed(CtxWithEventKey(ctx, ev.ID), e)
}

// HandleErrorRateRecovered tells the stack's watchers the share has stayed under the limit.
func HandleErrorRateRecovered(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := parseErrorRate(ev)
	if err != nil {
		return err
	}
	return svc.onErrorRateRecovered(CtxWithEventKey(ctx, ev.ID), e)
}

// HandleScanCompleted tells the stack's watchers of critical vulnerabilities with a fix that no scan told of before.
func HandleScanCompleted(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "stack id", func(e scanCompletedEvent) bool { return e.StackID != "" }, svc.onScanCompleted)
}

func parseErrorRate(ev eventbus.Event) (errorRateEvent, error) {
	return readEvent(ev, "stack id", func(e errorRateEvent) bool { return e.StackID != "" })
}

// HandleCheckAlert tells a stack's watchers a check failed, passes again or switched itself off, or its certificate is
// about to expire.
func HandleCheckAlert(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	ctx = CtxWithEventKey(ctx, ev.ID)
	if ev.Topic == string(KindCertificateExpiring) {
		var e certificateEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil || e.StackID == "" {
			return apperrs.Fatal(fmt.Errorf("parse %s: %v", ev.Topic, err))
		}
		message := fmt.Sprintf("The certificate of %s on %s expires in %d days", e.Hostname, e.StackName, e.DaysLeft)
		return svc.notifyStackWatchers(ctx, stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}, KindCertificateExpiring, message)
	}
	e, err := parseCheck(ev)
	if err != nil {
		return err
	}
	if ev.Topic == string(KindCheckSwitchedOff) {
		message := fmt.Sprintf("%s on %s was switched off: %s no longer routes to the stack", e.CheckName, e.StackName, e.Hostname)
		return svc.notifyStackWatchers(ctx, e.stack(), KindCheckSwitchedOff, message)
	}
	if ev.Topic == string(KindCheckRecovered) {
		return svc.notifyStackWatchers(ctx, e.stack(), KindCheckRecovered, fmt.Sprintf("%s on %s passes again", e.CheckName, e.StackName))
	}
	return svc.notifyStackWatchers(ctx, e.stack(), KindCheckFailed, checkFailedText(e))
}

// HandleStackDatabase tells the stack's people its database was not backed up, or was restored.
func HandleStackDatabase(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "stack id", func(e databaseEvent) bool { return e.StackID != "" })
	if err != nil {
		return err
	}
	kind := Kind(ev.Topic)
	return svc.notifyStackWatchers(CtxWithEventKey(ctx, ev.ID), stackNotice{ID: e.StackID, WorkspaceID: e.WorkspaceID, ProjectID: e.ProjectID}, kind, e.text(kind))
}

func checkFailedText(e checkEvent) string {
	return fmt.Sprintf("%s on %s failed: %s", e.CheckName, e.StackName, e.outcome())
}

func parseCheck(ev eventbus.Event) (checkEvent, error) {
	return readEvent(ev, "stack id", func(e checkEvent) bool { return e.StackID != "" })
}

// HandleMachineThreshold tells a machine's managers its disk went over the rule, or came back under it.
func HandleMachineThreshold(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "its machine", func(e machineThresholdEvent) bool { return e.MachineID != "" && e.MachineName != "" })
	if err != nil {
		return err
	}
	return svc.onMachineThreshold(CtxWithEventKey(ctx, ev.ID), e, Kind(ev.Topic))
}

// HandleDocCreated tells the people the new doc @-mentions; nobody else is watching it yet but its creator.
func HandleDocCreated(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "doc id", func(e docEvent) bool { return e.Doc.ID != "" })
	if err != nil {
		return err
	}
	return svc.onDocActivity(CtxWithEventKey(ctx, ev.ID), e, KindDocCreated)
}

// HandleDocUpdated notifies the doc's watchers except the editor; people the edit newly @-mentions get a mention instead.
// A lock or unlock is no edit and tells nobody.
func HandleDocUpdated(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "doc id", func(e docEvent) bool { return e.Doc.ID != "" })
	if err != nil {
		return err
	}
	if e.LockChanged {
		return nil
	}
	return svc.onDocActivity(CtxWithEventKey(ctx, ev.ID), e, KindDocUpdated)
}

// HandleDocQuestionsPosted tells the doc's watchers a round asked new questions, never the round's starter; a round
// that found no gaps asked nothing and tells nobody.
func HandleDocQuestionsPosted(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "doc id", func(e docQuestionsPostedEvent) bool { return e.Doc.ID != "" }, svc.onDocQuestionsPosted)
}

// HandleDocRoundAnswered tells the round's starter its last question was answered, unless they answered it themself.
func HandleDocRoundAnswered(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "doc id or starter", func(e docRoundAnsweredEvent) bool { return e.Doc.ID != "" && e.StartedBy != "" }, svc.onDocRoundAnswered)
}

// HandleDocChange tells the doc's watchers of a new change request, once, never its proposer; an accept or a decline
// tells only the proposer, unless they decided it themself.
func HandleDocChange(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "doc id or proposer", func(e docChangeEvent) bool { return e.Doc.ID != "" && e.ProposedBy != "" }, svc.onDocChange)
}

// HandleMemoryUpdated notifies every workspace member who holds memories:read, except the author.
func HandleMemoryUpdated(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "memory id", func(e memoryUpdatedEvent) bool { return e.Memory.ID != "" })
	if err != nil {
		return err
	}
	return svc.onMemoryUpdated(CtxWithEventKey(ctx, ev.ID), e.Memory, e.AuthorID, e.AuthorVia)
}

// HandleMemoryProposed tells every member who may write memories in the project that a lesson waits for a decision.
func HandleMemoryProposed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "project id", func(e memoryProposedEvent) bool { return e.ProjectID != "" }, svc.onMemoryProposed)
}

// mentionRe matches @-mention tokens anywhere in a ticket's title or body; a login from another sign-in may hold an
// underscore, which chat's mentions read too, so @jane_doe never reaches jane.
var mentionRe = regexp.MustCompile(`@([a-zA-Z0-9](?:[a-zA-Z0-9_-]*[a-zA-Z0-9])?)`)

// extractMentions lowercases logins since GitHub usernames are case-insensitive.
func extractMentions(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range mentionRe.FindAllStringSubmatch(text, -1) {
		login := strings.ToLower(strings.TrimSpace(m[1]))
		if login == "" || seen[login] {
			continue
		}
		seen[login] = true
		out = append(out, login)
	}
	return out
}

// meetingEvent mirrors the calendar domain's meeting payloads.
type meetingEvent struct {
	Meeting struct {
		ID          string    `json:"id"`
		WorkspaceID string    `json:"workspace_id"`
		OrganiserID string    `json:"organiser_id"`
		Title       string    `json:"title"`
		StartsAt    time.Time `json:"starts_at"`
		Timezone    string    `json:"timezone"`
		Repeats     string    `json:"repeats"`
		RepeatUntil time.Time `json:"repeat_until"`
		SeriesID    string    `json:"series_id"`
	} `json:"meeting"`
	ActorID    string    `json:"actor_id"`
	UserIDs    []string  `json:"user_ids"`
	InvitedIDs []string  `json:"invited_ids"`
	Uninvited  []string  `json:"uninvited_ids"`
	StartsAt   time.Time `json:"occurrence_starts_at"`
	BookedBy   string    `json:"booked_by"`
	Moved      *struct {
		StartsAt    time.Time `json:"starts_at"`
		EndsAt      time.Time `json:"ends_at"`
		WasStartsAt time.Time `json:"was_starts_at"`
		WasEndsAt   time.Time `json:"was_ends_at"`
		NewTimezone bool      `json:"new_timezone"`
	} `json:"moved"`
}

func (e meetingEvent) repeating() bool { return e.Meeting.Repeats != "" && e.Meeting.Repeats != "none" }

func parseMeetingEvent(ev eventbus.Event) (meetingEvent, error) {
	return readEvent(ev, "meeting id", func(e meetingEvent) bool { return e.Meeting.ID != "" })
}

// HandleMeetingChanged tells the people a new or changed meeting invites for the first time, a meeting's organiser that a
// visitor booked or moved a call on their booking page, and everyone else in it that it moved or is back on.
func HandleMeetingChanged(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := parseMeetingEvent(ev)
	if err != nil {
		return err
	}
	ctx = CtxWithEventKey(ctx, ev.ID)
	told, kind, title := e.InvitedIDs, KindMeetingInvited, "Invited to "+e.Meeting.Title
	if e.BookedBy != "" {
		told, kind, title = []string{e.Meeting.OrganiserID}, KindMeetingBooked, e.BookedBy+" booked a call"
		if ev.Topic != "meeting.created" {
			title = e.BookedBy + " moved their call"
		}
	}
	if len(told) > 0 {
		if err := svc.onMeeting(ctx, e, kind, title, told); err != nil {
			return err
		}
	}
	rest := slices.DeleteFunc(e.UserIDs, func(id string) bool { return slices.Contains(told, id) || slices.Contains(e.Uninvited, id) })
	if ev.Topic == "meeting.restored" {
		return svc.onMeetingTimes(ctx, e, KindMeetingRestored, func(loc *time.Location) string { return restoredTitle(e, svc.now(), loc) }, rest)
	}
	if e.Moved == nil {
		return nil
	}
	return svc.onMeetingTimes(ctx, e, KindMeetingMoved, func(loc *time.Location) string { return e.Meeting.Title + movedWords(e, loc) }, rest)
}

// meetingTime is a time as a notice tells it to someone in loc; UTC says so, being also where a reader with no timezone is.
func meetingTime(t time.Time, loc *time.Location) string {
	if loc == time.UTC {
		return t.UTC().Format("Mon 2 Jan 15:04 UTC")
	}
	return t.In(loc).Format("Mon 2 Jan 15:04")
}

// movedWords is " moved to Tue 9 Mar 14:00, was Mon 8 Mar 10:00": the new time first, since a phone cuts a long title.
func movedWords(e meetingEvent, loc *time.Location) string {
	verb, now, was := " moved to ", e.Moved.StartsAt, e.Moved.WasStartsAt
	if now.Equal(was) {
		verb, now, was = " now ends ", e.Moved.EndsAt, e.Moved.WasEndsAt
	}
	words := verb + meetingTime(now, loc) + ", was " + meetingTime(was, loc)
	if !e.repeating() {
		return words
	}
	if e.Moved.NewTimezone {
		return words + ", and later dates" + untilDay(e, loc) + " keep to " + e.Meeting.Timezone + " time"
	}
	return words + ", and later dates" + untilDay(e, loc) + " with it"
}

// restoredTitle says when a meeting put back takes place: its one date, or the dates of a series still ahead.
func restoredTitle(e meetingEvent, now time.Time, loc *time.Location) string {
	title := e.Meeting.Title + " is back on"
	switch {
	case e.Moved != nil:
		return title + " and" + movedWords(e, loc)
	case !e.repeating():
		return title + ", " + meetingTime(e.Meeting.StartsAt, loc)
	case e.Meeting.StartsAt.After(now):
		return title + " from " + meetingTime(e.Meeting.StartsAt, loc) + untilDay(e, loc)
	}
	return title
}

// untilDay is " until Thu 11 Mar", the last day a series takes place on, or nothing for one that repeats for good.
func untilDay(e meetingEvent, loc *time.Location) string {
	if e.Meeting.RepeatUntil.IsZero() {
		return ""
	}
	return " until " + lastRepeatDay(e.Meeting.StartsAt.In(loc), e.Meeting.RepeatUntil.In(loc)).Format("Mon 2 Jan")
}

// HandleMeetingCancelled tells everyone invited that a meeting is off.
func HandleMeetingCancelled(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := parseMeetingEvent(ev)
	if err != nil {
		return err
	}
	return svc.onMeeting(CtxWithEventKey(ctx, ev.ID), e, KindMeetingCancelled, cancelledTitle(e, svc.now()), e.UserIDs)
}

// cancelledTitle says which dates are off when others of the series still stand: one date alone, a date and all after it, or
// the dates of a part in the middle, whose later ones someone split off before.
func cancelledTitle(e meetingEvent, now time.Time) string {
	loc, err := time.LoadLocation(e.Meeting.Timezone)
	if err != nil {
		loc = time.UTC
	}
	date := e.Meeting.StartsAt.In(loc).Format("Mon 2 Jan")
	if e.Meeting.SeriesID != "" {
		return e.Meeting.Title + " on " + date + " was cancelled"
	}
	if e.repeating() && e.Meeting.StartsAt.After(now) {
		if e.Meeting.RepeatUntil.IsZero() {
			return e.Meeting.Title + " was cancelled from " + date + " on"
		}
		return e.Meeting.Title + " was cancelled from " + date + untilDay(e, loc)
	}
	return e.Meeting.Title + " was cancelled"
}

// lastRepeatDay is the last day a series can take place on: a split ends it a second before a date it no longer has, which
// is on that date's own day.
func lastRepeatDay(start, until time.Time) time.Time {
	if time.Date(until.Year(), until.Month(), until.Day(), start.Hour(), start.Minute(), 0, 0, until.Location()).After(until) {
		return until.AddDate(0, 0, -1)
	}
	return until
}

// HandleMeetingReminder tells each attendee an occurrence is about to start.
func HandleMeetingReminder(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := parseMeetingEvent(ev)
	if err != nil {
		return err
	}
	title := e.Meeting.Title + " " + startsIn(e.StartsAt.Sub(svc.now()))
	return svc.onMeeting(CtxWithEventKey(ctx, ev.ID), e, KindMeetingReminder, title, e.UserIDs)
}

// dueDateReminderEvent mirrors the calendar domain's due_date.reminder_due payload.
type dueDateReminderEvent struct {
	TicketID    string   `json:"ticket_id"`
	ProjectID   string   `json:"project_id"`
	WorkspaceID string   `json:"workspace_id"`
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	DueOn       string   `json:"due_on"`
	UserIDs     []string `json:"user_ids"`
}

// HandleDueDateReminder tells a ticket's developer the day it is due, by its date: a due date set to today, or a notice read
// the next morning, is no longer due tomorrow.
func HandleDueDateReminder(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "ticket id", func(e dueDateReminderEvent) bool { return e.TicketID != "" })
	if err != nil {
		return err
	}
	due, err := time.Parse(time.DateOnly, e.DueOn)
	if err != nil {
		return apperrs.Fatal(fmt.Errorf("due date %q of ticket %s: %w", e.DueOn, e.TicketID, err))
	}
	title := e.Key + " " + e.Title + " is due on " + due.Format("Mon 2 Jan")
	n := notice{subjectType: SubjectTicket, subjectID: e.TicketID, subjectTitle: title, workspaceID: e.WorkspaceID, projectID: e.ProjectID}
	ctx = CtxWithEventKey(ctx, ev.ID)
	return svc.fanOutByUserID(ctx, evtKey(ctx), n, KindTicketDueSoon, e.UserIDs)
}

// HandleTokenRejected tells the people who can set a new token that a secrets manager refused the one a runner, an
// automations host or the server holds.
func HandleTokenRejected(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its source or manager", func(e secretref.TokenRejectedEvent) bool { return e.Source != "" && e.Manager != "" }, svc.onTokenRejected)
}

// mailDroppedEvent mirrors the email domain's mail.dropped payload.
type mailDroppedEvent struct {
	ProjectID string `json:"project_id"`
	Reason    string `json:"reason"`
}

// HandleMailDropped tells a project's managers its mail address dropped mail at a cap; it fires once an hour at most.
func HandleMailDropped(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its project", func(e mailDroppedEvent) bool { return e.ProjectID != "" }, svc.onMailDropped)
}

// secretsFoundEvent mirrors the secret scan's secret_scan.found payload.
type secretsFoundEvent struct {
	ProjectID string `json:"project_id"`
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Found     int    `json:"found"`
	Held      int    `json:"held"`
}

// HandleSecretsFound tells a project's managers who may see findings that a push added secrets.
func HandleSecretsFound(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its project or count", func(e secretsFoundEvent) bool { return e.ProjectID != "" && e.Found != 0 }, svc.onSecretsFound)
}

// docsMirrorFailedEvent is the slice of doc.mirror.push_failed the notifier reads.
type docsMirrorFailedEvent struct {
	ProjectID  string `json:"project_id"`
	Repository string `json:"repository"`
	Error      string `json:"error"`
	UpdatedBy  string `json:"updated_by"`
}

// HandleDocsMirrorFailed tells whoever set up a project's docs mirror that its pushes started failing.
func HandleDocsMirrorFailed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its project", func(e docsMirrorFailedEvent) bool { return e.ProjectID != "" }, svc.onDocsMirrorFailed)
}

// backupFailedEvent is the slice of instance.backup_failed the notifier reads.
type backupFailedEvent struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// HandleBackupFailed tells the instance Owners a backup of the instance database failed.
func HandleBackupFailed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its name", func(e backupFailedEvent) bool { return e.Name != "" }, svc.onBackupFailed)
}

// accessReviewDueEvent mirrors the auth domain's access_review.due payload.
type accessReviewDueEvent struct {
	Month string `json:"month"`
}

// HandleAccessReviewDue reminds the instance Owners the month's access review is due.
func HandleAccessReviewDue(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its month", func(e accessReviewDueEvent) bool { return e.Month != "" }, svc.onAccessReviewDue)
}

// checksPausedEvent is the slice of instance.checks_paused the notifier reads.
type checksPausedEvent struct {
	Hostnames   int `json:"hostnames"`
	Unreachable int `json:"unreachable"`
}

// HandleChecksPaused tells the instance Owners that alerts of unreachable uptime checks are held back.
func HandleChecksPaused(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its count", func(e checksPausedEvent) bool { return e.Hostnames > 0 }, svc.onChecksPaused)
}

// restoreChangedEvent is the slice of instance.restore_changed the notifier reads.
type restoreChangedEvent struct {
	Name        string `json:"name"`
	State       string `json:"state"`
	Error       string `json:"error"`
	KeptAs      string `json:"kept_as"`
	RequestedBy string `json:"requested_by"`
}

// HandleRestoreChanged tells the instance Owners a restore replaced the database or was refused.
func HandleRestoreChanged(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its name", func(e restoreChangedEvent) bool { return e.Name != "" }, svc.onRestoreChanged)
}

// backupProposalEvent is the slice of instance.backup_proposal_changed the notifier reads.
type backupProposalEvent struct {
	ProposalID string `json:"proposal_id"`
	State      string `json:"state"`
	ProposedBy string `json:"proposed_by"`
	TokenName  string `json:"token_name"`
}

// HandleBackupProposed tells the people who may approve it that a change to the backup settings waits.
func HandleBackupProposed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "its proposal id", func(e backupProposalEvent) bool { return e.ProposalID != "" }, svc.onBackupProposed)
}

// capCrossedEvent is the slice of auto_play.cap_crossed the notifier reads.
type capCrossedEvent struct {
	WorkspaceID string   `json:"workspace_id"`
	MonthlyRuns int      `json:"monthly_runs"`
	Used        int      `json:"used"`
	Percent     int      `json:"percent"`
	People      []string `json:"people"`
}

// HandleCapCrossed tells whoever set a workspace's monthly cap on automatic runs, else the instance's Owners, that this
// month's runs neared or reached it.
func HandleCapCrossed(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "the workspace id", func(e capCrossedEvent) bool { return e.WorkspaceID != "" })
	if err != nil {
		return err
	}
	title := fmt.Sprintf("Automatic runs this month: %d of %d, %d%% of the cap", e.Used, e.MonthlyRuns, e.Percent)
	if e.Percent >= 100 {
		title = fmt.Sprintf("Automatic runs reached this month's cap of %d; no more start until it is raised or the month ends", e.MonthlyRuns)
	}
	n := notice{subjectType: SubjectRunCaps, subjectID: e.WorkspaceID, subjectTitle: title, workspaceID: e.WorkspaceID}
	ctx = CtxWithEventKey(ctx, ev.ID)
	if len(e.People) == 0 {
		return svc.tellOwners(ctx, KindAutoRunCapCrossed, n)
	}
	return svc.fanOutByUserID(ctx, ev.ID, n, KindAutoRunCapCrossed, e.People)
}

// sweepFinishedEvent is the slice of auto_play.sweep_finished the notifier reads.
type sweepFinishedEvent struct {
	Sweep struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id"`
		PlayLabel   string `json:"play_label"`
		Counts      struct {
			Finished int `json:"finished"`
			Asked    int `json:"asked"`
			Failed   int `json:"failed"`
			Skipped  int `json:"skipped"`
			DidntRun int `json:"didnt_run"`
		} `json:"counts"`
	} `json:"sweep"`
	People []string `json:"people"`
}

// HandleSweepFinished tells the people a sweep's runs went out as how it went, linking to its digest.
func HandleSweepFinished(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	return onEvent(ctx, ev, "the sweep id", func(e sweepFinishedEvent) bool { return e.Sweep.ID != "" }, svc.onSweepFinished)
}

// deployUpdatedEvent mirrors deploy.updated independently (ADR 0017).
type deployUpdatedEvent struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	StackID string `json:"stack_id"`
}

// HandleDestinationAlert queues a failed deploy, a service down, an error-rate trip or a play waiting on an answer for
// the destinations subscribed to it and returns (ADR 0227); their own relay sends, so no send runs on the bus.
func HandleDestinationAlert(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	ctx = CtxWithEventKey(ctx, ev.ID)
	switch ev.Topic {
	case "deploy.updated":
		var e deployUpdatedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil || e.ID == "" || e.StackID == "" {
			return apperrs.Fatal(fmt.Errorf("parse deploy.updated: %v", err))
		}
		return svc.onDeployUpdated(ctx, e)
	case "service.container_stopped":
		var e serviceOutageEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil || e.StackID == "" {
			return apperrs.Fatal(fmt.Errorf("parse service.container_stopped: %v", err))
		}
		return svc.alertServiceDown(ctx, e)
	case "stack.error_rate_crossed":
		e, err := parseErrorRate(ev)
		if err != nil {
			return err
		}
		return svc.alertErrorRate(ctx, e)
	case "stack.check_failed":
		e, err := parseCheck(ev)
		if err != nil {
			return err
		}
		return svc.alertCheckFailed(ctx, e)
	case "play.run_waiting":
		var e playRunFinishedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil || e.TrailID == "" {
			return apperrs.Fatal(fmt.Errorf("parse play.run_waiting: %v", err))
		}
		return svc.alertPlayWaiting(ctx, e)
	}
	return nil
}

// approvalRequestedEvent is the slice of approval.requested the notifier reads.
type approvalRequestedEvent struct {
	ApprovalID string `json:"approval_id"`
	UserID     string `json:"user_id"`
	TokenID    string `json:"token_id"`
	TokenName  string `json:"token_name"`
	Tool       string `json:"tool"`
	First      bool   `json:"first"`
}

// HandleApprovalRequested tells a token's owner that a call with it waits on their approval (ADR 0236).
func HandleApprovalRequested(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "its approval, user or token", func(e approvalRequestedEvent) bool { return e.ApprovalID != "" && e.UserID != "" && e.TokenID != "" })
	if err != nil {
		return err
	}
	// One notice, and so one push, per token while any of its calls waits; the card lists the rest.
	if !e.First {
		return nil
	}
	return svc.onApprovalRequested(CtxWithEventKey(ctx, ev.ID), e)
}

// agentAskedEvent is the slice of chat.message.created the notifier reads for an ask (ADR 0302).
type agentAskedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	Message     struct {
		ConversationID string `json:"conversation_id"`
		Via            string `json:"via"`
		Ask            *struct {
			TargetID string `json:"target_id"`
			Status   string `json:"status"`
		} `json:"ask"`
	} `json:"message"`
}

// threadMessage is the slice of a chat message a mention notice needs.
type threadMessage struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	AuthorID       string `json:"author_id"`
	AuthorKind     string `json:"author_kind"`
	Via            string `json:"via"`
	Mentions       []struct {
		Kind   string `json:"kind"`
		Handle string `json:"handle"`
	} `json:"mentions"`
}

// tells reports whether m's mentions tell people: only a member's own words do, not an agent's reply, a system line or
// a stranger's text.
func (m threadMessage) tells() bool {
	return m.AuthorKind == "user" && !fence.StrangerMessage(m.AuthorKind, m.Via)
}

// HandleMessagePosted tells the people a new message on a ticket's or doc's thread mentions; an Agent mention is the agent
// pipeline's.
func HandleMessagePosted(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "message id", func(e struct {
		Message threadMessage `json:"message"`
	}) bool {
		return e.Message.ID != ""
	})
	if err != nil || !e.Message.tells() {
		return err
	}
	var handles []string
	for _, m := range e.Message.Mentions {
		if m.Kind == "user" {
			handles = append(handles, m.Handle)
		}
	}
	return svc.onThreadMentions(ctx, e.Message, handles)
}

// HandleMessageEdited tells only the people an edit newly mentions.
func HandleMessageEdited(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	e, err := readEvent(ev, "message id", func(e struct {
		Message          threadMessage `json:"message"`
		MentionedHandles []string      `json:"mentioned_handles"`
	}) bool {
		return e.Message.ID != ""
	})
	if err != nil || !e.Message.tells() {
		return err
	}
	return svc.onThreadMentions(ctx, e.Message, e.MentionedHandles)
}

// HandleAgentAsked tells the member another member's agent asked that the question waits on their agreement, which
// expires in 15 minutes unseen otherwise.
func HandleAgentAsked(ctx context.Context, svc *NotificationService, ev eventbus.Event) error {
	var e agentAskedEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse chat.message.created: %w", err))
	}
	if e.Message.Via != "ask" || e.Message.Ask == nil || e.Message.Ask.Status != "asked" || e.Message.Ask.TargetID == "" {
		return nil
	}
	n := notice{subjectType: SubjectConversation, subjectID: e.Message.ConversationID, workspaceID: e.WorkspaceID,
		subjectTitle: "Another member's agent asked your Agent a question. Agree in Nexul within 15 minutes, or it expires."}
	return svc.fanOutByUserID(CtxWithEventKey(ctx, ev.ID), evtKey(CtxWithEventKey(ctx, ev.ID)), n, KindAgentAsked, []string{e.Message.Ask.TargetID})
}
