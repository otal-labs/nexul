package email

import "github.com/otal-labs/nexul/internal/platform/eventbus"

const (
	TopicMailSent   = "mail.sent"
	TopicMailFailed = "mail.failed"
	// TopicMailDropped is the first mail a project's address dropped in an hour; it tells the project's managers.
	TopicMailDropped = "mail.dropped"
)

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicMailSent, Payload: MailEvent{}},
		{Name: TopicMailFailed, Payload: MailEvent{}},
		{Name: TopicMailDropped, Payload: MailDroppedEvent{}},
	}
}

// MailEvent names one mail the SMTP server took or refused, never its address or text.
type MailEvent struct {
	MessageID string `json:"message_id" jsonschema:"The mail's Message-ID header, without the angle brackets."`
	Kind      string `json:"kind" jsonschema:"What the mail was for: test, invitation, missed or booking."`
	UserID    string `json:"user_id,omitempty" jsonschema:"The person a missed-item mail went to."`
	Error     string `json:"error,omitempty" jsonschema:"Why the server refused it or could not be reached, on mail.failed."`
}

// MailDroppedEvent names the project whose address dropped mail, and why, never a sender or the mail.
type MailDroppedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The project whose address dropped the mail."`
	Reason    string `json:"reason" jsonschema:"Why it was dropped: a cap it reached, such as its sender already filed 10 mails in the last hour, or that a machine sent it, such as an automatic reply or a bounce."`
}
