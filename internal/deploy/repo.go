package deploy

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// StartedOn is a machine, by the name it had then, on which a deploy started containers, the last of them at Last.
type StartedOn struct {
	Machine string
	Last    time.Time
}

type Repo interface {
	// Create persists a deploy and its events in one transaction, so deploy.requested is never lost on a crash. A waiting push
	// of the same commit goes with it.
	Create(ctx context.Context, d *Deploy, evts ...eventbus.OutboxEvent) error
	GetByID(ctx context.Context, id string) (*Deploy, error)
	List(ctx context.Context) ([]*Deploy, error)
	ListByService(ctx context.Context, service string) ([]*Deploy, error)
	ListByStackID(ctx context.Context, stackID string) ([]*Deploy, error)
	// ListRecentByStackID returns the stack's newest limit deploys, newest first.
	ListRecentByStackID(ctx context.Context, stackID string, limit int) ([]*Deploy, error)
	// LatestByStackIDs is each stack's newest deploy by its stack's id, in one read; a stack never deployed is left out.
	LatestByStackIDs(ctx context.Context, stackIDs []string) (map[string]*Deploy, error)
	ListByStatus(ctx context.Context, status Status) ([]*Deploy, error)
	// Page reads one window of the deploys f and scope keep, newest first, and how many they keep in all.
	Page(ctx context.Context, f DeployFilter, scope DeployScope, w paging.Window) ([]*Deploy, int, error)
	HasActive(ctx context.Context, stackID string) (bool, error)
	LastHealthy(ctx context.Context, stackID string) (*Deploy, error)
	// StartedOn lists the machines on which a deploy of the stack started containers.
	StartedOn(ctx context.Context, stackID string) ([]StartedOn, error)
	// HasStarted reports whether a deploy of the stack, or of a branch copy of it, started containers or may be about to.
	HasStarted(ctx context.Context, stackID string) (bool, error)
	// RollbackTarget is the healthy deploy to go back to: the newest, or the one before it while that version is up.
	RollbackTarget(ctx context.Context, stackID string) (*Deploy, error)
	// HealthyBeforeVersion is what a rollback goes back to while version, an image or a commit, is up: the newest healthy deploy
	// from before it was first deployed, or the newest of all when it never was.
	HealthyBeforeVersion(ctx context.Context, stackID, version string) (*Deploy, error)
	// HealthyAt returns the stack's newest deploy that had gone healthy by at; its UpdatedAt is when it did.
	HealthyAt(ctx context.Context, stackID string, at time.Time) (*Deploy, error)
	// UpdateStatus sets the status and writes evts in the same transaction.
	UpdateStatus(ctx context.Context, id string, status Status, evts ...eventbus.OutboxEvent) error
	// SetAddress records the container's address on its docker network, reported by the runner at start.
	SetAddress(ctx context.Context, id, address string) error
	SetCommit(ctx context.Context, id, commit string) error
	// SetOldServes notes that a deploy never took the version before it down, which RollbackTarget then reads as running.
	SetOldServes(ctx context.Context, id string) error
	SetBuiltWith(ctx context.Context, id, builtWith string) error
	// AppendLogLines stores the lines in order under one deploy and writes evts in the same transaction;
	// Seq is assigned by the store.
	AppendLogLines(ctx context.Context, id string, lines []LogLine, evts ...eventbus.OutboxEvent) error
	// ListLogLines returns a deploy's lines after seq after (0 for all of them), ordered by ts then seq; none yields an empty slice.
	ListLogLines(ctx context.Context, id string, after int64) ([]LogLine, error)
	// ListLogTail returns a deploy's newest limit lines, oldest first, and how many lines the log holds in all.
	ListLogTail(ctx context.Context, id string, limit int) ([]LogLine, int, error)
	// CancelRequested enqueues a cancel_requested row; no local row, so this just makes the enqueue transactional.
	CancelRequested(ctx context.Context, evt eventbus.OutboxEvent) error
	// Orphaned lists the active deploys a restart left with nothing to finish them: their request was already handed out
	// of the outbox, or someone cancelled them.
	Orphaned(ctx context.Context) ([]*Deploy, error)
	// DropEndedRequests marks published the request and cancel rows still waiting for a deploy that has ended.
	DropEndedRequests(ctx context.Context) error
	// KeepPush keeps the newest push of a stack that has to wait, in place of an older one; WaitingPush reads it, ErrNotFound
	// when none waits.
	KeepPush(ctx context.Context, p WaitingPush, evts ...eventbus.OutboxEvent) error
	WaitingPush(ctx context.Context, stackID string) (*WaitingPush, error)
	StacksWithWaitingPush(ctx context.Context) ([]string, error)
	DropPush(ctx context.Context, stackID string, evts ...eventbus.OutboxEvent) error
}

