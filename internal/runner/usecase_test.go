package runner

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/release"
)

// fakeDispatch records the live view for use-case tests.
type fakeDispatch struct {
	runners     []RunnerStatus
	queue       []QueuedJob
	discoverFn  func(ctx context.Context, machine string, timeout time.Duration) (DiscoverReport, error)
	uninstalled []string
}

func (f *fakeDispatch) Uninstall(_ context.Context, runnerID string) {
	f.uninstalled = append(f.uninstalled, runnerID)
}

func (f *fakeDispatch) MachineRenamed(string, string, string) {}

func (f *fakeDispatch) Runners() []RunnerStatus { return f.runners }
func (f *fakeDispatch) Queue() []QueuedJob      { return f.queue }
func (f *fakeDispatch) Discover(ctx context.Context, machine string, timeout time.Duration) (DiscoverReport, error) {
	if f.discoverFn == nil {
		return DiscoverReport{}, nil
	}
	return f.discoverFn(ctx, machine, timeout)
}

func TestService_ListRunners(t *testing.T) {
	t.Run("merges persisted presence with live running job", func(t *testing.T) {
		repo := newFakeRunnerRepo()
		seen := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
		require.NoError(t, repo.Create(context.Background(), &Runner{ID: "r-1", Name: "alpha", Version: "v0.1.6", LastSeen: seen, Connected: true, CreatedAt: seen}))
		require.NoError(t, repo.Create(context.Background(), &Runner{ID: "r-2", Name: "beta", LastSeen: seen, Connected: false, CreatedAt: seen}))

		svc := NewService(repo, &fakeDispatch{
			runners: []RunnerStatus{{RunnerID: "r-1", RunningJob: &RunningJob{ID: "d-9", Kind: RequestDeploy, Service: "api"}}},
		})
		got, err := svc.ListRunners(context.Background())
		require.NoError(t, err)
		require.Len(t, got, 2)

		byID := map[string]RunnerView{}
		for _, r := range got {
			byID[r.ID] = r
		}
		alpha := byID["r-1"]
		assert.True(t, alpha.Connected)
		assert.Equal(t, "v0.1.6", alpha.Version)
		require.NotNil(t, alpha.RunningJob)
		assert.Equal(t, "d-9", alpha.RunningJob.ID)
		assert.Equal(t, "api", alpha.RunningJob.Service)

		beta := byID["r-2"]
		assert.False(t, beta.Connected)
		assert.Empty(t, beta.Version)
		assert.Nil(t, beta.RunningJob)
	})

	t.Run("idle runner has no running job", func(t *testing.T) {
		repo := newFakeRunnerRepo()
		require.NoError(t, repo.Create(context.Background(), &Runner{ID: "r-1"}))
		svc := NewService(repo, &fakeDispatch{runners: []RunnerStatus{{RunnerID: "r-1"}}})
		got, err := svc.ListRunners(context.Background())
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Nil(t, got[0].RunningJob)
	})

	t.Run("repo error propagates", func(t *testing.T) {
		repo := newFakeRunnerRepo()
		repo.listErr = assert.AnError
		svc := NewService(repo, &fakeDispatch{})
		_, err := svc.ListRunners(context.Background())
		require.Error(t, err)
	})
}

