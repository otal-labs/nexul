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
	// ThreadID is the harness thread the prompt went to, "" before it did. A conversation's own moves on with each turn.
	ThreadID string `json:"thread,omitempty"`
	// Told is a turn whose computer was away at a boot, and whose person has read so.
	Told bool `json:"told,omitempty"`
}

// seenMark is what a conversation's seen marker holds: the marker alone, or with the chat turns under way beside it.
type seenMark struct {
	Since string           `json:"since"`
	Turns []openTurnRecord `json:"turns"`
}

// sinceStart is the marker of a thread Nexul made and has seen nothing of yet: any turn there is news.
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

// noteEnded drops the turn.
func (s *Service) noteEnded(ctx context.Context, conversationID, turnID string) {
	s.updateSeen(context.WithoutCancel(ctx), conversationID, func(m *seenMark) {
		m.Turns = slices.DeleteFunc(m.Turns, func(t openTurnRecord) bool { return t.ID == turnID })
	})
}

// noteTurn changes what the conversation keeps of one of its open turns.
func (s *Service) noteTurn(ctx context.Context, conversationID, turnID string, change func(t *openTurnRecord)) {
	s.updateSeen(ctx, conversationID, func(m *seenMark) {
		for i := range m.Turns {
			if m.Turns[i].ID == turnID {
				change(&m.Turns[i])
			}
		}
	})
}

// updateSeen changes what the conversation's marker holds and saves it; one at a time, so the row ends as the last change.
func (s *Service) updateSeen(ctx context.Context, conversationID string, change func(m *seenMark)) {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	s.saveSeen(ctx, conversationID, change)
}

// saveSeen is updateSeen under seenMu.
func (s *Service) saveSeen(ctx context.Context, conversationID string, change func(m *seenMark)) {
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
func (s *Service) keepOpen(ctx context.Context, conv Conversation, req *TurnRequest, out *turnOutcome) func() {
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
		s.noteEnded(ctx, conv.ID, t.ID)
	}
}

// notedOpening adds to a tracked turn's record where its prompt goes, before it does; "" is the harness refusing it.
func (s *Service) notedOpening(ctx context.Context, tracked bool, conversationID, turnID, computerID string, opening func(string)) func(string) {
	if !tracked {
		return opening
	}
	return func(threadID string) {
		opening(threadID)
		s.noteTurn(ctx, conversationID, turnID, func(t *openTurnRecord) {
			t.ThreadID, t.ComputerID = threadID, cmp.Or(t.ComputerID, computerID)
		})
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
		s.startCut(conv.ID, anyComputer)
	}
	return nil
}

// anyComputer is resumeCut for every cut turn of a conversation.
const anyComputer = ""

// startCut runs resumeCut, once whatever has the conversation is over; news on its thread waits meanwhile and is looked at
// after.
func (s *Service) startCut(conversationID, computerID string) {
	s.mu.Lock()
	if len(s.active[conversationID]) > 0 || s.following[conversationID] {
		if !slices.Contains(s.cutDue[conversationID], computerID) {
			s.cutDue[conversationID] = append(s.cutDue[conversationID], computerID)
		}
		s.mu.Unlock()
		return
	}
	s.following[conversationID] = true
	s.mu.Unlock()
	release := s.holdNews(conversationID)
	logging.Go(s.log, "agent resume turns", func() {
		defer release()
		defer s.releaseFollow(conversationID)
		s.resumeCut(context.Background(), conversationID, computerID)
	})
}

// resumeCut follows the conversation's cut turns on computerID to their replies, or says of one that it never reached the
// agent. One whose computer is away stays until that computer is heard from again.
func (s *Service) resumeCut(ctx context.Context, conversationID, computerID string) {
	for _, t := range s.takeCut(conversationID, computerID) {
		out := s.followCut(ctx, conversationID, t)
		if s.cut(out) {
			return
		}
		if out.result.Unreached {
			s.leaveCut(ctx, conversationID, t)
			continue
		}
		if out.result.SessionGone || t.Answer && out.replyID == "" && out.result.State == harness.TurnDone {
			s.postSystemMessage(ctx, conversationID, t.UserID, neverReachedLine)
		}
		s.noteEnded(ctx, conversationID, t.ID)
	}
}

// retryCut starts the first resumeCut that found the conversation taken; the others wait for it in turn.
func (s *Service) retryCut(conversationID string) {
	s.mu.Lock()
	due := s.cutDue[conversationID]
	delete(s.cutDue, conversationID)
	s.mu.Unlock()
	for _, computerID := range due {
		s.startCut(conversationID, computerID)
	}
}

// takeCut takes the conversation's cut turns that ran on computerID, or may have, out of those left to follow.
func (s *Service) takeCut(conversationID, computerID string) []openTurnRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	var taken, left []openTurnRecord
	for _, t := range s.cutTurns[conversationID] {
		if computerID == anyComputer || t.ComputerID == "" || t.ComputerID == computerID {
			taken = append(taken, t)
			continue
		}
		left = append(left, t)
	}
	s.cutTurns[conversationID] = left
	if len(left) == 0 {
		delete(s.cutTurns, conversationID)
	}
	return taken
}

// leaveCut keeps a turn whose computer is away, and says so once.
func (s *Service) leaveCut(ctx context.Context, conversationID string, t openTurnRecord) {
	if !t.Told {
		t.Told = true
		s.postSystemMessage(ctx, conversationID, t.UserID, cutAwayLine)
		s.noteTurn(ctx, conversationID, t.ID, func(kept *openTurnRecord) { kept.Told = true })
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cutTurns[conversationID] = append(s.cutTurns[conversationID], t)
}

// resumeCutOn takes up the cut turns waiting for computerID, which Nexul hears again, and lets the follower do the same.
func (s *Service) resumeCutOn(computerID string) {
	s.mu.Lock()
	follower := s.follower
	var waiting []string
	for id, turns := range s.cutTurns {
		if slices.ContainsFunc(turns, func(t openTurnRecord) bool { return t.ComputerID == computerID || t.ComputerID == "" }) {
			waiting = append(waiting, id)
		}
	}
	s.mu.Unlock()
	if follower != nil {
		follower.ComputerBack(context.Background(), computerID)
	}
	for _, id := range waiting {
		s.startCut(id, computerID)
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
	threadID := cmp.Or(t.ThreadID, conv.ThreadID)
	if err != nil || threadID == "" {
		return out
	}
	req := TurnRequest{ConversationID: conversationID, ViaUserID: t.UserID, Watch: true, TurnID: t.ID, OnlyTurn: !t.Answer, Observer: out, Aside: threadID != conv.ThreadID}
	if t.Answer && !req.Aside {
		req.Since = parseSeen(conv.SeenMarker).Since
	}
	if t.ComputerID != "" {
		req.Target = &TargetOverride{ComputerID: t.ComputerID, ThreadID: threadID}
	}
	s.runChatTurn(ctx, req)
	return out
}
