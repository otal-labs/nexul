// Package identity carries the acting user through a request context, so use-cases enforce access without auth.
package identity

import (
	"context"
	"slices"
	"strings"
)

// Actor is the identity performing a use-case call.
type Actor struct {
	ID string
	// Automation is set for an automation-token request: domains record the automation, not its creator, as the actor.
	Automation *AutomationRef
	// Viewer is set while someone views Nexul as ID (ADR 0160): ID is then the viewed member, and every check answers as them.
	Viewer *ViewerRef
	// Grant names the MCP client when the request came in on its sign-in grant, which mints no other credential (ADR 0204).
	Grant string
	// Toolset is the narrowed MCP toolset a run's token is held to (ADR 0228); "" serves every tool.
	Toolset string
	// WritesMemories lets a run held to a narrowed Toolset write memories; without it such a run only proposes them (ADR 0340).
	WritesMemories bool
	// Projects hold a project-scoped token's request to these projects, refusing it everything outside them (ADR 0249);
	// empty for every other request.
	Projects []string
	// Session is set when the request came in on a person's device session, never a personal access token or a grant.
	Session bool
	// MCP is set when the request came in over the MCP endpoint: an agent's call whatever credential carries it, a
	// session's bearer included, so never a person deciding on their own device.
	MCP bool
	// Run is set when the request came in on a play run's own token, whose access ends with the run (ADR 0257).
	Run bool
	// Trail is that run's trail id, empty for a run no play started.
	Trail string
	// Scopes are the actions an integration, automation or stack token was given, which narrow what its person may do; nil
	// for any other credential. The access layer answers no for every other action (ADR 0599).
	Scopes []string
}

// ScopesAsBefore among a token's scopes marks one from before ADR 0599, whose scopes open the routes they opened then: no
// permission of the catalog, so nobody can ask for it.
const ScopesAsBefore = "as_before:0599"

// ViewerRef names the person behind a view-as request and the one workspace the view is held to.
type ViewerRef struct {
	ID          string
	WorkspaceID string
}

// StackAutomation starts the automation id a deployed stack acts under on its own token, before the stack's id (ADR 0520):
// every check that keeps an automation from acting as its person keeps the stack from it too.
const StackAutomation = "stack:"

// IsStack reports a request on a deployed stack's own token.
func (a Actor) IsStack() bool {
	return a.Automation != nil && strings.HasPrefix(a.Automation.ID, StackAutomation)
}

// AutomationRef names the automation behind an automation-token request.
type AutomationRef struct {
	ID   string
	Name string
	// WorkspaceID is the workspace the automation belongs to; a shipped default is held to it (ADR 0095).
	WorkspaceID string
}

type actorKey struct{}

// WithActor attaches an actor to ctx.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFromCtx returns the acting actor, or zero when none is attached.
func ActorFromCtx(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// ActorID is the acting actor's id, empty when none is attached. A view-as answers the member viewed, a token its person.
func ActorID(ctx context.Context) string {
	a, _ := ActorFromCtx(ctx)
	return a.ID
}

type readOnlyKey struct{}

// WithReadOnly marks a request that may change nothing: the store refuses it every write, whoever its actor becomes on
// the way (ADR 0500).
func WithReadOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, readOnlyKey{}, true)
}

// ReadOnly reports a request WithReadOnly marked.
func ReadOnly(ctx context.Context) bool {
	readOnly, _ := ctx.Value(readOnlyKey{}).(bool)
	return readOnly
}

// InView reports a request from someone viewing Nexul as another member (ADR 0160): what only that member may see, such
// as a message they have not sent, is answered as if they had none.
func InView(ctx context.Context) bool {
	a, _ := ActorFromCtx(ctx)
	return a.Viewer != nil
}

// IsSelf reports that the caller is userID themselves, not someone viewing as them, whose id matches too. A read that
// leaves something to its owner alone asks it in place of comparing ids.
func IsSelf(ctx context.Context, userID string) bool {
	a, ok := ActorFromCtx(ctx)
	return ok && userID != "" && a.ID == userID && a.Viewer == nil
}

// OnOwnDevice reports a person signed in to a device as themselves: never a token, a grant, an automation, a view-as
// or a call over MCP.
func (a Actor) OnOwnDevice() bool {
	return a.Session && !a.MCP && a.Grant == "" && a.Viewer == nil && a.Automation == nil
}

