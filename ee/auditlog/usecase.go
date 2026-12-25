package auditlog

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// Gate checks the caller holds an instance permission in any workspace.
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// Licenses is the check every enterprise feature asks before it runs; a failed read is returned, never taken as locked.
type Licenses interface {
	Unlocks(ctx context.Context, f license.Feature) (bool, error)
}

// Secrets resolves a stream secret that is a secret reference; a nil Secrets takes each stored value as it is.
type Secrets interface {
	// Read asks the manager now, for a reference being saved.
	Read(ctx context.Context, stored string) (string, error)
	// Value may answer from a recent read, for a delivery.
	Value(ctx context.Context, stored string) (string, error)
}

// Config wires the audit log use-cases.
type Config struct {
	Repo     Repo
	Queue    Queue
	Licenses Licenses
	Gate     Gate
	Secrets  Secrets
	// InstanceURL is the instance's public address, which each delivery names.
	InstanceURL func(context.Context) (string, error)
	// Client posts deliveries; nil is one with a 15-second timeout that follows no redirect and dials by
	// netguard.SetByAdmin (ADR 0328).
	Client *http.Client
	Now    func() time.Time
	// Changed returns a channel the next commit to what Streaming reads closes (its settings, the key, the instance
	// address); nil reads them on every audited write.
	Changed func() <-chan struct{}
}

// Service is the audit log use-case layer the HTTP gateway, the MCP tool and the retention loop call.
type Service struct {
	cfg    Config
	stream streamMemo
	// changing has the settings changed one change after the other: each saves them whole.
	changing sync.Mutex
}

// streamMemo is Streaming's last answer, kept until changed closes or until passes.
type streamMemo struct {
	mu      sync.Mutex
	on      bool
	until   time.Time
	changed <-chan struct{}
}

// streamMemoFor bounds how late a key that expires on its own is noticed, since an expiry commits nothing.
const streamMemoFor = time.Minute

// NewService wires the use-cases over cfg.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Client == nil {
		cfg.Client = netguard.Client(deliveryTimeout, netguard.SetByAdmin)
		cfg.Client.CheckRedirect = refuseRedirect
	}
	return &Service{cfg: cfg}
}

func (s *Service) require(ctx context.Context, action permissions.Action) error {
	if s.cfg.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.cfg.Gate.RequireAnywhere(ctx, action)
}

// unlocked counts a failed read as locked.
func (s *Service) unlocked(ctx context.Context) bool {
	on, err := s.cfg.Licenses.Unlocks(ctx, license.FeatureAudit)
	if err != nil {
		slog.WarnContext(ctx, "read license key", "feature", license.FeatureAudit, "error", err)
	}
	return on
}

// RetentionDays is how many days of audit rows the retention purge keeps: the saved days whatever the license says,
// since a lapse keeps what the feature made (ADR 0184), else MinDays. Unchecked, since the purge loop calls it.
func (s *Service) RetentionDays(ctx context.Context) (int, error) {
	st, err := s.cfg.Repo.Get(ctx)
	if err != nil {
		return 0, err
	}
	return st.Days(), nil
}

// View returns the settings as they stand, whatever the license says; it needs instance:read.
func (s *Service) View(ctx context.Context) (View, error) {
	if err := s.require(ctx, permissions.InstanceRead); err != nil {
		return View{}, err
	}
	st, err := s.cfg.Repo.Get(ctx)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, st)
}

func (s *Service) view(ctx context.Context, st Settings) (View, error) {
	stats, err := s.cfg.Queue.Stats(ctx)
	if err != nil {
		return View{}, err
	}
	unlocked := s.unlocked(ctx)
	return View{
		Unlocked: unlocked, RetentionDays: st.Days(), StreamURL: st.StreamURL, SecretSet: st.StreamSecret != "",
		StreamEnabled: st.StreamEnabled, Streaming: unlocked && st.StreamEnabled, Stats: stats,
	}, nil
}

// Streaming reports whether an audit row written now is queued for the destination: the stream is on and the key
// unlocks audit. It is asked before every audited write, so the answer is kept until Changed fires or a minute passes.
func (s *Service) Streaming(ctx context.Context) bool {
	if s.cfg.Changed == nil {
		on, _ := s.streaming(ctx)
		return on
	}
	m := &s.stream
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.changed != nil && s.cfg.Now().Before(m.until) {
		select {
		case <-m.changed:
		default:
			return m.on
		}
	}
	// Taken before the read, so a commit that lands during it clears the answer the read gives.
	changed := s.cfg.Changed()
	on, ok := s.streaming(ctx)
	m.on, m.until, m.changed = on, s.cfg.Now().Add(streamMemoFor), changed
	if !ok {
		m.changed = nil
	}
	return on
}

// streaming reads the answer; a failed read of the settings or the key counts as off, and is not kept, since the row
// itself must still be written.
func (s *Service) streaming(ctx context.Context) (on, ok bool) {
	st, err := s.cfg.Repo.Get(ctx)
	if err != nil {
		slog.WarnContext(ctx, "read audit stream settings", "error", err)
		return false, false
	}
	if !st.StreamEnabled || st.StreamURL == "" {
		return false, true
	}
	unlocked, err := s.cfg.Licenses.Unlocks(ctx, license.FeatureAudit)
	if err != nil {
		slog.WarnContext(ctx, "read license key", "feature", license.FeatureAudit, "error", err)
		return false, false
	}
	return unlocked, true
}

