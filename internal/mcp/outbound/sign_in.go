package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/oauthx"
	"github.com/otal-labs/nexul/internal/toolservers"
)

// signInLife is how long a person has to sign in and come back.
const signInLife = 10 * time.Minute

// pending is a sign-in under way: the SDK runs MCP's whole authorization flow on one goroutine, which stops in the
// middle for the person and ends with their coming back, a cancel or signInLife.
type pending struct {
	cancel  context.CancelFunc
	page    chan string
	back    chan *auth.AuthorizationResult
	address string
	// from is the authorization server the SDK read last, which is the one it goes on with. The flow writes it before the
	// page is handed out, and the grant's hook reads it on the same goroutine.
	from issuer

	// done closes once the fields below are set.
	done   chan struct{}
	grant  *toolservers.Grant
	offers []toolservers.Offer
	err    error
}

// issuer is what an authorization server says of itself that Nexul keeps.
type issuer struct {
	Issuer    string `json:"issuer"`
	TokenURL  string `json:"token_endpoint"`
	RevokeURL string `json:"revocation_endpoint"`
}

// note keeps body when it is an authorization server's metadata.
func (p *pending) note(body []byte) {
	var from issuer
	if json.Unmarshal(body, &from) == nil && from.Issuer != "" && from.TokenURL != "" {
		p.from = from
	}
}

// moved is the authorization server a typed secret would go to in place of the one it was given for, "" when it is the same.
func (p *pending) moved(app toolservers.SignIn, page string) string {
	if p.from.Issuer == "" {
		// One without metadata is known by the page itself, at a path the older specification fixes.
		page, _, _ = strings.Cut(page, "?")
		p.from.Issuer = strings.TrimSuffix(page, "/authorize")
	}
	if app.ClientSecret == "" || app.Issuer == "" || app.Issuer == p.from.Issuer {
		return ""
	}
	return p.from.Issuer
}

// SignIn implements toolservers.Dialer.
func (d *Dialer) SignIn(ctx context.Context, address, redirectURL string, app toolservers.SignIn) (toolservers.PendingSignIn, error) {
	life, cancel := context.WithTimeout(context.WithoutCancel(ctx), signInLife)
	p := &pending{cancel: cancel, page: make(chan string, 1), back: make(chan *auth.AuthorizationResult, 1), done: make(chan struct{})}
	w := d.wire("", "")
	w.note = p.note
	handler, err := auth.NewAuthorizationCodeHandler(p.config(w, redirectURL, app))
	if err != nil {
		cancel()
		return nil, &toolservers.Failure{Why: "cannot be signed in to with this client ID and secret"}
	}
	logging.Go(d.log, "mcp server sign-in", func() {
		defer close(p.done)
		defer cancel()
		defer w.base.CloseIdleConnections()
		p.run(life, w, address, handler, app)
		if p.err != nil && p.grant != nil {
			d.revokeUnused(life, *p.grant)
		}
	})
	select {
	case p.address = <-p.page:
		to := p.moved(app, p.address)
		if to == "" {
			return p, nil
		}
		cancel()
		<-p.done
		return nil, &toolservers.Failure{Why: "names another authorization server", MovedTo: to}
	case <-p.done:
		if p.err == nil {
			return nil, &toolservers.Failure{Why: "asks for no sign-in; add it with a key, or with none"}
		}
		return nil, p.err
	case <-ctx.Done():
		cancel()
		<-p.done
		return nil, &toolservers.Failure{Why: "did not answer in time"}
	}
}

// secretIn leaves out oauth2's "find out", which the first exchange does without saying what it found.
var secretIn = map[oauth2.AuthStyle]string{oauth2.AuthStyleInHeader: toolservers.SecretInHeader, oauth2.AuthStyleInParams: toolservers.SecretInForm}

