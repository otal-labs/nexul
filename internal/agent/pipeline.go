package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// TopicAgentStream is the live-hub topic for ephemeral turn snapshots; never persisted.
const TopicAgentStream = "chat.agent.stream"

// StreamFrame is TopicAgentStream's payload.
type StreamFrame struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	Text           string `json:"text"`
	Streaming      bool   `json:"streaming"`
	// Activity is the latest step's summary since the last text, so the bubble reads "Read main.go" instead of a bare timer.
	Activity     string               `json:"activity,omitempty"`
	ActivityKind harness.ActivityKind `json:"activity_kind,omitempty"`
	ActivityTool string               `json:"activity_tool,omitempty"`
	// ActivityCallID names the tool call, so its result replaces the call in the bubble's steps instead of following it.
	ActivityCallID string `json:"activity_call_id,omitempty"`
	// ActivityText is a reasoning step's whole text, which the bubble shows; Activity stays its one-line preview.
	ActivityText string `json:"activity_text,omitempty"`
	// Handoff is set only on the frame for a hand-off that changed; the web merges it by id.
	Handoff *chat.Handoff `json:"handoff,omitempty"`
	// QueuedMessageID names the request message of a turn that started or stopped waiting in the harness's queue, as
	// Queued says; such a frame carries nothing else and leaves the bubble alone.
	QueuedMessageID string `json:"queued_message_id,omitempty"`
	Queued          bool   `json:"queued,omitempty"`
	// TicketID names a ticket thread's ticket, so its board card shows the turn as work under way.
	TicketID string `json:"ticket_id,omitempty"`
	// Background, when set, is whether the ticket thread has harness work running past its turn; the frame carries nothing else.
	Background *bool `json:"background,omitempty"`
}

// Conversation is the pipeline's slice of a chat conversation (ADR 0017 seam onto chat).
type Conversation struct {
	ID             string
	WorkspaceID    string
	IsTicketThread bool
	TicketID       string
	IsDocThread    bool
	DocID          string
	// ProjectID is set for a thread that belongs to a project directly (an interview thread) rather than through a ticket or doc.
	ProjectID string
	// ProjectName is ProjectID's project name, "" when unread; Name is a channel's name, "" for any other kind.
	ProjectName string
	Name        string
	ThreadID    string
	SyncedAt    time.Time
	// SeenMarker is the newest harness turn a turn here saw end on ThreadID, a harness.TurnResult.Marker, "" before any; with
	// chat turns under way it holds those too (seenMark).
	SeenMarker string
}

// ConversationMessage is one prior message, before its author's display name is resolved.
type ConversationMessage struct {
	ID         string
	AuthorID   string
	AuthorKind string
	Body       string
	CreatedAt  time.Time
	// Note is the markdown file a note carries, nil for any other message (ADR 0108).
	Note *NoteFile
	// Via names the harness a person's message was relayed from, empty for one written in Nexul; on a bot's message it
	// names the bot behind an overridden name instead.
	Via string
	// AuthorName is the name a bot's or an external message showed, the only name either has.
	AuthorName string
}

// NoteFile is a note's markdown file, read as text: it never travels as an attachment.
type NoteFile struct {
	Name     string
	Markdown string
}

// Conversations is the pipeline's consumer-side seam onto chat (ADR 0017).
type Conversations interface {
	GetConversation(ctx context.Context, id string) (Conversation, error)
	MessagesSince(ctx context.Context, conversationID string, since time.Time) ([]ConversationMessage, error)
	SetThread(ctx context.Context, conversationID, threadID string) error
	// MarkSynced notes the messages in held as sent, the newest of them made at at; MessagesSince leaves those out.
	MarkSynced(ctx context.Context, conversationID string, at time.Time, held []string) error
	// PostAgentReply stores the reply and the work it handed off, nil for none, and returns the posted message's id.
	PostAgentReply(ctx context.Context, conversationID, viaUserID, body string, handoffs []harness.Handoff) (string, error)
	// FailAsk ends agreed ask askID, still unanswered, with why its answering turn gave none.
	FailAsk(ctx context.Context, askID, reason string) error
	// PostAskReply is PostAgentReply for the final reply of the turn answering ask askID, which it closes, and no other.
	PostAskReply(ctx context.Context, conversationID, viaUserID, askID, body string, handoffs []harness.Handoff) (string, error)
	PostSystemMessage(ctx context.Context, conversationID, viaUserID, body string) error
	// AskLive reports whether an agreed ask still waits for its answer, and whether its question was deleted.
	AskLive(ctx context.Context, messageID string) (live, withdrawn bool, err error)
	// PostUserMessage posts as userID themselves: the answer to an Agent question is the user's own message.
	PostUserMessage(ctx context.Context, conversationID, userID, body string) error
	// PostHarnessMessage relays a message userID wrote in the harness itself, at the time written; once per key.
	PostHarnessMessage(ctx context.Context, conversationID, userID, body, via, key string, at time.Time) error
	// MarkSeen records the newest harness turn seen to end on the conversation's thread.
	MarkSeen(ctx context.Context, conversationID, marker string) error
	// ConversationsWithOpenTurns are those whose seen marker records chat turns under way, which a boot finds cut off.
	ConversationsWithOpenTurns(ctx context.Context) ([]Conversation, error)
	// ConversationByThread is the conversation whose harness thread is threadID; ErrNotFound for none.
	ConversationByThread(ctx context.Context, threadID string) (Conversation, error)
	// QuestionAsker is whom the Agent question requestID was asked for, from its card; ErrNotFound when none names it.
	QuestionAsker(ctx context.Context, conversationID, requestID string) (string, error)
}

// Observer receives one turn's lifecycle; callers that keep their own record of a turn (a play's trail) implement it.
type Observer interface {
	// OnOpening names the harness session the prompt is about to go to, before the harness has it, and "" when the
	// harness then refuses it.
	OnOpening(sessionID string)
	OnStarted(sessionID string)
	OnActivity(a harness.Activity)
	// OnSnapshot carries no payload: it is the heartbeat a silence timeout resets on.
	OnSnapshot()
	// OnQuestion means the turn is waiting on the user; it is not terminal, the harness keeps the turn open.
	OnQuestion(q harness.Question)
	// OnAnswered is a question answered in the harness's own app, never through Nexul's Answer.
	OnAnswered(a harness.AnsweredQuestion)
	OnFinished(result harness.TurnResult, replyMessageID string)
}

type nopObserver struct{}

func (nopObserver) OnOpening(string)                      {}
func (nopObserver) OnStarted(string)                      {}
func (nopObserver) OnActivity(harness.Activity)           {}
func (nopObserver) OnSnapshot()                           {}
func (nopObserver) OnQuestion(harness.Question)           {}
func (nopObserver) OnAnswered(harness.AnsweredQuestion)   {}
func (nopObserver) OnFinished(harness.TurnResult, string) {}

// TargetResolver is the pipeline's seam onto pairing.
type TargetResolver interface {
	ResolveConfirmedTarget(ctx context.Context, userID string, target pairing.ResolvedTarget) (*pairing.ResolvedTarget, error)
	ResolveTarget(ctx context.Context, userID, projectID string) (*pairing.ResolvedTarget, error)
	// ResolveTargetOverride pins the computer, provider, and model a turn resolves against, checked against
	// the caller's own; plain strings, not a TargetOverride, so pairing's implementation needs no agent import.
	ResolveTargetOverride(ctx context.Context, userID, projectID, computerID, provider, model string, options []harness.OptionSetting) (*pairing.ResolvedTarget, error)
	// OpenGuestRun points target at an instance of its own when userID runs on someone else's computer or toolset is
	// narrowed, and returns what removes it once the turn ends (ADR 0210, ADR 0228).
	OpenGuestRun(ctx context.Context, userID string, computer pairing.Computer, client harness.Client, target *harness.Target, toolset mcptool.Toolset) (func(context.Context), error)
	// HoldRun readies target for a turn held to the workspace's and project's rules, nil when there are none; it comes before
	// OpenGuestRun, which opens the instance that asks. ResumeHold takes up the hold on a session followed again (ADR 0510).
	HoldRun(ctx context.Context, workspaceID, projectID string, computer pairing.Computer, target *harness.Target, answering bool) (*pairing.HeldRun, error)
	ResumeHold(ctx context.Context, computer pairing.Computer, session string) (*pairing.HeldRun, error)
}

