package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ListMessages returns a conversation's messages oldest-first; callerID gates a doc thread's messages.
func (s *Service) ListMessages(ctx context.Context, conversationID, callerID string, limit int) ([]*Message, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	c, err := s.requireConversation(ctx, conversationID, callerID)
	if err != nil {
		return nil, err
	}
	ms, err := s.repo.ListMessages(ctx, conversationID, paging.Window{Limit: limit}.Clamped().Limit)
	if err != nil {
		return nil, fmt.Errorf("list messages for conversation %s: %w", conversationID, err)
	}
	if err := s.nameTickets(ctx, ms); err != nil {
		return nil, fmt.Errorf("list messages for conversation %s: %w", conversationID, err)
	}
	return s.hideAnchors(ctx, c, callerID, s.settleAsks(ms)), nil
}

// nameTickets fills each message's ticket key and title, for the tickets the caller reads, in one lookup for the list.
func (s *Service) nameTickets(ctx context.Context, ms []*Message) error {
	var ticketIDs []string
	for _, m := range ms {
		if m.TicketID != "" {
			ticketIDs = append(ticketIDs, m.TicketID)
		}
	}
	if s.tickets == nil || len(ticketIDs) == 0 {
		return nil
	}
	refs, err := s.tickets.TicketRefs(ctx, ticketIDs)
	if err != nil {
		return fmt.Errorf("name filed tickets: %w", err)
	}
	for _, m := range ms {
		if ref, ok := refs[m.TicketID]; ok {
			m.TicketKey, m.TicketTitle = ref.Key, ref.Title
		}
	}
	return nil
}

// PageMessages returns one window of a conversation's messages that are not deleted, newest first, and how many there
// are; callerID gates the conversation as ListMessages does.
func (s *Service) PageMessages(ctx context.Context, conversationID, callerID string, w paging.Window) ([]*Message, int, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return nil, 0, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	c, err := s.requireConversation(ctx, conversationID, callerID)
	if err != nil {
		return nil, 0, err
	}
	ms, total, err := s.repo.PageLiveMessages(ctx, conversationID, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("page messages for conversation %s: %w", conversationID, err)
	}
	if err := s.nameTickets(ctx, ms); err != nil {
		return nil, 0, fmt.Errorf("page messages for conversation %s: %w", conversationID, err)
	}
	return s.hideAnchors(ctx, c, callerID, s.settleAsks(ms)), total, nil
}

// QuestionAsker is who the Agent question requestID on the conversation was asked for; ErrNotFound when no card names it.
func (s *Service) QuestionAsker(ctx context.Context, conversationID, requestID string) (string, error) {
	// An empty id would match any card's request_id prefix of nothing; asking for no question names nobody.
	if strings.TrimSpace(requestID) == "" {
		return "", fmt.Errorf("%w: request id is required", apperrs.ErrInvalid)
	}
	return s.repo.QuestionAsker(ctx, conversationID, requestID)
}

// ListMessagesSince returns non-deleted messages created after since or stored after those the Agent was last sent, oldest-first.
func (s *Service) ListMessagesSince(ctx context.Context, conversationID string, since time.Time) ([]*Message, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	ms, err := s.repo.ListMessagesSince(ctx, conversationID, since)
	if err != nil {
		return nil, fmt.Errorf("list messages since %s for conversation %s: %w", since, conversationID, err)
	}
	return ms, nil
}

// PostMessage posts a markdown message to a conversation, parsing @user/@Agent mentions; a doc thread
// gates the post behind docs:thread so the gateway and MCP tools agree (ADR 0057), and a channel behind channels:post.
func (s *Service) PostMessage(ctx context.Context, conversationID, authorID, body string) (*Message, error) {
	return s.postUserMessage(ctx, conversationID, authorID, body, nil, AgentTurn{})
}

// AgentTurn is how a post's @Agent turn runs: queued behind the one under way instead of steering into it (ADR 0172),
// and on ComputerID, one of the poster's computers, instead of where the conversation's runs would land.
type AgentTurn struct {
	Queue      bool
	ComputerID string
	// None starts no @Agent turn: the message is already on its way to the run it steers (ADR 0278).
	None bool
	// AskID is the question the turn answers, set when a member agrees to it (ADR 0302).
	AskID string
}

// PostMessageFor posts like PostMessage, with turn saying how an Agent turn it starts runs.
func (s *Service) PostMessageFor(ctx context.Context, conversationID, authorID, body string, turn AgentTurn) (*Message, error) {
	turn.ComputerID = strings.TrimSpace(turn.ComputerID)
	return s.postUserMessage(ctx, conversationID, authorID, body, nil, turn)
}

