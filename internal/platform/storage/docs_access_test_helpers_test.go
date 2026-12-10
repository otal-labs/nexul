package storage_test

import (
	"context"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// allowAll is a permissive docs.AccessChecker for storage integration tests
// that exercise repo + use-case wiring rather than permission behavior.
type allowAll struct{}

func (allowAll) Can(context.Context, string, string, permissions.Action) (bool, error) {
	return true, nil
}

func (allowAll) CanDocs(_ context.Context, _, _ string, docIDs []string, _ permissions.Action) map[string]bool {
	out := make(map[string]bool, len(docIDs))
	for _, id := range docIDs {
		out[id] = true
	}
	return out
}

func (allowAll) GrantCreator(context.Context, string, string) error {
	return nil
}

func (allowAll) RefuseDoc(context.Context, string, string, permissions.Action) error {
	return apperrs.ErrForbidden
}

func (allowAll) CanBeforeTrash(context.Context, string, string, permissions.Action) bool { return true }

// actorCtx returns a context carrying a fixed actor for use-case calls.
func actorCtx() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "tester"})
}

func (allowAll) RequireProject(context.Context, string, permissions.Action) error {
	return nil
}

func (allowAll) DocsWith(context.Context, string, string, permissions.Action) (permissions.DocReach, error) {
	return permissions.DocReach{ProjectIDs: []string{"project-general"}}, nil
}

func (allowAll) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (allowAll) Require(context.Context, string, permissions.Action) error { return nil }

func (allowAll) CallerProjectsIn(context.Context, string, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}
