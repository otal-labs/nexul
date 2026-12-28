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
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// maxFound bounds the meetings one search hands back before the search box ranks them.
const maxFound = 200

// CallNotesConflict refuses a save made over call notes someone else saved after the saver read them; Meeting holds
// them as they are now, so the saver can merge their draft into them.
type CallNotesConflict struct {
	Meeting *Meeting
}

func (e *CallNotesConflict) Error() string {
	since := "omit call_notes_at"
	if e.Meeting.CallNotesAt != nil {
		since = "send call_notes_at " + e.Meeting.CallNotesAt.Format(time.RFC3339)
	}
	return fmt.Sprintf("conflict: someone saved this meeting's call notes after you read them; merge yours into theirs and save again (%s). They now read:\n%s",
		since, e.Meeting.CallNotes)
}

// Unwrap makes the refusal a conflict to every adapter.
func (e *CallNotesConflict) Unwrap() error { return apperrs.ErrConflict }

// ErrorDetails gives the HTTP envelope the meeting as it is now, so the browser shows the other person's notes.
func (e *CallNotesConflict) ErrorDetails() any { return e.Meeting }

// SaveCallNotes replaces a meeting's call notes; its organiser and everyone invited write them (ADR 0232). base is
// the call_notes_at of the notes the saver read, nil when there were none: a save over notes saved since is refused
// with a CallNotesConflict, so two people writing at once never lose each other's text. On a repeating meeting slot
// names an occurrence: one already split off takes the notes, else one that has started becomes a meeting of its own
// standing in for it. A nil body or links keeps what is there. Returns the meeting that holds them.
func (s *Service) SaveCallNotes(ctx context.Context, id string, slot, base *time.Time, body *string, links *[]NoteLink) (*Meeting, error) {
	if body == nil && links == nil {
		return nil, fmt.Errorf("%w: call notes need a body, links or both", apperrs.ErrInvalid)
	}
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Second)
	actor := identity.ActorID(ctx)
	var target *Meeting
	err = s.changeSeen(ctx, m.ID, func(m *Meeting, replacements []*Meeting) (out Changed, err error) {
		if target, out.Meetings, err = notesTarget(ctx, m, replacements, slot, now, 0); err != nil {
			return out, err
		}
		setIf(&target.CallNotes, body)
		setIf(&target.CallNoteLinks, links)
		cleaned, cleanLinks, err := cleanCallNotes(target.CallNotes, target.CallNoteLinks)
		if err != nil {
			return out, err
		}
		// Each save is later than the one it replaces, so two saves in one second still tell apart.
		at := now
		if base != nil && !at.After(*base) {
			at = base.UTC().Truncate(time.Second).Add(time.Second)
		}
		target.CallNotes, target.CallNoteLinks, target.CallNotesBy, target.CallNotesAt = cleaned, cleanLinks, actor, &at
		cleared := cleaned == "" && len(cleanLinks) == 0
		if cleared {
			target.CallNotesBy = ""
		}
		out.Notes = []NotesWrite{{Meeting: target, Base: base, Checked: true}}
		out.Events = []eventbus.OutboxEvent{outboxEvent(TopicCallNotesSaved, CallNotesEvent{Meeting: refOf(target), ActorID: actor, UserIDs: target.Audience(), Cleared: cleared})}
		return out, nil
	})
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, s.notesConflict(ctx, id, slot)
	}
	if err != nil {
		return nil, err
	}
	return target, nil
}

// notesTarget is the meeting a save's notes go on: m itself, or on a series the occurrence at slot, which split names
// when it is a new meeting the save must store first, beside its series. An occurrence takes them once it has started, or
// early before that.
func notesTarget(ctx context.Context, m *Meeting, replacements []*Meeting, slot *time.Time, now time.Time, early time.Duration) (target *Meeting, split []*Meeting, err error) {
	if !m.Repeating() {
		return m, nil, nil
	}
	if slot == nil {
		return nil, nil, fmt.Errorf("%w: a repeating meeting's call notes go on one occurrence; pass its slot from meeting_list", apperrs.ErrInvalid)
	}
	at := slot.UTC()
	for _, r := range replacements {
		if r.ReplacesAt == nil || !r.ReplacesAt.Equal(at) {
			continue
		}
		if !r.Sees(identity.ActorID(ctx)) {
			return nil, nil, fmt.Errorf("occurrence %s of meeting %s: %w", at.Format(time.RFC3339), m.ID, apperrs.ErrNotFound)
		}
		return r, nil, nil
	}
	replaced := slotSet(replacements)
	if !m.HasSlot(at, replaced) {
		return nil, nil, errNotItsDate
	}
	if at.After(now.Add(early)) {
		return nil, nil, fmt.Errorf("%w: call notes go on an occurrence once it has started", apperrs.ErrInvalid)
	}
	one := m.occurrenceCopy(at, now)
	one.SeriesID, one.ReplacesAt = m.ID, &at
	one.planReminder(now, nil)
	replaced[at.Unix()] = true
	m.replanReminder(m.clone(), now, replaced)
	return one, []*Meeting{m, one}, nil
}

// How far around a meeting's own time a call in its channel is still the meeting's: people come early and run over.
const (
	callEarly = 15 * time.Minute
	callLate  = 30 * time.Minute
)