// postUserMessage posts a person's message, about line when it is a line comment.
func (s *Service) postUserMessage(ctx context.Context, conversationID, authorID, body string, line *DiffLine, turn AgentTurn) (*Message, error) {
	if actor, _ := identity.ActorFromCtx(ctx); actor.IsStack() {
		return s.postStackMessage(ctx, actor, conversationID, body)
	}
	m, err := s.newMessage(conversationID, authorID, body, AuthorUser)
	if err != nil {
		return nil, err
	}
	m.DiffLine = line
	if turn.None || startsNoTurn(ctx) {
		m.Mentions = slices.DeleteFunc(m.Mentions, isAgentMention)
	}
	// A token held to projects starts no agent: the turn would run on a computer holding its own unscoped token (ADR 0249).
	if heldToProjects(ctx) && slices.ContainsFunc(m.Mentions, isAgentMention) {
		return nil, fmt.Errorf("%w: a token held to projects cannot start an @Agent turn; post it without @Agent", apperrs.ErrInvalid)
	}
	return s.post(ctx, m, authorID, turn)
}

// startsNoTurn is a caller whose @Agent mention starts no turn: a run held to a toolset, whose turn would run on its person's
// full token (ADR 0228), an automation, whose turns would pass the caps on automatic runs (ADR 0242), and a token held to
// scopes (ADR 0298).
func startsNoTurn(ctx context.Context) bool {
	actor, _ := identity.ActorFromCtx(ctx)
	return mcptool.Toolset(actor.Toolset).Narrowed() || actor.Automation != nil || actor.Scopes != nil
}

func isAgentMention(m Mention) bool { return m.Kind == MentionAgent }

// PostAgentMessage persists the Agent's final turn reply with the work it handed off; in-progress text only streams
// live. The reply posts as the person who asked, so it takes what their own post would.
func (s *Service) PostAgentMessage(ctx context.Context, conversationID, viaUserID, body string, handoffs []harness.Handoff) (*Message, error) {
	return s.postAgentMessage(ctx, conversationID, viaUserID, "", body, handoffs)
}

// PostAskReply persists the final reply of the turn that answered ask askID and closes that ask with it, and no other:
// a question card, another turn's reply or a second accepted ask in the conversation never close it (ADR 0302).
func (s *Service) PostAskReply(ctx context.Context, conversationID, viaUserID, askID, body string, handoffs []harness.Handoff) (*Message, error) {
	return s.postAgentMessage(ctx, conversationID, viaUserID, askID, body, handoffs)
}

func (s *Service) postAgentMessage(ctx context.Context, conversationID, viaUserID, askID, body string, handoffs []harness.Handoff) (*Message, error) {
	// A finished turn has nobody left to shorten its reply.
	m, err := s.newMessage(conversationID, viaUserID, limits.CutText(body), AuthorAgent)
	if err != nil {
		return nil, err
	}
	if m.Handoffs, err = storedHandoffs(handoffs); err != nil {
		return nil, err
	}
	// Even when the ask ended meanwhile: whoever reads the answer must still see that no person wrote it (ADR 0302).
	if askID != "" {
		m.Via = ViaAskReply
	}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("post agent reply to conversation %s: %w", conversationID, err)
	}
	if err := s.requirePost(ctx, c, viaUserID); err != nil {
		return nil, err
	}
	created := func(m *Message) eventbus.OutboxEvent { return messageCreated(m, c, AgentTurn{}) }
	if err := s.repo.CreateAgentReply(ctx, m, askID, s.askUpdated(c), created); err != nil {
		return nil, fmt.Errorf("post agent reply to conversation %s: %w", conversationID, err)
	}
	return m, nil
}

// PostHarnessMessage relays a message userID wrote in their harness itself into the conversation, at the time they wrote
// it; key names it in that harness, so relaying it again changes nothing. Its mentions are not parsed: it already went
// to the harness, and an @Agent in it must not start a second turn.
func (s *Service) PostHarnessMessage(ctx context.Context, conversationID, userID, body, via, key string, at time.Time) error {
	m, err := s.newMessage(conversationID, userID, limits.CutText(body), AuthorUser)
	if err != nil {
		return err
	}
	m.ID = ids.From("relayed-message\x00" + m.ConversationID + "\x00" + key)
	m.Mentions, m.Via, m.CreatedAt, m.UpdatedAt = []Mention{}, via, at.UTC(), at.UTC()
	_, err = s.createAs(ctx, m, userID)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil
	}
	return err
}

// postStackMessage posts what a deployed stack sent on its own token as a bot named after it, so it reads as a stranger's
// text, mentions nobody and starts nothing. The channel is the one its token was given, which the token's gateway holds;
// here it takes the posting check of the person who gave it, outside the project the token is held to (ADR 0520).
func (s *Service) postStackMessage(ctx context.Context, actor identity.Actor, conversationID, body string) (*Message, error) {
	m, err := s.newMessage(conversationID, actor.Automation.ID, body, AuthorBot)
	if err != nil {
		return nil, err
	}
	m.AuthorName, m.Mentions = actor.Automation.Name, []Mention{}
	return s.createAs(asPerson(ctx), m, actor.ID)
}

