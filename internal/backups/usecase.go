package backups

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// reachTimeout bounds the bucket listing a save and a start wait on.
const reachTimeout = 20 * time.Second

// Gate checks the caller holds an instance permission in any workspace.
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
	// PersonHolds answers for the person, such as who proposed a change, whatever token asks.
	PersonHolds(ctx context.Context, userID string, action permissions.Action) (bool, error)
}

// Secrets resolves a secret key that is a secret reference; a nil Secrets takes each stored value as it is.
type Secrets interface {
	// Read asks the manager now, for a reference being saved.
	Read(ctx context.Context, stored string) (string, error)
	// Value may answer from a recent read, for a backup.
	Value(ctx context.Context, stored string) (string, error)
}

// Config wires the backup use-cases.
type Config struct {
	Repo    Repo
	Files   Files
	Gate    Gate
	Secrets Secrets
	// Token names the credential a request came in on, for a proposal's record; nil and a session's both leave it empty.
	Token func(ctx context.Context) (id, name string)
	// TokenRevoked reports a proposer whose account was closed or whose token was taken away; an empty token is a session's.
	TokenRevoked func(ctx context.Context, userID, tokenID string) (bool, error)
	// Dial opens the bucket the settings name, their secret key already resolved; nil is S3.
	Dial func(Settings) (Bucket, error)
	// Version is the running server's, which names each backup.
	Version string
	Now     func() time.Time
	Log     *slog.Logger
}

// Service is the backup use-case layer the HTTP gateway, the MCP tools and the nightly loop call.
type Service struct {
	cfg Config
	// base outlives a request, for the backup or restore one starts.
	base context.Context
	// restart stops the server so its service manager starts it again, which is when a staged restore is swapped in.
	restart func()
	// job is held while a backup or a restore runs, so two never overlap.
	job  sync.Mutex
	jobs sync.WaitGroup
	// listing is held from reading which bucket is saved until the rows, or the running backup, go by it. Nothing waits
	// on the network under it.
	listing sync.Mutex
	// uploading is the running backup once it has read the settings, under listing.
	uploading *uploading
	// nightly is the loop Start launches.
	nightly sync.WaitGroup

	mu      sync.Mutex
	restore *RestoreState
}

// NewService wires the use-cases over cfg.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Dial == nil {
		cfg.Dial = dialS3
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Service{cfg: cfg, base: context.Background(), restart: func() {}}
}

func (s *Service) require(ctx context.Context, action permissions.Action) error {
	if s.cfg.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.cfg.Gate.RequireAnywhere(ctx, action)
}

// View returns the settings as they stand; it needs instance:read.
func (s *Service) View(ctx context.Context) (View, error) {
	if err := s.require(ctx, permissions.InstanceRead); err != nil {
		return View{}, err
	}
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, st)
}

