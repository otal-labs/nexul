package integrations

import (
	"context"
	"net/http"
	"net/url"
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
			httpx.WriteError(w, apperrs.ErrUnauthorized)
			return
		}
		if !scopeAllows(r.Method, r.URL.Path, install.Scopes) {
			httpx.WriteError(w, apperrs.ErrForbidden)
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

// exactDenylist blocks a path regardless of scopes: a runner enrollment code joins a machine to the fleet and an
// upgrade restarts every service, which a scoped token must never do no matter what it's been granted.
var exactDenylist = map[string]bool{
	http.MethodPost + " /api/runners/enrollments": true,
	http.MethodPost + " /api/instance/upgrade":    true,
}

// verbRouteScope names routes gated by other than the path's domain and method: a verb, channels, posting, watching, a conversation's bots, a machine's reads, which have no read scope since seeing one is a rule, or its commands (ADR 0057, 0094, 0101, 0107, 0150, 0151, 0209).
var verbRouteScope = map[string]Scope{
	"GET /api/stacks/{id}/services/{name}/logs":                           Scope(permissions.StacksLogs),
	"POST /api/stacks/{id}/services/{name}/terminals":                     Scope(permissions.MachinesShell),
	"GET /api/instance/logs":                                              Scope(permissions.LogsRead),
	"POST /api/chat/channels":                                             Scope(permissions.ChannelsWrite),
	"POST /api/chat/voice-channels":                                       Scope(permissions.ChannelsWrite),
	"PATCH /api/chat/conversations/{id}":                                  Scope(permissions.ChannelsWrite),
	"DELETE /api/chat/conversations/{id}":                                 Scope(permissions.ChannelsDelete),
	"POST /api/chat/conversations/{id}/messages":                          Scope(permissions.ChannelsPost),
	"GET /api/conversations/{id}/botwebhooks":                             Scope(permissions.BotwebhookRead),
	"POST /api/conversations/{id}/botwebhooks":                            Scope(permissions.BotwebhookWrite),
	"PUT /api/docs/{id}/watchers/me":                                      Scope(permissions.DocsRead),
	"DELETE /api/docs/{id}/watchers/me":                                   Scope(permissions.DocsRead),
	"PUT /api/stacks/{id}/watchers/me":                                    Scope(permissions.StacksRead),
	"DELETE /api/stacks/{id}/watchers/me":                                 Scope(permissions.StacksRead),
	"POST /api/docs/{id}/lock":                                            Scope(permissions.DocsLock),
	"DELETE /api/docs/{id}/clarification/questions/{questionId}":          Scope(permissions.DocsWrite),
	"POST /api/docs/{id}/unlock":                                          Scope(permissions.DocsLock),
	"PUT /api/docs/folders/{id}/publication":                              Scope(permissions.DocsPublish),
	"DELETE /api/docs/folders/{id}/publication":                           Scope(permissions.DocsPublish),
	"POST /api/docs/{id}/share-links":                                     Scope(permissions.DocsPublish),
	"POST /api/docs/{id}/share-links/{linkId}/revoke":                     Scope(permissions.DocsPublish),
	"PUT /api/projects/{id}/status-page":                                  Scope(permissions.StacksPublish),
	"PUT /api/projects/{id}/intake-form":                                  Scope(permissions.TicketsPublish),
	"PUT /api/projects/{id}/feedback-board":                               Scope(permissions.TicketsPublish),
	"PUT /api/projects/{id}/feedback-board/requests/{request_id}":         Scope(permissions.TicketsPublish),
	"POST /api/projects/{id}/feedback-board/requests/{request_id}/ticket": Scope(permissions.TicketsPublish),
	"PUT /api/projects/{id}/status-page/incidents/{incident_id}":          Scope(permissions.StacksPublish),
	"DELETE /api/memories/interview-sources/{id}":                         Scope(permissions.MemoriesWrite),
	"DELETE /api/memories/interview-drafts/{id}":                          Scope(permissions.MemoriesWrite),
	"POST /api/plays/{id}/run":                                            Scope(permissions.PlaysRun),
	"POST /api/plays/queue":                                               Scope(permissions.PlaysRun),
	"GET /api/workspaces/{workspaceID}/members":                           Scope(permissions.MembersRead),
	"GET /api/workspaces/{workspaceID}/roles":                             Scope(permissions.RolesRead),
	"GET /api/workspaces/{workspaceID}/roles/{roleID}":                    Scope(permissions.RolesRead),
	"GET /api/machines":                                                   Scope(permissions.MachinesDeploy),
	"GET /api/runners":                                                    Scope(permissions.MachinesDeploy),
	"GET /api/runners/queue":                                              Scope(permissions.MachinesDeploy),
	"GET /api/runners/latest-version":                                     Scope(permissions.MachinesDeploy),
	"DELETE /api/runners/{id}":                                            Scope(permissions.MachinesWrite),
	"POST /api/runners/{id}/commands":                                     Scope(permissions.MachinesShell),
	"POST /api/runners/{id}/terminals":                                    Scope(permissions.MachinesShell),
	"GET /api/runners/commands/{jobID}":                                   Scope(permissions.MachinesShell),
	"POST /api/runners/commands/{jobID}/cancel":                           Scope(permissions.MachinesShell),
	"GET /api/machines/{id}/commands":                                     Scope(permissions.MachinesShell),
	"PUT /api/machines/{id}/shell":                                        Scope(permissions.MachinesShell),
}

// verbRoutes matches a request to its verbRouteScope pattern the way the serving mux would.
var verbRoutes = func() *http.ServeMux {
	mux := http.NewServeMux()
	for pattern := range verbRouteScope {
		mux.Handle(pattern, http.NotFoundHandler())
	}
	return mux
}()

// requiredScope is the verb a route declares, else "<domain>:<action>" from the path and method.
func requiredScope(method, path, domain string) Scope {
	_, pattern := verbRoutes.Handler(&http.Request{Method: method, URL: &url.URL{Path: path}})
	if scope, ok := verbRouteScope[pattern]; ok {
		return scope
	}
	return Scope(domain + ":" + string(requiredAction(method)))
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

// scopeAllows enforces the domain x action scope grid (ADR 0043) against a request method + path. It is
// generic: no per-domain switch, since the required scope is just "<domain>:<action>".
func scopeAllows(method, path string, scopes []Scope) bool {
	path = strings.TrimSuffix(path, "/")
	if exactDenylist[method+" "+path] {
		return false
	}
	domain := gatewayPrefix(path)
	if domain == "" {
		return false
	}
	required := requiredScope(method, path, domain)
	if !allScopes[required] {
		return false
	}
	return HasScopes(scopes, required)
}

// ScopeAllows exports the method+path -> scope vocabulary so other domains can gate /api without importing this (ADR 0017).
func ScopeAllows(method, path string, scopes []string) bool {
	scoped := make([]Scope, len(scopes))
	for i, sc := range scopes {
		scoped[i] = Scope(sc)
	}
	return scopeAllows(method, path, scoped)
}

// gatewayPrefix maps an /api path to its scope domain, following pathAliases; an unknown or
// identity-plane domain (auth, pairing) yields a domain string that never appears in allScopes,
// so scopeAllows denies it.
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
