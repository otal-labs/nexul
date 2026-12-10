// Package email sends the instance's mail through the SMTP server on its email connector, once an admin turns mail on
// (ADR 0222): test mails, invitation links, booking invites and each person's missed-item mails.
package email

import (
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// ConnectorID is the connector whose fields name the SMTP server.
const ConnectorID = "email"

// ErrOff is a send while mail is off or no SMTP server is set.
var ErrOff = fmt.Errorf("%w: email is off; an admin sets the SMTP server and turns mail on under Settings, Connectors, Email", apperrs.ErrInvalid)

// Settings is the instance's mail as admins see it; the password never leaves the connector.
type Settings struct {
	Configured  bool   `json:"configured"`
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host,omitempty"`
	Port        string `json:"port,omitempty"`
	Username    string `json:"username,omitempty"`
	From        string `json:"from,omitempty"`
	PasswordSet bool   `json:"password_set"`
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

// Due is a person with unread items newer than their last mail, and the oldest of those.
type Due struct {
	StoredPreference
	Oldest time.Time
}

// Item is one unread inbox item as a missed-item mail lists it.
type Item struct {
	ID            string
	Kind          string
	Title         string
	CreatedAt     time.Time
	WorkspaceSlug string
	WorkspaceName string
}
