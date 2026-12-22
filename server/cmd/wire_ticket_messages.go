package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
)

// ticketMessages adapts chat and attachments to tickets' SourceMessages seam (ADR 0017, ADR 0262).
type ticketMessages struct {
	chat       *chat.Service
	files      *attachments.Service
	users      *storage.UsersRepo
	workspaces *storage.WorkspacesRepo
	projects   *storage.ProjectsRepo
}

func (a ticketMessages) SourceMessage(ctx context.Context, messageID string) (tickets.SourceMessage, error) {
	m, c, err := a.chat.MessageForTicket(ctx, messageID)
	if err != nil {
		return tickets.SourceMessage{}, err
	}
	ws, err := a.workspaces.Get(ctx, c.WorkspaceID)
	if err != nil {
		return tickets.SourceMessage{}, fmt.Errorf("workspace of message %s: %w", messageID, err)
	}
	author, err := a.author(ctx, m)
	if err != nil {
		return tickets.SourceMessage{}, err
	}
	sm := tickets.SourceMessage{
		ID: m.ID, ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Body: m.Body, Author: author,
		Link: "/" + ws.Slug + "/chat/" + c.ID, TicketID: m.TicketID, Via: m.Via,
	}
	if m.AuthorKind == chat.AuthorUser {
		sm.AuthorID = m.AuthorID
	}
	return sm, nil
}

func (a ticketMessages) WorkspaceOf(ctx context.Context, projectID string) (string, error) {
	p, err := a.projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	return p.WorkspaceID, nil
}

// author mentions a person, so they hear of the ticket if they may read it; anyone else is named as their post showed.
func (a ticketMessages) author(ctx context.Context, m *chat.Message) (string, error) {
	switch m.AuthorKind {
	case chat.AuthorUser:
		u, err := a.users.GetUserByID(ctx, m.AuthorID)
		if err != nil {
			return "", fmt.Errorf("author of message %s: %w", m.ID, err)
		}
		return "[@" + u.Login + "](/people/" + u.ID + ")", nil
	case chat.AuthorAgent:
		return "Agent", nil
	case chat.AuthorSystem:
		return "Nexul", nil
	}
	return "**" + plainMarkdown.Replace(strings.TrimSpace(m.AuthorName)) + "**", nil
}

// plainMarkdown escapes a name a stranger chose, so it reads as text and never as a link or mention.
var plainMarkdown = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`, "`", "\\`", "<", `\<`, "@", `\@`, "\n", " ")

// CopyFile copies through the caller's own read and write checks, the same as attachment_create's from_attachment_id.
func (a ticketMessages) CopyFile(ctx context.Context, fileID, conversationID, ticketID string) (string, error) {
	src, err := a.files.Get(ctx, fileID)
	if err != nil {
		return "", err
	}
	if src.ConversationID != conversationID {
		return "", fmt.Errorf("%w: file %s is not the conversation's", apperrs.ErrNotFound, fileID)
	}
	copied, err := a.files.Upload(ctx, attachments.Owner{TicketID: ticketID}, src.Name, src.Data)
	if err != nil {
		return "", err
	}
	return copied.ID, nil
}

func (a ticketMessages) TicketLinked(ctx context.Context, messageID, ticketID string) (eventbus.OutboxEvent, error) {
	return a.chat.TicketLinked(ctx, messageID, ticketID)
}
