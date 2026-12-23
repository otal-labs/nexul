package attachments

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Topics published by the attachments domain.
const (
	TopicAdded   = "attachment.added"
	TopicDeleted = "attachment.deleted"
)

// Topics returns every topic the attachments domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicAdded, Payload: Event{}, Description: "A file was added to a ticket or a doc, pasted into its text or by itself. A file in a conversation or on a memory publishes nothing."},
		{Name: TopicDeleted, Payload: Event{}, Description: "A file was deleted from a ticket or a doc by itself. One that goes with its ticket or doc publishes nothing."},
	}
}

// Event names a ticket's or a doc's file without its bytes, which are read from GET /api/attachments/{id}.
type Event struct {
	AttachmentID string `json:"attachment_id"`
	Name         string `json:"name" jsonschema:"The file's name, as whoever sent it named it."`
	TicketID     string `json:"ticket_id,omitempty" jsonschema:"The ticket the file is on; empty for a doc's file."`
	DocID        string `json:"doc_id,omitempty" jsonschema:"The doc the file is on; empty for a ticket's file."`
	UploadedBy   string `json:"uploaded_by,omitempty" jsonschema:"The user who uploaded it; empty when it came with a mail, so no member chose its name."`
	ActorID      string `json:"actor_id,omitempty" jsonschema:"The user who added or deleted it; empty for the server itself."`
}

// events is topic about a for a ticket's or a doc's file, and nothing for any other: a conversation's files show with its
// messages, which have events of their own.
func events(topic string, a *Attachment, actorID string) []eventbus.OutboxEvent {
	if a.TicketID == "" && a.DocID == "" {
		return nil
	}
	return []eventbus.OutboxEvent{{ID: ids.New(), Topic: topic, Payload: Event{
		AttachmentID: a.ID, Name: a.Name, TicketID: a.TicketID, DocID: a.DocID, UploadedBy: a.UploadedBy, ActorID: actorID,
	}}}
}
