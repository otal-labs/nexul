package workspace

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Gate is the permission check project, board-setting, and ticket-move use-cases ask (the access domain, ADR 0042).
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	// CallerProjectsIn lists the projects of workspaceID RequireProject lets the caller act in with action, in one
	// batch; all is true for any project.
	CallerProjectsIn(ctx context.Context, workspaceID string, action permissions.Action) (projectIDs []string, all bool, err error)
}

// TicketProjects names the project a ticket sits in, so moving it is checked there too (ADR 0017).
type TicketProjects interface {
	ProjectOfTicket(ctx context.Context, ticketID string) (string, error)
}

// Tell makes the events that go out with new notices, given the ones that are news: a person told already is not among them.
type Tell func(news []*Notification) []eventbus.OutboxEvent

// ThreadSubject is the ticket or doc a conversation is the thread of; empty for every other conversation.
type ThreadSubject struct {
	Type                 SubjectType
	ID, Title, ProjectID string
}

// ThreadSubjects names what a conversation is about, adapted at the composition root onto chat, tickets and docs (ADR 0017).
type ThreadSubjects interface {
	ThreadSubject(ctx context.Context, conversationID string) (ThreadSubject, error)
}

// WorkspaceGate lets workspace check existence without importing tenancy (ADR 0017).
type WorkspaceGate interface {
	WorkspaceExists(ctx context.Context, id string) (bool, error)
}

// ChangeOf changes a row as it is stored and returns its events. It is called inside the write, so a save never puts back
// what someone else changed since the caller read it.
type ChangeOf[T any] func(*T) ([]eventbus.OutboxEvent, error)

// Repo is the consumer-side persistence contract for workspace's projects.
type Repo interface {
	Create(ctx context.Context, p *Project, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*Project, error)
	List(ctx context.Context, workspaceID string) ([]*Project, error)
	ListByPrefix(ctx context.Context, prefix string) ([]*Project, error)
	Update(ctx context.Context, id string, change ChangeOf[Project]) (*Project, error)
	// SaveSetup merges setup under the write transaction, so concurrent step marks cannot overwrite each other.
	SaveSetup(ctx context.Context, id string, apply func(*Project) []eventbus.OutboxEvent) (*Project, error)
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	Reorder(ctx context.Context, ids []string, evts ...eventbus.OutboxEvent) error
	CountTickets(ctx context.Context, projectID string) (int, error)
	CountRepos(ctx context.Context, projectID string) (int, error)
	CountServices(ctx context.Context, projectID string) (int, error)
	CountDocs(ctx context.Context, projectID string) (int, error)
	CountTicketUsage(ctx context.Context, projectID string) (TicketUsage, error)
	ProjectForStack(ctx context.Context, stackID string) (string, error)
	AddRepo(ctx context.Context, projectID string, r RepoRef, events ...eventbus.OutboxEvent) error
	RemoveRepo(ctx context.Context, owner, name string, events ...eventbus.OutboxEvent) error
	ListRepos(ctx context.Context, projectID string) ([]RepoRef, error)
	// GetRepoByFullName looks up a RepoRef by owner/name regardless of project.
	GetRepoByFullName(ctx context.Context, owner, name string) (RepoRef, error)
	GetRepoByGitHubID(ctx context.Context, id int64) (RepoRef, error)
	// GetRepoOnHost is GetRepoByGitHubID for a connected host (ADR 0525), whose attachments always hold their id.
	GetRepoOnHost(ctx context.Context, host string, id int64) (RepoRef, error)
	FillRepoGitHubID(ctx context.Context, owner, name string, id int64) error
	// RenameRepo rewrites every stored mention of a repository's owner/name, the attachment's own included.
	RenameRepo(ctx context.Context, oldOwner, oldName, newOwner, newName string) error
	MoveTicket(ctx context.Context, ticketID, projectID string, evts ...eventbus.OutboxEvent) error
}

// NotificationRepo is the consumer-side persistence contract for the workspace notifications capability.
type NotificationRepo interface {
	CreateMany(ctx context.Context, ns []*Notification, tell ...Tell) error
	// Page reads one window of userID's inbox newest first and how many it holds; a nil reach leaves nothing out for
	// access. Page, UnreadByWorkspace, and MarkAllRead span every workspace when the workspace id is empty.
	Page(ctx context.Context, userID string, f InboxFilter, reach *permissions.InboxReach, w paging.Window) ([]*Notification, int, error)
	// UnreadByWorkspace is how many unread notices the inbox shows from each workspace that has any.
	UnreadByWorkspace(ctx context.Context, userID, workspaceID string, reach *permissions.InboxReach) (map[string]int, error)
	MarkRead(ctx context.Context, userID, id string, at time.Time) error
	// MarkUnread puts one of the user's notifications back to unread; an unknown id is apperrs.ErrNotFound.
	MarkUnread(ctx context.Context, userID, id string) error
	MarkAllRead(ctx context.Context, userID, workspaceID string, reach *permissions.InboxReach, at time.Time) error
	// Reword retitles userID's newest notice of kind on the subject, and writes evts, only while its title is still from.
	Reword(ctx context.Context, userID string, kind Kind, subjectType SubjectType, subjectID, from, to string, evts ...eventbus.OutboxEvent) error
	// PeopleNotifiedSince is whose notices of kind on the subject came since, a person once for each.
	PeopleNotifiedSince(ctx context.Context, kind Kind, subjectType SubjectType, subjectID string, since time.Time) ([]string, error)
	// CloseNotice turns userID's newest notice of from on n's subject into n, unread, and writes evts; one already of n's kind
	// changes nothing.
	CloseNotice(ctx context.Context, n *Notification, from Kind, evts ...eventbus.OutboxEvent) error
	// Withdraw deletes everyone's notices whose id starts with prefix, those starting with keep left out, and writes tell's
	// events when there were any.
	Withdraw(ctx context.Context, prefix, keep string, tell Tell) error
	// DeleteExpired returns how many read notifications and how many old ones it deleted.
	DeleteExpired(ctx context.Context, readBefore, createdBefore time.Time) (read, old int64, err error)
}

