package auth

import (
	"encoding/json"
	"time"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/still"
)

// Provider identifies a git/identity provider; the user model stays provider-agnostic for future ones.
type Provider string

const (
	ProviderGitHub Provider = "github"
	// ProviderGoogle is the second sign-in provider (ADR 0040), for a Google account with no GitHub; login is the email.
	ProviderGoogle Provider = "google"
	// ProviderDiscord is the third sign-in provider (ADR 0040), same email-keyed shape as Google.
	ProviderDiscord Provider = "discord"
	// ProviderDev identifies the local-dev session minted by DevLogin, never valid outside a dev-enabled instance.
	ProviderDev Provider = "dev"
)

// AccountStatus controls whether a provider identity may authenticate or use the instance.
type AccountStatus string

const (
	AccountActive   AccountStatus = "active"
	AccountDisabled AccountStatus = "disabled"
	AccountRemoved  AccountStatus = "removed"
)

// User is the persistent account record; login/name/avatar follow the Identity it was created with.
type User struct {
	ID             string        `json:"id"`
	Login          string        `json:"login"`
	Name           string        `json:"name"`
	AvatarURL      string        `json:"avatar_url"`
	FirstLoginDone bool          `json:"first_login_done"`
	AccountStatus  AccountStatus `json:"account_status"`
	// Timezone is the IANA timezone the person's app last reported, empty until it has.
	Timezone  string    `json:"timezone,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// DisplayName and AvatarOverrideURL are the manual override, untouched by UpsertUser's sync, surviving sign-in.
	DisplayName       *string `json:"display_name,omitempty"`
	AvatarOverrideURL *string `json:"avatar_override_url,omitempty"`
}

// MarshalJSON sends an uploaded picture as the link that serves it: the stored data URI runs to megabytes.
func (u User) MarshalJSON() ([]byte, error) {
	type plain User
	out := plain(u)
	if u.AvatarOverrideURL != nil && *u.AvatarOverrideURL != "" {
		link := still.PersonLink(u.ID, *u.AvatarOverrideURL)
		out.AvatarOverrideURL = &link
	}
	return json.Marshal(out)
}

// Passkey is one WebAuthn credential signing its owner in on the one domain (RPID) it was made for.
type Passkey struct {
	ID     string `json:"id"`
	UserID string `json:"-"`
	Name   string `json:"name"`
	RPID   string `json:"rp_id"`
	// Credential is the verifier's record as JSON: public key, sign count, flags; never sent to a client.
	Credential []byte     `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Identity is one provider account a user signs in through (ADR 0040), keyed by the provider's own id since logins rename.
type Identity struct {
	UserID         string    `json:"-"`
	Provider       Provider  `json:"provider"`
	ProviderUserID string    `json:"-"`
	Login          string    `json:"login"`
	Name           string    `json:"name"`
	Username       string    `json:"username"`
	AvatarURL      string    `json:"avatar_url"`
	CreatedAt      time.Time `json:"created_at"`
}

// PublicUsername is GitHub's login or Discord's username, else its name until a Discord sign-in stores one; Google has none.
func PublicUsername(provider Provider, login, name, username string) string {
	if provider == ProviderGitHub {
		return login
	}
	if provider != ProviderDiscord {
		return ""
	}
	if username != "" {
		return username
	}
	return name
}

// InvitationAcceptance is the non-secret invitation detail shown after preview or OAuth authentication.
type InvitationAcceptance struct {
	InvitationID      string                       `json:"invitation_id"`
	InstanceName      string                       `json:"instance_name"`
	InstanceURL       string                       `json:"instance_url"`
	ExpiresAt         time.Time                    `json:"expires_at"`
	Grants            []InvitationGrant            `json:"grants"`
	AuthenticatedUser *InvitationAuthenticatedUser `json:"authenticated_user,omitempty"`
	AcceptanceToken   string                       `json:"acceptance_token,omitempty"`
}

// InvitationGrant mirrors tenancy grant data without importing tenancy into auth.
type InvitationGrant struct {
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
	RoleID        string `json:"role_id"`
	RoleName      string `json:"role_name"`
	// Roles is every role the grant gives; RoleID and RoleName name the first.
	Roles []InvitationRole `json:"roles"`
	// Projects is what the roles let in today, named only after sign-in; the preview never carries them.
	Projects []InvitationProject `json:"projects"`
	Allow    []string            `json:"allow"`
	Deny     []string            `json:"deny"`
}

// InvitationProject is one project a grant's roles let in.
type InvitationProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// InvitationRole is one role an invitation grant gives.
type InvitationRole struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// InvitationAuthenticatedUser is provider identity or an admitted user shown on acceptance.
type InvitationAuthenticatedUser struct {
	ID        string   `json:"id,omitempty"`
	Provider  Provider `json:"provider"`
	Login     string   `json:"login"`
	Name      string   `json:"name"`
	AvatarURL string   `json:"avatar_url"`
}

// ProviderUser is the identity a provider returns: ID is its stable key, Login is what the allowlist matches.
type ProviderUser struct {
	ID        string
	Login     string
	Name      string
	Username  string
	AvatarURL string
}

type OAuthHandoff struct {
	ID             string     `json:"-"`
	InvitationID   string     `json:"-"`
	OAuthStateHash string     `json:"-"`
	AcceptanceHash string     `json:"-"`
	Provider       Provider   `json:"provider"`
	ProviderUserID string     `json:"-"`
	Login          string     `json:"login"`
	Name           string     `json:"name"`
	AvatarURL      string     `json:"avatar_url"`
	ExistingUserID string     `json:"-"`
	AdmittedUserID string     `json:"-"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
}

type OAuthHandoffIdentity struct {
	Provider       Provider
	ProviderUserID string
	Login          string
	Name           string
	AvatarURL      string
	ExistingUserID string
}

// InvitationOAuthStart contains the redirect and state cookie material for an invitation flow.
type InvitationOAuthStart struct {
	URL        string
	State      string
	CookieName string
}

// InvitationIdentity carries the provider identity into atomic invitation redemption.
type InvitationIdentity struct {
	ID             string
	Provider       Provider
	ProviderUserID string
	Login          string
	Name           string
	AvatarURL      string
}

// InvitationAdmission reports the user admitted by an invitation.
type InvitationAdmission struct {
	UserID       string
	Created      bool
	WorkspaceIDs []string
}

// InvitationRedeemResult is the normal session plus the workspaces granted by redemption.
type InvitationRedeemResult struct {
	Token        string   `json:"token"`
	WorkspaceIDs []string `json:"workspace_ids"`
}

// GitHubUser is ProviderUser under its original name.
type GitHubUser = ProviderUser

// Settings is the workspace-level instance configuration; SettingsVersion bumps on instance URL change.
type Settings struct {
	InstanceURL         string
	SettingsVersion     int
	GitHubOAuthClientID string
	// GitHubOAuthClientSecret must never be logged or serialized directly; build response bodies field-by-field instead.
	GitHubOAuthClientSecret string
	// GoogleOAuthClientID/Secret are the optional provider; both empty means no Google button; secret like GitHub's.
	GoogleOAuthClientID      string
	GoogleOAuthClientSecret  string
	DiscordOAuthClientID     string
	DiscordOAuthClientSecret string
}

// Configured reports whether a GitHub OAuth App has been stored via the database bootstrap flow, rather than env vars.
func (s Settings) Configured() bool {
	return s.GitHubOAuthClientID != "" && s.GitHubOAuthClientSecret != ""
}

// OAuthCredentials returns the stored client ID/secret for a sign-in provider; unknown providers yield empty strings.
func (s Settings) OAuthCredentials(p Provider) (clientID, clientSecret string) {
	switch p {
	case ProviderGitHub:
		return s.GitHubOAuthClientID, s.GitHubOAuthClientSecret
	case ProviderGoogle:
		return s.GoogleOAuthClientID, s.GoogleOAuthClientSecret
	case ProviderDiscord:
		return s.DiscordOAuthClientID, s.DiscordOAuthClientSecret
	}
	return "", ""
}

// ProviderConfigured reports whether p's sign-in is offered (ADR 0040); optional providers only gate their login button.
func (s Settings) ProviderConfigured(p Provider) bool {
	id, secret := s.OAuthCredentials(p)
	return id != "" && secret != ""
}

// OnboardingStatus is what GET /api/auth/me returns: the current user plus which wizard, if any, must run first.
type OnboardingStatus struct {
	User                  *User `json:"user"`
	NeedsOwnerWizard      bool  `json:"needs_owner_wizard"`
	NeedsFirstLoginWizard bool  `json:"needs_first_login_wizard"`
	// InstancePermissions are the actions the user holds in at least one workspace, what instance-level areas answer to.
	InstancePermissions []string `json:"instance_permissions"`
	// InstanceOwner is whether the user holds the default workspace's Owner role, the one who writes instance-area rules.
	InstanceOwner bool `json:"instance_owner"`
}

// ConnectionToken is a signed JWT a client imports to learn how to connect; no identity or credentials, not secret.
type ConnectionToken struct {
	Token           string    `json:"token"`
	InstanceURL     string    `json:"instance_url"`
	MCPURL          string    `json:"mcp_url,omitempty"`
	SettingsVersion int       `json:"settings_version"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// ConnectionTokenClaims is a token's decoded payload; MCPURL points the client at the running MCP server.
type ConnectionTokenClaims struct {
	InstanceURL string `json:"instance_url"`
	MCPURL      string `json:"mcp_url,omitempty"`
	Version     int    `json:"version"`
	Iat         int64  `json:"iat"`
	Exp         int64  `json:"exp"`
}

// PersonalAccessToken only stores its hash; the raw value is shown once.
type PersonalAccessToken struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	// ComputerID names the paired computer the token was minted for; empty for a token the user named themselves.
	ComputerID string `json:"computer_id,omitempty"`
	// OAuthClientID names the MCP client a sign-in grant was approved for; empty for a token minted any other way.
	OAuthClientID string `json:"oauth_client_id,omitempty"`
	// AskTools are the MCP tools a call with this token waits on its owner's approval for (ADR 0236).
	AskTools []string `json:"ask_tools"`
	// Toolset narrows the MCP tools a run's token is served, and keeps it off every other endpoint (ADR 0228).
	Toolset mcptool.Toolset `json:"toolset,omitempty"`
	// ProjectIDs hold the token to these projects, refusing it everything outside them; empty reaches every project its
	// person can (ADR 0249).
	ProjectIDs []string `json:"project_ids"`
	// RunComputerID and RunTrailID name the computer and play run a run's own token was minted for (ADR 0257).
	RunComputerID string     `json:"-"`
	RunTrailID    string     `json:"-"`
	ExpiresAt     *time.Time `json:"-"`
	TokenHash     string     `json:"-"`
	RefreshHash   string     `json:"-"`
}

// OAuthClient is an MCP client that registered itself to ask for sign-in grants; a public client, holding no secret.
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// LoginMatch is one GitHub login suggestion for the allowlist typeahead (ADR 0040); only GitHub exposes a user-search API.
type LoginMatch struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

// SetupPass is the short-lived bearer a correct setup code unlocks for first run.
type SetupPass struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PublicAddress is this server's address per IP family as the internet sees it; an unreachable family is "".
type PublicAddress struct {
	IPv4 string `json:"ipv4"`
	IPv6 string `json:"ipv6"`
}

// SessionClient is the kind of device a session belongs to; it picks the sliding-expiry window.
type SessionClient string

const (
	ClientBrowser SessionClient = "browser"
	ClientDesktop SessionClient = "desktop"
	ClientPhone   SessionClient = "phone"
)

// Session is one signed-in device (ADR 0083); only the token's hash is stored, and deleting the row signs it out.
type Session struct {
	ID           string        `json:"id"`
	UserID       string        `json:"user_id"`
	Client       SessionClient `json:"client"`
	Platform     string        `json:"platform"`
	Label        string        `json:"label"`
	IP           string        `json:"ip"`
	CreatedAt    time.Time     `json:"created_at"`
	LastActiveAt time.Time     `json:"last_active_at"`
	ExpiresAt    time.Time     `json:"expires_at"`
	// Current marks the session the listing request itself came in on.
	Current   bool   `json:"current"`
	TokenHash string `json:"-"`
	// SSO marks a session started through single sign-on, which turning SSO-only on keeps.
	SSO bool `json:"-"`
}

// ConnectCode is what the Devices page shows a phone: the code as XXXX-XXXX-XXXX and the instance URL the QR link names.
type ConnectCode struct {
	Code      string    `json:"code"`
	Host      string    `json:"host"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ConnectDevice is what a phone says about itself in the exchange; the model becomes the session's label.
type ConnectDevice struct {
	Model      string `json:"model"`
	OS         string `json:"os"`
	AppVersion string `json:"app_version"`
}

// Device is what a sign-in knows about the thing signing in: parsed from the user agent, or reported by an app.
type Device struct {
	Client   SessionClient
	Platform string
	Label    string
	IP       string
	// SSO is set when the sign-in went through single sign-on.
	SSO bool
}

// GitHubGrant is what GitHub's token endpoint answers: a user token, and its refresh token when the App's tokens expire.
type GitHubGrant struct {
	AccessToken      string
	RefreshToken     string
	ExpiresIn        time.Duration
	RefreshExpiresIn time.Duration
}

// GitHubLink is a person's own GitHub user token (ADR 0147): what lists the repositories they can open where the App
// is installed. A zero ExpiresAt never expires; NeedsReconnect is a refresh GitHub refused, its tokens already gone.
type GitHubLink struct {
	UserID           string
	AccessToken      string
	RefreshToken     string
	ExpiresAt        time.Time
	RefreshExpiresAt time.Time
	NeedsReconnect   bool
	ConnectedAt      time.Time
}

// GitHubLinkState is how a person's GitHub link stands, what Settings and the project wizard show.
type GitHubLinkState string

const (
	GitHubLinkConnected GitHubLinkState = "connected"
	GitHubLinkReconnect GitHubLinkState = "reconnect"
	GitHubLinkNone      GitHubLinkState = "none"
)

// GitHubLinkStatus is a person's GitHub link without its tokens.
type GitHubLinkStatus struct {
	State GitHubLinkState `json:"state"`
	// Login is the GitHub account the link reads as, from the person's GitHub sign-in identity.
	Login       string     `json:"login,omitempty"`
	ConnectedAt *time.Time `json:"connected_at,omitempty"`
}
