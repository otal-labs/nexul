package dns_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestTrial_NoExposureLandsOnAGatewayATrialMayRemove(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	g := createTrialGateway(t, trialService(store, prov, start))
	other := dns.Exposure{ID: "exp-deploy", GatewayID: g.ID, Hostname: "preview.example.com", ZoneID: "z1", RecordID: "rec-deploy", CreatedAt: start, UpdatedAt: start}
	require.ErrorIs(t, store.DNS.SaveExposure(t.Context(), other), apperrs.ErrConflict, "refused while the trial is pending")

	prov.entered, prov.release = make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := trialService(store, prov, start.Add(dns.TrialWindow)).RevertDueTrials(context.Background())
		done <- err
	}()
	<-prov.entered
	require.ErrorIs(t, store.DNS.SaveExposure(t.Context(), other), apperrs.ErrConflict, "and while it is being torn down")
	open, err := store.DNS.ListOpenTrials(t.Context())
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, dns.TrialReverting, open[0].State, "a trial being reverted is still listed, as reverting")
	close(prov.release)
	require.NoError(t, <-done)

	_, err = store.DNS.GetGateway(t.Context(), g.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	entries, err := store.Audit.List(t.Context(), 10)
	require.NoError(t, err)
	assert.Equal(t, "dns trial reverted "+g.Trial.ID+", created by alice; removed: gateway "+g.ID, entries[0].Action)
}

type goneProvider struct{ recordsProvider }

func (goneProvider) DeleteRecord(context.Context, string, string) error { return apperrs.ErrNotFound }

func TestTrial_ARecordAlreadyGoneAtTheProviderStillRemovesTheExposureRow(t *testing.T) {
	store := openStore(t)
	prov := &trialProvisioner{}
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ctx := t.Context()
	gw := dns.Gateway{ID: "gw-1", Kind: dns.GatewayProxy, DockerNetwork: "acme_net", Machine: "host1", ServiceID: "stack-traefik", ServerAddress: "203.0.113.10", CreatedAt: start, UpdatedAt: start}
	require.NoError(t, store.DNS.SaveGateway(ctx, gw))
	mine := dns.Exposure{ID: "exp-trial", GatewayID: "gw-1", Hostname: "app.example.com", ZoneID: "z1", RecordID: "rec-gone", CreatedAt: start, UpdatedAt: start}
	putOnTrial(t, store, mine, dns.Trial{ID: "trial-1", GatewayID: "gw-1", ExposureID: "exp-trial", Label: "app.example.com", State: dns.TrialPending, Deadline: start.Add(dns.TrialWindow), CreatedAt: start})
	s := dns.NewService(dns.Config{Repo: store.DNS, Provider: goneProvider{}, Provisioner: prov, Now: func() time.Time { return start.Add(time.Hour) }})
	s.SetGate(allowGate{})

	_, err := s.RevertDueTrials(context.Background())
	require.NoError(t, err)
	tr, err := store.DNS.GetTrial(ctx, "trial-1")
	require.NoError(t, err)
	assert.Equal(t, dns.TrialReverted, tr.State)
	_, err = store.DNS.GetExposure(ctx, "exp-trial")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a provider's not found finishes that step; the row still goes")
	_, err = store.DNS.GetGateway(ctx, "gw-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// Switching off keeps only what ConfirmTrial could keep: a trial past its deadline is reverted, claimed by the loop or not.
func TestTrial_SwitchingOffDoesNotKeepATrialPastItsDeadline(t *testing.T) {
	for _, claimed := range []bool{true, false} {
		t.Run(fmt.Sprintf("claimed=%v", claimed), func(t *testing.T) {
			store := openStore(t)
			prov := &trialProvisioner{}
			start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			g := createTrialGateway(t, trialService(store, prov, start))
			if claimed {
				won, err := store.DNS.ClaimTrial(t.Context(), g.Trial.ID, start.Add(dns.TrialWindow))
				require.NoError(t, err)
				require.True(t, won)
			}
			late := trialService(store, prov, start.Add(dns.TrialWindow+time.Second))
			_, err := late.ConfirmTrial(aliceOwn(), g.Trial.ID)
			require.ErrorIs(t, err, apperrs.ErrConflict)
			_, err = late.SetTrialSettings(aliceOwn(), dns.TrialSettings{Enabled: false})
			require.NoError(t, err)
			tr, err := store.DNS.GetTrial(t.Context(), g.Trial.ID)
			require.NoError(t, err)
			assert.NotEqual(t, dns.TrialConfirmed, tr.State)
			_, err = late.RevertDueTrials(context.Background())
			require.NoError(t, err)
			tr, err = store.DNS.GetTrial(t.Context(), g.Trial.ID)
			require.NoError(t, err)
			assert.Equal(t, dns.TrialReverted, tr.State)
		})
	}
}
