package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestMissedItems_LeavesOutAnAgentsAsk: an ask waits chat.AskTimeout for its member and an unread notice waits
// email.MissedDelay to be mailed, so a mail about an ask could only ever say "agree within 15 minutes" once it can't.
func TestMissedItems_LeavesOutAnAgentsAsk(t *testing.T) {
	t.Parallel()
	require.GreaterOrEqual(t, email.MissedDelay, chat.AskTimeout)
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "alice")
	ask := newTestNotification("n-ask", "u1", false)
	ask.WorkspaceID, ask.Kind, ask.SubjectType, ask.SubjectID = "workspace-default", workspace.KindAgentAsked, workspace.SubjectConversation, "c-1"
	other := newTestNotification("n-other", "u1", false)
	other.WorkspaceID, other.Kind, other.SubjectType, other.SubjectID = "workspace-default", workspace.KindPlayRunWaiting, workspace.SubjectInterview, "project-general"
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{ask, other}))

	items, err := s.Email.MissedItems(ctx, email.StoredPreference{UserID: "u1", Level: email.LevelAll, MailedThrough: time.Unix(0, 0)},
		permissions.InboxReach{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: []string{"project-general"}}, 50)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, string(workspace.KindPlayRunWaiting), items[0].Kind)
}
