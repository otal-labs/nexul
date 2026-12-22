package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
)

// TestNoteDelete_TakesOnlyTheImagesItAloneShows deletes one note whose markdown names every image below.
func TestNoteDelete_TakesOnlyTheImagesItAloneShows(t *testing.T) {
	t.Parallel()
	for deleter, takesTheirs := range map[string]bool{uWriter: false, uOwner: true} {
		t.Run("deleted by "+deleter, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			s, author := f.svc.chatSvc, as(uWriter)
			thread, err := s.GetOrCreateTicketThread(author, wsDefault, f.ticket.ID, uWriter)
			require.NoError(t, err)
			markdown, ids := "", map[string]string{}
			upload := func(name, by string) string {
				a, err := f.svc.attachmentsSvc.Upload(as(by), attachments.Owner{ConversationID: thread.ID}, name+".png", []byte("\x89PNG\r\n\x1a\n0000"))
				require.NoError(t, err)
				ref := "![shot](/api/attachments/" + a.ID + ")\n"
				ids[name], markdown = a.ID, markdown+ref
				return ref
			}
			upload("only in the note", uWriter)
			upload("the owner's, only in the note", uOwner)
			_, err = s.PostMessage(author, thread.ID, uWriter, "Here is what I see "+upload("also in the author's message", uWriter))
			require.NoError(t, err)
			_, err = s.PostMessage(as(uOwner), thread.ID, uOwner, "Mine "+upload("also in the owner's message", uOwner))
			require.NoError(t, err)
			_, _, err = s.PostNote(author, thread.ID, uWriter, "Earlier", chat.NoteFileInput{Name: "earlier.md", Markdown: upload("also in another note", uWriter)})
			require.NoError(t, err)
			_, err = f.svc.ticketsSvc.UpdateTicket(author, f.ticket.ID, f.ticket.Title, upload("also in the description", uWriter))
			require.NoError(t, err)
			gone, err := s.PostMessage(author, thread.ID, uWriter, upload("also in a deleted message", uWriter))
			require.NoError(t, err)
			require.NoError(t, s.DeleteMessage(author, gone.ID, uWriter))
			note, _, err := s.PostNote(author, thread.ID, uWriter, "Findings", chat.NoteFileInput{Name: "findings.md", Markdown: markdown})
			require.NoError(t, err)

			require.NoError(t, s.DeleteMessage(as(deleter), note.ID, deleter))

			for name, want := range map[string]bool{
				"only in the note": false, "also in a deleted message": false, "the owner's, only in the note": !takesTheirs,
				"also in the author's message": true, "also in the owner's message": true, "also in another note": true, "also in the description": true,
			} {
				var kept bool
				require.NoError(t, f.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM attachments WHERE id = ?)`, ids[name]).Scan(&kept))
				assert.Equal(t, want, kept, name)
			}
		})
	}
}
