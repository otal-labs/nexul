package dns

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// CreateExposure routes a hostname through a gateway to a container, publishing exposure_changed via the
// outbox. Without a gateway id, it reuses a gateway on the target's machine (preferring one already on
// one of its networks) or provisions one (spec §7). A retry converges: the same hostname and target return
// the saved exposure, and a DNS record an interrupted attempt left behind is reused.
func (s *Service) CreateExposure(ctx context.Context, in CreateExposureInput) (*Exposure, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	target, err := s.resolveExposureTarget(ctx, in)
	if err != nil {
		return nil, err
	}
	hostname := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Hostname), "."))
	live, err := s.trialsLive(ctx)
	if err != nil {
		return nil, err
	}
	in.Trial = in.Trial && live
	release, err := s.holdProvider(ctx, live)
	if err != nil {
		return nil, err
	}
	defer release()
	defer s.publishing.Take("hostname " + hostname)()
	saved, err := s.savedExposure(ctx, hostname, target.ContainerID, in.Port)
	if err != nil || saved != nil {
		return saved, err
	}
	own, err := s.instanceHost(ctx)
	if err != nil {
		return nil, err
	}
	if hostname == own {
		return nil, fmt.Errorf("%w: %s is this instance's own address, and nobody could open Nexul any more if it led to %s; pick another hostname", apperrs.ErrConflict, hostname, target.Name)
	}
	// From here on a caller who leaves would leave a public route at the provider that no exposure lists.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), exposeWait)
	defer cancel()
	return s.createExposure(ctx, in, target, hostname)
}

// exposeWait bounds what a create does at the provider, and the gateway it may set up first.
const exposeWait = 2 * time.Minute

// createExposure makes a new exposure for a hostname nothing holds yet; the caller holds the provider slot.
func (s *Service) createExposure(ctx context.Context, in CreateExposureInput, target *ExposureTarget, hostname string) (*Exposure, error) {
	g, err := s.resolveExposureGateway(ctx, in, target)
	if err != nil {
		return nil, err
	}
	if err := onGatewayMachine(g, target); err != nil {
		return nil, err
	}
	if err := s.refuseOpenTunnel(ctx, g, target); err != nil {
		return nil, err
	}
	if err := s.joinGatewayNetworks(ctx, g, target); err != nil {
		return nil, err
	}

	name, err := recordNameFor(hostname, in.Zone)
	if err != nil {
		return nil, err
	}
	dnsp, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}

	e := &Exposure{ID: ids.New()}
	// The trial is in hand before the provider is touched: it remembers the route the hostname had, to put back.
	if e.Trial, err = s.exposureTrial(ctx, in.Trial, g, e.ID, hostname); err != nil {
		return nil, err
	}
	rec, prevRoute, err := s.createExposureRecord(ctx, g, in, target, hostname, name, dnsp)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	*e = Exposure{
		ID: e.ID, GatewayID: g.ID, Hostname: hostname, ServiceID: target.ContainerID, Service: target.Name,
		Port: in.Port, ZoneID: in.ZoneID, Zone: in.Zone, RecordID: rec.ID, RecordAdopted: rec.reused, RecordBefore: rec.before, CreatedAt: now, UpdatedAt: now, Trial: e.Trial,
	}
	evt := s.exposureEvent(ExposureChangedEvent{
		ExposureID: e.ID, GatewayID: g.ID, Hostname: hostname, Service: target.Name, Port: in.Port, Action: "created",
	})
	if e.Trial != nil {
		e.Trial.KeepRecord, e.Trial.PrevRoute = rec.reused, prevRoute
	}
	if err := s.saveNewExposure(ctx, e, evt); err != nil {
		return nil, errors.Join(err, s.undoRoute(ctx, g, hostname, prevRoute), s.undoRecord(ctx, dnsp, in.ZoneID, rec))
	}
	// The provider was asked since the check, and the copy may have been closed, or its stack deleted, meanwhile.
	if err := cmp.Or(s.refuseOpenTunnel(ctx, g, target), s.refuseDeleted(ctx, target)); err != nil {
		how := exposureRemoval{prevRoute: prevRoute}
		if e.Trial != nil {
			how.trialID = e.Trial.ID
		}
		_, removed := s.removeExposure(context.WithoutCancel(ctx), e, how)
		return nil, errors.Join(err, removed)
	}
	// The exposure is saved; routes that miss the gateway now go with its next sync, at the latest the runner's next connect.
	if err := s.syncProxyRoutes(ctx, g); err != nil {
		logging.FromCtx(ctx).Warn("exposure routes not sent", "gateway_id", g.ID, "error", err)
	}
	return e, nil
}

// refuseOpenTunnel keeps a branch copy that asks for a sign-in off a tunnel gateway, which would send visitors past it.
func (s *Service) refuseOpenTunnel(ctx context.Context, g *Gateway, target *ExposureTarget) error {
	if g.Kind != GatewayTunnel || s.copyRoutes.Sleeps == nil {
		return nil
	}
	states, err := s.copyRoutes.Sleeps(ctx, []string{target.ContainerID})
	if err != nil {
		return fmt.Errorf("read whether %s asks for a sign-in: %w", target.Name, err)
	}
	closed := states[target.ContainerID].Login
	if s.copyRoutes.Closed != nil && !closed {
		// The container can be known through another stack's row as well.
		if closed, err = s.copyRoutes.Closed(ctx, target.Name); err != nil {
			return fmt.Errorf("read whether %s asks for a sign-in: %w", target.Name, err)
		}
	}
	if closed {
		return fmt.Errorf("%w: %s asks for a Nexul sign-in, and a tunnel gateway would send visitors past it; use a proxy gateway", apperrs.ErrInvalid, target.Name)
	}
	return nil
}

