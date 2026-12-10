package email

import "github.com/otal-labs/nexul/internal/platform/eventbus"

const (
	TopicMailSent   = "mail.sent"
	TopicMailFailed = "mail.failed"
)

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicMailSent, Payload: MailEvent{}},
		{Name: TopicMailFailed, Payload: MailEvent{}},
	}
}

// MailEvent names one mail the SMTP server took or refused, never its address or text.
type MailEvent struct {
	MessageID string `json:"message_id" jsonschema:"The mail's Message-ID header, without the angle brackets."`
	Kind      string `json:"kind" jsonschema:"What the mail was for: test, invitation, missed or booking."`
	UserID    string `json:"user_id,omitempty" jsonschema:"The person a missed-item mail went to."`
	Error     string `json:"error,omitempty" jsonschema:"Why the server refused it or could not be reached, on mail.failed."`
}
