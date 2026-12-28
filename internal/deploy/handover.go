package deploy

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// minWeeksShown is how many weeks a rotation's readers see, or more until everyone on it has had a turn, up to
	// maxWeeksShown, which is also how far ahead a week can be handed over.
	minWeeksShown = 8
	maxWeeksShown = 52
)

// What a handover event says happened to the week.
const (
	HandoverAsked      = "asked"
	HandoverAccepted   = "accepted"
	HandoverRefused    = "refused"
	HandoverWithdrawn  = "withdrawn"
	HandoverUnanswered = "unanswered"
	HandoverVoid       = "void"
	HandoverReturned   = "returned"
)

// Handover is what one week of a project's rotation has of its own, besides the usual turn (ADR 0579): who took it, and
// who is being asked to. People are kept by id; the logins are read with it, empty for an account that is closed.
type Handover struct {
	ProjectID string
	Week      time.Time
	// HolderID has the week since they accepted, ForID gave it away; both empty while the usual turn holds.
	HolderID, Holder string
	ForID, For       string
	// FromID asked ToID to take the week and waits for an answer until OfferEnds; all empty while nobody is asked.
	FromID, From string
	ToID, To     string
	OfferEnds    time.Time
}

// OnCallWeek is one week of a rotation as its readers see it.
type OnCallWeek struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	// Login has the week. For is who handed it to them, empty for a usual turn.
	Login string `json:"login"`
	For   string `json:"for,omitempty"`
	// Asked is who Login has asked to take it and who has not answered; the request ends at AskedUntil.
	Asked      string    `json:"asked,omitempty"`
	AskedUntil time.Time `json:"asked_until,omitzero"`
}

// HandoverRepo stores the weeks people hand to each other. A write that finds its offer changed since says so with false.
type HandoverRepo interface {
	// Handovers lists the projects' weeks from the one starting at from on.
	Handovers(ctx context.Context, projectIDs []string, from time.Time) ([]Handover, error)
	// Offer records that h.FromID asks h.ToID for a week h.HolderID still has, on a rotation that is still r.
	Offer(ctx context.Context, r Rotation, h Handover, evt eventbus.OutboxEvent) (bool, error)
	// Take gives h's week to h.ToID while the offer still runs at at.
	Take(ctx context.Context, h Handover, at time.Time, evt eventbus.OutboxEvent) (bool, error)
	// EndOffer drops h's offer, and Return gives the week h.HolderID took back to the usual turn.
	EndOffer(ctx context.Context, h Handover, evts ...eventbus.OutboxEvent) (bool, error)
	Return(ctx context.Context, h Handover, evts ...eventbus.OutboxEvent) (bool, error)
	// EndedOffers lists the offers nobody answered in time, and NextOfferEnd is when the next one ends, false for none.
	EndedOffers(ctx context.Context, at time.Time) ([]Handover, error)
	NextOfferEnd(ctx context.Context) (time.Time, bool, error)
	// DropSpent deletes the weeks before thisWeek and those nothing is left to say about.
	DropSpent(ctx context.Context, thisWeek time.Time) error
}

func onRotation(people []RotaPerson, login string) bool {
	return login != "" && slices.ContainsFunc(people, func(p RotaPerson) bool { return p.Login == login && p.Reads })
}

// weekOf is who has h's week and who gave it to them: whoever took it while they are on the rotation, else the usual turn.
func weekOf(people []RotaPerson, h Handover, week time.Time) (login, givenBy string) {
	if onRotation(people, h.Holder) {
		return h.Holder, h.For
	}
	return turnOf(people, week), ""
}

// handover is one week's, zero when it is a usual turn.
func (s *Service) handover(ctx context.Context, projectID string, week time.Time) (Handover, error) {
	all, err := s.onCall.Handovers(ctx, []string{projectID}, week)
	if err != nil || len(all) == 0 || !all[0].Week.Equal(week) {
		return Handover{ProjectID: projectID, Week: week}, err
	}
	return all[0], nil
}

