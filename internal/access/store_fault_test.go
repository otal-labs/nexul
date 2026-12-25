package access

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Told as a refusal, a database fault reads as a project, a doc or a page that is gone.
func TestChecks_AMembershipThatCannotBeRead_IsAFaultNotARefusal(t *testing.T) {
	for name, check := range map[string]func(context.Context, *Service) error{
		"a workspace": func(ctx context.Context, s *Service) error { return s.Require(ctx, "ws", permissions.ChatWrite) },
		"a project": func(ctx context.Context, s *Service) error {
			return s.RequireProject(ctx, "p-open", permissions.TicketsRead)
		},
		"a stack": func(ctx context.Context, s *Service) error {
			return s.RequireStack(ctx, "p-open", "st-1", permissions.StacksRead)
		},
		"an instance area": func(ctx context.Context, s *Service) error { return s.RequireAnywhere(ctx, permissions.TopologyRead) },
		"a doc": func(ctx context.Context, s *Service) error {
			_, err := s.Can(ctx, "team", "d-open", permissions.DocsRead)
			return err
		},
		"a list of projects": func(ctx context.Context, s *Service) error {
			_, err := s.ProjectsWith(ctx, "team", "ws", permissions.TicketsRead)
			return err
		},
		"a list of workspaces": func(ctx context.Context, s *Service) error {
			_, err := s.WorkspacesWith(ctx, permissions.ChatWrite)
			return err
		},
		"a project's rules": func(ctx context.Context, s *Service) error {
			_, err := s.ListRules(ctx, "team", "project", "p-open")
			return err
		},
		"an answer explained": func(ctx context.Context, s *Service) error {
			_, _, err := s.Decide(ctx, "team", "project", "p-open", permissions.TicketsRead)
			return err
		},
		"your access explained": func(ctx context.Context, s *Service) error {
			_, err := s.Explain(ctx, "team", "doc", "d-open", "")
			return err
		},
		"a role's access explained": func(ctx context.Context, s *Service) error {
			_, err := s.ExplainRole(ctx, "team", "doc", "d-open", "role-team")
			return err
		},
		"posting in a channel": func(ctx context.Context, s *Service) error { return s.ChannelPost(ctx, "team", "ws", "c-general") },
		"the Access page": func(ctx context.Context, s *Service) error {
			_, err := s.Grid(ctx, "team", "ws")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := projectsFixture(t)
			s.SetRoles(&flakyRoles{fakeRoles: newFakeRoles(), failing: true})
			err := check(identity.WithActor(t.Context(), identity.Actor{ID: "team"}), s)
			require.ErrorContains(t, err, "database is locked")
			assert.False(t, permissions.Refused(err), "a fault told as a refusal: %v", err)
		})
	}
}

// A doc's place says who is in its project and whether it is in the trash. Without it, a rule left on the doc would open
// it to someone since taken off the project.
func TestDocChecks_APlaceThatCannotBeRead_OpensNothingAndIsLoggedOnce(t *testing.T) {
	s, repo := projectsFixture(t)
	setOverwrite(repo, "doc", "d-hidden", "client", permissions.SetOf(permissions.DocsRead))
	require.False(t, s.HasPermission(t.Context(), "client", "ws", permissions.DocsRead, "doc", "d-hidden"), "not in its project")

	s.SetDocWorkspaces(&fakeDocWorkspace{err: errors.New("database is locked")})
	var logs bytes.Buffer
	ctx := logging.CtxWithLogger(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)))
	assert.False(t, s.CanDocs(ctx, "client", "", []string{"d-hidden"}, permissions.DocsRead)["d-hidden"])
	assert.Equal(t, 1, strings.Count(logs.String(), "database is locked"), logs.String())

	logs.Reset()
	held, err := s.Can(ctx, "client", "d-hidden", permissions.DocsRead)
	require.ErrorContains(t, err, "database is locked")
	assert.False(t, held)
	assert.Empty(t, logs.String(), "the caller is told, and logs it")

	for name, explain := range map[string]func() (*Explanation, error){
		"a person": func() (*Explanation, error) { return s.Explain(ctx, "client", "doc", "d-hidden", "") },
		"a role":   func() (*Explanation, error) { return s.ExplainRole(ctx, "client", "doc", "d-hidden", "role-client") },
	} {
		_, err := explain()
		require.ErrorContains(t, err, "database is locked", name)
		assert.False(t, permissions.Refused(err), "%s: %v", name, err)
	}
}

func TestManagesRules_WhileAccessCannotBeRead_IsANoWithOneLogLine(t *testing.T) {
	s, _ := projectsFixture(t)
	s.SetRoles(&flakyRoles{fakeRoles: newFakeRoles(), failing: true})
	var logs bytes.Buffer
	ctx := logging.CtxWithLogger(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)))
	assert.False(t, s.ManagesRules(ctx, "team", "project", "p-open"))
	assert.Equal(t, 1, strings.Count(logs.String(), "database is locked"), logs.String())
}
