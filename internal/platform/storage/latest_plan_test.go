package storage

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// shippedQuery is a named query of file as sqlc ships it, without its comments.
func shippedQuery(t *testing.T, file, name string) string {
	t.Helper()
	raw, err := os.ReadFile("queries/" + file)
	require.NoError(t, err)
	_, block, ok := strings.Cut(string(raw), "-- name: "+name+" :many\n")
	require.True(t, ok)
	var lines []string
	for _, line := range strings.Split(block, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines = append(lines, line)
		}
	}
	query, _, _ := strings.Cut(strings.Join(lines, "\n"), ";")
	return strings.NewReplacer("sqlc.arg(conversations)", "?", "sqlc.arg(stacks)", "?", "sqlc.embed(d)", "d.*").Replace(query)
}

func TestLatestPerRow_StepsBackOnAnIndex(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for name, tt := range map[string]struct{ file, index string }{
		"ListLastMessages":  {"chat.sql", "idx_messages_conversation (conversation_id=?)"},
		"ListLatestDeploys": {"deploys.sql", "idx_deploys_stack_created (stack_id=?)"},
	} {
		plan := queryPlan(t, s.db, shippedQuery(t, tt.file, name), `["one"]`)
		t.Log(name, plan)
		assert.Contains(t, plan, tt.index, name)
		assert.NotContains(t, plan, "B-TREE", name)
		assert.NotContains(t, plan, "SCAN l", name)
		assert.NotContains(t, plan, "SCAN m", name)
		assert.NotContains(t, plan, "SCAN d", name)
	}
}

func TestChatRepo_LastMessages_BreakATieAsTheThreadDoes(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	_, err := s.db.Exec(`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES
    ('c-1', 'workspace-default', 'channel', 'one', 'u-1', 1, 1), ('c-2', 'workspace-default', 'channel', 'two', 'u-1', 1, 1);
INSERT INTO messages (id, conversation_id, author_id, author_kind, author_name, body, mentions, created_at, updated_at, deleted_at) VALUES
    ('m-z', 'c-1', 'u-1', 'user', NULL, 'first', '[]', 5, 5, NULL), ('m-a', 'c-1', 'gh-7', 'external', 'Alice', 'second', '[]', 5, 5, NULL),
    ('m-gone', 'c-1', 'u-1', 'user', NULL, 'deleted', '[]', 9, 9, 9), ('m-only', 'c-2', 'u-1', 'user', NULL, 'deleted', '[]', 9, 9, 9)`)
	require.NoError(t, err)

	got, err := s.Chat.LastMessages(t.Context(), []string{"c-1", "c-2", "c-none"})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, []string{"second", "gh-7", "external", "Alice"}, []string{got["c-1"].Body, got["c-1"].AuthorID, string(got["c-1"].AuthorKind), got["c-1"].AuthorName})
}
