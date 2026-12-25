package dns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/freshdns"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// SettingsReader is the consumer-side view of the instance settings dns needs for the wizard hook (ADR 0017).
type SettingsReader interface {
	GetInstanceURL(ctx context.Context) (string, error)
}

// TokenProvider is the seam for the live Cloudflare token; dns must never import connectors (ADR 0017).
type TokenProvider interface {
	Token(ctx context.Context) (string, error)
}

// Config wires the dns use-cases.
type Config struct {
	// Repo persists tunnels and hostname associations.
	Repo Repo
	// Provider is a fixed provider for tests; when set, NewProvider is ignored.
	Provider DNSProvider
	// NewProvider builds a provider for a freshly-resolved access token; required unless Provider is set.
	NewProvider func(ctx context.Context, token string) (DNSProvider, error)
	// TunnelProvider is a fixed tunnel provider for tests; when set, NewTunnelProvider is ignored.
	TunnelProvider TunnelProvider
	// NewTunnelProvider builds a tunnel-capable provider for a freshly-resolved access token, pinned to a
	// Cloudflare account; an empty account leaves the choice to the provider.
	NewTunnelProvider func(ctx context.Context, token, accountID string) (TunnelProvider, error)
	// AccessProvider is a fixed Access provider for tests; when set, NewAccessProvider is ignored.
	AccessProvider AccessProvider
	// NewAccessProvider builds a Cloudflare Access provider for a freshly-resolved access token.
	NewAccessProvider func(ctx context.Context, token, accountID string) (AccessProvider, error)
	// Provisioner creates service definitions for entry-path agents; nil makes provisioning use-cases fail fatally.
	Provisioner ServiceProvisioner
	// Containers resolves the container an exposure targets, or a gateway's own backing container.
	Containers ContainerLookup
	// RunnerJoin asks a connected runner to join a gateway container onto networks immediately; nil skips
	// the immediate join and leaves it for the stack's next deploy.
	RunnerJoin RunnerJoiner
	// Tokens resolves the live Cloudflare token from connectors; required unless Provider/TunnelProvider are fixed.
	Tokens TokenProvider
	// EncryptionKey seals stored tunnel tokens at rest.
	EncryptionKey []byte
	// Settings feeds the wizard hook's instance record creation.
	Settings SettingsReader
	// HTTPClient probes a routed hostname from this server; nil uses a short-timeout client resolving through freshdns.
	HTTPClient *http.Client
	// InstanceOrigin is where a container on this machine reaches the Nexul server, the default tunnel origin.
	InstanceOrigin string
	// Placement defaults the instance proxy's machine; nil makes it a required input.
	Placement InstancePlacement
	// Resolver answers where a domain points right now; nil uses freshdns.
	Resolver HostResolver
	// Now overridable for tests.
	Now func() time.Time
}

// Service's Cloudflare token is resolved live via TokenProvider, never stored.
type Service struct {
	repo        Repo
	provider    DNSProvider
	newProvider func(ctx context.Context, token string) (DNSProvider, error)
	tunnel      TunnelProvider
	newTunnel   func(ctx context.Context, token, accountID string) (TunnelProvider, error)
	access      AccessProvider
	newAccess   func(ctx context.Context, token, accountID string) (AccessProvider, error)
	// accessMu keeps concurrent callers from minting two instance service tokens.
	accessMu sync.Mutex
	// publishing has one hostname's exposures, one name's tunnels and one tunnel's credentials made one after the other, and a
	// machine's gateway set up once.
	publishing  turns.Turns
	provisioner ServiceProvisioner
	containers  ContainerLookup
	runnerJoin  RunnerJoiner
	tokens      TokenProvider
	key         []byte
	settings    SettingsReader
	copyRoutes  CopyRoutes
	// gatewayTurns has a gateway, by id, sent its routes or its networks recorded one after the other.
	gatewayTurns turns.Turns
	// strays is the exposures, by id, that ask for a sign-in because their container is not known.
	strays    sync.Map
	origin    string
	placement InstancePlacement
	resolver  HostResolver
	httpc     *http.Client
	gate      Gate
	now       func() time.Time
	// atProvider lets one exposure create, re-route or removal reach the provider at a time: a hostname's route and
	// record have no owner until its row is saved, so a revert and a create interleaving there undo each other.
	// ponytail: one slot for every hostname; a slot per hostname if exposure work ever queues.
	atProvider chan struct{}
	// changingTunnel has a tunnel's row changed one change after the other.
	changingTunnel turns.Turns
}

