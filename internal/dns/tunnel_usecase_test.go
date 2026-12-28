package dns

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// newTunnelService wires a Service over fakes with tunnel provider + provisioner.
func newTunnelService(repo *fakeRepo, tunnel *fakeTunnelProvider, prov *fakeProvisioner) *Service {
	cfg := Config{
		Repo:           repo,
		Provider:       newFakeProvider(),
		TunnelProvider: tunnel,
		EncryptionKey:  []byte("0123456789abcdef0123456789abcdef"),
		Settings:       &fakeSettings{instanceURL: "https://deploy.example.com"},
		Tokens:         &fakeTokenProvider{token: "at"},
		Resolver:       fakeResolver{},
		Now:            func() time.Time { return time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC) },
	}
	if prov != nil {
		cfg.Provisioner = prov
	}
	return NewService(cfg)
}

func TestService_CreateTunnel(t *testing.T) {
	t.Run("creates tunnel and stores token encrypted", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		got, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "tunnel-1"})
		require.NoError(t, err)
		assert.Equal(t, "tunnel-1", got.ID)
		assert.Equal(t, "tunnel-1", got.Name)
		assert.NotContains(t, got.Token, "tunnel-token", "token must be encrypted at rest")
		stored, err := repo.GetTunnel(context.Background(), "tunnel-1")
		require.NoError(t, err)
		assert.NotContains(t, stored.Token, "tunnel-token-1")
		assert.Contains(t, repo.topics(), TopicTunnelChanged)
	})

	t.Run("same name again returns the stored tunnel without a second provider call", func(t *testing.T) {
		repo := newFakeRepo()
		tunnel := newFakeTunnelProvider()
		s := newTunnelService(repo, tunnel, nil)
		first, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "tunnel-1"})
		require.NoError(t, err)
		tunnel.createErr = errBoom
		again, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "tunnel-1"})
		require.NoError(t, err)
		assert.Equal(t, first.ID, again.ID)
	})

	t.Run("empty name is invalid", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		_, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "  "})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("provider error is classified", func(t *testing.T) {
		tunnel := newFakeTunnelProvider()
		tunnel.createErr = apperrs.Retryable(errBoom)
		s := newTunnelService(newFakeRepo(), tunnel, nil)
		_, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "t"})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrRetryable))
	})

	t.Run("no tunnel provider is invalid", func(t *testing.T) {
		cfg := Config{
			Repo:          newFakeRepo(),
			Provider:      newFakeProvider(),
			Tokens:        &fakeTokenProvider{token: "cf-token"},
			EncryptionKey: testKey(),
			Now:           time.Now,
		}
		s := NewService(cfg)
		_, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "t"})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestService_GetTunnel(t *testing.T) {
	t.Run("returns stored tunnel", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "a"}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		got, err := s.GetTunnel(context.Background(), "t1")
		require.NoError(t, err)
		assert.Equal(t, "t1", got.ID)
	})

	t.Run("missing tunnel is not found", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		_, err := s.GetTunnel(context.Background(), "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})

	t.Run("empty id is invalid", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		_, err := s.GetTunnel(context.Background(), " ")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestService_RouteTunnelHostname(t *testing.T) {
	t.Run("routes hostname via ingress + CNAME record", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1"}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		got, err := s.RouteTunnelHostname(context.Background(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://localhost:80",
		})
		require.NoError(t, err)
		assert.Equal(t, "app.example.com", got.Hostname)
		assert.Equal(t, "r1", got.RecordID)
		assert.Equal(t, "http://localhost:80", got.Service)
		stored, err := repo.GetTunnel(context.Background(), "t1")
		require.NoError(t, err)
		assert.Equal(t, "app.example.com", stored.Hostname)
		assert.Contains(t, repo.topics(), TopicTunnelChanged)
		assert.Contains(t, repo.topics(), TopicRecordChanged)
	})

	// Each once refused every later try, so an instance's own address could never be set again.
	for name, left := range map[string]struct {
		recordID string
		records  []Record
		want     string
	}{
		"takes the record a stopped attempt made": {"", []Record{{ID: "left", ZoneID: "z1", Type: RecordCNAME, Name: "app.example.com", Content: "t1.cfargotunnel.com", Proxied: true}}, "left"},
		"makes a record deleted at the provider":  {"gone", nil, "r1"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, dnsp := newFakeRepo(), newFakeProvider()
			dnsp.records["z1"] = left.records
			require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "tunnel-1", ZoneID: "z1", RecordID: left.recordID}))
			tunnels := newFakeTunnelProvider()
			got, err := newTunnelServiceWith(repo, dnsp, tunnels, nil, "https://deploy.example.com").RouteTunnelHostname(t.Context(), RouteTunnelInput{
				TunnelID: "t1", Hostname: "App.example.com.", ZoneID: "z1", Zone: "example.com", Service: "http://web:80",
			})
			require.NoError(t, err)
			assert.Equal(t, left.want, got.RecordID)
			assert.Len(t, dnsp.records["z1"], 1)
			require.Len(t, tunnels.routeCalls, 1)
			assert.Equal(t, "app.example.com", tunnels.routeCalls[0].Hostname, "a rule for the name as typed matches no request")
		})
	}

	t.Run("the CNAME is proxied and re-routing updates it in place", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1"}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		first, err := s.RouteTunnelHostname(context.Background(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://web:80",
		})
		require.NoError(t, err)
		again, err := s.RouteTunnelHostname(context.Background(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app2.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://web:80",
		})
		require.NoError(t, err)
		assert.Equal(t, first.RecordID, again.RecordID, "same tunnel keeps one record")
		records, err := s.provider.ListRecords(context.Background(), "z1")
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.True(t, records[0].Proxied, "cfargotunnel CNAMEs must be proxied")
		assert.Equal(t, "app2.example.com", records[0].Name)
	})

	t.Run("a hostname in another zone takes its record along", func(t *testing.T) {
		repo, dnsp := newFakeRepo(), newFakeProvider()
		dnsp.records["z1"] = []Record{{ID: "old", ZoneID: "z1", Type: RecordCNAME, Name: "app.example.com", Content: "t1.cfargotunnel.com"}, {ID: "theirs", ZoneID: "z1", Name: "example.com"}}
		require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "tunnel-1", Hostname: "app.example.com", ZoneID: "z1", RecordID: "old"}))
		got, err := newTunnelServiceOver(repo, dnsp).RouteTunnelHostname(t.Context(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.org", ZoneID: "z2", Zone: "example.org", Service: "http://web:80",
		})
		require.NoError(t, err)
		assert.Equal(t, "z2", got.ZoneID)
		assert.Len(t, dnsp.records["z2"], 1)
		require.Len(t, dnsp.records["z1"], 1, "nothing in Nexul knows of the old record any more, so nobody would ever remove it")
		assert.Equal(t, "theirs", dnsp.records["z1"][0].ID)
	})

	t.Run("the instance's own address keeps its record while its tunnel is routed in another zone", func(t *testing.T) {
		repo, dnsp := newFakeRepo(), newFakeProvider()
		dnsp.records["z1"] = []Record{{ID: "old", ZoneID: "z1", Type: RecordCNAME, Name: "deploy.example.com", Content: "t1.cfargotunnel.com"}}
		require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "tunnel-1", Hostname: "deploy.example.com", ZoneID: "z1", RecordID: "old"}))
		got, err := newTunnelServiceOver(repo, dnsp).RouteTunnelHostname(t.Context(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "deploy.example.org", ZoneID: "z2", Zone: "example.org", Service: "http://nexul:8080",
		})
		require.NoError(t, err)
		assert.Equal(t, "z2", got.ZoneID)
		assert.Len(t, dnsp.records["z1"], 1, "everybody still opens Nexul there")
	})

	for name, before := range map[string][]TunnelRoute{
		"a hostname whose record is refused is routed nowhere":      nil,
		"a hostname whose record is refused is routed where it was": {{Hostname: "app.example.com", Service: "http://theirs:80"}},
	} {
		t.Run(name, func(t *testing.T) {
			repo, dnsp, tunnels := newFakeRepo(), newFakeProvider(), newFakeTunnelProvider()
			dnsp.createErr = fmt.Errorf("%w: a record with that name exists", apperrs.ErrConflict)
			for _, r := range before {
				require.NoError(t, tunnels.RouteTunnelHostname(t.Context(), "t1", r))
			}
			was := Tunnel{ID: "t1", Name: "tunnel-1", Hostname: "old.example.com", Service: "http://web:80"}
			require.NoError(t, repo.SaveTunnel(t.Context(), was))
			s := newTunnelServiceOver(repo, dnsp)
			s.tunnel = tunnels
			_, err := s.RouteTunnelHostname(t.Context(), RouteTunnelInput{TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://web:8080"})
			require.ErrorIs(t, err, apperrs.ErrConflict)

			routes, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
			require.NoError(t, err)
			assert.Equal(t, before, routes)
			kept, err := repo.GetTunnel(t.Context(), "t1")
			require.NoError(t, err)
			assert.Equal(t, []string{was.Hostname, was.Service}, []string{kept.Hostname, kept.Service}, "deleting the tunnel would look for a hostname it never served")
		})
	}

	t.Run("a service's hostname is refused before anything is routed", func(t *testing.T) {
		repo, dnsp := newFakeRepo(), newFakeProvider()
		dnsp.records["z1"] = []Record{{ID: "theirs", ZoneID: "z1", Type: RecordCNAME, Name: "app.example.com", Content: "t1.cfargotunnel.com"}}
		require.NoError(t, repo.UpsertServiceHostname(t.Context(), ServiceHostname{Service: "app", Hostname: "app.example.com", ZoneID: "z1", RecordID: "theirs"}))
		require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "tunnel-1"}))
		_, err := newTunnelServiceOver(repo, dnsp).RouteTunnelHostname(t.Context(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://web:80",
		})
		require.ErrorIs(t, err, apperrs.ErrConflict, "deleting the tunnel would take the service's record away")
		kept, err := repo.GetTunnel(t.Context(), "t1")
		require.NoError(t, err)
		assert.Empty(t, kept.Hostname)
	})

	t.Run("no local service routes to this instance", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1"}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		s.origin = "http://host.docker.internal:5123"
		got, err := s.RouteTunnelHostname(t.Context(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com",
		})
		require.NoError(t, err)
		assert.Equal(t, "http://host.docker.internal:5123", got.Service)
	})

	t.Run("no local service and no instance origin is invalid", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1"}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		_, err := s.RouteTunnelHostname(t.Context(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com",
		})
		assert.ErrorIs(t, err, apperrs.ErrInvalid)
	})

	t.Run("invalid input rejected", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		_, err := s.RouteTunnelHostname(context.Background(), RouteTunnelInput{TunnelID: "", Hostname: "x"})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("ingress failure classified", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1"}))
		tunnel := newFakeTunnelProvider()
		tunnel.routeErr = apperrs.Retryable(errBoom)
		s := newTunnelService(repo, tunnel, nil)
		_, err := s.RouteTunnelHostname(context.Background(), RouteTunnelInput{
			TunnelID: "t1", Hostname: "app.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://localhost:80",
		})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrRetryable))
	})
}