func (s *Service) view(ctx context.Context, st Settings) (View, error) {
	v := View{
		Enabled: st.Enabled, Endpoint: st.Endpoint, Region: st.Region, Bucket: st.Bucket, Prefix: st.Prefix,
		AccessKeyID: st.AccessKeyID, SecretSet: st.SecretAccessKey != "", Keep: st.Kept(),
	}
	if st.Enabled {
		next := NextRun(s.cfg.Now())
		v.NextRunAt = &next
	}
	waiting, err := s.cfg.Repo.Proposal(ctx)
	if err != nil {
		return View{}, err
	}
	if waiting != nil {
		blocked, err := s.blocked(ctx, *waiting)
		if err != nil {
			return View{}, err
		}
		v.Proposal = waiting.view(st, blocked)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.restore != nil {
		r := *s.restore
		v.Restore = &r
	}
	return v, nil
}

// Summary is the settings and the newest backups together, as instance_get shows them.
type Summary struct {
	View
	Newest []Backup `json:"newest"`
	Total  int      `json:"total"`
}

// summarySize is how many backups a summary lists; the default keeps seven.
const summarySize = 10

// Summary returns the settings and the newest backups; it needs instance:read.
func (s *Service) Summary(ctx context.Context) (Summary, error) {
	v, err := s.View(ctx)
	if err != nil {
		return Summary{}, err
	}
	newest, total, err := s.cfg.Repo.Page(ctx, paging.Window{Limit: summarySize})
	if err != nil {
		return Summary{}, err
	}
	return Summary{View: v, Newest: newest, Total: total}, nil
}

// Page returns the window's backups, newest first, and how many there are; it needs instance:read.
func (s *Service) Page(ctx context.Context, w paging.Window) ([]Backup, int, error) {
	if err := s.require(ctx, permissions.InstanceRead); err != nil {
		return nil, 0, err
	}
	return s.cfg.Repo.Page(ctx, w.Clamped())
}

// ErrSettingsOnOwnDevice refuses saving where backups go, which sends the whole database out of the instance, to
// anything but a person's own session.
var ErrSettingsOnOwnDevice = fmt.Errorf("%w: change where backups go in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Update saves the settings; it needs instance:write. A bucket that changed is listed before anything is stored, so
// one that cannot be reached is refused with the reason, and the backups it already holds join the list. A backup still
// running for the bucket before ends there as failed, so a wrong address or a leaked key is corrected at once; a restore
// refuses the change.
func (s *Service) Update(own identity.OwnDevice, p Patch) (View, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return View{}, err
	}
	return s.change(ctx, change{patch: p})
}

// change is what a person decided: their own values, or the proposal they approve with the settings it was shown beside.
type change struct {
	patch    Patch
	approves *shown
}

// change saves c, asking the bucket first when it is another one.
func (s *Service) change(ctx context.Context, c change) (View, error) {
	var at *listed
	for {
		next, saved, err := s.save(ctx, c, at)
		if err != nil {
			return View{}, err
		}
		if saved {
			return s.view(ctx, next)
		}
		asked := s.cfg.Now()
		found, err := s.reach(ctx, next, c.checks()...)
		if err != nil {
			return View{}, err
		}
		at = &listed{in: next, found: found, at: asked}
	}
}

// listed is what the bucket in names was found to hold when it was asked for at at.
type listed struct {
	in    Settings
	found []Object
	at    time.Time
}

// before reports whether l was asked for before b was completed, so it cannot say b's copy is gone. Rows keep whole
// seconds. A zero at is a listing of another place, where b's copy never was.
func (l listed) before(b Backup) bool {
	return !l.at.IsZero() && b.FinishedAt != nil && !b.FinishedAt.Before(l.at.Truncate(time.Second))
}

// save stores c over the settings as they are now, which another save may have changed while a bucket was being listed.
// It stores nothing and returns saved false when they name a bucket at does not say the content of.
func (s *Service) save(ctx context.Context, c change, at *listed) (next Settings, saved bool, err error) {
	s.listing.Lock()
	defer s.listing.Unlock()
	cur, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return next, false, err
	}
	next, approved, err := s.decided(ctx, cur, c)
	if err != nil {
		return next, false, err
	}
	moved := !next.sameBucket(cur)
	if moved && s.restoring() {
		return next, false, errBusy
	}
	if moved && next.Configured() && (at == nil || !next.sameBucket(at.in)) {
		return next, false, nil
	}
	if next, err = s.store(ctx, next, approved); err != nil {
		return next, false, err
	}
	if s.uploading != nil && !s.uploading.to.sameBucket(next) {
		s.uploading.stop(errMoved)
	}
	if !moved || !next.Configured() {
		return next, true, nil
	}
	if !next.samePlace(cur) {
		at.at = time.Time{}
	}
	return next, true, s.reconcile(ctx, *at)
}

// decided is what c makes of cur, with the proposal it approves, if any; the caller holds listing.
func (s *Service) decided(ctx context.Context, cur Settings, c change) (Settings, *Proposal, error) {
	if c.approves == nil {
		next, err := apply(cur, c.patch)
		return next, nil, err
	}
	p, err := s.waiting(ctx, cur, *c.approves)
	if err != nil {
		return Settings{}, nil, err
	}
	blocked, err := s.blocked(ctx, *p)
	if err != nil {
		return Settings{}, nil, err
	}
	if blocked != "" {
		return Settings{}, nil, fmt.Errorf("%w: %s; dismiss it and have the change proposed again", apperrs.ErrConflict, blocked)
	}
	next, err := apply(cur, p.Changes)
	if err != nil {
		return Settings{}, nil, err
	}
	if p.Changes.as(next).text() != p.Changes.text() {
		return Settings{}, nil, errNotAsShown
	}
	return next, p, nil
}

func (s *Service) store(ctx context.Context, next Settings, approved *Proposal) (Settings, error) {
	if next.InstanceID == "" {
		next.InstanceID = NewInstanceID()
	}
	next.UpdatedBy, next.UpdatedAt = actorID(ctx), s.cfg.Now()
	evt := s.settingsChanged(SettingsChangedEvent{Enabled: next.Enabled, Bucket: next.Bucket, Keep: next.Kept(), ChangedBy: next.UpdatedBy}, next.UpdatedAt)
	if approved != nil {
		return next, s.cfg.Repo.Approve(ctx, next, evt, s.proposalChanged(ctx, *approved, ProposalApproved))
	}
	return next, s.cfg.Repo.SetSettings(ctx, next, evt)
}

