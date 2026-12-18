package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// stubAPI answers each Cloudflare path with a status; unlisted paths succeed with a realistic body.
func stubAPI(t *testing.T, deny map[string]int, tokenStatus string) *string {
	t.Helper()
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		for prefix, code := range deny {
			if strings.HasPrefix(r.URL.Path, "/"+prefix) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
				return
			}
		}
		switch {
		case r.Method == http.MethodPost:
			// Allowed but malformed: Cloudflare validates only after authorising.
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1004,"message":"DNS Validation Error"}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case strings.HasSuffix(r.URL.Path, "/user/tokens/verify"):
			_, _ = w.Write([]byte(`{"success":true,"result":{"status":"` + tokenStatus + `"}}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case strings.HasSuffix(r.URL.Path, "/zones"):
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"example.com","account":{"id":"acct-1"}}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		default:
			_, _ = w.Write([]byte(`{"success":true,"result":[]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
	}))
	t.Cleanup(srv.Close)
	prev := apiBaseURL
	apiBaseURL = srv.URL
	t.Cleanup(func() { apiBaseURL = prev })
	return &seenAuth
}

func TestTokenVerifier_FullPermissionsPass(t *testing.T) {
	auth := stubAPI(t, nil, "active")
	err := NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "tok-1"})
	require.NoError(t, err)
	assert.Equal(t, "Bearer tok-1", *auth)
}

func TestTokenVerifier_RejectedTokenIsInvalid(t *testing.T) {
	stubAPI(t, map[string]int{"user/tokens/verify": http.StatusUnauthorized}, "active")
	err := NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "bad"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	assert.Contains(t, err.Error(), "rejected the token")
}

func TestTokenVerifier_InactiveTokenIsInvalid(t *testing.T) {
	stubAPI(t, nil, "disabled")
	err := NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "tok-2"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	assert.Contains(t, err.Error(), "disabled")
}

func TestTokenVerifier_NamesTheMissingPermission(t *testing.T) {
	tests := []struct {
		name   string
		deny   string
		expect string
	}{
		{"zone read", "zones", "Zone → Zone: Read"},
		{"dns edit", "zones/z1/dns_records", "Zone → DNS: Edit"},
		{"tunnel edit", "accounts/acct-1/cfd_tunnel", "Account → Cloudflare Tunnel: Edit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubAPI(t, map[string]int{tt.deny: http.StatusForbidden}, "active")
			err := NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "tok"})
			require.Error(t, err)
			assert.True(t, errors.Is(err, apperrs.ErrInvalid))
			assert.Contains(t, err.Error(), tt.expect)
		})
	}
}

func TestTokenVerifier_VerifyCheck_IsolatesOnePermission(t *testing.T) {
	stubAPI(t, map[string]int{"accounts/acct-1/cfd_tunnel": http.StatusForbidden}, "active")
	v := NewTokenVerifier(nil)
	fields := map[string]string{"api_token": "tok"}
	_, err := v.VerifyCheck(context.Background(), fields, "token")
	require.NoError(t, err)
	_, err = v.VerifyCheck(context.Background(), fields, "zone_read")
	require.NoError(t, err)
	detail, err := v.VerifyCheck(context.Background(), fields, "dns_edit")
	require.NoError(t, err)
	assert.Equal(t, "Can edit DNS on example.com", detail)
	_, err = v.VerifyCheck(context.Background(), fields, "tunnel_edit")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cloudflare Tunnel: Edit")
}

