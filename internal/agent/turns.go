package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// activeTurn is an in-flight turn: the client it runs on and the target to interrupt.
type activeTurn struct {
	client harness.Client
	target harness.Target
	// sentAs is the id the turn's prompt went out under, for a harness that names no turn once it runs.
	sentAs string
	// askID is the agreed ask this turn answers, which only its final reply closes; "" for any other turn.
	askID string
	// asked are the request ids of the questions this turn raised, under Service.mu.
	asked []string
	// answered wakes the turn's silence window once an answer to its own question has reached the harness.
	answered chan struct{}
	// requestMessageID is the chat message the turn answers; queued is whether the harness holds the turn in its
	// queue, under Service.mu.
	requestMessageID string
	queued           bool
	// queue is whether the person asked the turn to wait its place rather than steer into the turn under way.
	queue bool
	// ticketID is the ticket a ticket thread belongs to, "" for any other conversation.
	ticketID string
	// computerID, ownerID and viaUserID are where the turn runs, whose computer that is, and whom it acts for; a
	// turn on someone else's computer stops when their share no longer gives Run agents (ADR 0210).
	computerID, ownerID, viaUserID string
	// heldTo is the held-to list the turn was opened under (ADR 0236, ADR 0249); a mention steers only into a turn held alike.
	heldTo []string
	// steer is a steer-only turn, which never runs on its own (ADR 0273).
	steer bool
	// abort gives up a turn whose prompt the harness has not answered yet, and the harness client takes the prompt back;
	// nil once it is open, and for a turn that sends no prompt of its own. Under Service.mu.
	abort context.CancelCauseFunc
	// held is the rules the turn's agent asks about before each call; nil holds it to none.
	held *pairing.HeldRun
	// agentDone is that the turn's agent is known to be done, not only that nobody follows it any more; written under Service.mu.
	agentDone bool
	// opened is the thread the turn's prompt went to, "" before it does and once the harness refused it.
	opened string
}

// errStoppedOpening is a turn stopped before the harness had opened it.
var errStoppedOpening = errors.New("stopped while it was starting")

// stopTurns gives up the conversation's turns still opening and returns copies of the open ones for the caller to interrupt,
// newest first, and whether it gave any up. One lock covers both, and openTurn takes it as a turn opens, so every turn is
// either given up in time or interrupted as an open one, never left to run unseen.
func (s *Service) stopTurns(conversationID string) (open []activeTurn, gaveUp bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range slices.Backward(s.active[conversationID]) {
		if t.giveUp() {
			gaveUp = true
			continue
		}
		open = append(open, *t)
	}
	return open, gaveUp
}

// giveUp gives the turn up while it is still opening, false once it is open. Called under Service.mu.
func (t *activeTurn) giveUp() bool {
	if t.abort == nil {
		return false
	}
	t.abort(errStoppedOpening)
	return true
}

// setQueued marks or unmarks the turn's request message as waiting in the harness's queue, once per change; a mention
// sent without Queue is steered into the turn under way instead, and marked only when that is refused (ADR 0172).
func (s *Service) setQueued(ctx context.Context, conversationID string, turn *activeTurn, queued bool) {
	s.mu.Lock()
	changed := turn.queued != queued
	turn.queued = queued
	target := turn.target
	s.mu.Unlock()
	if !changed || turn.requestMessageID == "" {
		return
	}
	if queued && !turn.queue && s.steerQueued(ctx, conversationID, turn, target) {
		return
	}
	frame := StreamFrame{ConversationID: conversationID, QueuedMessageID: turn.requestMessageID, Queued: queued}
	if err := s.live.Publish(ctx, TopicAgentStream, frame); err != nil {
		s.log.Warn("agent: publish queued frame failed", "conversation", conversationID, "error", err)
	}
}

// steerWithin bounds the steer a queued mention gets, which holds up the turn's own updates while it runs.
const steerWithin = 30 * time.Second

// steerQueued hands a queued mention to the conversation's turn under way, whose reply then answers it; never into a run
// of the harness's own, whose reply nobody would post. False leaves it queued.
func (s *Service) steerQueued(ctx context.Context, conversationID string, turn *activeTurn, target harness.Target) bool {
	under, ok := s.steerTarget(conversationID, turn)
	if !ok {
		return false
	}
	target.Into = under.TurnID
	ctx, cancel := context.WithTimeout(ctx, steerWithin)
	defer cancel()
	err := turn.client.Steer(ctx, target)
	if err == nil {
		return true
	}
	if !errors.Is(err, apperrs.ErrConflict) {
		s.log.Warn("agent: steer queued mention failed", "conversation", conversationID, "error", err)
	}
	return false
}

