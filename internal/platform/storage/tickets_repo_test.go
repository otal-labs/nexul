package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newTestTicket(id, docID string) *tickets.Ticket {
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	return &tickets.Ticket{
		ID: id, Title: "Fix storage", Body: "Write migrations", Status: tickets.StatusOpen,
		DocID: docID, ProjectID: "project-general", Developer: "oscar97", Tester: "lena", CreatedAt: now, UpdatedAt: now,
		Reporter: tickets.Reporter{Kind: tickets.ActorKindAutomation, AutomationID: "a-1", AutomationName: "Triage"},
	}
}

// inFirstColumn puts an open ticket in its own project's first column, since a ticket takes only a column of its project.
func inFirstColumn(t *testing.T, s *Store, tk *tickets.Ticket) *tickets.Ticket {
	t.Helper()
	if tk.Status != tickets.StatusOpen {
		return tk
	}
	first, err := s.Statuses.FirstStatus(t.Context(), tk.ProjectID)
	require.NoError(t, err)
	tk.Status = tickets.Status(first)
	return tk
}

func TestTicketsRepo_ListByKey_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	require.NoError(t, s.Projects.Create(context.Background(), &workspace.Project{
		ID: "p-erf", Name: "Engineering", Prefix: "ERF", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	want := newTestTicket("t-1", "doc-1")
	want.ProjectID = "p-erf"
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, want)))

	got, err := s.Tickets.ListByKey(context.Background(), "ERF", 1)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "t-1", got[0].Ticket.ID)
	assert.Equal(t, "Fix storage", got[0].Ticket.Title)
	assert.Equal(t, "workspace-default", got[0].WorkspaceID)
	assert.Equal(t, "default", got[0].WorkspaceSlug)
}

func TestTicketsRepo_ListByKey_NoMatchIsEmpty(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	got, err := s.Tickets.ListByKey(context.Background(), "ZZZ", 1)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestTicketsRepo_Create_DuplicateID_Conflict(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1")))
	err := s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1"))
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestTicketsRepo_Create_GetByID_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	want := newTestTicket("t-1", "doc-1")
	require.NoError(t, s.Tickets.Create(context.Background(), want))

	got, err := s.Tickets.GetByID(context.Background(), "t-1")
	require.NoError(t, err)
	assert.Equal(t, want.Title, got.Title)
	assert.Equal(t, tickets.StatusOpen, got.Status)
	assert.Equal(t, "doc-1", got.DocID)
	assert.Equal(t, "oscar97", got.Developer)
	assert.Equal(t, "lena", got.Tester)
	assert.Equal(t, want.Reporter, got.Reporter)
}

func TestTicketsRepo_UpdateDoc(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(t.Context(), newTestDoc("doc-1")))
	require.NoError(t, s.Docs.Create(t.Context(), newTestDoc("doc-2")))
	require.NoError(t, s.Tickets.Create(t.Context(), newTestTicket("t-1", "doc-1")))

	require.ErrorIs(t, s.Tickets.UpdateDoc(t.Context(), "missing", "doc-1", nil), apperrs.ErrNotFound)

	require.NoError(t, s.Tickets.UpdateDoc(t.Context(), "t-1", "doc-2", nil))
	got, err := s.Tickets.GetByID(t.Context(), "t-1")
	require.NoError(t, err)
	assert.Equal(t, "doc-2", got.DocID)

	require.NoError(t, s.Tickets.UpdateDoc(t.Context(), "t-1", "", nil))
	got, err = s.Tickets.GetByID(t.Context(), "t-1")
	require.NoError(t, err)
	assert.Empty(t, got.DocID)
	for _, docID := range []string{"doc-1", "doc-2"} {
		listed, err := s.Tickets.ListByDoc(t.Context(), docID)
		require.NoError(t, err)
		assert.Empty(t, listed, "a cleared source leaves the doc's ticket list")
	}
}

