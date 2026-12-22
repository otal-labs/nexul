package connectors

import (
	"errors"
	"maps"
	"sync"
	"time"
)

// signInTTL is how long a provider sign-in may take to come back.
const signInTTL = 10 * time.Minute

// errSignInState is a callback for no sign-in waiting here.
var errSignInState = errors.New("sign-in state expired or mismatched — try connecting again")

// OAuthStart is where a sign-in sends the browser, and the state the provider must give back.
type OAuthStart struct {
	URL   string
	State string
}

type signIn struct {
	connectorID string
	userID      string
	expires     time.Time
}

// signIns are the sign-ins this server started and has not seen come back, by state. They are kept in memory, since a
// restart costs no more than starting one again.
type signIns struct {
	mu      sync.Mutex
	waiting map[string]signIn
}

func (s *signIns) add(state string, in signIn, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting == nil {
		s.waiting = map[string]signIn{}
	}
	maps.DeleteFunc(s.waiting, func(_ string, old signIn) bool { return !now.Before(old.expires) })
	s.waiting[state] = in
}

// take ends the wait for state, so it completes one sign-in at most, on the connector it was started for.
func (s *signIns) take(state, connectorID string, now time.Time) (signIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, ok := s.waiting[state]
	delete(s.waiting, state)
	if !ok || in.connectorID != connectorID || !now.Before(in.expires) {
		return signIn{}, errSignInState
	}
	return in, nil
}