// ProjectReader resolves a notification subject's project to the workspace the notification belongs to.
type ProjectReader interface {
	Get(ctx context.Context, id string) (*Project, error)
}

// CategoryRepo mutations carry events to write to the transactional outbox in the same transaction.
// Create and Update refuse with ErrConflict a cycle overlapping another of its project's, inside the write.
type CategoryRepo interface {
	Create(ctx context.Context, c *Category, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*Category, error)
	ListByProject(ctx context.Context, projectID string) ([]*Category, error)
	List(ctx context.Context) ([]*Category, error)
	Update(ctx context.Context, id string, change ChangeOf[Category]) (*Category, error)
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	Reorder(ctx context.Context, projectID string, ids []string, evts ...eventbus.OutboxEvent) error
	// SetTicketCategory never changes ticket identity; an empty categoryID uncategorizes. moved builds the events from the
	// place the write gave the ticket, and is not called when it was there already.
	SetTicketCategory(ctx context.Context, ticketID, categoryID string, moved ...func(TicketPlace) eventbus.OutboxEvent) error
}

// TicketTypeRepo is project-scoped; there's no unscoped "all types" concept.
type TicketTypeRepo interface {
	Create(ctx context.Context, t *TicketType, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*TicketType, error)
	ListByProject(ctx context.Context, projectID string) ([]*TicketType, error)
	Update(ctx context.Context, id string, change ChangeOf[TicketType]) (*TicketType, error)
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	Reorder(ctx context.Context, projectID string, ids []string, evts ...eventbus.OutboxEvent) error
	CountTickets(ctx context.Context, typeID string) (int, error)
}

// StatusRepo is project-scoped; there's no unscoped "all statuses" concept.
type StatusRepo interface {
	Create(ctx context.Context, s *Status, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*Status, error)
	ListByProject(ctx context.Context, projectID string) ([]*Status, error)
	Update(ctx context.Context, s *Status, evts ...eventbus.OutboxEvent) error
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	Reorder(ctx context.Context, projectID string, ids []string, evts ...eventbus.OutboxEvent) error
	CountTickets(ctx context.Context, statusID string) (int, error)
}

// UserStore resolves notification recipients via auth's UsersRepo, adapted at the composition root (ADR 0017).
type UserStore interface {
	GetUserByLogin(ctx context.Context, login string) (*User, error)
	// LoginForUserID reverses GetUserByLogin, for fan-out paths (memories) that already hold a user id.
	LoginForUserID(ctx context.Context, userID string) (string, error)
	// NameForUserID is what the person is called: their display name, else their account's name, else their login.
	NameForUserID(ctx context.Context, userID string) (string, error)
	// Timezones is each person's IANA timezone by user id; one whose app never named theirs is absent.
	Timezones(ctx context.Context, userIDs []string) (map[string]string, error)
}

// WorkspaceMemberStore resolves a workspace's member user ids, adapted at the composition root (ADR 0017)
// onto tenancy's membership store; a memory notice fans out to its workspace's members, unlike docs' every-registered-user one.
type WorkspaceMemberStore interface {
	ListMemberUserIDs(ctx context.Context, workspaceID string) ([]string, error)
}

// StackUnwatchers names the people who turned a stack's notices off, adapted at the composition root (ADR 0017); everyone
// else who reads the stack watches it.
type StackUnwatchers interface {
	ListUnwatcherIDs(ctx context.Context, stackID string) ([]string, error)
}

// TokenAudience names who hears a rejected secrets manager token, a machine's disk alert and a project's dropped mail, adapted at the composition root onto the access
// rules (ADR 0017).
type TokenAudience interface {
	// MachineManagers is who holds Manage on the machine called name.
	MachineManagers(ctx context.Context, name string) ([]string, error)
	// MachineManagersByID is who holds Manage on the machine machineID, the audience of its disk alert.
	MachineManagersByID(ctx context.Context, machineID string) ([]string, error)
	// InstanceOwners is who holds the Owner role of the default workspace.
	InstanceOwners(ctx context.Context) ([]string, error)
	// ProjectManagers is who holds projects:write on the project, the audience of its dropped-mail notice.
	ProjectManagers(ctx context.Context, projectID string) ([]string, error)
}

