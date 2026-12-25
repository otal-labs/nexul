// Package email sends the instance's mail through the SMTP server on its email connector, once an admin turns mail on
// (ADR 0224): test mails, invitation links, booking invites and each person's missed-item mails.
package email

import (
	"fmt"
	"io"
	"time"

	"github.com/otal-labs/nexul/internal/platform/mail"
)

// ConnectorID is the connector whose fields name the SMTP server.
const ConnectorID = "email"

// Settings is the instance's mail as admins see it; the password never leaves the connector.
type Settings struct {
	Configured  bool   `json:"configured"`
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host,omitempty"`
	Port        string `json:"port,omitempty"`
	Username    string `json:"username,omitempty"`
	From        string `json:"from,omitempty"`
	PasswordSet bool   `json:"password_set"`
	// LastError is why the last mail did not go, until one goes; it never holds the password or an address.
	LastError   string     `json:"last_error,omitempty"`
	LastErrorAt *time.Time `json:"last_error_at,omitempty"`
	// InboundEnabled says mail to a project's address files tickets; the signing secret never leaves the server.
	InboundEnabled   bool   `json:"inbound_enabled"`
	InboundAddress   string `json:"inbound_address,omitempty"`
	InboundSecretSet bool   `json:"inbound_secret_set"`
	// RepliesEnabled says a reply to a mail about one ticket posts as a comment on it, from its person's own address.
	RepliesEnabled bool `json:"replies_enabled"`
}

// Patch changes the SMTP server fields given, then the switch; Remove deletes the server, which stops all mail.
type Patch struct {
	Host     *string
	Port     *string
	Username *string
	Password *string
	From     *string
	Enabled  *bool
	Remove   bool
	// The inbound fields given change; an empty secret or address turns inbound mail off.
	InboundEnabled *bool
	InboundAddress *string
	InboundSecret  *string
	RepliesEnabled *bool
}

// Inbound is how mail comes in: the relay's address, the secret it signs each mail with, and the switches.
type Inbound struct {
	Enabled bool
	Address string
	Secret  string
	// SecretLost is set when the stored secret was sealed under another auth secret, as after a restore without the old
	// one; it and the switches it holds off stay stored until a new secret is saved.
	SecretLost bool
	// Replies says a reply to a notification mail posts as a comment; nothing takes replies while Enabled is off.
	Replies bool
}

// ProjectAddress is a project's mail address, empty while it is off or inbound mail is not set up.
type ProjectAddress struct {
	Enabled bool   `json:"enabled"`
	Address string `json:"address,omitempty"`
	// InboundOn says an admin set up inbound mail, without which no address receives anything.
	InboundOn bool `json:"inbound_on"`
	// DroppedLastHour counts the mail to this address that a cap dropped in the hour since the first such drop.
	DroppedLastHour int `json:"dropped_last_hour"`
}

// Delivery is one mail as the relay posts it: the headers its signature covers, and the mail, read only once they pass.
type Delivery struct {
	Timestamp string
	Recipient string
	Signature string
	Body      io.Reader
}

// Outcome is what receiving one mail did.
type Outcome string

const (
	OutcomeFiled     Outcome = "filed"
	OutcomeDuplicate Outcome = "duplicate"
	OutcomeDropped   Outcome = "dropped"
	// OutcomeReplied is a reply posted as a comment on TicketID's thread.
	OutcomeReplied Outcome = "replied"
	// OutcomePosted is a mail to a channel's address posted there as MessageID.
	OutcomePosted Outcome = "posted"
)

