package calendar

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestSave_TakenOffTheMeetingMeanwhile_IsNotFound(t *testing.T) {
	first, next := at("2026-11-02T10:00:00Z"), at("2026-11-09T10:00:00Z")
	title := Details{Title: ptr("Planning")}
	for name, save := range map[string]func(h *harness, id string) (*Meeting, error){
		"the whole of it": func(h *harness, id string) (*Meeting, error) {
			return h.svc.Update(as(t, "carol"), id, Change{Details: title})
		},
		"one week": func(h *harness, id string) (*Meeting, error) {
			return h.svc.Update(as(t, "carol"), id, Change{Details: title, Slot: &next, Scope: ScopeThis})
		},
		"a week and the ones after it": func(h *harness, id string) (*Meeting, error) {
			return h.svc.Update(as(t, "carol"), id, Change{Details: title, Slot: &next, Scope: ScopeFollowing})
		},
		"its call notes": func(h *harness, id string) (*Meeting, error) {
			return h.svc.SaveCallNotes(as(t, "carol"), id, &first, nil, ptr("Agreed on Friday"), nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness()
			d := standup()
			d.Repeats, d.InviteeIDs = ptr(RepeatWeekly), ptr([]string{"bob", "carol"})
			m := mustCreate(t, h, d)
			h.now = first
			h.svc.repo = betweenRepo{h.repo, func() { h.repo.meetings[m.ID].Invitees = h.repo.meetings[m.ID].Invitees[:1] }}

			got, err := save(h, m.ID)
			require.ErrorIs(t, err, apperrs.ErrNotFound)
			assert.Nil(t, got)
			assert.Len(t, h.repo.meetings, 1)
			assert.Equal(t, "Standup", h.repo.meetings[m.ID].Title)
		})
	}
}