// inOrder is the logins of a rota in the order they are paged in at's week: whoever took the week, then the usual turns.
func inOrder(people []string, h Handover, at time.Time) []string {
	turn := int(at.Sub(firstMonday) / rotaTurn)
	order := make([]string, 0, len(people)+1)
	if h.Holder != "" && slices.Contains(people, h.Holder) {
		order = append(order, h.Holder)
	}
	for i := range people {
		order = append(order, people[(turn+i)%len(people)])
	}
	return order
}

// rotationPeople is who is on a rotation and whether each may open its project's stacks, read in one go.
func (s *Service) rotationPeople(ctx context.Context, r Rotation) (workspaceID string, people []RotaPerson, err error) {
	workspaceID, err = s.projects.WorkspaceOf(ctx, r.ProjectID)
	if err != nil {
		return "", nil, fmt.Errorf("find workspace of project %s: %w", r.ProjectID, err)
	}
	rotas, err := s.people.Rotas(ctx, workspaceID, []Rotation{r})
	if err != nil {
		return "", nil, fmt.Errorf("read who is on the rotation of project %s: %w", r.ProjectID, err)
	}
	return workspaceID, rotas[r.ProjectID], nil
}

// weeks are a rotation's from this one on, enough for everyone on it to see a turn of theirs.
func weeks(people []RotaPerson, handed []Handover, first time.Time) []OnCallWeek {
	shown := min(max(minWeeksShown, len(people)+1), maxWeeksShown)
	out := make([]OnCallWeek, 0, shown)
	for i := range shown {
		week := first.Add(time.Duration(i) * rotaTurn)
		var h Handover
		if n := slices.IndexFunc(handed, func(h Handover) bool { return h.Week.Equal(week) }); n >= 0 {
			h = handed[n]
		}
		login, givenBy := weekOf(people, h, week)
		if login == "" {
			break
		}
		w := OnCallWeek{StartsAt: week, EndsAt: week.Add(rotaTurn), Login: login, For: givenBy}
		if h.To != "" && h.From == login {
			w.Asked, w.AskedUntil = h.To, h.OfferEnds
		}
		out = append(out, w)
	}
	return out
}

// Agents and tokens can't move the duty to answer at night from one person to another.
var errHandoverOnOwnDevice = fmt.Errorf("%w: hand over a week or answer for one in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// handoverAt is a project's rotation and the week starting at week, for a caller who may open the stacks.
type handoverAt struct {
	Handover
	rotation    Rotation
	workspaceID string
	people      []RotaPerson
	// login has the week now; caller is who asks.
	login, caller, callerID string
}

func (s *Service) loadHandover(ctx context.Context, projectID string, week time.Time) (handoverAt, error) {
	projectID = strings.TrimSpace(projectID)
	if err := s.requireIn(ctx, projectID, permissions.StacksRead); err != nil {
		return handoverAt{}, err
	}
	if s.onCall == nil {
		return handoverAt{}, fmt.Errorf("%w: on-call rotations are not available on this server", apperrs.ErrInvalid)
	}
	r, err := s.onCall.Rotation(ctx, projectID)
	if err != nil {
		return handoverAt{}, err
	}
	this := turnStart(s.now().UTC())
	if week = week.UTC(); !week.Equal(turnStart(week)) || week.Before(this) || week.After(this.Add(maxWeeksShown*rotaTurn)) {
		return handoverAt{}, fmt.Errorf("%w: a week starts on a Monday at 00:00 UTC, from this one on and within a year", apperrs.ErrInvalid)
	}
	at := handoverAt{rotation: r, callerID: identity.ActorID(ctx)}
	if at.workspaceID, at.people, err = s.rotationPeople(ctx, r); err != nil {
		return handoverAt{}, err
	}
	if at.Handover, err = s.handover(ctx, projectID, week); err != nil {
		return handoverAt{}, err
	}
	logins, err := s.people.Logins(ctx, []string{at.callerID})
	if err != nil {
		return handoverAt{}, err
	}
	at.caller = logins[at.callerID]
	at.login, _ = weekOf(at.people, at.Handover, week)
	return at, nil
}

func handoverEvent(h Handover, workspaceID, what string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicOnCallHandover, Payload: handoverPayload(h, workspaceID, what)}
}

