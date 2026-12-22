package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/chat"
)

// TestAgentSynced_WhateverSecondAMessageIsStoredUnder_IsReadForExactlyOnePrompt stores messages with any time, several
// to a second and some stamped before ones already stored, reads for a prompt, stores more before that prompt is noted as
// sent, or never notes it because the harness refused: each message is in exactly one prompt that was sent.
func TestAgentSynced_WhateverSecondAMessageIsStoredUnder_IsReadForExactlyOnePrompt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		conv, other := fmt.Sprintf("conv-%d", n), fmt.Sprintf("conv-%d-b", n)
		for _, id := range []string{conv, other} {
			require.NoError(t, s.Chat.CreateConversation(ctx, newTestConversation(id, chat.KindChannel, id, "", "u-1"), []string{"u-1"}))
		}
		sent, stored := map[string]int{}, 0
		post := func() {
			at := chatFixedNow.Add(time.Duration(rapid.IntRange(0, 3).Draw(rt, "second")) * time.Second)
			for _, in := range []string{conv, other} {
				require.NoError(t, s.Chat.CreateMessage(ctx, &chat.Message{ID: fmt.Sprintf("%s-m%d", in, stored), ConversationID: in, AuthorID: "u-1", Body: "x", CreatedAt: at, UpdatedAt: at}))
			}
			stored++
		}
		prompt := func(refused bool, during int) {
			c, err := s.Chat.GetConversation(ctx, conv)
			require.NoError(t, err)
			read, err := s.Chat.ListMessagesSince(ctx, conv, c.AgentSyncedAt)
			require.NoError(t, err)
			for range during {
				post()
			}
			if refused || len(read) == 0 {
				return
			}
			var newest time.Time
			ids := make([]string, len(read))
			for i, m := range read {
				ids[i] = m.ID
				sent[m.ID]++
				if m.CreatedAt.After(newest) {
					newest = m.CreatedAt
				}
			}
			require.NoError(t, s.Chat.SetAgentSynced(ctx, conv, newest, ids))
		}
		for _, step := range rapid.SliceOfN(rapid.SampledFrom([]string{"post", "prompt", "refused"}), 1, 10).Draw(rt, "steps") {
			if step == "post" {
				post()
				continue
			}
			prompt(step == "refused", rapid.IntRange(0, 2).Draw(rt, "posted meanwhile"))
		}
		prompt(false, 0)
		for i := range stored {
			if id := fmt.Sprintf("%s-m%d", conv, i); sent[id] != 1 {
				rt.Fatalf("message %d was sent %d times", i, sent[id])
			}
		}
	})
	require.LessOrEqual(t, countRows(t, s, `SELECT COUNT(*) FROM processed_events WHERE event_id LIKE 'agent.prompt:%'`), n, "a conversation keeps one receipt")
}

// TestListMessagesSince_AConversationSyncedBeforeReceipts_ReadsOnlyWhatIsStrictlyLater covers a database an older release wrote.
func TestListMessagesSince_AConversationSyncedBeforeReceipts_ReadsOnlyWhatIsStrictlyLater(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	require.NoError(t, s.Chat.CreateConversation(ctx, newTestConversation("conv-1", chat.KindChannel, "general", "", "u-1"), []string{"u-1"}))
	for i := range 3 {
		at := chatFixedNow.Add(time.Duration(i) * time.Second)
		require.NoError(t, s.Chat.CreateMessage(ctx, &chat.Message{ID: fmt.Sprintf("m%d", i), ConversationID: "conv-1", AuthorID: "u-1", Body: "x", CreatedAt: at, UpdatedAt: at}))
	}
	got, err := s.Chat.ListMessagesSince(ctx, "conv-1", chatFixedNow.Add(time.Second))
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "m2", got[0].ID)
}