func TestService_RotateTunnelCredentials(t *testing.T) {
	t.Run("rotates token and stores encrypted", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1", Token: "old-enc"}))
		tunnel := newFakeTunnelProvider()
		tunnel.rotated = "brand-new-token"
		s := newTunnelService(repo, tunnel, nil)
		got, err := s.RotateTunnelCredentials(context.Background(), "t1")
		require.NoError(t, err)
		assert.Equal(t, "t1", got.ID)
		stored, err := repo.GetTunnel(context.Background(), "t1")
		require.NoError(t, err)
		assert.NotContains(t, stored.Token, "brand-new-token")
		assert.Contains(t, repo.topics(), TopicTunnelChanged)
	})

	// The old token is dead by then: kept, it would be what the next deploy of cloudflared starts with, and nothing would connect.
	t.Run("keeps the new token when the old connections could not be dropped", func(t *testing.T) {
		repo, tunnel := newFakeRepo(), newFakeTunnelProvider()
		require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "one", Token: "old"}))
		tunnel.rotated, tunnel.rotateErr = "brand-new-token", apperrs.Retryable(errBoom)
		s := newTunnelService(repo, tunnel, nil)
		_, err := s.RotateTunnelCredentials(t.Context(), "t1")
		require.ErrorIs(t, err, apperrs.ErrRetryable, "whoever rotated hears that the old connections may still be up")
		stored, err := repo.GetTunnel(t.Context(), "t1")
		require.NoError(t, err)
		token, err := s.decryptTunnelToken(stored.Token)
		require.NoError(t, err)
		assert.Equal(t, "brand-new-token", token)
	})

	t.Run("empty id is invalid", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		_, err := s.RotateTunnelCredentials(context.Background(), "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("missing tunnel is not found", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		_, err := s.RotateTunnelCredentials(context.Background(), "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
}

func TestService_DeleteTunnel(t *testing.T) {
	t.Run("deletes at provider and locally", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1"}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		require.NoError(t, errOf(s.DeleteTunnel(context.Background(), "t1")))
		_, err := repo.GetTunnel(context.Background(), "t1")
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
		assert.Contains(t, repo.topics(), TopicTunnelChanged)
	})

	t.Run("empty id is invalid", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		err := errOf(s.DeleteTunnel(context.Background(), " "))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("missing tunnel is not found", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), nil)
		err := errOf(s.DeleteTunnel(context.Background(), "nope"))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})

	t.Run("provider delete error surfaces", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1"}))
		tunnel := newFakeTunnelProvider()
		tunnel.deleteErr = apperrs.Retryable(errBoom)
		s := newTunnelService(repo, tunnel, nil)
		err := errOf(s.DeleteTunnel(context.Background(), "t1"))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrRetryable))
	})
}