// refuseDeleted is not found once the target's stack is gone; any other answer leaves the exposure to its stack's delete.
func (s *Service) refuseDeleted(ctx context.Context, target *ExposureTarget) error {
	_, err := s.containers.ContainerByStackID(ctx, target.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w: the stack of %s was deleted meanwhile", apperrs.ErrNotFound, target.Name)
	}
	return nil
}

// onGatewayMachine refuses a target the gateway cannot reach: Docker networks end at their machine.
func onGatewayMachine(g *Gateway, target *ExposureTarget) error {
	if target.Machine == g.Machine {
		return nil
	}
	return fmt.Errorf("%w: container %q runs on machine %q, gateway %s is on %q", apperrs.ErrInvalid, target.Name, target.Machine, g.ID, g.Machine)
}

// exposureTrial is the trial an exposure create asks for: the one its gateway went on when this create provisioned
// it, so one change is one trial, else a new one when trials are on; nil otherwise.
func (s *Service) exposureTrial(ctx context.Context, asked bool, g *Gateway, exposureID, hostname string) (*Trial, error) {
	if g.Trial == nil {
		return s.newTrial(ctx, asked, "", exposureID, hostname)
	}
	t := *g.Trial
	t.ExposureID, t.Label = exposureID, hostname
	return &t, nil
}

// saveNewExposure saves the exposure, with its trial in the same transaction when it asked for one; the write decides
// whether the trial applies.
func (s *Service) saveNewExposure(ctx context.Context, e *Exposure, evt eventbus.OutboxEvent) error {
	if e.Trial == nil {
		if err := s.repo.SaveExposure(ctx, *e, evt); err != nil {
			return fmt.Errorf("save exposure %s: %w", e.ID, err)
		}
		return nil
	}
	applies, err := s.repo.SaveExposureOnTrial(ctx, *e, *e.Trial, evt)
	if err != nil {
		return fmt.Errorf("save exposure %s on trial: %w", e.ID, err)
	}
	e.Trial = applies
	return nil
}

// savedExposure returns the exposure already routing hostname to this container and port, nil when the
// hostname is free, and a conflict when it routes somewhere else.
func (s *Service) savedExposure(ctx context.Context, hostname, containerID string, port int) (*Exposure, error) {
	exps, err := s.repo.ListExposures(ctx)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	for _, e := range exps {
		if e.Hostname != hostname {
			continue
		}
		if e.ServiceID == containerID && e.Port == port {
			return e, nil
		}
		return nil, fmt.Errorf("%w: %s already routes to %s:%d; remove that exposure first", apperrs.ErrConflict, hostname, e.Service, e.Port)
	}
	return nil, nil
}

// resolveExposureTarget resolves the container an exposure targets: ServiceID directly, StackID's
// single container, or the deprecated Service name's, on the asked gateway's machine when one is given.
func (s *Service) resolveExposureTarget(ctx context.Context, in CreateExposureInput) (*ExposureTarget, error) {
	if s.containers == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: container lookup is not wired", apperrs.ErrInvalid))
	}
	if strings.TrimSpace(in.ServiceID) != "" {
		target, err := s.containers.ContainerByID(ctx, in.ServiceID)
		if err != nil {
			return nil, fmt.Errorf("resolve container %s: %w", in.ServiceID, err)
		}
		return target, nil
	}
	if in.StackID != "" {
		target, err := s.containers.ContainerByStackID(ctx, in.StackID)
		if err != nil {
			return nil, fmt.Errorf("resolve stack %s: %w", in.StackID, err)
		}
		return target, nil
	}
	machine := ""
	if strings.TrimSpace(in.GatewayID) != "" {
		g, err := s.repo.GetGateway(ctx, in.GatewayID)
		if err != nil {
			return nil, fmt.Errorf("get gateway %s: %w", in.GatewayID, err)
		}
		machine = g.Machine
	}
	target, err := s.containers.ContainerByStackName(ctx, in.Service, machine)
	if err != nil {
		return nil, fmt.Errorf("resolve service %s: %w", in.Service, err)
	}
	return target, nil
}

// resolveExposureGateway honors an explicit gateway id, else reuses or provisions one on the target's machine. It never
// hands out a gateway a trial may still remove or a failed revert left behind.
func (s *Service) resolveExposureGateway(ctx context.Context, in CreateExposureInput, target *ExposureTarget) (*Gateway, error) {
	closed, err := s.closedGateways(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.GatewayID) != "" {
		g, err := s.repo.GetGateway(ctx, in.GatewayID)
		if err != nil {
			return nil, fmt.Errorf("get gateway %s: %w", in.GatewayID, err)
		}
		if closed[g.ID] {
			return nil, fmt.Errorf("%w: gateway %s is on trial and may be removed; keep it first or pick another", apperrs.ErrConflict, g.ID)
		}
		return g, nil
	}
	defer s.publishing.Take("machine " + target.Machine)()
	g, err := s.openGatewayFor(ctx, target, closed)
	if err != nil || g != nil {
		return g, err
	}
	return s.provisionExposureGateway(ctx, in, target)
}

// openGatewayFor is the gateway on the target's machine a new exposure lands on, nil when one has to be provisioned.
func (s *Service) openGatewayFor(ctx context.Context, target *ExposureTarget, closed map[string]bool) (*Gateway, error) {
	all, err := s.repo.ListGatewaysByMachine(ctx, target.Machine)
	if err != nil {
		return nil, fmt.Errorf("list gateways for machine %s: %w", target.Machine, err)
	}
	return pickPreferredGateway(slices.DeleteFunc(all, func(g *Gateway) bool { return closed[g.ID] }), target.Networks), nil
}

// pickPreferredGateway prefers a gateway already on one of the target's networks, else the machine's first.
func pickPreferredGateway(candidates []*Gateway, networks []string) *Gateway {
	if len(candidates) == 0 {
		return nil
	}
	for _, g := range candidates {
		for _, n := range networks {
			if g.hasNetwork(n) {
				return g
			}
		}
	}
	return candidates[0]
}

