package toolservers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

const (
	// finishTimeout bounds trading a code for tokens and listing the tools with them.
	finishTimeout = 30 * time.Second
	// refreshTimeout bounds one refresh, which goes on when its caller gives up: the old token may be spent already.
	refreshTimeout = 15 * time.Second
	revokeTimeout  = 5 * time.Second
	// refreshBefore is how long before its end a token is replaced, so none ends on its way.
	refreshBefore = time.Minute
	// refreshAgain is the shortest time between two refreshes a refusal sets off, for a server that refuses every token.
	refreshAgain = time.Minute
	// signInPath is the web app's page a person comes back to; it is signed in, so the code is handed over as them.
	// The server hands out /mcp and all under that prefix itself, so it is not there.
	signInPath = "/login/mcp-server"
)

// SignIn is how a server is signed in to: the app Nexul is there, typed only for a server that registers none by itself,
// and the grant, nil while nobody is signed in. It is stored sealed and never shown.
type SignIn struct {
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	// Issuer is the authorization server the last sign-in went through, the only one a typed secret goes to until a person
	// agrees to another.
	Issuer string `json:"issuer,omitempty"`
	Grant  *Grant `json:"grant,omitempty"`
}

// Grant is one person's sign-in as the server gave it, with what a refresh and an end of it need.
type Grant struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	// SecretIn is where the token address takes the client's secret: header, form, or empty while nobody knows.
	SecretIn string `json:"secret_in,omitempty"`
	// Issuer is the authorization server that gave it.
	Issuer    string    `json:"issuer,omitempty"`
	TokenURL  string    `json:"token_url"`
	RevokeURL string    `json:"revoke_url,omitempty"`
	Resource  string    `json:"resource,omitempty"`
	Access    string    `json:"access"`
	Refresh   string    `json:"refresh,omitempty"`
	Expires   time.Time `json:"expires,omitzero"`
	// Since is when Access was given.
	Since time.Time `json:"since,omitzero"`
}

// SignInBack is what a person's browser comes back with.
type SignInBack struct {
	State string `json:"state"`
	Code  string `json:"code"`
	Iss   string `json:"iss,omitempty"`
	// Error is set in place of Code when the server did not let them in.
	Error string `json:"error,omitempty"`
}

// Where a token address takes the client's secret.
const (
	SecretInHeader = "header"
	SecretInForm   = "form"
)

// SignInStart is the page a person signs in on, or, in its place, that the server now names another authorization server
// than the one its typed secret was given for.
type SignInStart struct {
	URL       string `json:"url,omitempty"`
	MovedFrom string `json:"moved_from,omitempty"`
	MovedTo   string `json:"moved_to,omitempty"`
}

type signInUnderWay struct {
	serverID, personID string
	pending            PendingSignIn
}

// signInPage is the address a person comes back to.
func (s *Service) signInPage(ctx context.Context) (string, error) {
	base, err := s.instanceURL(ctx)
	if err != nil {
		return "", err
	}
	if base == "" {
		return "", fmt.Errorf("%w: set the instance's address first; the server sends you back to it", apperrs.ErrInvalid)
	}
	return strings.TrimRight(base, "/") + signInPath, nil
}

// managedSignIn is managed for a server with a sign-in.
func (s *Service) managedSignIn(ctx context.Context, id string) (*Server, error) {
	srv, err := s.managed(ctx, id)
	if err == nil && srv.SignIn == nil {
		return nil, fmt.Errorf("%w: %s has a key, not a sign-in", apperrs.ErrInvalid, srv.Name)
	}
	return srv, err
}

