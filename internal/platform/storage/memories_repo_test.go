package storage

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newTestMemory(id, projectID string) *memories.Memory {
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	return &memories.Memory{
		ID: id, WorkspaceID: "workspace-default", ProjectID: projectID,
		Title: "Deploy quirks", WhenToUse: "use this if touching deploy config", Body: "Body", Version: 1,
		CreatedBy: "user-1", CreatedAt: now, UpdatedBy: "user-1", UpdatedAt: now, Publish: true,
	}
}

func TestMemoriesRepo_Create_GetByID_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	want := newTestMemory("mem-1", "project-general")
	require.NoError(t, s.Memories.Create(context.Background(), want, ""))

	got, err := s.Memories.GetByID(context.Background(), "mem-1")
	require.NoError(t, err)
	assert.Equal(t, want.ID, got.ID)
	assert.Equal(t, want.WorkspaceID, got.WorkspaceID)
	assert.Equal(t, want.ProjectID, got.ProjectID)
	assert.Equal(t, want.Title, got.Title)
	assert.Equal(t, want.WhenToUse, got.WhenToUse)
	assert.Equal(t, want.Body, got.Body)
	assert.False(t, got.AlwaysIncluded)
	assert.Equal(t, 1, got.Version)
	assert.Equal(t, want.CreatedBy, got.CreatedBy)
	assert.Equal(t, want.CreatedAt, got.CreatedAt)
	assert.Equal(t, want.UpdatedBy, got.UpdatedBy)
	assert.Equal(t, want.UpdatedAt, got.UpdatedAt)
}

func TestMemoriesRepo_Create_WritesVersion1(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	m := newTestMemory("mem-1", "project-general")
	require.NoError(t, s.Memories.Create(context.Background(), m, "mcp"))

	versions, err := s.Memories.ListVersionSummaries(context.Background(), "mem-1")
	require.NoError(t, err)
	require.Len(t, versions, 1)
	assert.Equal(t, 1, versions[0].Version)
	assert.Equal(t, m.Title, versions[0].Title)
	assert.Equal(t, []string{"user-1"}, versions[0].EditorIDs)
	assert.Equal(t, "mcp", versions[0].Via)
	assert.Nil(t, versions[0].WordsAdded, "the first version has nothing to be sized against")

	v, err := s.Memories.GetVersion(context.Background(), "mem-1", 1)
	require.NoError(t, err)
	assert.Equal(t, m.Body, v.Body)
	assert.Equal(t, "user-1", v.AuthorID)
}

func TestMemoriesRepo_ListByProject_IncludesTheSeededDefault(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	p := newTestProject("p-1", "Backend", 0)
	p.SeedMemories = []workspace.SeedMemory{{Title: "Finishing a ticket", WhenToUse: "Use at the end.", Body: "Move it.", AlwaysIncluded: true, Footer: true}}
	require.NoError(t, s.Projects.Create(context.Background(), p))
	require.NoError(t, s.Memories.Create(context.Background(), newTestMemory("mem-1", "p-1"), ""))

	got, err := s.Memories.ListByProject(context.Background(), "p-1")
	require.NoError(t, err)
	// One row seeded at project creation (ProjectsRepo.Create) plus the one this test just created.
	require.Len(t, got, 2)
	assert.Equal(t, "Finishing a ticket", got[0].Title)
	assert.True(t, got[0].AlwaysIncluded)
	assert.Equal(t, "mem-1", got[1].ID)
}

func TestMemoriesRepo_ListByWorkspace_OrdersByProjectThenCreatedAt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-1", "Backend", 0)))
	require.NoError(t, s.Projects.Create(context.Background(), newTestProject("p-2", "Frontend", 1)))
	require.NoError(t, s.Memories.Create(context.Background(), newTestMemory("mem-1", "p-1"), ""))
	require.NoError(t, s.Memories.Create(context.Background(), newTestMemory("mem-2", "p-2"), ""))

	got, err := s.Memories.ListByWorkspace(context.Background(), "workspace-default")
	require.NoError(t, err)
	// project-general's own seeded row plus the two created here; a project made without seeds starts with none.
	require.Len(t, got, 3)
}

func TestMemoriesRepo_Update_PersistsFieldsAndAppendsVersion(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	m := newTestMemory("mem-1", "project-general")
	require.NoError(t, s.Memories.Create(context.Background(), m, ""))

	m.Title = "Deploy quirks v2"
	m.WhenToUse = "updated hint"
	m.Body = "New body"
	m.AlwaysIncluded = true
	m.Footer = true
	m.Version = 2
	m.UpdatedBy = "user-2"
	m.UpdatedAt = m.UpdatedAt.Add(time.Hour)
	require.NoError(t, s.Memories.Update(context.Background(), m, "", 0, nil))

	got, err := s.Memories.GetByID(context.Background(), "mem-1")
	require.NoError(t, err)
	assert.Equal(t, "Deploy quirks v2", got.Title)
	assert.Equal(t, "updated hint", got.WhenToUse)
	assert.Equal(t, "New body", got.Body)
	assert.True(t, got.AlwaysIncluded)
	assert.True(t, got.Footer)
	assert.Equal(t, 2, got.Version)
	assert.Equal(t, "user-2", got.UpdatedBy)

	versions, err := s.Memories.ListVersionSummaries(context.Background(), "mem-1")
	require.NoError(t, err)
	require.Len(t, versions, 2)
	assert.Equal(t, 2, versions[0].Version) // newest first
	assert.Equal(t, []string{"user-2"}, versions[0].EditorIDs)
	assert.Equal(t, 1, versions[1].Version)
}

