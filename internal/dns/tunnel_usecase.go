package dns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// tunnelWait bounds a change to a tunnel at the provider and in the store.
const tunnelWait = time.Minute

// seenThrough is ctx for a change the provider makes at once and the store has to follow: whoever asked may leave in between.
func seenThrough(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), tunnelWait)
}

// CreateTunnel creates a tunnel, stores it with its token encrypted at rest, publishing tunnel_changed.
func (s *Service) CreateTunnel(ctx context.Context, in CreateTunnelInput) (*Tunnel, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	acct, err := s.creationAccount(ctx, in.AccountID)
	if err != nil {
		return nil, err
	}
	defer s.publishing.Take("new tunnel " + strings.TrimSpace(in.Name))()
	// A retried onboarding step reuses the tunnel it already created instead of piling up duplicates at Cloudflare.
	existing, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tunnels: %w", err)
	}
	for _, t := range existing {
		if t.Name == strings.TrimSpace(in.Name) && (acct == "" || t.AccountID == acct) {
			return t, nil
		}
	}
	p, err := s.tunnelProviderIn(ctx, acct)
	if err != nil {
		return nil, err
	}
	ctx, cancel := seenThrough(ctx)
	defer cancel()
	t, err := p.CreateTunnel(ctx, strings.TrimSpace(in.Name))
	if err != nil {
		return nil, s.classify(err)
	}
	enc, err := s.encryptTunnelToken(t.Token)
	if err != nil {
		return nil, err
	}
	t.Token = enc
	t.CreatedAt = s.now().UTC()
	t.UpdatedAt = t.CreatedAt
	evt := s.tunnelEvent(TunnelChangedEvent{TunnelID: t.ID, Name: t.Name, Action: "created"})
	if err := s.repo.SaveTunnel(ctx, *t, evt); err != nil {
		return nil, fmt.Errorf("save tunnel %s: %w", t.ID, err)
	}
	return t, nil
}

// DescribeTunnel reads a tunnel the machine scan found running (its id came off the container's token) back
// from the provider: name and status, its routed hostnames, and every CNAME across the token's zones that
// targets it. Nothing is stored; Tracked says whether this instance already owns the tunnel.
func (s *Service) DescribeTunnel(ctx context.Context, tunnelID string) (*TunnelInfo, error) {
	if strings.TrimSpace(tunnelID) == "" {
		return nil, fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	tp, err := s.tunnelProviderFor(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	t, err := tp.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, s.classify(err)
	}
	routes, err := tp.ListTunnelHostnames(ctx, tunnelID)
	if err != nil {
		return nil, s.classify(err)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	records, _, err := s.tunnelRecords(ctx, p, tunnelID)
	if err != nil {
		return nil, err
	}
	tracked := false
	if s.repo != nil {
		if _, err := s.repo.GetTunnel(ctx, tunnelID); err == nil {
			tracked = true
		}
	}
	return &TunnelInfo{ID: t.ID, Name: t.Name, Status: t.Status, Tracked: tracked, Routes: routes, Records: records}, nil
}

// tunnelRecords finds every CNAME across the token's zones that targets the tunnel, plus zone id → name.
func (s *Service) tunnelRecords(ctx context.Context, p DNSProvider, tunnelID string) ([]Record, map[string]string, error) {
	zones, err := p.ListZones(ctx)
	if err != nil {
		return nil, nil, s.classify(err)
	}
	target := tunnelID + ".cfargotunnel.com"
	records := []Record{}
	names := make(map[string]string, len(zones))
	for _, z := range zones {
		names[z.ID] = z.Name
		recs, err := p.ListRecords(ctx, z.ID)
		if err != nil {
			return nil, nil, s.classify(err)
		}
		for _, r := range recs {
			if r.Type == RecordCNAME && r.Content == target {
				records = append(records, r)
			}
		}
	}
	return records, names, nil
}

// ListTunnels returns every locally-tracked tunnel, oldest first, with the connector status the provider reports now.
func (s *Service) ListTunnels(ctx context.Context) ([]*Tunnel, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tunnels: %w", err)
	}
	s.refreshTunnelStatuses(ctx, tunnels)
	return tunnels, nil
}

// refreshTunnelStatuses overlays each row's status with its account's provider answer (one list call per account)
// and stores what changed. An unreachable provider leaves that account's rows as stored: the list never fails on it.
func (s *Service) refreshTunnelStatuses(ctx context.Context, tunnels []*Tunnel) {
	byAccount := map[string][]*Tunnel{}
	for _, t := range tunnels {
		byAccount[t.AccountID] = append(byAccount[t.AccountID], t)
	}
	for account, rows := range byAccount {
		live, err := s.liveTunnelStatuses(ctx, account)
		if err != nil {
			logging.FromCtx(ctx).Warn("tunnel statuses not refreshed", "account_id", account, "error", err)
			continue
		}
		for _, t := range rows {
			if status, ok := live[t.ID]; ok {
				s.storeTunnelStatus(ctx, t, status)
			}
		}
	}
}

func (s *Service) liveTunnelStatuses(ctx context.Context, account string) (map[string]string, error) {
	p, err := s.tunnelProviderIn(ctx, account)
	if err != nil {
		return nil, err
	}
	listed, err := p.ListTunnels(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(listed))
	for _, t := range listed {
		out[t.ID] = t.Status
	}
	return out, nil
}

// storeTunnelStatus sets the row's status and persists it when it changed, so every reader of the repo sees it.
func (s *Service) storeTunnelStatus(ctx context.Context, t *Tunnel, status string) {
	if t.Status == status {
		return
	}
	t.Status = status
	if err := s.repo.UpdateTunnelStatus(ctx, t.ID, status); err != nil {
		logging.FromCtx(ctx).Warn("tunnel status not stored", "tunnel_id", t.ID, "error", err)
	}
}

// GetTunnel returns one locally-tracked tunnel.
func (s *Service) GetTunnel(ctx context.Context, tunnelID string) (*Tunnel, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tunnelID) == "" {
		return nil, fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, fmt.Errorf("get tunnel %s: %w", tunnelID, err)
	}
	return t, nil
}

