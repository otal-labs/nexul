package main

import (
	"context"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ deploy.RunAccess = episodeRuns{}

// episodeRuns adapts the plays runner to deploy's RunAccess seam (ADR 0017): an episode shows a run to whoever the
// stack's trail list would. Before the runner exists no run is readable.
type episodeRuns struct {
	svc *coreServices
}

func (e episodeRuns) Readable(ctx context.Context, runs map[string]deploy.RunOwner) (map[string]bool, error) {
	if e.svc.playsRunner == nil {
		return map[string]bool{}, nil
	}
	in := make(map[string]plays.RunOwner, len(runs))
	for id, o := range runs {
		in[id] = plays.RunOwner(o)
	}
	return e.svc.playsRunner.ReadableRuns(ctx, in)
}
