package storage

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

// subjectTypes is every SubjectType constant workspace declares, read from its source so a new one cannot be missed.
func subjectTypes(t *testing.T) []workspace.SubjectType {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../../workspace/model.go", nil, 0)
	require.NoError(t, err)
	var out []workspace.SubjectType
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if kind, ok := spec.Type.(*ast.Ident); ok && kind.Name == "SubjectType" {
			value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			require.NoError(t, err)
			out = append(out, workspace.SubjectType(value))
		}
		return true
	})
	require.NotEmpty(t, out)
	return out
}

// A kind of subject nobody mapped would show its notices, titles included, to someone who lost the project.
func TestNoticeProjects_NamesEverySubjectType(t *testing.T) {
	t.Parallel()
	var mapped []workspace.SubjectType
	for _, s := range noticeProjects {
		mapped = append(mapped, s.subject)
	}
	assert.ElementsMatch(t, subjectTypes(t), mapped, "say in noticeProjects which project each kind of notice is about, or \"\" for none")
}

// A notice whose subject is the project itself leaves the inbox and the mail with the project, and counts under it.
func TestNotice_AboutAProjectTheReaderLost_IsHidden(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "alice")
	seedProject(t, s, "p-hidden", "workspace-default", "HID")
	var rows []*workspace.Notification
	for _, s := range noticeProjects {
		if s.project != "n.subject_id" {
			continue
		}
		n := newTestNotification("n-"+string(s.subject), "u1", false)
		n.WorkspaceID, n.SubjectType, n.SubjectID = "workspace-default", s.subject, "p-hidden"
		rows = append(rows, n)
	}
	require.NoError(t, s.Notifications.CreateMany(ctx, rows))
	shown := func(projectIDs ...string) (inbox, mailed int) {
		_, inbox, err := s.Notifications.Page(ctx, "u1", workspace.InboxFilter{}, &permissions.InboxReach{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: projectIDs, Memories: projectIDs}, paging.Window{Limit: 50})
		require.NoError(t, err)
		items, err := s.Email.MissedItems(ctx, email.StoredPreference{UserID: "u1", Level: email.LevelAll, MailedThrough: time.Unix(0, 0)},
			permissions.InboxReach{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: projectIDs, Memories: projectIDs}, 50)
		require.NoError(t, err)
		return inbox, len(items)
	}

	inbox, mailed := shown("project-general")
	assert.Zero(t, inbox)
	assert.Zero(t, mailed)
	inbox, mailed = shown("project-general", "p-hidden")
	assert.Equal(t, len(rows), inbox, "access given back brings them back")
	assert.Equal(t, len(rows), mailed)
	for projectID, want := range map[string]map[string]int{"project-general": {}, "p-hidden": {"workspace-default": len(rows)}} {
		unread, err := s.Notifications.UnreadByWorkspace(ctx, "u1", "", &permissions.InboxReach{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: []string{projectID}, Memories: []string{projectID}})
		require.NoError(t, err)
		assert.Equal(t, want, unread)
	}
}