// The managers a machine's runners can read are what a deploy with references is refused against: a ready or an
// unreachable one counts, a rejected token, no token and another machine's runner do not; an empty machine counts every
// deploy runner.
func TestService_ManagersOn(t *testing.T) {
	machines := newFakeMachineRepo()
	require.NoError(t, machines.Create(t.Context(), &Machine{ID: "m-prod", Name: "prod"}))
	require.NoError(t, machines.Create(t.Context(), &Machine{ID: "m-qa", Name: "qa"}))
	repo := newFakeRunnerRepo()
	for _, r := range []*Runner{
		{ID: "r-ready", MachineID: "m-prod", Managers: []ManagerState{{Manager: "op", State: ManagerReady}}},
		{ID: "r-down", MachineID: "m-prod", Managers: []ManagerState{{Manager: "vault", State: ManagerUnreachable}}},
		{ID: "r-bad", MachineID: "m-prod", Managers: []ManagerState{{Manager: "aws", State: ManagerTokenRejected}}},
		{ID: "r-none", MachineID: "m-prod"},
		{ID: "r-qa", MachineID: "m-qa", Managers: []ManagerState{{Manager: "gcp", State: ManagerReady}}},
		{ID: "p-1", OwnerUserID: "u-1", ComputerID: "c-1", Managers: []ManagerState{{Manager: "ssm", State: ManagerReady}}},
	} {
		require.NoError(t, repo.Create(t.Context(), r))
	}
	svc := NewService(repo, &fakeDispatch{}).WithMachines(machines)

	got, err := svc.ManagersOn(t.Context(), "prod")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"op", "vault"}, got)

	got, err = svc.ManagersOn(t.Context(), "no-such-machine")
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = svc.ManagersOn(t.Context(), "")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"op", "vault", "gcp"}, got, "an empty machine reads every deploy runner, never a personal one")

	got, err = NewService(newFakeRunnerRepo(), &fakeDispatch{}).WithMachines(machines).ManagersOn(t.Context(), "")
	require.NoError(t, err)
	assert.Empty(t, got, "an empty machine with no runner anywhere reads nothing")
}

// newUpgradeService wires a Service whose ReleaseClient hits apiBase, for UpgradeStatus/RequestUpgrade tests.
func newUpgradeService(apiBase string, upgrades UpgradeRepo, bus Publisher, dispatch *fakeDispatch) *Service {
	client := release.New(release.Config{APIBase: apiBase})
	return NewService(newFakeRunnerRepo(), dispatch).
		WithInstall(InstallConfig{Release: client}).
		WithUpgrades(upgrades).
		WithBus(bus).
		WithGate(ownerGate{})
}

// ownerGate stands in for access: "admin-1" is an Owner and holds every action, anyone else holds none, and a
// call with no actor is the server's own.
type ownerGate struct{}

func (ownerGate) RequireAnywhere(ctx context.Context, action permissions.Action) error {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "admin-1" {
		return nil
	}
	return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
}

func (ownerGate) RequireMachine(ctx context.Context, _ string, action permissions.Action) error {
	return ownerGate{}.RequireAnywhere(ctx, action)
}

func (ownerGate) CallerMachines(ctx context.Context) ([]string, bool, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	return nil, !ok || actor.ID == "admin-1", nil
}

// asAdmin is a context carrying the Owner newUpgradeService recognizes.
func asAdmin() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "admin-1"})
}

func TestService_UpgradeStatus_ReasonPrecedence(t *testing.T) {
	t.Run("dev build", func(t *testing.T) {
		withVersion(t, "dev")
		srv := fakeGitHub(t, "v0.2.0-beta-330", "x")
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "dev build", status.Reason)
		require.NotNil(t, status.Latest, "latest is still reported for display even on a dev build")
		assert.Equal(t, "v0.2.0-beta-330", status.Latest.Version)
	})

	t.Run("release lookup failed", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		srv.Close() // every lookup now fails to connect
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "release lookup failed", status.Reason)
		assert.Nil(t, status.Latest)
	})

	t.Run("already on the newest release", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.0", "x")
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "already on the newest release", status.Reason)
		assert.False(t, status.UpdateAvailable)
	})

	t.Run("an installed version ahead of the channel's latest has no update", func(t *testing.T) {
		withVersion(t, "v0.3.41")
		srv := fakeGitHub(t, "v0.3.40", "x")
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.UpdateAvailable)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "already on the newest release", status.Reason)
	})

	t.Run("an upgrade is already in progress takes precedence over runner connectivity", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		upgrades := newFakeUpgradeRepo()
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-1", FromVersion: "v0.2.0", ToVersion: "v0.2.1", Status: UpgradeStatusPending,
			CreatedAt: now, UpdatedAt: now,
		}))
		svc := newUpgradeService(srv.URL, upgrades, newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "an upgrade is already in progress", status.Reason)
	})

	t.Run("instance runner is not connected", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "instance runner is not connected", status.Reason)
	})

	t.Run("instance runner is busy", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		dispatch := &fakeDispatch{runners: []RunnerStatus{{RunnerID: "instance-id", Name: instanceRunnerName, RunningJob: &RunningJob{ID: "d-1"}}}}
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), dispatch)

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.False(t, status.CanUpgrade)
		assert.Equal(t, "instance runner is busy", status.Reason)
	})

	t.Run("can upgrade", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		dispatch := &fakeDispatch{runners: []RunnerStatus{{RunnerID: "instance-id", Name: instanceRunnerName}}}
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), dispatch)

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		assert.True(t, status.CanUpgrade)
		assert.Empty(t, status.Reason)
		assert.True(t, status.UpdateAvailable)
		assert.Equal(t, "v0.2.1", status.Latest.Version)
	})
}

