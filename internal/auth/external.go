package auth

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// errSSOOnly refuses a sign-in the instance has turned off in favour of single sign-on.
var errSSOOnly = fmt.Errorf("%w: this instance signs in through single sign-on only", apperrs.ErrUnauthorized)

// SetSSOOnly wires the enterprise single sign-on switch; unset, every sign-in method stays on.
func (s *Service) SetSSOOnly(only func(context.Context) (bool, error)) {
	s.ssoOnly = only
}

func (s *Service) onlySSO(ctx context.Context) (bool, error) {
	if s.ssoOnly == nil {
		return false, nil
	}
	only, err := s.ssoOnly(ctx)
	if err != nil {
		return false, fmt.Errorf("read whether single sign-on is the only sign-in: %w", err)
	}
	return only, nil
}

// InstanceOwnerHasPasskey reports whether an active instance Owner holds a passkey for the domain the instance is on, the
// one way in that stays on when single sign-on is the only sign-in.
func (s *Service) InstanceOwnerHasPasskey(ctx context.Context) (bool, error) {
	if s.cfg.Passkeys == nil {
		return false, nil
	}
	host := PasskeyHost(s.InstanceURL(ctx))
	owners, err := s.cfg.Users.ListActiveOwnerIDs(ctx)
	if err != nil {
		return false, fmt.Errorf("list owners: %w", err)
	}
	for _, id := range owners {
		owner, err := s.isInstanceOwner(ctx, id)
		if err != nil {
			return false, fmt.Errorf("check owner %s: %w", id, err)
		}
		if !owner {
			continue
		}
		passkeys, err := s.cfg.Passkeys.ListPasskeys(ctx, id)
		if err != nil {
			return false, fmt.Errorf("list passkeys of %s: %w", id, err)
		}
		if slices.ContainsFunc(passkeys, func(p Passkey) bool { return p.RPID == host }) {
			return true, nil
		}
	}
	return false, nil
}

// SPAOrigin is the web app's origin, where a finished sign-in lands.
func (h *Handler) SPAOrigin(r *http.Request) string {
	return h.spaOrigin(r)
}

// SecureCookie reports whether a sign-in's cookies must be Secure.
func (h *Handler) SecureCookie(r *http.Request) bool {
	return h.svc.secureCookie(r.Context(), r.TLS != nil)
}

// SSOSessionFor starts a single sign-on session for an account the sso package verified, on the device r came from.
func (h *Handler) SSOSessionFor(r *http.Request, userID string) (string, error) {
	d := DeviceFromRequest(r)
	d.SSO = true
	return h.svc.CreateSession(WithDevice(r.Context(), d), userID)
}

// requireOutsideSSOAllowed lets a sign-in that skips single sign-on through unless SSO-only is on and the account is not
// an instance Owner's, who is let in even while the switch cannot be read.
func (s *Service) requireOutsideSSOAllowed(ctx context.Context, userID string) error {
	only, unread := s.onlySSO(ctx)
	if !only && unread == nil {
		return nil
	}
	owner, err := s.isInstanceOwner(ctx, userID)
	if err != nil {
		return err
	}
	if !owner {
		return cmp.Or(unread, errSSOOnly)
	}
	return nil
}
