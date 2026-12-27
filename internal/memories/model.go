package memories

import "time"

// KindInterview marks a project's interview memory: one per project, always included, capped (ADR 0065).
const KindInterview = "interview"

// KindDecisionsLog marks a project's decisions log: one per project, found with memory_list, never named every turn.
const KindDecisionsLog = "decisions_log"

// MaxInterviewChars caps the interview memory, measured as exported markdown; the template has its own limit.
const MaxInterviewChars = 8_000

// Memory is an agent-facing note (ADR 0056): own entity, never a doc, always in one project (ADR 0099).
type Memory struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	// Kind is empty for an ordinary memory; a special kind is unique per project (KindInterview).
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	WhenToUse string `json:"when_to_use"`
	Body      string `json:"body"`
	// AlwaysIncluded marks a memory every agent turn in its project names for the agent to read first (ADR 0111).
	AlwaysIncluded bool `json:"always_included"`
	// Footer marks a memory a play run names last, to read once the work is done (ADR 0112).
	Footer bool `json:"footer"`
	// Version counts saves; every save that changes something also appends a row to memory_versions (ticket 17).
	Version   int       `json:"version"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
	// LastReadAt is when a play run last read it with memory_get, nil when none has.
	LastReadAt *time.Time `json:"last_read_at"`
	// RestoredFrom is the version number a restore copied this save from; zero for any other save.
	RestoredFrom int `json:"-"`
	// PublishedVersion is the version agents read (ADR 0294), 0 until a person publishes the memory.
	PublishedVersion int        `json:"published_version"`
	PublishedBy      string     `json:"published_by,omitempty"`
	PublishedAt      *time.Time `json:"published_at"`
	// State is StatePublished once a copy is published, StateDraft before; UnpublishedChanges marks a working copy ahead of it.
	State              string `json:"state"`
	UnpublishedChanges bool   `json:"unpublished_changes"`
	// Published is the copy agents read; the fields above Version are the working copy people and agents save.
	Published PublishedCopy `json:"-"`
	// Publish makes a save publish the copy it writes, in the same transaction.
	Publish bool `json:"-"`
	// PublishIfClean publishes only when the stored row had no unpublished changes before the save, so no save carries
	// a waiting draft out unseen, a person's flag flip included.
	PublishIfClean bool `json:"-"`
	// KeepOthersDraft, set for a caller who reads no drafts, refuses the save inside the write when someone else's
	// unpublished changes wait.
	KeepOthersDraft bool `json:"-"`
	// MayPublish marks a save that publishes whatever the review switch says: a person holding memories:publish in their
	// own browser session, or a memory review never holds. The write reads the switch again and holds back any other.
	MayPublish bool `json:"-"`
	// Keep marks the fields this save leaves as stored, whatever landed since the read.
	Keep KeptFields `json:"-"`
	// Discard drops the versions above the published copy and publishes this save, which restores that copy, in its write.
	Discard bool `json:"-"`
}

// KeptFields names the fields a save does not write.
type KeptFields struct{ Title, WhenToUse, Body, AlwaysIncluded, Footer bool }

// Content is what a save sends; a nil field is not written.
type Content struct {
	Title, WhenToUse, Body *string
	AlwaysIncluded, Footer *bool
}

// Onto fills in from the stored row, inside the write, what the save does not set: the fields it keeps, the published
// copy, and for a discard every field from that copy. A restore left holding other text no longer names its version.
func (m *Memory) Onto(stored *Memory) {
	sent, p := m.working(), stored.Published
	m.PublishedVersion, m.PublishedBy, m.PublishedAt, m.Published = stored.PublishedVersion, stored.PublishedBy, stored.PublishedAt, p
	if m.Discard {
		m.Title, m.WhenToUse, m.Body, m.AlwaysIncluded, m.Footer = p.Title, p.WhenToUse, p.Body, p.AlwaysIncluded, p.Footer
		return
	}
	keep(&m.Title, stored.Title, m.Keep.Title)
	keep(&m.WhenToUse, stored.WhenToUse, m.Keep.WhenToUse)
	keep(&m.Body, stored.Body, m.Keep.Body)
	keep(&m.AlwaysIncluded, stored.AlwaysIncluded, m.Keep.AlwaysIncluded)
	keep(&m.Footer, stored.Footer, m.Keep.Footer)
	sent.Footer = m.Footer
	if m.working() != sent {
		m.RestoredFrom = 0
	}
}

func keep[T any](field *T, stored T, on bool) {
	if on {
		*field = stored
	}
}

// Memory states (ADR 0294): a draft has never been published; a published memory is what agents read.
const (
	StateDraft     = "draft"
	StatePublished = "published"
)

// PublishedCopy is the content agents read.
type PublishedCopy struct {
	Title          string
	WhenToUse      string
	Body           string
	AlwaysIncluded bool
	Footer         bool
}

// SetPublished records the published copy and derives the state from it and the working copy.
func (m *Memory) SetPublished(version int, by string, at time.Time, c PublishedCopy) {
	m.PublishedVersion, m.PublishedBy, m.Published = version, by, c
	m.PublishedAt = nil
	m.State = StateDraft
	if version > 0 {
		m.PublishedAt = &at
		m.State = StatePublished
	}
	m.UnpublishedChanges = version == 0 || c != m.working()
}

// MarkPublished publishes the working copy as it stands at version.
func (m *Memory) MarkPublished(by string, at time.Time) {
	m.SetPublished(m.Version, by, at, m.working())
}

func (m *Memory) working() PublishedCopy {
	return PublishedCopy{Title: m.Title, WhenToUse: m.WhenToUse, Body: m.Body, AlwaysIncluded: m.AlwaysIncluded, Footer: m.Footer}
}

// AsPublished is the memory as agents read it, its published copy in place of the working one; false while it is a draft.
func (m *Memory) AsPublished() (*Memory, bool) {
	if m.PublishedVersion == 0 {
		return nil, false
	}
	p := *m
	p.Title, p.WhenToUse, p.Body, p.AlwaysIncluded, p.Footer = m.Published.Title, m.Published.WhenToUse, m.Published.Body, m.Published.AlwaysIncluded, m.Published.Footer
	// The version the reader was shown, so a save built on it is refused once a newer draft waits (ADR 0269); with no
	// draft waiting the working copy is the same text, and its version is the one the next save is accepted on.
	if m.UnpublishedChanges {
		p.Version = m.PublishedVersion
	}
	return &p, true
}

// DraftVersion says version holds text no person published: one above the published copy, unless it is the working
// copy and that reads the same as the published one, or one below it that draft marks as never published.
func (m *Memory) DraftVersion(version int, draft bool) bool {
	return version < m.PublishedVersion && draft || version > m.PublishedVersion && (version != m.Version || m.UnpublishedChanges)
}

// Unreviewed says the copy in hand is text no person published: a draft, or a working copy ahead of the published one.
func (m *Memory) Unreviewed() bool {
	return m.PublishedVersion == 0 || m.working() != m.Published
}

// MemoryItem is one memory as an agent turn names it for the agent to read itself, never its body (ADR 0111).
type MemoryItem struct {
	ID             string
	Title          string
	AlwaysIncluded bool
	Kind           string
}

// KeptVersions is how many versions a memory keeps; a save past it prunes the oldest.
const KeptVersions = 10

// MemoryVersion is one historical snapshot; every save that changes something appends a row, restore included,
// mirroring doc_versions but with an author on every row rather than only on named milestones (ticket 17).
type MemoryVersion struct {
	ID             string `json:"id"`
	MemoryID       string `json:"memory_id"`
	Version        int    `json:"version"`
	Title          string `json:"title"`
	WhenToUse      string `json:"when_to_use"`
	Body           string `json:"body"`
	AlwaysIncluded bool   `json:"always_included"`
	AuthorID       string `json:"author_id"`
	// AuthorVia is "mcp" when the save came from an MCP tool call, empty for the browser (ADR 0049).
	AuthorVia string    `json:"author_via,omitempty"`
	EditorIDs []string  `json:"editor_ids"`
	CreatedAt time.Time `json:"created_at"`
	// Draft is that no person published it.
	Draft bool `json:"-"`
}

// VersionSummary is a version in a memory's history, without its body.
type VersionSummary struct {
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	// Name is always empty: a memory has no named versions; the field keeps the shape every history shares.
	Name      string   `json:"name"`
	EditorIDs []string `json:"editor_ids"`
	// Via is "mcp" when the save came from an MCP tool call, empty for the browser (ADR 0049).
	Via string `json:"via"`
	// Title is the title the memory had at this version, which the rail of versions shows on hover.
	Title string `json:"title"`
	// WordsAdded and WordsRemoved size the version against the kept one before it; nil on the oldest kept.
	WordsAdded   *int `json:"words_added"`
	WordsRemoved *int `json:"words_removed"`
	// RestoredFrom is the version number a restore copied this version from; nil for any other version.
	RestoredFrom *int `json:"restored_from"`
	// Current marks the newest version.
	Current bool `json:"current"`
	// Draft is that no person published it.
	Draft bool `json:"-"`
}

// History is what a memory's history route answers; memories keep no field changes, so Changes is always empty.
type History struct {
	Versions []VersionSummary `json:"versions"`
	Changes  []struct{}       `json:"changes"`
}

// InterviewTemplate is the markdown list of questions a project's interview asks.
type InterviewTemplate struct {
	WorkspaceID string     `json:"workspace_id"`
	Body        string     `json:"body"`
	Questions   []Question `json:"questions"`
	// DefaultBody is the instance's Interview template, what an unedited workspace follows and a reset returns to.
	DefaultBody string `json:"default_body"`
	// Edited is true once the workspace saved its own; until then Body follows the instance's live.
	Edited    bool      `json:"edited"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// InterviewAnswer is one stored answer on the Interview page, matched to its question by text; round 0 is the
