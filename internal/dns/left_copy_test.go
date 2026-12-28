package dns

import (
	"cmp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestServedOn: a gateway or a tunnel reaches only its own machine's containers, so what it sends to those a stack left there
// goes dark when they stop, however the route names them.
func TestServedOn(t *testing.T) {
	shop := LeftContainers{StackID: "shop", RowIDs: []string{"c-web"}, Names: []string{"shop", "shop-web-1"}, Replicas: []string{"shop-web-"}, Services: []string{"web"}, HostPorts: []string{"3000", "80"}}
	old, elsewhere := &Gateway{ID: "g-old", Kind: GatewayProxy, Machine: "old", ServiceName: "traefik"}, &Gateway{ID: "g-new", Kind: GatewayProxy, Machine: "new", ServiceName: "traefik"}
	tests := map[string]struct {
		left     LeftContainers
		machine  string
		gateways []*Gateway
		// exposures is each hostname's gateway and the container it names, and own the ones that are the stack's.
		exposures map[string][2]string
		own       []string
		tunnels   []Tunnel
		want      []string
	}{
		"the stack's hostname, through each machine's gateway": {
			gateways: []*Gateway{old, elsewhere}, exposures: map[string][2]string{"a": {"g-old", ""}, "b": {"g-new", ""}}, own: []string{"a", "b"}, want: []string{"a"},
		},
		"another stack's hostname that names a container of it": {
			gateways:  []*Gateway{old, elsewhere},
			exposures: map[string][2]string{"a": {"g-old", "Shop-web-1"}, "b": {"g-old", "shop-web-12"}, "c": {"g-old", "shop-website-1"}, "d": {"g-old", "web"}, "e": {"g-new", "shop"}},
			want:      []string{"a", "b"},
		},
		"a gateway Nexul made": {
			gateways: []*Gateway{{ID: "g-old", Machine: "old", ServiceID: "shop", ServiceName: "edge"}}, exposures: map[string][2]string{"a": {"g-old", "api"}}, want: []string{"a", "what the gateway edge serves"},
		},
		"an adopted gateway names the row of its container": {
			gateways: []*Gateway{{ID: "g-old", Machine: "old", ServiceID: "c-web", ServiceName: "cloudflared"}}, exposures: map[string][2]string{"a": {"g-old", "api"}}, want: []string{"a", "what the gateway cloudflared serves"},
		},
		"a gateway of it on another machine": {gateways: []*Gateway{{ID: "g-new", Machine: "new", ServiceID: "shop"}}, exposures: map[string][2]string{"a": {"g-new", "api"}}},
		"a tunnel's own hostname": {
			gateways: []*Gateway{{ID: "g-1", Kind: GatewayTunnel, Machine: "old", TunnelID: "t-old", ServiceName: "agent"}, {ID: "g-2", Kind: GatewayTunnel, Machine: "new", TunnelID: "t-new", ServiceName: "agent"}},
			tunnels: []Tunnel{
				{ID: "t-old", Hostname: "a", Service: "http://shop:3000"}, {ID: "t-new", Hostname: "b", Service: "http://shop:3000"},
				{ID: "t-unknown", Hostname: "c", Service: "http://web:3000"}, {ID: "t-else", Hostname: "d", Service: "http://api:3000"},
			},
			want: []string{"a", "c"},
		},
		"a tunnel to a port the stack opens on the machine": {
			tunnels: []Tunnel{
				{ID: "t-1", Hostname: "a", Service: "http://localhost:3000"}, {ID: "t-2", Hostname: "b", Service: "http://10.0.0.7"}, {ID: "t-3", Hostname: "c", Service: "http://localhost:8080"}, {ID: "t-4", Hostname: "d", Service: "http://api:3000"},
				{ID: "t-5", Hostname: "e", Service: "http://Old:3000"}, {ID: "t-6", Hostname: "f", Service: "http://old.example.com:3000"}, {ID: "t-7", Hostname: "g", Service: "http://new.example.com:3000"},
				{ID: "t-8", Hostname: "h", Service: "http://host.docker.internal:3000"},
			},
			want: []string{"a", "b", "e", "f", "h"},
		},
		"a tunnel to a machine with a dot in its name": {machine: "old.example.com", tunnels: []Tunnel{{ID: "t-1", Hostname: "a", Service: "http://old.example.com:3000"}}, want: []string{"a"}},
		"a gateway whose machine is not known":         {gateways: []*Gateway{{ID: "g-1", ServiceName: "traefik"}}, exposures: map[string][2]string{"a": {"g-1", "shop-web-1"}}, want: []string{"a"}},
		"a gateway known by its container's name": {
			gateways: []*Gateway{{ID: "g-1", Machine: "old", ServiceName: "shop-web-1"}}, exposures: map[string][2]string{"a": {"g-1", "api"}}, want: []string{"a", "what the gateway shop-web-1 serves"},
		},
		"a tunnel whose connector is the stack":            {tunnels: []Tunnel{{ID: "t-1", Hostname: "a", Service: "http://api:3000", AgentServiceID: "shop"}}, want: []string{"a"}},
		"a tunnel whose connector is an adopted container": {tunnels: []Tunnel{{ID: "t-1", Hostname: "a", Service: "http://api:3000", AgentServiceID: "c-web"}}, want: []string{"a"}},
		"a tunnel whose connector is a gateway of it": {
			gateways: []*Gateway{{ID: "g-1", Kind: GatewayTunnel, Machine: "old", TunnelID: "t-1", ServiceID: "shop", ServiceName: "agent"}},
			tunnels:  []Tunnel{{ID: "t-1", Hostname: "a", Service: "http://api:3000"}}, want: []string{"a", "what the gateway agent serves"},
		},
		"a tunnel whose connector is another stack": {
			tunnels: []Tunnel{{ID: "t-1", Hostname: "a", Service: "http://shop:3000", AgentServiceID: "s-somewhere"}, {ID: "t-2", Hostname: "b", Service: "http://shop:3000", AgentServiceID: "s-new"}}, want: []string{"a"},
		},
		"a deleted stack, of which only the slug is known": {
			left: LeftContainers{StackID: "gone", Names: []string{"shop"}, Prefix: "shop-"}, tunnels: []Tunnel{{ID: "t-1", Hostname: "a", Service: "http://shop-db-1:80"}, {ID: "t-2", Hostname: "b", Service: "http://shopping:80"}}, want: []string{"a"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			s, repo, _, _ := proxyFixture(t)
			clear(repo.gateways)
			clear(repo.exposures)
			// The stack itself runs on its new machine by now.
			for stack, machine := range map[string]string{"shop": "new", "s-new": "new", "s-somewhere": ""} {
				s.containers.(*fakeContainerLookup).add(stack, ExposureTarget{ContainerID: "c-" + stack, StackID: stack, Machine: machine})
			}
			for _, g := range tc.gateways {
				repo.gateways[g.ID] = g
			}
			for hostname, to := range tc.exposures {
				repo.exposures[hostname] = &Exposure{ID: hostname, Hostname: hostname, GatewayID: to[0], Service: to[1]}
			}
			repo.stackExposures = map[string][]string{"shop": tc.own}
			for _, tunnel := range tc.tunnels {
				require.NoError(t, repo.SaveTunnel(t.Context(), tunnel))
			}
			if tc.left.StackID == "" {
				tc.left = shop
			}
			got, err := s.ServedOn(t.Context(), cmp.Or(tc.machine, "old"), tc.left)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
