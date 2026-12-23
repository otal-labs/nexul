package email

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Config wires the email use-cases.
type Config struct {
	Repo      Repo
	Connector Connector
	// Access is what each person's inbox may show; a missed-item mail lists nothing beyond it.
	Access Access
	// Gate checks the email connector's area; nil lets only the server's own calls through.
	Gate Gate
	// InstanceURL is the address links in a mail point at.
	InstanceURL func(ctx context.Context) string
	Logger      *slog.Logger
	Now         func() time.Time
}

// Service is the one place mail leaves the instance.
type Service struct {
	cfg  Config
	desk Desk
	// putOff is RunMissedLoop's alone.
	putOff   map[mailTo]putOff
	channels Channels
	// receiving holds the mails being filed now, by the hash of their text, each with a channel that closes when it ends.
	receiving sync.Map
	// changing has the server's settings, and a person's own mail, changed one change after the other.
	changing turns.Turns
}

// NewService wires the email use-cases.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Service{cfg: cfg, putOff: map[mailTo]putOff{}}
}

func (s *Service) require(ctx context.Context, action permissions.Action) error {
	if s.cfg.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.cfg.Gate.RequireArea(ctx, permissions.ConnectorAreaKey(ConnectorID), action)
}

// Settings is the instance's mail as the email connector's readers see it.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	if err := s.require(ctx, permissions.ConnectorsRead); err != nil {
		return Settings{}, err
	}
	return s.settings(ctx)
}

func (s *Service) settings(ctx context.Context) (Settings, error) {
	on, err := s.cfg.Repo.Enabled(ctx)
	if err != nil {
		return Settings{}, err
	}
	failure, at, err := s.cfg.Repo.Failure(ctx)
	if err != nil {
		return Settings{}, err
	}
	in, err := s.cfg.Repo.Inbound(ctx)
	if err != nil {
		return Settings{}, err
	}
	// Masked again here, for an answer stored before it was masked on the way in.
	st := Settings{Enabled: on, LastError: withoutAddresses(failure, ""), InboundEnabled: in.Enabled, InboundAddress: in.Address, InboundSecretSet: in.Secret != "", RepliesEnabled: in.Replies}
	if failure != "" {
		st.LastErrorAt = &at
	}
	fields, err := s.cfg.Connector.Fields(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return st, nil
	}
	if err != nil {
		return Settings{}, err
	}
	st.Configured, st.Host, st.Port, st.Username, st.From = true, fields["host"], fields["port"], fields["username"], fields["from"]
	st.PasswordSet = fields["password"] != ""
	return st, nil
}

// ErrSettingsOnOwnDevice refuses changing the mail server every notification goes through, or inbound mail, to
// anything but a person's own session.
var ErrSettingsOnOwnDevice = fmt.Errorf("%w: change the mail settings in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Update applies a patch: the server fields, checked by signing in before they are stored, then the switch.
func (s *Service) Update(own identity.OwnDevice, p Patch) (Settings, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.ConnectorsWrite); err != nil {
		return Settings{}, err
	}
	defer s.changing.Take("settings")()
	actor, _ := identity.ActorFromCtx(ctx)
	if p.Remove {
		if err := s.cfg.Connector.Remove(ctx); err != nil {
			return Settings{}, err
		}
		return s.settings(ctx)
	}
	fields := map[string]string{}
	for key, v := range map[string]*string{"host": p.Host, "port": p.Port, "username": p.Username, "password": p.Password, "from": p.From} {
		if v != nil {
			fields[key] = *v
		}
	}
	if len(fields) > 0 {
		if err := s.cfg.Connector.Save(ctx, actor.ID, fields); err != nil {
			return Settings{}, err
		}
	}
	if p.Enabled != nil {
		if err := s.cfg.Repo.SetEnabled(ctx, *p.Enabled, actor.ID, s.cfg.Now().UTC()); err != nil {
			return Settings{}, err
		}
	}
	if err := s.updateInbound(ctx, p, actor.ID); err != nil {
		return Settings{}, err
	}
	return s.settings(ctx)
}

// SendTest mails to from the configured server, with mail on or off, so an admin can check it before turning it on.
func (s *Service) SendTest(ctx context.Context, to string) error {
	if err := s.require(ctx, permissions.ConnectorsWrite); err != nil {
		return err
	}
	addr, err := parseAddress(to)
	if err != nil {
		return err
	}
	return s.deliver(ctx, mail.Message{
		To: addr, Kind: "test", Subject: "Test mail from " + s.instanceURL(ctx),
		// The time keeps each test's derived Message-ID apart, so a provider never drops a second test as a duplicate.
		Text: "This is a test mail from " + s.instanceURL(ctx) + ", sent " + s.cfg.Now().UTC().Format(time.RFC1123) + ". The SMTP server on the Email connector works.\n",
	}, "")
}

