package integrations

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// tokenPrefix marks a scoped token so the gateway tells it from a session token or PAT without verifying all three.
const tokenPrefix = "dit_"

// tokenTouchInterval bounds the last-used writes so an integration's burst of calls does not queue in the single write path.
const tokenTouchInterval = 5 * time.Minute

// PermissionGate answers whether a user holds an action in any workspace they belong to (ADR 0087); a
// consumer-side seam so this package never imports access (ADR 0017).
type PermissionGate interface {
	HoldsAnywhere(ctx context.Context, userID string, action permissions.Action) (bool, error)
}

// Config wires the integrations service.
type Config struct {
	Installs   InstallStore
	Tokens     TokenStore
	Subs       SubscriptionStore
	Deliveries DeliveryStore
	Schemas    SchemaStore
	Audit      AuditStore
	Retention  EventRetentionStore
	// ErrorRetention is how long an error group outlives its last event; zero keeps them.
	ErrorRetention time.Duration
	// DocTrashRetention is how long a doc waits in the trash before the sweep deletes it for good; zero keeps them.
	DocTrashRetention time.Duration
	Perms             PermissionGate
	Now               func() time.Time
	// Topics is every published topic, the only ones an install may subscribe to.
	Topics []string
	// Events reads an event again as its delivery is sent.
	Events EventSource
}

// Service's installs mint tokens; the authenticator gates the HTTP surface (ADR 0019).
type Service struct {
	cfg      Config
	audience Audience
	reads    eventbus.PayloadReader
}

// NewService wires the integrations use-cases.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{cfg: cfg}
}

// errIntegrationOnOwnDevice refuses installing an integration, which mints its token and names where events go, and
// subscribing it to more events, to anything but a person's own session.
var errIntegrationOnOwnDevice = fmt.Errorf("%w: install an integration or subscribe it to events in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Install mints a scoped token for a new install (ADR 0043), returning the raw token and webhook secret exactly once.
func (s *Service) Install(own identity.OwnDevice, createdBy, name string, tier TrustTier, webhookURL string, requested []Scope) (rawToken, webhookSecret string, install *Install, err error) {
	ctx := own.Context()
	if err := s.require(ctx, createdBy, permissions.IntegrationsWrite); err != nil {
		return "", "", nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", nil, fmt.Errorf("%w: install name is required", apperrs.ErrInvalid)
	}
	switch tier {
	case TrustVerified, TrustCommunity:
	default:
		return "", "", nil, fmt.Errorf("%w: trust tier must be verified or community", apperrs.ErrInvalid)
	}
	if webhookURL != "" {
		if err := validateWebhookURL(webhookURL); err != nil {
			return "", "", nil, err
		}
	}
	scopes, err := ParseScopes(scopeStrings(requested))
	if err != nil {
		return "", "", nil, err
	}
	effective := ExpandScopes(scopes)
	actor, _ := identity.ActorFromCtx(ctx)
	if lacked := actor.Lacks(scopeNames(effective)); lacked != "" {
		return "", "", nil, fmt.Errorf("%w: this token does not hold %s, so it cannot hand out a token that does", apperrs.ErrForbidden, lacked)
	}

	now := s.cfg.Now().UTC()
	secret := newWebhookSecret()
	install = &Install{
		ID:            ids.New(),
		Name:          name,
		TrustTier:     tier,
		WebhookURL:    strings.TrimRight(webhookURL, "/"),
		WebhookSecret: secret,
		Scopes:        effective,
		CreatedBy:     createdBy,
		CreatedAt:     now,
	}
	if err := s.cfg.Installs.Create(ctx, install); err != nil {
		return "", "", nil, fmt.Errorf("create install: %w", err)
	}
	raw := tokenPrefix + crypto.RandomToken(32)
	token := &IntegrationToken{
		ID:        ids.New(),
		InstallID: install.ID,
		TokenHash: crypto.Digest(raw),
		Prefix:    raw[len(raw)-6:],
		CreatedAt: now,
	}
	if err := s.cfg.Tokens.Create(ctx, token); err != nil {
		return "", "", nil, fmt.Errorf("create token: %w", err)
	}
	return raw, secret, install, nil
}

// ListInstalls returns all installs to a holder of integrations:read; installs are instance configuration.
func (s *Service) ListInstalls(ctx context.Context, actorID string) ([]*Install, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsRead); err != nil {
		return nil, err
	}
	installs, err := s.cfg.Installs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list installs: %w", err)
	}
	return installs, nil
}

