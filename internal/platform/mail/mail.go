// Package mail sends email through an SMTP server with the standard library: a text body and a calendar invite.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// ErrOff is a send while the instance's mail is off or no SMTP server is set; a domain behind its own port over the
// sender tells it from a refusal by the server with errors.Is.
var ErrOff = fmt.Errorf("%w: email is off; an admin sets the SMTP server and turns mail on under Settings, Connectors, Email", apperrs.ErrInvalid)

// Server is an SMTP server and the account mail is sent from.
type Server struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender as a mail header writes it, such as "Acme calls <calls@example.com>".
	From string
}

// Message is one email; Invite, when set, is attached as an iCalendar file with its iTIP Method.
type Message struct {
	To      string
	Subject string
	Text    string
	Invite  []byte
	Method  string
	// Kind names what the mail is for, such as invitation or test, in the mail events.
	Kind string
	// ID is the Message-ID's left part, derived from what the mail is about so a resend keeps it; empty makes one up.
	ID string
	// Unsubscribe is the https link that stops mail like this one, sent as List-Unsubscribe.
	Unsubscribe string
	// ReplyTo is the address a reply goes to, such as a reply address minted for this one mail; empty sends none.
	ReplyTo string
}

// ParseServer reads the email connector's fields: host, port, username, password and from.
func ParseServer(fields map[string]string) (Server, error) {
	port, err := strconv.Atoi(strings.TrimSpace(fields["port"]))
	if err != nil || port < 1 || port > 65535 {
		return Server{}, fmt.Errorf("port %q is not a port such as 587", fields["port"])
	}
	s := Server{Host: strings.TrimSpace(fields["host"]), Port: port, Username: fields["username"], Password: fields["password"], From: strings.TrimSpace(fields["from"])}
	if s.Host == "" {
		return Server{}, errors.New("a host is required, such as smtp.example.com")
	}
	if _, err := netmail.ParseAddress(s.From); err != nil {
		return Server{}, fmt.Errorf("from %q is not an address such as Acme <calls@example.com>", s.From)
	}
	return s, nil
}

// Check signs in to the server and leaves, sending nothing.
func (s Server) Check(ctx context.Context) error {
	c, err := s.open(ctx)
	if err != nil {
		return err
	}
	defer closeQuietly(c)
	return c.Quit()
}

// Undelivered is a failed send that is about this one mail, so the next one may still go: it can't be written, or it failed
// once the server had let the sender in. Any other error of a send says only that the server could not be used.
type Undelivered struct {
	// Final is a mail to not send again: a 5xx reply, one that can't be written, or one the server took and never answered.
	// Any other is worth a later try: a 4xx reply, or a connection that dropped before the whole mail was there.
	Final bool
	err   error
}

func (u *Undelivered) Error() string { return u.err.Error() }
func (u *Undelivered) Unwrap() error { return u.err }

func undelivered(step string, err error) error {
	var code *textproto.Error
	return &Undelivered{Final: errors.As(err, &code) && code.Code >= 500, err: fmt.Errorf("smtp %s: %w", step, err)}
}

// maxAddress is the longest address SMTP carries (RFC 5321).
const maxAddress = 254

// ParseAddress takes one bare address someone typed, such as alice@example.com.
func ParseAddress(raw string) (string, error) {
	a, err := netmail.ParseAddress(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%w: %q is not an email address such as alice@example.com", apperrs.ErrInvalid, raw)
	}
	if len(a.Address) > maxAddress {
		return "", fmt.Errorf("%w: that is not an email address such as alice@example.com: one has at most %d characters", apperrs.ErrInvalid, maxAddress)
	}
	return a.Address, nil
}

// QuoteAddress writes a parsed address so that it parses again, which one with a space in its local part needs quotes for.
func QuoteAddress(address string) string {
	return strings.TrimSuffix(strings.TrimPrefix((&netmail.Address{Address: address}).String(), "<"), ">")
}

// parseTo also takes an address that was stored without the quotes it needs.
func parseTo(raw string) (*netmail.Address, error) {
	to, err := netmail.ParseAddress(raw)
	if err == nil {
		return to, nil
	}
	if quoted, qerr := netmail.ParseAddress(QuoteAddress(raw)); qerr == nil {
		return quoted, nil
	}
	return nil, err
}

// Send delivers one message.
func (s Server) Send(ctx context.Context, m Message) error {
	from, err := netmail.ParseAddress(s.From)
	if err != nil {
		return fmt.Errorf("parse from: %w", err)
	}
	to, err := parseTo(m.To)
	if err != nil {
		return &Undelivered{Final: true, err: fmt.Errorf("parse to: %w", err)}
	}
	body, err := Compose(from, to, m, time.Now())
	if err != nil {
		return &Undelivered{Final: true, err: err}
	}
	c, err := s.open(ctx)
	if err != nil {
		return err
	}
	defer closeQuietly(c)
	if err := c.Mail(QuoteAddress(from.Address)); err != nil {
		return undelivered("mail from", err)
	}
	if err := c.Rcpt(QuoteAddress(to.Address)); err != nil {
		return undelivered("rcpt to", err)
	}
	w, err := c.Data()
	if err != nil {
		return undelivered("data", err)
	}
	if _, err := w.Write(body); err != nil {
		return undelivered("write", err)
	}
	if err := c.Text.W.Flush(); err != nil {
		return undelivered("write", err)
	}
	if err := w.Close(); err != nil {
		return ended(err)
	}
	_ = c.Quit() //nolint:errcheck // the server has taken the mail; an error here would have it sent twice
	return nil
}