// OwnDevice is a request from a person signed in to a device as themselves, and the proof of it: a use-case that means
// that person decided takes it where others take a context, so no caller holding only a token reaches it (ADR 0309).
type OwnDevice struct{ ctx context.Context }

// OwnDeviceFrom narrows ctx to its person on their own device; false for a token, a grant, an automation, a view-as,
// a call over MCP, a credential held to projects and the server's own work. Only httpx.OwnDevice calls it, for a handler.
func OwnDeviceFrom(ctx context.Context) (OwnDevice, bool) {
	if a, _ := ActorFromCtx(ctx); a.ID == "" || len(a.Projects) > 0 || !a.OnOwnDevice() {
		return OwnDevice{}, false
	}
	return OwnDevice{ctx: ctx}, true
}

// Context is the request the proof was made from. The zero value has none and panics, so a proof nobody made does nothing.
func (o OwnDevice) Context() context.Context {
	if o.ctx == nil {
		panic("identity: an OwnDevice that OwnDeviceFrom did not make")
	}
	return o.ctx
}

// Lacks is the first of scopes a credential narrowed by Scopes does not hold, so it hands out nothing wider than
// itself; "" when it holds them all or is not narrowed.
func (a Actor) Lacks(scopes []string) string {
	if a.Scopes == nil {
		return ""
	}
	for _, s := range scopes {
		if !slices.Contains(a.Scopes, s) {
			return s
		}
	}
	return ""
}

// Withholds reports that the token of a request was not given action, whatever its person may do. A token from before ADR
// 0599 is held by its routes alone, and so is a stack's, whose few routes each name what they take (ADR 0520).
func (a Actor) Withholds(action string) bool {
	return a.Narrowed() && !slices.Contains(a.Scopes, action)
}

// Narrowed reports a token that holds only what its scopes name, so none of what its person is without a permission: the
// Owner, or whose computer it is.
func (a Actor) Narrowed() bool {
	return a.Scopes != nil && !a.IsStack() && !slices.Contains(a.Scopes, ScopesAsBefore)
}

// Internal reports a call the server makes on its own behalf (event consumers, workers): every adapter attaches
// an actor, so a context without one has no person asking.
func Internal(ctx context.Context) bool {
	_, ok := ActorFromCtx(ctx)
	return !ok
}

type userIDKey struct{}

// WithUserID attaches the id of the user a gateway request acts for, the one key every domain's handlers read.
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDKey{}, userID)
}

// UserID returns the id WithUserID attached, or "" when none is: over MCP and on some routes, so only a handler whose routes
// attach it reads it. A use-case asks ActorFromCtx.
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(userIDKey{}).(string)
	return id
}

type trailKey struct{}

// WithTrail marks ctx as the work of the play run trailID, so a token minted for it records the run (ADR 0257).
func WithTrail(ctx context.Context, trailID string) context.Context {
	return context.WithValue(ctx, trailKey{}, trailID)
}

// Trail returns the play run WithTrail named, or "" outside one.
func Trail(ctx context.Context) string {
	id, _ := ctx.Value(trailKey{}).(string)
	return id
}

type memoryWritesKey struct{}

// WithMemoryWrites says whether the play run ctx works for may write memories, for the token minted for it (ADR 0340).
func WithMemoryWrites(ctx context.Context, allowed bool) context.Context {
	return context.WithValue(ctx, memoryWritesKey{}, allowed)
}

// MemoryWrites returns what WithMemoryWrites said, false outside a run.
func MemoryWrites(ctx context.Context) bool {
	allowed, _ := ctx.Value(memoryWritesKey{}).(bool)
	return allowed
}

type outsideToolsKey struct{}

// WithOutsideTools marks a run whose play lists outside MCP servers: it reaches Nexul on a token of its own, which is
// how a call names its run (ADR 0530).
func WithOutsideTools(ctx context.Context, has bool) context.Context {
	return context.WithValue(ctx, outsideToolsKey{}, has)
}

// OutsideTools reports such a run.
func OutsideTools(ctx context.Context) bool {
	has, _ := ctx.Value(outsideToolsKey{}).(bool)
	return has
}
