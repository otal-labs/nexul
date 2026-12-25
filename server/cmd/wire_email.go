package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// mailLabel marks every ticket a received mail filed.
const mailLabel = "email"

// mailDesk files a received mail as a ticket in the project's backlog, with its files, for no person; a reply posts as
// the person its address was mailed to.
type mailDesk struct {
	desk     issueDesk
	files    *attachments.Service
	chat     *chat.Service
	projects *storage.ProjectsRepo
	merges   ticketMerges
}

// ticketMerges reads a ticket's merge record.
type ticketMerges interface {
	GetMerge(ctx context.Context, ticketID string) (*tickets.Merge, error)
}

func (d mailDesk) FileMail(ctx context.Context, f email.Filing) (string, error) {
	t, err := d.desk.fileInBacklog(ctx, f.TicketID, f.ProjectID, f.Title, f.Body, "", tickets.Reporter{Kind: tickets.ReporterKindEmail, Source: f.Sender}, false)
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

// PostReply posts r on its ticket's thread as its person, checked as if they posted it, with no mention parsed, so it
// notifies nobody and starts no @Agent turn.
func (d mailDesk) PostReply(ctx context.Context, r email.Reply) error {
	ctx = identity.WithActor(ctx, identity.Actor{ID: r.UserID})
	id, err := survivor(ctx, d.merges, r.TicketID)
	if err != nil {
		return err
	}
	t, err := d.desk.tickets.Get(ctx, id)
	if err != nil {
		return err
	}
	project, err := d.projects.Get(ctx, t.ProjectID)
	if err != nil {
		return err
	}
	thread, err := d.chat.GetOrCreateTicketThread(ctx, project.WorkspaceID, t.ID, r.UserID)
	if err != nil {
		return err
	}
	return d.chat.PostHarnessMessage(ctx, thread.ID, r.UserID, r.Body, chat.ViaEmail, "mail\x00"+r.Key, time.Now())
}

// survivor is the ticket id was merged into, through every later merge, since a merge moved its thread and pull requests
// there and one left on the duplicate would sit where nobody looks; id itself when it is not merged.
func survivor(ctx context.Context, merges ticketMerges, id string) (string, error) {
	for range maxMergeHops {
		m, err := merges.GetMerge(ctx, id)
		if errors.Is(err, apperrs.ErrNotFound) {
			return id, nil
		}
		if err != nil {
			return "", err
		}
		if m.State != tickets.MergeMerged {
			return id, nil
		}
		id = m.IntoID
	}
	return id, nil
}

// maxMergeHops bounds following merges; a merge refuses a merged ticket on either side, so a chain only grows by a
// survivor being merged in turn.
const maxMergeHops = 16

// intakeDesk files a stranger's intake form submission as a ticket in the project's backlog, with its images, for no
// person, the way a received mail is filed (ADR 0300).
type intakeDesk struct {
	desk  issueDesk
	files *attachments.Service
}

func (d intakeDesk) FileIntake(ctx context.Context, projectID string, sub tickets.IntakeSubmission) (string, error) {
	t, err := d.desk.fileInBacklog(ctx, "", projectID, sub.Title, sub.Description, "", tickets.Reporter{Kind: tickets.ReporterKindForm, Source: sub.Email}, false, sub.Cap)
	if err != nil {
		return "", err
	}
	var errs []error
	if _, err := d.desk.tickets.AddLabel(ctx, t.ID, tickets.IntakeLabel); err != nil {
		errs = append(errs, fmt.Errorf("label ticket %s: %w", t.ID, err))
	}
	for _, f := range sub.Files {
		if _, err := d.files.Attach(ctx, t.ID, f.Name, f.Data); err != nil {
			errs = append(errs, fmt.Errorf("attach %s: %w", f.Name, err))
		}
	}
	// The report is filed: the sender is answered so, or a retry would file it twice; what went missing is logged.
	if err := errors.Join(errs...); err != nil {
		slog.ErrorContext(ctx, "intake report filed without all of its label and files", "ticket_id", t.ID, "error", err)
	}
	return t.ID, nil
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
