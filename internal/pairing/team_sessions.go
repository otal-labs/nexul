package pairing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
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

// SessionTarget is what a run or a conversation on a session works on: a ticket's project, "" for anything else.
type SessionTarget struct {
	SessionID string
	// StarterID and ComputerID are a run's, empty for a conversation's.
	StarterID       string
	ComputerID      string
	TicketProjectID string
}

// PickedFolder is a T3 project on a computer its owner picked for one of their projects.
type PickedFolder struct {
	ComputerID string
	FolderID   string
	ProjectID  string
}

// shownSession is a session on show, with what a reader must open to be told of it.
type shownSession struct {
	id      string
	ownerID string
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
	var read []shownSession
	opens := s.askedOnce(ctx)
	for _, one := range shown {
		if one.ownerID == reader.ID {
			continue
		}
		reads, err := readsSession(opens, one)
		if err != nil {
			return nil, err
		}
		if reads {
			read = append(read, one)
		}
	}
	if err := s.nameProjects(ctx, read); err != nil {
		return nil, err
	}
	for _, one := range read {
		out = append(out, one.TeamSession)
	}
	slices.SortFunc(out, func(a, b TeamSession) int {
		return cmp.Or(cmp.Compare(a.Person, b.Person), cmp.Compare(a.Computer, b.Computer), cmp.Compare(a.Title, b.Title))
	})
	return out, nil
}

// readsSession is whether the person opens answers for may read session; teamSessionsFrame in server/cmd holds its frame to
// the same.
func readsSession(opens func(string, permissions.Action) (bool, error), session shownSession) (bool, error) {
	for _, projectID := range session.projectIDs {
		if open, err := opens(projectID, permissions.Member); err != nil || !open {
			return false, err
		}
	}
	if session.ticketProjectID == "" {
		return true, nil
	}
	return opens(session.ticketProjectID, permissions.TicketsRead)
}

// askedOnce answers whether the person on ctx may act in a project, asking once per project and action.
func (s *Service) askedOnce(ctx context.Context) func(projectID string, action permissions.Action) (bool, error) {
	type question struct {
		projectID string
		action    permissions.Action
	}
	answers := map[question]bool{}
	return func(projectID string, action permissions.Action) (bool, error) {
		q := question{projectID, action}
		if open, known := answers[q]; known {
			return open, nil
		}
		err := s.projects.RequireProject(ctx, projectID, action)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) && !errors.Is(err, apperrs.ErrForbidden) {
			return false, err
		}
		answers[q] = err == nil
		return err == nil, nil
	}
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

// shownOn is what is on show on the computers among computerIDs whose owner switched it on, in as many reads for many
// computers as for one but for what their owners may open.
func (s *Service) shownOn(ctx context.Context, computerIDs ...string) ([]shownSession, error) {
	if len(computerIDs) == 0 || s.projects == nil {
		return nil, nil
	}
	computers, err := s.repo.ListShowingComputers(ctx, computerIDs)
	if err != nil {
		return nil, fmt.Errorf("list the computers showing their sessions: %w", err)
	}
	held := map[string][]harness.SessionUpdate{}
	var sessionIDs []string
	for _, c := range computers {
		rows, _ := s.heldRows(c.ID)
		// What an agent opened by itself may be titled after anything that agent read, and nothing says whose agent it was.
		rows = slices.DeleteFunc(rows, func(u harness.SessionUpdate) bool { return !u.Row.ByPerson })
		held[c.ID] = rows
		for _, u := range rows {
			sessionIDs = append(sessionIDs, u.SessionID, u.Row.RootID)
		}
	}
	if len(sessionIDs) == 0 {
		return nil, nil
	}
	slices.Sort(sessionIDs)
	targets, err := s.repo.SessionTargets(ctx, slices.Compact(sessionIDs))
	if err != nil {
		return nil, fmt.Errorf("read what the sessions work on: %w", err)
	}
	folders, err := s.folderProjects(ctx, computers)
	if err != nil {
		return nil, err
	}
	var out []shownSession
	for _, c := range computers {
		for _, u := range held[c.ID] {
			if one, ok := shownSessionOf(c, u, folders[folderOn{c.ID, u.Row.ProjectID}], targets); ok {
				out = append(out, one)
			}
		}
	}
	return out, nil
}

