package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestInbox_WhatIsTakenFromItsReader_IsNamedAgainAndUnreadOnceItIsBack: mostly the project stays open to the reader, so the read
// of the thing itself decides, in the list, the badge and the tool alike, and marking all read leaves alone what they can't see.
func TestInbox_WhatIsTakenFromItsReader_IsNamedAgainAndUnreadOnceItIsBack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	doc, err := f.store.Docs.GetByID(t.Context(), f.doc)
	require.NoError(t, err)
	now := time.Now()
	var notices []*workspace.Notification
	for _, n := range []*workspace.Notification{
		{ID: "about the doc", Kind: workspace.KindDocUpdated, SubjectType: workspace.SubjectDoc, SubjectID: f.doc, SubjectTitle: "Acme merger"},
		{ID: "about the ticket", Kind: workspace.KindTicketAssigned, SubjectType: workspace.SubjectTicket, SubjectID: f.ticket.ID, SubjectTitle: "Tell nobody of the merger"},
		{ID: "about the memory", Kind: workspace.KindMemoryUpdated, SubjectType: workspace.SubjectMemory, SubjectID: "mem-1", SubjectTitle: "Merger terms v2"},
		{ID: "about the stack", Kind: workspace.KindServiceStopped, SubjectType: workspace.SubjectStack, SubjectID: f.stack, SubjectTitle: "api crashed on acme-merger"},
	} {
		n.UserID, n.WorkspaceID, n.CreatedAt = uReader, wsDefault, now
		notices = append(notices, n)
	}
	require.NoError(t, f.store.Memories.Create(t.Context(), &memories.Memory{ID: "mem-1", WorkspaceID: wsDefault, ProjectID: pGeneral, Title: "Merger terms", CreatedAt: now, UpdatedAt: now}, ""))
	require.NoError(t, f.store.Notifications.CreateMany(t.Context(), notices))
	routes := workspace.NewNotificationHandler(f.svc.notifSvc, func(*http.Request) string { return uReader }).Routes()
	list := tool(t, workspace.NotificationMCPTools(f.svc.notifSvc), "notification_list")
	named := func() []string {
		t.Helper()
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequestWithContext(signedIn(uReader), http.MethodGet, "/api/notifications", http.NoBody))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var ids []string
		for _, n := range decodeBody[[]workspace.Notification](t, rec) {
			ids = append(ids, n.ID)
		}
		rec = httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequestWithContext(signedIn(uReader), http.MethodGet, "/api/notifications/unread-count", http.NoBody))
		assert.Equal(t, len(ids), decodeBody[struct{ Count int }](t, rec).Count, "the badge counts what the list holds")
		res, err := list.Call(signedIn(uReader), json.RawMessage(`{}`))
		require.NoError(t, err)
		page, err := json.Marshal(res)
		require.NoError(t, err)
		for _, n := range notices {
			assert.Equal(t, slices.Contains(ids, n.ID), strings.Contains(string(page), n.SubjectTitle), "the tool names what the list does: %s", n.SubjectTitle)
		}
		return ids
	}
	unread := func() (ids []string) {
		t.Helper()
		ns, _, err := f.svc.notifSvc.Page(t.Context(), uReader, workspace.InboxFilter{UnreadOnly: true}, paging.Window{Limit: 50})
		require.NoError(t, err)
		for _, n := range ns {
			ids = append(ids, n.ID)
		}
		return ids
	}
	all := []string{"about the doc", "about the memory", "about the stack", "about the ticket"}
	require.ElementsMatch(t, all, named())
	for name, rule := range map[string]struct {
		on, id string
		deny   permissions.Action
		hidden []string
	}{
		"a rule on the doc":            {"doc", f.doc, permissions.DocsRead, []string{"about the doc"}},
		"a rule on its folder":         {"folder", doc.FolderID, permissions.DocsRead, []string{"about the doc"}},
		"a rule on the stack":          {"stack", f.stack, permissions.StacksRead, []string{"about the stack"}},
		"the project's tickets":        {"project", pGeneral, permissions.TicketsRead, []string{"about the ticket"}},
		"the project's memories":       {"project", pGeneral, permissions.MemoriesRead, []string{"about the memory"}},
		"the project and all it holds": {"project", pGeneral, permissions.ProjectsOpen, all},
	} {
		require.NoError(t, f.store.Access.Set(t.Context(), rule.on, rule.id, uReader, nil, grant(string(rule.deny))), name)
		left := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return slices.Contains(rule.hidden, id) })
		assert.ElementsMatch(t, left, named(), name)
		require.NoError(t, f.svc.notifSvc.MarkAllRead(t.Context(), uReader, ""), name)
		assert.Empty(t, unread(), name)

		allow := permissions.Set(nil)
		if rule.deny == permissions.ProjectsOpen {
			allow = grant(string(permissions.ProjectsOpen))
		}
		require.NoError(t, f.store.Access.Set(t.Context(), rule.on, rule.id, uReader, allow, nil), name)
		assert.ElementsMatch(t, rule.hidden, unread(), "%s, given back: news the reader never saw", name)
		for _, id := range left {
			require.NoError(t, f.svc.notifSvc.MarkUnread(t.Context(), uReader, id))
		}
		assert.ElementsMatch(t, all, named(), "%s, given back", name)
	}
}
