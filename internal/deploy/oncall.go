package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// pageEvery is how long a page waits for someone to acknowledge the outage before it goes again.
	pageEvery = 5 * time.Minute
	// maxPages ends an outage's pages after an hour, so one nobody means to fix doesn't page for good.
	maxPages = 12
	// pageRetry is how soon a failed pass runs again, and pageIdle how long one with nothing due sleeps; a commit wakes both.
	pageRetry = 5 * time.Second
	pageIdle  = 24 * time.Hour
	// maxShiftRange bounds what one read of a calendar works out, as a range of meetings is bounded.
	maxShiftRange = 62 * 24 * time.Hour
	// maxShiftReach is how far from now a calendar may ask, since the weeks are worked out one by one from this one on.
	maxShiftReach = 366 * 24 * time.Hour
)

// Rotation is a project's on-call rotation: the role whose holders take a week each, in ADR 0355's turns.
type Rotation struct {
	ProjectID string
	RoleID    string
	// SetBy is who put the role on call.
	SetBy string
}

// WatchedRotation is a rotation with its workspace, and whether who set it heard that nobody is on it.
type WatchedRotation struct {
	Rotation
	WorkspaceID string
	EmptyTold   bool
}

// OnCall is a project's rotation as its readers see it; RoleID is empty while it has none.
type OnCall struct {
	RoleID string `json:"role_id"`
	// Role is the role's name, empty once it was deleted.
	Role string `json:"role"`
	// OnNow is the login of who has this week, empty when no holder can open the project's stacks.
	OnNow string `json:"on_now"`
	// Until is when the next person's week starts.
	Until time.Time `json:"until,omitzero"`
	// Weeks are who has each week from this one on.
	Weeks []OnCallWeek `json:"weeks,omitempty"`
	// People are the logins on the rotation, whom a week can be handed to.
	People []string `json:"people,omitempty"`
}

// RotaPerson is a holder of a rotation's role who may open its project; Reads is whether they may open its stacks too.
type RotaPerson struct {
	Login string
	Reads bool
}