func TestTicketsRepo_UpdatePerson(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(ctx, newTestTicket("t-1", "doc-1")))
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-alice", "41", "alice"))
	require.NoError(t, err)

	require.NoError(t, s.Tickets.UpdatePerson(ctx, "t-1", tickets.RoleDeveloper, tickets.Person{ID: "u-alice", Login: "alice"}, nil))
	require.NoError(t, s.Tickets.UpdatePerson(ctx, "t-1", tickets.RoleTester, tickets.Person{Login: "sam"}, nil))
	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, tickets.Person{ID: "u-alice", Login: "alice"}, tickets.Person{ID: got.DeveloperID, Login: got.Developer})
	assert.Equal(t, tickets.Person{Login: "sam"}, tickets.Person{ID: got.TesterID, Login: got.Tester}, "a login nobody signed in with reads back as typed")
	assert.Equal(t, tickets.ActorKindAutomation, got.Reporter.Kind, "reporter is never touched by a people edit")

	_, _, err = s.Users.UpsertUser(ctx, newTestUser("u-alice", "41", "alice-renamed"))
	require.NoError(t, err)
	_, _, err = s.Users.UpsertUser(ctx, newTestUser("u-sam", "43", "Sam"))
	require.NoError(t, err)
	got, err = s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, tickets.Person{ID: "u-alice", Login: "alice-renamed"}, tickets.Person{ID: got.DeveloperID, Login: got.Developer}, "a renamed login stays the same person")
	assert.Equal(t, tickets.Person{ID: "u-sam", Login: "Sam"}, tickets.Person{ID: got.TesterID, Login: got.Tester}, "signing in claims the tickets that named the login")

	require.NoError(t, s.Tickets.UpdatePerson(ctx, "t-1", tickets.RoleTester, tickets.Person{}, nil))
	got, err = s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Empty(t, got.Tester+got.TesterID)
	require.ErrorIs(t, s.Tickets.UpdatePerson(ctx, "missing", tickets.RoleTester, tickets.Person{Login: "x"}, nil), apperrs.ErrNotFound)
}

func TestTicketsRepo_List_ReturnsAll(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-2", "doc-1")))

	got, err := s.Tickets.List(context.Background())
	require.NoError(t, err)
	assert.Len(t, got, 2)
}

func TestTicketsRepo_ListByDoc_ScopesToDoc(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-2")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-2", "doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-3", "doc-2")))

	got, err := s.Tickets.ListByDoc(context.Background(), "doc-1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "t-1", got[0].ID)
	assert.Equal(t, "t-2", got[1].ID)
}

func TestTicketsRepo_UpdateTicket_Persists(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1")))

	require.NoError(t, s.Tickets.UpdateTicket(context.Background(), "t-1", new("New title"), new("New body"), tickets.SaveGuard{}, nil, nil, nil))
	got, err := s.Tickets.GetByID(context.Background(), "t-1")
	require.NoError(t, err)
	assert.Equal(t, "New title", got.Title)
	assert.Equal(t, "New body", got.Body)
}

func TestTicketsRepo_UpdateStatus_Persists(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1")))

	require.NoError(t, s.Tickets.UpdateStatus(context.Background(), "t-1", tickets.StatusDone, nil, nil))
	got, err := s.Tickets.GetByID(context.Background(), "t-1")
	require.NoError(t, err)
	assert.Equal(t, tickets.StatusDone, got.Status)
	assert.Equal(t, 0, got.Position, "first ticket in the (done, uncategorized) pair")
}

// Regression: position is computed in Create's own transaction, not a pre-read, so concurrent creates can't collide.
func TestTicketsRepo_Create_ConcurrentIntoEmptyPairAssignsDistinctPositions(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = s.Tickets.Create(context.Background(), newTestTicket(fmt.Sprintf("t-%d", i), "doc-1"))
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err, "create %d", i)
	}

	got, err := s.Tickets.List(context.Background())
	require.NoError(t, err)
	require.Len(t, got, n)
	seen := map[int]bool{}
	for _, tk := range got {
		assert.False(t, seen[tk.Position], "position %d assigned to more than one ticket", tk.Position)
		seen[tk.Position] = true
	}
	assert.Len(t, seen, n, "all n positions are distinct")
}

