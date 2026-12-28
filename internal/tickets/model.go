package tickets

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
)

type Status string

const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusDone       Status = "done"
	StatusClosed     Status = "closed"
)

// KeyMatch is a ticket found by its key, with the workspace the key is unique in (ADR 0089).
type KeyMatch struct {
	Ticket        *Ticket
	WorkspaceID   string
	WorkspaceSlug string
}

type Ticket struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id"`
	CategoryID string `json:"category_id"`
	TypeID     string `json:"type_id"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Status     Status `json:"status"`
	// Position: status/category moves append to the end; SetPosition reorders directly (ADR 0002).
	Position int `json:"position"`
	// Number combines with the project's Prefix to render PREFIX-NUMBER; ID remains the real primary key.
	Number int    `json:"number"`
	DocID  string `json:"doc_id"`
	// Developer and Tester are member logins, both optional; Reporter is set once at creation and never edited; DueOn is a YYYY-MM-DD day, empty for none.
	Developer   string   `json:"developer"`
	DeveloperID string   `json:"developer_id" jsonschema:"The developer's user id; empty when there is none or nobody has signed in with the developer's login."`
	Tester      string   `json:"tester"`
	TesterID    string   `json:"tester_id" jsonschema:"The tester's user id; empty when there is none or nobody has signed in with the tester's login."`
	Reporter    Reporter `json:"reporter"`
	// IntakeCap is a create's daily cap, checked inside its write; never stored.
	IntakeCap *IntakeCap `json:"-"`
	// FiledByRun is the trail of the capped run filing it, counted inside its write; never stored on the ticket.
	FiledByRun string `json:"-"`
	// FromMessage is the chat message a create files, linked to the ticket inside its write; never stored here.
	FromMessage string    `json:"-"`
	DueOn       string    `json:"due_on"`
	Priority    Priority  `json:"priority" enum:",urgent,high,normal,low"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Revision counts the ticket's changes from 1; a claim, its finish and a neighbour's place on the board are none.
	Revision   int        `json:"revision" jsonschema:"Goes up with each change to the ticket; send it back as expected_revision to refuse a save made on an older read."`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Labels     []string   `json:"labels"`
	Claim      *Claim     `json:"claim,omitempty" jsonschema:"Who holds the ticket and until when; absent when nobody has claimed it."`
}

// Claim is a lease on a ticket (ADR 0260): By holds it until Until, and a claim without Until has lapsed. Its id, which
// renews it, is never part of it: only the claim call returns that, so no reader can renew someone else's claim.
type Claim struct {
	By    string     `json:"by" jsonschema:"The login of who holds it."`
	Until *time.Time `json:"until,omitempty" jsonschema:"When it lapses unless renewed; absent once it has."`
}

// Live reports whether the claim still holds at now.
func (c *Claim) Live(now time.Time) bool { return c != nil && c.Until != nil && c.Until.After(now) }

// Priority is how soon a ticket needs doing; empty means none was set.
type Priority string

const (
	PriorityNone   Priority = ""
	PriorityLow    Priority = "low"
	PriorityNormal Priority = "normal"
	PriorityHigh   Priority = "high"
	PriorityUrgent Priority = "urgent"
)

// priorities is every priority by its stored rank, so a higher rank sorts first.
var priorities = []Priority{PriorityNone, PriorityLow, PriorityNormal, PriorityHigh, PriorityUrgent}

// Rank is the priority as stored and sorted: 0 for none up to 4 for urgent, or -1 for a value that is no priority.
func (p Priority) Rank() int { return slices.Index(priorities, p) }

// PriorityOfRank is the priority stored as rank n, none for a rank out of range.
func PriorityOfRank(n int64) Priority {
	if n < 0 || n >= int64(len(priorities)) {
		return PriorityNone
	}
	return priorities[n]
}

// ParsePriority reads a priority as sent, ignoring case and surrounding space.
func ParsePriority(s string) (Priority, error) {
	p := Priority(strings.ToLower(strings.TrimSpace(s)))
	if p.Rank() < 0 {
		return "", fmt.Errorf("%w: priority %q is not urgent, high, normal, low or empty for none", apperrs.ErrInvalid, s)
	}
	return p, nil
}

