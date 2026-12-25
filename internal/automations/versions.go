package automations

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// VersionStatus is a code version's place in an automation's history.
type VersionStatus string

const (
	VersionPending  VersionStatus = "pending"
	VersionActive   VersionStatus = "active"
	VersionInactive VersionStatus = "inactive"
)

// seedPusherID marks a version landed by the seeding hook rather than a person; never a real user id.
const seedPusherID = "nexul-seed"

// Version is immutable; merge/rollback repoints which version is active.
type Version struct {
	ID           string `json:"id"`
	AutomationID string `json:"automation_id"`
	Sequence     int    `json:"sequence"`
	Code         string `json:"code"`
	// Source is the file the bundle in Code was built from, so pull and the diff show what its author wrote.
	Source    string        `json:"source,omitempty"`
	PusherID  string        `json:"pusher_id"`
	Message   string        `json:"message,omitempty"`
	Status    VersionStatus `json:"status"`
	CreatedAt time.Time     `json:"created_at"`
}

// VersionsRepo is the consumer-side persistence contract for automation code versions.
type VersionsRepo interface {
	// InsertActive inserts v as active — only valid for the very first version, with no history to repoint.
	InsertActive(ctx context.Context, v *Version) error
	// ReplacePending stores v as the one pending version, discarding whatever pending version preceded it.
	ReplacePending(ctx context.Context, v *Version, events ...eventbus.OutboxEvent) error
	// WithdrawPending deletes a version that is still pending, and nothing once it was activated or replaced.
	WithdrawPending(ctx context.Context, versionID string) error
	// FillSource sets a version's source when it kept none, so shipped code that is unchanged still reads as its file.
	FillSource(ctx context.Context, versionID, source string) error
	// Activate repoints automationID's active version to versionID, moving the prior active version to inactive.
	Activate(ctx context.Context, automationID, versionID string, events ...eventbus.OutboxEvent) (*Version, error)
	Get(ctx context.Context, automationID, versionID string) (*Version, error)
	ListByAutomation(ctx context.Context, automationID string) ([]Version, error)
	// ListSummaries is ListByAutomation without each version's code and source, newest first.
	ListSummaries(ctx context.Context, automationID string) ([]Version, error)
	// GetBySequence returns apperrs.ErrNotFound when the automation never had that sequence, or discarded it as a replaced pending version.
	GetBySequence(ctx context.Context, automationID string, sequence int) (*Version, error)
	// Pending and Active return apperrs.ErrNotFound when automationID has no version in that state.
	Pending(ctx context.Context, automationID string) (*Version, error)
	Active(ctx context.Context, automationID string) (*Version, error)
}

// VersionsService is the automations version-history use-case layer: push, merge, rollback, list, and pull.
type VersionsService struct {
	repo        VersionsRepo
	automations Repo
	perm        PermissionGate
	now         func() time.Time
}

// NewVersionsService wires the version use-cases over the given repos and the shared permission gate.
func NewVersionsService(repo VersionsRepo, automations Repo, perm PermissionGate) *VersionsService {
	return &VersionsService{repo: repo, automations: automations, perm: perm, now: time.Now}
}

// Push lands code as a pending version; it never activates itself, so the diff against active catches mistakes.
func (s *VersionsService) Push(ctx context.Context, actorID, automationID, code, source, message string) (*Version, error) {
	a, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if err := refuseRunAs(ctx, a); err != nil {
		return nil, err
	}
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("%w: version code is required", apperrs.ErrInvalid)
	}
	if err := cmp.Or(limits.Text("a version's code", code, ""), limits.Text("a version's source", source, ""), limits.Text("a version's message", message, "")); err != nil {
		return nil, err
	}
	v := &Version{
		ID:           ids.New(),
		AutomationID: automationID,
		Code:         code,
		Source:       source,
		PusherID:     actorID,
		Message:      strings.TrimSpace(message),
		Status:       VersionPending,
		CreatedAt:    s.now().UTC(),
	}
	if err := s.repo.ReplacePending(ctx, v, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, fmt.Errorf("push version for automation %s: %w", automationID, err)
	}
	return v, nil
}

// Activate repoints the active version to versionID, the one operation behind both the merge and rollback endpoints.
func (s *VersionsService) Activate(ctx context.Context, actorID, automationID, versionID string) (*Version, error) {
	a, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if err := refuseRunAs(ctx, a); err != nil {
		return nil, err
	}
	if strings.TrimSpace(versionID) == "" {
		return nil, fmt.Errorf("%w: version id is required", apperrs.ErrInvalid)
	}
	v, err := s.repo.Activate(ctx, automationID, versionID, changed(a.WorkspaceID, a.ID, actorID))
	if err != nil {
		return nil, fmt.Errorf("activate version %s for automation %s: %w", versionID, automationID, err)
	}
	return v, nil
}

