package connectors

import (
	"fmt"
	"maps"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const (
	// signInTTL is how long a provider sign-in may take to come back.
	signInTTL = 10 * time.Minute
	// installTTL is how long the install page may take, since an organization's owner may have to approve it first.
	installTTL = 24 * time.Hour
	// maxSignIns is how many sign-ins one person may have waiting; another start drops their oldest.
	maxSignIns = 10
)

var (
	// errSignInState is a callback for no sign-in waiting here.
	errSignInState = fmt.Errorf("%w: sign-in state expired or mismatched — try connecting again", apperrs.ErrInvalid)
	// errNoCode is a sign-in cancelled at the provider.
	errNoCode = fmt.Errorf("%w: the provider sent no authorization code — try connecting again", apperrs.ErrInvalid)
)

// OAuthStart is where a sign-in sends the browser, and the state the provider must give back.
type OAuthStart struct {
	URL   string
	State string
	// Life is how long the state holds.
	Life time.Duration
}

type signIn struct {
	connectorID string
	userID      string
	started     time.Time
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
	s.dropOldest(in.userID)
	s.waiting[state] = in
}

// dropOldest leaves userID room for one more sign-in.
func (s *signIns) dropOldest(userID string) {
	oldest, theirs := "", 0
	for state, in := range s.waiting {
		if in.userID != userID {
			continue
		}
		theirs++
		if oldest == "" || in.started.Before(s.waiting[oldest].started) {
			oldest = state
		}
	}
	if theirs >= maxSignIns {
		delete(s.waiting, oldest)
	}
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
