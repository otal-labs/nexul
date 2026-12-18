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
		{"link-local IPv4", "169.254.1.1", false, false, "link-local"},
		{"link-local IPv6", "fe80::1", false, false, "link-local"},
		{"metadata written as mapped IPv6", "::ffff:169.254.169.254", false, false, "link-local"},
		{"metadata through NAT64", "64:ff9b::a9fe:a9fe", false, false, "not a routable"},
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