// provisionExposureGateway makes the gateway gatewayToProvision decided on.
func (s *Service) provisionExposureGateway(ctx context.Context, in CreateExposureInput, target *ExposureTarget) (*Gateway, error) {
	g, create, err := s.gatewayToProvision(ctx, in, target)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return s.createGateway(ctx, create)
	}
	evt := s.gatewayEvent(GatewayChangedEvent{GatewayID: g.ID, Kind: g.Kind, DockerNetwork: g.DockerNetwork, Action: "created"})
	if err := s.saveNewGateway(ctx, g, in.Trial, true, evt); err != nil {
		return nil, err
	}
	return g, nil
}

// gatewayToProvision decides a new gateway for the target's machine and writes nothing: the requested kind, or tunnel
// when Cloudflare is connected and a tunnel already exists, else proxy (spec §7). A gateway comes back when the tunnel's
// agent runs there already, so only its row is missing; otherwise the input deploys one.
func (s *Service) gatewayToProvision(ctx context.Context, in CreateExposureInput, target *ExposureTarget) (*Gateway, CreateGatewayInput, error) {
	var none CreateGatewayInput
	kind := in.Kind
	tunnelID := ""
	if kind == "" {
		var err error
		if kind, tunnelID, err = s.autoGatewayKind(ctx); err != nil {
			return nil, none, err
		}
	}
	if kind == GatewayTunnel && tunnelID == "" {
		id, err := s.defaultTunnelID(ctx)
		if err != nil {
			return nil, none, err
		}
		if id == "" {
			return nil, none, fmt.Errorf("%w: no Cloudflare tunnel is set up to provision a tunnel gateway", apperrs.ErrInvalid)
		}
		tunnelID = id
	}
	if kind == GatewayTunnel {
		g, err := s.gatewayOnTunnelAgent(ctx, tunnelID, in, target.Machine)
		if err != nil || g != nil {
			return g, none, err
		}
	}
	serverAddress := ""
	if kind == GatewayProxy {
		addr, err := s.instanceServerAddress(ctx)
		if err != nil {
			return nil, none, err
		}
		serverAddress = addr
	}
	return nil, CreateGatewayInput{
		Kind: kind, DockerNetwork: firstNetwork(target.Networks),
		ZoneID: in.ZoneID, Zone: in.Zone, TunnelID: tunnelID, ServerAddress: serverAddress,
		Target: target.Machine, Trial: in.Trial,
	}, nil
}

// gatewayOnTunnelAgent is the cloudflared the tunnel already runs on machine as a gateway to record, where
// provisioning would redeploy that agent and drop every request riding the tunnel, the browser's own included.
// Nil when the tunnel has no agent on machine.
func (s *Service) gatewayOnTunnelAgent(ctx context.Context, tunnelID string, in CreateExposureInput, machine string) (*Gateway, error) {
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, fmt.Errorf("get tunnel %s: %w", tunnelID, err)
	}
	if t.AgentServiceID == "" || s.containers == nil {
		return nil, nil
	}
	agent, err := s.containers.ContainerByStackID(ctx, t.AgentServiceID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve tunnel agent %s: %w", t.AgentServiceID, err)
	}
	if agent.Machine != machine || len(agent.Networks) == 0 {
		return nil, nil
	}
	now := s.now().UTC()
	return &Gateway{
		ID: ids.New(), Kind: GatewayTunnel, DockerNetwork: agent.Networks[0], Networks: agent.Networks, Machine: machine,
		ServiceID: t.AgentServiceID, ServiceName: agent.Name, TunnelID: tunnelID, ZoneID: in.ZoneID, Zone: in.Zone,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

// autoGatewayKind defaults to tunnel when Cloudflare is connected and a tunnel already exists, else proxy.
func (s *Service) autoGatewayKind(ctx context.Context) (GatewayKind, string, error) {
	connected, err := s.cloudflareConnected(ctx)
	if err != nil {
		return "", "", err
	}
	if !connected {
		return GatewayProxy, "", nil
	}
	tunnelID, err := s.defaultTunnelID(ctx)
	if err != nil {
		return "", "", err
	}
	if tunnelID == "" {
		return GatewayProxy, "", nil
	}
	return GatewayTunnel, tunnelID, nil
}

// defaultTunnelID picks the instance's tunnel to provision a new tunnel gateway against; there is normally
// exactly one, created during Cloudflare onboarding, and "" with none.
func (s *Service) defaultTunnelID(ctx context.Context) (string, error) {
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return "", fmt.Errorf("list tunnels: %w", err)
	}
	if len(tunnels) == 0 {
		return "", nil
	}
	return tunnels[0].ID, nil
}

// instanceServerAddress defaults a new proxy gateway's server address to the instance's own configured host.
func (s *Service) instanceServerAddress(ctx context.Context) (string, error) {
	instanceURL, err := s.instanceURL(ctx)
	if err != nil {
		return "", err
	}
	return hostFromURL(instanceURL)
}

func firstNetwork(networks []string) string {
	if len(networks) == 0 {
		return ""
	}
	return networks[0]
}

// joinGatewayNetworks records target's networks into the gateway's Networks (set union) and, when the
// container is already running, asks a connected runner to join them immediately; a container that is not
// running yet is joined once its deploy reports healthy (ReconcileExposures).
func (s *Service) joinGatewayNetworks(ctx context.Context, g *Gateway, target *ExposureTarget) error {
	if slices.ContainsFunc(target.Networks, func(n string) bool { return n != "" && !g.hasNetwork(n) }) {
		if err := s.recordNetworks(ctx, g, target.Networks); err != nil {
			return fmt.Errorf("record joined networks for gateway %s: %w", g.ID, err)
		}
	}
	if !target.Running || s.runnerJoin == nil || len(target.Networks) == 0 {
		return nil
	}
	gatewayContainer := s.gatewayContainerName(ctx, g)
	if gatewayContainer == "" {
		return nil
	}
	//nolint:errcheck // Every network, recorded or not, since an earlier join may never have reached the runner; best-effort, as before.
	_ = s.runnerJoin.JoinNetworks(ctx, g.Machine, gatewayContainer, target.Networks)
	return nil
}