// restoring reports whether a restore is fetching its copy, or has staged it for the restart that swaps it in.
func (s *Service) restoring() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restore != nil && s.restore.State == RestorePreparing
}

// apply returns cur with p's changes, checked.
func apply(cur Settings, p Patch) (Settings, error) {
	next := cur
	setTrimmed(&next.Endpoint, p.Endpoint)
	setTrimmed(&next.Region, p.Region)
	setTrimmed(&next.Bucket, p.Bucket)
	setTrimmed(&next.AccessKeyID, p.AccessKeyID)
	next.Endpoint = strings.TrimRight(next.Endpoint, "/")
	if p.Prefix != nil {
		prefix, err := cleanPrefix(*p.Prefix)
		if err != nil {
			return Settings{}, err
		}
		next.Prefix = prefix
	}
	if secret := strings.TrimSpace(deref(p.SecretAccessKey)); secret != "" {
		if err := secretref.Check("secret access key", secret); err != nil {
			return Settings{}, err
		}
		next.SecretAccessKey = secret
	}
	if p.Keep != nil {
		if err := checkKeep(*p.Keep); err != nil {
			return Settings{}, err
		}
		next.Keep = *p.Keep
	}
	if p.Enabled != nil {
		next.Enabled = *p.Enabled
	}
	if next.Endpoint != "" {
		if err := checkEndpoint(next.Endpoint); err != nil {
			return Settings{}, err
		}
	}
	if next.Bucket != "" {
		if err := checkBucket(next.Bucket); err != nil {
			return Settings{}, err
		}
	}
	if next.Enabled && !next.Configured() {
		return Settings{}, fmt.Errorf("%w: backups need an endpoint, a bucket, an access key id and a secret access key before they can be switched on", apperrs.ErrInvalid)
	}
	return next, nil
}

// reach lists the bucket the settings name and runs checks on it, reading a secret reference from its manager now; a
// failure is the caller's to fix, so it comes back as invalid with the storage's own reason.
func (s *Service) reach(ctx context.Context, st Settings, checks ...string) ([]Object, error) {
	bucket, err := s.open(ctx, st)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	found, err := bucket.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: the bucket could not be reached: %s", apperrs.ErrInvalid, reason(err))
	}
	for _, check := range checks {
		if _, err := runCheck(ctx, bucket, check); err != nil {
			return nil, fmt.Errorf("%w: the bucket failed the %s check: %s", apperrs.ErrInvalid, check, reason(err))
		}
	}
	return found, nil
}

// dial opens the saved bucket, for a backup or a restore.
func (s *Service) dial(ctx context.Context, st Settings) (Bucket, error) {
	if s.cfg.Secrets != nil {
		secret, err := s.cfg.Secrets.Value(ctx, st.SecretAccessKey)
		if err != nil {
			return nil, fmt.Errorf("read the secret access key: %w", err)
		}
		st.SecretAccessKey = secret
	}
	return s.cfg.Dial(st)
}

// Remove deletes the settings and the list, so the instance holds no key; the bucket's backups stay where they are
// and join the list again when the bucket is saved again. It needs instance:write.
func (s *Service) Remove(ctx context.Context) (View, error) {
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return View{}, err
	}
	if !s.job.TryLock() {
		return View{}, errBusy
	}
	defer s.job.Unlock()
	s.listing.Lock() // a save going on would write the key back
	defer s.listing.Unlock()
	now := s.cfg.Now()
	evt := s.settingsChanged(SettingsChangedEvent{Keep: DefaultKeep, Removed: true, ChangedBy: actorID(ctx)}, now)
	if err := s.cfg.Repo.Forget(ctx, evt); err != nil {
		return View{}, err
	}
	return s.view(ctx, Settings{})
}

func (s *Service) settingsChanged(e SettingsChangedEvent, at time.Time) eventbus.OutboxEvent {
	e.ChangedAt = at.UTC()
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSettingsChanged, Payload: e}
}

var errBusy = fmt.Errorf("%w: a backup or a restore is already running; wait for it to finish", apperrs.ErrConflict)

// reason is an error as the Owner reads it on a row or a refusal, kept to one short line.
func reason(err error) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	if len(msg) > 300 {
		return strings.ToValidUTF8(msg[:300], "")
	}
	return msg
}

func setTrimmed(dst, src *string) {
	if src != nil {
		*dst = strings.TrimSpace(*src)
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
