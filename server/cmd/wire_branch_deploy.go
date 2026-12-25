package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// deployGatewayLookupAdapter adapts dns to deploy's GatewayLookup seam (deploy must never import dns).
type deployGatewayLookupAdapter struct {
	dns *dns.Service
}

func (a deployGatewayLookupAdapter) NetworkHasGateway(ctx context.Context, dockerNetwork string) (bool, error) {
	_, err := a.dns.GatewayForNetwork(ctx, dockerNetwork)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (a deployGatewayLookupAdapter) NetworkHasProxy(ctx context.Context, dockerNetwork string) (bool, error) {
	g, err := a.dns.GatewayForNetwork(ctx, dockerNetwork)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return err == nil && g.Kind == dns.GatewayProxy, err
}

// deployExposureAdapter adapts dns to deploy's ExposureManager seam.
type deployExposureAdapter struct {
	dns *dns.Service
}

func (a deployExposureAdapter) HostnamesOf(ctx context.Context, stackID string) ([]deploy.HostnameRoute, error) {
	exposures, err := a.dns.StackExposures(ctx, stackID)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.HostnameRoute, 0, len(exposures))
	for _, e := range exposures {
		out = append(out, deploy.HostnameRoute{Hostname: e.Hostname, ContainerID: e.ServiceID, Port: e.Port})
	}
	return out, nil
}

func (a deployExposureAdapter) EnsureExposures(ctx context.Context, stack *deploy.Stack, dockerNetwork string, want []deploy.HostnameRoute) error {
	gw, err := a.dns.GatewayForNetwork(ctx, dockerNetwork)
	if err != nil {
		return fmt.Errorf("resolve gateway for network %s: %w", dockerNetwork, err)
	}
	existing, err := a.dns.StackExposures(ctx, stack.ID)
	if err != nil {
		return fmt.Errorf("check existing exposures of stack %s: %w", stack.Name, err)
	}
	// One hostname that is refused, taken by another stack say, leaves the others.
	var errs []error
	for i, w := range want {
		if at := slices.IndexFunc(existing, func(e *dns.Exposure) bool { return e.Hostname == w.Hostname && e.Port == w.Port }); at >= 0 {
			if err := a.dns.RepairExposure(ctx, existing[at], w.ContainerID); err != nil {
				errs = append(errs, fmt.Errorf("check exposure of stack %s: %w", stack.Name, err))
			}
			continue
		}
		// The hostname on its old port, or on a copy the rule's own earlier one. A stack the rule deploys in place has the
		// hostnames people gave it, which nothing tells from the rule's, so none of them goes.
		if at := slices.IndexFunc(existing, func(e *dns.Exposure) bool {
			return e.Hostname == w.Hostname || (i == 0 && stack.DerivedFrom != "" && e.Service == stack.Name && !wants(want, e.Hostname))
		}); at >= 0 {
			if _, err := a.dns.DeleteExposure(ctx, existing[at].ID); err != nil {
				errs = append(errs, fmt.Errorf("replace exposure of stack %s: %w", stack.Name, err))
				continue
			}
		}
		if _, err := a.dns.CreateExposure(ctx, dns.CreateExposureInput{
			GatewayID: gw.ID, Hostname: w.Hostname, ServiceID: w.ContainerID, Port: w.Port, ZoneID: gw.ZoneID, Zone: gw.Zone,
		}); err != nil {
			errs = append(errs, fmt.Errorf("create exposure for stack %s: %w", stack.Name, err))
		}
	}
	return errors.Join(errs...)
}

func (a deployExposureAdapter) TunnelHostnames(ctx context.Context, stackIDs, containers []string) ([]string, error) {
	return a.dns.TunnelHostnames(ctx, stackIDs, containers)
}

func (a deployExposureAdapter) GatewayMachines(ctx context.Context, stackIDs []string) ([]string, error) {
	return a.dns.GatewayMachines(ctx, stackIDs)
}

func wants(want []deploy.HostnameRoute, hostname string) bool {
	return slices.ContainsFunc(want, func(w deploy.HostnameRoute) bool { return w.Hostname == hostname })
}

// deployGatewayJoinAdapter adapts dns to deploy's GatewayJoin seam (deploy must never import dns), so a
// deploy's last step can rejoin its gateway onto the stack's own network.
type deployGatewayJoinAdapter struct {
	dns *dns.Service
}

func (a deployGatewayJoinAdapter) GatewayForStackNetwork(ctx context.Context, machine, network string) (string, bool, error) {
	return a.dns.GatewayForStackNetwork(ctx, machine, network)
}

func (a deployGatewayJoinAdapter) RoutedContainerIDs(ctx context.Context) ([]string, error) {
	routes, err := a.dns.RequestRoutes(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(routes))
	for _, r := range routes {
		ids = append(ids, r.ContainerID)
	}
	return ids, nil
}

func (a deployExposureAdapter) RemoveExposures(ctx context.Context, stack *deploy.Stack, containers []*deploy.Container) error {
	names := make([]string, 0, 2*len(containers))
	for _, c := range containers {
		// As the runner starts it, and as it last reported it.
		names = append(names, expectedContainerName(stack, c), c.ContainerName)
	}
	return a.dns.DeleteExposuresForStack(ctx, stack.ID, names)
}

// deployRequestSourcesAdapter adapts dns to deploy's RequestSources seam (deploy must never import dns): where
// hostnames are routed, and Cloudflare's per-minute counts for the tunnel ones.
type deployRequestSourcesAdapter struct {
	dns *dns.Service
}

func (a deployRequestSourcesAdapter) Routes(ctx context.Context) ([]deploy.RequestRoute, error) {
	routes, err := a.dns.RequestRoutes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.RequestRoute, 0, len(routes))
	for _, r := range routes {
		out = append(out, deploy.RequestRoute{
			Router: r.Router, Hostname: r.Hostname, ContainerID: r.ContainerID, Port: r.Port, ZoneID: r.ZoneID, Machine: r.Machine, Tunnel: r.Tunnel,
		})
	}
	return out, nil
}

func (a deployRequestSourcesAdapter) TunnelCounts(ctx context.Context, zoneID string, hostnames []string, from, to time.Time) ([]deploy.HostMinute, error) {
	counts, err := a.dns.HostnameRequests(ctx, zoneID, hostnames, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.HostMinute, 0, len(counts))
	for _, c := range counts {
		out = append(out, deploy.HostMinute{Hostname: c.Hostname, Minute: c.Minute, Requests: c.Requests, Errors: c.Errors})
	}
	return out, nil
}