// ADR 0004: ticket numbering is sequential per project, independent of any other project's tickets.
func TestTicketsRepo_Create_AssignsSequentialNumberPerProject(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("project-a", "A", 0)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("project-b", "B", 1)))

	a1 := newTestTicket("a-1", "doc-1")
	a1.ProjectID = "project-a"
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, a1)))

	b1 := newTestTicket("b-1", "doc-1")
	b1.ProjectID = "project-b"
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, b1)))

	a2 := newTestTicket("a-2", "doc-1")
	a2.ProjectID = "project-a"
	require.NoError(t, s.Tickets.Create(context.Background(), inFirstColumn(t, s, a2)))

	gotA1, err := s.Tickets.GetByID(context.Background(), "a-1")
	require.NoError(t, err)
	assert.Equal(t, 1, gotA1.Number)

	gotB1, err := s.Tickets.GetByID(context.Background(), "b-1")
	require.NoError(t, err)
	assert.Equal(t, 1, gotB1.Number, "project-b's first ticket is unaffected by project-a's count")

	gotA2, err := s.Tickets.GetByID(context.Background(), "a-2")
	require.NoError(t, err)
	assert.Equal(t, 2, gotA2.Number)
}

// Regression: number is computed inside Create's own transaction, like position, so concurrent creates can't collide.
func TestTicketsRepo_Create_ConcurrentIntoSameProjectAssignsDistinctNumbers(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("project-concurrent", "Concurrent", 0)))
	column := inFirstColumn(t, s, &tickets.Ticket{ProjectID: "project-concurrent", Status: tickets.StatusOpen}).Status

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tk := newTestTicket(fmt.Sprintf("num-%d", i), "doc-1")
			tk.ProjectID, tk.Status = "project-concurrent", column
			errs[i] = s.Tickets.Create(context.Background(), tk)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err, "create %d", i)
	}

	got, err := s.Tickets.List(context.Background())
	require.NoError(t, err)
	require.Len(t, got, n)
	seen := map[int]bool{}
	for _, tk := range got {
		assert.False(t, seen[tk.Number], "number %d assigned to more than one ticket", tk.Number)
		seen[tk.Number] = true
	}
	assert.Len(t, seen, n, "all n numbers are distinct")
}

func TestTicketsRepo_Delete_RemovesTicket(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), newTestTicket("t-1", "doc-1")))

	require.NoError(t, s.Tickets.Delete(context.Background(), "t-1", nil))
	_, err := s.Tickets.GetByID(context.Background(), "t-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestTicketsRepo_MoveTicket_KeepsANumberTheProjectNeverReached(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 12, 9, 0, 0, 0, time.UTC)
	for _, p := range []*workspace.Project{
		{ID: "p-erf", Name: "Engineering", Prefix: "ERF", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now},
		{ID: "p-oth", Name: "Other", Prefix: "OTH", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now},
	} {
		require.NoError(t, s.Projects.Create(ctx, p))
	}
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	for _, tk := range []struct{ id, project string }{{"t-1", "p-erf"}, {"t-2", "p-oth"}, {"t-3", "p-oth"}, {"t-4", "p-oth"}} {
		ticket := newTestTicket(tk.id, "doc-1")
		ticket.ProjectID = tk.project
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, ticket)))
	}
	number := func(id string) int {
		tk, err := s.Tickets.GetByID(ctx, id)
		require.NoError(t, err)
		return tk.Number
	}

	require.NoError(t, s.Projects.MoveTicket(ctx, "t-4", "p-erf"))
	assert.Equal(t, 3, number("t-4"), "a number above every one there stays")
	require.NoError(t, s.Projects.MoveTicket(ctx, "t-2", "p-erf"))
	assert.Equal(t, 4, number("t-2"), "ERF-1 is another ticket's, so it takes the next one")
	require.NoError(t, s.Projects.MoveTicket(ctx, "t-2", "p-erf"))
	assert.Equal(t, 4, number("t-2"), "a move to where it is changes nothing")
	got, err := s.Tickets.ListByKey(ctx, "ERF", 1)
	require.NoError(t, err)
	assert.Len(t, got, 1, "a key opens one ticket")
}

