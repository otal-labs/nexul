package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/topology"
)

// topologyScope answers which service nodes a workspace's canvas shows its reader (ADR 0125): the containers of its
// projects' stacks they may read, and those of every gateway routing a hostname to one of them. A stack in a project
// they are not in, or whose stacks:read they do not hold, is left off, name and address with it (ADR 0317).
type topologyScope struct {
	stacks   *storage.StacksRepo
	services *storage.ServicesRepo
	dns      *storage.DNSRepo
	access   *access.Service
}

var _ topology.Scope = topologyScope{}

func (t topologyScope) Services(ctx context.Context, workspaceID string) (map[string]bool, error) {
	ids := map[string]bool{}
	stacks, err := t.stacks.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	reads, err := t.readable(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, s := range stacks {
		if !reads(s) {
			continue
		}
		if err := t.addStack(ctx, ids, s.ID); err != nil {
			return nil, err
		}
	}
	exposures, err := t.dns.ListExposures(ctx)
	if err != nil {
		return nil, err
	}
	routed := map[string]bool{}
	for _, e := range exposures {
		if e.ServiceID != "" && ids[e.ServiceID] {
			routed[e.GatewayID] = true
		}
	}
	gateways, err := t.dns.ListGateways(ctx)
	if err != nil {
		return nil, err
	}
	for _, g := range gateways {
		if !routed[g.ID] || g.ServiceID == "" {
			continue
		}
		if err := t.addStack(ctx, ids, g.ServiceID); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// readable is whether the caller on ctx reads a stack of workspaceID, a branch deployment through its base's rules;
// the server's own calls read every one.
func (t topologyScope) readable(ctx context.Context, workspaceID string) (func(*deploy.Stack) bool, error) {
	if t.access == nil {
		return func(*deploy.Stack) bool { return true }, nil
	}
	reach, all, err := t.access.CallerStacks(ctx, workspaceID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("stacks the canvas's reader may read: %w", err)
	}
	return func(s *deploy.Stack) bool {
		base := cmp.Or(s.DerivedFrom, s.ID)
		return all || slices.Contains(reach.Allowed, base) || (slices.Contains(reach.ProjectIDs, s.ProjectID) && !slices.Contains(reach.Denied, base))
	}, nil
}

// addStack adds a stack's id, which older canvases anchor a node to, and the ids of its containers.
func (t topologyScope) addStack(ctx context.Context, ids map[string]bool, stackID string) error {
	ids[stackID] = true
	containers, err := t.services.ListByStack(ctx, stackID)
	if err != nil {
		return fmt.Errorf("list containers of stack %s: %w", stackID, err)
	}
	for _, c := range containers {
		ids[c.ID] = true
	}
	return nil
}

// topologyFrame is the live push that a workspace's canvas changed. It names the workspace and carries no canvas: each
// reader's canvas holds only the stacks they may read, so a browser showing that workspace reads its own again.
type topologyFrame struct {
	WorkspaceID string `json:"workspace_id"`
}

// topologyLiveHandler tells a workspace's browsers its canvas changed. A registry change can reach every workspace's
// canvas, so each is told.
func topologyLiveHandler(workspaces *storage.WorkspacesRepo, publish func(context.Context, string, any) error) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e topology.UpdatedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", topology.TopicUpdated, err))
		}
		if e.WorkspaceID != "" {
			return publish(ctx, topicTopologyCanvas, topologyFrame{WorkspaceID: e.WorkspaceID})
		}
		all, err := workspaces.ListWithRoles(ctx)
		if err != nil {
			return err
		}
		for _, w := range all {
			if err := publish(ctx, topicTopologyCanvas, topologyFrame{WorkspaceID: w.ID}); err != nil {
				return err
			}
		}
		return nil
	}
}