// newTunnelServiceOver is newTunnelService with the DNS provider the test also reads back.
func newTunnelServiceOver(repo *fakeRepo, dnsp *fakeProvider) *Service {
	return newTunnelServiceWith(repo, dnsp, newFakeTunnelProvider(), nil, "https://deploy.example.com")
}

// newTunnelServiceWith also sets the instance URL and the lookup that resolves a tunnel's cloudflared stack.
func newTunnelServiceWith(repo *fakeRepo, dnsp *fakeProvider, tunnels *fakeTunnelProvider, containers ContainerLookup, instanceURL string) *Service {
	return NewService(Config{
		Repo:           repo,
		Provider:       dnsp,
		TunnelProvider: tunnels,
		Containers:     containers,
		EncryptionKey:  []byte("0123456789abcdef0123456789abcdef"),
		Settings:       &fakeSettings{instanceURL: instanceURL},
		Tokens:         &fakeTokenProvider{token: "at"},
		Resolver:       fakeResolver{},
		Now:            func() time.Time { return time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC) },
	})
}

func TestService_DeleteTunnel_RefusedWhileInUse(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Name: "edge", AgentServiceID: "s-agent"}))
	require.NoError(t, repo.SaveGateway(ctx, Gateway{ID: "g1", Kind: GatewayTunnel, DockerNetwork: "web", TunnelID: "t1"}))
	require.NoError(t, repo.SaveGateway(ctx, Gateway{ID: "g2", Kind: GatewayTunnel, DockerNetwork: "other", TunnelID: "t2"}))
	require.NoError(t, repo.SaveExposure(ctx, Exposure{ID: "e1", GatewayID: "g1", Hostname: "app.example.com"}))
	require.NoError(t, repo.SaveExposure(ctx, Exposure{ID: "e2", GatewayID: "g1", Hostname: "api.example.com"}))
	require.NoError(t, repo.SaveExposure(ctx, Exposure{ID: "e3", GatewayID: "g2", Hostname: "elsewhere.example.com"}))
	tunnels := newFakeTunnelProvider()
	tunnels.tunnels["t1"] = &Tunnel{ID: "t1"}
	containers := newFakeContainerLookup()
	containers.add("cloudflared-edge", ExposureTarget{ContainerID: "c-agent", Name: "cloudflared-edge", StackID: "s-agent"})
	s := newTunnelServiceWith(repo, newFakeProvider(), tunnels, containers, "https://deploy.example.com")

	err := errOf(s.DeleteTunnel(ctx, "t1"))

	var inUse *apperrs.InUseError
	require.ErrorAs(t, err, &inUse)
	assert.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ElementsMatch(t, []string{"app.example.com", "api.example.com", "gateway on network web", "cloudflared stack cloudflared-edge"}, inUse.Users)
	assert.Contains(t, err.Error(), "edit or remove them first")
	_, getErr := repo.GetTunnel(ctx, "t1")
	require.NoError(t, getErr, "the refused tunnel stays")
	assert.Contains(t, tunnels.tunnels, "t1", "and so does its provider side")
}

func TestService_DeleteTunnel_RefusedWhileItServesTheInstanceAddress(t *testing.T) {
	for name, hostname := range map[string]string{"its hostname": "nexul.example.com", "one it had before its hostname was moved": "new.example.com"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			repo, dnsp := newFakeRepo(), newFakeProvider()
			dnsp.records["z1"] = []Record{{ID: "r1", ZoneID: "z1", Type: RecordCNAME, Name: "nexul.example.com", Content: "t1.cfargotunnel.com"}}
			require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Name: "edge", Hostname: hostname, ZoneID: "z1", RecordID: "r1"}))
			s := newTunnelServiceWith(repo, dnsp, newFakeTunnelProvider(), nil, "https://Nexul.example.com:8443")

			err := errOf(s.DeleteTunnel(ctx, "t1"))

			var inUse *apperrs.InUseError
			require.ErrorAs(t, err, &inUse)
			assert.Equal(t, []string{"this instance's address nexul.example.com"}, inUse.Users)
			_, getErr := repo.GetTunnel(ctx, "t1")
			require.NoError(t, getErr, "the refused tunnel stays")
		})
	}
}

