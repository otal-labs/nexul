package calendar

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// The proof of work a booking form solves before it sends: a nonce whose SHA-256 with the challenge starts with
// ChallengeBits zero bits, about a second of a browser's time and a real cost to a script booking by the thousand.
const (
	ChallengeBits = 16
	challengeTTL  = time.Hour
	// bookingsPerAddress caps one address's bookings an hour; behind a proxy that hides addresses the page's daily cap holds.
	bookingsPerAddress = 5
)

// BotCheck is the instance's Turnstile connector, which a booking form passes on top of the challenge when it is set.
type BotCheck interface {
	// SiteKey is the key the form's widget runs with, empty when the instance has no Turnstile connector.
	SiteKey(ctx context.Context) string
	// Verify refuses a token the widget did not give, and passes any token when the instance has no connector.
	Verify(ctx context.Context, token string) error
}

// Challenge is a proof-of-work puzzle the booking form solves, signed so the server keeps nothing until it is spent.
type Challenge struct {
	Token string `json:"token"`
	Bits  int    `json:"bits"`
}

// guard holds the keys and memory the public booking routes check visitors with.
// ponytail: in memory in one process, so a restart forgets spent challenges and counts; challenges expire within the hour anyway.
type guard struct {
	key   []byte
	mu    sync.Mutex
	spent map[string]time.Time
	hits  map[string][]time.Time
}

func newGuard(key []byte) *guard {
	return &guard{key: key, spent: map[string]time.Time{}, hits: map[string][]time.Time{}}
}

func (g *guard) sign(parts ...string) string {
	mac := hmac.New(sha256.New, g.key)
	mac.Write([]byte(strings.Join(parts, "|")))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// challenge issues a puzzle valid for an hour.
func (g *guard) challenge(now time.Time) (Challenge, error) {
	salt := make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		return Challenge{}, fmt.Errorf("make challenge: %w", err)
	}
	body := hex.EncodeToString(salt) + "." + strconv.FormatInt(now.Add(challengeTTL).Unix(), 10)
	return Challenge{Token: body + "." + g.sign("challenge", body), Bits: ChallengeBits}, nil
}

// spend checks a solved puzzle and marks it used, so one solution books once.
func (g *guard) spend(now time.Time, token, nonce string) error {
	bad := fmt.Errorf("%w: the form's check failed; reload the page and try again", apperrs.ErrInvalid)
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(nonce) == 0 || len(nonce) > 32 {
		return bad
	}
	body := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(parts[2]), []byte(g.sign("challenge", body))) {
		return bad
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > expires {
		return bad
	}
	if !Solves(token, nonce, ChallengeBits) {
		return bad
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, until := range g.spent {
		if now.After(until) {
			delete(g.spent, k)
		}
	}
	if _, used := g.spent[parts[0]]; used {
		return bad
	}
	g.spent[parts[0]] = time.Unix(expires, 0)
	return nil
}

// Solves says SHA-256 of token and nonce starts with want zero bits.
func Solves(token, nonce string, want int) bool {
	sum := sha256.Sum256([]byte(token + nonce))
	zero := 0
	for _, b := range sum {
		if b != 0 {
			zero += bits.LeadingZeros8(b)
			break
		}
		zero += 8
	}
	return zero >= want
}

// take spends one of addr's bookings this hour, refusing past the cap.
func (g *guard) take(now time.Time, addr string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var kept []time.Time
	for _, at := range g.hits[addr] {
		if now.Sub(at) < time.Hour {
			kept = append(kept, at)
		}
	}
	if len(kept) >= bookingsPerAddress {
		g.hits[addr] = kept
		return fmt.Errorf("%w: too many bookings from here, try again in an hour", apperrs.ErrRateLimited)
	}
	g.hits[addr] = append(kept, now)
	if len(g.hits) > 10000 {
		g.hits = map[string][]time.Time{addr: g.hits[addr]}
	}
	return nil
}

// manageToken is the secret in a booking's cancel and reschedule link.
func (g *guard) manageToken(bookingID string) string { return g.sign("booking", bookingID) }

func (g *guard) checkManage(bookingID, token string) error {
	if !hmac.Equal([]byte(token), []byte(g.manageToken(bookingID))) {
		return fmt.Errorf("booking %s: %w", bookingID, apperrs.ErrNotFound)
	}
	return nil
}
