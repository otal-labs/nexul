package httpx

import (
	"net/http"
	"net/netip"
	"sync"

	"golang.org/x/time/rate"

	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// AddrLimiter bounds an anonymous route: a bucket per client address, so one flooding address never crowds out
// another, and one for the whole route as a backstop far above what one address may send.
type AddrLimiter struct {
	perAddr   rate.Limit
	addrBurst int
	maxAddrs  int
	all       *rate.Limiter
	mu        sync.Mutex
	// byAddr starts over when it grows past maxAddrs, which forgets only who was recently busy.
	byAddr map[string]*rate.Limiter
}

// NewAddrLimiter lets each address perAddr requests a second with a burst of addrBurst, and the route perSecond with
// a burst of burst, remembering at most maxAddrs addresses.
func NewAddrLimiter(perAddr rate.Limit, addrBurst int, perSecond rate.Limit, burst, maxAddrs int) *AddrLimiter {
	return &AddrLimiter{
		perAddr: perAddr, addrBurst: addrBurst, maxAddrs: maxAddrs, all: rate.NewLimiter(perSecond, burst),
		byAddr: map[string]*rate.Limiter{},
	}
}

// Allow spends one request of the client's address (ClientAddr, so behind a trusted proxy the forwarded one), then
// one of the route's.
func (l *AddrLimiter) Allow(r *http.Request) bool {
	key := LimitKey(ClientAddr(r))
	l.mu.Lock()
	lim, ok := l.byAddr[key]
	if !ok {
		if len(l.byAddr) >= l.maxAddrs {
			l.byAddr = map[string]*rate.Limiter{}
		}
		lim = rate.NewLimiter(l.perAddr, l.addrBurst)
		l.byAddr[key] = lim
	}
	l.mu.Unlock()
	return lim.Allow() && l.all.Allow()
}

// LimitKey is whose budget the client at addr spends, in every limit that counts by address: its IPv4 address, also when
// NAT64 or an IPv6 spelling carries it, or its IPv6 /64, which one subscriber holds whole.
func LimitKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	if ip = netguard.Plain(ip); ip.Is4() {
		return ip.String()
	}
	p, _ := ip.Prefix(64) //nolint:errcheck // a valid IPv6 address always has a /64
	return p.String()
}
