package pairing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// teamTitleRunes cuts the title a teammate reads: T3 Code makes it from a first message of any length.
const teamTitleRunes = 120

// TeamSession is all a teammate reads of a session someone shows (ADR 0485).
type TeamSession struct {
	Person   string `json:"person"`
	Computer string `json:"computer"`
	Title    string `json:"title"`
	// Projects are the Nexul projects its folder belongs to, each one open to the reader.
	Projects []string     `json:"projects"`
	State    SessionState `json:"state"`
}

// SessionTarget is what a session Nexul started works on: a ticket's project, "" for a chat, a doc or anything else.
type SessionTarget struct {
	SessionID       string
	TicketProjectID string
}

// shownSession is a session on show, with what a reader must open to be told of it.
type shownSession struct {
	id string
	TeamSession
	projectIDs []string
	// ticketProjectID is the project whose ticket it is about, which its reader must read tickets in; "" for none.
	ticketProjectID string
}

// errShowOnOwnDevice refuses showing a computer's sessions to anything but its owner's own device (ADR 0485).
var errShowOnOwnDevice = fmt.Errorf("%w: only you can show your sessions to your team or hide them, from Nexul's web app signed in as yourself: open the computer in Computers", apperrs.ErrForbidden)

// ShowSessions shows the sessions on one of the caller's own computers to teammates, or hides them again.
func (s *Service) ShowSessions(own identity.OwnDevice, userID, computerID string, on bool) (*Computer, error) {
	ctx := own.Context()
	c, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetComputerShowSessions(ctx, userID, c.ID, on, s.now().UTC()); err != nil {
		return nil, fmt.Errorf("show the sessions of computer %s: %w", c.ID, err)
	}
	s.publishSessions(ctx, SessionsChangedEvent{ComputerID: c.ID, UserID: userID, Shown: &on, MembersOnly: true})
	s.announceShown(ctx, c.ID)
	c.ShowSessions, c.BearerToken = on, ""
	return c, nil
}

// TeamSessions are the sessions going on now that teammates show and the caller on ctx may read, from the connections
// already held; it asks no computer. Nobody reads them through a view-as, an automation or an integration.
func (s *Service) TeamSessions(ctx context.Context) ([]TeamSession, error) {
	reader, _ := identity.ActorFromCtx(ctx)
	if reader.ID == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	out := []TeamSession{}
	if reader.Viewer != nil || reader.Automation != nil || reader.Scopes != nil {
		return out, nil
	}
	shown, err := s.shownOn(ctx, s.connectedComputers()...)
	if err != nil {
		return nil, err
	}
	for _, one := range shown {
		if one.ownerID == reader.ID {
			continue
		}
		for _, session := range one.sessions {
			reads, err := s.reads(ctx, session)
			if err != nil {
				return nil, err
			}
			if reads {
				out = append(out, session.TeamSession)
			}
		}
	}
	slices.SortFunc(out, func(a, b TeamSession) int {
		return cmp.Or(cmp.Compare(a.Person, b.Person), cmp.Compare(a.Computer, b.Computer), cmp.Compare(a.Title, b.Title))
	})
	return out, nil
}

// reads is whether the caller on ctx may read session; teamSessionsFrame in server/cmd holds its frame to the same.
func (s *Service) reads(ctx context.Context, session shownSession) (bool, error) {
	for _, projectID := range session.projectIDs {
		if open, err := s.opens(ctx, projectID, permissions.Member); err != nil || !open {
			return false, err
		}
	}
	if session.ticketProjectID == "" {
		return true, nil
	}
	return s.opens(ctx, session.ticketProjectID, permissions.TicketsRead)
}

func (s *Service) opens(ctx context.Context, projectID string, action permissions.Action) (bool, error) {
	err := s.projects.RequireProject(ctx, projectID, action)
	if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) connectedComputers() []string {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	var out []string
	for id, h := range s.live {
		if h.connected && len(h.rows) > 0 {
			out = append(out, id)
		}
	}
	return out
}

// shownComputer is a computer whose owner shows its sessions, with those on show.
type shownComputer struct {
	ownerID  string
	sessions []shownSession
}

