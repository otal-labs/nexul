package workspace

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// CreateTicketType adds a project ticket type with the next display position (projects:write).
func (s *Service) CreateTicketType(ctx context.Context, projectID, name string, color colors.Color) (*TicketType, error) {
	projectID, err := s.projectToChange(ctx, projectID)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: ticket type name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a ticket type's name", name, ""); err != nil {
		return nil, err
	}
	color = colors.Color(strings.TrimSpace(string(color)))
	if color != "" && !colors.Valid(color) {
		return nil, fmt.Errorf("%w: ticket type color must be a suggested hue or a #rrggbb hex", apperrs.ErrInvalid)
	}
	types, err := s.types.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list ticket types for project %s: %w", projectID, err)
	}
	now := s.now().UTC()
	tt := &TicketType{ID: ids.New(), ProjectID: projectID, Name: name, Position: nextPosition(types), Color: color, DoneChecklist: []string{}, CreatedAt: now, UpdatedAt: now}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTicketTypeCreated, Payload: TicketTypeEvent{TicketType: *tt}}
	if err := s.types.Create(ctx, tt, evt); err != nil {
		return nil, fmt.Errorf("create ticket type: %w", err)
	}
	return tt, nil
}

// GetTicketType returns a ticket type by id.
func (s *Service) GetTicketType(ctx context.Context, id string) (*TicketType, error) {
	return boardRowByID(ctx, s, id, "ticket type", s.types.Get)
}

// ListTicketTypesByProject returns a project's ticket types ordered by position; there is no unscoped list.
func (s *Service) ListTicketTypesByProject(ctx context.Context, projectID string) ([]*TicketType, error) {
	return boardRowsIn(ctx, s, projectID, "ticket types", s.types.ListByProject)
}

// RenameTicketType changes a ticket type's name and color (projects:write), each only when given; its identity never changes.
func (s *Service) RenameTicketType(ctx context.Context, id string, name *string, color *colors.Color) (*TicketType, error) {
	if name == nil && color == nil {
		return nil, fmt.Errorf("%w: a ticket type change needs a name or a color", apperrs.ErrInvalid)
	}
	rename, err := nameAndColor("ticket type", name, color)
	if err != nil {
		return nil, err
	}
	return s.changeTicketType(ctx, id, "rename ticket type", func(t *TicketType) error {
		return rename(&t.Name, &t.Color)
	})
}

// changeTicketType saves what change makes of a type (projects:write), with one event; doing words a failure.
func (s *Service) changeTicketType(ctx context.Context, id, doing string, change func(*TicketType) error) (*TicketType, error) {
	current, err := s.types.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", doing, id, err)
	}
	if err := s.requireOn(ctx, current.ProjectID, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	probe := *current
	if err := change(&probe); err != nil {
		return nil, err
	}
	updated, err := s.types.Update(ctx, id, func(t *TicketType) ([]eventbus.OutboxEvent, error) {
		if err := change(t); err != nil {
			return nil, err
		}
		t.UpdatedAt = s.now().UTC()
		return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicTicketTypeUpdated, Payload: TicketTypeEvent{TicketType: *t}}}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", doing, id, err)
	}
	return updated, nil
}

// seedTicketTypes is DefaultTicketTypes with the instance's body templates, copied into the project once (ADR 0103).
func (s *Service) seedTicketTypes(ctx context.Context) ([]TicketType, error) {
	types := slices.Clone(DefaultTicketTypes)
	if s.instance == nil {
		return types, nil
	}
	for i := range types {
		body, err := s.instance.Effective(ctx, TemplateKind, types[i].Name)
		if err != nil {
			return nil, fmt.Errorf("get the instance body template for %s: %w", types[i].Name, err)
		}
		types[i].BodyTemplate = body
	}
	return types, nil
}

