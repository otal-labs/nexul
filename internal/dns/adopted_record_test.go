package dns

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// whoamiCNAME is the record exposing whoami on tunnel t1 needs, made by hand before anybody exposed it.
func whoamiCNAME(id string) Record {
	return Record{ID: id, ZoneID: "z1", Type: RecordCNAME, Name: "whoami.example.com", Content: "t1.cfargotunnel.com", TTL: 1, Proxied: true}
}

func TestDeleteExposure_ARecordThatWasThereBefore_Stays(t *testing.T) {
	for name, tt := range map[string]struct {
		before      []Record
		wantAdopted bool
	}{
		"adopted":       {[]Record{whoamiCNAME("by-hand")}, true},
		"made by Nexul": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _, _, _ := newAgentOnlyFixture(t)
			dnsp := s.provider.(*fakeProvider)
			dnsp.records["z1"] = tt.before
			e, err := s.CreateExposure(t.Context(), whoamiExposure)
			require.NoError(t, err)
			stored, err := s.GetExposure(t.Context(), e.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantAdopted, stored.RecordAdopted, "the browser and the tools say which record stays")

			require.NoError(t, errOf(s.DeleteExposure(t.Context(), e.ID)))
			assert.ElementsMatch(t, tt.before, dnsp.records["z1"])
		})
	}
}

func routeTo(hostname string) RouteTunnelInput {
	return RouteTunnelInput{TunnelID: "t1", Hostname: hostname, ZoneID: "z1", Zone: "example.com", Service: "http://web:80"}
}

// An adopted record is somebody's own: the hostname that leaves it neither renames nor deletes it, and one Nexul changed goes
// back to what its owner had there.
func TestATunnelsHostname_LeavesAnAdoptedRecordAsItsOwnerHadIt(t *testing.T) {
	leave := map[string]func(*testing.T, *Service){
		"moves": func(t *testing.T, s *Service) {
			moved, err := s.RouteTunnelHostname(t.Context(), routeTo("new.example.com"))
			require.NoError(t, err)
			assert.Equal(t, "whoami.example.com", moved.LeftRecord, "whoever moved it is told what stayed")
			assert.False(t, moved.RecordAdopted, "the new hostname's record is Nexul's own")
			require.NoError(t, errOf(s.DeleteTunnel(t.Context(), "t1")))
		},
		"goes with its tunnel": func(t *testing.T, s *Service) { require.NoError(t, errOf(s.DeleteTunnel(t.Context(), "t1"))) },
	}
	elsewhere := Record{ID: "by-hand", ZoneID: "z1", Type: RecordA, Name: "whoami.example.com", Content: "192.0.2.7", TTL: 300}
	later, unproxied := elsewhere, whoamiCNAME("by-hand")
	later.Content, unproxied.Proxied = "192.0.2.9", false
	for name, tt := range map[string]struct {
		// ownerSets is what the owner makes of the record, the hostname being routed again after each, and afterwards after them.
		ownerSets  []Record
		afterwards *Record
		want       Record
	}{
		"never changed":                                    {nil, nil, whoamiCNAME("by-hand")},
		"pointed back at the tunnel by Nexul":              {[]Record{elsewhere}, nil, elsewhere},
		"changed by its owner again after Nexul":           {[]Record{elsewhere}, &later, later},
		"changed again and pointed back at the tunnel too": {[]Record{elsewhere, later}, nil, later},
		"no longer proxied, and proxied again by Nexul":    {[]Record{unproxied}, nil, unproxied},
	} {
		for how, leaves := range leave {
			t.Run(name+", and "+how, func(t *testing.T) {
				repo, dnsp := newFakeRepo(), newFakeProvider()
				dnsp.records["z1"] = []Record{whoamiCNAME("by-hand")}
				require.NoError(t, repo.SaveTunnel(t.Context(), Tunnel{ID: "t1", Name: "home"}))
				s := newTunnelServiceOver(repo, dnsp)
				routed, err := s.RouteTunnelHostname(t.Context(), routeTo("whoami.example.com"))
				require.NoError(t, err)
				require.True(t, routed.RecordAdopted)
				for _, set := range tt.ownerSets {
					dnsp.records["z1"][0] = set
					routed, err = s.RouteTunnelHostname(t.Context(), routeTo("whoami.example.com"))
					require.NoError(t, err)
					require.True(t, routed.RecordAdopted, "pointing it back at the tunnel does not make it Nexul's")
					require.Equal(t, "t1.cfargotunnel.com", dnsp.records["z1"][0].Content)
				}
				if tt.afterwards != nil {
					dnsp.records["z1"][0] = *tt.afterwards
				}

				leaves(t, s)
				assert.Equal(t, []Record{tt.want}, dnsp.records["z1"])
			})
		}
	}
}