// RouteTunnelHostname adds the ingress rule and creates the CNAME pointing the hostname at the tunnel; with no
// local service given, the hostname routes to this Nexul instance.
func (s *Service) RouteTunnelHostname(ctx context.Context, in RouteTunnelInput) (*Tunnel, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	return s.routeTunnelHostname(ctx, in)
}

// reserveTunnelHostname saves the tunnel's hostname before it routes it: a sign-in being switched on for the copy it names either sees
// the row, or is seen here, and then nothing has to be taken back at the provider. undo puts back the row and the route the
// hostname had, for a hostname that gets no record.
func (s *Service) reserveTunnelHostname(ctx context.Context, p TunnelProvider, in RouteTunnelInput) (t *Tunnel, undo func() error, err error) {
	t, err = s.repo.GetTunnel(ctx, in.TunnelID)
	if err != nil {
		return nil, nil, fmt.Errorf("get tunnel %s: %w", in.TunnelID, err)
	}
	routes, err := p.ListTunnelHostnames(ctx, in.TunnelID)
	if err != nil {
		return nil, nil, s.classify(err)
	}
	was := *t
	undoRow := func() error {
		_, err := s.changeTunnel(context.WithoutCancel(ctx), in.TunnelID, func(t *Tunnel) { t.Hostname, t.Service = was.Hostname, was.Service })
		return err
	}
	t, err = s.changeTunnel(ctx, in.TunnelID, func(t *Tunnel) {
		t.Hostname, t.Service = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Hostname), ".")), in.Service
	})
	if err != nil {
		return nil, nil, fmt.Errorf("save tunnel route %s: %w", in.TunnelID, err)
	}
	err = s.checkTunnelRoute(ctx, in)
	if err == nil {
		err = s.classify(p.RouteTunnelHostname(ctx, in.TunnelID, TunnelRoute{Hostname: in.Hostname, Service: in.Service}))
	}
	if err != nil {
		return nil, nil, errors.Join(err, undoRow())
	}
	return t, func() error {
		// The caller's time may be what ran out.
		ctx, cancel := seenThrough(ctx)
		defer cancel()
		return errors.Join(s.classify(putRouteBack(ctx, p, in.TunnelID, t.Hostname, routes)), undoRow())
	}, nil
}