// StackRepo is the persistence contract for stacks; mutations write events atomically.
type StackRepo interface {
	Create(ctx context.Context, s *Stack, evts ...eventbus.OutboxEvent) error
	// CreateWith is Create with the stack's containers in the same transaction.
	CreateWith(ctx context.Context, s *Stack, containers []Container, evts ...eventbus.OutboxEvent) error
	GetByID(ctx context.Context, id string) (*Stack, error)
	// ListByIDs reads many stacks in one statement, leaving out the ones that are gone.
	ListByIDs(ctx context.Context, ids []string) ([]*Stack, error)
	// GetBySlugAndMachine looks up a stack by its unique (machine, slug) pair.
	GetBySlugAndMachine(ctx context.Context, slug, machine string) (*Stack, error)
	// ListByName lists every stack with this name, oldest first: only a slug on a machine is unique.
	ListByName(ctx context.Context, name string) ([]*Stack, error)
	// ListByProject lists a project's stacks; an empty projectID lists every project's.
	ListByProject(ctx context.Context, projectID string) ([]*Stack, error)
	// ListReached lists the base stacks of projectID, else of workspaceID, else every one, that scope keeps.
	ListReached(ctx context.Context, projectID, workspaceID string, scope DeployScope) ([]*Stack, error)
	// Page reads one window of the base stacks f and scope keep, by name, and how many they keep in all.
	Page(ctx context.Context, f StackFilter, scope DeployScope, w paging.Window) ([]*Stack, int, error)
	// ListByBuildRepo returns every base stack of a live workspace whose build source references this repository, for the push consumer.
	ListByBuildRepo(ctx context.Context, owner, name string) ([]*Stack, error)
	// ListByDerivedFrom returns a base stack's branch deployments, oldest first.
	ListByDerivedFrom(ctx context.Context, baseStackID string) ([]*Stack, error)
	// ListWithErrorRate lists the stacks whose error-rate rule is switched on.
	ListWithErrorRate(ctx context.Context) ([]*Stack, error)
	Update(ctx context.Context, s *Stack, evts ...eventbus.OutboxEvent) error
	// SetSecretsChanged replaces the stack's changed-secret notice (none clears it) and writes evts in the same transaction.
	SetSecretsChanged(ctx context.Context, id string, names []string, evts ...eventbus.OutboxEvent) error
	// CrashNoticesLost writes evt only while the stored stack still names stack's notice channel and bot.
	CrashNoticesLost(ctx context.Context, stack *Stack, evt eventbus.OutboxEvent) error
	// SetRequireLogin opens or closes branch copies, and answers which it changed; Update leaves the field alone.
	SetRequireLogin(ctx context.Context, ids []string, on bool) (changed []string, err error)
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
}

// ServiceRepo is the persistence contract for observed containers.
type ServiceRepo interface {
	Create(ctx context.Context, svc *Container) error
	// Upsert replaces the row matching (stack_id, name), or inserts one if none exists; used by observation reports.
	Upsert(ctx context.Context, svc *Container) error
	// SetStopped notes when someone stopped the container by hand, or with a zero time that it runs again, and writes evts in
	// the same transaction. An Upsert clears it.
	SetStopped(ctx context.Context, id string, at time.Time, evts ...eventbus.OutboxEvent) error
	ListByStack(ctx context.Context, stackID string) ([]*Container, error)
	// ListByStacks reads the containers of every stack in stackIDs in one statement.
	ListByStacks(ctx context.Context, stackIDs []string) ([]*Container, error)
	Get(ctx context.Context, id string) (*Container, error)
	// Rename gives a container row another name and keeps its id, which its hostnames point at.
	Rename(ctx context.Context, id, name string) error
	// Delete removes one container row; a missing one is not an error.
	Delete(ctx context.Context, id string) error
	DeleteByStack(ctx context.Context, stackID string) error
}

// CrashTicketRepo links a stack's subject (a crashed service's name) to the ticket opened for it.
type CrashTicketRepo interface {
	// Get returns the subject's ticket id, ErrNotFound when none was opened.
	Get(ctx context.Context, stackID, subject string) (string, error)
	// Set links the ticket, replacing the subject's earlier one.
	Set(ctx context.Context, stackID, subject, ticketID string) error
}

// OutageRepo is the persistence contract for service outages; opening and closing write their events atomically.
type OutageRepo interface {
	// Open inserts an outage and writes evts in the same transaction; a service has at most one open outage.
	Open(ctx context.Context, o *Outage, evts ...eventbus.OutboxEvent) error
	// Update records another crash on an open outage.
	Update(ctx context.Context, o *Outage) error
	// Close ends an open outage and writes evts in the same transaction.
	Close(ctx context.Context, id string, endedAt time.Time, evts ...eventbus.OutboxEvent) error
	// GetOpen returns a service's open outage, ErrNotFound when it has none.
	GetOpen(ctx context.Context, stackID, service string) (*Outage, error)
	ListOpenByStack(ctx context.Context, stackID string) ([]*Outage, error)
	// LatestEnd is when the service's newest closed outage ended, the zero time when it has had none.
	LatestEnd(ctx context.Context, stackID, service string) (time.Time, error)
}
