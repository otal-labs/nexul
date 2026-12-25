package dns_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// The two review findings on changes on trial, and the person-only rule the first one's fix rests on.

func TestReview_InstanceProxyOnATrialGatewayIsNotRemoved(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	mk := func(now time.Time) *dns.Service {
		s := dns.NewService(dns.Config{Repo: store.DNS, Provider: recordsProvider{}, Provisioner: prov, Now: func() time.Time { return now }, InstanceOrigin: "http://172.17.0.1:8080"})
		s.SetGate(allowGate{})
		return s
	}
	s := mk(start)
	createTrialGateway(t, s)
	inst, err := s.ProvisionInstanceProxy(asPerson(true), dns.InstanceProxyInput{Domain: "nexul.example.com", Target: "host1"})
	require.NoError(t, err)
	_, err = mk(start.Add(2 * time.Minute)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	_, err = store.DNS.GetGateway(t.Context(), inst.ID)
	require.NoError(t, err, "the gateway carrying the instance's domain is still there")
	require.Empty(t, prov.removedIDs(), "the stack serving the instance's domain was deprovisioned")
}

func TestReview_DeleteDuringTrialAuditMatchesTheRoute(t *testing.T) {
	store := openStore(t)
	w, prov := &world{routes: map[string]string{"app.example.com": "http://legacy:80"}}, &trialProvisioner{}
	s := worldService(t, store, w, prov, trialStart)
	g := seedGateway(t, store, dns.GatewayTunnel)
	e, err := s.CreateExposure(asPerson(false), exposeOnTrial("app.example.com", g.ID))
	require.NoError(t, err)
	require.NoError(t, deleted(s.DeleteExposure(asPerson(true), e.ID)))
	_, err = worldService(t, store, w, prov, trialStart.Add(dns.TrialWindow+time.Second)).RevertDueTrials(context.Background())
	require.NoError(t, err)
	require.Equal(t, "http://legacy:80", w.route("app.example.com"), "deleting it during its trial runs its revert, which puts the route back")
	assert.Contains(t, lastAudit(t, store), "kept: the tunnel route app.example.com had before it")
}

func TestTrial_WithTrialsOnOnlyAPersonInTheWebAppSetsTheInstancesDomain(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	s := dns.NewService(dns.Config{Repo: store.DNS, Provider: recordsProvider{}, Provisioner: prov, Now: func() time.Time { return trialStart }, InstanceOrigin: "http://172.17.0.1:8080"})
	s.SetGate(allowGate{})
	g := createTrialGateway(t, s)

	_, err := s.ProvisionInstanceProxy(asPerson(false), dns.InstanceProxyInput{Domain: "nexul.example.com", Target: "host1"})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a token over HTTP is refused as over MCP: a revert cannot undo the redeploy")
	tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialPending, tr.State, "and the gateway's trial is left as it was")

	_, err = s.ProvisionInstanceProxy(asPerson(true), dns.InstanceProxyInput{Domain: "nexul.example.com", Target: "host1"})
	require.NoError(t, err)
	tr, err = store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialConfirmed, tr.State, "a person putting the instance's domain on the gateway keeps it")
	assert.Equal(t, "dns trial kept by setting the instance's domain on its gateway "+g.Trial.ID, lastAudit(t, store))
}

func TestTrial_DeletingAGatewayDuringItsTrialLeavesAStackThatExistedBefore(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{reused: true}
	s := trialService(store, prov, trialStart)
	g := createTrialGateway(t, s)

	require.NoError(t, s.DeleteGateway(asPerson(true), g.ID))
	_, err := store.DNS.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Empty(t, prov.removedIDs(), "a delete during the trial is its revert, which leaves the stack it reused")
	tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
	require.NoError(t, err)
	assert.Equal(t, dns.TrialReverted, tr.State, "and the trial ends there, with its audit row")
}

func deleted(_ string, err error) error { return err }
