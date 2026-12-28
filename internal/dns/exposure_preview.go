package dns

import (
	"context"
	"errors"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ExposurePreview is what CreateExposure would do for one input beside adding the route.
type ExposurePreview struct {
	// Refused is why it can't be added now, nil when it can.
	Refused error
	// Unread is set when it is refused only because the DNS provider did not answer, which may be over by the time it is added.
	Unread bool
	// Gateway is the gateway it would deploy first, nil when the machine has one to use.
	Gateway *CreateGatewayInput
	// Waits is set when an earlier input's gateway goes on trial, which nothing else may land on until a person keeps it.
	Waits bool
	// Replaces is the wildcard name that answers for the hostname now.
	Replaces string
}

// unreadError is a refusal because the DNS provider did not answer.
type unreadError struct{ error }

func (e unreadError) Unwrap() error { return e.error }

var errHostnameInUse = fmt.Errorf("%w: this hostname is already in use", apperrs.ErrConflict)

// exposurePreviewer keeps what the inputs of one preview share, so many hostnames read each zone and tunnel once.
type exposurePreviewer struct {
	*Service
	taken   map[string]bool
	closed  map[string]bool
	trials  bool
	made    map[string]*Gateway
	records map[string]providerRead[Record]
	routes  map[string]providerRead[TunnelRoute]
}

type providerRead[T any] struct {
	items []T
	err   error
}

// PreviewExposures answers, for exposures created in this order, what each would do or why it would be refused. It writes
// nothing. It refuses more than CreateExposure does: a route or record someone made at the provider is a live site, and
// one that can't be read may be.
func (s *Service) PreviewExposures(ctx context.Context, ins []CreateExposureInput) ([]ExposurePreview, error) {
	p, err := s.newPreviewer(ctx, ins)
	if err != nil {
		return nil, err
	}
	out := make([]ExposurePreview, len(ins))
	for i, in := range ins {
		if err := p.preview(ctx, in, &out[i]); err != nil {
			if !refuses(err) {
				return nil, err
			}
			out[i] = refused(err)
		}
	}
	return out, nil
}

// PreviewExposureOn is PreviewExposures for one hostname of a container that is not there yet, at target's port and machine.
func (s *Service) PreviewExposureOn(ctx context.Context, in CreateExposureInput, target ExposureTarget) (ExposurePreview, error) {
	p, err := s.newPreviewer(ctx, []CreateExposureInput{in})
	if err != nil {
		return ExposurePreview{}, err
	}
	var out ExposurePreview
	if err := p.previewOn(ctx, in, &target, &out); err != nil {
		if !refuses(err) {
			return ExposurePreview{}, err
		}
		out = refused(err)
	}
	return out, nil
}

func (s *Service) newPreviewer(ctx context.Context, ins []CreateExposureInput) (*exposurePreviewer, error) {
	if err := s.require(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	p := &exposurePreviewer{Service: s, made: map[string]*Gateway{}, records: map[string]providerRead[Record]{}, routes: map[string]providerRead[TunnelRoute]{}}
	var err error
	if p.taken, err = s.hostnamesInUse(ctx, ins); err != nil {
		return nil, err
	}
	if p.closed, err = s.closedGateways(ctx); err != nil {
		return nil, err
	}
	window, err := s.trialWindow(ctx, true)
	if err != nil {
		return nil, err
	}
	p.trials = window > 0
	return p, nil
}

func refused(err error) ExposurePreview {
	return ExposurePreview{Refused: err, Unread: errors.As(err, new(unreadError))}
}

// refuses tells an answer about the input from a failure of ours.
func refuses(err error) bool {
	return errors.Is(err, apperrs.ErrInvalid) || errors.Is(err, apperrs.ErrConflict) || permissions.Refused(err)
}

func (p *exposurePreviewer) preview(ctx context.Context, in CreateExposureInput, out *ExposurePreview) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return p.previewOn(ctx, in, nil, out)
}

// previewOn answers for target, or for the container in names when target is nil.
func (p *exposurePreviewer) previewOn(ctx context.Context, in CreateExposureInput, target *ExposureTarget, out *ExposurePreview) error {
	in.Hostname = cleanHostname(in.Hostname)
	if _, err := recordNameFor(in.Hostname, in.Zone); err != nil {
		return err
	}
	if p.taken[in.Hostname] {
		return errHostnameInUse
	}
	var err error
	if target == nil {
		target, err = p.resolveExposureTarget(ctx, in)
	}
	if err != nil {
		return err
	}
	g, err := p.gateway(ctx, in, target, out)
	if err != nil || out.Waits {
		return err
	}
	if g.Kind == GatewayTunnel {
		if err := p.checkRoute(ctx, g.TunnelID, in.Hostname, tunnelOrigin(target.Name, in.Port), out); err != nil {
			return err
		}
		return p.checkRecord(ctx, in, RecordCNAME, g.TunnelID+".cfargotunnel.com", out)
	}
	return p.checkRecord(ctx, in, addressRecordType(g.ServerAddress), g.ServerAddress, out)
}

// gateway is the one the exposure lands on, by the same choice CreateExposure makes; one it would deploy is kept for the
// inputs after it.
func (p *exposurePreviewer) gateway(ctx context.Context, in CreateExposureInput, target *ExposureTarget, out *ExposurePreview) (*Gateway, error) {
	if g := p.made[target.Machine]; g != nil {
		out.Waits = p.trials
		return g, nil
	}
	g, err := p.openGatewayFor(ctx, target, p.closed)
	if err != nil || g != nil {
		return g, err
	}
	g, create, err := p.gatewayToProvision(ctx, in, target)
	if err != nil {
		return nil, err
	}
	if g != nil {
		p.made[target.Machine] = g
		return g, p.requireFreeNetwork(ctx, g.DockerNetwork)
	}
	if err := p.checkNewGateway(ctx, create); err != nil {
		return nil, err
	}
	if create.Kind == GatewayTunnel {
		t, err := p.repo.GetTunnel(ctx, create.TunnelID)
		if err != nil {
			return nil, fmt.Errorf("get tunnel %s: %w", create.TunnelID, err)
		}
		create.Name = agentName(t)
	}
	out.Gateway = &create
	g = &Gateway{Kind: create.Kind, TunnelID: create.TunnelID, ServerAddress: create.ServerAddress, Machine: create.Target}
	p.made[target.Machine] = g
	return g, nil
}

// checkRoute refuses a hostname the tunnel sends somewhere else; the very rule this exposure would write is what an apply
// that stopped half way left.
func (p *exposurePreviewer) checkRoute(ctx context.Context, tunnelID, hostname, origin string, out *ExposurePreview) error {
	read, ok := p.routes[tunnelID]
	if !ok {
		tp, err := p.tunnelProviderFor(ctx, tunnelID)
		if err == nil {
			read.items, err = tp.ListTunnelHostnames(ctx, tunnelID)
		}
		read.err = err
		p.routes[tunnelID] = read
	}
	if read.err != nil {
		return unread(ctx, "the tunnel's live routes", read.err)
	}
	for _, r := range read.items {
		if strings.EqualFold(r.Hostname, hostname) && r.Service != origin {
			return errHostnameInUse
		}
		if WildcardCovers(r.Hostname, hostname) {
			out.Replaces = r.Hostname
		}
	}
	return nil
}

// checkRecord refuses a hostname whose DNS record points anywhere but where this exposure's would.
func (p *exposurePreviewer) checkRecord(ctx context.Context, in CreateExposureInput, kind RecordType, content string, out *ExposurePreview) error {
	read, ok := p.records[in.ZoneID]
	if !ok {
		dnsp, err := p.providerFor(ctx)
		if err == nil {
			read.items, err = dnsp.ListRecords(ctx, in.ZoneID)
		}
		read.err = err
		p.records[in.ZoneID] = read
	}
	if read.err != nil {
		return unread(ctx, "the zone's DNS records", read.err)
	}
	for _, r := range read.items {
		if r.Type != RecordA && r.Type != RecordAAAA && r.Type != RecordCNAME {
			continue
		}
		if strings.EqualFold(r.Name, in.Hostname) && (r.Type != kind || !strings.EqualFold(r.Content, content)) && !p.leadsNowhere(ctx, r, in.Hostname) {
			return errHostnameInUse
		}
		if WildcardCovers(r.Name, in.Hostname) {
			out.Replaces = r.Name
		}
	}
	return nil
}

// unread refuses what the provider would not say, rather than guess that nothing is there.
func unread(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return unreadError{fmt.Errorf("%w: %s can't be read now, so nothing says this hostname is free; check the Cloudflare connector, then try again", apperrs.ErrConflict, what)}
}

// WildcardCovers reports whether name is a wildcard that answers for hostname.
func WildcardCovers(name, hostname string) bool {
	suffix, ok := strings.CutPrefix(strings.ToLower(name), "*")
	return ok && strings.HasPrefix(suffix, ".") && strings.HasSuffix(hostname, suffix)
}

func cleanHostname(h string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
}

// hostnamesInUse is which of the inputs' hostnames this instance answers at or keeps for a service, a tunnel's own and
// the instance's included. A refusal never says whose, since it may be another project's.
func (s *Service) hostnamesInUse(ctx context.Context, ins []CreateExposureInput) (map[string]bool, error) {
	wanted := make([]string, len(ins))
	for i, in := range ins {
		wanted[i] = cleanHostname(in.Hostname)
	}
	used, err := s.repo.ListHostnamesInUse(ctx, wanted)
	if err != nil {
		return nil, err
	}
	host, err := s.instanceHost(ctx)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{host: true}
	for _, h := range used {
		taken[h] = true
	}
	return taken, nil
}