// BotPost is one post through a bot's URL as chat stores it; the URL that reached the bot is the credential, and the bot
// posts with what its creator may (ADR 0150).
type BotPost struct {
	// ID is the message's id when the poster derives one, so posting it again is ErrConflict; empty mints one.
	ID                               string
	ConversationID, BotID, CreatorID string
	// Name and AvatarURL are what the message shows, kept through the bot's rename or delete.
	Name, AvatarURL, Body string
	Embeds                json.RawMessage
	// Mentions are the @handles in Body the sender allowed; any other handle stays plain text and @Agent never fires.
	Mentions []string
	// Via is the bot's own name when Name overrides it, so the message says which bot sent it; empty otherwise.
	Via string
	// Audit is the action the post's audit row records under the bot.
	Audit string
	// Mailed marks an email bot's post of a mail, which alone reads as mail (via email); never decided by a name.
	Mailed bool
}

// PostBotMessage posts a bot's message, counts it on its bot, and audits it, in one transaction; it takes the posting
// check of the bot's creator, and a bot gone meanwhile is ErrNotFound.
func (s *Service) PostBotMessage(ctx context.Context, p BotPost) (*Message, error) {
	conversationID, botID, name := strings.TrimSpace(p.ConversationID), strings.TrimSpace(p.BotID), strings.TrimSpace(p.Name)
	if conversationID == "" || botID == "" {
		return nil, fmt.Errorf("%w: a bot message needs its conversation and bot ids", apperrs.ErrInvalid)
	}
	if name == "" {
		return nil, fmt.Errorf("%w: a bot message needs the name it shows", apperrs.ErrInvalid)
	}
	body := strings.TrimSpace(p.Body)
	if body == "" && len(p.Embeds) == 0 {
		return nil, fmt.Errorf("%w: a bot message needs content or an embed", apperrs.ErrInvalid)
	}
	now := s.now().UTC()
	m := &Message{
		ID: cmp.Or(strings.TrimSpace(p.ID), ids.New()), ConversationID: conversationID, AuthorID: botID, AuthorKind: AuthorBot,
		AuthorName: name, AuthorAvatarURL: strings.TrimSpace(p.AvatarURL), Body: body, Mentions: allowedMentions(body, p.Mentions),
		Embeds: p.Embeds, Via: botVia(p), CreatedAt: now, UpdatedAt: now,
	}
	c, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil {
		return nil, fmt.Errorf("post bot message to conversation %s: %w", conversationID, err)
	}
	err = s.requirePost(ctx, c, strings.TrimSpace(p.CreatorID))
	if permissions.Refused(err) {
		// The reason is text only: a creator who can't read the channel must not make the URL read as unknown.
		return nil, fmt.Errorf("%w (%v)", ErrBotStopped, err)
	}
	if err != nil {
		return nil, err
	}
	evts := []eventbus.OutboxEvent{messageCreated(m, c, AgentTurn{})}
	// A mailed post is a stranger's text, so no automation follows it, as none follows a reply by email (ADR 0278).
	if !p.Mailed {
		evts = append(evts, botMessagePosted(m, c))
	}
	if err := s.repo.CreateBotMessage(ctx, m, p.Audit, evts...); err != nil {
		return nil, fmt.Errorf("post bot message to conversation %s: %w", conversationID, err)
	}
	return m, nil
}

// botVia is email for a mailed post alone; a webhook bot named email that its sender renamed says it was a webhook.
func botVia(p BotPost) string {
	if p.Mailed {
		return ViaEmail
	}
	via := strings.TrimSpace(p.Via)
	if via == ViaEmail {
		return via + " webhook"
	}
	return via
}

// ErrBotStopped refuses a bot's post because its creator may not post where it posts, whether they left, were denied,
// or hold no role (ADR 0150); never not found, so the URL still reads as the bot's.
var ErrBotStopped = fmt.Errorf("%w: the bot's creator may not post here", apperrs.ErrForbidden)

// BotStopped reports whether a bot that creatorID made may not post in conversationID, and the conversation's name.
func (s *Service) BotStopped(ctx context.Context, conversationID, creatorID string) (stopped bool, name string, err error) {
	c, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil {
		return false, "", fmt.Errorf("get conversation %s: %w", conversationID, err)
	}
	err = s.requirePost(ctx, c, creatorID)
	if permissions.Refused(err) {
		return true, c.Name, nil
	}
	return false, c.Name, err
}

// allowedMentions is body's person mentions whose handle is in allowed, ignoring case; never the Agent.
func allowedMentions(body string, allowed []string) []Mention {
	out := []Mention{}
	for _, m := range ParseMentions(body) {
		if m.Kind == MentionUser && slices.ContainsFunc(allowed, func(h string) bool { return strings.EqualFold(h, m.Handle) }) {
			out = append(out, m)
		}
	}
	return out
}

// maxHandoffBytes caps the hand-offs one reply stores, as JSON.
const maxHandoffBytes = 256 << 10

