package workspace

import (
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/platform/colors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Project is the organizational grouping inside a workspace; tickets belong to exactly one, ordered by Position.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Prefix is an immutable 2-5 character uppercase tag (a letter, then letters or digits), unique per workspace, rendering a human ticket id (PREFIX-N).
	Prefix   string `json:"prefix"`
	Position int    `json:"position"`
	// WorkspaceID nests this project under a Workspace; immutable once set.
	WorkspaceID string      `json:"workspace_id"`
	Icon        ProjectIcon `json:"icon"`
	// TestsLocation is the project wizard's answer the interview starts from; "" means not answered yet.
	TestsLocation TestsLocation `json:"tests_location"`
	Setup         ProjectSetup  `json:"setup"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	// SeedTicketTypes are the types creating the project seeds; empty seeds DefaultTicketTypes.
	SeedTicketTypes []TicketType `json:"-"`
	// SeedMemories are the memories creating the project seeds, bodies in their stored rich-text form (ADR 0194).
	SeedMemories []SeedMemory `json:"-"`
	// CreatorID is whom creating the project lists in it, with their roles; empty for the server's own create.
	CreatorID string `json:"-"`
}

// ProjectSetup is the project wizard's record of a project (ADR 0143): until Finished, the sidebar offers Continue setup.
type ProjectSetup struct {
	StackID  string                  `json:"stack_id,omitempty" jsonschema:"The exact stack created or adopted by the project wizard; left out for a caller without stacks:read, and never in a project.setup_changed frame."`
	EnvKeys  []string                `json:"env_keys,omitempty" jsonschema:"Detected environment variable names; values remain on the stack. Left out for a caller without stacks:read, and never in a project.setup_changed frame."`
	Finished bool                    `json:"finished" jsonschema:"Whether the project wizard's Finish was pressed; a project made any other way starts finished."`
	Steps    map[SetupStep]SetupMark `json:"steps" jsonschema:"Each wizard step marked done or skipped, by step id; a step not listed was never visited."`
}

// withoutService drops the stack id and environment key names, which only a reader of the project's stacks may see.
func (setup ProjectSetup) withoutService() ProjectSetup {
	setup.StackID = ""
	setup.EnvKeys = nil
	return setup
}

// SetupStep is one rung of the project wizard; Finish is the last, so it is never a step of its own.
type SetupStep string

// SetupSteps are the wizard's steps in order.
var SetupSteps = []SetupStep{"project", "people", "repository", "service", "env", "reach", "branches"}

// SetupMark is what happened at a step.
type SetupMark string

const (
	SetupDone    SetupMark = "done"
	SetupSkipped SetupMark = "skipped"
)

// NewSetup is the record a project starts with: finished, unless the wizard made it, with its Info step done.
func NewSetup(finished bool) ProjectSetup {
	steps := map[SetupStep]SetupMark{}
	if !finished {
		steps["project"] = SetupDone
	}
	return ProjectSetup{Finished: finished, Steps: steps}
}

// TestsLocation says whether a project's tests live in its deployed repository or in a separate tests repository.
type TestsLocation string

const (
	TestsLocationUnset    TestsLocation = ""
	TestsLocationSame     TestsLocation = "same"
	TestsLocationSeparate TestsLocation = "separate"
)

// Valid reports a known answer, unset included so an answer can be withdrawn.
func (l TestsLocation) Valid() bool {
	return l == TestsLocationUnset || l == TestsLocationSame || l == TestsLocationSeparate
}

// RepoRef is a git repository associated with a project (a repository belongs to exactly one project).
type RepoRef struct {
	// ProjectID is filled only by the owner/name lookup, which is the one read that doesn't start from the project.
	ProjectID   string   `json:"-"`
	Owner       string   `json:"owner"`
	Name        string   `json:"name"`
	FullName    string   `json:"full_name"`
	ConnectorID string   `json:"connector_id"`
	Role        RepoRole `json:"role"`
	// GitHubID is the git host's id of the repository, GitHub's or a connected host's, which survives a rename; 0 until it is known.
	GitHubID int64 `json:"-"`
	// HookVersion is this attachment's own part of its webhook's address on a connected host.
	HookVersion string `json:"-"`
}

// RepoRole is what a project's repository is for; a tests repository never builds a stack or deploys.
type RepoRole string

const (
	RepoRoleApp   RepoRole = "app"
	RepoRoleTests RepoRole = "tests"
)

// Valid reports a known role.
func (r RepoRole) Valid() bool {
	return r == RepoRoleApp || r == RepoRoleTests
}

// Category groups tickets inside a project; a ticket belongs to at most one, uncategorized is allowed.
type Category struct {
	ID        string       `json:"id"`
	ProjectID string       `json:"project_id"`
	Name      string       `json:"name"`
	Position  int          `json:"position"`
	Color     colors.Color `json:"color"`
	// StartsOn and EndsOn are YYYY-MM-DD days, both set on a cycle and both empty otherwise (ADR 0275).
	StartsOn  string    `json:"starts_on"`
	EndsOn    string    `json:"ends_on"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CycleDays are a cycle's first and last YYYY-MM-DD days; both empty clears them back to a plain category.
type CycleDays struct {
	StartsOn string
	EndsOn   string
}

// CurrentOn reports a cycle whose days hold day, a YYYY-MM-DD.
func (c Category) CurrentOn(day string) bool {
	return c.StartsOn != "" && c.StartsOn <= day && day <= c.EndsOn
}

// TicketType is referenced by id so renaming a type never rewrites ticket rows.
type TicketType struct {
	ID        string       `json:"id"`
	ProjectID string       `json:"project_id"`
	Name      string       `json:"name"`
	Position  int          `json:"position"`
	Color     colors.Color `json:"color"`
	// BodyTemplate is markdown that pre-fills a new ticket's body; guidance only, never validated or reapplied.
	BodyTemplate string `json:"body_template"`
	// DoneChecklist is the type's definition of done, copied once into each new ticket's body as a task list.
	DoneChecklist []string  `json:"done_checklist"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// TemplateKind names ticket type body templates among the instance templates, keyed by type name (ADR 0103).
const TemplateKind = "ticket_body"

// DefaultTicketTypes are every new project's types in board order, with the code defaults of their body templates.
var DefaultTicketTypes = []TicketType{
	{Name: "task", BodyTemplate: "## What needs doing\n\n\n## Acceptance criteria\n\n\n## How to verify\n\n\n## Out of scope\n\n"},
	{Name: "bug", BodyTemplate: "## Steps to reproduce\n\n\n## Expected result\n\n\n## Actual result\n\n\n## Screenshots\n\n"},
	{Name: "feature", BodyTemplate: "## Why\n\n\n## Acceptance criteria\n\n\n## How to verify\n\n\n## Out of scope\n\n"},
}

// ProjectIcon is purely cosmetic; unset ("") falls back to prefix-only rendering.
type ProjectIcon string

const (
	ProjectIconBox      ProjectIcon = "Box"
	ProjectIconRocket   ProjectIcon = "Rocket"
	ProjectIconServer   ProjectIcon = "Server"
	ProjectIconGlobe    ProjectIcon = "Globe"
	ProjectIconDatabase ProjectIcon = "Database"
	ProjectIconLayers   ProjectIcon = "Layers"
	ProjectIconTerminal ProjectIcon = "Terminal"
	ProjectIconShield   ProjectIcon = "Shield"
	ProjectIconZap      ProjectIcon = "Zap"
	ProjectIconPackage  ProjectIcon = "Package"
	ProjectIconCpu      ProjectIcon = "Cpu"
	ProjectIconCloud    ProjectIcon = "Cloud"
)

var validProjectIcons = map[ProjectIcon]bool{
	ProjectIconBox:      true,
	ProjectIconRocket:   true,
	ProjectIconServer:   true,
	ProjectIconGlobe:    true,
	ProjectIconDatabase: true,
	ProjectIconLayers:   true,
	ProjectIconTerminal: true,
	ProjectIconShield:   true,
	ProjectIconZap:      true,
	ProjectIconPackage:  true,
	ProjectIconCpu:      true,
	ProjectIconCloud:    true,
}

// StatusKind stages are fixed and ordered; only done is terminal, and rules read Kind, not names (ADR 0022).
type StatusKind string

const (
	StatusKindBacklog  StatusKind = "backlog"
	StatusKindProgress StatusKind = "progress"
	StatusKindReview   StatusKind = "review"
	StatusKindTesting  StatusKind = "testing"
	StatusKindDone     StatusKind = "done"
)

// StatusKinds lists the stages in board order.
var StatusKinds = []StatusKind{StatusKindBacklog, StatusKindProgress, StatusKindReview, StatusKindTesting, StatusKindDone}

func statusKindNames() []string {
	names := make([]string, len(StatusKinds))
	for i, k := range StatusKinds {
		names[i] = string(k)
	}
	return names
}

func (k StatusKind) Valid() bool {
	for _, known := range StatusKinds {
		if k == known {
			return true
		}
	}
	return false
}

// StatusIcon is purely cosmetic and decoupled from Kind, which governs domain behavior.
type StatusIcon string

const (
	StatusIconBacklog    StatusIcon = "CircleDashed"
	StatusIconTodo       StatusIcon = "Circle"
	StatusIconInProgress StatusIcon = "CircleDot"
	StatusIconInReview   StatusIcon = "CircleEllipsis"
	StatusIconDone       StatusIcon = "CircleCheckBig"
	StatusIconCancelled  StatusIcon = "CircleX"
)

var validStatusIcons = map[StatusIcon]bool{
	StatusIconBacklog:    true,
	StatusIconTodo:       true,
	StatusIconInProgress: true,
	StatusIconInReview:   true,
	StatusIconDone:       true,
	StatusIconCancelled:  true,
}

// Status keeps a stable identity across renames; Position is the board order.
type Status struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	Name      string     `json:"name"`
	Position  int        `json:"position"`
	Kind      StatusKind `json:"kind"`
	Icon      StatusIcon `json:"icon"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// DeleteImpact lets the UI warn before a destructive delete, since removal is a one-way door.
type DeleteImpact struct {
	Tickets  int `json:"tickets"`
	Repos    int `json:"repos"`
	Services int `json:"services"`
	Docs     int `json:"docs"`
	// RestrictedMembers reads as empty: no member is Restricted since ADR 0148.
	RestrictedMembers []RestrictedMember `json:"restricted_members"`
}

// TicketUsage counts a project's tickets per status, category and ticket type id, and per label; a key with no tickets is absent.
type TicketUsage struct {
	ByStatus   map[string]int `json:"tickets_by_status"`
	ByCategory map[string]int `json:"tickets_by_category"`
	// DoneByCategory counts the tickets at the done stage, a cycle's progress against ByCategory.
	DoneByCategory map[string]int `json:"done_tickets_by_category"`
	ByType         map[string]int `json:"tickets_by_type"`
	ByLabel        map[string]int `json:"tickets_by_label"`
}

// RestrictedMember is a Restricted member holding access to a project, by id and the name People shows.
type RestrictedMember struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

// ProjectAccessEntry is one Restricted member's access to a project, as the actions their levels expand to.
type ProjectAccessEntry struct {
	RestrictedMember
	Actions permissions.Set `json:"actions"`
}

// Kind values are part of the wire contract (ADR 0044) and are additive-only.
type Kind string

const (
	KindTicketAssigned       Kind = "ticket.assigned"
	KindTicketMentioned      Kind = "ticket.mentioned"
	KindTicketStatus         Kind = "ticket.status_changed"
	KindDocCreated           Kind = "doc.created"
	KindDocUpdated           Kind = "doc.updated"
	KindDocMentioned         Kind = "doc.mentioned"
	KindDocQuestionsAsked    Kind = "doc.questions_asked"
	KindDocQuestionsAnswered Kind = "doc.questions_answered"
	KindDocChangeProposed    Kind = "doc.change_proposed"
	KindDocChangeDecided     Kind = "doc.change_decided"
	KindMemoryUpdated        Kind = "memory.updated"
	KindPlayRunFinished      Kind = "play.run_finished"
	KindPlayRunWaiting       Kind = "play.run_waiting"
	KindComputerMove         Kind = "computer.move_requested"
	KindServiceStopped       Kind = "service.container_stopped"
	KindServiceRecovered     Kind = "service.container_recovered"
	KindErrorRateCrossed     Kind = "stack.error_rate_crossed"
	KindScanCompleted        Kind = "stack.scan_completed"
	KindErrorRateRecovered   Kind = "stack.error_rate_recovered"
	KindCheckFailed          Kind = "stack.check_failed"
	KindCheckRecovered       Kind = "stack.check_recovered"
	KindCertificateExpiring  Kind = "stack.check_certificate_expiring"
	KindCheckSwitchedOff     Kind = "stack.check_switched_off"
	// KindDatabaseBackupFailed is told once however many nights follow it, and KindDatabaseRestored however a restore ended.
	KindDatabaseBackupFailed Kind = "stack.database_backup_failed"
	KindDatabaseRestored     Kind = "stack.database_restored"
	// KindOnCallPaged is a page to whoever is on call; it goes again every 5 minutes, lifting the unread row (ADR 0390).
	KindOnCallPaged Kind = "stack.on_call_paged"
	// KindOnCallOver is what a page's notice turns into once the stack is back.
	KindOnCallOver Kind = "stack.on_call_over"
	// KindOnCallAssigned tells someone a role put them on call for a project, and from when.
	KindOnCallAssigned Kind = "stack.on_call_assigned"
	// KindAutomationSkipped tells whoever may change an automation that it went on past an event it could not read.
	KindAutomationSkipped Kind = "automation.event_skipped"
	// KindOnCallHandover is a week one person on call asks another to take, and what came of it.
	KindOnCallHandover Kind = "stack.on_call_handover"
	// KindPipelineGate asks whoever may decide a pipeline's gate; KindPipelineSentBack tells the person whose computer its
	// plays run on that work waits for them to start it again (ADR 0391).
	KindPipelineGate     Kind = "pipeline.gate_waiting"
	KindPipelineSentBack Kind = "pipeline.sent_back"
	KindMeetingInvited   Kind = "meeting.invited"
	KindMeetingCancelled Kind = "meeting.cancelled"
	KindMeetingReminder  Kind = "meeting.reminder"
	KindMeetingBooked    Kind = "meeting.booked"
	KindMeetingMoved     Kind = "meeting.moved"
	KindMeetingRestored  Kind = "meeting.restored"
	KindTicketDueSoon    Kind = "ticket.due_soon"
	KindSweepFinished    Kind = "auto_play.sweep_finished"
	KindTokenRejected    Kind = "secret_manager.token_rejected"
	KindMachineThreshold Kind = "machine.threshold_crossed"
	KindMachineRecovered Kind = "machine.threshold_recovered"
	// KindDestinationOff tells a notification destination's owner it was switched off after its sends kept failing.
	KindDestinationOff Kind = "notification.destination_switched_off"
	KindBackupFailed   Kind = "instance.backup_failed"
	// KindChecksPaused tells the instance Owners the alerts of unreachable uptime checks are held back for ten minutes at
	// most, most hostnames being unreachable while their machines are up (ADR 0360).
	KindChecksPaused Kind = "instance.checks_paused"
	// KindDocsMirrorFailed tells whoever set up a project's docs mirror that its pushes started failing.
	KindDocsMirrorFailed  Kind = "doc.mirror.push_failed"
	KindRestoreChanged    Kind = "instance.restore_changed"
	KindApprovalRequested Kind = "approval.requested"
	KindMemoryProposed    Kind = "memory.proposed"
	KindAutoRunCapCrossed Kind = "auto_play.cap_crossed"
	// KindMailDropped tells a project's managers its mail address dropped mail, once an hour (ADR 0243, ADR 0253).
	KindMailDropped Kind = "mail.dropped"
	// KindShippedDigest is a week's what-shipped notice for one project, filed only for someone who turned it on.
	KindShippedDigest Kind = "shipped.digest"
	// KindSecretsFound tells a project's managers who may see findings that a push added secrets (ADR 0283).
	KindSecretsFound Kind = "secret_scan.found"
	// KindAgentAsked tells a member another member's agent asked their Agent a question that waits on them (ADR 0302).
	KindAgentAsked Kind = "chat.agent_asked"
	// KindAccessReviewDue reminds the instance Owners of the monthly access review, once they turned the reminder on (ADR 0350).
	KindAccessReviewDue Kind = "access_review.due"
)

// LiftsOnRepeat says a repeat while the row is unread lifts it to the top and pushes again; an edit kind stays collapsed,
// since collab commits fire one every few seconds.
func (k Kind) LiftsOnRepeat() bool {
	return k != KindDocUpdated && k != KindMemoryUpdated
}

// SubjectType is what a notification points at, used to build the click-through link in the inbox.
type SubjectType string

const (
	SubjectTicket SubjectType = "ticket"
	SubjectDoc    SubjectType = "doc"
	SubjectMemory SubjectType = "memory"
	// SubjectComputer opens Your settings → Computers; the inbox never reads the computer itself, which is its owner's.
	SubjectComputer SubjectType = "computer"
	// SubjectStack opens the stack's page; its notices go to the people who watch it.
	SubjectStack SubjectType = "stack"
	// SubjectMeeting opens the meeting on the calendar; its notices go only to the people who see it.
	SubjectMeeting SubjectType = "meeting"
	// SubjectInterview opens a project's Interview; its id is the project's.
	SubjectInterview SubjectType = "interview"
	// SubjectSweep opens a schedule auto play's sweep digest; its id is the sweep's.
	SubjectSweep SubjectType = "sweep"
	// SubjectSecretsManager opens where a rejected token is set; its id is "<source>:<name>", the name empty for the server.
	SubjectSecretsManager SubjectType = "secrets_manager"
	// SubjectMachine opens the machine on the Runners page; its notices go to the people who manage it.
	SubjectMachine SubjectType = "machine"
	// SubjectDestination opens Configuration → Notifications, where the destination is.
	SubjectDestination SubjectType = "destination"
	// SubjectBackups opens Settings, Instance, Backups; its id is the backup's name.
	SubjectBackups SubjectType = "backups"
	// SubjectInstance opens Settings, Instance; its id says what about the instance the notice is on.
	SubjectInstance SubjectType = "instance"
	// SubjectApproval opens the calls one of the recipient's tokens asked before; its id is the token's.
	SubjectApproval SubjectType = "approval"
	// SubjectMemoryProposals opens a project's open memory proposals; its id is the project's.
	SubjectMemoryProposals SubjectType = "memory_proposals"
	// SubjectRunCaps opens the Agent page's limits; its id is the workspace's.
	SubjectRunCaps SubjectType = "run_caps"
	// SubjectMailAddress opens the project's settings, where its Mail card counts dropped mail; its id is the project's.
	SubjectMailAddress SubjectType = "mail_address"
	// SubjectShipped opens a week's what-shipped digest; its id is the project's, and the week ends at its created_at.
	SubjectShipped SubjectType = "shipped"
	// SubjectSecretFindings opens the project's repositories, where each lists its findings; its id is the project's.
	SubjectSecretFindings SubjectType = "secret_findings"
	// SubjectDocsMirror opens the project's settings, where its Docs in git card shows the error; its id is the project's.
	SubjectDocsMirror SubjectType = "docs_mirror"
	// SubjectConversation opens a chat conversation; its id is the conversation's.
	SubjectConversation SubjectType = "conversation"
	// SubjectAccessReview opens Settings, Team, Review; its id is always access_review.
	SubjectAccessReview SubjectType = "access_review"
	// SubjectOnCall opens the project's services settings, where its On call card is; its id is the project's.
	SubjectOnCall SubjectType = "on_call"
	// SubjectAutomation opens the automation, whose runs say what it skipped.
	SubjectAutomation SubjectType = "automation"
	// SubjectOnCallWeek opens the same card; its id is "<project>:<the Monday the week starts on>", so news of one week
	// replaces what was unread about that week and never what was about another.
	SubjectOnCallWeek SubjectType = "on_call_week"
)

// Notification's SubjectTitle is denormalized so the frontend renders the list without extra fetches.
type Notification struct {
	ID           string      `json:"id"`
	UserID       string      `json:"user_id"`
	WorkspaceID  string      `json:"workspace_id"`
	Kind         Kind        `json:"kind"`
	SubjectType  SubjectType `json:"subject_type"`
	SubjectID    string      `json:"subject_id"`
	SubjectTitle string      `json:"subject_title"`
	Read         bool        `json:"read"`
	ReadAt       *time.Time  `json:"read_at,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
	// The Folder fields name a doc subject's folder as it is now, read at list time because a doc can move (ADR 0096).
	FolderID        string `json:"folder_id,omitempty"`
	FolderName      string `json:"folder_name,omitempty"`
	FolderIsDefault bool   `json:"folder_is_default,omitempty"`
	// ProjectID is the subject's project as it is now, read at list time so a hidden project's notices drop out.
	ProjectID string `json:"-"`
}

// InboxFilter picks what an inbox page shows: one workspace's notifications (every workspace when WorkspaceID is
// empty), and only the unread ones with UnreadOnly.
type InboxFilter struct {
	WorkspaceID string
	UnreadOnly  bool
}

// InboxScope is what access lets an inbox show: notices from the workspaces its owner still belongs to, and of those
// about a project, only the projects they may open. A notice with no workspace or no project passes that part.
type InboxScope struct {
	WorkspaceIDs []string
	ProjectIDs   []string
}

// shows is the scope's rule for one notice, as the inbox page applies it in SQL; a nil scope shows everything.
func (scope *InboxScope) shows(workspaceID, projectID string) bool {
	if scope == nil {
		return true
	}
	return (workspaceID == "" || slices.Contains(scope.WorkspaceIDs, workspaceID)) && (projectID == "" || slices.Contains(scope.ProjectIDs, projectID))
}

// UnreadGroup is how many unread notices one inbox holds about one project ("" for a subject with none).
type UnreadGroup struct {
	WorkspaceID string
	ProjectID   string
	Unread      int
}

// SeedMemory is one memory a new project starts with, copied once from the instance's default memories (ADR 0194).
type SeedMemory struct {
	Title          string
	WhenToUse      string
	Body           string
	AlwaysIncluded bool
	Footer         bool
}
