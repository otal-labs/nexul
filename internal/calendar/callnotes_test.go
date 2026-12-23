package calendar

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// startedStandup repeats from two weeks before fixedNow, so two of its occurrences have started.
func startedStandup() Details {
	d := standup()
	d.StartsAt, d.EndsAt = ptr(at("2026-10-19T10:00:00Z")), ptr(at("2026-10-19T10:30:00Z"))
	d.Repeats = ptr(RepeatWeekly)
	return d
}

func TestSaveCallNotes_Refusals(t *testing.T) {
	notes := ptr("Ship it")
	tests := []struct {
		name   string
		actor  string
		series bool
		slot   *time.Time
		body   *string
		links  *[]NoteLink
		want   error
	}{
		{"someone not invited, even holding calendar:delete", "carol", false, nil, notes, nil, apperrs.ErrNotFound},
		{"someone outside the workspace", "mallory", false, nil, notes, nil, apperrs.ErrNotFound},
		{"neither a body nor links", "bob", false, nil, nil, nil, apperrs.ErrInvalid},
		{"a body too long", "bob", false, nil, ptr(strings.Repeat("a", maxNotes+1)), nil, apperrs.ErrInvalid},
		{"a link to something else", "bob", false, nil, nil, &[]NoteLink{{Type: "stack", ID: "s-1"}}, apperrs.ErrInvalid},
		{"too many links", "bob", false, nil, nil, ptr(manyLinks(maxNoteLinks + 1)), apperrs.ErrInvalid},
		{"a series without a slot", "bob", true, nil, notes, nil, apperrs.ErrInvalid},
		{"a slot the series has not", "bob", true, ptr(at("2026-10-27T10:00:00Z")), notes, nil, apperrs.ErrInvalid},
		{"an occurrence not started yet", "bob", true, ptr(at("2026-11-02T10:00:00Z")), notes, nil, apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			d := standup()
			if tt.series {
				d = startedStandup()
			}
			m, err := h.svc.Create(as(t, "alice"), "ws-1", d)
			require.NoError(t, err)
			saves := h.repo.saveCalls

			_, err = h.svc.SaveCallNotes(as(t, tt.actor), m.ID, tt.slot, nil, tt.body, tt.links)
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, saves, h.repo.saveCalls, "nothing is written")
		})
	}
}

func manyLinks(n int) []NoteLink {
	out := make([]NoteLink, n)
	for i := range out {
		out[i] = NoteLink{Type: "ticket", ID: "REF-" + strings.Repeat("1", i+1)}
	}
	return out
}

func TestSaveCallNotes_AnInviteePatchesThemAndTheEventNeverCarriesThem(t *testing.T) {
	h := newHarness()
	m, err := h.svc.Create(as(t, "alice"), "ws-1", standup())
	require.NoError(t, err)

	first, err := h.svc.SaveCallNotes(as(t, "bob"), m.ID, nil, nil, ptr("  Ship the release  "), nil)
	require.NoError(t, err, "an invitee without calendar:write writes them")
	links := []NoteLink{{Type: "ticket", ID: " REF-7 "}, {Type: "ticket", ID: "REF-7"}, {Type: "doc", ID: ""}, {Type: "doc", ID: "d-1"}}
	got, err := h.svc.SaveCallNotes(as(t, "bob"), m.ID, nil, first.CallNotesAt, nil, &links)
	require.NoError(t, err)
	assert.Equal(t, "Ship the release", got.CallNotes, "links alone keep the body")
	assert.Equal(t, []NoteLink{{Type: "ticket", ID: "REF-7"}, {Type: "doc", ID: "d-1"}}, got.CallNoteLinks)
	assert.Equal(t, "bob", got.CallNotesBy)

	ev := h.repo.lastEvent(t)
	assert.Equal(t, TopicCallNotesSaved, ev.Topic)
	payload := ev.Payload.(CallNotesEvent)
	assert.ElementsMatch(t, []string{"alice", "bob"}, payload.UserIDs)
	assert.False(t, payload.Cleared)

	got, err = h.svc.SaveCallNotes(as(t, "alice"), m.ID, nil, got.CallNotesAt, ptr("Ship the release on Friday"), nil)
	require.NoError(t, err)
	assert.Equal(t, "Ship the release on Friday", got.CallNotes)
	assert.Equal(t, []NoteLink{{Type: "ticket", ID: "REF-7"}, {Type: "doc", ID: "d-1"}}, got.CallNoteLinks, "a body alone keeps the links, which the phone never sends")

	got, err = h.svc.SaveCallNotes(as(t, "alice"), m.ID, nil, got.CallNotesAt, ptr(""), &[]NoteLink{})
	require.NoError(t, err)
	assert.Empty(t, got.CallNotes)
	assert.Empty(t, got.CallNotesBy, "cleared notes name nobody")
	assert.True(t, h.repo.lastEvent(t).Payload.(CallNotesEvent).Cleared)
}

