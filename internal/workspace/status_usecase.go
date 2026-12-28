package workspace

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// CreateStatus adds a project status column with the next display position (projects:write).
func (s *Service) CreateStatus(ctx context.Context, projectID, name string, kind StatusKind, icon StatusIcon) (*Status, error) {
	projectID, err := s.projectToChange(ctx, projectID)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: status name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a status's name", name, ""); err != nil {
		return nil, err
	}
	kind = StatusKind(strings.TrimSpace(string(kind)))
	if kind == "" {
		kind = StatusKindBacklog
	}
	if !kind.Valid() {
		return nil, fmt.Errorf("%w: status kind must be one of %s", apperrs.ErrInvalid, strings.Join(statusKindNames(), ", "))
	}
	icon = StatusIcon(strings.TrimSpace(string(icon)))
	if icon != "" && !slices.Contains(statusIcons, icon) {
		return nil, fmt.Errorf("%w: status icon must be one of the suggested icons", apperrs.ErrInvalid)
	}
	statuses, err := s.statuses.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list statuses for project %s: %w", projectID, err)
	}
	now := s.now().UTC()
	st := &Status{ID: ids.New(), ProjectID: projectID, Name: name, Position: nextPosition(statuses), Kind: kind, Icon: icon, CreatedAt: now, UpdatedAt: now}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStatusCreated, Payload: StatusEvent{Status: *st}}
	if err := s.statuses.Create(ctx, st, evt); err != nil {
		return nil, fmt.Errorf("create status: %w", err)
	}
	return st, nil
}

// GetStatus returns a status column by id.
func (s *Service) GetStatus(ctx context.Context, id string) (*Status, error) {
	return boardRowByID(ctx, s, id, "status", s.statuses.Get)
}

// ListStatusesByProject returns a project's status columns ordered by position; there is no unscoped list.
func (s *Service) ListStatusesByProject(ctx context.Context, projectID string) ([]*Status, error) {
	return boardRowsIn(ctx, s, projectID, "statuses", s.statuses.ListByProject)
}

// RenameStatus updates a status column's name, kind, and icon (projects:write); existing tickets stay on it.
func (s *Service) RenameStatus(ctx context.Context, id, name string, kind StatusKind, icon StatusIcon) (*Status, error) {
	defer s.changingStatus.Take(id)()
	return s.renameStatus(ctx, id, name, kind, icon)
}

// UpdateStatus is RenameStatus for a caller that sends only what changes: a nil field keeps its value as it is now.
func (s *Service) UpdateStatus(ctx context.Context, id string, name *string, kind *StatusKind, icon *StatusIcon) (*Status, error) {
	defer s.changingStatus.Take(id)()
	current, err := s.GetStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.renameStatus(ctx, id, *cmp.Or(name, &current.Name), *cmp.Or(kind, &current.Kind), *cmp.Or(icon, &current.Icon))
}

func (s *Service) renameStatus(ctx context.Context, id, name string, kind StatusKind, icon StatusIcon) (*Status, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: status name is required", apperrs.ErrInvalid)
	}
	kind = StatusKind(strings.TrimSpace(string(kind)))
	if !kind.Valid() {
		return nil, fmt.Errorf("%w: status kind must be one of %s", apperrs.ErrInvalid, strings.Join(statusKindNames(), ", "))
	}
	icon = StatusIcon(strings.TrimSpace(string(icon)))
	if icon != "" && !slices.Contains(statusIcons, icon) {
		return nil, fmt.Errorf("%w: status icon must be one of the suggested icons", apperrs.ErrInvalid)
	}
	current, err := s.statuses.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("rename status %s: %w", id, err)
	}
	if err := s.requireOn(ctx, current.ProjectID, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	if err := limits.Name("a status's name", name, current.Name); err != nil {
		return nil, err
	}
	updated := *current
	updated.Name = name
	updated.Kind = kind
	updated.Icon = icon
	updated.UpdatedAt = s.now().UTC()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStatusUpdated, Payload: StatusEvent{Status: updated, PreviousKind: current.Kind}}
	if err := s.statuses.Update(ctx, &updated, evt); err != nil {
		return nil, fmt.Errorf("rename status %s: %w", id, err)
	}
	return &updated, nil
}

// ReorderStatuses sets a project's status column order (projects:write); every status must appear exactly once.
func (s *Service) ReorderStatuses(ctx context.Context, projectID string, order []string) error {
	projectID, err := s.projectToChange(ctx, projectID)
	if err != nil {
		return err
	}
	statuses, err := s.statuses.ListByProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("list statuses for project %s: %w", projectID, err)
	}
	if order, err = newOrder(order, statuses, "status"); err != nil {
		return err
	}
	return s.statuses.Reorder(ctx, projectID, order, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStatusReordered, Payload: StatusReorderedEvent{
		ProjectID: projectID, StatusIDs: order, ActorID: identity.ActorID(ctx),
	}})
}

// DeleteStatus removes a status column (projects:delete); refused while tickets still use it, so none is left orphaned.
func (s *Service) DeleteStatus(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: status id is required", apperrs.ErrInvalid)
	}
	current, err := s.statuses.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("delete status %s: %w", id, err)
	}
	if err := s.requireOn(ctx, current.ProjectID, permissions.ProjectsDelete); err != nil {
		return err
	}
	count, err := s.statuses.CountTickets(ctx, id)
	if err != nil {
		return fmt.Errorf("count tickets in status %s: %w", id, err)
	}
	if count > 0 {
		return fmt.Errorf("%w: status %s holds %d ticket(s); move them to another column first", apperrs.ErrConflict, id, count)
	}
	if err := s.statuses.Delete(ctx, id, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStatusDeleted, Payload: StatusEvent{Status: Status{ID: id, ProjectID: current.ProjectID}}}); err != nil {
		return fmt.Errorf("delete status %s: %w", id, err)
	}
	return nil
}
