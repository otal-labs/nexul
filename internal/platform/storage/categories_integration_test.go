package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newTestCategory(id, projectID, name string, position int) *workspace.Category {
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	return &workspace.Category{ID: id, ProjectID: projectID, Name: name, Position: position, CreatedAt: now, UpdatedAt: now}
}

func newTestTicketType(id, projectID, name string) *workspace.TicketType {
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	return &workspace.TicketType{ID: id, ProjectID: projectID, Name: name, Position: 9, CreatedAt: now, UpdatedAt: now}
}

func TestCategoriesRepo_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))

	want := newTestCategory("c-1", "p-1", "Sprint 1", 0)
	want.Color = colors.Cyan
	require.NoError(t, s.Categories.Create(ctx, want))

	got, err := s.Categories.Get(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, "Sprint 1", got.Name)
	assert.Equal(t, "p-1", got.ProjectID)
	assert.Equal(t, colors.Cyan, got.Color)

	cats, err := s.Categories.ListByProject(ctx, "p-1")
	require.NoError(t, err)
	require.Len(t, cats, 1)

	updated := *got
	updated.Color = colors.Emerald
	require.NoError(t, putWhole(ctx, s.Categories.Update, updated.ID, &updated))
	got, err = s.Categories.Get(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, colors.Emerald, got.Color)
}

func TestCategoriesRepo_Reorder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "A", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-2", "p-1", "B", 1)))

	require.NoError(t, s.Categories.Reorder(ctx, "p-1", []string{"c-2", "c-1"}))
	cats, err := s.Categories.ListByProject(ctx, "p-1")
	require.NoError(t, err)
	require.Len(t, cats, 2)
	assert.Equal(t, "c-2", cats[0].ID)
	assert.Equal(t, "c-1", cats[1].ID)
}

func TestCategoriesRepo_DeleteDoesNotDeleteTickets(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", CategoryID: "c-1", Title: "x", Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))

	require.NoError(t, s.Categories.Delete(ctx, "c-1"))
	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "", got.CategoryID, "ticket becomes uncategorized, never deleted")
}

func TestCategoriesRepo_SetTicketCategory(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", Title: "x", Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))

	require.NoError(t, s.Categories.SetTicketCategory(ctx, "t-1", "c-1"))
	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "c-1", got.CategoryID)

	require.NoError(t, s.Categories.SetTicketCategory(ctx, "t-1", ""))
	got, err = s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "", got.CategoryID)
}

func TestCategoriesRepo_SetTicketCategory_SameCategoryIsNoOpForPosition(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", Title: "x", Status: "open", CategoryID: "c-1", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-2", ProjectID: "p-1", Title: "y", Status: "open", CategoryID: "c-1", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))
	require.NoError(t, s.Tickets.SetPosition(ctx, "t-1", 7, time.Now(), positionMoved("t-1")))

	// Re-sending t-1's current category (a redundant move, e.g. a drop back
	// into the same lane) must not bump it to the end of the pair.
	moved := func(workspace.TicketPlace) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: "e-moved", Topic: workspace.TopicTicketCategoryChanged, Payload: workspace.TicketCategoryChangedEvent{TicketID: "t-1", CategoryID: "c-1", ProjectID: "p-1"}}
	}
	require.NoError(t, s.Categories.SetTicketCategory(ctx, "t-1", "c-1", moved))
	assert.Empty(t, outboxPayload(t, s, workspace.TopicTicketCategoryChanged), "nobody is told of a move that did not happen")
	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "c-1", got.CategoryID)
	assert.Equal(t, 7, got.Position, "same-category move leaves manual position untouched")
}

// An open board follows the event without reading, so it has to name the ticket as it is stored.
func TestCategoriesRepo_SetTicketCategory_TheEventNamesTheStoredPlace(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	for id, category := range map[string]string{"t-1": "", "t-2": "c-1"} {
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
			ID: id, ProjectID: "p-1", Title: "x", Status: "open", CategoryID: category, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})))
	}
	require.NoError(t, s.Tickets.SetPosition(ctx, "t-2", 6, time.Now(), positionMoved("t-2")))

	for _, category := range []string{"c-1", ""} {
		var got workspace.TicketPlace
		require.NoError(t, s.Categories.SetTicketCategory(ctx, "t-1", category, func(at workspace.TicketPlace) eventbus.OutboxEvent {
			got = at
			return eventbus.OutboxEvent{ID: ids.New(), Topic: workspace.TopicTicketCategoryChanged, Payload: workspace.TicketCategoryChangedEvent{TicketID: "t-1", TicketPlace: at}}
		}))
		stored, err := s.Tickets.GetByID(ctx, "t-1")
		require.NoError(t, err)
		assert.Equal(t, workspace.TicketPlace{Position: stored.Position, Revision: stored.Revision, UpdatedAt: stored.UpdatedAt}, got)
	}
}

