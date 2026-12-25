package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestDNSRepo_TunnelRoundTrip(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	_, err := repo.GetTunnel(ctx, "t1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound), "no tunnel before save")

	now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	tunnel := dns.Tunnel{
		ID: "t1", Name: "tunnel-1", AccountID: "acct-1", Status: "inactive",
		Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com",
		RecordID: "r1", RecordAdopted: true, RecordBefore: &dns.RecordInput{Type: dns.RecordA, Name: "app.example.com", Content: "192.0.2.7", TTL: 300},
		LeftRecords: []dns.LeftRecord{{ID: "r7", RecordInput: dns.RecordInput{Type: dns.RecordCNAME, Name: "nexul.example.com", Content: "t1.cfargotunnel.com", TTL: 1, Proxied: true}}}, Service: "http://localhost:80", Token: "cipher-token",
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.SaveTunnel(ctx, tunnel))

	got, err := repo.GetTunnel(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, "tunnel-1", got.Name)
	assert.Equal(t, "cipher-token", got.Token, "token blob round-trips untouched")
	assert.Equal(t, "app.example.com", got.Hostname)
	assert.True(t, got.RecordAdopted)
	assert.Equal(t, tunnel.RecordBefore, got.RecordBefore)
	assert.Equal(t, tunnel.LeftRecords, got.LeftRecords)

	tunnels, err := repo.ListTunnels(ctx)
	require.NoError(t, err)
	assert.Len(t, tunnels, 1)
}

func TestDNSRepo_TunnelUpsert(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	require.NoError(t, repo.SaveTunnel(ctx, dns.Tunnel{ID: "t1", Name: "one"}))
	require.NoError(t, repo.SaveTunnel(ctx, dns.Tunnel{ID: "t1", Name: "renamed", Hostname: "app.example.com"}))

	got, err := repo.GetTunnel(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, "renamed", got.Name)
	assert.Equal(t, "app.example.com", got.Hostname)

	tunnels, err := repo.ListTunnels(ctx)
	require.NoError(t, err)
	assert.Len(t, tunnels, 1, "upsert replaces, never duplicates")
}

func TestDNSRepo_UpdateTunnelStatus_ChangesOnlyTheStatus(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	require.NoError(t, repo.SaveTunnel(ctx, dns.Tunnel{ID: "t1", Name: "one", Status: "inactive", Token: "cipher-token"}))
	require.NoError(t, repo.UpdateTunnelStatus(ctx, "t1", "healthy"))

	got, err := repo.GetTunnel(ctx, "t1")
	require.NoError(t, err)
	assert.Equal(t, "healthy", got.Status)
	assert.Equal(t, "one", got.Name)
	assert.Equal(t, "cipher-token", got.Token)
}

func TestDNSRepo_TunnelSaveWithOutbox(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	evt := eventbus.OutboxEvent{ID: "e1", Topic: dns.TopicTunnelChanged, Payload: dns.TunnelChangedEvent{TunnelID: "t1", Action: "created"}}
	require.NoError(t, repo.SaveTunnel(ctx, dns.Tunnel{ID: "t1", Name: "one"}, evt))

	events, err := store.Outbox.Unpublished(ctx, 50)
	require.NoError(t, err)
	found := false
	for _, e := range events {
		if e.ID == "e1" && e.Topic == dns.TopicTunnelChanged {
			found = true
		}
	}
	assert.True(t, found, "tunnel_changed outbox row written in the same tx")
}

func TestDNSRepo_TunnelDelete(t *testing.T) {
	store := newTestStore(t)
	repo := store.DNS
	ctx := context.Background()

	require.NoError(t, repo.SaveTunnel(ctx, dns.Tunnel{ID: "t1", Name: "one"}))
	require.NoError(t, repo.DeleteTunnel(ctx, "t1", eventbus.OutboxEvent{
		ID: "e1", Topic: dns.TopicTunnelChanged, Payload: dns.TunnelChangedEvent{TunnelID: "t1", Action: "deleted"},
	}))

	_, err := repo.GetTunnel(ctx, "t1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	err = repo.DeleteTunnel(ctx, "t1")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound), "deleting an absent tunnel is an error")
}

func TestDNSRepo_AccessServiceTokenRoundTrip(t *testing.T) {
	repo := newTestStore(t).DNS
	ctx := t.Context()

	_, err := repo.GetAccessServiceToken(ctx)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "no token before save")
	assert.ErrorIs(t, repo.DeleteAccessServiceToken(ctx), apperrs.ErrNotFound, "deleting nothing reports it")

	created := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	require.NoError(t, repo.SaveAccessServiceToken(ctx, dns.ServiceToken{
		ID: "st-1", ClientID: "cid", ClientSecret: "cipher-1", CreatedAt: created, UpdatedAt: created,
	}))
	rotated := created.Add(time.Hour)
	require.NoError(t, repo.SaveAccessServiceToken(ctx, dns.ServiceToken{
		ID: "st-1", ClientID: "cid", ClientSecret: "cipher-2", CreatedAt: rotated, UpdatedAt: rotated,
	}))

	got, err := repo.GetAccessServiceToken(ctx)
	require.NoError(t, err)
	assert.Equal(t, dns.ServiceToken{ID: "st-1", ClientID: "cid", ClientSecret: "cipher-2", CreatedAt: created, UpdatedAt: rotated}, *got,
		"a second save replaces the one row and keeps its creation time")

	require.NoError(t, repo.DeleteAccessServiceToken(ctx))
	_, err = repo.GetAccessServiceToken(ctx)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}
