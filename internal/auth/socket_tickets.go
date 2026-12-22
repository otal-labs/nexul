package auth

import (
	"fmt"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A socket ticket stands in for a credential in a WebSocket's address, which proxies and access logs keep: it opens
// one socket within SocketTicketTTL and is spent, so a logged address opens nothing.
const (
	SocketTicketTTL = 30 * time.Second
	// socketTicketCap bounds the tickets waiting at once; a client mints one per connect and spends it at once.
	socketTicketCap = 10_000
)

type socketTicket struct {
	credential string
	expires    time.Time
	// mark is where the live feed stood when the ticket was minted; nil when nothing says.
	mark *int64
}

// socketTickets holds each unspent ticket's credential by the ticket's hash.
// ponytail: in memory, so a restart spends every ticket; a client mints a new one on its next connect anyway.
type socketTickets struct {
	mu sync.Mutex
	m  map[string]socketTicket
}

func newSocketTickets() *socketTickets {
	return &socketTickets{m: map[string]socketTicket{}}
}

// MintSocketTicket gives the caller's credential, which a request just authenticated with, a ticket for one socket.
func (s *Service) MintSocketTicket(credential string) (string, error) {
	raw := newToken("wst_")
	var mark *int64
	if s.liveMark != nil {
		at := s.liveMark(SocketTicketTTL)
		mark = &at
	}
	now := s.cfg.Now()
	t := s.tickets
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, v := range t.m {
		if !now.Before(v.expires) {
			delete(t.m, k)
		}
	}
	if len(t.m) >= socketTicketCap {
		return "", fmt.Errorf("%w: too many connections opening at once, try again in a moment", apperrs.ErrRateLimited)
	}
	t.m[crypto.Digest(raw)] = socketTicket{credential: credential, expires: now.Add(SocketTicketTTL), mark: mark}
	return raw, nil
}

// SetLiveMark wires where the live feed stands, so a socket is first sent what was published since its ticket.
func (s *Service) SetLiveMark(mark func(time.Duration) int64) { s.liveMark = mark }

// redeemSocketTicket spends a ticket; false for an unknown, spent or expired one alike.
func (s *Service) redeemSocketTicket(raw string) (socketTicket, bool) {
	t := s.tickets
	key := crypto.Digest(raw)
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.m[key]
	delete(t.m, key)
	if !ok || !s.cfg.Now().Before(v.expires) {
		return socketTicket{}, false
	}
	return v, true
}
