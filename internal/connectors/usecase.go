package connectors

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Gate is the permission check connecting and reading connectors passes; each connector is its own instance area, so a
// caller needs the action in any workspace they belong to or by that connector's rules (ADR 0087, ADR 0148).
type Gate interface {
	RequireArea(ctx context.Context, area string, action permissions.Action) error
	// HoldsArea answers the same check for a named user, for a use-case that is handed its caller.
	HoldsArea(ctx context.Context, userID, area string, action permissions.Action) (bool, error)
}

// SettingsReader is the consumer-side view of the instance settings this package needs (ADR 0017).
type SettingsReader interface {
	GetInstanceURL(ctx context.Context) (string, error)
}

// Config wires the connectors use-cases.
type Config struct {
	// Store persists connector credentials, encrypted at rest.
	Store CredentialsStore
	// AppConfigStore persists each connector's app-level OAuth registration (CN3a); nil disables SetAppConfig.
	AppConfigStore AppConfigStore
	// Gate checks connector reads and writes; nil lets only the server's own calls through.
	Gate Gate
	// Active says whether an account may still act; nil completes no provider sign-in.
	Active func(ctx context.Context, userID string) (bool, error)
	// Settings resolves the SPA's URL for the post-OAuth redirect; the provider's API host may not be browser-reachable.
	Settings SettingsReader
	// Registry overrides the package's static Registry() for tests.
	Registry []Connector
	// Managers lists the secrets managers the server holds a token for and their states; nil lists none.
	Managers ManagerLister
	// Secrets resolves stored secrets that are references; nil takes every stored value as it is.
	Secrets SecretValues
	// Now is overridable for tests.
	Now func() time.Time
}

// Service is the connectors use-case layer: OAuth connect/disconnect and status for every registry entry.
type Service struct {
	store          CredentialsStore
	appConfigStore AppConfigStore
	gate           Gate
	active         func(ctx context.Context, userID string) (bool, error)
	signIns        signIns
	settings       SettingsReader
	managers       ManagerLister
	secrets        SecretValues
	registry       map[string]Connector
	now            func() time.Time
	// changing has a connector's credential, or its app, changed one change after the other: each saves it whole.
	changing turns.Turns
}

// NewService wires the connectors use-cases.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	regs := cfg.Registry
	if regs == nil {
		regs = Registry()
	}
	byID := make(map[string]Connector, len(regs))
	for _, c := range regs {
		byID[c.ID] = c
	}
	return &Service{
		store:          cfg.Store,
		appConfigStore: cfg.AppConfigStore,
		gate:           cfg.Gate,
		active:         cfg.Active,
		settings:       cfg.Settings,
		managers:       cfg.Managers,
		secrets:        cfg.Secrets,
		registry:       byID,
		now:            cfg.Now,
	}
}

func (s *Service) require(ctx context.Context, connectorID string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireArea(ctx, permissions.ConnectorAreaKey(connectorID), action)
}

