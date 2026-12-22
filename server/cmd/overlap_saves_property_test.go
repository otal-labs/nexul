package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/calendar"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// overlapStandup is when a world's weekly meeting starts, long after the bubble's clock.
var overlapStandup = time.Date(2000, 2, 1, 9, 0, 0, 0, time.UTC)

// overlapSaves are groups of saves that each change another part of one thing.
var overlapSaves = map[string]overlapFamily{
	"project": {writes: draws{renameProject, renameProject, setTestsLocation, setPrefix}, start: maybeUnprefixed},
	"lane":    {writes: draws{renameLane, dateLane, dateLane}},
	"type":    {writes: draws{renameType, setTypeTemplate, setTypeChecklist}},
	"view":    {writes: draws{adminRenamesView, ownerSharesView, ownerSharesView, ownerFiltersView}},
	"meeting": {writes: draws{changeOccurrence, changeOccurrence, renameSeries}},
}

func maybeUnprefixed(t *rapid.T) overlapStart {
	return overlapStart{unprefixed: rapid.Bool().Draw(t, "project without a prefix")}
}

func renameProject(t *rapid.T) overlapWrite {
	name, icon := drawName(t), rapid.SampledFrom([]*workspace.ProjectIcon{nil, ptr(workspace.ProjectIconRocket)}).Draw(t, "icon")
	return plain(fmt.Sprintf("rename the project %s, icon too %v", name, icon != nil), func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.Rename(ctx, w.project, &name, icon)
		return err
	})
}

func setTestsLocation(t *rapid.T) overlapWrite {
	at := rapid.SampledFrom([]workspace.TestsLocation{workspace.TestsLocationSame, workspace.TestsLocationSeparate}).Draw(t, "tests")
	return plain("tests live in "+string(at), func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.SetTestsLocation(ctx, w.project, at)
		return err
	})
}

func setPrefix(*rapid.T) overlapWrite {
	return plain("give the project a prefix", func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.SetPrefix(ctx, w.project, fmt.Sprintf("Q%04d", w.worlds))
		return err
	})
}

func renameLane(t *rapid.T) overlapWrite {
	name := drawName(t)
	return plain("rename the first lane "+name, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.UpdateCategory(ctx, w.lanes[0], &name, nil, nil)
		return err
	})
}

func dateLane(t *rapid.T) overlapWrite {
	from := rapid.IntRange(1, 9).Draw(t, "from")
	return plain(fmt.Sprintf("the first lane runs from the %d", from), func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.workspaceSvc.UpdateCategory(ctx, w.lanes[0], nil, nil, &workspace.CycleDays{StartsOn: fmt.Sprintf("2000-03-%02d", from), EndsOn: "2000-03-20"})
		return err
	})
}

func onType(name string, change func(ctx context.Context, w *overlapWorld, id string) error) overlapWrite {
	return plain(name, func(ctx context.Context, w *overlapWorld) error {
		var id string
		if err := w.db.QueryRowContext(ctx, `SELECT id FROM ticket_types WHERE project_id = ? ORDER BY position LIMIT 1`, w.project).Scan(&id); err != nil {
			return err
		}
		return change(ctx, w, id)
	})
}

func renameType(t *rapid.T) overlapWrite {
	name := drawName(t)
	return onType("rename the first type "+name, func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.workspaceSvc.RenameTicketType(ctx, id, &name, nil)
		return err
	})
}

func setTypeTemplate(*rapid.T) overlapWrite {
	return onType("give the first type a template", func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.workspaceSvc.SetTicketTypeTemplate(ctx, id, "## Steps")
		return err
	})
}

func setTypeChecklist(*rapid.T) overlapWrite {
	return onType("give the first type a definition of done", func(ctx context.Context, w *overlapWorld, id string) error {
		_, err := w.svc.workspaceSvc.SetTicketTypeDoneChecklist(ctx, id, []string{"Tests added"})
		return err
	})
}

// onView is a change to the world's view by one of the cast: 0 the Owner, a project admin, and 1 the view's own person.
func onView(name string, by int, p tickets.ViewPatch) overlapWrite {
	write := plain(name, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.ticketsSvc.UpdateView(ctx, w.view, p)
		return err
	})
	write.by = by
	return write
}

func adminRenamesView(t *rapid.T) overlapWrite {
	name := drawName(t)
	return onView("an admin renames the view "+name, 0, tickets.ViewPatch{Name: &name})
}

func ownerSharesView(t *rapid.T) overlapWrite {
	shared := rapid.Bool().Draw(t, "shared")
	return onView(fmt.Sprintf("its owner sets the view shared %v", shared), 1, tickets.ViewPatch{Shared: &shared})
}

func ownerFiltersView(*rapid.T) overlapWrite {
	return onView("its owner filters the view", 1, tickets.ViewPatch{Filter: &tickets.ViewFilter{Search: "login"}})
}

