package deploy

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/ratelimit"
)

// credentialRoutes is everything a stack's token opens, by the right each route takes. Any other route of the API is
// refused, a new one too, and the token opens neither MCP nor a socket.
var credentialRoutes = map[string]permissions.Action{
	"GET /api/tickets":                    permissions.TicketsRead,
	"GET /api/tickets/{id}":               permissions.TicketsRead,
	"POST /api/tickets":                   permissions.TicketsWrite,
	"GET /api/docs":                       permissions.DocsRead,
	"GET /api/docs/{id}":                  permissions.DocsRead,
	"POST /api/docs/{id}/change-requests": permissions.DocsThread,
	credentialPostRoute:                   permissions.ChannelsPost,
}

const credentialPostRoute = "POST /api/chat/conversations/{id}/messages"

// What a stack may ask, so an app in a loop, or whoever got hold of its token, neither fills a board nor keeps the server
// busy. The day's count is stored, so a restart forgets none of it.
const (
	credentialWritesPerSecond = 1
	credentialWriteBurst      = 30
	credentialWritesPerDay    = 500
	credentialReadsPerSecond  = 2
	credentialReadBurst       = 60
)

var errCredentialDay = fmt.Errorf("%w: this stack has written the %d things it may in a day; it can write again after midnight UTC", apperrs.ErrRateLimited, credentialWritesPerDay)

type credentialCtxKey struct{}

// CredentialFromCtx is the stack's token the request came in on, nil for any other credential.
func CredentialFromCtx(ctx context.Context) *CredentialUse {
	use, _ := ctx.Value(credentialCtxKey{}).(*CredentialUse)
	return use
}

// CredentialGateway answers a request that carries a stack's token, and leaves every other one to others. routes are the
// API's own, so a path such as /api/tickets/search is never taken for the ticket called search.
func (s *Service) CredentialGateway(routes []httpx.Route, others, next http.Handler) http.Handler {
	writes, reads := ratelimit.NewKeyed(credentialWritesPerSecond, credentialWriteBurst, 0), ratelimit.NewKeyed(credentialReadsPerSecond, credentialReadBurst, 0)
	forbidden := func(w http.ResponseWriter, _ *http.Request) { httpx.WriteError(w, apperrs.ErrForbidden) }
	mux := http.NewServeMux()
	mux.HandleFunc("/", forbidden)
	for _, route := range routes {
		pattern := route.Method + " " + route.Path
		if !slices.ContainsFunc([]string{"/api/tickets", "/api/docs", "/api/chat"}, func(p string) bool { return strings.HasPrefix(route.Path, p) }) {
			continue
		}
		right, open := credentialRoutes[pattern]
		if !open {
			mux.HandleFunc(pattern, forbidden)
			continue
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			use := CredentialFromCtx(r.Context())
			if !slices.Contains(use.Rights, right) || (pattern == credentialPostRoute && r.PathValue("id") != use.ConversationID) {
				httpx.WriteError(w, apperrs.ErrForbidden)
				return
			}
			budget := writes
			if route.Method == http.MethodGet {
				budget = reads
			}
			if !budget.Of(use.StackID).Allow() {
				httpx.WriteError(w, apperrs.ErrRateLimited)
				return
			}
			if route.Method != http.MethodGet {
				if err := s.countCredentialWrite(r.Context(), use.StackID); err != nil {
					httpx.WriteError(w, err)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if !strings.HasPrefix(raw, credentialPrefix) {
			others.ServeHTTP(w, r)
			return
		}
		use, err := s.useCredential(r.Context(), raw)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		mux.ServeHTTP(w, r.WithContext(use.actingIn(r.Context())))
	})
}

func (s *Service) countCredentialWrite(ctx context.Context, stackID string) error {
	under, err := s.credentials.CountWrite(ctx, stackID, s.now(), credentialWritesPerDay)
	if err == nil && !under {
		return errCredentialDay
	}
	return err
}

// actingIn makes a request the stack's: an automation named after it, held to its project and to the rights it was given,
// with whoever gave them as the person every check asks about. What it writes starts no auto play (ADR 0249).
func (u *CredentialUse) actingIn(ctx context.Context) context.Context {
	scopes := make([]string, len(u.Rights))
	for i, r := range u.Rights {
		scopes[i] = string(r)
	}
	ctx = context.WithValue(ctx, credentialCtxKey{}, u)
	ctx = eventbus.WithHeldTo(ctx, []string{eventbus.HeldProject + u.ProjectID})
	return identity.WithActor(ctx, identity.Actor{
		ID:         u.GrantedBy,
		Automation: &identity.AutomationRef{ID: identity.StackAutomation + u.StackID, Name: u.StackName + " stack", WorkspaceID: u.WorkspaceID},
		Projects:   []string{u.ProjectID},
		Scopes:     scopes,
	})
}
