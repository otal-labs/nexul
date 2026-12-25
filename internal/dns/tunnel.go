package dns

import (
	"context"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Tunnel is a Cloudflare tunnel Nexul manages; the association, hostname, and token are stored locally.
// TunnelRoute is one ingress rule at the provider: a public hostname and the local service it reaches.
type TunnelRoute struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
	// Path is the regular expression a rule for only some of the hostname's requests has.
	Path string `json:"-"`
	// OriginRequest is the rule's origin settings (noTLSVerify, a host header), kept so a rule written back is whole.
	OriginRequest map[string]any `json:"-"`
}

// of reports whether the rule is the whole hostname's, the only kind an exposure makes.
func (r TunnelRoute) of(hostname string) bool {
	return r.Path == "" && strings.EqualFold(r.Hostname, hostname)
}

// TunnelInfo is what the provider knows about a tunnel found running on a machine: its identity and
// status, whether this instance already tracks it, the hostnames its ingress routes, and the DNS records
// pointing at it across the account's zones. Read-only; adoption stays a separate step.
type TunnelInfo struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Status  string        `json:"status"`
	Tracked bool          `json:"tracked"`
	Routes  []TunnelRoute `json:"routes"`
	Records []Record      `json:"records"`
}

type Tunnel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AccountID string `json:"account_id"`
	Status    string `json:"status"`
	// Hostname is the public hostname routed into the tunnel; records live at the provider.
	Hostname string `json:"hostname,omitempty"`
	ZoneID   string `json:"zone_id,omitempty"`
	Zone     string `json:"zone,omitempty"`
	RecordID string `json:"record_id,omitempty"`
	// RecordAdopted is set when the DNS record was there before the tunnel, which leaves it when its hostname goes.
	RecordAdopted bool `json:"record_adopted,omitempty"`
	// RecordBefore is what an adopted record was until Nexul changed it, and goes back to when its hostname goes.
	RecordBefore *RecordInput `json:"record_before,omitempty"`
	// LeftRecord is, on the answer to a move, the old hostname whose adopted DNS record stayed; it is not stored.
	LeftRecord string `json:"left_record,omitempty"`
	// LeftRecords are the records Nexul made that stayed when the hostname left them, its own again if it comes back.
	LeftRecords []LeftRecord `json:"-"`
	Service     string       `json:"service,omitempty"`
	// AgentServiceID is the service definition running cloudflared for this tunnel, if provisioned.
	AgentServiceID string `json:"agent_service_id,omitempty"`
	// Token is the cloudflared tunnel token, encrypted at rest; never serialized, logged, or put on events.
	Token     string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (t Tunnel) held() Record {
	wrote := tunnelRecord(t.ID, t.Hostname)
	return Record{ID: t.RecordID, ZoneID: t.ZoneID, Type: wrote.Type, Content: wrote.Content, reused: t.RecordAdopted, before: t.RecordBefore}
}

// CreateTunnelInput is the validated input to Service.CreateTunnel.
type CreateTunnelInput struct {
	Name string `json:"name"`
	// AccountID is the Cloudflare account to create it in; empty is fine when the token reaches only one.
	AccountID string `json:"account_id,omitempty"`
}

// Validate rejects tunnel creations that cannot proceed.
func (in CreateTunnelInput) Validate() error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("%w: tunnel name is required", apperrs.ErrInvalid)
	}
	return nil
}

// RouteTunnelInput routes a hostname into a tunnel: an ingress rule plus a CNAME pointing at the tunnel.
type RouteTunnelInput struct {
	TunnelID string `json:"tunnel_id"`
	Hostname string `json:"hostname"`
	ZoneID   string `json:"zone_id"`
	Zone     string `json:"zone"`
	// Service is the local service URL cloudflared forwards to.
	Service string `json:"service"`
}

// Validate rejects tunnel routes that cannot be created.
func (in RouteTunnelInput) Validate() error {
	if strings.TrimSpace(in.TunnelID) == "" {
		return fmt.Errorf("%w: tunnel id is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.Hostname) == "" {
		return fmt.Errorf("%w: hostname is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.ZoneID) == "" {
		return fmt.Errorf("%w: zone is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.Zone) == "" {
		return fmt.Errorf("%w: zone is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.Service) == "" {
		return fmt.Errorf("%w: local service is required", apperrs.ErrInvalid)
	}
	return nil
}

// AgentSpec is the dns-side view of a service for an entry-path agent; the root adapts it to a deploy service (ADR 0017).
type AgentSpec struct {
	Target        string   `json:"target"`
	Name          string   `json:"name,omitempty"`
	Strategy      string   `json:"strategy,omitempty"`
	ComposeDir    string   `json:"compose_dir,omitempty"`
	DockerNetwork string   `json:"docker_network,omitempty"`
	Ports         []string `json:"ports,omitempty"`
	// Mounts are host→container bind mounts, e.g. a proxy gateway's Traefik watching the Docker socket.
	Mounts []string `json:"mounts,omitempty"`
	// Command overrides the image's default command; cloudflared needs `tunnel run` to connect.
	Command   []string          `json:"command,omitempty"`
	Image     string            `json:"image,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	HealthURL string            `json:"health_url,omitempty"`
}

// AgentProvisioned is the result of provisioning an entry-path agent.
type AgentProvisioned struct {
	ServiceID string `json:"service_id"`
	// Reused is set when a stack of that name already existed, so a trial's revert leaves it.
	Reused bool `json:"-"`
}

// ServiceProvisioner is the deploy seam for entry-path agents (ADR 0037): creates and deploys a service, or tears one down.
type ServiceProvisioner interface {
	Provision(ctx context.Context, in AgentSpec) (*AgentProvisioned, error)
	// Deprovision removes the backing service definition; already-absent is a no-op success.
	Deprovision(ctx context.Context, serviceID string) error
}
