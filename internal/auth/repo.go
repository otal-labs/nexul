package auth

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// IdentityStore persists the provider accounts a user signs in with; every write is user-scoped.
type IdentityStore interface {
	// UpsertUser syncs a known identity (and the user's profile when it is their first) or creates the user with it.
	UpsertUser(ctx context.Context, id *Identity) (*User, bool, error)
	CreateFirstUser(ctx context.Context, id *Identity, events ...eventbus.OutboxEvent) (*User, error)
	GetUserByProvider(ctx context.Context, provider Provider, providerUserID string) (*User, error)
	ListIdentities(ctx context.Context, userID string) ([]Identity, error)
	// ListIdentityProviders is every user's linked providers with their usernames by user id, in the order they were linked.
	ListIdentityProviders(ctx context.Context) (map[string][]Identity, error)
	// LinkIdentity attaches one more provider account; ErrConflict when it belongs to anyone already.
	LinkIdentity(ctx context.Context, id *Identity, events ...eventbus.OutboxEvent) error
	// UnlinkIdentity detaches a provider account; ErrConflict for the user's last one, so nobody locks themselves out.
	UnlinkIdentity(ctx context.Context, userID string, provider Provider, events ...eventbus.OutboxEvent) error
}

// UserStore persists user records.
type UserStore interface {
	IdentityStore
	GetUserByID(ctx context.Context, id string) (*User, error)
	// GetUserPicture is the uploaded picture as a data URI, empty when they have none; no other read carries it.
	GetUserPicture(ctx context.Context, id string) (string, error)
	// GetUserByLogin looks up a user by login (ErrNotFound if none); tenancy checks if a login already has a User.
	GetUserByLogin(ctx context.Context, login string) (*User, error)
	ListUsers(ctx context.Context) ([]*User, error)
	// ListActiveOwnerIDs is every active account holding a workspace's Owner role; empty until the owner wizard ran.
	ListActiveOwnerIDs(ctx context.Context) ([]string, error)
	SetAccountStatus(ctx context.Context, id string, status AccountStatus, events ...eventbus.OutboxEvent) error
	CountUsers(ctx context.Context) (int, error)
	MarkFirstLoginDone(ctx context.Context, id string) error
	// SetProfileOverride sets the caller's name and uploaded picture (its data URI); nil clears to provider-sourced; UpsertUser never calls this.
	SetProfileOverride(ctx context.Context, id string, displayName, avatarOverrideURL *string, events ...eventbus.OutboxEvent) error
	// SetDisplayName sets the caller's name and leaves their picture as it is stored.
	SetDisplayName(ctx context.Context, id string, displayName *string, events ...eventbus.OutboxEvent) error
	// SetTimezone records the IANA timezone the person's app reported.
	SetTimezone(ctx context.Context, id, timezone string) error
}

type OAuthHandoffStore interface {
	StartOAuthHandoff(ctx context.Context, handoff *OAuthHandoff) error
	CompleteOAuthCallback(ctx context.Context, oauthStateHash, acceptanceHash string, identity OAuthHandoffIdentity, expiresAt, now time.Time) (*OAuthHandoff, error)
	GetOAuthHandoffByAcceptanceHash(ctx context.Context, acceptanceHash string, now time.Time) (*OAuthHandoff, error)
	CompleteOAuthRedemption(ctx context.Context, acceptanceHash, admittedUserID string, now time.Time) error
}

// InvitationGate is the auth-side slice of invitation storage. Raw credentials are hashed before they cross this seam.
type InvitationGate interface {
	GetInvitationByToken(ctx context.Context, rawToken string, now time.Time) (*InvitationAcceptance, error)
	GetInvitationByAcceptance(ctx context.Context, acceptanceHash string, now time.Time) (*InvitationAcceptance, error)
	RedeemInvitation(ctx context.Context, acceptanceHash string, identity InvitationIdentity, now time.Time, events ...eventbus.OutboxEvent) (InvitationAdmission, error)
}

// DefaultWorkspaceBinder is tenancy's slice the Owner Wizard needs (ADR 0017) to bind its user to the default workspace.
type DefaultWorkspaceBinder interface {
	BindDefaultWorkspaceOwner(ctx context.Context, userID string) error
}

// ConnectorAppSeeder is connectors' app-config write (ADR 0017); Bootstrap seeds github's registration before Settings.
type ConnectorAppSeeder interface {
	SeedGitHubApp(ctx context.Context, clientID, clientSecret, appSlug string) error
}

// PendingInviteResolver is tenancy's pending-invite resolution (ADR 0017), called the moment a new User row is created.
type PendingInviteResolver interface {
	ResolvePendingInvites(ctx context.Context, login, userID string) error
}

