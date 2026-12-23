package dns

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// RouteState is how a branch copy's container is routed: May when its stack stops while idle and Asleep while it is stopped
// (ADR 0420), Login when only signed-in people are let through to it (ADR 0422).
type RouteState struct{ May, Asleep, Login bool }

// CopyRoutes is the deploy seam a proxy gateway's routes read their copies' state from.
type CopyRoutes struct {
	// Sleeps answers for the containers a state is set for; any other is routed as it is.
	Sleeps func(ctx context.Context, containerIDs []string) (map[string]RouteState, error)
	// Strays is the ids of those of a machine's exposures that may lead to a container that asks for a sign-in, though its row does
	// not say so.
	Strays func(ctx context.Context, machine string, exps []*Exposure) ([]string, error)
	// Closed says whether name, one Docker knows a container by, is a copy's that asks for a sign-in.
	Closed func(ctx context.Context, name string) (bool, error)
	// Path is the instance's page that wakes a container's stack, followed by the container's id.
	Path string
	// AsleepSuffix and CheckSuffix end the routers whose requests are not the app's visitors.
	AsleepSuffix, CheckSuffix string
	// CheckAgent is the User-Agent of the instance's own uptime checks, and CheckHeader the header that proves one.
	CheckAgent, CheckHeader string
	// LoginPath is what a gateway asks before it lets a request through, and EnterRoute where it sends one for EnterPath on the
	// preview's own hostname; both are followed by the container's id and the hostname. GatewayProof tells the waiting page
	// that a request passed the sign-in.
	LoginPath, EnterRoute, EnterPath string
	GatewayProof                     func(containerID string) string
}

// SetCopyRoutes wires sleeping copies; unset, every exposure routes to its container.
func (s *Service) SetCopyRoutes(r CopyRoutes) { s.copyRoutes = r }

// unknownContainer stands in the instance's addresses for a container an exposure does not name; nobody is let through to it.
const unknownContainer = "unknown"

