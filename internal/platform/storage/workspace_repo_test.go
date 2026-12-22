package storage

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newTestProject(id, name string, position int) *workspace.Project {
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	return &workspace.Project{ID: id, Name: name, Position: position, WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now}
}

func TestProjectsRepo_Create_Get_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestProject("p-1", "Backend", 3)
	require.NoError(t, s.Projects.Create(context.Background(), want))

	got, err := s.Projects.Get(context.Background(), "p-1")
	require.NoError(t, err)
	assert.Equal(t, want.Name, got.Name)
	assert.Equal(t, 3, got.Position, "a free slot is kept")
	assert.Equal(t, workspace.ProjectIcon(""), got.Icon)
}

func TestProjectsRepo_SaveSetup_WritesTheRecordAndItsEvent(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	p := newTestProject("p-1", "Backend", 0)
	p.Setup = workspace.NewSetup(false)
	require.NoError(t, s.Projects.Create(ctx, p))
	got, err := s.Projects.Get(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, workspace.NewSetup(false), got.Setup, "a project the wizard makes reads back in setup")

	stack := newTestStack("svc-1")
	stack.ProjectID = p.ID
	require.NoError(t, s.Stacks.Create(ctx, stack))
	p.Name = "Renamed"
	p.Setup = workspace.ProjectSetup{Finished: true, StackID: "svc-1", EnvKeys: []string{"PORT"}, Steps: map[workspace.SetupStep]workspace.SetupMark{"project": workspace.SetupDone, "reach": workspace.SetupSkipped}}
	evt := eventbus.OutboxEvent{ID: "evt-1", Topic: workspace.TopicProjectSetupChanged, Payload: workspace.ProjectSetupChangedEvent{ProjectID: "p-1"}}
	_, err = s.Projects.SaveSetup(ctx, p.ID, func(current *workspace.Project) []eventbus.OutboxEvent {
		current.Setup = p.Setup
		return []eventbus.OutboxEvent{evt}
	})
	require.NoError(t, err)

	got, err = s.Projects.Get(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, p.Setup, got.Setup)
	assert.Equal(t, "Backend", got.Name, "saving the setup writes nothing else")
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-1' AND topic = 'project.setup_changed'`))

	_, err = s.Projects.SaveSetup(ctx, "p-missing", nil)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestProjectSetup_StackContextMustBelongToProject(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"p-1", "p-2"} {
		p := newTestProject(id, id, 0)
		p.Setup = workspace.NewSetup(false)
		require.NoError(t, s.Projects.Create(ctx, p))
		stack := newTestStack("stack-" + id)
		stack.Name = id
		stack.Slug = id
		stack.ProjectID = id
		require.NoError(t, s.Stacks.Create(ctx, stack))
	}
	svc := workspace.NewService(s.Projects, nil, nil, nil, nil, nil)
	for _, id := range []string{"missing", "stack-p-2"} {
		t.Run(id, func(t *testing.T) {
			finished := true
			keys := []string{"PORT"}
			_, err := svc.ChangeSetup(ctx, "p-1", workspace.SetupChange{StackID: &id, EnvKeys: &keys, Finished: &finished})
			assert.ErrorIs(t, err, apperrs.ErrInvalid)
			p, err := s.Projects.Get(ctx, "p-1")
			require.NoError(t, err)
			assert.Equal(t, workspace.NewSetup(false), p.Setup)
			assert.Equal(t, 0, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE topic = 'project.setup_changed'`))
		})
	}
	id := "stack-p-1"
	keys := []string{"PORT"}
	got, err := svc.ChangeSetup(ctx, "p-1", workspace.SetupChange{StackID: &id, EnvKeys: &keys})
	require.NoError(t, err)
	assert.Equal(t, id, got.Setup.StackID)
	assert.Equal(t, keys, got.Setup.EnvKeys)
	id = ""
	keys = []string{}
	got, err = svc.ChangeSetup(ctx, "p-1", workspace.SetupChange{StackID: &id, EnvKeys: &keys})
	require.NoError(t, err)
	assert.Empty(t, got.Setup.StackID)
	assert.Empty(t, got.Setup.EnvKeys)
	assert.Equal(t, 2, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE topic = 'project.setup_changed'`))
}

type concurrentSetupRepo struct {
	workspace.Repo
	writes sync.WaitGroup
}

func (r *concurrentSetupRepo) SaveSetup(ctx context.Context, id string, apply func(*workspace.Project) []eventbus.OutboxEvent) (*workspace.Project, error) {
	r.writes.Done()
	r.writes.Wait()
	return r.Repo.SaveSetup(ctx, id, apply)
}

func TestProjectSetup_ConcurrentStepsPreserveBothMarks(t *testing.T) {
	s := newTestStore(t)
	p := newTestProject("p-1", "Backend", 0)
	p.Setup = workspace.NewSetup(false)
	require.NoError(t, s.Projects.Create(t.Context(), p))
	repo := &concurrentSetupRepo{Repo: s.Projects}
	repo.writes.Add(2)
	svc := workspace.NewService(repo, nil, nil, nil, nil, nil)
	errs := make(chan error, 2)
	for _, step := range []workspace.SetupStep{"repository", "service"} {
		go func() {
			_, err := svc.ChangeSetup(t.Context(), p.ID, workspace.SetupChange{Steps: map[workspace.SetupStep]workspace.SetupMark{step: workspace.SetupSkipped}})
			errs <- err
		}()
	}
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	got, err := s.Projects.Get(t.Context(), p.ID)
	require.NoError(t, err)
	assert.Equal(t, workspace.ProjectSetup{Steps: map[workspace.SetupStep]workspace.SetupMark{
		"project": workspace.SetupDone, "repository": workspace.SetupSkipped, "service": workspace.SetupSkipped,
	}}, got.Setup)
}

func TestProjectsRepo_UpdatePersistsNameAndIcon(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestProject("p-1", "Backend", 0)
	want.Icon = workspace.ProjectIconRocket
	require.NoError(t, s.Projects.Create(context.Background(), want))

	got, err := s.Projects.Get(context.Background(), "p-1")
	require.NoError(t, err)
	assert.Equal(t, workspace.ProjectIconRocket, got.Icon)

	updated := *got
	updated.Name = "Renamed"
	updated.Icon = workspace.ProjectIconGlobe
	require.NoError(t, putWhole(context.Background(), s.Projects.Update, updated.ID, &updated))
	got, err = s.Projects.Get(context.Background(), "p-1")
	require.NoError(t, err)
	assert.Equal(t, "Renamed", got.Name)
	assert.Equal(t, workspace.ProjectIconGlobe, got.Icon)
}

func TestProjectsRepo_Create_SeedsDefaultBoard(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "Backend", 0)))

	statuses, err := s.Statuses.ListByProject(context.Background(), "p-1")
	require.NoError(t, err)
	require.Len(t, statuses, 5, "one column per stage, seeded exactly once")
	byName := map[string]*workspace.Status{}
	for _, st := range statuses {
		byName[st.Name] = st
	}
	assert.Equal(t, workspace.StatusKindBacklog, byName["Backlog"].Kind)
	assert.Equal(t, workspace.StatusKindProgress, byName["In progress"].Kind)
	assert.Equal(t, workspace.StatusKindReview, byName["In review"].Kind)
	assert.Equal(t, workspace.StatusKindTesting, byName["Testing"].Kind)
	assert.Equal(t, workspace.StatusKindDone, byName["Done"].Kind)

	types, err := s.TicketTypes.ListByProject(context.Background(), "p-1")
	require.NoError(t, err)
	require.Len(t, types, 3, "task/bug/feature, seeded exactly once")
	var names []string
	for _, tt := range types {
		names = append(names, tt.Name)
	}
	assert.ElementsMatch(t, []string{"task", "bug", "feature"}, names)
}

