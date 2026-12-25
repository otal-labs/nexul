package dns

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A record that is there already is reused after a try whose answer was lost, never one that is the instance's own or an
// exposure's: whoever removed the new holder would take the other's hostname away.
func TestSetServiceHostname_NeverTakesTheInstancesOwnRecord(t *testing.T) {
	repo, p := newFakeRepo(), newFakeProvider()
	s := newTestService(repo, p, nil)
	s.settings = &fakeSettings{instanceURL: "https://api.example.com"}
	p.records["z1"] = []Record{{ID: "own", ZoneID: "z1", Type: RecordA, Name: "api.example.com", Content: "1.2.3.4"}}
	p.createErr = fmt.Errorf("%w: an identical record already exists", apperrs.ErrConflict)

	_, err := s.SetServiceHostname(t.Context(), validHostnameInput())
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Len(t, p.records["z1"], 1)
}

func TestRouteTunnelHostname_NeverTakesAnExposedHostname(t *testing.T) {
	s, _, tunnels, _, _ := newAgentOnlyFixture(t)
	_, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	before, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
	require.NoError(t, err)

	_, err = s.RouteTunnelHostname(t.Context(), RouteTunnelInput{TunnelID: "t1", Hostname: "Whoami.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://localhost:8080"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	after, err := tunnels.ListTunnelHostnames(t.Context(), "t1")
	require.NoError(t, err)
	assert.Equal(t, before, after, "the exposed hostname leads where it did")
}

// Nexul is opened at its own address until that is changed, so a hostname that moves off it leaves the record there.
func TestAHostnameThatMoves_LeavesTheInstancesOwnRecord(t *testing.T) {
	for name, move := range map[string]func(*Service, *fakeRepo, string) error{
		"a tunnel's": func(s *Service, repo *fakeRepo, hostname string) error {
			repo.tunnels["t1"] = &Tunnel{ID: "t1", Name: "home", Hostname: "nexul.example.com", ZoneID: "z1", Zone: "example.com", RecordID: "own"}
			_, err := s.RouteTunnelHostname(t.Context(), RouteTunnelInput{TunnelID: "t1", Hostname: hostname, ZoneID: "z1", Zone: "example.com", Service: "http://localhost:8080"})
			return err
		},
		"a service's": func(s *Service, repo *fakeRepo, hostname string) error {
			repo.hostnames["api"] = &ServiceHostname{Service: "api", Hostname: "nexul.example.com", ZoneID: "z1", Zone: "example.com", RecordID: "own", Type: RecordCNAME, Content: "t1.cfargotunnel.com"}
			_, err := s.SetServiceHostname(t.Context(), ServiceHostnameInput{Service: "api", Hostname: hostname, ZoneID: "z1", Zone: "example.com", Type: RecordCNAME, Target: "t1.cfargotunnel.com"})
			return err
		},
	} {
		repo, p := newFakeRepo(), newFakeProvider()
		s := newTunnelServiceWith(repo, p, newFakeTunnelProvider(), nil, "https://nexul.example.com")
		p.records["z1"] = []Record{{ID: "own", ZoneID: "z1", Type: RecordCNAME, Name: "nexul.example.com", Content: "t1.cfargotunnel.com"}}
		require.NoError(t, move(s, repo, "new.example.com"), name)
		require.Len(t, p.records["z1"], 2, name)
		assert.Equal(t, "nexul.example.com", p.records["z1"][0].Name, name)
		if name == "a tunnel's" {
			back, err := s.RouteTunnelHostname(t.Context(), RouteTunnelInput{TunnelID: "t1", Hostname: "nexul.example.com", ZoneID: "z1", Zone: "example.com", Service: "http://localhost:8080"})
			require.NoError(t, err, "back again")
			assert.False(t, back.RecordAdopted, "the record that waited is still Nexul's own")
			assert.Empty(t, repo.tunnels["t1"].LeftRecords)
			require.Len(t, p.records["z1"], 1, "it takes the record that waited for it, and leaves none")
			assert.Equal(t, "own", p.records["z1"][0].ID)
			continue
		}

		s.settings = &fakeSettings{instanceURL: "https://new.example.com"}
		p.records["z1"] = p.records["z1"][:1]
		require.NoError(t, move(s, repo, "other.example.com"), name)
		require.Len(t, p.records["z1"], 1, name+": a record nothing needs moves with its hostname")
	}
}
