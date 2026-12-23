package toolservers

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Repo is the consumer-side persistence contract; implemented in internal/platform/storage, which seals URL and Key.
type Repo interface {
	// Create refuses past MaxServers and a name the workspace already uses, both ErrConflict.
	Create(ctx context.Context, s *Server, evts ...eventbus.OutboxEvent) error
	// Update applies change to the stored row inside the write, so a check and a person's save never undo each other.
	Update(ctx context.Context, id string, change func(*Server) error, evts ...eventbus.OutboxEvent) (*Server, error)
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*Server, error)
	List(ctx context.Context, workspaceID string) ([]*Server, error)
	// ListOfRun is the switched-on servers a run still going started with that its play still lists.
	ListOfRun(ctx context.Context, trailID string) ([]*Server, error)
	// ListOfPlay is the servers a play lists that still exist.
	ListOfPlay(ctx context.Context, playID string) ([]*Server, error)
	Ticks(ctx context.Context, workspaceID string) ([]Tick, error)
	TicksOfPlay(ctx context.Context, playID string) ([]Tick, error)
	// SetTicks replaces the servers a play lists.
	SetTicks(ctx context.Context, playID string, ticks []Tick, evts ...eventbus.OutboxEvent) error
	RecordCall(ctx context.Context, trailID string, c Call) error
	Calls(ctx context.Context, trailID string) ([]Call, error)
}

// Gate is the slice of access the use-cases ask.
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
	RequireAnywhere(ctx context.Context, action permissions.Action) error
	PlaysWith(ctx context.Context, userID, workspaceID string, action permissions.Action, playIDs []string) map[string]bool
}

// Plays finds a play's workspace (ADR 0017 seam).
type Plays interface {
	WorkspaceOfPlay(ctx context.Context, playID string) (string, error)
}

// Secrets resolves a key that is a secret reference.
type Secrets interface {
	Value(ctx context.Context, stored string) (string, error)
	Read(ctx context.Context, stored string) (string, error)
	Refresh(ctx context.Context, stale string) (string, bool)
}

// Target is one server as the client dials it.
type Target struct {
	URL    string
	Header string
	Value  string
}

// Answer is what a tool answered: its text as the server wrote it, unfenced, and its images.
type Answer struct {
	Text   string
	Images []Image
	// IsError is the tool's own failure, which the agent reads like any answer.
	IsError bool
}

// Image is a picture in an answer.
type Image struct {
	MIMEType string
	Data     []byte
}

// Session is one connection to a server, open for one check or one call.
type Session interface {
	Tools(ctx context.Context) ([]Offer, error)
	Call(ctx context.Context, tool string, args []byte) (Answer, error)
	Close()
}

// Dialer opens a session; every error of it and its session is a *Failure.
type Dialer interface {
	Dial(ctx context.Context, t Target) (Session, error)
	// SignIn asks the server where a person signs in; the sign-in waits for Finish for ten minutes at most. A typed secret
	// goes to app.Issuer alone: a server that names another gets a *Failure with MovedTo.
	SignIn(ctx context.Context, address, redirectURL string, app SignIn) (PendingSignIn, error)
	// Refresh trades a grant for a fresh one; a *Failure with SignedOut says a person has to sign in again.
	Refresh(ctx context.Context, g Grant) (Grant, error)
	// Revoke ends a grant at its server, as far as that lets itself be told.
	Revoke(ctx context.Context, g Grant)
}

// PendingSignIn is a sign-in between the page a person is sent to and their coming back.
type PendingSignIn interface {
	// URL is the page they sign in on.
	URL() string
	// Finish trades what they came back with for a grant, and lists the server's tools with it.
	Finish(ctx context.Context, back SignInBack) (Grant, []Offer, error)
	Cancel()
}