func TestService_DeleteTunnel_RemovedCloudflaredStackNoLongerBlocks(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Name: "edge", AgentServiceID: "s-gone"}))
	s := newTunnelServiceWith(repo, newFakeProvider(), newFakeTunnelProvider(), newFakeContainerLookup(), "https://deploy.example.com")

	require.NoError(t, errOf(s.DeleteTunnel(ctx, "t1")))
}

func TestService_DeleteTunnel_RemovesItsCNAME(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	dnsp := newFakeProvider()
	dnsp.records["z1"] = []Record{
		{ID: "r1", ZoneID: "z1", Type: RecordCNAME, Name: "nexul.example.com", Content: "t1.cfargotunnel.com"},
		{ID: "r2", ZoneID: "z1", Type: RecordA, Name: "api.example.com", Content: "203.0.113.10"},
	}
	require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Name: "edge", Hostname: "nexul.example.com", ZoneID: "z1", Zone: "example.com", RecordID: "r1"}))
	s := newTunnelServiceOver(repo, dnsp)

	require.NoError(t, errOf(s.DeleteTunnel(ctx, "t1")))

	assert.Equal(t, []Record{{ID: "r2", ZoneID: "z1", Type: RecordA, Name: "api.example.com", Content: "203.0.113.10"}}, dnsp.records["z1"])
	assert.Contains(t, repo.topics(), TopicRecordChanged)
	assert.Contains(t, repo.topics(), TopicTunnelChanged)
}

func TestService_DeleteTunnel_FailedCNAMERemovalKeepsTheRowForARetry(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	dnsp := newFakeProvider()
	dnsp.records["z1"] = []Record{{ID: "r1", ZoneID: "z1", Type: RecordCNAME, Name: "nexul.example.com", Content: "t1.cfargotunnel.com"}}
	require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Name: "edge", ZoneID: "z1", RecordID: "r1"}))
	s := newTunnelServiceOver(repo, dnsp)
	dnsp.deleteErr = apperrs.Retryable(errBoom)

	require.ErrorIs(t, errOf(s.DeleteTunnel(ctx, "t1")), apperrs.ErrRetryable)
	_, err := repo.GetTunnel(ctx, "t1")
	require.NoError(t, err)

	dnsp.deleteErr = nil
	require.NoError(t, errOf(s.DeleteTunnel(ctx, "t1")))
	assert.Empty(t, dnsp.records["z1"])
}

func TestService_CreateTunnel_TokenEncryptionErrors(t *testing.T) {
	t.Run("missing encryption key is invalid", func(t *testing.T) {
		cfg := Config{
			Repo:           newFakeRepo(),
			Provider:       newFakeProvider(),
			TunnelProvider: newFakeTunnelProvider(),
			Settings:       &fakeSettings{instanceURL: "https://deploy.example.com"},
			Now:            time.Now,
		}
		s := NewService(cfg)
		_, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "t"})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("constructor resolves from the token provider", func(t *testing.T) {
		cfg := Config{
			Repo:          newFakeRepo(),
			Provider:      newFakeProvider(),
			EncryptionKey: testKey(),
			Settings:      &fakeSettings{instanceURL: "https://deploy.example.com"},
			Tokens:        &fakeTokenProvider{token: "at"},
			NewTunnelProvider: func(_ context.Context, _, _ string) (TunnelProvider, error) {
				return newFakeTunnelProvider(), nil
			},
			Now: time.Now,
		}
		s := NewService(cfg)
		got, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "t"})
		require.NoError(t, err)
		assert.NotEmpty(t, got.ID)
	})

	t.Run("constructor error surfaces", func(t *testing.T) {
		cfg := Config{
			Repo:          newFakeRepo(),
			Provider:      newFakeProvider(),
			Tokens:        &fakeTokenProvider{token: "cf-token"},
			EncryptionKey: testKey(),
			Settings:      &fakeSettings{instanceURL: "https://deploy.example.com"},
			NewTunnelProvider: func(_ context.Context, _, _ string) (TunnelProvider, error) {
				return nil, errBoom
			},
			Now: time.Now,
		}
		s := NewService(cfg)
		_, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "t"})
		require.Error(t, err)
		assert.ErrorIs(t, err, errBoom)
	})
}

// The web's provision call carries no health URL, and the service model requires one; the agent supplies its own.
func TestService_ProvisionTunnelAgent_DefaultsHealthURL(t *testing.T) {
	repo := newFakeRepo()
	key := []byte("0123456789abcdef0123456789abcdef")
	enc, err := encryptTunnelTokenForTest(key, "secret")
	require.NoError(t, err)
	require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "instance", Token: enc}))
	prov := &fakeProvisioner{}
	s := newTunnelService(repo, newFakeTunnelProvider(), prov)
	_, err = s.ProvisionTunnelAgent(context.Background(), "t1", AgentSpec{Target: "instance", DockerNetwork: "nexul_default"})
	require.NoError(t, err)
	require.Len(t, prov.calls, 1)
	assert.Equal(t, cloudflaredHealthURL, prov.calls[0].HealthURL)
	assert.Equal(t, "run", prov.calls[0].Strategy)
}

// TunnelStatus reflects the connector state Cloudflare reports, never the stale stored row, and never the token.
func TestService_TunnelStatus_ReadsProviderLive(t *testing.T) {
	repo := newFakeRepo()
	tunnel := newFakeTunnelProvider()
	s := newTunnelService(repo, tunnel, nil)
	created, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "instance"})
	require.NoError(t, err)
	tunnel.mu.Lock()
	tunnel.tunnels[created.ID].Status = "healthy"
	tunnel.mu.Unlock()

	got, err := s.TunnelStatus(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, "healthy", got.Status)
	assert.Empty(t, got.Token)
}

