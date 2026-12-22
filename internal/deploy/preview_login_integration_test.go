package deploy_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

const previewHost = "x.example.com"

// readersGate lets only the people named read stacks, and everyone else past nothing.
type readersGate struct {
	allowGate
	readers map[string]bool
}

func (g readersGate) RequireStack(ctx context.Context, _, _ string, _ permissions.Action) error {
	actor, _ := identity.ActorFromCtx(ctx)
	if identity.Internal(ctx) || g.readers[actor.ID] {
		return nil
	}
	return fmt.Errorf("%w: stack", apperrs.ErrNotFound)
}

// loginRig is a sleepRig whose copy asks for a sign-in, with alice, who may read it, and bob, who may not.
type loginRig struct {
	*sleepRig
	db     *sql.DB
	gate   readersGate
	public http.Handler
	// asked is the cookie of the browser that asked for the preview.
	asked *http.Cookie
}

func newLoginRig(t *testing.T) *loginRig {
	t.Helper()
	db := migrated.DB(t)
	r := &loginRig{db: db, sleepRig: newSleepRigOn(t, storage.New(db, []byte("0123456789abcdef0123456789abcdef"))), gate: readersGate{readers: map[string]bool{"alice": true}}}
	for _, id := range []string{"alice", "bob"} {
		_, err := db.ExecContext(t.Context(), "INSERT INTO users (id, login, created_at, updated_at) VALUES (?, ?, 1, 1)", id, id)
		require.NoError(t, err)
		require.NoError(t, r.store.Sessions.CreateSession(t.Context(), &auth.Session{
			ID: "ses-" + id, UserID: id, TokenHash: "h-" + id, Client: auth.ClientBrowser, CreatedAt: r.now, LastActiveAt: r.now, ExpiresAt: r.now.Add(30 * 24 * time.Hour),
		}))
	}
	r.svc.SetGate(r.gate)
	r.useSessions(r.store.PreviewSessions)
	_, err := r.store.Stacks.SetRequireLogin(t.Context(), []string{"copy-1"}, true)
	require.NoError(t, err)
	r.public = deploy.NewPreviewLoginHandler(r.svc, publicweb.NewGate(), testutil.DiscardLogger()).Routes()
	return r
}

func (r *loginRig) useSessions(repo deploy.PreviewSessionRepo) {
	r.svc.SetPreviewLogin(repo, []byte("test key"), func(ctx context.Context) string {
		actor, _ := identity.ActorFromCtx(ctx)
		return "ses-" + actor.ID
	})
}

// pass is what Nexul answers person who opens the preview at host.
func (r *loginRig) pass(t *testing.T, person, host, to string) (string, error) {
	t.Helper()
	own, ok := identity.OwnDeviceFrom(identity.WithActor(t.Context(), identity.Actor{ID: person, Session: true}))
	require.True(t, ok)
	if r.asked == nil {
		r.asked = r.ask("c-copy", previewHost, "").Result().Cookies()[0]
	}
	return r.svc.PreviewPass(own, "c-copy", host, to, crypto.Digest(r.asked.Value))
}

func (r *loginRig) get(path, accept string, header http.Header) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody)
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Accept", accept)
	r.public.ServeHTTP(w, req)
	return w
}

// enter follows link as the gateway routes it and answers the preview's cookie, nil when it was refused.
func (r *loginRig) enter(t *testing.T, link string) (*httptest.ResponseRecorder, *http.Cookie) {
	t.Helper()
	u, err := url.Parse(link)
	require.NoError(t, err)
	require.Equal(t, deploy.PreviewEnterPath, u.Path)
	w := r.get(deploy.PreviewEnterRoute+"c-copy/"+u.Host+"?"+u.RawQuery, "text/html", http.Header{"Cookie": {r.asked.Name + "=" + r.asked.Value}})
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-nexul-preview" {
			return w, c
		}
	}
	return w, nil
}

// ask is the gateway asking whether a request with these cookies may go through to host.
func (r *loginRig) ask(container, host, cookies string) *httptest.ResponseRecorder {
	h := http.Header{}
	if cookies != "" {
		h.Set("Cookie", cookies)
	}
	return r.get(deploy.PreviewLoginPath+container+"/"+host, "text/html", h)
}

func (r *loginRig) signIn(t *testing.T) string {
	t.Helper()
	link, err := r.pass(t, "alice", previewHost, "/")
	require.NoError(t, err)
	_, cookie := r.enter(t, link)
	require.NotNil(t, cookie)
	return cookie.Name + "=" + cookie.Value
}

