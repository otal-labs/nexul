package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// tunnelAPI stubs the account-scoped tunnel endpoints; WithAccountID pins the account so these tests never call GET /accounts.
type tunnelAPI struct {
	mu        sync.Mutex
	reqs      []string
	create    any
	list      any
	get       any
	rotate    any
	token     string
	status    int
	errBody   string
	failConns bool
	// ingress is the tunnel's stored configuration, mutated by PUT
	// .../configurations and served back by GET .../configurations — lets
	// tests exercise the real read-modify-write round trip.
	ingress []map[string]any
	// source is where the tunnel says it is set up.
	source string
	// settings is the rest of that configuration, replaced whole by a PUT as Cloudflare does.
	settings map[string]any
	// meanwhile runs once, before the first PUT of a configuration is taken.
	meanwhile func()
}

func (f *tunnelAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	status := f.status
	errBody := f.errBody
	f.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		if errBody != "" {
			_, _ = w.Write([]byte(errBody)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
		return
	}
	if r.Method == http.MethodDelete && hasSuffix(r.URL.Path, "/connections") && f.failConns {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1000,"message":"boom"}],"result":null}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		return
	}
	if hasSuffix(r.URL.Path, "/configurations") {
		f.serveConfigurations(w, r)
		return
	}
	writeJSON(w, map[string]any{"success": true, "result": f.resultFor(r), "errors": []any{}})
}

// serveConfigurations backs the read-modify-write round trip: PUT replaces the stored ingress, GET (and the
// PUT response) echo it back.
func (f *tunnelAPI) serveConfigurations(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	run := f.meanwhile
	if r.Method == http.MethodPut {
		f.meanwhile = nil
	}
	f.mu.Unlock()
	if run != nil && r.Method == http.MethodPut {
		run()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPut {
		var body struct {
			Config struct {
				Ingress []map[string]any `json:"ingress"`
			} `json:"config"`
		}
		var whole struct {
			Config map[string]any `json:"config"`
		}
		raw, _ := io.ReadAll(r.Body)    //nolint:errcheck // a bad request fails the test's checks on what the fake received
		_ = json.Unmarshal(raw, &body)  //nolint:errcheck // as above
		_ = json.Unmarshal(raw, &whole) //nolint:errcheck // as above
		delete(whole.Config, "ingress")
		f.ingress, f.settings = body.Config.Ingress, whole.Config
	}
	config := map[string]any{"ingress": f.ingress}
	maps.Copy(config, f.settings)
	writeJSON(w, map[string]any{"success": true, "result": map[string]any{"config": config, "source": f.source}, "errors": []any{}})
}

// resultFor picks the stubbed response body for every other tunnel endpoint by method and path.
func (f *tunnelAPI) resultFor(r *http.Request) any {
	switch {
	case r.Method == http.MethodPost && hasSuffix(r.URL.Path, "/cfd_tunnel"):
		return f.create
	case r.Method == http.MethodGet && hasSuffix(r.URL.Path, "/token"):
		return f.token
	case r.Method == http.MethodGet && hasSuffix(r.URL.Path, "/cfd_tunnel"):
		return f.list
	case r.Method == http.MethodGet:
		return f.get
	case r.Method == http.MethodPatch:
		return f.rotate
	default:
		return f.get
	}
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func newTunnelClient(t *testing.T, api *tunnelAPI) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(api)
	u, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	c := New("test-token", WithBaseURL(u), WithAccountID("acct-1"))
	return c, srv
}

func TestClient_CreateTunnel(t *testing.T) {
	api := &tunnelAPI{create: map[string]any{
		"id": "t1", "name": "api-tunnel", "account_tag": "acct-1", "status": "inactive", "token": "eyJ0b2tlbiJ9",
	}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	tunnel, err := c.CreateTunnel(context.Background(), "api-tunnel")
	require.NoError(t, err)
	assert.Equal(t, "t1", tunnel.ID)
	assert.Equal(t, "api-tunnel", tunnel.Name)
	assert.Equal(t, "eyJ0b2tlbiJ9", tunnel.Token)
	assert.Equal(t, "acct-1", tunnel.AccountID)
	require.Len(t, api.reqs, 1)
	assert.Contains(t, api.reqs[0], "POST /client/v4/accounts/acct-1/cfd_tunnel")
}

func TestClient_ListTunnels(t *testing.T) {
	api := &tunnelAPI{list: []map[string]any{
		{"id": "t1", "name": "one", "account_tag": "acct-1", "status": "healthy"},
		{"id": "t2", "name": "two", "account_tag": "acct-1", "status": "inactive"},
	}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	tunnels, err := c.ListTunnels(context.Background())
	require.NoError(t, err)
	require.Len(t, tunnels, 2)
	assert.Equal(t, "one", tunnels[0].Name)
}

// A tunnel past the first page read as gone from the account, so its status never moved again.
func TestClient_ListTunnels_ReadsEveryPageOfTheOnesNotDeleted(t *testing.T) {
	live := make([]map[string]any, 51)
	for i := range live {
		live[i] = map[string]any{"id": fmt.Sprintf("t%d", i), "account_tag": "acct-1", "status": "healthy"}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hasSuffix(r.URL.Path, "/cfd_tunnel") {
			writeJSON(w, map[string]any{"success": true, "result": []any{}, "errors": []any{}})
			return
		}
		assert.Equal(t, "false", r.URL.Query().Get("is_deleted"))
		page := live[:50]
		if r.URL.Query().Get("page") == "2" {
			page = live[50:]
		}
		writeJSON(w, map[string]any{"success": true, "result": page, "errors": []any{}})
	}))
	defer srv.Close()
	base, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	tunnels, err := New("test-token", WithBaseURL(base), WithAccountID("acct-1")).ListTunnels(t.Context())
	require.NoError(t, err)
	require.Len(t, tunnels, 51)
	assert.Equal(t, "t50", tunnels[50].ID)
}

func TestClient_GetTunnel(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1", "name": "one", "account_tag": "acct-1", "status": "healthy"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	tunnel, err := c.GetTunnel(context.Background(), "t1")
	require.NoError(t, err)
	assert.Equal(t, "healthy", tunnel.Status)
}

func TestClient_DeleteTunnel(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	require.NoError(t, c.DeleteTunnel(context.Background(), "t1"))
	assert.Equal(t, []string{
		"DELETE /client/v4/accounts/acct-1/cfd_tunnel/t1/connections",
		"DELETE /client/v4/accounts/acct-1/cfd_tunnel/t1",
	}, api.reqs, "connectors are cleaned up, then the tunnel goes")
}

func TestClient_DeleteTunnel_ConnectionCleanupFailureStopsBeforeTheDelete(t *testing.T) {
	api := &tunnelAPI{failConns: true}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	require.Error(t, c.DeleteTunnel(context.Background(), "t1"))
	assert.Equal(t, []string{"DELETE /client/v4/accounts/acct-1/cfd_tunnel/t1/connections"}, api.reqs)
}

func TestClient_DeleteTunnel_StillMapsCloudflaresRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasSuffix(r.URL.Path, "/connections") {
			writeJSON(w, map[string]any{"success": true, "result": nil, "errors": []any{}})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1022,"message":"This tunnel has active connections"}],"result":null}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	c := New("test-token", WithBaseURL(u), WithAccountID("acct-1"))

	err = c.DeleteTunnel(context.Background(), "t1")

	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "active connections")
}