// shownSessionOf is u as c's owner shows it; ok is false for one in a folder of no project, or one not to be shown.
func shownSessionOf(c Computer, u harness.SessionUpdate, projectIDs []string, targets []SessionTarget) (one shownSession, ok bool) {
	ticketProjectID, private := ticketOf(c, u, targets)
	if private || len(projectIDs) == 0 {
		return shownSession{}, false
	}
	projectIDs = slices.Clone(projectIDs)
	if ticketProjectID != "" && !slices.Contains(projectIDs, ticketProjectID) {
		projectIDs = append(projectIDs, ticketProjectID)
	}
	slices.Sort(projectIDs)
	return shownSession{
		id: u.SessionID, ownerID: c.UserID, projectIDs: projectIDs, ticketProjectID: ticketProjectID,
		TeamSession: TeamSession{Person: c.Shared.OwnerName, Computer: c.Name, Title: harness.Preview(redact.CutTokens(u.Row.Title), teamTitleRunes), State: stateOf(u)},
	}, true
}

// ticketOf is the project whose ticket u is about, "" for a session its owner opened in T3 Code. private is one to leave
// out: Nexul opened it and no ticket is on record for it, whatever record it lacks, or its run is somebody else's.
func ticketOf(c Computer, u harness.SessionUpdate, targets []SessionTarget) (projectID string, private bool) {
	ownRun := false
	for _, t := range targets {
		if t.SessionID != u.SessionID && t.SessionID != u.Row.RootID {
			continue
		}
		if t.TicketProjectID == "" || projectID != "" && projectID != t.TicketProjectID {
			return "", true
		}
		if t.StarterID != "" && (t.StarterID != c.UserID || t.ComputerID != c.ID) {
			return "", true
		}
		projectID, ownRun = t.TicketProjectID, ownRun || t.StarterID != ""
	}
	// Nexul names every thread it opens itself, so the id says so for good, with no record to lose; T3 Code never mints such one.
	byNexul := ids.Minted(u.SessionID) || ids.Minted(u.Row.RootID)
	return projectID, u.Row.OwnToken && !ownRun || byNexul && projectID == ""
}

// folderOn is a T3 project on a computer.
type folderOn struct{ computerID, folderID string }

// folderProjects are, per T3 project on computers, the Nexul projects its folder belongs to: each its owner picked it for,
// and the one whose repository it is a clone of. One picked for a project its owner can no longer open belongs to none.
func (s *Service) folderProjects(ctx context.Context, computers []Computer) (map[folderOn][]string, error) {
	owners, computerIDs := map[string]string{}, make([]string, 0, len(computers))
	opens := map[string]func(string, permissions.Action) (bool, error){}
	var ownerIDs []string
	for _, c := range computers {
		owners[c.ID] = c.UserID
		computerIDs, ownerIDs = append(computerIDs, c.ID), append(ownerIDs, c.UserID)
		if opens[c.UserID] == nil {
			opens[c.UserID] = s.askedOnce(identity.WithActor(ctx, identity.Actor{ID: c.UserID}))
		}
	}
	picks, err := s.repo.ComputerCheckouts(ctx, ownerIDs, computerIDs)
	if err != nil {
		return nil, fmt.Errorf("list the checkouts: %w", err)
	}
	clones, err := s.clones(ctx, computers)
	if err != nil {
		return nil, err
	}
	out, closed := map[folderOn][]string{}, []folderOn{}
	for i, f := range slices.Concat(picks, clones) {
		on := folderOn{f.ComputerID, f.FolderID}
		open, err := opens[owners[f.ComputerID]](f.ProjectID, permissions.Member)
		if err != nil {
			return nil, err
		}
		if !open && i < len(picks) {
			closed = append(closed, on)
		}
		if open && !slices.Contains(out[on], f.ProjectID) {
			out[on] = append(out[on], f.ProjectID)
		}
	}
	for _, on := range closed {
		delete(out, on)
	}
	return out, nil
}

// clones are the T3 projects on computers that are a clone of a project's repository, each with that project.
func (s *Service) clones(ctx context.Context, computers []Computer) ([]PickedFolder, error) {
	of := map[string][]PickedFolder{}
	for _, c := range computers {
		if c.Facts == nil {
			continue
		}
		for _, p := range c.Facts.Projects {
			if repository, ok := strings.CutPrefix(strings.ToLower(p.Repository), "github.com/"); ok {
				of[repository] = append(of[repository], PickedFolder{ComputerID: c.ID, FolderID: p.ID})
			}
		}
	}
	projects, err := s.repo.ProjectsOfRepositories(ctx, slices.Sorted(maps.Keys(of)))
	if err != nil {
		return nil, fmt.Errorf("read whose repositories are on the computers: %w", err)
	}
	var out []PickedFolder
	for repository, projectID := range projects {
		for _, f := range of[repository] {
			f.ProjectID = projectID
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *Service) nameProjects(ctx context.Context, sessions []shownSession) error {
	if len(sessions) == 0 {
		return nil
	}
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
	now, err := s.shownOn(ctx, computerID)
	if err != nil {
		logging.FromCtx(ctx).Warn("read the sessions on show", "computer_id", computerID, "error", err)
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
