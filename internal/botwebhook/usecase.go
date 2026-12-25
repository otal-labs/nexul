package botwebhook

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Gate is the workspace permission check every use-case passes for its own botwebhook action.
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
}

// Conversations reads a conversation as the actor on ctx through chat's read rule: a DM's participants, a private
// channel's members, a ticket or doc thread's own gate.
type Conversations interface {
	Conversation(ctx context.Context, id string) (*Conversation, error)
}

// InstanceURL is the address senders reach this instance at, the base of every bot's URL.
type InstanceURL interface {
	GetInstanceURL(ctx context.Context) (string, error)
}

// Poster posts a bot's message into its conversation; chat satisfies it, so chat never learns what a webhook is.
type Poster interface {
	// PostBotMessage writes the message, counts the post on its bot, and audits it, in one transaction; a post its
	// creator may not make there is ErrForbidden, saying so as Stopped does.
	PostBotMessage(ctx context.Context, p Post) (string, time.Time, error)
	// Stopped is "Stopped: <creator> can't post in #<channel>" while the bot's creator may not post where it posts,
	// else empty (ADR 0150).
	Stopped(ctx context.Context, conversationID, creatorID string) (string, error)
}

// Post is one post through a bot's URL, as the bot's message stores it.
type Post struct {
	ConversationID, BotID, Name, AvatarURL, Body string
	// CreatorID is who made the bot, whose posting check the post takes (ADR 0150).
	CreatorID string
	Embeds    json.RawMessage
	// Mentionable are the logins the body's @handles may mention; any other handle stays plain text.
	Mentionable []string
	// Via is the bot's own name when the post overrode it, empty otherwise.
	Via string
	// Audit is the post's audit action: the route with its token stripped.
	Audit string
	// ID is the message's id when the poster derives one, so posting it again is ErrConflict; empty mints one.
	ID string
	// Mailed marks an email bot's post of a mail, which alone reads as mail.
	Mailed bool
}

// People lists who a bot's post may mention: the members of its conversation's workspace.
type People interface {
	Members(ctx context.Context, conversationID string) ([]Person, error)
}

// Mailbox is where an email bot's address comes from, without bots importing email (ADR 0017).
type Mailbox interface {
	// ChannelAddress is the address a bot holding token receives at, or "" while inbound mail is off.
	ChannelAddress(ctx context.Context, token string) (string, error)
}

// Files stores a mailed file in the conversation the mail posts into, returning its attachment id.
type Files interface {
	AttachToConversation(ctx context.Context, conversationID, name string, data []byte) (string, error)
	// StoredSince is how many bytes of mailed files the conversation took since then.
	StoredSince(ctx context.Context, conversationID string, since time.Time) (int64, error)
}

// Config wires Service's seams; the adapters live in the composition root.
type Config struct {
	Repo          Repo
	Gate          Gate
	Conversations Conversations
	Instance      InstanceURL
	Poster        Poster
	People        People
	Messages      Messages
	// Mailbox and Files serve email bots; without a Mailbox no email bot can be made.
	Mailbox Mailbox
	Files   Files
}

// Service is the botwebhook use-case layer; every mutation enqueues its event through the transactional outbox.
type Service struct {
	repo          Repo
	gate          Gate
	conversations Conversations
	instance      InstanceURL
	poster        Poster
	people        People
	messages      Messages
	mailbox       Mailbox
	files         Files
	now           func() time.Time
	// changing has a bot's changes made one after the other, its delete and a new address among them.
	changing turns.Turns
}

// NewService wires the bot use-cases over the given seams.
func NewService(cfg Config) *Service {
	return &Service{repo: cfg.Repo, gate: cfg.Gate, conversations: cfg.Conversations, instance: cfg.Instance,
		poster: cfg.Poster, people: cfg.People, messages: cfg.Messages, mailbox: cfg.Mailbox, files: cfg.Files, now: time.Now}
}

