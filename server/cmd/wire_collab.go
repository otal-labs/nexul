package main

import (
	"context"
	"fmt"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/collab"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
)

// collabDocWriter lets collab writes inherit docs validation without collab importing docs.
type collabDocWriter struct {
	docs *docs.Service
}

func (w collabDocWriter) CommitCollab(ctx context.Context, docID, title, body string) (bool, error) {
	return w.docs.CommitCollab(ctx, docID, title, body)
}

func (w collabDocWriter) CommitLeftover(ctx context.Context, docID, body, typedBy string) error {
	return w.docs.CommitLeftover(ctx, docID, body, typedBy)
}

func (w collabDocWriter) SavedText(ctx context.Context, docID string) (string, bool, error) {
	return w.docs.SavedText(ctx, docID)
}

func (w collabDocWriter) CommitSitting(ctx context.Context, docID string, editorIDs []string) error {
	return w.docs.CommitSitting(ctx, docID, editorIDs)
}

// The hub finds the gate by type assertion, so losing the method would open the editor silently.
var _ collab.EditGate = collabDocWriter{}

// RefuseEdit keeps an agent or token out of the shared editor of a doc whose folder requires review.
func (w collabDocWriter) RefuseEdit(ctx context.Context, docID string) error {
	return w.docs.RefuseLiveEdit(ctx, docID)
}

func (w collabDocWriter) Locked(ctx context.Context, docID string) (bool, error) {
	return w.docs.Locked(ctx, docID)
}

// collabNoteRooms is the notes hub's join check and commit target on chat, keyed on a note's message id (ADR 0110).
type collabNoteRooms struct {
	chat *chat.Service
}

func (n collabNoteRooms) Can(ctx context.Context, userID, messageID string, action permissions.Action) (bool, error) {
	return n.chat.CanJoinNote(ctx, userID, messageID, action)
}

// CommitCollab ignores the title: a note's file is markdown only, converted from the editor's tree.
func (n collabNoteRooms) CommitCollab(ctx context.Context, messageID, _, body string) (bool, error) {
	markdown, err := richtext.ToMarkdown(body)
	if err != nil {
		return false, fmt.Errorf("%w: note %s body is not valid document content", apperrs.ErrInvalid, messageID)
	}
	return false, n.chat.CommitNote(ctx, messageID, markdown)
}

// CommitLeftover names nobody: a note's file does not say who wrote it.
func (n collabNoteRooms) CommitLeftover(ctx context.Context, messageID, body, _ string) error {
	_, err := n.CommitCollab(ctx, messageID, "", body)
	return err
}

func (n collabNoteRooms) SavedText(ctx context.Context, messageID string) (string, bool, error) {
	markdown, err := n.chat.NoteMarkdown(ctx, messageID)
	return markdown, err == nil && richtext.Blank(markdown), err
}

// CommitSitting writes nothing: a note keeps no history.
func (n collabNoteRooms) CommitSitting(context.Context, string, []string) error { return nil }

func (n collabNoteRooms) Locked(ctx context.Context, messageID string) (bool, error) {
	return n.chat.NoteLocked(ctx, messageID)
}

// collabTicketRooms is the tickets hub's join check, keyed on the ticket id; the hub's context names the caller.
type collabTicketRooms struct {
	tickets *tickets.Service
}

func (t collabTicketRooms) Can(ctx context.Context, _, ticketID string, action permissions.Action) (bool, error) {
	return t.tickets.CanJoin(ctx, ticketID, action)
}