// TargetOverride pins a turn's computer, provider, and model, chosen for one run instead of derived from
// the caller's project link or pairing defaults (a play's own run dialog, ticket 31).
type TargetOverride struct {
	ComputerID       string
	HarnessProjectID string
	Worktree         bool
	Provider         string
	Model            string
	ModelOptions     []harness.OptionSetting
	// ThreadID is the harness thread a run's follow-up turns go on; empty means the conversation's own.
	ThreadID string
}

// Ticket is the slice of a ticket the pipeline needs to name it, attach its images, and resolve its project.
type Ticket struct {
	ProjectID string
	// Key is the ticket's key, or its id when its project has no prefix.
	Key   string
	Title string
	// Body is markdown, read only for the images it embeds.
	Body string
	// Done is true when the ticket's column is in the done stage; its thread is then settled once no turn runs.
	Done bool
	// Mailed is a ticket whose title and body a stranger wrote: a received email, or a chat message no person wrote.
	Mailed bool
	// Posted is a Mailed ticket filed from such a chat message rather than an email.
	Posted bool
	// Requested is a Mailed ticket promoted from a public feedback board's request.
	Requested bool
	// Submitted is a Mailed ticket sent through a public intake form rather than an email.
	Submitted bool
	// Reported is a Mailed ticket error tracking opened from an app's error event.
	Reported bool
	// Deployed is a Mailed ticket a deployed stack filed on its own token.
	Deployed bool
}

// TicketReader is the agent pipeline's seam onto tickets (ADR 0017).
type TicketReader interface {
	Get(ctx context.Context, id string) (Ticket, error)
}

// Doc is the slice of a doc the pipeline needs to name it, attach its images, and resolve its project.
type Doc struct {
	ProjectID    string
	Title        string
	BodyMarkdown string
}

// DocReader is the agent pipeline's seam onto docs (ADR 0017).
type DocReader interface {
	Get(ctx context.Context, id string) (Doc, error)
	// Clarified is true once the doc's newest clarification round found no gaps left or was closed.
	Clarified(ctx context.Context, id string) (bool, error)
}

// UserReader resolves a user id to a display label for context lines (ADR 0017 seam onto auth/users).
type UserReader interface {
	Login(ctx context.Context, userID string) (string, error)
}

// MemoriesReader is the pipeline's seam onto memories (ADR 0017); a memory belongs to one project (ADR 0099).
type MemoriesReader interface {
	ListMemories(ctx context.Context, projectID string) ([]MemoryItem, error)
}

// Templates reads the instance's agent_prompt templates; templates.Service satisfies it.
type Templates interface {
	Effective(ctx context.Context, kind, key string) (string, error)
}

// LivePublisher is the ephemeral live-hub seam; streaming bypasses the outbox.
type LivePublisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// Config wires the agent pipeline.
type Config struct {
	// Shutdown closes as the server begins to stop, before it closes the way to any computer; nil never does.
	Shutdown      <-chan struct{}
	Conversations Conversations
	Targets       TargetResolver
	Harnesses     harness.Registry
	// Tickets is optional; a nil Tickets means ticket threads skip ticket context rather than failing the turn.
	Tickets TicketReader
	// Docs is optional; a nil Docs means doc threads run without doc context rather than failing the turn.
	Docs  DocReader
	Users UserReader
	// Memories is optional; a nil Memories means a mention names no memories rather than failing the turn.
	Memories MemoriesReader
	// Attachments is optional; nil means images embedded in a ticket or doc body are not attached.
	Attachments AttachmentReader
	// Templates is optional; nil, or a failed read, means the code's DefaultIntro and DefaultFooter.
	Templates Templates
	Live      LivePublisher
	Logger    *slog.Logger
	Now       func() time.Time
}

// Service is the agent pipeline: reacts to @Agent mentions and runs a turn.
type Service struct {
	conversations Conversations
	targets       TargetResolver
	harnesses     harness.Registry
	tickets       TicketReader
	docs          DocReader
	users         UserReader
	memories      MemoriesReader
	attachments   AttachmentReader
	templates     Templates
	live          LivePublisher
	shutdown      <-chan struct{}
	log           *slog.Logger
	now           func() time.Time

	mu     sync.Mutex
	active map[string][]*activeTurn // conversationID -> its in-flight turns, oldest first, for Interrupt and Answer
	ended  map[string]endedTurn     // ticket or doc id -> its thread's last turn, until that thread is settled
	// following holds the conversations a catch-up was started on, until its turn ends (ADR 0127).
	following map[string]bool
	// held is the news on the threads where a turn is being taken back, per conversation.
	held map[string]*heldNews
	// background holds the ticket threads, by harness thread, the harness reports work running on past its turn.
	background map[string]backgroundWork
	// cutTurns are the chat turns a restart cut off that nobody has followed to their end yet, per conversation.
	cutTurns map[string][]openTurnRecord
	// cutDue are the computers whose cut turns wait for the conversation to be free.
	cutDue    map[string][]string
	follower  ThreadFollower
	continuer RunContinuer

	// openTurns is what each conversation's seen marker holds while chat turns are under way on it, under seenMu.
	seenMu    sync.Mutex
	openTurns map[string]seenMark
}

// NewService wires the agent pipeline.
func NewService(cfg Config) *Service {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{
		conversations: redactedConversations{cfg.Conversations},
		targets:       cfg.Targets,
		harnesses:     cfg.Harnesses,
		tickets:       cfg.Tickets,
		docs:          cfg.Docs,
		users:         cfg.Users,
		memories:      cfg.Memories,
		attachments:   cfg.Attachments,
		templates:     cfg.Templates,
		live:          redact.Live{Publisher: cfg.Live},
		shutdown:      cfg.Shutdown,
		log:           cfg.Logger,
		now:           cfg.Now,
		active:        map[string][]*activeTurn{},
		ended:         map[string]endedTurn{},
		following:     map[string]bool{},
		held:          map[string]*heldNews{},
		background:    map[string]backgroundWork{},
		cutTurns:      map[string][]openTurnRecord{},
		cutDue:        map[string][]string{},
		openTurns:     map[string]seenMark{},
	}
}

// mentionPayload/messageCreatedPayload decode chat.message.created's wire shape (ADR 0017) without importing chat.
type mentionPayload struct {
	Kind string `json:"kind"`
}

type messageCreatedPayload struct {
	Message struct {
		ID             string           `json:"id"`
		ConversationID string           `json:"conversation_id"`
		AuthorID       string           `json:"author_id"`
		AuthorKind     string           `json:"author_kind"`
		Body           string           `json:"body"`
		Mentions       []mentionPayload `json:"mentions"`
		DeletedAt      *time.Time       `json:"deleted_at,omitempty"`
		DiffLine       *fence.DiffLine  `json:"diff_line"`
	} `json:"message"`
	Queue      bool   `json:"queue"`
	ComputerID string `json:"computer_id"`
	AskID      string `json:"ask_id"`
}

// mentionAgentKind mirrors chat.MentionAgent's wire value.
const mentionAgentKind = "agent"

// mailVia is the via chat stores on a comment that arrived as a reply by email.
const mailVia = "email"

// askVia and askReplyVia mirror chat.ViaAsk and chat.ViaAskReply: an agent's question to another member's agent, and its reply.
const (
	askVia      = "ask"
	askReplyVia = "ask_reply"
)

