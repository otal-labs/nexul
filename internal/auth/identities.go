package auth

import (
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

const (
	// linkStatePrefix lets the shared provider callback tell a link-mode state from a sign-in one.
	linkStatePrefix = "link."
	// linkStateMACLabel namespaces the state's MAC so nothing else signed with the secret ever verifies as one.
	linkStateMACLabel = "identity-link."
)

// linkStateClaims names the user who started a link, signed, so the public callback never takes that from a cookie.
type linkStateClaims struct {
	UserID string `json:"uid"`
	// SessionID is the session the link started from: signed out since, whoever held it links nothing more.
	SessionID string   `json:"s"`
	Provider  Provider `json:"p"`
	Nonce     string   `json:"n"`
	Exp       int64    `json:"exp"`
	// Return is the page the callback lands on, checked by validLinkReturn when the link starts.
	Return string `json:"r,omitempty"`
}

// defaultLinkReturn is where a link lands back when its start named no page: Profile, where links are made.
const defaultLinkReturn = "/settings/profile"

// linkReturnPages are the only pages a link may land back on, so the public callback can never redirect off the app.
var linkReturnPages = []string{defaultLinkReturn, "/wizard/welcome"}

// validLinkReturn reports whether returnTo is a path on this origin naming one of linkReturnPages, with any query.
func validLinkReturn(returnTo string) bool {
	if !strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//") || strings.ContainsAny(returnTo, "\\#\r\n\t") {
		return false
	}
	u, err := url.Parse(returnTo)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return false
	}
	return slices.Contains(linkReturnPages, u.Path)
}

// IsLinkState reports whether an OAuth callback state was minted by StartIdentityLink.
func IsLinkState(state string) bool {
	return strings.HasPrefix(state, linkStatePrefix)
}

func (s *Service) signLinkState(ses *Session, provider Provider, returnTo string) (string, error) {
	nonce, err := s.NewState()
	if err != nil {
		return "", err
	}
	claims := linkStateClaims{UserID: ses.UserID, SessionID: ses.ID, Provider: provider, Nonce: nonce, Exp: s.cfg.Now().Add(stateMaxAge).Unix(), Return: returnTo}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("sign link state: %w", err)
	}
	enc := base64.RawURLEncoding.EncodeToString(payload)
	return linkStatePrefix + enc + "." + s.mac(linkStateMACLabel+enc), nil
}

func (s *Service) verifyLinkState(state string, provider Provider) (linkStateClaims, error) {
	invalid := fmt.Errorf("%w: link state is not valid", apperrs.ErrUnauthorized)
	enc, sig, ok := strings.Cut(strings.TrimPrefix(state, linkStatePrefix), ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.mac(linkStateMACLabel+enc))) {
		return linkStateClaims{}, invalid
	}
	payload, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return linkStateClaims{}, invalid
	}
	var claims linkStateClaims
	if err := json.Unmarshal(payload, &claims); err != nil || claims.UserID == "" || claims.Provider != provider {
		return linkStateClaims{}, invalid
	}
	if s.cfg.Now().Unix() >= claims.Exp {
		return linkStateClaims{}, fmt.Errorf("%w: the link expired, start it again", apperrs.ErrUnauthorized)
	}
	return claims, nil
}

// LinkReturn is the page a link's callback lands on: the one its start named, else Profile, which also takes a state
// that fails to verify, since only a verified state's page was checked.
func (s *Service) LinkReturn(state string, provider Provider) string {
	claims, err := s.verifyLinkState(state, provider)
	if err != nil || claims.Return == "" {
		return defaultLinkReturn
	}
	return claims.Return
}

// SignInProviders is the composition root's read for the Team list, which checks who may see each account itself.
func (s *Service) SignInProviders(ctx context.Context) (map[string][]Identity, error) {
	providers, err := s.cfg.Users.ListIdentityProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("sign-in providers: %w", err)
	}
	return providers, nil
}

