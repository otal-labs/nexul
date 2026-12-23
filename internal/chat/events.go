package chat

import (
	"encoding/json"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Topics published by the chat domain.
const (
	TopicConversationCreated = "chat.conversation.created"
	TopicConversationUpdated = "chat.conversation.updated"
	TopicConversationDeleted = "chat.conversation.deleted"
	// TopicConversationMembersChanged is a private channel's members changing, or a channel switching private or public.
	TopicConversationMembersChanged = "chat.conversation.members_changed"
	TopicMessageCreated             = "chat.message.created"
	TopicMessageUpdated             = "chat.message.updated"
	TopicMessageDeleted             = "chat.message.deleted"
	// TopicMessageReactionsChanged is its own topic so a reaction never reads as an edit to a consumer of updated.
	TopicMessageReactionsChanged = "chat.message.reactions_changed"
	// TopicBotMessagePosted is a post through a bot's URL, beside its chat.message.created, so automations can follow bots alone.
	TopicBotMessagePosted = "chat.bot_message.posted"
	// TopicScheduledMessageChanged is a scheduled message saved, sent, or cancelled; it reaches only its author.
	TopicScheduledMessageChanged = "chat.scheduled_message.changed"
	// TopicConversationRead is ephemeral: a person read a conversation, so their other tabs and phone drop its badge. It
	// happens for every message each reader sees, so it goes straight to the bus and is never stored.
	TopicConversationRead = "chat.conversation.read"
)

// Topics returns every topic the chat domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicConversationCreated, Payload: ConversationCreatedEvent{}},
		{Name: TopicConversationUpdated, Payload: ConversationUpdatedEvent{}},
		{Name: TopicConversationDeleted, Payload: ConversationDeletedEvent{}},
		{Name: TopicConversationMembersChanged, Payload: ConversationMembersChangedEvent{}},
		{Name: TopicMessageCreated, Payload: MessageCreatedEvent{}},
		{Name: TopicMessageUpdated, Payload: MessageUpdatedEvent{}},
		{Name: TopicMessageDeleted, Payload: MessageDeletedEvent{}},
		{Name: TopicMessageReactionsChanged, Payload: MessageReactionsChangedEvent{}},
		{Name: TopicBotMessagePosted, Payload: BotMessagePostedEvent{}},
		{Name: TopicScheduledMessageChanged, Payload: ScheduledMessageChangedEvent{}},
		{Name: TopicConversationRead, Payload: ConversationReadEvent{}, Description: "A person read a conversation up to its newest message. It reaches that person's own open apps alone; integrations and automations never receive it."},
	}
}

// MessageReactionsChangedEvent is one person adding or removing one emoji, a delta so concurrent reactions never overwrite each other.
type MessageReactionsChangedEvent struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	UserID         string `json:"user_id" jsonschema:"The person who added or removed the reaction."`
	Emoji          string `json:"emoji" jsonschema:"The emoji itself, such as 👍."`
	Reacted        bool   `json:"reacted" jsonschema:"True when the reaction was added, false when it was removed."`
	MembersOnly    bool   `json:"members_only,omitempty" jsonschema:"Set on a DM or private channel's message, which is never delivered to integrations or automations."`
}

// ConversationCreatedEvent field names are part of the published contract (ADR 0044) and are additive-only.
type ConversationCreatedEvent struct {
	Conversation Conversation `json:"conversation"`
	MembersOnly  bool         `json:"members_only,omitempty" jsonschema:"Set on a DM's or a private channel's creation, which is never delivered to integrations or automations."`
}

// ConversationUpdatedEvent is the payload for chat.conversation.updated: a channel's new name beside the one it replaced.
type ConversationUpdatedEvent struct {
	ConversationID string `json:"conversation_id"`
	WorkspaceID    string `json:"workspace_id"`
	Kind           Kind   `json:"kind" enum:"channel,voice_channel"`
	Name           string `json:"name"`
	PreviousName   string `json:"previous_name"`
	ActorID        string `json:"actor_id,omitempty"`
	MembersOnly    bool   `json:"members_only,omitempty" jsonschema:"Set on a private channel's event, which is never delivered to integrations or automations."`
}

// ConversationDeletedEvent names what chat.conversation.deleted removed, since nothing is left to fetch.
type ConversationDeletedEvent struct {
	ConversationID string `json:"conversation_id"`
	WorkspaceID    string `json:"workspace_id"`
	Kind           Kind   `json:"kind" enum:"channel,voice_channel"`
	Name           string `json:"name"`
	ActorID        string `json:"actor_id,omitempty"`
	// Private and MemberIDs say who could read a private channel, so its deletion reaches only them and the Owner.
	Private     bool     `json:"private,omitempty"`
	MemberIDs   []string `json:"member_ids,omitempty"`
	MembersOnly bool     `json:"members_only,omitempty" jsonschema:"Set on a private channel's event, which is never delivered to integrations or automations."`
}

// ConversationMembersChangedEvent carries ids only; a switch to private names everyone not kept as removed.
type ConversationMembersChangedEvent struct {
	ConversationID string   `json:"conversation_id"`
	WorkspaceID    string   `json:"workspace_id"`
	Private        bool     `json:"private"`
	AddedUserIDs   []string `json:"added_user_ids"`
	RemovedUserIDs []string `json:"removed_user_ids"`
	ActorID        string   `json:"actor_id,omitempty"`
	MembersOnly    bool     `json:"members_only,omitempty" jsonschema:"Set on a private channel's change, a switch to private included, which is never delivered to integrations or automations."`
}