// recordNetworks adds networks to the gateway as it is now, since another stack's may have been added since g was read.
func (s *Service) recordNetworks(ctx context.Context, g *Gateway, networks []string) error {
	defer s.gatewayTurns.Take(g.ID)()
	now, err := s.repo.GetGateway(ctx, g.ID)
	if err != nil {
		return err
	}
	for _, n := range networks {
		if n != "" && !now.hasNetwork(n) {
			now.Networks = append(now.Networks, n)
		}
	}
	now.UpdatedAt = s.now().UTC()
	g.Networks, g.UpdatedAt = now.Networks, now.UpdatedAt
	return s.repo.SaveGateway(ctx, *now)
}

// ReconcileExposures settles the exposures of containers a deploy just reported running: the gateway joins
// their networks, and a route written before the container had a runtime name (the stack slug stood in) is
// re-routed to the name Docker gave it. A proxy gateway's own deploy gets its routes written back. left says of each hostname
// somebody routed elsewhere at the provider that it stays there.
func (s *Service) ReconcileExposures(ctx context.Context, running []ExposureTarget) (left []string, err error) {
	for i := range running {
		target := &running[i]
		if err := s.syncGatewayOf(ctx, target); err != nil {
			return left, err
		}
		exps, err := s.repo.ListExposuresByService(ctx, target.ContainerID)
		if err != nil {
			return left, fmt.Errorf("list exposures for container %s: %w", target.ContainerID, err)
		}
		for _, e := range exps {
			to, err := s.reconcileExposure(ctx, e, target)
			if err != nil {
				return left, fmt.Errorf("reconcile exposure %s: %w", e.Hostname, err)
			}
			if to != "" {
				left = append(left, fmt.Sprintf("%s still goes to %s, not to %s: the tunnel's route was changed since Nexul set it", e.Hostname, to, target.Name))
			}
		}
	}
	return left, nil
}

// reconcileExposure answers elsewhere, where the tunnel sends the hostname, when somebody changed that and it was left.
func (s *Service) reconcileExposure(ctx context.Context, listed *Exposure, target *ExposureTarget) (elsewhere string, err error) {
	live, err := s.trialsLive(ctx)
	if err != nil {
		return "", err
	}
	release, err := s.holdProvider(ctx, live)
	if err != nil {
		return "", err
	}
	defer release()
	defer s.publishing.Take("hostname " + listed.Hostname)()
	// Read again in the hostname's turn: a row removed since the list must not be saved back, nor its route put back.
	e, err := s.repo.GetExposure(ctx, listed.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get exposure %s: %w", listed.ID, err)
	}
	g, err := s.repo.GetGateway(ctx, e.GatewayID)
	if err != nil {
		return "", fmt.Errorf("get gateway %s: %w", e.GatewayID, err)
	}
	if err := s.joinGatewayNetworks(ctx, g, target); err != nil {
		return "", err
	}
	if target.Name == "" || e.Service == target.Name && e.ServiceID == target.ContainerID {
		return "", nil
	}
	if elsewhere, err = s.reroute(ctx, g, e, target); err != nil {
		return "", err
	}
	e.Service, e.ServiceID, e.UpdatedAt = target.Name, target.ContainerID, s.now().UTC()
	if err := s.repo.SaveExposure(ctx, *e); err != nil {
		return "", fmt.Errorf("save exposure %s: %w", e.ID, err)
	}
	return elsewhere, s.syncProxyRoutes(ctx, g)
}

// reroute points the hostname's tunnel route at the target, unless somebody led it elsewhere since.
func (s *Service) reroute(ctx context.Context, g *Gateway, e *Exposure, target *ExposureTarget) (elsewhere string, err error) {
	if g.Kind != GatewayTunnel {
		return "", nil
	}
	if elsewhere, err = s.routedElsewhere(ctx, g, e, []string{target.Name}); err != nil || elsewhere != "" {
		return elsewhere, err
	}
	tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
	if err != nil {
		return "", err
	}
	return "", s.classify(tp.RouteTunnelHostname(ctx, g.TunnelID, TunnelRoute{Hostname: e.Hostname, Service: tunnelOrigin(target.Name, e.Port)}))
}

// gatewayContainerName resolves a gateway's own backing container name, for the join_networks request.
func (s *Service) gatewayContainerName(ctx context.Context, g *Gateway) string {
	if s.containers == nil || g.ServiceID == "" {
		return ""
	}
	container, err := s.containers.ContainerByStackID(ctx, g.ServiceID)
	if err != nil {
		return ""
	}
	return container.Name
}

// undoRoute puts the hostname's tunnel route back as it was before an exposure that failed; one left there would be listed nowhere.
func (s *Service) undoRoute(ctx context.Context, g *Gateway, hostname, prevRoute string) error {
	if g.Kind != GatewayTunnel {
		return nil
	}
	ctx, cancel := seenThrough(ctx)
	defer cancel()
	if err := s.removeTunnelRoute(ctx, g, hostname, prevRoute); err != nil {
		return fmt.Errorf("the tunnel may still route %s, and that could not be put back: %w", hostname, err)
	}
	return nil
}

// undoRecord takes back what createOrReuseRecord did: the record it made goes, and one it changed is put back.
func (s *Service) undoRecord(ctx context.Context, dnsp DNSProvider, zoneID string, rec *Record) error {
	if rec.found {
		return s.putBack(ctx, dnsp, zoneID, rec)
	}
	ctx, cancel := seenThrough(ctx)
	defer cancel()
	return s.classify(dnsp.DeleteRecord(ctx, zoneID, rec.ID))
}

