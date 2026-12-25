package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ deploy.TicketDesk = crashTicketDesk{}

// crashTicketDesk adapts tickets and chat to deploy's TicketDesk seam (ADR 0017). It runs from event consumers, so a
// ticket it files has no person behind it, and a comment is a system message in the ticket's thread posted for the
// project's workspace Owner, who is also the thread's first participant.
type crashTicketDesk struct {
	tickets  *tickets.Service
	chat     *chat.Service
	statuses *storage.StatusesRepo
	types    *storage.TicketTypesRepo
	projects *storage.ProjectsRepo
	users    *storage.UsersRepo
	merges   *storage.TicketsRepo
	// quiet files a ticket no auto play starts on, for a finding whose readers decide what to run.
	quiet bool
}

// File gives the ticket the project's default type; a bug type needs a found-in, which no one can name here, so it is marked unknown.
func (d crashTicketDesk) File(ctx context.Context, key, projectID, title, body, developer string) (string, error) {
	typeID, err := d.types.FirstType(ctx, projectID)
	if err != nil {
		return "", err
	}
	// Its title and body are made of names that may be long already, and a crash has nobody to refuse.
	title = limits.CutName(title)
	body, _ = richtext.Fit(body)
	opt := tickets.CreateOptions{TypeID: typeID, Quiet: d.quiet}
	if key != "" {
		opt.ID = ids.From("filed-ticket\x00" + key)
	}
	if typeID != "" {
		name, err := d.types.TypeName(ctx, typeID)
		if err != nil {
			return "", err
		}
		opt.OriginUnknown = tickets.IsBugType(name)
	}
	t, err := createOwned(ctx, d.tickets, projectID, title, body, developer, opt)
	if errors.Is(err, apperrs.ErrConflict) && opt.ID != "" {
		return d.filedBefore(ctx, projectID, title, body, developer, opt)
	}
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// filedBefore is the ticket opt's id was already filed under while it is open. A done one is an earlier trouble's whose
// successor was deleted, taking the record of both with it, so this one gets a ticket of its own.
func (d crashTicketDesk) filedBefore(ctx context.Context, projectID, title, body, developer string, opt tickets.CreateOptions) (string, error) {
	open, err := d.Open(ctx, projectID, opt.ID)
	if err != nil || open {
		return opt.ID, err
	}
	opt.ID = ""
	t, err := createOwned(ctx, d.tickets, projectID, title, body, developer, opt)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// createOwned files the ticket with its owner as developer, and without one when the owner lost the project since its
// ownership was read: the alert matters more than who it names.
func createOwned(ctx context.Context, svc *tickets.Service, projectID, title, body, developer string, opt tickets.CreateOptions) (*tickets.Ticket, error) {
	t, err := svc.Create(ctx, projectID, title, body, "", developer, opt)
	if err == nil || developer == "" || !errors.Is(err, apperrs.ErrInvalid) {
		return t, err
	}
	return svc.Create(ctx, projectID, title, body, "", "", opt)
}

// Open treats a ticket in a done column, or in the legacy done or closed status, as finished, and one merged into another
// as open while that one is: a campaign goes on naming the ticket it filed. One in another workspace than projectID's is not.
func (d crashTicketDesk) Open(ctx context.Context, projectID, ticketID string) (bool, error) {
	m, err := d.merges.GetMerge(ctx, ticketID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return false, err
	}
	if err == nil && m.State == tickets.MergeMerged {
		return d.Open(ctx, projectID, m.IntoID)
	}
	t, err := d.tickets.Get(ctx, ticketID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if here, err := d.shareWorkspace(ctx, projectID, t.ProjectID); err != nil || !here {
		return false, err
	}
	done, err := ticketDone(ctx, d.statuses, t)
	return !done, err
}

func (d crashTicketDesk) shareWorkspace(ctx context.Context, a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	one, err := d.projects.Get(ctx, a)
	if err != nil {
		return false, err
	}
	other, err := d.projects.Get(ctx, b)
	if err != nil {
		return false, err
	}
	return one.WorkspaceID == other.WorkspaceID, nil
}

// ticketDone is a ticket in a done column, or in the legacy done or closed status.
func ticketDone(ctx context.Context, statuses *storage.StatusesRepo, t *tickets.Ticket) (bool, error) {
	if t.Status == tickets.StatusDone || t.Status == tickets.StatusClosed {
		return true, nil
	}
	column, err := statuses.Get(ctx, string(t.Status))
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return column.Kind == workspace.StatusKindDone, nil
}

func (d crashTicketDesk) Comment(ctx context.Context, ticketID, body string) error {
	t, err := d.tickets.Get(ctx, ticketID)
	if err != nil {
		return err
	}
	project, err := d.projects.Get(ctx, t.ProjectID)
	if err != nil {
		return err
	}
	owner, err := d.users.FirstWorkspaceOwner(ctx, project.WorkspaceID)
	if err != nil {
		return fmt.Errorf("find an owner of workspace %s to post for: %w", project.WorkspaceID, err)
	}
	thread, err := d.chat.GetOrCreateTicketThread(ctx, project.WorkspaceID, ticketID, owner)
	if err != nil {
		return err
	}
	_, err = d.chat.PostSystemMessage(ctx, thread.ID, owner, body)
	return err
}
