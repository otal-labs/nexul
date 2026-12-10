package httpx

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestAddrLimiter_SpendsEachAddressOnItsOwn: a flooding address runs out alone, an IPv6 host's whole /64 is one
// address, the route-wide bucket stops everyone, and forgetting past maxAddrs starts an address over.
func TestAddrLimiter_SpendsEachAddressOnItsOwn(t *testing.T) {
	allow := func(l *AddrLimiter, addr string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		return l.Allow(r)
	}

	l := NewAddrLimiter(0, 2, 0, 100, 10)
	assert.True(t, allow(l, "203.0.113.9:1"))
	assert.True(t, allow(l, "203.0.113.9:2"))
	assert.False(t, allow(l, "203.0.113.9:3"), "its burst is spent")
	assert.True(t, allow(l, "198.51.100.4:1"), "another address keeps its own")
	assert.True(t, allow(l, "[2001:db8:1:2::a]:1"))
	assert.True(t, allow(l, "[2001:db8:1:2::b]:1"))
	assert.False(t, allow(l, "[2001:db8:1:2::c]:1"), "one /64 is one address")

	everyone := NewAddrLimiter(0, 5, 0, 1, 10)
	assert.True(t, allow(everyone, "203.0.113.1:1"))
	assert.False(t, allow(everyone, "203.0.113.2:1"), "the route's own bucket is spent")

	forgetful := NewAddrLimiter(0, 1, 0, 100, 1)
	assert.True(t, allow(forgetful, "203.0.113.1:1"))
	assert.True(t, allow(forgetful, "203.0.113.2:1"), "a new address past the cap starts the memory over")
	assert.True(t, allow(forgetful, "203.0.113.1:1"), "so the first one is forgotten")
}