func TestProjectsRepo_Create_SeedsBodyTemplates(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "Backend", 0)))

	types, err := s.TicketTypes.ListByProject(context.Background(), "p-1")
	require.NoError(t, err)
	require.Len(t, types, len(workspace.DefaultTicketTypes))
	for i, want := range workspace.DefaultTicketTypes {
		assert.Equal(t, want.Name, types[i].Name)
		assert.Equal(t, want.BodyTemplate, types[i].BodyTemplate)
	}
	assert.Contains(t, types[1].BodyTemplate, "## Steps to reproduce")
}

func TestMigration_BackfillsGeneralProjectTemplates_MatchingTheSeed(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)

	types, err := s.TicketTypes.ListByProject(context.Background(), "project-general")
	require.NoError(t, err)
	byName := map[string]string{}
	for _, tt := range types {
		byName[tt.Name] = tt.BodyTemplate
	}
	for _, want := range workspace.DefaultTicketTypes {
		assert.Equal(t, want.BodyTemplate, byName[want.Name], "migration 0009 and DefaultTicketTypes drifted for %s", want.Name)
	}
}

func TestProjectsRepo_List_OrderedByPosition(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-2", "B", 2)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 1)))

	got, err := s.Projects.List(context.Background(), "workspace-default")
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "project-general", got[0].ID)
	assert.Equal(t, "p-1", got[1].ID)
	assert.Equal(t, "p-2", got[2].ID)
}