func TestClient_DeleteTunnel_MissingIsNoOp(t *testing.T) {
	api := &tunnelAPI{status: http.StatusNotFound, errBody: `{"success":false,"errors":[{"code":1001,"message":"not found"}],"result":null}`}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	require.NoError(t, c.DeleteTunnel(context.Background(), "ghost"), "delete of an absent tunnel is idempotent")
}

func TestClient_RouteTunnelHostname(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://localhost:80"}))
	assert.Contains(t, api.reqs[0], "GET /client/v4/accounts/acct-1/cfd_tunnel/t1/configurations")
	assert.Contains(t, api.reqs[1], "PUT /client/v4/accounts/acct-1/cfd_tunnel/t1/configurations")
}

// TestClient_RouteTunnelHostname_SecondHostnameSurvivesFirst is the
// regression test for the replace-only bug: routing a second hostname on the
// same tunnel used to PUT a two-rule ingress (the new hostname plus the
// catch-all), silently dropping the first hostname. Read-modify-write means
// both survive.
func TestClient_RouteTunnelHostname_SecondHostnameSurvivesFirst(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()

	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://app:80"}))
	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "api.example.com", Service: "http://api:8080"}))

	ingress, err := c.ListTunnelHostnames(context.Background(), "t1")
	require.NoError(t, err)
	require.Len(t, ingress, 2, "both hostnames survive")
	assert.Equal(t, "app.example.com", ingress[0].Hostname)
	assert.Equal(t, "http://app:80", ingress[0].Service)
	assert.Equal(t, "api.example.com", ingress[1].Hostname)
	assert.Equal(t, "http://api:8080", ingress[1].Service)
}