// DocWatchers resolves a doc's watchers, adapted at the composition root onto the docs domain (ADR 0017).
type DocWatchers interface {
	ListDocWatcherIDs(ctx context.Context, docID string) ([]string, error)
}

// PermissionChecker adapts access (ADR 0017), so a notice only reaches someone who may open its subject.
type PermissionChecker interface {
	// CanInProject reports whether userID holds action inside projectID; the empty action asks whether they may open it.
	CanInProject(ctx context.Context, userID, projectID string, action permissions.Action) bool
	HasPermission(ctx context.Context, userID, workspaceID string, action permissions.Action) bool
	CanReadDoc(ctx context.Context, userID, docID string) bool
	// CanReadStack reports whether userID holds stacks:read on a stack, through the rules of its base for a branch deployment.
	CanReadStack(ctx context.Context, userID, stackID string) bool
	// CanChangeStack is CanReadStack for stacks:write.
	CanChangeStack(ctx context.Context, userID, stackID string) bool
	// ProjectsAnywhere lists the workspaces userID belongs to and, across them, the projects they hold action in.
	ProjectsAnywhere(ctx context.Context, userID string, action permissions.Action) (workspaceIDs, projectIDs []string, err error)
	// InboxReach is what userID's inbox may show.
	InboxReach(ctx context.Context, userID string) (permissions.InboxReach, error)
}

// User is the minimal user projection the generation rules resolve against.
type User struct {
	ID    string
	Login string
}

// DestinationRepo is the persistence contract for notification destinations and their send queue (ADR 0227).
type DestinationRepo interface {
	DestinationStore
	DeliveryQueue
}

// DestinationStore keeps the destinations; each write commits its events in the same transaction.
type DestinationStore interface {
	CreateDestination(ctx context.Context, d *Destination, evts ...eventbus.OutboxEvent) error
	// UpdateDestination applies change to the destination as it is stored then, and returns it; left switched off, its
	// queued sends are skipped. ErrNotFound when it is gone.
	UpdateDestination(ctx context.Context, id string, change func(*Destination), evts ...eventbus.OutboxEvent) (*Destination, error)
	// DeleteDestination removes it with its queue; ErrNotFound when it is gone.
	DeleteDestination(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// GetDestination reads one as it works: its owner's account closed, it is off.
	GetDestination(ctx context.Context, id string) (*Destination, error)
	// DestinationsOf is the destinations switched on that ownerID set up, in the workspaces in use.
	DestinationsOf(ctx context.Context, ownerID string) ([]OwnedDestination, error)
	// ListDestinations is a workspace's destinations in the order they were added, each with its last send.
	ListDestinations(ctx context.Context, workspaceID string) ([]*Destination, error)
	// DestinationsFor is the enabled destinations of a workspace subscribed to event in projectID, or in every project.
	DestinationsFor(ctx context.Context, workspaceID, projectID string, event AlertEvent) ([]*Destination, error)
}

// DeliveryQueue holds one row per destination and event: what the relay sends, and the receipt of what went.
type DeliveryQueue interface {
	// Enqueue inserts the rows, with evts in one transaction; a (destination, event key) already queued or sent keeps its row.
	Enqueue(ctx context.Context, ds []*Delivery, evts ...eventbus.OutboxEvent) error
	// DueDeliveries is each enabled destination's oldest pending send that is due by now, at most limit of them.
	DueDeliveries(ctx context.Context, now time.Time, limit int) ([]*Delivery, error)
	// NextAttempt is when the earliest send DueDeliveries would read comes due, false when none waits.
	NextAttempt(ctx context.Context) (time.Time, bool, error)
	// RecordAttempt saves d's outcome and the destination's sends given up in a row; switchOff turns the destination
	// off and skips its queue, all with evts in one transaction. A row no longer pending is left as it is.
	RecordAttempt(ctx context.Context, d *Delivery, failures int, switchOff bool, evts ...eventbus.OutboxEvent) error
	// Deliveries is the destination's newest DeliveryLogSize sends, newest first.
	Deliveries(ctx context.Context, destinationID string) ([]*Delivery, error)
	// DeleteFinishedBefore drops sent, failed and skipped rows created before cutoff.
	DeleteFinishedBefore(ctx context.Context, cutoff time.Time) (int64, error)
}

// StackPlaces names a stack and where it lives, for a failed deploy's message, adapted at the composition root
// (ADR 0017); an empty workspace means a stack outside every project.
type StackPlaces interface {
	StackPlace(ctx context.Context, stackID string) (name, projectID, workspaceID string, err error)
}

// WorkspaceLinks is the address of a workspace's pages, such as https://nexul.example.com/acme, empty while the
// instance has no address of its own.
type WorkspaceLinks interface {
	WorkspaceURL(ctx context.Context, workspaceID string) (string, error)
}