// ended is what the server said to the whole mail. Without an answer it may well have it, so the mail is not sent again.
func ended(err error) error {
	var code *textproto.Error
	if errors.As(err, &code) {
		return undelivered("end data", err)
	}
	return &Undelivered{Final: true, err: fmt.Errorf("the SMTP server took the mail and gave no answer, so it may have arrived: %w", err)}
}

// open connects, with TLS from the start on port 465 and through STARTTLS otherwise, and signs in.
func (s Server) open(ctx context.Context) (*smtp.Client, error) {
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	// An admin sets the host, and a mail server on the instance's own network is usual (ADR 0328).
	conn, err := netguard.OutboundDialer(15*time.Second, netguard.SetByAdmin).DialContext(ctx, "tcp", addr)
	if rule := netguard.RuleOf(err); rule != "" {
		return nil, fmt.Errorf("connect to %s: %w: its address is %s", addr, netguard.ErrRefused, rule)
	}
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", addr, err)
	}
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, errors.Join(fmt.Errorf("set deadline: %w", err), conn.Close())
	}
	tlsConfig := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if s.Port == 465 {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("smtp hello from %s: %w", addr, err), conn.Close())
	}
	if ok, _ := c.Extension("STARTTLS"); ok && s.Port != 465 {
		if err := c.StartTLS(tlsConfig); err != nil {
			return nil, errors.Join(fmt.Errorf("starttls with %s: %w", addr, err), c.Close())
		}
	}
	if s.Username == "" {
		return c, nil
	}
	// PlainAuth refuses to send the password over a connection without TLS, except to localhost.
	if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
		return nil, errors.Join(fmt.Errorf("sign in to %s: %w", addr, err), c.Close())
	}
	return c, nil
}

func closeQuietly(c *smtp.Client) {
	//nolint:errcheck // The message is already sent or refused by now; a failed close changes neither.
	_ = c.Close()
}

// Compose writes m as a MIME message: the text, and the invite as a text/calendar attachment mail clients offer to add.
func Compose(from, to *netmail.Address, m Message, now time.Time) ([]byte, error) {
	if strings.ContainsAny(m.Subject, "\r\n") {
		return nil, errors.New("a subject is one line")
	}
	if strings.ContainsAny(m.Unsubscribe, "\r\n<> ") {
		return nil, errors.New("an unsubscribe link is one url")
	}
	if strings.ContainsAny(m.ReplyTo, "\r\n<> ,") {
		return nil, errors.New("a reply address is one bare address")
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	id, err := messageID(m.ID)
	if err != nil {
		return nil, err
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	head := []string{
		"From: " + from.String(),
		"To: " + to.String(),
		"Subject: " + mime.QEncoding.Encode("utf-8", m.Subject),
		"Date: " + now.Format(time.RFC1123Z),
		"Message-ID: <" + id + "@" + domain + ">",
		// RFC 3834: an automatic sender says so, so auto-responders and loop guards leave it alone.
		"Auto-Submitted: auto-generated",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=" + mw.Boundary(),
	}
	if m.Unsubscribe != "" {
		head = append(head, "List-Unsubscribe: <"+m.Unsubscribe+">")
	}
	if m.ReplyTo != "" {
		head = append(head, "Reply-To: <"+m.ReplyTo+">")
	}
	out := bytes.NewBufferString(strings.Join(head, "\r\n") + "\r\n\r\n")

	text, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return nil, err
	}
	qp := quotedprintable.NewWriter(text)
	if _, err := qp.Write([]byte(strings.ReplaceAll(m.Text, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	if len(m.Invite) > 0 {
		cal, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {"text/calendar; charset=utf-8; method=" + m.Method},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {`attachment; filename="invite.ics"`},
		})
		if err != nil {
			return nil, err
		}
		if _, err := cal.Write([]byte(wrapped(base64.StdEncoding.EncodeToString(m.Invite)))); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	out.Write(buf.Bytes())
	return out.Bytes(), nil
}

// messageID is id when it is safe in a header, or random hex when id is empty.
func messageID(id string) (string, error) {
	if id == "" {
		return crypto.RandomHex(12), nil
	}
	for _, r := range id {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-_", r) {
			return "", fmt.Errorf("message id %q holds a character a header cannot", id)
		}
	}
	return id, nil
}

// wrapped breaks base64 into the 76 character lines MIME asks for.
func wrapped(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	b.WriteString(s + "\r\n")
	return b.String()
}
