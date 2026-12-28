package main

import (
	"context"
	"errors"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/mentions"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
)

// mentionTicketSource adapts tickets to mentions.TicketSource so mentions never imports tickets (ADR 0017).
type mentionTicketSource struct {
	repo *storage.TicketsRepo
	svc  *tickets.Service
}

func (a mentionTicketSource) GetByID(ctx context.Context, id string) (*mentions.Ticket, error) {
	t, err := a.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return ticketToMentionTicket(t), nil
}

func (a mentionTicketSource) ListByIDs(ctx context.Context, ids []string) ([]*mentions.Ticket, error) {
	ts, err := a.repo.ListHeads(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*mentions.Ticket, 0, len(ts))
	for _, t := range ts {
		out = append(out, ticketToMentionTicket(t))
	}
	return out, nil
}

// Search picks its hits among what the caller may read, so better ones elsewhere take no place.
func (a mentionTicketSource) Search(ctx context.Context, workspaceID, query string, limit int) ([]mentions.SearchHit, error) {
	found, err := a.svc.Matching(ctx, workspaceID, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.SearchHit, 0, len(found))
	for _, h := range found {
		out = append(out, mentions.SearchHit{ID: h.ID, Title: h.Title})
	}
	return out, nil
}

// ListByKey resolves the @PREFIX-NUMBER mention path via the ticket's display id (ADR 0004, ADR 0089).
func (a mentionTicketSource) ListByKey(ctx context.Context, workspaceID, prefix string, number int) ([]*mentions.Ticket, error) {
	matches, err := a.repo.ListByKey(ctx, prefix, number)
	if err != nil {
		return nil, err
	}
	out := make([]*mentions.Ticket, 0, len(matches))
	for _, m := range matches {
		if workspaceID == "" || m.WorkspaceID == workspaceID {
			out = append(out, ticketToMentionTicket(m.Ticket))
		}
	}
	return out, nil
}

// ticketToMentionTicket projects a Ticket onto mentions.Ticket for the mention-chip layout template.
func ticketToMentionTicket(t *tickets.Ticket) *mentions.Ticket {
	return &mentions.Ticket{
		ID:        t.ID,
		Title:     t.ShownTitle(),
		Status:    string(t.Status),
		Number:    t.Number,
		ProjectID: t.ProjectID,
		TypeID:    t.TypeID,
		Developer: t.Developer,
		DueOn:     t.DueOn,
		UpdatedAt: t.UpdatedAt,
	}
}

// mentionDocSource adapts docs to mentions.DocSource; reads are repo-level so chips show a title the actor can't open.
type mentionDocSource struct {
	repo *storage.DocsRepo
	svc  *docs.Service
}

func (a mentionDocSource) GetByID(ctx context.Context, id string) (*mentions.Doc, error) {
	d, err := a.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &mentions.Doc{ID: d.ID, Title: d.Title, ProjectID: d.ProjectID, UpdatedAt: d.UpdatedAt}, nil
}

func (a mentionDocSource) ListByIDs(ctx context.Context, ids []string) ([]*mentions.Doc, error) {
	ds, err := a.repo.ListHeads(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*mentions.Doc, 0, len(ds))
	for _, d := range ds {
		out = append(out, &mentions.Doc{ID: d.ID, Title: d.Title, ProjectID: d.ProjectID, UpdatedAt: d.UpdatedAt})
	}
	return out, nil
}

// Search picks its hits among what the caller may read, so better ones elsewhere take no place.
func (a mentionDocSource) Search(ctx context.Context, workspaceID, query string, limit int) ([]mentions.SearchHit, error) {
	found, err := a.svc.Matching(ctx, workspaceID, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]mentions.SearchHit, 0, len(found))
	for _, h := range found {
		out = append(out, mentions.SearchHit{ID: h.ID, Title: h.Title})
	}
	return out, nil
}

// mentionStatusSource adapts statuses to mentions.StatusSource so chips show the configurable column name.
type mentionStatusSource struct {
	repo *storage.StatusesRepo
}

func (a mentionStatusSource) Get(ctx context.Context, id string) (*mentions.Status, error) {
	st, err := a.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &mentions.Status{ID: st.ID, Name: st.Name, Kind: string(st.Kind)}, nil
}

// mentionProjectSource adapts projects to mentions.ProjectSource so chips render {ticket.Project} as PREFIX-NUMBER.
type mentionProjectSource struct {
	repo *storage.ProjectsRepo
}

func (a mentionProjectSource) Get(ctx context.Context, id string) (*mentions.Project, error) {
	p, err := a.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &mentions.Project{ID: p.ID, Prefix: p.Prefix}, nil
}

// mentionTicketTypeSource adapts ticket-types to mentions.TicketTypeSource so chips can render {ticket.Type}.
type mentionTicketTypeSource struct {
	repo *storage.TicketTypesRepo
}

func (a mentionTicketTypeSource) Get(ctx context.Context, id string) (*mentions.TicketType, error) {
	tt, err := a.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &mentions.TicketType{ID: tt.ID, Name: tt.Name}, nil
}

// mentionPeopleSource adapts tenancy's People, readable by membership alone (ADR 0086), to mentions.
type mentionPeopleSource struct {
	svc *tenancy.Service
}

// People reads one workspace's people, or every workspace the actor belongs to; not being a member yields nobody.
func (a mentionPeopleSource) People(ctx context.Context, actorID, workspaceID string) ([]mentions.Person, error) {
	workspaceIDs := []string{workspaceID}
	if workspaceID == "" {
		workspaces, err := a.svc.ListForUser(ctx, actorID)
		if err != nil {
			return nil, err
		}
		workspaceIDs = workspaceIDs[:0]
		for _, w := range workspaces {
			workspaceIDs = append(workspaceIDs, w.ID)
		}
	}
	seen := map[string]bool{}
	var out []mentions.Person
	for _, id := range workspaceIDs {
		people, err := a.svc.ListPeople(ctx, actorID, id)
		if errors.Is(err, apperrs.ErrForbidden) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			if seen[p.UserID] {
				continue
			}
			seen[p.UserID] = true
			out = append(out, mentions.Person{UserID: p.UserID, Login: p.Login, DisplayName: p.DisplayName, AvatarURL: p.AvatarURL})
		}
	}
	return out, nil
}
