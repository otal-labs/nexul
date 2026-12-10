package calendar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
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

// inView says the caller is someone viewing Nexul as another member (ADR 0160), to whom a meeting, which only its
// organiser and invitees see, is never shown (ADR 0232).
func inView(ctx context.Context) bool {
	a, ok := identity.ActorFromCtx(ctx)
	return ok && a.Viewer != nil
}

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
	target, split, err := s.notesTarget(ctx, m, slot, now)
	if err != nil {
		return nil, err
	}
	setIf(&target.CallNotes, body)
	setIf(&target.CallNoteLinks, links)
	cleaned, cleanLinks, err := cleanCallNotes(target.CallNotes, target.CallNoteLinks)
	if err != nil {
		return nil, err
	}
	// Each save is later than the one it replaces, so two saves in one second still tell apart.
	at := now
	if base != nil && !at.After(*base) {
		at = base.UTC().Truncate(time.Second).Add(time.Second)
	}
	actor := actorID(ctx)
	target.CallNotes, target.CallNoteLinks, target.CallNotesBy, target.CallNotesAt = cleaned, cleanLinks, actor, &at
	cleared := cleaned == "" && len(cleanLinks) == 0
	if cleared {
		target.CallNotesBy = ""
	}
	var saved []*Meeting
	if split != nil {
		saved = []*Meeting{m, split}
	}
	ev := CallNotesEvent{Meeting: refOf(target), ActorID: actor, UserIDs: target.Audience(), Cleared: cleared}
	err = s.repo.SaveCallNotes(ctx, saved, split, []NotesWrite{{Meeting: target, Base: base, Checked: true}}, outboxEvent(TopicCallNotesSaved, ev))
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, s.notesConflict(ctx, id, slot)
	}
	if err != nil {
		return nil, fmt.Errorf("save call notes of meeting %s: %w", target.ID, err)
	}
	return target, nil
}

// notesTarget is the meeting a save's notes go on: m itself, or on a series the occurrence at slot, which split names
// when it is a new meeting the save must store first.
func (s *Service) notesTarget(ctx context.Context, m *Meeting, slot *time.Time, now time.Time) (*Meeting, *Meeting, error) {
	if !m.Repeating() {
		return m, nil, nil
	}
	if slot == nil {
		return nil, nil, fmt.Errorf("%w: a repeating meeting's call notes go on one occurrence; pass its slot from meeting_list", apperrs.ErrInvalid)
	}
	at := slot.UTC()
	replacements, err := s.repo.Replacements(ctx, []string{m.ID})
	if err != nil {
		return nil, nil, fmt.Errorf("read changed occurrences of meeting %s: %w", m.ID, err)
	}
	for _, r := range replacements {
		if r.ReplacesAt == nil || !r.ReplacesAt.Equal(at) {
			continue
		}
		if !r.Sees(actorID(ctx)) {
			return nil, nil, fmt.Errorf("occurrence %s of meeting %s: %w", at.Format(time.RFC3339), m.ID, apperrs.ErrNotFound)
		}
		return r, nil, nil
	}
	replaced := slotSet(replacements)
	if !m.HasSlot(at, replaced) {
		return nil, nil, fmt.Errorf("%w: %s is not an occurrence of meeting %s; meeting_list lists its occurrences", apperrs.ErrInvalid, at.Format(time.RFC3339), m.ID)
	}
	if at.After(now) {
		return nil, nil, fmt.Errorf("%w: call notes go on an occurrence once it has started", apperrs.ErrInvalid)
	}
	one := m.occurrenceCopy(at, now)
	one.SeriesID, one.ReplacesAt = m.ID, &at
	one.planReminder(now, nil)
	replaced[at.Unix()] = true
	m.planReminder(now, replaced)
	return one, one, nil
}

// notesConflict reads the notes a refused save would have overwritten, as the saver may see them.
func (s *Service) notesConflict(ctx context.Context, id string, slot *time.Time) error {
	m, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	current, _, err := s.notesTarget(ctx, m, slot, s.now().UTC())
	if err != nil {
		return err
	}
	return &CallNotesConflict{Meeting: current}
}

// Find returns the meetings in a workspace the caller organises or is invited to whose title or call notes hold every
// word, most recently changed first; a view as another member finds none.
func (s *Service) Find(ctx context.Context, workspaceID string, words []string) ([]*Meeting, error) {
	if len(words) == 0 || inView(ctx) {
		return nil, nil
	}
	if err := s.gate.Require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, err
	}
	lower := make([]string, len(words))
	for i, w := range words {
		lower[i] = strings.ToLower(w)
	}
	ms, err := s.repo.FindVisible(ctx, workspaceID, actorID(ctx), lower, maxFound)
	if err != nil {
		return nil, fmt.Errorf("find meetings in workspace %s: %w", workspaceID, err)
	}
	return ms, nil
}