func TestPreviewLogin_ASignedInReaderComesBackToThePageAskedForAndTheAppSeesNoCookieOfIt(t *testing.T) {
	r := newLoginRig(t)
	out := r.ask("c-copy", previewHost, "theme=dark")
	assert.Equal(t, http.StatusUnauthorized, out.Code)
	assert.Contains(t, out.Body.String(), `href="https://nexul.example.com/login/preview/c-copy?host=x.example.com&amp;asked=`+crypto.Digest(out.Result().Cookies()[0].Value)+`"`)
	assert.Empty(t, out.Header().Values("Cookie"))

	link, err := r.pass(t, "alice", previewHost, "/cart?step=2")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(link, "https://x.example.com/.nexul/enter?"))
	w, cookie := r.enter(t, link)
	require.NotNil(t, cookie)
	assert.Equal(t, []any{http.StatusSeeOther, "/cart?step=2"}, []any{w.Code, w.Header().Get("Location")})
	assert.Equal(t, []any{"__Host-nexul-preview", "/", "", true, true}, []any{cookie.Name, cookie.Path, cookie.Domain, cookie.Secure, cookie.HttpOnly})

	in := r.ask("c-copy", previewHost, "theme=dark; "+cookie.Name+"="+cookie.Value+"; app_session=1")
	assert.Equal(t, http.StatusOK, in.Code)
	assert.Equal(t, "theme=dark; app_session=1", in.Header().Get("Cookie"), "what the gateway sends the app in place of the browser's")

	_, again := r.enter(t, link)
	assert.Nil(t, again, "a pass opens the preview once")
}

// TestPreviewLogin_APassedOnLinkLetsNobodyIn: neither the way to Nexul nor the way back works in another browser.
func TestPreviewLogin_APassedOnLinkLetsNobodyIn(t *testing.T) {
	r := newLoginRig(t)
	link, err := r.pass(t, "alice", previewHost, "/")
	require.NoError(t, err)
	hers := r.asked
	r.asked = r.ask("c-copy", previewHost, "").Result().Cookies()[0]
	require.NotEqual(t, hers.Value, r.asked.Value)
	_, cookie := r.enter(t, link)
	assert.Nil(t, cookie)

	// Whoever posts for a pass says who asked; no cookie at all is not a browser that did.
	nobody := &http.Cookie{Name: hers.Name}
	r.asked = nobody
	link, err = r.pass(t, "alice", previewHost, "/")
	require.NoError(t, err)
	_, cookie = r.enter(t, link)
	assert.Nil(t, cookie, "a pass for no browser")

	r.asked = hers
	again := r.ask("c-copy", previewHost, hers.Name+"="+hers.Value)
	assert.Empty(t, again.Result().Cookies(), "a second tab keeps the browser's nonce")
	assert.Contains(t, again.Body.String(), crypto.Digest(hers.Value))
	assert.Equal(t, "a=b", r.ask("c-copy", previewHost, r.signIn(t)+"; a=b; "+hers.Name+"="+hers.Value).Header().Get("Cookie"), "the app sees neither cookie")
}

func TestPreviewLogin_WhoAndWhatIsRefused(t *testing.T) {
	r := newLoginRig(t)
	_, err := r.pass(t, "bob", previewHost, "/")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "one who may not read the stack")
	_, err = r.pass(t, "alice", "evil.example.org", "/")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a hostname that is not the preview's")
	_, ok := identity.OwnDeviceFrom(identity.WithActor(t.Context(), identity.Actor{ID: "alice"}))
	assert.False(t, ok, "a token is no person on their own device")

	for _, to := range []string{"https://evil.example.org/", "//evil.example.org", `/\evil.example.org`, "/\r\nSet-Cookie: a=b", "javascript:alert(1)", ""} {
		link, err := r.pass(t, "alice", previewHost, to)
		require.NoError(t, err)
		w, _ := r.enter(t, link)
		assert.Equal(t, "/", w.Header().Get("Location"), to)
	}

	late, err := r.pass(t, "alice", previewHost, "/")
	require.NoError(t, err)
	r.now = r.now.Add(2 * time.Minute)
	_, cookie := r.enter(t, late)
	assert.Nil(t, cookie, "a pass that waited")
	link, err := r.pass(t, "alice", previewHost, "/")
	require.NoError(t, err)
	_, cookie = r.enter(t, strings.Replace(link, previewHost, "api.example.com", 1))
	assert.Nil(t, cookie, "a pass on another hostname")

	mine := r.signIn(t)
	require.Equal(t, http.StatusOK, r.ask("c-copy", previewHost, mine).Code)
	assert.Equal(t, http.StatusUnauthorized, r.ask("c-copy", "y.example.com", mine).Code, "the cookie on another hostname")
	assert.Equal(t, http.StatusUnauthorized, r.ask("c-base", previewHost, mine).Code, "the hostname once it leads to another stack")
	assert.Equal(t, http.StatusUnauthorized, r.ask("c-copy", previewHost, "__Host-nexul-preview=made-up").Code)
}

