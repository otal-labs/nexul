package cloudflare

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// Tunnel operations are account-scoped; account id comes from WithAccountID, else the first readable account, cached.
type tunnelState struct {
	mu        sync.Mutex
	accountID string
}

func (c *Client) accountID(ctx context.Context) (string, error) {
	if c.tunnel.accountID != "" {
		return c.tunnel.accountID, nil
	}
	c.tunnel.mu.Lock()
	defer c.tunnel.mu.Unlock()
	if c.tunnel.accountID != "" {
		return c.tunnel.accountID, nil
	}
	// The zone names the account its tunnels must live in; /accounts may list several (or none without Account Settings: Read).
	id, err := c.zoneAccountID(ctx)
	if err != nil || id == "" {
		id, err = c.firstAccountID(ctx)
	}
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("%w: the Cloudflare API token can see no account or zone — give it Zone → Zone: Read on your zone (or Account → Account Settings: Read)", apperrs.ErrInvalid)
	}
	c.tunnel.accountID = id
	return id, nil
}

// firstAccountID lists the accounts the token may read; empty when the token has no account-level read.
func (c *Client) firstAccountID(ctx context.Context) (string, error) {
	var accounts []struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodGet, "accounts?per_page=50", nil, &accounts); err != nil {
		return "", err
	}
	if len(accounts) == 0 {
		return "", nil
	}
	return accounts[0].ID, nil
}

// zoneAccountID reads the owning account off the first zone the token can see.
func (c *Client) zoneAccountID(ctx context.Context) (string, error) {
	var zones []struct {
		Account struct {
			ID string `json:"id"`
		} `json:"account"`
	}
	if err := c.do(ctx, http.MethodGet, "zones?per_page=1", nil, &zones); err != nil {
		return "", err
	}
	if len(zones) == 0 {
		return "", nil
	}
	return zones[0].Account.ID, nil
}

// tunnelPath is where the account keeps tunnelID.
func (c *Client) tunnelPath(ctx context.Context, tunnelID string) (string, error) {
	acct, err := c.accountID(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("accounts/%s/cfd_tunnel/%s", acct, tunnelID), nil
}

// tunnelEnvelope is the account-scoped tunnel object returned by the v4 API.
type tunnelEnvelope struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	AccountTag string `json:"account_tag"`
	Status     string `json:"status"`
	Token      string `json:"token"`
}

func toTunnel(e tunnelEnvelope) *dns.Tunnel {
	return &dns.Tunnel{ID: e.ID, Name: e.Name, AccountID: e.AccountTag, Status: e.Status, Token: e.Token}
}

// CreateTunnel implements dns.TunnelProvider, creating a remotely-managed tunnel and returning it with its token.
func (c *Client) CreateTunnel(ctx context.Context, name string) (*dns.Tunnel, error) {
	acct, err := c.accountID(ctx)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": name, "config_src": "cloudflare"}
	var e tunnelEnvelope
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("accounts/%s/cfd_tunnel", acct), body, &e); err != nil {
		return nil, err
	}
	return toTunnel(e), nil
}

// ListTunnels implements dns.TunnelProvider.
func (c *Client) ListTunnels(ctx context.Context) ([]dns.Tunnel, error) {
	acct, err := c.accountID(ctx)
	if err != nil {
		return nil, err
	}
	const perPage = 50
	tunnels := []dns.Tunnel{}
	for page := 1; ; page++ {
		var list []tunnelEnvelope
		// Unasked, Cloudflare lists the deleted ones too.
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("accounts/%s/cfd_tunnel?is_deleted=false&per_page=%d&page=%d", acct, perPage, page), nil, &list); err != nil {
			return nil, err
		}
		for _, e := range list {
			tunnels = append(tunnels, *toTunnel(e))
		}
		if len(list) != perPage {
			return tunnels, nil
		}
	}
}

