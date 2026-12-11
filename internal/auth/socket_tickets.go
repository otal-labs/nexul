package auth

import (
	"fmt"
	"sync"
	"time"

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
	raw, err := newToken("wst_")
	if err != nil {
		return "", err
	}
	now := s.cfg.Now()
	t := s.sockets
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
	t.m[hashToken(raw)] = socketTicket{credential: credential, expires: now.Add(SocketTicketTTL)}
	return raw, nil
}

// redeemSocketTicket spends a ticket and returns the credential it stands for; false for an unknown, spent or
// expired one alike.
func (s *Service) redeemSocketTicket(raw string) (string, bool) {
	t := s.sockets
	key := hashToken(raw)
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.m[key]
	delete(t.m, key)
	if !ok || !s.cfg.Now().Before(v.expires) {
		return "", false
	}
	return v.credential, true
}