// StartSignIn returns the page the caller signs in on. Starting again gives up the server's earlier one. agreed is the
// authorization server the caller agreed to send a typed secret to, in place of the one it went to before.
func (s *Service) StartSignIn(own identity.OwnDevice, id, agreed string) (SignInStart, error) {
	ctx := own.Context()
	srv, err := s.managedSignIn(ctx, id)
	if err != nil {
		return SignInStart{}, err
	}
	backTo, err := s.signInPage(ctx)
	if err != nil {
		return SignInStart{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	free, ok := s.slot(srv)
	if !ok {
		return SignInStart{}, fmt.Errorf("%w: %s %w", apperrs.ErrConflict, srv.Name, errBusy)
	}
	defer free()
	app := *srv.SignIn
	if agreed != "" {
		app.Issuer = agreed
	}
	pending, err := s.dialer.SignIn(ctx, srv.URL, backTo, app)
	var failed *Failure
	if errors.As(err, &failed) && failed.MovedTo != "" {
		return SignInStart{MovedFrom: app.Issuer, MovedTo: failed.MovedTo}, nil
	}
	if err != nil {
		return SignInStart{}, fmt.Errorf("%w: %s %w", apperrs.ErrInvalid, srv.Name, err)
	}
	page, err := url.Parse(pending.URL())
	state := ""
	if err == nil {
		state = page.Query().Get("state")
	}
	if state == "" || page.Host == "" || page.Scheme != "https" && page.Scheme != "http" {
		pending.Cancel()
		return SignInStart{}, fmt.Errorf("%w: %s sends people to a sign-in page Nexul cannot open", apperrs.ErrInvalid, srv.Name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for old, u := range s.signIns {
		if u.serverID == srv.ID {
			u.pending.Cancel()
			delete(s.signIns, old)
		}
	}
	s.signIns[state] = signInUnderWay{serverID: srv.ID, personID: identity.ActorID(ctx), pending: pending}
	return SignInStart{URL: page.String()}, nil
}

// FinishSignIn keeps the grant of a sign-in its own person came back from, and the server's tools as that account sees
// them. A state works once, and only for who started it, so nobody is led into signing a server in as themselves.
func (s *Service) FinishSignIn(own identity.OwnDevice, back SignInBack) (*View, error) {
	ctx := own.Context()
	s.mu.Lock()
	u, ok := s.signIns[back.State]
	delete(s.signIns, back.State)
	s.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%w: this sign-in is over or Nexul restarted since; start it again on the Plays page", apperrs.ErrConflict)
	}
	defer u.pending.Cancel()
	if u.personID != identity.ActorID(ctx) {
		return nil, fmt.Errorf("%w: someone else started this sign-in, so nothing was saved", apperrs.ErrForbidden)
	}
	srv, err := s.managed(ctx, u.serverID)
	if err != nil {
		return nil, err
	}
	if back.Error != "" || back.Code == "" {
		return nil, fmt.Errorf("%w: %s did not let you in, so nothing was saved", apperrs.ErrConflict, srv.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, finishTimeout)
	defer cancel()
	grant, offers, err := u.pending.Finish(ctx, back)
	if err != nil {
		return nil, fmt.Errorf("%w: %s %w", apperrs.ErrConflict, srv.Name, err)
	}
	if err := grant.check(); err != nil {
		return nil, fmt.Errorf("%w: %s %w", apperrs.ErrConflict, srv.Name, err)
	}
	grant.Since = s.now().UTC()
	if offers = grant.credential(srv).clean(offers); len(offers) == 0 {
		s.revoke(ctx, &grant)
		return nil, fmt.Errorf("%w: %s lists no tools for this account", apperrs.ErrConflict, srv.Name)
	}
	release, err := s.hold(ctx, srv.ID)
	if err != nil {
		s.revoke(ctx, &grant)
		return nil, fmt.Errorf("%w: %s %w", apperrs.ErrConflict, srv.Name, err)
	}
	defer release()
	var before *Grant
	v, err := s.save(ctx, srv, func(now *Server) error {
		if now.SignIn == nil {
			return fmt.Errorf("%w: %s has a key, not a sign-in", apperrs.ErrInvalid, now.Name)
		}
		before, now.SignIn.Issuer = now.SignIn.Grant, grant.Issuer
		now.SignIn.Grant, now.SignedInBy, now.SignedInAt = &grant, u.personID, s.now().UTC()
		now.CheckedAt, now.LastError = s.now().UTC(), ""
		now.merge(offers)
		return nil
	})
	if err != nil {
		s.revoke(ctx, &grant)
		return nil, err
	}
	s.ask(srv.ID)
	s.replaced(ctx, srv, before, grant)
	return v, nil
}

// replaced lets go of the grant before now. It is ended at the server only when another app got it: a server may take the
// end of one token for the end of all its account gave the same app, the new ones included.
func (s *Service) replaced(ctx context.Context, srv *Server, before *Grant, now Grant) {
	if before == nil {
		now.credential(srv).learn(credential{})
		return
	}
	now.credential(srv).learn(before.credential(srv))
	if before.ClientID != now.ClientID {
		s.revoke(ctx, before)
	}
}

// check holds what a server gave to what a header can carry and a row should hold.
func (g Grant) check() error {
	if g.Access == "" || errors.Join(checkKey(g.Access), checkKey(g.Refresh), checkKey(g.ClientSecret)) != nil {
		return &Failure{Why: fmt.Sprintf("gave a token Nexul cannot keep: at most %d plain characters", maxKey)}
	}
	return nil
}

// endSignIn ends a removed server's sign-in, there and here.
func (s *Service) endSignIn(ctx context.Context, srv *Server) {
	s.mu.Lock()
	for state, u := range s.signIns {
		if u.serverID == srv.ID {
			u.pending.Cancel()
			delete(s.signIns, state)
		}
	}
	s.mu.Unlock()
	if srv.SignIn != nil {
		s.revoke(ctx, srv.SignIn.Grant)
	}
}

func (s *Service) revoke(ctx context.Context, g *Grant) {
	if g == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
	defer cancel()
	s.dialer.Revoke(ctx, *g)
}

// credential is what a call to srv carries under the grant.
func (g Grant) credential(srv *Server) credential {
	return srv.credential(g.Access, g.Refresh, g.ClientSecret)
}

// openSignedIn is open for a server with a sign-in. A token refused before its time is replaced once.
func (s *Service) openSignedIn(ctx context.Context, srv *Server) (Session, credential, error) {
	g, err := s.grant(ctx, srv.ID, "")
	if err != nil {
		return nil, credential{}, err
	}
	session, err := s.dialer.Dial(ctx, Target{URL: srv.URL, Header: authorization, Value: "Bearer " + g.Access})
	var failed *Failure
	if errors.As(err, &failed) && failed.Unauthorized {
		if g, err = s.grant(ctx, srv.ID, g.Access); err != nil {
			return nil, credential{}, err
		}
		session, err = s.dialer.Dial(ctx, Target{URL: srv.URL, Header: authorization, Value: "Bearer " + g.Access})
	}
	return session, g.credential(srv), err
}

// hold waits for a server's grant to be nobody else's to read or change.
func (s *Service) hold(ctx context.Context, serverID string) (func(), error) {
	slot, _ := s.refreshes.LoadOrStore(serverID, make(chan struct{}, 1))
	turn := slot.(chan struct{})
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, &Failure{Why: "did not answer in time"}
	}
}

// grant is a server's sign-in, refreshed when it is about to end or is the one refused as stale.
// ponytail: the hold is in this process, since one server owns the database; a second one would need it in the row.
func (s *Service) grant(ctx context.Context, serverID, refused string) (Grant, error) {
	release, err := s.hold(ctx, serverID)
	if err != nil {
		return Grant{}, err
	}
	defer release()
	// Read again under the hold: another call may have refreshed it meanwhile.
	srv, err := s.repo.Get(ctx, serverID)
	if err != nil {
		return Grant{}, err
	}
	if srv.SignIn == nil {
		return Grant{}, &Failure{Why: "has no sign-in"}
	}
	if why := srv.signInProblem(); why != "" {
		return Grant{}, &Failure{Why: why}
	}
	g := *srv.SignIn.Grant
	// Learned while the grant is held, so a call that is late with an old one never has it learned again.
	held := g.credential(srv).learn(credential{})
	ending := !g.Expires.IsZero() && s.now().Add(refreshBefore).After(g.Expires)
	if !ending && g.Access != refused {
		return g, nil
	}
	if !ending && s.now().Sub(g.Since) < refreshAgain {
		return Grant{}, &Failure{Why: "refuses the sign-in it just renewed"}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()
	fresh, err := s.refreshed(ctx, g)
	var failed *Failure
	if errors.As(err, &failed) && failed.SignedOut {
		s.signedOut(ctx, srv, failed.Why)
	}
	if err != nil {
		return Grant{}, err
	}
	fresh.Since = s.now().UTC()
	fresh.credential(srv).learn(held)
	if _, err := s.repo.Update(ctx, serverID, func(now *Server) error {
		if now.SignIn != nil {
			now.SignIn.Grant = &fresh
		}
		return nil
	}); err != nil {
		// Removed meanwhile, or not written: nobody holds the new one, and the old one is spent.
		s.revoke(ctx, &fresh)
		return Grant{}, err
	}
	return fresh, nil
}

func (s *Service) refreshed(ctx context.Context, g Grant) (Grant, error) {
	if g.Refresh == "" {
		return Grant{}, &Failure{Why: "needs a person to sign in again", SignedOut: true}
	}
	fresh, err := s.dialer.Refresh(ctx, g)
	if err != nil {
		return Grant{}, err
	}
	return fresh, fresh.check()
}

// signedOut drops a grant its server no longer takes, so the page and a play's next run say to sign in again.
func (s *Service) signedOut(ctx context.Context, srv *Server, why string) {
	if _, err := s.save(ctx, srv, func(now *Server) error {
		if now.SignIn != nil {
			now.SignIn.Grant = nil
		}
		now.LastError = why
		return nil
	}); err != nil {
		logging.FromCtx(ctx).Error("drop an MCP server's ended sign-in", "server", srv.ID, "error", err)
	}
}
