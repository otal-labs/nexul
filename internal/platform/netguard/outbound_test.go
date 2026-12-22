package netguard

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

// Each class of address against the Owner's private-network setting: public always passes, link-local and the
// metadata service never do, a private network or this host only while the setting is on.
func TestOutbound_EachAddressClassAgainstTheSetting(t *testing.T) {
	tests := []struct {
		name      string
		addr      string
		off, on   bool
		ruleNamed string
	}{
		{"public IPv4", "93.184.216.34", true, true, ""},
		{"public IPv6", "2606:4700::1111", true, true, ""},
		{"loopback", "127.0.0.1", false, true, "private network"},
		{"IPv6 loopback", "::1", false, true, "private network"},
		{"loopback written as mapped IPv6", "::ffff:127.0.0.1", false, true, "private network"},
		{"RFC 1918", "10.1.2.3", false, true, "private network"},
		{"RFC 1918 172.16/12", "172.20.0.1", false, true, "private network"},
		{"RFC 1918 192.168/16", "192.168.1.10", false, true, "private network"},
		{"unique local IPv6", "fd12:3456::1", false, true, "private network"},
		{"carrier-grade NAT (an overlay network)", "100.100.1.1", false, true, "private network"},
		{"cloud metadata", "169.254.169.254", false, false, "link-local"},
		{"AWS metadata over IPv6, a unique local address", "fd00:ec2::254", false, false, "metadata"},
		{"AWS EKS pod credentials", "fd00:ec2::23", false, false, "metadata"},
		{"Google Cloud metadata over IPv6", "fd20:ce::254", false, false, "metadata"},
		{"Scaleway metadata over IPv6", "fd00:42::42", false, false, "metadata"},
		{"Oracle Cloud metadata over IPv6", "fd00:c1::a9fe:a9fe", false, false, "metadata"},
		{"Akamai metadata over IPv6", "fd00:a9fe:a9fe::1", false, false, "metadata"},
		{"Alibaba Cloud metadata, in CGNAT space", "100.100.100.200", false, false, "metadata"},
		{"Azure's host endpoint, in public space", "168.63.129.16", false, false, "metadata"},
		{"IPv6 space nobody was given", "4000::1", false, false, "not a routable"},
		{"link-local IPv4", "169.254.1.1", false, false, "link-local"},
		{"link-local IPv6", "fe80::1", false, false, "link-local"},
		{"metadata written as mapped IPv6", "::ffff:169.254.169.254", false, false, "link-local"},
		{"public IPv4 through NAT64", "64:ff9b::5db8:d822", true, true, ""},
		{"RFC 1918 through NAT64", "64:ff9b::a01:203", false, true, "private network"},
		{"link-local metadata through NAT64", "64:ff9b::a9fe:a9fe", false, false, "link-local"},
		{"Alibaba Cloud metadata through NAT64", "64:ff9b::6464:64c8", false, false, "metadata"},
		{"Azure's host endpoint through NAT64", "64:ff9b::a83f:8110", false, false, "metadata"},
		{"unspecified through NAT64", "64:ff9b::", false, false, "not a routable"},
		{"a network's own NAT64 prefix", "64:ff9b:1::5db8:d822", false, false, "not a routable"},
		{"metadata as IPv4-compatible IPv6", "::a9fe:a9fe", false, false, "not a routable"},
		{"metadata as IPv4-translated IPv6", "::ffff:0:a9fe:a9fe", false, false, "not a routable"},
		{"loopback as IPv4-compatible IPv6", "::7f00:1", false, false, "not a routable"},
		{"metadata through 6to4", "2002:a9fe:a9fe::1", false, false, "not a routable"},
		{"unspecified, which reaches this host", "0.0.0.0", false, false, "not a routable"},
		{"multicast", "239.1.1.1", false, false, "not a routable"},
		{"documentation range", "192.0.2.1", false, false, "not a routable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ap := netip.AddrPortFrom(netip.MustParseAddr(tt.addr), 443)
			off, on := Outbound(func() bool { return false })(ap), Outbound(func() bool { return true })(ap)
			assert.Equal(t, tt.off, off == "", "setting off: %q", off)
			assert.Equal(t, tt.on, on == "", "setting on: %q", on)
			if !tt.off {
				assert.Contains(t, off, tt.ruleNamed)
			}
		})
	}
}

// inAny draws an address inside one of prefixes.
func inAny(t *rapid.T, prefixes []netip.Prefix) netip.Addr {
	p := rapid.SampledFrom(prefixes).Draw(t, "prefix")
	raw := p.Addr().AsSlice()
	for i, b := range rapid.SliceOfN(rapid.Byte(), len(raw), len(raw)).Draw(t, "rest") {
		host := byte(0xff)
		if fixed := p.Bits() - 8*i; fixed > 0 {
			host >>= min(fixed, 8)
		}
		raw[i] |= b & host
	}
	ip, _ := netip.AddrFromSlice(raw)
	return ip
}

