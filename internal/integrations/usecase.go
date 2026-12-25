package integrations

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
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
	// Owners answers who may change the scopes of an install someone else made.
	Owners InstanceOwners
	Now    func() time.Time
	// Topics is every published topic with the permission an install must hold to hear it (ADR 0585), the only ones it
	// may subscribe to.
	Topics map[string]permissions.Action
	// EventScopes is the scope an install made since ADR 0599 is missing to hear a topic, which may take a second one; nil
	// asks for the one Topics names alone.
	EventScopes func(topic string, scopes []string) permissions.Action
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

// errIntegrationOnOwnDevice refuses installing an integration, which mints its token and names where events go, changing
// what it may do, and subscribing it to more events, to anything but a person's own session.
var errIntegrationOnOwnDevice = fmt.Errorf("%w: install an integration, change what it may do or subscribe it to events in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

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
	if err := limits.Name("an integration's name", name, ""); err != nil {
		return "", "", nil, err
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
		WebhookURL:    webhookURL,
		WebhookSecret: secret,
		Scopes:        effective,
		CreatedBy:     createdBy,
		CreatedAt:     now,
	}
	raw := tokenPrefix + crypto.RandomToken(32)
	token := &IntegrationToken{
		ID:        ids.New(),
		InstallID: install.ID,
		TokenHash: crypto.Digest(raw),
		Prefix:    raw[len(raw)-6:],
		CreatedAt: now,
	}
	if err := s.cfg.Installs.Create(ctx, install, []*IntegrationToken{token}, changed(install.ID, createdBy)); err != nil {
		return "", "", nil, fmt.Errorf("create install: %w", err)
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
	for _, install := range installs {
		install.Unheard = s.unheard(install)
	}
	return installs, nil
}

// maxFailedInstalls bounds one answer of FailedInstalls; one that is retried makes room for the next.
const maxFailedInstalls = 20

// FailedInstalls returns the working installs RetryFailed has something to send for (integrations:read).
func (s *Service) FailedInstalls(ctx context.Context, actorID string) ([]FailedInstall, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsRead); err != nil {
		return nil, err
	}
	return s.cfg.Installs.ListFailed(ctx, maxFailedInstalls)
}

// GetInstall returns one install by id (integrations:read).
func (s *Service) GetInstall(ctx context.Context, actorID, id string) (*Install, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsRead); err != nil {
		return nil, err
	}
	return s.withTopics(ctx, id)
}

// withTopics is an install with what it is subscribed to, and which of that it is not sent.
func (s *Service) withTopics(ctx context.Context, id string) (*Install, error) {
	install, err := s.cfg.Installs.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get install %s: %w", id, err)
	}
	subs, err := s.cfg.Subs.ListByInstall(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list subscriptions of install %s: %w", id, err)
	}
	for _, sub := range subs {
		install.Topics = append(install.Topics, sub.Topic)
	}
	install.Unheard = s.unheard(install)
	return install, nil
}

// hears says whether install's scopes cover topic, and the scope topic takes: "" for one Topics doesn't name, which no
// install hears.
func (s *Service) hears(install *Install, topic string) (needs Scope, ok bool) {
	needs = Scope(s.cfg.Topics[topic])
	if needs == "" || !HasScopes(install.Scopes, needs) || s.cfg.EventScopes == nil || HasScopes(install.Scopes, identity.ScopesAsBefore) {
		return needs, needs != "" && HasScopes(install.Scopes, needs)
	}
	if lacks := Scope(s.cfg.EventScopes(topic, scopeNames(install.Scopes))); lacks != "" {
		return lacks, false
	}
	return needs, true
}

// unheard is the events install is subscribed to that its scopes keep from it, so that it never falls silent unsaid. One
// that is published no more is not among them: there is no scope that brings it back.
func (s *Service) unheard(install *Install) []UnheardTopic {
	var out []UnheardTopic
	for _, topic := range install.Topics {
		if needs, ok := s.hears(install, topic); !ok && needs != "" {
			out = append(out, UnheardTopic{Topic: topic, Needs: needs})
		}
	}
	return out
}

// SetScopes replaces what an install's token may do and which kinds of events it hears, from its next call and event
// on. Its token acts as whoever added it, so only they or the Owner may, each on their own device.
func (s *Service) SetScopes(own identity.OwnDevice, actorID, id string, requested []Scope) (*Install, error) {
	ctx := own.Context()
	if err := s.require(ctx, actorID, permissions.IntegrationsWrite); err != nil {
		return nil, err
	}
	// A client that sends back what it read sends the mark too, and saving is what takes it away (ADR 0599).
	requested = slices.DeleteFunc(slices.Clone(requested), func(sc Scope) bool { return sc == identity.ScopesAsBefore })
	scopes, err := ParseScopes(scopeStrings(requested))
	if err != nil {
		return nil, err
	}
	install, err := s.cfg.Installs.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get install %s: %w", id, err)
	}
	if install.CreatedBy != actorID {
		if err := s.requireOwner(ctx, actorID); err != nil {
			return nil, err
		}
	}
	effective := ExpandScopes(scopes)
	if err := s.cfg.Installs.SetScopes(ctx, id, effective, permissionsChanged(id, actorID, effective)); err != nil {
		return nil, fmt.Errorf("set the scopes of install %s: %w", id, err)
	}
	return s.withTopics(ctx, id)
}