func apiTo(hostname, target string) ServiceHostnameInput {
	return ServiceHostnameInput{Service: "api", Hostname: hostname, ZoneID: "z1", Zone: "example.com", Type: RecordA, Target: target}
}

func aRecord(id, name, content string) Record {
	return Record{ID: id, ZoneID: "z1", Type: RecordA, Name: name, Content: content, TTL: 1}
}

// A service's target changes often, so what goes back is what its owner had, not the target before the last.
func TestAServicesHostname_LeavesAnAdoptedRecordAsItsOwnerHadIt(t *testing.T) {
	for name, tt := range map[string]struct {
		targets []string
		leave   func(*Service) error
	}{
		"never changed, and removed": {nil, func(s *Service) error { return errOf(s.RemoveServiceHostname(t.Context(), "api")) }},
		"changed twice, and removed": {[]string{"192.0.2.8", "192.0.2.9"}, func(s *Service) error { return errOf(s.RemoveServiceHostname(t.Context(), "api")) }},
		"changed twice, and moved": {[]string{"192.0.2.8", "192.0.2.9"}, func(s *Service) error {
			moved, err := s.SetServiceHostname(t.Context(), apiTo("new.example.com", "192.0.2.9"))
			if err != nil {
				return err
			}
			assert.Equal(t, "api.example.com", moved.LeftRecord)
			assert.False(t, moved.RecordAdopted)
			return errOf(s.RemoveServiceHostname(t.Context(), "api"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			owners := aRecord("by-hand", "api.example.com", "192.0.2.7")
			dnsp := newFakeProvider()
			dnsp.records["z1"] = []Record{owners}
			s := newTestService(newFakeRepo(), dnsp, nil)
			for _, target := range append([]string{"192.0.2.7"}, tt.targets...) {
				set, err := s.SetServiceHostname(t.Context(), apiTo("api.example.com", target))
				require.NoError(t, err)
				require.True(t, set.RecordAdopted)
			}
			require.NoError(t, tt.leave(s))
			assert.Equal(t, []Record{owners}, dnsp.records["z1"])
		})
	}
}

// proxyOn adds a proxy gateway beside the fixture's tunnel on host1, and returns whoami's exposure on it.
func proxyOn(t *testing.T, repo *fakeRepo) CreateExposureInput {
	t.Helper()
	require.NoError(t, repo.SaveGateway(t.Context(), Gateway{ID: "g-proxy", Kind: GatewayProxy, DockerNetwork: "edge", Machine: "host1", ServerAddress: "203.0.113.10"}))
	in := whoamiExposure
	in.GatewayID = "g-proxy"
	return in
}

// The record stayed when its exposure went, so exposing the hostname through another gateway finds it in the way.
func TestCreateExposure_AHostnameWhoseRecordStayed_MovesToAnotherGateway(t *testing.T) {
	s, repo, _, _, _ := newAgentOnlyFixture(t)
	dnsp := s.provider.(*fakeProvider)
	dnsp.records["z1"] = []Record{whoamiCNAME("by-hand")}
	first, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	require.NoError(t, errOf(s.DeleteExposure(t.Context(), first.ID)))
	in := proxyOn(t, repo)

	previews, err := s.PreviewExposures(t.Context(), []CreateExposureInput{in})
	require.NoError(t, err)
	require.NoError(t, previews[0].Refused)
	moved, err := s.CreateExposure(t.Context(), in)
	require.NoError(t, err)
	assert.True(t, moved.RecordAdopted, "it is still somebody's own")
	require.Len(t, dnsp.records["z1"], 1)
	assert.Equal(t, "203.0.113.10", dnsp.records["z1"][0].Content)

	require.NoError(t, errOf(s.DeleteExposure(t.Context(), moved.ID)))
	assert.Equal(t, []Record{whoamiCNAME("by-hand")}, dnsp.records["z1"], "back as its owner had it")
}

func TestCreateExposure_ARecordThatMayBeALiveSite_IsKeptAndNamedWithTheWayOut(t *testing.T) {
	elsewhere := whoamiCNAME("theirs")
	elsewhere.Content = "somewhere.example.org"
	untracked := whoamiCNAME("theirs")
	untracked.Content = "t-unknown.cfargotunnel.com"
	for name, tt := range map[string]struct {
		record  Record
		route   string
		unknown bool // the tunnel's rules or catch-all may serve any hostname
		held    bool // a service of ours has the record
	}{
		"another site":                          {record: elsewhere},
		"another address":                       {record: aRecord("theirs", "whoami.example.com", "192.0.2.7")},
		"a tunnel Nexul doesn't know":           {record: untracked},
		"a tunnel that still serves it":         {record: whoamiCNAME("theirs"), route: "whoami.example.com"},
		"a tunnel with a wildcard":              {record: whoamiCNAME("theirs"), route: "*.example.com"},
		"a tunnel whose catch-all may serve it": {record: whoamiCNAME("theirs"), unknown: true},
		"a record a service still holds":        {record: whoamiCNAME("theirs"), held: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
			dnsp := s.provider.(*fakeProvider)
			dnsp.records["z1"], tunnels.unknown = []Record{tt.record}, tt.unknown
			if tt.route != "" {
				require.NoError(t, tunnels.RouteTunnelHostname(t.Context(), "t1", TunnelRoute{Hostname: tt.route, Service: "http://theirs:80"}))
			}
			if tt.held {
				require.NoError(t, repo.UpsertServiceHostname(t.Context(), ServiceHostname{Service: "api", Hostname: "api.example.com", ZoneID: "z1", RecordID: "theirs"}))
			}
			_, err := s.CreateExposure(t.Context(), proxyOn(t, repo))
			require.ErrorIs(t, err, apperrs.ErrConflict)
			require.ErrorContains(t, err, "whoami.example.com has the DNS record "+string(tt.record.Type)+" "+tt.record.Content+" from before, which was kept")
			require.ErrorContains(t, err, "delete that record")
			assert.Equal(t, []Record{tt.record}, dnsp.records["z1"])
			assert.Empty(t, repo.exposures)
		})
	}
}

// What a record held is known only once it is saved, so a change that can't be saved is taken back.
func TestARecord_IsPutBackWhenTheChangeIsNotSaved(t *testing.T) {
	elsewhere := aRecord("by-hand", "whoami.example.com", "192.0.2.7")
	for name, change := range map[string]func(*testing.T, *Service, *fakeRepo, *fakeProvider) (failing, retry func() error){
		"a tunnel's": func(t *testing.T, s *Service, repo *fakeRepo, dnsp *fakeProvider) (func() error, func() error) {
			dnsp.records["z1"] = []Record{whoamiCNAME("by-hand")}
			_, err := s.RouteTunnelHostname(t.Context(), routeTo("whoami.example.com"))
			require.NoError(t, err)
			dnsp.records["z1"][0] = elsewhere
			route := func() error { _, err := s.RouteTunnelHostname(t.Context(), routeTo("whoami.example.com")); return err }
			return func() error {
				dnsp.onUpdate = func() { repo.tunnelErr = errBoom }
				return route()
			}, func() error { repo.tunnelErr = nil; return route() }
		},
		"a service's": func(t *testing.T, s *Service, repo *fakeRepo, dnsp *fakeProvider) (func() error, func() error) {
			dnsp.records["z1"] = []Record{elsewhere}
			_, err := s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.7"))
			require.NoError(t, err)
			set := func() error {
				_, err := s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.8"))
				return err
			}
			return func() error {
				dnsp.onUpdate = func() { repo.hostErr = errBoom }
				return set()
			}, func() error { repo.hostErr = nil; return set() }
		},
		"one Nexul made": func(t *testing.T, s *Service, repo *fakeRepo, dnsp *fakeProvider) (func() error, func() error) {
			_, err := s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.7"))
			require.NoError(t, err)
			set := func() error {
				_, err := s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.8"))
				return err
			}
			return func() error {
				dnsp.onUpdate = func() { repo.hostErr = errBoom }
				return set()
			}, func() error { repo.hostErr = nil; return set() }
		},
		"an exposure's": func(t *testing.T, s *Service, repo *fakeRepo, dnsp *fakeProvider) (func() error, func() error) {
			dnsp.records["z1"] = []Record{whoamiCNAME("by-hand")}
			in := proxyOn(t, repo)
			expose := func() error { _, err := s.CreateExposure(t.Context(), in); return err }
			return func() error {
				dnsp.onUpdate = func() { repo.exposureErr = errBoom }
				return expose()
			}, func() error { repo.exposureErr = nil; return expose() }
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, repo, _, _, _ := newAgentOnlyFixture(t)
			dnsp := s.provider.(*fakeProvider)
			failing, retry := change(t, s, repo, dnsp)
			before := *dnsp.records["z1"][0].input()

			require.ErrorIs(t, failing(), errBoom)
			assert.Equal(t, before, *dnsp.records["z1"][0].input())
			require.NoError(t, retry())
			assert.NotEqual(t, before.Content, dnsp.records["z1"][0].Content)
		})
	}
}