// Person is a ticket's developer or tester: their user id and login, or only a login nobody has signed in with.
type Person struct {
	ID    string
	Login string
}

// ticketJSON is a ticket's wire shape: its fields plus the deprecated assignee, always equal to developer, so the published payload stays additive (ADR 0044).
type ticketJSON struct {
	ticketFields
	Assignee string `json:"assignee" deprecated:"true" jsonschema:"Deprecated in favour of developer; always carries the same value."`
}

type ticketFields Ticket

func (t Ticket) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.wire())
}

// wire carries times to the second, as the row keeps them: a client drops a copy older than the one it holds, so a
// write's answer a fraction ahead of its own row would shut out the next frame that changes no updated_at, such as a claim.
func (t Ticket) wire() ticketJSON {
	f := ticketFields(t)
	f.Title = t.ShownTitle()
	f.CreatedAt, f.UpdatedAt = t.CreatedAt.Truncate(time.Second), t.UpdatedAt.Truncate(time.Second)
	if t.FinishedAt != nil {
		at := t.FinishedAt.Truncate(time.Second)
		f.FinishedAt = &at
	}
	return ticketJSON{f, t.Developer}
}

// ShownTitle is the title as people and agents read it. A GitHub-synced one is stored as GitHub has it, since the sync
// writes it back there, and is cleaned to one plain line only where it is shown: a direction override or a hidden
// character in it would make it read as something else (NEXUL-453).
func (t Ticket) ShownTitle() string {
	if t.Reporter.Kind != ReporterKindGitHub {
		return t.Title
	}
	return fence.Line(t.Title, maxShownTitle)
}

// maxShownTitle bounds a synced title as shown; GitHub's own limit is lower, so it cuts only a hostile one.
const maxShownTitle = 1000

// jsonList encodes a list without a MarshalJSON per ticket, whose output encoding/json re-scans byte by byte.
func jsonList(ts []*Ticket) []ticketJSON {
	out := make([]ticketJSON, len(ts))
	for i, t := range ts {
		out[i] = t.wire()
	}
	return out
}

// PRRef mirrors the git provider's PR reference so the composition root can adapt without a direct import.
type PRRef struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	SHA    string `json:"sha"`
}

// PRState starts open; git.pr_merged/pr_closed flip it, and completion evaluation reads these.
type PRState string

const (
	PRStateOpen   PRState = "open"
	PRStateMerged PRState = "merged"
	PRStateClosed PRState = "closed"
)

// PRLink is a linked PR together with its lifecycle state.
type PRLink struct {
	PRRef
	State PRState `json:"state"`
}

// PRLinkHit is a linked pull request whose title matched a search, beside the ticket it is linked to.
type PRLinkHit struct {
	PRRef
	TicketID  string
	ProjectID string
	LinkedAt  time.Time
}

// BranchLink records a branch associated with a ticket; a branch or PR may be linked to multiple tickets.
type BranchLink struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// DevStatusCounts is the board's dev-status badge tally, from one batched call per card.
type DevStatusCounts struct {
	Open   int `json:"open"`
	Merged int `json:"merged"`
}

// LabelColor is the label_colors side table's row shape; ticket_labels itself carries no color.
type LabelColor struct {
	Label string       `json:"label"`
	Color colors.Color `json:"color"`
}

// Actor records who performed a transition for provenance: a human user, a named automation, or a play run.
type Actor struct {
	Kind           string `json:"kind" enum:"user,user:mcp,automation,play,play:mcp"`
	AutomationID   string `json:"automation_id,omitempty"`
	AutomationName string `json:"automation_name,omitempty"`
	PlayLabel      string `json:"play_label,omitempty"`
	TrailID        string `json:"trail_id,omitempty"`
	// UserID is the person behind a user or play move, empty for an automation's.
	UserID string `json:"user_id,omitempty"`
}

