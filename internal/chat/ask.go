package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	mcptool "github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// AskStatus is where a question one member's agent asked another member's agent stands (ADR 0302).
type AskStatus string

const (
	AskAsked    AskStatus = "asked"
	AskAccepted AskStatus = "accepted"
	AskDeclined AskStatus = "declined"
	AskReplied  AskStatus = "replied"
	// AskExpired is read, never stored: asked or accepted with nothing further for AskTimeout.
	AskExpired AskStatus = "expired"
	// AskFailed is an agreed ask whose answering turn ended without an answer; the conversation says why.
	AskFailed AskStatus = "failed"
)

// ViaAsk marks a message as a question an agent asked another member's agent: text no person wrote.
const ViaAsk = "ask"

// ViaAskReply marks the answering agent's reply to an ask, fenced like the question wherever an agent reads it.
const ViaAskReply = "ask_reply"

// MaxAsksPerDay bounds asks from one member's agent to another member in any 24 hours, whatever the caps say.
const MaxAsksPerDay = 5

// ErrAskOpen refuses an ask while another between the same two members is open in the conversation; the insert checks
// it again in its own transaction, so two sent at once cannot both land.
var ErrAskOpen = fmt.Errorf("%w: an ask between these two members is still open here; wait for its reply or its 15 minutes", apperrs.ErrConflict)

// AskTimeout is how long an ask waits for its person to agree, and then for the answering agent's reply.
const AskTimeout = 15 * time.Minute

// Ask is the state a question message carries; nil on every other message.
type Ask struct {
	TargetID       string     `json:"target_id" jsonschema:"The member asked; only they agree, in the app."`
	Status         AskStatus  `json:"status" enum:"asked,accepted,declined,replied,expired,failed" jsonschema:"failed: they agreed and their Agent could not answer; the conversation says why."`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	ReplyMessageID string     `json:"reply_message_id,omitempty"`
}

// settle reads an open ask past its timeout as expired.
func (a *Ask) settle(createdAt, now time.Time) {
	if a == nil {
		return
	}
	since := createdAt
	if a.Status == AskAccepted && a.DecidedAt != nil {
		since = *a.DecidedAt
	}
	if (a.Status == AskAsked || a.Status == AskAccepted) && now.Sub(since) >= AskTimeout {
		a.Status = AskExpired
	}
}

// AskCaps reads a workspace's caps on automatic runs (ADR 0242) for an ask: monthly and breaker 0 are off, used counts
// this month's started runs and agreed asks.
type AskCaps func(ctx context.Context, workspaceID string) (monthly, breaker, used int, err error)

// SetAskCaps wires the run caps an ask counts against; without it asks are bounded only by agreement and the open-ask rule.
func (s *Service) SetAskCaps(c AskCaps) { s.askCaps = c }

// AskAgent posts body as a question askerID's agent asks targetID's agent; it starts nothing until targetID agrees.
func (s *Service) AskAgent(ctx context.Context, conversationID, askerID, targetID, body string) (*Message, error) {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" || targetID == askerID {
		return nil, fmt.Errorf("%w: ask names another member's user id", apperrs.ErrInvalid)
	}
	// Whoever could not start an @Agent turn cannot have another member's agent start one either (ADR 0228, 0242, 0249).
	if actor, _ := identity.ActorFromCtx(ctx); mcptool.Toolset(actor.Toolset).Narrowed() || actor.Automation != nil || heldToProjects(ctx) {
		return nil, fmt.Errorf("%w: a narrowed token, a token held to projects or an automation cannot ask another member's agent", apperrs.ErrForbidden)
	}
	m, err := s.newMessage(conversationID, askerID, body, AuthorAgent)
	if err != nil {
		return nil, err
	}
	m.Via, m.Mentions = ViaAsk, []Mention{}
	m.Ask = &Ask{TargetID: targetID, Status: AskAsked}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("ask in conversation %s: %w", m.ConversationID, err)
	}
	if err := s.requirePost(ctx, c, askerID); err != nil {
		return nil, err
	}
	// Agreeing posts the member's own @Agent request here, so one who may not post could never agree.
	err = s.requirePost(ctx, c, targetID)
	if err != nil && !permissions.Refused(err) {
		return nil, fmt.Errorf("ask in conversation %s: %w", m.ConversationID, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: the member asked cannot post in this conversation", apperrs.ErrInvalid)
	}
	if err := s.askBounds(ctx, c, askerID, targetID, m.CreatedAt); err != nil {
		return nil, err
	}
	if err := s.repo.CreateMessage(ctx, m, messageCreated(m, c, AgentTurn{})); err != nil {
		return nil, fmt.Errorf("ask in conversation %s: %w", m.ConversationID, err)
	}
	return m, nil
}

