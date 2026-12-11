package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// openSockets is the WebSocket requests RequireWS let through that are still open. A socket outlives the check that
// admitted it, so each is held with the credential that opened it and ended when that credential goes.
type openSockets struct {
	mu   sync.Mutex
	held map[*heldSocket]struct{}
}

type heldSocket struct {
	userID, credential string
	end                context.CancelFunc
}

// hold returns ctx to serve the socket with, cancelled when its credential is revoked, and what releases the hold.
func (o *openSockets) hold(ctx context.Context, userID, credential string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	h := &heldSocket{userID: userID, credential: credential, end: cancel}
	o.mu.Lock()
	if o.held == nil {
		o.held = map[*heldSocket]struct{}{}
	}
	o.held[h] = struct{}{}
	o.mu.Unlock()
	return ctx, func() {
		o.mu.Lock()
		delete(o.held, h)
		o.mu.Unlock()
		cancel()
	}
}

func (o *openSockets) end(gone func(userID, credential string) bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for h := range o.held {
		if gone(h.userID, h.credential) {
			h.end()
		}
	}
}

func sessionCredential(id string) string { return "session:" + id }

func tokenCredential(id string) string { return "token:" + id }

// HandleCredentialGone ends the open sockets of the session or token an event revoked, or of the account it closed:
// the live feed, a doc's editor, a log tail and a terminal alike stop with the sign-in that opened them.
func (s *Service) HandleCredentialGone(_ context.Context, ev eventbus.Event) error {
	var gone struct {
		SessionID string `json:"session_id"`
		TokenID   string `json:"token_id"`
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal(ev.Payload, &gone); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	s.sockets.end(func(userID, credential string) bool {
		return (gone.AccountID != "" && userID == gone.AccountID) ||
			(gone.SessionID != "" && credential == sessionCredential(gone.SessionID)) ||
			(gone.TokenID != "" && credential == tokenCredential(gone.TokenID))
	})
	return nil
}