// A restore without the old auth secret leaves a token nobody can open, and the web app has no button that rotates it.
func TestService_ProvisionTunnelAgent_ATokenItCannotOpen_IsFetchedAgain(t *testing.T) {
	repo, tunnel, prov := newFakeRepo(), newFakeTunnelProvider(), &fakeProvisioner{result: &AgentProvisioned{ServiceID: "svc-1"}}
	sealed, err := crypto.Encrypt([]byte("another key another key another "), []byte("old"))
	require.NoError(t, err)
	require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "tunnel-1", Token: sealed}))
	s := newTunnelService(repo, tunnel, prov)
	tunnel.tokenErr = apperrs.ErrUnauthorized
	_, err = s.ProvisionTunnelAgent(t.Context(), "t1", AgentSpec{Target: "m1"})
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	assert.Empty(t, prov.calls)

	tunnel.tokenErr = nil
	_, err = s.ProvisionTunnelAgent(t.Context(), "t1", AgentSpec{Target: "m1"})
	require.NoError(t, err)
	assert.Equal(t, "current-token-t1", prov.calls[0].Env["TUNNEL_TOKEN"])
	stored, err := repo.GetTunnel(t.Context(), "t1")
	require.NoError(t, err)
	kept, err := s.decryptTunnelToken(stored.Token)
	require.NoError(t, err)
	assert.Equal(t, "current-token-t1", kept)
}

func TestRouteTunnelInput_Validate(t *testing.T) {
	valid := RouteTunnelInput{TunnelID: "t", Hostname: "h.example.com", ZoneID: "z", Zone: "example.com", Service: "http://localhost:80"}
	require.NoError(t, valid.Validate())
	for name, mutate := range map[string]func(*RouteTunnelInput){
		"empty tunnel id": func(in *RouteTunnelInput) { in.TunnelID = " " },
		"empty hostname":  func(in *RouteTunnelInput) { in.Hostname = "" },
		"empty zone id":   func(in *RouteTunnelInput) { in.ZoneID = "" },
		"empty zone":      func(in *RouteTunnelInput) { in.Zone = " " },
		"empty service":   func(in *RouteTunnelInput) { in.Service = "" },
	} {
		t.Run(name, func(t *testing.T) {
			in := valid
			mutate(&in)
			require.Error(t, in.Validate())
		})
	}
}

func TestService_ListTunnels_RepoError(t *testing.T) {
	repo := newFakeRepo()
	repo.tunnelErr = errBoom
	s := newTunnelService(repo, newFakeTunnelProvider(), nil)
	_, err := s.ListTunnels(context.Background())
	require.Error(t, err)
	assert.ErrorIs(t, err, errBoom)
}

func TestService_ListTunnels_RefreshesStatuses(t *testing.T) {
	tests := []struct {
		name          string
		stored        []Tunnel
		live          []Tunnel
		listErr       error
		statusErr     error
		wantStatus    map[string]string
		wantStored    map[string]string
		wantListCalls int
	}{
		{
			name:          "provider unreachable returns the stored rows",
			stored:        []Tunnel{{ID: "t1", AccountID: "a1", Status: "inactive"}},
			live:          []Tunnel{{ID: "t1", Status: "healthy"}},
			listErr:       errBoom,
			wantStatus:    map[string]string{"t1": "inactive"},
			wantStored:    map[string]string{"t1": "inactive"},
			wantListCalls: 1,
		},
		{
			name:          "a failed write still answers with the live status",
			stored:        []Tunnel{{ID: "t1", AccountID: "a1", Status: "inactive"}},
			live:          []Tunnel{{ID: "t1", Status: "healthy"}},
			statusErr:     errBoom,
			wantStatus:    map[string]string{"t1": "healthy"},
			wantStored:    map[string]string{"t1": "inactive"},
			wantListCalls: 1,
		},
		{
			name:          "a tunnel the provider no longer lists keeps its stored status",
			stored:        []Tunnel{{ID: "t1", AccountID: "a1", Status: "healthy"}},
			wantStatus:    map[string]string{"t1": "healthy"},
			wantStored:    map[string]string{"t1": "healthy"},
			wantListCalls: 1,
		},
		{
			name:          "live status is returned and stored",
			stored:        []Tunnel{{ID: "t1", AccountID: "a1", Status: "inactive"}, {ID: "t2", AccountID: "a1", Status: "healthy"}},
			live:          []Tunnel{{ID: "t1", Status: "healthy"}, {ID: "t2", Status: "down"}},
			wantStatus:    map[string]string{"t1": "healthy", "t2": "down"},
			wantStored:    map[string]string{"t1": "healthy", "t2": "down"},
			wantListCalls: 1,
		},
		{
			name: "one provider call per account, not per tunnel",
			stored: []Tunnel{
				{ID: "t1", AccountID: "a1", Status: "inactive"}, {ID: "t2", AccountID: "a1", Status: "inactive"},
				{ID: "t3", AccountID: "a2", Status: "inactive"},
			},
			live:          []Tunnel{{ID: "t1", Status: "healthy"}, {ID: "t2", Status: "healthy"}, {ID: "t3", Status: "healthy"}},
			wantStatus:    map[string]string{"t1": "healthy", "t2": "healthy", "t3": "healthy"},
			wantStored:    map[string]string{"t1": "healthy", "t2": "healthy", "t3": "healthy"},
			wantListCalls: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := newFakeRepo()
			for _, row := range tc.stored {
				require.NoError(t, repo.SaveTunnel(ctx, row))
			}
			repo.statusErr = tc.statusErr
			provider := newFakeTunnelProvider()
			provider.listErr = tc.listErr
			for _, row := range tc.live {
				provider.tunnels[row.ID] = &Tunnel{ID: row.ID, Status: row.Status}
			}
			s := newTunnelService(repo, provider, nil)

			got, err := s.ListTunnels(ctx)
			require.NoError(t, err)

			gotStatus := map[string]string{}
			for _, row := range got {
				gotStatus[row.ID] = row.Status
			}
			assert.Equal(t, tc.wantStatus, gotStatus)
			gotStored := map[string]string{}
			for id, row := range repo.tunnels {
				gotStored[id] = row.Status
			}
			assert.Equal(t, tc.wantStored, gotStored)
			assert.Equal(t, tc.wantListCalls, provider.listCalls)
		})
	}
}