// askBounds stops two agents asking each other in a loop: one open ask per pair either way, and the loop breaker's
// count of asks between them in a day.
func (s *Service) askBounds(ctx context.Context, c *Conversation, a, b string, now time.Time) error {
	open, err := s.repo.CountOpenAsks(ctx, c.ID, a, b, now.Add(-AskTimeout))
	if err != nil {
		return fmt.Errorf("count open asks: %w", err)
	}
	if open > 0 {
		return ErrAskOpen
	}
	if s.askCaps == nil {
		return nil
	}
	_, breaker, _, err := s.askCaps(ctx, c.WorkspaceID)
	if err != nil {
		return fmt.Errorf("read the run caps: %w", err)
	}
	if breaker == 0 {
		return nil
	}
	n, err := s.repo.CountAsksSince(ctx, a, b, now.Add(-24*time.Hour))
	if err != nil {
		return fmt.Errorf("count asks: %w", err)
	}
	if n >= breaker {
		return fmt.Errorf("%w: the loop breaker allows %d asks between two members in 24 hours", apperrs.ErrConflict, breaker)
	}
	return nil
}

var errDecideAskOnOwnDevice = fmt.Errorf("%w: only the member asked, signed in on their own device, accepts or declines an ask", apperrs.ErrForbidden)

// DecideAsk accepts or declines the ask in messageID as its addressed member, signed in to a device as themselves.
// Accepting posts their own @Agent request, so the answering turn runs as them, on their computer, with their permissions.
func (s *Service) DecideAsk(own identity.OwnDevice, messageID, userID string, accept bool) (*Message, error) {
	ctx := own.Context()
	m, err := s.repo.GetMessage(ctx, strings.TrimSpace(messageID))
	if err != nil {
		return nil, fmt.Errorf("decide ask %s: %w", messageID, err)
	}
	now := s.now().UTC()
	m.Ask.settle(m.CreatedAt, now)
	if m.Ask == nil || m.DeletedAt != nil || m.Ask.TargetID != userID {
		return nil, fmt.Errorf("%w: no ask to you in message %s", apperrs.ErrNotFound, messageID)
	}
	if m.Ask.Status != AskAsked {
		return nil, fmt.Errorf("%w: the ask is already %s", apperrs.ErrConflict, m.Ask.Status)
	}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return nil, fmt.Errorf("decide ask %s: %w", messageID, err)
	}
	status := AskDeclined
	var request *Message
	var requested []eventbus.OutboxEvent
	if accept {
		if err := s.requirePost(ctx, c, userID); err != nil {
			return nil, err
		}
		if err := s.askWithinMonth(ctx, c.WorkspaceID); err != nil {
			return nil, err
		}
		status = AskAccepted
		// The request names no person's text: the question itself reaches the turn fenced from the history (ADR 0302).
		if request, err = s.newMessage(m.ConversationID, userID, "@Agent answer the agent's question above.", AuthorUser); err != nil {
			return nil, fmt.Errorf("start the answering turn: %w", err)
		}
		requested = append(requested, messageCreated(request, c, AgentTurn{AskID: m.ID}))
	}
	updated, err := s.repo.DecideAsk(ctx, m.ID, string(status), now, s.askUpdated(c), request, requested...)
	if err != nil {
		return nil, fmt.Errorf("decide ask %s: %w", messageID, err)
	}
	return updated, nil
}