// ErrStreamOnOwnDevice refuses changing where audit rows are sent, or how long they are kept, to anything but a
// person's own session.
var ErrStreamOnOwnDevice = fmt.Errorf("%w: change the audit log's retention or stream in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Update saves the settings; it needs instance:write and a key that unlocks audit, and refuses days outside MinDays
// to MaxDays, a destination that is not https, and a secret reference that does not resolve. A destination saved
// without a secret gets one the server makes, returned once.
func (s *Service) Update(own identity.OwnDevice, p Patch) (Saved, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return Saved{}, err
	}
	if !s.unlocked(ctx) {
		return Saved{}, errNeedsLicense
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	cur, err := s.cfg.Repo.Get(ctx)
	if err != nil {
		return Saved{}, err
	}
	next, made, err := s.apply(ctx, cur, p)
	if err != nil {
		return Saved{}, err
	}
	next.UpdatedBy, next.UpdatedAt = actorID(ctx), s.cfg.Now()
	evt := s.changed(SettingsChangedEvent{
		RetentionDays: next.Days(), StreamURL: next.StreamURL, StreamEnabled: next.StreamEnabled, ChangedBy: next.UpdatedBy,
	}, next.UpdatedAt)
	if err := s.cfg.Repo.Set(ctx, next, evt); err != nil {
		return Saved{}, err
	}
	v, err := s.view(ctx, next)
	return Saved{View: v, NewSecret: made}, err
}

// apply returns cur with p's changes, checked, and the secret it made, if any.
func (s *Service) apply(ctx context.Context, cur Settings, p Patch) (Settings, string, error) {
	next := cur
	if p.RetentionDays != nil {
		if err := checkDays(*p.RetentionDays); err != nil {
			return Settings{}, "", err
		}
		next.RetentionDays = *p.RetentionDays
	}
	if p.StreamURL != nil {
		next.StreamURL = strings.TrimSpace(*p.StreamURL)
		if next.StreamURL == "" {
			next.StreamSecret, next.SecretLost, next.StreamEnabled = "", false, false
		}
	}
	if next.StreamURL != "" {
		if err := checkStreamURL(next.StreamURL); err != nil {
			return Settings{}, "", err
		}
	}
	if secret := trim(p.StreamSecret); secret != "" {
		if next.StreamURL == "" {
			return Settings{}, "", fmt.Errorf("%w: stream_secret signs deliveries to stream_url, so set stream_url too", apperrs.ErrInvalid)
		}
		if err := s.checkSecret(ctx, secret); err != nil {
			return Settings{}, "", err
		}
		next.StreamSecret, next.SecretLost = secret, false
	}
	if p.StreamEnabled != nil {
		next.StreamEnabled = *p.StreamEnabled
	}
	if next.StreamEnabled && next.StreamURL == "" {
		return Settings{}, "", fmt.Errorf("%w: the stream needs a stream_url before it can be switched on", apperrs.ErrInvalid)
	}
	return withSecret(cur, next)
}

// withSecret gives a destination saved without a secret one the server makes, and returns it. A lost one stays for the old
// auth secret to open until the stream is switched on or sent elsewhere.
func withSecret(cur, st Settings) (Settings, string, error) {
	if st.SecretLost && st.StreamURL == cur.StreamURL && !st.StreamEnabled {
		return st, "", nil
	}
	if st.StreamURL == "" || st.StreamSecret != "" {
		return st, "", nil
	}
	made := newSecret()
	st.StreamSecret, st.SecretLost = made, false
	return st, made, nil
}

// checkSecret refuses a secret reference the manager cannot read, naming only why.
func (s *Service) checkSecret(ctx context.Context, stored string) error {
	if err := secretref.Check("stream secret", stored); err != nil {
		return err
	}
	kind, ref := secretref.Parse(stored)
	if s.cfg.Secrets == nil || kind != secretref.Reference {
		return nil
	}
	if _, err := s.cfg.Secrets.Read(ctx, stored); err != nil {
		return fmt.Errorf("%w: stream secret: %s", apperrs.ErrInvalid, secretref.Reason(secretref.ManagerName(ref.Scheme), err))
	}
	return nil
}

// Remove deletes the settings: the log goes back to 45 days, so the next purge deletes the older rows, and the stream
// stops. It needs instance:write, and works without a key so a lapsed license never traps a setting in place.
func (s *Service) Remove(ctx context.Context) (View, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return View{}, err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	cur, err := s.cfg.Repo.Get(ctx)
	if err != nil {
		return View{}, err
	}
	if cur == (Settings{}) {
		return s.view(ctx, Settings{})
	}
	evt := s.changed(SettingsChangedEvent{RetentionDays: MinDays, Removed: true, ChangedBy: actorID(ctx)}, s.cfg.Now())
	if err := s.cfg.Repo.Delete(ctx, evt); err != nil {
		return View{}, err
	}
	return s.view(ctx, Settings{})
}

func (s *Service) changed(e SettingsChangedEvent, at time.Time) eventbus.OutboxEvent {
	e.ChangedAt = at.UTC()
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSettingsChanged, Payload: e}
}

// newSecret is 32 random bytes as hex, the key a receiver checks X-Nexul-Signature with.
func newSecret() string {
	secret := crypto.RandomHex(32)
	redact.Learn(secret)
	return secret
}

func trim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