// leftRunningLine closes a reply whose turn stopped waiting for work it handed off (ADR 0116).
const leftRunningLine = "Part of this work is still running in T3 Code."

// chatSilence ends a chat turn whose harness has sent nothing for this long; a turn that keeps reporting has no ceiling.
const chatSilence = 15 * time.Minute

// HandleMessageCreated is the chat.message.created bus subscription.
func (s *Service) HandleMessageCreated(ctx context.Context, ev eventbus.Event) error {
	var p messageCreatedPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	// Only human messages trigger a turn: the pipeline's own replies say "@Agent" too and would re-trigger forever.
	if p.Message.AuthorKind != "user" || p.Message.DeletedAt != nil || !mentionsAgent(p.Message.Mentions) {
		return nil
	}
	// ponytail: fire-and-forget, a turn runs minutes and must not block the bus handler.
	req := TurnRequest{ConversationID: p.Message.ConversationID, ViaUserID: p.Message.AuthorID, RequestBody: p.Message.DiffLine.Above(p.Message.Body),
		RequestMessageID: p.Message.ID, Queue: p.Queue, AskID: p.AskID}
	if p.ComputerID != "" {
		req.Target = &TargetOverride{ComputerID: p.ComputerID}
	}
	// The turn outlives the handler, but keeps the asks of the call that posted the mention (ADR 0236).
	logging.Go(s.log, "agent answer mention", func() { s.answerMention(eventbus.WithHeldTo(context.Background(), eventbus.HeldTo(ctx)), req) })
	return nil
}

// answerMention continues the conversation's ended run when the continuer takes the mention, else runs a chat turn.
func (s *Service) answerMention(ctx context.Context, req TurnRequest) {
	s.mu.Lock()
	continuer := s.continuer
	s.mu.Unlock()
	// An agreed ask is the member's own Agent's to answer, never the run of whoever started one in this thread (ADR 0302).
	if req.AskID == "" && continuer != nil && continuer.ContinueThread(ctx, s.mentionOf(req)) {
		return
	}
	if req.AskID == "" {
		s.runChatTurn(ctx, req)
		return
	}
	s.answerAsk(ctx, req)
}

// answerAsk runs the turn answering an agreed ask and, when it ends with no reply posted (no computer, an offline one,
// a turn that failed or was stopped), ends the ask at once with the reason rather than leave it to expire (ADR 0302).
func (s *Service) answerAsk(ctx context.Context, req TurnRequest) {
	outcome := &turnOutcome{}
	req.Observer = outcome
	s.runChatTurn(ctx, req)
	if outcome.replyID != "" {
		return
	}
	reason := "its turn ended without a reply"
	if outcome.result != nil && outcome.result.LastError != "" {
		reason = outcome.result.LastError
	}
	if err := s.conversations.FailAsk(context.WithoutCancel(ctx), req.AskID, reason); err != nil {
		s.log.Error("agent: end an unanswered ask failed", "ask", req.AskID, "error", err)
	}
}

// mentionOf is req as the continuer weighs it; a conversation that can't be read names no thread, and its turn reports why.
func (s *Service) mentionOf(req TurnRequest) Mention {
	m := Mention{ConversationID: req.ConversationID, MessageID: req.RequestMessageID, UserID: req.ViaUserID, Message: req.RequestBody}
	if req.Target != nil {
		m.ComputerID = req.Target.ComputerID
	}
	if conv, err := s.conversations.GetConversation(context.Background(), req.ConversationID); err == nil {
		m.ThreadID, m.WorkspaceID = conv.ThreadID, conv.WorkspaceID
		if conv.IsTicketThread {
			m.TicketID = conv.TicketID
		}
	}
	return m
}

// runChatTurn runs a chat-started turn under chat's silence window; cancelling on return releases a turn the window ended.
func (s *Service) runChatTurn(parent context.Context, req TurnRequest) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	req.Silence = chatSilence
	s.RunTurn(ctx, req)
}

func mentionsAgent(mentions []mentionPayload) bool {
	for _, m := range mentions {
		if m.Kind == mentionAgentKind {
			return true
		}
	}
	return false
}

// TurnRequest is one Agent turn to run on a conversation, as ViaUserID.
type TurnRequest struct {
	ConversationID string
	ViaUserID      string
	// RequestBody is the message the turn answers; empty for a play run's start, whose request is the play itself.
	RequestBody string
	// RequestMessageID is that message's id, which the thread marks while the harness queues the turn; "" for none.
	RequestMessageID string
	// AskID is the question another member's agent asked that this turn answers; the turn runs only while it is live.
	AskID string
	// Queue keeps such a turn waiting behind the turn under way; without it the harness's queue steers it into that turn.
	Queue bool
	// Play is set for a play run: it names the run's memories and replaces the conversation history (ADR 0111).
	Play *PlayContext
	// Target is optional; nil means resolve the caller's own project link or pairing defaults as usual.
	Target *TargetOverride
	// Observer is optional; nil means nobody keeps a record beyond the conversation itself.
	Observer Observer
	// Silence ends the turn after this long without a harness update, paused while a question waits; zero means the caller times it.
	Silence time.Duration
	// Answer is set when the turn delivers an answer to a question its earlier turn ended under.
	Answer *harness.PendingAnswer
	// Watch follows the turn already running on the conversation's thread, sending nothing; a restart lost its watcher.
	Watch bool
	// Since makes a Watch catch up from the first harness turn after this marker instead of following the newest.
	Since string
	// TurnID is the caller's own id for the turn, which a Watch after a restart finds it by, or ends SessionGone when the
	// harness never got it; empty lets the harness name it.
	TurnID string
	// OnlyTurn ends a Watch SessionGone when TurnID's turn is not on the thread, rather than follow the newest one there.
	OnlyTurn bool
	// Seen says TurnID's turn was followed before; a Watch that finds none under that id follows the newest there.
	Seen bool
	// Of is what the ids of all of the same run's turns start with, which such a Watch prefers.
	Of string
	// OfUntil closes once the run goes on, from when a TakeBack looks for TurnID's turn alone.
	OfUntil <-chan struct{}
	// Aside follows a turn on a thread the conversation has moved on from, which stays off that thread.
	Aside bool
	// KeepThread continues Target's harness thread, or without a Target the conversation's, or nothing: one that is gone
	// or was never there ends the turn SessionGone.
	KeepThread bool
	// NewThread starts a harness thread of its own, which becomes the conversation's, so the turn carries nothing said before.
	NewThread bool
	// Toolset narrows the MCP tools a play run's turn is served; empty or full serves them all (ADR 0228).
	Toolset mcptool.Toolset
	// SaidChecked is that the run's record last said its tool calls are checked against rules, so a turn that isn't says so.
	SaidChecked bool
	// SteerOnly makes the turn a steer of the turn under way on the conversation: it is asked right before the steer,
	// and the turn is stopped rather than ever run on its own (ADR 0273).
	SteerOnly func() bool
	// From is whose words the turn carries when they are not ViaUserID's: a teammate's steer or typed answer, named as the
	// request's author, and whose linked images are never read under ViaUserID's access (ADR 0273, ADR 0568).
	From string
}

// ownSession is a turn on a thread that is not, or no more, the conversation's own.
func (r TurnRequest) ownSession() bool { return r.AskID != "" || r.Aside }