// createExposureRecord creates the exposure's DNS record: a tunnel ingress rule + CNAME, or a proxy A/AAAA record. prevRoute is
// the route the hostname had in the tunnel before, "" for none.
func (s *Service) createExposureRecord(ctx context.Context, g *Gateway, in CreateExposureInput, target *ExposureTarget, hostname, name string, dnsp DNSProvider) (rec *Record, prevRoute string, err error) {
	switch g.Kind {
	case GatewayTunnel:
		if strings.TrimSpace(g.TunnelID) == "" {
			return nil, "", apperrs.Fatal(fmt.Errorf("%w: gateway %s has no tunnel reference", apperrs.ErrInvalid, g.ID))
		}
		tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
		if err != nil {
			return nil, "", err
		}
		if prevRoute, err = s.routeNow(ctx, tp, g.TunnelID, hostname); err != nil {
			return nil, "", err
		}
		// The record first: a hostname that is somebody's live site has one, and is refused before the tunnel is touched.
		if rec, err = s.createOrReuseRecord(ctx, dnsp, in.ZoneID, hostname, g.record(name)); err != nil {
			return nil, "", err
		}
		origin := tunnelOrigin(target.Name, in.Port)
		if err := tp.RouteTunnelHostname(ctx, g.TunnelID, TunnelRoute{Hostname: hostname, Service: origin}); err != nil {
			// It may be set all the same, with its answer lost.
			if undo := s.undoRoute(ctx, g, hostname, prevRoute); undo != nil {
				logging.FromCtx(ctx).Warn("route not taken back", "hostname", hostname, "error", undo)
			}
			return nil, "", errors.Join(s.classify(err), s.undoRecord(ctx, dnsp, in.ZoneID, rec))
		}
		return rec, prevRoute, nil
	case GatewayProxy:
		rec, err = s.createOrReuseRecord(ctx, dnsp, in.ZoneID, hostname, g.record(name))
		return rec, "", err
	default:
		return nil, "", apperrs.Fatal(fmt.Errorf("%w: unsupported gateway kind %q", apperrs.ErrInvalid, g.Kind))
	}
}

// routeNow is the route the hostname already has in the tunnel, as encodeRoute stores it, which the upsert is about to replace:
// a create that fails, or a trial's revert, puts it back where a plain remove would take away a route the exposure never made.
func (s *Service) routeNow(ctx context.Context, tp TunnelProvider, tunnelID, hostname string) (string, error) {
	routes, err := tp.ListTunnelHostnames(ctx, tunnelID)
	if err != nil {
		return "", s.classify(err)
	}
	i := slices.IndexFunc(routes, func(r TunnelRoute) bool { return r.of(hostname) })
	if i < 0 {
		return "", nil
	}
	return encodeRoute(routes[i])
}

// storedRoute is a remembered rule with origin settings; one without them is stored as its bare service URL, the
// form trials took before settings were kept.
type storedRoute struct {
	Service       string         `json:"service"`
	OriginRequest map[string]any `json:"originRequest"`
}

func encodeRoute(r TunnelRoute) (string, error) {
	if len(r.OriginRequest) == 0 {
		return r.Service, nil
	}
	b, err := json.Marshal(storedRoute{Service: r.Service, OriginRequest: r.OriginRequest})
	if err != nil {
		return "", fmt.Errorf("encode tunnel route %s: %w", r.Hostname, err)
	}
	return string(b), nil
}

// decodeRoute reads what encodeRoute stored; a service URL never starts with a brace.
func decodeRoute(hostname, stored string) TunnelRoute {
	var r storedRoute
	if !strings.HasPrefix(stored, "{") || json.Unmarshal([]byte(stored), &r) != nil {
		return TunnelRoute{Hostname: hostname, Service: stored}
	}
	return TunnelRoute{Hostname: hostname, Service: r.Service, OriginRequest: r.OriginRequest}
}

// record is what brings name to the gateway.
func (g *Gateway) record(name string) RecordInput {
	if g.Kind == GatewayTunnel {
		return tunnelRecord(g.TunnelID, name)
	}
	return RecordInput{Type: aOrAAAA(g.ServerAddress), Name: name, Content: g.ServerAddress, TTL: 1}
}

// createOrReuseRecord creates the record unless one with the same name, type and content is there: an interrupted attempt's or
// somebody else's, which it adopts, or one Nexul made and left there. One that leads nowhere any more is pointed here; any other
// for the hostname is refused, with what to do about it.
func (s *Service) createOrReuseRecord(ctx context.Context, dnsp DNSProvider, zoneID, hostname string, in RecordInput) (*Record, error) {
	records, err := dnsp.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, s.classify(err)
	}
	i := slices.IndexFunc(records, func(r Record) bool { return r.is(hostname, in) })
	if i < 0 {
		i = slices.IndexFunc(records, func(r Record) bool { return r.standsInTheWay(hostname, in) })
	}
	if i < 0 {
		rec, err := dnsp.CreateRecord(ctx, zoneID, in)
		if err != nil {
			return nil, s.classify(err)
		}
		return rec, nil
	}
	r := records[i]
	own, err := s.leftByNexul(ctx, r)
	if err != nil {
		return nil, err
	}
	if r.is(hostname, in) {
		r.found, r.reused = true, !own
		return &r, nil
	}
	if !s.leadsNowhere(ctx, r, hostname) {
		return nil, fmt.Errorf("%w: %s has the DNS record %s %s from before, which was kept. To have the hostname lead here instead, delete that record at your DNS provider, or with dns_record_delete, then try again", apperrs.ErrConflict, hostname, r.Type, r.Content)
	}
	rec, err := dnsp.UpdateRecord(ctx, zoneID, r.ID, in)
	if err != nil {
		return nil, s.classify(err)
	}
	rec.found, rec.reused, rec.undo = true, !own, r.input()
	if !own {
		rec.before = r.input()
	}
	return rec, nil
}

