package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// A ticket's thread is in the ticket's workspace, whoever opened it and wherever the ticket has moved since: that is
// what picks the automations and webhooks its messages reach, and the chat list that shows it.
func TestTicketThread_IsInItsTicketsWorkspace(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	owner := signedIn(uOwner)
	globex, err := f.svc.tenancySvc.Create(owner, uOwner, "Globex")
	require.NoError(t, err)
	shop, err := f.svc.workspaceSvc.Create(owner, globex.ID, "Shop", "SHOP", "")
	require.NoError(t, err)

	requireIn := func(t *testing.T, workspaceID, ticketID string) {
		t.Helper()
		thread, err := f.svc.chatSvc.ExistingThread(owner, chat.KindTicketThread, ticketID, uOwner)
		require.NoError(t, err)
		assert.Equal(t, workspaceID, thread.WorkspaceID)
		reached, err := f.store.EventWorkspaces.OfConversation(owner, thread.ID)
		require.NoError(t, err)
		assert.Equal(t, workspaceID, reached, "the workspace whose automations get its messages")
		for _, ws := range []string{wsDefault, globex.ID} {
			listed, _, err := f.svc.chatSvc.PageConversations(owner, ws, uOwner, paging.Window{Limit: 100}, chat.KindTicketThread)
			require.NoError(t, err)
			ids := []string{}
			for _, c := range listed {
				ids = append(ids, c.ID)
			}
			if ws == workspaceID {
				assert.Contains(t, ids, thread.ID)
				continue
			}
			assert.NotContains(t, ids, thread.ID)
		}
	}

	t.Run("after a move to another workspace and back", func(t *testing.T) { //nolint:paralleltest // shares the fixture
		requireIn(t, wsDefault, f.ticket.ID)
		require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, f.ticket.ID, shop.ID))
		requireIn(t, globex.ID, f.ticket.ID)
		require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, f.ticket.ID, pGeneral))
		requireIn(t, wsDefault, f.ticket.ID)
	})
	t.Run("opened under another workspace's name", func(t *testing.T) { //nolint:paralleltest // shares the fixture
		tk := newTicket(t, f, shop.ID, "Receipts")
		opened, err := f.svc.chatSvc.GetOrCreateTicketThread(owner, wsDefault, tk.ID, uOwner)
		require.NoError(t, err)
		assert.Equal(t, globex.ID, opened.WorkspaceID)
		var told string
		require.NoError(t, f.db.QueryRow(`SELECT json_extract(payload, '$.conversation.workspace_id') FROM outbox
			WHERE topic = ? AND json_extract(payload, '$.conversation.id') = ?`, chat.TopicConversationCreated, opened.ID).Scan(&told))
		assert.Equal(t, globex.ID, told, "the workspace whose automations hear it opened")
		requireIn(t, globex.ID, tk.ID)
	})
}