// RunTurn runs one Agent turn and blocks until it ends; every failure surfaces as a system message or a log line.
func (s *Service) RunTurn(ctx context.Context, req TurnRequest) {
	outcome := &turnOutcome{}
	tracked := tracksOpen(req)
	obs := cmp.Or[Observer](req.Observer, outcome)
	failed := func(reason string) {
		obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: reason}, "")
	}
	conversationID, viaUserID := req.ConversationID, req.ViaUserID
	conv, err := s.conversations.GetConversation(ctx, conversationID)
	if err != nil {
		s.log.Error("agent: get conversation failed", "conversation", conversationID, "error", err)
		failed(fmt.Sprintf("get conversation: %v", err))
		return
	}

	if s.askWithdrawn(ctx, req) {
		failed("the agent's question was withdrawn")
		return
	}

	ownSession := req.ownSession()
	conv, currentThread := s.moveToThread(ctx, conv, req)
	if tracked {
		defer s.keepOpen(ctx, conv, &req, outcome)()
	}

	opened, takeBack := s.showWorking(ctx, conversationID, conv.TicketID)
	defer takeBack()

	thread, projectID := s.loadThreadTarget(ctx, conv, viaUserID)
	if projectID == "" {
		projectID = conv.ProjectID
	}

	// Failure posts stay on ctx: the window cancels setupCtx when it cuts setup off, and a post on it would fail.
	setupCtx, abort, disarm := setupWindow(ctx, req.Silence)
	defer abort(nil)
	defer disarm()
	target, err := s.resolveWithin(ctx, setupCtx, viaUserID, projectID, req)
	if err != nil {
		s.replyNotConfigured(ctx, conversationID, viaUserID, err)
		obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: err.Error(), Unreached: offline(err)}, "")
		return
	}
	client, ok := s.harnesses[target.Computer.Kind]
	if !ok {
		reason := fmt.Sprintf("no client for harness kind %q", target.Computer.Kind)
		s.postSystemMessage(ctx, conversationID, viaUserID, "Agent turn failed to start: "+reason)
		failed(reason)
		return
	}
	prompts, read, err := s.turnPrompts(ctx, setupCtx, client, target.Computer, conv, thread, projectID, req)
	if err != nil {
		s.log.Error("agent: list context messages failed", "conversation", conversationID, "error", err)
		failed(fmt.Sprintf("list context messages: %v", err))
		return
	}
	if lacksThread(conv.ThreadID, req) {
		obs.OnFinished(noThread(req), "")
		return
	}

	turn := &activeTurn{client: client, answered: make(chan struct{}, 1), requestMessageID: req.RequestMessageID, queue: req.Queue, ticketID: conv.TicketID, heldTo: eventbus.HeldTo(ctx), steer: req.SteerOnly != nil, viaUserID: viaUserID, askID: req.AskID, target: harness.Target{
		Session:      target.Computer.Session(),
		ProjectID:    target.HarnessProjectID,
		Provider:     target.Provider,
		Model:        target.Model,
		ModelOptions: target.ModelOptions,
		SessionID:    conv.ThreadID,
		Worktree:     target.Worktree,
		Since:        req.Since,
		KeepSession:  req.KeepThread,
		TurnID:       turnID(req),
		OnlyTurn:     req.OnlyTurn,
		Seen:         req.Seen,
		Of:           req.Of,
	}}
	turn.sentAs = turn.target.TurnID
	turn.target.Opening = s.opening(ctx, conv, turn, &currentThread, ownSession || turn.steer, obs)
	turn.target.Opening = s.notedOpening(ctx, tracked, conversationID, req.TurnID, target.Computer.ID, turn.target.Opening)
	turn.abort = abortable(req, abort)
	if reason := s.steerRefusal(conversationID, viaUserID, target.Computer, turn); reason != "" {
		failed(reason)
		return
	}
	closeComputer, err := s.openOnComputer(ctx, setupCtx, req, conv, projectID, target.Computer, turn, obs)
	if err != nil {
		obs.OnFinished(notReadied(req, err), "")
		return
	}
	defer closeComputer()
	turn.computerID, turn.ownerID, turn.viaUserID = target.Computer.ID, target.Computer.UserID, viaUserID
	s.setActive(conversationID, turn)
	defer s.endTurn(ctx, conv, turn)

	result, err := s.openTurn(setupCtx, turn, threadTitle(conv, thread), prompts, req.Watch)
	disarm()
	if err != nil {
		s.agentDone(turn, neverWent(req, turn, err))
		s.takeBack(ctx, conv, viaUserID, turn, err, ownSession)
		if setupCtx.Err() != nil && ctx.Err() == nil {
			err = context.Cause(setupCtx)
		}
		s.openFailed(ctx, req, err, turn.opened != "", obs)
		return
	}
	opened()
	s.recordStart(ctx, conversationID, currentThread, turn, result, read, !ownSession)
	s.readTurn(ctx, conversationID, viaUserID, turn, result.Updates, req, obs)
}

// readTurn reads an opened turn to its end: a steer-only one into the turn under way, any other to its own reply.
func (s *Service) readTurn(ctx context.Context, conversationID, viaUserID string, turn *activeTurn, updates <-chan harness.Update, req TurnRequest, obs Observer) {
	window := newSilenceWindow(req.Silence, turn.answered)
	if turn.steer {
		obs.OnFinished(s.drainSteer(ctx, conversationID, turn, updates, window, req.SteerOnly), "")
		return
	}
	obs.OnStarted(turn.target.SessionID)

	finalText, handoffs, term := s.drainTurn(ctx, turn, conversationID, viaUserID, updates, obs, window)
	s.lastRefusals(ctx, turn, obs)
	// Only an end heard from the harness carries a marker.
	s.agentDone(turn, turn.agentDone || term != nil && term.Marker != "" && !term.LeftRunning)
	s.setQueued(ctx, conversationID, turn, false)
	s.finishTurn(ctx, conversationID, viaUserID, finalText, handoffs, term, obs, turn)
	if !req.Aside {
		s.markSeenOn(ctx, conversationID, turn.target.SessionID, turn.client, term)
	}
}

// markSeenOn records how far a turn saw threadID end, so only later work there reads as news; a failure is only logged. It
// says nothing of another thread the conversation has moved to since: two turns that start at once each make one. Nor does
// it take the conversation back from a later turn, which can be heard to end first when the one before it lost its
// connection, so the marker is read and written in one go.
func (s *Service) markSeenOn(ctx context.Context, conversationID, threadID string, client harness.Client, term *harness.TurnResult) {
	if term == nil || term.Marker == "" {
		return
	}
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	conv, err := s.conversations.GetConversation(ctx, conversationID)
	if err != nil {
		s.log.Warn("agent: read the conversation to mark its thread seen failed", "conversation", conversationID, "error", err)
		return
	}
	if conv.ThreadID != threadID {
		return
	}
	if o, ok := client.(harness.MarkerOrderer); ok && o.MarkerOrder(term.Marker) < o.MarkerOrder(parseSeen(conv.SeenMarker).Since) {
		return
	}
	s.saveSeen(ctx, conversationID, func(m *seenMark) { m.Since = term.Marker })
}

// noThread ends a turn that needs the conversation's harness thread on one that never had one.
func noThread(req TurnRequest) harness.TurnResult {
	if req.KeepThread {
		return harness.TurnResult{State: harness.TurnError, LastError: harness.ErrSessionGone.Error(), SessionGone: true}
	}
	return harness.TurnResult{State: harness.TurnError, LastError: "the conversation has no harness thread to follow"}
}

// openFailed ends a turn the harness would not open; a caller that asked to keep the thread decides what a gone one
// means, so the thread hears nothing then.
func (s *Service) openFailed(ctx context.Context, req TurnRequest, err error, sent bool, obs Observer) {
	if (req.KeepThread || req.Watch && (req.TurnID != "" || req.Since != "")) && errors.Is(err, harness.ErrSessionGone) {
		obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: err.Error(), SessionGone: true}, "")
		return
	}
	if errors.Is(err, errStoppedOpening) {
		s.postSystemMessage(ctx, req.ConversationID, req.ViaUserID, "Agent turn interrupted.")
		obs.OnFinished(harness.TurnResult{State: harness.TurnInterrupted}, "")
		return
	}
	// Whoever cancelled the turn itself has told the thread why.
	if !s.shuttingDown() && !cancelledWithCause(ctx) {
		s.postSystemMessage(ctx, req.ConversationID, req.ViaUserID, fmt.Sprintf("Agent turn failed to %s: %v", startVerb(req), err))
	}
	// A turn only looked for, or never sent, says nothing of itself while its harness can't be reached.
	unreached := (req.Watch || !sent) && errors.Is(err, apperrs.ErrRetryable)
	obs.OnFinished(harness.TurnResult{State: harness.TurnError, LastError: err.Error(), Unreached: unreached}, "")
}