// List returns every version of automationID, newest first.
func (s *VersionsService) List(ctx context.Context, actorID, automationID string) ([]Version, error) {
	if _, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsRead); err != nil {
		return nil, err
	}
	list, err := s.repo.ListByAutomation(ctx, automationID)
	if err != nil {
		return nil, fmt.Errorf("list versions for automation %s: %w", automationID, err)
	}
	return list, nil
}

// Get pulls one version's full code, backing the SDK's pull command.
func (s *VersionsService) Get(ctx context.Context, actorID, automationID, versionID string) (*Version, error) {
	if _, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsRead); err != nil {
		return nil, err
	}
	v, err := s.repo.Get(ctx, automationID, versionID)
	if err != nil {
		return nil, fmt.Errorf("get version %s for automation %s: %w", versionID, automationID, err)
	}
	return v, nil
}

// Diff returns the active and pending versions for the UI to diff client-side; pending is nil when there is none.
func (s *VersionsService) Diff(ctx context.Context, actorID, automationID string) (active, pending *Version, err error) {
	if _, err := requireOn(ctx, s.perm, s.automations, actorID, automationID, permissions.AutomationsRead); err != nil {
		return nil, nil, err
	}
	active, err = s.repo.Active(ctx, automationID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, fmt.Errorf("get active version for automation %s: %w", automationID, err)
	}
	pending, err = s.repo.Pending(ctx, automationID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, fmt.Errorf("get pending version for automation %s: %w", automationID, err)
	}
	return active, pending, nil
}

// SeedVersion lands shipped code at startup: the first version activates, later ones land pending so an upgrade never silently changes a default's behaviour; ungated.
// Code an owner already replaced with their own is not offered again until it changes.
func (s *VersionsService) SeedVersion(ctx context.Context, automationID, code, source, message string) (*Version, error) {
	v := &Version{
		ID:           ids.New(),
		AutomationID: automationID,
		Code:         code,
		Source:       source,
		PusherID:     seedPusherID,
		Message:      message,
		Status:       VersionPending,
		CreatedAt:    s.now().UTC(),
	}
	active, err := s.repo.Active(ctx, automationID)
	if err != nil {
		if !errors.Is(err, apperrs.ErrNotFound) {
			return nil, fmt.Errorf("get active version for automation %s: %w", automationID, err)
		}
		v.Status = VersionActive
		if err := s.repo.InsertActive(ctx, v); err != nil {
			return nil, fmt.Errorf("seed initial version for automation %s: %w", automationID, err)
		}
		return v, nil
	}
	if active.Code == code {
		if active.Source != "" || source == "" {
			return nil, nil
		}
		if err := s.repo.FillSource(ctx, active.ID, source); err != nil {
			return nil, fmt.Errorf("fill source of automation %s's active version: %w", automationID, err)
		}
		return nil, nil
	}
	return s.offerSeed(ctx, v)
}

// offerSeed lands shipped code v as pending beside the version that runs, nil when it offers nothing new.
func (s *VersionsService) offerSeed(ctx context.Context, v *Version) (*Version, error) {
	replaced, err := s.replacedSeed(ctx, v.AutomationID)
	if err != nil {
		return nil, err
	}
	// A restart would otherwise replace the same upgrade and hand it a new number each time.
	pending, err := s.repo.Pending(ctx, v.AutomationID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("get pending version for automation %s: %w", v.AutomationID, err)
	}
	if replaced != nil && replaced.Code == v.Code {
		return nil, s.withdrawSeed(ctx, pending)
	}
	if err == nil && pending.Code == v.Code && pending.Source == v.Source && pending.Message == v.Message {
		return nil, nil
	}
	if err := s.repo.ReplacePending(ctx, v); err != nil {
		return nil, fmt.Errorf("land upgrade version for automation %s: %w", v.AutomationID, err)
	}
	return v, nil
}

// replacedSeed is the newest shipped version that once ran and no longer does, nil for none.
func (s *VersionsService) replacedSeed(ctx context.Context, automationID string) (*Version, error) {
	versions, err := s.repo.ListSummaries(ctx, automationID)
	if err != nil {
		return nil, fmt.Errorf("list versions for automation %s: %w", automationID, err)
	}
	i := slices.IndexFunc(versions, func(v Version) bool { return v.PusherID == seedPusherID && v.Status == VersionInactive })
	if i < 0 {
		return nil, nil
	}
	v, err := s.repo.Get(ctx, automationID, versions[i].ID)
	if err != nil {
		return nil, fmt.Errorf("get version %s for automation %s: %w", versions[i].ID, automationID, err)
	}
	return v, nil
}

// withdrawSeed takes back a pending version that offers what was replaced already; a person's own push stays.
func (s *VersionsService) withdrawSeed(ctx context.Context, pending *Version) error {
	if pending == nil || pending.PusherID != seedPusherID {
		return nil
	}
	if err := s.repo.WithdrawPending(ctx, pending.ID); err != nil {
		return fmt.Errorf("withdraw version %s: %w", pending.ID, err)
	}
	return nil
}