// TestPreviewLogin_EndsWithWhatItCameFrom: each is noticed on the very next request.
func TestPreviewLogin_EndsWithWhatItCameFrom(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *loginRig){
		"signing out of Nexul": func(t *testing.T, r *loginRig) {
			require.NoError(t, r.store.Sessions.DeleteSession(t.Context(), "ses-alice", "alice"))
		},
		"a disabled account": func(t *testing.T, r *loginRig) {
			_, err := r.db.ExecContext(t.Context(), "UPDATE users SET account_status = 'disabled' WHERE id = 'alice'")
			require.NoError(t, err)
		},
		"losing the right to read the stack": func(_ *testing.T, r *loginRig) { delete(r.gate.readers, "alice") },
		"twelve hours":                       func(_ *testing.T, r *loginRig) { r.now = r.now.Add(12*time.Hour + time.Minute) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t)
			cookie := r.signIn(t)
			require.Equal(t, http.StatusOK, r.ask("c-copy", previewHost, cookie).Code)
			end(t, r)
			assert.Equal(t, http.StatusUnauthorized, r.ask("c-copy", previewHost, cookie).Code)
		})
	}
}

func TestPreviewLogin_NobodyOpensACopyByEditingIt(t *testing.T) {
	r := newRuleRig(t)
	require.NoError(t, r.save(t.Context(), t, loginRule("feature/*", true)))
	copied, err := r.store.Stacks.GetByID(t.Context(), "copy-1")
	require.NoError(t, err)
	copied.RequireLogin = false
	_, err = r.svc.UpdateStack(identity.WithActor(t.Context(), identity.Actor{ID: "alice", Session: true}), *copied)
	require.NoError(t, err)
	assert.True(t, r.closed(t, "copy-1"), "only the rule opens it")
	require.ErrorIs(t, loginRule("main", true).Validate(), apperrs.ErrInvalid)
}

// TestPreviewLogin_AnUptimeCheckSeesTheAppAndNobodyElseDoesByItsName: the name alone is anyone's to send.
func TestPreviewLogin_AnUptimeCheckSeesTheAppAndNobodyElseDoesByItsName(t *testing.T) {
	r := newLoginRig(t)
	var sent http.Header
	r.svc.SetChecks(r.store.StackChecks, func(ctx context.Context, _ string) deploy.ProbeResult {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)
		deploy.SignProbe(req)
		sent = req.Header
		return deploy.ProbeResult{Status: deploy.CheckUp, Code: 200}
	}, func(context.Context) (string, error) { return "https://nexul.example.com", nil })
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: "alice", Session: true})
	_, err := r.svc.CreateCheck(ctx, "copy-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr(previewHost), Enabled: on()})
	require.NoError(t, err)
	r.now = r.now.Add(time.Hour)
	_, err = r.svc.RunDueChecks(t.Context())
	require.NoError(t, err)
	require.NotEmpty(t, sent.Get(deploy.ProbeHeader))

	path := deploy.PreviewLoginPath + "c-copy/"
	assert.Equal(t, http.StatusOK, r.get(path+previewHost, "*/*", sent).Code)
	assert.Equal(t, http.StatusUnauthorized, r.get(path+"y.example.com", "*/*", sent).Code, "its proof is for its own hostname")
	assert.Equal(t, http.StatusUnauthorized, r.get(path+previewHost, "*/*", http.Header{"User-Agent": {deploy.CheckAgent}}).Code)
	r.now = r.now.Add(5 * time.Minute)
	assert.Equal(t, http.StatusUnauthorized, r.get(path+previewHost, "*/*", sent).Code, "and for about now")
}

// TestPreviewLogin_NobodyWakesACopyFromOutside: not by the counted requests the sign-in turned away, and not at the waiting
// page's own address.
func TestPreviewLogin_NobodyWakesACopyFromOutside(t *testing.T) {
	r := newLoginRig(t)
	r.fallAsleep(t)
	r.report(t, "nexul-e-copy"+deploy.AsleepSuffix)
	waiting := deploy.NewAsleepHandler(r.svc, publicweb.NewGate(), testutil.DiscardLogger()).Routes()
	at := func(path string) int {
		w := httptest.NewRecorder()
		waiting.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		return w.Code
	}
	assert.Equal(t, http.StatusNotFound, at(deploy.AsleepPath+"c-copy"))
	assert.Equal(t, http.StatusNotFound, at(deploy.AsleepPath+"c-copy/guess"))
	r.nothingAsked(t)
	r.runner.fail <- nil
	assert.Equal(t, http.StatusServiceUnavailable, at(deploy.AsleepPath+"c-copy/"+r.svc.GatewayProof("c-copy")))
	assert.Contains(t, <-r.runner.asked, "wake api-x")
}