func TestProjectsRepo_List_ScopesToWorkspace(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(context.Background(), &tenancy.Workspace{ID: "ws-2", Name: "Other", CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	p := newTestProject("p-1", "A", 0)
	p.WorkspaceID = "ws-2"
	require.NoError(t, s.Projects.Create(context.Background(), p))

	got, err := s.Projects.List(context.Background(), "ws-2")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "p-1", got[0].ID)

	got, err = s.Projects.List(context.Background(), "workspace-default")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "project-general", got[0].ID)
}

func TestProjectsRepo_Reorder_AssignsPositions(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-2", "B", 1)))

	require.NoError(t, s.Projects.Reorder(context.Background(), []string{"p-2", "p-1"}))
	got, err := s.Projects.List(context.Background(), "workspace-default")
	require.NoError(t, err)
	assert.Equal(t, "p-2", got[0].ID)
	assert.Equal(t, "p-1", got[2].ID)
}

func TestProjectsRepo_Delete_RemovesProject(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Projects.Delete(context.Background(), "p-1"))
	_, err := s.Projects.Get(context.Background(), "p-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestProjectsRepo_Counts(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Projects.AddRepo(context.Background(), "p-1", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app"}))

	tickets, err := s.Projects.CountTickets(context.Background(), "p-1")
	require.NoError(t, err)
	assert.Equal(t, 0, tickets)

	repos, err := s.Projects.CountRepos(context.Background(), "p-1")
	require.NoError(t, err)
	assert.Equal(t, 1, repos)
}

