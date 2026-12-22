package agent

import (
	"context"
	"errors"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// stillWorkingLine is what the thread hears when a stopped turn's agent could not be stopped.
const stillWorkingLine = "The agent may still be working in T3 Code: Nexul could not reach it to stop it. Stop it there, or here once its work shows up."

// takeBack stops the agent of a turn that failed to open with its prompt out, since nobody follows it: stopped, out of
// time, or cut off. It works on after the turn ended, as the harness may take a while to begin. A stopping server leaves
// the agent to the next boot, which knows its thread.
func (s *Service) takeBack(ctx context.Context, conv Conversation, viaUserID string, turn *activeTurn, err error, ownSession bool) {
	var unanswered *harness.UnansweredError
	if !errors.As(err, &unanswered) || turn.opened == "" || s.shuttingDown() {
		return
	}
	target := turn.target
	target.SessionID = turn.opened
	ctx = context.WithoutCancel(ctx)
	release := s.holdNews(conv.ID)
	logging.Go(s.log, "agent take back", func() {
		defer release()
		// Nothing on a thread this turn opened has been seen, so whatever is there beside the turn is news.
		if !ownSession && turn.target.SessionID == "" && s.seenBy(ctx, conv.ID) == "" {
			s.updateSeen(ctx, conv.ID, func(m *seenMark) { m.Since = sinceStart })
		}
		err := s.stopOpened(ctx, conv.ID, turn.client, target, !ownSession)
		if err != nil && !errors.Is(err, harness.ErrSessionGone) && !s.shuttingDown() {
			s.postSystemMessage(ctx, conv.ID, viaUserID, stillWorkingLine)
		}
	})
}

// TakeBack stops req.TurnID's turn on req.Target's thread in the background, if it is still going: the look for a turn
// stopped while it opened ends with the server, and the next boot takes it up here.
func (s *Service) TakeBack(ctx context.Context, req TurnRequest) {
	release := s.holdNews(req.ConversationID)
	logging.Go(s.log, "agent take back", func() {
		defer release()
		conv, err := s.conversations.GetConversation(ctx, req.ConversationID)
		if err != nil {
			s.log.Warn("agent: read the conversation of a turn to take back", "conversation", req.ConversationID, "error", err)
			return
		}
		// Watch is what waits for a computer that is still reconnecting, as at boot.
		req.Watch = true
		resolved, err := s.resolveWithin(ctx, ctx, req.ViaUserID, conv.ProjectID, req)
		if err != nil {
			s.log.Warn("agent: resolve the computer of a turn to take back", "conversation", conv.ID, "error", err)
			return
		}
		client, ok := s.harnesses[resolved.Computer.Kind]
		if !ok {
			s.log.Warn("agent: no client to take a turn back with", "conversation", conv.ID, "kind", resolved.Computer.Kind)
			return
		}
		target := harness.Target{Session: resolved.Computer.Session(), SessionID: req.Target.ThreadID, TurnID: req.TurnID, Worktree: req.Target.Worktree}
		_ = s.stopOpened(ctx, conv.ID, client, target, conv.ThreadID == target.SessionID) //nolint:errcheck // logged there; most of these ended long ago, so the thread hears nothing
	})
}

// stopOpened stops target's turn. marked says the thread is the conversation's, whose news must not bring the turn back;
// a turn that ended there meanwhile has moved the marker on, and it stays there.
func (s *Service) stopOpened(ctx context.Context, conversationID string, client harness.Client, target harness.Target, marked bool) error {
	target.Since = s.seenBy(ctx, conversationID)
	bounded, cancel := context.WithTimeout(ctx, harness.TakeBackWithin(target))
	defer cancel()
	marker, err := client.TakeBack(bounded, target)
	if err != nil {
		s.log.Warn("agent: could not take a prompt back", "conversation", conversationID, "thread", target.SessionID, "error", err)
		return err
	}
	if marked && s.seenBy(ctx, conversationID) == target.Since {
		s.markSeen(ctx, conversationID, &harness.TurnResult{Marker: marker})
	}
	return nil
}

// seenBy is the conversation's seen marker, "" for one that has seen nothing.
func (s *Service) seenBy(ctx context.Context, conversationID string) string {
	conv, err := s.conversations.GetConversation(ctx, conversationID)
	if err != nil {
		s.log.Warn("agent: read the seen marker failed", "conversation", conversationID, "error", err)
	}
	since := parseSeen(conv.SeenMarker).Since
	if since == sinceStart {
		return ""
	}
	return since
}

// heldNews is the latest news on a conversation's thread while a turn there is being taken back.
type heldNews struct {
	holds              int
	userID, computerID string
	update             harness.SessionUpdate
}

// holdNews keeps news on the conversation's thread from starting a catch-up until release, which then looks at the latest.
func (s *Service) holdNews(conversationID string) (release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held[conversationID]
	if h == nil {
		h = &heldNews{}
		s.held[conversationID] = h
	}
	h.holds++
	return func() {
		s.mu.Lock()
		h.holds--
		if h.holds > 0 {
			s.mu.Unlock()
			return
		}
		delete(s.held, conversationID)
		s.mu.Unlock()
		// Whether something works there may have changed since, and the turn taken back was; its latest run says enough.
		h.update.Working = false
		s.OnSessionUpdate(h.userID, h.computerID, h.update)
	}
}

// keepNews is whether a hold on the conversation took the news, to look at once it ends.
func (s *Service) keepNews(conversationID, userID, computerID string, u harness.SessionUpdate) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.held[conversationID]
	if h == nil {
		return false
	}
	h.userID, h.computerID, h.update = userID, computerID, u
	return true
}
