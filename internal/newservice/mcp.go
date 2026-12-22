package newservice

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type createIn struct {
	ProjectID string `json:"project_id" jsonschema:"The project."`
	Answers
	Plan    bool   `json:"plan,omitempty" jsonschema:"True returns what it would make, and makes nothing."`
	ID      string `json:"id,omitempty" jsonschema:"Carries on one that stopped."`
	Dismiss bool   `json:"dismiss,omitempty" jsonschema:"True forgets it; what it made stays."`
}

// MCPTools declares the one tool an agent starts a service with, and carries it on.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("service_create", "Start a service from a template",
			"Makes a private GitHub repository from a template, with your own GitHub sign-in, then its stack, first deploy and hostname. "+
				"A step that fails stops it and says why; its id carries on, making nothing twice. Only project_id lists your unfinished ones.",
			mcptool.Hints{},
			func(ctx context.Context, in createIn) (any, error) {
				if in.Dismiss {
					return map[string]bool{"dismissed": true}, s.Dismiss(ctx, in.ProjectID, in.ID)
				}
				if in.ID != "" {
					return s.Run(ctx, in.ProjectID, in.ID)
				}
				if in.Answers == (Answers{}) {
					runs, err := s.List(ctx, in.ProjectID)
					return runList{runs}, err
				}
				if in.Plan {
					return s.Plan(ctx, in.ProjectID, in.Answers)
				}
				r, err := s.Start(ctx, in.ProjectID, in.Answers)
				if err != nil {
					return nil, err
				}
				return s.Run(ctx, in.ProjectID, r.ID)
			}).With(mcptool.Only("id", "dismiss"), mcptool.Needs("dismiss", "id")),
	}
}