func (p *pending) config(w *wire, redirectURL string, app toolservers.SignIn) *auth.AuthorizationCodeHandlerConfig {
	c := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL: redirectURL, RequestRefreshToken: true, AcceptUnadvertisedIss: true, Client: w.client(),
		AuthorizationCodeFetcher: p.fetch,
		NewTokenSource: func(_ context.Context, cfg *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			page, err := url.Parse(p.address)
			if err != nil {
				return nil, err
			}
			p.grant = &toolservers.Grant{
				ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, SecretIn: secretIn[cfg.Endpoint.AuthStyle],
				Issuer: p.from.Issuer, RevokeURL: p.from.RevokeURL, TokenURL: cfg.Endpoint.TokenURL, Resource: page.Query().Get("resource"), Access: t.AccessToken, Refresh: t.RefreshToken, Expires: t.Expiry,
			}
			return oauth2.StaticTokenSource(t), nil
		},
	}
	if app.ClientID == "" {
		c.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Nexul", RedirectURIs: []string{redirectURL}, GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
		}}
		return c
	}
	c.PreregisteredClient = &oauthex.ClientCredentials{ClientID: app.ClientID}
	if app.ClientSecret != "" {
		c.PreregisteredClient.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: app.ClientSecret}
	}
	return c
}

// oneSignIn lets a connection ask for one sign-in and keeps why it failed: the SDK tries the older handshake after a
// failure, whose own refusal would hide the reason.
type oneSignIn struct {
	auth.OAuthHandler
	asked atomic.Bool
	err   error
}

var errAskedTwice = errors.New("the server asked for a second sign-in")

// Authorize implements auth.OAuthHandler.
func (o *oneSignIn) Authorize(ctx context.Context, req *http.Request, res *http.Response) error {
	if o.asked.Swap(true) {
		return errors.Join(errAskedTwice, res.Body.Close())
	}
	o.err = o.OAuthHandler.Authorize(ctx, req, res)
	return o.err
}

// fetch hands the page out and waits for the person to come back from it.
func (p *pending) fetch(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
	p.page <- args.URL
	select {
	case back := <-p.back:
		return back, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// run is the flow: the first request is refused, the SDK finds and asks for the sign-in, and the tools come last, which
// proves the token works.
func (p *pending) run(ctx context.Context, w *wire, address string, handler auth.OAuthHandler, app toolservers.SignIn) {
	one := &oneSignIn{OAuthHandler: handler}
	cs, err := connect(ctx, w, address, one)
	if err == nil {
		s := &session{ClientSession: cs, wire: w}
		p.offers, err = s.Tools(ctx)
		s.Close()
	}
	if err == nil && p.grant != nil && len(p.offers) == 0 {
		err = &toolservers.Failure{Why: "lists no tools for this account"}
	}
	if err == nil {
		return
	}
	if one.err != nil {
		err = one.err
	}
	var refused *oauth2.RetrieveError
	if errors.As(err, &refused) {
		p.err = &toolservers.Failure{Why: "refused the sign-in when Nexul asked for its token"}
		return
	}
	failed := &toolservers.Failure{}
	if !errors.As(err, &failed) {
		failed = w.failure(ctx, err)
	}
	if failed.Unauthorized && p.grant == nil {
		failed = &toolservers.Failure{Why: "offers no sign-in Nexul can use"}
		if app.ClientID == "" {
			failed.Why += " by itself; it may need a client ID"
		}
	}
	p.err = failed
}

// URL implements toolservers.PendingSignIn.
func (p *pending) URL() string { return p.address }

// Cancel implements toolservers.PendingSignIn.
func (p *pending) Cancel() { p.cancel() }

// Finish implements toolservers.PendingSignIn.
func (p *pending) Finish(ctx context.Context, back toolservers.SignInBack) (toolservers.Grant, []toolservers.Offer, error) {
	select {
	case p.back <- &auth.AuthorizationResult{Code: back.Code, State: back.State, Iss: back.Iss}:
	default:
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		p.cancel()
		<-p.done
	}
	switch {
	case p.err != nil:
		return toolservers.Grant{}, nil, p.err
	case p.grant == nil || p.grant.Access == "":
		return toolservers.Grant{}, nil, &toolservers.Failure{Why: "gave no token"}
	}
	return *p.grant, p.offers, nil
}

// Refresh implements toolservers.Dialer.
func (d *Dialer) Refresh(ctx context.Context, g toolservers.Grant) (toolservers.Grant, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.Refresh}}
	if g.Resource != "" {
		form.Set("resource", g.Resource)
	}
	var out struct {
		Access  string      `json:"access_token"`
		Refresh string      `json:"refresh_token"`
		Expires json.Number `json:"expires_in"`
		Error   string      `json:"error"`
	}
	w := d.wire("", "")
	defer w.base.CloseIdleConnections()
	var status int
	var err error
	for _, g.SecretIn = range secretPlaces(g) {
		out.Error = ""
		if status, err = post(ctx, w, g, g.TokenURL, form, &out); status != http.StatusUnauthorized && out.Error != "invalid_client" {
			break
		}
	}
	switch out.Error {
	case "invalid_grant", "invalid_client", "unauthorized_client":
		return toolservers.Grant{}, &toolservers.Failure{Why: "needs a person to sign in again", SignedOut: true}
	}
	if err != nil || status != http.StatusOK || out.Access == "" {
		return toolservers.Grant{}, &toolservers.Failure{Why: "did not renew its sign-in just now"}
	}
	g.Access, g.Expires = out.Access, time.Time{}
	if out.Refresh != "" {
		g.Refresh = out.Refresh
	}
	if seconds, err := out.Expires.Int64(); err == nil && seconds > 0 {
		g.Expires = time.Now().Add(time.Duration(min(seconds, 10*365*24*3600)) * time.Second).UTC()
	}
	return g, nil
}

