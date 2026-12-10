package plays_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/plays"
)

func mentionOn(ticketID, userID, message string) agent.Mention {
	return agent.Mention{ConversationID: "conv-" + ticketID, MessageID: ids.New(), WorkspaceID: ws, TicketID: ticketID, UserID: userID, Message: message}
}

func TestMention_NamingNoPlayItMayStart_StartsNothing(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T, r *rig, fix *plays.Play)
		mention agent.Mention
		taken   bool
		note    string
	}{
		{"plain @Agent, which keeps its chat reply", nil, mentionOn("t-1", tester, "@Agent why does this fail?"), false, ""},
		{"a play name outside a ticket's thread", nil, mentionOn("", tester, "@Agent Fix it now"), false, ""},
		{"a word that only starts with a play's name", nil, mentionOn("t-1", tester, "@Agent Fix itself, please"), false, ""},
		{"a play the poster cannot see, whose name stays plain text", func(_ *testing.T, r *rig, fix *plays.Play) { r.Hide(tester, fix.ID) },
			mentionOn("t-1", tester, "@Agent Fix it"), false, ""},
		{"a play the poster may not run", func(_ *testing.T, r *rig, fix *plays.Play) { r.Exclude(tester, fix.ID) },
			mentionOn("t-1", tester, "@Agent Fix it"), true, "Fix it didn't start"},
		{"a second person while another's run goes there, never steered into it", func(t *testing.T, r *rig, fix *plays.Play) {
			_, err := r.Runner.AssignPlay(as(t.Context(), dev), fix.ID, "t-1", plays.ViaWeb)
			require.NoError(t, err)
			r.dispatch(t)
		}, mentionOn("t-1", tester, "@Agent Fix it"), true, "Fix it didn't start: Fix it is running on this ticket as login-u-dev; stop it"},
		{"a ticket a stranger wrote, which a mention carries no signed-in device to start on",
			func(_ *testing.T, r *rig, _ *plays.Play) { r.ticket("t-1", func(f *plays.Facts) { f.Stranger = true }) },
			mentionOn("t-1", tester, "@Agent Fix it"), true, "Fix it didn't start: a stranger wrote this ticket"},
		{"a ticket the poster cannot read, said plainly with no error text", nil,
			mentionOn("t-gone", tester, "@Agent Fix it"), true, "Fix it didn't start: the ticket or the play isn't available to you."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			fix := r.play(t, "Fix it")
			r.ticket("t-1")
			if tt.setup != nil {
				tt.setup(t, r, fix)
			}
			before := len(r.queued(t, "t-1"))

			taken := r.Runner.ContinueThread(t.Context(), tt.mention)

			assert.Equal(t, tt.taken, taken, "a mention the play path leaves goes on to a run's next turn or a chat reply")
			assert.Len(t, r.queued(t, "t-1"), before, "nothing new is queued")
			if tt.note != "" {
				require.NotEmpty(t, r.SystemNotes())
				note := r.SystemNotes()[len(r.SystemNotes())-1]
				assert.Contains(t, note, tt.note)
				assert.NotRegexp(t, `conflict:|forbidden:|not found`, note, "the thread reads a plain line, never the raw error")
			}
		})
	}
}

func TestMention_NamingATicketPlay_QueuesItAsThePoster_WithTheMessageInTheRun(t *testing.T) {
	r := newRig(t, openStore(t))
	r.play(t, "Tidy")
	tidyUp := r.play(t, "Tidy up")
	r.ticket("t-1")

	taken := r.Runner.ContinueThread(t.Context(), mentionOn("t-1", tester, "Login 500s again. @agent tidy UP: start from the session cookie"))

	require.True(t, taken)
	it := r.only(t, "t-1")
	assert.Equal(t,
		[]any{tidyUp.ID, tester, plays.ViaMention, plays.MomentTicketAssigned, plays.RunOnCauser},
		[]any{it.PlayID, it.PersonID, it.Via, it.Moment, it.RunOn}, "the longest name wins and the run is the poster's own, queued like an assignment")
	assert.Contains(t, r.SystemNotes()[len(r.SystemNotes())-1], "Tidy up is queued on this ticket")

	r.dispatch(t)
	started := r.only(t, "t-1")
	require.Equal(t, plays.QueueStarted, started.Status, started.Reason)
	trail, err := r.store.PlayTrails.GetTrail(t.Context(), started.TrailID)
	require.NoError(t, err)
	assert.Equal(t, []any{tester, plays.ViaMention}, []any{trail.StarterID, trail.Via})
	assert.Contains(t, r.LastPlayBlocks(t.Context()), "Started by @login-u-tester mentioning the Agent in the ticket's thread:\n\nLogin 500s again. @agent tidy UP: start from the session cookie")
}

func TestMention_RedeliveredMessage_QueuesAndSaysItOnce(t *testing.T) {
	r := newRig(t, openStore(t))
	r.play(t, "Fix it")
	r.ticket("t-1")
	m := mentionOn("t-1", tester, "@Agent Fix it")

	require.True(t, r.Runner.ContinueThread(t.Context(), m))
	require.True(t, r.Runner.ContinueThread(t.Context(), m), "a redelivered mention is still the play path's")
	assert.Len(t, r.queued(t, "t-1"), 1)
	assert.Len(t, r.SystemNotes(), 1, "one queued line per message")

	r.dispatch(t)
	r.endRuns(t, "t-1")
	require.True(t, r.Runner.ContinueThread(t.Context(), m))
	assert.Len(t, r.queued(t, "t-1"), 1, "a redelivery after its run ended starts no second run")
	assert.Len(t, r.SystemNotes(), 1)
}