// putRouteBack leaves the hostname routed as it was in before, or not at all.
func putRouteBack(ctx context.Context, p TunnelProvider, tunnelID, hostname string, before []TunnelRoute) error {
	i := slices.IndexFunc(before, func(r TunnelRoute) bool { return r.of(hostname) })
	if i < 0 {
		return p.RemoveTunnelHostname(ctx, tunnelID, hostname)
	}
	return p.RouteTunnelHostname(ctx, tunnelID, before[i])
}

// changeTunnel applies change to the tunnel as it is now and saves it: what was read before asking Cloudflare, or before a
// deploy, may be old by the time there is something to save, its token included.
func (s *Service) changeTunnel(ctx context.Context, tunnelID string, change func(*Tunnel), evts ...eventbus.OutboxEvent) (*Tunnel, error) {
	defer s.changingTunnel.Take(tunnelID)()
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	change(t)
	return t, s.repo.SaveTunnel(ctx, *t, evts...)
}

// checkTunnelRoute refuses a route that is not valid, whose hostname an exposure or a service has, or that names the container of a branch
// copy that asks for a sign-in.
func (s *Service) checkTunnelRoute(ctx context.Context, in RouteTunnelInput) error {
	if err := in.Validate(); err != nil {
		return err
	}
	exposures, err := s.repo.ListExposures(ctx)
	if err != nil {
		return fmt.Errorf("list exposures: %w", err)
	}
	hostname := strings.TrimSuffix(strings.TrimSpace(in.Hostname), ".")
	if slices.ContainsFunc(exposures, func(e *Exposure) bool { return strings.EqualFold(e.Hostname, hostname) }) {
		return fmt.Errorf("%w: %s is exposed already; remove it there first", apperrs.ErrConflict, hostname)
	}
	services, err := s.repo.ListServiceHostnames(ctx)
	if err != nil {
		return fmt.Errorf("list service hostnames: %w", err)
	}
	if slices.ContainsFunc(services, func(o *ServiceHostname) bool { return strings.EqualFold(o.Hostname, hostname) }) {
		return fmt.Errorf("%w: %s is a service's hostname already; remove it there first", apperrs.ErrConflict, hostname)
	}
	if s.copyRoutes.Closed == nil {
		return nil
	}
	closed, err := s.copyRoutes.Closed(ctx, serviceHost(in.Service))
	if err != nil {
		return fmt.Errorf("read whether %s asks for a sign-in: %w", in.Service, err)
	}
	if closed {
		return fmt.Errorf("%w: %s asks for a Nexul sign-in, and a tunnel would send visitors past it; give it a hostname on a proxy gateway", apperrs.ErrInvalid, in.Service)
	}
	return nil
}

func (s *Service) routeTunnelHostname(ctx context.Context, in RouteTunnelInput) (*Tunnel, error) {
	if strings.TrimSpace(in.Service) == "" {
		in.Service = s.origin
	}
	if err := s.checkTunnelRoute(ctx, in); err != nil {
		return nil, err
	}
	if err := s.checkSameAccount(ctx, in.TunnelID, in.ZoneID); err != nil {
		return nil, err
	}
	p, err := s.tunnelProviderFor(ctx, in.TunnelID)
	if err != nil {
		return nil, err
	}
	dnsp, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	name, err := recordNameFor(in.Hostname, in.Zone)
	if err != nil {
		return nil, err
	}
	ctx, cancel := seenThrough(ctx)
	defer cancel()
	t, undo, err := s.reserveTunnelHostname(ctx, p, in)
	if err != nil {
		return nil, err
	}
	// A CNAME to *.cfargotunnel.com only resolves through Cloudflare's proxy; DNS-only leaves the hostname dead.
	input := RecordInput{Type: RecordCNAME, Name: name, Content: in.TunnelID + ".cfargotunnel.com", TTL: 1, Proxied: true}
	rec, err := s.pointRecord(ctx, dnsp, Record{ID: t.RecordID, ZoneID: t.ZoneID}, in.ZoneID, t.Hostname, "tunnel:"+t.ID, input)
	if err != nil {
		return nil, errors.Join(err, undo())
	}
	if err := s.removeLeftBehind(ctx, dnsp, Record{ID: t.RecordID, ZoneID: t.ZoneID}, rec.ID, "tunnel:"+t.ID); err != nil {
		return nil, err
	}
	evt := s.tunnelEvent(TunnelChangedEvent{
		TunnelID: t.ID, Name: t.Name, Action: "routed", Hostname: t.Hostname, Service: t.Service,
	})
	t, err = s.changeTunnel(ctx, in.TunnelID, func(t *Tunnel) {
		t.ZoneID, t.Zone = in.ZoneID, strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Zone), "."))
		t.RecordID, t.UpdatedAt = rec.ID, s.now().UTC()
	}, evt)
	if err != nil {
		return nil, fmt.Errorf("save tunnel route %s: %w", in.TunnelID, err)
	}
	s.recordChanged(ctx, RecordChangedEvent{
		ZoneID: in.ZoneID, Zone: in.Zone, RecordID: rec.ID, Action: "created",
		Type: rec.Type, Name: rec.Name, Service: "tunnel:" + in.TunnelID,
	})
	return t, nil
}