// TestTicketsRepo_Create_NeverGivesANumberTwice: a key is written into branches, pull requests and links that outlive its
// ticket, so the number of a deleted or moved-away ticket names no other one, whichever way the next one arrives.
func TestTicketsRepo_Create_NeverGivesANumberTwice(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedProject(t, s, "p-web", "workspace-default", "WEB")
	seedProject(t, s, "p-api", "workspace-default", "API")
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	number := func(id string) int {
		tk, err := s.Tickets.GetByID(ctx, id)
		require.NoError(t, err)
		return tk.Number
	}
	file := func(id, project string) int {
		tk := newTestTicket(id, "doc-1")
		tk.ProjectID = project
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, tk)))
		return number(id)
	}
	move := func(id, project string) int {
		require.NoError(t, s.Projects.MoveTicket(ctx, id, project))
		return number(id)
	}

	require.Equal(t, 1, file("web-1", "p-web"))
	require.Equal(t, 2, file("web-2", "p-web"))
	require.NoError(t, s.Tickets.Delete(ctx, "web-2", nil))
	assert.Equal(t, 3, file("web-3", "p-web"), "WEB-2 was deleted")

	require.Equal(t, 3, move("web-3", "p-api"))
	assert.Equal(t, 4, file("web-4", "p-web"), "WEB-3 moved away")
	assert.Equal(t, 4, file("api-4", "p-api"), "API-3 moved in")

	require.NoError(t, s.Tickets.Delete(ctx, "web-3", nil))
	require.NoError(t, s.Tickets.Delete(ctx, "web-1", nil))
	assert.Equal(t, 5, move("api-4", "p-web"), "WEB-4 is taken")
	require.Equal(t, 5, file("api-5", "p-api"))
	require.Equal(t, 6, file("api-6", "p-api"))
	require.NoError(t, s.Tickets.Delete(ctx, "web-4", nil))
	require.NoError(t, s.Tickets.Delete(ctx, "api-4", nil))
	assert.Equal(t, 6, move("api-5", "p-web"), "WEB-5 is free and was a deleted ticket's")

	require.NoError(t, s.Tickets.Delete(ctx, "api-6", nil))
	assert.Equal(t, 7, file("api-7", "p-api"), "a project left without tickets counts on")
}

func TestTicketsRepo_Lists_LoadLabelsWithoutBindingEveryTicketID(t *testing.T) {
	s, st := newCountedStore(t)
	ctx := t.Context()
	for i := range 40 {
		tk := newTestTicket(fmt.Sprintf("t-%02d", i), "")
		tk.CreatedAt = tk.CreatedAt.Add(time.Duration(i) * time.Minute)
		if i%2 == 0 {
			tk.Labels = []string{"ui", "bug"}
		}
		require.NoError(t, s.Tickets.Create(ctx, tk))
	}

	for name, list := range map[string]func() ([]*tickets.Ticket, error){
		"all":        func() ([]*tickets.Ticket, error) { return s.Tickets.List(ctx) },
		"by project": func() ([]*tickets.Ticket, error) { return s.Tickets.ListByProject(ctx, "project-general") },
	} {
		st.Reset()
		got, err := list()
		require.NoError(t, err, name)

		require.Len(t, got, 40, name)
		assert.Equal(t, []string{"bug", "ui"}, got[0].Labels, name)
		assert.Empty(t, got[1].Labels, name)
		assert.Equal(t, int64(2), st.Count(), "%s: the tickets, then their labels", name)
		assert.LessOrEqual(t, st.MaxArgs(), int64(1), "%s: values bound by one statement", name)
	}
}

func TestTicketsRepo_ListByProjectWithoutBody_ReturnsEmptyBodiesAndNeverSelectsTheColumn(t *testing.T) {
	s, st := newCountedStore(t)
	ctx := t.Context()
	full := newTestTicket("t-1", "")
	full.Body = "a long spec"
	full.Labels = []string{"ui"}
	require.NoError(t, s.Tickets.Create(ctx, full))

	st.Reset()
	got, err := s.Tickets.ListByProjectWithoutBody(ctx, "project-general")
	require.NoError(t, err)
	texts := st.Texts()

	want := *full
	want.Body = ""
	require.Len(t, got, 1)
	assert.Equal(t, want.Labels, got[0].Labels)
	assert.Equal(t, "lena", got[0].Tester)
	assert.Empty(t, got[0].Body)
	require.NotEmpty(t, texts)
	assert.NotContains(t, texts[0], "tickets.body", "the ticket read leaves the body column unread")
}