// TicketTypeNamed returns projectID's ticket type whose name matches name, ignoring case (membership).
func (s *Service) TicketTypeNamed(ctx context.Context, projectID, name string) (*TicketType, error) {
	types, err := s.ListTicketTypesByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for _, t := range types {
		if strings.EqualFold(t.Name, strings.TrimSpace(name)) {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%w: project %s has no ticket type named %q", apperrs.ErrNotFound, projectID, name)
}

// SetTicketTypeTemplate replaces a type's body template (projects:write); existing tickets keep the body they were born with.
func (s *Service) SetTicketTypeTemplate(ctx context.Context, id, template string) (*TicketType, error) {
	return s.changeTicketType(ctx, id, "set ticket type template", func(t *TicketType) error {
		was := t.BodyTemplate
		t.BodyTemplate = template
		return limits.Text("a ticket type's template", template, was)
	})
}

// Limits on a definition of done, which every new ticket of the type carries in its body.
const (
	maxDoneLines   = 30
	maxDoneLineLen = 200
)

// doneMarker is a list or task marker pasted ahead of a line; the copy into a ticket adds its own.
var doneMarker = regexp.MustCompile(`^(?:[-*+]\s+)?(?:\[[ xX]\]\s+)?`)

// SetTicketTypeDoneChecklist replaces a type's definition of done (projects:write); an empty list clears it, and
// existing tickets keep the lines they were born with.
func (s *Service) SetTicketTypeDoneChecklist(ctx context.Context, id string, lines []string) (*TicketType, error) {
	return s.changeTicketType(ctx, id, "set ticket type definition of done", func(t *TicketType) (err error) {
		t.DoneChecklist, err = cleanDoneLines(lines)
		return err
	})
}

func cleanDoneLines(lines []string) ([]string, error) {
	clean := []string{}
	for _, l := range lines {
		l = strings.TrimSpace(doneMarker.ReplaceAllString(strings.TrimSpace(l), ""))
		if l == "" {
			continue
		}
		if strings.ContainsAny(l, "\r\n") || len([]rune(l)) > maxDoneLineLen {
			return nil, fmt.Errorf("%w: a definition of done line is one line of at most %d characters", apperrs.ErrInvalid, maxDoneLineLen)
		}
		clean = append(clean, l)
	}
	if len(clean) > maxDoneLines {
		return nil, fmt.Errorf("%w: a definition of done has at most %d lines", apperrs.ErrInvalid, maxDoneLines)
	}
	return clean, nil
}

// ReorderTicketTypes sets a project's ticket type display order (projects:write); every type appears exactly once.
func (s *Service) ReorderTicketTypes(ctx context.Context, projectID string, order []string) error {
	projectID, err := s.projectToChange(ctx, projectID)
	if err != nil {
		return err
	}
	types, err := s.types.ListByProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("list ticket types for project %s: %w", projectID, err)
	}
	if order, err = newOrder(order, types, "ticket type"); err != nil {
		return err
	}
	return s.types.Reorder(ctx, projectID, order, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTicketTypeReordered, Payload: TicketTypeReorderedEvent{
		ProjectID: projectID, TicketTypeIDs: order, ActorID: identity.ActorID(ctx),
	}})
}

// DeleteTicketType removes a ticket type (projects:delete); refused while tickets still use it, so none is left orphaned.
func (s *Service) DeleteTicketType(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: ticket type id is required", apperrs.ErrInvalid)
	}
	current, err := s.types.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("delete ticket type %s: %w", id, err)
	}
	if err := s.requireOn(ctx, current.ProjectID, permissions.ProjectsDelete); err != nil {
		return err
	}
	count, err := s.types.CountTickets(ctx, id)
	if err != nil {
		return fmt.Errorf("count tickets of type %s: %w", id, err)
	}
	if count > 0 {
		return fmt.Errorf("%w: ticket type %s has %d ticket(s); move them to another type first", apperrs.ErrConflict, id, count)
	}
	if err := s.types.Delete(ctx, id, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTicketTypeDeleted, Payload: TicketTypeEvent{TicketType: TicketType{ID: id, ProjectID: current.ProjectID}}}); err != nil {
		return fmt.Errorf("delete ticket type %s: %w", id, err)
	}
	return nil
}