// The verdict is about the address, never its spelling: a zone changes nothing, an IPv4 address written as IPv4-mapped
// or behind NAT64 gets its own verdict, and no other IPv6 form that embeds an IPv4 address reaches it.
func TestOutbound_HoweverAnAddressIsWritten_TheVerdictIsTheSame(t *testing.T) {
	anywhere := append([]netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0"), netip.MustParsePrefix("2000::/3")}, special...)
	for _, ip := range metadata {
		anywhere = append(anywhere, netip.PrefixFrom(ip, ip.BitLen()))
	}
	for _, exact := range []string{"::/128", "::1/128", "0.0.0.0/32"} {
		anywhere = append(anywhere, netip.MustParsePrefix(exact))
	}
	embedding := []string{"::", "::ffff:0:0:0", "64:ff9b:1::", "2002::", "2001::"}
	rapid.Check(t, func(t *rapid.T) {
		ip := inAny(t, anywhere)
		zone := rapid.StringMatching(`[a-z][a-z0-9]{0,7}`).Draw(t, "zone")
		allowed := rapid.Bool().Draw(t, "private targets allowed")
		refuse := Outbound(func() bool { return allowed })
		verdict := func(a netip.Addr) string { return refuse(netip.AddrPortFrom(a, 443)) }

		wide := netip.AddrFrom16(ip.As16())
		spellings := []netip.Addr{wide, wide.WithZone(zone)}
		if v4 := ip.Unmap(); v4.Is4() {
			raw, last := nat64.Addr().As16(), v4.As4()
			copy(raw[12:], last[:])
			spellings = append(spellings, netip.AddrFrom16(raw), netip.AddrFrom16(raw).WithZone(zone))
		}
		for _, same := range spellings {
			if verdict(same) != verdict(ip) || PublicAddr(netip.AddrPortFrom(same, 443)) != PublicAddr(netip.AddrPortFrom(ip, 443)) {
				t.Fatalf("%s is judged %q, and written as %s %q", ip, verdict(ip), same, verdict(same))
			}
		}
		if !ip.Is4() {
			return
		}
		raw, v4 := netip.MustParseAddr(rapid.SampledFrom(embedding).Draw(t, "embedded in")).As16(), ip.As4()
		at := 12
		if raw[0] == 0x20 && raw[1] == 0x02 {
			at = 2
		}
		copy(raw[at:], v4[:])
		for _, embedded := range []netip.Addr{netip.AddrFrom16(raw), netip.AddrFrom16(raw).WithZone(zone)} {
			if PublicAddr(netip.AddrPortFrom(embedded, 443)) || (!allowed && verdict(embedded) == "") {
				t.Fatalf("%s, which embeds %s, is reachable", embedded, ip)
			}
		}
	})
}

// fakeDNS answers every A query with the next address of answers, AAAA with none, the way a rebinding name answers a
// check with a public address and the dial that follows with a private one.
type fakeDNS struct {
	answers []netip.Addr
	asked   atomic.Int32
}

func (f *fakeDNS) dial(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer func() { _ = server.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
		// A conn that is no PacketConn carries DNS as over TCP: each message after its two-byte length.
		var size [2]byte
		if _, err := io.ReadFull(server, size[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(server, q); err != nil || len(q) < 12 {
			return
		}
		end := 12
		for end < len(q) && q[end] != 0 {
			end += int(q[end]) + 1
		}
		end += 5 // the root label, QTYPE and QCLASS
		qtype := binary.BigEndian.Uint16(q[end-4:])
		resp := append([]byte{}, q[:end]...)
		resp[2], resp[3] = 0x81, 0x80
		binary.BigEndian.PutUint16(resp[6:], 0)
		if qtype == 1 {
			i := int(f.asked.Add(1)) - 1
			addr := f.answers[min(i, len(f.answers)-1)].As4()
			binary.BigEndian.PutUint16(resp[6:], 1)
			resp = append(resp, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
			resp = append(resp, addr[:]...)
		}
		_, _ = server.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(resp))), resp...)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}()
	return client, nil
}

// A name that answers a check with a public address and the dial with this host's is refused at the dial: the address
// checked is the one connected to, so no earlier answer can vouch for a later one.
func TestOutboundDialer_RefusesARebindingNameAtTheAddressItConnectsTo(t *testing.T) {
	var hits atomic.Int32
	live := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(live.Close)
	port := strconv.Itoa(live.Listener.Addr().(*net.TCPAddr).Port)
	dns := &fakeDNS{answers: []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("127.0.0.1")}}
	resolver := &net.Resolver{PreferGo: true, Dial: dns.dial}

	first, err := resolver.LookupNetIP(t.Context(), "ip4", "rebind.example.com")
	require.NoError(t, err)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("93.184.216.34")}, first, "the check sees a public address")

	dialer := OutboundDialer(2*time.Second, Outbound(func() bool { return false }))
	dialer.Resolver = resolver
	client := &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: nil}}
	_, err = client.Get("http://rebind.example.com:" + port + "/hook")

	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "127.0.0.1 is on a private network or this host")
	assert.Zero(t, hits.Load(), "the live server on this host was never reached")
}

// An admin-set endpoint on this host or the instance's network is reached; one whose redirect leads to the cloud
// metadata service is refused at that hop.
func TestClient_SetByAdmin_ReachesThisHost_ButNoRedirectToLinkLocal(t *testing.T) {
	t.Parallel()
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(ok.Close)
	moved := httptest.NewServer(http.RedirectHandler("http://169.254.169.254/latest/meta-data/", http.StatusFound))
	t.Cleanup(moved.Close)
	c := Client(2*time.Second, SetByAdmin)
	t.Cleanup(c.CloseIdleConnections)
	assert.Empty(t, SetByAdmin(netip.MustParseAddrPort("10.1.2.3:443")), "the instance's own network is reachable")

	res, err := c.Get(ok.URL)
	require.NoError(t, err)
	_ = res.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusNoContent, res.StatusCode)

	_, err = c.Get(moved.URL)
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, RuleOf(err), "link-local")
}