// notReadied is how a turn ends whose computer could not be readied for it. Nothing was sent, so an answer waits for one that
// can take it in a moment.
func notReadied(req TurnRequest, err error) harness.TurnResult {
	return harness.TurnResult{State: harness.TurnError, LastError: err.Error(), Unreached: req.Answer != nil && errors.Is(err, apperrs.ErrRetryable)}
}

// lacksThread is a turn that must follow or keep the conversation's harness thread on one that never had one.
func lacksThread(threadID string, req TurnRequest) bool {
	return threadID == "" && (req.Watch || req.KeepThread)
}

// openSharedRun points a fresh turn on someone else's computer at an instance of its own and says in the thread whose
// computer it runs on; a turn that follows one already running changes nothing (ADR 0210).
func (s *Service) openSharedRun(ctx, setupCtx context.Context, req TurnRequest, computer pairing.Computer, client harness.Client, target *harness.Target) (func(context.Context), error) {
	// A steer joins a turn that already has its own token and instance, so it opens neither.
	if req.Watch || req.SteerOnly != nil {
		return func(context.Context) {}, nil
	}
	closeGuest, err := s.targets.OpenGuestRun(setupCtx, req.ViaUserID, computer, client, target, req.Toolset)
	if err != nil {
		s.postSystemMessage(ctx, req.ConversationID, req.ViaUserID, "Agent turn failed to start: "+err.Error())
		return nil, err
	}
	if computer.UserID != "" && computer.UserID != req.ViaUserID {
		s.postSystemMessage(ctx, req.ConversationID, req.ViaUserID, s.sharedRunLine(ctx, req.ViaUserID, computer))
	}
	return closeGuest, nil
}

// sharedRunLine names who runs a turn on whose computer, wherever such a run appears (ADR 0210).
func (s *Service) sharedRunLine(ctx context.Context, starterID string, computer pairing.Computer) string {
	if s.users == nil {
		return "Run on someone else's " + computer.Name
	}
	starter, err := s.users.Login(ctx, starterID)
	if err != nil {
		starter = "someone"
	}
	owner, err := s.users.Login(ctx, computer.UserID)
	if err != nil {
		owner = "its owner"
	}
	return fmt.Sprintf("Run by %s using %s's %s", starter, owner, computer.Name)
}

// openTurn starts the turn, or with watch follows the one already running on its session. A turn given up just as the
// harness answered is open there with nobody to follow it, so its prompt counts as unanswered.
func (s *Service) openTurn(ctx context.Context, turn *activeTurn, title string, prompts harness.TurnPrompts, watch bool) (harness.StartResult, error) {
	var result harness.StartResult
	var err error
	if watch {
		result, err = turn.client.Watch(ctx, turn.target)
	}
	if !watch {
		result, err = turn.client.StartTurn(ctx, turn.target, title, prompts)
	}
	s.mu.Lock()
	turn.abort = nil
	cause := context.Cause(ctx)
	s.mu.Unlock()
	// The prompt a boot looks for is out already, and its agent may start only after the look was given up.
	looked := watch && turn.target.TurnID != ""
	if cause == nil || !looked && (watch || err != nil) {
		return result, err
	}
	turn.opened = cmp.Or(result.SessionID, turn.target.SessionID)
	return harness.StartResult{}, &harness.UnansweredError{Err: cause}
}

// abortable is abort for a turn a Stop gives up while it opens. A watch of whatever runs there, and an answer, which may
// have set a run of the harness's own going again, are interrupted on their session instead.
func abortable(req TurnRequest, abort context.CancelCauseFunc) context.CancelCauseFunc {
	if req.Watch && !req.OnlyTurn || req.Answer != nil {
		return nil
	}
	return abort
}

// turnID is the id a turn's prompt goes out under, so it can be found again; a watch looks only for one it was given.
func turnID(req TurnRequest) string {
	if req.Watch {
		return req.TurnID
	}
	return cmp.Or(req.TurnID, ids.New())
}

func startVerb(req TurnRequest) string {
	if req.Watch {
		return "reconnect"
	}
	return "start"
}

// setupWindow cuts off the harness calls made before the stream exists, which have no HTTP timeout, after d; zero is no
// bound. abort cuts them off sooner, and disarm lifts the bound once the stream is there.
func setupWindow(ctx context.Context, d time.Duration) (_ context.Context, abort context.CancelCauseFunc, disarm func() bool) {
	bounded, cancel := context.WithCancelCause(ctx)
	if d <= 0 {
		return bounded, cancel, func() bool { return false }
	}
	t := time.AfterFunc(d, func() {
		defer logging.Recover(logging.FromCtx(ctx), "agent answer timer")
		cancel(fmt.Errorf("the harness did not answer within %s", d))
	})
	return bounded, cancel, t.Stop
}

// threadTitle names a freshly created harness session after what the conversation is about, never its raw id.
func threadTitle(conv Conversation, target *threadTarget) string {
	if target != nil && target.title != "" {
		return target.title
	}
	if conv.ProjectName != "" {
		return "Interview: " + conv.ProjectName
	}
	if conv.Name != "" {
		return "#" + conv.Name
	}
	return "Nexul chat"
}

// resolveWithin resolves the turn's target inside the setup window, naming the window's cut-off rather than a bare cancel.
func (s *Service) resolveWithin(ctx, setupCtx context.Context, userID, projectID string, req TurnRequest) (*pairing.ResolvedTarget, error) {
	target, err := s.resolveTarget(setupCtx, userID, projectID, req)
	// A followed run's computer may be seconds from reconnecting, as at boot, when no app has yet (ADR 0127).
	for waited := time.Duration(0); req.Watch && offline(err) && waited < watchReconnectWait && setupCtx.Err() == nil; waited += watchReconnectEvery {
		select {
		case <-setupCtx.Done():
		case <-time.After(watchReconnectEvery):
		}
		target, err = s.resolveTarget(setupCtx, userID, projectID, req)
	}
	if err != nil && setupCtx.Err() != nil && ctx.Err() == nil {
		return nil, context.Cause(setupCtx)
	}
	return target, err
}

// watchReconnectWait is how long following a run waits for its computer to reconnect, the grace a dropped app gets
// before it reads as offline; watchReconnectEvery paces the looks.
const (
	watchReconnectWait  = time.Minute
	watchReconnectEvery = time.Second
)

// offline is a resolve refused because the turn's computer is not connected.
func offline(err error) bool {
	var refused *pairing.NotConfiguredError
	return errors.As(err, &refused) && refused.Reason == pairing.ReasonOffline
}

// resolveTarget keeps a validated launch choice while rechecking its computer, otherwise resolving current settings.
func (s *Service) resolveTarget(ctx context.Context, userID, projectID string, req TurnRequest) (*pairing.ResolvedTarget, error) {
	override := req.Target
	if override == nil {
		return s.targets.ResolveTarget(ctx, userID, projectID)
	}
	if override.HarnessProjectID != "" {
		return s.targets.ResolveConfirmedTarget(ctx, userID, pairing.ResolvedTarget{
			Computer: pairing.Computer{ID: override.ComputerID}, HarnessProjectID: override.HarnessProjectID,
			Provider: override.Provider, Model: override.Model, ModelOptions: override.ModelOptions, Worktree: override.Worktree,
		})
	}
	return s.targets.ResolveTargetOverride(ctx, userID, projectID, override.ComputerID, override.Provider, override.Model, override.ModelOptions)
}

// threadTarget is the ticket or doc a thread belongs to: the prompt line naming it, its title, and the markdown
// body its images are attached from.
type threadTarget struct {
	line  string
	title string
	body  string
}

