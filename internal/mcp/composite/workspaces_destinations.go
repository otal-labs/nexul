package composite

import (
	"context"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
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
	if err := refuseSecretToGrant(ctx, in); err != nil {
		return nil, err
	}
	ws, err := memberWorkspace(ctx, w, userID, in.ID)
	if err != nil {
		return nil, err
	}
	out := workspaceUpdateResult{ID: ws.ID, Name: ws.Name, Slug: ws.Slug}
	switch {
	case in.AddDestination != nil:
		saved, err := dests.CreateDestination(ctx, in.ID, *in.AddDestination)
		if err != nil {
			return nil, err
		}
		out.Destination, out.NewSecret = saved.Destination, saved.NewSecret
	case in.UpdateDestination != nil:
		c := in.UpdateDestination
		saved, err := dests.UpdateDestination(ctx, c.ID, workspace.DestinationPatch{Name: c.Name, URL: c.URL, Events: c.Events, ProjectID: c.ProjectID, Enabled: c.Enabled, RotateSecret: c.RotateSecret})
		if err != nil {
			return nil, err
		}
		out.Destination, out.NewSecret = saved.Destination, saved.NewSecret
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

// refuseSecretToGrant keeps a signing secret the server makes from a signed-in app, whose access ends when it is revoked
// while the secret would not (ADR 0204); an app may still pass its own secret.
func refuseSecretToGrant(ctx context.Context, in workspaceUpdateIn) error {
	if a, _ := identity.ActorFromCtx(ctx); a.Grant == "" {
		return nil
	}
	add := in.AddDestination
	makesSecret := add != nil && add.Kind == workspace.DestinationWebhook && strings.TrimSpace(add.Secret) == ""
	if makesSecret || (in.UpdateDestination != nil && in.UpdateDestination.RotateSecret) {
		return fmt.Errorf("%w: a signed-in app cannot be handed a signing secret; pass your own secret, or rotate it on the web page", apperrs.ErrForbidden)
	}
	return nil
}
