package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ workspace.Repo = (*ProjectsRepo)(nil)

type ProjectsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *ProjectsRepo) Create(ctx context.Context, p *workspace.Project, evts ...eventbus.OutboxEvent) error {
	steps, envKeys, err := setupJSON(p)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.CreateProject(ctx, sqlcgen.CreateProjectParams{
			ID: p.ID, Name: p.Name, Prefix: p.Prefix, Position: int64(p.Position),
			WorkspaceID: p.WorkspaceID, Icon: string(p.Icon), SetupFinished: boolToInt(p.Setup.Finished), SetupSteps: steps, SetupStackID: p.Setup.StackID, SetupEnvKeys: envKeys,
			CreatedAt: p.CreatedAt.Unix(), UpdatedAt: p.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert project %s: %w", p.ID, classifyWriteErr(err))
		}
		if err := listCreator(ctx, q, p); err != nil {
			return err
		}
		types := p.SeedTicketTypes
		if len(types) == 0 {
			types = workspace.DefaultTicketTypes
		}
		if err := seedProjectDefaults(ctx, q, p.WorkspaceID, p.ID, types, p.SeedMemories, p.CreatedAt.Unix()); err != nil {
			return err
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// creatorGrant is what a project's creator holds on it by name: being in it, and managing who else is.
var creatorGrant = permissions.SetOf(permissions.ProjectsOpen, permissions.ProjectsAccess)

// listCreator lets p's creator into it by name, and each role they hold but the Owner role, which is in every project.
func listCreator(ctx context.Context, q *sqlcgen.Queries, p *workspace.Project) error {
	if p.CreatorID == "" {
		return nil
	}
	at := p.CreatedAt.Unix()
	if _, err := q.UpsertOverwrite(ctx, sqlcgen.UpsertOverwriteParams{
		ResourceType: "project", ResourceID: p.ID, UserID: nullString(p.CreatorID), Allow: setJSON(creatorGrant), Deny: setJSON(nil), Now: at,
	}); err != nil {
		return fmt.Errorf("list creator %s in project %s: %w", p.CreatorID, p.ID, classifyWriteErr(err))
	}
	if err := q.InsertProjectCreatorRoleRules(ctx, sqlcgen.InsertProjectCreatorRoleRulesParams{
		ProjectID: p.ID, Now: at, UserID: p.CreatorID, WorkspaceID: p.WorkspaceID,
	}); err != nil {
		return fmt.Errorf("list the roles of %s in project %s: %w", p.CreatorID, p.ID, err)
	}
	return nil
}

// seedProjectDefaults inserts defaults in the same transaction as the project, so a board is always usable and a
// new doc always has its default folder to land in, and the project starts with the instance's default memories.
func seedProjectDefaults(ctx context.Context, q *sqlcgen.Queries, workspaceID, projectID string, types []workspace.TicketType, seeds []workspace.SeedMemory, at int64) error {
	statuses := []struct {
		name string
		kind string
	}{
		{"Backlog", "backlog"},
		{"In progress", "progress"},
		{"In review", "review"},
		{"Testing", "testing"},
		{"Done", "done"},
	}
	for i, st := range statuses {
		if err := q.SeedProjectStatus(ctx, sqlcgen.SeedProjectStatusParams{
			ID: uuid.NewString(), ProjectID: projectID, Name: st.name, Position: int64(i), Kind: st.kind, CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			return fmt.Errorf("seed status %q for project %s: %w", st.name, projectID, err)
		}
	}
	for i, tt := range types {
		if err := q.SeedProjectTicketType(ctx, sqlcgen.SeedProjectTicketTypeParams{
			ID: uuid.NewString(), ProjectID: projectID, Name: tt.Name, Position: int64(i),
			BodyTemplate: tt.BodyTemplate, CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			return fmt.Errorf("seed ticket type %q for project %s: %w", tt.Name, projectID, err)
		}
	}
	created := time.Unix(at, 0).UTC()
	if err := insertDocFolder(ctx, q, &docs.Folder{
		ID: uuid.NewString(), ProjectID: projectID, Name: mainFolderName, IsDefault: true, CreatedAt: created, UpdatedAt: created,
	}); err != nil {
		return fmt.Errorf("seed default doc folder for project %s: %w", projectID, err)
	}
	for _, m := range seeds {
		if err := seedMemory(ctx, q, workspaceID, projectID, m, at); err != nil {
			return fmt.Errorf("seed memory %q for project %s: %w", m.Title, projectID, err)
		}
	}
	return nil
}

// seedMemory writes one of a new project's memories at version 1, published, with its history row; no author, since no user wrote it.
func seedMemory(ctx context.Context, q *sqlcgen.Queries, workspaceID, projectID string, m workspace.SeedMemory, at int64) error {
	id := ids.New()
	if err := q.CreateMemory(ctx, sqlcgen.CreateMemoryParams{
		ID: id, WorkspaceID: workspaceID, ProjectID: sql.NullString{String: projectID, Valid: true},
		Title: m.Title, WhenToUse: m.WhenToUse, Body: m.Body,
		AlwaysIncluded: boolToInt(m.AlwaysIncluded), Footer: boolToInt(m.Footer), Version: 1, CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		return err
	}
	// A project's starting memories are the instance's own text, so agents read them from the start (ADR 0294).
	if _, err := q.PublishMemory(ctx, sqlcgen.PublishMemoryParams{PublishedAt: at, ID: id}); err != nil {
		return err
	}
	return q.InsertMemoryVersion(ctx, sqlcgen.InsertMemoryVersionParams{
		ID: uuid.NewString(), MemoryID: id, Version: 1, Title: m.Title, WhenToUse: m.WhenToUse,
		Body: m.Body, AlwaysIncluded: boolToInt(m.AlwaysIncluded), EditorIds: "[]", CreatedAt: at,
	})
}

func (r *ProjectsRepo) Get(ctx context.Context, id string) (*workspace.Project, error) {
	row, err := r.q.GetProject(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get project %s: %w", id, notFoundIfNoRows(err))
	}
	return toProject(row)
}

// List returns a workspace's projects ordered by position; a project always nests under exactly one workspace.
func (r *ProjectsRepo) List(ctx context.Context, workspaceID string) ([]*workspace.Project, error) {
	rows, err := r.q.ListProjectsByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return toProjects(rows)
}

// IDsByWorkspace returns the ids of each of workspaceIDs' projects in List's order, in one read; every workspace has an entry.
func (r *ProjectsRepo) IDsByWorkspace(ctx context.Context, workspaceIDs []string) (map[string][]string, error) {
	rows, err := r.q.ListProjectIDsByWorkspaces(ctx, idsJSON(workspaceIDs))
	if err != nil {
		return nil, fmt.Errorf("list the projects of %d workspaces: %w", len(workspaceIDs), err)
	}
	out := make(map[string][]string, len(workspaceIDs))
	for _, id := range workspaceIDs {
		out[id] = []string{}
	}
	for _, row := range rows {
		out[row.WorkspaceID] = append(out[row.WorkspaceID], row.ID)
	}
	return out, nil
}

// ListByPrefix returns the projects with this prefix in every workspace; a prefix is unique only within one.
func (r *ProjectsRepo) ListByPrefix(ctx context.Context, prefix string) ([]*workspace.Project, error) {
	rows, err := r.q.ListProjectsByPrefix(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("list projects with prefix %s: %w", prefix, err)
	}
	return toProjects(rows)
}

func (r *ProjectsRepo) Update(ctx context.Context, id string, change workspace.ChangeOf[workspace.Project]) (*workspace.Project, error) {
	var p *workspace.Project
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetProject(ctx, id)
		if err != nil {
			return fmt.Errorf("update project %s: %w", id, notFoundIfNoRows(err))
		}
		if p, err = toProject(row); err != nil {
			return err
		}
		evts, err := change(p)
		if err != nil {
			return err
		}
		if _, err := q.UpdateProject(ctx, sqlcgen.UpdateProjectParams{
			Name: p.Name, Prefix: p.Prefix, Icon: string(p.Icon), TestsLocation: string(p.TestsLocation), UpdatedAt: p.UpdatedAt.Unix(), ID: id,
		}); err != nil {
			return fmt.Errorf("update project %s: %w", id, classifyWriteErr(err))
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (r *ProjectsRepo) SaveSetup(ctx context.Context, id string, apply func(*workspace.Project) []eventbus.OutboxEvent) (*workspace.Project, error) {
	var p *workspace.Project
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetProject(ctx, id)
		if err != nil {
			return fmt.Errorf("get setup of project %s: %w", id, notFoundIfNoRows(err))
		}
		p, err = toProject(row)
		if err != nil {
			return err
		}
		evts := apply(p)
		if len(evts) == 0 {
			return nil
		}
		steps, envKeys, err := setupJSON(p)
		if err != nil {
			return err
		}
		_, err = q.UpdateProjectSetup(ctx, sqlcgen.UpdateProjectSetupParams{
			SetupFinished: boolToInt(p.Setup.Finished), SetupSteps: steps, SetupStackID: p.Setup.StackID, SetupEnvKeys: envKeys, UpdatedAt: p.UpdatedAt.Unix(), ID: p.ID,
		})
		if err != nil {
			return fmt.Errorf("save setup of project %s: %w", p.ID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (r *ProjectsRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DeleteProjectFolderRules(ctx, id); err != nil {
			return fmt.Errorf("delete the folder rules of project %s: %w", id, err)
		}
		n, err := q.DeleteProject(ctx, id)
		if err := affectedOne(n, err, "delete project %s", id); err != nil {
			return err
		}
		if err := q.DeleteOverwritesByResource(ctx, sqlcgen.DeleteOverwritesByResourceParams{ResourceType: projectResourceType, ResourceID: id}); err != nil {
			return fmt.Errorf("delete access to project %s: %w", id, err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Reorder assigns each project's position by its index in ids, in one transaction so a reorder is atomic.
func (r *ProjectsRepo) Reorder(ctx context.Context, ids []string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for i, id := range ids {
			if err := q.ReorderProjectPosition(ctx, sqlcgen.ReorderProjectPositionParams{
				Position: int64(i), UpdatedAt: time.Now().Unix(), ID: id,
			}); err != nil {
				return fmt.Errorf("reorder project %s: %w", id, err)
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

func (r *ProjectsRepo) CountTickets(ctx context.Context, projectID string) (int, error) {
	return r.count(ctx, projectID, "tickets")
}

func (r *ProjectsRepo) CountRepos(ctx context.Context, projectID string) (int, error) {
	return r.count(ctx, projectID, "project_repos")
}

// CountServices reports how many deploy stacks a project owns; deletion must be blocked while any exist.
// Counts the "stacks" table; the "services" table holds observed containers, which have no project_id of their own.
func (r *ProjectsRepo) CountServices(ctx context.Context, projectID string) (int, error) {
	return r.count(ctx, projectID, "stacks")
}

// CountDocs counts archived docs too: a doc's project_id has no cascade, so any doc blocks the delete.
func (r *ProjectsRepo) CountDocs(ctx context.Context, projectID string) (int, error) {
	return r.count(ctx, projectID, "docs")
}

// CountTicketUsage groups the project's tickets by status, category, type and label in four indexed reads.
func (r *ProjectsRepo) CountTicketUsage(ctx context.Context, projectID string) (workspace.TicketUsage, error) {
	byStatus, err := r.q.CountProjectTicketsByStatus(ctx, nullString(projectID))
	if err != nil {
		return workspace.TicketUsage{}, fmt.Errorf("count tickets by status for project %s: %w", projectID, err)
	}
	byCategory, err := r.q.CountProjectTicketsByCategory(ctx, nullString(projectID))
	if err != nil {
		return workspace.TicketUsage{}, fmt.Errorf("count tickets by category for project %s: %w", projectID, err)
	}
	byType, err := r.q.CountProjectTicketsByType(ctx, nullString(projectID))
	if err != nil {
		return workspace.TicketUsage{}, fmt.Errorf("count tickets by type for project %s: %w", projectID, err)
	}
	byLabel, err := r.q.CountProjectTicketsByLabel(ctx, nullString(projectID))
	if err != nil {
		return workspace.TicketUsage{}, fmt.Errorf("count tickets by label for project %s: %w", projectID, err)
	}
	return workspace.TicketUsage{
		ByStatus:       usageMap(byStatus, func(r sqlcgen.CountProjectTicketsByStatusRow) (string, int64) { return r.Name, r.N }),
		ByCategory:     usageMap(byCategory, func(r sqlcgen.CountProjectTicketsByCategoryRow) (string, int64) { return r.Name, r.N }),
		DoneByCategory: usageMap(byCategory, func(r sqlcgen.CountProjectTicketsByCategoryRow) (string, int64) { return r.Name, r.Done }),
		ByType:         usageMap(byType, func(r sqlcgen.CountProjectTicketsByTypeRow) (string, int64) { return r.Name, r.N }),
		ByLabel:        usageMap(byLabel, func(r sqlcgen.CountProjectTicketsByLabelRow) (string, int64) { return r.Name, r.N }),
	}, nil
}

func usageMap[R any](rows []R, pair func(R) (string, int64)) map[string]int {
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		k, n := pair(row)
		out[k] = int(n)
	}
	return out
}

func (r *ProjectsRepo) ProjectForStack(ctx context.Context, stackID string) (string, error) {
	row, err := r.q.GetStack(ctx, stackID)
	if err != nil {
		return "", notFoundIfNoRows(err)
	}
	return row.ProjectID.String, nil
}

func (r *ProjectsRepo) count(ctx context.Context, projectID, table string) (int, error) {
	var n int
	// hand-written: sqlc cannot express a table name chosen at runtime
	if err := r.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE project_id = ?`, table), projectID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count %s for project %s: %w", table, projectID, err)
	}
	return n, nil
}

func (r *ProjectsRepo) AddRepo(ctx context.Context, projectID string, ref workspace.RepoRef, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// The primary key is case-sensitive and the git host is not, so a twin in another case is the same repository.
		_, err := q.GetProjectRepoByOwnerAndName(ctx, sqlcgen.GetProjectRepoByOwnerAndNameParams{Owner: ref.Owner, Name: ref.Name})
		if err == nil {
			return fmt.Errorf("add repo %s/%s to project %s: %w", ref.Owner, ref.Name, projectID, apperrs.ErrConflict)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("add repo %s/%s to project %s: %w", ref.Owner, ref.Name, projectID, err)
		}
		row := sqlcgen.AddProjectRepoParams{
			ProjectID: projectID, Owner: ref.Owner, Name: ref.Name, FullName: ref.FullName,
			ConnectorID: ref.ConnectorID, Role: string(ref.Role), GithubID: ref.GitHubID, AddedAt: time.Now().Unix(),
		}
		if _, host := repohost.Split(ref.Owner); host != "" {
			row.GitHost, row.GithubID, row.HostRepoID, row.HookVersion = host, 0, ref.GitHubID, ref.HookVersion
		}
		err = q.AddProjectRepo(ctx, row)
		if err != nil {
			return fmt.Errorf("add repo %s/%s to project %s: %w", ref.Owner, ref.Name, projectID, classifyWriteErr(err))
		}
		return enqueueWorkspaceOutbox(ctx, tx, events)
	})
}

func (r *ProjectsRepo) RemoveRepo(ctx context.Context, owner, name string, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RemoveProjectRepo(ctx, sqlcgen.RemoveProjectRepoParams{Owner: owner, Name: name})
		if err := affectedOne(n, err, "remove repo %s/%s", owner, name); err != nil {
			return err
		}
		return enqueueWorkspaceOutbox(ctx, tx, events)
	})
}

func (r *ProjectsRepo) ListRepos(ctx context.Context, projectID string) ([]workspace.RepoRef, error) {
	rows, err := r.q.ListProjectRepos(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list repos for project %s: %w", projectID, err)
	}
	var out []workspace.RepoRef
	for _, row := range rows {
		out = append(out, workspace.RepoRef{Owner: row.Owner, Name: row.Name, FullName: row.FullName, ConnectorID: row.ConnectorID, Role: workspace.RepoRole(row.Role)})
	}
	return out, nil
}

// ListAllRepos lists every repository attached to any project.
func (r *ProjectsRepo) ListAllRepos(ctx context.Context) ([]workspace.RepoRef, error) {
	rows, err := r.q.ListAllProjectRepos(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all project repos: %w", err)
	}
	out := make([]workspace.RepoRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, workspace.RepoRef{Owner: row.Owner, Name: row.Name, FullName: row.FullName, ConnectorID: row.ConnectorID, Role: workspace.RepoRole(row.Role)})
	}
	return out, nil
}

// GetRepoByFullName reverse-looks-up the RepoRef linked under owner/name, across all projects, for the git router.
func (r *ProjectsRepo) GetRepoByFullName(ctx context.Context, owner, name string) (workspace.RepoRef, error) {
	row, err := r.q.GetProjectRepoByOwnerAndName(ctx, sqlcgen.GetProjectRepoByOwnerAndNameParams{Owner: owner, Name: name})
	if err != nil {
		return workspace.RepoRef{}, fmt.Errorf("get repo %s/%s: %w", owner, name, notFoundIfNoRows(err))
	}
	return workspace.RepoRef{ProjectID: row.ProjectID, Owner: row.Owner, Name: row.Name, FullName: row.FullName, ConnectorID: row.ConnectorID, Role: workspace.RepoRole(row.Role), GitHubID: cmp.Or(row.GithubID, row.HostRepoID), HookVersion: row.HookVersion}, nil
}

// GetRepoOnHost finds the attachment of a connected host's repository id, whatever it is called now.
func (r *ProjectsRepo) GetRepoOnHost(ctx context.Context, host string, id int64) (workspace.RepoRef, error) {
	row, err := r.q.GetProjectRepoOnHost(ctx, sqlcgen.GetProjectRepoOnHostParams{GitHost: host, HostRepoID: id})
	if err != nil {
		return workspace.RepoRef{}, fmt.Errorf("get repo %d on %s: %w", id, host, notFoundIfNoRows(err))
	}
	return workspace.RepoRef{ProjectID: row.ProjectID, Owner: row.Owner, Name: row.Name, FullName: row.FullName, ConnectorID: row.ConnectorID, Role: workspace.RepoRole(row.Role), GitHubID: id, HookVersion: row.HookVersion}, nil
}

// GetRepoByGitHubID finds the attachment of the git host's repository id, whatever it is called now.
func (r *ProjectsRepo) GetRepoByGitHubID(ctx context.Context, id int64) (workspace.RepoRef, error) {
	row, err := r.q.GetProjectRepoByGitHubID(ctx, id)
	if err != nil {
		return workspace.RepoRef{}, fmt.Errorf("get repo with github id %d: %w", id, notFoundIfNoRows(err))
	}
	return workspace.RepoRef{ProjectID: row.ProjectID, Owner: row.Owner, Name: row.Name, FullName: row.FullName, ConnectorID: row.ConnectorID, Role: workspace.RepoRole(row.Role), GitHubID: id}, nil
}

// FillRepoGitHubID records the git host's id on the attachment of owner/name, when it has none yet.
func (r *ProjectsRepo) FillRepoGitHubID(ctx context.Context, owner, name string, id int64) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).FillProjectRepoGitHubID(ctx, sqlcgen.FillProjectRepoGitHubIDParams{GithubID: id, Owner: owner, Name: name})
		if err != nil {
			return fmt.Errorf("fill github id %d of repo %s/%s: %w", id, owner, name, classifyWriteErr(err))
		}
		return nil
	})
}

// RenameRepo rewrites every row that names oldOwner/oldName to newOwner/newName in one transaction (ADR 0330).
func (r *ProjectsRepo) RenameRepo(ctx context.Context, oldOwner, oldName, newOwner, newName string) error {
	p := sqlcgen.RenameProjectRepoParams{NewOwner: newOwner, NewName: newName, OldOwner: oldOwner, OldName: oldName}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		// hand-written: sqlc cannot express a PRAGMA; the issue sync and secret scan rows key on the attachment's name, so the check waits for commit.
		if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
			return fmt.Errorf("defer foreign keys: %w", err)
		}
		q := r.q.WithTx(tx)
		for _, rename := range []func() error{
			func() error { return q.RenameProjectRepo(ctx, p) },
			func() error { return q.RenameIssueSyncRepo(ctx, sqlcgen.RenameIssueSyncRepoParams(p)) },
			func() error { return q.RenameIssueLinksRepo(ctx, sqlcgen.RenameIssueLinksRepoParams(p)) },
			func() error { return q.RenameIssuePushesRepo(ctx, sqlcgen.RenameIssuePushesRepoParams(p)) },
			func() error { return q.RenameSecretScansRepo(ctx, sqlcgen.RenameSecretScansRepoParams(p)) },
			func() error { return q.RenameStackSyncsRepo(ctx, sqlcgen.RenameStackSyncsRepoParams(p)) },
			func() error { return q.RenameSecretFindingsRepo(ctx, sqlcgen.RenameSecretFindingsRepoParams(p)) },
			func() error { return q.RenameStacksBuildRepo(ctx, sqlcgen.RenameStacksBuildRepoParams(p)) },
			func() error { return q.RenameDeploysRepo(ctx, sqlcgen.RenameDeploysRepoParams(p)) },
			func() error { return q.RenameWaitingPushesRepo(ctx, sqlcgen.RenameWaitingPushesRepoParams(p)) },
			func() error { return q.RenameTicketPRLinksRepo(ctx, sqlcgen.RenameTicketPRLinksRepoParams(p)) },
			func() error { return q.RenameTicketBranchLinksRepo(ctx, sqlcgen.RenameTicketBranchLinksRepoParams(p)) },
			func() error { return renameRepoInMerges(ctx, q, oldOwner+"/"+oldName, newOwner+"/"+newName) },
			func() error { return q.RenameTicketPRReviewsRepo(ctx, sqlcgen.RenameTicketPRReviewsRepoParams(p)) },
			func() error { return q.RenameCodeReviewsRepo(ctx, sqlcgen.RenameCodeReviewsRepoParams(p)) },
			func() error { return q.RenameDocsGitMirrorRepo(ctx, sqlcgen.RenameDocsGitMirrorRepoParams(p)) },
			func() error { return q.RenamePlayQueueRepo(ctx, sqlcgen.RenamePlayQueueRepoParams(p)) },
			func() error { return q.RenameCIReportsRepo(ctx, sqlcgen.RenameCIReportsRepoParams(p)) },
			func() error { return q.RenameCITestRunsRepo(ctx, sqlcgen.RenameCITestRunsRepoParams(p)) },
			func() error { return q.RenameComputerCheckoutsRepo(ctx, sqlcgen.RenameComputerCheckoutsRepoParams(p)) },
		} {
			if err := rename(); err != nil {
				return fmt.Errorf("rename repo %s/%s to %s/%s: %w", oldOwner, oldName, newOwner, newName, classifyWriteErr(err))
			}
		}
		return nil
	})
}

// MoveTicket moves a ticket into a project and onto its board; the FK guarantees only an existing project can be referenced.
func (r *ProjectsRepo) MoveTicket(ctx context.Context, ticketID, projectID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rehomed, err := q.RehomeTicketBoard(ctx, sqlcgen.RehomeTicketBoardParams{ProjectID: projectID, ID: ticketID})
		if err != nil {
			return fmt.Errorf("move ticket %s to project %s: %w", ticketID, projectID, classifyWriteErr(err))
		}
		if rehomed > 0 {
			// Un-merge puts its sub-tickets and column back, which only its own project has.
			if err := notMerged(ctx, q, ticketID); err != nil {
				return fmt.Errorf("move ticket %s to project %s: %w", ticketID, projectID, err)
			}
			if err := appendToCell(ctx, tx, q, ticketID); err != nil {
				return fmt.Errorf("move ticket %s to project %s: %w", ticketID, projectID, err)
			}
		}
		n, err := q.MoveTicketProject(ctx, sqlcgen.MoveTicketProjectParams{
			ProjectID: nullString(projectID), ID: ticketID,
		})
		if err := affectedOne(n, classifyWriteErr(err), "move ticket %s to project %s", ticketID, projectID); err != nil {
			return err
		}
		// The thread's workspace decides whose automations, webhooks and chat list get its messages.
		if err := q.MoveTicketThread(ctx, sqlcgen.MoveTicketThreadParams{ProjectID: projectID, TicketID: nullString(ticketID)}); err != nil {
			return fmt.Errorf("move the thread of ticket %s: %w", ticketID, err)
		}
		left, err := q.DeleteTicketReleaseOutsideWorkspace(ctx, sqlcgen.DeleteTicketReleaseOutsideWorkspaceParams{TicketID: ticketID, ProjectID: projectID})
		if err != nil {
			return fmt.Errorf("take ticket %s out of a release of its old workspace: %w", ticketID, err)
		}
		if left > 0 {
			if err := settle(ctx, q, ticketID, settledRelease); err != nil {
				return err
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// appendToCell puts a ticket at the end of the (status, category) cell it now sits in.
func appendToCell(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, ticketID string) error {
	cell, err := q.GetTicketStatusAndCategory(ctx, ticketID)
	if err != nil {
		return err
	}
	pos, err := nextTicketPosition(ctx, tx, cell.Status, cell.CategoryID.String)
	if err != nil {
		return err
	}
	_, err = q.SetTicketPosition(ctx, sqlcgen.SetTicketPositionParams{Position: int64(pos), UpdatedAt: time.Now().Unix(), ID: ticketID})
	return err
}

func setupJSON(p *workspace.Project) (string, string, error) {
	steps := "{}"
	if len(p.Setup.Steps) > 0 {
		encoded, err := json.Marshal(p.Setup.Steps)
		if err != nil {
			return "", "", fmt.Errorf("encode setup of project %s: %w", p.ID, err)
		}
		steps = string(encoded)
	}
	envKeys, err := jsonx.Marshal(p.Setup.EnvKeys)
	if err != nil {
		return "", "", fmt.Errorf("encode setup environment of project %s: %w", p.ID, err)
	}
	return steps, string(envKeys), nil
}

func toProject(row sqlcgen.Project) (*workspace.Project, error) {
	steps := map[workspace.SetupStep]workspace.SetupMark{}
	if err := json.Unmarshal([]byte(row.SetupSteps), &steps); err != nil {
		return nil, fmt.Errorf("decode setup of project %s: %w", row.ID, err)
	}
	var envKeys []string
	if err := json.Unmarshal([]byte(row.SetupEnvKeys), &envKeys); err != nil {
		return nil, fmt.Errorf("decode setup environment of project %s: %w", row.ID, err)
	}
	if len(envKeys) == 0 {
		envKeys = nil
	}
	return &workspace.Project{
		ID:            row.ID,
		Name:          row.Name,
		Prefix:        row.Prefix,
		Position:      int(row.Position),
		WorkspaceID:   row.WorkspaceID,
		Icon:          workspace.ProjectIcon(row.Icon),
		TestsLocation: workspace.TestsLocation(row.TestsLocation),
		Setup:         workspace.ProjectSetup{Finished: row.SetupFinished != 0, Steps: steps, StackID: row.SetupStackID, EnvKeys: envKeys},
		CreatedAt:     time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt:     time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func toProjects(rows []sqlcgen.Project) ([]*workspace.Project, error) {
	out := make([]*workspace.Project, 0, len(rows))
	for _, row := range rows {
		p, err := toProject(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
