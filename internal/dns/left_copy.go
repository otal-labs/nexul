package dns

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// LeftContainers mirrors deploy's: what names the containers of a stack that moved away from a machine (ADR 0017).
type LeftContainers struct {
	StackID       string
	RowIDs, Names []string
	Replicas      []string
	Services      []string
	HostPorts     []string
	Prefix        string
}

// named reports whether host is one of the containers.
func (l LeftContainers) named(host string) bool {
	host = strings.ToLower(host)
	if host == "" || slices.ContainsFunc(l.Names, func(name string) bool { return strings.EqualFold(name, host) }) {
		return host != ""
	}
	if l.Prefix != "" && strings.HasPrefix(host, l.Prefix) {
		return true
	}
	return slices.ContainsFunc(l.Replicas, func(name string) bool {
		number, ok := strings.CutPrefix(host, strings.ToLower(name))
		return ok && number != "" && strings.Trim(number, "0123456789") == ""
	})
}

// origin reports whether a tunnel's origin is one of the containers: by a name, or by a port one of them opens on machine,
// which an origin may call by its name, alone or with a domain behind it.
func (l LeftContainers) origin(service, machine string) bool {
	host := serviceHost(service)
	if l.named(host) || slices.Contains(l.Services, host) {
		return true
	}
	u, err := url.Parse(service)
	if err != nil {
		return false
	}
	short, _, _ := strings.Cut(host, ".")
	if host != "localhost" && host != "host.docker.internal" && net.ParseIP(host) == nil && !strings.EqualFold(host, machine) && !strings.EqualFold(short, machine) {
		return false
	}
	return slices.Contains(l.HostPorts, cmp.Or(u.Port(), map[string]string{"http": "80", "https": "443"}[u.Scheme]))
}

// is reports whether the gateway's own container is one of them. A gateway Nexul made names its stack, and one that was
// adopted the row of its container.
func (l LeftContainers) is(g *Gateway) bool {
	return g.ServiceID != "" && (g.ServiceID == l.StackID || slices.Contains(l.RowIDs, g.ServiceID)) || l.named(g.ServiceName)
}

// ServedOn lists what goes dark when the containers a stack left on machine stop: the hostnames that lead to them through a
// gateway or a tunnel there, which reach no other machine, and what a gateway that is one of them serves. A gateway or a
// tunnel whose machine is not known counts as there.
func (s *Service) ServedOn(ctx context.Context, machine string, left LeftContainers) ([]string, error) {
	byStack, err := s.ExposuresOfStacks(ctx, []string{left.StackID})
	if err != nil {
		return nil, err
	}
	gateways, err := s.repo.ListGateways(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways: %w", err)
	}
	exposures, err := s.repo.ListExposures(ctx)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	out, err := s.tunnelsServedOn(ctx, machine, gateways, left)
	if err != nil {
		return nil, err
	}
	here := gatewaysOn(gateways, machine)
	for _, g := range here {
		if left.is(g) {
			// Routes made outside Nexul are not in the rows, so it is named also when no hostname is known.
			out = append(out, "what the gateway "+g.ServiceName+" serves")
		}
	}
	for _, e := range exposures {
		at := slices.IndexFunc(here, func(g *Gateway) bool { return g.ID == e.GatewayID })
		own := func() bool {
			return slices.ContainsFunc(byStack[left.StackID], func(o *Exposure) bool { return o.ID == e.ID })
		}
		if at >= 0 && (left.is(here[at]) || left.named(e.Service) || own()) {
			out = append(out, e.Hostname)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// tunnelsServedOn lists the tunnels' own hostnames that lead to the containers on machine, or through one of them.
func (s *Service) tunnelsServedOn(ctx context.Context, machine string, gateways []*Gateway, left LeftContainers) ([]string, error) {
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tunnels: %w", err)
	}
	var out []string
	here := gatewaysOn(gateways, machine)
	for _, t := range tunnels {
		if t.Hostname == "" || !left.origin(t.Service, machine) && !left.runs(t, here) {
			continue
		}
		there, err := s.tunnelRunsOn(ctx, t, machine, gateways, left)
		if err != nil {
			return nil, err
		}
		if there {
			out = append(out, t.Hostname)
		}
	}
	return out, nil
}

func gatewaysOn(all []*Gateway, machine string) []*Gateway {
	return slices.DeleteFunc(slices.Clone(all), func(g *Gateway) bool { return g.Machine != machine && g.Machine != "" })
}

// runs reports whether t's cloudflared is one of the containers.
func (l LeftContainers) runs(t *Tunnel, here []*Gateway) bool {
	return t.AgentServiceID != "" && (t.AgentServiceID == l.StackID || slices.Contains(l.RowIDs, t.AgentServiceID)) ||
		slices.ContainsFunc(here, func(g *Gateway) bool { return g.TunnelID == t.ID && l.is(g) })
}

// tunnelRunsOn reports whether t's cloudflared may be on machine: only one that is known to be on others is not.
func (s *Service) tunnelRunsOn(ctx context.Context, t *Tunnel, machine string, gateways []*Gateway, left LeftContainers) (bool, error) {
	if left.runs(t, gatewaysOn(gateways, machine)) {
		return true, nil
	}
	theirs := slices.DeleteFunc(slices.Clone(gateways), func(g *Gateway) bool { return g.TunnelID != t.ID })
	if len(theirs) > 0 {
		return len(gatewaysOn(theirs, machine)) > 0, nil
	}
	if t.AgentServiceID == "" || s.containers == nil {
		return true, nil
	}
	agent, err := s.containers.ContainerByStackID(ctx, t.AgentServiceID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("resolve tunnel agent %s: %w", t.AgentServiceID, err)
	}
	return agent.Machine == machine || agent.Machine == "", nil
}