func TestCategoriesRepo_SetTicketCategory_MissingTicket(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	err := s.Categories.SetTicketCategory(ctx, "nope", "c-1")
	require.Error(t, err)
	assert.True(t, errorsIsNotFound(err))
}

func TestTicketTypesRepo_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	want := &workspace.TicketType{ID: "tt-1", ProjectID: "project-general", Name: "bug", Position: 0, Color: colors.Cyan, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, s.TicketTypes.Create(ctx, want))

	got, err := s.TicketTypes.Get(ctx, "tt-1")
	require.NoError(t, err)
	assert.Equal(t, "bug", got.Name)
	assert.Equal(t, colors.Cyan, got.Color)

	types, err := s.TicketTypes.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	require.Len(t, types, 4, "seeded task/bug/feature + our type")
}

func TestTicketTypesRepo_CountTickets(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.TicketTypes.Create(ctx, newTestTicketType("tt-bug", "p-1", "defect")))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", TypeID: "tt-bug", Title: "x", Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))
	count, err := s.TicketTypes.CountTickets(ctx, "tt-bug")
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestTicketTypesRepo_TemplateEdit_LeavesExistingTicketsAlone(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	bug, err := s.TicketTypes.Get(ctx, "ticket-type-bug")
	require.NoError(t, err)
	require.NoError(t, s.Tickets.Create(ctx, &tickets.Ticket{
		ID: "t-1", ProjectID: "project-general", TypeID: bug.ID, Title: "x", Body: bug.BodyTemplate, Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))

	edited := *bug
	edited.BodyTemplate = "## Something else\n\n"
	require.NoError(t, putWhole(ctx, s.TicketTypes.Update, edited.ID, &edited))

	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, bug.BodyTemplate, got.Body)
}

func TestStatusesRepo_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	want := &workspace.Status{ID: "blocked", ProjectID: "project-general", Name: "Blocked", Position: 4, Kind: workspace.StatusKindProgress, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, s.Statuses.Create(ctx, want))

	got, err := s.Statuses.Get(ctx, "blocked")
	require.NoError(t, err)
	assert.Equal(t, "Blocked", got.Name)
	assert.Equal(t, workspace.StatusKindProgress, got.Kind)

	statuses, err := s.Statuses.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	require.Len(t, statuses, 5, "seeded open/in_progress/done/closed + ours")
}

func TestStatusesRepo_ListByProject_ActiveBeforeCompleted(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 25, 9, 0, 0, 0, time.UTC)
	// Board columns group by kind first, so a later active status still lands before the completed group.
	require.NoError(t, s.Statuses.Create(ctx, &workspace.Status{ID: "qa", ProjectID: "project-general", Name: "Ready for QA", Position: 9, Kind: workspace.StatusKindProgress, CreatedAt: now, UpdatedAt: now}))

	statuses, err := s.Statuses.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	ids := make([]string, 0, len(statuses))
	for _, st := range statuses {
		ids = append(ids, st.ID)
	}
	assert.Equal(t, []string{"open", "in_progress", "qa", "done", "closed"}, ids)
}