// loadThreadTarget reads the thread's ticket or doc, if any; a doc is read as viaUserID, under their own docs:read.
func (s *Service) loadThreadTarget(ctx context.Context, conv Conversation, viaUserID string) (*threadTarget, string) {
	if conv.IsTicketThread && conv.TicketID != "" && s.tickets != nil {
		t, err := s.tickets.Get(ctx, conv.TicketID)
		if err != nil {
			s.log.Warn("agent: get ticket for thread context failed", "ticket", conv.TicketID, "error", err)
			return nil, ""
		}
		if t.Mailed {
			// No body: its images would be fetched from links a stranger typed.
			return &threadTarget{line: mailedTicket(t), title: t.Key}, t.ProjectID
		}
		return &threadTarget{line: fmt.Sprintf(ticketLine, t.Key, t.Title), title: t.Title, body: t.Body}, t.ProjectID
	}
	if !conv.IsDocThread || conv.DocID == "" || s.docs == nil {
		return nil, ""
	}
	d, err := s.docs.Get(identity.WithActor(ctx, identity.Actor{ID: viaUserID}), conv.DocID)
	if err != nil {
		s.log.Warn("agent: get doc for thread context failed", "doc", conv.DocID, "error", err)
		return nil, ""
	}
	return &threadTarget{line: fmt.Sprintf(docLine, d.Title, conv.DocID), title: d.Title, body: d.BodyMarkdown}, d.ProjectID
}

// readHistory is what of a conversation a turn's prompt was built from: each message's id, and the newest one's time.
type readHistory struct {
	ids    []string
	newest time.Time
}

func readOf(history []ConversationMessage) readHistory {
	var read readHistory
	for _, m := range history {
		read.ids = append(read.ids, m.ID)
		if m.CreatedAt.After(read.newest) {
			read.newest = m.CreatedAt
		}
	}
	return read
}

// buildTurnPrompts assembles both prompts and returns the history it read, whether each message went into them or not.
func (s *Service) buildTurnPrompts(ctx context.Context, client harness.Client, conv Conversation, target *threadTarget, projectID string, req TurnRequest) (harness.TurnPrompts, readHistory, error) {
	history, err := s.conversations.MessagesSince(ctx, conv.ID, conv.SyncedAt)
	if err != nil {
		return harness.TurnPrompts{}, readHistory{}, err
	}
	all, others := s.contextMessages(ctx, history, req)
	actorCtx := identity.WithActor(ctx, identity.Actor{ID: req.ViaUserID})
	in := PromptInput{
		Play:          req.Play,
		RequestAuthor: s.authorLabel(ctx, req.ViaUserID, "user"),
		RequestBody:   req.RequestBody,
		RequestAt:     s.now().UTC(),
	}
	if req.From != "" {
		in.RequestSender = s.authorLabel(ctx, req.From, "user")
	}
	in.Memories = s.turnMemories(actorCtx, projectID, req.Play)
	if req.Play != nil {
		all, others = nil, nil
	}
	imagesIn := req.RequestBody
	if req.From != "" {
		imagesIn = ""
	}
	targetImgs, contextImgs, requestImgs := s.turnImages(actorCtx, client, target, others, imagesIn)
	in.Target = targetSection(target, targetImgs)
	in.RequestBody = nameAttached(req.RequestBody, requestImgs)
	all, others = nameAttachedIn(all, contextImgs), nameAttachedIn(others, contextImgs)
	incremental := in
	incremental.ContextMessages = others
	in.ContextMessages = all
	in.Intro = s.template(ctx, TemplateIntro, DefaultIntro)
	in.Footer = s.template(ctx, TemplateFooter, DefaultFooter)
	return harness.TurnPrompts{Full: ComposePrompt(in), Incremental: ComposeIncrementalPrompt(incremental), Attachments: attached(slices.Concat(targetImgs, contextImgs, requestImgs)),
		IncrementalAttachments: attached(slices.Concat(contextImgs, requestImgs)), Answer: req.Answer}, readOf(history), nil
}

// contextMessages resolves history; others drops the Agent's own replies and the messages relayed from the harness,
// which a live session already holds, but keeps notes, which were left over MCP rather than written in this session. The request's own message is left out,
// since the request block already carries it, and so are system messages, which are the server's notices to people.
func (s *Service) contextMessages(ctx context.Context, history []ConversationMessage, req TurnRequest) (all, others []ContextMessage) {
	skip := requestMessageIndex(history, req)
	for i, m := range history {
		if i == skip || m.AuthorKind == "system" {
			continue
		}
		cm := s.contextMessage(ctx, m, req.ViaUserID)
		asked := m.Via == askVia || m.Via == askReplyVia
		all = append(all, cm)
		// A reply by email reached no live session, so unlike a message relayed from the harness it is sent on; so does
		// another member's agent's question or reply (ADR 0302).
		relayed := m.Via != "" && m.Via != mailVia && !asked && m.AuthorKind != "bot" && m.AuthorKind != "external"
		if !relayed && (m.AuthorKind != "agent" || m.Note != nil || asked) {
			others = append(others, cm)
		}
	}
	return all, others
}

// contextMessage labels one history line by who wrote it, with a stranger's or another agent's text already fenced.
func (s *Service) contextMessage(ctx context.Context, m ConversationMessage, readerID string) ContextMessage {
	author := s.authorLabel(ctx, m.AuthorID, m.AuthorKind)
	if m.AuthorKind == "bot" {
		author = m.AuthorName + " (bot)"
	}
	if m.AuthorKind == "external" {
		author = m.AuthorName + " (" + m.Via + ")"
	}
	cm := ContextMessage{Author: author, Body: noteBody(m), At: m.CreatedAt}
	if fence.StrangerMessage(m.AuthorKind, m.Via) {
		cm.Body, cm.Mailed = fence.MessageText(m.AuthorKind, m.Via, m.Body), true
	}
	switch m.Via {
	case mailVia:
		cm.Author = author + " (by email)"
	case askVia, askReplyVia:
		cm.Author, cm.Body = author+" (agent, asked)", fence.Asked(askedKind(m, readerID), m.Body)
	}
	return cm
}

// askedKind says whose agent wrote an ask or its reply, as the turn's own person reads it.
func askedKind(m ConversationMessage, readerID string) fence.AskedKind {
	switch {
	case m.Via == askVia:
		return fence.AskedQuestion
	case m.AuthorID == readerID:
		return fence.AskedOwnReply
	}
	return fence.AskedReply
}

// requestMessageIndex finds the newest message that is the request itself, or -1 when the request was never posted.
func requestMessageIndex(history []ConversationMessage, req TurnRequest) int {
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.AuthorKind == "user" && m.AuthorID == req.ViaUserID && m.Body == req.RequestBody {
			return i
		}
	}
	return -1
}

// noteBody follows a note's one-liner with its file, so the turn reads the note rather than a pointer to it.
func noteBody(m ConversationMessage) string {
	if m.Note == nil {
		return m.Body
	}
	return fmt.Sprintf("%s\n\nNote file %s:\n%s", m.Body, m.Note.Name, m.Note.Markdown)
}

// markSent advances the cursor once the harness has the prompt, so a mention mid-turn sends only what came after.
func (s *Service) markSent(ctx context.Context, conversationID string, read readHistory) {
	if len(read.ids) == 0 {
		return
	}
	if err := s.conversations.MarkSynced(ctx, conversationID, read.newest, read.ids); err != nil {
		s.log.Error("agent: mark synced failed", "conversation", conversationID, "error", err)
	}
}

