package docs

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

type SearchResult struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Rank  float64 `json:"rank"`
}

// FolderRepo persists a project's doc folders; mutations carry events for the outbox write.
type FolderRepo interface {
	// ListFolders returns a project's folders, the default first, then the rest in creation order.
	ListFolders(ctx context.Context, projectID string) ([]*Folder, error)
	GetFolder(ctx context.Context, id string) (*Folder, error)
	DefaultFolder(ctx context.Context, projectID string) (*Folder, error)
	// FolderSubtree returns the folder's id and the ids of every folder inside it, at any depth.
	FolderSubtree(ctx context.Context, id string) ([]string, error)
	// CreateFolder returns ErrConflict when the parent already holds a folder of that name, ignoring case.
	CreateFolder(ctx context.Context, f *Folder, evts ...eventbus.OutboxEvent) error
	// UpdateFolder writes the folder's name and parent: ErrConflict for a sibling's name, ErrInvalid for a parent
	// inside the folder itself.
	UpdateFolder(ctx context.Context, f *Folder, evts ...eventbus.OutboxEvent) error
	// DeleteFolder deletes the folder and every folder inside it, with their rules, and moves their docs into
	// toFolderID, in one transaction.
	DeleteFolder(ctx context.Context, id, toFolderID string, evts ...eventbus.OutboxEvent) error
	SetDocFolder(ctx context.Context, docID, folderID string, evts ...eventbus.OutboxEvent) error
}

// WatcherRepo persists who watches a doc; a stopped watcher's row is kept so their own edits don't re-add them.
type WatcherRepo interface {
	// ListWatchers returns the people currently watching the doc, earliest first.
	ListWatchers(ctx context.Context, docID string) ([]*Watcher, error)
	SetWatching(ctx context.Context, docID, userID string, watching bool, at time.Time, evts ...eventbus.OutboxEvent) error
}

// ClarificationRepo persists a doc's clarification rounds and their questions; deleting the doc deletes them.
type ClarificationRepo interface {
	// ListClarificationRounds returns the doc's rounds oldest first, without their questions.
	ListClarificationRounds(ctx context.Context, docID string) ([]*ClarificationRound, error)
	// ListClarificationQuestions returns every question of the doc by round, then position.
	ListClarificationQuestions(ctx context.Context, docID string) ([]*ClarificationQuestion, error)
	// ClosedClarifications returns which docs in ids have their newest round closed.
	ClosedClarifications(ctx context.Context, ids []string) (map[string]bool, error)
	GetClarificationQuestion(ctx context.Context, id string) (*ClarificationQuestion, error)
	// CreateClarificationRound returns ErrConflict when the doc already has a round of that number.
	CreateClarificationRound(ctx context.Context, r *ClarificationRound, evts ...eventbus.OutboxEvent) error
	// SaveClarification makes the given changes to rounds and inserts the new questions in one transaction.
	SaveClarification(ctx context.Context, changes []RoundChange, questions []*ClarificationQuestion, evts ...eventbus.OutboxEvent) error
	DeleteClarificationRound(ctx context.Context, docID string, round int, evts ...eventbus.OutboxEvent) error
	// SaveClarificationAnswer stores q's answer, writing roundAnswered too only when no question of q's round stays pending.
	SaveClarificationAnswer(ctx context.Context, q *ClarificationQuestion, roundAnswered *eventbus.OutboxEvent, evts ...eventbus.OutboxEvent) error
}

// SavedEvents builds a save's events from the doc as the write stored it, inside the write; nil enqueues none.
type SavedEvents func(saved Doc) []eventbus.OutboxEvent

// Of is the events of a save that stored d.
func (e SavedEvents) Of(d *Doc) []eventbus.OutboxEvent {
	if e == nil {
		return nil
	}
	return e(*d)
}

