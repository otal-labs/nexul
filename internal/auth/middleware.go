package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
)

type ctxKey string

const (
	userCtxKey    ctxKey = "user"
	sessionCtxKey ctxKey = "session"
	viewerCtxKey  ctxKey = "viewer"
	grantCtxKey   ctxKey = "grant"
	tokenCtxKey   ctxKey = "token"
	toolsetCtxKey ctxKey = "toolset"
)

// ToolsetFromCtx returns the MCP toolset the request's token is held to; "" for a token that is served every tool.
func ToolsetFromCtx(ctx context.Context) mcptool.Toolset {
	t, _ := ctx.Value(toolsetCtxKey).(mcptool.Toolset)
	return t
}

// WritesMemoriesFromCtx reports a run token whose play may write memories, not only propose them (ADR 0340).
func WritesMemoriesFromCtx(ctx context.Context) bool {
	p := tokenFromCtx(ctx)
	return p != nil && p.WritesMemories
}

// tokenFromCtx returns the personal access token the request came in on; nil for a session or setup pass.
func tokenFromCtx(ctx context.Context) *PersonalAccessToken {
	p, _ := ctx.Value(tokenCtxKey).(*PersonalAccessToken)
	return p
}

// TokenNameFromCtx names the personal access token the request came in on; both are empty for a session.
func TokenNameFromCtx(ctx context.Context) (id, name string) {
	if p := tokenFromCtx(ctx); p != nil {
		return p.ID, p.Name
	}
	return "", ""
}

// ProjectsFromCtx returns the projects the request's token is held to; none for any other credential (ADR 0249).
func ProjectsFromCtx(ctx context.Context) []string {
	if p := tokenFromCtx(ctx); p != nil {
		return p.ProjectIDs
	}
	return nil
}

// mcpOnly reports a token that works only on MCP: a sign-in grant (ADR 0204), a token with ask-first tools, which the
// HTTP API would let skip its gate (ADR 0236), a run's own token or a computer's, minted for its providers' MCP and on
// HTTP able to mint a standing token that outlives them, or a token held to projects, whose scope the MCP tools alone
// are classified for (ADR 0249).
func mcpOnly(pat *PersonalAccessToken) bool {
	return pat != nil && (pat.OAuthClientID != "" || len(pat.AskTools) > 0 || pat.Toolset.Narrowed() || len(pat.ProjectIDs) > 0 ||
		pat.RunComputerID != "" || pat.RunTrailID != "" || pat.ComputerID != "")
}

// Via is how an authenticated request reached Nexul, which its audit row records (ADR 0257).
type Via struct {
	// Kind is session, token, computer, run, grant or setup.
	Kind       string
	ComputerID string
	TrailID    string
}

// ViaFromCtx names the credential RequireAuth resolved: a device session, a run's own token with its computer and
// play run, a paired computer's token, a sign-in grant, any other personal token, or the setup pass.
func ViaFromCtx(ctx context.Context) Via {
	if SessionFromCtx(ctx) != nil {
		return Via{Kind: "session"}
	}
	pat := tokenFromCtx(ctx)
	if pat == nil {
		return Via{Kind: "setup"}
	}
	if pat.RunComputerID != "" || pat.RunTrailID != "" {
		return Via{Kind: "run", ComputerID: pat.RunComputerID, TrailID: pat.RunTrailID}
	}
	if pat.ComputerID != "" {
		return Via{Kind: "computer", ComputerID: pat.ComputerID}
	}
	if pat.OAuthClientID != "" {
		return Via{Kind: "grant"}
	}
	return Via{Kind: "token"}
}

// GrantFromCtx returns the MCP client whose sign-in grant the request came in on; "" for any other credential.
func GrantFromCtx(ctx context.Context) string {
	g, _ := ctx.Value(grantCtxKey).(string)
	return g
}

// UserFromCtx returns the authenticated user record set by RequireAuth, or nil when unauthenticated.
func UserFromCtx(ctx context.Context) *User {
	u, _ := ctx.Value(userCtxKey).(*User)
	return u
}

// SessionFromCtx returns the device session the request came in on; nil for a personal access token or setup pass.
func SessionFromCtx(ctx context.Context) *Session {
	s, _ := ctx.Value(sessionCtxKey).(*Session)
	return s
}

func withPrincipal(ctx context.Context, user *User, ses *Session) context.Context {
	ctx = context.WithValue(ctx, userCtxKey, user)
	if ses == nil {
		return ctx
	}
	return context.WithValue(ctx, sessionCtxKey, ses)
}

// WithViewedUser makes target the request's user for a view-as request (ADR 0160); the real session stays in context.
func WithViewedUser(ctx context.Context, target *User, viewer *identity.ViewerRef) context.Context {
	return context.WithValue(context.WithValue(ctx, userCtxKey, target), viewerCtxKey, viewer)
}

// ViewerFromCtx returns who is viewing as the request's user and the workspace the view is held to; nil outside a view.
func ViewerFromCtx(ctx context.Context) *identity.ViewerRef {
	v, _ := ctx.Value(viewerCtxKey).(*identity.ViewerRef)
	return v
}

// RequireAuth resolves the full User into context, or 401s; a store that failed answers 500. A setup pass resolves to the
// setup identity (setup.go).
func (s *Service) RequireAuth(next http.Handler) http.Handler {
	return s.requireAuth(next, false, func(*http.Request) string { return bearerChallenge })
}