func TestService_TunnelStatus_StoresTheLiveStatus(t *testing.T) {
	tests := []struct {
		name       string
		statusErr  error
		wantStored string
	}{
		{name: "stores the live status", wantStored: "healthy"},
		{name: "a failed write still answers with the live status", statusErr: errBoom, wantStored: "inactive"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := newFakeRepo()
			require.NoError(t, repo.SaveTunnel(ctx, Tunnel{ID: "t1", Status: "inactive"}))
			repo.statusErr = tc.statusErr
			provider := newFakeTunnelProvider()
			provider.tunnels["t1"] = &Tunnel{ID: "t1", Status: "healthy"}
			s := newTunnelService(repo, provider, nil)

			got, err := s.TunnelStatus(ctx, "t1")
			require.NoError(t, err)
			assert.Equal(t, "healthy", got.Status)
			assert.Equal(t, tc.wantStored, repo.tunnels["t1"].Status)
		})
	}
}

func TestService_ProvisionTunnelAgent(t *testing.T) {
	t.Run("provisions cloudflared with the tunnel token", func(t *testing.T) {
		repo := newFakeRepo()
		key := []byte("0123456789abcdef0123456789abcdef")
		enc, err := encryptTunnelTokenForTest(key, "the-tunnel-secret")
		require.NoError(t, err)
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Name: "tunnel-1", Token: enc}))
		prov := &fakeProvisioner{}
		s := newTunnelService(repo, newFakeTunnelProvider(), prov)
		got, err := s.ProvisionTunnelAgent(context.Background(), "t1", AgentSpec{
			Target: "10.0.0.1", Name: "cloudflared-tunnel-1",
			Strategy: "run", DockerNetwork: "nexul", HealthURL: "http://localhost:20131/ready",
		})
		require.NoError(t, err)
		assert.Equal(t, "svc-1", got.ServiceID)
		require.Len(t, prov.calls, 1)
		assert.Equal(t, "the-tunnel-secret", prov.calls[0].Env["TUNNEL_TOKEN"], "token is fed to the agent env")
		assert.Equal(t, cloudflaredImage, prov.calls[0].Image, "without an image nothing deploys")
		assert.Equal(t, []string{"tunnel", "--no-autoupdate", "--metrics", "0.0.0.0:20241", "run"}, prov.calls[0].Command, "without tunnel run cloudflared exits")
		assert.Equal(t, "http://localhost:20131/ready", prov.calls[0].HealthURL, "a caller's health URL is kept")
		stored, err := repo.GetTunnel(context.Background(), "t1")
		require.NoError(t, err)
		assert.Equal(t, "svc-1", stored.AgentServiceID)
	})

	t.Run("empty tunnel id is invalid", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), &fakeProvisioner{})
		_, err := s.ProvisionTunnelAgent(context.Background(), "", AgentSpec{})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})

	t.Run("no provisioner wired is a configuration error", func(t *testing.T) {
		repo := newFakeRepo()
		enc, err := encryptTunnelTokenForTest(testKey(), "the-tunnel-secret")
		require.NoError(t, err)
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Token: enc}))
		s := newTunnelService(repo, newFakeTunnelProvider(), nil)
		_, err = s.ProvisionTunnelAgent(context.Background(), "t1", AgentSpec{})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})

	t.Run("provisioner error surfaces", func(t *testing.T) {
		repo := newFakeRepo()
		enc, err := encryptTunnelTokenForTest(testKey(), "the-tunnel-secret")
		require.NoError(t, err)
		require.NoError(t, repo.SaveTunnel(context.Background(), Tunnel{ID: "t1", Token: enc}))
		prov := &fakeProvisioner{err: errBoom}
		s := newTunnelService(repo, newFakeTunnelProvider(), prov)
		_, err = s.ProvisionTunnelAgent(context.Background(), "t1", AgentSpec{Target: "host1"})
		require.Error(t, err)
		assert.ErrorIs(t, err, errBoom)
	})

	t.Run("no machine and no placement is invalid", func(t *testing.T) {
		repo := newFakeRepo()
		enc, err := encryptTunnelTokenForTest(testKey(), "the-tunnel-secret")
		require.NoError(t, err)
		require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Token: enc}))
		prov := &fakeProvisioner{}
		s := newTunnelService(repo, newFakeTunnelProvider(), prov)
		_, err = s.ProvisionTunnelAgent(t.Context(), "t1", AgentSpec{})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.Empty(t, prov.calls)
	})

	t.Run("setup leaves the machine to the instance's placement", func(t *testing.T) {
		repo := newFakeRepo()
		enc, err := encryptTunnelTokenForTest(testKey(), "the-tunnel-secret")
		require.NoError(t, err)
		require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "instance", Token: enc}))
		prov := &fakeProvisioner{}
		s := newTunnelService(repo, newFakeTunnelProvider(), prov)
		s.placement = fakePlacement{machine: "host1"}
		_, err = s.ProvisionTunnelAgent(t.Context(), "t1", AgentSpec{})
		require.NoError(t, err)
		require.Len(t, prov.calls, 1)
		assert.Equal(t, "host1", prov.calls[0].Target)
	})
}

