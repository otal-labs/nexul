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

// The production client refuses every address that is not public at the dial, a name resolving to one included, and a
// person sees only that it could not be reached, never which kind of refusal or failure it was.
func TestNewDestinationClient_RefusesWhatIsNotPublicAtTheDial(t *testing.T) {
	live := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(live.Close)
	port := strconv.Itoa(live.Listener.Addr().(*net.TCPAddr).Port)
	s := &NotificationService{now: time.Now, dest: &destinations{client: NewDestinationClient()}}

	for name, url := range map[string]string{
		"RFC 1918":                     "https://10.0.0.1/hook",
		"cloud metadata":               "https://169.254.169.254/latest/meta-data/",
		"loopback with a live server":  "https://127.0.0.1:" + port + "/hook",
		"a name resolving to loopback": "https://localhost:" + port + "/hook",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.dest.client.Post(url, "application/json", nil)
			require.ErrorIs(t, err, netguard.ErrRefused)

			status, err := s.post(t.Context(), &Destination{Kind: DestinationSlack, URL: url}, &Delivery{Title: "api crashed"})
			assert.Zero(t, status)
			assert.EqualError(t, err, "the destination could not be reached")
		})
	}
}
