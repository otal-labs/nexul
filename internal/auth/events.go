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
	// TopicTokenUpdated is a token asked to check first before other tools, or held to other projects.
	TopicTokenUpdated      = "personal_access_token.updated"
	TopicSessionCreated    = "session.created"
	TopicSessionRevoked    = "session.revoked"
	TopicIdentityLinked    = "identity.linked"
	TopicIdentityUnlinked  = "identity.unlinked"
	TopicGitHubLinkChanged = "github_link.changed"
	TopicPasskeyAdded      = "passkey.added"
	TopicPasskeyRemoved    = "passkey.removed"
	TopicPasskeyRenamed    = "passkey.renamed"
	TopicApprovalRequested = "approval.requested"
	TopicApprovalDecided   = "approval.decided"

	// TopicSettingsChanged is the instance's address, or a sign-in provider's app, saved.
	TopicSettingsChanged = "instance.settings_changed"

	TopicAccessReviewSignedOff       = "access_review.signed_off"
	TopicAccessReviewReminderChanged = "access_review.reminder_changed"
	TopicAccessReviewDue             = "access_review.due"
)

// SettingsChangedEvent says which setting was saved and holds none of it.
type SettingsChangedEvent struct {
	Setting string `json:"setting" enum:"address,github,google,discord" jsonschema:"The instance's own address, or the sign-in provider whose app was set or removed."`
}

func settingsChanged(setting string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSettingsChanged, Payload: SettingsChangedEvent{Setting: setting}}
}

// AccessReviewSignedOffEvent names an access review's sign-off and the Owner who made it.
type AccessReviewSignedOffEvent struct {
	SignOffID string `json:"sign_off_id"`
	UserID    string `json:"user_id"`
}

// AccessReviewReminderChangedEvent says whether Owners are now reminded each month.
type AccessReviewReminderChangedEvent struct {
	On bool `json:"on"`
}

// AccessReviewDueEvent names the month whose access review is due.
type AccessReviewDueEvent struct {
	Month string `json:"month" jsonschema:"The month, such as 2027-01."`
}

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

// PasskeyChangedEvent is the payload for every passkey topic; it never carries the credential or its public key.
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

// TokenChangedEvent is the payload for every token topic; it never carries the token or its hash.
type TokenChangedEvent struct {
	TokenID    string `json:"token_id"`
	UserID     string `json:"user_id"`
	Name       string `json:"name"`
	ComputerID string `json:"computer_id,omitempty"`
	// Toolset is set on a play run's narrowed token (ADR 0228).
	Toolset mcptool.Toolset `json:"toolset,omitempty" enum:"full,read_only,tickets_docs"`
	// WritesMemories is set on a play run's token that may write memories (ADR 0340).
	WritesMemories bool `json:"writes_memories,omitempty"`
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
		{Name: TopicTokenUpdated, Payload: TokenChangedEvent{}, Description: "The tools a token asks its owner before, or the projects it is held to, were changed; the event names neither."},
		{Name: TopicSettingsChanged, Payload: SettingsChangedEvent{}, Description: "The instance was given another address, or the app of a sign-in provider was set or removed."},
		{Name: TopicSessionCreated, Payload: SessionChangedEvent{}},
		{Name: TopicSessionRevoked, Payload: SessionChangedEvent{}},
		{Name: TopicIdentityLinked, Payload: IdentityChangedEvent{}},
		{Name: TopicIdentityUnlinked, Payload: IdentityChangedEvent{}},
		{Name: TopicGitHubLinkChanged, Payload: GitHubLinkEvent{}},
		{Name: TopicPasskeyAdded, Payload: PasskeyChangedEvent{}},
		{Name: TopicPasskeyRemoved, Payload: PasskeyChangedEvent{}},
		{Name: TopicPasskeyRenamed, Payload: PasskeyChangedEvent{}, Description: "A person gave one of their passkeys another name."},
		{Name: TopicApprovalRequested, Payload: ApprovalEvent{}},
		{Name: TopicApprovalDecided, Payload: ApprovalEvent{}},
		{Name: TopicAccessReviewSignedOff, Payload: AccessReviewSignedOffEvent{}, Description: "An Owner signed off an access review."},
		{Name: TopicAccessReviewReminderChanged, Payload: AccessReviewReminderChangedEvent{}, Description: "An Owner turned the monthly access review reminder on or off."},
		{Name: TopicAccessReviewDue, Payload: AccessReviewDueEvent{}, Description: "A month started with the access review reminder on; sent once a month."},
	}
}