// turnImages reads the images the request, the people's messages sent with it, and the ticket or doc body embed,
// attaching those client sends its agent; they are read in that order, so the request's keep their place within the turn's total.
func (s *Service) turnImages(ctx context.Context, client harness.Client, target *threadTarget, msgs []ContextMessage, request string) (targetImgs, contextImgs, requestImgs []bodyImage) {
	if s.attachments == nil {
		return nil, nil, nil
	}
	takes := func(string) bool { return true }
	if t, ok := client.(harness.ImageTaker); ok {
		takes = t.TakesImage
	}
	budget := MaxTurnAttachmentBytes
	requestImgs = bodyImages(ctx, request, s.attachments, takes, &budget)
	bodies := make([]string, len(msgs))
	for i, m := range msgs {
		// A mailed comment's image links are the stranger's, so none is fetched.
		if !m.Mailed {
			bodies[i] = m.Body
		}
	}
	contextImgs = bodyImages(ctx, strings.Join(bodies, "\n"), s.attachments, takes, &budget)
	if target != nil {
		targetImgs = bodyImages(ctx, target.body, s.attachments, takes, &budget)
	}
	return targetImgs, contextImgs, requestImgs
}

func attached(images []bodyImage) []harness.Attachment {
	var out []harness.Attachment
	for _, img := range images {
		if img.attachment != nil {
			out = append(out, *img.attachment)
		}
	}
	return out
}

// targetSection names the thread's ticket or doc, listing by link each image not attached so it never claims one.
func targetSection(target *threadTarget, images []bodyImage) string {
	if target == nil {
		return ""
	}
	lines := []string{target.line}
	var links []string
	for _, img := range images {
		if img.attachment == nil {
			links = append(links, "- "+img.name+": "+img.link)
		}
	}
	if len(links) > 0 {
		lines = append(lines, linksLine)
		lines = append(lines, links...)
	}
	sent := len(images) - len(links)
	if sent > 0 && len(links) == 0 {
		lines = append(lines, imagesLine)
	}
	if sent > 0 && len(links) > 0 {
		lines = append(lines, otherImagesLine)
	}
	return strings.Join(lines, "\n")
}

// turnMemories is what a play names, or for a mention the project's always-included memories.
func (s *Service) turnMemories(ctx context.Context, projectID string, play *PlayContext) []MemoryRef {
	if play != nil {
		return play.Memories
	}
	return alwaysIncludedRefs(s.loadMemories(ctx, projectID))
}

// alwaysIncludedRefs names a project's always-included memories for a mention, the interview memory first (ADR 0065).
func alwaysIncludedRefs(items []MemoryItem) []MemoryRef {
	var refs []MemoryRef
	for _, m := range items {
		ref := MemoryRef{ID: m.ID, Name: m.Name}
		if m.Interview {
			refs = append([]MemoryRef{ref}, refs...)
			continue
		}
		if m.AlwaysIncluded {
			refs = append(refs, ref)
		}
	}
	return refs
}

// template reads one of the instance's agent_prompt templates, falling back to the code default on any failure.
func (s *Service) template(ctx context.Context, key, fallback string) string {
	if s.templates == nil {
		return fallback
	}
	body, err := s.templates.Effective(ctx, TemplateKind, key)
	if err != nil {
		s.log.Warn("agent: read prompt template failed", "key", key, "error", err)
		return fallback
	}
	return body
}

// moveToThread is conv on the turn's thread, and the thread conv is recorded on. A followed turn's thread is recorded at
// once, so news there finds it even if this follow fails (ADR 0127); any other's is once the harness has the turn.
func (s *Service) moveToThread(ctx context.Context, conv Conversation, req TurnRequest) (Conversation, string) {
	recorded := conv.ThreadID
	conv.ThreadID = threadFor(conv, req)
	if req.Watch && !req.Aside && conv.ThreadID != recorded {
		s.setThread(ctx, conv.ID, conv.ThreadID, true)
		recorded = conv.ThreadID
	}
	return conv, recorded
}

// opening records the thread a prompt is about to go to as the conversation's, so a server that stops before the harness
// answers still finds the agent's work there as news (ADR 0127). "" is the harness refusing it, which puts recorded back.
func (s *Service) opening(ctx context.Context, conv Conversation, turn *activeTurn, recorded *string, ownSession bool, obs Observer) func(string) {
	before, seen := *recorded, parseSeen(conv.SeenMarker).Since
	return func(threadID string) {
		obs.OnOpening(threadID)
		turn.opened = threadID
		since := ""
		// Nobody has seen anything of a thread this turn makes, however the turn ends.
		if _, reports := turn.client.(harness.SessionWatcher); reports && threadID != turn.target.SessionID {
			since = sinceStart
		}
		if threadID == "" {
			threadID, since = before, seen
		}
		if ownSession || threadID == *recorded {
			return
		}
		s.setThread(ctx, conv.ID, threadID, false)
		s.updateSeen(ctx, conv.ID, func(m *seenMark) { m.Since = since })
		*recorded = threadID
	}
}

// shuttingDown is whether the server is stopping, when a lost harness says nothing about the turn on it.
func (s *Service) shuttingDown() bool {
	select {
	case <-s.shutdown:
		return true
	default:
		return false
	}
}

// threadFor is the harness thread a turn goes on. An agreed ask is answered in a session of its own, since the
// conversation's may carry the asker's run (ADR 0302), and a run's follow-up goes on that run's thread, since the
// conversation's moves on with each run and mention (ADR 0128).
func threadFor(conv Conversation, req TurnRequest) string {
	if req.AskID != "" || req.NewThread {
		return ""
	}
	if req.Target != nil && (req.Target.ThreadID != "" || req.KeepThread) {
		return req.Target.ThreadID
	}
	return conv.ThreadID
}

// recordStart records an opened turn; keep is false for a turn in a session of its own, whose session and prompts the
// conversation never takes as its own.
func (s *Service) recordStart(ctx context.Context, conversationID, priorThreadID string, turn *activeTurn, result harness.StartResult, read readHistory, keep bool) {
	s.announceTurnStarted(ctx, conversationID, priorThreadID, turn, result, keep)
	if result.PromptSent && keep {
		s.markSent(ctx, conversationID, read)
	}
}

// announceTurnStarted names the turn for Stop and makes its session the conversation's own, if keep.
func (s *Service) announceTurnStarted(ctx context.Context, conversationID, priorThreadID string, turn *activeTurn, result harness.StartResult, keep bool) {
	s.mu.Lock()
	// A Stop from here on falls back to the newest run, should the turn's own be over.
	turn.target.TurnID, turn.target.OnlyTurn = result.TurnID, false
	asked := turn.target.SessionID
	turn.target.SessionID = cmp.Or(result.SessionID, asked)
	s.mu.Unlock()
	// keep is false for a turn in a session of its own, which the conversation's later turns never carry on in.
	if keep && result.SessionID != "" && result.SessionID != priorThreadID {
		s.setThread(ctx, conversationID, result.SessionID, result.SessionID == asked)
	}
}

// setThread makes threadID the conversation's own. Back on an earlier run's thread, the seen marker is cleared: it names a
// turn of the thread left behind, which a catch-up would not find there and so replay that thread's whole past.
func (s *Service) setThread(ctx context.Context, conversationID, threadID string, earlier bool) {
	if err := s.conversations.SetThread(ctx, conversationID, threadID); err != nil {
		s.log.Error("agent: persist thread id failed", "conversation", conversationID, "error", err)
	}
	if !earlier {
		return
	}
	s.updateSeen(ctx, conversationID, func(m *seenMark) { m.Since = "" })
}

// postFinalReply posts a turn's final reply; the turn answering an agreed ask closes that ask with it, and only that one.
func (s *Service) postFinalReply(ctx context.Context, conversationID, viaUserID, askID, text string, handoffs []harness.Handoff) (string, error) {
	if askID == "" {
		return s.conversations.PostAgentReply(ctx, conversationID, viaUserID, text, handoffs)
	}
	return s.conversations.PostAskReply(ctx, conversationID, viaUserID, askID, text, handoffs)
}

