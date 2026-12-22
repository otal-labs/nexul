package stacksync

import (
	"context"
	"errors"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type syncIn struct {
	ProjectID string `json:"project_id" jsonschema:"The project."`
	Export    bool   `json:"export,omitempty" jsonschema:"true returns the stacks as they are now, as a file to commit."`
	Apply     string `json:"apply,omitempty" jsonschema:"The digest of the plan to apply."`
}

// syncResult has no plan while the sync is off; sync then says why it stopped, or is null when nobody set it up.
type syncResult struct {
	Sync *Sync `json:"sync"`
	Plan *Plan `json:"plan"`
	// Omitted names the plan when the caller may read the stacks and not change them, as project_get names its parts.
	Omitted []string `json:"omitted,omitempty"`
}

// MCPTools declares the sync's one tool; switching it on stays a person's, in the web app.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("stack_sync", "Compare stacks with a file",
			"Returns the plan for the YAML file a project keeps its stacks in: what applying it would change, and what is not in it, which stays. No plan while the sync is off. "+
				"apply makes those changes; the stack's next deploy uses them.",
			mcptool.Hints{},
			func(ctx context.Context, in syncIn) (any, error) {
				if in.Export {
					text, err := s.Export(ctx, in.ProjectID)
					return fileAnswer{text}, err
				}
				if in.Apply != "" {
					return s.Apply(ctx, in.ProjectID, in.Apply)
				}
				sy, err := s.Get(ctx, in.ProjectID)
				if err != nil || sy == nil || !sy.Enabled {
					return syncResult{Sync: sy}, err
				}
				p, err := s.Plan(ctx, in.ProjectID)
				if errors.Is(err, apperrs.ErrForbidden) {
					return syncResult{Sync: sy, Omitted: []string{"plan"}}, nil
				}
				return syncResult{Sync: sy, Plan: &p}, err
			}).With(mcptool.Only("export"), mcptool.Only("apply")),
	}
}
