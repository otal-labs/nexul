// Package netguard keeps an outbound request a person aimed at a URL off the server's own network: the address is
// checked after DNS, at the dial, on every hop.
package netguard

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// ErrRefused is a dial to an address that is not public.
var ErrRefused = errors.New("dial refused")

// nonPublic are the ranges netip's own checks leave open: CGNAT, the documentation and benchmark nets, reserved
// space, and what is special inside globalV6, such as the prefixes that embed an IPv4 address (Teredo, 6to4).
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

// globalV6 is all the IPv6 space IANA hands out as public; the forms that spell an IPv4 address (IPv4-compatible,
// IPv4-translated, a network's own NAT64) lie outside it.
var globalV6 = netip.MustParsePrefix("2000::/3")

// metadata are the addresses outside link-local where a cloud answers its machines, credentials included.
var metadata = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"),      // AWS instance metadata
	netip.MustParseAddr("fd00:ec2::23"),       // AWS EKS pod credentials
	netip.MustParseAddr("fd20:ce::254"),       // Google Cloud
	netip.MustParseAddr("fd00:42::42"),        // Scaleway
	netip.MustParseAddr("fd00:c1::a9fe:a9fe"), // Oracle Cloud
	netip.MustParseAddr("fd00:a9fe:a9fe::1"),  // Akamai (Linode)
	netip.MustParseAddr("100.100.100.200"),    // Alibaba Cloud
	netip.MustParseAddr("168.63.129.16"),      // Azure, inside public space
}

// nat64 is the prefix every NAT64 gateway takes (RFC 6052): on a network with IPv6 alone, DNS answers it for a host that
// has only an IPv4 address, and the dial reaches that host.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// Plain is ip in the one spelling every rule compares, since netip's checks tell apart spellings a dial does not: without
// a zone, and as the IPv4 address it is when written as IPv6 or behind NAT64, where that is its last four bytes.
func Plain(ip netip.Addr) netip.Addr {
	ip = ip.Unmap().WithZone("")
	if nat64.Contains(ip) {
		raw := ip.As16()
		return netip.AddrFrom4([4]byte(raw[12:]))
	}
	return ip
}

// PublicAddr is false for loopback, private (RFC 1918, ULA), link-local and metadata, multicast, and nonPublic.
func PublicAddr(ap netip.AddrPort) bool {
	ip := Plain(ap.Addr())
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || slices.Contains(metadata, ip) || (ip.Is6() && !globalV6.Contains(ip)) {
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

// cgnat is carrier-grade NAT space, which overlay networks such as Tailscale number a private network's hosts in.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Outbound is the rule an outbound post a person aims dials by (ADR 0306): a public address always; a private
// network's or this host's only while allowPrivate says so; link-local, where the cloud metadata service answers, its
// other addresses, and anything else that is not a routable public address never. It names the rule that refuses an address, "" for none.
func Outbound(allowPrivate func() bool) func(netip.AddrPort) string {
	return func(ap netip.AddrPort) string {
		ip := Plain(ap.Addr())
		switch {
		case PublicAddr(ap):
			return ""
		case ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast():
			return "link-local, where the cloud metadata service answers, which is never reachable"
		case slices.Contains(metadata, ip):
			return "where a cloud's metadata service answers, which is never reachable"
		case ip.IsLoopback() || ip.IsPrivate() || cgnat.Contains(ip):
			if allowPrivate() {
				return ""
			}
			return "on a private network or this host, which is reachable only while the Owner allows private-network targets"
		}
		return "not a routable public address"
	}
}

// Refusal is a dial OutboundDialer refused: the address and the rule that refused it. It is ErrRefused.
type Refusal struct {
	Addr netip.Addr
	Rule string
}

func (r *Refusal) Error() string        { return fmt.Sprintf("%s: %s is %s", ErrRefused, r.Addr, r.Rule) }
func (r *Refusal) Is(target error) bool { return target == ErrRefused }

// RuleOf is the rule that refused err's dial, without the address, which only the server's own network knows; "" when
// no rule refused it.
func RuleOf(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Rule
	}
	return ""
}

// OutboundDialer refuses to connect to an address refuse names a rule for. It checks the address the dial connects to,
// after DNS and on every hop, so a name that answers with a public address first and a private one at the dial is
// refused too. A client using it sets no proxy, whose address would be the only one checked.
func OutboundDialer(timeout time.Duration, refuse func(netip.AddrPort) string) *net.Dialer {
	return &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: %s is not an address", ErrRefused, address)
		}
		if why := refuse(ap); why != "" {
			return &Refusal{Addr: Plain(ap.Addr()), Rule: why}
		}
		return nil
	}}
}

// SetByAdmin is the rule for an endpoint only an instance admin sets, such as a sign-in provider or an audit receiver:
// these sit on the instance's own network as often as not, so only link-local and non-routable addresses are refused
// (ADR 0328).
var SetByAdmin = Outbound(func() bool { return true })

// Client is an HTTP client whose every connection, a redirect's included, dials through OutboundDialer(refuse); a proxy
// the server's environment names is kept, since whoever runs the server chose it and dropping it could cut sign-in.
func Client(timeout time.Duration, refuse func(netip.AddrPort) string) *http.Client {
	dial := OutboundDialer(timeout, refuse)
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: dial.DialContext, Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, TLSHandshakeTimeout: timeout, IdleConnTimeout: 90 * time.Second,
	}}
}
