package calendar

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// Gate is the workspace permission check; the empty action asks only for membership.
type Gate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
}

// Channel is a conversation a meeting may take place in, as chat lets the caller read it.
type Channel struct {
	ID          string
	WorkspaceID string
	Name        string
	Voice       bool
	Private     bool
	MemberIDs   []string
}

// Channels reads a conversation as the caller, so a meeting never names a channel its organiser can't see.
type Channels interface {
	Channel(ctx context.Context, id string) (*Channel, error)
}

// Members lists who belongs to a workspace, the people a meeting may invite.
type Members interface {
	ListMemberUserIDs(ctx context.Context, workspaceID string) ([]string, error)
}

// Config wires the Service's seams; the adapters live in the composition root.
type Config struct {
	Repo     Repo
	Gate     Gate
	Channels Channels
	Members  Members
	People   People
	Mailer   Mailer
	BotCheck BotCheck
	// InstanceURL is the instance's public address, which booking links and invites name.
	InstanceURL func(ctx context.Context) (string, error)
	// BookingKey signs booking challenges and the cancel and reschedule links.
	BookingKey []byte
	// Feeds and Reach serve each person's calendar feed (ADR 0264).
	Feeds FeedRepo
	Reach Reach
}

// Service is the calendar use-case layer; every change goes out through the outbox.
type Service struct {
	repo Repo
	// changingPages has a person's booking page changed, and booked, one after the other.
	changingPages turns.Turns
	gate          Gate
	channels      Channels
	members       Members
	people        People
	mailer        Mailer
	bots          BotCheck
	guard         *guard
	feeds         FeedRepo
	reach         Reach
	now           func() time.Time

	instanceURL func(ctx context.Context) (string, error)
}

// NewService wires the calendar use-cases.
func NewService(cfg Config) *Service {
	return &Service{
		repo: cfg.Repo, gate: cfg.Gate, channels: cfg.Channels, members: cfg.Members, people: cfg.People, mailer: cfg.Mailer,
		bots: cfg.BotCheck, guard: newGuard(cfg.BookingKey), feeds: cfg.Feeds, reach: cfg.Reach, now: time.Now, instanceURL: cfg.InstanceURL,
	}
}

// Create adds a meeting the caller organises; it takes calendar:write in the workspace.
func (s *Service) Create(ctx context.Context, workspaceID string, d Details) (*Meeting, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if err := s.gate.Require(ctx, workspaceID, permissions.CalendarWrite); err != nil {
		return nil, err
	}
	actor := identity.ActorID(ctx)
	if actor == "" {
		return nil, fmt.Errorf("%w: a meeting needs a person to organise it", apperrs.ErrUnauthorized)
	}
	now := s.now().UTC()
	m := &Meeting{
		ID: ids.New(), WorkspaceID: workspaceID, OrganiserID: actor, Repeats: RepeatNone, RemindMinutes: DefaultRemind,
		CreatedAt: now, UpdatedAt: now,
	}
	d.apply(m)
	if err := s.check(ctx, &Meeting{}, m); err != nil {
		return nil, err
	}
	m.planReminder(now, nil)
	ev := MeetingEvent{Meeting: refOf(m), ActorID: actor, UserIDs: m.Audience(), InvitedIDs: m.InviteeIDs()}
	if err := s.repo.Save(ctx, []*Meeting{m}, outboxEvent(TopicMeetingCreated, ev)); err != nil {
		return nil, fmt.Errorf("create meeting: %w", err)
	}
	return m, nil
}

// Get returns one meeting the caller organises or is invited to; to anyone else it does not exist.
func (s *Service) Get(ctx context.Context, id string) (*Meeting, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: meeting id is required", apperrs.ErrInvalid)
	}
	m, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get meeting %s: %w", id, err)
	}
	if err := s.gate.Require(ctx, m.WorkspaceID, permissions.Member); err != nil {
		return nil, err
	}
	if !m.Sees(identity.ActorID(ctx)) || identity.InView(ctx) {
		return nil, fmt.Errorf("get meeting %s: %w", id, apperrs.ErrNotFound)
	}
	return m, nil
}