// AllowlistStore persists the sign-in allowlist (ADR 0040): usernames or emails, lowercased by the caller.
type AllowlistStore interface {
	Add(ctx context.Context, login string) error
	Remove(ctx context.Context, login string) error
	Contains(ctx context.Context, login string) (bool, error)
	List(ctx context.Context) ([]string, error)
}

// SettingsStore persists instance settings; Set bumps the version so tokens regenerate; SetGitHubOAuth doesn't.
type SettingsStore interface {
	Get(ctx context.Context) (Settings, error)
	Set(ctx context.Context, instanceURL string, evts ...eventbus.OutboxEvent) (Settings, error)
	SetGitHubOAuth(ctx context.Context, clientID, clientSecret string) (Settings, error)
	// SetProviderOAuth persists sign-in credentials; both empty disables it; same no-version-bump rule as SetGitHubOAuth.
	SetProviderOAuth(ctx context.Context, provider Provider, clientID, clientSecret string, evts ...eventbus.OutboxEvent) (Settings, error)
}

// SetupCodeStore keeps the setup code's hash; Replace leaves exactly the one code, Clear leaves none.
type SetupCodeStore interface {
	ReplaceSetupCode(ctx context.Context, hash string, createdAt, expiresAt time.Time) error
	SetupCodeValid(ctx context.Context, hash string, now time.Time) (bool, error)
	ClearSetupCodes(ctx context.Context) error
}

// ConnectCodeStore keeps connect code hashes; Replace leaves the user exactly one code, Consume deletes it and names its user.
type ConnectCodeStore interface {
	// sessionID is the session the code is made on, whose sign-out ends it: ErrUnauthorized once it has. "" is a code no device made. sso marks one made on a
	// single sign-on session, whose phone session counts as one too.
	ReplaceConnectCode(ctx context.Context, userID, hash, sessionID string, sso bool, createdAt, expiresAt time.Time) error
	// ConsumeConnectCode returns the code's user and its sso mark, and deletes it; a missing or expired code is ErrNotFound.
	ConsumeConnectCode(ctx context.Context, hash string, now time.Time) (string, bool, error)
}

// PATStore persists PATs; only the hash reaches the store; Revoke is user-scoped, a repeat is ErrNotFound.
type PATStore interface {
	Create(ctx context.Context, pat *PersonalAccessToken, evts ...eventbus.OutboxEvent) error
	GetByHash(ctx context.Context, hash string) (*PersonalAccessToken, error)
	ListByUser(ctx context.Context, userID string) ([]PersonalAccessToken, error)
	// ListActiveRun returns every unrevoked token minted for one run (MintRunPAT), whoever's it is.
	ListActiveRun(ctx context.Context) ([]PersonalAccessToken, error)
	// RunOnThread is whether a play run with an unrevoked token of its own goes on that thread of the computer.
	RunOnThread(ctx context.Context, computerID, thread string) (bool, error)
	Revoke(ctx context.Context, id, userID string, evts ...eventbus.OutboxEvent) error
	TouchLastUsed(ctx context.Context, id string) error
	// GetActiveForComputer returns the computer's unrevoked token, or ErrNotFound.
	GetActiveForComputer(ctx context.Context, userID, computerID string) (*PersonalAccessToken, error)
	// RotateByRefresh swaps an unrevoked grant's token and refresh hashes for next's, keeping the old refresh hash as its
	// previous one; a grant whose access token expired before expiresAfter is ErrNotFound, as is a missing one or a closed
	// account's. The account is part of the swap: read after it, a fault would lose the client the tokens it now needs.
	RotateByRefresh(ctx context.Context, oldRefreshHash, clientID string, expiresAfter time.Time, next PersonalAccessToken) (*PersonalAccessToken, error)
	// GetByPreviousRefresh returns the unrevoked grant that last rotated away from this refresh hash, or ErrNotFound.
	GetByPreviousRefresh(ctx context.Context, hash string) (*PersonalAccessToken, error)
	// GetNewestForComputer returns the computer's newest token, revoked or not, or ErrNotFound.
	GetNewestForComputer(ctx context.Context, userID, computerID string) (*PersonalAccessToken, error)
	// RunAskTools returns the ask-first tools a new run of userID takes: every list but a run token's own, from the
	// unrevoked tokens and each computer's newest one.
	RunAskTools(ctx context.Context, userID string) ([]string, error)
	// SetAskTools replaces an unrevoked token's ask-first tools; another user's or a revoked token is ErrNotFound.
	SetAskTools(ctx context.Context, id, userID string, tools []string, evts ...eventbus.OutboxEvent) error
	// SetProjects replaces an unrevoked token's projects; another user's or a revoked token is ErrNotFound.
	SetProjects(ctx context.Context, id, userID string, projectIDs []string, evts ...eventbus.OutboxEvent) error
}

// AskResult is what asking for an approval did.
type AskResult int

