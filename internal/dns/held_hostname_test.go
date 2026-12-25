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