func TestSaveCallNotes_ASaveOverNotesSavedSince_IsRefusedWithTheirText(t *testing.T) {
	h := newHarness()
	m, err := h.svc.Create(as(t, "alice"), "ws-1", standup())
	require.NoError(t, err)
	alice, err := h.svc.SaveCallNotes(as(t, "alice"), m.ID, nil, nil, ptr("Decided: ship Friday"), nil)
	require.NoError(t, err)

	_, err = h.svc.SaveCallNotes(as(t, "bob"), m.ID, nil, nil, ptr("Bob owns the release"), nil)
	var conflict *CallNotesConflict
	require.ErrorAs(t, err, &conflict, "bob opened the notes before alice saved")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Equal(t, "Decided: ship Friday", conflict.Meeting.CallNotes)

	merged, err := h.svc.SaveCallNotes(as(t, "bob"), m.ID, nil, conflict.Meeting.CallNotesAt, ptr("Decided: ship Friday\nBob owns the release"), nil)
	require.NoError(t, err)
	assert.True(t, merged.CallNotesAt.After(*alice.CallNotesAt), "a save in the same second is still later than the one it replaced")

	_, err = h.svc.SaveCallNotes(as(t, "alice"), m.ID, nil, alice.CallNotesAt, ptr("Decided: ship Monday"), nil)
	require.ErrorAs(t, err, &conflict, "alice's form still holds the notes from before bob's save")
	stored, err := h.svc.Get(as(t, "alice"), m.ID)
	require.NoError(t, err)
	assert.Equal(t, "Decided: ship Friday\nBob owns the release", stored.CallNotes)
}

func TestSaveCallNotes_OnAStartedOccurrence_SplitsItFromTheSeries(t *testing.T) {
	h := newHarness()
	series, err := h.svc.Create(as(t, "alice"), "ws-1", startedStandup())
	require.NoError(t, err)
	slot := at("2026-10-26T10:00:00Z")

	one, err := h.svc.SaveCallNotes(as(t, "bob"), series.ID, &slot, nil, ptr("Decided: weekly releases"), nil)
	require.NoError(t, err)

	assert.NotEqual(t, series.ID, one.ID, "the notes go on the occurrence, not the series")
	assert.Equal(t, series.ID, one.SeriesID)
	assert.Equal(t, slot, *one.ReplacesAt)
	assert.Equal(t, RepeatNone, one.Repeats)
	assert.Equal(t, series.InviteeIDs(), one.InviteeIDs())
	stored, err := h.svc.Get(as(t, "bob"), series.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.CallNotes)
	assert.Equal(t, []string{one.ID}, meetingsAt(t, h, slot), "the occurrence shows once, as the meeting holding the notes")

	// alice's panel still names the series and the slot: her save reaches the same occurrence, as a conflict first.
	_, err = h.svc.SaveCallNotes(as(t, "alice"), series.ID, &slot, nil, ptr("Decided: fortnightly releases"), nil)
	var conflict *CallNotesConflict
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, one.ID, conflict.Meeting.ID)
	assert.Equal(t, "Decided: weekly releases", conflict.Meeting.CallNotes)
	again, err := h.svc.SaveCallNotes(as(t, "alice"), series.ID, &slot, conflict.Meeting.CallNotesAt, ptr("Decided: fortnightly releases"), nil)
	require.NoError(t, err)
	assert.Equal(t, one.ID, again.ID, "a later save edits the same occurrence")
	assert.Equal(t, []string{one.ID}, meetingsAt(t, h, slot))
}

// barrierRepo holds the first two Replacements reads until both saves have made one, the interleave two saves at
// once hit; later reads pass.
type barrierRepo struct {
	*fakeRepo
	wg   *sync.WaitGroup
	left *atomic.Int32
}

func (b barrierRepo) Replacements(ctx context.Context, ids []string) ([]*Meeting, error) {
	out, err := b.fakeRepo.Replacements(ctx, ids)
	if b.left.Add(-1) >= 0 {
		b.wg.Done()
		b.wg.Wait()
	}
	return out, err
}