func TestStatusesRepo_Columns_ListsOnlyTheProjectsOwnInBoardOrder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	cols, err := s.Statuses.Columns(ctx, "project-general")
	require.NoError(t, err)
	ids := make([]string, len(cols))
	for i, c := range cols {
		ids[i] = c.ID
	}
	assert.Equal(t, []string{"open", "in_progress", "done", "closed"}, ids)
	assert.Equal(t, "Done", cols[2].Name)

	none, err := s.Statuses.Columns(ctx, "nope")
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestStatusesRepo_CountTickets(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	tk := inFirstColumn(t, s, &tickets.Ticket{ID: "t-1", ProjectID: "p-1", Title: "x", Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	require.NoError(t, s.Tickets.Create(ctx, tk))
	count, err := s.Statuses.CountTickets(ctx, string(tk.Status))
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

// A column and the cards moving into it are written by different people at once: whichever commits second is refused.
func TestStatusesRepo_Delete_LeavesNoTicketWithoutAColumn(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Statuses.Create(ctx, &workspace.Status{ID: "st-blocked", ProjectID: "project-general", Name: "Blocked", Position: 9, Kind: workspace.StatusKindProgress}))
	require.NoError(t, s.Tickets.Create(ctx, newTestTicket("t-1", "")))
	require.NoError(t, s.Tickets.UpdateStatus(ctx, "t-1", "st-blocked", nil, nil))

	require.ErrorIs(t, s.Statuses.Delete(ctx, "st-blocked"), apperrs.ErrConflict)
	require.NoError(t, s.Tickets.UpdateStatus(ctx, "t-1", "open", nil, nil))
	require.NoError(t, s.Statuses.Delete(ctx, "st-blocked"))

	require.ErrorIs(t, s.Tickets.UpdateStatus(ctx, "t-1", "st-blocked", nil, nil), apperrs.ErrInvalid)
	filed := newTestTicket("t-2", "")
	filed.Status = "st-blocked"
	require.ErrorIs(t, s.Tickets.Create(ctx, filed), apperrs.ErrInvalid)
}

func TestTicketsRepo_TypeAndCategoryColumns(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.TicketTypes.Create(ctx, newTestTicketType("tt-bug", "p-1", "defect")))
	require.NoError(t, s.TicketTypes.Create(ctx, newTestTicketType("tt-task", "p-1", "chore")))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", CategoryID: "c-1", TypeID: "tt-bug", Title: "x", Status: "open",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))

	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "c-1", got.CategoryID)
	assert.Equal(t, "tt-bug", got.TypeID)

	require.NoError(t, s.Tickets.UpdateType(ctx, "t-1", "tt-task", nil))
	got, err = s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "tt-task", got.TypeID)
}

func TestTicketsRepo_Labels(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", Title: "x", Status: "open", Labels: []string{"bug", "urgent"},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-2", ProjectID: "p-1", Title: "y", Status: "open", Labels: []string{"bug"},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))

	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"bug", "urgent"}, got.Labels)

	require.NoError(t, s.Tickets.AddLabel(ctx, "t-2", "urgent", nil))
	got, err = s.Tickets.GetByID(ctx, "t-2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"bug", "urgent"}, got.Labels)

	require.NoError(t, s.Tickets.RemoveLabel(ctx, "t-2", "bug", nil))
	got, err = s.Tickets.GetByID(ctx, "t-2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"urgent"}, got.Labels)

	list, err := s.Tickets.ListLabels(ctx, "t-2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"urgent"}, list)
}

func TestTicketsRepo_LabelColors(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-2", "Mobile", 1)))

	require.NoError(t, s.Tickets.SetLabelColor(ctx, "p-1", "bug", colors.Cyan))
	require.NoError(t, s.Tickets.SetLabelColor(ctx, "p-1", "urgent", colors.Orange))

	asked := append(make([]string, 100_000), "bug", "urgent", "unconfigured") // more than SQLite binds in one statement
	got, err := s.Tickets.LabelColors(ctx, "p-1", asked)
	require.NoError(t, err)
	assert.Equal(t, colors.Cyan, got["bug"])
	assert.Equal(t, colors.Orange, got["urgent"])
	_, ok := got["unconfigured"]
	assert.False(t, ok, "unconfigured label has no row, not a zero value")

	// create-or-update: setting a color again for the same label updates in
	// place rather than erroring or duplicating the row.
	require.NoError(t, s.Tickets.SetLabelColor(ctx, "p-1", "bug", colors.Emerald))
	got, err = s.Tickets.LabelColors(ctx, "p-1", []string{"bug"})
	require.NoError(t, err)
	assert.Equal(t, colors.Emerald, got["bug"])

	// project scoping: the same label name in a different project carries
	// its own color, keyed by (project_id, label) per spec.md section 1.
	require.NoError(t, s.Tickets.SetLabelColor(ctx, "p-2", "bug", colors.Fuchsia))
	gotP2, err := s.Tickets.LabelColors(ctx, "p-2", []string{"bug"})
	require.NoError(t, err)
	assert.Equal(t, colors.Fuchsia, gotP2["bug"], "p-2's bug color is independent of p-1's")
}

func TestTicketsRepo_DeleteUnusedLabel(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-2", "Mobile", 1)))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{
		ID: "t-1", ProjectID: "p-1", Title: "x", Status: "open", Labels: []string{"bug"}, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})))
	for _, lc := range [][2]string{{"p-1", "bug"}, {"p-1", "spare"}, {"p-2", "bug"}} {
		require.NoError(t, s.Tickets.SetLabelColor(ctx, lc[0], lc[1], colors.Cyan))
	}

	tests := []struct {
		name, project, label string
		want                 bool
	}{
		{"a label a ticket carries stays", "p-1", "bug", false},
		{"another project's ticket does not hold it", "p-2", "bug", true},
		{"an unused label goes", "p-1", "spare", true},
		{"a label with no row is not deleted", "p-1", "nope", false},
	}
	for _, tt := range tests {
		deleted, err := s.Tickets.DeleteUnusedLabel(ctx, tt.project, tt.label)
		require.NoError(t, err)
		assert.Equal(t, tt.want, deleted, tt.name)
	}
	left, err := s.Tickets.ColoredLabels(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"bug"}, left)
}