func TestTicketsRepo_ListOpenByProject_LeavesOutTheDoneColumnsAlone(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	ctx := t.Context()
	now := time.Now()
	for _, status := range []*workspace.Status{
		{ID: "st-doing", ProjectID: "project-general", Name: "Building", Position: 8, Kind: workspace.StatusKindProgress, CreatedAt: now, UpdatedAt: now},
		{ID: "st-shipped", ProjectID: "project-general", Name: "Shipped", Position: 9, Kind: workspace.StatusKindDone, CreatedAt: now, UpdatedAt: now},
		{ID: "st-dropped", ProjectID: "project-general", Name: "Dropped", Position: 10, Kind: workspace.StatusKindDone, CreatedAt: now, UpdatedAt: now},
	} {
		require.NoError(t, s.Statuses.Create(ctx, status))
	}
	for id, status := range map[string]tickets.Status{"t-doing": "st-doing", "t-shipped": "st-shipped", "t-dropped": "st-dropped"} {
		tk := newTestTicket(id, "")
		tk.Status, tk.Labels = status, []string{"ui"}
		require.NoError(t, s.Tickets.Create(ctx, tk))
	}

	st.Reset()
	open, err := s.Tickets.ListOpenByProject(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, int64(2), st.Count(), "the tickets, then their labels")
	all, err := s.Tickets.ListByProjectWithoutBody(ctx, "project-general")
	require.NoError(t, err)

	byID := map[string]*tickets.Ticket{}
	for _, tk := range all {
		byID[tk.ID] = tk
	}
	require.Len(t, byID, 3)
	var ids []string
	for _, tk := range open {
		ids = append(ids, tk.ID)
		assert.Equal(t, byID[tk.ID], tk, "an open ticket is the same in both lists")
	}
	assert.ElementsMatch(t, []string{"t-doing"}, ids)
}

// A list shows no body, so a long ticket must cost its page no more than a short one, and no other column may go missing
// with the body; a caller that asks for bodies, as crash intake does to match its fingerprint, still gets them.
func TestTicketsRepo_Page_ReadsBodiesOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	ctx := t.Context()
	body := strings.Repeat("steps to reproduce ", 1000)
	var full, listed []*tickets.Ticket
	for i := range 5 {
		tk := newTestTicket(fmt.Sprintf("t-%d", i), "")
		tk.Body, tk.Labels, tk.Priority, tk.DueOn = body, []string{"ui"}, tickets.PriorityHigh, "2026-10-01"
		require.NoError(t, s.Tickets.Create(ctx, tk))
		until := time.Now().Add(time.Hour)
		require.NoError(t, s.Tickets.TakeClaim(ctx, tk.ID, "c-"+tk.ID, tickets.Claim{By: "alice", Until: &until}, time.Now()))
		stored, err := s.Tickets.GetByID(ctx, tk.ID)
		require.NoError(t, err)
		require.Equal(t, body, stored.Body)
		bare := *stored
		bare.Body = ""
		full, listed = append(full, stored), append(listed, &bare)
	}
	page := func(f tickets.TicketFilter) ([]*tickets.Ticket, int64) {
		st.Reset()
		got, _, err := s.Tickets.Page(ctx, f, tickets.TicketScope{All: true}, paging.Window{Limit: 10})
		read := st.Bytes()
		require.NoError(t, err)
		return got, read
	}

	got, read := page(tickets.TicketFilter{ProjectID: "project-general"})
	assert.Equal(t, listed, got)
	assert.Less(t, read, int64(5*1000), "bytes read for five tickets of 19 KB each")

	got, _ = page(tickets.TicketFilter{ProjectID: "project-general", WithBody: true})
	assert.Equal(t, full, got)
}

// positionMoved is the event a reorder of id publishes, one per call.
func positionMoved(id string) func(tickets.Cell) eventbus.OutboxEvent {
	return func(at tickets.Cell) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: ids.New(), Topic: tickets.TopicPositionChanged, Payload: tickets.PositionChangedEvent{TicketID: id, ProjectID: at.ProjectID, Status: at.Status, CategoryID: at.CategoryID, Position: at.Position, Revision: at.Revision, Order: &at.Order}}
	}
}