func TestPutBack_ThatFails_SaysWhatTheRecordWas(t *testing.T) {
	dnsp := newFakeProvider()
	dnsp.updateErr = errBoom
	s := newTestService(newFakeRepo(), dnsp, nil)
	err := s.putBack(t.Context(), dnsp, "z1", &Record{ID: "by-hand", reused: true, undo: aRecord("by-hand", "api.example.com", "192.0.2.7").input()})
	require.ErrorIs(t, err, errBoom)
	require.ErrorContains(t, err, "api.example.com was A 192.0.2.7", "nobody else knows any more what it was")
}

// Cloudflare keeps a record's id when somebody changes it, so one Nexul made is theirs from then on.
func TestARecordNexulLeft_IsItsOwnOnlyUntilSomebodyChangesIt(t *testing.T) {
	left := func(t *testing.T) (*Service, *fakeRepo, *fakeProvider) {
		t.Helper()
		s, repo, _, _, _ := newAgentOnlyFixture(t)
		dnsp := s.provider.(*fakeProvider)
		dnsp.records["z1"] = []Record{whoamiCNAME("r-left")}
		repo.tunnels["t1"].LeftRecords = []LeftRecord{{ID: "r-left", RecordInput: *whoamiCNAME("r-left").input()}}
		return s, repo, dnsp
	}
	t.Run("changed, it is kept and named", func(t *testing.T) {
		s, repo, dnsp := left(t)
		theirs := aRecord("r-left", "whoami.example.com", "192.0.2.9")
		dnsp.records["z1"] = []Record{theirs}
		_, err := s.CreateExposure(t.Context(), proxyOn(t, repo))
		require.ErrorIs(t, err, apperrs.ErrConflict)
		require.ErrorContains(t, err, "A 192.0.2.9 from before, which was kept")
		assert.Equal(t, []Record{theirs}, dnsp.records["z1"])
	})
	t.Run("changed to just what is needed, it is adopted", func(t *testing.T) {
		s, repo, dnsp := left(t)
		theirs := aRecord("r-left", "whoami.example.com", "203.0.113.10")
		dnsp.records["z1"] = []Record{theirs}
		e, err := s.CreateExposure(t.Context(), proxyOn(t, repo))
		require.NoError(t, err)
		require.NoError(t, errOf(s.DeleteExposure(t.Context(), e.ID)))
		assert.Equal(t, []Record{theirs}, dnsp.records["z1"])
	})
	t.Run("as Nexul left it, it goes with its exposure", func(t *testing.T) {
		s, _, dnsp := left(t)
		e, err := s.CreateExposure(t.Context(), whoamiExposure)
		require.NoError(t, err)
		assert.False(t, e.RecordAdopted)
		require.NoError(t, errOf(s.DeleteExposure(t.Context(), e.ID)))
		assert.Empty(t, dnsp.records["z1"])
	})
}

