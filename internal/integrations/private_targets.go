package integrations

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// PrivateTargetsStore keeps the Owner's switch for outbound posts to a private network or this host (ADR 0306).
type PrivateTargetsStore interface {
	// PrivateTargets is the switch, and whether migration 0269 turned it on rather than the Owner.
	PrivateTargets(ctx context.Context) (on, byUpgrade bool, err error)
	SetPrivateTargets(ctx context.Context, on bool, by string, at time.Time, evts ...eventbus.OutboxEvent) error
}

// InstanceOwners says whether a person holds the instance's Owner role.
type InstanceOwners interface {
	IsInstanceOwner(ctx context.Context, userID string) (bool, error)
}

// PrivateTargetsSetting is the switch as the Owner's card reads it.
type PrivateTargetsSetting struct {
	Enabled bool `json:"enabled"`
	// ByUpgrade says the upgrade turned it on for the integration webhooks that already posted there: until the Owner
	// sets it, only they may reach a private address, and notification destinations stay public-only.
	ByUpgrade bool `json:"by_upgrade"`
}

// PrivateTargets is the one switch both integration webhooks and notification destinations dial by: a public address
// always, link-local never, a private network or this host only while it is on.
type PrivateTargets struct {
	store  PrivateTargetsStore
	owners InstanceOwners
	now    func() time.Time
	log    *slog.Logger
}

// NewPrivateTargets wires the switch over its store and the Owner check.
func NewPrivateTargets(store PrivateTargetsStore, owners InstanceOwners, log *slog.Logger) *PrivateTargets {
	if log == nil {
		log = slog.Default()
	}
	return &PrivateTargets{store: store, owners: owners, now: time.Now, log: log}
}

// View reads the switch; only the Owner may.
func (p *PrivateTargets) View(ctx context.Context) (PrivateTargetsSetting, error) {
	if err := p.requireOwner(ctx); err != nil {
		return PrivateTargetsSetting{}, err
	}
	on, byUpgrade, err := p.store.PrivateTargets(ctx)
	return PrivateTargetsSetting{Enabled: on, ByUpgrade: on && byUpgrade}, err
}

var errPrivateTargetsOnOwnDevice = fmt.Errorf("%w: change who outbound posts may reach from your browser, not with a token", apperrs.ErrForbidden)

// Set turns the switch on or off: the Owner decides it, so from their browser session, never a token.
func (p *PrivateTargets) Set(own identity.OwnDevice, on bool) (PrivateTargetsSetting, error) {
	ctx := own.Context()
	if err := p.requireOwner(ctx); err != nil {
		return PrivateTargetsSetting{}, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	if err := p.store.SetPrivateTargets(ctx, on, actor.ID, p.now(), privateTargetsChanged(on)); err != nil {
		return PrivateTargetsSetting{}, err
	}
	return PrivateTargetsSetting{Enabled: on}, nil
}

// Allowed is what the integration relay's dial reads, each time, so a change takes effect at the next delivery; a
// failed read allows nothing.
func (p *PrivateTargets) Allowed() bool {
	on, _ := p.read()
	return on
}

// DestinationsAllowed is what a notification destination's dial reads: the switch only once the Owner set it, since
// destinations reached public addresses alone before the upgrade turned it on for the relay.
func (p *PrivateTargets) DestinationsAllowed() bool {
	on, byUpgrade := p.read()
	return on && !byUpgrade
}

func (p *PrivateTargets) read() (on, byUpgrade bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	on, byUpgrade, err := p.store.PrivateTargets(ctx)
	if err != nil {
		p.log.Warn("read the private network setting; refusing private targets", "error", err)
		return false, false
	}
	return on, byUpgrade
}

func (p *PrivateTargets) requireOwner(ctx context.Context) error {
	actor, _ := identity.ActorFromCtx(ctx)
	owner, err := p.owners.IsInstanceOwner(ctx, actor.ID)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("%w: only the Owner decides whether outbound posts may reach a private network", apperrs.ErrForbidden)
	}
	return nil
}