// GetInstall returns one install by id (integrations:read).
func (s *Service) GetInstall(ctx context.Context, actorID, id string) (*Install, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsRead); err != nil {
		return nil, err
	}
	install, err := s.cfg.Installs.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get install %s: %w", id, err)
	}
	return install, nil
}

// RevokeInstall revokes an install immediately: its token stops authenticating and webhook fan-out skips it (ADR 0043).
func (s *Service) RevokeInstall(ctx context.Context, actorID, id string) error {
	if err := s.require(ctx, actorID, permissions.IntegrationsDelete); err != nil {
		return err
	}
	if err := s.cfg.Installs.Revoke(ctx, id); err != nil {
		return fmt.Errorf("revoke install %s: %w", id, err)
	}
	if err := s.cfg.Tokens.RevokeByInstall(ctx, id); err != nil {
		return fmt.Errorf("revoke install %s tokens: %w", id, err)
	}
	return nil
}

// AuthenticateToken resolves a raw scoped token to its install (ADR 0043); a revoked or unknown token is ErrUnauthorized.
func (s *Service) AuthenticateToken(ctx context.Context, raw string) (*Install, *IntegrationToken, error) {
	if !strings.HasPrefix(raw, tokenPrefix) {
		return nil, nil, apperrs.ErrUnauthorized
	}
	token, err := s.cfg.Tokens.GetByHash(ctx, crypto.Digest(raw))
	if err != nil {
		return nil, nil, apperrs.ErrUnauthorized
	}
	if token.RevokedAt != nil {
		return nil, nil, apperrs.ErrUnauthorized
	}
	install, err := s.cfg.Installs.GetByID(ctx, token.InstallID)
	if err != nil {
		return nil, nil, apperrs.ErrUnauthorized
	}
	if install.RevokedAt != nil {
		return nil, nil, apperrs.ErrUnauthorized
	}
	if token.LastUsedAt == nil || s.cfg.Now().Sub(*token.LastUsedAt) >= tokenTouchInterval {
		_ = s.cfg.Tokens.TouchLastUsed(ctx, token.ID) //nolint:errcheck // best-effort last-used stamp; a write failure must not reject an otherwise valid request
	}
	return install, token, nil
}

// Subscribe registers a webhook topic for an install (ADR 0043, per-topic v1).
func (s *Service) Subscribe(own identity.OwnDevice, actorID, installID, topic string) error {
	ctx := own.Context()
	if err := s.require(ctx, actorID, permissions.IntegrationsWrite); err != nil {
		return err
	}
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return fmt.Errorf("%w: topic is required", apperrs.ErrInvalid)
	}
	if !slices.Contains(s.cfg.Topics, topic) {
		return fmt.Errorf("%w: there is no event %q; did you mean %s? GET /api/events/catalog lists them all", apperrs.ErrInvalid, topic, strings.Join(nearest(topic, s.cfg.Topics), ", "))
	}
	if _, err := s.cfg.Installs.GetByID(ctx, installID); err != nil {
		return fmt.Errorf("get install %s: %w", installID, err)
	}
	if err := s.cfg.Subs.Add(ctx, Subscription{InstallID: installID, Topic: topic, CreatedAt: s.cfg.Now().UTC()}); err != nil {
		return fmt.Errorf("subscribe %s: %w", topic, err)
	}
	return nil
}

// nearest is the five topics that share most of their start and end with topic.
func nearest(topic string, topics []string) []string {
	shared := func(a, b string) int {
		n := 0
		for n < len(a) && n < len(b) && a[n] == b[n] {
			n++
		}
		for i, j := len(a)-1, len(b)-1; i >= n && j >= n && a[i] == b[j]; i, j = i-1, j-1 {
			n++
		}
		return n
	}
	near := slices.Clone(topics)
	slices.SortStableFunc(near, func(a, b string) int { return shared(topic, b) - shared(topic, a) })
	return near[:min(5, len(near))]
}