// ErrChangeOnOwnDevice refuses changing or checking a connector's credentials to anything but a person on their own device:
// they name the servers this instance trusts and hands its secrets to.
var ErrChangeOnOwnDevice = fmt.Errorf("%w: change a connector in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// onOwnDevice is asked by every use-case that changes a connector. It is a question and not the proof type (ADR 0309),
// since first-run setup saves the Cloudflare token before there is a person: a setup pass attaches no actor.
func onOwnDevice(ctx context.Context) error {
	a, someone := identity.ActorFromCtx(ctx)
	if someone && (!a.OnOwnDevice() || len(a.Projects) > 0) {
		return ErrChangeOnOwnDevice
	}
	return nil
}

func (s *Service) requireChange(ctx context.Context, connectorID string) error {
	if err := onOwnDevice(ctx); err != nil {
		return err
	}
	return s.require(ctx, connectorID, permissions.ConnectorsWrite)
}

// Areas is each connector's instance area, which carries its rules.
func Areas(regs []Connector) []permissions.InstanceArea {
	out := make([]permissions.InstanceArea, 0, len(regs))
	for _, c := range regs {
		out = append(out, permissions.ConnectorArea(c.ID, c.Name))
	}
	return out
}

// InstanceURL returns the SPA-facing base URL, or "" when unreadable, so the callback falls back to the request host.
func (s *Service) InstanceURL(ctx context.Context) string {
	if s.settings == nil {
		return ""
	}
	u, err := s.settings.GetInstanceURL(ctx)
	if err != nil {
		return ""
	}
	return strings.TrimRight(u, "/")
}

// secureInstance is whether the instance's address is https, and so when it cannot be read: a cookie the browser drops on plain
// http costs one more try, one sent in the clear cannot be taken back.
func (s *Service) secureInstance(ctx context.Context) bool {
	if s.settings == nil {
		return false
	}
	u, err := s.settings.GetInstanceURL(ctx)
	return err != nil || strings.HasPrefix(strings.ToLower(u), "https://")
}

// ConnectorStatus is one registry entry plus its connection state, what the frontend renders as a connector card.
type ConnectorStatus struct {
	Connector Connector        `json:"connector"`
	Status    CredentialStatus `json:"status"`
	// Available means a live OAuth implementation is wired up, regardless of Status.Configured; false is "coming soon".
	Available bool `json:"available"`
	// AppConfigured means the OAuth app registration (CN3a) is stored, so Connect can actually start the consent flow.
	AppConfigured bool `json:"app_configured"`
}

// List returns each registry entry the caller may read with its current CredentialStatus, zero-valued for connectors
// never connected; reading none is forbidden.
func (s *Service) List(ctx context.Context) ([]ConnectorStatus, error) {
	regs := make([]Connector, 0, len(s.registry))
	for _, c := range s.registry {
		regs = append(regs, c)
	}
	sort.Slice(regs, func(i, j int) bool { return regs[i].ID < regs[j].ID })

	out := make([]ConnectorStatus, 0, len(regs))
	var refused error
	for _, c := range regs {
		if err := s.require(ctx, c.ID, permissions.ConnectorsRead); err != nil {
			if !permissions.Refused(err) {
				return nil, err
			}
			refused = err
			continue
		}
		available := c.OAuth != nil || len(c.Manual) > 0
		appConfigured := false
		if c.OAuth != nil {
			var err error
			if appConfigured, err = c.OAuth.Configured(ctx); err != nil {
				return nil, err
			}
		}
		cred, err := s.store.GetCredentials(ctx, c.ID)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return nil, fmt.Errorf("get credentials %s: %w", c.ID, err)
		}
		status := cred.Status()
		status.Secret = s.connectorProblem(ctx, c, cred)
		out = append(out, ConnectorStatus{Connector: c, Status: status, Available: available, AppConfigured: appConfigured})
	}
	if len(out) == 0 && refused != nil {
		return nil, refused
	}
	return out, nil
}

// AuthorizeURL builds the provider consent URL for connectorID and a CSRF state token.
func (s *Service) AuthorizeURL(ctx context.Context, connectorID, state string) (string, error) {
	if err := s.requireChange(ctx, connectorID); err != nil {
		return "", err
	}
	c, err := s.get(connectorID)
	if err != nil {
		return "", err
	}
	// Without this, the client renders a consent URL that 404s at the provider instead of telling the SPA what's missing.
	configured, err := c.OAuth.Configured(ctx)
	if err != nil {
		return "", err
	}
	if !configured {
		return "", fmt.Errorf("%w: %s app is not configured — someone holding connectors:write has to set up its app (client ID and secret) first", apperrs.ErrInvalid, c.Name)
	}
	return c.OAuth.AuthorizeURL(state), nil
}

