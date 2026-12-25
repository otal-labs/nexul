package email

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

const (
	TopicMailSent   = "mail.sent"
	TopicMailFailed = "mail.failed"
	// TopicMailDropped is the first mail a project's address dropped in an hour; it tells the project's managers.
	TopicMailDropped = "mail.dropped"
	// TopicSettingsChanged is mail switched on or off, or how mail is received changed; the server's sign-in is a connector.
	TopicSettingsChanged = "mail.settings_changed"
	// TopicPreferenceChanged is a person's missed-item mail set, or turned off from its link, so their other devices refetch it.
	TopicPreferenceChanged = "mail.preference_changed"
	// TopicProjectAddressChanged is a project's mail address turned on, rotated or off, so an open card stops offering the old one.
	TopicProjectAddressChanged = "project.mail_address_changed"
)

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicMailSent, Payload: MailEvent{}},
		{Name: TopicMailFailed, Payload: MailEvent{}},
		{Name: TopicMailDropped, Payload: MailDroppedEvent{}},
		{Name: TopicSettingsChanged, Payload: SettingsChangedEvent{}, Description: "Mail was switched on or off, or how this instance receives mail was changed; the event holds no address and no secret."},
		{Name: TopicPreferenceChanged, Payload: PreferenceChangedEvent{}, Description: "A person's missed-item mail was set, or turned off from the link in one."},
		{Name: TopicProjectAddressChanged, Payload: ProjectAddressChangedEvent{}, Description: "A project's mail address was turned on, made new or turned off; the address itself stays out."},
	}
}

// MailEvent names one mail the SMTP server took or refused, never its text or its address.
type MailEvent struct {
	MessageID string `json:"message_id" jsonschema:"The mail's Message-ID header, without the angle brackets."`
	Kind      string `json:"kind" jsonschema:"What the mail was for: test, invitation, missed, booking, feedback_sign_in or feedback_shipped."`
	UserID    string `json:"user_id,omitempty" jsonschema:"The person a missed-item mail went to."`
	Error     string `json:"error,omitempty" jsonschema:"Why the server refused it or could not be reached, on mail.failed, with every address in its answer cut out."`
}

// MailDroppedEvent names the project whose address dropped mail, and why, never a sender or the mail.
type MailDroppedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The project whose address dropped the mail."`
	Reason    string `json:"reason" jsonschema:"Why it was dropped: a cap it reached, such as its sender already filed 10 mails in the last hour, or that a machine sent it, such as an automatic reply or a bounce."`
}

// PreferenceChangedEvent names whose missed-item mail changed and its level, never the address.
type PreferenceChangedEvent struct {
	UserID string `json:"user_id" jsonschema:"The person whose missed-item mail changed."`
	Level  Level  `json:"level" enum:"off,mentions,all" jsonschema:"What is mailed now."`
}

// ProjectAddressChangedEvent names the project whose address changed, never the address.
type ProjectAddressChangedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The project whose mail address changed."`
	On        bool   `json:"on" jsonschema:"Whether the project has an address now; turning it on again makes a new one."`
	ActorID   string `json:"actor_id" jsonschema:"Who changed it."`
}

// SettingsChangedEvent says who changed the mail settings, and nothing of them.
type SettingsChangedEvent struct {
	ActorID string `json:"actor_id"`
}

func settingsChanged(actorID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSettingsChanged, Payload: SettingsChangedEvent{ActorID: actorID}}
}
