package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestMessageTicket_FilesAMessageOnceAndLinksItBack walks a channel message through the real tickets, chat, attachments
// and permissions: refusals file nothing, the first request files the quoted message with a copy of its file and links
// the message, the next answers that ticket, and deleting the ticket clears the link so a new one can be made.
func TestMessageTicket_FilesAMessageOnceAndLinksItBack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	ctx := context.Background()
	shot, err := f.svc.attachmentsSvc.Upload(as(uOwner), attachments.Owner{ConversationID: f.channel.ID}, "shot.png", []byte("\x89PNG\r\n\x1a\nimage"))
	require.NoError(t, err)
	elsewhere, err := f.svc.attachmentsSvc.Upload(as(uOwner), attachments.Owner{ConversationID: f.dm.ID}, "dm.png", []byte("\x89PNG\r\n\x1a\nother"))
	require.NoError(t, err)
	msg, err := f.svc.chatSvc.PostMessage(ctx, f.channel.ID, uOwner, "Login loops on Safari\nSee ![shot](/api/attachments/"+shot.ID+") and [dm](/api/attachments/"+elsewhere.ID+")")
	require.NoError(t, err)
	private, err := f.svc.chatSvc.CreateDM(ctx, "workspace-default", uOwner, []string{uReader})
	require.NoError(t, err)
	secret, err := f.svc.chatSvc.PostMessage(ctx, private.ID, uOwner, "Only for us")
	require.NoError(t, err)
	file := func(user, messageID string) (tickets.FeedbackResult, error) {
		return s.CreateFromMessage(as(user), tickets.MessageTicket{MessageID: messageID, ProjectID: "project-general"})
	}

	_, err = file(uReader, msg.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading the message is not enough without writing tickets")
	_, err = file(uWriter, secret.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "writing tickets is not enough without reading the message")
	dmByWriter, err := f.svc.chatSvc.PostMessage(ctx, f.dm.ID, uWriter, "Can you look at this?")
	require.NoError(t, err)
	held := withTestMemo(identity.WithActor(context.Background(), identity.Actor{ID: uWriter, Projects: []string{"project-general"}}))
	_, err = s.CreateFromMessage(held, tickets.MessageTicket{MessageID: dmByWriter.ID, ProjectID: "project-general"})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a token held to projects reads no DM, not even its owner's")
	_, err = s.CreateFromMessage(as(uOwner), tickets.MessageTicket{MessageID: msg.ID})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	stored, err := f.store.Chat.GetMessage(ctx, secret.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.TicketID, "a refused request links nothing")

	first, err := file(uWriter, msg.ID)
	require.NoError(t, err)
	assert.False(t, first.Joined)
	assert.Equal(t, "Login loops on Safari", first.Ticket.Title)
	copies, err := f.svc.attachmentsSvc.List(as(uWriter), attachments.Owner{TicketID: first.Ticket.ID})
	require.NoError(t, err)
	require.Len(t, copies, 1, "the channel's file is copied onto the ticket; another conversation's stays a link its readers alone open")
	assert.Equal(t, "> Login loops on Safari\n> See ![shot](/api/attachments/"+copies[0].ID+") and [dm](/api/attachments/"+elsewhere.ID+")\n\n"+
		"From [@"+uOwner+"](/people/"+uOwner+") in [chat](/default/chat/"+f.channel.ID+").", first.Ticket.Body)
	stored, err = f.store.Chat.GetMessage(ctx, msg.ID)
	require.NoError(t, err)
	assert.Equal(t, first.Ticket.ID, stored.TicketID)

	again, err := file(uOwner, msg.ID)
	require.NoError(t, err)
	assert.True(t, again.Joined)
	assert.Equal(t, first.Ticket.ID, again.Ticket.ID, "one ticket per message")

	require.NoError(t, s.Delete(as(uOwner), first.Ticket.ID))
	stored, err = f.store.Chat.GetMessage(ctx, msg.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.TicketID, "deleting the ticket clears the message's link")
	next, err := file(uOwner, msg.ID)
	require.NoError(t, err)
	assert.False(t, next.Joined)
}

// TestMessageTicket_AListNamesTheFiledTicketOnlyToItsReaders: a thread names each message's ticket by key and title, so
// no client reads the tickets one by one, and a channel member who may not read the ticket gets only its id.
func TestMessageTicket_AListNamesTheFiledTicketOnlyToItsReaders(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	_, err := f.db.ExecContext(ctx, `UPDATE projects SET prefix = 'ACME' WHERE id = 'project-general'`)
	require.NoError(t, err)
	msg, err := f.svc.chatSvc.PostMessage(ctx, f.channel.ID, uOwner, "Login loops on Safari")
	require.NoError(t, err)
	filed, err := f.svc.ticketsSvc.CreateFromMessage(as(uWriter), tickets.MessageTicket{MessageID: msg.ID, ProjectID: "project-general"})
	require.NoError(t, err)
	key := fmt.Sprintf("ACME-%d", filed.Ticket.Number)

	for user, want := range map[string][2]string{uReader: {key, "Login loops on Safari"}, uPlain: {"", ""}} {
		listed, err := f.svc.chatSvc.ListMessages(as(user), f.channel.ID, user, 50)
		require.NoError(t, err)
		paged, _, err := f.svc.chatSvc.PageMessages(as(user), f.channel.ID, user, paging.Window{Limit: 50})
		require.NoError(t, err)
		for _, ms := range [][]*chat.Message{listed, paged} {
			require.Len(t, ms, 1)
			assert.Equal(t, filed.Ticket.ID, ms[0].TicketID, user)
			assert.Equal(t, want, [2]string{ms[0].TicketKey, ms[0].TicketTitle}, user)
		}
	}
}

