package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

func TestMigration0166_EveryFolderStaysTopLevelAndNamesAreUniquePerParent(t *testing.T) {
	db := migrateBefore(t, "0166")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 0, 0);
INSERT INTO doc_folders (id, project_id, name, is_default, created_at, updated_at) VALUES
    ('f-clients', 'p-web', 'Clients', 0, 0, 0),
    ('f-drafts', 'p-web', 'Drafts', 0, 0, 0);
`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0166 and every later migration apply on top, as an upgrade would")
	s := New(db, testEncKey)
	ctx := t.Context()

	folders, err := s.Docs.ListFolders(ctx, "p-web")
	require.NoError(t, err)
	for _, f := range folders {
		assert.Empty(t, f.ParentID, "%s stays at the top level", f.Name)
	}
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-drafts-2", ProjectID: "p-web", ParentID: "f-clients", Name: "drafts"}),
		"a name taken at the top is free inside another folder")
	err = s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-drafts-3", ProjectID: "p-web", ParentID: "f-clients", Name: "DRAFTS"})
	require.ErrorIs(t, err, apperrs.ErrConflict, "siblings still can't share a name, ignoring case")
	err = s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-clients-2", ProjectID: "p-web", Name: "clients"})
	require.ErrorIs(t, err, apperrs.ErrConflict, "nor can two top-level folders")
}

func TestDocFolders_UpdateRefusesAParentInsideTheFolder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-a", ProjectID: "project-general", Name: "A"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-b", ProjectID: "project-general", ParentID: "f-a", Name: "B"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-c", ProjectID: "project-general", ParentID: "f-b", Name: "C"}))

	for _, parent := range []string{"f-a", "f-b", "f-c"} {
		err := s.Docs.UpdateFolder(ctx, &docs.Folder{ID: "f-a", ProjectID: "project-general", Name: "A", ParentID: parent})
		require.ErrorIs(t, err, apperrs.ErrInvalid, "inside %s", parent)
	}
	require.NoError(t, s.Docs.UpdateFolder(ctx, &docs.Folder{ID: "f-c", ProjectID: "project-general", Name: "C", ParentID: "f-a"}))
	got, err := s.Docs.GetFolder(ctx, "f-c")
	require.NoError(t, err)
	assert.Equal(t, "f-a", got.ParentID)
}

func TestDocFolders_DeleteTakesTheSubtreeAndItsRules(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-a", ProjectID: "project-general", Name: "A"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-b", ProjectID: "project-general", ParentID: "f-a", Name: "B"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-c", ProjectID: "project-general", ParentID: "f-b", Name: "C"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-keep", ProjectID: "project-general", ParentID: "f-a", Name: "Keep"}))
	d := newTestDoc("doc-deep")
	d.FolderID = "f-c"
	require.NoError(t, s.Docs.Create(ctx, d))
	mustCreateUser(t, s, "u-r", "ur")
	require.NoError(t, s.Access.Set(ctx, "folder", "f-c", "u-r", nil, permissions.SetOf(permissions.DocsRead)))

	subtree, err := s.Docs.FolderSubtree(ctx, "f-b")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"f-b", "f-c"}, subtree)

	require.NoError(t, s.Docs.DeleteFolder(ctx, "f-b", "f-a"))

	got, err := s.Docs.GetByID(ctx, "doc-deep")
	require.NoError(t, err)
	assert.Equal(t, "f-a", got.FolderID)
	for _, id := range []string{"f-b", "f-c"} {
		_, err := s.Docs.GetFolder(ctx, id)
		require.ErrorIs(t, err, apperrs.ErrNotFound, id)
	}
	_, err = s.Docs.GetFolder(ctx, "f-keep")
	require.NoError(t, err, "a sibling stays")
	rules, err := s.Access.ListByResource(ctx, "folder", "f-c")
	require.NoError(t, err)
	assert.Empty(t, rules, "an inner folder's rules go with it")
	require.ErrorIs(t, s.Docs.DeleteFolder(ctx, "f-b", "f-a"), apperrs.ErrNotFound)
}

// TestDocFolders_AFolderDeletedMeanwhileTakesNoDoc: whoever puts a doc in a folder read it before the write, and a delete that
// came between has moved the docs it found, so a later one would be in no folder.
func TestDocFolders_AFolderDeletedMeanwhileTakesNoDoc(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	main, err := s.Docs.DefaultFolder(ctx, "project-general")
	require.NoError(t, err)
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-gone", ProjectID: "project-general", Name: "Gone"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-drafts", ProjectID: "project-general", Name: "Drafts"}))
	for id, folder := range map[string]string{"doc-live": main.ID, "doc-trashed": main.ID, "doc-draft": "f-drafts"} {
		d := newTestDoc(id)
		d.FolderID = folder
		require.NoError(t, s.Docs.Create(ctx, d))
	}
	require.NoError(t, s.Docs.Trash(ctx, "doc-trashed", "user-1", time.Now()))
	require.NoError(t, s.Docs.DeleteFolder(ctx, "f-gone", main.ID))

	created := newTestDoc("doc-new")
	created.FolderID = "f-gone"
	require.ErrorIs(t, s.Docs.Create(ctx, created), apperrs.ErrInvalid, "a new doc")
	require.ErrorIs(t, s.Docs.SetDocFolder(ctx, "doc-live", "f-gone"), apperrs.ErrInvalid, "a moved doc")
	require.ErrorIs(t, s.Docs.RestoreFromTrash(ctx, "doc-trashed", "f-gone"), apperrs.ErrInvalid, "a restored doc")
	require.ErrorIs(t, s.Docs.DeleteFolder(ctx, "f-drafts", "f-gone"), apperrs.ErrInvalid, "the docs of another folder being deleted")
	for id, folder := range map[string]string{"doc-live": main.ID, "doc-draft": "f-drafts"} {
		got, err := s.Docs.GetByID(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, folder, got.FolderID, "%s stays where it was", id)
	}
}

func TestDocsRepo_FolderScope_NamesTheFoldersAroundIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-a", ProjectID: "project-general", Name: "A"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-b", ProjectID: "project-general", ParentID: "f-a", Name: "B"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-c", ProjectID: "project-general", ParentID: "f-b", Name: "C"}))

	scope, err := s.Docs.FolderScope(ctx, "f-c")
	require.NoError(t, err)
	assert.Equal(t, "project-general", scope.ProjectID)
	assert.Equal(t, "workspace-default", scope.WorkspaceID)
	assert.Equal(t, []string{"f-a", "f-b"}, scope.Folders, "outermost first")
	_, err = s.Docs.FolderScope(ctx, "nope")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestAccessRepo_NestedFolders: a doc's rules come with every folder above it, outermost first, and a folder's Deny
// turns the folders inside it until a nearer rule turns it back.
func TestAccessRepo_NestedFolders(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-r", WorkspaceID: "workspace-default", Name: "role-r", CreatedAt: now, UpdatedAt: now}))
	mustCreateUser(t, s, "u-r", "ur")
	require.NoError(t, s.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-r", WorkspaceID: "workspace-default", RoleID: "role-r", CreatedAt: now}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-a", ProjectID: "project-general", Name: "A"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-b", ProjectID: "project-general", ParentID: "f-a", Name: "B"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-c", ProjectID: "project-general", ParentID: "f-b", Name: "C"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-d", ProjectID: "project-general", ParentID: "f-c", Name: "D"}))
	d := newTestDoc("doc-deep")
	d.FolderID = "f-d"
	require.NoError(t, s.Docs.Create(ctx, d))
	read := permissions.SetOf(permissions.DocsRead)
	require.NoError(t, s.Access.SetRole(ctx, "folder", "f-a", "role-r", nil, read))
	require.NoError(t, s.Access.Set(ctx, "folder", "f-c", "u-r", read, nil))

	got, err := s.Access.DocRules(ctx, []string{"doc-deep"}, "u-r")
	require.NoError(t, err)
	require.Len(t, got["doc-deep"].Folders, 2)
	assert.Equal(t, "f-a", got["doc-deep"].Folders[0].Roles[0].ResourceID, "the outermost folder first")
	assert.Equal(t, "f-c", got["doc-deep"].Folders[1].Person.ResourceID)

	reach, err := s.Access.DocRuleTurns(ctx, "u-r", permissions.DocsRead, []string{"project-general"}, []string{"project-general"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"f-a", "f-b"}, reach.DeniedFolders, "A's Deny reaches B")
	assert.Empty(t, reach.AllowedFolders, "C's Allow only gives back what the project already gives")
	assert.Empty(t, reach.Denied)

	reach, err = s.Access.DocRuleTurns(ctx, "u-r", permissions.DocsRead, []string{"project-general"}, []string{}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"f-c", "f-d"}, reach.AllowedFolders, "C's Allow reaches D where the project reads nothing")
	assert.Empty(t, reach.DeniedFolders)
}

func TestDocFolders_PlacingChecksTheParentInsideTheWrite(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedProject(t, s, "p-other", "workspace-default", "OTH")
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-elsewhere", ProjectID: "p-other", Name: "Elsewhere"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-gone", ProjectID: "project-general", Name: "Gone"}))
	require.NoError(t, s.Docs.DeleteFolder(ctx, "f-gone", "folder-general-main"))

	err := s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-orphan", ProjectID: "project-general", ParentID: "f-gone", Name: "Orphan"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a parent deleted after the use-case looked")
	err = s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-across", ProjectID: "project-general", ParentID: "f-elsewhere", Name: "Across"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a parent in another project")
	_, err = s.Docs.GetFolder(ctx, "f-orphan")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestDocFolders_NestAtMostMaxFolderDepth(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	parent := ""
	for i := range docs.MaxFolderDepth {
		id := fmt.Sprintf("f-%02d", i)
		require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: id, ProjectID: "project-general", ParentID: parent, Name: id}))
		parent = id
	}
	err := s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-deeper", ProjectID: "project-general", ParentID: parent, Name: "Deeper"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "one past the deepest level")

	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-top", ProjectID: "project-general", Name: "Top"}))
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-top-inner", ProjectID: "project-general", ParentID: "f-top", Name: "Inner"}))
	err = s.Docs.UpdateFolder(ctx, &docs.Folder{ID: "f-top", ProjectID: "project-general", ParentID: fmt.Sprintf("f-%02d", docs.MaxFolderDepth-2), Name: "Top"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a move counts the folders inside the one moved")
	require.NoError(t, s.Docs.UpdateFolder(ctx, &docs.Folder{ID: "f-top", ProjectID: "project-general", ParentID: fmt.Sprintf("f-%02d", docs.MaxFolderDepth-3), Name: "Top"}))
}