// RequireMCPAuth is RequireAuth for the MCP endpoint, the one resource a sign-in grant is issued for; its 401 names
// the protected-resource metadata, where an MCP client starts sign-in.
func (s *Service) RequireMCPAuth(next http.Handler) http.Handler {
	return s.requireAuth(next, true, func(r *http.Request) string {
		if !s.OAuthEnabled() {
			return bearerChallenge
		}
		return bearerChallenge + `, resource_metadata="` + s.apiOrigin(r) + `/.well-known/oauth-protected-resource/mcp"`
	})
}

const bearerChallenge = `Bearer realm="nexul"`

// requireAuth with mcp also takes a sign-in grant and a run's narrowed token, both of which hold only MCP.
func (s *Service) requireAuth(next http.Handler, mcp bool, challenge func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if s.cfg.Users == nil || token == "" {
			unauthorized(w, challenge(r))
			return
		}
		user, ses, pat, err := s.authenticate(r, token)
		if err == nil {
			err = s.refuseOnRun(r, pat)
		}
		if err != nil && !errors.Is(err, apperrs.ErrUnauthorized) {
			httpx.WriteError(w, err)
			return
		}
		if err != nil || mcpOnly(pat) && !mcp {
			unauthorized(w, challenge(r))
			return
		}
		ctx := withPrincipal(r.Context(), user, ses)
		if pat != nil {
			ctx = context.WithValue(ctx, tokenCtxKey, pat)
			ctx = eventbus.WithHeldTo(ctx, held(pat))
		}
		if pat != nil && pat.OAuthClientID != "" {
			ctx = context.WithValue(ctx, grantCtxKey, pat.OAuthClientID)
		}
		if pat != nil && pat.Toolset.Narrowed() {
			ctx = context.WithValue(ctx, toolsetCtxKey, pat.Toolset)
			ctx = eventbus.WithNarrowed(ctx, true)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// refuseOnRun refuses a computer's token on a thread where a run with a token of its own goes, so the agent asks again and
// gets the run's (ADR 0606).
func (s *Service) refuseOnRun(r *http.Request, pat *PersonalAccessToken) error {
	thread := r.Header.Get(mcptool.ThreadHeader)
	if thread == "" || pat == nil || pat.ComputerID == "" {
		return nil
	}
	onRun, err := s.cfg.PATs.RunOnThread(r.Context(), pat.ComputerID, thread)
	if err != nil {
		return err
	}
	if onRun {
		return fmt.Errorf("%w: a run with a token of its own goes on this thread", apperrs.ErrUnauthorized)
	}
	return nil
}

// unauthorized carries the Bearer challenge RFC 6750 requires on every 401 of a bearer-protected resource.
func unauthorized(w http.ResponseWriter, challenge string) {
	w.Header().Set("WWW-Authenticate", challenge)
	httpx.WriteError(w, apperrs.ErrUnauthorized)
}

// authenticate resolves a Bearer token (session, PAT or setup pass) to its user, and a PAT to its record; every path
// re-reads its store. ErrUnauthorized is a credential that is not good, and any other error a store that failed.
func (s *Service) authenticate(r *http.Request, token string) (*User, *Session, *PersonalAccessToken, error) {
	if isSetupPass(token) {
		user, err := s.authenticateSetupPass(r, token)
		return user, nil, nil, err
	}
	if isPAT(token) {
		if s.cfg.PATs == nil {
			return nil, nil, nil, apperrs.ErrUnauthorized
		}
		return s.authenticatePAT(r.Context(), token)
	}
	user, ses, err := s.AuthenticateSession(r.Context(), token, httpx.ClientAddr(r))
	return user, ses, nil, err
}

// unknownOr is ErrUnauthorized for a credential, or its user, that is not there. A store that could not be read keeps its
// own error: answered 401, it would sign out everyone whose credential is good.
func unknownOr(err error) error {
	if errors.Is(err, apperrs.ErrNotFound) {
		return apperrs.ErrUnauthorized
	}
	return fmt.Errorf("authenticate: %w", err)
}

// Sockets is the open sockets RequireWS let through, for the composition root to say what ends one.
func (s *Service) Sockets() *opensocket.Registry { return &s.sockets }

// RequireWS guards a WS endpoint and holds its socket: opensocket.Accept opens one only under it. A browser can't set
// Authorization on a WS upgrade, so the SPA uses a query param.
func (s *Service) RequireWS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Users == nil {
			httpx.WriteError(w, apperrs.ErrUnauthorized)
			return
		}
		ticket, ok := s.socketCredential(r)
		if !ok {
			httpx.WriteError(w, apperrs.ErrUnauthorized)
			return
		}
		user, ses, pat, err := s.authenticate(r, ticket.credential)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		if mcpOnly(pat) {
			httpx.WriteError(w, apperrs.ErrUnauthorized)
			return
		}
		// A setup pass is neither, and holds no socket's credential.
		credential := ""
		switch {
		case ses != nil:
			credential = ses.ID
		case pat != nil:
			credential = pat.ID
		}
		ctx, release := s.sockets.Hold(withPrincipal(r.Context(), user, ses), credential)
		defer release()
		if ctx.Err() != nil {
			httpx.WriteError(w, apperrs.ErrUnauthorized)
			return
		}
		if pat != nil {
			ctx = context.WithValue(ctx, tokenCtxKey, pat)
		}
		if ticket.mark != nil {
			ctx = live.WithMark(ctx, *ticket.mark)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// socketCredential is the credential a socket opens with: a ticket it spends, or, from a client older than tickets,
// the credential itself in ?token= (kept for one release window).
func (s *Service) socketCredential(r *http.Request) (socketTicket, bool) {
	q := r.URL.Query()
	if ticket := strings.TrimSpace(q.Get("ticket")); ticket != "" {
		return s.redeemSocketTicket(ticket)
	}
	token := strings.TrimSpace(q.Get("token"))
	return socketTicket{credential: token}, token != ""
}