func TestUpdate_TwoChangesToOneOccurrenceAtOnce_SplitItOnce(t *testing.T) {
	h := newHarness()
	series, err := h.svc.Create(as(t, "alice"), "ws-1", startedStandup())
	require.NoError(t, err)
	slot := at("2026-10-26T10:00:00Z")
	var reads sync.WaitGroup
	reads.Add(2)
	var left atomic.Int32
	left.Store(2)
	h.svc.repo = barrierRepo{h.repo, &reads, &left}

	errs := make([]error, 2)
	var done sync.WaitGroup
	for i := range errs {
		done.Go(func() {
			_, errs[i] = h.svc.Update(as(t, "alice"), series.ID, Change{Details: Details{Notes: ptr("Room 2")}, Slot: &slot, Scope: ScopeThis})
		})
	}
	done.Wait()
	h.svc.repo = h.repo

	assert.Len(t, meetingsAt(t, h, slot), 1, "one occurrence, one meeting")
	require.ErrorIs(t, errors.Join(errs...), apperrs.ErrConflict)
	assert.Contains(t, errs, error(nil), "one of them lands")
}

func TestSaveCallNotes_TwoSavesAtOnce_SplitTheOccurrenceOnce(t *testing.T) {
	h := newHarness()
	series, err := h.svc.Create(as(t, "alice"), "ws-1", startedStandup())
	require.NoError(t, err)
	slot := at("2026-10-26T10:00:00Z")
	errs := make([]error, 2)
	var done sync.WaitGroup
	for i, who := range []string{"alice", "bob"} {
		done.Go(func() {
			_, errs[i] = h.svc.SaveCallNotes(as(t, who), series.ID, &slot, nil, ptr(who+" wrote this"), nil)
		})
	}
	done.Wait()

	assert.Len(t, meetingsAt(t, h, slot), 1, "one occurrence, one meeting")
	var conflict *CallNotesConflict
	assert.True(t, (errs[0] == nil) != (errs[1] == nil), "one save lands: %v", errs)
	assert.True(t, errors.As(errors.Join(errs...), &conflict), "the other is shown the notes that landed")
}

func TestUpdate_AMeetingWithNotesMadeRepeating_KeepsThemOnItsFirstOccurrence(t *testing.T) {
	h := newHarness()
	d := standup()
	d.StartsAt, d.EndsAt = ptr(at("2026-10-19T10:00:00Z")), ptr(at("2026-10-19T10:30:00Z"))
	m, err := h.svc.Create(as(t, "alice"), "ws-1", d)
	require.NoError(t, err)
	_, err = h.svc.SaveCallNotes(as(t, "bob"), m.ID, nil, nil, ptr("First call: salaries"), nil)
	require.NoError(t, err)

	series, err := h.svc.Update(as(t, "alice"), m.ID, Change{Details: Details{Repeats: ptr(RepeatWeekly)}})
	require.NoError(t, err)
	assert.Empty(t, series.CallNotes, "a series holds no notes")

	first := meetingsAt(t, h, at("2026-10-19T10:00:00Z"))
	require.Len(t, first, 1)
	held, err := h.svc.Get(as(t, "bob"), first[0])
	require.NoError(t, err)
	assert.Equal(t, "First call: salaries", held.CallNotes, "the notes stay with the call they were written for")

	slot := at("2026-10-26T10:00:00Z")
	second, err := h.svc.SaveCallNotes(as(t, "bob"), m.ID, &slot, nil, nil, &[]NoteLink{{Type: "doc", ID: "d-1"}})
	require.NoError(t, err)
	assert.Empty(t, second.CallNotes, "the second call starts with no notes")
}

