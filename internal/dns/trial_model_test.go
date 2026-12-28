package dns_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// Each test here replays a bug path the model in docs/verification/dns-trial found, through the use-case on real SQLite.

// world is the provider side of a create: DNS records, tunnel routes, and the one container a hostname targets.
type world struct {
	fakeProvider
	dns.TunnelProvider
	mu      sync.Mutex
	records []dns.Record
	routes  map[string]string
	// origins holds each route's origin settings, which a rule written back must carry.
	origins map[string]map[string]any
	// duringCreate runs inside CreateRecord: what else happens while a create is at the provider.
	duringCreate func() error
}

func (w *world) ListRecords(context.Context, string) ([]dns.Record, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]dns.Record(nil), w.records...), nil
}

func (w *world) CreateRecord(_ context.Context, zoneID string, in dns.RecordInput) (*dns.Record, error) {
	if w.duringCreate != nil {
		if err := w.duringCreate(); err != nil {
			return nil, err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	rec := dns.Record{ID: "rec-" + strconv.Itoa(len(w.records)+1), ZoneID: zoneID, Type: in.Type, Name: in.Name, Content: in.Content}
	w.records = append(w.records, rec)
	return &rec, nil
}

func (w *world) RouteTunnelHostname(_ context.Context, _ string, route dns.TunnelRoute) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.routes[route.Hostname] = route.Service
	if w.origins == nil {
		w.origins = map[string]map[string]any{}
	}
	w.origins[route.Hostname] = route.OriginRequest
	return nil
}

func (w *world) RemoveTunnelHostname(_ context.Context, _, hostname string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.routes, hostname)
	return nil
}

func (w *world) ListTunnelHostnames(context.Context, string) ([]dns.TunnelRoute, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]dns.TunnelRoute, 0, len(w.routes))
	for h, svc := range w.routes {
		out = append(out, dns.TunnelRoute{Hostname: h, Service: svc, OriginRequest: w.origins[h]})
	}
	return out, nil
}

func (w *world) AnswersNothing(context.Context, string, string) (bool, error) { return false, nil }

func (w *world) route(hostname string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.routes[hostname]
}

func (*world) ContainerByID(context.Context, string) (*dns.ExposureTarget, error) {
	return &dns.ExposureTarget{ContainerID: "c-app", Name: "app", StackID: "stack-app", Machine: "host1", Networks: []string{"acme_net"}}, nil
}

func (w *world) ContainerByStackName(ctx context.Context, _, _ string) (*dns.ExposureTarget, error) {
	return w.ContainerByID(ctx, "")
}

func (w *world) ContainerByStackID(ctx context.Context, stackID string) (*dns.ExposureTarget, error) {
	if stackID == "stack-app" {
		return w.ContainerByID(ctx, "c-app")
	}
	return nil, apperrs.ErrNotFound
}

// worldService is one server process over store and w, its clock stopped at now, with trials switched on.
func worldService(t *testing.T, store *storage.Store, w *world, prov *trialProvisioner, now time.Time) *dns.Service {
	t.Helper()
	if w.routes == nil {
		w.routes = map[string]string{}
	}
	s := dns.NewService(dns.Config{
		Repo: store.DNS, Provider: w, TunnelProvider: w, Provisioner: prov, Containers: w, Settings: instanceSettings{},
		Now: func() time.Time { return now },
	})
	s.SetGate(allowGate{})
	_, err := s.SetTrialSettings(aliceOwn(), dns.TrialSettings{Enabled: true})
	require.NoError(t, err)
	return s
}

func exposeOnTrial(hostname, gatewayID string) dns.CreateExposureInput {
	return dns.CreateExposureInput{GatewayID: gatewayID, Hostname: hostname, ServiceID: "c-app", Port: 8080, ZoneID: "z1", Zone: "example.com", Trial: true}
}

var trialStart = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func seedGateway(t *testing.T, store *storage.Store, kind dns.GatewayKind) dns.Gateway {
	t.Helper()
	g := dns.Gateway{ID: "gw-1", Kind: kind, DockerNetwork: "acme_net", Machine: "host1", TunnelID: "tun-1", ServerAddress: "203.0.113.10", CreatedAt: trialStart, UpdatedAt: trialStart}
	if kind == dns.GatewayProxy {
		g.TunnelID = ""
	}
	require.NoError(t, store.DNS.SaveGateway(t.Context(), g))
	return g
}

func lastAudit(t *testing.T, store *storage.Store) string {
	t.Helper()
	entries, err := store.Audit.List(t.Context(), 10)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	return entries[0].Action
}

