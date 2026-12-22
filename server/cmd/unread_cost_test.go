package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
)

// Every page asks for the counts, so what they read must follow what a person has not seen, never how much chat there is.
func TestUnreadCounts_ReadNoRowForAQuietConversation(t *testing.T) {
	t.Parallel()
	read := func(quiet int) (map[string]int, int64) {
		f, st, db := newCountedFixtureDB(t)
		at := time.Now().Add(-time.Hour)
		say := func(channel, id string) {
			require.NoError(t, f.store.Chat.CreateMessage(t.Context(), &chat.Message{ID: id, ConversationID: channel, AuthorID: uOwner, Body: "hi", CreatedAt: at, UpdatedAt: at}))
		}
		_, err := db.ExecContext(t.Context(), `INSERT INTO conversation_unread_state (user_id, conversation_id, last_read_at) SELECT ?, id, ? FROM conversations WHERE true
			ON CONFLICT DO UPDATE SET last_read_at = excluded.last_read_at`, uReader, time.Now().Unix())
		require.NoError(t, err)
		for i := range quiet + 1 {
			id := fmt.Sprintf("channel-%d", i)
			require.NoError(t, f.store.Chat.CreateConversation(t.Context(), &chat.Conversation{ID: id, WorkspaceID: wsDefault, Kind: chat.KindChannel, Name: id, CreatedBy: uOwner, CreatedAt: at, UpdatedAt: at}, nil))
			say(id, "seen-"+id)
			if i > 0 {
				require.NoError(t, f.store.Chat.MarkRead(t.Context(), id, uReader, time.Now()))
			}
		}
		st.Reset()
		counts, err := f.svc.chatSvc.UnreadCounts(as(uReader), wsDefault, uReader)
		require.NoError(t, err)
		return counts, st.Rows()
	}
	few, fewRows := read(2)
	many, manyRows := read(60)
	assert.Equal(t, map[string]int{"channel-0": 1}, few)
	assert.Equal(t, few, many)
	assert.Equal(t, fewRows, manyRows, "rows read with 2 quiet channels and with 60")
}