const (
	// AskOpen opened an approval or found the call's open one.
	AskOpen AskResult = iota
	// AskExpired found the call's open approval had run out of time, and opened none.
	AskExpired
	// AskFull found the token at its cap of waiting approvals, and opened none.
	AskFull
)

// ApprovalStore keeps the approvals gated calls wait on (ADR 0236); every state change is one conditional write.
type ApprovalStore interface {
	// Ask returns the open approval for a's token, tool and arguments, opening a with event's outbox row when none is,
	// event told whether the token had none other waiting; nothing is opened when the open one had just run out of time
	// (AskExpired) or the token already has max waiting (AskFull).
	Ask(ctx context.Context, a Approval, now time.Time, max int, event func(first bool) eventbus.OutboxEvent) (*Approval, AskResult, error)
	// Use marks one approved, unexpired approval of exactly this call used, and reports whether there was one.
	Use(ctx context.Context, tokenID, tool, argumentsHash string, now time.Time) (bool, error)
	// TakeDenied marks one denied approval of exactly this call told and returns its reason; false when none is untold.
	TakeDenied(ctx context.Context, tokenID, tool, argumentsHash string, now time.Time) (reason string, found bool, err error)
	Get(ctx context.Context, id string) (*Approval, error)
	// Decide moves userID's pending, unexpired approval to status, writing evts; false when it was not pending.
	Decide(ctx context.Context, id, userID string, status ApprovalStatus, reason string, now, useBy time.Time, evts ...eventbus.OutboxEvent) (bool, error)
	// DenyWaiting denies every one of userID's approvals of tokenID still waiting, writing one event per approval, and
	// returns how many it denied.
	DenyWaiting(ctx context.Context, tokenID, userID, reason string, now time.Time, event func(Approval) eventbus.OutboxEvent) (int, error)
	// List pages userID's approvals newest first, only the ones still waiting with waitingOnly, and counts them.
	List(ctx context.Context, userID, tokenID string, waitingOnly bool, now time.Time, w paging.Window) ([]Approval, int, error)
}

// OAuthClientStore keeps the MCP clients that registered themselves.
type OAuthClientStore interface {
	CreateOAuthClient(ctx context.Context, c OAuthClient) error
	GetOAuthClient(ctx context.Context, id string) (*OAuthClient, error)
	// DeleteUngrantedOAuthClients drops the clients registered before the cutoff that no grant names.
	DeleteUngrantedOAuthClients(ctx context.Context, before time.Time) error
}

// SessionStore persists sessions; only the hash reaches the store; deletes are user-scoped so nobody signs out another's device.
type SessionStore interface {
	CreateSession(ctx context.Context, s *Session, evts ...eventbus.OutboxEvent) error
	GetSessionByHash(ctx context.Context, hash string) (*Session, error)
	ListSessionsByUser(ctx context.Context, userID string) ([]Session, error)
	DeleteSession(ctx context.Context, id, userID string, evts ...eventbus.OutboxEvent) error
	DeleteOtherSessions(ctx context.Context, userID, keepID string, evts ...eventbus.OutboxEvent) error
	TouchSession(ctx context.Context, id string, lastActive time.Time, ip string, expiresAt time.Time) error
	DeleteExpiredSessions(ctx context.Context, userID string, now time.Time) error
	SetSessionPushToken(ctx context.Context, id, userID, token string) error
	// LastActiveByUser is each user's latest last-active time across their sessions.
	LastActiveByUser(ctx context.Context) (map[string]time.Time, error)
}

// PasskeyStore persists passkeys; rename and delete are user-scoped so nobody touches another person's.
type PasskeyStore interface {
	// InsertPasskey is ErrConflict when the credential id is stored already.
	InsertPasskey(ctx context.Context, p *Passkey, events ...eventbus.OutboxEvent) error
	GetPasskey(ctx context.Context, id string) (*Passkey, error)
	ListPasskeys(ctx context.Context, userID string) ([]Passkey, error)
	UpdatePasskeyUse(ctx context.Context, id string, credential []byte, usedAt time.Time) error
	RenamePasskey(ctx context.Context, userID, id, name string, evts ...eventbus.OutboxEvent) error
	DeletePasskey(ctx context.Context, userID, id string, events ...eventbus.OutboxEvent) error
}

// GitHubLinkStore keeps each person's GitHub link, its tokens encrypted at rest.
type GitHubLinkStore interface {
	// GetGitHubLink returns ErrNotFound for a person who never connected GitHub.
	GetGitHubLink(ctx context.Context, userID string) (GitHubLink, error)
	SaveGitHubLink(ctx context.Context, l GitHubLink, events ...eventbus.OutboxEvent) error
	// DeleteGitHubLink is a no-op for a person with no link.
	DeleteGitHubLink(ctx context.Context, userID string, events ...eventbus.OutboxEvent) error
}