// pointRecord writes the record of a tunnel's or a service's own hostname. held, the one it has, is updated in place rather
// than colliding on the name; one deleted at the provider since is made again, and one a stopped attempt made is reused. One
// still needed under its old name, as the instance's own address is until it is changed, is left and a new one made.
func (s *Service) pointRecord(ctx context.Context, dnsp DNSProvider, held Record, zoneID, hostname, service string, in RecordInput) (*Record, error) {
	if held.ID == "" || held.ZoneID != zoneID {
		return s.createOrReuseRecord(ctx, dnsp, zoneID, hostname, in)
	}
	records, err := dnsp.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, s.classify(err)
	}
	i := slices.IndexFunc(records, func(r Record) bool { return r.ID == held.ID })
	if i >= 0 && !strings.EqualFold(records[i].Name, hostname) {
		err = s.recordFree(ctx, held.ID, service, records[i].Name)
	}
	if err != nil && !errors.Is(err, apperrs.ErrConflict) {
		return nil, err
	}
	// Its hostname may have the very record it needs, kept when it moved away: renaming the held one onto it is refused.
	back := slices.ContainsFunc(records, func(r Record) bool {
		return r.ID != held.ID && strings.EqualFold(r.Name, hostname) && r.Type == in.Type && strings.EqualFold(r.Content, in.Content)
	})
	if i < 0 || err != nil || back {
		return s.createOrReuseRecord(ctx, dnsp, zoneID, hostname, in)
	}
	rec, err := dnsp.UpdateRecord(ctx, zoneID, held.ID, in)
	if err = s.classify(err); errors.Is(err, apperrs.ErrNotFound) {
		return s.createOrReuseRecord(ctx, dnsp, zoneID, hostname, in)
	}
	return rec, err
}

// removeLeftBehind deletes held once its hostname has another record, now's, before that one is saved: a try that fails here is
// finished by the next. One still needed, or that the caller or Nexul may not remove, stays, or the hostname could never move.
func (s *Service) removeLeftBehind(ctx context.Context, dnsp DNSProvider, held Record, now, service string) error {
	if held.ID == "" || held.ID == now {
		return nil
	}
	err := s.require(ctx, permissions.DNSDelete)
	if err == nil {
		err = s.deleteUnneeded(ctx, dnsp, held, service)
	}
	if permissions.Refused(err) || errors.Is(err, apperrs.ErrConflict) {
		slog.WarnContext(ctx, "a hostname that moved left its old record behind", "zone_id", held.ZoneID, "record_id", held.ID, "error", err)
		return nil
	}
	return err
}

// deleteUnneeded deletes a record unless recordFree refuses it, by the name the provider has for it: a tunnel's row says
// only where it is going.
func (s *Service) deleteUnneeded(ctx context.Context, dnsp DNSProvider, held Record, service string) error {
	records, err := dnsp.ListRecords(ctx, held.ZoneID)
	if err != nil {
		return s.classify(err)
	}
	i := slices.IndexFunc(records, func(r Record) bool { return r.ID == held.ID })
	if i < 0 {
		return nil
	}
	if err := s.recordFree(ctx, held.ID, service, records[i].Name); err != nil {
		return err
	}
	if err := dnsp.DeleteRecord(ctx, held.ZoneID, held.ID); err != nil {
		return s.classify(err)
	}
	s.recordChanged(ctx, RecordChangedEvent{ZoneID: held.ZoneID, RecordID: held.ID, Action: "deleted", Service: service})
	return nil
}

