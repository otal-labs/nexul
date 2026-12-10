package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestSecretFindingsNotice_FollowsItsProjectAndIsNeverMailed: a secret finding's notice leaves the inbox of a reader
// who lost its project, and the missed-items mail at level all leaves it out while still mailing another unread kind.
func TestSecretFindingsNotice_FollowsItsProjectAndIsNeverMailed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "alice")
	seedProject(t, s, "p-hidden", "workspace-default", "HID")
	var rows []*workspace.Notification
	for _, id := range []string{"project-general", "p-hidden"} {
		n := newTestNotification("n-"+id, "u1", false)
		n.WorkspaceID, n.Kind, n.SubjectType, n.SubjectID = "workspace-default", workspace.KindSecretsFound, workspace.SubjectSecretFindings, id
		rows = append(rows, n)
	}
	other := newTestNotification("n-other", "u1", false)
	other.WorkspaceID, other.Kind, other.SubjectType, other.SubjectID = "workspace-default", workspace.KindPlayRunWaiting, workspace.SubjectInterview, "project-general"
	require.NoError(t, s.Notifications.CreateMany(ctx, append(rows, other)))

	scope := &workspace.InboxScope{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: []string{"project-general"}}
	ns, _, err := s.Notifications.Page(ctx, "u1", workspace.InboxFilter{}, scope, paging.Window{Limit: 10})
	require.NoError(t, err)
	var shown []string
	for _, n := range ns {
		if n.Kind == workspace.KindSecretsFound {
			shown = append(shown, n.ProjectID)
		}
	}
	assert.Equal(t, []string{"project-general"}, shown, "the notice of a project the reader cannot open is left out")
	unread, err := s.Notifications.UnreadByProject(ctx, "u1", "")
	require.NoError(t, err)
	byProject := map[string]int{}
	for _, g := range unread {
		byProject[g.ProjectID] += g.Unread
	}
	assert.Equal(t, map[string]int{"project-general": 2, "p-hidden": 1}, byProject, "each notice counts under its own project")

	items, err := s.Email.MissedItems(ctx, email.StoredPreference{UserID: "u1", Level: email.LevelAll, MailedThrough: time.Unix(0, 0)},
		email.Scope{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: []string{"project-general", "p-hidden"}}, 50)
	require.NoError(t, err)
	require.Len(t, items, 1, "only the other kind is mailed")
	assert.NotEqual(t, string(workspace.KindSecretsFound), items[0].Kind)
}