func changeOccurrence(t *rapid.T) overlapWrite {
	week, title := rapid.IntRange(0, 1).Draw(t, "week"), drawName(t)
	return plain(fmt.Sprintf("week %d alone is called %s", week, title), func(ctx context.Context, w *overlapWorld) error {
		slot := overlapStandup.AddDate(0, 0, 7*week)
		_, err := w.svc.calendarSvc.Update(ctx, w.series, calendar.Change{Details: calendar.Details{Title: &title}, Slot: &slot, Scope: calendar.ScopeThis})
		return err
	})
}

func renameSeries(t *rapid.T) overlapWrite {
	title := drawName(t)
	return plain("the whole series is called "+title, func(ctx context.Context, w *overlapWorld) error {
		_, err := w.svc.calendarSvc.Update(ctx, w.series, calendar.Change{Details: calendar.Details{Title: &title}})
		return err
	})
}

// overlapSaved is every part the saves above can change. A new world's own name and prefix carry its number, so they show as
// what they are, not as text.
var overlapSaved = []overlapFact{
	{"project", `SELECT CASE WHEN name LIKE 'World %' THEN 'as made' ELSE name END || ' icon ' || icon || ' prefix ' || (prefix != '') || ' tests ' || tests_location FROM projects WHERE id = :project`},
	{"lanes", `SELECT name || ' ' || starts_on || '..' || ends_on FROM categories WHERE project_id = :project ORDER BY position`},
	{"types", `SELECT name || ' template ' || body_template || ' done ' || done_checklist FROM ticket_types WHERE project_id = :project ORDER BY position`},
	{"views", `SELECT name || ' shared ' || shared || ' ' || filter FROM ticket_views WHERE project_id = :project`},
	{"meetings", `SELECT title || ' stands in for ' || COALESCE(replaces_at, 'none') || ' cancelled ' || (cancelled_at IS NOT NULL) FROM meetings WHERE link = 'https://example.com/' || :project ORDER BY replaces_at, id`},
}

// Two people who save another part of one thing at the same moment both keep what they saved: it ends as if one had saved
// after the other.
func TestOverlap_SavesOfOneThing_KeepEachOthersPart(t *testing.T) {
	t.Parallel()
	overlapping(t, func(o *overlapRun) {
		o.dumps = overlapSaved
		o.endAsSomeOrder(t, overlapSaves)
	})
}

// racing starts two saves while none can commit, the first in line first, and returns their errors.
func racing(o *overlapRun, first, second func() error) (error, error) {
	release := o.holdWrites()
	a, b := make(chan error, 1), make(chan error, 1)
	go func() { a <- first() }()
	o.rest()
	go func() { b <- second() }()
	o.rest()
	release()
	return <-a, <-b
}

// The property can't tell these: a rename that landed first ends in the same view.
func TestUpdateView_MadePrivateMeanwhile_IsNotFoundForAnAdmin(t *testing.T) {
	t.Parallel()
	overlapping(t, func(o *overlapRun) {
		w := o.world(overlapStart{})
		o.rest()
		private := tickets.ViewPatch{Shared: ptr(false), Filter: &tickets.ViewFilter{Search: "secret"}}
		unshared, renamed := racing(o,
			func() error { return onView("", 1, private).run(w.as(w.actors[1]), w, w.actors[1]) },
			func() error {
				return onView("", 0, tickets.ViewPatch{Name: ptr("Theirs")}).run(w.as(w.actors[0]), w, w.actors[0])
			})
		require.NoError(t, unshared)
		require.ErrorIs(t, renamed, apperrs.ErrNotFound)
	})
}

// As when a wizard's last step is pressed twice.
func TestSetPrefix_TheSameTwiceAtOnce_BothLand(t *testing.T) {
	t.Parallel()
	overlapping(t, func(o *overlapRun) {
		w := o.world(overlapStart{unprefixed: true})
		o.rest()
		set := func() error {
			_, err := w.svc.workspaceSvc.SetPrefix(w.as(w.actors[0]), w.project, "SAME")
			return err
		}
		first, second := racing(o, set, set)
		require.NoError(t, first)
		require.NoError(t, second)
	})
}

func TestUpdateMeeting_AWeekOfASeriesThatStoppedRepeatingMeanwhile_IsRefused(t *testing.T) {
	t.Parallel()
	overlapping(t, func(o *overlapRun) {
		w := o.world(overlapStart{})
		o.rest()
		ctx, slot := w.as(w.actors[0]), overlapStandup
		stopped, changed := racing(o,
			func() error {
				_, err := w.svc.calendarSvc.Update(ctx, w.series, calendar.Change{Details: calendar.Details{Repeats: ptr(calendar.RepeatNone)}})
				return err
			},
			func() error {
				_, err := w.svc.calendarSvc.Update(ctx, w.series, calendar.Change{Details: calendar.Details{Title: ptr("Alone")}, Slot: &slot, Scope: calendar.ScopeThis})
				return err
			})
		require.NoError(t, stopped)
		require.ErrorIs(t, changed, apperrs.ErrInvalid)
	})
}