func TestService_UpgradeStatus_LazyResolution(t *testing.T) {
	t.Run("a record matching the running version completes", func(t *testing.T) {
		withVersion(t, "v0.2.1")
		srv := fakeGitHub(t, "v0.2.1", "x")
		upgrades := newFakeUpgradeRepo()
		bus := newFakeBus()
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-1", FromVersion: "v0.2.0", ToVersion: "v0.2.1", Status: UpgradeStatusStarted,
			CreatedAt: now, UpdatedAt: now,
		}))
		svc := newUpgradeService(srv.URL, upgrades, bus, &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		require.NotNil(t, status.Upgrade)
		assert.Equal(t, UpgradeStatusCompleted, status.Upgrade.Status)

		stored, err := upgrades.GetByID(context.Background(), "u-1")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusCompleted, stored.Status)
		assert.Len(t, bus.topicEvents(TopicInstanceUpgradeChanged), 1)
	})

	t.Run("a record stuck past the window fails with the host hint", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		upgrades := newFakeUpgradeRepo()
		old := time.Now().UTC().Add(-20 * time.Minute)
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-1", FromVersion: "v0.2.0", ToVersion: "v0.2.1", Status: UpgradeStatusStarted,
			CreatedAt: old, UpdatedAt: old,
		}))
		svc := newUpgradeService(srv.URL, upgrades, newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		require.NotNil(t, status.Upgrade)
		assert.Equal(t, UpgradeStatusFailed, status.Upgrade.Status)
		assert.Contains(t, status.Upgrade.Error, "instance is still on v0.2.0")
		assert.Contains(t, status.Upgrade.Error, "run nexul upgrade on the host")
	})

	t.Run("a record still within the window stays unresolved", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		upgrades := newFakeUpgradeRepo()
		recent := time.Now().UTC().Add(-time.Minute)
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-1", FromVersion: "v0.2.0", ToVersion: "v0.2.1", Status: UpgradeStatusStarted,
			CreatedAt: recent, UpdatedAt: recent,
		}))
		svc := newUpgradeService(srv.URL, upgrades, newFakeBus(), &fakeDispatch{})

		status, err := svc.UpgradeStatus(asAdmin())
		require.NoError(t, err)
		require.NotNil(t, status.Upgrade)
		assert.Equal(t, UpgradeStatusStarted, status.Upgrade.Status)
	})
}

func TestService_Upgrade_RequiresInstancePermissions(t *testing.T) {
	withVersion(t, "v0.2.0")
	srv := fakeGitHub(t, "v0.2.1", "x")
	dispatch := &fakeDispatch{runners: []RunnerStatus{{RunnerID: "instance-id", Name: instanceRunnerName}}}
	svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), dispatch)
	member := identity.WithActor(context.Background(), identity.Actor{ID: "member-1"})

	_, err := svc.UpgradeStatus(member)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = svc.RequestUpgrade(member, "member-1")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestService_RequestUpgrade(t *testing.T) {
	t.Run("blocked can_upgrade wraps ErrConflict with the reason", func(t *testing.T) {
		withVersion(t, "dev")
		srv := fakeGitHub(t, "v0.2.0", "x")
		svc := newUpgradeService(srv.URL, newFakeUpgradeRepo(), newFakeBus(), &fakeDispatch{})

		_, err := svc.RequestUpgrade(asAdmin(), "user-1")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrConflict))
		var blocked *UpgradeBlockedError
		require.True(t, errors.As(err, &blocked))
		assert.Equal(t, "dev build", blocked.Reason)
	})

	t.Run("writes the record pending and dispatches to the handler", func(t *testing.T) {
		withVersion(t, "v0.2.0")
		srv := fakeGitHub(t, "v0.2.1", "x")
		upgrades := newFakeUpgradeRepo()
		bus := newFakeBus()
		dispatch := &fakeDispatch{runners: []RunnerStatus{{RunnerID: "instance-id", Name: instanceRunnerName}}}
		svc := newUpgradeService(srv.URL, upgrades, bus, dispatch)

		got, err := svc.RequestUpgrade(asAdmin(), "user-1")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusPending, got.Status)
		assert.Equal(t, "v0.2.0", got.FromVersion)
		assert.Equal(t, "v0.2.1", got.ToVersion)
		assert.Equal(t, "user-1", got.RequestedBy)
		assert.NotEmpty(t, got.ID)

		stored, err := upgrades.GetByID(context.Background(), got.ID)
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusPending, stored.Status)

		require.Len(t, bus.topicEvents(TopicInstanceUpgradeRequested), 1)
		req := decodeEvent[InstanceUpgradeRequestedEvent](t, bus.topicEvents(TopicInstanceUpgradeRequested)[0])
		assert.Equal(t, got.ID, req.ID)
		assert.Equal(t, "v0.2.1", req.Version)
		assert.Len(t, bus.topicEvents(TopicInstanceUpgradeChanged), 1)
	})
}