func handoverPayload(h Handover, workspaceID, what string) OnCallHandoverEvent {
	return OnCallHandoverEvent{WorkspaceID: workspaceID, ProjectID: h.ProjectID, What: what, FromID: h.FromID, ToID: h.ToID, StartsAt: h.Week, EndsAt: h.Week.Add(rotaTurn)}
}

// movedEvent is the event of a week that changed hands, which whoever set the rotation hears too.
func movedEvent(h Handover, workspaceID, what, heldBy, setBy string) eventbus.OutboxEvent {
	p := handoverPayload(h, workspaceID, what)
	p.HeldBy, p.SetBy = heldBy, setBy
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicOnCallHandover, Payload: p}
}

// OfferWeek asks another person on the rotation to take a week the caller has. It stays the caller's until that person
// accepts, and the request ends when the week starts, or when it is over for the week that already runs.
func (s *Service) OfferWeek(own identity.OwnDevice, projectID string, week time.Time, to string) (OnCall, error) {
	ctx := own.Context()
	at, err := s.loadHandover(ctx, projectID, week)
	if err != nil {
		return OnCall{}, err
	}
	if at.caller == "" || at.login != at.caller {
		return OnCall{}, fmt.Errorf("%w: that week isn't yours to hand over", apperrs.ErrForbidden)
	}
	if at.ToID != "" && at.From == at.caller {
		return OnCall{}, fmt.Errorf("%w: you already asked %s to take that week; withdraw that first", apperrs.ErrConflict, at.To)
	}
	to = strings.TrimSpace(to)
	if to == at.caller || !onRotation(at.people, to) {
		return OnCall{}, fmt.Errorf("%w: ask someone else who holds the role on call and can open the project's stacks", apperrs.ErrInvalid)
	}
	toID, _, ok, err := s.people.Member(ctx, at.ProjectID, to)
	if err != nil {
		return OnCall{}, fmt.Errorf("check %s on the rota: %w", to, err)
	}
	if !ok {
		return OnCall{}, fmt.Errorf("%w: %s can't open this project any more", apperrs.ErrInvalid, to)
	}
	h := at.Handover
	if h.ToID != "" {
		// An offer of someone whose week this no longer is.
		if _, err := s.onCall.EndOffer(ctx, h, handoverEvent(h, at.workspaceID, HandoverVoid)); err != nil {
			return OnCall{}, err
		}
	}
	h.FromID, h.ToID, h.OfferEnds = at.callerID, toID, h.Week
	if !h.Week.After(s.now()) {
		h.OfferEnds = h.Week.Add(rotaTurn)
	}
	ok, err = s.onCall.Offer(ctx, at.rotation, h, handoverEvent(h, at.workspaceID, HandoverAsked))
	if err != nil {
		return OnCall{}, fmt.Errorf("offer the week of %s: %w", h.Week.Format(time.DateOnly), err)
	}
	if !ok {
		return OnCall{}, errWeekChanged
	}
	return s.onCallOf(ctx, at.ProjectID)
}

var errWeekChanged = fmt.Errorf("%w: that week has changed since; look at it again", apperrs.ErrConflict)

// WithdrawWeek takes back a request nobody has answered.
func (s *Service) WithdrawWeek(own identity.OwnDevice, projectID string, week time.Time) (OnCall, error) {
	ctx := own.Context()
	at, err := s.loadHandover(ctx, projectID, week)
	if err != nil {
		return OnCall{}, err
	}
	if at.ToID == "" || at.FromID != at.callerID {
		return OnCall{}, fmt.Errorf("%w: you have no open request for that week", apperrs.ErrConflict)
	}
	ended, err := s.onCall.EndOffer(ctx, at.Handover, handoverEvent(at.Handover, at.workspaceID, HandoverWithdrawn))
	if err != nil {
		return OnCall{}, err
	}
	if !ended {
		return OnCall{}, errWeekChanged
	}
	return s.onCallOf(ctx, at.ProjectID)
}

