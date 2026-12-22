package github

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// TestClient_WhateverGitHubRefuses_IsAnsweredWithItsReasonAndSignsNobodyOut: a 401 of ours signs the person out of Nexul, so
// GitHub's own never becomes one, and what GitHub said reaches whoever asked.
func TestClient_WhateverGitHubRefuses_IsAnsweredWithItsReasonAndSignsNobodyOut(t *testing.T) {
	status := 0
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"Validation Failed"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	for status = 400; status < 600; status++ {
		_, err := client.GetRepo(t.Context(), "acme", "app")
		require.Error(t, err)
		answered, _, message := httpx.Answer(err)
		require.NotContains(t, []int{http.StatusUnauthorized, http.StatusInternalServerError}, answered, "%d: %q", status, err)
		require.Contains(t, message, "Validation Failed", "%d", status)
	}
}