func TestClient_EveryIngressWrittenBackEndsWithTheOneCatchAllCloudflareRequires(t *testing.T) {
	api := &tunnelAPI{}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	catchAll := map[string]any{"service": "http_status:404"}

	require.NoError(t, c.RouteTunnelHostname(t.Context(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://app:80"}))
	require.NoError(t, c.RouteTunnelHostname(t.Context(), "t1", dns.TunnelRoute{Hostname: "api.example.com", Service: "http://api:8080"}))
	require.Len(t, api.ingress, 3)
	assert.Equal(t, catchAll, api.ingress[2])

	require.NoError(t, c.RemoveTunnelHostname(t.Context(), "t1", "app.example.com"))
	require.NoError(t, c.RemoveTunnelHostname(t.Context(), "t1", "api.example.com"))
	assert.Equal(t, []map[string]any{catchAll}, api.ingress)
}

// A tunnel somebody set up in Cloudflare holds more than Nexul writes, and a PUT replaces all of it.
func TestClient_ChangingOneHostname_LeavesTheRestOfTheTunnelAsItWas(t *testing.T) {
	rules := []map[string]any{
		{"hostname": "shop.example.com", "path": "^/api", "service": "http://api:8080"},
		{"hostname": "shop.example.com", "service": "http://shop:80"},
		{"service": "http://fallback:80"},
	}
	settings := map[string]any{"warp-routing": map[string]any{"enabled": true}, "originRequest": map[string]any{"noTLSVerify": true}}
	api := &tunnelAPI{ingress: rules, settings: settings}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()

	require.NoError(t, c.RouteTunnelHostname(t.Context(), "t1", dns.TunnelRoute{Hostname: "blog.example.com", Service: "http://blog:80"}))
	require.Len(t, api.ingress, 4)
	assert.Equal(t, rules[:2], api.ingress[:2])
	assert.Equal(t, rules[2], api.ingress[3], "the tunnel's own catch-all stays last")
	assert.Equal(t, settings, api.settings)

	require.NoError(t, c.RemoveTunnelHostname(t.Context(), "t1", "blog.example.com"))
	assert.Equal(t, rules, api.ingress)
	assert.Equal(t, settings, api.settings)

	require.NoError(t, c.RouteTunnelHostname(t.Context(), "t1", dns.TunnelRoute{Hostname: "shop.example.com", Service: "http://shop-2:80"}))
	assert.Equal(t, rules[0], api.ingress[0], "a path sent elsewhere is a rule of its own")
	assert.Equal(t, "http://shop-2:80", api.ingress[1]["service"])
}

// cloudflared sends a request to the first rule that matches it, so one behind a wildcard is never reached.
func TestClient_RouteTunnelHostname_GoesBeforeTheWildcardThatCoversIt(t *testing.T) {
	wildcard := map[string]any{"hostname": "*.example.com", "service": "http://main:80"}
	for name, left := range map[string][]map[string]any{
		"new":                         {wildcard},
		"left behind the wildcard":    {wildcard, {"hostname": "app.example.com", "service": "http://app:80"}},
		"with a wildcard of its path": {{"hostname": "*.example.com", "path": "^/x", "service": "http://x:80"}, wildcard},
	} {
		t.Run(name, func(t *testing.T) {
			api := &tunnelAPI{ingress: append(left, map[string]any{"service": "http_status:404"})}
			c, srv := newTunnelClient(t, api)
			defer srv.Close()
			require.NoError(t, c.RouteTunnelHostname(t.Context(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://app:80"}))
			assert.Equal(t, "app.example.com", api.ingress[0]["hostname"])
			routes, err := c.ListTunnelHostnames(t.Context(), "t1")
			require.NoError(t, err)
			assert.Equal(t, 1, countHost(routes, "app.example.com"))
		})
	}
}

func countHost(routes []dns.TunnelRoute, hostname string) int {
	n := 0
	for _, r := range routes {
		if r.Hostname == hostname {
			n++
		}
	}
	return n
}

// Two requests each have a client of their own, and a change is a read and a write of all the routes: without turns the one
// that writes last drops the other's hostname, whose record and row say it is up.
func TestClient_TwoHostnamesOfATunnelChangedAtOnce_BothAreKept(t *testing.T) {
	api := &tunnelAPI{}
	srv := httptest.NewServer(api)
	defer srv.Close()
	base, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	routing := &turns.Turns{}
	route := func(hostname string) error {
		return New("test-token", WithBaseURL(base), WithAccountID("acct-1"), WithRouting(routing)).
			RouteTunnelHostname(t.Context(), "t1", dns.TunnelRoute{Hostname: hostname, Service: "http://app:80"})
	}
	second := make(chan error, 1)
	api.meanwhile = func() {
		done := make(chan struct{})
		go func() { defer close(done); second <- route("two.example.com") }()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond): // it waits its turn
		}
	}
	require.NoError(t, route("one.example.com"))
	require.NoError(t, <-second)
	routes, err := New("test-token", WithBaseURL(base), WithAccountID("acct-1")).ListTunnelHostnames(t.Context(), "t1")
	require.NoError(t, err)
	assert.Equal(t, 1, countHost(routes, "one.example.com"))
	assert.Equal(t, 1, countHost(routes, "two.example.com"))
}

// TestClient_RouteTunnelHostname_UpsertsExistingHostname confirms re-routing
// the same hostname updates its rule in place rather than duplicating it.
func TestClient_RouteTunnelHostname_UpsertsExistingHostname(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()

	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://app:80"}))
	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://app:8081"}))

	ingress, err := c.ListTunnelHostnames(context.Background(), "t1")
	require.NoError(t, err)
	require.Len(t, ingress, 1)
	assert.Equal(t, "http://app:8081", ingress[0].Service)
}

// A rule's origin settings are read with it and written back as given, so a trial's revert restores the rule whole.
func TestClient_RouteTunnelHostname_OriginSettingsRoundTrip(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	origin := map[string]any{"noTLSVerify": true, "httpHostHeader": "legacy.example.com"}

	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "https://legacy:443", OriginRequest: origin}))
	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "api.example.com", Service: "http://api:8080"}))

	routes, err := c.ListTunnelHostnames(context.Background(), "t1")
	require.NoError(t, err)
	require.Len(t, routes, 2)
	assert.Equal(t, origin, routes[0].OriginRequest)
	assert.Empty(t, routes[1].OriginRequest, "a route given no settings gets none")
}