func TestService_ProvisionReverseProxy(t *testing.T) {
	t.Run("deploys Traefik routing the instance URL's host and records the gateway", func(t *testing.T) {
		prov := &fakeProvisioner{}
		repo := newFakeRepo()
		s := newGatewayService(repo, newFakeTunnelProvider(), prov, newFakeContainerLookup())
		got, err := s.ProvisionReverseProxy(t.Context(), AgentSpec{Target: "host1", DockerNetwork: "nexul_default"})
		require.NoError(t, err)
		assert.Equal(t, "svc-1", got.ServiceID)
		require.Len(t, prov.calls, 1)
		spec := prov.calls[0]
		assert.Equal(t, instanceProxyStack, spec.Name)
		assert.Equal(t, "nexul_default", spec.DockerNetwork)
		assert.Equal(t, traefikImage, spec.Image)
		assert.Contains(t, spec.Env[dynamicConfigEnv], "Host(`deploy.example.com`)")
		gws, err := repo.ListGatewaysByMachine(t.Context(), "host1")
		require.NoError(t, err)
		require.Len(t, gws, 1)
		assert.Equal(t, "svc-1", gws[0].ServiceID)
	})

	t.Run("no instance URL deploys Traefik with no route", func(t *testing.T) {
		prov := &fakeProvisioner{}
		s := NewService(Config{Repo: newFakeRepo(), Provisioner: prov, Settings: &fakeSettings{}, Resolver: fakeResolver{}})
		_, err := s.ProvisionReverseProxy(t.Context(), AgentSpec{Target: "host1"})
		require.NoError(t, err)
		require.Len(t, prov.calls, 1)
		assert.Equal(t, "{}", prov.calls[0].Env[dynamicConfigEnv])
	})

	t.Run("a stored instance URL without the server's container address is a configuration error", func(t *testing.T) {
		s := newTunnelService(newFakeRepo(), newFakeTunnelProvider(), &fakeProvisioner{})
		_, err := s.ProvisionReverseProxy(t.Context(), AgentSpec{Target: "host1"})
		require.ErrorIs(t, err, apperrs.ErrFatal)
	})

	t.Run("no provisioner wired is a configuration error", func(t *testing.T) {
		s := NewService(Config{Repo: newFakeRepo(), Settings: &fakeSettings{}, Resolver: fakeResolver{}})
		_, err := s.ProvisionReverseProxy(t.Context(), AgentSpec{Target: "host1"})
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrFatal))
	})
}

func encryptTunnelTokenForTest(key []byte, token string) (string, error) {
	svc := &Service{key: key}
	return svc.encryptTunnelToken(token)
}

