package workspace

import (
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestNotificationList_WhateverASubjectIsCalled_StandsBetweenFreshMarkers: a notification quotes a ticket's or a
// memory's title, which a stranger or an agent may have written.
func TestNotificationList_WhateverASubjectIsCalled_StandsBetweenFreshMarkers(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		repo := newFakeNotifRepo()
		n := mkNotif("n1", "u1")
		n.SubjectTitle = fencetest.Text(rt, "title")
		repo.create(t, n)
		out, err := callNotificationTool(notifAs("u1"), t, newTestNotifService(repo, newFakeNotifUsers()), "notification_list", `{}`)
		require.NoError(rt, err)
		fencetest.Between(rt, out.(titledPage).Items[0].SubjectTitle, n.SubjectTitle)
	})
}
