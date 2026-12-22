package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// openTurnRecord is a chat turn under way, as its conversation keeps it for a boot that finds it cut off: nothing else records
// one, where a play run has its trail.
type openTurnRecord struct {
	ID         string `json:"id"`
	UserID     string `json:"user"`
	ComputerID string `json:"computer,omitempty"`
	// Answer is a turn that delivers an answer, which the harness may have taken without a message of its own.
	Answer bool `json:"answer,omitempty"`
}

// seenMark is what a conversation's seen marker holds: the marker alone, or with the chat turns under way beside it.
type seenMark struct {
	Since string           `json:"since"`
	Turns []openTurnRecord `json:"turns"`
}

// sinceStart is a marker before everything on a thread, for one whose only turn was cut: any turn there is news.
const sinceStart = "start"

func parseSeen(marker string) seenMark {
	var m seenMark
	if !strings.HasPrefix(marker, "{") || json.Unmarshal([]byte(marker), &m) != nil {
		return seenMark{Since: marker}
	}
	return m
}

func (m seenMark) String() string {
	if len(m.Turns) == 0 {
		return m.Since
	}
	b, err := json.Marshal(m)
	if err != nil {
		return m.Since
	}
	return string(b)
}

// tracksOpen is a chat turn that sends a prompt; every other kind has a record of its own, or sends nothing.
func tracksOpen(req TurnRequest) bool {
	return req.Observer == nil && !req.Watch && req.SteerOnly == nil && req.AskID == ""
}

// noteOpen keeps the turn on its conversation until it has ended.
func (s *Service) noteOpen(ctx context.Context, conv Conversation, t openTurnRecord) {
	s.updateSeen(ctx, conv.ID, func(m *seenMark) {
		if len(m.Turns) == 0 {
			m.Since = parseSeen(conv.SeenMarker).Since
		}
		m.Turns = append(m.Turns, t)
	})
}

// noteEnded drops the turn. fresh is one that failed on a thread it opened itself: without a marker, everything there is
// still to be shown.
func (s *Service) noteEnded(ctx context.Context, conversationID, turnID string, fresh bool) {
	s.updateSeen(context.WithoutCancel(ctx), conversationID, func(m *seenMark) {
		m.Turns = slices.DeleteFunc(m.Turns, func(t openTurnRecord) bool { return t.ID == turnID })
		if fresh && m.Since == "" {
			m.Since = sinceStart
		}
	})
}

// updateSeen changes what the conversation's marker holds and saves it; one at a time, so the row ends as the last change.
func (s *Service) updateSeen(ctx context.Context, conversationID string, change func(m *seenMark)) {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	m := s.openTurns[conversationID]
	change(&m)
	s.openTurns[conversationID] = m
	if len(m.Turns) == 0 {
		delete(s.openTurns, conversationID)
	}
	if err := s.conversations.MarkSeen(ctx, conversationID, m.String()); err != nil {
		s.log.Warn("agent: record the turns seen failed", "conversation", conversationID, "error", err)
	}
}

// keepOpen records the turn, under an id a boot can look for its prompt by, until the returned func is called at its end;
// a turn the shutdown cut stays on record.
func (s *Service) keepOpen(ctx context.Context, conv Conversation, req *TurnRequest, out *turnOutcome, thread *string) func() {
	req.TurnID = cmp.Or(req.TurnID, req.RequestMessageID, ids.New())
	t := openTurnRecord{ID: req.TurnID, UserID: req.ViaUserID, Answer: req.Answer != nil}
	if req.Target != nil {
		t.ComputerID = req.Target.ComputerID
	}
	s.noteOpen(ctx, conv, t)
	return func() {
		if s.cut(out) {
			return
		}
		fresh := *thread != conv.ThreadID && (out.result == nil || out.result.State != harness.TurnDone)
		s.noteEnded(ctx, conv.ID, t.ID, fresh)
	}
}

