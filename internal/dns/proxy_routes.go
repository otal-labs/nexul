package dns

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// RouteSleep is how an exposure's container sleeps (ADR 0420): May when its stack stops while idle, Asleep while it is stopped.
type RouteSleep struct{ May, Asleep bool }

// SleepRoutes is the deploy seam a proxy gateway's routes read who sleeps from.
type SleepRoutes struct {
	// Sleeps answers for the containers that sleep or may; one left out never does.
	Sleeps func(ctx context.Context, containerIDs []string) (map[string]RouteSleep, error)
	// Path is the instance's page that wakes a container's stack, followed by the container's id.
	Path string
	// AsleepSuffix and CheckSuffix end the routers whose requests are not the app's visitors.
	AsleepSuffix, CheckSuffix string
	// CheckAgent is the User-Agent of the instance's own uptime checks.
	CheckAgent string
}

// SetSleepRoutes wires sleeping copies; unset, every exposure routes to its container.
func (s *Service) SetSleepRoutes(r SleepRoutes) { s.sleepRoutes = r }

// proxyRoutes is the file-provider fragment (http.routers, http.services and http.middlewares) routing every exposure in
// exps through websecure to its container, or to base's waiting page while that is asleep; the runner merges it into the
// gateway's own config. The waiting page's middleware replaces the path, so nothing else of the instance is reached.
func proxyRoutes(exps []*Exposure, sleeps map[string]RouteSleep, sr SleepRoutes, base string) string {
	routers, services, middlewares := map[string]any{}, map[string]any{}, map[string]any{}
	route := func(name, rule, service string) map[string]any {
		r := map[string]any{
			"rule":        rule,
			"entryPoints": []string{"websecure"},
			"service":     service,
			"tls":         map[string]string{"certResolver": certResolver},
		}
		routers[name] = r
		return r
	}
	for _, e := range exps {
		name, host := RouterName(e.ID), "Host(`"+e.Hostname+"`)"
		if sleep := sleeps[e.ServiceID]; sleep.Asleep && base != "" {
			name += sr.AsleepSuffix
			route(name, host, name)["middlewares"] = []string{name}
			middlewares[name] = map[string]any{"replacePath": map[string]string{"path": sr.Path + e.ServiceID}}
			services[name] = map[string]any{
				"loadBalancer": map[string]any{"passHostHeader": false, "servers": []map[string]string{{"url": base}}},
			}
			continue
		}
		route(name, host, name)
		if sleeps[e.ServiceID].May {
			route(name+sr.CheckSuffix, host+" && Header(`User-Agent`, `"+sr.CheckAgent+"`)", name)
		}
		services[name] = map[string]any{
			"loadBalancer": map[string]any{"servers": []map[string]string{{"url": tunnelOrigin(e.Service, e.Port)}}},
		}
	}
	fragment := map[string]any{"routers": routers, "services": services}
	if len(middlewares) > 0 {
		fragment["middlewares"] = middlewares
	}
	//nolint:errcheck // Maps of strings, string slices and ints cannot fail to marshal.
	b, _ := json.Marshal(fragment)
	return string(b)
}

// routeSleeps is which of the exposures' containers sleep, and where the page that wakes them is.
func (s *Service) routeSleeps(ctx context.Context, exps []*Exposure) (sleeps map[string]RouteSleep, base string, err error) {
	if s.sleepRoutes.Sleeps == nil || len(exps) == 0 {
		return nil, "", nil
	}
	containerIDs := make([]string, 0, len(exps))
	for _, e := range exps {
		if e.ServiceID != "" {
			containerIDs = append(containerIDs, e.ServiceID)
		}
	}
	if sleeps, err = s.sleepRoutes.Sleeps(ctx, containerIDs); err != nil {
		return nil, "", fmt.Errorf("read who sleeps: %w", err)
	}
	if len(sleeps) == 0 {
		return nil, "", nil
	}
	// Without the page's address a sleeping copy's hostname stays on its container, and the gateway's other hostnames work.
	raw, err := s.instanceURL(ctx)
	if err == nil {
		_, err = hostFromURL(raw)
	}
	if err != nil {
		logging.FromCtx(ctx).Warn("sleeping copies have no page to wake them from", "error", err)
		return sleeps, "", nil
	}
	return sleeps, strings.TrimSuffix(strings.TrimSpace(raw), "/"), nil
}

// syncProxyRoutes sends a proxy gateway's current exposures to the machine's runner, which writes them into the running
// Traefik's file provider; a tunnel gateway, or one not deployed yet, has nothing to write.
func (s *Service) syncProxyRoutes(ctx context.Context, g *Gateway) error {
	if g.Kind != GatewayProxy {
		return nil
	}
	return s.sendProxyRoutes(ctx, g, s.gatewayContainerName(ctx, g))
}

// SyncMachineRoutes re-sends the routes of every proxy gateway on machine, for a runner that just connected: pushes sent
// while it was away reached nobody. A machine with only tunnel gateways gets nothing.
func (s *Service) SyncMachineRoutes(ctx context.Context, machine string) error {
	gateways, err := s.repo.ListGatewaysByMachine(ctx, machine)
	if err != nil {
		return fmt.Errorf("list gateways for machine %s: %w", machine, err)
	}
	for _, g := range gateways {
		if err := s.syncProxyRoutes(ctx, g); err != nil {
			return err
		}
	}
	return nil
}

// syncGatewayOf gives the gateway whose backing stack is target's back what a deploy that replaced its container dropped:
// the networks exposures had it join, and a proxy gateway's routes; the container is the one the deploy just reported.
func (s *Service) syncGatewayOf(ctx context.Context, target *ExposureTarget) error {
	gateways, err := s.repo.ListGateways(ctx)
	if err != nil {
		return fmt.Errorf("list gateways: %w", err)
	}
	for _, g := range gateways {
		if g.ServiceID != target.StackID {
			continue
		}
		if s.runnerJoin != nil && target.Name != "" {
			//nolint:errcheck // Best-effort like every join: a network that is gone fails alone, and its stack's next deploy joins it.
			_ = s.runnerJoin.JoinNetworks(ctx, g.Machine, target.Name, g.Networks)
		}
		if g.Kind == GatewayProxy {
			return s.sendProxyRoutes(ctx, g, target.Name)
		}
		return nil
	}
	return nil
}

func (s *Service) routeLock(gatewayID string) *sync.Mutex {
	lock, _ := s.routeLocks.LoadOrStore(gatewayID, &sync.Mutex{})
	return lock.(*sync.Mutex) //nolint:forcetypeassert // only this stores into it
}

func (s *Service) sendProxyRoutes(ctx context.Context, g *Gateway, container string) error {
	if s.runnerJoin == nil || container == "" {
		return nil
	}
	// Held from the read to the send, so the routes a gateway is left with are never ones read before the last change.
	lock := s.routeLock(g.ID)
	lock.Lock()
	defer lock.Unlock()
	exps, err := s.repo.ListExposuresByGateway(ctx, g.ID)
	if err != nil {
		return fmt.Errorf("list exposures for gateway %s: %w", g.ID, err)
	}
	sleeps, base, err := s.routeSleeps(ctx, exps)
	if err != nil {
		return err
	}
	//nolint:errcheck // A runner that is not connected is no error, as for the network join: the runner's next connect sends the routes again.
	_ = s.runnerJoin.SetRoutes(ctx, g.Machine, container, proxyRoutes(exps, sleeps, s.sleepRoutes, base))
	return nil
}
