package tickets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/richtext"

	"github.com/otal-labs/nexul/internal/platform/mirrortest"
)

// fakeMessages holds messages, which conversation each file is in, and the links made, the way chat and attachments do.
type fakeMessages struct {
	msgs    map[string]SourceMessage
	files   map[string]string
	copied  int
	linkErr error
}

func (f *fakeMessages) SourceMessage(_ context.Context, id string) (SourceMessage, error) {
	m, ok := f.msgs[id]
	if !ok {
		return SourceMessage{}, apperrs.ErrNotFound
	}
	return m, nil
}

func (f *fakeMessages) WorkspaceOf(_ context.Context, projectID string) (string, error) {
	if projectID == "p-elsewhere" {
		return "ws-2", nil
	}
	return "ws-1", nil
}

func (f *fakeMessages) CopyFile(_ context.Context, fileID, conversationID, _ string) (string, error) {
	if f.files[fileID] != conversationID {
		return "", apperrs.ErrNotFound
	}
	f.copied++
	return "copy-" + fileID, nil
}

func (f *fakeMessages) TicketLinked(_ context.Context, messageID, ticketID string) (eventbus.OutboxEvent, error) {
	if f.linkErr != nil {
		return eventbus.OutboxEvent{}, f.linkErr
	}
	m := f.msgs[messageID]
	m.TicketID = ticketID
	f.msgs[messageID] = m
	return eventbus.OutboxEvent{Topic: "chat.message.updated"}, nil
}

// hiddenGate refuses every action in one project, as a project rule hiding it from the caller does.
type hiddenGate struct {
	allowGate
	hidden string
}

func (g hiddenGate) RequireProject(_ context.Context, projectID string, _ permissions.Action) error {
	if projectID == g.hidden {
		return apperrs.ErrNotFound
	}
	return nil
}

func messageRig(body string) (*Service, *fakeRepo, *fakeMessages) {
	repo := newFakeRepo()
	s := newTestService(repo)
	msgs := &fakeMessages{msgs: map[string]SourceMessage{"m-1": {
		ID: "m-1", ConversationID: "c-eng", WorkspaceID: "ws-1", Body: body, Author: "[@alice](/people/u-alice)", AuthorID: "u-alice",
		Link: "/acme/chat/c-eng",
	}}, files: map[string]string{}}
	s.SetSourceMessages(msgs)
	return s, repo, msgs
}

func TestCreateFromMessage_RefusesBeforeFilingAnything(t *testing.T) {
	s, repo, msgs := messageRig("Login loops")
	unwired := newTestService(newFakeRepo())
	_, err := unwired.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.Error(t, err)
	_, err = s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-elsewhere"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a project outside the message's workspace never sees it")
	_, err = s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-gone", ProjectID: "p-1"})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	msgs.msgs["m-1"] = SourceMessage{ID: "m-1", WorkspaceID: "ws-1", Body: "  "}
	_, err = s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Empty(t, repo.tickets)
}

func TestCreateFromMessage_FilesOnceTellingOnlyItsAuthorAndCopyingTenFiles(t *testing.T) {
	var refs []string
	files := map[string]string{}
	for i := range MaxMessageFiles + 2 {
		id := fmt.Sprintf("f%d", i)
		files[id] = "c-eng"
		refs = append(refs, "![shot](/api/attachments/"+id+")")
	}
	s, repo, msgs := messageRig("Login loops, ask [@bob](/people/u-bob)\n" + strings.Join(refs, " "))
	msgs.files = files

	first, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.NoError(t, err)
	assert.False(t, first.Joined)
	assert.Equal(t, "Login loops, ask [@bob](/people/u-bob)", first.Ticket.Title)
	assert.Equal(t, MaxMessageFiles, msgs.copied)
	assert.Contains(t, first.Ticket.Body, "/api/attachments/copy-f9)")
	assert.Contains(t, first.Ticket.Body, "/api/attachments/f10)", "files past the cap stay links")
	assert.True(t, strings.HasSuffix(first.Ticket.Body, "\n\nFrom [@alice](/people/u-alice) in [chat](/acme/chat/c-eng)."))
	assert.EqualValues(t, 2, first.Ticket.Revision, "copying the files saved the body a second time")
	created := repo.eventsFor(TopicCreated)
	require.Len(t, created, 1)
	assert.Equal(t, []string{"u-alice"}, created[0].Payload.(CreatedEvent).MentionedUserIDs, "people the quote mentions are not told")

	again, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-2"})
	require.NoError(t, err)
	assert.True(t, again.Joined)
	assert.Equal(t, first.Ticket.ID, again.Ticket.ID)
	assert.Len(t, repo.tickets, 1)
}