func (s *Service) finishTurn(ctx context.Context, conversationID, viaUserID, finalText string, handoffs []harness.Handoff, term *harness.TurnResult, obs Observer, turn *activeTurn) {
	if term == nil {
		term = &harness.TurnResult{State: harness.TurnError, LastError: "turn ended without a terminal result"}
	}
	if term.LeftRunning {
		finalText = strings.TrimSpace(finalText + "\n\n" + leftRunningLine)
	}
	// Every exit but a persisted done-with-text must clear the ephemeral bubble itself, or it spins forever, unless the
	// bubble is another turn's still under way, such as the one a steered turn's message joined.
	if (term.State != harness.TurnDone || strings.TrimSpace(finalText) == "") && !s.underWayBeside(conversationID, turn) {
		s.clearStream(ctx, conversationID)
	}
	replyID := ""
	switch term.State {
	case harness.TurnDone, harness.TurnInterrupted:
		if strings.TrimSpace(finalText) != "" {
			id, err := s.postFinalReply(ctx, conversationID, viaUserID, turn.askID, finalText, handoffs)
			if err != nil {
				s.log.Error("agent: persist reply failed", "conversation", conversationID, "error", err)
				s.clearStream(ctx, conversationID)
			}
			replyID = id
		}
		if term.State == harness.TurnInterrupted {
			s.postSystemMessage(ctx, conversationID, viaUserID, "Agent turn interrupted.")
		}
	case harness.TurnError:
		if !cancelledWithCause(ctx) && !s.shuttingDown() {
			s.postSystemMessage(ctx, conversationID, viaUserID, fmt.Sprintf("Agent turn failed: %s", term.LastError))
		}
	}
	obs.OnFinished(*term, replyID)
}

// showWorking puts the working bubble up while the computer is picked and the harness opens the turn, which takes
// seconds; takeBack removes it unless opened was called or another turn shows it.
func (s *Service) showWorking(ctx context.Context, conversationID, ticketID string) (opened, takeBack func()) {
	if err := s.live.Publish(ctx, TopicAgentStream, StreamFrame{ConversationID: conversationID, TicketID: ticketID, Streaming: true}); err != nil {
		s.log.Warn("agent: publish working frame failed", "conversation", conversationID, "error", err)
	}
	open := false
	return func() { open = true }, func() {
		if !open && !s.underWayBeside(conversationID, nil) {
			s.clearStream(ctx, conversationID)
		}
	}
}

// clearStream publishes the empty non-streaming frame that removes the ephemeral bubble.
func (s *Service) clearStream(ctx context.Context, conversationID string) {
	if err := s.live.Publish(ctx, TopicAgentStream, StreamFrame{ConversationID: conversationID, Streaming: false}); err != nil {
		s.log.Warn("agent: publish clearing frame failed", "conversation", conversationID, "error", err)
	}
}

// cancelledWithCause is true when the caller cancelled the turn with its own reason; that caller owns the thread note.
func cancelledWithCause(ctx context.Context) bool {
	cause := context.Cause(ctx)
	return cause != nil && !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded)
}

// turnPrompts warns of a changed harness version and builds the turn's prompts; a watch sends none.
func (s *Service) turnPrompts(ctx, setupCtx context.Context, client harness.Client, computer pairing.Computer, conv Conversation, thread *threadTarget, projectID string, req TurnRequest) (harness.TurnPrompts, readHistory, error) {
	if req.Watch {
		return harness.TurnPrompts{}, readHistory{}, nil
	}
	s.warnVersionIfChanged(setupCtx, conv.ID, req.ViaUserID, client, computer)
	return s.buildTurnPrompts(ctx, client, conv, thread, projectID, req)
}

// askWithdrawn checks the question an answering turn is for is still there, and says so in the thread when the asker
// withdrew it, so the turn never answers some other question above; a failed read fails closed.
func (s *Service) askWithdrawn(ctx context.Context, req TurnRequest) bool {
	if req.AskID == "" {
		return false
	}
	live, withdrawn, err := s.conversations.AskLive(ctx, req.AskID)
	if err != nil {
		s.log.Error("agent: read ask failed", "ask", req.AskID, "error", err)
	}
	if live {
		return false
	}
	if !withdrawn {
		return true
	}
	s.postSystemMessage(ctx, req.ConversationID, req.ViaUserID, "The agent's question was withdrawn before the Agent read it, so there is nothing to answer.")
	return true
}

// replyNotConfigured turns a ResolveTarget failure into a specific, never-silent system reply.
func (s *Service) replyNotConfigured(ctx context.Context, conversationID, viaUserID string, err error) {
	if s.shuttingDown() {
		return
	}
	msg := "Agent isn't configured to run yet — check Settings → Computers."
	if errors.Is(err, harness.ErrProtocol) {
		s.postSystemMessage(ctx, conversationID, viaUserID, err.Error())
		return
	}
	var nc *pairing.NotConfiguredError
	if !errors.As(err, &nc) {
		s.log.Error("agent: resolve target failed", "conversation", conversationID, "error", err)
		s.postSystemMessage(ctx, conversationID, viaUserID, "@Agent couldn't start: "+err.Error())
		return
	}
	switch nc.Reason {
	case pairing.ReasonUnpaired:
		msg = "@Agent needs a paired computer — add one in Settings → Computers."
	case pairing.ReasonExpiredToken:
		msg = "@Agent's paired computer's session has expired — re-pair it in Settings → Computers."
	case pairing.ReasonNoComputerReady:
		msg = "@Agent couldn't start: " + strings.TrimPrefix(nc.Error(), "none of your computers can take it: ")
	case pairing.ReasonSetupRequired, pairing.ReasonOffline:
		msg = nc.Error()
	}
	s.postSystemMessage(ctx, conversationID, viaUserID, msg)
}

// warnVersionIfChanged warns, never blocks, when the live harness version differs from pairing time.
func (s *Service) warnVersionIfChanged(ctx context.Context, conversationID, viaUserID string, client harness.Client, computer pairing.Computer) {
	live, err := client.Version(ctx, computer.ServerURL)
	if err != nil {
		s.log.Warn("agent: version probe failed", "server", computer.ServerURL, "error", err)
		return
	}
	if live == "" {
		return // a harness that reports no version cannot drift
	}
	if baseRelease(live) == baseRelease(computer.HarnessVersion) {
		return
	}
	s.postSystemMessage(ctx, conversationID, viaUserID, fmt.Sprintf(
		"This computer's agent harness changed release since it was paired (%s → %s) — if the agent misbehaves, re-pair or check Settings → Computers.",
		computer.HarnessVersion, live))
}

// loadMemories lists the project's memories, best-effort: a failure logs and returns none, never blocks the turn.
// A turn with no project (a plain chat) names no memories (ADR 0099).
func (s *Service) loadMemories(ctx context.Context, projectID string) []MemoryItem {
	if s.memories == nil || projectID == "" {
		return nil
	}
	items, err := s.memories.ListMemories(ctx, projectID)
	if err != nil {
		s.log.Warn("agent: load memories failed", "project", projectID, "error", err)
		return nil
	}
	return items
}

// baseRelease strips a nightly suffix ("v0.0.34" in "v0.0.34-nightly.5").
func baseRelease(v string) string {
	if i := strings.IndexByte(v, '-'); i >= 0 {
		return v[:i]
	}
	return v
}

func (s *Service) authorLabel(ctx context.Context, userID, kind string) string {
	switch kind {
	case "agent":
		return "Agent"
	case "system":
		return "System"
	}
	if s.users == nil {
		return userID
	}
	login, err := s.users.Login(ctx, userID)
	if err != nil || login == "" {
		return userID
	}
	return login
}

func (s *Service) postSystemMessage(ctx context.Context, conversationID, viaUserID, body string) {
	if err := s.conversations.PostSystemMessage(ctx, conversationID, viaUserID, body); err != nil {
		s.log.Error("agent: post system message failed", "conversation", conversationID, "error", err)
	}
}
