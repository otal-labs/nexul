package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestDNSRepo_ServiceHostnameLifecycle(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()
	now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	sh := dns.ServiceHostname{
		Service: "api", Hostname: "api.example.com", ZoneID: "z1", Zone: "example.com",
		RecordID: "r1", Type: dns.RecordA, Content: "1.2.3.4", CreatedAt: now,
		RecordAdopted: true, RecordBefore: &dns.RecordInput{Type: dns.RecordA, Name: "api.example.com", Content: "192.0.2.7", TTL: 300}, LeftRecords: []dns.LeftRecord{{ID: "r7", RecordInput: dns.RecordInput{Type: dns.RecordA, Name: "old.example.com", Content: "192.0.2.8", TTL: 1}}},
	}

	evt := eventbus.OutboxEvent{ID: "evt-1", Topic: dns.TopicRecordChanged, Payload: map[string]any{"action": "created"}}
	require.NoError(t, repo.UpsertServiceHostname(ctx, sh, evt))

	got, err := repo.GetServiceHostname(ctx, "api")
	require.NoError(t, err)
	assert.Equal(t, sh, *got)

	list, err := repo.ListServiceHostnames(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)

	row, err := store.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	require.Len(t, row, 1)
	assert.Equal(t, dns.TopicRecordChanged, row[0].Topic)

	// Upsert replaces the association and appends another outbox row.
	sh.Content = "5.6.7.8"
	require.NoError(t, repo.UpsertServiceHostname(ctx, sh, eventbus.OutboxEvent{ID: "evt-2", Topic: dns.TopicRecordChanged, Payload: map[string]any{"action": "updated"}}))
	got, err = repo.GetServiceHostname(ctx, "api")
	require.NoError(t, err)
	assert.Equal(t, "5.6.7.8", got.Content)

	delEvt := eventbus.OutboxEvent{ID: "evt-3", Topic: dns.TopicRecordChanged, Payload: map[string]any{"action": "deleted"}}
	require.NoError(t, repo.DeleteServiceHostname(ctx, "api", delEvt))
	_, err = repo.GetServiceHostname(ctx, "api")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	// Deleting an absent association is not found.
	err = repo.DeleteServiceHostname(ctx, "api", delEvt)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}

func TestDNSRepo_RecordChangedWritesOutboxRow(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()
	payload := dns.RecordChangedEvent{ZoneID: "z1", RecordID: "r1", Action: "deleted"}
	require.NoError(t, repo.RecordChanged(ctx, eventbus.OutboxEvent{ID: "evt-x", Topic: dns.TopicRecordChanged, Payload: payload}))

	row, err := store.Outbox.Unpublished(ctx, 10)
	require.NoError(t, err)
	require.Len(t, row, 1)
	var got dns.RecordChangedEvent
	require.NoError(t, json.Unmarshal(row[0].Payload, &got))
	assert.Equal(t, "deleted", got.Action)
}

// Exposure work takes the provider slot only while a revert may run, so the read must see each way one can.
func TestDNSRepo_TrialsLive_OnWhileSwitchedOnOrARevertIsUnderWay(t *testing.T) {
	repo := newTestStore(t).DNS
	ctx := t.Context()
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	live := func() bool {
		t.Helper()
		got, err := repo.TrialsLive(ctx)
		require.NoError(t, err)
		return got
	}
	setTrials := func(on bool) {
		t.Helper()
		require.NoError(t, repo.SaveTrialSettings(ctx, dns.TrialSettings{Enabled: on, WindowSeconds: 60, UpdatedBy: "alice", UpdatedAt: start}))
	}
	onTrial := func(id string) {
		t.Helper()
		g := dns.Gateway{ID: "gw-" + id, Kind: dns.GatewayProxy, DockerNetwork: "net-" + id, Machine: "host1", CreatedAt: start, UpdatedAt: start}
		applies, err := repo.SaveGatewayOnTrial(ctx, g, dns.Trial{ID: id, GatewayID: g.ID, Label: id, State: dns.TrialPending, Deadline: start.Add(time.Minute), CreatedAt: start})
		require.NoError(t, err)
		require.NotNil(t, applies)
	}

	assert.False(t, live(), "never switched on")
	setTrials(true)
	assert.True(t, live(), "switched on")
	onTrial("tr-1")
	setTrials(false)
	assert.False(t, live(), "switching off confirms the pending trial, so nothing is left to revert")

	setTrials(true)
	onTrial("tr-2")
	won, err := repo.ClaimTrial(ctx, "tr-2", start.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, won)
	setTrials(false)
	assert.True(t, live(), "a revert under way is still live with the switch off")
}

// The banner reads this list, so a trial whose revert failed must stay in it while open-trial work never sees it.
func TestDNSRepo_ListTrialsToShow_KeepsAFailedRevertThatOpenTrialsLeaveOut(t *testing.T) {
	repo := newTestStore(t).DNS
	ctx := t.Context()
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	require.NoError(t, repo.SaveTrialSettings(ctx, dns.TrialSettings{Enabled: true, WindowSeconds: 60, UpdatedBy: "alice", UpdatedAt: start}))
	g := dns.Gateway{ID: "gw-1", Kind: dns.GatewayProxy, DockerNetwork: "acme_net", Machine: "host1", CreatedAt: start, UpdatedAt: start}
	_, err := repo.SaveGatewayOnTrial(ctx, g, dns.Trial{ID: "tr-1", GatewayID: g.ID, Label: "gw", State: dns.TrialPending, Deadline: start, CreatedAt: start})
	require.NoError(t, err)
	won, err := repo.ClaimTrial(ctx, "tr-1", start)
	require.NoError(t, err)
	require.True(t, won)
	require.NoError(t, repo.SettleTrial(ctx, "tr-1", dns.TrialReverting, dns.TrialFailed, "", start, ""))

	shown, err := repo.ListTrialsToShow(ctx)
	require.NoError(t, err)
	require.Len(t, shown, 1)
	assert.Equal(t, dns.TrialFailed, shown[0].State)
	open, err := repo.ListOpenTrials(ctx)
	require.NoError(t, err)
	assert.Empty(t, open)
}