// Calendar returns the caller's meetings that take place between from and to, and each time they do, in order.
func (s *Service) Calendar(ctx context.Context, workspaceID string, from, to time.Time) ([]*Meeting, []Occurrence, error) {
	if err := ValidRange(from, to); err != nil {
		return nil, nil, err
	}
	if err := s.gate.Require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, nil, err
	}
	if identity.InView(ctx) {
		return nil, nil, nil
	}
	ms, err := s.repo.ListVisible(ctx, workspaceID, identity.ActorID(ctx), RangeFilter{From: from, To: to})
	if err != nil {
		return nil, nil, fmt.Errorf("list meetings of workspace %s: %w", workspaceID, err)
	}
	byMeeting, err := s.Expand(ctx, ms, from, to)
	if err != nil {
		return nil, nil, err
	}
	var occurrences []Occurrence
	var shown []*Meeting
	for _, m := range ms {
		if len(byMeeting[m.ID]) == 0 {
			continue
		}
		shown = append(shown, m)
		occurrences = append(occurrences, byMeeting[m.ID]...)
	}
	slices.SortStableFunc(occurrences, func(a, b Occurrence) int { return a.StartsAt.Compare(b.StartsAt) })
	return shown, occurrences, nil
}

// Page returns one window of the caller's meetings in a workspace, by start, and how many there are.
func (s *Service) Page(ctx context.Context, workspaceID string, f RangeFilter, w paging.Window) ([]*Meeting, int, error) {
	if !f.From.IsZero() && !f.To.IsZero() && !f.To.After(f.From) {
		return nil, 0, fmt.Errorf("%w: from comes before to", apperrs.ErrInvalid)
	}
	if err := s.gate.Require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, 0, err
	}
	if identity.InView(ctx) {
		return []*Meeting{}, 0, nil
	}
	ms, total, err := s.repo.PageVisible(ctx, workspaceID, identity.ActorID(ctx), f, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list meetings of workspace %s: %w", workspaceID, err)
	}
	return ms, total, nil
}

// Expand returns each meeting's occurrences overlapping [from, to); a zero to gives each its next one only.
func (s *Service) Expand(ctx context.Context, ms []*Meeting, from, to time.Time) (map[string][]Occurrence, error) {
	replaced, err := s.replaced(ctx, ms)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]Occurrence, len(ms))
	for _, m := range ms {
		out[m.ID] = m.Occurrences(from, to, replaced[m.ID])
	}
	return out, nil
}

// replaced maps each repeating meeting to the slots its own changed occurrences stand in for.
func (s *Service) replaced(ctx context.Context, ms []*Meeting) (map[string]map[int64]bool, error) {
	var series []string
	for _, m := range ms {
		if m.Repeating() {
			series = append(series, m.ID)
		}
	}
	out := map[string]map[int64]bool{}
	if len(series) == 0 {
		return out, nil
	}
	rs, err := s.repo.Replacements(ctx, series)
	if err != nil {
		return nil, fmt.Errorf("read changed occurrences: %w", err)
	}
	for _, r := range rs {
		if r.ReplacesAt == nil {
			continue
		}
		if out[r.SeriesID] == nil {
			out[r.SeriesID] = map[int64]bool{}
		}
		out[r.SeriesID][r.ReplacesAt.Unix()] = true
	}
	return out, nil
}