// Actor kinds; a play started through MCP carries the ":mcp" provenance suffix (ADR 0049), as executions do.
const (
	ActorKindUser       = "user"
	ActorKindUserMCP    = ActorKindUser + ":mcp"
	ActorKindAutomation = "automation"
	ActorKindPlay       = "play"
	ActorKindPlayMCP    = ActorKindPlay + ":mcp"
	// ReporterKindGitHub files a ticket for a synced GitHub issue; Login is the issue's author on GitHub.
	ReporterKindGitHub = "github"
	// ActorKindImport files a ticket an import brought in; notifications and auto plays pass it by (ADR 0201).
	ActorKindImport = "import"
	// ActorKindUpgrade made a change an upgrade's migration wrote into a ticket's history, with no event (ADR 0572).
	ActorKindUpgrade = "upgrade"
	// ReporterKindEmail files a ticket for a received mail; Source is the sender the mail claims, never checked (ADR 0243).
	ReporterKindEmail = "email"
	// ReporterKindForm files a ticket a stranger sent through a project's intake form; Source is the address they typed, never checked (ADR 0300).
	ReporterKindForm = "form"
)

// Reporter is who filed a ticket: a person (user), Nexul for a person via MCP (user:mcp), an automation, a synced
// GitHub issue (github), an import (import), a received mail (email), a feedback board request (public), or a public
// intake form (form).
type Reporter struct {
	Kind           string `json:"kind" enum:"user,user:mcp,automation,github,import,email,public,form"`
	Login          string `json:"login,omitempty"`
	AutomationID   string `json:"automation_id,omitempty"`
	AutomationName string `json:"automation_name,omitempty"`
	Source         string `json:"source,omitempty" jsonschema:"The tool an imported ticket came from, such as github, the unverified sender of a mailed one, or crash-report."`
}

// Imported reports whether an import filed the ticket.
func (r Reporter) Imported() bool { return r.Kind == ActorKindImport }

// Role names one of the two editable people on a ticket.
type Role string

const (
	RoleDeveloper Role = "developer"
	RoleTester    Role = "tester"
)

// BugTypeName is the ticket type that must carry a found-in link; matched by name, so renaming the type away drops the rule.
const BugTypeName = "bug"

// IsBugType reports whether a ticket type name is the bug type, ignoring case and surrounding space.
func IsBugType(name string) bool { return strings.EqualFold(strings.TrimSpace(name), BugTypeName) }

// LinkKind names a ticket-to-ticket link: found_in points a bug at its origin, blocked_by at a ticket that must merge or
// reach done first, parent at the ticket this one is a sub-ticket of.
type LinkKind string

const (
	LinkFoundIn   LinkKind = "found_in"
	LinkBlockedBy LinkKind = "blocked_by"
	LinkParent    LinkKind = "parent"
)

// TicketLink is a directed link record; an empty TargetID on a found_in link marks the origin unknown.
type TicketLink struct {
	TicketID  string    `json:"ticket_id"`
	Kind      LinkKind  `json:"kind" enum:"found_in,blocked_by,parent"`
	TargetID  string    `json:"target_id"`
	CreatedAt time.Time `json:"created_at"`
	// MaxChildren, when above zero, refuses a parent link whose parent already holds that many sub-tickets (ADR 0274).
	MaxChildren int `json:"-"`
}

// CurrentCycle is the category id that names each project's cycle running today (ADR 0275).
const CurrentCycle = "current"

