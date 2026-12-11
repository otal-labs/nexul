package dns_test

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

type trialProvisioner struct {
	mu      sync.Mutex
	removed []string
	// entered and release, when set, hold Deprovision part-way so a confirm can race the revert.
	entered chan struct{}
	release chan struct{}
	// reused makes Provision answer as it does when a stack of that name already existed.
	reused bool
	// refuse, when set, is what every Deprovision answers, counted in refusals.
	refuse   error
	refusals int
}

func (p *trialProvisioner) Provision(context.Context, dns.AgentSpec) (*dns.AgentProvisioned, error) {
	return &dns.AgentProvisioned{ServiceID: "stack-traefik", Reused: p.reused}, nil
}

func (p *trialProvisioner) Deprovision(_ context.Context, serviceID string) error {
	if p.entered != nil {
		close(p.entered)
		<-p.release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refuse != nil {
		p.refusals++
		return p.refuse
	}
	p.removed = append(p.removed, serviceID)
	return nil
}

func (p *trialProvisioner) removedIDs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.removed...)
}

type allowGate struct{}

func (allowGate) RequireAnywhere(context.Context, permissions.Action) error { return nil }
func (allowGate) RequireMachineNamed(context.Context, string, permissions.Action) error {
	return nil
}

// trialService is one server process over store, its clock stopped at now.
func trialService(store *storage.Store, prov *trialProvisioner, now time.Time) *dns.Service {
	s := dns.NewService(dns.Config{Repo: store.DNS, Provider: recordsProvider{}, Provisioner: prov, Now: func() time.Time { return now }})
	s.SetGate(allowGate{})
	return s
}

func asPerson(session bool) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice", Session: session})
}

func createGateway(t *testing.T, s *dns.Service) *dns.Gateway {
	t.Helper()
	g, err := s.CreateGateway(asPerson(false), dns.CreateGatewayInput{
		Kind: dns.GatewayProxy, DockerNetwork: "acme_net", ZoneID: "z1", Zone: "example.com",
		ServerAddress: "203.0.113.10", Target: "host1", Trial: true,
	})
	require.NoError(t, err)
	return g
}

// putOnTrial saves e with its trial the way a create does, on an instance with trials switched on.
func putOnTrial(t *testing.T, store *storage.Store, e dns.Exposure, tr dns.Trial) {
	t.Helper()
	require.NoError(t, store.DNS.SaveTrialSettings(t.Context(), dns.TrialSettings{Enabled: true, WindowSeconds: 60, UpdatedAt: tr.CreatedAt}))
	applies, err := store.DNS.SaveExposureOnTrial(t.Context(), e, tr)
	require.NoError(t, err)
	require.NotNil(t, applies)
}

func createTrialGateway(t *testing.T, s *dns.Service) *dns.Gateway {
	t.Helper()
	_, err := s.SetTrialSettings(asPerson(true), dns.TrialSettings{Enabled: true})
	require.NoError(t, err)
	g := createGateway(t, s)
	require.NotNil(t, g.Trial, "a trial create says so in its result")
	return g
}