// List returns a conversation's live bots, URLs only for botwebhook:write; the deleted list is for editors alone.
func (s *Service) List(ctx context.Context, conversationID string, deleted bool) ([]*Bot, error) {
	c, err := s.conversation(ctx, conversationID, permissions.BotwebhookRead)
	if err != nil {
		return nil, err
	}
	if deleted {
		if err := s.gate.Require(ctx, c.WorkspaceID, permissions.BotwebhookWrite); err != nil {
			return nil, err
		}
	}
	bots, err := s.repo.List(ctx, c.ID, deleted)
	if err != nil {
		return nil, fmt.Errorf("list bots of conversation %s: %w", c.ID, err)
	}
	if deleted {
		return bots, nil
	}
	if err := s.withStopped(ctx, bots); err != nil {
		return nil, err
	}
	err = s.gate.Require(ctx, c.WorkspaceID, permissions.BotwebhookWrite)
	if permissions.Refused(err) {
		return bots, nil
	}
	if err != nil {
		return nil, err
	}
	for _, b := range bots {
		if err := s.withURL(ctx, b); err != nil {
			return nil, err
		}
	}
	return bots, nil
}

// Create adds a bot to a conversation with a fresh token, under botwebhook:write and the conversation's own gate.
func (s *Service) Create(ctx context.Context, conversationID, name, avatar string) (*Bot, error) {
	return s.createKind(ctx, conversationID, name, avatar, Bot{Kind: KindWebhook})
}

// CreateEmail adds an email bot, whose address posts the mail sent to it into the conversation, under the same gates
// as Create; it needs inbound mail on, since until then there is no address to show.
func (s *Service) CreateEmail(ctx context.Context, conversationID, name, avatar string, senders []string) (*Bot, error) {
	senders, err := checkSenders(senders)
	if err != nil {
		return nil, err
	}
	return s.createKind(ctx, conversationID, name, avatar, Bot{Kind: KindEmail, Senders: senders, MailToken: newMailToken()})
}

// create is Create or CreateEmail by kind, for the adapters, which take both.
func (s *Service) create(ctx context.Context, conversationID, name, avatar, kind string, senders []string) (*Bot, error) {
	switch kind {
	case "", KindWebhook:
		if len(senders) > 0 {
			return nil, fmt.Errorf("%w: only an email bot takes senders", apperrs.ErrInvalid)
		}
		return s.Create(ctx, conversationID, name, avatar)
	case KindEmail:
		return s.CreateEmail(ctx, conversationID, name, avatar, senders)
	}
	return nil, fmt.Errorf("%w: a bot's kind is webhook or email", apperrs.ErrInvalid)
}

func (s *Service) createKind(ctx context.Context, conversationID, name, avatar string, b Bot) (*Bot, error) {
	name, err := botName(name)
	if err != nil {
		return nil, err
	}
	if err := checkAvatar(avatar); err != nil {
		return nil, err
	}
	c, err := s.conversation(ctx, conversationID, permissions.BotwebhookWrite)
	if err != nil {
		return nil, err
	}
	if err := s.mailOn(ctx, b.Kind); err != nil {
		return nil, err
	}
	if err := s.roomFor(ctx, c.ID, "", name, true); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	b.ID, b.ConversationID, b.Name, b.Avatar, b.CreatedBy, b.CreatedAt, b.UpdatedAt, b.Token = ids.New(), c.ID, name, avatar, actorID(ctx), now, now, newToken()
	if err := s.repo.Create(ctx, &b, event(ctx, TopicCreated, &b, c, nil)); err != nil {
		return nil, fmt.Errorf("create bot in conversation %s: %w", c.ID, err)
	}
	return &b, s.withURL(ctx, &b)
}

// mailOn refuses an email bot while inbound mail is off, since it would have no address.
func (s *Service) mailOn(ctx context.Context, kind string) error {
	if kind != KindEmail {
		return nil
	}
	addr := ""
	if s.mailbox != nil {
		var err error
		if addr, err = s.mailbox.ChannelAddress(ctx, "probe"); err != nil {
			return fmt.Errorf("read the inbound mail address: %w", err)
		}
	}
	if addr == "" {
		return fmt.Errorf("%w: inbound mail is off; an admin sets it up under Settings, Connectors, Email first", apperrs.ErrInvalid)
	}
	return nil
}