// GetTunnel implements dns.TunnelProvider.
func (c *Client) GetTunnel(ctx context.Context, tunnelID string) (*dns.Tunnel, error) {
	path, err := c.tunnelPath(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	var e tunnelEnvelope
	if err := c.do(ctx, http.MethodGet, path, nil, &e); err != nil {
		return nil, err
	}
	return toTunnel(e), nil
}

// DeleteTunnel implements dns.TunnelProvider; a 404 for an already-absent tunnel is a no-op success (idempotent).
// Connectors still attached are cleaned up first, because Cloudflare refuses to delete a tunnel with active connections.
func (c *Client) DeleteTunnel(ctx context.Context, tunnelID string) error {
	path, err := c.tunnelPath(ctx, tunnelID)
	if err != nil {
		return err
	}
	if err := c.do(ctx, http.MethodDelete, path+"/connections", nil, nil); err != nil {
		return ignoreNotFound(err)
	}
	return ignoreNotFound(c.do(ctx, http.MethodDelete, path, nil, nil))
}

// ingressRule is one ingress-config entry; Path is a regular expression that narrows it to some of the hostname's requests.
type ingressRule struct {
	Hostname      string         `json:"hostname,omitempty"`
	Path          string         `json:"path,omitempty"`
	Service       string         `json:"service"`
	OriginRequest map[string]any `json:"originRequest,omitempty"`
}

// is reports whether the rule is the hostname's own; one for a path of it is somebody else's.
func (r ingressRule) is(hostname string) bool {
	return r.Path == "" && strings.EqualFold(r.Hostname, hostname)
}

// covers reports whether the rule takes requests for the hostname without naming it.
func (r ingressRule) covers(hostname string) bool {
	return r.Hostname == "" || r.Hostname == "*" || !strings.EqualFold(r.Hostname, hostname) && dns.WildcardCovers(r.Hostname, hostname)
}

// tunnelConfig fetches the tunnel's rules in their order, and the settings beside them, which a write has to send back.
func (c *Client) tunnelConfig(ctx context.Context, tunnelID string) ([]ingressRule, map[string]json.RawMessage, error) {
	rules, settings, _, err := c.sourcedConfig(ctx, tunnelID)
	return rules, settings, err
}

// sourcedConfig is tunnelConfig with where the tunnel is set up: "cloudflare", or "local" for a file on its host, which
// Cloudflare doesn't show.
func (c *Client) sourcedConfig(ctx context.Context, tunnelID string) ([]ingressRule, map[string]json.RawMessage, string, error) {
	path, err := c.tunnelPath(ctx, tunnelID)
	if err != nil {
		return nil, nil, "", err
	}
	var cfg struct {
		Source string                     `json:"source"`
		Config map[string]json.RawMessage `json:"config"`
	}
	if err := c.do(ctx, http.MethodGet, path+"/configurations", nil, &cfg); err != nil {
		return nil, nil, "", err
	}
	var rules []ingressRule
	if raw, ok := cfg.Config["ingress"]; ok {
		if err := json.Unmarshal(raw, &rules); err != nil {
			return nil, nil, "", fmt.Errorf("decode the routes of tunnel %s: %w", tunnelID, err)
		}
	}
	return rules, cfg.Config, cfg.Source, nil
}

// putTunnelConfig writes the rules beside the tunnel's other settings, with the trailing catch-all Cloudflare requires.
func (c *Client) putTunnelConfig(ctx context.Context, tunnelID string, rules []ingressRule, settings map[string]json.RawMessage) error {
	path, err := c.tunnelPath(ctx, tunnelID)
	if err != nil {
		return err
	}
	if len(rules) == 0 || rules[len(rules)-1].Hostname != "" || rules[len(rules)-1].Path != "" {
		rules = append(rules, ingressRule{Service: "http_status:404"})
	}
	config := make(map[string]any, len(settings)+1)
	for name, value := range settings {
		config[name] = value
	}
	config["ingress"] = rules
	return c.do(ctx, http.MethodPut, path+"/configurations", map[string]any{"config": config}, nil)
}

// RouteTunnelHostname upserts the hostname's rule and leaves the rest of the tunnel as it is. The first rule that matches
// a request gets it, so the hostname goes before any that would take its requests.
func (c *Client) RouteTunnelHostname(ctx context.Context, tunnelID string, route dns.TunnelRoute) error {
	defer c.routing.Take(tunnelID)()
	rules, settings, err := c.tunnelConfig(ctx, tunnelID)
	if err != nil {
		return err
	}
	rule := ingressRule{Hostname: route.Hostname, Service: route.Service, OriginRequest: route.OriginRequest}
	rules = slices.DeleteFunc(rules, func(r ingressRule) bool { return r.is(rule.Hostname) })
	at := slices.IndexFunc(rules, func(r ingressRule) bool { return r.covers(rule.Hostname) })
	if at < 0 {
		at = len(rules)
	}
	return c.putTunnelConfig(ctx, tunnelID, slices.Insert(rules, at, rule), settings)
}

// ListTunnelHostnames implements dns.TunnelProvider: the routed hostnames, without what answers for no hostname.
func (c *Client) ListTunnelHostnames(ctx context.Context, tunnelID string) ([]dns.TunnelRoute, error) {
	rules, _, err := c.tunnelConfig(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	routes := make([]dns.TunnelRoute, 0, len(rules))
	for _, r := range rules {
		if r.Hostname != "" {
			routes = append(routes, dns.TunnelRoute{Hostname: r.Hostname, Path: r.Path, Service: r.Service, OriginRequest: r.OriginRequest})
		}
	}
	return routes, nil
}

// AnswersNothing implements dns.TunnelProvider.
func (c *Client) AnswersNothing(ctx context.Context, tunnelID, hostname string) (bool, error) {
	rules, _, source, err := c.sourcedConfig(ctx, tunnelID)
	if err != nil || source != "cloudflare" || len(rules) == 0 {
		return false, err
	}
	last := rules[len(rules)-1]
	rest := last.Hostname == "" && last.Path == "" && strings.HasPrefix(last.Service, "http_status:")
	taken := slices.ContainsFunc(rules[:len(rules)-1], func(r ingressRule) bool { return strings.EqualFold(r.Hostname, hostname) || r.covers(hostname) })
	return rest && !taken, nil
}

// RemoveTunnelHostname drops the hostname's rule and leaves the rest of the tunnel as it is.
func (c *Client) RemoveTunnelHostname(ctx context.Context, tunnelID, hostname string) error {
	defer c.routing.Take(tunnelID)()
	rules, settings, err := c.tunnelConfig(ctx, tunnelID)
	if err != nil {
		return err
	}
	rules = slices.DeleteFunc(rules, func(r ingressRule) bool { return r.is(hostname) })
	return c.putTunnelConfig(ctx, tunnelID, rules, settings)
}

// RotateTunnelCredentials issues a fresh secret and token, force-disconnecting connectors still on the old one.
func (c *Client) RotateTunnelCredentials(ctx context.Context, tunnelID string) (string, error) {
	path, err := c.tunnelPath(ctx, tunnelID)
	if err != nil {
		return "", err
	}
	var e tunnelEnvelope
	if err := c.do(ctx, http.MethodPatch, path, map[string]any{"tunnel_secret": newTunnelSecret()}, &e); err != nil {
		return "", err
	}
	if e.Token == "" {
		return "", apperrs.Retryable(fmt.Errorf("rotate tunnel %s: empty token in response", tunnelID))
	}
	// Force-disconnect so the old token cannot establish new connections.
	if err := ignoreNotFound(c.do(ctx, http.MethodDelete, path+"/connections", nil, nil)); err != nil {
		// Rotation itself succeeded; a failed disconnect is surfaced as a
		// non-fatal error so the caller can note the caveat.
		return e.Token, fmt.Errorf("%w: tunnel token rotated but connectors not disconnected: %v", apperrs.ErrRetryable, err)
	}
	return e.Token, nil
}

// TunnelToken implements dns.TunnelProvider: it returns the current token.
func (c *Client) TunnelToken(ctx context.Context, tunnelID string) (string, error) {
	path, err := c.tunnelPath(ctx, tunnelID)
	if err != nil {
		return "", err
	}
	var token string
	if err := c.do(ctx, http.MethodGet, path+"/token", nil, &token); err != nil {
		return "", err
	}
	if token == "" {
		return "", apperrs.Retryable(fmt.Errorf("tunnel %s: empty token", tunnelID))
	}
	return token, nil
}

// newTunnelSecret generates a base64 32-byte tunnel secret (minimum size for
// the Cloudflare API is 32 bytes).
func newTunnelSecret() string {
	secret := base64.StdEncoding.EncodeToString(crypto.Random(32))
	redact.Learn(secret)
	return secret
}