// A delete by the record's id alone would take away what its owner made of it since.
func TestADelete_LeavesARecordSomebodyChangedSinceAndSaysSo(t *testing.T) {
	theirs := func(r Record) Record {
		r.Type, r.Content = RecordA, "192.0.2.9"
		return r
	}
	for name, run := range map[string]func(*testing.T, *Service, *fakeProvider) (string, error){
		"an exposure's": func(t *testing.T, s *Service, dnsp *fakeProvider) (string, error) {
			e, err := s.CreateExposure(t.Context(), whoamiExposure)
			require.NoError(t, err)
			dnsp.records["z1"][0] = theirs(dnsp.records["z1"][0])
			return s.DeleteExposure(t.Context(), e.ID)
		},
		"a tunnel's": func(t *testing.T, s *Service, dnsp *fakeProvider) (string, error) {
			require.NoError(t, s.repo.SaveTunnel(t.Context(), Tunnel{ID: "t2", Name: "spare"}))
			to := routeTo("whoami.example.com")
			to.TunnelID = "t2"
			_, err := s.RouteTunnelHostname(t.Context(), to)
			require.NoError(t, err)
			dnsp.records["z1"][0] = theirs(dnsp.records["z1"][0])
			return s.DeleteTunnel(t.Context(), "t2")
		},
		"a service's": func(t *testing.T, s *Service, dnsp *fakeProvider) (string, error) {
			_, err := s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.8"))
			require.NoError(t, err)
			dnsp.records["z1"][0] = theirs(dnsp.records["z1"][0])
			return s.RemoveServiceHostname(t.Context(), "api")
		},
		"one its hostname moved off": func(t *testing.T, s *Service, dnsp *fakeProvider) (string, error) {
			_, err := s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.8"))
			require.NoError(t, err)
			dnsp.records["z1"][0] = theirs(dnsp.records["z1"][0])
			moved, err := s.SetServiceHostname(t.Context(), apiTo("new.example.com", "192.0.2.8"))
			require.NoError(t, err)
			require.NoError(t, errOf(s.RemoveServiceHostname(t.Context(), "api")))
			return moved.LeftRecord, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _, _, _ := newAgentOnlyFixture(t)
			dnsp := s.provider.(*fakeProvider)
			said, err := run(t, s, dnsp)
			require.NoError(t, err)
			assert.Contains(t, said, "whoami.example.com")
			require.Len(t, dnsp.records["z1"], 1)
			assert.Equal(t, "192.0.2.9", dnsp.records["z1"][0].Content)
		})
	}
}