// Repo is the consumer-side persistence contract for docs; a save also makes its creator or editor a watcher (ADR 0101).
type Repo interface {
	FolderRepo
	WatcherRepo
	ClarificationRepo
	ChangeRequestRepo
	Create(ctx context.Context, d *Doc, evts ...eventbus.OutboxEvent) error
	GetByID(ctx context.Context, id string) (*Doc, error)
	List(ctx context.Context) ([]*Doc, error)
	// ListByProject returns the docs belonging to one project with their snippets but without their bodies.
	ListByProject(ctx context.Context, projectID string) ([]*Doc, error)
	// IDsInProject keeps those of ids that are the project's docs and not in the trash.
	IDsInProject(ctx context.Context, projectID string, ids []string) ([]string, error)
	// Update writes the title and body, but for one d keeps, under the next version number, which d then holds. Unless
	// they equal the newest version's it adds a version crediting editorID and via, then prunes the unnamed versions past
	// KeptUnnamedVersions. With d.Accepting it also accepts that change request, ErrConflict when it is no longer open or
	// the doc moved past d.Accepting.AtVersion.
	Update(ctx context.Context, d *Doc, editorID, via string, events SavedEvents) error
	SetArchived(ctx context.Context, id string, archived bool, evts ...eventbus.OutboxEvent) error
	SetLocked(ctx context.Context, id string, locked bool, evts ...eventbus.OutboxEvent) error
	// Locked is GetByID's Locked alone, for a check made on every keystroke.
	Locked(ctx context.Context, id string) (bool, error)
	// GetTrashed reads a doc in the trash, which GetByID reads as gone.
	GetTrashed(ctx context.Context, id string) (*Doc, error)
	// GetOrTrashed reads a doc wherever it is, for the server's own bookkeeping: no caller is ever shown it.
	GetOrTrashed(ctx context.Context, id string) (*Doc, error)
	// Trash moves a live doc to the trash, keeping everything it holds; ErrNotFound when none is live under id.
	Trash(ctx context.Context, id, by string, at time.Time, evts ...eventbus.OutboxEvent) error
	// RestoreFromTrash makes a trashed doc live again in folderID; ErrNotFound when none is in the trash under id.
	RestoreFromTrash(ctx context.Context, id, folderID string, evts ...eventbus.OutboxEvent) error
	// Delete removes a doc for good with what it holds, clearing the tickets filed from it and the rules on it.
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// Search returns the best limit docs scope keeps, by words, in workspaceID or, when it is empty, in every workspace.
	Search(ctx context.Context, scope DocScope, workspaceID, query string, limit int) ([]SearchResult, error)
	// Page reads one window of the docs f and scope keep, and how many they keep in all: oldest first, or by relevance
	// when f.Query searches them, which an archived doc never matches; the trash's or the live ones, as f.Trash says.
	// A page's docs have an empty Body, which storage never reads for a list.
	Page(ctx context.Context, f DocFilter, scope DocScope, w paging.Window) ([]*Doc, int, error)
	// CloseTo returns the ids of the docs f and scope keep that are nearest in meaning to near and hold none of f.Query's
	// words, the closest first.
	CloseTo(ctx context.Context, f DocFilter, scope DocScope, near *meaning.Query) ([]string, error)
	ListVersions(ctx context.Context, docID string) ([]*DocVersion, error)
	GetVersion(ctx context.Context, docID string, version int) (*DocVersion, error)
	// ListVersionSummaries returns the doc's versions newest first, without their bodies.
	ListVersionSummaries(ctx context.Context, docID string) ([]VersionSummary, error)
	// CommitBody writes a converged collaboration state to the canonical doc without appending a version row; like Update
	// it numbers the save itself and keeps the stored title when d says so.
	CommitBody(ctx context.Context, d *Doc, editorID string, events SavedEvents) error
	// AppendSittingVersion writes the doc's current title and body as a version crediting editorIDs, the first as
	// author, unless the newest version already holds them, then prunes like Update.
	AppendSittingVersion(ctx context.Context, id string, editorIDs []string, at time.Time) error
	// CreateNamedVersion appends a milestone version under v's name and author, filling in v's number, title and body
	// from the stored doc.
	CreateNamedVersion(ctx context.Context, v *DocVersion) error
}
