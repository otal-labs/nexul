package dns

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	rec, err := s.createExposureRecord(ctx, g, in, target, hostname, name, dnsp, e.Trial)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	*e = Exposure{
		ID: e.ID, GatewayID: g.ID, Hostname: hostname, ServiceID: target.ContainerID, Service: target.Name,
		Port: in.Port, ZoneID: in.ZoneID, Zone: in.Zone, RecordID: rec.ID, CreatedAt: now, UpdatedAt: now, Trial: e.Trial,
	}
	evt := s.exposureEvent(ExposureChangedEvent{
		ExposureID: e.ID, GatewayID: g.ID, Hostname: hostname, Service: target.Name, Port: in.Port, Action: "created",
	})
	if e.Trial != nil {
		e.Trial.KeepRecord = rec.reused
	}
	if err := s.saveNewExposure(ctx, e, evt); err != nil {
		return nil, err
	}
	// The provider was asked since the check, and the copy may have been closed, or its stack deleted, meanwhile.
	if err := cmp.Or(s.refuseOpenTunnel(ctx, g, target), s.refuseDeleted(ctx, target)); err != nil {
		how := exposureRemoval{keepRecord: rec.reused}
		if e.Trial != nil {
			how.trialID, how.prevRoute = e.Trial.ID, e.Trial.PrevRoute
		}
		return nil, errors.Join(err, s.removeExposure(context.WithoutCancel(ctx), e, how))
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
		kind, tunnelID = s.autoGatewayKind(ctx)
	}
	if kind == GatewayTunnel && tunnelID == "" {
		id, ok := s.defaultTunnelID(ctx)
		if !ok {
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
func (s *Service) autoGatewayKind(ctx context.Context) (GatewayKind, string) {
	if s.cloudflareConnected(ctx) {
		if tunnelID, ok := s.defaultTunnelID(ctx); ok {
			return GatewayTunnel, tunnelID
		}
	}
	return GatewayProxy, ""
}

// defaultTunnelID picks the instance's tunnel to provision a new tunnel gateway against; there is normally
// exactly one, created during Cloudflare onboarding.
func (s *Service) defaultTunnelID(ctx context.Context) (string, bool) {
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil || len(tunnels) == 0 {
		return "", false
	}
	return tunnels[0].ID, true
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
	lock := s.gatewayLock(g.ID)
	lock.Lock()
	defer lock.Unlock()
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
// re-routed to the name Docker gave it. A proxy gateway's own deploy gets its routes written back.
func (s *Service) ReconcileExposures(ctx context.Context, running []ExposureTarget) error {
	for i := range running {
		target := &running[i]
		if err := s.syncGatewayOf(ctx, target); err != nil {
			return err
		}
		exps, err := s.repo.ListExposuresByService(ctx, target.ContainerID)
		if err != nil {
			return fmt.Errorf("list exposures for container %s: %w", target.ContainerID, err)
		}
		for _, e := range exps {
			if err := s.reconcileExposure(ctx, e, target); err != nil {
				return fmt.Errorf("reconcile exposure %s: %w", e.Hostname, err)
			}
		}
	}
	return nil
}

func (s *Service) reconcileExposure(ctx context.Context, listed *Exposure, target *ExposureTarget) error {
	live, err := s.trialsLive(ctx)
	if err != nil {
		return err
	}
	release, err := s.holdProvider(ctx, live)
	if err != nil {
		return err
	}
	defer release()
	defer s.publishing.Take("hostname " + listed.Hostname)()
	// Read again in the hostname's turn: a row removed since the list must not be saved back, nor its route put back.
	e, err := s.repo.GetExposure(ctx, listed.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get exposure %s: %w", listed.ID, err)
	}
	g, err := s.repo.GetGateway(ctx, e.GatewayID)
	if err != nil {
		return fmt.Errorf("get gateway %s: %w", e.GatewayID, err)
	}
	if err := s.joinGatewayNetworks(ctx, g, target); err != nil {
		return err
	}
	if target.Name == "" || e.Service == target.Name && e.ServiceID == target.ContainerID {
		return nil
	}
	if g.Kind == GatewayTunnel {
		tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
		if err != nil {
			return err
		}
		if err := tp.RouteTunnelHostname(ctx, g.TunnelID, TunnelRoute{Hostname: e.Hostname, Service: tunnelOrigin(target.Name, e.Port)}); err != nil {
			return s.classify(err)
		}
	}
	e.Service, e.ServiceID, e.UpdatedAt = target.Name, target.ContainerID, s.now().UTC()
	if err := s.repo.SaveExposure(ctx, *e); err != nil {
		return fmt.Errorf("save exposure %s: %w", e.ID, err)
	}
	return s.syncProxyRoutes(ctx, g)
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

// createExposureRecord creates the exposure's DNS record: a tunnel ingress rule + CNAME, or a proxy A/AAAA record.
func (s *Service) createExposureRecord(ctx context.Context, g *Gateway, in CreateExposureInput, target *ExposureTarget, hostname, name string, dnsp DNSProvider, trial *Trial) (*Record, error) {
	switch g.Kind {
	case GatewayTunnel:
		if strings.TrimSpace(g.TunnelID) == "" {
			return nil, apperrs.Fatal(fmt.Errorf("%w: gateway %s has no tunnel reference", apperrs.ErrInvalid, g.ID))
		}
		tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
		if err != nil {
			return nil, err
		}
		if err := s.rememberRoute(ctx, tp, g.TunnelID, hostname, trial); err != nil {
			return nil, err
		}
		origin := tunnelOrigin(target.Name, in.Port)
		if err := tp.RouteTunnelHostname(ctx, g.TunnelID, TunnelRoute{Hostname: hostname, Service: origin}); err != nil {
			return nil, s.classify(err)
		}
		return s.createOrReuseRecord(ctx, dnsp, in.ZoneID, hostname, RecordInput{
			Type: RecordCNAME, Name: name, Content: g.TunnelID + ".cfargotunnel.com", TTL: 1, Proxied: true,
		})
	case GatewayProxy:
		return s.createOrReuseRecord(ctx, dnsp, in.ZoneID, hostname, RecordInput{
			Type: aOrAAAA(g.ServerAddress), Name: name, Content: g.ServerAddress, TTL: 1,
		})
	default:
		return nil, apperrs.Fatal(fmt.Errorf("%w: unsupported gateway kind %q", apperrs.ErrInvalid, g.Kind))
	}
}

// rememberRoute notes on the trial the route the hostname already has in the tunnel, which the upsert is about to
// replace, so a revert puts it back where a plain remove would take away a route the exposure never made.
func (s *Service) rememberRoute(ctx context.Context, tp TunnelProvider, tunnelID, hostname string, trial *Trial) error {
	if trial == nil {
		return nil
	}
	routes, err := tp.ListTunnelHostnames(ctx, tunnelID)
	if err != nil {
		return s.classify(err)
	}
	for _, r := range routes {
		if !strings.EqualFold(r.Hostname, hostname) {
			continue
		}
		prev, err := encodeRoute(r)
		if err != nil {
			return err
		}
		trial.PrevRoute = prev
	}
	return nil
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

// createOrReuseRecord creates the record unless an interrupted attempt already left one with the same name,
// type and content; any other record on the name still fails with the provider's own message.
func (s *Service) createOrReuseRecord(ctx context.Context, dnsp DNSProvider, zoneID, hostname string, in RecordInput) (*Record, error) {
	records, err := dnsp.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, s.classify(err)
	}
	for i := range records {
		r := records[i]
		if strings.EqualFold(r.Name, hostname) && r.Type == in.Type && strings.EqualFold(r.Content, in.Content) {
			r.reused = true
			return &r, nil
		}
	}
	rec, err := dnsp.CreateRecord(ctx, zoneID, in)
	if err != nil {
		return nil, s.classify(err)
	}
	return rec, nil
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

// HostnamesThrough lists the hostnames that a stack's containers on machine still serve: its own through a gateway there, which
// reaches no other machine, and every one of a gateway that is the stack itself. A gateway of no known machine counts as there.
func (s *Service) HostnamesThrough(ctx context.Context, stackID, machine string) ([]string, error) {
	byStack, err := s.ExposuresOfStacks(ctx, []string{stackID})
	if err != nil {
		return nil, err
	}
	gateways, err := s.repo.ListGateways(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways: %w", err)
	}
	all, err := s.repo.ListExposures(ctx)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	there := map[string]*Gateway{}
	for _, g := range gateways {
		if g.Machine == machine || g.Machine == "" {
			there[g.ID] = g
		}
	}
	var out []string
	for _, e := range all {
		g := there[e.GatewayID]
		if g != nil && (g.ServiceID == stackID || slices.ContainsFunc(byStack[stackID], func(own *Exposure) bool { return own.ID == e.ID })) {
			out = append(out, e.Hostname)
		}
	}
	slices.Sort(out)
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
	return s.reconcileExposure(ctx, e, target)
}

// DeleteExposure reverses CreateExposure: removes the ingress rule or A/AAAA record and drops the DNS record and row.
func (s *Service) DeleteExposure(ctx context.Context, exposureID string) error {
	if err := s.require(ctx, permissions.DNSDelete); err != nil {
		return err
	}
	return s.deleteExposure(ctx, exposureID, exposureRemoval{})
}

func (s *Service) deleteExposure(ctx context.Context, exposureID string, how exposureRemoval) error {
	if strings.TrimSpace(exposureID) == "" {
		return fmt.Errorf("%w: exposure id is required", apperrs.ErrInvalid)
	}
	live, err := s.trialsLive(ctx)
	if err != nil {
		return err
	}
	if live {
		if t, err := s.openTrialFor(ctx, "", exposureID); err != nil || t != nil {
			return errors.Join(err, s.revertNow(ctx, t))
		}
	}
	release, err := s.holdProvider(ctx, live)
	if err != nil {
		return err
	}
	defer release()
	e, err := s.repo.GetExposure(ctx, exposureID)
	if err != nil {
		return fmt.Errorf("get exposure %s: %w", exposureID, err)
	}
	defer s.publishing.Take("hostname " + e.Hostname)()
	// A deploy's report may have led it to another container while this waited.
	if e, err = s.repo.GetExposure(ctx, exposureID); err != nil {
		return fmt.Errorf("get exposure %s: %w", exposureID, err)
	}
	return s.removeExposure(ctx, e, how)
}

// exposureRemoval is how an exposure is removed; the zero value is a plain delete.
type exposureRemoval struct {
	// forStack is a stack's delete. A hostname that someone has since routed at the provider to anything but one of
	// stackContainers, by Docker's names, then stays up, and only the row goes.
	forStack        bool
	stackContainers []string
	// trialID notes the row's delete on that trial, in the delete's own transaction.
	trialID string
	// keepRecord leaves the DNS record, one that existed before the exposure.
	keepRecord bool
	// prevRoute is the tunnel route the hostname had before the exposure, put back in place of a remove.
	prevRoute string
}

// removeExposure reverses CreateExposure step by step; each step already done at the provider counts as done.
func (s *Service) removeExposure(ctx context.Context, e *Exposure, how exposureRemoval) error {
	g, err := s.repo.GetGateway(ctx, e.GatewayID)
	if err != nil {
		return fmt.Errorf("get gateway %s: %w", e.GatewayID, err)
	}
	elsewhere, err := s.routedElsewhere(ctx, g, e, how)
	if err != nil {
		return err
	}
	if g.Kind == GatewayTunnel && !elsewhere {
		if err := s.removeTunnelRoute(ctx, g, e, how.prevRoute); err != nil {
			return err
		}
	}
	if e.RecordID != "" && !how.keepRecord && !elsewhere {
		dnsp, err := s.providerFor(ctx)
		if err != nil {
			return err
		}
		if err := dnsp.DeleteRecord(ctx, e.ZoneID, e.RecordID); err != nil && !errors.Is(s.classify(err), apperrs.ErrNotFound) {
			return s.classify(err)
		}
	}
	evt := s.exposureEvent(ExposureChangedEvent{
		ExposureID: e.ID, GatewayID: e.GatewayID, Hostname: e.Hostname, Service: e.Service, Port: e.Port, Action: "deleted",
	})
	if err := s.deleteExposureRow(ctx, e.ID, how.trialID, evt); err != nil {
		return fmt.Errorf("delete exposure %s: %w", e.ID, err)
	}
	// Deleted; routes that miss the gateway now go with its next sync, at the latest the runner's next connect.
	if err := s.syncProxyRoutes(ctx, g); err != nil {
		logging.FromCtx(ctx).Warn("exposure routes not sent", "gateway_id", g.ID, "error", err)
	}
	return nil
}

// routedElsewhere reports whether the tunnel sends the hostname to a container that is not the stack's. A route to any of
// the stack's own is still its, on another port too: left up, a later stack of that name would be public on it.
func (s *Service) routedElsewhere(ctx context.Context, g *Gateway, e *Exposure, how exposureRemoval) (bool, error) {
	if !how.forStack || g.Kind != GatewayTunnel {
		return false, nil
	}
	tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
	if err != nil {
		return false, err
	}
	routes, err := tp.ListTunnelHostnames(ctx, g.TunnelID)
	if err != nil {
		if err = s.classify(err); errors.Is(err, apperrs.ErrNotFound) {
			return false, nil // the tunnel is gone, and its routes with it
		}
		return false, err
	}
	i := slices.IndexFunc(routes, func(r TunnelRoute) bool { return strings.EqualFold(r.Hostname, e.Hostname) })
	if i < 0 {
		return false, nil
	}
	host, _ := routeTarget(routes[i].Service)
	return host == "" || host != e.Service && !slices.Contains(how.stackContainers, host), nil
}

func (s *Service) removeTunnelRoute(ctx context.Context, g *Gateway, e *Exposure, prevRoute string) error {
	tp, err := s.tunnelProviderFor(ctx, g.TunnelID)
	if err != nil {
		return err
	}
	if prevRoute != "" {
		if err := tp.RouteTunnelHostname(ctx, g.TunnelID, decodeRoute(e.Hostname, prevRoute)); err != nil {
			return s.classify(err)
		}
		return nil
	}
	// Not found at the provider means this step is already done, as after an interrupted delete.
	if err := tp.RemoveTunnelHostname(ctx, g.TunnelID, e.Hostname); err != nil && !errors.Is(s.classify(err), apperrs.ErrNotFound) {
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
	err := s.deleteExposure(ctx, e.ID, exposureRemoval{forStack: true, stackContainers: containers})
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