// template's questions, 1 and up the follow-up run's rounds. Kept apart from the interview memory row.
type InterviewAnswer struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Round       int    `json:"round"`
	Question    string `json:"question"`
	// Options, MultiSelect, and Why are the follow-up as the run asked it; empty in round 0.
	Options     []AnswerOption `json:"options,omitempty"`
	MultiSelect bool           `json:"multi_select,omitempty"`
	Why         string         `json:"why,omitempty"`
	Selected    []string       `json:"selected"`
	Text        string         `json:"text"`
	Skipped     bool           `json:"skipped"`
	AnsweredBy  string         `json:"answered_by"`
	AnsweredAt  time.Time      `json:"answered_at"`
}

// AnswerOption is one choice a follow-up offered.
type AnswerOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Interview source kinds: a checkout path, a doc, a memory, another project, or pasted text.
const (
	SourcePath    = "path"
	SourceDoc     = "doc"
	SourceMemory  = "memory"
	SourceProject = "project"
	SourceText    = "text"
)

// Interview source stances: follow is drafted from, question is only ever asked about.
const (
	StanceFollow   = "follow"
	StanceQuestion = "question"
)

const (
	// MaxSources caps a project's interview sources.
	MaxSources = 50
	// MaxSourceTextChars caps pasted text, the same as the Interview template.
	MaxSourceTextChars = 32_000
	// MaxDraftWhereChars caps the line saying where a draft came from.
	MaxDraftWhereChars = 500
)

