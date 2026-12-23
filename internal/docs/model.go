package docs

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

type Doc struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	// ProjectID is the project this doc belongs to; mandatory, mirrors Ticket.ProjectID (ADR 0025).
	ProjectID string `json:"project_id"`
	// FolderID is the project folder the doc lives in; every doc is in exactly one (ADR 0096).
	FolderID  string    `json:"folder_id" jsonschema:"The project folder the doc lives in."`
	Version   int       `json:"version"`
	Archived  bool      `json:"archived"`
	Locked    bool      `json:"locked"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Snippet is the list preview storage keeps beside the body; a project list reads it without the body.
	Snippet string `json:"-"`
	// Settler is the person a create or save opens the doc's settle window for; empty leaves the window as it is.
	Settler string `json:"-"`
	// CreatorHolds is the rule on the doc its creator gets as it is created, written with it; empty on every read.
	CreatorHolds []permissions.Action `json:"-"`
	// Via is how a create came, recorded on its first version; see viaOf.
	Via string `json:"-"`
	// RestoredFrom is the version number a restore copied this save from; zero for any other save.
	RestoredFrom int `json:"-"`
	// DeletedAt is when the doc went to the trash, nil while it is live; DeletedBy is who put it there (ADR 0248).
	DeletedAt *time.Time `json:"-"`
	DeletedBy string     `json:"-"`
	// Accepting is the change request a save applies, decided in the save's own transaction.
	Accepting *ChangeAcceptance `json:"-"`
	// KeepTitle and KeepBody mark what a save leaves alone: it keeps the stored one, whatever landed since the read.
	KeepTitle bool `json:"-"`
	KeepBody  bool `json:"-"`
	// BasedOn is the version a save's edits were applied to; the save refuses as a conflict once the doc moved past it.
	BasedOn int `json:"-"`
	// KeepPrivate refuses the save while anyone can open the doc, asked inside its write (ErrPublicDoc).
	KeepPrivate bool `json:"-"`
}

// TrashRetention is how long a doc waits in the trash before the daily retention sweep deletes it for good (ADR 0248).
const TrashRetention = 30 * 24 * time.Hour

// RestoredDoc is a doc taken back out of the trash; FolderGone says its folder was deleted meanwhile, so it went to the
// project's default folder instead.
type RestoredDoc struct {
	*Doc
	FolderGone bool `json:"folder_gone"`
}

// DocVersion is one historical snapshot; each update appends a row while the docs table holds the current pointer.
type DocVersion struct {
	DocID    string `json:"doc_id"`
	Version  int    `json:"version"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Name     string `json:"name,omitempty"`
	AuthorID string `json:"author_id,omitempty"`
	// EditorIDs is who the version credits, AuthorID first; Via is the automation it came through, "mcp" for an agent's save, empty for the browser.
	EditorIDs []string  `json:"editor_ids"`
	Via       string    `json:"via"`
	CreatedAt time.Time `json:"created_at"`
}

// KeptUnnamedVersions is how many unnamed versions a doc keeps; a save past it prunes the oldest, named ones never count.
const KeptUnnamedVersions = 10

// VersionSummary is a version in a doc's history, without its body.
type VersionSummary struct {
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	Name      string    `json:"name"`
	EditorIDs []string  `json:"editor_ids"`
	Via       string    `json:"via"`
	// WordsAdded and WordsRemoved size the version against the kept one before it; nil on the oldest kept.
	WordsAdded   *int `json:"words_added"`
	WordsRemoved *int `json:"words_removed"`
	// RestoredFrom is the version number a restore copied this version from; nil for any other version.
	RestoredFrom *int `json:"restored_from"`
	// Current marks the newest version.
	Current bool `json:"current"`
}

// History is what a doc's history route answers; docs keep no field changes, so Changes is always empty.
type History struct {
	Versions []VersionSummary `json:"versions"`
	Changes  []struct{}       `json:"changes"`
}

