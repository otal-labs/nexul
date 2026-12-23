package modelservice

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func ptr(s string) *string { return &s }

func TestPatch_Over(t *testing.T) {
	saved := Settings{URL: "https://models.example.com/v1", Model: "small", Key: "old"}
	for _, bad := range []string{"", "models.example.com", "ftp://models.example.com", "https://alice:pw@models.example.com/v1", "https://models.example.com/v1?key=1", "https://models.example.com/v1#x"} {
		_, err := Patch{URL: ptr(bad)}.Over(saved)
		require.ErrorIs(t, err, apperrs.ErrInvalid, bad)
	}
	_, err := Patch{Model: ptr(" ")}.Over(saved)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = Patch{Key: ptr("op://half")}.Over(saved)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a broken secret reference")

	same, err := Patch{URL: ptr(" https://models.example.com/v1/ "), Model: ptr("large"), Key: ptr("")}.Over(saved)
	require.NoError(t, err)
	assert.Equal(t, Settings{URL: "https://models.example.com/v1", Model: "large", Key: "old"}, same, "a blank key keeps the saved one")
	moved, err := Patch{URL: ptr("https://elsewhere.example.com/v1")}.Over(saved)
	require.NoError(t, err)
	assert.Empty(t, moved.Key, "a key is never sent to an address it was not typed for")
}

// Plain http reaches this host and its network, where an own service lives, and never a public address.
func TestPrivateOnly(t *testing.T) {
	at := func(ip string) string { return privateOnly(netip.AddrPortFrom(netip.MustParseAddr(ip), 80)) }
	assert.Empty(t, at("127.0.0.1"))
	assert.Empty(t, at("192.168.1.10"))
	assert.Equal(t, publicPlain, at("93.184.216.34"))
	assert.Contains(t, at("169.254.169.254"), "link-local")
	plain, ok := NewClient(time.Second).plain.Transport.(*http.Transport)
	require.True(t, ok)
	assert.Nil(t, plain.Proxy, "through a proxy the rule would check the proxy's address")
}

func TestPost_AFailureSaysWhyWithoutTheKeyOrTheResolvedAddress(t *testing.T) {
	elsewhere := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		case "/busy":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/key":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key s3cret-key for: the plan nobody may read","code":"invalid_api_key"}}`)) //nolint:errcheck // the test reads what arrived
		case "/quotes":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"m","code":"the plan nobody may read"}}`)) //nolint:errcheck // the test reads what arrived
		default:
			_, _ = w.Write([]byte("<html>")) //nolint:errcheck // the test reads what arrived
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient(5 * time.Second)
	post := func(url, path string) *Failure {
		var out any
		err := c.Post(t.Context(), Settings{URL: url, Key: "s3cret-key"}, path, "application/json", strings.NewReader("{}"), &out)
		var f *Failure
		require.ErrorAs(t, err, &f)
		return f
	}

	assert.Contains(t, post(srv.URL, "/moved").Error(), "redirects elsewhere")
	assert.Zero(t, elsewhere, "the text goes only where the Owner said")
	assert.Equal(t, 7*time.Second, post(srv.URL, "/busy").RetryAfter)
	assert.Equal(t, "the service answered 401: it does not accept the key (invalid_api_key)", post(srv.URL, "/key").Error(), "nothing the service quotes back")
	assert.Equal(t, "the service answered 400: it does not take this request", post(srv.URL, "/quotes").Error(), "a code that is a sentence is no code")
	assert.Contains(t, post(srv.URL, "/page").Error(), "OpenAI format")
	assert.Contains(t, post("http://169.254.169.254", "/v1").Error(), "link-local")
	srv.Close()
	assert.Equal(t, "the address could not be reached", post(srv.URL, "/gone").Error())
}
