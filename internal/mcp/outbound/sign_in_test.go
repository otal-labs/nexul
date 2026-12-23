package outbound

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/outbound/outboundtest"
	"github.com/otal-labs/nexul/internal/toolservers"
)

const backTo = "https://nexul.example.com/login/mcp-server"

func TestSignIn_GivesAGrantThatWorksRefreshesAndEnds(t *testing.T) {
	srv := outboundtest.New(t)
	p, err := private.SignIn(t.Context(), srv.URL, backTo, toolservers.SignIn{})
	require.NoError(t, err)
	assert.Contains(t, p.URL(), "redirect_uri=https%3A%2F%2Fnexul.example.com%2Flogin%2Fmcp-server")
	grant, offers, err := p.Finish(t.Context(), toolservers.SignInBack{State: srv.Approve(t, p.URL()), Code: "good"})
	require.NoError(t, err)
	require.Len(t, offers, 1)
	assert.WithinDuration(t, time.Now().Add(time.Hour), grant.Expires, time.Minute)

	fresh, err := private.Refresh(t.Context(), grant)
	require.NoError(t, err)
	assert.NotEqual(t, grant.Access, fresh.Access)
	assert.NotEqual(t, grant.Refresh, fresh.Refresh)
	s, err := private.Dial(t.Context(), toolservers.Target{URL: srv.URL, Header: "Authorization", Value: "Bearer " + fresh.Access})
	require.NoError(t, err)
	s.Close()

	_, err = private.Refresh(t.Context(), grant)
	var failed *toolservers.Failure
	require.ErrorAs(t, err, &failed)
	assert.True(t, failed.SignedOut, "a spent refresh token ends the sign-in")
	private.Revoke(t.Context(), fresh)
	assert.Equal(t, []string{fresh.Refresh}, srv.Revoked())
}

// A server that does not say where it takes a client's secret takes it in one place all the same.
func TestSignIn_FindsWhereTheSecretGoesForARenewalAndAnEndToo(t *testing.T) {
	for _, place := range []string{toolservers.SecretInHeader, toolservers.SecretInForm} {
		srv := outboundtest.New(t)
		srv.SecretIn = place
		p, err := private.SignIn(t.Context(), srv.URL, backTo, toolservers.SignIn{ClientID: outboundtest.TypedID, ClientSecret: outboundtest.TypedSecret})
		require.NoError(t, err, place)
		grant, _, err := p.Finish(t.Context(), toolservers.SignInBack{State: srv.Approve(t, p.URL()), Code: "good"})
		require.NoError(t, err, place)
		assert.Empty(t, grant.SecretIn, "the first exchange does not tell")
		fresh, err := private.Refresh(t.Context(), grant)
		require.NoError(t, err, place)
		assert.Equal(t, place, fresh.SecretIn, "the renewal found out")
		private.Revoke(t.Context(), grant)
		assert.Len(t, srv.Revoked(), 1, place)

		fresh.ClientSecret, fresh.SecretIn = "wrong", ""
		_, err = private.Refresh(t.Context(), fresh)
		var failed *toolservers.Failure
		require.ErrorAs(t, err, &failed)
		assert.True(t, failed.SignedOut, "refused in both places")
	}
}

func TestSignIn_ATypedSecretGoesOnlyToTheServerItWasGivenFor(t *testing.T) {
	srv := outboundtest.New(t)
	app := toolservers.SignIn{ClientID: outboundtest.TypedID, ClientSecret: outboundtest.TypedSecret, Issuer: "https://login.example.com"}
	_, err := private.SignIn(t.Context(), srv.URL, backTo, app)
	var failed *toolservers.Failure
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, strings.TrimSuffix(srv.URL, "/mcp"), failed.MovedTo)

	app.Issuer = failed.MovedTo
	p, err := private.SignIn(t.Context(), srv.URL, backTo, app)
	require.NoError(t, err, "a person agreed")
	grant, _, err := p.Finish(t.Context(), toolservers.SignInBack{State: srv.Approve(t, p.URL()), Code: "good"})
	require.NoError(t, err)
	assert.Equal(t, app.Issuer, grant.Issuer)
}

func TestSignIn_AnAccountWithNoToolsLeavesNoSignInBehind(t *testing.T) {
	srv := outboundtest.New(t)
	srv.NoTools = true
	p, err := private.SignIn(t.Context(), srv.URL, backTo, toolservers.SignIn{})
	require.NoError(t, err)
	_, _, err = p.Finish(t.Context(), toolservers.SignInBack{State: srv.Approve(t, p.URL()), Code: "good"})
	require.ErrorContains(t, err, "lists no tools for this account")
	assert.Len(t, srv.Revoked(), 1)
}

func TestSignIn_WhatGoesWrongEndsItWithAReason(t *testing.T) {
	srv := outboundtest.New(t)
	for name, back := range map[string]func(state string) toolservers.SignInBack{
		"another state": func(string) toolservers.SignInBack { return toolservers.SignInBack{State: "other", Code: "good"} },
		"a wrong code":  func(state string) toolservers.SignInBack { return toolservers.SignInBack{State: state, Code: "bad"} },
		"another issuer": func(state string) toolservers.SignInBack {
			return toolservers.SignInBack{State: state, Code: "good", Iss: "https://evil.example.com"}
		},
	} {
		p, err := private.SignIn(t.Context(), srv.URL, backTo, toolservers.SignIn{})
		require.NoError(t, err, name)
		_, _, err = p.Finish(t.Context(), back(srv.Approve(t, p.URL())))
		var failed *toolservers.Failure
		require.ErrorAs(t, err, &failed, name)
		assert.NotContains(t, failed.Why, "127.0.0.1", name)
	}
	p, err := private.SignIn(t.Context(), srv.URL, backTo, toolservers.SignIn{})
	require.NoError(t, err)
	p.Cancel()
	_, _, err = p.Finish(t.Context(), toolservers.SignInBack{State: "x", Code: "good"})
	require.Error(t, err)
}

func TestSignIn_AServerWithoutOneSaysSo(t *testing.T) {
	_, err := private.SignIn(t.Context(), served(t, mcpServer(t, true, nil)), backTo, toolservers.SignIn{})
	require.ErrorContains(t, err, "asks for no sign-in")

	bare := served(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusUnauthorized) }))
	_, err = private.SignIn(t.Context(), bare, backTo, toolservers.SignIn{})
	require.ErrorContains(t, err, "offers no sign-in Nexul can use")

	hang := served(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-t.Context().Done() }))
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err = private.SignIn(ctx, hang, backTo, toolservers.SignIn{})
	require.ErrorContains(t, err, "in time")
}