// OnCallShift is one person's week on a project's rotation, worked out from who holds the role now.
type OnCallShift struct {
	ProjectID string `json:"project_id"`
	Login     string `json:"login"`
	// For is who handed them the week, empty for a usual turn.
	For      string    `json:"for,omitempty"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// PageableOutage is an open outage of a project with a rotation, with where it is and what it has paged so far.
type PageableOutage struct {
	Outage
	StackName   string
	ProjectID   string
	WorkspaceID string
	RoleID      string
	// AckedAt is the service's newest acknowledgement, on this outage or one just before it; zero for none.
	AckedAt time.Time
	// StackPagedAt is the stack's newest page for a service that came back a moment ago and nobody took up; zero for none.
	StackPagedAt time.Time
}

// OnCallRepo stores rotations and the weeks handed over, and marks the outages a page covered.
type OnCallRepo interface {
	HandoverRepo
	// Rotation is projectID's, ErrNotFound when it has none; Rotations are a workspace's.
	Rotation(ctx context.Context, projectID string) (Rotation, error)
	Rotations(ctx context.Context, workspaceID string) ([]Rotation, error)
	// WatchedRotations are a live workspace's, or every live workspace's with an empty workspaceID.
	WatchedRotations(ctx context.Context, workspaceID string) ([]WatchedRotation, error)
	// MarkEmpty notes at that nobody is on r, and with a zero at that somebody is again; it writes evts only when that is news.
	MarkEmpty(ctx context.Context, r Rotation, at time.Time, evts ...eventbus.OutboxEvent) error
	// SetRotation turns a project's rotation on or gives it another role, and off with an empty RoleID; either drops the
	// weeks people handed over.
	SetRotation(ctx context.Context, r Rotation, by string, at time.Time, evt eventbus.OutboxEvent) error
	// Pageable lists the open outages of base stacks on a rotation with fewer than limit pages, by stack. An outage that
	// ended since recent still counts for its service's acknowledgement and its stack's last page.
	Pageable(ctx context.Context, limit int, recent time.Time) ([]PageableOutage, error)
	// MarkPaged counts one more page to userID on each outage still open whose service nobody took up since recent, and
	// writes evt when any was.
	MarkPaged(ctx context.Context, outages []PageableOutage, userID string, at, recent time.Time, evt eventbus.OutboxEvent) error
	// StretchStart is when the time began in which something on the stack that paged was down without a break, up to the
	// outage that started at from.
	StretchStart(ctx context.Context, stackID string, from time.Time) (time.Time, error)
	// Announce writes evt alone.
	Announce(ctx context.Context, evt eventbus.OutboxEvent) error
}

// SetOnCall wires rotations; unset, no project has one and nobody is paged.
func (s *Service) SetOnCall(repo OnCallRepo) { s.onCall = repo }

// OnCall is who is on call for a project, needing stacks:read on it.
func (s *Service) OnCall(ctx context.Context, projectID string) (OnCall, error) {
	if err := s.requireIn(ctx, projectID, permissions.StacksRead); err != nil {
		return OnCall{}, err
	}
	return s.onCallOf(ctx, projectID)
}

func (s *Service) onCallOf(ctx context.Context, projectID string) (OnCall, error) {
	if s.onCall == nil {
		return OnCall{}, nil
	}
	r, err := s.onCall.Rotation(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return OnCall{}, nil
	}
	if err != nil {
		return OnCall{}, err
	}
	name, _, err := s.people.Rota(ctx, projectID, r.RoleID)
	if err != nil {
		return OnCall{}, fmt.Errorf("read the rota of role %s: %w", r.RoleID, err)
	}
	_, people, err := s.rotationPeople(ctx, r)
	if err != nil {
		return OnCall{}, err
	}
	week := turnStart(s.now().UTC())
	handed, err := s.onCall.Handovers(ctx, []string{projectID}, week)
	if err != nil {
		return OnCall{}, err
	}
	out := OnCall{RoleID: r.RoleID, Role: name, Until: week.Add(rotaTurn), Weeks: weeks(people, handed, week)}
	if len(out.Weeks) > 0 {
		out.OnNow = out.Weeks[0].Login
	}
	for _, p := range people {
		if p.Reads {
			out.People = append(out.People, p.Login)
		}
	}
	return out, nil
}

// OnCallShifts is each week between from and to on every rotation of a workspace whose stacks the caller reads. A week
// that is over is left out: who had it isn't kept, and today's holders would name someone else.
func (s *Service) OnCallShifts(ctx context.Context, workspaceID string, from, to time.Time) ([]OnCallShift, error) {
	if !to.After(from) || to.Sub(from) > maxShiftRange {
		return nil, fmt.Errorf("%w: a range runs from an earlier time to a later one, at most 62 days apart", apperrs.ErrInvalid)
	}
	if now := s.now(); from.Before(now.Add(-maxShiftReach)) || from.After(now.Add(maxShiftReach)) {
		return nil, fmt.Errorf("%w: a range starts within a year of today", apperrs.ErrInvalid)
	}
	out := []OnCallShift{}
	if s.onCall == nil {
		return out, nil
	}
	rotations, err := s.onCall.Rotations(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	reads, err := s.listScope(ctx, workspaceID, permissions.StacksRead, false)
	if err != nil {
		return nil, err
	}
	rotations = slices.DeleteFunc(rotations, func(r Rotation) bool { return !reads.All && !slices.Contains(reads.ProjectIDs, r.ProjectID) })
	if len(rotations) == 0 {
		return out, nil
	}
	rotas, err := s.people.Rotas(ctx, workspaceID, rotations)
	if err != nil {
		return nil, fmt.Errorf("read who is on the rotations of workspace %s: %w", workspaceID, err)
	}
	first := turnStart(s.now().UTC())
	if later := turnStart(from.UTC()); later.After(first) {
		first = later
	}
	handed, err := s.onCall.Handovers(ctx, projectsOf(rotations), first)
	if err != nil {
		return nil, err
	}
	for _, r := range rotations {
		out = append(out, shifts(r.ProjectID, rotas[r.ProjectID], handed, first, to)...)
	}
	return out, nil
}

// shifts are the weeks of one rotation from first until to, given the weeks handed over on any.
func shifts(projectID string, people []RotaPerson, handed []Handover, first, to time.Time) []OnCallShift {
	own := map[int64]Handover{}
	for _, h := range handed {
		if h.ProjectID == projectID {
			own[h.Week.Unix()] = h
		}
	}
	var out []OnCallShift
	for week := first; week.Before(to); week = week.Add(rotaTurn) {
		login, givenBy := weekOf(people, own[week.Unix()], week)
		if login == "" {
			break
		}
		out = append(out, OnCallShift{ProjectID: projectID, Login: login, For: givenBy, StartsAt: week, EndsAt: week.Add(rotaTurn)})
	}
	return out
}

func projectsOf(rotations []Rotation) []string {
	out := make([]string, 0, len(rotations))
	for _, r := range rotations {
		out = append(out, r.ProjectID)
	}
	return out
}

// turnOf is the usual turn over people already read: someone who can't open the stacks keeps their place and is passed over.
func turnOf(people []RotaPerson, at time.Time) string {
	turn := int(at.Sub(firstMonday) / rotaTurn)
	for i := range people {
		if p := people[(turn+i)%len(people)]; p.Reads {
			return p.Login
		}
	}
	return ""
}

// turnStart is the start of the turn at falls in.
func turnStart(at time.Time) time.Time {
	return firstMonday.Add(at.Sub(firstMonday) / rotaTurn * rotaTurn)
}

// onCallFor is who is on call at a time among people who can open the stack, or the project's stacks when it is empty:
// whoever took the week, else the turn's own person, else the next on the rota who can, "" when nobody can.
func (s *Service) onCallFor(ctx context.Context, projectID, stackID string, people []string, at time.Time) (userID, login string, err error) {
	h, err := s.handover(ctx, projectID, turnStart(at))
	if err != nil {
		return "", "", err
	}
	for _, login := range inOrder(people, h, at) {
		id, own, ok, err := s.people.Member(ctx, projectID, login)
		if err != nil {
			return "", "", fmt.Errorf("check %s on the rota: %w", login, err)
		}
		if !ok {
			continue
		}
		reads, err := permissions.ToldOf(ctx, func(ctx context.Context) (bool, error) {
			return s.people.ReadsStack(ctx, id, projectID, stackID), nil
		})
		if err != nil {
			return "", "", fmt.Errorf("check %s can open the stack: %w", login, err)
		}
		if reads {
			return id, own, nil
		}
	}
	return "", "", nil
}

// A token or an agent could otherwise have people woken at night whom no person put on call.
var errOnCallOnOwnDevice = fmt.Errorf("%w: set who is on call in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// SetOnCallRole names the role on call for a project, or nobody with an empty one, needing stacks:write on it.
func (s *Service) SetOnCallRole(own identity.OwnDevice, projectID, roleID string) (OnCall, error) {
	ctx := own.Context()
	projectID, roleID = strings.TrimSpace(projectID), strings.TrimSpace(roleID)
	if projectID == "" {
		return OnCall{}, fmt.Errorf("%w: a rotation needs a project", apperrs.ErrInvalid)
	}
	if err := s.requireIn(ctx, projectID, permissions.StacksWrite); err != nil {
		return OnCall{}, err
	}
	if s.onCall == nil {
		return OnCall{}, fmt.Errorf("%w: on-call rotations are not available on this server", apperrs.ErrInvalid)
	}
	if roleID != "" {
		name, _, err := s.people.Rota(ctx, projectID, roleID)
		if err != nil {
			return OnCall{}, fmt.Errorf("check role %s: %w", roleID, err)
		}
		if name == "" {
			return OnCall{}, fmt.Errorf("%w: the project's workspace has no role %s, or it was deleted: pick another", apperrs.ErrInvalid, roleID)
		}
	}
	// Saving the role it already has tells nobody again.
	was, err := s.onCall.Rotation(ctx, projectID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return OnCall{}, err
	}
	if was.RoleID == roleID {
		return s.onCallOf(ctx, projectID)
	}
	by := identity.ActorID(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicOnCallChanged, Payload: OnCallChangedEvent{ProjectID: projectID, RoleID: roleID, ActorID: by}}
	if err := s.onCall.SetRotation(ctx, Rotation{ProjectID: projectID, RoleID: roleID}, by, s.now().UTC(), evt); err != nil {
		return OnCall{}, fmt.Errorf("set the rotation of project %s: %w", projectID, err)
	}
	return s.onCallOf(ctx, projectID)
}

// RunPages sends each page when it falls due, sleeping until the next one or a commit that may start or stop one. It first
// gives the runners runnersBack to say what is up again: a service that came back meanwhile must wake nobody.
func (s *Service) RunPages(ctx context.Context, commits func() <-chan struct{}, logger *slog.Logger) {
	if !wake.Sleep(ctx, runnersBack, nil) {
		return
	}
	for {
		committed := commits()
		wait, err := s.SendPages(ctx)
		if err != nil {
			logger.Error("send on-call pages", "error", err)
			wait = pageRetry
		}
		if !wake.Sleep(ctx, wait, committed) {
			return
		}
	}
}

// SendPages pages whoever is on call for each stack with an outage nobody has acknowledged, once every pageEvery however
// many of its services are down, ends the requests to take a week that nobody answered in time, and returns how long until
// either falls due next.
func (s *Service) SendPages(ctx context.Context) (time.Duration, error) {
	if s.onCall == nil {
		return pageIdle, nil
	}
	now := s.now().UTC()
	// A request that can't be ended must not keep anyone from being paged, so its error waits until the pages are out.
	wait, failed := s.endOffers(ctx, now)
	open, err := s.onCall.Pageable(ctx, maxPages, now.Add(-AckSilence))
	if err != nil {
		return 0, errors.Join(err, failed)
	}
	for len(open) > 0 {
		n := slices.IndexFunc(open, func(o PageableOutage) bool { return o.StackID != open[0].StackID })
		if n < 0 {
			n = len(open)
		}
		next, err := s.pageStack(ctx, open[:n], now)
		// Nor may one stack's error keep the ones after it from being paged for.
		failed = errors.Join(failed, err)
		wait, open = min(wait, next), open[n:]
	}
	return wait, failed
}

// pageStack sends stack's page when it is due and returns how long until its next one.
func (s *Service) pageStack(ctx context.Context, outages []PageableOutage, now time.Time) (time.Duration, error) {
	wait := pageIdle
	var last time.Time
	var loud []PageableOutage
	for _, o := range outages {
		if quiet := o.AckedAt.Add(AckSilence).Sub(now); quiet > 0 {
			wait = min(wait, quiet)
			continue
		}
		loud = append(loud, o)
		for _, at := range []time.Time{o.PagedAt, o.StackPagedAt} {
			if at.After(last) {
				last = at
			}
		}
	}
	if len(loud) == 0 {
		return wait, nil
	}
	if due := last.Add(pageEvery).Sub(now); due > 0 {
		return min(wait, due), nil
	}
	first := loud[0]
	_, people, err := s.people.Rota(ctx, first.ProjectID, first.RoleID)
	if err != nil {
		return 0, fmt.Errorf("read the rota of role %s: %w", first.RoleID, err)
	}
	userID, _, err := s.onCallFor(ctx, first.ProjectID, first.StackID, people, now)
	if err != nil {
		return 0, err
	}
	if userID == "" {
		slog.WarnContext(ctx, "nobody on call can open the stack that is down", "stack_id", first.StackID, "role_id", first.RoleID)
		return min(wait, pageEvery), nil
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicOnCallPaged, Payload: pagedEvent(loud, userID)}
	if err := s.onCall.MarkPaged(ctx, loud, userID, now, now.Add(-AckSilence), evt); err != nil {
		return 0, fmt.Errorf("page for stack %s: %w", first.StackID, err)
	}
	return min(wait, pageEvery), nil
}

func pagedEvent(outages []PageableOutage, userID string) OnCallPagedEvent {
	first := outages[0]
	e := OnCallPagedEvent{WorkspaceID: first.WorkspaceID, ProjectID: first.ProjectID, StackID: first.StackID, StackName: first.StackName, UserID: userID, Last: true}
	for _, o := range outages {
		e.Services = append(e.Services, o.Service)
		e.Page = max(e.Page, o.PageCount+1)
		e.Last = e.Last && o.PageCount+1 >= maxPages
	}
	if len(outages) == 1 {
		e.Reason = crashReason(OutageEvent{ExitCode: first.ExitCode, OOM: first.OOM})
	}
	return e
}

// AcknowledgePage takes up every outage of a stack the caller was paged for, or every one that paged anyone for a caller
// with stacks:write, and returns how many it took up.
func (s *Service) AcknowledgePage(own identity.OwnDevice, stackID string) (int, error) {
	open, err := s.outages.ListOpenByStack(own.Context(), strings.TrimSpace(stackID))
	if err != nil {
		return 0, fmt.Errorf("list open outages of stack %s: %w", stackID, err)
	}
	taken := 0
	for _, o := range open {
		if o.PageCount == 0 {
			continue
		}
		_, err := s.AcknowledgeEpisode(own, stackID, o.ID)
		if errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrConflict) {
			continue
		}
		if err != nil {
			return taken, err
		}
		taken++
	}
	if taken == 0 {
		return 0, fmt.Errorf("%w: nothing on this stack is paging you any more", apperrs.ErrConflict)
	}
	return taken, nil
}

// overEvents tells who was paged that closing o ended it: nothing else on the stack that sent a page is still down.
func (s *Service) overEvents(ctx context.Context, stack *Stack, o *Outage, how outageEnd) ([]eventbus.OutboxEvent, error) {
	if o.PageCount == 0 || o.PagedUserID == "" {
		return nil, nil
	}
	open, err := s.outages.ListOpenByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list open outages of stack %s: %w", stack.ID, err)
	}
	if slices.ContainsFunc(open, func(other *Outage) bool { return other.ID != o.ID && other.PageCount > 0 }) {
		return nil, nil
	}
	workspaceID, err := s.projects.WorkspaceOf(ctx, stack.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("find workspace of project %s: %w", stack.ProjectID, err)
	}
	since := o.StartedAt
	if s.onCall != nil {
		if since, err = s.onCall.StretchStart(ctx, stack.ID, o.StartedAt); err != nil {
			return nil, err
		}
	}
	return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicOnCallOver, Payload: OnCallOverEvent{
		WorkspaceID: workspaceID, ProjectID: stack.ProjectID, StackID: stack.ID, StackName: stack.Name, UserID: o.PagedUserID, Service: o.Service, Removed: how == outageRemoved, Finished: how == outageFinished, Since: since,
	}}}, nil
}

// HandleOnCallChanged consumes stack.on_call_changed: everyone the role puts on call hears of it, with their first week.
func (s *Service) HandleOnCallChanged(ctx context.Context, ev eventbus.Event) error {
	var p OnCallChangedEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if s.onCall == nil || p.RoleID == "" {
		return nil
	}
	r, err := s.onCall.Rotation(ctx, p.ProjectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil || r.RoleID != p.RoleID {
		return err
	}
	return s.tellOnCall(ctx, ev.ID, r, p.ActorID, "")
}

// rolesGiven is the part of a membership event that says who was just given which roles.
type rolesGiven struct {
	UserID       string   `json:"user_id"`
	WorkspaceID  string   `json:"workspace_id"`
	ActorID      string   `json:"actor_id"`
	RoleIDsAdded []string `json:"role_ids_added"`
}

// HandleRolesGiven consumes the membership events: someone given a role that is on call hears that they are now.
func (s *Service) HandleRolesGiven(ctx context.Context, ev eventbus.Event) error {
	var p rolesGiven
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if s.onCall == nil || p.UserID == "" || len(p.RoleIDsAdded) == 0 {
		return nil
	}
	rotations, err := s.onCall.Rotations(ctx, p.WorkspaceID)
	if err != nil {
		return err
	}
	for _, r := range rotations {
		if !slices.Contains(p.RoleIDsAdded, r.RoleID) {
			continue
		}
		if err := s.tellOnCall(ctx, ev.ID, r, p.ActorID, p.UserID); err != nil {
			return err
		}
	}
	return nil
}

// tellOnCall announces who a rotation puts on call and each one's first week, only userID when it is set. Someone who can't
// open the project's stacks has no week, and hears nothing.
func (s *Service) tellOnCall(ctx context.Context, cause string, r Rotation, by, userID string) error {
	name, people, err := s.people.Rota(ctx, r.ProjectID, r.RoleID)
	if err != nil {
		return fmt.Errorf("read the rota of role %s: %w", r.RoleID, err)
	}
	var told []OnCallFirstWeek
	week := turnStart(s.now().UTC())
	for range people {
		id, _, err := s.onCallFor(ctx, r.ProjectID, "", people, week)
		if err != nil {
			return err
		}
		known := slices.ContainsFunc(told, func(p OnCallFirstWeek) bool { return p.UserID == id })
		if id != "" && !known && (userID == "" || id == userID) {
			told = append(told, OnCallFirstWeek{UserID: id, StartsAt: week})
		}
		week = week.Add(rotaTurn)
	}
	if len(told) == 0 {
		return nil
	}
	workspaceID, err := s.projects.WorkspaceOf(ctx, r.ProjectID)
	if err != nil {
		return fmt.Errorf("find workspace of project %s: %w", r.ProjectID, err)
	}
	// The id comes from its cause, so the same change delivered twice is told once.
	err = s.onCall.Announce(ctx, eventbus.OutboxEvent{ID: ids.From("on-call\x00" + cause + "\x00" + r.ProjectID), Topic: TopicOnCallAssigned, Payload: OnCallAssignedEvent{
		WorkspaceID: workspaceID, ProjectID: r.ProjectID, Role: name, ActorID: by, People: told,
	}})
	if errors.Is(err, apperrs.ErrConflict) {
		return nil
	}
	return err
}

// HandleRotaChanged consumes what can take the last person off a rotation or put one back: a role changed or deleted, a
// membership, an account closed or opened, and a rule on who opens a project.
func (s *Service) HandleRotaChanged(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		WorkspaceID  string `json:"workspace_id"`
		ResourceType string `json:"resource_type"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if s.onCall == nil || (p.ResourceType != "" && p.ResourceType != "project" && p.ResourceType != "workspace") {
		return nil
	}
	watched, err := s.onCall.WatchedRotations(ctx, p.WorkspaceID)
	if err != nil {
		return err
	}
	for len(watched) > 0 {
		n := slices.IndexFunc(watched, func(w WatchedRotation) bool { return w.WorkspaceID != watched[0].WorkspaceID })
		if n < 0 {
			n = len(watched)
		}
		if err := s.tellEmptyRotas(ctx, watched[:n]); err != nil {
			return err
		}
		watched = watched[n:]
	}
	return nil
}

