package access

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/identity"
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
