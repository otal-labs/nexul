package turnstile

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stub answers siteverify like Cloudflare: the secret "good" knows only the token "solved".
func stub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		switch {
		case r.PostForm.Get("secret") == "down":
			w.WriteHeader(http.StatusBadGateway)
		case r.PostForm.Get("secret") != "good":
			_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-secret"]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		case r.PostForm.Get("response") == "solved":
			_, _ = w.Write([]byte(`{"success":true,"error-codes":[]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		default:
			_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
	}))
	t.Cleanup(srv.Close)
	old := verifyURL
	verifyURL = srv.URL
	t.Cleanup(func() { verifyURL = old })
}

func TestVerify(t *testing.T) {
	stub(t)
	require.NoError(t, Verify(t.Context(), "good", "solved"))
	require.ErrorIs(t, Verify(t.Context(), "good", "forged"), ErrRefused)
	require.ErrorIs(t, Verify(t.Context(), "good", ""), ErrRefused, "no token is refused without asking")
	require.ErrorIs(t, Verify(t.Context(), "wrong", "solved"), ErrBadSecret)
	err := Verify(t.Context(), "down", "solved")
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrRefused, "Cloudflare being down is not the visitor's fault")
}

func TestCheckSecret(t *testing.T) {
	stub(t)
	require.NoError(t, CheckSecret(t.Context(), "good"))
	require.ErrorIs(t, CheckSecret(t.Context(), "wrong"), ErrBadSecret)
}