// Ready says whether a send would go out now.
func (s *Service) Ready(ctx context.Context) bool {
	on, err := s.cfg.Repo.Enabled(ctx)
	if err != nil || !on {
		return false
	}
	_, err = s.cfg.Connector.Fields(ctx)
	return err == nil
}

// Send mails m through the instance's SMTP server once mail is on; it is mail.ErrOff otherwise. It is the seam other
// domains reach mail through, with a port of their own over this method.
func (s *Service) Send(ctx context.Context, m mail.Message) error {
	on, err := s.cfg.Repo.Enabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return mail.ErrOff
	}
	return s.deliver(ctx, m, "")
}

// errNotSent is deliver's error when a mail did not go; a mail.Undelivered under it is about the mail itself.
var errNotSent = errors.New("the SMTP server did not take the mail")

// recordWait bounds writing down a send, which goes on when the server is told to stop: a mail that went and is not
// written down is sent again.
const recordWait = 10 * time.Second

// deliver sends m and records mail.sent or mail.failed without its text or its address, which the mail server's answer
// can quote: automations hear mail.failed, and no page shows anyone else who a mail of any kind went to.
func (s *Service) deliver(ctx context.Context, m mail.Message, userID string) error {
	fields, err := s.cfg.Connector.Fields(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return mail.ErrOff
	}
	if err != nil {
		return err
	}
	server, err := mail.ParseServer(fields)
	if err != nil {
		return fmt.Errorf("%w: the email connector's %w", apperrs.ErrInvalid, err)
	}
	if m.ID == "" {
		m.ID = stableID(m)
	}
	from, err := netmail.ParseAddress(server.From)
	if err != nil {
		return fmt.Errorf("%w: the email connector's from: %w", apperrs.ErrInvalid, err)
	}
	ev := MailEvent{MessageID: m.ID + "@" + from.Address[strings.LastIndex(from.Address, "@")+1:], Kind: m.Kind, UserID: userID}
	sendErr := server.Send(ctx, m)
	topic, failure := TopicMailSent, ""
	if sendErr != nil {
		failure = withoutAddresses(sendErr.Error(), m.To)
		topic, ev.Error = TopicMailFailed, failure
		s.cfg.Logger.Warn("mail not sent", "kind", m.Kind, "message_id", ev.MessageID, "error", failure)
	}
	record, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordWait)
	defer cancel()
	if err := s.cfg.Repo.Delivered(record, eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: ev}, failure, s.cfg.Now().UTC()); err != nil {
		return errors.Join(sendErr, fmt.Errorf("record %s: %w", topic, err))
	}
	if sendErr != nil {
		return fmt.Errorf("%w: %w: %w", apperrs.ErrInvalid, errNotSent, sendErr)
	}
	return nil
}

var mailAddress = regexp.MustCompile(`[^\s<>"'(),;:]+@[^\s<>"'(),;:]+`)

// withoutAddresses is a mail server's answer for whoever runs the instance: it can quote the address a person gave for
// their own mail, which is theirs alone, or only the part of to before the @.
func withoutAddresses(answer, to string) string {
	answer = mailAddress.ReplaceAllString(answer, "[address]")
	name, _, ok := strings.Cut(to, "@")
	if !ok || name == "" {
		return answer
	}
	return regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(name)+`\b`).ReplaceAllString(answer, "[address]")
}

// stableID derives the Message-ID from what the mail says, so the same mail sent again keeps its id.
func stableID(m mail.Message) string {
	sum := sha256.Sum256([]byte(m.Kind + "\x00" + m.To + "\x00" + m.Subject + "\x00" + m.Text))
	kind := m.Kind
	if kind == "" {
		kind = "mail"
	}
	return kind + "." + hex.EncodeToString(sum[:12])
}

func (s *Service) instanceURL(ctx context.Context) string {
	if s.cfg.InstanceURL == nil {
		return ""
	}
	return strings.TrimRight(s.cfg.InstanceURL(ctx), "/")
}

// parseAddress takes one bare address, such as alice@example.com.
func parseAddress(raw string) (string, error) {
	a, err := netmail.ParseAddress(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%w: %q is not an email address such as alice@example.com", apperrs.ErrInvalid, raw)
	}
	return a.Address, nil
}