// standsInTheWay reports whether the hostname can't have in as well: beside a CNAME nothing else may lead anywhere, and a second
// address would send every other visitor to the first.
func (r Record) standsInTheWay(hostname string, in RecordInput) bool {
	leads := r.Type == RecordCNAME || r.Type == RecordA || r.Type == RecordAAAA
	return strings.EqualFold(r.Name, hostname) && leads && (r.Type == in.Type || r.Type == RecordCNAME || in.Type == RecordCNAME)
}

// leftByNexul reports whether the record is one Nexul made and left where it was when its hostname moved, as it was then.
func (s *Service) leftByNexul(ctx context.Context, r Record) (bool, error) {
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return false, fmt.Errorf("list tunnels: %w", err)
	}
	services, err := s.repo.ListServiceHostnames(ctx)
	if err != nil {
		return false, fmt.Errorf("list service hostnames: %w", err)
	}
	is := func(left LeftRecord) bool { return left.ID == r.ID && r.is(left.Name, left.RecordInput) }
	return slices.ContainsFunc(tunnels, func(t *Tunnel) bool { return slices.ContainsFunc(t.LeftRecords, is) }) ||
		slices.ContainsFunc(services, func(o *ServiceHostname) bool { return slices.ContainsFunc(o.LeftRecords, is) }), nil
}

// leadsNowhere reports whether the record points at a tunnel of ours that has no route for its hostname, as one does that stayed
// when its exposure went: nobody's site is behind it. In doubt somebody's is.
func (s *Service) leadsNowhere(ctx context.Context, r Record, hostname string) bool {
	tunnelID, ok := strings.CutSuffix(r.Content, ".cfargotunnel.com")
	if !ok || r.Type != RecordCNAME {
		return false
	}
	if _, err := s.repo.GetTunnel(ctx, tunnelID); err != nil {
		return false
	}
	tp, err := s.tunnelProviderFor(ctx, tunnelID)
	if err != nil {
		return false
	}
	nothing, err := tp.AnswersNothing(ctx, tunnelID, hostname)
	return err == nil && nothing && s.recordFree(ctx, r.ID, "", hostname) == nil
}

// ListExposures returns every locally-tracked exposure, oldest first.
func (s *Service) ListExposures(ctx context.Context) ([]*Exposure, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	exps, err := s.repo.ListExposures(ctx)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	return exps, nil
}

// GetExposure returns one locally-tracked exposure.
func (s *Service) GetExposure(ctx context.Context, exposureID string) (*Exposure, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(exposureID) == "" {
		return nil, fmt.Errorf("%w: exposure id is required", apperrs.ErrInvalid)
	}
	e, err := s.repo.GetExposure(ctx, exposureID)
	if err != nil {
		return nil, fmt.Errorf("get exposure %s: %w", exposureID, err)
	}
	return e, nil
}

// ExposuresForService returns the hostname+port of every exposure routed to a service by its legacy name,
// for the by-name alias route.
func (s *Service) ExposuresForService(ctx context.Context, serviceName string) ([]ExposureSummary, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(serviceName) == "" {
		return nil, fmt.Errorf("%w: service is required", apperrs.ErrInvalid)
	}
	exps, err := s.repo.ListExposuresByServiceName(ctx, serviceName)
	if err != nil {
		return nil, fmt.Errorf("list exposures for service %s: %w", serviceName, err)
	}
	return exposureSummaries(exps), nil
}

// ExposuresForContainer returns the hostname+port of every exposure routed to a container by id.
func (s *Service) ExposuresForContainer(ctx context.Context, containerID string) ([]ExposureSummary, error) {
	if strings.TrimSpace(containerID) == "" {
		return nil, fmt.Errorf("%w: service id is required", apperrs.ErrInvalid)
	}
	exps, err := s.repo.ListExposuresByService(ctx, containerID)
	if err != nil {
		return nil, fmt.Errorf("list exposures for container %s: %w", containerID, err)
	}
	return exposureSummaries(exps), nil
}

func exposureSummaries(exps []*Exposure) []ExposureSummary {
	out := make([]ExposureSummary, 0, len(exps))
	for _, e := range exps {
		out = append(out, ExposureSummary{Hostname: e.Hostname, Port: e.Port})
	}
	return out
}

// StackExposures returns the exposures that are a stack's own, oldest first.
func (s *Service) StackExposures(ctx context.Context, stackID string) ([]*Exposure, error) {
	if strings.TrimSpace(stackID) == "" {
		return nil, fmt.Errorf("%w: stack id is required", apperrs.ErrInvalid)
	}
	exps, err := s.repo.ListExposuresByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list exposures for stack %s: %w", stackID, err)
	}
	return exps, nil
}

// ExposuresOfStacks is StackExposures for several stacks in one read, by stack id.
func (s *Service) ExposuresOfStacks(ctx context.Context, stackIDs []string) (map[string][]*Exposure, error) {
	if len(stackIDs) == 0 {
		return nil, nil
	}
	return s.repo.ListExposuresByStacks(ctx, stackIDs)
}

