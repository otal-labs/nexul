// Package exports writes one project's tickets, comments, docs and files to a zip in the background, for the person who
// started it alone to download until it expires (ADR 0233).
package exports

import "time"

// State is where an export is: queued until the loop has written it, then completed, failed, or expired once its
// file is gone.
type State string

const (
	StateQueued    State = "queued"
	StateCompleted State = "completed"
	StateFailed    State = "failed"
	StateExpired   State = "expired"
)

// KeepFor is how long a written export can be downloaded before its file is deleted.
const KeepFor = 24 * time.Hour

// Export is one export of one project.
type Export struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	ProjectID   string    `json:"project_id"`
	State       State     `json:"state" enum:"queued,completed,failed,expired"`
	CreatedBy   string    `json:"created_by"`
	Counts      Counts    `json:"counts"`
	Size        int64     `json:"size"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// ExpiresAt is when a completed export's file is deleted.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// DownloadURL is where its creator downloads a completed export, with their own sign-in.
	DownloadURL string `json:"download_url,omitempty"`
}

// Counts are what the zip holds.
type Counts struct {
	Tickets  int `json:"tickets"`
	Comments int `json:"comments"`
	Docs     int `json:"docs"`
	Files    int `json:"files"`
}

// Project is the project an export reads, with its workspace.
type Project struct {
	ID, Name, Prefix, WorkspaceID, WorkspaceName string
}

// Cursor is where the next page starts: after the row created at At with ID.
type Cursor struct {
	At int64
	ID string
}

// Ticket is one ticket as tickets.ndjson writes it; Conversation is its thread, read for comments and files.
type Ticket struct {
	SourceID string    `json:"source_id"`
	Key      string    `json:"key"`
	Title    string    `json:"title"`
	Body     string    `json:"body"`
	Status   StatusRef `json:"status"`
	Labels   []string  `json:"labels"`
	Type     string    `json:"type,omitempty"`
	Category string    `json:"category,omitempty"`
	Assignee Person    `json:"assignee"`
	Tester   Person    `json:"tester"`
	Reporter Person    `json:"reporter"`
	DueOn    string    `json:"due_on,omitempty"`
	// Priority is urgent, high, normal or low, left out for none.
	Priority string `json:"priority,omitempty"`
	// Fields are the values of the project's own fields by name, left out for none; a removed field's are not exported.
	Fields    map[string]string `json:"fields,omitempty"`
	BlockedBy []string          `json:"blocked_by"`
	FoundIn   string            `json:"found_in,omitempty"`
	// Parent is the source id of the ticket this one is a sub-ticket of.
	Parent       string    `json:"parent,omitempty"`
	Files        []File    `json:"files"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Conversation string    `json:"-"`
}

// StatusRef is a ticket's column: its name and the stage it stands for.
type StatusRef struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Person is a member by login and the name they go by; both empty is nobody.
type Person struct {
	Username string `json:"username,omitempty"`
	Name     string `json:"name,omitempty"`
}

// Comment is one message in a ticket's thread, as comments.ndjson writes it.
type Comment struct {
	SourceID       string    `json:"source_id"`
	TicketSourceID string    `json:"ticket_source_id"`
	Body           string    `json:"body"`
	Author         Person    `json:"author"`
	AuthorKind     string    `json:"author_kind"`
	AttachmentID   string    `json:"attachment_id,omitempty"`
	At             time.Time `json:"at"`
	Conversation   string    `json:"-"`
}

// Doc is one doc as docs.ndjson writes it; Body goes to its own markdown file at Path.
type Doc struct {
	SourceID  string    `json:"source_id"`
	Folder    string    `json:"folder"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
	Files     []File    `json:"files"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	FolderID  string    `json:"-"`
	Body      string    `json:"-"`
}

// File is one attachment and where the zip holds it.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Owner is the ticket, doc or thread the file is on.
	Owner string `json:"-"`
}

// Folder is one of the project's doc folders.
type Folder struct {
	ID, Name, ParentID string
}
