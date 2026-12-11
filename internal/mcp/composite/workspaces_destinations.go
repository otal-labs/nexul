package composite

import (
	"context"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/workspace"
)

func (in workspaceUpdateIn) changesDestinations() bool {
	return in.AddDestination != nil || in.UpdateDestination != nil || in.TestDestination != "" || in.RemoveDestination != ""
}

// changeDestinations applies one destination field per call, so what a failure left applied is never in doubt.
func changeDestinations(ctx context.Context, w WorkspaceService, dests Destinations, userID string, in workspaceUpdateIn) (any, error) {
	n := 0
	for _, set := range []bool{in.AddDestination != nil, in.UpdateDestination != nil, in.TestDestination != "", in.RemoveDestination != ""} {
		if set {
			n++
		}
	}
	if n > 1 || in.changesSettings() || in.Archived != nil {
		return nil, fmt.Errorf("%w: send one of add_destination, update_destination, test_destination or remove_destination, alone", apperrs.ErrInvalid)
	}
	ws, err := memberWorkspace(ctx, w, userID, in.ID)
	if err != nil {
		return nil, err
	}
	out := workspaceUpdateResult{ID: ws.ID, Name: ws.Name, Slug: ws.Slug}
	switch {
	case in.AddDestination != nil, in.UpdateDestination != nil:
		// Where the instance sends data is a person's decision; an MCP call is an agent's (ADR 0309).
		return nil, workspace.ErrDestinationOnOwnDevice
	case in.TestDestination != "":
		sent, err := dests.TestDestination(ctx, in.TestDestination)
		if err != nil {
			return nil, err
		}
		out.TestDelivery = sent
	default:
		if err := dests.DeleteDestination(ctx, in.RemoveDestination); err != nil {
			return nil, err
		}
		out.RemovedDestination = in.RemoveDestination
	}
	return out, nil
}
