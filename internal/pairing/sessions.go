package pairing

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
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
	ComputerID string `json:"computer_id"`
	Name       string `json:"name"`
	// Shown is its owner's switch showing these to teammates (ADR 0485).
	Shown    bool          `json:"shown,omitempty"`
	Unread   string        `json:"unread,omitempty"`
	Sessions []LiveSession `json:"sessions"`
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
	defer s.announceShown(context.Background(), computerID)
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
	s.noteHeldSession(computerID, u)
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
	s.publishSessions(ctx, SessionsChangedEvent{ComputerID: computerID, UserID: userID, MembersOnly: true})
	s.announceShown(ctx, computerID)
}

func (s *Service) publishSessions(ctx context.Context, e SessionsChangedEvent) {
	if s.bus == nil {
		return
	}
	if err := s.bus.Publish(ctx, TopicSessionsChanged, e); err != nil {
		logging.FromCtx(ctx).Warn("publish live sessions change", "computer_id", e.ComputerID, "error", err)
	}
}

// LiveSessions are the sessions going on now on each of the caller's own computers, as its held connection last said; it
// asks no computer.
func (s *Service) LiveSessions(ctx context.Context, userID string) ([]ComputerSessions, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	computers, err := s.repo.ListComputersFor(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list computers: %w", err)
	}
	computers = slices.DeleteFunc(computers, func(c Computer) bool { return c.Shared != nil || c.IsUnfinishedSetup() })
	shared, err := s.sharedOnes(ctx, computers...)
	if err != nil {
		return nil, err
	}
	out := []ComputerSessions{}
	for _, c := range computers {
		one, err := s.sessionsOn(ctx, c, slices.Contains(shared, c.ID))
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
	shared, err := s.sharedOnes(ctx, *c)
	if err != nil {
		return ComputerSessions{}, err
	}
	one, err := s.sessionsOn(ctx, *c, len(shared) > 0)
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
	one.Sessions, err = s.liveSessions(ctx, *c, len(shared) > 0, slices.DeleteFunc(all, func(u harness.SessionUpdate) bool { return !isLive(u) }))
	return one, err
}

// sharedOnes are the ids of the computers among cs whose owner lets anyone else use them, in one read.
func (s *Service) sharedOnes(ctx context.Context, cs ...Computer) ([]string, error) {
	computerIDs := make([]string, 0, len(cs))
	for _, c := range cs {
		computerIDs = append(computerIDs, c.ID)
	}
	shared, err := s.repo.SharedWithAnyone(ctx, computerIDs)
	if err != nil {
		return nil, fmt.Errorf("read which computers are shared: %w", err)
	}
	return shared, nil
}

// sessionsOn reads c's sessions from what its held connection reported.
func (s *Service) sessionsOn(ctx context.Context, c Computer, shared bool) (ComputerSessions, error) {
	out := ComputerSessions{ComputerID: c.ID, Name: c.Name, Shown: c.ShowSessions, Sessions: []LiveSession{}}
	if _, ok := s.harnesses[c.Kind].(harness.SessionWatcher); !ok {
		out.Unread = "Update T3 Code on " + c.Name + " to see its sessions"
		return out, nil
	}
	rows, connected := s.heldRows(c.ID)
	if !connected {
		out.Unread = "T3 Code on " + c.Name + " isn't connected"
		return out, nil
	}
	var err error
	out.Sessions, err = s.liveSessions(ctx, c, shared, rows)
	return out, err
}

// heldRows are the live sessions computerID's held connection reported; connected is false when none is held.
func (s *Service) heldRows(computerID string) (rows []harness.SessionUpdate, connected bool) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	h := s.live[computerID]
	if h == nil || !h.connected {
		return nil, false
	}
	for _, u := range h.rows {
		rows = append(rows, u)
	}
	return rows, true
}

// liveSessions is rows as c's owner reads them, longest under way first.
func (s *Service) liveSessions(ctx context.Context, c Computer, shared bool, rows []harness.SessionUpdate) ([]LiveSession, error) {
	rows, err := s.ownRows(ctx, c, shared, rows)
	if err != nil {
		return nil, err
	}
	out := []LiveSession{}
	for _, u := range rows {
		out = append(out, liveSession(c, u))
	}
	slices.SortFunc(out, func(a, b LiveSession) int {
		return cmp.Or(deref(a.Since, time.Time{}).Compare(deref(b.Since, time.Time{})), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// ownRows are the rows that are c's owner's. One that may be somebody else's is left out unless a run of the owner's is at
// the root of its line: its title may name what they can open and the owner cannot.
func (s *Service) ownRows(ctx context.Context, c Computer, shared bool, rows []harness.SessionUpdate) ([]harness.SessionUpdate, error) {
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
		var err error
		if own, err = s.repo.OwnSessions(ctx, c.ID, c.UserID, asked); err != nil {
			return nil, fmt.Errorf("read whose sessions run on %s: %w", c.Name, err)
		}
	}
	return slices.DeleteFunc(slices.Clone(rows), func(u harness.SessionUpdate) bool {
		return doubtful(u) && !slices.Contains(own, u.Row.RootID)
	}), nil
}

func stateOf(u harness.SessionUpdate) SessionState {
	if u.Row.Asking {
		return SessionWaiting
	}
	if u.Working {
		return SessionWorking
	}
	return SessionBackground
}

func liveSession(c Computer, u harness.SessionUpdate) LiveSession {
	l := LiveSession{ID: u.SessionID, Title: u.Row.Title, Branch: u.Row.Branch, State: stateOf(u)}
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