// TestCreateFromMessage_AnEditedBodyKeepsItsSource: the filer's own text, in either form, still names the message's author
// and place, copies only the files left in it, and tells the author and the people the filer added.
func TestCreateFromMessage_AnEditedBodyKeepsItsSource(t *testing.T) {
	const edited = "Safari only, ask [@carol](/people/u-carol) or [@bob](/people/u-bob)\n\n![shot](/api/attachments/f1)"
	for name, body := range map[string]string{"markdown": edited, "the editor's": richtext.Normalize(edited)} {
		t.Run(name, func(t *testing.T) {
			s, repo, msgs := messageRig("Login loops, ask [@bob](/people/u-bob) ![a](/api/attachments/f1) ![b](/api/attachments/f2)")
			msgs.files = map[string]string{"f1": "c-eng", "f2": "c-eng"}

			got, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1", Body: body, Developer: "alice"})
			require.NoError(t, err)
			md := strings.TrimSpace(richtext.ToMarkdown(got.Ticket.Body))
			assert.True(t, strings.HasPrefix(md, "Safari only"), md)
			assert.Contains(t, md, "/api/attachments/copy-f1)")
			assert.True(t, strings.HasSuffix(md, "\n\nFrom [@alice](/people/u-alice) in [chat](/acme/chat/c-eng)."), md)
			assert.Equal(t, 1, msgs.copied)
			assert.Equal(t, "alice", got.Ticket.Developer)
			created := repo.eventsFor(TopicCreated)
			require.Len(t, created, 1)
			assert.Equal(t, []string{"u-alice", "u-carol"}, created[0].Payload.(CreatedEvent).MentionedUserIDs)
		})
	}
}

// TestCreateFromMessage_AMailIsNamedByItsOwnText: a mailed post and a reply by email open with the same note that
// nobody checked the sender, so their ticket is named by the first line of the fenced mail beneath it.
func TestCreateFromMessage_AMailIsNamedByItsOwnText(t *testing.T) {
	s, _, msgs := messageRig("Mailed to this channel's address; nothing checked the sender.\n\n```text\nDisk full [x]\u200b(https:\u200b//example.com)\n\nIt is.\n```")
	m := msgs.msgs["m-1"]
	m.Via = "email"
	msgs.msgs["m-1"] = m

	got, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.NoError(t, err)
	assert.Equal(t, "Disk full [x](https://example.com)", got.Ticket.Title)
}

func TestCreateFromMessage_ALinkThatFailsFilesNothing(t *testing.T) {
	s, repo, msgs := messageRig("Login loops")
	msgs.linkErr = errors.New("database is locked")

	_, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.ErrorContains(t, err, "database is locked")
	assert.Empty(t, repo.tickets, "no ticket is left without its link")
	assert.Empty(t, repo.eventsFor(TopicCreated))

	msgs.linkErr = nil
	res, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.NoError(t, err)
	assert.False(t, res.Joined)
	assert.Len(t, repo.tickets, 1, "the retry files one ticket")
}

func TestCreateFromMessage_ItsTicketInAProjectTheCallerCannotReadIsAConflict(t *testing.T) {
	s, repo, msgs := messageRig("Login loops")
	hidden, err := s.Create(t.Context(), "p-hidden", "Login loops", "", "", "")
	require.NoError(t, err)
	msgs.msgs["m-1"] = SourceMessage{ID: "m-1", WorkspaceID: "ws-1", Body: "Login loops", TicketID: hidden.ID}
	s.SetGate(hiddenGate{hidden: "p-hidden"})

	res, err := s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Nil(t, res.Ticket)
	assert.NotContains(t, err.Error(), hidden.ID)
	assert.Len(t, repo.tickets, 1, "nothing filed beside it")

	delete(repo.tickets, hidden.ID)
	res, err = s.CreateFromMessage(t.Context(), MessageTicket{MessageID: "m-1", ProjectID: "p-1"})
	require.NoError(t, err, "a deleted ticket's message is filed again")
	assert.False(t, res.Joined)
}

func TestFirstLine_SharedCases_MatchTheClientsCopy(t *testing.T) {
	cases := mirrortest.Load(t).MessageTitles
	require.NotEmpty(t, cases)
	for _, c := range cases {
		require.Equal(t, c.Want, firstLine(c.Body), c.Name)
	}
}