// trialsLive is whether a revert may run now or soon: with the switch off and no trial open there is none for exposure
// work to race, so it neither takes the provider slot nor reads the trials.
func (s *Service) trialsLive(ctx context.Context) (bool, error) {
	live, err := s.repo.TrialsLive(ctx)
	if err != nil {
		return false, fmt.Errorf("read trials live: %w", err)
	}
	return live, nil
}

// holdProvider waits for the provider slot while trials are live and returns the func that gives it back.
func (s *Service) holdProvider(ctx context.Context, live bool) (func(), error) {
	if !live {
		return func() {}, nil
	}
	select {
	case s.atProvider <- struct{}{}:
		return func() { <-s.atProvider }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// NewService wires the dns use-cases.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	// A hostname these checks look at was usually created seconds ago; freshdns keeps a cached "no such name" out.
	fresh := freshdns.New()
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = fresh.Client(10 * time.Second)
	}
	if cfg.Resolver == nil {
		cfg.Resolver = fresh
	}
	return &Service{
		repo:        cfg.Repo,
		provider:    cfg.Provider,
		newProvider: cfg.NewProvider,
		tunnel:      cfg.TunnelProvider,
		newTunnel:   cfg.NewTunnelProvider,
		access:      cfg.AccessProvider,
		newAccess:   cfg.NewAccessProvider,
		provisioner: cfg.Provisioner,
		containers:  cfg.Containers,
		runnerJoin:  cfg.RunnerJoin,
		tokens:      cfg.Tokens,
		key:         cfg.EncryptionKey,
		settings:    cfg.Settings,
		origin:      cfg.InstanceOrigin,
		placement:   cfg.Placement,
		resolver:    cfg.Resolver,
		httpc:       cfg.HTTPClient,
		now:         cfg.Now,
		atProvider:  make(chan struct{}, 1),
	}
}

// SetRunnerJoin wires the runner seam for an immediate network join on a running stack's exposure; unset,
// CreateExposure only records the join in gateways.networks and leaves the runner side to the next deploy.
func (s *Service) SetRunnerJoin(j RunnerJoiner) { s.runnerJoin = j }

// Gate is the permission check DNS passes through; zones, gateways, and exposures belong to the instance, so a
// caller needs the action in any workspace they belong to (ADR 0087).
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
	// RequireMachineNamed checks a machine action on the machine a gateway is placed on, by name; a machine the caller
	// can't see answers as a name no machine bears does, invalid input (ADR 0151).
	RequireMachineNamed(ctx context.Context, name string, action permissions.Action) error
}

// SetGate wires the permission check; unset, only the server's own calls pass. The seams other domains call
// (computer tunnels, gateway lookups, a stack's exposures on teardown) stay unchecked: their caller checks its own.
func (s *Service) SetGate(g Gate) { s.gate = g }

func (s *Service) require(ctx context.Context, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireAnywhere(ctx, action)
}

// requireDeployTo takes Deploy to on the machine a gateway or its backing service is placed on, beside dns:write.
func (s *Service) requireDeployTo(ctx context.Context, machine string) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireMachineNamed(ctx, machine, permissions.MachinesDeploy)
}