// InterviewSource is material a project's interview is pointed at; a ref's Label, NotVisible, and Gone are set on read.
type InterviewSource struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Kind        string `json:"kind"`
	// Ref is the path, or the doc, memory, or project id; empty for pasted text.
	Ref    string `json:"ref"`
	Label  string `json:"label"`
	Body   string `json:"body,omitempty"`
	Stance string `json:"stance"`
	// RefUpdatedAt is when a visible doc or memory last changed, for the page's redraft signal.
	RefUpdatedAt *time.Time `json:"ref_updated_at,omitempty"`
	NotVisible   bool       `json:"not_visible,omitempty"`
	Gone         bool       `json:"gone,omitempty"`
	AddedBy      string     `json:"added_by"`
	AddedAt      time.Time  `json:"added_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// SourceChange is a patch to a source: a nil field keeps its value; Label and Body apply to pasted text only.
type SourceChange struct {
	Stance *string `json:"stance"`
	Label  *string `json:"label"`
	Body   *string `json:"body"`
}

// InterviewDraft is an answer a drafting run proposes for a template question; it never counts as an answer.
type InterviewDraft struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	ProjectID   string    `json:"project_id"`
	Question    string    `json:"question"`
	Selected    []string  `json:"selected"`
	Text        string    `json:"text"`
	SourceIDs   []string  `json:"source_ids"`
	Where       string    `json:"where"`
	TrailID     string    `json:"trail_id,omitempty"`
	DraftedBy   string    `json:"drafted_by"`
	DraftedAt   time.Time `json:"drafted_at"`
}