// storedHandoffs is hs as a reply stores them, nil for none, within maxHandoffBytes: the oldest steps go first, then the longest replies.
func storedHandoffs(hs []harness.Handoff) ([]Handoff, error) {
	if len(hs) == 0 {
		return nil, nil
	}
	out := make([]Handoff, 0, len(hs))
	for _, h := range hs {
		out = append(out, NewHandoff(h))
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("measure hand-offs: %w", err)
	}
	type stepRef struct {
		handoff, step int
		at            time.Time
		size          int
	}
	var refs []stepRef
	for i, h := range out {
		for j, s := range h.Steps {
			step, err := json.Marshal(s)
			if err != nil {
				return nil, fmt.Errorf("measure a hand-off step: %w", err)
			}
			refs = append(refs, stepRef{i, j, s.At, len(step)})
		}
	}
	slices.SortStableFunc(refs, func(a, b stepRef) int { return a.at.Compare(b.at) })
	size, drop := len(raw), map[[2]int]bool{}
	for _, r := range refs {
		if size <= maxHandoffBytes {
			break
		}
		size -= r.size
		drop[[2]int{r.handoff, r.step}] = true
	}
	for i := range out {
		kept := out[i].Steps[:0]
		for j, s := range out[i].Steps {
			if !drop[[2]int{i, j}] {
				kept = append(kept, s)
			}
		}
		out[i].Steps = kept
	}
	cutReplies(out, size)
	return out, nil
}

// cutReplies cuts out's longest replies to even shares of what the rest leaves under maxHandoffBytes, size being out's JSON length.
func cutReplies(out []Handoff, size int) {
	if size <= maxHandoffBytes {
		return
	}
	lens, order := make([]int, len(out)), make([]int, len(out))
	budget := maxHandoffBytes - size
	for i, h := range out {
		lens[i], order[i] = jsonLen(h.Reply), i
		budget += lens[i]
	}
	slices.SortFunc(order, func(a, b int) int { return lens[a] - lens[b] })
	for k, i := range order {
		share := budget / (len(order) - k)
		if lens[i] > share {
			// An escape never shrinks a byte, so cutting the excess as raw bytes cuts at least as much JSON.
			out[i].Reply = harness.CapBytes(out[i].Reply, max(len(out[i].Reply)-(lens[i]-share), 0))
			lens[i] = share
		}
		budget -= lens[i]
	}
}

func jsonLen(s string) int {
	raw, _ := json.Marshal(s) //nolint:errcheck // marshalling a string cannot fail
	return len(raw)
}

// ExternalPost is a message from someone outside Nexul, such as a comment on a synced GitHub issue.
type ExternalPost struct {
	// ID derives from the source, so posting the same one again is ErrConflict.
	ID, ConversationID string
	// AuthorID names the author on their host, such as github:alice; Name and AvatarURL are what the message shows.
	AuthorID, Name, AvatarURL, Body string
	// Via names the host, such as github.
	Via string
	// At is when it was written there, which an import keeps; zero is now.
	At time.Time
}

// PostExternalMessage posts p as the server, unchecked; its @handles name people elsewhere, so it mentions nobody.
func (s *Service) PostExternalMessage(ctx context.Context, p ExternalPost) (*Message, error) {
	m, err := s.newMessage(p.ConversationID, p.AuthorID, limits.CutText(p.Body), AuthorExternal)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return nil, fmt.Errorf("%w: an external message needs its id and the name it shows", apperrs.ErrInvalid)
	}
	m.ID, m.Mentions, m.AuthorName, m.AuthorAvatarURL, m.Via = p.ID, []Mention{}, limits.CutName(strings.TrimSpace(p.Name)), strings.TrimSpace(p.AvatarURL), p.Via
	// A time past year 9999 marshals to no JSON, which would fail every read of the conversation.
	if y := p.At.Year(); !p.At.IsZero() && y >= 1 && y <= 9999 {
		m.CreatedAt, m.UpdatedAt = p.At.UTC(), p.At.UTC()
	}
	return s.create(ctx, m)
}

// PostSystemMessage posts an inline system message attributed to the user it's for.
func (s *Service) PostSystemMessage(ctx context.Context, conversationID, viaUserID, body string) (*Message, error) {
	return s.postMessage(ctx, conversationID, viaUserID, body, AuthorSystem)
}

// PostSystemNotice posts a system message under an id derived from key, so posting the same key again changes nothing.
func (s *Service) PostSystemNotice(ctx context.Context, conversationID, viaUserID, key, body string) error {
	m, err := s.newMessage(conversationID, viaUserID, body, AuthorSystem)
	if err != nil {
		return err
	}
	return s.postNotice(ctx, m, key)
}

// PostNamesNotice is PostSystemNotice for a body holding names people chose: like a mailed post's, it mentions nobody.
func (s *Service) PostNamesNotice(ctx context.Context, conversationID, viaUserID, key, body string) error {
	m, err := s.newMessage(conversationID, viaUserID, body, AuthorSystem)
	if err != nil {
		return err
	}
	m.Mentions = allowedMentions(body, nil)
	return s.postNotice(ctx, m, key)
}

