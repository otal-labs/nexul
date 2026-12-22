package httpx

import (
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"pgregory.net/rapid"
)

// Every limit that counts by address asks LimitKey, so this is what one budget is.
func TestLimitKey_IsOnePerIPv4AddressAndPerIPv6Network(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v4 := netip.AddrFrom4([4]byte(rapid.SliceOfN(rapid.Byte(), 4, 4).Draw(t, "v4")))
		assert.Equal(t, v4.String(), LimitKey(v4.String()))
		assert.Equal(t, v4.String(), LimitKey("::ffff:"+v4.String()), "the same address written as IPv6")
		raw := v4.As4()
		nat64 := netip.AddrFrom16([16]byte(append([]byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}, raw[:]...)))
		assert.Equal(t, v4.String(), LimitKey(nat64.String()), "the same address behind NAT64")

		network, host, other := rapid.SliceOfN(rapid.Byte(), 8, 8).Draw(t, "network"), rapid.SliceOfN(rapid.Byte(), 8, 8), rapid.IntRange(0, 63).Draw(t, "other bit")
		network[0] |= 0x20 // outside ::/64, which holds the addresses above
		in := func(network []byte, name string) string {
			return netip.AddrFrom16([16]byte(append(slices.Clone(network), host.Draw(t, name)...))).String()
		}
		key := LimitKey(in(network, "a host"))
		assert.Equal(t, key, LimitKey(in(network, "another host")), "one subscriber holds the whole /64")
		assert.Equal(t, key, LimitKey(in(network, "a host behind a zone")+"%eth0"))
		next := slices.Clone(network)
		next[other/8] ^= 1 << (other % 8)
		assert.NotEqual(t, key, LimitKey(in(next, "a host next door")))
	})
	assert.Equal(t, "not an address", LimitKey("not an address"))
}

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