// TestClient_RemoveTunnelHostname_KeepsOtherRules is the regression test for
// route removal: removing one hostname's ingress rule must not clobber the
// others routed on the same tunnel.
func TestClient_RemoveTunnelHostname_KeepsOtherRules(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()

	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "app.example.com", Service: "http://app:80"}))
	require.NoError(t, c.RouteTunnelHostname(context.Background(), "t1", dns.TunnelRoute{Hostname: "api.example.com", Service: "http://api:8080"}))
	require.NoError(t, c.RemoveTunnelHostname(context.Background(), "t1", "app.example.com"))

	ingress, err := c.ListTunnelHostnames(context.Background(), "t1")
	require.NoError(t, err)
	require.Len(t, ingress, 1)
	assert.Equal(t, "api.example.com", ingress[0].Hostname)
}

func TestClient_RotateTunnelCredentials(t *testing.T) {
	api := &tunnelAPI{rotate: map[string]any{"id": "t1", "token": "eyJuZXcifQ"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	token, err := c.RotateTunnelCredentials(context.Background(), "t1")
	require.NoError(t, err)
	assert.Equal(t, "eyJuZXcifQ", token)
	// The rotate PATCH plus the force-disconnect DELETE.
	assert.Contains(t, api.reqs[0], "PATCH /client/v4/accounts/acct-1/cfd_tunnel/t1")
	assert.Contains(t, api.reqs[1], "DELETE /client/v4/accounts/acct-1/cfd_tunnel/t1/connections")
}

func TestClient_RotateTunnelCredentials_EmptyTokenIsRetryable(t *testing.T) {
	api := &tunnelAPI{rotate: map[string]any{"id": "t1"}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	_, err := c.RotateTunnelCredentials(context.Background(), "t1")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrRetryable))
}

func TestClient_RotateTunnelCredentials_DisconnectFailureSurfaces(t *testing.T) {
	api := &tunnelAPI{rotate: map[string]any{"id": "t1", "token": "eyJuZXcifQ"}, failConns: true}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	token, err := c.RotateTunnelCredentials(context.Background(), "t1")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrRetryable))
	assert.Equal(t, "eyJuZXcifQ", token, "the new token is still returned")
}

func TestClient_TunnelToken(t *testing.T) {
	api := &tunnelAPI{token: "eyJjdXJyZW50In0"}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	token, err := c.TunnelToken(context.Background(), "t1")
	require.NoError(t, err)
	assert.Equal(t, "eyJjdXJyZW50In0", token)
}