// DocFilter narrows a doc list; empty fields narrow nothing, and the filters combine.
type DocFilter struct {
	ProjectID string
	FolderID  string
	// WorkspaceID keeps the docs of one workspace's projects.
	WorkspaceID string
	// IDs keeps the docs with these ids.
	IDs []string
	// Query full-text searches titles and bodies and orders the list by relevance; archived docs never match it.
	Query           string
	IncludeArchived bool
	// Trash lists the docs in the trash, newest deleted first, that the caller may delete, instead of the live ones.
	Trash bool
}

// DocScope is what access lets a doc list show: everything with All, otherwise the docs of ProjectIDs. With Read set it
// also keeps only the docs the caller may read, as Read describes.
type DocScope struct {
	All        bool
	ProjectIDs []string
	Read       *permissions.DocReach
}

// DocListItem is a doc in a list, without its body; a list holds only docs the caller may read (ADR 0148).
type DocListItem struct {
	ID string `json:"id"`
	// ProjectID lets the frontend group/filter the list by project (ticket 10), matching Ticket.ProjectID.
	ProjectID string `json:"project_id"`
	FolderID  string `json:"folder_id"`
	Title     string `json:"title"`
	Version   int    `json:"version"`
	Archived  bool   `json:"archived"`
	Locked    bool   `json:"locked"`
	// CanOpen is true but in the trash, where nothing opens; kept for clients that predate unreadable docs leaving lists (ADR 0082).
	CanOpen bool `json:"can_open"`
	// ByMeaning marks a doc that holds none of a search's words and is only close to them in meaning (ADR 0550).
	ByMeaning bool      `json:"by_meaning,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedBy string    `json:"created_by,omitempty"`
	Snippet   string    `json:"snippet,omitempty"`
	// ClarificationClosed is true while the newest round of the doc's clarification is closed.
	ClarificationClosed bool `json:"clarification_closed,omitempty"`
	// DeletedAt, DeletedBy and PurgeAt are set on a trash list's docs: when and by whom each was deleted, and when the
	// retention sweep deletes it for good.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	DeletedBy string     `json:"deleted_by,omitempty"`
	PurgeAt   *time.Time `json:"purge_at,omitempty"`
}

// MaxFolderDepth is how many folders deep a doc can sit, a top-level folder being one; the access reads walk at most 100.
const MaxFolderDepth = 10

// Folder groups a project's docs, inside another folder or at the top; each project has one default folder, which is
// never deleted or moved.
type Folder struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	ParentID  string `json:"parent_id" jsonschema:"The folder this one sits inside; empty for a top-level folder."`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default" jsonschema:"The project's default folder, where new docs land; it is never deleted."`
	// ReviewRequired turns an agent's edit to one of the folder's own docs into a change request (ADR 0279).
	ReviewRequired bool      `json:"review_required"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// Public is set while the folder is published as a public site.
	Public *Publication `json:"public,omitempty"`
}

// FolderView is a folder in one caller's list with what its rules let them do with it, of docs:write and docs:publish,
// so a client shows the controls they can use.
type FolderView struct {
	*Folder
	Actions permissions.Set `json:"actions"`
}

// Publication is a folder published as a public site: its docs, not those of the folders inside it, at an address
// carrying Site, a random id a new publish replaces (ADR 0255).
type Publication struct {
	FolderID   string `json:"-"`
	FolderName string `json:"-"`
	Site       string `json:"site"`
	// URL is the site's address on the instance, empty while the instance has no address.
	URL string `json:"url"`
	// Indexable lets search engines index the site; off, every page asks them not to.
	Indexable   bool      `json:"indexable"`
	PublishedBy string    `json:"published_by"`
	PublishedAt time.Time `json:"published_at"`
}

// WatcherSource says how someone came to watch a doc: added for creating or editing it, or by choosing to.
type WatcherSource string

const (
	WatcherAuto   WatcherSource = "auto"
	WatcherManual WatcherSource = "manual"
)

// Watcher is a person who gets a doc's change notifications (ADR 0101).
type Watcher struct {
	UserID    string        `json:"user_id"`
	Source    WatcherSource `json:"source"`
	CreatedAt time.Time     `json:"created_at"`
}

// Watchers is a doc's watchers as one person sees them, with whether that person is one.
type Watchers struct {
	Watchers []*Watcher `json:"watchers"`
	Watching bool       `json:"watching"`
}

// Clarification is a doc's rounds of questions and answers as one person sees them; NoGapsAt shows only when CanClose.
type Clarification struct {
	Rounds []*ClarificationRound `json:"rounds"`
	// Running is a round being written now; Closed is the newest round closed, until another round reopens it.
	Running bool `json:"running"`
	Closed  bool `json:"closed"`
	// CanAnswer is docs:write on this doc, through its role or a rule on the doc, which answering takes.
	CanAnswer bool `json:"can_answer"`
	// CanClose is docs:write plus plays:run on the Clarify play, which closing and the no-gaps signal take.
	CanClose bool `json:"can_close"`
}

// ClarificationRound is one Clarify run's batch of questions, numbered from 1 within its doc.
type ClarificationRound struct {
	DocID     string    `json:"doc_id"`
	Round     int       `json:"round"`
	StartedBy string    `json:"started_by"`
	TrailID   string    `json:"trail_id"`
	StartedAt time.Time `json:"started_at"`
	Running   bool      `json:"running"`
	// TookLock is whether this round's run locked the doc, so its end unlocks it (ADR 0121).
	TookLock       bool       `json:"-"`
	AnythingElse   string     `json:"anything_else"`
	AnythingElseBy string     `json:"anything_else_by,omitempty"`
	AnythingElseAt *time.Time `json:"anything_else_at,omitempty"`
	// AnythingElseReply is the next round's one-line answer to this round's AnythingElse.
	AnythingElseReply string `json:"anything_else_reply"`
	// NoGapsAt is when this round found no gaps left and wrote the doc.
	NoGapsAt  *time.Time               `json:"no_gaps_at,omitempty"`
	ClosedBy  string                   `json:"closed_by,omitempty"`
	ClosedAt  *time.Time               `json:"closed_at,omitempty"`
	Questions []*ClarificationQuestion `json:"questions"`
}

// RoundChange is what one save sets on a round; what it leaves nil stays as stored, whatever landed since the read.
type RoundChange struct {
	DocID string
	Round int
	Ended bool
	// AnythingElse replaces the box; an empty Text clears it with who wrote it and when.
	AnythingElse *SignedText
	Reply        *string
	NoGapsAt     *time.Time
	// Closed is who closed the clarification and when; its Text is unused.
	Closed *SignedText
}

// SignedText is a text with who wrote it and when.
type SignedText struct {
	Text string
	By   string
	At   *time.Time
}

// ClarificationQuestion is one question of a round with its answer; no picks, no text, and not skipped is pending.
type ClarificationQuestion struct {
	ID          string           `json:"id"`
	DocID       string           `json:"doc_id"`
	Round       int              `json:"round"`
	Position    int              `json:"position"`
	Question    string           `json:"question"`
	Why         string           `json:"why"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multi_select"`
	Selected    []string         `json:"selected"`
	Text        string           `json:"text"`
	Skipped     bool             `json:"skipped"`
	AnsweredBy  string           `json:"answered_by,omitempty"`
	AnsweredAt  *time.Time       `json:"answered_at,omitempty"`
}

// Pending reports a question nobody has answered or skipped yet.
func (q *ClarificationQuestion) Pending() bool {
	return len(q.Selected) == 0 && q.Text == "" && !q.Skipped
}

// QuestionOption is one choice a question offers.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Answer is what someone gives a question: picked labels, free text, or a skip, which carries neither.
type Answer struct {
	Selected []string `json:"selected"`
	Text     string   `json:"text"`
	Skipped  bool     `json:"skipped"`
}
