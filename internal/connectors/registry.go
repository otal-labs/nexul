package connectors

import (
	"cmp"
	"maps"
	"slices"
)

// registry maps connector id -> its static definition; OAuth is nil for unimplemented tools ("coming soon").
var registry = map[string]Connector{
	"github": {
		ID:          "github",
		Name:        "GitHub",
		Description: "Links pull requests and reviews to tickets, scans your repositories, and deploys on push",
		Category:    "development",
		Icon:        "github",
		DocsURL:     "https://docs.github.com/en/apps/oauth-apps",
		OAuth:       nil,
		GitProvider: true,
	},
	"cloudflare": {
		ID:          "cloudflare",
		Name:        "Cloudflare",
		Description: "Your domain, DNS records and exposures for deployed services",
		Category:    "infrastructure",
		Icon:        "cloudflare",
		DocsURL:     "https://dash.cloudflare.com/profile/api-tokens",
		// Cloudflare only issues OAuth clients to partners, so self-hosters connect with an API token; OAuth is wired too for instances that have one.
		Manual: []CredentialField{
			{
				Key: "api_token", Label: "API token", Secret: true,
				Hint: "Create a token at Cloudflare with the permissions below, scoped to the zone you will use.",
			},
		},
		Checks: []CredentialCheck{
			{Key: "token", Label: "Token is active", Why: "Cloudflare recognises the token and it has not expired or been revoked."},
			{Key: "zone_read", Label: "Zone → Zone: Read", Why: "Lists your zones so you can pick one, and finds the account the tunnel lives in."},
			{Key: "dns_edit", Label: "Zone → DNS: Edit", Why: "Creates and updates the records that point your hostnames at this instance."},
			{Key: "analytics_read", Label: "Zone → Analytics: Read", Advisory: true, Why: "Needed only for the request counts of tunnel hostnames; without it those stacks show no request data."},
			{Key: "tunnel_edit", Label: "Account → Cloudflare Tunnel: Edit", Why: "Creates the tunnel and issues the token cloudflared runs with."},
			{Key: "access_apps_edit", Label: "Account → Access: Apps and Policies: Edit", Advisory: true, Why: "Needed only to pair computers by tunnel: closes each computer's hostname to everything but this instance."},
			{Key: "access_tokens_edit", Label: "Account → Access: Service Tokens: Edit", Advisory: true, Why: "Needed only to pair computers by tunnel: issues the one service token this instance passes Access with."},
		},
		OAuth: nil,
	},
	// Manual credential, not OAuth: LiveKit's config is just URL + API key + secret, bring-your-own Cloud or self-hosted.
	"livekit": {
		ID:          "livekit",
		Name:        "LiveKit",
		Description: "Powers voice channels with screen share and camera",
		Category:    "communication",
		Icon:        "livekit",
		Manual: []CredentialField{
			{Key: "ws_url", Label: "WebSocket URL"},
			{Key: "api_key", Label: "API key"},
			{Key: "api_secret", Label: "API secret", Secret: true},
		},
	},
	// Manual credential: any SMTP server, which every mail the instance sends goes through once mail is turned on; inbound mail needs none (ADR 0243).
	"email": {
		ID:          "email",
		Name:        "Email",
		Description: "Sends invitations, missed-item mail and booking invites, and files mail to projects as tickets",
		Category:    "communication",
		Icon:        "email",
		Manual: []CredentialField{
			{Key: "host", Label: "SMTP host", Hint: "Such as smtp.example.com."},
			{Key: "port", Label: "Port", Hint: "587 for STARTTLS or 465 for TLS."},
			{Key: "username", Label: "Username"},
			{Key: "password", Label: "Password", Secret: true},
			{Key: "from", Label: "From", Hint: "The sender people see, such as Acme <calls@example.com>."},
		},
	},
	// Manual credential: a Cloudflare Turnstile widget, so a booking form checks its visitor is a person before it sends.
	"turnstile": {
		ID:          "turnstile",
		Name:        "Turnstile",
		Description: "Stops bots booking calls on booking pages, with a Cloudflare Turnstile check",
		Category:    "security",
		Icon:        "turnstile",
		DocsURL:     "https://developers.cloudflare.com/turnstile/get-started/",
		Manual: []CredentialField{
			{Key: "site_key", Label: "Site key", Hint: "Add a widget under Cloudflare → Turnstile, with this instance's hostname."},
			{Key: "secret_key", Label: "Secret key", Secret: true},
		},
	},
}

// Registry returns every connector, sorted by ID for a stable order.
func Registry() []Connector {
	return byID(registry)
}

func byID(connectors map[string]Connector) []Connector {
	return slices.SortedFunc(maps.Values(connectors), func(a, b Connector) int { return cmp.Compare(a.ID, b.ID) })
}
