package github

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
)

func testApp(t *testing.T, h http.HandlerFunc) *App {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	return NewApp("Iv1.acme", key, nil, WithBaseURL(u))
}

// TestApp_InstallationToken_NeverCarriesAdministration: background work reads with this token all day, and once an owner
// accepts Administration for new repositories it would be able to delete theirs too.
func TestApp_InstallationToken_NeverCarriesAdministration(t *testing.T) {
	var asked []string
	granted := `{"administration":"write","contents":"read","issues":"write","metadata":"read"}`
	app := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		var in struct{ Permissions json.RawMessage }
		if len(body) > 0 {
			assert.NoError(t, json.Unmarshal(body, &in))
		}
		asked = append(asked, string(in.Permissions))
		if len(in.Permissions) > 0 {
			granted = string(in.Permissions)
		}
		_, _ = fmt.Fprintf(w, `{"token":"ghs_%d","expires_at":"2099-01-01T00:00:00Z","permissions":%s}`, len(asked), granted) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	})
	tok, err := app.InstallationToken(t.Context(), 42)
	require.NoError(t, err)
	assert.Equal(t, "ghs_2", tok, "the wider one is thrown away")
	require.Len(t, asked, 2)
	assert.JSONEq(t, `{"contents":"read","issues":"write","metadata":"read"}`, asked[1])

	// An App nobody gave it to mints once, as it always did.
	asked, granted = nil, `{"contents":"read"}`
	_, err = app.InstallationToken(t.Context(), 43)
	require.NoError(t, err)
	assert.Equal(t, []string{""}, asked)
}

func TestClient_CreateFromTemplate_AsksForExactlyTheRepositoryAndSaysWhyNot(t *testing.T) {
	status, asked := http.StatusCreated, ""
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		asked = r.Method + " " + r.URL.Path + " " + string(body)
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, `{"message":"Name already exists on this account","full_name":"acme/orders"}`) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	in := gitprovider.FromTemplate{TemplateOwner: "acme", TemplateName: "starter", Owner: "acme", Name: "orders", Private: true}
	_, err := c.CreateFromTemplate(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, `POST /repos/acme/starter/generate {"name":"orders","owner":"acme","private":true}`+"\n", asked)

	for code, want := range map[int]error{http.StatusUnprocessableEntity: apperrors.ErrConflict, http.StatusForbidden: apperrors.ErrUnauthorized, http.StatusBadGateway: apperrors.ErrRetryable} {
		status = code
		_, err = c.CreateFromTemplate(t.Context(), in)
		require.ErrorIs(t, err, want, "%d", code)
	}
	asked = ""
	in.Name = "../../orgs/acme"
	_, err = c.CreateFromTemplate(t.Context(), in)
	require.ErrorIs(t, err, apperrors.ErrInvalid)
	assert.Empty(t, asked, "a name that would change the address asks nothing")
}

func TestApp_AsksToCreate_NamesThePageWhereItsOwnerAddsThePermission(t *testing.T) {
	for _, tt := range []struct {
		answer string
		asks   bool
		page   string
	}{
		{`{"slug":"nexul-acme","html_url":"https://github.com/apps/nexul-acme","owner":{"login":"acme","type":"Organization"},"permissions":{"contents":"read"}}`,
			false, "https://github.com/organizations/acme/settings/apps/nexul-acme/permissions"},
		{`{"slug":"nexul-alice","html_url":"https://github.com/apps/nexul-alice","owner":{"login":"alice","type":"User"},"permissions":{"administration":"write"}}`,
			true, "https://github.com/settings/apps/nexul-alice/permissions"},
		{`{"permissions":{"administration":"read"}}`, false, ""},
	} {
		app := testApp(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, tt.answer) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		})
		asks, page, err := app.AsksToCreate(t.Context())
		require.NoError(t, err)
		assert.Equal(t, tt.asks, asks)
		assert.Equal(t, tt.page, page)
	}
}

func TestClient_RepoOrigin_SaysWhatARepositoryWasMadeFrom(t *testing.T) {
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"full_name":"acme/orders","created_at":"2026-12-22T10:00:00Z","template_repository":{"full_name":"acme/starter"}}`) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	o, err := c.RepoOrigin(t.Context(), "acme", "orders")
	require.NoError(t, err)
	assert.Equal(t, "acme/starter", o.From)
	assert.Equal(t, time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC), o.CreatedAt)
}
