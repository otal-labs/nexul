package access

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// scopeOf is the projects a project-scoped token holds a check about its own person to (ADR 0249): nil for any other
// request, and for a check about someone else, such as who a notice reaches, which the token says nothing about.
func scopeOf(ctx context.Context, userID string) []string {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || userID == "" || actor.ID != userID || len(actor.Projects) == 0 {
		return nil
	}
	return actor.Projects
}

// scoped reports a check about the person of a project-scoped token, which holds nothing outside its projects: no
// workspace-wide or instance-wide action, no machine, and no computer.
func scoped(ctx context.Context, userID string) bool {
	return scopeOf(ctx, userID) != nil
}

// withheld is whether the token behind a check about its own person was not given action (ADR 0599): what is off the grid,
// such as opening a project, no token is given and none lacks, and every member reads a channel until a rule denies it.
func withheld(ctx context.Context, userID string, action permissions.Action) bool {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID != userID || ctx.Value(peopleKey{}) != nil || action == permissions.ChannelsRead || !actor.Withholds(string(action)) {
		return false
	}
	_, onGrid := permissions.ParseAction(string(action))
	return onGrid
}

// narrowed reports a check about the person of a token held to its scopes, which name no Owner and no computer (ADR 0599).
func narrowed(ctx context.Context, userID string) bool {
	actor, ok := identity.ActorFromCtx(ctx)
	return ok && userID != "" && actor.ID == userID && ctx.Value(peopleKey{}) == nil && actor.Narrowed()
}

type peopleKey struct{}

// asPeople is ctx for a question about who people are, not about what the caller's token may do, such as whom a notice
// reaches: no scope answers it.
func asPeople(ctx context.Context) context.Context { return context.WithValue(ctx, peopleKey{}, true) }

// OwnsInstance is IsInstanceOwner whatever token asks, for an event the Owner alone is told of: the scope the event takes
// has already held the token (ADR 0599).
func (s *Service) OwnsInstance(ctx context.Context, userID string) (bool, error) {
	return s.IsInstanceOwner(asPeople(ctx), userID)
}

// PersonHolds is HoldsAnywhere whatever token asks, for whether someone may still do what they asked for earlier.
func (s *Service) PersonHolds(ctx context.Context, userID string, action permissions.Action) (bool, error) {
	return s.HoldsAnywhere(asPeople(ctx), userID, action)
}

// SourceToken is an action the caller's own token was not given.
const SourceToken = "token"

func tokenSource(userID string) Source {
	return Source{Kind: SourceToken, TargetType: TargetPerson, TargetID: userID, State: StateDeny}
}