// shownOn is what is on show on the computers among computerIDs whose owner switched it on and may still act.
func (s *Service) shownOn(ctx context.Context, computerIDs ...string) ([]shownComputer, error) {
	if len(computerIDs) == 0 || s.projects == nil {
		return nil, nil
	}
	computers, err := s.repo.ListShowingComputers(ctx, computerIDs)
	if err != nil {
		return nil, fmt.Errorf("list the computers showing their sessions: %w", err)
	}
	shared, err := s.sharedOnes(ctx, computers...)
	if err != nil {
		return nil, err
	}
	var out []shownComputer
	for _, c := range computers {
		if s.active != nil {
			active, err := s.active(ctx, c.UserID)
			if err != nil {
				return nil, fmt.Errorf("read whether %s's owner is active: %w", c.ID, err)
			}
			if !active {
				continue
			}
		}
		sessions, err := s.shownSessions(ctx, c, slices.Contains(shared, c.ID))
		if err != nil {
			return nil, err
		}
		out = append(out, shownComputer{ownerID: c.UserID, sessions: sessions})
	}
	return out, nil
}

// shownSessions are c's sessions as its owner's own list holds them, less those a teammate never reads: one in a folder of
// no project, and one Nexul started on anything but a ticket, whose chat or doc has readers of its own.
func (s *Service) shownSessions(ctx context.Context, c Computer, shared bool) ([]shownSession, error) {
	held, _ := s.heldRows(c.ID)
	rows, err := s.ownRows(ctx, c, shared, held)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	folders, err := s.folderProjects(ctx, c)
	if err != nil {
		return nil, err
	}
	targets, err := s.sessionTargets(ctx, rows)
	if err != nil {
		return nil, err
	}
	var out []shownSession
	for _, u := range rows {
		one := shownSession{id: u.SessionID, projectIDs: slices.Clone(folders[u.Row.ProjectID])}
		if len(one.projectIDs) == 0 {
			continue
		}
		var private bool
		if one.ticketProjectID, private = ticketOf(u, targets); private {
			continue
		}
		if one.ticketProjectID != "" && !slices.Contains(one.projectIDs, one.ticketProjectID) {
			one.projectIDs = append(one.projectIDs, one.ticketProjectID)
		}
		slices.Sort(one.projectIDs)
		one.TeamSession = TeamSession{Person: c.Shared.OwnerName, Computer: c.Name, Title: harness.Preview(u.Row.Title, teamTitleRunes), State: stateOf(u)}
		out = append(out, one)
	}
	return out, s.nameProjects(ctx, out)
}

// ticketOf is the project whose ticket u is about, "" for a session Nexul didn't start; private is one it started on
// anything else, or on tickets of two projects, which can't be told apart.
func ticketOf(u harness.SessionUpdate, targets []SessionTarget) (projectID string, private bool) {
	for _, t := range targets {
		if t.SessionID != u.SessionID && t.SessionID != u.Row.RootID {
			continue
		}
		if t.TicketProjectID == "" || projectID != "" && projectID != t.TicketProjectID {
			return "", true
		}
		projectID = t.TicketProjectID
	}
	return projectID, false
}

func (s *Service) sessionTargets(ctx context.Context, rows []harness.SessionUpdate) ([]SessionTarget, error) {
	asked := make([]string, 0, 2*len(rows))
	for _, u := range rows {
		asked = append(asked, u.SessionID, u.Row.RootID)
	}
	slices.Sort(asked)
	targets, err := s.repo.SessionTargets(ctx, slices.Compact(asked))
	if err != nil {
		return nil, fmt.Errorf("read what the sessions work on: %w", err)
	}
	return targets, nil
}

// folderProjects are, per T3 project on c, the Nexul projects its folder belongs to: each its owner picked it for, and the
// one whose repository it is a clone of. One picked for a project its owner can no longer open belongs to none.
func (s *Service) folderProjects(ctx context.Context, c Computer) (map[string][]string, error) {
	asOwner := identity.WithActor(ctx, identity.Actor{ID: c.UserID})
	links, err := s.repo.ListProjectLinks(ctx, c.UserID)
	if err != nil {
		return nil, fmt.Errorf("list project links: %w", err)
	}
	out := map[string][]string{}
	var closed []string
	for _, link := range links {
		for _, pick := range link.Checkouts {
			folder := pick.HarnessProjectID
			if pick.ComputerID != c.ID || folder == "" || slices.Contains(out[folder], link.ProjectID) {
				continue
			}
			open, err := s.opens(asOwner, link.ProjectID, permissions.Member)
			if err != nil {
				return nil, err
			}
			if !open {
				closed = append(closed, folder)
				continue
			}
			out[folder] = append(out[folder], link.ProjectID)
		}
	}
	if err := s.addClones(asOwner, c, out); err != nil {
		return nil, err
	}
	for _, id := range closed {
		delete(out, id)
	}
	return out, nil
}

