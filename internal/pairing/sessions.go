package pairing

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// presenceConnected is the keeper's state for a computer whose T3 Code it holds a connection to.
const presenceConnected = "connected"

// SessionState is how a live session stands.
type SessionState string

const (
	SessionWorking SessionState = "working"
	// SessionWaiting is a turn stopped on a question or an approval.
	SessionWaiting SessionState = "waiting"
	// SessionBackground is work a session left running past its turn.
	SessionBackground SessionState = "background"
)

// LiveSession is one agent session going on now on a computer, started from Nexul or not (ADR 0401).
type LiveSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Project is the title of the T3 project it runs in.
	Project string       `json:"project,omitempty"`
	Branch  string       `json:"branch,omitempty"`
	State   SessionState `json:"state"`
	Since   *time.Time   `json:"since,omitempty"`
}

// ComputerSessions are the live sessions on one computer; Unread is why they are not known.
type ComputerSessions struct {
	ComputerID string        `json:"computer_id"`
	Name       string        `json:"name"`
	Unread     string        `json:"unread,omitempty"`
	Sessions   []LiveSession `json:"sessions"`
}

// heldSessions are the live sessions of a computer, as its held connection reports them.
type heldSessions struct {
	connected bool
	rows      map[string]harness.SessionUpdate
}

// isLive is whether u is a session of its own going on now: a subagent's is part of the one that delegated to it, and one
// whose line has no known root could be anybody's.
func isLive(u harness.SessionUpdate) bool {
	return !u.Gone && !u.Row.Subagent && u.Row.RootID != "" && (u.Working || u.Background || u.Row.Asking)
}

// noteHeld follows Nexul's connection to a computer: each new one reports every session again, so an ended one keeps none.
func (s *Service) noteHeld(computerID, state string) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if state != presenceConnected {
		delete(s.live, computerID)
		return
	}
	s.held(computerID).connected = true
}

// held is computerID's entry, made when there is none; the caller holds liveMu.
func (s *Service) held(computerID string) *heldSessions {
	if s.live[computerID] == nil {
		s.live[computerID] = &heldSessions{rows: map[string]harness.SessionUpdate{}}
	}
	return s.live[computerID]
}

// NoteSession is the presence keeper's listener: it keeps the sessions going on now, and tells the owner's open views
// when one of them changed.
func (s *Service) NoteSession(userID, computerID string, u harness.SessionUpdate) {
	u.RowOnly = false
	s.liveMu.Lock()
	h := s.held(computerID)
	was, listed := h.rows[u.SessionID]
	live := isLive(u)
	delete(h.rows, u.SessionID)
	if live {
		h.rows[u.SessionID] = u
	}
	s.liveMu.Unlock()
	if s.bus == nil || !live && !listed || live && was == u {
		return
	}
	ctx := context.Background()
	if err := s.bus.Publish(ctx, TopicSessionsChanged, SessionsChangedEvent{ComputerID: computerID, UserID: userID, MembersOnly: true}); err != nil {
		logging.FromCtx(ctx).Warn("publish live sessions change", "computer_id", computerID, "error", err)
	}
}

// LiveSessions are the sessions going on now on each of the caller's own computers, as its held connection last said; it
// asks no computer.
func (s *Service) LiveSessions(ctx context.Context, userID string) ([]ComputerSessions, error) {
	computers, err := s.ListComputers(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := []ComputerSessions{}
	for _, c := range computers {
		if c.Shared != nil || c.Unfinished {
			continue
		}
		one, err := s.sessionsOn(ctx, c)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// ComputerSessions are the live sessions on one of the caller's own computers, asked of it when Nexul holds no connection
// to it, as when its owner has Nexul open nowhere.
func (s *Service) ComputerSessions(ctx context.Context, userID, computerID string) (ComputerSessions, error) {
	c, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return ComputerSessions{}, err
	}
	one, err := s.sessionsOn(ctx, *c)
	lister, ok := s.harnesses[c.Kind].(harness.SessionLister)
	if err != nil || one.Unread == "" || !ok {
		return one, err
	}
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return one, nil //nolint:nilerr // a computer with no session of its own is already said to be unread
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	all, err := lister.ListSessions(ctx, session.Session())
	if err != nil {
		logging.FromCtx(ctx).Warn("computer sessions unavailable", "computer_id", computerID, "error", err)
		return one, nil
	}
	one.Unread = ""
	one.Sessions, err = s.liveSessions(ctx, *c, slices.DeleteFunc(all, func(u harness.SessionUpdate) bool { return !isLive(u) }))
	return one, err
}

// sessionsOn reads c's sessions from what its held connection reported.
func (s *Service) sessionsOn(ctx context.Context, c Computer) (ComputerSessions, error) {
	out := ComputerSessions{ComputerID: c.ID, Name: c.Name, Sessions: []LiveSession{}}
	if _, ok := s.harnesses[c.Kind].(harness.SessionWatcher); !ok {
		out.Unread = "Update T3 Code on " + c.Name + " to see its sessions"
		return out, nil
	}
	s.liveMu.Lock()
	h := s.live[c.ID]
	connected := h != nil && h.connected
	var rows []harness.SessionUpdate
	if connected {
		for _, u := range h.rows {
			rows = append(rows, u)
		}
	}
	s.liveMu.Unlock()
	if !connected {
		out.Unread = "T3 Code on " + c.Name + " isn't connected"
		return out, nil
	}
	var err error
	out.Sessions, err = s.liveSessions(ctx, c, rows)
	return out, err
}

// liveSessions is rows as c's owner reads them, longest under way first. One that may be somebody else's is left out unless
// a run of the owner's is at the root of its line: its title may name what they can open and the owner cannot.
func (s *Service) liveSessions(ctx context.Context, c Computer, rows []harness.SessionUpdate) ([]LiveSession, error) {
	shared, err := s.repo.SharedWithAnyone(ctx, c.ID)
	if err != nil {
		return nil, fmt.Errorf("read who %s is shared with: %w", c.Name, err)
	}
	// Nothing on a thread an agent opened by itself says whose agent it was.
	doubtful := func(u harness.SessionUpdate) bool { return u.Row.OwnToken || shared && u.Row.ByAgent }
	var asked []string
	for _, u := range rows {
		if doubtful(u) {
			asked = append(asked, u.Row.RootID)
		}
	}
	var own []string
	if len(asked) > 0 {
		if own, err = s.repo.OwnSessions(ctx, c.ID, c.UserID, asked); err != nil {
			return nil, fmt.Errorf("read whose sessions run on %s: %w", c.Name, err)
		}
	}
	out := []LiveSession{}
	for _, u := range rows {
		if doubtful(u) && !slices.Contains(own, u.Row.RootID) {
			continue
		}
		out = append(out, liveSession(c, u))
	}
	slices.SortFunc(out, func(a, b LiveSession) int {
		return cmp.Or(deref(a.Since, time.Time{}).Compare(deref(b.Since, time.Time{})), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func liveSession(c Computer, u harness.SessionUpdate) LiveSession {
	l := LiveSession{ID: u.SessionID, Title: u.Row.Title, Branch: u.Row.Branch, State: SessionBackground}
	if u.Working {
		l.State = SessionWorking
	}
	if u.Row.Asking {
		l.State = SessionWaiting
	}
	if !u.Row.Since.IsZero() {
		l.Since = &u.Row.Since
	}
	if c.Facts != nil {
		if i := slices.IndexFunc(c.Facts.Projects, func(p harness.Project) bool { return p.ID == u.Row.ProjectID }); i >= 0 {
			l.Project = c.Facts.Projects[i].Title
		}
	}
	return l
}
