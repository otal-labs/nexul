// Package mentions implements the @-mention/chip resolution seam.
package mentions

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Kind labels a mention reference's target type; values are the wire contract.
type Kind string

const (
	KindTicket Kind = "ticket"
	KindDoc    Kind = "doc"
	// KindPerson's id is a user id; the person comes from the workspace's People (ADR 0086).
	KindPerson Kind = "person"
)

// Ref identifies one mention reference found in a document body; Type is one of the Kind values.
type Ref struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Chip is the resolved view of a reference at render time; unopenable targets stay visible but inert.
type Chip struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Status      string `json:"status,omitempty"`       // status id, tickets only
	StatusLabel string `json:"status_label,omitempty"` // configurable column name
	CanOpen     bool   `json:"can_open"`

	// Back the chip template's tokens (spec.md 6); Prefix+Number stay split (ADR 0004) for independent substitution.
	ProjectPrefix  string `json:"project_prefix,omitempty"`
	ProjectNumber  int    `json:"project_number,omitempty"`
	TypeLabel      string `json:"type_label,omitempty"`
	DeveloperLabel string `json:"developer_label,omitempty"`
	// DueLabel backs {ticket.Due}, such as Aug 30, with its year when that isn't this one; empty with no due date.
	DueLabel string `json:"due_label,omitempty"`
	// Login and AvatarURL are set on person chips only; Title is the person's display name.
	Login     string `json:"login,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// SearchResult is one autocomplete entry for the mention picker; docs the actor cannot open are excluded.
type SearchResult struct {
	Type        string `json:"type"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	StatusLabel string `json:"status_label,omitempty"`
	CanOpen     bool   `json:"can_open"`
	// Login and AvatarURL are set on person results only; Title is the person's display name.
	Login     string `json:"login,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// Person is one of People: all any member of a workspace sees of another (ADR 0086).
type Person struct {
	UserID      string
	Login       string
	DisplayName string
	AvatarURL   string
}

// PeopleSource reads People as the actor sees them: one workspace's people, or with no workspace
// everyone who shares a workspace with the actor; a workspace the actor is not in yields nobody.
type PeopleSource interface {
	People(ctx context.Context, actorID, workspaceID string) ([]Person, error)
}

// Ticket is the slice of a ticket record the resolver needs (ADR 0017 seam onto tickets).
type Ticket struct {
	ID     string
	Title  string
	Status string
	// Back the chip template's tokens (spec.md 6): Number+ProjectID resolve PREFIX-NUMBER (ADR 0004).
	Number    int
	ProjectID string
	TypeID    string
	Developer string
	// DueOn is a YYYY-MM-DD day, empty for none.
	DueOn     string
	UpdatedAt time.Time
}

// Project is the slice of a project record the resolver needs, its Prefix for the PREFIX-NUMBER id (ADR 0004).
type Project struct {
	ID     string
	Prefix string
}

// TicketType is the slice of a ticket-type record the resolver needs (ADR 0017 seam onto workspace).
type TicketType struct {
	ID   string
	Name string
}

// Doc is the slice of a doc record the resolver needs (ADR 0017 seam onto docs).
type Doc struct {
	ID        string
	Title     string
	ProjectID string
	UpdatedAt time.Time
}

// Status is the slice of a status column the resolver needs; statuses are configurable.
type Status struct {
	ID   string
	Name string
	// Kind is the board stage (backlog, progress, review, testing, done) the status column belongs to.
	Kind string
}

// SearchHit is one full-text hit from either the tickets or docs search.
type SearchHit struct {
	ID    string
	Title string
}

// TicketSource is the consumer-side slice of the tickets persistence layer the resolver needs.
type TicketSource interface {
	GetByID(ctx context.Context, id string) (*Ticket, error)
	// ListByIDs reads many tickets in one read, leaving out the ones that are gone; a search's hits read this way.
	ListByIDs(ctx context.Context, ids []string) ([]*Ticket, error)
	// Search finds tickets in workspaceID's projects, or in every workspace when it is empty.
	Search(ctx context.Context, workspaceID, query string, limit int) ([]SearchHit, error)
	// ListByKey returns the tickets whose PREFIX-NUMBER key matches in workspaceID, or in every workspace when it is
	// empty, since a key repeats across workspaces (ADR 0089).
	ListByKey(ctx context.Context, workspaceID, prefix string, number int) ([]*Ticket, error)
}

// DocSource is the consumer-side slice of the docs persistence layer the resolver needs.
type DocSource interface {
	GetByID(ctx context.Context, id string) (*Doc, error)
	// ListByIDs reads many docs in one read, leaving out the ones that are gone; a search's hits read this way.
	ListByIDs(ctx context.Context, ids []string) ([]*Doc, error)
	// Search finds docs in workspaceID's projects, or in every workspace when it is empty.
	Search(ctx context.Context, workspaceID, query string, limit int) ([]SearchHit, error)
}

// StatusSource reads a workspace status column by id for its display name.
type StatusSource interface {
	Get(ctx context.Context, id string) (*Status, error)
}

// ProjectSource is the consumer-side slice of workspace's projects layer needed to render {ticket.Project}.
type ProjectSource interface {
	Get(ctx context.Context, id string) (*Project, error)
}

// TicketTypeSource is workspace's ticket-types layer needed to render {ticket.Type}.
type TicketTypeSource interface {
	Get(ctx context.Context, id string) (*TicketType, error)
}

// AccessChecker reports whether a user may act on a document, and on a ticket through its project (ADR 0317).
type AccessChecker interface {
	Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error)
	// CanDocs answers Can for many docs at once, an empty projectID meaning each doc's own.
	CanDocs(ctx context.Context, userID, projectID string, docIDs []string, action permissions.Action) (map[string]bool, error)
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
}
