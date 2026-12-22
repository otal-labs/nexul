package livekit

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// TestClient_WhateverLiveKitRefuses_SignsNobodyOut: a 401 of ours signs the person out of Nexul, so LiveKit's own never
// becomes one, and no answer it gives reads as Nexul's own failure.
func TestClient_WhateverLiveKitRefuses_SignsNobodyOut(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	client := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
	for status = 400; status < 600; status++ {
		_, err := client.ListRooms(t.Context())
		require.Error(t, err)
		answered, _, _ := httpx.Answer(err)
		require.NotContains(t, []int{http.StatusUnauthorized, http.StatusInternalServerError}, answered, "%d: %q", status, err)
	}
}