// RotateTunnelCredentials issues a fresh encrypted token; cloudflared stays up until the agent redeploys.
func (s *Service) RotateTunnelCredentials(ctx context.Context, tunnelID string) (*Tunnel, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tunnelID) == "" {
		return nil, fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	// The provider ends the old token as it answers with the new one, so of two at once the later token has to be the one kept.
	defer s.publishing.Take("credentials of tunnel " + tunnelID)()
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, fmt.Errorf("get tunnel %s: %w", tunnelID, err)
	}
	p, err := s.tunnelProviderFor(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := seenThrough(ctx)
	defer cancel()
	token, notDropped := p.RotateTunnelCredentials(ctx, tunnelID)
	if token == "" {
		return nil, s.classify(notDropped)
	}
	enc, err := s.encryptTunnelToken(token)
	if err != nil {
		return nil, err
	}
	evt := s.tunnelEvent(TunnelChangedEvent{TunnelID: t.ID, Name: t.Name, Action: "rotated"})
	t, err = s.changeTunnel(ctx, tunnelID, func(t *Tunnel) { t.Token, t.UpdatedAt = enc, s.now().UTC() }, evt)
	if err != nil {
		return nil, fmt.Errorf("save rotated tunnel %s: %w", tunnelID, err)
	}
	if notDropped != nil {
		return nil, s.classify(notDropped)
	}
	return t, nil
}

// DeleteTunnel refuses naming what uses the tunnel, else removes it at the provider, its CNAME, and the local row.
func (s *Service) DeleteTunnel(ctx context.Context, tunnelID string) error {
	if err := s.require(ctx, permissions.DNSDelete); err != nil {
		return err
	}
	if strings.TrimSpace(tunnelID) == "" {
		return fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return fmt.Errorf("get tunnel %s: %w", tunnelID, err)
	}
	users, err := s.tunnelUsers(ctx, t)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return &apperrs.InUseError{Thing: fmt.Sprintf("tunnel %q", t.Name), Users: users, Fix: "edit or remove them first"}
	}
	p, err := s.tunnelProviderFor(ctx, tunnelID)
	if err != nil {
		return err
	}
	if err := p.DeleteTunnel(ctx, tunnelID); err != nil {
		return s.classify(err)
	}
	if err := s.deleteTunnelRecord(ctx, t); err != nil {
		return err
	}
	evt := s.tunnelEvent(TunnelChangedEvent{TunnelID: t.ID, Name: t.Name, Action: "deleted"})
	if err := s.repo.DeleteTunnel(ctx, tunnelID, evt); err != nil {
		return fmt.Errorf("delete tunnel %s: %w", tunnelID, err)
	}
	return nil
}