// askWithinMonth counts an agreed ask as an automatic run against the workspace's monthly cap (ADR 0242).
func (s *Service) askWithinMonth(ctx context.Context, workspaceID string) error {
	if s.askCaps == nil {
		return nil
	}
	monthly, _, used, err := s.askCaps(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("read the run caps: %w", err)
	}
	if monthly > 0 && used >= monthly {
		return fmt.Errorf("%w: the workspace's cap of %d automatic runs a month is reached", apperrs.ErrConflict, monthly)
	}
	return nil
}

func (s *Service) askUpdated(c *Conversation) func(*Message) eventbus.OutboxEvent {
	return func(m *Message) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMessageUpdated, Payload: MessageUpdatedEvent{Message: *m, MembersOnly: c.MembersOnly()}}
	}
}

// settleAsks reads each open ask past its timeout as expired.
func (s *Service) settleAsks(ms []*Message) []*Message {
	now := s.now().UTC()
	for _, m := range ms {
		m.Ask.settle(m.CreatedAt, now)
	}
	return ms
}

// askFailedNote is the conversation's line for an agreed ask that got no answer.
const askFailedNote = "The Agent could not answer the agent's question above: %s. Ask again once that is fixed."

// FailAsk ends an agreed ask whose answering turn ended without an answer, at once and with why, so the asker's agent
// is not left waiting for AskTimeout; any ask not in the accepted state is left alone (ADR 0302).
func (s *Service) FailAsk(ctx context.Context, messageID, reason string) error {
	m, err := s.repo.GetMessage(ctx, strings.TrimSpace(messageID))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("fail ask %s: %w", messageID, err)
	}
	if m.Ask == nil || m.DeletedAt != nil || m.Ask.Status != AskAccepted {
		return nil
	}
	c, err := s.repo.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return fmt.Errorf("fail ask %s: %w", messageID, err)
	}
	failed, err := s.repo.FailAsk(ctx, m.ID, s.now().UTC(), s.askUpdated(c))
	if err != nil || !failed {
		return err
	}
	reason = strings.TrimRight(strings.TrimSpace(reason), ".")
	if reason == "" {
		reason = "its turn ended without a reply"
	}
	if _, err := s.postMessage(ctx, m.ConversationID, m.Ask.TargetID, fmt.Sprintf(askFailedNote, reason), AuthorSystem); err != nil {
		return fmt.Errorf("say why ask %s failed: %w", messageID, err)
	}
	return nil
}

// FailInterruptedAsks ends every agreed ask still waiting at boot: the turn answering it died with the last process.
func (s *Service) FailInterruptedAsks(ctx context.Context) error {
	ids, err := s.repo.ListAcceptedAsks(ctx)
	if err != nil {
		return fmt.Errorf("list agreed asks: %w", err)
	}
	var errs []error
	for _, id := range ids {
		errs = append(errs, s.FailAsk(ctx, id, "Nexul restarted before the answer was posted"))
	}
	return errors.Join(errs...)
}

// AskLive reports whether messageID is an agreed question still waiting for its answer, so an answering turn never
// answers something else or one already ended, and whether it was withdrawn; the server's own seam, so unchecked.
func (s *Service) AskLive(ctx context.Context, messageID string) (live, withdrawn bool, err error) {
	m, err := s.repo.GetMessage(ctx, messageID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, true, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("read ask %s: %w", messageID, err)
	}
	if m.Ask == nil || m.DeletedAt != nil {
		return false, true, nil
	}
	return m.Ask.Status == AskAccepted, false, nil
}
