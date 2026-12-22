package storage_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/workspace"
)

// Each background runner picks its work through one repo read, so that read is where an archive must hide it.
func TestArchivedWorkspace_BackgroundReadsFindNothingUntilRestored(t *testing.T) {
	const workspaceID = "workspace-default"
	ctx := actorCtx()
	db := newDB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := docs.NewService(s.Docs, allowAll{}, nil)
	_, _, err := s.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-alice", Provider: auth.ProviderGitHub, ProviderUserID: "u-alice", Login: "alice"})
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at, agent_thread_id)
		VALUES ('conv-1', ?, 'channel', 'general', 'u-alice', 1, 1, 'thread-1')`, workspaceID)
	require.NoError(t, err)
	stack := &deploy.Stack{
		ID: "stack-api", ProjectID: testutil.GeneralProjectID, Name: "api", Slug: "api", Machine: "m1", Strategy: deploy.StrategyRun,
		BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "api", Dockerfile: "Dockerfile"},
		CreatedAt:   time.Now(), UpdatedAt: time.Now(),
	}
	require.NoError(t, s.Stacks.Create(ctx, stack))
	require.NoError(t, s.Projects.AddRepo(ctx, testutil.GeneralProjectID, workspace.RepoRef{Owner: "acme", Name: "api", FullName: "acme/api"}))
	for _, insert := range []string{
		`INSERT INTO github_issue_sync (project_id, owner, repo, label, mode, enabled) VALUES (?, 'acme', 'api', 'nexul', 'label', 1)`,
		`INSERT INTO secret_scans (project_id, owner, repo, enabled, changed_by, changed_at) VALUES (?, 'acme', 'api', 1, 'u-alice', 1)`,
		`INSERT INTO docs_git_mirrors (project_id, repository, path, enabled, updated_by, updated_at) VALUES (?, 'acme/api', 'docs', 1, 'u-alice', 1)`,
		`INSERT INTO stack_syncs (project_id, owner, repo, path, enabled, enabled_by, updated_at, asked) VALUES (?, 'acme', 'api', 'nexul.yml', 1, 'u-alice', 1, 1)`,
	} {
		_, err := db.Exec(insert, testutil.GeneralProjectID)
		require.NoError(t, err)
	}
	// one is 1 for a repository's setting read, 0 for none.
	one := func(t *testing.T, err error) int {
		if errors.Is(err, apperrs.ErrNotFound) {
			return 0
		}
		require.NoError(t, err)
		return 1
	}

	runners := []struct {
		name string
		// found runs the runner's read once and counts what it would act on.
		found func(t *testing.T) int
	}{
		{"branch deploys on a push to the repo", func(t *testing.T) int {
			got, err := s.Stacks.ListByBuildRepo(ctx, "acme", "api")
			require.NoError(t, err)
			return len(got)
		}},
		{"a GitHub issue's webhook", func(t *testing.T) int {
			_, err := s.IssueSync.GetSync(ctx, "acme", "api")
			return one(t, err)
		}},
		{"the GitHub issue sweep", func(t *testing.T) int {
			got, err := s.IssueSync.ListEnabledSyncs(ctx)
			require.NoError(t, err)
			return len(got)
		}},
		{"the secret scan of a push", func(t *testing.T) int {
			_, err := s.SecretScans.GetSetting(ctx, "acme", "api")
			return one(t, err)
		}},
		{"the docs mirror", func(t *testing.T) int {
			got, err := s.Docs.EnabledMirrors(ctx)
			require.NoError(t, err)
			return len(got)
		}},
		{"comparing stacks with their file", func(t *testing.T) int {
			got, err := s.StackSyncs.Waiting(ctx)
			require.NoError(t, err)
			return len(got)
		}},
		{"following a harness thread", func(t *testing.T) int {
			_, err := s.Chat.GetConversationByAgentThread(ctx, "thread-1")
			if err != nil {
				return 0
			}
			return 1
		}},
		{"a doc edit settling into doc.settled", func(t *testing.T) int {
			d, err := svc.Create(ctx, testutil.GeneralProjectID, "Spec", "draft")
			require.NoError(t, err)
			var settled []docs.SettledEvent
			require.NoError(t, s.Docs.SettleDue(ctx, time.Now().Add(docs.SettleWindow+time.Minute), func(e []docs.SettledEvent) []eventbus.OutboxEvent {
				settled = e
				out := make([]eventbus.OutboxEvent, 0, len(e))
				for _, ev := range e {
					out = append(out, eventbus.OutboxEvent{ID: ids.New(), Topic: docs.TopicSettled, Payload: ev})
				}
				return out
			}))
			for _, e := range settled {
				assert.Equal(t, d.ID, e.Doc.ID)
			}
			return len(settled)
		}},
	}
	setArchived := func(archived bool) {
		var at *time.Time
		if archived {
			now := time.Now()
			at = &now
		}
		require.NoError(t, s.Workspaces.SetArchived(ctx, workspaceID, at, time.Now()))
	}
	for _, r := range runners {
		t.Run(r.name, func(t *testing.T) {
			require.Equal(t, 1, r.found(t), "a live workspace is read")
			setArchived(true)
			assert.Zero(t, r.found(t), "an archived workspace is not")
			setArchived(false)
			assert.Equal(t, 1, r.found(t), "a restored one is read again")
		})
	}
}