func TestProjectsRepo_AddRepo_RepoBelongsToOneProject(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-2", "B", 1)))
	require.NoError(t, s.Projects.AddRepo(context.Background(), "p-1", workspace.RepoRef{Owner: "acme", Name: "app"}))

	err := s.Projects.AddRepo(context.Background(), "p-2", workspace.RepoRef{Owner: "acme", Name: "app"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestProjectsRepo_ListRepos_ScopesToProject(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-2", "B", 1)))
	require.NoError(t, s.Projects.AddRepo(context.Background(), "p-1", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app", ConnectorID: "gitlab-self-hosted"}))
	require.NoError(t, s.Projects.AddRepo(context.Background(), "p-2", workspace.RepoRef{Owner: "acme", Name: "other", FullName: "acme/other"}))

	got, err := s.Projects.ListRepos(context.Background(), "p-1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "acme/app", got[0].FullName)
	assert.Equal(t, "gitlab-self-hosted", got[0].ConnectorID)
}

func TestProjectsRepo_TestsRepository_RoundTrips(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	p := newTestProject("p-1", "A", 0)
	require.NoError(t, s.Projects.Create(ctx, p))
	require.NoError(t, s.Projects.AddRepo(ctx, "p-1",
		workspace.RepoRef{Owner: "acme", Name: "e2e", FullName: "acme/e2e", ConnectorID: "github", Role: workspace.RepoRoleTests}))
	p.TestsLocation = workspace.TestsLocationSeparate
	require.NoError(t, putWhole(ctx, s.Projects.Update, p.ID, p))

	repos, err := s.Projects.ListRepos(ctx, "p-1")
	require.NoError(t, err)
	require.Len(t, repos, 1)
	assert.Equal(t, workspace.RepoRoleTests, repos[0].Role)
	ref, err := s.Projects.GetRepoByFullName(ctx, "acme", "e2e")
	require.NoError(t, err)
	assert.Equal(t, workspace.RepoRoleTests, ref.Role)
	got, err := s.Projects.Get(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, workspace.TestsLocationSeparate, got.TestsLocation)
}

func TestProjectsRepo_MoveTicket_PersistsAndNotFound(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	tk := newTestTicket("t-1", "")
	tk.ProjectID = "project-general"
	require.NoError(t, s.Tickets.Create(context.Background(), tk))

	evt := eventbus.OutboxEvent{ID: "evt-move", Topic: workspace.TopicTicketProjectChanged, Payload: workspace.TicketProjectChangedEvent{TicketID: "t-1", ProjectID: "p-1", PreviousProjectID: "project-general"}}
	require.NoError(t, s.Projects.MoveTicket(context.Background(), "t-1", "p-1", evt))
	got, err := s.Tickets.GetByID(context.Background(), "t-1")
	require.NoError(t, err)
	assert.Equal(t, "p-1", got.ProjectID)
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-move' AND topic = 'ticket.project_changed' AND CAST(payload AS TEXT) LIKE '%"previous_project_id":"project-general"%'`))

	err = s.Projects.MoveTicket(context.Background(), "missing", "p-1", eventbus.OutboxEvent{ID: "evt-lost", Topic: workspace.TopicTicketProjectChanged, Payload: workspace.TicketProjectChangedEvent{}})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, 0, count(t, s.db, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-lost'`))
}

// Columns, lanes and types belong to one project, so a moved ticket takes the new project's, or no board shows it.
func TestProjectsRepo_MoveTicket_LandsOnTheNewBoard(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("lane-general", "project-general", "Sprint", 0)))
	tk := newTestTicket("t-1", "")
	tk.Status, tk.CategoryID, tk.TypeID = "done", "lane-general", "ticket-type-bug"
	require.NoError(t, s.Tickets.Create(ctx, tk))
	require.NoError(t, s.Projects.MoveTicket(ctx, "t-1", "p-1"))

	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	status, err := s.Statuses.Get(ctx, string(got.Status))
	require.NoError(t, err, "the moved ticket's column exists")
	assert.Equal(t, "p-1", status.ProjectID, "a column of the new project")
	assert.Equal(t, "done", string(status.Kind), "the same kind of column it left")
	assert.Empty(t, got.CategoryID, "the old project's lane does not exist on the new board")
	typ, err := s.TicketTypes.Get(ctx, got.TypeID)
	require.NoError(t, err)
	assert.Equal(t, "p-1", typ.ProjectID)
	assert.Equal(t, "bug", typ.Name, "the new project's type of the same name")
}

func TestTicketsRepo_ListByProject_ScopesToProject(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "A", 0)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-2", "B", 1)))

	a := newTestTicket("t-1", "")
	a.ProjectID = "p-1"
	b := newTestTicket("t-2", "")
	b.ProjectID = "p-2"
	c := newTestTicket("t-3", "")
	c.ProjectID = "p-1"
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, a)))
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, b)))
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, c)))

	got, err := s.Tickets.ListByProject(context.Background(), "p-1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "t-1", got[0].ID)
	assert.Equal(t, "t-3", got[1].ID)
}

// Creating a project, column, lane or ticket type reads the list, then writes after its end; two creates racing read the
// same end and write the same slot, which the store must not keep.
func TestCreates_TwoOnOneSlot_EndOnDistinctPositions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	at := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		create func(s *Store, id string) error
		slots  string
	}{
		"projects": {func(s *Store, id string) error { return s.Projects.Create(ctx, newTestProject(id, id, 5)) },
			`SELECT COUNT(DISTINCT position) FROM projects WHERE id IN ('x', 'y')`},
		"columns": {func(s *Store, id string) error {
			return s.Statuses.Create(ctx, &workspace.Status{ID: id, ProjectID: "project-general", Name: id, Position: 9, Kind: workspace.StatusKindBacklog, CreatedAt: at, UpdatedAt: at})
		}, `SELECT COUNT(DISTINCT position) FROM statuses WHERE id IN ('x', 'y')`},
		"lanes": {func(s *Store, id string) error {
			return s.Categories.Create(ctx, newTestCategory(id, "project-general", id, 2))
		},
			`SELECT COUNT(DISTINCT position) FROM categories WHERE id IN ('x', 'y')`},
		"ticket types": {func(s *Store, id string) error {
			return s.TicketTypes.Create(ctx, &workspace.TicketType{ID: id, ProjectID: "project-general", Name: id, Position: 7, DoneChecklist: []string{}, CreatedAt: at, UpdatedAt: at})
		}, `SELECT COUNT(DISTINCT position) FROM ticket_types WHERE id IN ('x', 'y')`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			require.NoError(t, c.create(s, "x"))
			require.NoError(t, c.create(s, "y"))
			assert.Equal(t, 2, count(t, s.db, c.slots))
		})
	}
}