// underWayBeside is whether a turn other than turn runs on the conversation outside the harness's queue.
func (s *Service) underWayBeside(conversationID string, turn *activeTurn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.active[conversationID], func(t *activeTurn) bool { return t != turn && !t.queued })
}

// beside looks at the other turns at work on turn's own harness thread, which is what the harness steers it into: under is
// the one turn may join, a turn of the same person opened under the same held-to list, and others is whether anyone else's or
// one held differently is there too. Steering into one held to less would answer a held mention on a wider token, and into
// another person's would make their run take a second person's words unfenced (ADR 0273). A turn still opening is no run yet.
func (s *Service) beside(conversationID string, turn *activeTurn) (under harness.Target, found, others bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.active[conversationID] {
		if t == turn || t.queued || t.target.SessionID != turn.target.SessionID {
			continue
		}
		if t.viaUserID != turn.viaUserID || !slices.Equal(t.heldTo, turn.heldTo) {
			return harness.Target{}, false, true
		}
		if !found && t.abort == nil {
			under, found = t.target, true
		}
	}
	return under, found, false
}

// steerTarget is the target of the turn turn may be steered into, false for none.
func (s *Service) steerTarget(conversationID string, turn *activeTurn) (harness.Target, bool) {
	under, found, _ := s.beside(conversationID, turn)
	return under, found
}

func (s *Service) setActive(conversationID string, t *activeTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active[conversationID] = append(s.active[conversationID], t)
}

// clearActive drops only t, so a turn ending first never orphans another turn's Stop or Answer.
func (s *Service) clearActive(conversationID string, t *activeTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	turns := slices.DeleteFunc(s.active[conversationID], func(a *activeTurn) bool { return a == t })
	if len(turns) == 0 {
		delete(s.active, conversationID)
		return
	}
	s.active[conversationID] = turns
}

// ask records that t raised requestID, before anyone can see the question to answer it.
func (s *Service) ask(t *activeTurn, requestID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.asked = append(t.asked, requestID)
}

// answerers splits the conversation's in-flight turns, newest first, into those that asked requestID and the rest.
func (s *Service) answerers(conversationID, requestID string) (asking, others []activeTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range slices.Backward(s.active[conversationID]) {
		if slices.Contains(t.asked, requestID) {
			asking = append(asking, *t)
			continue
		}
		others = append(others, *t)
	}
	return asking, others
}

// questionFence marks an Agent message whose body is a Question as JSON; the web renders it as the card.
const questionFence = "```nexul-question\n"

// QuestionMessageBody renders q as the Agent message the thread shows as a question card.
func QuestionMessageBody(q harness.Question) string {
	b, err := json.Marshal(q)
	if err != nil {
		return "The Agent asked a question that could not be rendered."
	}
	return questionFence + string(b) + "\n```"
}

// secretFence marks an Agent message whose body is a SecretRequest as JSON; the web renders it as the secret card.
const secretFence = "```nexul-secret\n"

// SecretMessageBody renders r as the Agent message the thread shows as a secret card.
func SecretMessageBody(r harness.SecretRequest) string {
	b, err := json.Marshal(r)
	if err != nil {
		return "The Agent asked for a secret that could not be rendered."
	}
	return secretFence + string(b) + "\n```"
}

// AnswerSecret hands secret to the live turn that asked for it, and to no other, which may be on another person's
// computer. An empty secret declines. The value goes only to the harness: the thread gets userID's answer without it.
func (s *Service) AnswerSecret(ctx context.Context, conversationID, userID, requestID, secret string) error {
	if strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("%w: request id is required", apperrs.ErrInvalid)
	}
	if _, err := s.conversations.GetConversation(ctx, conversationID); err != nil {
		return fmt.Errorf("answer secret request: %w", err)
	}
	asking, others := s.answerers(conversationID, requestID)
	if len(asking) == 0 && len(others) > 0 {
		return fmt.Errorf("%w: the turn that asked for this is over or not back yet, so the secret was sent nowhere", apperrs.ErrConflict)
	}
	err := fmt.Errorf("%w: no agent turn on conversation %s is waiting for a secret", apperrs.ErrNotFound, conversationID)
	for _, t := range asking {
		answerer, ok := t.client.(harness.SecretAnswerer)
		if !ok {
			continue
		}
		if err = answerer.AnswerSecret(ctx, t.target, requestID, secret); err == nil || errors.Is(err, apperrs.ErrConflict) {
			break
		}
	}
	if err != nil {
		return err
	}
	wake(asking)
	body := "Answered: saved the secret"
	if secret == "" {
		body = "Answered: declined the secret"
	}
	if err := s.conversations.PostUserMessage(ctx, conversationID, userID, body); err != nil {
		return fmt.Errorf("post secret answer: %w", err)
	}
	return nil
}

