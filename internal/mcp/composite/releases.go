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
	ProjectID  string                `json:"project_id,omitempty" jsonschema:"A new release's project."`
	Name       *string               `json:"name,omitempty" jsonschema:"Its name, such as 2.4; needed to create one."`
	Date       *string               `json:"date,omitempty" jsonschema:"Its day, YYYY-MM-DD; empty clears it."`
	State      *tickets.ReleaseState `json:"state,omitempty" jsonschema:"planned or shipped."`
	Archived   *bool                 `json:"archived,omitempty" jsonschema:"true archives it, false restores it."`
	Delete     bool                  `json:"delete,omitzero" jsonschema:"true deletes it, not its tickets or doc; send only id with it."`
	DraftNotes bool                  `json:"draft_notes,omitzero" jsonschema:"true lists its tickets into a new doc, after the other changes."`
}

// changes reports whether the call changes anything besides listing the tickets into a doc.
func (in releaseUpdateIn) changes() bool {
	return in.Name != nil || in.Date != nil || in.State != nil || in.Archived != nil
}

func releaseUpdateTool(t *tickets.Service, w *workspace.Service) mcptool.Tool {
	return mcptool.New("release_update", "Create or update release",
		"Creates a release, a project's named group of tickets that ship together, when id is omitted, or renames, "+
			"re-dates, ships, archives, restores or deletes one. Tickets join it, and list by it, through "+
			"release_id on ticket_update and ticket_list. draft_notes lists the tickets with their pull requests into a new doc, "+
			"leaving out any not every reader of it may open, and is refused while an earlier one exists; the "+
			"Draft release notes play, run on that doc, writes the notes.",
		mcptool.Hints{Local: true},
		func(ctx context.Context, in releaseUpdateIn) (any, error) {
			if in.Delete {
				return deleteRelease(ctx, t, in)
			}
			r, err := saveRelease(ctx, t, w, in)
			if err != nil || !in.DraftNotes {
				return r, err
			}
			drafted, err := t.DraftNotes(ctx, r.ID)
			if err != nil && (in.ID == "" || in.changes()) {
				return nil, fmt.Errorf("release %s was saved, but draft_notes failed: %w", r.ID, err)
			}
			return drafted, err
		}).With(mcptool.Only("project_id", "name", "date", "state", "archived", "draft_notes"), mcptool.Only("delete", "id"), mcptool.Needs("delete", "id"))
}

func deleteRelease(ctx context.Context, t *tickets.Service, in releaseUpdateIn) (any, error) {
	if err := t.DeleteRelease(ctx, in.ID); err != nil {
		return nil, err
	}
	return mcptool.Gone(in.ID), nil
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
	changed, err := t.UpdateRelease(ctx, r.ID, tickets.ReleasePatch{State: in.State, Archived: in.Archived})
	if err != nil {
		return nil, fmt.Errorf("release %s was created, but its state or archived was not saved; pass that id to change it: %w", r.ID, err)
	}
	return changed, nil
}