// Deleted here while the tunnel still sends it on, the hostname would be public and listed nowhere.
func TestDeleteExposure_ItsRouteNotRemoved_Stays(t *testing.T) {
	s, repo, tunnels, _, _ := newAgentOnlyFixture(t)
	e, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	tunnels.removeErr = apperrs.Retryable(errBoom)
	require.ErrorIs(t, errOf(s.DeleteExposure(t.Context(), e.ID)), apperrs.ErrRetryable)
	assert.Contains(t, repo.exposures, e.ID)
}

func TestDeleteExposure_AHostnameRoutedElsewhereSince_StaysUpAndSaysWhere(t *testing.T) {
	s, _, tunnels, _, _ := newAgentOnlyFixture(t)
	e, err := s.CreateExposure(t.Context(), whoamiExposure)
	require.NoError(t, err)
	tunnels.routeCalls[0].Service = "http://theirs:3000"
	left, err := s.DeleteExposure(t.Context(), e.ID)
	require.NoError(t, err)
	assert.Contains(t, left, "http://theirs:3000")
	assert.Empty(t, tunnels.removeCalls)
	assert.Len(t, s.provider.(*fakeProvider).records["z1"], 1)
}

// Refused only once it was written, the exposure's record would already lead to the service's target.
func TestSetServiceHostname_RefusesARecordAnotherHoldsBeforeWritingIt(t *testing.T) {
	for name, both := range map[string]bool{"made for the exposure": false, "the service has it too": true} {
		t.Run(name, func(t *testing.T) {
			s, repo, _, _, _ := newAgentOnlyFixture(t)
			dnsp := s.provider.(*fakeProvider)
			_, err := s.CreateExposure(t.Context(), proxyOn(t, repo))
			require.NoError(t, err)
			before := dnsp.records["z1"][0]
			repo.tunnels["t1"].LeftRecords = []LeftRecord{{ID: before.ID, RecordInput: *before.input()}}
			if both {
				repo.hostnames["api"] = &ServiceHostname{Service: "api", Hostname: "whoami.example.com", ZoneID: "z1", Zone: "example.com", RecordID: before.ID, Type: before.Type, Content: before.Content}
			}
			wrote := false
			dnsp.onUpdate = func() { wrote = true }
			_, err = s.SetServiceHostname(t.Context(), apiTo("whoami.example.com", "192.0.2.8"))
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.False(t, wrote)
			assert.Equal(t, []Record{before}, dnsp.records["z1"])
		})
	}
}

func TestAHostnameThatMoves_ToOneWithAnotherRecord_IsRefusedAndLeavesBoth(t *testing.T) {
	theirs := aRecord("theirs", "new.example.com", "192.0.2.7")
	dnsp := newFakeProvider()
	s := newTestService(newFakeRepo(), dnsp, nil)
	_, err := s.SetServiceHostname(t.Context(), apiTo("api.example.com", "192.0.2.8"))
	require.NoError(t, err)
	dnsp.records["z1"] = append(dnsp.records["z1"], theirs)
	before := []Record{dnsp.records["z1"][0], theirs}

	_, err = s.SetServiceHostname(t.Context(), apiTo("new.example.com", "192.0.2.8"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorContains(t, err, "new.example.com has the DNS record A 192.0.2.7 from before, which was kept")
	assert.Equal(t, before, dnsp.records["z1"], "a second address would send every other visitor there")
}