func (s *Service) postNotice(ctx context.Context, m *Message, key string) error {
	m.ID = ids.From("system-notice\x00" + m.ConversationID + "\x00" + key)
	_, err := s.create(ctx, m)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil
	}
	return err
}

func (s *Service) postMessage(ctx context.Context, conversationID, authorID, body string, kind AuthorKind) (*Message, error) {
	m, err := s.newMessage(conversationID, authorID, body, kind)
	if err != nil {
		return nil, err
	}
	return s.create(ctx, m)
}

func (s *Service) create(ctx context.Context, m *Message) (*Message, error) {
	return s.createAs(ctx, m, "")
}

// createAs stores m once posterID passes the posting check; empty, it posts as the server, unchecked.
func (s *Service) createAs(ctx context.Context, m *Message, posterID string) (*Message, error) {
	return s.post(ctx, m, posterID, AgentTurn{})
}

func (s *Service) post(ctx context.Context, m *Message, posterID string, turn AgentTurn) (*Message, error) {
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("post message to conversation %s: %w", m.ConversationID, err)
	}
	if posterID != "" {
		if err := s.requirePost(ctx, c, posterID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.CreateMessage(ctx, m, messageCreated(m, c, turn)); err != nil {
		return nil, fmt.Errorf("post message to conversation %s: %w", m.ConversationID, err)
	}
	return m, nil
}

func (s *Service) newMessage(conversationID, authorID, body string, kind AuthorKind) (*Message, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	authorID = strings.TrimSpace(authorID)
	if authorID == "" {
		return nil, fmt.Errorf("%w: author id is required", apperrs.ErrInvalid)
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, fmt.Errorf("%w: message body is required", apperrs.ErrInvalid)
	}
	if err := limits.Text("a message", body, ""); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	return &Message{
		ID:             ids.New(),
		ConversationID: conversationID,
		AuthorID:       authorID,
		AuthorKind:     kind,
		Body:           body,
		Mentions:       ParseMentions(body),
		CreatedAt:      now,
		UpdatedAt:      now,
	}, nil
}

func messageCreated(m *Message, c *Conversation, turn AgentTurn) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageCreated, Payload: MessageCreatedEvent{
		Message: *m, MembersOnly: c.MembersOnly(), WorkspaceID: c.WorkspaceID, Queue: turn.Queue, ComputerID: turn.ComputerID, AskID: turn.AskID,
	}}
}

func botMessagePosted(m *Message, c *Conversation) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicBotMessagePosted, Payload: BotMessagePostedEvent{
		WorkspaceID: c.WorkspaceID, ConversationID: c.ID, MessageID: m.ID, BotID: m.AuthorID, BotName: cmp.Or(m.Via, m.AuthorName),
		AuthorName: m.AuthorName, Content: m.Body, Embeds: m.Embeds, PostedAt: m.CreatedAt, MembersOnly: c.MembersOnly(),
	}}
}

func messageDeleted(m *Message, c *Conversation, at time.Time) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageDeleted, Payload: MessageDeletedEvent{
		ConversationID: c.ID, MessageID: m.ID, DeletedAt: at, MembersOnly: c.MembersOnly(), WorkspaceID: c.WorkspaceID,
	}}
}

// Posts reports whether userID passes the posting check in conversationID, which a huddle's join takes too (ADR 0289).
func (s *Service) Posts(ctx context.Context, conversationID, userID string) (bool, error) {
	c, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil {
		return false, err
	}
	err = s.requirePost(ctx, c, userID)
	if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// MembersOnly reports whether a conversation is read by its members alone; the server's own seam, so unchecked.
func (s *Service) MembersOnly(ctx context.Context, conversationID string) (bool, error) {
	c, err := s.repo.GetConversation(ctx, conversationID)
	if err != nil {
		return false, err
	}
	return c.MembersOnly(), nil
}

// EditMessage edits a message's body in place; only its author may edit it, and never a deleted one.
func (s *Service) EditMessage(ctx context.Context, messageID, authorID, body string) (*Message, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return nil, fmt.Errorf("%w: message id is required", apperrs.ErrInvalid)
	}
	authorID = strings.TrimSpace(authorID)
	if authorID == "" {
		return nil, fmt.Errorf("%w: author id is required", apperrs.ErrInvalid)
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, fmt.Errorf("%w: message body is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return nil, fmt.Errorf("edit message %s: %w", messageID, err)
	}
	if err := s.readableMessage(ctx, current, authorID); err != nil {
		return nil, err
	}
	if current.DeletedAt != nil {
		return nil, fmt.Errorf("%w: cannot edit a deleted message", apperrs.ErrInvalid)
	}
	// The member agreed to the question as they saw it; an asker who wants another deletes this one and asks again.
	if current.Ask != nil {
		return nil, fmt.Errorf("%w: an ask is fixed once posted; delete it and ask again", apperrs.ErrInvalid)
	}
	if current.AuthorID != authorID {
		return nil, fmt.Errorf("%w: only the author may edit this message", apperrs.ErrForbidden)
	}
	if err := limits.Text("a message", body, current.Body); err != nil {
		return nil, err
	}
	membersOnly, err := s.MembersOnly(ctx, current.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("edit message %s: %w", messageID, err)
	}
	now := s.now().UTC()
	updated := *current
	updated.Body = body
	updated.Mentions = ParseMentions(body)
	if current.AuthorKind == AuthorExternal {
		updated.Mentions = []Mention{}
	}
	updated.EditedAt = &now
	updated.UpdatedAt = now
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageUpdated, Payload: MessageUpdatedEvent{
		Message: updated, MembersOnly: membersOnly, MentionedHandles: addedPeople(current.Body, updated.Mentions),
	}}
	if err := s.repo.UpdateMessage(ctx, messageID, updated.Body, updated.Mentions, now, evt); err != nil {
		return nil, fmt.Errorf("edit message %s: %w", messageID, err)
	}
	return &updated, nil
}