func errorsIsNotFound(err error) bool {
	return errors.Is(err, apperrs.ErrNotFound)
}

func TestStatusesRepo_UpdateDeleteReorder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	st := &workspace.Status{ID: "s-9", ProjectID: "project-general", Name: "Blocked", Position: 4, Kind: workspace.StatusKindProgress, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, s.Statuses.Create(ctx, st))

	updated := *st
	updated.Name = "In review"
	updated.Kind = workspace.StatusKindDone
	require.NoError(t, s.Statuses.Update(ctx, &updated))
	got, err := s.Statuses.Get(ctx, "s-9")
	require.NoError(t, err)
	assert.Equal(t, "In review", got.Name)
	assert.Equal(t, workspace.StatusKindDone, got.Kind)

	other := &workspace.Status{ID: "s-10", ProjectID: "project-general", Name: "Backlog", Position: 5, Kind: workspace.StatusKindProgress, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, s.Statuses.Create(ctx, other))
	require.NoError(t, s.Statuses.Reorder(ctx, "project-general", []string{"s-10", "s-9"}))
	got10, err := s.Statuses.Get(ctx, "s-10")
	require.NoError(t, err)
	assert.Equal(t, 0, got10.Position, "reorder assigns position by index")
	got9, err := s.Statuses.Get(ctx, "s-9")
	require.NoError(t, err)
	assert.Equal(t, 1, got9.Position)

	require.NoError(t, s.Statuses.Delete(ctx, "s-9"))
	_, err = s.Statuses.Get(ctx, "s-9")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	require.NoError(t, s.Statuses.Update(ctx, &workspace.Status{ID: "s-10", Name: "x", Kind: workspace.StatusKindProgress, UpdatedAt: now}))
	require.NoError(t, s.Statuses.Delete(ctx, "s-10"))
	err = s.Statuses.Delete(ctx, "s-10")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}

