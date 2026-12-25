package automations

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
)

type ctxKey string

// errDryRunWrites refuses a dry run's token every request but a read.
var errDryRunWrites = apperrs.WithCode("dry_run_reads_only", fmt.Errorf("%w: a dry run only reads", apperrs.ErrForbidden))

const automationCtxKey ctxKey = "automation_auth"

// AutomationFromCtx returns the automation whose token authenticated this request, for the audit log, or nil when
// the request was authenticated some other way (session, PAT, integration).
func AutomationFromCtx(ctx context.Context) *Automation {
	a, _ := ctx.Value(automationCtxKey).(*Automation)
	return a
}

// ScopeGate refuses a request, its path as it escaped it, that scopes open no route for; injected to avoid a cross-import (ADR 0017).
type ScopeGate func(method, path string, scopes []string) error

// ScopeResolver expands writes to their implied reads, catching a typo'd scope at mint time, not the gate.
type ScopeResolver func(scopes []string) ([]string, error)

// SetGateway wires the gateway's scope enforcement once integrations exists.
func (s *Service) SetGateway(requireScope ScopeGate, resolveScopes ScopeResolver) {
	s.requireScope = requireScope
	s.resolveScopes = resolveScopes
}

// RequireAutomation is the third gateway auth mechanism: a dat_ token acts as its creator, gated by its scopes.
func (s *Service) RequireAutomation(userAuth func(http.Handler) http.Handler, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		token = strings.TrimSpace(token)
		if !strings.HasPrefix(token, tokenPrefix) {
			userAuth(next).ServeHTTP(w, r)
			return
		}
		a, dry, err := s.authenticateGateway(r.Context(), token)
		if err != nil {
			httpx.WriteError(w, refusal(err))
			return
		}
		if dry && r.Method != http.MethodGet && r.Method != http.MethodHead {
			httpx.WriteError(w, errDryRunWrites)
			return
		}
		if err := s.gate(r, a); err != nil {
			httpx.WriteError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), automationCtxKey, a)
		ctx = identity.WithActor(ctx, identity.Actor{
			ID:         a.CreatedBy,
			Automation: &identity.AutomationRef{ID: a.ID, Name: a.Name, WorkspaceID: a.WorkspaceID},
			Scopes:     a.Scopes,
		})
		if s.conns != nil {
			ctx = eventbus.WithHeldTo(ctx, s.conns.HeldTo(a.ID))
		}
		if dry {
			ctx = identity.WithReadOnly(ctx)
		}
		r = r.WithContext(ctx)
		next.ServeHTTP(w, r)
	})
}

func (s *Service) gate(r *http.Request, a *Automation) error {
	if isSelfRead(r, a.ID) {
		return nil
	}
	if s.requireScope == nil {
		return apperrs.ErrForbidden
	}
	return s.requireScope(r.Method, r.URL.EscapedPath(), a.Scopes)
}

// isSelfRead reports a GET/HEAD of the automation's own subtree; reading yourself is identity, not a grant.
func isSelfRead(r *http.Request, automationID string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	self := "/api/automations/" + automationID
	return r.URL.Path == self || strings.HasPrefix(r.URL.Path, self+"/")
}

// refusal is what a refused token is told: only an automation that does not run learns why, every other refusal is bare. A
// store that failed says nothing of the token, so it stays a fault.
func refusal(err error) error {
	if errors.Is(err, errSwitchedOff) || errors.Is(err, errWorkspaceArchived) || errors.Is(err, errCreatorInactive) {
		return err
	}
	if !errors.Is(err, apperrs.ErrUnauthorized) && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	return apperrs.ErrUnauthorized
}