// proxyRoutes is the file-provider fragment (http.routers, http.services and http.middlewares) routing every exposure in
// exps through websecure to its container, or to base's waiting page while that is asleep; the runner merges it into the
// gateway's own config. A middleware replaces the path of what goes to the instance, so nothing else of it is reached. A copy
// that asks for a sign-in has no route at all while the instance has no address to ask at. sleeps is by exposure.
func proxyRoutes(exps []*Exposure, sleeps map[string]RouteState, sr CopyRoutes, base string) string {
	routers, services, middlewares := map[string]any{}, map[string]any{}, map[string]any{}
	route := func(name, rule, service string, through []string) {
		r := map[string]any{
			"rule":        rule,
			"entryPoints": []string{"websecure"},
			"service":     service,
			"tls":         map[string]string{"certResolver": certResolver},
		}
		if len(through) > 0 {
			r["middlewares"] = through
		}
		routers[name] = r
	}
	// toInstance sends what matches rule to one path of the instance.
	toInstance := func(name, rule, path string, through []string) {
		middlewares[name] = map[string]any{"replacePath": map[string]string{"path": path}}
		services[name] = map[string]any{
			"loadBalancer": map[string]any{"passHostHeader": false, "servers": []map[string]string{{"url": base}}},
		}
		route(name, rule, name, append(slices.Clone(through), name))
	}
	for _, e := range exps {
		name, host, state := RouterName(e.ID), "Host(`"+e.Hostname+"`)", sleeps[e.ID]
		if state.Login && base == "" {
			continue
		}
		container := cmp.Or(e.ServiceID, unknownContainer)
		asleepPath := sr.Path + container
		var through []string
		if state.Login {
			through = []string{name + "-login"}
			at := container + "/" + e.Hostname
			// The headers named come from the instance's answer in place of the request's own, so neither the preview's cookie nor a
			// check's proof reaches the app.
			middlewares[name+"-login"] = map[string]any{"forwardAuth": map[string]any{
				"address": base + sr.LoginPath + at, "authResponseHeaders": []string{"Cookie", sr.CheckHeader},
			}}
			toInstance(name+"-enter", host+" && Path(`"+sr.EnterPath+"`)", sr.EnterRoute+at, nil)
			asleepPath += "/" + sr.GatewayProof(container)
		}
		if state.Asleep && base != "" {
			toInstance(name+sr.AsleepSuffix, host, asleepPath, through)
			continue
		}
		route(name, host, name, through)
		if state.May {
			route(name+sr.CheckSuffix, host+" && Header(`User-Agent`, `"+sr.CheckAgent+"`)", name, through)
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

// routeStates is how the exposures of a gateway on machine are routed when that is not straight to their containers, by exposure,
// and the instance's address for it.
func (s *Service) routeStates(ctx context.Context, machine string, exps []*Exposure) (sleeps map[string]RouteState, base string, err error) {
	if s.copyRoutes.Sleeps == nil || len(exps) == 0 {
		return nil, "", nil
	}
	containerIDs := make([]string, 0, len(exps))
	for _, e := range exps {
		if e.ServiceID != "" {
			containerIDs = append(containerIDs, e.ServiceID)
		}
	}
	states, err := s.copyRoutes.Sleeps(ctx, containerIDs)
	if err != nil {
		return nil, "", fmt.Errorf("read how the branch copies are routed: %w", err)
	}
	sleeps = make(map[string]RouteState, len(states))
	for _, e := range exps {
		if state, ok := states[e.ServiceID]; ok {
			sleeps[e.ID] = state
		}
	}
	if err := s.closeStrays(ctx, machine, exps, sleeps); err != nil {
		return nil, "", err
	}
	if len(sleeps) == 0 {
		return nil, "", nil
	}
	// Without an address a sleeping copy's hostname stays on its container, one that asks for a sign-in has no route, and the
	// gateway's other hostnames work.
	raw, err := s.instanceURL(ctx)
	if err == nil {
		_, err = hostFromURL(raw)
	}
	if err != nil {
		logging.FromCtx(ctx).Warn("no address to send a sleeping copy's visitors or a preview's sign-in to", "error", err)
		return sleeps, "", nil
	}
	return sleeps, strings.TrimSuffix(strings.TrimSpace(raw), "/"), nil
}

// closeStrays has the exposures ask for a sign-in that may lead to a closed copy through no row or another stack's, and names each in
// the log when it starts to.
func (s *Service) closeStrays(ctx context.Context, machine string, exps []*Exposure, states map[string]RouteState) error {
	if s.copyRoutes.Strays == nil {
		return nil
	}
	strays, err := s.copyRoutes.Strays(ctx, machine, exps)
	if err != nil {
		return fmt.Errorf("read which hostnames may lead to a closed branch copy: %w", err)
	}
	for _, e := range exps {
		if !slices.Contains(strays, e.ID) {
			s.strays.Delete(e.ID)
			continue
		}
		states[e.ID] = RouteState{Login: true}
		if _, known := s.strays.LoadOrStore(e.ID, true); !known {
			logging.FromCtx(ctx).Warn("a hostname asks for a sign-in now: it may lead to a preview that does, and its container is not known as that preview's", "hostname", e.Hostname, "service", e.Service, "machine", machine)
		}
	}
	return nil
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

// SyncAllRoutes re-sends every proxy gateway's routes, some of which hold the instance's own address, after that changed.
func (s *Service) SyncAllRoutes(ctx context.Context) error {
	gateways, err := s.repo.ListGateways(ctx)
	if err != nil {
		return fmt.Errorf("list gateways: %w", err)
	}
	var errs []error
	for _, g := range gateways {
		errs = append(errs, s.syncProxyRoutes(ctx, g))
	}
	return errors.Join(errs...)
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

func (s *Service) gatewayLock(gatewayID string) *sync.Mutex {
	lock, _ := s.gatewayLocks.LoadOrStore(gatewayID, &sync.Mutex{})
	return lock.(*sync.Mutex) //nolint:forcetypeassert // only this stores into it
}

func (s *Service) sendProxyRoutes(ctx context.Context, g *Gateway, container string) error {
	if s.runnerJoin == nil || container == "" {
		return nil
	}
	// Held from the read to the send, so the routes a gateway is left with are never ones read before the last change.
	lock := s.gatewayLock(g.ID)
	lock.Lock()
	defer lock.Unlock()
	exps, err := s.repo.ListExposuresByGateway(ctx, g.ID)
	if err != nil {
		return fmt.Errorf("list exposures for gateway %s: %w", g.ID, err)
	}
	sleeps, base, err := s.routeStates(ctx, g.Machine, exps)
	if err != nil {
		return err
	}
	//nolint:errcheck // A runner that is not connected is no error, as for the network join: the runner's next connect sends the routes again.
	_ = s.runnerJoin.SetRoutes(ctx, g.Machine, container, proxyRoutes(exps, sleeps, s.copyRoutes, base))
	return nil
}