// Update changes a meeting, cancels it or restores it. Its organiser needs calendar:write, anyone else who sees it
// calendar:delete. On a repeating meeting a Slot picks one occurrence and Scope whether the change covers it alone
// or it and every later one. Returns the meeting the change landed on, a new one when it split the series.
func (s *Service) Update(ctx context.Context, id string, c Change) (*Meeting, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireChange(ctx, m); err != nil {
		return nil, err
	}
	if c.Slot == nil || !m.Repeating() {
		return s.changeWhole(ctx, m, c)
	}
	slot := c.Slot.UTC()
	replacements, err := s.repo.Replacements(ctx, []string{m.ID})
	if err != nil {
		return nil, fmt.Errorf("read changed occurrences of meeting %s: %w", m.ID, err)
	}
	if !m.HasSlot(slot, slotSet(replacements)) {
		return nil, errNotItsDate
	}
	switch c.Scope {
	case ScopeThis:
		return s.changeOne(ctx, m, slot, replacements, c)
	case ScopeFollowing:
		if slot.Equal(m.StartsAt) {
			return s.changeWhole(ctx, m, c)
		}
		return s.changeFollowing(ctx, m, slot, replacements, c)
	}
	return nil, fmt.Errorf("%w: a change to one occurrence has scope this or following", apperrs.ErrInvalid)
}

// errNotItsDate refuses a date the meeting does not take place on, or no longer does.
var errNotItsDate = fmt.Errorf("%w: this meeting doesn't take place then; reload it and pick one of its dates", apperrs.ErrInvalid)

// requireChange lets the organiser change their meeting with calendar:write, and anyone holding calendar:delete.
func (s *Service) requireChange(ctx context.Context, m *Meeting) error {
	if m.OrganiserID == identity.ActorID(ctx) {
		err := s.gate.Require(ctx, m.WorkspaceID, permissions.CalendarWrite)
		if err == nil || !permissions.Refused(err) {
			return err
		}
	}
	err := s.gate.Require(ctx, m.WorkspaceID, permissions.CalendarDelete)
	if permissions.Refused(err) {
		return fmt.Errorf("%w: only the organiser or someone holding calendar:delete changes this meeting", apperrs.ErrForbidden)
	}
	return err
}

