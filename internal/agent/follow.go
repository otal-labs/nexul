package agent

import (
	"context"
	"errors"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// lookupWithin bounds reading the conversation a session update is about, which runs on the harness's own stream.
const lookupWithin = 10 * time.Second

// ThreadFollower takes over following a thread that has news when it keeps its own record of the work there (a play's
// trail); ok false leaves it to a plain turn, and done closes once its turn ends.
type ThreadFollower interface {
	FollowThread(ctx context.Context, conversationID, threadID, userID, computerID, since string) (done <-chan struct{}, ok bool)
	// ComputerBack says computerID is heard again, for the work there that could not be followed while it was away.
	ComputerBack(ctx context.Context, computerID string)
}

// RunContinuer takes an Agent mention as a run: a ticket play it names starts on its ticket (ADR 0298), else a mention on
// a conversation whose newest run has ended is that run's next turn (ADR 0128); false leaves it to a plain turn.
type RunContinuer interface {
	ContinueThread(ctx context.Context, m Mention) bool
}

// Mention is an Agent mention offered to the continuer.
type Mention struct {
	ConversationID string
	// MessageID is the message that mentions the Agent; a redelivery of it carries the same id.
	MessageID string
	// ThreadID is the conversation's harness thread now; a run whose thread it no longer is was moved past.
	ThreadID string
	// ComputerID is the poster's pick for the turn, if any; a run on another computer leaves it to a plain turn.
	ComputerID string
	UserID     string
	Message    string
	// WorkspaceID and TicketID are the conversation's; TicketID is "" outside a ticket's thread.
	WorkspaceID string
	TicketID    string
}

// SetContinuer registers the continuer a mention is offered to first.
func (s *Service) SetContinuer(c RunContinuer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.continuer = c
}

// SetFollower registers the follower asked first; call it before any session update can arrive.
func (s *Service) SetFollower(f ThreadFollower) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.follower = f
}

// OnSessionUpdate follows a conversation's harness thread again once the harness reports news on it that no turn here
// is watching: work under way, or a turn newer than the last one a turn here saw end (ADR 0127). It never blocks the
// harness's stream for longer than one lookup.
func (s *Service) OnSessionUpdate(userID, computerID string, u harness.SessionUpdate) {
	if u.SessionID == "" || userID == "" || u.RowOnly {
		return
	}
	// News from a computer says it is there, for the turns a restart cut off on it.
	s.resumeCutOn(computerID)
	s.lookAt(userID, computerID, u)
}

// lookAt is OnSessionUpdate for one thread.
func (s *Service) lookAt(userID, computerID string, u harness.SessionUpdate) {
	if u.SessionID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupWithin)
	defer cancel()
	if u.Gone || !u.Background {
		s.endBackground(ctx, u.SessionID)
	}
	if u.Gone {
		return
	}
	conv, err := s.conversations.ConversationByThread(ctx, u.SessionID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return
	}
	if err != nil {
		s.log.Warn("agent: read the conversation of a harness thread failed", "thread", u.SessionID, "error", err)
		return
	}
	if u.Background {
		s.noteBackground(ctx, u.SessionID, computerID, conv)
	}
	if s.keepNews(conv.ID, userID, computerID, u) || !s.claimFollow(conv.ID) {
		return
	}
	since, news := s.newsSince(ctx, conv, u)
	if !news {
		s.releaseFollow(conv.ID)
		return
	}
	logging.Go(s.log, "agent follow", func() {
		s.follow(conv.ID, u.SessionID, userID, computerID, since)
		// It caught up on one turn; a later one that ended meanwhile sends no news of its own.
		if seen := s.seenBy(context.Background(), conv.ID); seen != since && s.later(u.Latest, seen) {
			u.Working = false
			s.lookAt(userID, computerID, u)
		}
	})
}

// later is whether a harness that can tell puts the marker latest after seen.
func (s *Service) later(latest, seen string) bool {
	for _, c := range s.harnesses {
		if o, ok := c.(harness.MarkerOrderer); ok && o.MarkerOrder(seen) > 0 && o.MarkerOrder(latest) > o.MarkerOrder(seen) {
			return true
		}
	}
	return false
}

// newsSince is the marker the conversation has seen its thread up to, and whether the update tells of anything after it. It
// reads the conversation again, now that no turn runs here: one that just ended saved how far it saw the thread.
func (s *Service) newsSince(ctx context.Context, conv Conversation, u harness.SessionUpdate) (since string, news bool) {
	conv, err := s.conversations.GetConversation(ctx, conv.ID)
	if err != nil {
		s.log.Warn("agent: read how far a harness thread was seen failed", "thread", u.SessionID, "error", err)
		return "", false
	}
	since = parseSeen(conv.SeenMarker).Since
	if since != "" {
		return since, u.Working || (u.Latest != "" && u.Latest != since)
	}
	// A thread from before Nexul kept a marker starts from what is there now, so its past never replays.
	s.markSeenOn(ctx, conv.ID, u.SessionID, nil, &harness.TurnResult{Marker: u.Latest})
	return "", u.Working
}

// follow runs the catch-up through the follower when it takes it, else as a plain turn, and frees the conversation after.
func (s *Service) follow(conversationID, threadID, userID, computerID, since string) {
	defer s.releaseFollow(conversationID)
	ctx := context.Background()
	s.mu.Lock()
	follower := s.follower
	s.mu.Unlock()
	if follower != nil {
		if done, ok := follower.FollowThread(ctx, conversationID, threadID, userID, computerID, since); ok {
			<-done
			return
		}
	}
	s.runChatTurn(ctx, TurnRequest{ConversationID: conversationID, ViaUserID: userID, Watch: true, Since: since, Target: &TargetOverride{ComputerID: computerID}})
}

// claimFollow reserves a conversation no turn is running on for one catch-up; false when a turn or a catch-up has it.
func (s *Service) claimFollow(conversationID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.active[conversationID]) > 0 || s.following[conversationID] {
		return false
	}
	s.following[conversationID] = true
	return true
}

func (s *Service) releaseFollow(conversationID string) {
	s.mu.Lock()
	delete(s.following, conversationID)
	s.mu.Unlock()
	s.retryCut(conversationID)
}
