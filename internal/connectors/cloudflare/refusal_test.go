package cloudflare

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// TestOAuthClient_WhateverTheProviderRefuses_SignsNobodyOut: a 401 of ours signs the person out of Nexul, so the provider's
// own never becomes one while they connect it.
func TestOAuthClient_WhateverTheProviderRefuses_SignsNobodyOut(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()
	oauthTokenURL = srv.URL
	c := New("cloudflare", newMemAppConfigStore(testConfig()), fixedInstanceURL{url: "http://localhost:5173"}, nil)
	for status = 400; status < 600; status++ {
		_, err := c.Exchange(t.Context(), "code")
		require.Error(t, err)
		answered, _, _ := httpx.Answer(err)
		require.NotContains(t, []int{http.StatusUnauthorized, http.StatusInternalServerError}, answered, "%d: %q", status, err)
	}
}