// StartOAuth begins userID's sign-in at connectorID's provider.
func (s *Service) StartOAuth(ctx context.Context, connectorID, userID string) (OAuthStart, error) {
	state, err := newNonce()
	if err != nil {
		return OAuthStart{}, err
	}
	target, err := s.AuthorizeURL(ctx, connectorID, state)
	if err != nil {
		return OAuthStart{}, err
	}
	s.await(state, connectorID, userID, signInTTL)
	return OAuthStart{URL: target, State: state, Life: signInTTL}, nil
}

func (s *Service) await(state, connectorID, userID string, life time.Duration) {
	now := s.now()
	s.signIns.add(state, signIn{connectorID: connectorID, userID: userID, started: now, expires: now.Add(life)}, now)
}

// CompleteOAuth ends the sign-in state names: it exchanges the code and stores the tokens as the connector's credential,
// attributed to whoever started it, who must still be active and hold connectors:write. When the app is authorized but
// not installed, it returns the install page to go to next, under a new state for the same person.
func (s *Service) CompleteOAuth(ctx context.Context, connectorID, state, code string) (*OAuthStart, error) {
	in, err := s.signIns.take(state, connectorID, s.now())
	if err != nil {
		return nil, err
	}
	c, err := s.get(connectorID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(code) == "" {
		return nil, errNoCode
	}
	if err := s.requireStarter(ctx, in); err != nil {
		return nil, err
	}
	ts, err := c.OAuth.Exchange(ctx, code)
	if err != nil {
		return s.toInstall(in, fmt.Errorf("exchange %s oauth code: %w", connectorID, err))
	}
	defer s.changing.Take(connectorID)()
	now := s.now().UTC()
	return nil, s.store.SaveCredentials(ctx, Credentials{
		ConnectorID:  connectorID,
		AccessToken:  ts.AccessToken,
		RefreshToken: ts.RefreshToken,
		ExpiresAt:    now.Add(ts.ExpiresIn),
		ConnectedBy:  in.userID,
		ConnectedAt:  now,
	}, changed(connectorID))
}

// requireStarter checks whoever started a sign-in as they are now, since time passes at the provider.
func (s *Service) requireStarter(ctx context.Context, in signIn) error {
	if s.active == nil {
		return fmt.Errorf("%w: no account check wired", apperrs.ErrForbidden)
	}
	active, err := s.active(ctx, in.userID)
	if err != nil {
		return fmt.Errorf("check account: %w", err)
	}
	if !active {
		return fmt.Errorf("%w: account is not active", apperrs.ErrForbidden)
	}
	return s.requireAppWriter(ctx, in.userID, in.connectorID)
}

// toInstall turns a not-installed exchange into the install page, whose redirect lands on the same callback; any other
// error stays as it is.
func (s *Service) toInstall(in signIn, exchangeErr error) (*OAuthStart, error) {
	var notInstalled *NotInstalledError
	if !errors.As(exchangeErr, &notInstalled) || notInstalled.InstallURL == "" {
		return nil, exchangeErr
	}
	u, err := url.Parse(notInstalled.InstallURL)
	if err != nil {
		return nil, exchangeErr
	}
	state, err := newNonce()
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("state", state)
	u.RawQuery = q.Encode()
	s.await(state, in.connectorID, in.userID, installTTL)
	return &OAuthStart{URL: u.String(), State: state, Life: installTTL}, nil
}

// Disconnect revokes and deletes the stored credential; the local row is deleted even if provider revocation fails.
func (s *Service) Disconnect(ctx context.Context, connectorID string) error {
	if err := s.requireChange(ctx, connectorID); err != nil {
		return err
	}
	c, ok := s.registry[connectorID]
	if !ok {
		return fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	defer s.changing.Take(connectorID)()
	cred, err := s.store.GetCredentials(ctx, connectorID)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("get credentials %s: %w", connectorID, err)
	}
	if c.OAuth != nil {
		if err := c.OAuth.Revoke(ctx, cred.AccessToken); err != nil {
			logging.FromCtx(ctx).Warn("connector disconnected, but its token still works at the provider until revoked there",
				"connector", connectorID, "error", err)
		}
	}
	if err := s.store.DeleteCredentials(ctx, connectorID, changed(connectorID)); err != nil {
		return fmt.Errorf("delete credentials %s: %w", connectorID, err)
	}
	return nil
}

// checkManual trims and requires every declared field, then runs the connector's live Verify; nothing is stored here.
func (s *Service) checkManual(ctx context.Context, connectorID string, fields map[string]string) (map[string]string, error) {
	c, ok := s.registry[connectorID]
	if !ok {
		return nil, fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	if len(c.Manual) == 0 {
		return nil, fmt.Errorf("%w: %s has no manual credential fields", apperrs.ErrInvalid, connectorID)
	}
	clean := make(map[string]string, len(c.Manual))
	for _, f := range c.Manual {
		v := strings.TrimSpace(fields[f.Key])
		if v == "" {
			return nil, fmt.Errorf("%w: %s is required", apperrs.ErrInvalid, f.Label)
		}
		if f.Secret {
			if err := secretref.Check(f.Label, v); err != nil {
				return nil, err
			}
		}
		clean[f.Key] = v
	}
	if c.Verify == nil {
		return nil, fmt.Errorf("%w: %s has no verifier wired, cannot confirm the credential works", apperrs.ErrInvalid, c.Name)
	}
	live, err := s.liveFields(ctx, c, clean, s.read)
	if err != nil {
		return nil, err
	}
	if err := c.Verify.Verify(ctx, live); err != nil {
		return nil, asInvalid(err)
	}
	return clean, nil
}

// VerifyManualCredentials runs the live provider check without storing, so the UI can show a green light before Confirm.
func (s *Service) VerifyManualCredentials(ctx context.Context, connectorID string, fields map[string]string) error {
	if err := s.requireChange(ctx, connectorID); err != nil {
		return err
	}
	_, err := s.checkManual(ctx, connectorID, fields)
	return err
}

// VerifyManualCheck runs one named permission check, so the dialog can fan the checks out in parallel and tick each row.
func (s *Service) VerifyManualCheck(ctx context.Context, connectorID string, fields map[string]string, key string) (string, error) {
	if err := s.requireChange(ctx, connectorID); err != nil {
		return "", err
	}
	c, ok := s.registry[connectorID]
	if !ok {
		return "", fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	if !slices.ContainsFunc(c.Checks, func(ch CredentialCheck) bool { return ch.Key == key }) {
		return "", fmt.Errorf("%w: %s has no check %q", apperrs.ErrInvalid, connectorID, key)
	}
	cv, ok := c.Verify.(CheckVerifier)
	if !ok {
		return "", fmt.Errorf("%w: %s cannot verify checks one at a time", apperrs.ErrInvalid, c.Name)
	}
	clean := make(map[string]string, len(c.Manual))
	for _, f := range c.Manual {
		v := strings.TrimSpace(fields[f.Key])
		if v == "" {
			return "", fmt.Errorf("%w: %s is required", apperrs.ErrInvalid, f.Label)
		}
		clean[f.Key] = v
	}
	live, err := s.liveFields(ctx, c, clean, s.value)
	if err != nil {
		return "", err
	}
	detail, err := cv.VerifyCheck(ctx, live, key)
	if err != nil {
		return "", asInvalid(err)
	}
	return detail, nil
}

// asInvalid surfaces a provider's verdict as bad input without stacking a second "invalid:" prefix on one it already carries.
func asInvalid(err error) error {
	if errors.Is(err, apperrs.ErrInvalid) {
		return err
	}
	return fmt.Errorf("%w: %v", apperrs.ErrInvalid, err)
}

// SaveManualCredentials verifies again and stores, so a save can never bypass the live check.
func (s *Service) SaveManualCredentials(ctx context.Context, connectorID, userID string, fields map[string]string) (CredentialStatus, error) {
	if err := s.requireChange(ctx, connectorID); err != nil {
		return CredentialStatus{}, err
	}
	defer s.changing.Take(connectorID)()
	return s.saveManual(ctx, connectorID, userID, fields)
}

func (s *Service) saveManual(ctx context.Context, connectorID, userID string, fields map[string]string) (CredentialStatus, error) {
	clean, err := s.checkManual(ctx, connectorID, fields)
	if err != nil {
		return CredentialStatus{}, err
	}
	now := s.now().UTC()
	cred := Credentials{ConnectorID: connectorID, ManualFields: clean, ConnectedBy: userID, ConnectedAt: now}
	if err := s.store.SaveCredentials(ctx, cred, changed(connectorID)); err != nil {
		return CredentialStatus{}, fmt.Errorf("save manual credentials %s: %w", connectorID, err)
	}
	return cred.Status(), nil
}

// PatchManualCredentials saves fields over the stored ones, so a change that leaves the secret out keeps the stored
// secret, or its reference, as it is.
func (s *Service) PatchManualCredentials(ctx context.Context, connectorID, userID string, fields map[string]string) (CredentialStatus, error) {
	if err := s.requireChange(ctx, connectorID); err != nil {
		return CredentialStatus{}, err
	}
	defer s.changing.Take(connectorID)()
	cred, err := s.store.GetCredentials(ctx, connectorID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return CredentialStatus{}, fmt.Errorf("get credentials %s: %w", connectorID, err)
	}
	merged := maps.Clone(cred.ManualFields)
	if merged == nil {
		merged = map[string]string{}
	}
	maps.Copy(merged, fields)
	return s.saveManual(ctx, connectorID, userID, merged)
}

// ManualCredentials returns stored manual field values, letting other domains reuse the same DB-backed credential.
func (s *Service) ManualCredentials(ctx context.Context, connectorID string) (map[string]string, error) {
	cred, err := s.store.GetCredentials(ctx, connectorID)
	if err != nil {
		return nil, fmt.Errorf("get credentials %s: %w", connectorID, err)
	}
	if len(cred.ManualFields) == 0 {
		return nil, fmt.Errorf("%w: %s manual credentials not configured", apperrs.ErrNotFound, connectorID)
	}
	return s.liveFields(ctx, s.registry[connectorID], cred.ManualFields, s.value)
}

// SetAppConfig stores an app-level OAuth registration (CN3a); a person holding connectors:write sets it, since it
// rotates an instance-wide credential.
func (s *Service) SetAppConfig(ctx context.Context, userID, connectorID, clientID, clientSecret, baseURL, appSlug string) (AppConfigStatus, error) {
	if err := s.requireAppWriter(ctx, userID, connectorID); err != nil {
		return AppConfigStatus{}, err
	}
	if _, ok := s.registry[connectorID]; !ok {
		return AppConfigStatus{}, fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	if strings.TrimSpace(clientID) == "" {
		return AppConfigStatus{}, fmt.Errorf("%w: client_id is required", apperrs.ErrInvalid)
	}
	if s.appConfigStore == nil {
		return AppConfigStatus{}, fmt.Errorf("%w: app config store is not configured", apperrs.ErrForbidden)
	}
	if err := secretref.Check("client_secret", strings.TrimSpace(clientSecret)); err != nil {
		return AppConfigStatus{}, err
	}
	defer s.changing.Take("app " + connectorID)()
	// Editing the slug or client ID keeps the stored secret, which is never sent back to be re-entered.
	if strings.TrimSpace(clientSecret) == "" {
		existing, err := s.appConfigStore.GetAppConfig(ctx, connectorID)
		if err != nil {
			return AppConfigStatus{}, fmt.Errorf("get app config %s: %w", connectorID, err)
		}
		if !existing.Configured() {
			return AppConfigStatus{}, fmt.Errorf("%w: client_secret is required", apperrs.ErrInvalid)
		}
		clientSecret = existing.ClientSecret
	}
	cfg := AppConfig{ConnectorID: connectorID, ClientID: clientID, ClientSecret: clientSecret, BaseURL: baseURL, AppSlug: appSlug}
	if v, ok := s.registry[connectorID].OAuth.(AppVerifier); ok {
		live, err := resolveApp(ctx, s.read, cfg)
		if err != nil {
			return AppConfigStatus{}, refuse("client_secret", err)
		}
		if err := v.VerifyApp(ctx, live); err != nil {
			return AppConfigStatus{}, err
		}
	}
	if err := s.appConfigStore.SetAppConfig(ctx, cfg, changed(connectorID)); err != nil {
		return AppConfigStatus{}, fmt.Errorf("save app config %s: %w", connectorID, err)
	}
	return cfg.Status(), nil
}

// requireAppWriter checks userID, on their own device, holds connectors:write on connectorID, what changing an instance-wide app credential
// takes.
func (s *Service) requireAppWriter(ctx context.Context, userID, connectorID string) error {
	if err := onOwnDevice(ctx); err != nil {
		return err
	}
	if userID == "" {
		return apperrs.ErrUnauthorized
	}
	if s.gate == nil {
		return fmt.Errorf("%w: no permission gate wired", apperrs.ErrForbidden)
	}
	held, err := s.gate.HoldsArea(ctx, userID, permissions.ConnectorAreaKey(connectorID), permissions.ConnectorsWrite)
	if err != nil {
		return fmt.Errorf("check %s: %w", permissions.ConnectorsWrite, err)
	}
	if !held {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, permissions.ConnectorsWrite)
	}
	return nil
}

// keyTarget is the registered app a private key change applies to, once userID may change it.
func (s *Service) keyTarget(ctx context.Context, userID, connectorID string) (AppConfig, AppKeyVerifier, error) {
	if err := s.requireAppWriter(ctx, userID, connectorID); err != nil {
		return AppConfig{}, nil, err
	}
	c, ok := s.registry[connectorID]
	if !ok {
		return AppConfig{}, nil, fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	v, ok := c.OAuth.(AppKeyVerifier)
	if !ok || s.appConfigStore == nil {
		return AppConfig{}, nil, fmt.Errorf("%w: %s takes no private key", apperrs.ErrInvalid, connectorID)
	}
	cfg, err := s.appConfigStore.GetAppConfig(ctx, connectorID)
	if err != nil {
		return AppConfig{}, nil, fmt.Errorf("get app config %s: %w", connectorID, err)
	}
	if !cfg.Configured() {
		return AppConfig{}, nil, fmt.Errorf("%w: register the %s app before adding its private key", apperrs.ErrInvalid, c.Name)
	}
	return cfg, v, nil
}

// VerifyPrivateKey checks with GitHub that privateKey signs as the registered App, storing nothing.
func (s *Service) VerifyPrivateKey(ctx context.Context, userID, connectorID, privateKey string) error {
	cfg, v, err := s.keyTarget(ctx, userID, connectorID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(privateKey) == "" {
		return fmt.Errorf("%w: private_key is required", apperrs.ErrInvalid)
	}
	if err := secretref.Check("private_key", strings.TrimSpace(privateKey)); err != nil {
		return err
	}
	live, err := resolveApp(ctx, s.value, cfg)
	if err != nil {
		return refuse("client_secret", err)
	}
	key, err := s.read(ctx, strings.TrimSpace(privateKey))
	if err != nil {
		return refuse("private_key", err)
	}
	if err := v.VerifyKey(ctx, live, key); err != nil {
		return asInvalid(err)
	}
	return nil
}

// SetPrivateKey checks privateKey with GitHub and stores it, so Nexul reads GitHub as the App (ADR 0144).
func (s *Service) SetPrivateKey(ctx context.Context, userID, connectorID, privateKey string) (AppConfigStatus, error) {
	if err := s.VerifyPrivateKey(ctx, userID, connectorID, privateKey); err != nil {
		return AppConfigStatus{}, err
	}
	return s.storePrivateKey(ctx, connectorID, strings.TrimSpace(privateKey))
}

// RemovePrivateKey forgets the private key, so Nexul reads GitHub as the connected account again.
func (s *Service) RemovePrivateKey(ctx context.Context, userID, connectorID string) (AppConfigStatus, error) {
	if _, _, err := s.keyTarget(ctx, userID, connectorID); err != nil {
		return AppConfigStatus{}, err
	}
	return s.storePrivateKey(ctx, connectorID, "")
}

func (s *Service) storePrivateKey(ctx context.Context, connectorID, privateKey string) (AppConfigStatus, error) {
	if err := s.appConfigStore.SetPrivateKey(ctx, connectorID, privateKey, changed(connectorID)); err != nil {
		return AppConfigStatus{}, fmt.Errorf("save private key %s: %w", connectorID, err)
	}
	return s.appConfigStatus(ctx, connectorID)
}

// AppConfigStatus returns connectorID's app registration without its secret, to whoever may read or change the connector.
// Anyone else is told only whether GitHub has an App and where its public page is, which people install it on their own account from.
func (s *Service) AppConfigStatus(ctx context.Context, connectorID string) (AppConfigStatus, error) {
	if _, ok := s.registry[connectorID]; !ok {
		return AppConfigStatus{}, fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	refused := s.require(ctx, connectorID, permissions.ConnectorsRead)
	if permissions.Refused(refused) {
		refused = s.require(ctx, connectorID, permissions.ConnectorsWrite)
	}
	if refused != nil && (connectorID != "github" || !permissions.Refused(refused)) {
		return AppConfigStatus{}, refused
	}
	st, err := s.appConfigStatus(ctx, connectorID)
	if err != nil || refused == nil {
		return st, err
	}
	return AppConfigStatus{Configured: st.Configured, BaseURL: st.BaseURL, AppSlug: st.AppSlug}, nil
}

func (s *Service) appConfigStatus(ctx context.Context, connectorID string) (AppConfigStatus, error) {
	if s.appConfigStore == nil {
		return AppConfigStatus{}, nil
	}
	cfg, err := s.appConfigStore.GetAppConfig(ctx, connectorID)
	if err != nil {
		return AppConfigStatus{}, fmt.Errorf("get app config %s: %w", connectorID, err)
	}
	return cfg.Status(), nil
}

// manualTokenField is the manual credential key that stands in for an OAuth access token on connectors carrying both.
const manualTokenField = "api_token"

// AccessToken returns a live bearer token for connectorID: a manual api_token as-is, else the OAuth token refreshed if expired.
func (s *Service) AccessToken(ctx context.Context, connectorID string) (string, error) {
	c, err := s.get(connectorID)
	if err != nil {
		return "", err
	}
	cred, err := s.store.GetCredentials(ctx, connectorID)
	if err != nil {
		return "", fmt.Errorf("get credentials %s: %w", connectorID, err)
	}
	if tok := cred.ManualFields[manualTokenField]; tok != "" {
		return s.value(ctx, tok)
	}
	if cred.ExpiresAt.After(s.now().UTC()) || cred.RefreshToken == "" {
		return cred.AccessToken, nil
	}
	return s.refreshed(ctx, c)
}

// refreshLimit bounds a refresh, which outlives the request that asked for it.
const refreshLimit = 30 * time.Second

// refreshed is c's access token after a refresh, by this caller or one before it: a provider takes a refresh token once.
func (s *Service) refreshed(ctx context.Context, c Connector) (string, error) {
	connectorID := c.ID
	defer s.changing.Take(connectorID)()
	cred, err := s.store.GetCredentials(ctx, connectorID)
	if err != nil {
		return "", fmt.Errorf("get credentials %s: %w", connectorID, err)
	}
	if cred.ExpiresAt.After(s.now().UTC()) || cred.RefreshToken == "" {
		return cred.AccessToken, nil
	}
	// The provider ends the old refresh token with its answer, so the new one is kept also when the caller is gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshLimit)
	defer cancel()
	ts, err := c.OAuth.Refresh(ctx, cred.RefreshToken)
	if err != nil {
		return "", fmt.Errorf("refresh %s oauth token: %w", connectorID, err)
	}
	now := s.now().UTC()
	cred.AccessToken = ts.AccessToken
	cred.RefreshToken = ts.RefreshToken
	cred.ExpiresAt = now.Add(ts.ExpiresIn)
	if err := s.store.SaveCredentials(ctx, cred); err != nil {
		return "", fmt.Errorf("save refreshed credentials %s: %w", connectorID, err)
	}
	return cred.AccessToken, nil
}

// get looks up connectorID, erroring when unknown or not yet OAuth-connectable.
func (s *Service) get(connectorID string) (Connector, error) {
	c, ok := s.registry[connectorID]
	if !ok {
		return Connector{}, fmt.Errorf("%w: unknown connector %q", apperrs.ErrNotFound, connectorID)
	}
	if c.OAuth == nil {
		return Connector{}, fmt.Errorf("%w: %s is not connectable yet (coming soon)", apperrs.ErrInvalid, connectorID)
	}
	return c, nil
}

// ManagerLister is the consumer-side view of the server's secrets managers (ADR 0017).
type ManagerLister interface {
	States() []secretref.ManagerState
}

// Managers lists each secrets manager the server holds a token for with its state, for anyone who may read any
// connector; a manager's state says nothing about which connectors use it.
func (s *Service) Managers(ctx context.Context) ([]secretref.ManagerState, error) {
	var refused error
	for id := range s.registry {
		err := s.require(ctx, id, permissions.ConnectorsRead)
		if err == nil {
			return s.listManagers(), nil
		}
		if !permissions.Refused(err) {
			return nil, err
		}
		refused = err
	}
	return nil, refused
}

func (s *Service) listManagers() []secretref.ManagerState {
	if s.managers == nil {
		return []secretref.ManagerState{}
	}
	return s.managers.States()
}

// liveFields copies fields with every secret one resolved through resolve, for a call that uses it; the stored map is
// left as it is.
func (s *Service) liveFields(ctx context.Context, c Connector, fields map[string]string, resolve func(context.Context, string) (string, error)) (map[string]string, error) {
	live := maps.Clone(fields)
	for _, f := range c.Manual {
		if !f.Secret {
			continue
		}
		v, err := resolve(ctx, fields[f.Key])
		if err != nil {
			return nil, refuse(f.Label, err)
		}
		live[f.Key] = v
	}
	return live, nil
}

// storedSecrets is every secret c's stored credential and app registration hold, references or literals.
func (s *Service) storedSecrets(ctx context.Context, c Connector, cred Credentials) []string {
	stored := []string{cred.ManualFields[manualTokenField]}
	for _, f := range c.Manual {
		if f.Secret {
			stored = append(stored, cred.ManualFields[f.Key])
		}
	}
	if s.appConfigStore != nil && c.OAuth != nil {
		if app, err := s.appConfigStore.GetAppConfig(ctx, c.ID); err == nil {
			stored = append(stored, app.ClientSecret, app.PrivateKey)
		}
	}
	return stored
}

// connectorProblem is the first reference of c's stored credential or app registration that cannot be resolved now.
func (s *Service) connectorProblem(ctx context.Context, c Connector, cred Credentials) *SecretProblem {
	return s.firstProblem(ctx, s.storedSecrets(ctx, c, cred)...)
}
