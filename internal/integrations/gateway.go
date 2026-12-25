package integrations

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

type ctxKey string

const integrationCtxKey ctxKey = "integration_auth"

// IntegrationAuth is the resolved credential for an integration-token request, attributed by the audit middleware.
type IntegrationAuth struct {
	Install *Install
	Token   *IntegrationToken
}

// IntegrationFromCtx returns the integration auth for this request, or nil when
// the request was authenticated as a user (session/PAT).
func IntegrationFromCtx(ctx context.Context) *IntegrationAuth {
	auth, _ := ctx.Value(integrationCtxKey).(*IntegrationAuth)
	return auth
}

// RequireIntegration is the second gateway auth mechanism (ADR 0043): a token acts as its installer, gated to its scopes.
func (s *Service) RequireIntegration(userAuth func(http.Handler) http.Handler, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		token = strings.TrimSpace(token)
		if !strings.HasPrefix(token, tokenPrefix) {
			userAuth(next).ServeHTTP(w, r)
			return
		}
		install, integrationToken, err := s.AuthenticateToken(r.Context(), token)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		if err := requireScope(r.Method, r.URL.EscapedPath(), install.Scopes); err != nil {
			httpx.WriteError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), integrationCtxKey, &IntegrationAuth{Install: install, Token: integrationToken})
		ctx = identity.WithActor(ctx, identity.Actor{ID: install.CreatedBy, Scopes: scopeNames(install.Scopes)})
		r = r.WithContext(ctx)
		next.ServeHTTP(w, r)
	})
}

func scopeNames(scopes []Scope) []string {
	out := make([]string, len(scopes))
	for i, sc := range scopes {
		out[i] = string(sc)
	}
	return out
}

// pathAliases routes a mounted path prefix to the scope domain that actually governs it:
// sibling handlers served by the same domain's settings surface, and
// sub-surfaces (agent, automation-secrets) whose parent domain owns the grant.
var pathAliases = map[string]string{
	"categories":         "projects",
	"ticket-types":       "projects",
	"statuses":           "projects",
	"agent":              "chat",
	"automation-secrets": "automations",
	"botwebhooks":        "botwebhook",
	"runners":            "machines",
	"crash-reports":      "tickets",
}

// closedDomains is what no scoped token reaches whatever it was granted: who a person is, their computers and their booking
// page, a preview's visitor, and what holds a credential of the instance's or sends its data out (ADR 0599).
var closedDomains = map[string]bool{
	"auth": true, "pairing": true, "booking-page": true, "previews": true,
	"automation-hosts": true, "email": true, "exports": true, "git-hosts": true, "mcp-servers": true, "notification-destinations": true,
}

// exactDenylist blocks a path regardless of scopes: an enrollment code joins a machine to the fleet and an upgrade
// restarts every service, which a scoped token must never do no matter what it's been granted.
var exactDenylist = map[string]bool{
	http.MethodPost + " /api/runners/enrollments": true,
	http.MethodPost + " /api/instance/upgrade":    true,
}

// closedRoutes are closed as closedDomains are, in a domain that is otherwise open: taking a setting of the instance's
// or a connector's key away, ending a workspace's use of a git account, a person's own saved views, and
// what only a person approves.
var closedRoutes = map[string]bool{
	"DELETE /api/instance/{setting...}":                                         true,
	"DELETE /api/connectors/{id}/private-key":                                   true,
	"DELETE /api/visual/baselines/{id}":                                         true,
	"DELETE /api/repositories/installations/{account}/workspaces/{workspaceID}": true,
	"POST /api/ticket-views":                                                    true,
	"PATCH /api/ticket-views/{id}":                                              true,
	"DELETE /api/ticket-views/{id}":                                             true,
}

var closed = func() *http.ServeMux {
	mux := http.NewServeMux()
	for pattern := range closedRoutes {
		mux.Handle(pattern, http.NotFoundHandler())
	}
	return mux
}()

// routes matches a request to its row of the permission tables the way the serving mux would. Two rows of one shape, which
// the server mounts on a mux each, conflict on one, so each row goes on the first mux that takes it.
var routes = func() []*http.ServeMux {
	var muxes []*http.ServeMux
	for _, pattern := range slices.Sorted(maps.Keys(permissions.Routes)) {
		muxes = mount(muxes, pattern)
	}
	for _, pattern := range slices.Sorted(maps.Keys(permissions.ReadRoutes)) {
		muxes = mount(muxes, pattern)
	}
	return muxes
}()