// Answer resolves a question through the turn that asked it, or with none known to have asked through a live turn, newest
// first, while those share one computer; ErrNotFound for none.
func (s *Service) Answer(ctx context.Context, conversationID, requestID string, answer harness.QuestionAnswer) error {
	asking, others := s.answerers(conversationID, requestID)
	return s.answerThrough(ctx, conversationID, asking, others, answer, requestID)
}

func (s *Service) answerThrough(ctx context.Context, conversationID string, asking, others []activeTurn, answer harness.QuestionAnswer, requestID string) error {
	if len(asking)+len(others) == 0 {
		return fmt.Errorf("%w: no active agent turn on conversation %s", apperrs.ErrNotFound, conversationID)
	}
	to := asking
	if len(asking) == 0 {
		to = others
	}
	// Retryable and not a conflict, which reads as a question answered already.
	if slices.ContainsFunc(to, func(t activeTurn) bool { return t.computerID != to[0].computerID }) {
		return fmt.Errorf("%w: several computers work on this thread, and which one asked is not known yet; try again in a moment", apperrs.ErrRetryable)
	}
	var first error
	for _, t := range to {
		err := t.client.Answer(ctx, t.target, requestID, answer)
		if errors.Is(err, apperrs.ErrConflict) {
			return err
		}
		if err == nil {
			wake(asking)
			return nil
		}
		if first == nil {
			first = err
		}
	}
	return first
}

// mayAnswer refuses an answer from anyone but the person the question was asked for, read from the live turn that asked
// it, else from its card: the harness takes an answer by thread and request id alone, so anyone else's free text, sent
// through a turn of their own or a fresh one, would steer that person's run unfenced (ADR 0273). A run's manager
// answers from its trail.
func (s *Service) mayAnswer(ctx context.Context, conversationID, requestID, userID string, asking []activeTurn) error {
	refused := fmt.Errorf("%w: only the person the agent asked answers it here; whoever manages the run's play answers from its trail", apperrs.ErrForbidden)
	if len(asking) > 0 {
		if slices.ContainsFunc(asking, func(t activeTurn) bool { return t.viaUserID != userID }) {
			return refused
		}
		return nil
	}
	asker, err := s.conversations.QuestionAsker(ctx, conversationID, requestID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("find whom the agent asked: %w", err)
	}
	if asker != userID {
		return refused
	}
	return nil
}

// wake restarts the silence windows of the turns that asked; any other turn stays paused on its own question.
func wake(turns []activeTurn) {
	for _, t := range turns {
		// A wake already pending covers this answer too.
		select {
		case t.answered <- struct{}{}:
		default:
		}
	}
}

// A token never answers, so a run cannot answer its own question (ADR 0256).
var errAnswerOnOwnDevice = fmt.Errorf("%w: answer in Nexul's web or phone app, signed in as yourself", apperrs.ErrForbidden)

// AnswerFromChat posts the answer as userID's message and resolves the live turn; a turn the harness already closed
// (or one lost to a restart) is resumed as a fresh turn on the same session with the answer as its request.
func (s *Service) AnswerFromChat(own identity.OwnDevice, conversationID, userID, requestID string, answer harness.QuestionAnswer) error {
	ctx := own.Context()
	if strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("%w: request id is required", apperrs.ErrInvalid)
	}
	if len(answer.Answers) == 0 {
		return fmt.Errorf("%w: an answer is required", apperrs.ErrInvalid)
	}
	if _, err := s.conversations.GetConversation(ctx, conversationID); err != nil {
		return fmt.Errorf("answer agent question: %w", err)
	}
	asking, others := s.answerers(conversationID, requestID)
	if err := s.mayAnswer(ctx, conversationID, requestID, userID, asking); err != nil {
		return err
	}
	others = slices.DeleteFunc(others, func(t activeTurn) bool { return t.viaUserID != userID })
	body := answer.Summary(nil)
	// The answer is posted only once a turn has it, so a refused answer leaves no message behind to retry over.
	err := s.answerThrough(ctx, conversationID, asking, others, answer, requestID)
	gone := errors.Is(err, apperrs.ErrNotFound)
	if err != nil && !gone && !errors.Is(err, apperrs.ErrConflict) {
		return err
	}
	if err := s.conversations.PostUserMessage(ctx, conversationID, userID, body); err != nil {
		return fmt.Errorf("post answer: %w", err)
	}
	if !gone {
		return nil
	}
	turnCtx := eventbus.WithHeldTo(context.Background(), eventbus.HeldTo(ctx))
	logging.Go(s.log, "agent chat turn", func() {
		s.runChatTurn(turnCtx, TurnRequest{ConversationID: conversationID, ViaUserID: userID, RequestBody: body,
			Answer: &harness.PendingAnswer{RequestID: requestID, Answer: answer}})
	})
	return nil
}