// MeetingOfCall is the caller's own meeting under way in a voice channel, the one started last when there are several;
// nil when they have none. An occurrence of a series becomes a meeting of its own, as saving its call notes makes it, so
// what the call leaves is read by that occurrence's people alone.
func (s *Service) MeetingOfCall(ctx context.Context, workspaceID, channelID string) (*Meeting, error) {
	now := s.now().UTC().Truncate(time.Second)
	ms, occurrences, err := s.Calendar(ctx, workspaceID, now.Add(-callLate), now.Add(callEarly))
	if err != nil {
		return nil, err
	}
	var found *Meeting
	var at Occurrence
	for _, o := range occurrences {
		i := slices.IndexFunc(ms, func(m *Meeting) bool { return m.ID == o.MeetingID })
		if i < 0 || ms[i].VoiceChannelID != channelID || ms[i].Cancelled() {
			continue
		}
		if found == nil || (o.StartsAt.After(at.StartsAt) && !o.StartsAt.After(now)) {
			found, at = ms[i], o
		}
	}
	if found == nil || !found.Repeating() {
		return found, nil
	}
	var target *Meeting
	err = s.changeSeen(ctx, found.ID, func(m *Meeting, replacements []*Meeting) (out Changed, err error) {
		target, out.Meetings, err = notesTarget(ctx, m, replacements, &at.Slot, now, callEarly)
		return out, err
	})
	return target, err
}

// AddCallNotes puts text at the end of a meeting's call notes as the caller, or in place of before where that still
// stands, keeping whatever else people wrote and are writing. edited is whether people had changed before, which then stays.
func (s *Service) AddCallNotes(ctx context.Context, id, before, text string) (edited bool, err error) {
	for {
		m, err := s.Get(ctx, id)
		if err != nil {
			return false, err
		}
		stands := before != "" && strings.Contains(m.CallNotes, before)
		body := strings.TrimSpace(m.CallNotes + "\n\n" + text)
		if stands {
			body = strings.Replace(m.CallNotes, before, text, 1)
		}
		edited = before != "" && !stands && m.CallNotes != ""
		_, err = s.SaveCallNotes(ctx, id, nil, m.CallNotesAt, &body, nil)
		var since *CallNotesConflict
		if !errors.As(err, &since) {
			return edited, err
		}
	}
}

// DropCallNotes takes text out of a meeting's call notes for the server, whoever may read them: someone who left themselves
// out of a call may not be invited to its meeting. It names nobody new as having saved them. edited is whether text was not
// there as it was put while other notes are, so some of it may stand there still. A meeting made to repeat since keeps its
// notes on its first occurrence, so the occurrences are looked through too.
func (s *Service) DropCallNotes(ctx context.Context, id, text string) (edited bool, err error) {
	err = s.repo.Change(ctx, id, func(m *Meeting, replacements []*Meeting) (out Changed, _ error) {
		all := append([]*Meeting{m}, replacements...)
		i := slices.IndexFunc(all, func(m *Meeting) bool { return strings.Contains(m.CallNotes, text) })
		if i < 0 {
			edited = slices.ContainsFunc(all, func(m *Meeting) bool { return m.CallNotes != "" })
			return out, nil
		}
		in := all[i]
		before, after, _ := strings.Cut(in.CallNotes, text)
		in.CallNotes = strings.TrimSpace(strings.TrimRight(before, "\n") + "\n\n" + strings.TrimLeft(after, "\n"))
		// Later than the save it replaces, so a draft opened before cannot put the text back unseen.
		at := s.now().UTC().Truncate(time.Second)
		if in.CallNotesAt != nil && !at.After(*in.CallNotesAt) {
			at = in.CallNotesAt.Add(time.Second)
		}
		in.CallNotesAt = &at
		saver, cleared := in.CallNotesBy, in.CallNotes == "" && len(in.CallNoteLinks) == 0
		if cleared {
			in.CallNotesBy = ""
		}
		out.Notes = []NotesWrite{{Meeting: in}}
		out.Events = []eventbus.OutboxEvent{outboxEvent(TopicCallNotesSaved, CallNotesEvent{Meeting: refOf(in), ActorID: saver, UserIDs: in.Audience(), Cleared: cleared})}
		return out, nil
	})
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return edited, err
}

// notesConflict reads the notes a refused save would have overwritten, as the saver may see them.
func (s *Service) notesConflict(ctx context.Context, id string, slot *time.Time) error {
	m, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	replacements, err := s.repo.Replacements(ctx, []string{m.ID})
	if err != nil {
		return fmt.Errorf("read changed occurrences of meeting %s: %w", m.ID, err)
	}
	current, _, err := notesTarget(ctx, m, replacements, slot, s.now().UTC(), 0)
	if err != nil {
		return err
	}
	return &CallNotesConflict{Meeting: current}
}

// Find returns the meetings in a workspace the caller organises or is invited to whose title or call notes hold every
// word, most recently changed first; a view as another member finds none.
func (s *Service) Find(ctx context.Context, workspaceID string, words []string) ([]*Meeting, error) {
	if len(words) == 0 || identity.InView(ctx) {
		return nil, nil
	}
	if err := s.gate.Require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, err
	}
	lower := make([]string, len(words))
	for i, w := range words {
		lower[i] = strings.ToLower(w)
	}
	ms, err := s.repo.FindVisible(ctx, workspaceID, identity.ActorID(ctx), lower, maxFound)
	if err != nil {
		return nil, fmt.Errorf("find meetings in workspace %s: %w", workspaceID, err)
	}
	return ms, nil
}
