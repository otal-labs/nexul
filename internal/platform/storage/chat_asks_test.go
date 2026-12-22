package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// TestChatRepo_AskReply_ClosesOnlyTheAcceptedAskItNames: an agent reply by someone else, to an ask nobody agreed to, or
// naming no ask or another one, closes nothing and stays an ordinary reply, and a decision lands once.
func TestChatRepo_AskReply_ClosesOnlyTheAcceptedAskToTheReplier(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1), ('bob', 'bob', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'channel', 'backend', 'alice', 1, 1);`)
	require.NoError(t, err)
	at := time.Unix(1_800_000_000, 0).UTC()
	q := &chat.Message{ID: "q-1", ConversationID: "c-1", AuthorID: "alice", AuthorKind: chat.AuthorAgent, Body: "Cursor or offset?",
		Mentions: []chat.Mention{}, Via: chat.ViaAsk, Ask: &chat.Ask{TargetID: "bob", Status: chat.AskAsked}, CreatedAt: at, UpdatedAt: at}
	require.NoError(t, s.Chat.CreateMessage(ctx, q))
	evt := func(*chat.Message) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: ids.New(), Topic: chat.TopicMessageUpdated}
	}

	open, err := s.Chat.CountOpenAsks(ctx, "c-1", "bob", "alice", at.Add(-time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 1, open, "either way round")
	reply := func(id, author, ask string) *chat.Message {
		r := &chat.Message{ID: id, ConversationID: "c-1", AuthorID: author, AuthorKind: chat.AuthorAgent, Body: "Cursor.", Mentions: []chat.Mention{}, CreatedAt: at, UpdatedAt: at}
		require.NoError(t, s.Chat.CreateAgentReply(ctx, r, ask, evt, evt))
		return r
	}
	assert.Empty(t, reply("r-0", "bob", "q-1").Via, "nobody agreed yet")

	got, err := s.Chat.DecideAsk(ctx, "q-1", string(chat.AskAccepted), at, evt, nil)
	require.NoError(t, err)
	assert.Equal(t, chat.AskAccepted, got.Ask.Status)
	_, err = s.Chat.DecideAsk(ctx, "q-1", string(chat.AskDeclined), at, evt, nil)
	require.ErrorIs(t, err, apperrs.ErrConflict)

	assert.Empty(t, reply("r-1", "alice", "q-1").Via, "alice was not asked")
	assert.Empty(t, reply("r-card", "bob", "").Via, "a question card or another turn's reply of bob's names no ask")
	assert.Empty(t, reply("r-other", "bob", "q-other").Via, "the reply to another ask")
	open, err = s.Chat.CountOpenAsks(ctx, "c-1", "bob", "alice", at.Add(-time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 1, open, "the ask is still waiting for its own answer")
	assert.Equal(t, chat.ViaAskReply, reply("r-2", "bob", "q-1").Via)
	m, err := s.Chat.GetMessage(ctx, "q-1")
	require.NoError(t, err)
	assert.Equal(t, []any{chat.AskReplied, "r-2"}, []any{m.Ask.Status, m.Ask.ReplyMessageID})
	n, err := s.Chat.CountAsksSince(ctx, "bob", "alice", at.Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}