// addedPeople are the people among mentions that the body before did not name; the stored mentions of an older message
// can hold a shorter handle than today's parser reads, so the old body is parsed again.
func addedPeople(before string, mentions []Mention) []string {
	was := ParseMentions(before)
	var added []string
	for _, m := range mentions {
		if m.Kind == MentionUser && !slices.ContainsFunc(was, func(w Mention) bool { return strings.EqualFold(w.Handle, m.Handle) }) {
			added = append(added, m.Handle)
		}
	}
	return added
}

// maxEmojiBytes fits the longest emoji sequences, such as a family joined with skin tones.
const maxEmojiBytes = 64

// React adds or removes callerID's emoji on a message; whoever reads its conversation may react, never on a deleted one.
func (s *Service) React(ctx context.Context, messageID, callerID, emoji string, reacted bool) (*Message, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return nil, fmt.Errorf("%w: message id is required", apperrs.ErrInvalid)
	}
	callerID = strings.TrimSpace(callerID)
	if callerID == "" {
		return nil, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	emoji = strings.TrimSpace(emoji)
	if emoji == "" || len(emoji) > maxEmojiBytes || strings.ContainsFunc(emoji, unicode.IsSpace) {
		return nil, fmt.Errorf("%w: emoji must be a single emoji such as 👍", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return nil, fmt.Errorf("react to message %s: %w", messageID, err)
	}
	if current.DeletedAt != nil {
		return nil, fmt.Errorf("%w: cannot react to a deleted message", apperrs.ErrInvalid)
	}
	c, err := s.requireConversation(ctx, current.ConversationID, callerID)
	if err != nil {
		return nil, err
	}
	membersOnly, err := s.MembersOnly(ctx, current.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("react to message %s: %w", messageID, err)
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageReactionsChanged, Payload: MessageReactionsChangedEvent{
		ConversationID: current.ConversationID, MessageID: messageID, UserID: callerID, Emoji: emoji, Reacted: reacted, MembersOnly: membersOnly,
	}}
	if err := s.repo.SetReaction(ctx, messageID, callerID, emoji, reacted, s.now().UTC(), evt); err != nil {
		return nil, fmt.Errorf("react to message %s: %w", messageID, err)
	}
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return nil, fmt.Errorf("react to message %s: %w", messageID, err)
	}
	return s.hideAnchors(ctx, c, callerID, []*Message{m})[0], nil
}

// DeleteMessage soft-deletes a message (author-only, a note under tickets:write); deleting an already-deleted one is a no-op.
func (s *Service) DeleteMessage(ctx context.Context, messageID, authorID string) error {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return fmt.Errorf("%w: message id is required", apperrs.ErrInvalid)
	}
	authorID = strings.TrimSpace(authorID)
	if authorID == "" {
		return fmt.Errorf("%w: author id is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return fmt.Errorf("delete message %s: %w", messageID, err)
	}
	if err := s.readableMessage(ctx, current, authorID); err != nil {
		return err
	}
	if current.DeletedAt != nil {
		return nil
	}
	if current.AttachmentID != "" {
		return s.deleteNote(ctx, current, authorID)
	}
	if current.AuthorID != authorID {
		return fmt.Errorf("%w: only the author may delete this message", apperrs.ErrForbidden)
	}
	c, err := s.repo.GetConversation(ctx, current.ConversationID)
	if err != nil {
		return fmt.Errorf("delete message %s: %w", messageID, err)
	}
	now := s.now().UTC()
	if err := s.repo.DeleteMessage(ctx, messageID, now, messageDeleted(current, c, now)); err != nil {
		return fmt.Errorf("delete message %s: %w", messageID, err)
	}
	return nil
}

// MarkRead advances userID's read cursor on a conversation to now.
func (s *Service) MarkRead(ctx context.Context, conversationID, userID string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	if _, err := s.requireConversation(ctx, conversationID, userID); err != nil {
		return err
	}
	if err := s.repo.MarkRead(ctx, conversationID, userID, s.now().UTC()); err != nil {
		return fmt.Errorf("mark conversation %s read for user %s: %w", conversationID, userID, err)
	}
	if s.bus == nil {
		return nil
	}
	if err := s.bus.Publish(ctx, TopicConversationRead, ConversationReadEvent{UserID: userID, ConversationID: conversationID, MembersOnly: true}); err != nil {
		logging.FromCtx(ctx).Warn("publish conversation read", "conversation_id", conversationID, "error", err)
	}
	return nil
}