func TestTrial_ASwitchFlippedOffWhileACreateIsAtTheProviderStartsNoTrial(t *testing.T) {
	store := openStore(t)
	w, prov := &world{}, &trialProvisioner{}
	s := worldService(t, store, w, prov, trialStart)
	g := seedGateway(t, store, dns.GatewayProxy)
	w.duringCreate = func() error {
		_, err := s.SetTrialSettings(aliceOwn(), dns.TrialSettings{Enabled: false})
		return err
	}

	e, err := s.CreateExposure(asPerson(false), exposeOnTrial("app.example.com", g.ID))
	require.NoError(t, err)
	assert.Nil(t, e.Trial, "the write decides: trials were off by the time the exposure was saved")
	open, err := store.DNS.ListOpenTrials(t.Context())
	require.NoError(t, err)
	assert.Empty(t, open, "nothing is pending on an instance with trials off")

	_, err = worldService(t, store, w, prov, trialStart.Add(time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetExposure(t.Context(), e.ID)
	require.NoError(t, err, "and nothing reverts it later")
}

func TestTrial_AGatewayProvisionedForAnExposureThatThenFailsIsStillRemoved(t *testing.T) {
	store := openStore(t)
	w, prov := &world{}, &trialProvisioner{}
	s := worldService(t, store, w, prov, trialStart)
	w.duringCreate = func() error { return errors.New("provider down") }

	_, err := s.CreateExposure(asPerson(false), exposeOnTrial("app.example.com", ""))
	require.Error(t, err)
	gateways, err := store.DNS.ListGateways(t.Context())
	require.NoError(t, err)
	require.Len(t, gateways, 1, "the create got as far as provisioning a gateway")
	open, err := store.DNS.ListOpenTrials(t.Context())
	require.NoError(t, err)
	require.Len(t, open, 1, "which went on trial in the same write that saved it")
	assert.Equal(t, gateways[0].ID, open[0].GatewayID)

	_, err = worldService(t, store, w, prov, trialStart.Add(dns.TrialWindow+time.Second)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), gateways[0].ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, []string{"stack-traefik"}, prov.removedIDs())
}

func TestTrial_AnExposureAndTheGatewayItProvisionedAreOneTrialAndARestartedRevertStillNamesBoth(t *testing.T) {
	store := openStore(t)
	// The hostname's record is there already, so the create adopts it and the revert must say it left it.
	before := dns.Record{ID: "rec-before", ZoneID: "z1", Type: dns.RecordCNAME, Name: "app.example.com", Content: "deploy.example.com"}
	w, prov := &world{records: []dns.Record{before}}, &trialProvisioner{}
	e, err := worldService(t, store, w, prov, trialStart).CreateExposure(asPerson(false), exposeOnTrial("app.example.com", ""))
	require.NoError(t, err)
	require.NotNil(t, e.Trial)
	require.Equal(t, "rec-before", e.RecordID)
	open, err := store.DNS.ListOpenTrials(t.Context())
	require.NoError(t, err)
	require.Len(t, open, 1, "one change, one trial")
	assert.Equal(t, e.ID, open[0].ExposureID)
	assert.Equal(t, e.GatewayID, open[0].GatewayID)

	// The first pass removes the exposure, then dies on the gateway's stack; the next one starts in a new process.
	prov.refuse = errors.New("runner away")
	late := trialStart.Add(dns.TrialWindow + time.Second)
	_, err = worldService(t, store, w, prov, late).RevertDueTrials(context.Background())
	require.Error(t, err)
	_, err = store.DNS.GetExposure(t.Context(), e.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	prov.refuse = nil
	_, err = worldService(t, store, w, prov, late.Add(time.Minute)).RevertDueTrials(context.Background())
	require.NoError(t, err)

	assert.Equal(t, "dns trial reverted "+e.Trial.ID+", created by alice; removed: exposure "+e.ID+", gateway "+e.GatewayID+
		"; kept: its DNS record, which existed before it", lastAudit(t, store),
		"the audit row names what the pass before the restart removed, and what it left, too")
}

func TestTrial_ARevertLeavesAStackThatExistedBeforeTheGateway(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{reused: true}
	g := createTrialGateway(t, trialService(store, prov, trialStart))

	_, err := trialService(store, prov, trialStart.Add(dns.TrialWindow+time.Second)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the gateway the change made goes")
	assert.Empty(t, prov.removedIDs(), "the stack it was pointed at was there before, so it stays")
	assert.Contains(t, lastAudit(t, store), "kept: the gateway's stack, which existed before it")
}

func TestTrial_ARevertPutsBackTheTunnelRouteAHostnameHadBefore(t *testing.T) {
	store := openStore(t)
	w, prov := &world{routes: map[string]string{"app.example.com": "http://legacy:80"}}, &trialProvisioner{}
	s := worldService(t, store, w, prov, trialStart)
	g := seedGateway(t, store, dns.GatewayTunnel)
	_, err := s.CreateExposure(asPerson(false), exposeOnTrial("app.example.com", g.ID))
	require.NoError(t, err)
	_, err = s.CreateExposure(asPerson(false), exposeOnTrial("new.example.com", g.ID))
	require.NoError(t, err)
	require.NotEqual(t, "http://legacy:80", w.route("app.example.com"), "the create re-pointed the route")

	_, err = worldService(t, store, w, prov, trialStart.Add(dns.TrialWindow+time.Second)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "http://legacy:80", w.route("app.example.com"), "a route that existed before the exposure is put back, not removed")
	assert.Empty(t, w.route("new.example.com"), "a route the exposure made is removed")
}

func TestTrial_ARevertPutsBackTheRoutesOriginSettings(t *testing.T) {
	store := openStore(t)
	origin := map[string]any{"noTLSVerify": true, "httpHostHeader": "legacy.example.com"}
	w := &world{routes: map[string]string{"app.example.com": "https://legacy:443"}, origins: map[string]map[string]any{"app.example.com": origin}}
	prov := &trialProvisioner{}
	g := seedGateway(t, store, dns.GatewayTunnel)
	_, err := worldService(t, store, w, prov, trialStart).CreateExposure(asPerson(false), exposeOnTrial("app.example.com", g.ID))
	require.NoError(t, err)
	require.Empty(t, w.origins["app.example.com"], "the create's rule carries no settings of the one it replaced")

	_, err = worldService(t, store, w, prov, trialStart.Add(dns.TrialWindow+time.Second)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "https://legacy:443", w.route("app.example.com"))
	assert.Equal(t, origin, w.origins["app.example.com"], "the rule comes back whole, its origin settings included")
}

// failedTrialGateway is a gateway on trial whose revert the provider refused until the server gave up on it.
func failedTrialGateway(t *testing.T, store *storage.Store, prov *trialProvisioner) *dns.Gateway {
	t.Helper()
	g := createTrialGateway(t, trialService(store, prov, trialStart))
	prov.refuse = errors.New("runner away")
	_, err := trialService(store, prov, trialStart.Add(dns.TrialWindow+time.Minute)).RevertDueTrials(context.Background())
	require.Error(t, err)
	_, err = trialService(store, prov, trialStart.Add(dns.TrialWindow+2*time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	require.Equal(t, dns.TrialFailed, tr.State)
	return g
}

func TestTrial_AFailedRevertStaysListedWithWhatItLeftUntilARetryFinishesIt(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	g := failedTrialGateway(t, store, prov)
	s := trialService(store, prov, trialStart.Add(dns.TrialWindow+3*time.Hour))

	ts, err := s.ListTrials(asPerson(true))
	require.NoError(t, err)
	require.Len(t, ts, 1, "a failed revert stays where people look")
	assert.Equal(t, dns.TrialFailed, ts[0].State)
	assert.Equal(t, []string{"gateway on host1"}, ts[0].Left)

	tr, err := s.RetryTrial(asPerson(false), ts[0].ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialReverting, tr.State, "the revert loop, woken by the commit, takes it from here")
	_, err = s.RevertDueTrials(context.Background())
	require.NoError(t, err, "a retry the provider still refuses ends failed at once")
	tr, err = store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialFailed, tr.State)

	_, err = s.RetryTrial(asPerson(false), g.Trial.ID)
	require.NoError(t, err)
	prov.refuse = nil
	_, err = s.RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the retried revert removed what the change left")
	assert.Contains(t, lastAudit(t, store), "dns trial reverted "+g.Trial.ID)
	ts, err = s.ListTrials(asPerson(true))
	require.NoError(t, err)
	assert.Empty(t, ts)

	_, err = s.RetryTrial(asPerson(false), g.Trial.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "only a failed revert is retried")
	_, err = s.RetryTrial(asPerson(false), " ")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestTrial_APersonKeepsWhatAFailedRevertLeftAndItsGatewayOpens(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	g := failedTrialGateway(t, store, prov)
	s := trialService(store, prov, trialStart.Add(dns.TrialWindow+3*time.Hour))

	tr, err := s.ConfirmTrial(aliceOwn(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialConfirmed, tr.State)

	other := dns.Exposure{ID: "exp-other", GatewayID: g.ID, Hostname: "preview.example.com", CreatedAt: trialStart, UpdatedAt: trialStart}
	require.NoError(t, store.DNS.SaveExposure(t.Context(), other), "the gateway is open to new exposures again")
	ts, err := s.ListTrials(asPerson(true))
	require.NoError(t, err)
	assert.Empty(t, ts)
}

func TestTrial_ASecondExposureOnAHostnameIsRefusedInsideTheWrite(t *testing.T) {
	store := openStore(t)
	g := seedGateway(t, store, dns.GatewayProxy)
	first := dns.Exposure{ID: "exp-1", GatewayID: g.ID, Hostname: "app.example.com", Service: "app", CreatedAt: trialStart, UpdatedAt: trialStart}
	require.NoError(t, store.DNS.SaveExposure(t.Context(), first))
	second := first
	second.ID = "exp-2"
	require.ErrorIs(t, store.DNS.SaveExposure(t.Context(), second), apperrs.ErrConflict,
		"two creates racing for one hostname: reverting one would take the route and record the kept one uses")
	first.Service = "app-2"
	require.NoError(t, store.DNS.SaveExposure(t.Context(), first), "an exposure already saved is still updated")
}

func TestTrial_ARevertTheProviderKeepsRefusingEndsAsFailedAndClosesTheGatewayItLeft(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	g := createTrialGateway(t, trialService(store, prov, trialStart))
	prov.refuse = errors.New("runner away")

	wait, err := trialService(store, prov, trialStart.Add(dns.TrialWindow+time.Minute)).RevertDueTrials(context.Background())
	require.Error(t, err)
	assert.Equal(t, 30*time.Second, wait, "a failed revert is retried soon")
	tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	require.Equal(t, dns.TrialReverting, tr.State)

	_, err = trialService(store, prov, trialStart.Add(dns.TrialWindow+2*time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	tr, err = store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialFailed, tr.State, "an hour past the deadline the server stops trying")
	assert.Equal(t, "dns trial revert failed "+g.Trial.ID+", created by alice; removed: none; left: gateway "+g.ID+
		"; reason: deprovision gateway "+g.ID+": runner away", lastAudit(t, store))

	_, err = trialService(store, prov, trialStart.Add(dns.TrialWindow+3*time.Hour)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, prov.refusals, "a failed trial is final: nothing retries it")
	other := dns.Exposure{ID: "exp-other", GatewayID: g.ID, Hostname: "preview.example.com", CreatedAt: trialStart, UpdatedAt: trialStart}
	require.ErrorIs(t, store.DNS.SaveExposure(t.Context(), other), apperrs.ErrConflict,
		"the gateway it left may have lost its stack, so no new exposure lands on it")
}

// Someone deletes the gateway during its trial and its machine refuses once: the claim is made and nothing else would look at it before the deadline.
func TestTrial_ADeleteThatFailsHalfWayIsCarriedOnByTheLoopAtOnce(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{refuse: errors.New("the machine did not answer")}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := trialService(store, prov, start)
	g := createTrialGateway(t, s)
	require.ErrorContains(t, s.DeleteGateway(asPerson(true), g.ID), "the machine did not answer")

	wait, err := s.RevertDueTrials(t.Context())
	require.ErrorContains(t, err, "the machine did not answer")
	assert.Equal(t, 30*time.Second, wait, "it is retried soon")
	prov.refuse = nil
	wait, err = s.RevertDueTrials(t.Context())
	require.NoError(t, err)
	assert.Equal(t, time.Hour, wait, "nothing is left to do")
	assert.Equal(t, []string{"stack-traefik"}, prov.removedIDs())
	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// A server that dies while it deletes what is on trial leaves the claim; the next one carries it on by the deadline.
func TestTrial_ADeleteCutOffByARestartIsCarriedOnAtTheDeadline(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	g := createTrialGateway(t, trialService(store, prov, start))
	won, err := store.DNS.ClaimTrial(t.Context(), g.Trial.ID, g.Trial.Deadline)
	require.NoError(t, err)
	require.True(t, won)

	wait, err := trialService(store, prov, start).RevertDueTrials(t.Context())
	require.NoError(t, err)
	assert.Equal(t, dns.TrialWindow, wait)
	assert.Empty(t, prov.removedIDs(), "a delete may still be at work on it until then")
	_, err = trialService(store, prov, start.Add(dns.TrialWindow)).RevertDueTrials(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"stack-traefik"}, prov.removedIDs())
}
