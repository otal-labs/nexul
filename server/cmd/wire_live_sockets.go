package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// socketHolders answers which sessions and tokens still sign their person in.
type socketHolders interface {
	LiveSocketHolders(ctx context.Context, ids []string, now time.Time) (map[string]bool, error)
}

// socketGate closes the live sockets whose sign-in ended (the account disabled or removed, the session signed out or
// expired, the token revoked or since held to MCP) before the first frame after the commit that ended it. A socket
// is checked when it opens and never again by itself, so without this it kept receiving frames.
type socketGate struct {
	mu      sync.Mutex
	commits *wake.Broadcast
	fence   <-chan struct{}
	hub     *live.Hub
	holders socketHolders
	log     *slog.Logger
}

func newSocketGate(hub *live.Hub, holders socketHolders, commits *wake.Broadcast, logger *slog.Logger) *socketGate {
	return &socketGate{commits: commits, fence: commits.Next(), hub: hub, holders: holders, log: logger}
}

// beforeFrame costs one statement after a commit that could have ended a sign-in, and nothing otherwise.
func (g *socketGate) beforeFrame(ctx context.Context) {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.fence:
	default:
		return
	}
	g.fence = g.commits.Next()
	var ids []string
	for _, s := range g.hub.Sockets() {
		if s.Credential != "" {
			ids = append(ids, s.Credential)
		}
	}
	if len(ids) == 0 {
		return
	}
	still, err := g.holders.LiveSocketHolders(context.WithoutCancel(ctx), ids, time.Now())
	if err != nil {
		// Fail closed: a sign-in that cannot be checked is not kept open; a browser reconnects and signs in again.
		g.log.Warn("live sockets: sign-ins could not be checked; closing every socket", "error", err)
		still = nil
	}
	if n := g.hub.Drop(func(s live.Socket) bool { return s.Credential != "" && !still[s.Credential] }); n > 0 {
		g.log.Info("live sockets closed with their sign-in", "sockets", n)
	}
}