// A read-only tunnel token passes GETs; only the write probe tells Edit from Read.
func TestTokenVerifier_ProbesWithAWriteNotARead(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/access/") {
			methods = append(methods, r.Method+" "+r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":12135,"message":"access.api.error.not_found"}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		if strings.Contains(r.URL.Path, "cfd_tunnel") || strings.Contains(r.URL.Path, "dns_records") {
			methods = append(methods, r.Method+" "+r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1004,"message":"validation"}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		if strings.HasSuffix(r.URL.Path, "/zones") {
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"example.com","account":{"id":"acct-1"}}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"result":{"status":"active"}}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(srv.Close)
	prev := apiBaseURL
	apiBaseURL = srv.URL
	t.Cleanup(func() { apiBaseURL = prev })

	require.NoError(t, NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "tok"}))
	assert.Equal(t, []string{"POST /zones/z1/dns_records", "POST /accounts/acct-1/cfd_tunnel"}, methods,
		"the advisory Access checks never gate saving")

	methods = nil
	fields := map[string]string{"api_token": "tok"}
	_, err := NewTokenVerifier(nil).VerifyCheck(context.Background(), fields, "access_apps_edit")
	require.NoError(t, err)
	_, err = NewTokenVerifier(nil).VerifyCheck(context.Background(), fields, "access_tokens_edit")
	require.NoError(t, err)
	assert.Equal(t, []string{"POST /accounts/acct-1/access/apps", "DELETE /accounts/acct-1/access/service_tokens/" + nilUUID}, methods,
		"apps take an empty create, since deleting a missing app answers 404 even without the permission; tokens a delete of one that cannot exist")
}

func TestTokenVerifier_ProviderOutageIsNotInvalid(t *testing.T) {
	stubAPI(t, map[string]int{"zones/z1/dns_records": http.StatusBadGateway}, "active")
	err := NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "tok"})
	require.Error(t, err)
	assert.False(t, errors.Is(err, apperrs.ErrInvalid))
}

func TestTokenVerifier_Verify_IgnoresAccessPermissions(t *testing.T) {
	stubAPI(t, map[string]int{"accounts/acct-1/access": http.StatusForbidden}, "active")
	require.NoError(t, NewTokenVerifier(nil).Verify(context.Background(), map[string]string{"api_token": "tok"}))
}

func TestTokenVerifier_AccessChecks(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		expect string
	}{
		{"zero trust disabled", http.StatusNotFound, `{"success":false,"errors":[{"code":9999,"message":"Unable to find your Access organization"}]}`, "Zero Trust is not enabled"},
		{"forbidden", http.StatusForbidden, `{"success":false,"errors":[{"code":1010,"error":"auth.forbidden"}]}`, "the token is missing Account → Access"},
		{"denied on 200", http.StatusOK, `{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`, "the token is missing Account → Access"},
		{"outage", http.StatusBadGateway, `<html>bad gateway</html>`, "status 502"},
		{"allowed", http.StatusNotFound, `{"success":false,"errors":[{"code":12135,"message":"access.api.error.not_found"}]}`, ""},
		{"allowed, empty create rejected", http.StatusBadRequest, `{"success":false,"errors":[{"code":12130,"message":"access.api.error.invalid_request: app type is missing or invalid"}]}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/access/") {
					w.WriteHeader(tt.status)
					_, _ = w.Write([]byte(tt.body)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
					return
				}
				_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"example.com","account":{"id":"acct-1"}}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			}))
			t.Cleanup(srv.Close)
			prev := apiBaseURL
			apiBaseURL = srv.URL
			t.Cleanup(func() { apiBaseURL = prev })

			fields := map[string]string{"api_token": "tok"}
			for _, key := range []string{"access_apps_edit", "access_tokens_edit"} {
				_, err := NewTokenVerifier(nil).VerifyCheck(t.Context(), fields, key)
				if tt.expect == "" {
					require.NoError(t, err)
					continue
				}
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.expect)
			}
		})
	}
}

func TestTokenVerifier_UnreachableCloudflare(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	prev := apiBaseURL
	apiBaseURL = srv.URL
	t.Cleanup(func() { apiBaseURL = prev })
	_, err := NewTokenVerifier(nil).VerifyCheck(t.Context(), map[string]string{"api_token": "tok"}, "token")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reach cloudflare")
}

// stubTwoZones lists a.com and b.com and answers each zone's DNS write probe with its status, 400 meaning allowed.
func stubTwoZones(t *testing.T, dnsStatus map[string]int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/zones"):
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"za","name":"a.com","account":{"id":"acct-1"}},{"id":"zb","name":"b.com","account":{"id":"acct-1"}}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case strings.HasSuffix(r.URL.Path, "/dns_records"):
			zone := strings.Split(r.URL.Path, "/")[2]
			w.WriteHeader(dnsStatus[zone])
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"probe"}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1004,"message":"validation"}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		default:
			_, _ = w.Write([]byte(`{"success":true,"result":{"status":"active"}}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
	}))
	t.Cleanup(srv.Close)
	prev := apiBaseURL
	apiBaseURL = srv.URL
	t.Cleanup(func() { apiBaseURL = prev })
}