func TestService_DescribeTunnel(t *testing.T) {
	repo := newFakeRepo()
	tunnel := newFakeTunnelProvider()
	prov := newFakeProvider()
	prov.zones = []Zone{{ID: "z1", Name: "example.com"}, {ID: "z2", Name: "other.com"}}
	prov.records["z1"] = []Record{
		{ID: "r1", ZoneID: "z1", Type: RecordCNAME, Name: "app.example.com", Content: "tunnel-1.cfargotunnel.com"},
		{ID: "r2", ZoneID: "z1", Type: RecordCNAME, Name: "elsewhere.example.com", Content: "tunnel-9.cfargotunnel.com"},
		{ID: "r3", ZoneID: "z1", Type: RecordA, Name: "box.example.com", Content: "10.0.0.1"},
	}
	prov.records["z2"] = []Record{
		{ID: "r4", ZoneID: "z2", Type: RecordCNAME, Name: "api.other.com", Content: "tunnel-1.cfargotunnel.com"},
	}
	s := NewService(Config{
		Repo: repo, Provider: prov, TunnelProvider: tunnel,
		EncryptionKey: []byte("0123456789abcdef0123456789abcdef"),
		Settings:      &fakeSettings{instanceURL: "https://deploy.example.com"},
		Tokens:        &fakeTokenProvider{token: "at"},
		Now:           func() time.Time { return time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC) },
	})
	created, err := s.CreateTunnel(context.Background(), CreateTunnelInput{Name: "tunnel-1"})
	require.NoError(t, err)
	require.NoError(t, tunnel.RouteTunnelHostname(context.Background(), created.ID, TunnelRoute{Hostname: "app.example.com", Service: "http://web:80"}))

	t.Run("a tracked tunnel with routes and records", func(t *testing.T) {
		info, err := s.DescribeTunnel(context.Background(), created.ID)
		require.NoError(t, err)
		assert.Equal(t, "tunnel-1", info.Name)
		assert.True(t, info.Tracked)
		require.Len(t, info.Routes, 1)
		assert.Equal(t, "app.example.com", info.Routes[0].Hostname)
		require.Len(t, info.Records, 2, "only CNAMEs targeting this tunnel, from every zone")
		assert.Equal(t, "app.example.com", info.Records[0].Name)
		assert.Equal(t, "api.other.com", info.Records[1].Name)
	})

	t.Run("a tunnel this instance never created is described but not tracked", func(t *testing.T) {
		foreign, err := tunnel.CreateTunnel(context.Background(), "someone-elses")
		require.NoError(t, err)
		info, err := s.DescribeTunnel(context.Background(), foreign.ID)
		require.NoError(t, err)
		assert.False(t, info.Tracked)
		assert.Empty(t, info.Routes)
		assert.Empty(t, info.Records)
	})

	t.Run("an unknown tunnel id is the provider's not-found", func(t *testing.T) {
		_, err := s.DescribeTunnel(context.Background(), "nope")
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
}

func TestService_AdoptTunnelGateway(t *testing.T) {
	newAdoptService := func(t *testing.T) (*Service, *fakeRepo, string) {
		t.Helper()
		repo := newFakeRepo()
		tunnel := newFakeTunnelProvider()
		prov := newFakeProvider()
		prov.zones = []Zone{{ID: "z1", Name: "example.com"}}
		s := NewService(Config{
			Repo: repo, Provider: prov, TunnelProvider: tunnel,
			EncryptionKey: []byte("0123456789abcdef0123456789abcdef"),
			Settings:      &fakeSettings{instanceURL: "https://deploy.example.com"},
			Tokens:        &fakeTokenProvider{token: "at"},
			Now:           func() time.Time { return time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC) },
		})
		// A tunnel somebody made outside Nexul, already routing two hostnames.
		foreign, err := tunnel.CreateTunnel(context.Background(), "local")
		require.NoError(t, err)
		require.NoError(t, tunnel.RouteTunnelHostname(context.Background(), foreign.ID, TunnelRoute{Hostname: "api.example.com", Service: "http://hello-api:3000"}))
		require.NoError(t, tunnel.RouteTunnelHostname(context.Background(), foreign.ID, TunnelRoute{Hostname: "web.example.com", Service: "http://web:5173"}))
		prov.records["z1"] = []Record{
			{ID: "r1", ZoneID: "z1", Type: RecordCNAME, Name: "api.example.com", Content: foreign.ID + ".cfargotunnel.com"},
		}
		return s, repo, foreign.ID
	}
	input := func(tunnelID string) AdoptTunnelGatewayInput {
		return AdoptTunnelGatewayInput{
			TunnelID: tunnelID, Machine: "prod", ServiceID: "svc-cf", ServiceName: "cloudflared-local",
			Networks: []string{"app_default", "other_default"},
			Targets:  map[string]string{"hello-api": "svc-api"},
		}
	}

	// Recorded as an exposure, a path's rule would have the next change to the exposure lead the whole hostname there.
	t.Run("leaves a rule for a path of a hostname to the tunnel", func(t *testing.T) {
		s, _, tunnelID := newAdoptService(t)
		require.NoError(t, s.tunnel.RouteTunnelHostname(t.Context(), tunnelID, TunnelRoute{Hostname: "shop.example.com", Path: "^/api", Service: "http://hello-api:3000"}))
		got, err := s.AdoptTunnelGateway(t.Context(), input(tunnelID))
		require.NoError(t, err)
		assert.Equal(t, []string{"api.example.com"}, got.Exposed)
		assert.Contains(t, got.Unmatched, "shop.example.com")
	})

	t.Run("tracks the tunnel, creates the gateway, exposes matched routes, reports the rest", func(t *testing.T) {
		s, repo, tunnelID := newAdoptService(t)
		got, err := s.AdoptTunnelGateway(context.Background(), input(tunnelID))
		require.NoError(t, err)

		stored, err := repo.GetTunnel(context.Background(), tunnelID)
		require.NoError(t, err, "the foreign tunnel is now tracked")
		assert.NotEmpty(t, stored.Token)
		assert.NotEqual(t, "tunnel-token", stored.Token, "token stored encrypted")

		assert.Equal(t, GatewayTunnel, got.Gateway.Kind)
		assert.Equal(t, "app_default", got.Gateway.DockerNetwork)
		assert.Equal(t, []string{"app_default", "other_default"}, got.Gateway.Networks)
		assert.Equal(t, "svc-cf", got.Gateway.ServiceID)
		assert.Equal(t, tunnelID, got.Gateway.TunnelID)
		assert.Equal(t, []string{"api.example.com"}, got.Exposed)
		assert.Equal(t, []string{"web.example.com"}, got.Unmatched, "a route to a container Nexul does not track is reported, not exposed")

		exposures, err := repo.ListExposuresByGateway(context.Background(), got.Gateway.ID)
		require.NoError(t, err)
		require.Len(t, exposures, 1)
		assert.Equal(t, "svc-api", exposures[0].ServiceID)
		assert.Equal(t, 3000, exposures[0].Port)
		assert.Equal(t, "example.com", exposures[0].Zone)
		assert.Equal(t, "r1", exposures[0].RecordID, "the existing CNAME is linked, never recreated")
		assert.True(t, exposures[0].RecordAdopted, "and stays when its exposure goes")
	})

	t.Run("takes no tunnel that serves a preview past its sign-in", func(t *testing.T) {
		s, repo, tunnelID := newAdoptService(t)
		s.SetCopyRoutes(CopyRoutes{Closed: func(_ context.Context, name string) (bool, error) { return name == "web", nil }})
		_, err := s.AdoptTunnelGateway(t.Context(), input(tunnelID))
		require.ErrorIs(t, err, apperrs.ErrConflict)
		require.ErrorContains(t, err, "web.example.com")
		assert.Empty(t, repo.gateways)
		_, err = repo.GetTunnel(t.Context(), tunnelID)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})

	t.Run("adopting again reuses the gateway and adds no duplicate exposures", func(t *testing.T) {
		s, repo, tunnelID := newAdoptService(t)
		first, err := s.AdoptTunnelGateway(context.Background(), input(tunnelID))
		require.NoError(t, err)
		second, err := s.AdoptTunnelGateway(context.Background(), input(tunnelID))
		require.NoError(t, err)
		assert.Equal(t, first.Gateway.ID, second.Gateway.ID)
		assert.Equal(t, []string{"api.example.com"}, second.Exposed)
		exposures, err := repo.ListExposuresByGateway(context.Background(), first.Gateway.ID)
		require.NoError(t, err)
		assert.Len(t, exposures, 1)
		gateways, err := repo.ListGateways(context.Background())
		require.NoError(t, err)
		assert.Len(t, gateways, 1)
	})

	t.Run("a network already homing another tunnel's gateway conflicts", func(t *testing.T) {
		s, repo, tunnelID := newAdoptService(t)
		require.NoError(t, repo.SaveGateway(context.Background(), Gateway{ID: "gw-x", Kind: GatewayTunnel, DockerNetwork: "app_default", Networks: []string{"app_default"}, Machine: "prod", TunnelID: "some-other-tunnel"}))
		_, err := s.AdoptTunnelGateway(context.Background(), input(tunnelID))
		require.Error(t, err)
		assert.True(t, errors.Is(err, apperrs.ErrConflict))
	})
}

func TestRouteTarget(t *testing.T) {
	host, port := routeTarget("http://hello-api:3000")
	assert.Equal(t, "hello-api", host)
	assert.Equal(t, 3000, port)
	host, port = routeTarget("https://web")
	assert.Equal(t, "web", host)
	assert.Equal(t, 443, port)
	host, port = routeTarget("http_status:404")
	assert.Equal(t, "", host)
	assert.Equal(t, 0, port)
}
