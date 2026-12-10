package auth

import (
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

const (
	TopicAccountAdmitted    = "account.admitted"
	TopicAccountDisabled    = "account.disabled"
	TopicAccountReactivated = "account.reactivated"
	TopicAccountRemoved     = "account.removed"
	TopicAccountRestored    = "account.restored"
	TopicProfileUpdated     = "account.profile_updated"
	TopicTokenMinted        = "personal_access_token.minted"
	TopicTokenRevoked       = "personal_access_token.revoked"
	TopicSessionCreated     = "session.created"
	TopicSessionRevoked     = "session.revoked"
	TopicIdentityLinked     = "identity.linked"
	TopicIdentityUnlinked   = "identity.unlinked"
	TopicGitHubLinkChanged  = "github_link.changed"
	TopicPasskeyAdded       = "passkey.added"
	TopicPasskeyRemoved     = "passkey.removed"
	TopicApprovalRequested  = "approval.requested"
	TopicApprovalDecided    = "approval.decided"
)

// ApprovalEvent is the payload for both approval topics; it never carries the call's arguments, which hold bodies and secrets.
type ApprovalEvent struct {
	ApprovalID string         `json:"approval_id"`
	UserID     string         `json:"user_id"`
	TokenID    string         `json:"token_id"`
	TokenName  string         `json:"token_name"`
	Tool       string         `json:"tool"`
	Status     ApprovalStatus `json:"status" enum:"pending,approved,denied" jsonschema:"pending when asked; approved or denied once its owner answers."`
	// First marks the ask that found its token with nothing else waiting: the one its owner is told about.
	First bool `json:"first,omitempty" jsonschema:"On approval.requested, true when the token had no other call waiting, so its owner is notified once per wait."`
}

func approvalRequested(a Approval, first bool) eventbus.OutboxEvent {
	ev := approvalEvent(TopicApprovalRequested, a)
	p := ev.Payload.(ApprovalEvent)
	p.First = first
	ev.Payload = p
	return ev
}

func approvalEvent(topic string, a Approval) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: ApprovalEvent{
		ApprovalID: a.ID, UserID: a.UserID, TokenID: a.TokenID, TokenName: a.TokenName, Tool: a.Tool, Status: a.Status,
	}}
}

// GitHubLinkEvent is a person's GitHub link being made, needing a reconnect, or forgotten; it never carries a token.
type GitHubLinkEvent struct {
	UserID string          `json:"user_id"`
	State  GitHubLinkState `json:"state" enum:"connected,reconnect,none" jsonschema:"What the link is now: connected lists the person's repositories, reconnect needs them to connect GitHub again, none is no link."`
}

func githubLinkEvent(userID string, state GitHubLinkState) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicGitHubLinkChanged, Payload: GitHubLinkEvent{UserID: userID, State: state}}
}

// IdentityChangedEvent is the payload for both identity topics; it never carries the provider's own user id.
type IdentityChangedEvent struct {
	UserID   string   `json:"user_id"`
	Provider Provider `json:"provider"`
	Login    string   `json:"login"`
}

// PasskeyChangedEvent is the payload for both passkey topics; it never carries the credential or its public key.
type PasskeyChangedEvent struct {
	UserID    string `json:"user_id"`
	PasskeyID string `json:"passkey_id"`
	Name      string `json:"name"`
}

// AccountLifecycleEvent is the durable payload for account state changes.
type AccountLifecycleEvent struct {
	AccountID string `json:"account_id"`
	ActorID   string `json:"actor_id,omitempty"`
}

// TokenChangedEvent is the payload for both token topics; it never carries the token or its hash.
type TokenChangedEvent struct {
	TokenID    string `json:"token_id"`
	UserID     string `json:"user_id"`
	Name       string `json:"name"`
	ComputerID string `json:"computer_id,omitempty"`
	// Toolset is set on a play run's narrowed token (ADR 0228).
	Toolset mcptool.Toolset `json:"toolset,omitempty" enum:"full,read_only,tickets_docs"`
}

// SessionChangedEvent is the payload for both session topics; it never carries the token or its hash.
type SessionChangedEvent struct {
	SessionID string        `json:"session_id"`
	UserID    string        `json:"user_id"`
	Client    SessionClient `json:"client" enum:"browser,desktop,phone"`
	Platform  string        `json:"platform"`
	Label     string        `json:"label"`
}

// Topics lists account, personal access token, session and identity lifecycle events for the event catalog.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicAccountAdmitted, Payload: AccountLifecycleEvent{}},
		{Name: TopicAccountDisabled, Payload: AccountLifecycleEvent{}},
		{Name: TopicAccountReactivated, Payload: AccountLifecycleEvent{}},
		{Name: TopicAccountRemoved, Payload: AccountLifecycleEvent{}},
		{Name: TopicAccountRestored, Payload: AccountLifecycleEvent{}},
		{Name: TopicProfileUpdated, Payload: AccountLifecycleEvent{}},
		{Name: TopicTokenMinted, Payload: TokenChangedEvent{}},
		{Name: TopicTokenRevoked, Payload: TokenChangedEvent{}},
		{Name: TopicSessionCreated, Payload: SessionChangedEvent{}},
		{Name: TopicSessionRevoked, Payload: SessionChangedEvent{}},
		{Name: TopicIdentityLinked, Payload: IdentityChangedEvent{}},
		{Name: TopicIdentityUnlinked, Payload: IdentityChangedEvent{}},
		{Name: TopicGitHubLinkChanged, Payload: GitHubLinkEvent{}},
		{Name: TopicPasskeyAdded, Payload: PasskeyChangedEvent{}},
		{Name: TopicPasskeyRemoved, Payload: PasskeyChangedEvent{}},
		{Name: TopicApprovalRequested, Payload: ApprovalEvent{}},
		{Name: TopicApprovalDecided, Payload: ApprovalEvent{}},
	}
}