// TunnelHostnames lists, in order, the hostnames a tunnel sends to these stacks: their exposures on a tunnel gateway, and each
// tunnel's own hostname, or another stack's, that names one of containers, on any machine.
func (s *Service) TunnelHostnames(ctx context.Context, stackIDs, containers []string) ([]string, error) {
	var out []string
	theirs := func(host string) bool {
		return slices.ContainsFunc(containers, func(name string) bool { return strings.EqualFold(name, host) })
	}
	byStack, err := s.ExposuresOfStacks(ctx, stackIDs)
	if err != nil {
		return nil, err
	}
	gateways, err := s.repo.ListGateways(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways: %w", err)
	}
	// One of another stack leads there as well when that stack has a row for the same container.
	all, err := s.repo.ListExposures(ctx)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	exps := slices.DeleteFunc(all, func(e *Exposure) bool { return !theirs(e.Service) })
	for _, own := range byStack {
		exps = append(exps, own...)
	}
	for _, e := range exps {
		if slices.ContainsFunc(gateways, func(g *Gateway) bool { return g.ID == e.GatewayID && g.Kind == GatewayTunnel }) {
			out = append(out, e.Hostname)
		}
	}
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tunnels: %w", err)
	}
	for _, t := range tunnels {
		if t.Hostname != "" && theirs(serviceHost(t.Service)) {
			out = append(out, t.Hostname)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// GatewayMachines lists the machines whose proxy gateways route a hostname to these stacks.
func (s *Service) GatewayMachines(ctx context.Context, stackIDs []string) ([]string, error) {
	byStack, err := s.ExposuresOfStacks(ctx, stackIDs)
	if err != nil || len(byStack) == 0 {
		return nil, err
	}
	gateways, err := s.repo.ListGateways(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways: %w", err)
	}
	var out []string
	for _, g := range gateways {
		routes := func(exps []*Exposure) bool {
			return slices.ContainsFunc(exps, func(e *Exposure) bool { return e.GatewayID == g.ID })
		}
		if g.Kind == GatewayProxy && !slices.Contains(out, g.Machine) && slices.ContainsFunc(slices.Collect(maps.Values(byStack)), routes) {
			out = append(out, g.Machine)
		}
	}
	return out, nil
}

// serviceHost is the host a tunnel route's local service is reached at, "" when it names none.
func serviceHost(service string) string {
	u, err := url.Parse(service)
	if err != nil {
		return ""
	}
	return strings.TrimRight(strings.ToLower(u.Hostname()), ".")
}

// RepairExposure points e at containerID, the one that should serve it, when its own is gone, was never named, or is the
// stack's placeholder, and keeps the row.
func (s *Service) RepairExposure(ctx context.Context, e *Exposure, containerID string) error {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return err
	}
	if e.ServiceID != "" {
		now, err := s.containers.ContainerByID(ctx, e.ServiceID)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return fmt.Errorf("resolve container %s: %w", e.ServiceID, err)
		}
		if err == nil && !now.Placeholder {
			return nil
		}
	}
	target, err := s.containers.ContainerByID(ctx, containerID)
	if err != nil {
		return fmt.Errorf("%s points at %s, which does not run: %w", e.Hostname, e.Service, err)
	}
	g, err := s.repo.GetGateway(ctx, e.GatewayID)
	if err != nil {
		return fmt.Errorf("get gateway %s: %w", e.GatewayID, err)
	}
	if err := onGatewayMachine(g, target); err != nil {
		return fmt.Errorf("%s: %w", e.Hostname, err)
	}
	_, err = s.reconcileExposure(ctx, e, target)
	return err
}

// DeleteExposure reverses CreateExposure: removes the ingress rule, the DNS record unless it was adopted, and the row.
// left says what it found changed by somebody and did not remove.
func (s *Service) DeleteExposure(ctx context.Context, exposureID string) (left string, err error) {
	if err := s.require(ctx, permissions.DNSDelete); err != nil {
		return "", err
	}
	return s.deleteExposure(ctx, exposureID, exposureRemoval{})
}

func (s *Service) deleteExposure(ctx context.Context, exposureID string, how exposureRemoval) (left string, err error) {
	if strings.TrimSpace(exposureID) == "" {
		return "", fmt.Errorf("%w: exposure id is required", apperrs.ErrInvalid)
	}
	live, err := s.trialsLive(ctx)
	if err != nil {
		return "", err
	}
	if live {
		if t, err := s.openTrialFor(ctx, "", exposureID); err != nil || t != nil {
			return "", errors.Join(err, s.revertNow(ctx, t))
		}
	}
	release, err := s.holdProvider(ctx, live)
	if err != nil {
		return "", err
	}
	defer release()
	e, err := s.repo.GetExposure(ctx, exposureID)
	if err != nil {
		return "", fmt.Errorf("get exposure %s: %w", exposureID, err)
	}
	defer s.publishing.Take("hostname " + e.Hostname)()
	// A deploy's report may have led it to another container while this waited.
	if e, err = s.repo.GetExposure(ctx, exposureID); err != nil {
		return "", fmt.Errorf("get exposure %s: %w", exposureID, err)
	}
	return s.removeExposure(ctx, e, how)
}

// exposureRemoval is how an exposure is removed; the zero value is a plain delete.
type exposureRemoval struct {
	// stackContainers are the stack's, by Docker's names, on its delete: a hostname routed to one of them is the exposure's too.
	stackContainers []string
	// trialID notes the row's delete on that trial, in the delete's own transaction.
	trialID string
	// prevRoute is the tunnel route the hostname had before the exposure, put back in place of a remove.
	prevRoute string
}