func TestTokenVerifier_DNSEdit_NamesEveryZone(t *testing.T) {
	tests := []struct {
		name        string
		dnsStatus   map[string]int
		wantDetail  string
		wantErr     string
		wantInvalid bool
	}{
		{"every zone editable", map[string]int{"za": 400, "zb": 400}, "Can edit DNS on a.com, b.com", "", false},
		{"one zone read-only", map[string]int{"za": 400, "zb": 403}, "Can edit DNS on a.com; read-only on b.com", "", false},
		{"no zone editable", map[string]int{"za": 403, "zb": 401}, "", "Zone → DNS: Edit on a.com, b.com", true},
		{"outage on one zone", map[string]int{"za": 400, "zb": 502}, "", "status 502", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubTwoZones(t, tt.dnsStatus)
			fields := map[string]string{"api_token": "tok"}
			detail, err := NewTokenVerifier(nil).VerifyCheck(t.Context(), fields, "dns_edit")
			saveErr := NewTokenVerifier(nil).Verify(t.Context(), fields)
			if tt.wantErr == "" {
				require.NoError(t, err)
				require.NoError(t, saveErr, "saving needs one editable zone, not all of them")
				assert.Equal(t, tt.wantDetail, detail)
				return
			}
			require.Error(t, err)
			require.Error(t, saveErr)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Equal(t, tt.wantInvalid, errors.Is(err, apperrs.ErrInvalid))
		})
	}
}

// analyticsAPI answers the zones list and the GraphQL probe: zones named in denied get an authz error, the rest an
// empty answer.
func analyticsAPI(t *testing.T, zones string, denied map[string]bool, graphqlStatus int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/user/tokens/verify"):
			_, _ = w.Write([]byte(`{"success":true,"result":{"status":"active"}}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case strings.HasSuffix(r.URL.Path, "/zones"):
			_, _ = w.Write([]byte(`{"success":true,"result":` + zones + `}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case strings.HasSuffix(r.URL.Path, "/graphql"):
			if graphqlStatus != 0 {
				w.WriteHeader(graphqlStatus)
				return
			}
			var body struct {
				Variables map[string]string `json:"variables"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck // a bad request fails the test's checks on what the fake received
			if denied[body.Variables["zone"]] {
				_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"zone does not have access to the path","extensions":{"code":"authz"}}]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
				return
			}
			_, _ = w.Write([]byte(`{"data":{"viewer":{"zones":[{"httpRequestsAdaptiveGroups":[]}]}},"errors":null}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
	}))
	t.Cleanup(srv.Close)
	prev := apiBaseURL
	apiBaseURL = srv.URL
	t.Cleanup(func() { apiBaseURL = prev })
}

const twoZones = `[{"id":"z1","name":"example.com","account":{"id":"a"}},{"id":"z2","name":"example.org","account":{"id":"a"}}]`

func TestTokenVerifier_AnalyticsRead(t *testing.T) {
	fields := map[string]string{"api_token": "tok"}
	tests := []struct {
		name    string
		denied  map[string]bool
		status  int
		want    string
		wantErr string
		invalid bool
	}{
		{name: "readable everywhere", want: "Can read analytics on example.com, example.org"},
		{name: "readable on one zone", denied: map[string]bool{"z2": true}, want: "Can read analytics on example.com; not on example.org"},
		{name: "readable nowhere", denied: map[string]bool{"z1": true, "z2": true}, wantErr: "Zone → Analytics: Read on example.com, example.org", invalid: true},
		{name: "refused outright", status: http.StatusForbidden, wantErr: "Zone → Analytics: Read", invalid: true},
		{name: "a server error is not a missing permission", status: http.StatusBadGateway, wantErr: "status 502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			analyticsAPI(t, twoZones, tt.denied, tt.status)
			detail, err := NewTokenVerifier(nil).VerifyCheck(context.Background(), fields, "analytics_read")
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tt.wantErr)
				assert.Equal(t, tt.invalid, errors.Is(err, apperrs.ErrInvalid))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, detail)
		})
	}
}
