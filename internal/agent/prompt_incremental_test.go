package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestComposeIncrementalPrompt_NoNewContextIsJustTheRequest(t *testing.T) {
	got := ComposeIncrementalPrompt(PromptInput{RequestAuthor: "Oscar97", RequestBody: "@Agent hi"})
	assert.Equal(t, "New message from Oscar97:\n@Agent hi", got)
}

func TestComposeIncrementalPrompt_Play(t *testing.T) {
	start := playAnswer()
	start.RequestBody = ""
	start.Play.Blocks = []string{"This ticket was blocked by these tickets, all now done:\n- NEX-4 \"schema\": done"}
	start.Play.Custom = "Touch only the docs."
	assert.Equal(t, "Right now you are running a play, started by oscar97.\nYour final reply posts to this thread as the Agent by itself; never also message_post it here, which shows it as oscar97. A note, message_post with file, still shows as the Agent.\n\n"+
		"Play: Fix with AI\nFix the ticket.\n\n"+
		`Ticket: SRC-3 "Fix login". Read it with ticket_get before you start.`+"\n\n"+
		"This ticket was blocked by these tickets, all now done:\n- NEX-4 \"schema\": done\n\n"+
		"Read these memories with memory_get before you start; they are your context:\n- Interview (id m-1)\n\n"+
		"Instructions for this run from oscar97; where they conflict with the play's, these win:\nTouch only the docs.",
		ComposeIncrementalPrompt(start), "a run's start on a live session is everything but the intro and footer")

	assert.Equal(t, "New message from oscar97 at 2026-10-03 12:30:\nAnswered: Yes", ComposeIncrementalPrompt(playAnswer()),
		"an answer on a live session is only the answer")
}