// ListIdentities returns the caller's sign-in accounts, oldest first.
func (s *Service) ListIdentities(ctx context.Context, userID string) ([]Identity, error) {
	identities, err := s.cfg.Users.ListIdentities(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	return identities, nil
}

func (s *Service) firstIdentity(ctx context.Context, userID string) (Identity, error) {
	identities, err := s.ListIdentities(ctx, userID)
	if err != nil {
		return Identity{}, err
	}
	if len(identities) == 0 {
		return Identity{}, fmt.Errorf("%w: account has no sign-in identity", apperrs.ErrUnauthorized)
	}
	return identities[0], nil
}

// StartIdentityLink runs provider's OAuth in link mode for the person signed in on ses: the authorize URL plus the signed
// state naming them and, when returnTo is set, the page to land back on.
func (s *Service) StartIdentityLink(ctx context.Context, ses *Session, provider Provider, returnTo string) (authorizeURL, state string, err error) {
	if _, ok := signInProviders[provider]; !ok {
		return "", "", fmt.Errorf("%w: unknown sign-in provider %q", apperrs.ErrInvalid, provider)
	}
	if returnTo != "" && !validLinkReturn(returnTo) {
		return "", "", fmt.Errorf("%w: return_to must be Profile or the Welcome wizard on this app", apperrs.ErrInvalid)
	}
	state, err = s.signLinkState(ses, provider, returnTo)
	if err != nil {
		return "", "", err
	}
	authorizeURL, err = s.AuthorizeURLFor(ctx, provider, state)
	if err != nil {
		return "", "", err
	}
	return authorizeURL, state, nil
}

// stillSignedIn refuses a link whose session was signed out since it started.
func (s *Service) stillSignedIn(ctx context.Context, userID, sessionID string) error {
	sessions, err := s.cfg.Sessions.ListSessionsByUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("list sessions: %w", err)
	}
	if !slices.ContainsFunc(sessions, func(ses Session) bool { return ses.ID == sessionID }) {
		return fmt.Errorf("%w: the session this link started from was signed out", apperrs.ErrUnauthorized)
	}
	return nil
}

// CompleteIdentityLink attaches the provider account behind code to the user the link state names, while the session it
// started from is still signed in.
func (s *Service) CompleteIdentityLink(ctx context.Context, provider Provider, state, code string) error {
	claims, err := s.verifyLinkState(state, provider)
	if err != nil {
		return err
	}
	userID := claims.UserID
	user, err := s.cfg.Users.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user %s: %w", userID, err)
	}
	if !accountIsActive(user.AccountStatus) {
		return fmt.Errorf("%w: account is not active", apperrs.ErrUnauthorized)
	}
	if err := s.stillSignedIn(ctx, userID, claims.SessionID); err != nil {
		return err
	}
	client, err := s.providerClient(ctx, provider)
	if err != nil {
		return err
	}
	grant, err := s.exchangeCode(ctx, provider, client, code)
	if err != nil {
		return err
	}
	pu, err := client.FetchUser(ctx, grant.AccessToken)
	if err != nil {
		return err
	}
	// Again, since the provider takes its time to answer.
	if err := s.stillSignedIn(ctx, userID, claims.SessionID); err != nil {
		return err
	}
	if provider == ProviderGitHub {
		owned, err := s.ownsIdentity(ctx, user.ID, pu.ID)
		if err != nil {
			return err
		}
		if owned {
			return s.keepGitHubLink(ctx, user.ID, grant)
		}
	}
	identity := providerIdentity(user.ID, provider, pu)
	identity.CreatedAt = s.cfg.Now()
	if err := s.cfg.Users.LinkIdentity(ctx, identity, identityEvent(TopicIdentityLinked, *identity)); err != nil {
		return fmt.Errorf("link %s identity: %w", provider, err)
	}
	if provider != ProviderGitHub {
		return nil
	}
	return s.keepGitHubLink(ctx, user.ID, grant)
}

// ownsIdentity reports a GitHub account already linked to userID, which Connect GitHub reconnects instead of linking.
func (s *Service) ownsIdentity(ctx context.Context, userID, githubUserID string) (bool, error) {
	owner, err := s.cfg.Users.GetUserByProvider(ctx, ProviderGitHub, githubUserID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find who the GitHub account belongs to: %w", err)
	}
	return owner.ID == userID, nil
}

// UnlinkIdentity detaches one of the caller's sign-in accounts; the store refuses the last one.
func (s *Service) UnlinkIdentity(ctx context.Context, userID string, provider Provider) error {
	identities, err := s.ListIdentities(ctx, userID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(identities, func(id Identity) bool { return id.Provider == provider })
	if i < 0 {
		return fmt.Errorf("%w: no %s account is linked", apperrs.ErrNotFound, provider)
	}
	if err := s.cfg.Users.UnlinkIdentity(ctx, userID, provider, identityEvent(TopicIdentityUnlinked, identities[i])); err != nil {
		return fmt.Errorf("unlink %s identity: %w", provider, err)
	}
	if provider != ProviderGitHub {
		return nil
	}
	return s.DisconnectGitHub(ctx, userID)
}

func identityEvent(topic string, id Identity) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: IdentityChangedEvent{UserID: id.UserID, Provider: id.Provider, Login: id.Login}}
}