// UnreadCounts returns userID's unread message count per conversation their list shows that has any, the nav badge's
// data source.
func (s *Service) UnreadCounts(ctx context.Context, workspaceID, userID string) (map[string]int, error) {
	workspaceID, userID, err := s.lists(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.UnreadCounts(ctx, workspaceID, userID)
	if err != nil {
		return nil, fmt.Errorf("unread counts for user %s: %w", userID, err)
	}
	cs, unread := make([]*Conversation, 0, len(rows)), make(map[string]int, len(rows))
	for _, r := range rows {
		cs = append(cs, r.Conversation)
		unread[r.Conversation.ID] = r.Count
	}
	shown, err := s.listed(ctx, userID, cs)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(shown))
	for _, c := range shown {
		counts[c.ID] = unread[c.ID]
	}
	return counts, nil
}

// maxAnchorRunes bounds the quoted text a doc comment is about; a longer quote is a passage, not a sentence to fix.
const maxAnchorRunes = 1000

// Comment is a doc comment as posted: Anchor quotes the doc text it is about, or ReplyTo names the comment it answers.
type Comment struct {
	ConversationID, AuthorID, Body, Anchor, ReplyTo string
}

// PostComment posts a doc comment or a reply to one in a doc's thread, under the same check as any post there; a
// resolved comment takes no reply until it is reopened.
func (s *Service) PostComment(ctx context.Context, in Comment) (*Message, error) {
	anchor, replyTo := strings.TrimSpace(in.Anchor), strings.TrimSpace(in.ReplyTo)
	if (anchor == "") == (replyTo == "") {
		return nil, fmt.Errorf("%w: a comment needs either the text it is about or the comment it replies to", apperrs.ErrInvalid)
	}
	if len([]rune(anchor)) > maxAnchorRunes {
		return nil, fmt.Errorf("%w: the commented text is over %d characters", apperrs.ErrInvalid, maxAnchorRunes)
	}
	c, err := s.repo.GetConversation(ctx, strings.TrimSpace(in.ConversationID))
	if err != nil {
		return nil, fmt.Errorf("comment in conversation %s: %w", in.ConversationID, err)
	}
	if c.Kind != KindDocThread {
		return nil, fmt.Errorf("%w: comments belong to a doc's thread", apperrs.ErrInvalid)
	}
	if err := s.requireDocRead(ctx, in.AuthorID, c.DocID); err != nil {
		return nil, err
	}
	if replyTo != "" {
		root, err := s.repo.GetMessage(ctx, replyTo)
		if err != nil {
			return nil, fmt.Errorf("reply to comment %s: %w", replyTo, err)
		}
		if root.ConversationID != c.ID || root.Anchor == "" || root.DeletedAt != nil {
			return nil, fmt.Errorf("%w: comment %s", apperrs.ErrNotFound, replyTo)
		}
		if root.ResolvedAt != nil {
			return nil, fmt.Errorf("%w: comment %s is resolved; reopen it to reply", apperrs.ErrInvalid, replyTo)
		}
	}
	m, err := s.newMessage(c.ID, in.AuthorID, in.Body, AuthorUser)
	if err != nil {
		return nil, err
	}
	m.Anchor, m.ReplyTo = anchor, replyTo
	// A comment is review, not a request: it never starts an @Agent turn on its own.
	m.Mentions = slices.DeleteFunc(m.Mentions, isAgentMention)
	return s.post(ctx, m, m.AuthorID, AgentTurn{})
}

// ResolveComment resolves a doc comment, or reopens it when resolved is false; whoever may post in the doc's thread may,
// so an agent working through the comments closes each one it fixed.
func (s *Service) ResolveComment(ctx context.Context, messageID, callerID string, resolved bool) (*Message, error) {
	messageID, callerID = strings.TrimSpace(messageID), strings.TrimSpace(callerID)
	if messageID == "" || callerID == "" {
		return nil, fmt.Errorf("%w: comment id and caller are required", apperrs.ErrInvalid)
	}
	m, err := s.repo.GetMessage(ctx, messageID)
	if err != nil {
		return nil, fmt.Errorf("resolve comment %s: %w", messageID, err)
	}
	if m.Anchor == "" || m.DeletedAt != nil {
		return nil, fmt.Errorf("%w: comment %s", apperrs.ErrNotFound, messageID)
	}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("resolve comment %s: %w", messageID, err)
	}
	if err := s.requirePost(ctx, c, callerID); err != nil {
		return nil, err
	}
	if err := s.requireDocRead(ctx, callerID, c.DocID); err != nil {
		return nil, err
	}
	if err := s.requireResolvable(ctx, c.DocID, m, callerID); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	m.ResolvedAt, m.ResolvedBy, m.UpdatedAt = nil, "", now
	if resolved {
		m.ResolvedAt, m.ResolvedBy = &now, callerID
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageUpdated, Payload: MessageUpdatedEvent{Message: *m, MembersOnly: c.MembersOnly()}}
	if err := s.repo.SetMessageResolved(ctx, messageID, callerID, m.ResolvedAt, now, evt); err != nil {
		return nil, err
	}
	return m, nil
}