// Preference is the caller's own missed-item mail, off for someone who never set it and to someone viewing as them.
func (s *Service) Preference(ctx context.Context, userID string) (Preference, error) {
	if identity.InView(ctx) {
		return Preference{Level: LevelOff, MailOn: s.Ready(ctx)}, nil
	}
	p, err := s.cfg.Repo.Preference(ctx, userID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return Preference{Level: LevelOff, MailOn: s.Ready(ctx)}, nil
	}
	if err != nil {
		return Preference{}, err
	}
	return Preference{Address: p.Address, Level: p.Level, MailOn: s.Ready(ctx)}, nil
}

// SetPreference changes the caller's own missed-item mail. Turning it on mails only what arrives from then on, and a
// new address gets a new unsubscribe link, so a link sent to the old one stops working.
func (s *Service) SetPreference(ctx context.Context, userID string, patch PreferencePatch) (Preference, error) {
	if userID == "" {
		return Preference{}, fmt.Errorf("%w: sign in first", apperrs.ErrUnauthorized)
	}
	defer s.changing.Take("preference " + userID)()
	now := s.cfg.Now().UTC()
	cur, err := s.cfg.Repo.Preference(ctx, userID)
	if errors.Is(err, apperrs.ErrNotFound) {
		cur, err = StoredPreference{UserID: userID, Level: LevelOff, MailedThrough: now}, nil
	}
	if err != nil {
		return Preference{}, err
	}
	next, err := patched(cur, patch)
	if err != nil {
		return Preference{}, err
	}
	if next.Level != LevelOff {
		gone, err := s.unsubscribed(ctx, next.Address)
		if err != nil {
			return Preference{}, err
		}
		if gone {
			return Preference{}, fmt.Errorf("%w: %s unsubscribed from these mails, so Nexul never mails it again; give another address", apperrs.ErrInvalid, next.Address)
		}
	}
	if cur.Level == LevelOff && next.Level != LevelOff {
		next.MailedThrough = now
	}
	if next.UnsubscribeToken == "" || next.Address != cur.Address {
		next.UnsubscribeToken = newToken()
	}
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPreferenceChanged, Payload: PreferenceChangedEvent{UserID: userID, Level: next.Level}}
	if err := s.cfg.Repo.SavePreference(ctx, next, now, ev); err != nil {
		return Preference{}, err
	}
	return Preference{Address: next.Address, Level: next.Level, MailOn: s.Ready(ctx)}, nil
}

// unsubscribed asks for address as it is stored now and as it once was, without quotes.
func (s *Service) unsubscribed(ctx context.Context, address string) (bool, error) {
	gone, err := s.cfg.Repo.Unsubscribed(ctx, address)
	if err != nil || gone {
		return gone, err
	}
	bare, err := netmail.ParseAddress(address)
	if err != nil || bare.Address == address {
		return false, nil //nolint:nilerr // an address stored without its quotes is asked for as it is
	}
	return s.cfg.Repo.Unsubscribed(ctx, bare.Address)
}

// patched applies patch to cur and checks the result can be mailed.
func patched(cur StoredPreference, patch PreferencePatch) (StoredPreference, error) {
	next := cur
	if patch.Address != nil {
		next.Address = ""
		if strings.TrimSpace(*patch.Address) != "" {
			addr, err := parseAddress(*patch.Address)
			if err != nil {
				return next, err
			}
			next.Address = mail.QuoteAddress(addr)
		}
	}
	if patch.Level != nil {
		if !patch.Level.valid() {
			return next, fmt.Errorf("%w: level is off, mentions or all, not %q", apperrs.ErrInvalid, *patch.Level)
		}
		next.Level = *patch.Level
	}
	if next.Level != LevelOff && next.Address == "" {
		return next, fmt.Errorf("%w: give an address to mail missed items to", apperrs.ErrInvalid)
	}
	return next, nil
}

// Unsubscribe turns missed-item mail off for whoever the link was mailed to, without signing in.
func (s *Service) Unsubscribe(ctx context.Context, token string) error {
	p, err := s.cfg.Repo.PreferenceByToken(ctx, strings.TrimSpace(token))
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w: this link no longer works; missed-item emails are turned off in Settings, Notifications", apperrs.ErrNotFound)
	}
	if err != nil {
		return err
	}
	p.Level = LevelOff
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPreferenceChanged, Payload: PreferenceChangedEvent{UserID: p.UserID, Level: p.Level}}
	return s.cfg.Repo.Unsubscribe(ctx, p, s.cfg.Now().UTC(), ev)
}

func newToken() string {
	token := crypto.RandomHex(24)
	redact.Learn(token)
	return token
}
