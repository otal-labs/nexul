package main

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/toolservers"
)

// outsideToolsName stands for every tool of an outside MCP server in a token's ask-first list.
const outsideToolsName = toolservers.AgentPrefix + "tools"

// playWorkspaces adapts plays to toolservers' Plays seam (ADR 0017).
type playWorkspaces struct{ plays *storage.PlaysRepo }

func (p playWorkspaces) WorkspaceOfPlay(ctx context.Context, playID string) (string, error) {
	play, err := p.plays.Get(ctx, playID)
	if err != nil {
		return "", err
	}
	return play.WorkspaceID, nil
}

// playsOutsideServers adapts outside MCP servers to the play runner's seam (ADR 0017).
type playsOutsideServers struct{ svc *toolservers.Service }

func (o playsOutsideServers) ReadyFor(ctx context.Context, playID string) ([]plays.OutsideServer, error) {
	return toOutsideServers(o.svc.ReadyFor(ctx, playID))
}

func (o playsOutsideServers) OfPlay(ctx context.Context, playID string) ([]plays.OutsideServer, error) {
	return toOutsideServers(o.svc.OfPlay(ctx, playID))
}

func toOutsideServers(servers []toolservers.PlayServer, err error) ([]plays.OutsideServer, error) {
	out := make([]plays.OutsideServer, 0, len(servers))
	for _, s := range servers {
		out = append(out, plays.OutsideServer(s))
	}
	return out, err
}

func (o playsOutsideServers) CallsOf(ctx context.Context, trailID string) ([]plays.OutsideCall, error) {
	calls, err := o.svc.CallsOf(ctx, trailID)
	out := make([]plays.OutsideCall, 0, len(calls))
	for _, c := range calls {
		out = append(out, plays.OutsideCall{Server: c.Server, Tool: c.Tool, Outcome: string(c.Outcome), DurationMS: c.DurationMS, At: c.At})
	}
	return out, err
}
