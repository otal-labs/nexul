package dns

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// The places an attempt at exposing a service can break off, in the order it reaches them.
const (
	breakJoin       = "the gateway could not join the network"
	breakRoute      = "Cloudflare refused the route"
	breakRecord     = "Cloudflare refused the record"
	breakAnswerLost = "the record was made and its answer lost"
	breakSave       = "the record was made and the save failed"
)

// breakingZone is Cloudflare's side of a zone: full names, no two equal records, and an attempt that breaks off at one place.
type breakingZone struct {
	*fakeProvider
	repo   *fakeRepo
	breaks string
}

func (z *breakingZone) CreateRecord(ctx context.Context, zoneID string, in RecordInput) (*Record, error) {
	if z.breaks == breakRecord {
		return nil, errors.New("cloudflare: 502")
	}
	if !strings.HasSuffix(in.Name, ".example.com") {
		in.Name += ".example.com"
	}
	for _, r := range z.records[zoneID] {
		if r.Name == in.Name && r.Type == in.Type {
			return nil, fmt.Errorf("%w: an identical record already exists", apperrs.ErrConflict)
		}
	}
	rec, err := z.fakeProvider.CreateRecord(ctx, zoneID, in)
	if z.breaks == breakAnswerLost {
		return nil, errors.New("cloudflare: connection reset")
	}
	if z.breaks == breakSave {
		z.repo.exposureErr = errors.New("disk I/O error")
	}
	return rec, err
}

// exposeThrough exposes the service once per entry of attempts, "" being one nothing breaks, and says what is then left.
func exposeThrough(t *testing.T, attempts []string) (left string, last error) {
	t.Helper()
	ctx := context.Background()
	s, repo, tunnel, _, joiner := newAgentOnlyFixture(t)
	zone := &breakingZone{fakeProvider: s.provider.(*fakeProvider), repo: repo}
	s.provider = zone
	for _, breaks := range attempts {
		zone.breaks, repo.exposureErr, joiner.err, tunnel.routeErr = breaks, nil, nil, nil
		if breaks == breakJoin {
			joiner.err = errors.New("runner offline")
		}
		if breaks == breakRoute {
			tunnel.routeErr = errors.New("cloudflare: 500")
		}
		_, last = s.CreateExposure(ctx, whoamiExposure)
	}
	repo.exposureErr = nil
	exposures, err := s.ListExposures(ctx)
	require.NoError(t, err)
	gateways, err := s.ListGateways(ctx)
	require.NoError(t, err)
	var out strings.Builder
	for _, e := range exposures {
		own := slices.ContainsFunc(zone.records["z1"], func(r Record) bool { return r.ID == e.RecordID })
		fmt.Fprintf(&out, "exposure %s to %s:%d by a record of the zone: %t\n", e.Hostname, e.Service, e.Port, own)
	}
	for _, g := range gateways {
		fmt.Fprintf(&out, "gateway %s on %s %v\n", g.ServiceID, g.Machine, g.Networks)
	}
	for _, r := range zone.records["z1"] {
		fmt.Fprintf(&out, "record %s %s\n", r.Name, r.Content)
	}
	return out.String(), last
}

// TestCreateExposure_TriedAgainAfterBreakingOffAnywhere_EndsAsTheFirstTryWould breaks off up to four attempts wherever
// they can, and holds the one that then goes through, and one more click after it, to what a single clean try leaves.
func TestCreateExposure_TriedAgainAfterBreakingOffAnywhere_EndsAsTheFirstTryWould(t *testing.T) {
	want, err := exposeThrough(t, []string{""})
	require.NoError(t, err)
	rapid.Check(t, func(rt *rapid.T) {
		broken := rapid.SliceOfN(rapid.SampledFrom([]string{breakJoin, breakRoute, breakRecord, breakAnswerLost, breakSave}), 0, 4).Draw(rt, "broken")
		left, err := exposeThrough(t, append(broken, "", ""))
		if err != nil || left != want {
			rt.Fatalf("error %v, left:\n%swant:\n%s", err, left, want)
		}
	})
}