// VerifyCredentials checks the current credentials against the provider,
// surfacing bad tokens as fatal.
func (s *Service) VerifyCredentials(ctx context.Context) error {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return err
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return err
	}
	if err := p.Verify(ctx); err != nil {
		return s.classify(err)
	}
	return nil
}

// ListZones returns the zones the connected credentials can edit.
func (s *Service) ListZones(ctx context.Context) ([]Zone, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	zones, err := p.ListZones(ctx)
	if err != nil {
		return nil, s.classify(err)
	}
	return zones, nil
}

// ListRecords returns the records in a zone.
func (s *Service) ListRecords(ctx context.Context, zoneID string) ([]Record, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(zoneID) == "" {
		return nil, fmt.Errorf("%w: zone id is required", apperrs.ErrInvalid)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := p.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, s.classify(err)
	}
	return records, nil
}

// CreateRecord creates a record at the provider and publishes dns.record_changed.
func (s *Service) CreateRecord(ctx context.Context, zoneID string, in RecordInput) (*Record, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(zoneID) == "" {
		return nil, fmt.Errorf("%w: zone id is required", apperrs.ErrInvalid)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := p.CreateRecord(ctx, zoneID, in)
	if err != nil {
		return nil, s.classify(err)
	}
	s.recordChanged(ctx, RecordChangedEvent{
		ZoneID: zoneID, RecordID: rec.ID, Action: "created", Type: rec.Type, Name: rec.Name,
	})
	return rec, nil
}

// UpdateRecord replaces a record's content at the provider.
func (s *Service) UpdateRecord(ctx context.Context, zoneID, recordID string, in RecordInput) (*Record, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(zoneID) == "" || strings.TrimSpace(recordID) == "" {
		return nil, fmt.Errorf("%w: zone id and record id are required", apperrs.ErrInvalid)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := p.UpdateRecord(ctx, zoneID, recordID, in)
	if err != nil {
		return nil, s.classify(err)
	}
	s.recordChanged(ctx, RecordChangedEvent{
		ZoneID: zoneID, RecordID: recordID, Action: "updated", Type: rec.Type, Name: rec.Name,
	})
	return rec, nil
}

// DeleteRecord removes a record at the provider (idempotent).
func (s *Service) DeleteRecord(ctx context.Context, zoneID, recordID string) error {
	if err := s.require(ctx, permissions.DNSDelete); err != nil {
		return err
	}
	if strings.TrimSpace(zoneID) == "" || strings.TrimSpace(recordID) == "" {
		return fmt.Errorf("%w: zone id and record id are required", apperrs.ErrInvalid)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return err
	}
	if err := p.DeleteRecord(ctx, zoneID, recordID); err != nil {
		return s.classify(err)
	}
	s.recordChanged(ctx, RecordChangedEvent{ZoneID: zoneID, RecordID: recordID, Action: "deleted"})
	return nil
}

// GetRecord returns one of a zone's records; an id the zone does not hold is ErrNotFound.
func (s *Service) GetRecord(ctx context.Context, zoneID, recordID string) (*Record, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	records, err := s.ListRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	for i := range records {
		if records[i].ID == recordID {
			return &records[i], nil
		}
	}
	return nil, fmt.Errorf("%w: record %s not found in zone", apperrs.ErrNotFound, recordID)
}

// CheckRecordPropagation verifies one of a zone's records has propagated to public DNS.
func (s *Service) CheckRecordPropagation(ctx context.Context, zoneID, recordID string) error {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return err
	}
	rec, err := s.GetRecord(ctx, zoneID, recordID)
	if err != nil {
		return err
	}
	return s.CheckPropagation(ctx, zoneID, *rec)
}

// CheckPropagation verifies a record has propagated to public DNS.
func (s *Service) CheckPropagation(ctx context.Context, zoneID string, rec Record) error {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return err
	}
	if strings.TrimSpace(zoneID) == "" || rec.ID == "" {
		return fmt.Errorf("%w: zone id and record are required", apperrs.ErrInvalid)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return err
	}
	if err := p.CheckPropagation(ctx, zoneID, rec); err != nil {
		return s.classify(err)
	}
	return nil
}