// Update renames, re-avatars, regenerates, restores, or deletes a bot; a restore issues a fresh token like a create.
func (s *Service) Update(ctx context.Context, id string, ch Changes) (*Bot, error) {
	if ch.Deleted != nil && *ch.Deleted {
		return s.deleteOnly(ctx, id, ch)
	}
	defer s.changing.Take(strings.TrimSpace(id))()
	b, c, err := s.bot(ctx, id, permissions.BotwebhookWrite)
	if err != nil {
		return nil, err
	}
	restoring := ch.Deleted != nil && b.DeletedAt != nil
	if b.DeletedAt != nil && !restoring {
		return nil, fmt.Errorf("%w: bot %s is deleted; restore it first", apperrs.ErrInvalid, b.ID)
	}
	next, changes, err := changed(b, ch)
	if err != nil {
		return nil, err
	}
	if restoring || slices.Contains(changes, ChangeRenamed) {
		if err := s.roomFor(ctx, c.ID, b.ID, next.Name, restoring); err != nil {
			return nil, err
		}
	}
	var evts []eventbus.OutboxEvent
	if restoring {
		next.DeletedAt, next.DeletedBy = nil, ""
		renew(next)
		evts = append(evts, event(ctx, TopicRestored, next, c, nil))
	}
	if len(changes) > 0 {
		evts = append(evts, event(ctx, TopicUpdated, next, c, changes))
	}
	if len(evts) == 0 {
		return b, s.withURL(ctx, b)
	}
	next.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, next, evts...); err != nil {
		return nil, fmt.Errorf("update bot %s: %w", b.ID, err)
	}
	return next, s.withURL(ctx, next)
}

// deleteOnly is an Update that deletes, which takes no other change in the same call.
func (s *Service) deleteOnly(ctx context.Context, id string, ch Changes) (*Bot, error) {
	if ch.Name != nil || ch.Avatar != nil || ch.Regenerate || ch.Senders != nil {
		return nil, fmt.Errorf("%w: deleting a bot takes no other change", apperrs.ErrInvalid)
	}
	return s.Delete(ctx, id)
}

// changed applies ch to a copy of b and names what it changed; a regenerate always changes the token.
func changed(b *Bot, ch Changes) (*Bot, []Change, error) {
	next := *b
	var changes []Change
	if ch.Name != nil {
		name, err := botName(*ch.Name)
		if err != nil {
			return nil, nil, err
		}
		if name != b.Name {
			next.Name, changes = name, append(changes, ChangeRenamed)
		}
	}
	if ch.Avatar != nil {
		if err := checkAvatar(*ch.Avatar); err != nil {
			return nil, nil, err
		}
		if *ch.Avatar != b.Avatar {
			next.Avatar, changes = *ch.Avatar, append(changes, ChangeAvatar)
		}
	}
	if ch.Regenerate {
		renew(&next)
		changes = append(changes, ChangeRegenerated)
	}
	if ch.Senders == nil {
		return &next, changes, nil
	}
	if b.Kind != KindEmail {
		return nil, nil, fmt.Errorf("%w: only an email bot takes senders", apperrs.ErrInvalid)
	}
	senders, err := checkSenders(*ch.Senders)
	if err != nil {
		return nil, nil, err
	}
	if !slices.Equal(senders, b.Senders) {
		next.Senders, changes = senders, append(changes, ChangeSenders)
	}
	return &next, changes, nil
}

// Delete soft-deletes a bot under botwebhook:delete: its URL dies at once and its name is freed; deleting it again is a no-op.
func (s *Service) Delete(ctx context.Context, id string) (*Bot, error) {
	defer s.changing.Take(strings.TrimSpace(id))()
	b, c, err := s.bot(ctx, id, permissions.BotwebhookDelete)
	if err != nil {
		return nil, err
	}
	if b.DeletedAt != nil {
		return b, nil
	}
	now := s.now().UTC()
	next := *b
	// The new token is never shown, so the old URL stops working even on a path that forgets to check deleted_at.
	next.DeletedAt, next.DeletedBy, next.UpdatedAt, next.Token, next.MailToken = &now, actorID(ctx), now, newToken(), ""
	if err := s.repo.Update(ctx, &next, event(ctx, TopicDeleted, &next, c, nil)); err != nil {
		return nil, fmt.Errorf("delete bot %s: %w", b.ID, err)
	}
	return &next, nil
}

