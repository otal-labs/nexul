package workspace

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	_ = resp.Body.Close()
	_, err = on.Post(urls["cloud metadata"], "application/json", nil)
	require.ErrorIs(t, err, netguard.ErrRefused)
	assert.Contains(t, netguard.RuleOf(err), "link-local")
}