func TestService_ResolvePendingUpgrade(t *testing.T) {
	t.Run("resolves every unresolved record", func(t *testing.T) {
		upgrades := newFakeUpgradeRepo()
		withVersion(t, "v0.2.1")
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-match", ToVersion: "v0.2.1", Status: UpgradeStatusStarted, CreatedAt: now, UpdatedAt: now,
		}))
		old := now.Add(-20 * time.Minute)
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-stuck", ToVersion: "v0.2.2", Status: UpgradeStatusPending, CreatedAt: old, UpdatedAt: old,
		}))
		svc := NewService(newFakeRunnerRepo(), &fakeDispatch{}).WithUpgrades(upgrades).WithBus(newFakeBus())

		require.NoError(t, svc.ResolvePendingUpgrade(context.Background()))

		matched, err := upgrades.GetByID(context.Background(), "u-match")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusCompleted, matched.Status)

		stuck, err := upgrades.GetByID(context.Background(), "u-stuck")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusFailed, stuck.Status)
	})

	t.Run("a start on the release the upgrade began from fails it at once", func(t *testing.T) {
		upgrades := newFakeUpgradeRepo()
		withVersion(t, "v0.2.0")
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-back", FromVersion: "v0.2.0", ToVersion: "v0.2.1", Status: UpgradeStatusStarted, CreatedAt: now, UpdatedAt: now,
		}))
		svc := NewService(newFakeRunnerRepo(), &fakeDispatch{}).WithUpgrades(upgrades).WithBus(newFakeBus())

		require.NoError(t, svc.ResolvePendingUpgrade(context.Background()))

		back, err := upgrades.GetByID(context.Background(), "u-back")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusFailed, back.Status, "not left waiting out the window")
		assert.Contains(t, back.Error, "back on v0.2.0")
	})

	t.Run("the release an upgrade failed early on starting after all completes it", func(t *testing.T) {
		upgrades := newFakeUpgradeRepo()
		withVersion(t, "v0.2.1")
		now := time.Now().UTC()
		require.NoError(t, upgrades.Create(context.Background(), &Upgrade{
			ID: "u-late", FromVersion: "v0.2.0", ToVersion: "v0.2.1", Status: UpgradeStatusFailed,
			Error: "the upgrade to v0.2.1 did not come up", CreatedAt: now, UpdatedAt: now,
		}))
		svc := NewService(newFakeRunnerRepo(), &fakeDispatch{}).WithUpgrades(upgrades).WithBus(newFakeBus())

		require.NoError(t, svc.ResolvePendingUpgrade(context.Background()))

		late, err := upgrades.GetByID(context.Background(), "u-late")
		require.NoError(t, err)
		assert.Equal(t, UpgradeStatusCompleted, late.Status)
		assert.Empty(t, late.Error)
	})

	t.Run("no upgrade repo configured is a no-op", func(t *testing.T) {
		svc := NewService(newFakeRunnerRepo(), &fakeDispatch{})
		require.NoError(t, svc.ResolvePendingUpgrade(context.Background()))
	})
}
