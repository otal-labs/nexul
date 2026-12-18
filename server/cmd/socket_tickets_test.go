package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A client trades its credential for a ticket over the API and opens the live socket with the ticket alone, so the
// credential is in no socket's address; the ticket opens one socket, and old clients' ?token= still opens one.
func TestSocketTickets_OpenTheLiveSocketOnceWithoutTheCredentialInItsAddress(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, pat := signedInOwner(t, store, svc)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ws := "ws" + strings.TrimPrefix(srv.URL, "http")

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/auth/socket-tickets", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+pat)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	require.Equal(t, http.StatusOK, res.StatusCode)
	var out struct{ Ticket string }
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	require.NotEmpty(t, out.Ticket)
	assert.NotContains(t, out.Ticket, pat)

	dial := func(query string) (*http.Response, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		conn, res, err := websocket.Dial(ctx, ws+"/ws/events?"+query, nil)
		if conn != nil {
			t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		}
		return res, err
	}
	_, err = dial("ticket=" + out.Ticket)
	require.NoError(t, err, "the ticket opens the socket")

	res2, err := dial("ticket=" + out.Ticket)
	require.Error(t, err, "a spent ticket opens nothing")
	assert.Equal(t, http.StatusUnauthorized, res2.StatusCode)

	_, err = dial("token=" + pat)
	require.NoError(t, err, "an older client's credential in the query still opens one, for the release window")

	anon, err := http.Post(srv.URL+"/api/auth/socket-tickets", "application/json", nil)
	require.NoError(t, err)
	_ = anon.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusUnauthorized, anon.StatusCode, "no ticket without a credential")
}