// Revoke implements toolservers.Dialer; a server that cannot be told lets the tokens run out.
func (d *Dialer) Revoke(ctx context.Context, g toolservers.Grant) {
	if g.RevokeURL == "" {
		return
	}
	token, kind := g.Refresh, "refresh_token"
	if token == "" {
		token, kind = g.Access, "access_token"
	}
	w := d.wire("", "")
	defer w.base.CloseIdleConnections()
	for _, g.SecretIn = range secretPlaces(g) {
		var out struct {
			Error string `json:"error"`
		}
		status, err := post(ctx, w, g, g.RevokeURL, url.Values{"token": {token}, "token_type_hint": {kind}}, &out)
		if status == http.StatusOK {
			return
		}
		if status != http.StatusUnauthorized && out.Error != "invalid_client" {
			d.log.Warn("an MCP server did not confirm the end of a sign-in", "status", status, "answered", err == nil)
			return
		}
	}
	d.log.Warn("an MCP server did not take the end of a sign-in from this client")
}

// revokeUnused ends a grant that came with a sign-in that then failed, which nobody will keep.
func (d *Dialer) revokeUnused(ctx context.Context, g toolservers.Grant) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), goodbyeTimeout)
	defer cancel()
	d.Revoke(ctx, g)
}

// secretPlaces are where to send the client's secret, in the order to try: the header first while nobody knows, as the
// standard has a server that does not say take it there.
func secretPlaces(g toolservers.Grant) []string {
	if g.ClientSecret == "" || g.SecretIn != "" {
		return []string{g.SecretIn}
	}
	return []string{toolservers.SecretInHeader, toolservers.SecretInForm}
}

// post sends form as the app the grant was given to.
func post(ctx context.Context, w *wire, g toolservers.Grant, address string, form url.Values, out any) (int, error) {
	if g.SecretIn == toolservers.SecretInHeader && g.ClientSecret != "" {
		form.Del("client_id")
		form.Del("client_secret")
		return oauthx.PostForm(ctx, w.client(), address, form, url.QueryEscape(g.ClientID), url.QueryEscape(g.ClientSecret), "application/json", out)
	}
	form.Set("client_id", g.ClientID)
	if g.ClientSecret != "" {
		form.Set("client_secret", g.ClientSecret)
	}
	return oauthx.PostForm(ctx, w.client(), address, form, "", "", "application/json", out)
}
