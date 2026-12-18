package workspace

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// The production client checks the address it connects to against the Owner's private-network setting: with it off a
// private network, this host (a name resolving to it included) and the metadata service are refused, and the send
// names the rule but never the address; with it on, this host is reached, and the metadata service still never is.
func TestNewDestinationClient_RefusesAtTheDialByTheOwnersSetting(t *testing.T) {
	live := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(live.Close)
	port := strconv.Itoa(live.Listener.Addr().(*net.TCPAddr).Port)
	urls := map[string]string{
		"RFC 1918":                     "https://10.0.0.1/hook",
		"cloud metadata":               "https://169.254.169.254/latest/meta-data/",
		"loopback with a live server":  "https://127.0.0.1:" + port + "/hook",
		"a name resolving to loopback": "https://localhost:" + port + "/hook",
	}
	off := &NotificationService{now: time.Now, dest: &destinations{client: NewDestinationClient(netguard.Outbound(func() bool { return false }))}}
	for name, url := range urls {
		t.Run("off: "+name, func(t *testing.T) {
			status, err := off.post(t.Context(), &Destination{Kind: DestinationSlack, URL: url}, &Delivery{Title: "api crashed"})
			assert.Zero(t, status)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "refused: the address is ")
			assert.NotContains(t, err.Error(), "127.0.0.1")
			assert.NotContains(t, err.Error(), "10.0.0.1")
		})
	}

	on := NewDestinationClient(netguard.Outbound(func() bool { return true }))
	on.Transport.(*http.Transport).TLSClientConfig = live.Client().Transport.(*http.Transport).TLSClientConfig
	resp, err := on.Post(urls["loopback with a live server"], "application/json", nil)
	require.NoError(t, err, "with the setting on, a receiver on this host is reached")
	_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	_, err = on.Post(urls["cloud metadata"], "application/json", nil)
	require.ErrorIs(t, err, netguard.ErrRefused)
	assert.Contains(t, netguard.RuleOf(err), "link-local")
}

// Saving a destination asks the dial's own rule, so a person learns at once, with the rule named, instead of from a
// dead letter: the metadata service and link-local never; this host and the private network only while the Owner's
// setting allows them for destinations. The address a name resolves to is never put in the answer.
func TestDestinationSave_RefusesWhatTheDialWouldWithTheRule(t *testing.T) {
	ctx := identity.WithActor(context.Background(), identity.Actor{ID: "u-owner", Session: true})
	in := func(url string) DestinationInput {
		return DestinationInput{Name: "ops", Kind: DestinationSlack, URL: url, Events: []AlertEvent{AlertServiceDown}}
	}
	for _, allowPrivate := range []bool{false, true} {
		s := &NotificationService{now: time.Now, dest: &destinations{refuse: netguard.Outbound(func() bool { return allowPrivate })}}
		for url, refusedWhenOff := range map[string]string{
			"https://127.0.0.1/hook":                     "private network",
			"https://localhost/hook":                     "private network",
			"https://10.0.0.1/hook":                      "private network",
			"https://169.254.169.254/latest/meta-data/":  "link-local",
			"https://[::ffff:169.254.169.254]/meta-data": "link-local",
			"https://93.184.216.34/hook":                 "",
		} {
			_, err := s.newDestination(ctx, "ws-1", in(url))
			want := refusedWhenOff
			if allowPrivate && want == "private network" {
				want = ""
			}
			if want == "" {
				assert.NoError(t, err, "%s with private targets %v", url, allowPrivate)
				continue
			}
			require.ErrorIs(t, err, apperrs.ErrInvalid, url)
			assert.Contains(t, err.Error(), want, url)
			if strings.Contains(url, "localhost") {
				assert.Contains(t, err.Error(), "localhost is ")
				assert.NotContains(t, err.Error(), "127.0.0.1", "a name's resolved address stays out of the answer")
			}
		}
		dest := &Destination{Kind: DestinationSlack, URL: "https://93.184.216.34/hook"}
		err := s.applyDestination(ctx, dest, DestinationPatch{URL: ptrTo("https://169.254.169.254/")})
		require.ErrorIs(t, err, apperrs.ErrInvalid, "an update asks the same rule")
	}
}

func ptrTo[T any](v T) *T { return &v }