// tunnelUsers names what depends on the tunnel: the instance address, exposed hostnames, gateways, the cloudflared stack.
func (s *Service) tunnelUsers(ctx context.Context, t *Tunnel) ([]string, error) {
	users := []string{}
	host, err := s.instanceHost(ctx)
	if err != nil {
		return nil, err
	}
	serves := host != "" && strings.EqualFold(t.Hostname, host)
	if host != "" && !serves {
		if serves, err = s.bringsTo(ctx, t.ID, host); err != nil {
			return nil, err
		}
	}
	if serves {
		users = append(users, "this instance's address "+host)
	}
	hostnames, gateways, err := s.exposedOnTunnel(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	users = append(users, hostnames...)
	users = append(users, gateways...)
	stack, err := s.tunnelAgentStack(ctx, t)
	if err != nil {
		return nil, err
	}
	if stack != "" {
		users = append(users, stack)
	}
	return users, nil
}

// instanceHost is the host of the stored instance URL, empty while none is set.
func (s *Service) instanceHost(ctx context.Context) (string, error) {
	u, err := s.instanceURL(ctx)
	if errors.Is(err, apperrs.ErrInvalid) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	host, err := hostFromURL(u)
	if err != nil {
		return "", nil
	}
	return strings.ToLower(host), nil
}

// exposedOnTunnel lists the hostnames exposed on the tunnel's gateways and then the gateways themselves.
func (s *Service) exposedOnTunnel(ctx context.Context, tunnelID string) (hostnames, gateways []string, err error) {
	all, err := s.repo.ListGateways(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list gateways: %w", err)
	}
	exposures, err := s.repo.ListExposures(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list exposures: %w", err)
	}
	onTunnel := map[string]bool{}
	for _, g := range all {
		if g.TunnelID != tunnelID {
			continue
		}
		onTunnel[g.ID] = true
		gateways = append(gateways, "gateway on network "+g.DockerNetwork)
	}
	for _, e := range exposures {
		if onTunnel[e.GatewayID] {
			hostnames = append(hostnames, e.Hostname)
		}
	}
	return hostnames, gateways, nil
}

// bringsTo reports whether host's DNS record is the tunnel's, as the instance's address keeps its own after the tunnel's row
// has moved on to another hostname.
func (s *Service) bringsTo(ctx context.Context, tunnelID, host string) (bool, error) {
	p, err := s.providerFor(ctx)
	if err != nil {
		return false, err
	}
	zones, err := p.ListZones(ctx)
	if err != nil {
		return false, s.classify(err)
	}
	for _, z := range zones {
		if !strings.EqualFold(host, z.Name) && !strings.HasSuffix(strings.ToLower(host), "."+strings.ToLower(z.Name)) {
			continue
		}
		records, err := p.ListRecords(ctx, z.ID)
		if err != nil {
			return false, s.classify(err)
		}
		if slices.ContainsFunc(records, func(r Record) bool {
			return r.Type == RecordCNAME && r.Content == tunnelID+".cfargotunnel.com" && strings.EqualFold(r.Name, host)
		}) {
			return true, nil
		}
	}
	return false, nil
}

// tunnelAgentStack names the cloudflared stack while it still exists, empty once it is gone or cannot be looked up.
func (s *Service) tunnelAgentStack(ctx context.Context, t *Tunnel) (string, error) {
	if t.AgentServiceID == "" || s.containers == nil {
		return "", nil
	}
	agent, err := s.containers.ContainerByStackID(ctx, t.AgentServiceID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err == nil {
		return "cloudflared stack " + agent.Name, nil
	}
	if errors.Is(err, apperrs.ErrInvalid) {
		return "cloudflared stack " + t.AgentServiceID, nil
	}
	return "", fmt.Errorf("resolve tunnel agent %s: %w", t.AgentServiceID, err)
}

// deleteTunnelRecord removes the CNAME the tunnel's own hostname route created; already-absent counts as removed.
func (s *Service) deleteTunnelRecord(ctx context.Context, t *Tunnel) error {
	if t.RecordID == "" {
		return nil
	}
	dnsp, err := s.providerFor(ctx)
	if err != nil {
		return err
	}
	if err := dnsp.DeleteRecord(ctx, t.ZoneID, t.RecordID); err != nil {
		return s.classify(err)
	}
	s.recordChanged(ctx, RecordChangedEvent{
		ZoneID: t.ZoneID, Zone: t.Zone, RecordID: t.RecordID, Action: "deleted",
		Type: RecordCNAME, Name: t.Hostname, Service: "tunnel:" + t.ID,
	})
	return nil
}

// cloudflaredImage is the pinned tunnel-agent image; the token in env selects the tunnel.
const cloudflaredImage = "cloudflare/cloudflared:latest"

// cloudflaredHealthURL is cloudflared's readiness endpoint on the metrics port the command below opens.
const cloudflaredHealthURL = "http://localhost:20241/ready"

func cloudflaredCommand() []string {
	return []string{"tunnel", "--no-autoupdate", "--metrics", "0.0.0.0:20241", "run"}
}

// TunnelStatus asks the provider for the tunnel's live connector state ("healthy" once cloudflared is connected).
func (s *Service) TunnelStatus(ctx context.Context, tunnelID string) (*Tunnel, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tunnelID) == "" {
		return nil, fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	p, err := s.tunnelProviderFor(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	live, err := p.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, s.classify(err)
	}
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, fmt.Errorf("get tunnel %s: %w", tunnelID, err)
	}
	s.storeTunnelStatus(ctx, t, live.Status)
	t.Token = ""
	return t, nil
}

// ProvisionTunnelAgent provisions the cloudflared service, feeding it the token, and records the service id.
func (s *Service) ProvisionTunnelAgent(ctx context.Context, tunnelID string, spec AgentSpec) (*AgentProvisioned, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tunnelID) == "" {
		return nil, fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	if s.provisioner == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: entry-path provisioning is not wired", apperrs.ErrInvalid))
	}
	t, err := s.repo.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, fmt.Errorf("get tunnel %s: %w", tunnelID, err)
	}
	token, err := s.agentToken(ctx, t)
	if err != nil {
		return nil, err
	}
	spec.Name = strings.TrimSpace(spec.Name)
	if spec.Name == "" {
		spec.Name = agentName(t)
	}
	// First-run setup has no workspace to pick from, so the tunnel lands where the instance's own proxy would.
	if spec.Target, err = s.placedOn(ctx, spec.Target); err != nil {
		return nil, err
	}
	// Without an image nothing is ever deployed, and without `tunnel run` the image prints help and exits.
	if spec.Image == "" {
		spec.Image = cloudflaredImage
	}
	if len(spec.Command) == 0 {
		spec.Command = cloudflaredCommand()
	}
	if spec.Strategy == "" {
		spec.Strategy = "run"
	}
	// Every service definition needs a health URL; cloudflared's /ready answers once the tunnel is connected.
	if spec.HealthURL == "" {
		spec.HealthURL = cloudflaredHealthURL
	}
	if spec.Env == nil {
		spec.Env = map[string]string{}
	}
	spec.Env["TUNNEL_TOKEN"] = token
	provisioned, err := s.provisioner.Provision(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("provision tunnel agent %s: %w", tunnelID, err)
	}
	_, err = s.changeTunnel(ctx, tunnelID, func(t *Tunnel) { t.AgentServiceID, t.UpdatedAt = provisioned.ServiceID, s.now().UTC() })
	if err != nil {
		return nil, fmt.Errorf("save tunnel agent %s: %w", tunnelID, err)
	}
	return provisioned, nil
}