// A ticket that changed column since the caller read it is announced where the write found it, and a refused write announces nothing.
func TestTicketsRepo_SetPosition_PublishesThePlaceTheWriteFound(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Projects.Create(ctx, newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Categories.Create(ctx, newTestCategory("c-1", "p-1", "Sprint 1", 0)))
	created := inFirstColumn(t, s, &tickets.Ticket{ID: "t-1", ProjectID: "p-1", Title: "Login", Status: "open", CategoryID: "c-1", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	require.NoError(t, s.Tickets.Create(ctx, created))
	require.ErrorIs(t, s.Tickets.SetPosition(ctx, "gone", 1, time.Now(), positionMoved("gone")), apperrs.ErrNotFound)
	require.NoError(t, s.Tickets.SetPosition(ctx, "t-1", 3, time.Now(), positionMoved("t-1")))

	var payloads []string
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM outbox WHERE topic = ?`, tickets.TopicPositionChanged)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	for rows.Next() {
		var p string
		require.NoError(t, rows.Scan(&p))
		payloads = append(payloads, p)
	}
	require.NoError(t, rows.Err())
	require.Len(t, payloads, 1)
	var got tickets.PositionChangedEvent
	require.NoError(t, json.Unmarshal([]byte(payloads[0]), &got))
	stored, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, tickets.Cell{ProjectID: "p-1", Status: created.Status, CategoryID: "c-1", Revision: stored.Revision},
		tickets.Cell{ProjectID: got.ProjectID, Status: got.Status, CategoryID: got.CategoryID, Revision: got.Revision})
}

// Two people reorder one column from the same view; the web sends one position call per card, so their calls interleave.
func TestTicketsRepo_SetPosition_InterleavedReordersKeepPositionsUnique(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"a", "b", "c"} {
		require.NoError(t, s.Tickets.Create(ctx, newTestTicket(id, "")))
	}
	// alice drags c to the top (c→0, a→1, b→2); bob drags a to the bottom (b→0, c→1, a→2).
	calls := []struct {
		id  string
		pos int
	}{{"c", 0}, {"b", 0}, {"a", 1}, {"c", 1}, {"b", 2}, {"a", 2}}
	for _, c := range calls {
		require.NoError(t, s.Tickets.SetPosition(ctx, c.id, c.pos, time.Now(), positionMoved(c.id)))
	}
	seen := map[int]string{}
	for _, id := range []string{"a", "b", "c"} {
		got, err := s.Tickets.GetByID(ctx, id)
		require.NoError(t, err)
		require.Empty(t, seen[got.Position], "%s and %s share position %d", id, seen[got.Position], got.Position)
		seen[got.Position] = id
	}
}

// Two people drag different cards of one column from the same view: both cards end where they were dropped.
func TestTicketsRepo_SetNeighbours_KeepsBothOfTwoDrags(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		positions map[string]int
		drags     map[string]tickets.Neighbours
		order     []string
		want      string
	}{
		{"one to the top, one to the bottom", nil, map[string]tickets.Neighbours{"d": {Before: "a"}, "a": {After: "d"}}, []string{"d", "a"}, "d a b c"},
		{"two apart", nil, map[string]tickets.Neighbours{"c": {Before: "a"}, "b": {After: "d"}}, []string{"c", "b"}, "c a d b"},
		{"the same two, the other first", nil, map[string]tickets.Neighbours{"c": {Before: "a"}, "b": {After: "d"}}, []string{"b", "c"}, "c a d b"},
		{"the card above is gone", nil, map[string]tickets.Neighbours{"d": {After: "gone", Before: "b"}}, []string{"d"}, "a d b c"},
		{"both are gone", nil, map[string]tickets.Neighbours{"a": {After: "gone", Before: "gone too"}}, []string{"a"}, "b c d a"},
		{"cards that share a place", map[string]int{"a": 1, "b": 1, "c": 1, "d": 9}, map[string]tickets.Neighbours{"d": {After: "a", Before: "b"}}, []string{"d"}, "a d b c"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			for i, id := range []string{"a", "b", "c", "d"} {
				tk := newTestTicket(id, "")
				tk.CreatedAt = time.Unix(int64(1_800_000_000+i), 0)
				require.NoError(t, s.Tickets.Create(t.Context(), tk))
			}
			for id, at := range tt.positions {
				_, err := s.db.Exec(`UPDATE tickets SET position = ? WHERE id = ?`, at, id)
				require.NoError(t, err)
			}
			for _, id := range tt.order {
				require.NoError(t, s.Tickets.SetNeighbours(t.Context(), id, tt.drags[id], time.Now(), positionMoved(id)))
			}
			var got string
			require.NoError(t, s.db.QueryRow(`SELECT group_concat(id, ' ' ORDER BY position, created_at) FROM tickets`).Scan(&got))
			assert.Equal(t, tt.want, got)
		})
	}
}

// A drop once moved every card below it, thousands in a long column, and held up every other write while they were indexed.
func TestTicketsRepo_SetNeighbours_MovesOnlyTheCardsUpToTheNextGap(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	const cards = 40
	card := func(i int) string { return fmt.Sprintf("t-%02d", i) }
	for i := range cards {
		require.NoError(t, s.Tickets.Create(t.Context(), newTestTicket(card(i), "")))
	}
	_, err := s.db.Exec(`UPDATE tickets SET position = CASE WHEN position > 12 THEN position + 1 ELSE position END`)
	require.NoError(t, err)
	order := func() (ids, places []string) {
		rows, err := s.db.Query(`SELECT id, id || '@' || position FROM tickets ORDER BY position, id`)
		require.NoError(t, err)
		defer func() { require.NoError(t, rows.Close()) }()
		for rows.Next() {
			var id, place string
			require.NoError(t, rows.Scan(&id, &place))
			ids, places = append(ids, id), append(places, place)
		}
		require.NoError(t, rows.Err())
		return ids, places
	}
	ids, before := order()
	require.NoError(t, s.Tickets.SetNeighbours(t.Context(), card(39), tickets.Neighbours{After: card(9), Before: card(10)}, time.Now(), positionMoved(card(39))))
	moved, after := order()
	assert.Equal(t, slices.Insert(slices.Clone(ids[:cards-1]), 10, card(39)), moved)
	kept := slices.DeleteFunc(slices.Clone(after), func(place string) bool { return !slices.Contains(before, place) })
	assert.Len(t, kept, cards-4, "the dragged card and the three between its slot and the gap")
}

// TestTicketsRepo_Create_FromAMessage_IsOneWriteWithItsLink: a second ticket from the message, or one from a deleted
// message, leaves no row, no history and no event behind, so none exists whose text isn't marked by its link.
func TestTicketsRepo_Create_FromAMessage_IsOneWriteWithItsLink(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	at := time.Unix(1_800_000_000, 0).UTC()
	_, err := s.db.Exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'channel', 'crashes', 'alice', 1, 1)`)
	require.NoError(t, err)
	for _, id := range []string{"m-1", "m-gone"} {
		require.NoError(t, s.Chat.CreateMessage(ctx, &chat.Message{ID: id, ConversationID: "c-1", AuthorID: "b-1", AuthorKind: chat.AuthorBot, Body: "SIGSEGV", Mentions: []chat.Mention{}, CreatedAt: at, UpdatedAt: at}))
	}
	_, err = s.db.Exec(`UPDATE messages SET deleted_at = created_at WHERE id = 'm-gone'`)
	require.NoError(t, err)
	create := func(id, message string) error {
		tk := inFirstColumn(t, s, newTestTicket(id, ""))
		tk.FromMessage = message
		return s.Tickets.Create(ctx, tk, eventbus.OutboxEvent{ID: "ev-" + id, Topic: tickets.TopicCreated})
	}

	require.NoError(t, create("t-1", "m-1"))
	require.ErrorIs(t, create("t-2", "m-1"), apperrs.ErrConflict)
	require.ErrorIs(t, create("t-3", "m-gone"), apperrs.ErrConflict)
	m, err := s.Chat.GetMessage(ctx, "m-1")
	require.NoError(t, err)
	assert.Equal(t, "t-1", m.TicketID)
	var left int
	require.NoError(t, s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM tickets) + (SELECT COUNT(*) FROM outbox WHERE topic = 'ticket.created')`).Scan(&left))
	assert.Equal(t, 2, left, "one ticket and its one event")
}