// roomFor refuses a name a live bot of the conversation other than selfID already has and, for a bot about to become
// live, a conversation already holding MaxLive.
func (s *Service) roomFor(ctx context.Context, conversationID, selfID, name string, joining bool) error {
	// ponytail: checked before the write, so two racing creates can land an eleventh bot; the unique index still holds names.
	live, err := s.repo.List(ctx, conversationID, false)
	if err != nil {
		return fmt.Errorf("list bots of conversation %s: %w", conversationID, err)
	}
	if joining && len(live) >= MaxLive {
		return fmt.Errorf("%w: a conversation holds %d bots; delete one to add another", apperrs.ErrConflict, MaxLive)
	}
	if slices.ContainsFunc(live, func(o *Bot) bool { return o.ID != selfID && strings.EqualFold(o.Name, name) }) {
		return fmt.Errorf("%w: this conversation already has a bot named %s", apperrs.ErrConflict, name)
	}
	return nil
}

// bot loads a bot and checks, in order, that the caller reads its conversation and holds action.
func (s *Service) bot(ctx context.Context, id string, action permissions.Action) (*Bot, *Conversation, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil, fmt.Errorf("%w: bot id is required", apperrs.ErrInvalid)
	}
	b, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("get bot %s: %w", id, err)
	}
	c, err := s.conversation(ctx, b.ConversationID, action)
	if err != nil {
		return nil, nil, err
	}
	return b, c, nil
}

// conversation checks, in order, that the caller reads the conversation and holds action in its workspace.
func (s *Service) conversation(ctx context.Context, id string, action permissions.Action) (*Conversation, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	c, err := s.conversations.Conversation(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get conversation %s: %w", id, err)
	}
	if err := s.gate.Require(ctx, c.WorkspaceID, action); err != nil {
		return nil, err
	}
	return c, nil
}

// withStopped says on each bot whether its creator may still post where it posts, asking once per creator.
func (s *Service) withStopped(ctx context.Context, bots []*Bot) error {
	said := map[string]string{}
	for _, b := range bots {
		line, ok := said[b.CreatedBy]
		if !ok {
			var err error
			if line, err = s.poster.Stopped(ctx, b.ConversationID, b.CreatedBy); err != nil {
				return fmt.Errorf("can bot %s post: %w", b.ID, err)
			}
			said[b.CreatedBy] = line
		}
		b.Stopped = line
	}
	return nil
}

// withURL fills b's URL, the instance address plus Discord's path shape; before an instance URL is set it is the path alone.
// An email bot gets its address and its drops instead, since its URL takes no posts.
func (s *Service) withURL(ctx context.Context, b *Bot) error {
	if b.Kind == KindEmail {
		return s.withAddress(ctx, b)
	}
	if b.Token == "" { // lost with the auth secret it was sealed with; a new URL brings it back
		return nil
	}
	base, err := s.instance.GetInstanceURL(ctx)
	if err != nil {
		return fmt.Errorf("read the instance URL: %w", err)
	}
	b.URL = strings.TrimRight(base, "/") + "/api/botwebhooks/" + b.ID + "/" + b.Token
	return nil
}

func event(ctx context.Context, topic string, b *Bot, c *Conversation, changes []Change) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: Event{
		BotwebhookID: b.ID, ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Name: b.Name, ActorID: actorID(ctx),
		Changes: changes, MembersOnly: c.MembersOnly,
	}}
}

func (s *Service) withAddress(ctx context.Context, b *Bot) error {
	if s.now().Sub(b.MailDropWindow) < time.Hour {
		b.DroppedLastHour = b.MailDropped
	}
	if s.now().Sub(b.MailFilesWindow) < time.Hour {
		b.FilesLeftOutLastHour = b.MailFilesLeft
	}
	if b.MailToken == "" || s.mailbox == nil {
		return nil
	}
	addr, err := s.mailbox.ChannelAddress(ctx, b.MailToken)
	if err != nil {
		return fmt.Errorf("read the inbound mail address: %w", err)
	}
	b.Address = addr
	return nil
}

// renew gives b a new URL and, for an email bot, a new address, so the old ones take nothing from now on.
func renew(b *Bot) {
	b.Token = newToken()
	if b.Kind == KindEmail {
		b.MailToken = newMailToken()
	}
}

// newMailToken is a project address's token shape (ADR 0243): 80 random bits as 16 lowercase base32 characters.
func newMailToken() string {
	token := crypto.RandomLower(10)
	redact.Learn(token)
	return token
}

// newToken is the scoped-token shape: 32 random bytes as 43 URL-safe characters.
func newToken() string {
	token := crypto.RandomToken(32)
	redact.Learn(token)
	return token
}

func actorID(ctx context.Context) string {
	actor, _ := identity.ActorFromCtx(ctx)
	return actor.ID
}
