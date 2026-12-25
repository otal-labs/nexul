package dns

import (
	"context"
	"fmt"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type tunnelListIn struct {
	ID     string `json:"id,omitempty" jsonschema:"Only this tunnel, with its live connection status."`
	Verify bool   `json:"verify,omitempty" jsonschema:"With an id, also check its routed hostname: the ingress rule, the proxied CNAME, and whether it answers over HTTPS."`
	mcptool.PageArgs
}

type tunnelCreateIn struct {
	Name      string `json:"name" jsonschema:"The tunnel's name at Cloudflare, for example instance."`
	AccountID string `json:"account_id,omitempty" jsonschema:"The account_id of the zone its hostname will use, from dns_zone_list. Required when the token reaches more than one account."`
}

type tunnelUpdateIn struct {
	ID                string  `json:"id" jsonschema:"The tunnel's id, from dns_tunnel_list."`
	Hostname          *string `json:"hostname,omitempty" jsonschema:"The public hostname to route into the tunnel, for example nexul.example.com."`
	ZoneID            *string `json:"zone_id,omitempty" jsonschema:"The hostname's zone, from dns_zone_list; pass zone with it."`
	Zone              *string `json:"zone,omitempty" jsonschema:"That zone's domain name, for example example.com."`
	OriginURL         *string `json:"origin_url,omitempty" jsonschema:"The local URL cloudflared forwards the hostname to, for example http://web:80. A tunnel routed for the first time without one forwards to this Nexul instance."`
	RotateCredentials bool    `json:"rotate_credentials,omitempty" jsonschema:"Issue the tunnel a new token and store it."`
}

func (in tunnelUpdateIn) routes() bool {
	return in.Hostname != nil || in.ZoneID != nil || in.Zone != nil || in.OriginURL != nil
}

// removedResult is a delete's answer with what stayed, since somebody changed it after Nexul made it.
type removedResult struct {
	mcptool.Deleted
	Left string `json:"left,omitempty"`
}

func gone(id, left string) any {
	if left == "" {
		return mcptool.Gone(id)
	}
	return removedResult{Deleted: mcptool.Gone(id), Left: left}
}

type tunnelDeleteIn struct {
	ID string `json:"id" jsonschema:"The tunnel's id, from dns_tunnel_list."`
}

// tunnelResult carries status only when read live; the stored status is never refreshed.
type tunnelResult struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	ZoneID   string `json:"zone_id,omitempty"`
	Zone     string `json:"zone,omitempty"`
	RecordID string `json:"record_id,omitempty"`
	// RecordAdopted is a DNS record that was there before the tunnel and stays; RecordBefore is what it goes back to.
	RecordAdopted bool         `json:"record_adopted,omitempty"`
	RecordBefore  *RecordInput `json:"record_before,omitempty"`
	// LeftRecord is the hostname a move left, whose adopted DNS record stays.
	LeftRecord string `json:"left_record,omitempty"`
	OriginURL  string `json:"origin_url,omitempty"`
	StackID    string `json:"stack_id,omitempty"`
	AccountID  string `json:"account_id,omitempty"`
	// Checks is each hostname check's finding or failure, only when asked to verify.
	Checks map[string]string `json:"checks,omitempty"`
}

func toTunnelResult(t *Tunnel) tunnelResult {
	return tunnelResult{
		ID: t.ID, Name: t.Name, Hostname: t.Hostname, ZoneID: t.ZoneID, Zone: t.Zone,
		RecordID: t.RecordID, RecordAdopted: t.RecordAdopted, RecordBefore: t.RecordBefore, LeftRecord: t.LeftRecord, OriginURL: t.Service, StackID: t.AgentServiceID, AccountID: t.AccountID,
	}
}

// tunnelUpdateResult names the changes that took effect, since routing and rotation commit separately.
type tunnelUpdateResult struct {
	Tunnel  tunnelResult `json:"tunnel"`
	Applied []string     `json:"applied"`
}

func tunnelTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("dns_tunnel_list", "List tunnels",
			"Lists the Cloudflare tunnels Nexul manages, oldest first; stack_id is the stack running cloudflared. "+
				"An id returns only that one, with its live status (healthy once connected). record_adopted marks a DNS "+
				"record that was there before and stays, as record_before if set.",
			mcptool.Hints{ReadOnly: true},
			func(ctx context.Context, in tunnelListIn) (any, error) {
				if in.ID != "" {
					t, err := s.TunnelStatus(ctx, in.ID)
					if err != nil {
						return nil, listedBy(err, "dns_tunnel_list without an id lists tunnels")
					}
					res := toTunnelResult(t)
					res.Status = t.Status
					if in.Verify {
						res.Checks = s.verifyAll(ctx, t.ID)
					}
					return mcptool.Paginate([]tunnelResult{res}, in.PageArgs), nil
				}
				tunnels, err := s.ListTunnels(ctx)
				if err != nil {
					return nil, err
				}
				return mcptool.Paginate(shapeAll(tunnels, toTunnelResult), in.PageArgs), nil
			}).With(mcptool.Needs("verify", "id")),
		mcptool.New("dns_tunnel_create", "Create tunnel",
			"Creates a Cloudflare tunnel and keeps its token, never returned. A name Nexul already tracks returns that "+
				"tunnel, so a retry is safe. Next, run cloudflared for it with gateway_create (kind tunnel), then route a "+
				"hostname into it with exposure_create or dns_tunnel_update.",
			mcptool.Hints{Additive: true, Idempotent: true},
			func(ctx context.Context, in tunnelCreateIn) (any, error) {
				t, err := s.CreateTunnel(ctx, CreateTunnelInput(in))
				if err != nil {
					return nil, err
				}
				return toTunnelResult(t), nil
			}),
		mcptool.New("dns_tunnel_update", "Update tunnel",
			"Routes a public hostname into a tunnel, rotates its credentials, or both. Routing sends hostname to "+
				"origin_url through a proxied CNAME, and only origin_url re-points the current hostname; for a container Nexul "+
				"deploys, use exposure_create. After rotate_credentials a running cloudflared still holds the old token, so its "+
				"next reconnect fails until the gateway is recreated. left_record is an adopted DNS record a move left.",
			mcptool.Hints{},
			func(ctx context.Context, in tunnelUpdateIn) (any, error) {
				t, err := s.GetTunnel(ctx, in.ID)
				if err != nil {
					return nil, listedBy(err, "dns_tunnel_list lists tunnels")
				}
				applied := []string{}
				if in.routes() {
					route := RouteTunnelInput{TunnelID: t.ID, Hostname: t.Hostname, ZoneID: t.ZoneID, Zone: t.Zone, Service: t.Service}
					overlay(&route.Hostname, in.Hostname)
					overlay(&route.ZoneID, in.ZoneID)
					overlay(&route.Zone, in.Zone)
					overlay(&route.Service, in.OriginURL)
					if t, err = s.RouteTunnelHostname(ctx, route); err != nil {
						return nil, err
					}
					applied = append(applied, "route")
				}
				if in.RotateCredentials {
					if t, err = s.RotateTunnelCredentials(ctx, in.ID); err != nil {
						if len(applied) == 0 {
							return nil, err
						}
						return nil, &mcptool.PartialError{Applied: applied, Err: fmt.Errorf("rotate_credentials: %w", err)}
					}
					applied = append(applied, "rotate_credentials")
				}
				return tunnelUpdateResult{Tunnel: toTunnelResult(t), Applied: applied}, nil
			}),
		mcptool.New("dns_tunnel_delete", "Delete tunnel",
			"Deletes a Cloudflare tunnel, the CNAME its hostname route created, and Nexul's record of it. It is refused, naming "+
				"each, while a gateway, exposure, stack or this instance's own address uses it. Other DNS records, record_adopted ones included, stay.",
			mcptool.Hints{Idempotent: true},
			func(ctx context.Context, in tunnelDeleteIn) (any, error) {
				left, err := s.DeleteTunnel(ctx, in.ID)
				if err != nil {
					return nil, listedBy(err, "dns_tunnel_list lists tunnels")
				}
				return gone(in.ID, left), nil
			}),
	}
}
