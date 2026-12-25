package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/turnstile"
)

const (
	// emailConnector is the connector whose SMTP server every mail is sent through.
	emailConnector = email.ConnectorID
	// turnstileConnector is the Cloudflare Turnstile widget booking forms pass before they send.
	turnstileConnector = "turnstile"
)

// emailVerifier signs in to the SMTP server before the email connector's fields are stored.
type emailVerifier struct{}

func (emailVerifier) Verify(ctx context.Context, fields map[string]string) error {
	s, err := mail.ParseServer(fields)
	if err != nil {
		return fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	return s.Check(ctx)
}

// turnstileVerifier asks Cloudflare whether it knows the secret key before the Turnstile connector's fields are stored.
type turnstileVerifier struct{}

func (turnstileVerifier) Verify(ctx context.Context, fields map[string]string) error {
	if fields["site_key"] == "" {
		return fmt.Errorf("%w: the site key is required", apperrs.ErrInvalid)
	}
	err := turnstile.CheckSecret(ctx, fields["secret_key"])
	if errors.Is(err, turnstile.ErrBadSecret) {
		return fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	return err
}

// bookingBotCheck checks booking forms against the Turnstile connector, read fresh per request like the mailer.
type bookingBotCheck struct {
	svc *connectors.Service
}

func (b bookingBotCheck) SiteKey(ctx context.Context) string {
	fields, err := b.svc.ManualCredentials(ctx, turnstileConnector)
	if err != nil {
		return ""
	}
	return fields["site_key"]
}

func (b bookingBotCheck) Verify(ctx context.Context, token string) error {
	fields, err := b.svc.ManualCredentials(ctx, turnstileConnector)
	if errors.Is(err, crypto.ErrDecrypt) { // set up, but lost with the auth secret it was sealed with: not switched off
		return fmt.Errorf("%w: this page takes no bookings until its bot check is set up again; tell the person you want to meet", apperrs.ErrConflict)
	}
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	err = turnstile.Verify(ctx, fields["secret_key"], token)
	if errors.Is(err, turnstile.ErrRefused) {
		return fmt.Errorf("%w: the bot check failed; try it again", apperrs.ErrInvalid)
	}
	return err
}

// bookingMailer sends through the instance's mail, so booking invites stop when mail is turned off.
type bookingMailer struct {
	svc *email.Service
}

func (b bookingMailer) Ready(ctx context.Context) bool {
	return b.svc.Ready(ctx)
}

// errBookingMail stands for the mail server's answer, which can quote the address a visitor or a member gave: the error goes
// into the log and, with the failed event, to whoever reads the instance.
var errBookingMail = errors.New("the mail did not go; the Email connector shows why")

func (b bookingMailer) Send(ctx context.Context, m calendar.Mail) error {
	err := b.svc.Send(ctx, mail.Message{To: m.To, Kind: "booking", Subject: m.Subject, Text: m.Text, Invite: m.Invite, Method: m.Method})
	if errors.Is(err, mail.ErrOff) {
		return calendar.ErrMailOff
	}
	if undelivered := (*mail.Undelivered)(nil); errors.As(err, &undelivered) && undelivered.Final {
		return fmt.Errorf("%w: %w", calendar.ErrMailFinal, errBookingMail)
	}
	if err != nil {
		return errBookingMail
	}
	return nil
}

// bookingPeople reads a booking page's member as their profile shows them.
type bookingPeople struct {
	users *storage.UsersRepo
}

func (b bookingPeople) Person(ctx context.Context, userID string) (calendar.Person, error) {
	u, err := b.users.GetUserByID(ctx, userID)
	if err != nil {
		return calendar.Person{}, err
	}
	return calendar.Person{Name: personName(u), Login: u.Login, Timezone: u.Timezone}, nil
}