// ProvisionReverseProxy deploys the machine's proxy gateway for the DNS page, routing the stored instance URL's host
// to this server when one is set; spec supplies only the machine and network.
func (s *Service) ProvisionReverseProxy(ctx context.Context, spec AgentSpec) (*AgentProvisioned, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	domain := ""
	if u, err := s.instanceURL(ctx); err == nil && u != "" {
		if host, err := hostFromURL(u); err == nil {
			domain = host
		}
	}
	g, err := s.deployProxyGateway(ctx, InstanceProxyInput{
		Domain: domain, Target: spec.Target, DockerNetwork: spec.DockerNetwork,
	})
	if err != nil {
		return nil, err
	}
	return &AgentProvisioned{ServiceID: g.ServiceID}, nil
}

// encryptTunnelToken seals a tunnel token at rest.
func (s *Service) encryptTunnelToken(token string) (string, error) {
	if len(s.key) == 0 {
		return "", fmt.Errorf("%w: dns credentials encryption key is not configured", apperrs.ErrInvalid)
	}
	enc, err := crypto.Encrypt(s.key, []byte(token))
	if err != nil {
		return "", fmt.Errorf("encrypt tunnel token: %w", err)
	}
	return enc, nil
}

// decryptTunnelToken opens a stored tunnel token.
func (s *Service) decryptTunnelToken(token string) (string, error) {
	if len(s.key) == 0 {
		return "", apperrs.Fatal(fmt.Errorf("%w: dns credentials encryption key is not configured", apperrs.ErrFatal))
	}
	raw, err := crypto.Decrypt(s.key, token)
	if err != nil {
		return "", apperrs.Fatal(fmt.Errorf("open the tunnel's stored token: %w", err))
	}
	return string(raw), nil
}

// agentToken is t's token, read at the provider again and stored when it was sealed under another auth secret, as after a
// restore without the old one. A cloudflared already running holds the same token and goes on.
func (s *Service) agentToken(ctx context.Context, t *Tunnel) (string, error) {
	token, err := s.decryptTunnelToken(t.Token)
	if !errors.Is(err, crypto.ErrDecrypt) {
		return token, err
	}
	p, err := s.tunnelProviderFor(ctx, t.ID)
	if err != nil {
		return "", err
	}
	token, err = p.TunnelToken(ctx, t.ID)
	if err != nil {
		return "", s.classify(err)
	}
	enc, err := s.encryptTunnelToken(token)
	if err != nil {
		return "", err
	}
	if _, err := s.changeTunnel(ctx, t.ID, func(t *Tunnel) { t.Token = enc }); err != nil {
		return "", fmt.Errorf("save the token of tunnel %s: %w", t.ID, err)
	}
	return token, nil
}

func (s *Service) tunnelEvent(ev TunnelChangedEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTunnelChanged, Payload: ev}
}