func TestTrial_OffByDefaultACreateStaysAsItDoesWithoutTrials(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	g := createGateway(t, trialService(store, prov, start))
	assert.Nil(t, g.Trial, "an instance that never turned trials on puts nothing on trial")

	_, err := trialService(store, prov, start.Add(time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.NoError(t, err, "an agent's create is still there long after the window")
	assert.Empty(t, prov.removedIDs())
}

func TestTrial_OnlyAnOwnerOnTheirOwnDeviceSwitchesItAndOffKeepsWhatIsPending(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := trialService(store, prov, start)

	_, err := s.SetTrialSettings(asPerson(false), dns.TrialSettings{Enabled: true})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a token or an agent cannot turn trials on or off")
	_, err = s.SetTrialSettings(asPerson(true), dns.TrialSettings{Enabled: true, WindowSeconds: 10})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a window too short to reach a browser is refused")
	_, err = s.SetTrialSettings(asPerson(true), dns.TrialSettings{Enabled: true, WindowSeconds: 300})
	require.NoError(t, err)
	g := createGateway(t, s)
	require.NotNil(t, g.Trial)
	assert.Equal(t, start.Add(300*time.Second), g.Trial.Deadline, "the window comes from the setting")

	_, err = s.SetTrialSettings(asPerson(true), dns.TrialSettings{Enabled: false, WindowSeconds: 300})
	require.NoError(t, err)
	tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialConfirmed, tr.State, "switching off keeps a pending change, never reverts it")
	assert.Equal(t, "alice", tr.SettledBy)
	entries, err := store.Audit.List(t.Context(), 10)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	assert.Equal(t, "dns trial kept by switching trials off "+g.Trial.ID, entries[0].Action)

	_, err = trialService(store, prov, start.Add(time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.NoError(t, err)
}

func TestTrial_AnUnconfirmedChangeIsRemovedByTheLoopOfARestartedServer(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	g := createTrialGateway(t, trialService(store, prov, start))

	wait, err := trialService(store, prov, start.Add(10*time.Second)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	assert.Equal(t, dns.TrialWindow-10*time.Second, wait, "the loop sleeps until the stored deadline")
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.NoError(t, err, "nothing is removed before the deadline")

	// A new process past the deadline, never woken by a commit: its first pass reads the stored deadline.
	restarted := trialService(store, prov, start.Add(dns.TrialWindow+time.Second))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	never := make(chan struct{})
	go restarted.RunTrialLoop(ctx, func() <-chan struct{} { return never }, slog.New(slog.DiscardHandler))

	require.Eventually(t, func() bool {
		tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
		return err == nil && tr.State == dns.TrialReverted
	}, 5*time.Second, 10*time.Millisecond)
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the gateway that did not exist before the change is gone again")
	assert.Equal(t, []string{"stack-traefik"}, prov.removedIDs(), "its backing stack is torn down")
	entries, err := store.Audit.List(t.Context(), 10)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	assert.Equal(t, "system", entries[0].ActorType)
	assert.Equal(t, "dns trial reverted "+g.Trial.ID+", created by alice; removed: gateway "+g.ID, entries[0].Action,
		"the revert is in the audit log with whose create it undid and what it removed")
}

func TestTrial_OnlyAPersonsBrowserSessionConfirmsAndAConfirmedChangeStays(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := trialService(store, prov, start)
	g := createTrialGateway(t, s)

	_, err := s.ConfirmTrial(asPerson(false), g.Trial.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a token or an agent cannot prove the change left the instance reachable")
	_, err = trialService(store, prov, start.Add(dns.TrialWindow)).ConfirmTrial(asPerson(true), g.Trial.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a confirm after the deadline is too late")

	tr, err := s.ConfirmTrial(asPerson(true), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialConfirmed, tr.State)
	assert.Equal(t, "alice", tr.SettledBy)
	entries, err := store.Audit.List(t.Context(), 10)
	require.NoError(t, err)
	require.NotEmpty(t, entries, "the keep and its audit row commit together, so no kept trial is without one")
	assert.Equal(t, "dns trial kept "+g.Trial.ID, entries[0].Action)
	assert.Equal(t, "alice", entries[0].ActorID)

	_, err = trialService(store, prov, start.Add(time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.NoError(t, err, "a confirmed change is kept")
	assert.Empty(t, prov.removedIDs())
	pending, err := s.ListTrials(asPerson(true))
	require.NoError(t, err)
	assert.Empty(t, pending)
}

// recordsProvider counts the records a revert deletes at the provider.
type recordsProvider struct{ fakeProvider }

var deletedRecords sync.Map

func (recordsProvider) DeleteRecord(_ context.Context, _, recordID string) error {
	deletedRecords.Store(recordID, true)
	return nil
}

func TestTrial_AConfirmCannotWinOnceTheRevertHasClaimedIt(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	g := createTrialGateway(t, trialService(store, prov, start))
	prov.entered, prov.release = make(chan struct{}), make(chan struct{})

	done := make(chan error, 1)
	go func() {
		_, err := trialService(store, prov, start.Add(dns.TrialWindow)).RevertDueTrials(context.Background())
		done <- err
	}()
	<-prov.entered
	// A browser whose clock still reads a millisecond before the deadline, while the stack is being torn down.
	_, err := trialService(store, prov, start.Add(dns.TrialWindow-time.Millisecond)).ConfirmTrial(asPerson(true), g.Trial.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a confirm after the revert claimed the trial must not report the change kept")
	close(prov.release)
	require.NoError(t, <-done)

	tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialReverted, tr.State, "the stored state matches what happened")
}

func TestTrial_ARevertKeepsWhatTheChangeDidNotCreate(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ctx := t.Context()
	gw := dns.Gateway{ID: "gw-1", Kind: dns.GatewayProxy, DockerNetwork: "acme_net", Machine: "host1", ServerAddress: "203.0.113.10", CreatedAt: start, UpdatedAt: start}
	require.NoError(t, store.DNS.SaveGateway(ctx, gw))
	mine := dns.Exposure{ID: "exp-trial", GatewayID: "gw-1", Hostname: "app.example.com", ZoneID: "z1", RecordID: "rec-handmade", CreatedAt: start, UpdatedAt: start}
	other := dns.Exposure{ID: "exp-deploy", GatewayID: "gw-1", Hostname: "preview.example.com", ZoneID: "z1", RecordID: "rec-deploy", CreatedAt: start, UpdatedAt: start}
	require.NoError(t, store.DNS.SaveExposure(ctx, other))
	putOnTrial(t, store, mine, dns.Trial{
		ID: "trial-1", GatewayID: "gw-1", ExposureID: "exp-trial", KeepRecord: true, Label: "app.example.com", ActorID: "alice",
		State: dns.TrialPending, Deadline: start.Add(dns.TrialWindow), CreatedAt: start,
	})

	_, err := trialService(store, prov, start.Add(time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)

	_, err = store.DNS.GetExposure(ctx, "exp-trial")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the exposure the trial made goes")
	_, adopted := deletedRecords.Load("rec-handmade")
	assert.False(t, adopted, "a DNS record that existed before the trial is never deleted at the provider")
	_, err = store.DNS.GetExposure(ctx, "exp-deploy")
	require.NoError(t, err, "an exposure the trial did not make stays")
	_, err = store.DNS.GetGateway(ctx, "gw-1")
	require.NoError(t, err, "so does the gateway it routes through")
	assert.Empty(t, prov.removedIDs())
	entries, err := store.Audit.List(ctx, 10)
	require.NoError(t, err)
	assert.Contains(t, entries[0].Action, "kept: its DNS record, which existed before it, gateway gw-1, which exposure exp-deploy")
}

func TestTrial_TheLoopWaitsOnTheDeadlineAndTheCommitNeverOnATick(t *testing.T) {
	store := openStore(t)
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := trialService(store, &trialProvisioner{}, start)
	var mu sync.Mutex
	wakes := 0
	commit := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go s.RunTrialLoop(ctx, func() <-chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		wakes++
		return commit
	}, slog.New(slog.DiscardHandler))
	count := func() int { mu.Lock(); defer mu.Unlock(); return wakes }

	require.Eventually(t, func() bool { return count() == 1 }, time.Second, time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, 1, count(), "with nothing due the loop sleeps; it does not poll")
	close(commit)
	require.Eventually(t, func() bool { return count() >= 2 }, time.Second, time.Millisecond, "a commit wakes it")
}