// addClones adds to out the project of the repository each T3 project on c is a clone of, when its owner can open it.
func (s *Service) addClones(asOwner context.Context, c Computer, out map[string][]string) error {
	if c.Facts == nil {
		return nil
	}
	clones := map[string][]string{}
	for _, p := range c.Facts.Projects {
		if repository, ok := strings.CutPrefix(strings.ToLower(p.Repository), "github.com/"); ok {
			clones[repository] = append(clones[repository], p.ID)
		}
	}
	projects, err := s.repo.ProjectsOfRepositories(asOwner, sortedKeys(clones))
	if err != nil {
		return fmt.Errorf("read whose repositories are on computer %s: %w", c.ID, err)
	}
	for repository, projectID := range projects {
		open, err := s.opens(asOwner, projectID, permissions.Member)
		if err != nil {
			return err
		}
		if !open {
			continue
		}
		for _, id := range clones[repository] {
			if !slices.Contains(out[id], projectID) {
				out[id] = append(out[id], projectID)
			}
		}
	}
	return nil
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (s *Service) nameProjects(ctx context.Context, sessions []shownSession) error {
	var projectIDs []string
	for _, one := range sessions {
		projectIDs = append(projectIDs, one.projectIDs...)
	}
	names, err := s.repo.ProjectNames(ctx, projectIDs)
	if err != nil {
		return fmt.Errorf("name the projects of the sessions: %w", err)
	}
	for i := range sessions {
		for _, id := range sessions[i].projectIDs {
			sessions[i].Projects = append(sessions[i].Projects, names[id])
		}
	}
	return nil
}

// announceShown tells the teammates who could read a session on computerID that it began, ended or changed as they read
// it; a session nobody else reads is never announced. Whatever may change what is on show there calls it after the change.
func (s *Service) announceShown(ctx context.Context, computerID string) {
	for _, e := range s.shownChanges(ctx, computerID) {
		if err := s.bus.Publish(ctx, TopicTeamSessionsChanged, e); err != nil {
			logging.FromCtx(ctx).Warn("publish team sessions change", "computer_id", computerID, "error", err)
		}
	}
}

// announceShownBy is announceShown on each of userID's computers, after a change that may touch any of them.
func (s *Service) announceShownBy(ctx context.Context, userID string) {
	computers, err := s.repo.ListComputers(ctx, userID)
	if err != nil {
		logging.FromCtx(ctx).Warn("list computers to announce their sessions", "user_id", userID, "error", err)
	}
	for _, c := range computers {
		if c.ShowSessions {
			s.announceShown(ctx, c.ID)
		}
	}
}

// shownChanges replaces what was last on show on computerID with what is now, and returns one event per set of readers who
// saw or see a difference. A read that fails takes everything off, so its readers ask again.
func (s *Service) shownChanges(ctx context.Context, computerID string) []TeamSessionsChangedEvent {
	if s.bus == nil {
		return nil
	}
	// ponytail: one lock for every computer, held over a few reads; one per computer if switching on becomes common.
	s.shownMu.Lock()
	defer s.shownMu.Unlock()
	var now []shownSession
	computers, err := s.shownOn(ctx, computerID)
	if err != nil {
		logging.FromCtx(ctx).Warn("read the sessions on show", "computer_id", computerID, "error", err)
	}
	for _, c := range computers {
		now = append(now, c.sessions...)
	}
	was := s.shown[computerID]
	s.shown[computerID] = now
	if len(now) == 0 {
		delete(s.shown, computerID)
	}
	var out []TeamSessionsChangedEvent
	note := func(from, in []shownSession) {
		for _, one := range from {
			if slices.ContainsFunc(in, func(o shownSession) bool { return reflect.DeepEqual(o, one) }) {
				continue
			}
			e := TeamSessionsChangedEvent{ProjectIDs: one.projectIDs, TicketProjectID: one.ticketProjectID, MembersOnly: true}
			if !slices.ContainsFunc(out, func(o TeamSessionsChangedEvent) bool { return reflect.DeepEqual(o, e) }) {
				out = append(out, e)
			}
		}
	}
	note(was, now)
	note(now, was)
	return out
}