// MessageCreatedEvent is the payload for chat.message.created.
type MessageCreatedEvent struct {
	Message     Message `json:"message" jsonschema:"The message as chat stores it. Its attachment_id is set only on a note: an Agent message on a ticket's thread, posted on the author_id person's behalf, whose markdown file is that attachment of the conversation. Its handoffs are set only on an Agent reply that handed work to other agents: each one's id, driver, model, title, prompt, state (running, done, failed, interrupted or left_running), final reply and steps. A message with author_kind bot has the bot's id as author_id, the name it showed as author_name, the bot's own name as via when the post overrode it, as author_avatar_url the sender's avatar_url or else a path on this instance to the bot's current avatar, and its embeds as the sender posted them less their color. A message with via email arrived by mail, a person's reply by email or a bot's post of mail sent to its address, its text fenced in the body, and is never delivered to automations."`
	MembersOnly bool    `json:"members_only,omitempty" jsonschema:"Set on a DM or private channel's message, which is never delivered to integrations or automations."`
	WorkspaceID string  `json:"workspace_id" jsonschema:"The workspace of the message's conversation."`
	Queue       bool    `json:"queue,omitempty" jsonschema:"Set when the author sent it to wait behind the Agent's turn under way instead of steering into that turn."`
	ComputerID  string  `json:"computer_id,omitempty" jsonschema:"The author's computer the @Agent turn the message starts runs on, when they picked one."`
	AskID       string  `json:"ask_id,omitempty" jsonschema:"Set on the request a member posts by agreeing to another member's agent's question: that question's message id."`
}

// MessageUpdatedEvent is the payload for chat.message.updated: Message reflects the post-edit state.
type MessageUpdatedEvent struct {
	Message     Message `json:"message" jsonschema:"The message after the change: an edited body, a note whose markdown file changed, a ticket made from it in ticket_id, or a doc comment resolved or reopened; the last three move its updated_at and leave its body as it was."`
	MembersOnly bool    `json:"members_only,omitempty" jsonschema:"Set on a DM or private channel's message, which is never delivered to integrations or automations."`
	// MentionedHandles lets a consumer tell only the people an edit adds; Message.Mentions names everyone.
	MentionedHandles []string `json:"mentioned_handles,omitempty" jsonschema:"People an edit newly @-mentions, by login as written."`
}

// MessageDeletedEvent's body is already cleared (soft delete), so consumers get identity + timing only.
type MessageDeletedEvent struct {
	ConversationID string    `json:"conversation_id"`
	MessageID      string    `json:"message_id"`
	DeletedAt      time.Time `json:"deleted_at"`
	MembersOnly    bool      `json:"members_only,omitempty" jsonschema:"Set on a DM or private channel's message, which is never delivered to integrations or automations."`
	WorkspaceID    string    `json:"workspace_id" jsonschema:"The workspace of the message's conversation."`
}

// BotMessagePostedEvent is the payload for chat.bot_message.posted; it never carries the bot's URL or token.
type BotMessagePostedEvent struct {
	WorkspaceID    string          `json:"workspace_id" jsonschema:"The workspace of the bot's conversation."`
	ConversationID string          `json:"conversation_id"`
	MessageID      string          `json:"message_id"`
	BotID          string          `json:"bot_id"`
	BotName        string          `json:"bot_name" jsonschema:"The bot's own name, whatever name the post showed."`
	AuthorName     string          `json:"author_name" jsonschema:"The name the message showed: the post's username, or else the bot's name."`
	Content        string          `json:"content" jsonschema:"The post's text, empty when it carried only embeds."`
	Embeds         json.RawMessage `json:"embeds,omitempty" type:"array" jsonschema:"The post's embeds as the sender posted them less their color; absent when it carried none."`
	PostedAt       time.Time       `json:"posted_at"`
	MembersOnly    bool            `json:"members_only,omitempty" jsonschema:"Set on a post to a DM or private channel, which is never delivered to integrations or automations."`
}

// ScheduledMessageChangedEvent names a scheduled message without its text, which is its author's alone until it posts.
type ScheduledMessageChangedEvent struct {
	ID             string `json:"id" jsonschema:"The scheduled message."`
	ConversationID string `json:"conversation_id"`
	WorkspaceID    string `json:"workspace_id" jsonschema:"The workspace of the conversation it posts in."`
	UserID         string `json:"user_id" jsonschema:"Its author, the only person who sees it before it posts."`
	Removed        bool   `json:"removed,omitempty" jsonschema:"Set when it is gone: cancelled, sent for the last time, or dropped because its author can no longer post there."`
	MembersOnly    bool   `json:"members_only" jsonschema:"Always set: a scheduled message is never delivered to integrations or automations."`
}

// ConversationReadEvent is the payload for chat.conversation.read.
type ConversationReadEvent struct {
	UserID         string `json:"user_id" jsonschema:"The person who read it, the only one it reaches."`
	ConversationID string `json:"conversation_id"`
	MembersOnly    bool   `json:"members_only" jsonschema:"Always true: what a person has read is never delivered to integrations or automations."`
}
