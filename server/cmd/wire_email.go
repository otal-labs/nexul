package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// mailLabel marks every ticket a received mail filed.
const mailLabel = "email"

// mailDesk files a received mail as a ticket in the project's backlog, with its files; it runs for no person.
type mailDesk struct {
	desk  issueDesk
	files *attachments.Service
}

func (d mailDesk) FileMail(ctx context.Context, f email.Filing) (string, error) {
	t, err := d.desk.fileInBacklog(ctx, f.ProjectID, f.Title, f.Body, "", tickets.Reporter{Kind: tickets.ReporterKindEmail, Source: f.Sender}, false)
	if err != nil {
		return "", err
	}
	var errs []error
	if _, err := d.desk.tickets.AddLabel(ctx, t.ID, mailLabel); err != nil {
		errs = append(errs, fmt.Errorf("label ticket %s: %w", t.ID, err))
	}
	for _, a := range f.Attachments {
		if _, err := d.files.Attach(ctx, t.ID, a.Name, a.Data); err != nil {
			errs = append(errs, fmt.Errorf("attach %s: %w", a.Name, err))
		}
	}
	return t.ID, errors.Join(errs...)
}

// emailConnectorFields reads and writes the email connector's fields for the email use-cases.
type emailConnectorFields struct {
	svc *connectors.Service
}

func (c emailConnectorFields) Fields(ctx context.Context) (map[string]string, error) {
	return c.svc.ManualCredentials(ctx, emailConnector)
}

func (c emailConnectorFields) Save(ctx context.Context, userID string, fields map[string]string) error {
	_, err := c.svc.PatchManualCredentials(ctx, emailConnector, userID, fields)
	return err
}

func (c emailConnectorFields) Remove(ctx context.Context) error {
	return c.svc.Disconnect(ctx, emailConnector)
}

// mailPreferences lets notification_update change someone's missed-item mail.
type mailPreferences struct {
	svc *email.Service
}

func (m mailPreferences) SetMailPreference(ctx context.Context, userID string, address, level *string) (workspace.MailPreference, error) {
	patch := email.PreferencePatch{Address: address}
	if level != nil {
		l := email.Level(*level)
		patch.Level = &l
	}
	p, err := m.svc.SetPreference(ctx, userID, patch)
	return workspace.MailPreference{Address: p.Address, Level: string(p.Level), MailOn: p.MailOn}, err
}

// instanceURLString is the instance URL, or empty when it cannot be read, for links in a mail.
func instanceURLString(read func(context.Context) (string, error)) func(context.Context) string {
	return func(ctx context.Context) string {
		u, err := read(ctx)
		if err != nil {
			return ""
		}
		return u
	}
}