func TestCallNotes_AViewAsAnotherMember_ShowsNoMeeting(t *testing.T) {
	h := newHarness()
	m, err := h.svc.Create(as(t, "alice"), "ws-1", standup())
	require.NoError(t, err)
	_, err = h.svc.SaveCallNotes(as(t, "bob"), m.ID, nil, nil, ptr("Salaries for Acme"), nil)
	require.NoError(t, err)
	viewing := identity.WithActor(t.Context(), identity.Actor{ID: "bob", Viewer: &identity.ViewerRef{ID: "carol", WorkspaceID: "ws-1"}})

	_, err = h.svc.Get(viewing, m.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	found, err := h.svc.Find(viewing, "ws-1", []string{"salaries"})
	require.NoError(t, err)
	assert.Empty(t, found)
	ms, _, err := h.svc.Calendar(viewing, "ws-1", at("2026-11-01T00:00:00Z"), at("2026-11-08T00:00:00Z"))
	require.NoError(t, err)
	assert.Empty(t, ms)
}

// meetingsAt lists the meetings bob's calendar shows taking place at slot.
func meetingsAt(t *testing.T, h *harness, slot time.Time) []string {
	t.Helper()
	_, occurrences, err := h.svc.Calendar(as(t, "bob"), "ws-1", at("2026-10-19T00:00:00Z"), at("2026-11-03T00:00:00Z"))
	require.NoError(t, err)
	var out []string
	for _, o := range occurrences {
		if o.StartsAt.Equal(slot) {
			out = append(out, o.MeetingID)
		}
	}
	return out
}

func TestMeetingOfCall_IsTheCallersOwnAndSplitsAnOccurrence(t *testing.T) {
	h := newHarness()
	d := startedStandup()
	d.VoiceChannelID = ptr("vc-open")
	series, err := h.svc.Create(as(t, "alice"), "ws-1", d)
	require.NoError(t, err)
	for _, tt := range []struct {
		name, actor, channel, now string
		found                     bool
	}{
		{"early", "bob", "vc-open", "2026-11-02T09:50:00Z", true},
		{"run over", "bob", "vc-open", "2026-11-02T10:55:00Z", true},
		{"too early", "bob", "vc-open", "2026-11-09T09:40:00Z", false},
		{"long over", "bob", "vc-open", "2026-11-09T11:05:00Z", false},
		{"another channel", "bob", "vc-private", "2026-11-09T10:10:00Z", false},
		{"not invited", "carol", "vc-open", "2026-11-09T10:10:00Z", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h.svc.now = func() time.Time { return at(tt.now) }
			m, err := h.svc.MeetingOfCall(as(t, tt.actor), "ws-1", tt.channel)
			require.NoError(t, err)
			require.Equal(t, tt.found, m != nil)
			if m != nil {
				assert.Equal(t, series.ID, m.SeriesID)
				assert.False(t, m.Repeating())
				assert.Equal(t, at("2026-11-02T10:00:00Z"), m.StartsAt)
			}
		})
	}
	replacements, err := h.repo.Replacements(context.Background(), []string{series.ID})
	require.NoError(t, err)
	assert.Len(t, replacements, 1, "the second look finds the occurrence already split off")
}

func TestAddAndDropCallNotes_KeepWhatPeopleWrote(t *testing.T) {
	h := newHarness()
	m, err := h.svc.Create(as(t, "alice"), "ws-1", standup())
	require.NoError(t, err)
	_, err = h.svc.SaveCallNotes(as(t, "alice"), m.ID, nil, nil, ptr("Mine"), nil)
	require.NoError(t, err)
	add := func(who, before, text string) (bool, error) {
		return h.svc.AddCallNotes(as(t, who), m.ID, before, text)
	}
	notes := func() *Meeting {
		got, err := h.svc.Get(as(t, "alice"), m.ID)
		require.NoError(t, err)
		return got
	}
	_, err = add("carol", "", "Theirs")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = add("bob", "", "Summary 1")
	require.NoError(t, err)
	edited, err := add("bob", "Summary 1", "Summary 2")
	require.NoError(t, err)
	assert.False(t, edited)
	assert.Equal(t, "Mine\n\nSummary 2", notes().CallNotes)
	_, err = add("bob", "", strings.Repeat("a", maxNotes))
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	// The server drops it for someone who was never invited, and names nobody new as having saved the notes.
	was := notes()
	edited, err = h.svc.DropCallNotes(context.Background(), m.ID, "Summary 2")
	require.NoError(t, err)
	assert.False(t, edited)
	assert.Equal(t, "Mine", notes().CallNotes)
	assert.Equal(t, was.CallNotesBy, notes().CallNotesBy)
	_, err = h.svc.SaveCallNotes(as(t, "alice"), m.ID, nil, was.CallNotesAt, ptr("Mine\n\nSummary 2"), nil)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a draft opened before it went")

	edited, err = h.svc.DropCallNotes(context.Background(), m.ID, "Summary 2")
	require.NoError(t, err)
	assert.True(t, edited, "something else stands there")
	edited, err = add("bob", "Summary 2", "Summary 3")
	require.NoError(t, err)
	assert.True(t, edited)
	edited, err = h.svc.DropCallNotes(context.Background(), "gone", "Summary 3")
	require.NoError(t, err)
	assert.False(t, edited)
}