func (s *Service) requireOwner(ctx context.Context, userID string) error {
	owner := false
	if s.cfg.Owners != nil {
		var err error
		if owner, err = s.cfg.Owners.IsInstanceOwner(ctx, userID); err != nil {
			return fmt.Errorf("check the Owner: %w", err)
		}
	}
	if !owner {
		return fmt.Errorf("%w: only whoever added an integration, or the Owner, changes what it may do", apperrs.ErrForbidden)
	}
	return nil
}

// RevokeInstall revokes an install immediately: its token stops authenticating and webhook fan-out skips it (ADR 0043).
func (s *Service) RevokeInstall(ctx context.Context, actorID, id string) error {
	if err := s.require(ctx, actorID, permissions.IntegrationsDelete); err != nil {
		return err
	}
	if err := s.cfg.Installs.Revoke(ctx, id, changed(id, actorID)); err != nil {
		return fmt.Errorf("revoke install %s: %w", id, err)
	}
	if err := s.cfg.Tokens.RevokeByInstall(ctx, id); err != nil {
		return fmt.Errorf("revoke install %s tokens: %w", id, err)
	}
	return nil
}

// AuthenticateToken resolves a raw scoped token to its install (ADR 0043); a revoked or unknown token is ErrUnauthorized,
// and any other error is a store that failed.
func (s *Service) AuthenticateToken(ctx context.Context, raw string) (*Install, *IntegrationToken, error) {
	if !strings.HasPrefix(raw, tokenPrefix) {
		return nil, nil, apperrs.ErrUnauthorized
	}
	token, err := s.cfg.Tokens.GetByHash(ctx, crypto.Digest(raw))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, apperrs.ErrUnauthorized
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get integration token: %w", err)
	}
	if token.RevokedAt != nil {
		return nil, nil, apperrs.ErrUnauthorized
	}
	install, err := s.cfg.Installs.GetByID(ctx, token.InstallID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, apperrs.ErrUnauthorized
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get the token's install: %w", err)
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
	if s.cfg.Topics[topic] == "" {
		return fmt.Errorf("%w: there is no event %q; did you mean %s? GET /api/events/catalog lists them all", apperrs.ErrInvalid, topic, strings.Join(nearest(topic, slices.Sorted(maps.Keys(s.cfg.Topics))), ", "))
	}
	install, err := s.cfg.Installs.GetByID(ctx, installID)
	if err != nil {
		return fmt.Errorf("get install %s: %w", installID, err)
	}
	if needs, ok := s.hears(install, topic); !ok {
		return fmt.Errorf("%w: %s needs %s to hear %s; give it that permission first", apperrs.ErrInvalid, install.Name, needs, topic)
	}
	if err := s.cfg.Subs.Add(ctx, Subscription{InstallID: installID, Topic: topic, CreatedAt: s.cfg.Now().UTC()}, changed(installID, actorID)); err != nil {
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
	if err := s.cfg.Subs.Remove(ctx, installID, topic, changed(installID, actorID)); err != nil {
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

// RetryFailed puts an install's failed deliveries in line again and says how many; Release still decides on each as it is
// sent, so one its installer may no longer read stays here. An install that is off gets none.
func (s *Service) RetryFailed(ctx context.Context, actorID, installID string) (int, error) {
	if err := s.require(ctx, actorID, permissions.IntegrationsWrite); err != nil {
		return 0, err
	}
	install, err := s.cfg.Installs.GetByID(ctx, strings.TrimSpace(installID))
	if err != nil {
		return 0, fmt.Errorf("get install %s: %w", installID, err)
	}
	if refused := install.refusal(); refused != "" {
		return 0, fmt.Errorf("%w: %s", apperrs.ErrInvalid, refused)
	}
	n, err := s.cfg.Deliveries.RetryDead(ctx, install.ID, s.cfg.Now().Unix(), eventbus.OutboxEvent{
		ID: ids.New(), Topic: TopicDeliveriesRetried, Payload: DeliveriesRetriedEvent{InstallID: install.ID, ActorID: actorID},
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// Catalog returns every published schema version, newest first per topic.
func (s *Service) Catalog(ctx context.Context) ([]SchemaEntry, error) {
	entries, err := s.cfg.Schemas.Catalog(ctx)
	if err != nil {
		return nil, fmt.Errorf("list schema catalog: %w", err)
	}
	for i := range entries {
		entries[i].Permission = s.cfg.Topics[entries[i].Topic]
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