// turnOutcome keeps how a turn nobody else observes ended.
type turnOutcome struct {
	nopObserver
	result  *harness.TurnResult
	replyID string
}

func (o *turnOutcome) OnFinished(result harness.TurnResult, replyMessageID string) {
	o.result, o.replyID = &result, replyMessageID
}

// cut is whether the server's own shutdown ended the turn rather than the harness.
func (s *Service) cut(o *turnOutcome) bool {
	return s.shuttingDown() && (o.result == nil || o.result.State == harness.TurnError && !o.result.SessionGone)
}

// ResumeTurnsAfterRestart takes up the chat turns the last stop cut off; call it at boot, before any session update.
func (s *Service) ResumeTurnsAfterRestart(ctx context.Context) error {
	convs, err := s.conversations.ConversationsWithOpenTurns(ctx)
	if err != nil {
		return fmt.Errorf("list conversations with open turns: %w", err)
	}
	for _, conv := range convs {
		m := parseSeen(conv.SeenMarker)
		if len(m.Turns) == 0 {
			continue
		}
		s.seenMu.Lock()
		s.openTurns[conv.ID] = m
		s.seenMu.Unlock()
		s.mu.Lock()
		s.cutTurns[conv.ID] = slices.Clone(m.Turns)
		s.mu.Unlock()
		if s.claimFollow(conv.ID) {
			logging.Go(s.log, "agent resume turns", func() { s.resumeCut(context.WithoutCancel(ctx), conv.ID) })
		}
	}
	return nil
}

// resumeCut follows the conversation's cut turns to their replies, or says of one that it never reached the agent. One
// whose computer is away stays, for the news that comes once it is back.
func (s *Service) resumeCut(ctx context.Context, conversationID string) {
	defer s.releaseFollow(conversationID)
	s.mu.Lock()
	turns := s.cutTurns[conversationID]
	delete(s.cutTurns, conversationID)
	s.mu.Unlock()
	for _, t := range turns {
		out := s.followCut(ctx, conversationID, t)
		if s.cut(out) {
			return
		}
		if out.result.Unreached {
			s.postSystemMessage(ctx, conversationID, t.UserID, cutAwayLine)
			s.mu.Lock()
			s.cutTurns[conversationID] = append(s.cutTurns[conversationID], t)
			s.mu.Unlock()
			continue
		}
		if out.result.SessionGone || t.Answer && out.replyID == "" && out.result.State == harness.TurnDone {
			s.postSystemMessage(ctx, conversationID, t.UserID, neverReachedLine)
		}
		s.noteEnded(ctx, conversationID, t.ID, false)
	}
}

// The lines under a mention a restart cut off.
const (
	neverReachedLine = "Nexul restarted before the agent got this message. Send it again."
	cutAwayLine      = "Nexul restarted while the agent was on this. Its reply shows here once the computer is back."
)

func (s *Service) followCut(ctx context.Context, conversationID string, t openTurnRecord) *turnOutcome {
	out := &turnOutcome{result: &harness.TurnResult{State: harness.TurnError, SessionGone: true}}
	conv, err := s.conversations.GetConversation(ctx, conversationID)
	if err != nil {
		s.log.Warn("agent: read the conversation of a cut turn failed", "conversation", conversationID, "error", err)
	}
	if err != nil || conv.ThreadID == "" {
		return out
	}
	req := TurnRequest{ConversationID: conversationID, ViaUserID: t.UserID, Watch: true, TurnID: t.ID, OnlyTurn: !t.Answer, Observer: out}
	if t.Answer {
		req.Since = parseSeen(conv.SeenMarker).Since
	}
	if t.ComputerID != "" {
		req.Target = &TargetOverride{ComputerID: t.ComputerID}
	}
	s.runChatTurn(ctx, req)
	return out
}

// hasCut is whether a cut turn still waits for its computer.
func (s *Service) hasCut(conversationID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cutTurns[conversationID]) > 0
}
