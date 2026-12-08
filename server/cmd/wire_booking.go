package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/connectors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/turnstile"
)

const (
	// emailConnector is the connector whose SMTP server booking invites are sent through.
	emailConnector = "email"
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

// bookingMailer sends through the email connector, read fresh per mail so a changed server applies at once.
type bookingMailer struct {
	svc *connectors.Service
}

func (b bookingMailer) Ready(ctx context.Context) bool {
	_, err := b.svc.ManualCredentials(ctx, emailConnector)
	return err == nil
}

func (b bookingMailer) Send(ctx context.Context, m calendar.Mail) error {
	fields, err := b.svc.ManualCredentials(ctx, emailConnector)
	if errors.Is(err, apperrs.ErrNotFound) {
		return calendar.ErrMailOff
	}
	if err != nil {
		return err
	}
	s, err := mail.ParseServer(fields)
	if err != nil {
		return err
	}
	return s.Send(ctx, mail.Message{To: m.To, Subject: m.Subject, Text: m.Text, Invite: m.Invite, Method: m.Method})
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
	name := u.Name
	if u.DisplayName != nil && *u.DisplayName != "" {
		name = *u.DisplayName
	}
	if name == "" {
		name = u.Login
	}
	return calendar.Person{Name: name, Login: u.Login, Timezone: u.Timezone}, nil
}
