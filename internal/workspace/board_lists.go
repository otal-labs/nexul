package workspace

import (
	"context"
	"fmt"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// boardRow is a category, ticket type or status: a row of one project's list, which people put in order by hand.
type boardRow interface {
	place() (id, projectID string, position int)
}

func (c *Category) place() (string, string, int)   { return c.ID, c.ProjectID, c.Position }
func (t *TicketType) place() (string, string, int) { return t.ID, t.ProjectID, t.Position }
func (st *Status) place() (string, string, int)    { return st.ID, st.ProjectID, st.Position }

// projectToChange is projectID trimmed, for someone who may change the project's lists (projects:write).
func (s *Service) projectToChange(ctx context.Context, projectID string) (string, error) {
	if err := s.requireOn(ctx, projectID, permissions.ProjectsWrite); err != nil {
		return "", err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	return projectID, nil
}

// boardRowByID returns one row to a member of its project.
func boardRowByID[T boardRow](ctx context.Context, s *Service, id, noun string, get func(context.Context, string) (T, error)) (T, error) {
	var none T
	if strings.TrimSpace(id) == "" {
		return none, fmt.Errorf("%w: %s id is required", apperrs.ErrInvalid, noun)
	}
	row, err := get(ctx, id)
	if err != nil {
		return none, fmt.Errorf("get %s %s: %w", noun, id, err)
	}
	_, projectID, _ := row.place()
	if err := s.requireOn(ctx, projectID, permissions.Member); err != nil {
		return none, fmt.Errorf("get %s %s: %w", noun, id, err)
	}
	return row, nil
}

// boardRowsIn returns a project's rows, in order, to a member of it.
func boardRowsIn[T boardRow](ctx context.Context, s *Service, projectID, plural string, list func(context.Context, string) ([]T, error)) ([]T, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.requireOn(ctx, projectID, permissions.Member); err != nil {
		return nil, err
	}
	rows, err := list(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list %s for project %s: %w", plural, projectID, err)
	}
	return rows, nil
}

// nextPosition is the place after every row.
func nextPosition[T boardRow](rows []T) int {
	next := len(rows)
	for _, row := range rows {
		_, _, position := row.place()
		next = max(next, position+1)
	}
	return next
}

// newOrder is order cleaned, refused unless it names every row once.
func newOrder[T boardRow](order []string, rows []T, noun string) ([]string, error) {
	existing := make([]string, len(rows))
	for i, row := range rows {
		existing[i], _, _ = row.place()
	}
	return cleanReorderIDs(order, existing, noun)
}

// nameAndColor checks a new name and color, nil for one not given, and returns what sets the given ones on a stored row.
func nameAndColor(noun string, name *string, color *colors.Color) (func(*string, *colors.Color) error, error) {
	var newName string
	var newColor colors.Color
	if name != nil {
		if newName = strings.TrimSpace(*name); newName == "" {
			return nil, fmt.Errorf("%w: %s name is required", apperrs.ErrInvalid, noun)
		}
	}
	if color != nil {
		newColor = colors.Color(strings.TrimSpace(string(*color)))
	}
	if newColor != "" && !colors.Valid(newColor) {
		return nil, fmt.Errorf("%w: %s color must be a suggested hue or a #rrggbb hex", apperrs.ErrInvalid, noun)
	}
	return func(storedName *string, storedColor *colors.Color) error {
		if name != nil {
			if err := limits.Name("a "+noun+"'s name", newName, *storedName); err != nil {
				return err
			}
			*storedName = newName
		}
		if color != nil {
			*storedColor = newColor
		}
		return nil
	}, nil
}