// TestMessageTicket_ABotsMessageIsAStrangersTicket files a bot's post, which a stranger may have written: its shown name
// is escaped text, the mention inside its quote tells nobody, and every guard that keeps a run off a mailed ticket holds
// it too: ticket.created is quiet, the facts a sweep, an automation and a stage move read mark it a stranger's, and
// prompts fence its title, as its own or as a blocker. A person's message is none of those.
func TestMessageTicket_ABotsMessageIsAStrangersTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	_, err := f.db.Exec(`INSERT INTO messages (id, conversation_id, author_id, author_kind, author_name, body, created_at, updated_at)
		VALUES ('m-bot', ?, 'bot-1', 'bot', '[Alerts](https://example.com)', 'Disk 91% on db-1, ask [@u-writer](/people/u-writer)', 1, 1)`, f.channel.ID)
	require.NoError(t, err)
	person, err := f.svc.chatSvc.PostMessage(ctx, f.channel.ID, uOwner, "Login loops on Safari")
	require.NoError(t, err)

	bot, err := f.svc.ticketsSvc.CreateFromMessage(as(uWriter), tickets.MessageTicket{MessageID: "m-bot", ProjectID: "project-general", Title: "Disk filling"})
	require.NoError(t, err)
	assert.Equal(t, "Disk filling", bot.Ticket.Title)
	assert.True(t, strings.Contains(bot.Ticket.Body, `From **\[Alerts\]\(https://example.com\)** in`), bot.Ticket.Body)
	var quiet bool
	var mentioned sql.NullString
	require.NoError(t, f.db.QueryRow(`SELECT json_extract(payload, '$.quiet'), json_extract(payload, '$.mentioned_user_ids') FROM outbox WHERE topic = ? AND json_extract(payload, '$.ticket.id') = ?`,
		tickets.TopicCreated, bot.Ticket.ID).Scan(&quiet, &mentioned))
	assert.True(t, quiet)
	assert.False(t, mentioned.Valid && mentioned.String != "[]", "a mention inside a stranger's quote tells nobody: %s", mentioned.String)
	mine, err := f.svc.ticketsSvc.CreateFromMessage(as(uWriter), tickets.MessageTicket{MessageID: person.ID, ProjectID: "project-general"})
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.AddBlocker(as(uOwner), mine.Ticket.ID, bot.Ticket.ID)
	require.NoError(t, err)

	facts := playsFacts{store: f.store}
	for id, want := range map[string]bool{bot.Ticket.ID: true, mine.Ticket.ID: false} {
		one, err := facts.Facts(ctx, plays.TargetTicket, id)
		require.NoError(t, err)
		assert.Equal(t, want, one.Stranger, "what an automation and a stage move read")
		read, err := agentTicketReader{svc: f.svc.ticketsSvc, projects: f.store.Projects, statuses: f.store.Statuses}.Get(as(uOwner), id)
		require.NoError(t, err)
		assert.Equal(t, []bool{want, want}, []bool{read.Mailed, read.Posted}, "a person-started run's prompt fences its title as a post's")
	}
	swept, err := facts.WorkspaceTickets(ctx, "workspace-default")
	require.NoError(t, err)
	for _, tf := range swept {
		assert.Equal(t, tf.ID == bot.Ticket.ID, tf.Stranger, "what a sweep reads, for %s", tf.Title)
	}
	links, err := playsLinkReader{tickets: f.svc.ticketsSvc}.TicketLinks(as(uOwner), mine.Ticket.ID)
	require.NoError(t, err)
	require.Len(t, links.Blockers, 1)
	assert.True(t, links.Blockers[0].Mailed, "a stranger's ticket as a blocker is fenced too")
}

// TestMessageTicket_ATicketTheCallerCannotReadIsNotFiledTwice: a message whose ticket sits in a project the caller
// cannot read is refused, naming no ticket and filing none, so neither its id nor a second ticket leaks.
func TestMessageTicket_ATicketTheCallerCannotReadIsNotFiledTwice(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, f.store.Projects.Create(ctx, &workspace.Project{ID: "p-side", Name: "Side", Prefix: "SID", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Access.Set(ctx, "project", "p-side", uWriter, nil, grant("tickets:read", "tickets:write")))
	msg, err := f.svc.chatSvc.PostMessage(ctx, f.channel.ID, uOwner, "Login loops on Safari")
	require.NoError(t, err)
	first, err := f.svc.ticketsSvc.CreateFromMessage(as(uOwner), tickets.MessageTicket{MessageID: msg.ID, ProjectID: "p-side"})
	require.NoError(t, err)
	before, err := f.store.Tickets.ListByProject(ctx, "project-general")
	require.NoError(t, err)

	res, err := f.svc.ticketsSvc.CreateFromMessage(as(uWriter), tickets.MessageTicket{MessageID: msg.ID, ProjectID: "project-general"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Nil(t, res.Ticket)
	assert.NotContains(t, err.Error(), first.Ticket.ID)
	after, err := f.store.Tickets.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	assert.Len(t, after, len(before), "nothing filed")
}