// CommentsOfDoc is ListDocComments by the doc's id; a doc nobody has commented on has an empty list, and no thread is started.
func (s *Service) CommentsOfDoc(ctx context.Context, docID, callerID string, openOnly bool) (DocComments, error) {
	if err := s.requireDocRead(ctx, callerID, docID); err != nil {
		return DocComments{}, err
	}
	c, err := s.ExistingThread(ctx, KindDocThread, docID, callerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return DocComments{Comments: []*Message{}}, nil
	}
	if err != nil {
		return DocComments{}, err
	}
	ms, _, err := s.repo.ListDocComments(ctx, c.ID, openOnly, paging.Window{Limit: maxDocComments})
	if err != nil {
		return DocComments{}, err
	}
	return DocComments{ConversationID: c.ID, Comments: ms}, nil
}

// readableMessage refuses m to someone who cannot read its conversation as a message that does not exist, before any
// answer about who wrote it.
func (s *Service) readableMessage(ctx context.Context, m *Message, callerID string) error {
	_, err := s.requireConversation(ctx, m.ConversationID, callerID)
	if permissions.Refused(err) {
		return fmt.Errorf("%w: message %s", apperrs.ErrNotFound, m.ID)
	}
	return err
}

// maxDocComments bounds the web's one read of a doc's comments; a doc with more is a conversation, not a review.
const maxDocComments = 500

// hideAnchors blanks doc comments' anchors for a caller who reads c, the doc's thread, but not the doc: the anchor is
// the doc's own text.
func (s *Service) hideAnchors(ctx context.Context, c *Conversation, callerID string, ms []*Message) []*Message {
	if c == nil || c.Kind != KindDocThread || !slices.ContainsFunc(ms, func(m *Message) bool { return m.Anchor != "" }) {
		return ms
	}
	if s.requireDocRead(ctx, callerID, c.DocID) == nil {
		return ms
	}
	out := make([]*Message, len(ms))
	for i, m := range ms {
		out[i] = m
		if m.Anchor != "" {
			hidden := *m
			hidden.Anchor = ""
			out[i] = &hidden
		}
	}
	return out
}

// requireDocRead: a comment's anchor is the doc's own text, so its comments need docs:read beside the thread's docs:thread.
func (s *Service) requireDocRead(ctx context.Context, userID, docID string) error {
	if s.docAccess == nil || docID == "" {
		return fmt.Errorf("%w: docs:read required", apperrs.ErrForbidden)
	}
	ok, err := s.docAccess.Can(ctx, strings.TrimSpace(userID), docID, permissions.DocsRead)
	if err != nil {
		return fmt.Errorf("check docs:read on doc %s: %w", docID, err)
	}
	if !ok {
		return fmt.Errorf("%w: doc %s", apperrs.ErrNotFound, docID)
	}
	return nil
}

// requireResolvable: in a folder that requires review, only a person on their own session resolves someone else's
// comment, so an agent can't hide an objection from whoever accepts its change (ADR 0286).
func (s *Service) requireResolvable(ctx context.Context, docID string, m *Message, callerID string) error {
	if s.review == nil || m.AuthorID == callerID {
		return nil
	}
	required, err := s.review.ReviewRequired(ctx, docID)
	if err != nil {
		return fmt.Errorf("check review on doc %s: %w", docID, err)
	}
	if required {
		return fmt.Errorf("%w: this doc's folder requires review, so only a person signed in as themselves resolves someone else's comment", apperrs.ErrForbidden)
	}
	return nil
}

// ListDocComments returns one window of the comments and replies in a doc's thread oldest first, only the open ones
// when openOnly, and how many there are.
func (s *Service) ListDocComments(ctx context.Context, conversationID, callerID string, openOnly bool, w paging.Window) ([]*Message, int, error) {
	c, err := s.repo.GetConversation(ctx, strings.TrimSpace(conversationID))
	if err != nil {
		return nil, 0, fmt.Errorf("list comments of conversation %s: %w", conversationID, err)
	}
	if c.Kind != KindDocThread {
		return nil, 0, fmt.Errorf("%w: comments belong to a doc's thread", apperrs.ErrInvalid)
	}
	if err := s.requireRead(ctx, c, callerID); err != nil {
		return nil, 0, err
	}
	if err := s.requireDocRead(ctx, callerID, c.DocID); err != nil {
		return nil, 0, err
	}
	return s.repo.ListDocComments(ctx, c.ID, openOnly, w.Clamped())
}