// Unsubscribe removes a webhook topic registration.
func (s *Service) Unsubscribe(ctx context.Context, actorID, installID, topic string) error {
	if err := s.require(ctx, actorID, permissions.IntegrationsWrite); err != nil {
		return err
	}
	if err := s.cfg.Subs.Remove(ctx, installID, topic); err != nil {
		return fmt.Errorf("unsubscribe %s: %w", topic, err)
	}
	return nil
}

// ListSubscriptions returns the topics an install subscribes to.
func (s *Service) ListSubscriptions(ctx context.Context, actorID, installID string) ([]Subscription, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsRead); err != nil {
		return nil, err
	}
	subs, err := s.cfg.Subs.ListByInstall(ctx, installID)
	if err != nil {
		return nil, fmt.Errorf("list subscriptions: %w", err)
	}
	return subs, nil
}

// ListDeliveries returns the delivery history for an install, each payload as far as the caller may read its event.
func (s *Service) ListDeliveries(ctx context.Context, actorID, installID string) ([]*Delivery, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsRead); err != nil {
		return nil, err
	}
	deliveries, err := s.cfg.Deliveries.ListByInstall(ctx, installID)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	read := s.reads.For(ctx)
	for _, d := range deliveries {
		if err := d.withhold(read); err != nil {
			logging.FromCtx(ctx).Warn("a delivery's payload is withheld: the caller's access could not be read", "delivery", d.ID, "topic", d.Topic, "error", err)
		}
	}
	return deliveries, nil
}

// Catalog returns every published schema version, newest first per topic.
func (s *Service) Catalog(ctx context.Context) ([]SchemaEntry, error) {
	entries, err := s.cfg.Schemas.Catalog(ctx)
	if err != nil {
		return nil, fmt.Errorf("list schema catalog: %w", err)
	}
	return entries, nil
}

// ListAudit returns recent audit rows (audit:read).
func (s *Service) ListAudit(ctx context.Context, actorID string, limit int) ([]AuditEntry, error) {
	if err := s.require(ctx, actorID, permissions.AuditRead); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	entries, err := s.cfg.Audit.List(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit log: %w", err)
	}
	return entries, nil
}

// ListComputerActivity returns recent actions on people's computers (computer_activity:read): the record only, never a
// computer's facts or the computers themselves.
func (s *Service) ListComputerActivity(ctx context.Context, actorID string, limit int) ([]ComputerActivity, error) {
	if err := s.require(ctx, actorID, permissions.ComputerActivityRead); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := s.cfg.Audit.ListComputerActivity(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list computer activity: %w", err)
	}
	return rows, nil
}

// require checks actorID holds action in any workspace they belong to; installs belong to the whole instance.
func (s *Service) require(ctx context.Context, actorID string, action permissions.Action) error {
	if s.cfg.Perms == nil {
		return fmt.Errorf("%w: no permission gate wired", apperrs.ErrForbidden)
	}
	ok, err := s.cfg.Perms.HoldsAnywhere(ctx, actorID, action)
	if err != nil {
		return fmt.Errorf("check %s: %w", action, err)
	}
	if !ok {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return nil
}

// validateWebhookURL rejects non-http(s) URLs and embedded credentials, which would leak into the signed delivery.
func validateWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%w: webhook URL must be an absolute http(s) URL", apperrs.ErrInvalid)
	}
	if u.User != nil {
		return fmt.Errorf("%w: webhook URL must not contain credentials", apperrs.ErrInvalid)
	}
	return nil
}

func scopeStrings(scopes []Scope) []string {
	out := make([]string, len(scopes))
	for i, sc := range scopes {
		out[i] = string(sc)
	}
	return out
}

// newWebhookSecret mints the HMAC secret for signing outbound deliveries (ADR 0043); high entropy makes it unforgeable.
func newWebhookSecret() string {
	secret := crypto.RandomToken(32)
	redact.Learn(secret)
	return secret
}