// tellEmptyRotas tells whoever set each of a workspace's rotations, once, that nobody is on it any more, after giving back
// the weeks someone off the rotation had taken.
func (s *Service) tellEmptyRotas(ctx context.Context, watched []WatchedRotation) error {
	rotations := make([]Rotation, 0, len(watched))
	for _, w := range watched {
		rotations = append(rotations, w.Rotation)
	}
	rotas, err := s.people.Rotas(ctx, watched[0].WorkspaceID, rotations)
	if err != nil {
		return fmt.Errorf("read who is on the rotations of workspace %s: %w", watched[0].WorkspaceID, err)
	}
	if err := s.settleHandovers(ctx, watched[0].WorkspaceID, rotations, rotas); err != nil {
		return err
	}
	for _, w := range watched {
		empty := !slices.ContainsFunc(rotas[w.ProjectID], func(p RotaPerson) bool { return p.Reads })
		if empty == w.EmptyTold {
			continue
		}
		if !empty {
			if err := s.onCall.MarkEmpty(ctx, w.Rotation, time.Time{}); err != nil {
				return err
			}
			continue
		}
		role, _, err := s.people.Rota(ctx, w.ProjectID, w.RoleID)
		if err != nil {
			return fmt.Errorf("read the rota of role %s: %w", w.RoleID, err)
		}
		evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicOnCallEmpty, Payload: OnCallEmptyEvent{WorkspaceID: w.WorkspaceID, ProjectID: w.ProjectID, Role: role, SetBy: w.SetBy}}
		if err := s.onCall.MarkEmpty(ctx, w.Rotation, s.now().UTC(), evt); err != nil {
			return err
		}
	}
	return nil
}

// wasPaged says whether userID is who ep's last page went to.
func wasPaged(ep *Episode, userID string) bool {
	return ep.Outage != nil && ep.Outage.PageCount > 0 && ep.Outage.PagedUserID == userID && userID != ""
}
