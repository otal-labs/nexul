package permissions

import (
	"context"
	"errors"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// Ungated answers a check when a use-case has no gate wired: the server's own calls (no actor) pass and a
// person's call is refused, so a wiring slip fails closed.
func Ungated(ctx context.Context) error {
	if _, ok := identity.ActorFromCtx(ctx); !ok {
		return nil
	}
	return fmt.Errorf("%w: no permission gate wired", apperrs.ErrForbidden)
}

// RequireGiven refuses userID's own scoped token that was not given action, where the use-case asks the person for none: a
// direct message, a file in a conversation (ADR 0599). Any other caller passes.
func RequireGiven(ctx context.Context, userID string, action Action) error {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID != userID || !actor.Withholds(string(action)) {
		return nil
	}
	return fmt.Errorf("%w: %s required, and this token was not given it", apperrs.ErrForbidden, action)
}

// Refused reports a gate's answer that drops an item from a list rather than failing it.
func Refused(err error) bool {
	return errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrNotFound)
}

// Filter keeps the items whose scope passes check, asking once per scope; a refusal drops the item, any other
// error fails the whole list.
func Filter[T any](items []T, scope func(T) string, check func(scope string) error) ([]T, error) {
	allowed := map[string]bool{}
	out := make([]T, 0, len(items))
	for _, item := range items {
		key := scope(item)
		ok, seen := allowed[key]
		if !seen {
			err := check(key)
			if err != nil && !Refused(err) {
				return nil, err
			}
			ok = err == nil
			allowed[key] = ok
		}
		if ok {
			out = append(out, item)
		}
	}
	return out, nil
}

// RequireHeld refuses a grant carrying an action its giver does not hold, so nobody hands out more than they have
// (ADR 0088). held is the giver's own grid in the workspace the grant lands in; an Owner's is every action.
// An action the catalog no longer has, which an old role may still store, gives nothing and is asked of nobody.
func RequireHeld(grant, held Set) error {
	var missing Set
	for _, action := range grant {
		if known[action] && !held.Has(action) {
			missing = append(missing, action)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return NotHeldError{Missing: missing}
}

// NotHeldError is RequireHeld's refusal, with the actions the giver does not hold.
type NotHeldError struct{ Missing Set }

func (e NotHeldError) Error() string {
	msg := fmt.Sprintf("%s: you can only grant permissions you hold yourself; you lack %s", apperrs.ErrForbidden, e.Missing)
	if !slices.ContainsFunc(e.Missing, func(a Action) bool { return slices.Contains(MachineActions, a) }) {
		return msg
	}
	return msg + "; a machine's permission is yours to give only while no machine denies it to you, one you can't see included"
}

func (e NotHeldError) Unwrap() error { return apperrs.ErrForbidden }

// RuleNotHeldError refuses giving or taking a role over one of its rules: the action, and the kind of thing the rule is
// on, never the thing.
type RuleNotHeldError struct {
	Action Action
	On     string
	Denies bool
}

func (e RuleNotHeldError) Error() string {
	verb := "allows"
	if e.Denies {
		verb = "denies"
	}
	return fmt.Sprintf("%s: a rule of this role %s %s on %s, and you don't hold it there", apperrs.ErrForbidden, verb, e.Action, e.On)
}

func (e RuleNotHeldError) Unwrap() error { return apperrs.ErrForbidden }

// DocReach is what a doc list filters by in SQL: the projects an action holds in, and the folders and docs that turn it.
type DocReach struct {
	ProjectIDs     []string
	AllowedFolders []string
	DeniedFolders  []string
	Allowed        []string
	Denied         []string
}

// StackReach is what a stack or deploy list filters by in SQL: the projects an action holds in, and the stacks whose
// own rules turn it, each a base stack whose branch deployments follow it.
type StackReach struct {
	ProjectIDs []string
	Allowed    []string
	Denied     []string
}

// InboxReach is what a person's inbox may show, filtered by in SQL: notices from the workspaces they still belong to, those
// about a project only for the projects they may open, and those naming a ticket, doc, memory or stack only for the ones they
// may read. Tickets and Memories are the projects they read them in.
type InboxReach struct {
	WorkspaceIDs []string
	ProjectIDs   []string
	Tickets      []string
	Memories     []string
	Docs         DocReach
	Stacks       StackReach
}