func TestTicketTypesRepo_UpdateDeleteReorder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	tt := &workspace.TicketType{ID: "tt-9", ProjectID: "project-general", Name: "chore", Position: 5, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, s.TicketTypes.Create(ctx, tt))

	updated := *tt
	updated.Name = "ops"
	updated.Color = colors.Emerald
	require.NoError(t, putWhole(ctx, s.TicketTypes.Update, updated.ID, &updated))
	got, err := s.TicketTypes.Get(ctx, "tt-9")
	require.NoError(t, err)
	assert.Equal(t, "ops", got.Name)
	assert.Equal(t, colors.Emerald, got.Color)

	updated.BodyTemplate = "## What needs doing\n\n"
	require.NoError(t, putWhole(ctx, s.TicketTypes.Update, updated.ID, &updated))
	template, err := s.TicketTypes.BodyTemplate(ctx, "tt-9")
	require.NoError(t, err)
	assert.Equal(t, "## What needs doing\n\n", template)
	_, err = s.TicketTypes.BodyTemplate(ctx, "nope")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	updated.DoneChecklist = []string{"Tests added", "Docs updated"}
	require.NoError(t, putWhole(ctx, s.TicketTypes.Update, updated.ID, &updated))
	lines, err := s.TicketTypes.DoneChecklist(ctx, "tt-9")
	require.NoError(t, err)
	assert.Equal(t, []string{"Tests added", "Docs updated"}, lines, "one line per item survives the newline-joined column")
	_, err = s.TicketTypes.DoneChecklist(ctx, "nope")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	name, err := s.TicketTypes.TypeName(ctx, "tt-9")
	require.NoError(t, err)
	assert.Equal(t, "ops", name)
	_, err = s.TicketTypes.TypeName(ctx, "nope")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	other := &workspace.TicketType{ID: "tt-10", ProjectID: "project-general", Name: "docs", Position: 6, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, s.TicketTypes.Create(ctx, other))
	require.NoError(t, s.TicketTypes.Reorder(ctx, "project-general", []string{"tt-10", "tt-9"}))
	got10, err := s.TicketTypes.Get(ctx, "tt-10")
	require.NoError(t, err)
	assert.Equal(t, 0, got10.Position)
	got9, err := s.TicketTypes.Get(ctx, "tt-9")
	require.NoError(t, err)
	assert.Equal(t, 1, got9.Position)

	require.NoError(t, s.TicketTypes.Delete(ctx, "tt-9"))
	_, err = s.TicketTypes.Get(ctx, "tt-9")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))

	require.NoError(t, putWhole(ctx, s.TicketTypes.Update, "tt-10", &workspace.TicketType{ID: "tt-10", Name: "x", UpdatedAt: now}))
	require.NoError(t, s.TicketTypes.Delete(ctx, "tt-10"))
	err = s.TicketTypes.Delete(ctx, "tt-10")
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}

// putWhole saves row over what is stored under id.
func putWhole[T any](ctx context.Context, update func(context.Context, string, workspace.ChangeOf[T]) (*T, error), id string, row *T) error {
	_, err := update(ctx, id, func(stored *T) ([]eventbus.OutboxEvent, error) {
		*stored = *row
		return nil, nil
	})
	return err
}

func TestCategoriesRepo_UpdateList(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-2", "Frontend", 1)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-2", "p-2", "Sprint 1", 0)))

	updated := newTestCategory("c-1", "p-1", "Sprint 2", 0)
	require.NoError(t, putWhole(ctx, s.Categories.Update, updated.ID, updated))
	got, err := s.Categories.Get(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, "Sprint 2", got.Name)

	all, err := s.Categories.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)

	err = putWhole(ctx, s.Categories.Update, "nope", &workspace.Category{ID: "nope", Name: "x", UpdatedAt: time.Now()})
	require.Error(t, err)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}

func TestProjectsRepo_CountTicketUsage_GroupsOnlyTheProjectsTickets(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-2", "Web", 1)))
	require.NoError(t, s.TicketTypes.Create(ctx, newTestTicketType("tt-bug", "p-1", "defect")))
	require.NoError(t, s.TicketTypes.Create(ctx, newTestTicketType("tt-web-bug", "p-2", "defect")))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	for _, st := range []workspace.Status{{ID: "st-todo", ProjectID: "p-1", Kind: "backlog"}, {ID: "st-shipped", ProjectID: "p-1", Kind: "done"}, {ID: "st-web", ProjectID: "p-2", Kind: "backlog"}} {
		st.Name, st.Position = st.ID, 9
		require.NoError(t, s.Statuses.Create(ctx, &st))
	}
	add := func(id, project, category, typeID, status string, labels ...string) {
		require.NoError(t, s.Tickets.Create(ctx, &tickets.Ticket{
			ID: id, ProjectID: project, CategoryID: category, TypeID: typeID, Title: id, Status: tickets.Status(status),
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}))
		for _, label := range labels {
			require.NoError(t, s.Tickets.AddLabel(ctx, id, label, nil))
		}
	}
	add("t-1", "p-1", "c-1", "tt-bug", "st-todo", "ui", "backend")
	add("t-2", "p-1", "c-1", "tt-bug", "st-shipped", "ui")
	add("t-3", "p-1", "", "", "st-todo")
	add("t-4", "p-2", "", "tt-web-bug", "st-web", "ui")

	got, err := s.Projects.CountTicketUsage(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"st-todo": 2, "st-shipped": 1}, got.ByStatus)
	assert.Equal(t, map[string]int{"c-1": 2}, got.ByCategory)
	assert.Equal(t, map[string]int{"c-1": 1}, got.DoneByCategory, "a cycle's progress counts its tickets at the done stage")
	assert.Equal(t, map[string]int{"tt-bug": 2}, got.ByType)
	assert.Equal(t, map[string]int{"ui": 2, "backend": 1}, got.ByLabel)

	empty, err := s.Projects.CountTicketUsage(ctx, "p-missing")
	require.NoError(t, err)
	assert.Empty(t, empty.ByStatus)
	assert.NotNil(t, empty.ByLabel)
}

