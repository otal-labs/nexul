package main

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestLineComments_RefuseWhatNoDiffOfTheTicketHas: a line comment names a pull request linked to the thread's ticket, in a
// repository its author may read, and a line a diff could have.
func TestLineComments_RefuseWhatNoDiffOfTheTicketHas(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.chatSvc
	owner := as(uOwner)
	thread, err := s.GetOrCreateTicketThread(owner, wsDefault, f.ticket.ID, uOwner)
	require.NoError(t, err)
	good := chat.DiffLine{Repo: "Acme/App", Number: 7, Path: "web/app.ts", Line: 12, Commit: "ABC1234"}
	with := func(change func(*chat.DiffLine)) chat.DiffLine {
		l := good
		change(&l)
		return l
	}
	for name, line := range map[string]chat.DiffLine{
		"an unlinked pull request": with(func(l *chat.DiffLine) { l.Number = 8 }),
		"another repository":       with(func(l *chat.DiffLine) { l.Repo = "acme/other" }),
		"no repository":            with(func(l *chat.DiffLine) { l.Repo = "acme" }),
		"no path":                  with(func(l *chat.DiffLine) { l.Path = "" }),
		"a path of two lines":      with(func(l *chat.DiffLine) { l.Path = "a\nb" }),
		"a path too long":          with(func(l *chat.DiffLine) { l.Path = strings.Repeat("a", 1001) }),
		"line zero":                with(func(l *chat.DiffLine) { l.Line = 0 }),
		"an unknown side":          with(func(l *chat.DiffLine) { l.Side = "left" }),
		"no commit":                with(func(l *chat.DiffLine) { l.Commit = "main" }),
	} {
		_, err := s.PostLineComment(owner, thread.ID, uOwner, "Rename this", line, chat.AgentTurn{})
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	_, err = s.PostLineComment(owner, f.channel.ID, uOwner, "Rename this", good, chat.AgentTurn{})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a channel has no pull request")
	_, err = s.PostLineComment(as(uOutsider), thread.ID, uOutsider, "Rename this", good, chat.AgentTurn{})
	require.Error(t, err)

	secret := tickets.PRRef{Owner: "acme", Repo: "vault", Number: 3}
	require.NoError(t, f.store.Tickets.LinkPR(context.Background(), f.ticket.ID, secret, tickets.PRStateOpen))
	_, err = s.PostLineComment(as(uWriter), thread.ID, uWriter, "Rename this", with(func(l *chat.DiffLine) { l.Repo, l.Number = "acme/vault", 3 }), chat.AgentTurn{})
	require.Error(t, err, "a linked pull request in a repository they cannot read takes no comment of theirs")

	_, err = s.PostLineComment(as(uReader), thread.ID, uReader, "@Agent rename this", good, chat.AgentTurn{})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "whoever may not read the source code does not comment on it, or send it to an agent")

	got, err := s.LineComments(owner, f.ticket.ID, uOwner)
	require.NoError(t, err)
	assert.Empty(t, got.Comments, "a refused comment posts nothing")
}

// TestLineComments_AreMessagesOfTheThreadThatKeepTheirLine: the comment is in the thread and in the ticket's list, an edit
// keeps its line, a plain message is not listed, and only a mention asks the agent.
func TestLineComments_AreMessagesOfTheThreadThatKeepTheirLine(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.chatSvc
	owner := as(uOwner)
	thread, err := s.GetOrCreateTicketThread(owner, wsDefault, f.ticket.ID, uOwner)
	require.NoError(t, err)
	_, err = s.PostMessage(owner, thread.ID, uOwner, "Plain")
	require.NoError(t, err)
	line := chat.DiffLine{Repo: "acme/app", Number: 7, Path: "web/@Agent/app.ts", Line: 12, Side: chat.SideOld, Commit: "abc1234"}
	first, err := s.PostLineComment(owner, thread.ID, uOwner, "Why was this removed?", line, chat.AgentTurn{})
	require.NoError(t, err)
	assert.Empty(t, first.Mentions, "a file's name mentions nobody")
	second, err := s.PostLineComment(owner, thread.ID, uOwner, "@Agent put it back", line, chat.AgentTurn{})
	require.NoError(t, err)
	assert.Equal(t, []chat.Mention{{Kind: chat.MentionAgent, Handle: chat.AgentHandle}}, second.Mentions)

	_, err = s.EditMessage(owner, first.ID, uOwner, "Why did this go?")
	require.NoError(t, err)
	got, err := s.LineComments(owner, f.ticket.ID, uOwner)
	require.NoError(t, err)
	require.Len(t, got.Comments, 2)
	assert.Equal(t, thread.ID, got.ConversationID)
	assert.Equal(t, "Why did this go?", got.Comments[0].Body)
	assert.Equal(t, &line, got.Comments[0].DiffLine)

	require.NoError(t, s.DeleteMessage(owner, second.ID, uOwner))
	got, err = s.LineComments(owner, f.ticket.ID, uOwner)
	require.NoError(t, err)
	assert.Len(t, got.Comments, 1, "a deleted comment leaves the diff")
	hidden, err := s.LineComments(as(uOutsider), f.ticket.ID, uOutsider)
	require.NoError(t, err)
	assert.Empty(t, hidden.Comments, "someone who cannot read the ticket reads none, and learns of no thread")
	assert.Empty(t, hidden.ConversationID)
}