// changeWhole patches every occurrence of m; a new start moves the occurrences changed on their own along with it.
func (s *Service) changeWhole(ctx context.Context, m *Meeting, c Change) (*Meeting, error) {
	now := s.now().UTC()
	changed, err := s.store(ctx, m, nil, func(m *Meeting, replacements []*Meeting) (*Meeting, Changed, error) {
		before := m.clone()
		if err := c.applyTo(m, now); err != nil {
			return nil, Changed{}, err
		}
		m.UpdatedAt = now
		out := Changed{Meetings: []*Meeting{m}}
		replaced := map[int64]bool{}
		if m.Repeating() {
			for _, r := range replacements {
				if r.ReplacesAt == nil {
					continue
				}
				at := movedSlot(before, m, *r.ReplacesAt)
				moved := !at.Equal(*r.ReplacesAt)
				events := cancelAlong(ctx, before, m, r, now)
				if moved || events != nil {
					r.ReplacesAt, r.UpdatedAt = &at, now
					out.Meetings, out.Events = append(out.Meetings, r), append(out.Events, events...)
				}
			}
			replaced = slotSet(replacements)
		}
		if first := moveNotesOffSeries(before, m, now); first != nil {
			out.Meetings, replaced[first.ReplacesAt.Unix()] = append(out.Meetings, first), true
			out.Notes = []NotesWrite{{Meeting: first}, {Meeting: m}}
		}
		out.Events = append([]eventbus.OutboxEvent{changeEvent(ctx, before, m, now, replaced)}, out.Events...)
		m.replanReminder(before, now, replaced)
		return m, out, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update meeting %s: %w", m.ID, err)
	}
	return changed, nil
}

// store saves what build makes of m and the meetings standing in for its occurrences. It runs build on the copies the caller
// read, to refuse what the workspace doesn't allow, and again inside the write on what is stored by then.
func (s *Service) store(ctx context.Context, m *Meeting, replacements []*Meeting, build func(m *Meeting, replacements []*Meeting) (*Meeting, Changed, error)) (*Meeting, error) {
	changed, _, err := build(m.clone(), replacements)
	if err != nil {
		return nil, err
	}
	if err := s.check(ctx, m, changed); err != nil {
		return nil, err
	}
	err = s.changeSeen(ctx, m.ID, func(m *Meeting, replacements []*Meeting) (out Changed, err error) {
		changed, out, err = build(m, replacements)
		return out, err
	})
	if err != nil {
		return nil, err
	}
	return changed, nil
}

// changeSeen is repo.Change for a person, who may have been taken off the meeting since they read it.
func (s *Service) changeSeen(ctx context.Context, id string, change MeetingChange) error {
	return s.repo.Change(ctx, id, func(m *Meeting, replacements []*Meeting) (Changed, error) {
		if !m.Sees(identity.ActorID(ctx)) {
			return Changed{}, fmt.Errorf("change meeting %s: %w", id, apperrs.ErrNotFound)
		}
		return change(m, replacements)
	})
}

// applyTo makes the change to m and refuses a meeting it leaves invalid.
func (c Change) applyTo(m *Meeting, now time.Time) error {
	before := m.clone()
	c.apply(m)
	applyCancel(m, c.Cancelled, now)
	m.normalize()
	if c.RepeatUntil == nil {
		m.RepeatUntil = movedEnd(before, m)
	}
	return m.validate()
}

// moveNotesOffSeries is, when a meeting holding call notes starts repeating, its first occurrence as a meeting of its
// own holding them, since a series holds none; m's are cleared. nil when nothing moves.
func moveNotesOffSeries(before, m *Meeting, now time.Time) *Meeting {
	if before.Repeating() || !m.Repeating() || (before.CallNotes == "" && len(before.CallNoteLinks) == 0) {
		return nil
	}
	first := m.occurrenceCopy(m.StartsAt, now)
	start := m.StartsAt
	first.SeriesID, first.ReplacesAt = m.ID, &start
	first.CallNotes, first.CallNoteLinks, first.CallNotesBy, first.CallNotesAt = before.CallNotes, before.CallNoteLinks, before.CallNotesBy, before.CallNotesAt
	first.replanReminder(before, now, nil)
	m.CallNotes, m.CallNoteLinks, m.CallNotesBy, m.CallNotesAt = "", []NoteLink{}, "", nil
	return first
}

// changeOne changes one occurrence of the series m alone, as a meeting of its own standing in for slot.
func (s *Service) changeOne(ctx context.Context, m *Meeting, slot time.Time, replacements []*Meeting, c Change) (*Meeting, error) {
	if c.Repeats != nil && *c.Repeats != RepeatNone {
		return nil, fmt.Errorf("%w: one occurrence can't repeat; change this and the following ones instead", apperrs.ErrInvalid)
	}
	if c.RepeatUntil != nil {
		return nil, fmt.Errorf("%w: one occurrence has no repeat end; change this and the following ones instead", apperrs.ErrInvalid)
	}
	now := s.now().UTC()
	one, err := s.store(ctx, m, replacements, func(m *Meeting, replacements []*Meeting) (*Meeting, Changed, error) {
		if !m.Repeating() || !m.HasSlot(slot, nil) {
			return nil, Changed{}, errNotItsDate
		}
		one := m.occurrenceCopy(slot, now)
		one.SeriesID, one.ReplacesAt = m.ID, &slot
		before := one.clone()
		if err := c.applyTo(one, now); err != nil {
			return nil, Changed{}, err
		}
		one.replanReminder(before, now, nil)
		m.replanReminder(m.clone(), now, slotSet(append(replacements, one)))
		topic := TopicMeetingUpdated
		if one.Cancelled() {
			topic = TopicMeetingCancelled
		}
		return one, Changed{Meetings: []*Meeting{m, one}, Events: []eventbus.OutboxEvent{outboxEvent(topic, MeetingEvent{
			Meeting: refOf(one), ActorID: identity.ActorID(ctx), UserIDs: union(m.Audience(), one.Audience()),
			InvitedIDs: newlyInvited(before, one), UninvitedIDs: newlyInvited(one, before), Moved: moveOf(before, one, now, nil),
		})}}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("change one occurrence of meeting %s: %w", m.ID, err)
	}
	return one, nil
}

// changeFollowing ends the series m before slot and carries on from there as a new series with the change.
func (s *Service) changeFollowing(ctx context.Context, m *Meeting, slot time.Time, replacements []*Meeting, c Change) (*Meeting, error) {
	now := s.now().UTC()
	rest, err := s.store(ctx, m, replacements, func(m *Meeting, replacements []*Meeting) (*Meeting, Changed, error) {
		if !m.Repeating() || !m.HasSlot(slot, slotSet(replacements)) {
			return nil, Changed{}, errNotItsDate
		}
		before := m.clone()
		rest := m.occurrenceCopy(slot, now)
		rest.Repeats, rest.RepeatUntil = m.Repeats, m.RepeatUntil
		restBefore := rest.clone()
		if err := c.applyTo(rest, now); err != nil {
			return nil, Changed{}, err
		}
		until := slot.Add(-time.Second)
		m.RepeatUntil, m.UpdatedAt = &until, now

		out := Changed{Meetings: []*Meeting{m, rest}}
		kept, moved := map[int64]bool{}, map[int64]bool{}
		for _, r := range replacements {
			if r.ReplacesAt == nil {
				continue
			}
			if r.ReplacesAt.Before(slot) {
				kept[r.ReplacesAt.Unix()] = true
				continue
			}
			at := movedSlot(restBefore, rest, *r.ReplacesAt)
			r.SeriesID, r.ReplacesAt, r.UpdatedAt = rest.ID, &at, now
			moved[at.Unix()] = true
			out.Meetings, out.Events = append(out.Meetings, r), append(out.Events, cancelAlong(ctx, restBefore, rest, r, now)...)
		}
		m.replanReminder(before, now, kept)
		rest.replanReminder(restBefore, now, moved)

		topic := TopicMeetingCreated
		if rest.Cancelled() {
			topic = TopicMeetingCancelled
		}
		if restBefore.Cancelled() && !rest.Cancelled() {
			topic = TopicMeetingRestored
		}
		out.Events = append([]eventbus.OutboxEvent{changeEvent(ctx, before, m, now, kept), outboxEvent(topic, MeetingEvent{
			Meeting: refOf(rest), ActorID: identity.ActorID(ctx), UserIDs: union(m.Audience(), rest.Audience()),
			InvitedIDs: newlyInvited(restBefore, rest), UninvitedIDs: newlyInvited(rest, restBefore), Moved: moveOf(restBefore, rest, now, moved),
		})}, out.Events...)
		return rest, out, nil
	})
	if err != nil {
		return nil, fmt.Errorf("change meeting %s from %s on: %w", m.ID, slot.Format(time.RFC3339), err)
	}
	return rest, nil
}

// Reply records the caller's answer to a meeting they are invited to. An answer to a series is also their answer to each date
// of it changed on its own that has not started; one they give such a date later counts for that date.
func (s *Service) Reply(ctx context.Context, id string, reply Reply) (*Meeting, error) {
	if err := ValidReply(reply); err != nil {
		return nil, err
	}
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	actor, now := identity.ActorID(ctx), s.now().UTC()
	err = s.changeSeen(ctx, m.ID, func(stored *Meeting, replacements []*Meeting) (Changed, error) {
		m = stored
		if !m.Invited(actor) {
			return Changed{}, fmt.Errorf("%w: only someone invited to meeting %s replies to it", apperrs.ErrForbidden, m.ID)
		}
		out := Changed{Reply: &ReplyWrite{UserID: actor, Reply: reply, At: now}}
		for _, covered := range append([]*Meeting{m}, replacements...) {
			if covered != m && (!covered.Invited(actor) || !covered.StartsAt.After(now)) {
				continue
			}
			covered.answer(actor, reply, now)
			out.Reply.MeetingIDs = append(out.Reply.MeetingIDs, covered.ID)
			out.Events = append(out.Events, outboxEvent(TopicMeetingReplied, ReplyEvent{
				MeetingID: covered.ID, WorkspaceID: covered.WorkspaceID, ActorID: actor, Reply: string(reply), UserIDs: covered.Audience(),
			}))
		}
		return out, nil
	})
	if err != nil {
		return nil, fmt.Errorf("reply to meeting %s: %w", m.ID, err)
	}
	return m, nil
}

// answer sets userID's reply on m.
func (m *Meeting) answer(userID string, reply Reply, at time.Time) {
	for i := range m.Invitees {
		if m.Invitees[i].UserID == userID {
			m.Invitees[i].Reply, m.Invitees[i].RepliedAt = reply, &at
		}
	}
}

// check normalizes m and validates its fields, that everyone it newly invites belongs to its workspace, and that its voice
// channel is one the caller sees there, holding everyone invited when it is private. What before already named isn't asked
// again: people leave and channels are deleted, and the meeting still has to be moved or called off.
func (s *Service) check(ctx context.Context, before, m *Meeting) error {
	m.normalize()
	if err := m.validate(); err != nil {
		return err
	}
	had := before.InviteeIDs()
	added := slices.DeleteFunc(m.InviteeIDs(), func(id string) bool { return slices.Contains(had, id) })
	if len(added) > 0 {
		members, err := s.members.ListMemberUserIDs(ctx, m.WorkspaceID)
		if err != nil {
			return fmt.Errorf("list members of workspace %s: %w", m.WorkspaceID, err)
		}
		for _, id := range added {
			if !slices.Contains(members, id) {
				return fmt.Errorf("%w: invitee %s is not a member of this workspace; account_list lists members", apperrs.ErrInvalid, id)
			}
		}
	}
	if m.VoiceChannelID == "" || (m.VoiceChannelID == before.VoiceChannelID && len(added) == 0) {
		return nil
	}
	return s.checkChannel(ctx, m)
}

func (s *Service) checkChannel(ctx context.Context, m *Meeting) error {
	ch, err := s.channels.Channel(ctx, m.VoiceChannelID)
	if errors.Is(err, apperrs.ErrNotFound) || permissions.Refused(err) || (err == nil && (!ch.Voice || ch.WorkspaceID != m.WorkspaceID)) {
		return fmt.Errorf("%w: voice_channel_id is not a voice channel you can see in this workspace; conversation_list lists them", apperrs.ErrInvalid)
	}
	if err != nil {
		return fmt.Errorf("read voice channel %s: %w", m.VoiceChannelID, err)
	}
	if !ch.Private {
		return nil
	}
	for _, id := range m.Audience() {
		if !slices.Contains(ch.MemberIDs, id) {
			return fmt.Errorf("%w: #%s is private and not everyone invited is in it; pick another channel or add them to it", apperrs.ErrInvalid, ch.Name)
		}
	}
	return nil
}

// clone copies m deep enough that changing the copy's invitees leaves m's alone.
func (m *Meeting) clone() *Meeting {
	c := *m
	c.Invitees = slices.Clone(m.Invitees)
	return &c
}

// occurrenceCopy is m's occurrence at slot as a meeting of its own, not repeating, with m's invitees and replies.
func (m *Meeting) occurrenceCopy(slot, now time.Time) *Meeting {
	c := m.clone()
	c.ID = ids.New()
	c.StartsAt, c.EndsAt = slot, slot.Add(m.EndsAt.Sub(m.StartsAt))
	// The first occurrence at or after slot that nobody was reminded of yet.
	if m.NextOccurrence != nil && m.NextOccurrence.Before(slot) {
		c.NextOccurrence = &slot
	}
	c.Repeats, c.RepeatUntil, c.SeriesID, c.ReplacesAt = RepeatNone, nil, "", nil
	c.CallNotes, c.CallNoteLinks, c.CallNotesBy, c.CallNotesAt = "", []NoteLink{}, "", nil
	c.CreatedAt, c.UpdatedAt = now, now
	return c
}

// applyCancel cancels or restores m; nil leaves it.
func applyCancel(m *Meeting, cancelled *bool, now time.Time) {
	if cancelled == nil {
		return
	}
	if !*cancelled {
		m.CancelledAt = nil
		return
	}
	if m.CancelledAt == nil {
		m.CancelledAt = &now
	}
}

// cancelAlong cancels r, an occurrence of a series changed on its own that has not started, when the series goes from before
// to a cancelled after, and restores one cancelled so when the series is. Whoever the series invites hears of it from the
// series, so only the people r alone invites are told; the rest get a plain change. No events means r stays as it was.
func cancelAlong(ctx context.Context, before, after, r *Meeting, now time.Time) []eventbus.OutboxEvent {
	was, topic := r.clone(), TopicMeetingCancelled
	switch {
	case !before.Cancelled() && after.Cancelled() && !r.Cancelled() && r.StartsAt.After(now):
		r.CancelledAt = after.CancelledAt
	case before.Cancelled() && !after.Cancelled() && r.Cancelled() && r.CancelledAt.Equal(*before.CancelledAt):
		r.CancelledAt, topic = nil, TopicMeetingRestored
	default:
		return nil
	}
	r.replanReminder(was, now, nil)
	told := union(before.Audience(), after.Audience())
	alone := slices.DeleteFunc(r.Audience(), func(id string) bool { return slices.Contains(told, id) })
	shared := slices.DeleteFunc(r.Audience(), func(id string) bool { return slices.Contains(alone, id) })
	events := []eventbus.OutboxEvent{outboxEvent(TopicMeetingUpdated, MeetingEvent{Meeting: refOf(r), ActorID: identity.ActorID(ctx), UserIDs: shared})}
	if len(alone) > 0 {
		events = append(events, outboxEvent(topic, MeetingEvent{Meeting: refOf(r), ActorID: identity.ActorID(ctx), UserIDs: alone}))
	}
	return events
}

// changeEvent is the event for a meeting going from before to after: cancelled, restored, or changed. replaced holds after's
// slots another meeting stands in for.
func changeEvent(ctx context.Context, before, after *Meeting, now time.Time, replaced map[int64]bool) eventbus.OutboxEvent {
	topic := TopicMeetingUpdated
	if !before.Cancelled() && after.Cancelled() {
		topic = TopicMeetingCancelled
	}
	if before.Cancelled() && !after.Cancelled() {
		topic = TopicMeetingRestored
	}
	return outboxEvent(topic, MeetingEvent{
		Meeting: refOf(after), ActorID: identity.ActorID(ctx), UserIDs: union(before.Audience(), after.Audience()),
		InvitedIDs: newlyInvited(before, after), UninvitedIDs: newlyInvited(after, before), Moved: moveOf(before, after, now, replaced),
		SameCall: topic == TopicMeetingUpdated && before.Repeats == after.Repeats && before.Link == after.Link &&
			before.StartsAt.Equal(after.StartsAt) && before.EndsAt.Equal(after.EndsAt),
	})
}

func newlyInvited(before, after *Meeting) []string {
	var out []string
	for _, id := range after.InviteeIDs() {
		if !before.Invited(id) {
			out = append(out, id)
		}
	}
	return out
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, id := range b {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func slotSet(ms []*Meeting) map[int64]bool {
	out := map[int64]bool{}
	for _, r := range ms {
		if r.ReplacesAt != nil {
			out[r.ReplacesAt.Unix()] = true
		}
	}
	return out
}
