package agent

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// senders leaves out system messages: they are the server's notices to people and reach no prompt.
var senders = slices.DeleteFunc(fencetest.Strangers(), func(a fencetest.Author) bool { return a.Kind == "system" })

// TestRunTurn_WhateverStrangersWrote_StandsBetweenFreshMarkersInBothPrompts: a turn on a stranger's ticket, with
// strangers' messages in its thread, carries their words only between markers those words cannot know.
func TestRunTurn_WhateverStrangersWrote_StandsBetweenFreshMarkersInBothPrompts(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		h := &followUpHarness{sessionIDs: []string{"thread-1"}, updates: []<-chan harness.Update{replyThenDone("answer")}}
		svc, conv := ticketThreadWithStandingRules(h)
		title := fencetest.Text(rt, "title")
		door := rapid.IntRange(0, 4).Draw(rt, "door")
		svc.tickets = &fakeTickets{ticket: Ticket{ProjectID: "proj-1", Key: "SRC-9", Title: title, Mailed: true, Posted: door == 1, Requested: door == 2, Submitted: door == 3, Reported: door == 4}}
		var texts []string
		for i := range rapid.IntRange(1, 3).Draw(rt, "messages") {
			a := rapid.SampledFrom(senders).Draw(rt, "author")
			texts = append(texts, fencetest.Text(rt, "text"))
			conv.history = append(conv.history, ConversationMessage{AuthorID: "u-2", AuthorKind: a.Kind, AuthorName: "CI", Via: a.Via, Body: texts[i], CreatedAt: minuteOf(20 + i)})
		}
		conv.history = append(conv.history, ConversationMessage{AuthorID: "u-1", AuthorKind: "user", Body: "@Agent look", CreatedAt: minuteOf(32)})
		svc.RunTurn(t.Context(), TurnRequest{ConversationID: "conv-1", ViaUserID: "u-1", RequestBody: "@Agent look"})

		turns := h.started()
		require.Len(rt, turns, 1)
		full, incremental := turns[0].prompts.Full, turns[0].prompts.Incremental
		fencetest.Between(rt, full, title)
		for _, text := range texts {
			fencetest.Between(rt, full, text)
		}
		// The follow-up prompt leaves out what the live session already holds.
		fencetest.Fenced(rt, incremental)
	})
}