// Steer hands the queued turn answering messageID to the turn under way on the conversation, whose reply then answers
// it; the caller must be able to read the conversation. Whoever presses it, the message joins only a turn it could have been
// steered into by itself (ADR 0273).
func (s *Service) Steer(ctx context.Context, conversationID, messageID string) error {
	if _, err := s.conversations.GetConversation(ctx, conversationID); err != nil {
		return fmt.Errorf("steer agent turn: %w", err)
	}
	turn, target := s.queuedTurn(conversationID, messageID)
	if turn == nil {
		return fmt.Errorf("%w: no queued agent turn answers message %s", apperrs.ErrNotFound, messageID)
	}
	into, ok := s.joins(conversationID, turn)
	if !ok {
		return fmt.Errorf("%w: the agent is at work for somebody else, or on something held to other tools or projects, so this message waits its turn", apperrs.ErrConflict)
	}
	target.Into = into
	return turn.client.Steer(ctx, target)
}

func (s *Service) queuedTurn(conversationID, messageID string) (*activeTurn, harness.Target) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range slices.Backward(s.active[conversationID]) {
		if t.queued && t.requestMessageID == messageID {
			return t, t.target
		}
	}
	return nil, harness.Target{}
}

// joins is whether turn may go into what its thread runs now, and the turn of Nexul's that is, "" for none. With none under way
// that is work the computer's owner started in the harness itself, which takes only their own words, held to nothing, unless
// it is somebody else's turn that a restart cut off and nobody follows yet.
func (s *Service) joins(conversationID string, turn *activeTurn) (into string, ok bool) {
	under, found, others := s.beside(conversationID, turn)
	if found || others {
		return under.TurnID, found
	}
	return "", turn.ownerID == turn.viaUserID && len(turn.heldTo) == 0 && !s.cutBeside(conversationID, turn)
}

// cutBeside is whether anyone else has a turn on record on turn's harness thread that is not just waiting in the queue. An
// answer goes out without its thread being noted, so one with none on record may be on this one.
func (s *Service) cutBeside(conversationID string, turn *activeTurn) bool {
	s.seenMu.Lock()
	open := slices.Clone(s.openTurns[conversationID].Turns)
	s.seenMu.Unlock()
	return slices.ContainsFunc(open, func(t openTurnRecord) bool {
		waiting, _ := s.queuedTurn(conversationID, t.ID)
		here := t.ThreadID == turn.target.SessionID || t.ThreadID == "" && t.Answer
		return here && t.UserID != turn.viaUserID && waiting == nil
	})
}

// Interrupt stops every in-flight turn on a conversation (stop control); the caller must be able to read it.
func (s *Service) Interrupt(ctx context.Context, conversationID string) error {
	if _, err := s.conversations.GetConversation(ctx, conversationID); err != nil {
		return fmt.Errorf("interrupt agent turn: %w", err)
	}
	turns, stopped := s.stopTurns(conversationID)
	if len(turns) == 0 && !stopped {
		return fmt.Errorf("%w: no active agent turn on conversation %s", apperrs.ErrNotFound, conversationID)
	}
	var first error
	var missed []activeTurn
	for _, t := range turns {
		err := t.client.Interrupt(ctx, t.target)
		stopped = stopped || err == nil
		if first == nil {
			first = err
		}
		if notYet(err) {
			missed = append(missed, t)
		}
	}
	if !stopped {
		return first
	}
	// The Stop counts as done now, so nobody will press it again for the turns it did not reach.
	for _, t := range missed {
		logging.Go(s.log, "agent stop again", func() { s.stopAgain(context.WithoutCancel(ctx), t) })
	}
	return nil
}

// stopAgainWithin and stopAgainPause are how long, and how often, a Stop is tried on a turn whose computer it did not reach.
const (
	stopAgainWithin = time.Minute
	stopAgainPause  = 2 * time.Second
)

// notYet is a Stop whose computer was out of reach, or whose harness has yet to begin the turn.
func notYet(err error) bool {
	return errors.Is(err, apperrs.ErrRetryable) || errors.Is(err, apperrs.ErrConflict)
}

// stopAgain tries t's Stop again, and no other turn's: by now the thread may run what was asked after it.
func (s *Service) stopAgain(ctx context.Context, t activeTurn) {
	t.target.TurnID, t.target.OnlyTurn = cmp.Or(t.target.TurnID, t.sentAs), true
	for since := time.Now(); time.Since(since) < stopAgainWithin && !s.shuttingDown(); {
		time.Sleep(stopAgainPause)
		err := t.client.Interrupt(ctx, t.target)
		if !notYet(err) {
			return
		}
		s.log.Warn("agent: stop a turn again failed", "thread", t.target.SessionID, "error", err)
	}
}