func TestMemoriesRepo_Update_TwoWritersFromTheSameRead_BothLand(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Memories.Create(t.Context(), newTestMemory("mem-1", "project-general"), ""))

	first, second := newTestMemory("mem-1", "project-general"), newTestMemory("mem-1", "project-general")
	first.Version, second.Version = 2, 2
	second.AlwaysIncluded = true
	require.NoError(t, s.Memories.Update(t.Context(), first, "", 0, nil))
	require.NoError(t, s.Memories.Update(t.Context(), second, "", 0, nil))

	got, err := s.Memories.GetByID(t.Context(), "mem-1")
	require.NoError(t, err)
	assert.True(t, got.AlwaysIncluded)
	assert.Equal(t, 3, got.Version)
	assert.Equal(t, 3, second.Version)
}

func TestMemoriesRepo_GetVersion(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	m := newTestMemory("mem-1", "project-general")
	require.NoError(t, s.Memories.Create(context.Background(), m, ""))

	v, err := s.Memories.GetVersion(context.Background(), "mem-1", 1)
	require.NoError(t, err)
	assert.Equal(t, m.Title, v.Title)
	assert.Equal(t, m.Body, v.Body)

	_, err = s.Memories.GetVersion(context.Background(), "mem-1", 2)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestMemoriesRepo_Delete_RemovesMemory(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Memories.Create(context.Background(), newTestMemory("mem-1", "project-general"), ""))
	require.NoError(t, s.Memories.Delete(context.Background(), "mem-1"))
	_, err := s.Memories.GetByID(context.Background(), "mem-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestMemoriesRepo_Delete_CascadesVersions(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Memories.Create(context.Background(), newTestMemory("mem-1", "project-general"), ""))
	require.NoError(t, s.Memories.Delete(context.Background(), "mem-1"))

	versions, err := s.Memories.ListVersionSummaries(context.Background(), "mem-1")
	require.NoError(t, err)
	assert.Empty(t, versions)
}

func TestProjectsRepo_Create_SeedsEachGivenMemoryWithItsFirstVersion(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	p := newTestProject("p-1", "Backend", 0)
	p.SeedMemories = []workspace.SeedMemory{{Title: "Finishing a ticket", WhenToUse: "Use at the end.", Body: "Move it.", AlwaysIncluded: true, Footer: true}}
	require.NoError(t, s.Projects.Create(context.Background(), p))

	got, err := s.Memories.ListByProject(context.Background(), "p-1")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Finishing a ticket", got[0].Title)
	assert.True(t, got[0].AlwaysIncluded)
	assert.True(t, got[0].Footer)
	assert.Equal(t, "workspace-default", got[0].WorkspaceID)
	assert.Equal(t, 1, got[0].Version)
	assert.NotEmpty(t, got[0].Body)

	versions, err := s.Memories.ListVersionSummaries(context.Background(), got[0].ID)
	require.NoError(t, err)
	require.Len(t, versions, 1)
}

func TestMemoriesRepo_GetByProjectKind_FindsTheInterviewAndRefusesASecond(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, err := s.Memories.GetByProjectKind(ctx, "project-general", memories.KindInterview)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	interview := newTestMemory("mem-interview", "project-general")
	interview.Kind = memories.KindInterview
	require.NoError(t, s.Memories.Create(ctx, interview, ""))
	got, err := s.Memories.GetByProjectKind(ctx, "project-general", memories.KindInterview)
	require.NoError(t, err)
	assert.Equal(t, "mem-interview", got.ID)
	assert.Equal(t, memories.KindInterview, got.Kind)

	second := newTestMemory("mem-interview-2", "project-general")
	second.Kind = memories.KindInterview
	require.ErrorIs(t, s.Memories.Create(ctx, second, ""), apperrs.ErrConflict)
	require.NoError(t, s.Memories.Create(ctx, newTestMemory("mem-plain", "project-general"), ""))
}

func TestMemoriesRepo_InterviewTemplate_SaveUpsertsAndReadsBack(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, err := s.Memories.GetInterviewTemplate(ctx, "workspace-default")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	at := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	require.NoError(t, s.Memories.SaveInterviewTemplate(ctx, &memories.InterviewTemplate{WorkspaceID: "workspace-default", Body: "## One", UpdatedBy: "user-1", UpdatedAt: at}))
	require.NoError(t, s.Memories.SaveInterviewTemplate(ctx, &memories.InterviewTemplate{WorkspaceID: "workspace-default", Body: "## Two", UpdatedBy: "user-2", UpdatedAt: at}))

	got, err := s.Memories.GetInterviewTemplate(ctx, "workspace-default")
	require.NoError(t, err)
	assert.Equal(t, "## Two", got.Body)
	assert.Equal(t, "user-2", got.UpdatedBy)
	assert.Equal(t, at, got.UpdatedAt)

	require.Error(t, s.Memories.SaveInterviewTemplate(ctx, &memories.InterviewTemplate{WorkspaceID: "no-such-workspace", Body: "x", UpdatedAt: at}))
}

// A never-published draft is left out: memory_list pages only what agents may read (ADR 0294).
func TestMemoriesRepo_PageByProject_CoversTheProjectOnceOldestFirst(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	seedProject(t, s, "p-other", "workspace-default", "OTH")
	want := []string{"memory-project-general-finishing"}
	for i := range 9 {
		m := newTestMemory(fmt.Sprintf("m-%d", i), "project-general")
		m.CreatedAt = m.CreatedAt.Add(time.Duration(i/3) * time.Second)
		m.Publish = i != 4
		require.NoError(t, s.Memories.Create(ctx, m, ""))
		if m.Publish {
			want = append(want, m.ID)
		}
	}
	require.NoError(t, s.Memories.Create(ctx, newTestMemory("elsewhere", "p-other"), ""))

	got := pageAll(t, 4, func(offset, limit int) ([]string, int) {
		ms, total, err := s.Memories.PageByProject(ctx, "project-general", paging.Window{Offset: offset, Limit: limit})
		require.NoError(t, err)
		ids := make([]string, len(ms))
		for i, m := range ms {
			ids[i] = m.ID
		}
		return ids, total
	})

	assert.Equal(t, want, got)
}

// A list shows no body, so long memories must cost it no more than short ones; whether a draft waits still counts a body
// that was changed, since it decides which version a reader is shown.
func TestMemoriesRepo_PageByProject_LeavesTheBodiesUnread(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, st := newCountedStore(t)
	long := strings.Repeat("roll back first ", 1000)
	for i, draft := range []func(*memories.Memory){nil, func(m *memories.Memory) { m.Body = long + "then look" }, func(m *memories.Memory) { m.Title = "Rollbacks" }} {
		m := newTestMemory(fmt.Sprintf("m-%d", i), "project-general")
		m.Body = long
		require.NoError(t, s.Memories.Create(ctx, m, ""))
		if draft != nil {
			draft(m)
			m.Publish = false
			require.NoError(t, s.Memories.Update(ctx, m, "", 0, nil))
		}
	}
	want := map[string]*memories.Memory{}
	for _, id := range []string{"m-0", "m-1", "m-2"} {
		m, err := s.Memories.GetByID(ctx, id)
		require.NoError(t, err)
		require.Equal(t, id != "m-0", m.UnpublishedChanges, id)
		m.Body, m.Published.Body = "", ""
		want[id] = m
	}

	st.Reset()
	got, _, err := s.Memories.PageByProject(ctx, "project-general", paging.Window{Limit: 10})
	read := st.Bytes()

	require.NoError(t, err)
	for _, m := range got {
		if want[m.ID] != nil {
			assert.Equal(t, want[m.ID], m)
			delete(want, m.ID)
		}
	}
	assert.Empty(t, want, "memories the page left out")
	assert.Less(t, read, int64(4000), "bytes read for three memories of 16 KB, twice each")
}

// TestMemoriesRepo_LastReadAt_IsTheNewestRunsRead: every read path carries when a run last read the memory, from any
// run, and nil for a memory none has read.
func TestMemoriesRepo_LastReadAt_IsTheNewestRunsRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	require.NoError(t, s.Memories.Create(ctx, newTestMemory("mem-read", "project-general"), ""))
	require.NoError(t, s.Memories.Create(ctx, newTestMemory("mem-unread", "project-general"), ""))
	first, second := time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC), time.Date(2026, 9, 18, 9, 0, 0, 0, time.UTC)
	for id, at := range map[string]time.Time{"tr-new": second, "tr-old": first} {
		tr := newTestTrail(id, at)
		tr.WorkspaceID, tr.ProjectID = "workspace-default", "project-general"
		require.NoError(t, s.PlayTrails.CreateTrail(ctx, tr))
		require.NoError(t, s.PlayTrails.RecordMemoryRead(ctx, id, "project-general", "mem-read", at))
	}

	byProject, err := s.Memories.ListByProject(ctx, "project-general")
	require.NoError(t, err)
	page, _, err := s.Memories.PageByProject(ctx, "project-general", paging.Window{Limit: 10})
	require.NoError(t, err)
	byWorkspace, err := s.Memories.ListByWorkspace(ctx, "workspace-default")
	require.NoError(t, err)
	one, err := s.Memories.GetByID(ctx, "mem-read")
	require.NoError(t, err)
	for name, list := range map[string][]*memories.Memory{"project": byProject, "page": page, "workspace": byWorkspace, "one": {one}} {
		last := map[string]*time.Time{}
		for _, m := range list {
			last[m.ID] = m.LastReadAt
		}
		require.NotNil(t, last["mem-read"], name)
		assert.Equal(t, second, *last["mem-read"], name)
		if name != "one" {
			assert.Nil(t, last["mem-unread"], name)
		}
	}
}