// removeExposure reverses CreateExposure step by step; each step already done at the provider counts as done.
func (s *Service) removeExposure(ctx context.Context, e *Exposure, how exposureRemoval) (left string, err error) {
	g, err := s.repo.GetGateway(ctx, e.GatewayID)
	if err != nil {
		return "", fmt.Errorf("get gateway %s: %w", e.GatewayID, err)
	}
	elsewhere, err := s.routedElsewhere(ctx, g, e, how.stackContainers)
	if err != nil {
		return "", err
	}
	if elsewhere != "" {
		left = fmt.Sprintf("%s and its DNS record, since the tunnel sends it to %s now, which Nexul didn't set", e.Hostname, elsewhere)
	}
	if g.Kind == GatewayTunnel && left == "" {
		if err := s.removeTunnelRoute(ctx, g, e.Hostname, how.prevRoute); err != nil {
			return "", err
		}
	}
	if left == "" {
		if left, err = s.releaseExposureRecord(ctx, g, e); err != nil {
			return "", err
		}
	}
	evt := s.exposureEvent(ExposureChangedEvent{
		ExposureID: e.ID, GatewayID: e.GatewayID, Hostname: e.Hostname, Service: e.Service, Port: e.Port, Action: "deleted",
	})
	if err := s.deleteExposureRow(ctx, e.ID, how.trialID, evt); err != nil {
		return "", fmt.Errorf("delete exposure %s: %w", e.ID, err)
	}
	// Deleted; routes that miss the gateway now go with its next sync, at the latest the runner's next connect.
	if err := s.syncProxyRoutes(ctx, g); err != nil {
		logging.FromCtx(ctx).Warn("exposure routes not sent", "gateway_id", g.ID, "error", err)
	}
	return left, nil
}

// releaseExposureRecord deletes the exposure's DNS record, or leaves one it adopted as somebody had it.
func (s *Service) releaseExposureRecord(ctx context.Context, g *Gateway, e *Exposure) (left string, err error) {
	if e.RecordID == "" || e.RecordAdopted && e.RecordBefore == nil {
		return "", nil
	}
	dnsp, err := s.providerFor(ctx)
	if err != nil {
		return "", err
	}
	wrote := g.record(e.Hostname)
	held := Record{ID: e.RecordID, ZoneID: e.ZoneID, Name: e.Hostname, Type: wrote.Type, Content: wrote.Content, reused: e.RecordAdopted, before: e.RecordBefore}
	if e.RecordAdopted {
		_, err := s.leaveAdopted(ctx, dnsp, held, "exposure:"+e.ID)
		return "", err
	}
	return s.deleteOwn(ctx, dnsp, held)
}

// routedElsewhere is where the tunnel sends the hostname when that is neither the exposure's container nor one of own: somebody
// led it there since. A route to any of these is still the exposure's, on another port too: left up, a later stack of that name
// would be public on it.
func (s *Service) routedElsewhere(ctx context.Context, g *Gateway, e *Exposure, own []string) (service string, err error) {
	if g.Kind != GatewayTunnel {
		return "", nil
	}
	tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
	if err != nil {
		return "", err
	}
	routes, err := tp.ListTunnelHostnames(ctx, g.TunnelID)
	if err != nil {
		if err = s.classify(err); errors.Is(err, apperrs.ErrNotFound) {
			return "", nil // the tunnel is gone, and its routes with it
		}
		return "", err
	}
	i := slices.IndexFunc(routes, func(r TunnelRoute) bool { return r.of(e.Hostname) })
	if i < 0 {
		return "", nil
	}
	host, _ := routeTarget(routes[i].Service)
	if host != "" && (host == e.Service || slices.Contains(own, host)) {
		return "", nil
	}
	slog.WarnContext(ctx, "a hostname was left as it is, since somebody routed it elsewhere", "hostname", e.Hostname, "service", routes[i].Service)
	return routes[i].Service, nil
}

func (s *Service) removeTunnelRoute(ctx context.Context, g *Gateway, hostname, prevRoute string) error {
	tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
	if err != nil {
		return err
	}
	if prevRoute != "" {
		if err := tp.RouteTunnelHostname(ctx, g.TunnelID, decodeRoute(hostname, prevRoute)); err != nil {
			return s.classify(err)
		}
		return nil
	}
	// Not found at the provider means this step is already done, as after an interrupted delete.
	if err := tp.RemoveTunnelHostname(ctx, g.TunnelID, hostname); err != nil && !errors.Is(s.classify(err), apperrs.ErrNotFound) {
		return s.classify(err)
	}
	return nil
}

func (s *Service) deleteExposureRow(ctx context.Context, exposureID, trialID string, evt eventbus.OutboxEvent) error {
	if trialID != "" {
		return s.repo.RemoveOnTrial(ctx, trialID, TrialExposure, exposureID, evt)
	}
	return s.repo.DeleteExposure(ctx, exposureID, evt)
}

// DeleteExposuresForStack releases every hostname a stack holds before the stack itself is torn down, also one it is given
// while the provider is asked. One that someone has routed to something else since stays up.
func (s *Service) DeleteExposuresForStack(ctx context.Context, stackID string, containers []string) error {
	released := map[string]bool{}
	for {
		exps, err := s.StackExposures(ctx, stackID)
		if err != nil {
			return err
		}
		exps = slices.DeleteFunc(exps, func(e *Exposure) bool { return released[e.ID] })
		if len(exps) == 0 {
			return nil
		}
		for _, e := range exps {
			if err := s.releaseForStack(ctx, e, containers); err != nil {
				return fmt.Errorf("release hostname %s: %w", e.Hostname, err)
			}
			released[e.ID] = true
		}
	}
}

// releaseForStack is done also when somebody deleted e since it was listed: "not found" would read as the stack being gone.
func (s *Service) releaseForStack(ctx context.Context, e *Exposure, containers []string) error {
	_, err := s.deleteExposure(ctx, e.ID, exposureRemoval{stackContainers: containers})
	if err == nil {
		return nil
	}
	if _, gone := s.repo.GetExposure(ctx, e.ID); errors.Is(gone, apperrs.ErrNotFound) {
		return nil
	}
	return err
}

func (s *Service) exposureEvent(ev ExposureChangedEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicExposureChanged, Payload: ev}
}

// aOrAAAA picks the record type for a server address: an IPv6 literal gets
// AAAA, everything else (IPv4, or a hostname the provider resolves) gets A.
func aOrAAAA(address string) RecordType {
	if ip := net.ParseIP(strings.TrimSpace(address)); ip != nil && ip.To4() == nil {
		return RecordAAAA
	}
	return RecordA
}