// CreateInstanceRecord creates the record from the saved URL; host/zone mismatch surfaces, never guessed.
func (s *Service) CreateInstanceRecord(ctx context.Context, zoneID, zone string, recType RecordType, target string) (*Record, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if strings.TrimSpace(zoneID) == "" || strings.TrimSpace(zone) == "" {
		return nil, fmt.Errorf("%w: zone is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(target) == "" {
		return nil, fmt.Errorf("%w: target is required (server address or tunnel hostname)", apperrs.ErrInvalid)
	}
	instanceURL, err := s.instanceURL(ctx)
	if err != nil {
		return nil, err
	}
	host, err := hostFromURL(instanceURL)
	if err != nil {
		return nil, err
	}
	name, err := recordNameFor(host, zone)
	if err != nil {
		return nil, err
	}
	return s.CreateRecord(ctx, zoneID, RecordInput{Type: recType, Name: name, Content: target, TTL: 1})
}

// SetServiceHostname associates a hostname with a service, whose record it writes at the provider first: a try whose answer
// was lost, or a new target, takes the record that is there.
func (s *Service) SetServiceHostname(ctx context.Context, in ServiceHostnameInput) (*ServiceHostname, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	in.Service = strings.TrimSpace(in.Service)
	name, err := recordNameFor(in.Hostname, in.Zone)
	if err != nil {
		return nil, err
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return nil, err
	}
	held, err := s.repo.GetServiceHostname(ctx, in.Service)
	if errors.Is(err, apperrs.ErrNotFound) {
		held, err = &ServiceHostname{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get service hostname %s: %w", in.Service, err)
	}
	hostname := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Hostname), "."))
	rec, err := s.pointRecord(ctx, p, held.held(), in.ZoneID, hostname, in.Service, RecordInput{Type: in.Type, Name: name, Content: in.Target, TTL: 1})
	if err != nil {
		return nil, err
	}
	if rec.found && rec.ID != held.RecordID {
		if err := s.recordFree(ctx, rec.ID, in.Service, hostname); err != nil {
			return nil, errors.Join(err, s.putBack(ctx, p, in.ZoneID, rec))
		}
	}
	left, err := s.removeLeftBehind(ctx, p, held.held(), rec, in.Service)
	if err != nil {
		return nil, errors.Join(err, s.putBack(ctx, p, in.ZoneID, rec))
	}
	sh := &ServiceHostname{
		Service:   in.Service,
		Hostname:  hostname,
		ZoneID:    in.ZoneID,
		Zone:      strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Zone), ".")),
		RecordID:  rec.ID,
		Type:      rec.Type,
		Content:   rec.Content,
		CreatedAt: s.now().UTC(),

		RecordAdopted: rec.reused, RecordBefore: rec.before, LeftRecord: left.adopted, LeftRecords: left.after(held.LeftRecords, rec.ID),
	}
	action := "created"
	if rec.ID == held.RecordID {
		action = "updated"
	}
	evt := s.recordEvent(RecordChangedEvent{
		ZoneID: in.ZoneID, Zone: in.Zone, RecordID: rec.ID, Action: action,
		Type: rec.Type, Name: rec.Name, Service: in.Service,
	})
	if err := s.repo.UpsertServiceHostname(ctx, *sh, evt); err != nil {
		return nil, errors.Join(fmt.Errorf("save service hostname: %w", err), s.putBack(ctx, p, in.ZoneID, rec))
	}
	return sh, nil
}