func TestClient_AccountIDResolvesFromAccounts(t *testing.T) {
	api := &tunnelAPI{create: map[string]any{
		"id": "t1", "name": "api-tunnel", "account_tag": "acct-9", "status": "inactive", "token": "tok",
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasSuffix(r.URL.Path, "/accounts") {
			writeJSON(w, map[string]any{"success": true, "result": []map[string]any{{"id": "acct-9", "name": "My Account"}}, "errors": []any{}})
			return
		}
		writeJSON(w, map[string]any{"success": true, "result": api.create, "errors": []any{}})
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	c := New("test-token", WithBaseURL(u)) // no WithAccountID → resolve via GET /accounts
	tunnel, err := c.CreateTunnel(context.Background(), "api-tunnel")
	require.NoError(t, err)
	assert.Equal(t, "acct-9", tunnel.AccountID)
}

// A DNS+Tunnel token usually can't list accounts, but every zone it can read names its account.
func TestClient_AccountID_FallsBackToZoneAccount(t *testing.T) {
	api := &tunnelAPI{create: map[string]any{
		"id": "t1", "name": "api-tunnel", "account_tag": "acct-from-zone", "status": "inactive", "token": "tok",
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasSuffix(r.URL.Path, "/accounts") {
			writeJSON(w, map[string]any{"success": true, "result": []map[string]any{}, "errors": []any{}})
			return
		}
		if hasSuffix(r.URL.Path, "/zones") {
			writeJSON(w, map[string]any{"success": true, "result": []map[string]any{{"id": "z1", "name": "example.com", "account": map[string]any{"id": "acct-from-zone"}}}, "errors": []any{}})
			return
		}
		assert.Contains(t, r.URL.Path, "/accounts/acct-from-zone/cfd_tunnel")
		writeJSON(w, map[string]any{"success": true, "result": api.create, "errors": []any{}})
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	c := New("test-token", WithBaseURL(u))
	tunnel, err := c.CreateTunnel(context.Background(), "api-tunnel")
	require.NoError(t, err)
	assert.Equal(t, "acct-from-zone", tunnel.AccountID)
}

func TestClient_AccountID_NoAccountAndNoZoneIsInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"success": true, "result": []map[string]any{}, "errors": []any{}})
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL + "/client/v4")
	require.NoError(t, err)
	c := New("test-token", WithBaseURL(u))
	_, err = c.CreateTunnel(context.Background(), "api-tunnel")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	assert.Contains(t, err.Error(), "Zone: Read")
}

var _ = json.Marshal

func TestClient_ListTunnelHostnames_DropsCatchAll(t *testing.T) {
	api := &tunnelAPI{get: map[string]any{"id": "t1"}, ingress: []map[string]any{
		{"hostname": "app.example.com", "service": "http://web:80"},
		{"hostname": "api.example.com", "service": "http://api:8080"},
		{"service": "http_status:404"},
	}}
	c, srv := newTunnelClient(t, api)
	defer srv.Close()
	routes, err := c.ListTunnelHostnames(context.Background(), "t1")
	require.NoError(t, err)
	assert.Equal(t, []dns.TunnelRoute{
		{Hostname: "app.example.com", Service: "http://web:80"},
		{Hostname: "api.example.com", Service: "http://api:8080"},
	}, routes)
}

// A hostname is anybody's live site while a rule, the catch-all or a file Cloudflare doesn't show may serve it.
func TestClient_AnswersNothing_OnlyWhereTheTunnelSurelyLeadsNowhere(t *testing.T) {
	notFound := map[string]any{"service": "http_status:404"}
	rule := func(hostname string) map[string]any {
		return map[string]any{"hostname": hostname, "service": "http://web:80"}
	}
	for name, tt := range map[string]struct {
		source string
		rules  []map[string]any
		want   bool
	}{
		"no rule for it, and a plain 404":   {"cloudflare", []map[string]any{rule("other.example.com"), notFound}, true},
		"a rule of its own":                 {"cloudflare", []map[string]any{rule("App.example.com"), notFound}, false},
		"a rule for a path of it":           {"cloudflare", []map[string]any{{"hostname": "app.example.com", "path": "^/x", "service": "http://web:80"}, notFound}, false},
		"a wildcard":                        {"cloudflare", []map[string]any{rule("*.example.com"), notFound}, false},
		"a path of every hostname":          {"cloudflare", []map[string]any{{"path": "^/x", "service": "http://web:80"}, notFound}, false},
		"a catch-all with a site behind it": {"cloudflare", []map[string]any{{"service": "http://web:80"}}, false},
		"set up by a file on its host":      {"local", []map[string]any{notFound}, false},
		"no word of where it is set up":     {"", []map[string]any{notFound}, false},
		"no rules at all":                   {"cloudflare", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			c, srv := newTunnelClient(t, &tunnelAPI{source: tt.source, ingress: tt.rules})
			defer srv.Close()
			got, err := c.AnswersNothing(t.Context(), "t1", "app.example.com")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
