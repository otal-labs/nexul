package composite

import (
	"context"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

type releaseUpdateIn struct {
	ID         string                `json:"id,omitempty" jsonschema:"The release's id, from project_get; omit it to create one in project_id."`
	ProjectID  string                `json:"project_id,omitempty" jsonschema:"The project a new release belongs to."`
	Name       *string               `json:"name,omitempty" jsonschema:"Its name, such as 2.4; needed to create one."`
	Date       *string               `json:"date,omitempty" jsonschema:"Its day, YYYY-MM-DD; an empty string clears it."`
	State      *tickets.ReleaseState `json:"state,omitempty" jsonschema:"planned or shipped."`
	Archived   *bool                 `json:"archived,omitempty" jsonschema:"true archives it, false restores it; its tickets stay as they are."`
	DraftNotes bool                  `json:"draft_notes,omitzero" jsonschema:"true lists its tickets into a new doc in its project after the other changes."`
}

// changes reports whether the call changes anything besides listing the tickets into a doc.
func (in releaseUpdateIn) changes() bool {
	return in.Name != nil || in.Date != nil || in.State != nil || in.Archived != nil
}

func releaseUpdateTool(t *tickets.Service, w *workspace.Service) mcptool.Tool {
	return mcptool.New("release_update", "Create or update release",
		"Creates a release, a project's named group of tickets that ship together, when id is omitted, or renames, "+
			"re-dates, ships, archives or restores one. Tickets join it through ticket_update's release_id, and "+
			"ticket_list's release_id lists them. draft_notes lists the tickets with their pull requests into a new doc "+
			"for a person to write the notes from, leaving out any ticket not every reader of that doc may open; it is "+
			"refused while an earlier list's doc exists, and nothing is published or sent. Returns the release.",
		mcptool.Hints{Local: true},
		func(ctx context.Context, in releaseUpdateIn) (any, error) {
			r, err := saveRelease(ctx, t, w, in)
			if err != nil || !in.DraftNotes {
				return r, err
			}
			drafted, err := t.DraftNotes(ctx, r.ID)
			if err != nil && (in.ID == "" || in.changes()) {
				return nil, fmt.Errorf("release %s was saved, but draft_notes failed: %w", r.ID, err)
			}
			return drafted, err
		})
}

// saveRelease creates the release when no id is given, then applies the rest as a patch.
func saveRelease(ctx context.Context, t *tickets.Service, w *workspace.Service, in releaseUpdateIn) (*tickets.Release, error) {
	patch := tickets.ReleasePatch{Name: in.Name, Date: in.Date, State: in.State, Archived: in.Archived}
	if in.ID != "" {
		return t.UpdateRelease(ctx, in.ID, patch)
	}
	if in.Name == nil {
		return nil, fmt.Errorf("%w: name is required to create a release; pass id to change one", apperrs.ErrInvalid)
	}
	p, err := getProject(ctx, w, in.ProjectID)
	if err != nil {
		return nil, err
	}
	date := ""
	if in.Date != nil {
		date = *in.Date
	}
	r, err := t.CreateRelease(ctx, p.ID, *in.Name, date)
	if err != nil || (in.State == nil && in.Archived == nil) {
		return r, err
	}
	return t.UpdateRelease(ctx, r.ID, tickets.ReleasePatch{State: in.State, Archived: in.Archived})
}