// recordFree refuses the instance's own address and a record something other than service holds: removing either would take
// the other's away. A tunnel's own hostname is held by "tunnel:" and its id, an exposure's by "exposure:" and its id.
func (s *Service) recordFree(ctx context.Context, recordID, service, hostname string) error {
	own, err := s.instanceHost(ctx)
	if err != nil {
		return err
	}
	if strings.EqualFold(hostname, own) {
		return fmt.Errorf("%w: %s is in use already; remove it there first", apperrs.ErrConflict, hostname)
	}
	return s.requireSoleHolder(ctx, recordID, service, hostname)
}

// heldElsewhere reports whether something other than service has the record.
func (s *Service) heldElsewhere(ctx context.Context, recordID, service string) (bool, error) {
	services, err := s.repo.ListServiceHostnames(ctx)
	if err != nil {
		return false, fmt.Errorf("list service hostnames: %w", err)
	}
	exposures, err := s.repo.ListExposures(ctx)
	if err != nil {
		return false, fmt.Errorf("list exposures: %w", err)
	}
	tunnels, err := s.repo.ListTunnels(ctx)
	if err != nil {
		return false, fmt.Errorf("list tunnels: %w", err)
	}
	return slices.ContainsFunc(services, func(o *ServiceHostname) bool { return o.RecordID == recordID && o.Service != service }) ||
		slices.ContainsFunc(exposures, func(e *Exposure) bool { return e.RecordID == recordID && "exposure:"+e.ID != service }) ||
		slices.ContainsFunc(tunnels, func(t *Tunnel) bool { return t.RecordID == recordID && "tunnel:"+t.ID != service }), nil
}

// requireSoleHolder refuses to write a record something other than service holds too.
func (s *Service) requireSoleHolder(ctx context.Context, recordID, service, hostname string) error {
	held, err := s.heldElsewhere(ctx, recordID, service)
	if err != nil || !held {
		return err
	}
	return fmt.Errorf("%w: %s is in use already; remove it there first", apperrs.ErrConflict, hostname)
}

// GetServiceHostname returns one service's hostname association.
func (s *Service) GetServiceHostname(ctx context.Context, service string) (*ServiceHostname, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	if strings.TrimSpace(service) == "" {
		return nil, fmt.Errorf("%w: service is required", apperrs.ErrInvalid)
	}
	sh, err := s.repo.GetServiceHostname(ctx, service)
	if err != nil {
		return nil, fmt.Errorf("get service hostname %s: %w", service, err)
	}
	return sh, nil
}

// ListServiceHostnames returns every hostname association, oldest first.
func (s *Service) ListServiceHostnames(ctx context.Context) ([]*ServiceHostname, error) {
	if err := s.require(ctx, permissions.DNSRead); err != nil {
		return nil, err
	}
	shs, err := s.repo.ListServiceHostnames(ctx)
	if err != nil {
		return nil, fmt.Errorf("list service hostnames: %w", err)
	}
	return shs, nil
}

// RemoveServiceHostname deletes the provider record, unless it was adopted, and the local association.
// left says what it found changed by somebody and did not remove.
func (s *Service) RemoveServiceHostname(ctx context.Context, service string) (left string, err error) {
	if err := s.require(ctx, permissions.DNSDelete); err != nil {
		return "", err
	}
	if strings.TrimSpace(service) == "" {
		return "", fmt.Errorf("%w: service is required", apperrs.ErrInvalid)
	}
	sh, err := s.repo.GetServiceHostname(ctx, service)
	if err != nil {
		return "", fmt.Errorf("get service hostname %s: %w", service, err)
	}
	p, err := s.providerFor(ctx)
	if err != nil {
		return "", err
	}
	action := "deleted"
	if sh.RecordAdopted {
		action = "updated"
		_, err = s.leaveAdopted(ctx, p, sh.held(), service)
	}
	if !sh.RecordAdopted {
		left, err = s.deleteOwn(ctx, p, sh.held())
	}
	if err != nil {
		return "", err
	}
	if left != "" {
		action = "updated"
	}
	evt := s.recordEvent(RecordChangedEvent{
		ZoneID: sh.ZoneID, Zone: sh.Zone, RecordID: sh.RecordID, Action: action, Service: service,
	})
	if err := s.repo.DeleteServiceHostname(ctx, service, evt); err != nil {
		return "", fmt.Errorf("delete service hostname %s: %w", service, err)
	}
	return left, nil
}

