package memories

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// SavedEvents builds a save's events from the memory as the write stored it; nil enqueues none.
type SavedEvents func(saved *Memory) []eventbus.OutboxEvent

// Repo is the consumer-side persistence contract for memories; mutations carry events for the outbox write.
// Create and Update each append a memory_versions row in the same transaction, tagged with authorVia, unless the
// save leaves the newest version's content as it was; they then prune the memory to its KeptVersions (ticket 17).
type Repo interface {
	TemplateRepo
	AnswerRepo
	SourceRepo
	DraftRepo
	ProposalRepo
	Create(ctx context.Context, m *Memory, authorVia string, evts ...eventbus.OutboxEvent) error
	GetByID(ctx context.Context, id string) (*Memory, error)
	// GetByProjectKind returns a project's memory of a special kind, or ErrNotFound.
	GetByProjectKind(ctx context.Context, projectID, kind string) (*Memory, error)
	ListByWorkspace(ctx context.Context, workspaceID string) ([]*Memory, error)
	// ListTitles is ListByWorkspace with no more of each memory than its project, titles and times, for a search by name.
	ListTitles(ctx context.Context, workspaceID string) ([]*Memory, error)
	ListByProject(ctx context.Context, projectID string) ([]*Memory, error)
	// PageByProject reads one window of a project's memories, oldest first, and how many it has. Their bodies, the
	// published ones too, stay unread and empty.
	PageByProject(ctx context.Context, projectID string, w paging.Window) ([]*Memory, int, error)
	// Update refuses with ErrConflict, inside its write, when expectedVersion is set and the stored version differs. It
	// writes m onto the stored row (Memory.Onto), numbers it, and builds the events from what it stored.
	Update(ctx context.Context, m *Memory, authorVia string, expectedVersion int, events SavedEvents) error
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// ReviewRequired says whether the project's memory changes wait for a person to publish them.
	ReviewRequired(ctx context.Context, projectID string) (bool, error)
	SetReviewRequired(ctx context.Context, projectID string, on bool, by string, at time.Time, evts ...eventbus.OutboxEvent) error
	// Publish copies the working copy into the published one, refusing with ErrConflict inside its write once the
	// memory has moved past expectedVersion.
	Publish(ctx context.Context, id string, expectedVersion int, by string, at time.Time, evts ...eventbus.OutboxEvent) (*Memory, error)
	// ListVersionSummaries returns a memory's kept versions without their bodies, newest first.
	ListVersionSummaries(ctx context.Context, memoryID string) ([]VersionSummary, error)
	// GetVersion returns one historical version of a memory.
	GetVersion(ctx context.Context, memoryID string, version int) (*MemoryVersion, error)
}

// TemplateRepo stores each workspace's Interview template; ErrNotFound means the workspace never saved one.
type TemplateRepo interface {
	GetInterviewTemplate(ctx context.Context, workspaceID string) (*InterviewTemplate, error)
	SaveInterviewTemplate(ctx context.Context, t *InterviewTemplate, evts ...eventbus.OutboxEvent) error
	// DeleteInterviewTemplate drops the workspace's own template so it follows the instance's again.
	DeleteInterviewTemplate(ctx context.Context, workspaceID string, evts ...eventbus.OutboxEvent) error
}

// AnswerRepo stores a project's interview answers, one row per project, round, and question.
type AnswerRepo interface {
	ListAnswers(ctx context.Context, projectID string) ([]*InterviewAnswer, error)
	// UpsertAnswer saves a round-0 answer, replacing the stored one, and returns the row as stored.
	UpsertAnswer(ctx context.Context, a *InterviewAnswer, evts ...eventbus.OutboxEvent) (*InterviewAnswer, error)
	// UpdateAnswer replaces the answer of a question already stored, keeping its options and why; ErrNotFound if none.
	UpdateAnswer(ctx context.Context, a *InterviewAnswer, evts ...eventbus.OutboxEvent) (*InterviewAnswer, error)
	// DeleteAnswer removes a stored answer; ErrNotFound if none.
	DeleteAnswer(ctx context.Context, projectID string, round int, question string, evts ...eventbus.OutboxEvent) error
	// LastRound is the highest round stored for the project, 0 when it has none.
	LastRound(ctx context.Context, projectID string) (int, error)
	// InsertRound writes a follow-up round's questions and answers in one transaction.
	InsertRound(ctx context.Context, answers []*InterviewAnswer, evts ...eventbus.OutboxEvent) error
}

// SourceRepo stores a project's interview sources as given; refs are resolved by the use-case.
type SourceRepo interface {
	ListSources(ctx context.Context, projectID string) ([]*InterviewSource, error)
	GetSource(ctx context.Context, id string) (*InterviewSource, error)
	CountSources(ctx context.Context, projectID string) (int, error)
	// InsertSource returns ErrConflict when the project already points at that kind and ref.
	InsertSource(ctx context.Context, src *InterviewSource, evts ...eventbus.OutboxEvent) error
	// UpdateSource stores the stance, label, and body; ErrNotFound if the source is gone.
	UpdateSource(ctx context.Context, src *InterviewSource, evts ...eventbus.OutboxEvent) error
	// DeleteSource returns ErrNotFound if there is no such source.
	DeleteSource(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
}

// DraftRepo stores a project's interview drafts, one per question.
type DraftRepo interface {
	ListDrafts(ctx context.Context, projectID string) ([]*InterviewDraft, error)
	GetDraft(ctx context.Context, id string) (*InterviewDraft, error)
	// SaveDrafts upserts each draft by project and question in one transaction.
	SaveDrafts(ctx context.Context, drafts []*InterviewDraft, evts ...eventbus.OutboxEvent) error
	// DeleteDraft returns ErrNotFound if there is no such draft.
	DeleteDraft(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
}