// TicketFilter narrows a ticket list; empty fields narrow nothing, and the filters combine.
type TicketFilter struct {
	ProjectID string
	DocID     string
	// Query full-text searches titles, bodies, and notes, and orders the list by relevance instead of age.
	Query string
	// SimilarTo keeps the tickets sharing a word with this text, such as a title being typed, most alike first, leaving
	// out merged ones; it is how duplicates are suggested (ADR 0265).
	SimilarTo string
	// BlockedOnly keeps tickets still waiting on a blocker the caller can read that is neither finished nor done.
	BlockedOnly bool
	// DueFrom and DueTo keep tickets due within those YYYY-MM-DD days, inclusive; an empty end is open.
	DueFrom, DueTo string
	// CategoryID keeps one category's tickets, or when empty the uncategorized ones, or with CurrentCycle those of each
	// project's cycle running today; nil keeps every category.
	CategoryID *string
	StatusID   string
	// Developer keeps the tickets of the developer with this login, or when empty the unassigned ones; nil keeps all.
	Developer *string
	// WaitingOn keeps the open tickets whose next move is this login's (Me for the caller): the tester's while testing,
	// else the developer's. They come work in motion first, then review, testing and the backlog, newest first in each.
	WaitingOn string
	// IDs keeps the tickets with these ids.
	IDs []string
	// ViewID runs a saved view: its project and its filter, beside the fields above.
	ViewID string
	// View is the saved filter ViewID names, filled in by PageTickets.
	View ViewFilter
	// ParentID keeps the sub-tickets of this ticket.
	ParentID string
	// WorkspaceID keeps the tickets of one workspace's projects.
	WorkspaceID string
	// Lane keeps the tickets in this lane for the person WaitingOn names, in place of WaitingOn's own rule (ADR 0241).
	Lane Lane
	// Priorities keeps the tickets at any of these priorities, PriorityNone for those without one, and orders them
	// highest first, then oldest, when no query, lane, next move or due range orders them.
	Priorities []Priority
	// ReleaseID keeps the tickets in this release.
	ReleaseID string
	// Ready keeps the open tickets waiting on no blocker and held by no live claim, the next ones to pick up (ADR 0260).
	Ready bool
	// WithBody reads each ticket's Body too, which a list otherwise leaves empty: no list shows it, and it can be large.
	WithBody bool
}

// TicketScope is what access lets a ticket list show: everything with All, otherwise the tickets of ProjectIDs.
type TicketScope struct {
	All        bool
	ProjectIDs []string
}

// Ref is a ticket as a link elsewhere names it.
type Ref struct {
	Key   string
	Title string
}

// LinkedTicket is the ticket at the other end of a link; Done reads its status stage, never the column name.
type LinkedTicket struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Prefix    string `json:"prefix"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Status    Status `json:"status"`
	Done      bool   `json:"done"`
	Finished  bool   `json:"finished"`
	// Merged is a ticket merged into another, whose own links stay as they are until it is un-merged; set on the tickets
	// that hold a link on this one.
	Merged bool `json:"merged,omitempty"`
	// Mailed is a ticket a stranger wrote (a received email, or a chat message no person wrote), read for prompts that must
	// fence its title; set on found-in and blocked-by ends.
	Mailed bool `json:"-"`
}

// Cleared reports whether, as a blocker, the ticket no longer holds anything up: its code merged or it reached done.
func (l LinkedTicket) Cleared() bool { return l.Done || l.Finished }

// LinkEnd is one stored link seen from a ticket; Ticket is nil for a found-in whose origin is unknown.
type LinkEnd struct {
	Kind   LinkKind
	Ticket *LinkedTicket
}

// LinkSet is both directions of a ticket's links; Blocked holds while any blocker is not yet cleared.
type LinkSet struct {
	FoundIn       *LinkedTicket  `json:"found_in"`
	OriginUnknown bool           `json:"origin_unknown"`
	BugsFound     []LinkedTicket `json:"bugs_found"`
	BlockedBy     []LinkedTicket `json:"blocked_by"`
	Blocks        []LinkedTicket `json:"blocks"`
	Blocked       bool           `json:"blocked"`
	// Parent is the ticket this one is a sub-ticket of; Children are its own sub-tickets, each the caller may read.
	Parent   *LinkedTicket  `json:"parent"`
	Children []LinkedTicket `json:"children"`
	// MergedInto is the ticket this one was merged into; MergedFrom the tickets merged into this one (ADR 0265).
	MergedInto *LinkedTicket  `json:"merged_into"`
	MergedFrom []LinkedTicket `json:"merged_from"`
	// MergeProposedInto is the ticket someone proposed merging this one into, waiting on a person.
	MergeProposedInto *LinkedTicket `json:"merge_proposed_into"`
}

// SubProgress is how many of a parent's sub-tickets sit in a done-stage column, out of all it has.
type SubProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}