// Receipt answers the relay: the ticket a mail filed, or why it filed none.
type Receipt struct {
	Outcome  Outcome `json:"outcome"`
	TicketID string  `json:"ticket_id,omitempty"`
	// MessageID is the channel message a mail to a channel's address posted.
	MessageID string `json:"message_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// Claim is a received mail held for its project while its ticket is filed.
type Claim struct {
	MessageID string
	ProjectID string
	Sender    string
	// TicketID is the id the mail's ticket gets, which finds one that was written before a crash or an error; "" for a reply.
	TicketID string
	At       time.Time
}

// Caps bound how much mail files tickets, counted from Since; a claim older than StaleBefore that filed nothing is taken
// again.
type Caps struct {
	Since time.Time
	// TriesSince is from when a try that filed nothing counts too.
	TriesSince  time.Time
	StaleBefore time.Time
	PerSender   int
	PerProject  int
	PerInstance int
}

// Cap names which hourly cap a mail reached.
type Cap string

const (
	CapSender   Cap = "sender"
	CapProject  Cap = "project"
	CapInstance Cap = "instance"
	// CapChannel is one channel's address; channel mail's total is CapInstance over channel mail alone.
	CapChannel Cap = "channel"
)

// CapError is a mail dropped at a cap; its text, which names no sender, is the reason the relay and the managers see.
type CapError struct {
	Cap   Cap
	Limit int
}

func (e CapError) Error() string {
	switch e.Cap {
	case CapSender:
		return fmt.Sprintf("its sender already filed %d mails in the last hour", e.Limit)
	case CapProject:
		return fmt.Sprintf("this project already received %d mails in the last hour", e.Limit)
	case CapChannel:
		return fmt.Sprintf("this channel's address already received %d mails in the last hour", e.Limit)
	}
	return fmt.Sprintf("this instance already received %d mails in the last hour", e.Limit)
}

// Filing is the ticket a mail becomes; the desk adds the email label and the reporter that names Sender.
type Filing struct {
	// TicketID is the id the ticket is given.
	TicketID    string
	ProjectID   string
	Title       string
	Body        string
	Sender      string
	Attachments []mail.Attachment
}

// ChannelClaim is a received mail held for a channel's email bot while it posts.
type ChannelClaim struct {
	MessageID string
	BotID     string
	Sender    string
	At        time.Time
}

// Channel is a channel's email bot as mail to its address needs it.
type Channel struct {
	BotID string
	// Senders are the addresses and @domains it takes mail from; empty takes anyone who has the address.
	Senders []string
}

// ChannelPost is a mail as its channel's email bot posts it; Key, the mail's Message-ID, posts it once.
type ChannelPost struct {
	BotID       string
	Sender      string
	Body        string
	Key         string
	Attachments []mail.Attachment
}

// ReplyToken is a reply address's secret part, kept as its hash: one person, one ticket, the address it was mailed to.
type ReplyToken struct {
	Hash      string
	UserID    string
	TicketID  string
	Address   string
	ExpiresAt time.Time
}

// ReplyTarget is the ticket a reply address that holds was minted for, and who for.
type ReplyTarget struct {
	UserID    string
	TicketID  string
	ProjectID string
	Address   string
}

// Reply is a comment a reply by mail posts as UserID; Key, the mail's Message-ID, posts it once however often it comes.
type Reply struct {
	UserID   string
	TicketID string
	Body     string
	Key      string
}

// Level is how much of a person's inbox is mailed when it goes unread.
type Level string

const (
	LevelOff      Level = "off"
	LevelMentions Level = "mentions"
	LevelAll      Level = "all"
)

func (l Level) valid() bool { return l == LevelOff || l == LevelMentions || l == LevelAll }

// Preference is one person's missed-item mail; MailOn says whether the instance sends any mail at all.
type Preference struct {
	Address string `json:"address"`
	Level   Level  `json:"level"`
	MailOn  bool   `json:"mail_on"`
}

// PreferencePatch changes the fields given.
type PreferencePatch struct {
	Address *string `json:"address,omitempty"`
	Level   *Level  `json:"level,omitempty"`
}

// StoredPreference is a preference row with what the loop and the unsubscribe link need.
type StoredPreference struct {
	UserID           string
	Address          string
	Level            Level
	MailedThrough    time.Time
	UnsubscribeToken string
}

// Scope is what a person's inbox may show: the workspaces they belong to and the projects they may open there.
type Scope struct {
	WorkspaceIDs []string
	ProjectIDs   []string
}

// Item is one unread inbox item as a missed-item mail lists it.
type Item struct {
	ID            string
	Kind          string
	SubjectType   string
	SubjectID     string
	Title         string
	CreatedAt     time.Time
	WorkspaceSlug string
	WorkspaceName string
	// HeldUntil is when an acknowledgement of the episode the item announced stops holding it back; zero when none.
	HeldUntil time.Time
}