func mount(muxes []*http.ServeMux, pattern string) []*http.ServeMux {
	takes := func(mux *http.ServeMux) (ok bool) {
		defer func() { ok = recover() == nil }()
		mux.Handle(pattern, http.NotFoundHandler())
		return
	}
	if slices.ContainsFunc(muxes, takes) {
		return muxes
	}
	own := http.NewServeMux()
	own.Handle(pattern, http.NotFoundHandler())
	return append(muxes, own)
}

// patternOf is the pattern of muxes the request matches, "" for none; path is as the request escaped it.
func patternOf(muxes []*http.ServeMux, method, path, unescaped string) string {
	r := &http.Request{Method: method, URL: &url.URL{Path: unescaped, RawPath: path}}
	for _, mux := range muxes {
		if _, pattern := mux.Handler(r); pattern != "" {
			return pattern
		}
	}
	return ""
}

// openedBy is the scopes that open a route, any one of them: the permissions its use-case checks (ADR 0599), which asks
// for the one its target takes itself. Where it checks none, "<domain>:<action>" from the path and method stands in, and a
// route neither names is open to no token. path is as the request escaped it, so a label with a slash in it is one segment.
func openedBy(method, path string) []Scope {
	path = strings.TrimSuffix(path, "/")
	unescaped, err := url.PathUnescape(path)
	if err != nil {
		return nil
	}
	domain := gatewayPrefix(unescaped)
	if domain == "" || closedDomains[domain] || exactDenylist[method+" "+unescaped] {
		return nil
	}
	if patternOf([]*http.ServeMux{closed}, method, path, unescaped) != "" {
		return nil
	}
	pattern := patternOf(routes, method, path, unescaped)
	named := slices.Concat(permissions.Routes[pattern], permissions.ReadRoutes[pattern])
	if len(named) == 0 {
		named = []string{"none"}
	}
	var out []Scope
	for _, name := range named {
		scope := Scope(name)
		if name == "none" {
			scope = Scope(domain + ":" + string(requiredAction(method)))
		}
		if allScopes[scope] {
			out = append(out, scope)
		}
	}
	return out
}

// requiredAction maps an HTTP method to the action it needs: GET/HEAD read, DELETE delete, everything else write.
func requiredAction(method string) action {
	switch method {
	case http.MethodGet, http.MethodHead:
		return actionRead
	case http.MethodDelete:
		return actionDelete
	default:
		return actionWrite
	}
}

// requireScope refuses a request whose path, as it escaped it, no one of scopes opens, naming what would; a token from
// before ADR 0599 opens what it opened then.
func requireScope(method, path string, scopes []Scope) error {
	opening := openedBy(method, path)
	if HasScopes(scopes, identity.ScopesAsBefore) {
		opening = openedBefore(method, path)
	}
	if slices.ContainsFunc(opening, func(sc Scope) bool { return HasScopes(scopes, sc) }) {
		return nil
	}
	if len(opening) == 0 {
		return fmt.Errorf("%w: no integration or automation may do this", apperrs.ErrForbidden)
	}
	return fmt.Errorf("%w: %s required, and this token was not given it", apperrs.ErrForbidden, strings.Join(scopeNames(opening), " or "))
}

// RequireScope exports the method+path -> scope vocabulary so other domains can gate /api without importing this (ADR 0017).
func RequireScope(method, path string, scopes []string) error {
	scoped := make([]Scope, len(scopes))
	for i, sc := range scopes {
		scoped[i] = Scope(sc)
	}
	return requireScope(method, path, scoped)
}

// gatewayPrefix maps an /api path to its scope domain, following pathAliases; an unknown or
// identity-plane domain (auth, pairing) yields a domain string that never appears in allScopes,
// so requireScope refuses it.
func gatewayPrefix(path string) string {
	// Defense in depth in case a future router doesn't canonicalize paths the way net/http.ServeMux does.
	if strings.Contains(path, "..") || strings.Contains(path, "//") {
		return ""
	}
	if !strings.HasPrefix(path, "/api/") {
		return ""
	}
	rest := strings.TrimPrefix(path, "/api/")
	first, _, _ := strings.Cut(rest, "/")
	if alias, ok := pathAliases[first]; ok {
		return alias
	}
	return first
}