func TestTicketsRepo_Page_CurrentCycle(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	day := func(offset int) string { return time.Now().UTC().AddDate(0, 0, offset).Format(time.DateOnly) }
	for _, c := range []struct{ id, starts, ends string }{
		{"c-now", day(-1), day(1)}, {"c-past", day(-10), day(-2)}, {"c-plain", "", ""},
	} {
		cat := newTestCategory(c.id, "project-general", c.id, 0)
		require.NoError(t, s.Categories.Create(ctx, cat))
		cat.StartsOn, cat.EndsOn = c.starts, c.ends
		require.NoError(t, putWhole(ctx, s.Categories.Update, cat.ID, cat))
		ticket := newTestTicket("t-"+c.id, "")
		ticket.CategoryID = c.id
		require.NoError(t, s.Tickets.Create(ctx, ticket))
	}
	current := tickets.CurrentCycle
	all := tickets.TicketScope{All: true}

	ts, total, err := s.Tickets.Page(ctx, tickets.TicketFilter{CategoryID: &current}, all, paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, []string{"t-c-now"}, dueIDs(ts), "only the cycle whose days hold today, never an ended one or a plain category")
	assert.Equal(t, 1, total)

	ts, _, err = s.Tickets.Page(ctx, tickets.TicketFilter{View: tickets.ViewFilter{CategoryID: &current}}, all, paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, []string{"t-c-now"}, dueIDs(ts), "a saved view's current cycle reads the same day")
}

func TestCategoriesRepo_ACycleOverlappingAnotherIsRefusedInTheWrite(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-2", "Web", 1)))
	sprint := newTestCategory("c-1", "p-1", "Sprint 1", 0)
	sprint.StartsOn, sprint.EndsOn = "2026-12-01", "2026-12-14"
	require.NoError(t, s.Categories.Create(ctx, sprint))

	clash := newTestCategory("c-2", "p-1", "Sprint 2", 1)
	clash.StartsOn, clash.EndsOn = "2026-12-14", "2026-12-28"
	require.ErrorIs(t, s.Categories.Create(ctx, clash), apperrs.ErrConflict, "sharing one day is an overlap")
	_, err := s.Categories.Get(ctx, "c-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a refused create leaves no category")

	other := newTestCategory("c-9", "p-2", "Other", 0)
	other.StartsOn, other.EndsOn = "2026-12-01", "2026-12-14"
	require.NoError(t, s.Categories.Create(ctx, other), "another project's cycle does not clash")

	// Two saves at once on different categories of one project with overlapping days: one lands.
	for _, id := range []string{"c-a", "c-b"} {
		require.NoError(t, s.Categories.Create(ctx, newTestCategory(id, "p-1", id, 2)))
	}
	errs := make(chan error, 2)
	for _, id := range []string{"c-a", "c-b"} {
		go func() {
			c := newTestCategory(id, "p-1", id, 2)
			c.StartsOn, c.EndsOn = "2027-01-04", "2027-01-15"
			errs <- putWhole(ctx, s.Categories.Update, c.ID, c)
		}()
	}
	first, second := <-errs, <-errs
	assert.Equal(t, 1, countNil(first, second), "exactly one save lands")
	assert.True(t, errors.Is(first, apperrs.ErrConflict) || errors.Is(second, apperrs.ErrConflict))
}

func countNil(errs ...error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}