// AnswerWeek takes the week the caller was asked to, or says no, which leaves it with whoever asked.
func (s *Service) AnswerWeek(own identity.OwnDevice, projectID string, week time.Time, accept bool) (OnCall, error) {
	ctx := own.Context()
	at, err := s.loadHandover(ctx, projectID, week)
	if err != nil {
		return OnCall{}, err
	}
	h, now := at.Handover, s.now().UTC()
	if h.ToID == "" || h.ToID != at.callerID || !now.Before(h.OfferEnds) {
		return OnCall{}, fmt.Errorf("%w: nobody is asking you to take that week any more", apperrs.ErrConflict)
	}
	if !accept {
		ended, err := s.onCall.EndOffer(ctx, h, handoverEvent(h, at.workspaceID, HandoverRefused))
		if err != nil {
			return OnCall{}, err
		}
		if !ended {
			return OnCall{}, errWeekChanged
		}
		return s.onCallOf(ctx, at.ProjectID)
	}
	if !onRotation(at.people, at.caller) {
		return OnCall{}, fmt.Errorf("%w: you don't hold the role on call any more, or can't open the project's stacks", apperrs.ErrForbidden)
	}
	if at.login != h.From {
		return OnCall{}, fmt.Errorf("%w: who is in the role changed, and that week isn't %s's to give any more", apperrs.ErrConflict, h.From)
	}
	taken, err := s.onCall.Take(ctx, h, now, movedEvent(h, at.workspaceID, HandoverAccepted, h.ToID, at.rotation.SetBy))
	if err != nil {
		return OnCall{}, fmt.Errorf("take the week of %s: %w", h.Week.Format(time.DateOnly), err)
	}
	if !taken {
		return OnCall{}, errWeekChanged
	}
	return s.onCallOf(ctx, at.ProjectID)
}

// endOffers ends each request nobody answered in time, telling whoever asked that the week is still theirs, and returns
// how long until the next one ends.
func (s *Service) endOffers(ctx context.Context, now time.Time) (time.Duration, error) {
	ended, err := s.onCall.EndedOffers(ctx, now)
	if err != nil {
		return 0, err
	}
	for _, h := range ended {
		workspaceID, err := s.projects.WorkspaceOf(ctx, h.ProjectID)
		if err != nil {
			return 0, fmt.Errorf("find workspace of project %s: %w", h.ProjectID, err)
		}
		if _, err := s.onCall.EndOffer(ctx, h, handoverEvent(h, workspaceID, HandoverUnanswered)); err != nil {
			return 0, err
		}
	}
	if err := s.onCall.DropSpent(ctx, turnStart(now)); err != nil {
		return 0, err
	}
	next, ok, err := s.onCall.NextOfferEnd(ctx)
	if err != nil || !ok {
		return pageIdle, err
	}
	return min(max(next.Sub(now), 0), pageIdle), nil
}

// settleHandovers follows a change in who is on a workspace's rotations: a week goes back to the usual turn when whoever
// took it is off the rotation, and a request ends when either side is, or when the week isn't the asker's any more.
func (s *Service) settleHandovers(ctx context.Context, workspaceID string, rotations []Rotation, rotas map[string][]RotaPerson) error {
	setBy := make(map[string]string, len(rotations))
	for _, r := range rotations {
		setBy[r.ProjectID] = r.SetBy
	}
	handed, err := s.onCall.Handovers(ctx, projectsOf(rotations), turnStart(s.now().UTC()))
	if err != nil {
		return err
	}
	for _, h := range handed {
		people := rotas[h.ProjectID]
		login, _ := weekOf(people, h, h.Week)
		if h.ToID != "" && (h.From != login || !onRotation(people, h.To)) {
			if _, err := s.onCall.EndOffer(ctx, h, handoverEvent(h, workspaceID, HandoverVoid)); err != nil {
				return err
			}
		}
		if h.HolderID == "" || onRotation(people, h.Holder) {
			continue
		}
		heldBy := ""
		if login != "" {
			if heldBy, _, _, err = s.people.Member(ctx, h.ProjectID, login); err != nil {
				return fmt.Errorf("check %s on the rota: %w", login, err)
			}
		}
		h.FromID, h.ToID = h.HolderID, h.ForID
		if _, err := s.onCall.Return(ctx, h, movedEvent(h, workspaceID, HandoverReturned, heldBy, setBy[h.ProjectID])); err != nil {
			return err
		}
	}
	return nil
}