// providerFor treats a bad credential as a fatal config error, not retryable.
func (s *Service) providerFor(ctx context.Context) (DNSProvider, error) {
	if s.provider != nil {
		return s.provider, nil
	}
	token, err := s.resolveToken(ctx)
	if err != nil {
		return nil, err
	}
	if s.newProvider == nil {
		return nil, fmt.Errorf("%w: dns provider constructor is not wired", apperrs.ErrInvalid)
	}
	p, err := s.newProvider(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("build dns provider: %w", err)
	}
	return p, nil
}

// resolveToken returns the live Cloudflare token; a bad token is fatal, since a 401 would sign the user out.
func (s *Service) resolveToken(ctx context.Context) (string, error) {
	if s.tokens == nil {
		return "", apperrs.Fatal(fmt.Errorf("%w: dns provider token source is not wired", apperrs.ErrInvalid))
	}
	token, err := s.tokens.Token(ctx)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			// Not an auth failure: the workspace simply hasn't connected Cloudflare yet.
			return "", apperrs.Fatal(fmt.Errorf(
				"%w: %w — connect it in Settings → Connectors", apperrs.ErrRetryable, ErrCloudflareNotConnected))
		}
		return "", apperrs.Fatal(fmt.Errorf("%w: resolve cloudflare access token: %v", apperrs.ErrRetryable, err))
	}
	return token, nil
}

// cloudflareConnected reports whether a Cloudflare token is resolvable, the signal CreateExposure uses to
// default an auto-provisioned gateway to tunnel (connected) or proxy (not connected).
func (s *Service) cloudflareConnected(ctx context.Context) (bool, error) {
	if s.tokens == nil {
		return false, nil
	}
	_, err := s.resolveToken(ctx)
	if errors.Is(err, ErrCloudflareNotConnected) {
		return false, nil
	}
	return err == nil, err
}

// classify maps a bad token or missing zone to fatal (never retried);
// provider API failures stay retryable.
func (s *Service) classify(err error) error {
	switch {
	case errors.Is(err, apperrs.ErrUnauthorized), errors.Is(err, apperrs.ErrForbidden), errors.Is(err, apperrs.ErrNotFound):
		return apperrs.Fatal(err)
	case errors.Is(err, apperrs.ErrRetryable):
		return err
	default:
		return err
	}
}

// recordChanged publishes a provider record change that has no local row via
// the outbox, best-effort.
func (s *Service) recordChanged(ctx context.Context, ev RecordChangedEvent) {
	if s.repo == nil {
		return
	}
	if err := s.repo.RecordChanged(ctx, s.recordEvent(ev)); err != nil {
		slog.WarnContext(ctx, "record a dns record change", "zone_id", ev.ZoneID, "record_id", ev.RecordID, "error", err)
	}
}

func (s *Service) recordEvent(ev RecordChangedEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRecordChanged, Payload: ev}
}

func (s *Service) instanceURL(ctx context.Context) (string, error) {
	if s.settings == nil {
		return "", fmt.Errorf("%w: instance settings reader is not wired", apperrs.ErrInvalid)
	}
	u, err := s.settings.GetInstanceURL(ctx)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return "", fmt.Errorf("%w: set the instance URL (owner wizard) before creating the instance record", apperrs.ErrInvalid)
		}
		return "", fmt.Errorf("get instance url: %w", err)
	}
	return u, nil
}

// hostFromURL extracts the host from an instance URL.
func hostFromURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("%w: instance URL %q is not a valid http(s) URL", apperrs.ErrInvalid, raw)
	}
	return u.Hostname(), nil
}
