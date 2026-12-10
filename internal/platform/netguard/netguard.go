// Package netguard keeps an outbound request a person aimed at a URL off the server's own network: the address is
// checked after DNS, at the dial, on every hop.
package netguard

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// ErrRefused is a dial to an address that is not public.
var ErrRefused = errors.New("dial refused")

// nonPublic are the ranges netip's own checks leave open: CGNAT, the documentation and benchmark nets, reserved
// space, and IPv6 prefixes that embed an IPv4 address (IPv4-compatible and -translated, NAT64, Teredo, 6to4).
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

// PublicAddr is false for loopback, private (RFC 1918, ULA), link-local (cloud metadata), multicast, and nonPublic.
func PublicAddr(ap netip.AddrPort) bool {
	ip := ap.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	return !slices.ContainsFunc(nonPublic, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// Dialer checks the address it is about to connect to, after DNS, so neither a redirect nor a rebinding answer
// reaches a host allow refuses. A client using it sets no proxy, whose address would be the only one checked.
func Dialer(timeout time.Duration, allow func(netip.AddrPort) bool) *net.Dialer {
	return &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !allow(ap) {
			return fmt.Errorf("%w: %s is not a public address", ErrRefused, address)
		}
		return nil
	}}
}
