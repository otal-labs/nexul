package composite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// DocFolders is the slice of the docs use-cases project_get and project_update read and change doc folders through.
type DocFolders interface {
	ListFolders(ctx context.Context, projectID string) ([]*docs.Folder, error)
	CreateFolder(ctx context.Context, projectID, parentID, name string) (*docs.Folder, error)
	RenameFolder(ctx context.Context, id, name string) (*docs.Folder, error)
	MoveFolder(ctx context.Context, id, parentID string) (*docs.Folder, error)
	DeleteFolder(ctx context.Context, id string) error
	PublishFolder(ctx context.Context, id string, indexable bool) (*docs.Folder, error)
	UnpublishFolder(ctx context.Context, id string) (*docs.Folder, error)
	GetMirror(ctx context.Context, projectID string) (*docs.Mirror, error)
}

// IssueSyncs is the slice of the issue sync use-cases project_get and project_update read and change it through.
type IssueSyncs interface {
	Syncs(ctx context.Context, projectID string) ([]issuesync.Sync, error)
	Set(ctx context.Context, projectID string, c issuesync.Change) (issuesync.Sync, error)
}

// SecretScans is the slice of the secret scan use-cases project_get and project_update read and change it through.
type SecretScans interface {
	Settings(ctx context.Context, projectID string) ([]secretscan.Setting, error)
	Set(ctx context.Context, projectID, owner, repo string, enabled bool) (secretscan.Setting, error)
	Findings(ctx context.Context, projectID, owner, repo string, dismissed bool, w paging.Window) ([]secretscan.Finding, int, error)
	Dismiss(ctx context.Context, projectID, id, reason string) (secretscan.Finding, error)
	Restore(ctx context.Context, projectID, id string) (secretscan.Finding, error)
}

// MailAddresses is the slice of the email use-cases project_get and project_update read and set a project's address through.
type MailAddresses interface {
	ProjectAddress(ctx context.Context, projectID string) (email.ProjectAddress, error)
	SetProjectAddress(ctx context.Context, projectID string, on bool) (email.ProjectAddress, error)
}

// OnCalls is the slice of the deploy use-cases project_get reads who is on call through.
type OnCalls interface {
	OnCall(ctx context.Context, projectID string) (deploy.OnCall, error)
}

// projectReaders are what a project's view reads beyond the workspace and tickets.
type projectReaders struct {
	folders DocFolders
	syncs   IssueSyncs
	mail    MailAddresses
	scans   SecretScans
	onCall  OnCalls
}

// ProjectTools are the project tools that also read and set label colors, doc folders and issue syncs, which
// tickets, docs and issuesync own.
func ProjectTools(w *workspace.Service, t *tickets.Service, d DocFolders, syncs IssueSyncs, mail MailAddresses, scans SecretScans, onCall OnCalls) []mcptool.Tool {
	r := projectReaders{folders: d, syncs: syncs, mail: mail, scans: scans, onCall: onCall}
	return []mcptool.Tool{projectGetTool(w, t, r), projectUpdateTool(w, t, r)}
}

// ProjectReader reads a project with each of its parts through the use-case that part's own HTTP route calls, and is
// the one place both doors read it from: project_get and GET /api/projects/{id}/detail.
type ProjectReader struct {
	w *workspace.Service
	t *tickets.Service
	r projectReaders
}

// NewProjectReader wires a ProjectReader over the same use-cases ProjectTools takes.
func NewProjectReader(w *workspace.Service, t *tickets.Service, d DocFolders, syncs IssueSyncs, mail MailAddresses, scans SecretScans, onCall OnCalls) ProjectReader {
	return ProjectReader{w: w, t: t, r: projectReaders{folders: d, syncs: syncs, mail: mail, scans: scans, onCall: onCall}}
}

// Detail is the project with every part its caller may read; a part they may not read is named in Omitted.
func (p ProjectReader) Detail(ctx context.Context, id string) (ProjectDetail, error) {
	return projectView(ctx, p.w, p.t, p.r, id)
}

// ProjectDetail is everything an agent needs before filing or moving a ticket in a project.
type ProjectDetail struct {
	*workspace.Project
	Repositories []workspace.RepoRef               `json:"repositories"`
	Statuses     []statusResult                    `json:"statuses"`
	Categories   []categoryResult                  `json:"categories"`
	TicketTypes  []ticketTypeResult                `json:"ticket_types"`
	TicketFields []*tickets.Field                  `json:"ticket_fields"`
	VisualPages  []string                          `json:"visual_pages"`
	Labels       []labelResult                     `json:"labels"`
	DocFolders   []docFolderResult                 `json:"doc_folders"`
	DocsMirror   *docs.Mirror                      `json:"docs_mirror,omitempty"`
	IssueSyncs   []issueSyncResult                 `json:"github_issue_sync"`
	SecretScans  []secretscan.Setting              `json:"secret_scans,omitempty"`
	Findings     *mcptool.Page[secretscan.Finding] `json:"secret_findings,omitempty"`
	MailAddress  *email.ProjectAddress             `json:"mail_address,omitempty"`
	OnCall       *deploy.OnCall                    `json:"on_call,omitempty"`
	Views        []viewResult                      `json:"views"`
	Releases     []*tickets.Release                `json:"releases"`
	DeleteImpact workspace.DeleteImpact            `json:"delete_impact"`
	Shipped      *workspace.Shipped                `json:"shipped,omitempty"`
	// Omitted names the parts left out because the caller may not read them, as their own routes refuse them.
	Omitted []string `json:"omitted,omitempty"`
}

// viewResult is a saved view ticket_list runs by id; its filter stays out, since running it is how an agent reads it.
type viewResult struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Shared bool   `json:"shared"`
	Owner  string `json:"owner"`
}

type issueSyncResult struct {
	Repository string         `json:"repository"`
	Label      string         `json:"label"`
	Mode       issuesync.Mode `json:"mode"`
	Enabled    bool           `json:"enabled"`
}

type docFolderResult struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	ParentID  string            `json:"parent_id"`
	IsDefault bool              `json:"is_default"`
	Public    *docs.Publication `json:"public,omitempty"`
}

type statusResult struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	Stage    workspace.StatusKind `json:"stage"`
	Icon     workspace.StatusIcon `json:"icon,omitempty"`
	Position int                  `json:"position"`
}

// categoryResult is a category; one with days is a cycle and carries its progress, done tickets against all of them.
type categoryResult struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Color    colors.Color `json:"color,omitempty"`
	Position int          `json:"position"`
	StartsOn string       `json:"starts_on,omitempty"`
	EndsOn   string       `json:"ends_on,omitempty"`
	Current  bool         `json:"current,omitzero"`
	Done     *int         `json:"done,omitempty"`
	Total    *int         `json:"total,omitempty"`
}

type ticketTypeResult struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Color         colors.Color `json:"color,omitempty"`
	BodyTemplate  string       `json:"body_template"`
	DoneChecklist []string     `json:"done_checklist"`
	Position      int          `json:"position"`
}

type labelResult struct {
	Name  string       `json:"name"`
	Color colors.Color `json:"color,omitempty"`
}

type projectGetIn struct {
	ID           string `json:"id" jsonschema:"The project's id, from project_list."`
	ShippedSince string `json:"shipped_since,omitempty" jsonschema:"A date such as 2026-12-01."`
	ShippedUntil string `json:"shipped_until,omitempty" jsonschema:"Ends shipped there, not now."`
	Findings     string `json:"secret_findings,omitempty" jsonschema:"owner/name of a repository: adds its newest 100 secret findings, unpaged."`
}

func projectGetTool(w *workspace.Service, t *tickets.Service, r projectReaders) mcptool.Tool {
	return mcptool.New("project_get", "Get project",
		"Returns one project with what filing and moving its tickets needs: its status columns in board "+
			"order (each with its stage: backlog, progress, review, testing, or done), categories, ticket types "+
			"(each with the body_template a new ticket fills), custom ticket fields, labels with colors, repositories "+
			"(each with its role, app or tests), where its tests live, its doc folders (the default Main first, "+
			"where a new doc goes unless doc_create names another), GitHub issue syncs, secret scans, the views you see, "+
			"which ticket_list runs, and its newest live releases, which release_update changes. It also returns delete_impact, "+
			"what blocks deleting it, and its setup: whether the project wizard was finished and which steps were done or skipped. "+
			"shipped_since adds shipped: tickets finished or moved to done with their pull requests, and deploys that "+
			"ended. "+
			"Who is in the project is set by its rules, which permission_overwrite_list "+
			"reads and permission_overwrite_update changes. Call it before ticket_create or ticket_update to get valid "+
			"status, type, and category ids, and before doc_create or doc_update to get folder ids; change any of "+
			"these with project_update.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in projectGetIn) (any, error) {
			if in.Findings != "" {
				return projectFindings(ctx, w, t, r, in)
			}
			if in.ShippedSince+in.ShippedUntil == "" {
				return ProjectReader{w: w, t: t, r: r}.Detail(ctx, in.ID)
			}
			return projectShipped(ctx, w, t, r, in)
		})
}

// projectFindings is project_get with one repository's secret findings, which take their own right.
func projectFindings(ctx context.Context, w *workspace.Service, t *tickets.Service, r projectReaders, in projectGetIn) (ProjectDetail, error) {
	owner, name, ok := strings.Cut(in.Findings, "/")
	if !ok {
		return ProjectDetail{}, fmt.Errorf("%w: secret_findings is owner/name; project_get lists the project's repositories", apperrs.ErrInvalid)
	}
	win := paging.Window{Limit: paging.MaxLimit}
	if r.scans == nil {
		return ProjectDetail{}, fmt.Errorf("%w: secret scans are not wired", apperrs.ErrInvalid)
	}
	items, total, err := r.scans.Findings(ctx, in.ID, owner, name, true, win)
	if err != nil {
		return ProjectDetail{}, err
	}
	d, err := projectView(ctx, w, t, r, in.ID)
	page := mcptool.PageOf(items, total, win)
	d.Findings = &page
	return d, err
}

// projectShipped is project_get with its digest.
func projectShipped(ctx context.Context, w *workspace.Service, t *tickets.Service, r projectReaders, in projectGetIn) (ProjectDetail, error) {
	window, err := workspace.ShippedWindowOf(in.ShippedSince, in.ShippedUntil, time.Now())
	if err != nil {
		return ProjectDetail{}, err
	}
	shipped, err := w.Shipped(ctx, in.ID, window)
	if err != nil {
		return ProjectDetail{}, err
	}
	d, err := projectView(ctx, w, t, r, in.ID)
	d.Shipped = shipped
	return d, err
}

func projectView(ctx context.Context, w *workspace.Service, t *tickets.Service, r projectReaders, id string) (ProjectDetail, error) {
	p, err := getProject(ctx, w, id)
	if err != nil {
		return ProjectDetail{}, err
	}
	d := ProjectDetail{Project: p}
	// Each part answers as its own HTTP route does: one the caller may not read is left out, never the whole project.
	parts := []struct {
		name string
		read func() error
	}{
		{"repositories", func() (err error) { d.Repositories, err = w.ListRepos(ctx, id); return err }},
		{"statuses", func() error { return d.addBoard(ctx, w, id) }},
		{"ticket_fields", func() (err error) { d.TicketFields, err = t.ListFields(ctx, p.ID, true); return err }},
		{"visual_pages", func() (err error) { d.VisualPages, err = t.VisualPages(ctx, p.ID); return err }},
		{"labels", func() (err error) { d.Labels, err = projectLabels(ctx, t, id); return err }},
		{"doc_folders", func() (err error) { d.DocFolders, err = projectDocFolders(ctx, r.folders, id); return err }},
		{"docs_mirror", func() (err error) { d.DocsMirror, err = r.folders.GetMirror(ctx, id); return err }},
		{"github_issue_sync", func() (err error) { d.IssueSyncs, err = projectIssueSyncs(ctx, r.syncs, id); return err }},
		{"secret_scans", func() (err error) { d.SecretScans, err = projectSecretScans(ctx, r.scans, id); return err }},
		{"views", func() (err error) { d.Views, err = projectViews(ctx, t, p.ID); return err }},
		{"mail_address", func() (err error) { d.MailAddress, err = projectMailAddress(ctx, r.mail, id); return err }},
		{"on_call", func() (err error) { d.OnCall, err = projectOnCall(ctx, r.onCall, id); return err }},
		{"releases", func() (err error) {
			d.Releases, _, err = t.ListReleases(ctx, p.ID, false, paging.Window{Limit: paging.MaxLimit})
			return err
		}},
		{"delete_impact", func() (err error) { d.DeleteImpact, err = w.DeleteImpact(ctx, id); return err }},
	}
	for _, part := range parts {
		// The project itself was read, so a part that answers not found is refused to this caller, not missing.
		err := part.read()
		if permissions.Refused(err) {
			d.Omitted = append(d.Omitted, part.name)
			continue
		}
		if err != nil {
			return d, err
		}
	}
	return d, nil
}

// projectOnCall is nil for a project with no rotation.
func projectOnCall(ctx context.Context, r OnCalls, id string) (*deploy.OnCall, error) {
	if r == nil {
		return nil, nil
	}
	v, err := r.OnCall(ctx, id)
	if err != nil || v.RoleID == "" {
		return nil, err
	}
	// An agent reads who has a week of its own arrangement; the usual turns and who may be asked are the settings card's.
	v.Weeks = slices.DeleteFunc(v.Weeks, func(w deploy.OnCallWeek) bool { return w.For == "" && w.Asked == "" })
	v.People = nil
	return &v, nil
}

// getProject names the tool that lists projects when the one asked for is missing.
func getProject(ctx context.Context, w *workspace.Service, id string) (*workspace.Project, error) {
	p, err := w.Get(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w; project_list lists a workspace's projects", err)
	}
	return p, err
}

func (d *ProjectDetail) addBoard(ctx context.Context, w *workspace.Service, id string) error {
	statuses, err := w.ListStatusesByProject(ctx, id)
	if err != nil {
		return err
	}
	d.Statuses = make([]statusResult, 0, len(statuses))
	for _, s := range statuses {
		d.Statuses = append(d.Statuses, statusResult{ID: s.ID, Name: s.Name, Stage: s.Kind, Icon: s.Icon, Position: s.Position})
	}
	cats, err := w.ListCategoriesByProject(ctx, id)
	if err != nil {
		return err
	}
	if d.Categories, err = categoryResults(ctx, w, id, cats); err != nil {
		return err
	}
	types, err := w.ListTicketTypesByProject(ctx, id)
	if err != nil {
		return err
	}
	d.TicketTypes = make([]ticketTypeResult, 0, len(types))
	for _, tt := range types {
		d.TicketTypes = append(d.TicketTypes, ticketTypeResult{ID: tt.ID, Name: tt.Name, Color: tt.Color, BodyTemplate: tt.BodyTemplate, DoneChecklist: tt.DoneChecklist, Position: tt.Position})
	}
	return nil
}

// categoryResults reads the ticket counts only when the project has a cycle, so a project without one pays nothing.
func categoryResults(ctx context.Context, w *workspace.Service, projectID string, cats []*workspace.Category) ([]categoryResult, error) {
	today := time.Now().UTC().Format(time.DateOnly)
	out := make([]categoryResult, 0, len(cats))
	var counts *workspace.TicketUsage
	for _, c := range cats {
		r := categoryResult{ID: c.ID, Name: c.Name, Color: c.Color, Position: c.Position, StartsOn: c.StartsOn, EndsOn: c.EndsOn, Current: c.CurrentOn(today)}
		if c.StartsOn != "" && counts == nil {
			usage, err := w.TicketCounts(ctx, projectID)
			if err != nil {
				return nil, err
			}
			counts = &usage
		}
		if c.StartsOn != "" {
			done, total := counts.DoneByCategory[c.ID], counts.ByCategory[c.ID]
			r.Done, r.Total = &done, &total
		}
		out = append(out, r)
	}
	return out, nil
}

// projectLabels mirrors the board's filter bar: every label in use in the project, with its color for each.
func projectLabels(ctx context.Context, t *tickets.Service, projectID string) ([]labelResult, error) {
	all, err := t.ListAllLabels(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]labelResult, 0, len(all))
	if len(all) == 0 {
		return out, nil
	}
	byLabel, err := t.LabelColors(ctx, projectID, all)
	if err != nil {
		return nil, err
	}
	for _, l := range all {
		out = append(out, labelResult{Name: l, Color: byLabel[l]})
	}
	return out, nil
}

// projectDocFolders lists the folders the caller may see: every one with docs:write, else those holding a doc they can open.
func projectDocFolders(ctx context.Context, d DocFolders, projectID string) ([]docFolderResult, error) {
	folders, err := d.ListFolders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]docFolderResult, 0, len(folders))
	for _, f := range folders {
		out = append(out, docFolderResult{ID: f.ID, Name: f.Name, ParentID: f.ParentID, IsDefault: f.IsDefault, Public: f.Public})
	}
	return out, nil
}

// projectSecretScans is nil for a reader without the project's repositories, as the HTTP route refuses them.
func projectSecretScans(ctx context.Context, scans SecretScans, projectID string) ([]secretscan.Setting, error) {
	if scans == nil {
		return nil, nil
	}
	return scans.Settings(ctx, projectID)
}

// projectMailAddress is the project's mail address, left out for a caller who may not change the project.
func projectMailAddress(ctx context.Context, mail MailAddresses, projectID string) (*email.ProjectAddress, error) {
	if mail == nil {
		return nil, nil
	}
	a, err := mail.ProjectAddress(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func projectIssueSyncs(ctx context.Context, syncs IssueSyncs, projectID string) ([]issueSyncResult, error) {
	all, err := syncs.Syncs(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]issueSyncResult, 0, len(all))
	for _, s := range all {
		out = append(out, issueSyncResult{Repository: s.Owner + "/" + s.Repo, Label: s.Label, Mode: s.Mode, Enabled: s.Enabled})
	}
	return out, nil
}

type projectUpdateIn struct {
	ID            string              `json:"id" jsonschema:"The project's id, from project_list."`
	Name          *string             `json:"name,omitempty" jsonschema:"A new display name."`
	Icon          *string             `json:"icon,omitempty" jsonschema:"Box, Rocket, Server, Globe, Database, Layers, Terminal, Shield, Zap, Package, Cpu, or Cloud; empty clears it."`
	Prefix        *string             `json:"prefix,omitempty" jsonschema:"2 to 5 letters or digits, starting with a letter, such as REF; once set it never changes."`
	Position      *int                `json:"position,omitempty" jsonschema:"The project's place in the workspace's order, 0 for first."`
	TestsLocation *string             `json:"tests_location,omitempty" jsonschema:"Where the tests live: same (the repository that deploys), separate (a tests repository), or empty."`
	AddRepos      []repoAddIn         `json:"add_repos,omitempty" jsonschema:"Repositories to attach; a repository belongs to one project only."`
	RemoveRepos   []repoRefIn         `json:"remove_repos,omitempty" jsonschema:"Repositories of this project to detach."`
	IssueSync     *issueSyncIn        `json:"github_issue_sync,omitempty" jsonschema:"Syncs one of its GitHub repositories' issues to tickets."`
	SecretScan    *secretScanIn       `json:"secret_scan,omitempty" jsonschema:"A repository's secret scan."`
	MailAddress   *bool               `json:"mail_address,omitempty" jsonschema:"True makes a new address mail files tickets through; false stops it."`
	Statuses      *statusChanges      `json:"statuses,omitempty" jsonschema:"Status columns."`
	Categories    *categoryChanges    `json:"categories,omitempty" jsonschema:"Categories."`
	TicketTypes   *ticketTypeChanges  `json:"ticket_types,omitempty" jsonschema:"Ticket types."`
	TicketFields  *ticketFieldChanges `json:"ticket_fields,omitempty" jsonschema:"Custom fields on its tickets."`
	VisualPages   *[]string           `json:"visual_pages,omitempty" jsonschema:"Replaces the paths, such as /settings, a visual check pictures."`
	LabelColors   []labelColorIn      `json:"label_colors,omitempty" jsonschema:"Label colors; coloring a new label makes it."`
	RemoveLabels  []string            `json:"remove_labels,omitempty" jsonschema:"Labels to delete; one a ticket carries is refused."`
	DocFolders    *docFolderChanges   `json:"doc_folders,omitempty" jsonschema:"Doc folders; the default, Main, takes new docs and is never deleted."`
	Setup         *setupIn            `json:"setup,omitempty" jsonschema:"The project wizard's record, as project_get shows it."`
}

type issueSyncIn struct {
	Repository string  `json:"repository" jsonschema:"owner/name of one of its repositories."`
	Enabled    *bool   `json:"enabled,omitempty" jsonschema:"true syncs it and links its open issues; false stops."`
	Mode       *string `json:"mode,omitempty" jsonschema:"label (the default, issues carrying the label) or all."`
	Label      *string `json:"label,omitempty" jsonschema:"The label, nexul by default; removing it from an issue pauses its sync."`
}

type secretScanIn struct {
	Repository string   `json:"repository" jsonschema:"owner/name of one of its repositories."`
	Enabled    *bool    `json:"enabled,omitempty" jsonschema:"true records secrets its default branch's pushes add."`
	Dismiss    []string `json:"dismiss,omitempty" jsonschema:"Finding ids to set aside, with reason."`
	Reason     string   `json:"reason,omitempty" jsonschema:"Why, such as a test fixture."`
	Restore    []string `json:"restore,omitempty" jsonschema:"Dismissed finding ids to bring back."`
}

type setupIn struct {
	StackID  *string           `json:"stack_id,omitempty" jsonschema:"The exact stack the wizard created or adopted; empty clears it."`
	EnvKeys  *[]string         `json:"env_keys,omitempty" jsonschema:"Detected env var names; empty clears them."`
	Finished *bool             `json:"finished,omitempty" jsonschema:"true finishes setup; false reopens it."`
	Steps    map[string]string `json:"steps,omitempty" jsonschema:"Marks wizard steps done or skipped, by step: project, people, repository, service, env, reach, or branches. A done step stays done."`
}

type docFolderChanges struct {
	Create []docFolderCreateIn `json:"create,omitempty" jsonschema:"New folders, added last."`
	Update []docFolderUpdateIn `json:"update,omitempty" jsonschema:"Folders to rename or move."`
	Delete []string            `json:"delete,omitempty" jsonschema:"Ids to delete, with the folders inside; their docs move to the parent folder, or Main when it is published."`
}

type docFolderCreateIn struct {
	Name     string `json:"name" jsonschema:"Its name, unique among its siblings."`
	ParentID string `json:"parent_id,omitempty" jsonschema:"Its parent folder; omitted for top level."`
}

type docFolderUpdateIn struct {
	ID       string  `json:"id" jsonschema:"Its id."`
	Name     string  `json:"name,omitempty" jsonschema:"A new name."`
	ParentID *string `json:"parent_id,omitempty" jsonschema:"The folder to move it into; empty for top level."`
	Public   *bool   `json:"public,omitempty" jsonschema:"true publishes it as a public site (docs:publish); false unpublishes it."`
	// Indexable rides on a publish, so a site's indexing is never turned on by itself.
	Indexable bool `json:"indexable,omitempty" jsonschema:"With public, lets search engines index it."`
}

type repoAddIn struct {
	Owner       string `json:"owner" jsonschema:"Repo owner."`
	Name        string `json:"name" jsonschema:"Repo name."`
	ConnectorID string `json:"connector_id,omitempty" jsonschema:"Its git connector, github by default."`
	Role        string `json:"role,omitempty" jsonschema:"app (the default, what stacks build from) or tests (never deployed; sets tests_location to separate)."`
}

type repoRefIn struct {
	Owner string `json:"owner" jsonschema:"Repo owner."`
	Name  string `json:"name" jsonschema:"Repo name."`
}

type statusChanges struct {
	Create []statusCreateIn `json:"create,omitempty" jsonschema:"New columns, added last."`
	Update []statusUpdateIn `json:"update,omitempty" jsonschema:"Changes to columns."`
	Delete []string         `json:"delete,omitempty" jsonschema:"Ids to delete; a column holding tickets is refused."`
}

type statusCreateIn struct {
	Name  string `json:"name" jsonschema:"Its name."`
	Stage string `json:"stage,omitempty" jsonschema:"backlog (the default), progress, review, testing, or done."`
	Icon  string `json:"icon,omitempty" jsonschema:"CircleDashed, Circle, CircleDot, CircleEllipsis, CircleCheckBig, or CircleX."`
}

type statusUpdateIn struct {
	ID       string  `json:"id" jsonschema:"Its id."`
	Name     *string `json:"name,omitempty" jsonschema:"A new name."`
	Stage    *string `json:"stage,omitempty" jsonschema:"A new stage."`
	Icon     *string `json:"icon,omitempty" jsonschema:"A new icon, as in create; empty clears it."`
	Position *int    `json:"position,omitempty" jsonschema:"Its place, 0 for first."`
}

type categoryChanges struct {
	Create []categoryCreateIn `json:"create,omitempty" jsonschema:"New categories, added last."`
	Update []categoryUpdateIn `json:"update,omitempty" jsonschema:"Changes to categories."`
	Delete []string           `json:"delete,omitempty" jsonschema:"Ids to delete; their tickets become uncategorized."`
}

type categoryCreateIn struct {
	Name  string `json:"name" jsonschema:"Its name."`
	Color string `json:"color,omitempty" jsonschema:"A display color."`
	cycleDays
}

// cycleDays make a category a cycle; project_update sends both or, to clear them, both empty.
type cycleDays struct {
	StartsOn *string `json:"starts_on,omitempty" jsonschema:"Cycle start, YYYY-MM-DD; \"\" clears."`
	EndsOn   *string `json:"ends_on,omitempty" jsonschema:"Cycle end."`
}

// days is nil when neither day was sent, which keeps a category's days.
func (d cycleDays) days() *workspace.CycleDays {
	if d.StartsOn == nil && d.EndsOn == nil {
		return nil
	}
	return &workspace.CycleDays{StartsOn: valueOr(d.StartsOn, ""), EndsOn: valueOr(d.EndsOn, "")}
}

type categoryUpdateIn struct {
	ID       string  `json:"id" jsonschema:"Its id."`
	Name     *string `json:"name,omitempty" jsonschema:"A new name."`
	Color    *string `json:"color,omitempty" jsonschema:"A new color; empty clears it."`
	Position *int    `json:"position,omitempty" jsonschema:"Its place, 0 for first."`
	cycleDays
}

type ticketTypeChanges struct {
	Create []ticketTypeCreateIn `json:"create,omitempty" jsonschema:"New types, added last."`
	Update []ticketTypeUpdateIn `json:"update,omitempty" jsonschema:"Changes to types."`
	Delete []string             `json:"delete,omitempty" jsonschema:"Ids to delete; a type still in use is refused."`
}

type ticketTypeCreateIn struct {
	Name         string `json:"name" jsonschema:"Its name; bug requires a found-in on its tickets."`
	Color        string `json:"color,omitempty" jsonschema:"A display color."`
	BodyTemplate string `json:"body_template,omitempty" jsonschema:"Markdown its new tickets start with."`
}

type ticketTypeUpdateIn struct {
	ID            string    `json:"id" jsonschema:"Its id."`
	Name          *string   `json:"name,omitempty" jsonschema:"A new name."`
	Color         *string   `json:"color,omitempty" jsonschema:"A new color; empty clears it."`
	BodyTemplate  *string   `json:"body_template,omitempty" jsonschema:"Pre-fills new tickets; existing ones keep theirs; empty clears."`
	DoneChecklist *[]string `json:"done_checklist,omitempty" jsonschema:"Lines new tickets get to tick; [] clears."`
	Position      *int      `json:"position,omitempty" jsonschema:"Its place, 0 for first."`
}

type ticketFieldChanges struct {
	Create []ticketFieldCreateIn `json:"create,omitempty" jsonschema:"New fields."`
	Update []ticketFieldUpdateIn `json:"update,omitempty" jsonschema:"Changes to fields."`
}

type ticketFieldCreateIn struct {
	Name    string   `json:"name" jsonschema:"Its name."`
	Kind    string   `json:"kind" jsonschema:"text, choice or date; never changes."`
	Options []string `json:"options,omitempty" jsonschema:"What a choice takes."`
}

type ticketFieldUpdateIn struct {
	ID      string    `json:"id" jsonschema:"Its id."`
	Name    *string   `json:"name,omitempty" jsonschema:"A new name."`
	Options *[]string `json:"options,omitempty" jsonschema:"The whole new list."`
	Removed *bool     `json:"removed,omitempty" jsonschema:"true hides it and its values; false restores both."`
}

type labelColorIn struct {
	Label string `json:"label" jsonschema:"The label."`
	Color string `json:"color" jsonschema:"Its color."`
}

type projectUpdateResult struct {
	Applied []string      `json:"applied"`
	Project ProjectDetail `json:"project"`
}

func projectUpdateTool(w *workspace.Service, t *tickets.Service, r projectReaders) mcptool.Tool {
	return mcptool.New("project_update", "Update project",
		"Changes a project's name, icon, prefix, place in the workspace and tests location; its repositories, "+
			"their GitHub issue sync and secret scans; its status columns, categories, ticket types, custom ticket fields, labels and doc "+
			"folders (doc_update moves a doc between them); and its setup. The changes apply in the order the fields are listed here, creates "+
			"before updates before deletes, and stop at the first failure. Colors are cyan, emerald, orange, fuchsia, lime, or a #rrggbb hex. "+
			"Owners only, except label colors and doc folders, which take docs:write. Returns the updated project as project_get "+
			"shows it, with new ids.",
		mcptool.Hints{Local: true},
		func(ctx context.Context, in projectUpdateIn) (any, error) {
			if err := requireOwnerActor(ctx); err != nil {
				return nil, err
			}
			if _, err := getProject(ctx, w, in.ID); err != nil {
				return nil, err
			}
			u := projectUpdate{w: w, t: t, folders: r.folders, syncs: r.syncs, mail: r.mail, scans: r.scans, id: in.ID}
			applied, err := runSteps(ctx, u.steps(in))
			if err != nil {
				return nil, err
			}
			view, err := projectView(ctx, w, t, r, in.ID)
			if err != nil {
				return nil, err
			}
			return projectUpdateResult{Applied: applied, Project: view}, nil
		})
}

// projectUpdate builds a project_update's steps; each closure reads its field only when the field was sent.
type projectUpdate struct {
	w       *workspace.Service
	t       *tickets.Service
	folders DocFolders
	syncs   IssueSyncs
	mail    MailAddresses
	scans   SecretScans
	id      string
}

func (u projectUpdate) steps(in projectUpdateIn) []step {
	var steps []step
	if in.Name != nil || in.Icon != nil {
		steps = append(steps, step{field: pairLabel("name", in.Name != nil, "icon", in.Icon != nil), run: func(ctx context.Context) error { return u.rename(ctx, in.Name, in.Icon) }})
	}
	if in.Prefix != nil {
		steps = append(steps, step{"prefix", "", func(ctx context.Context) error {
			return discard(u.w.SetPrefix(ctx, u.id, *in.Prefix))
		}})
	}
	if in.Position != nil {
		steps = append(steps, step{"position", "", func(ctx context.Context) error { return u.moveProject(ctx, *in.Position) }})
	}
	if in.TestsLocation != nil {
		steps = append(steps, step{"tests_location", "", func(ctx context.Context) error {
			return discard(u.w.SetTestsLocation(ctx, u.id, workspace.TestsLocation(*in.TestsLocation)))
		}})
	}
	steps = append(steps, u.repoSteps(in)...)
	if in.IssueSync != nil {
		steps = append(steps, step{"github_issue_sync", "", func(ctx context.Context) error { return u.setIssueSync(ctx, *in.IssueSync) }})
	}
	if in.SecretScan != nil {
		steps = append(steps, u.secretScanSteps(*in.SecretScan)...)
	}
	if in.MailAddress != nil {
		steps = append(steps, step{"mail_address", "", func(ctx context.Context) error {
			return discard(u.mail.SetProjectAddress(ctx, u.id, *in.MailAddress))
		}})
	}
	steps = append(steps, u.statusSteps(in.Statuses)...)
	steps = append(steps, u.categorySteps(in.Categories)...)
	steps = append(steps, u.ticketTypeSteps(in.TicketTypes)...)
	steps = append(steps, u.ticketFieldSteps(in.TicketFields)...)
	if in.VisualPages != nil {
		steps = append(steps, step{"visual_pages", "", func(ctx context.Context) error {
			return discard(u.t.SetVisualPages(ctx, u.id, *in.VisualPages))
		}})
	}
	for i, lc := range in.LabelColors {
		steps = append(steps, step{fmt.Sprintf("label_colors[%d]", i), "", func(ctx context.Context) error {
			return discard(u.t.SetLabelColor(ctx, u.id, lc.Label, colors.Color(lc.Color)))
		}})
	}
	for i, l := range in.RemoveLabels {
		steps = append(steps, step{fmt.Sprintf("remove_labels[%d]", i), "", func(ctx context.Context) error {
			return u.t.DeleteLabel(ctx, u.id, l)
		}})
	}
	steps = append(steps, u.docFolderSteps(in.DocFolders)...)
	if in.Setup != nil {
		steps = append(steps, step{"setup", "", func(ctx context.Context) error {
			change := workspace.SetupChange{Finished: in.Setup.Finished, StackID: in.Setup.StackID, EnvKeys: in.Setup.EnvKeys, Steps: map[workspace.SetupStep]workspace.SetupMark{}}
			for step, mark := range in.Setup.Steps {
				change.Steps[workspace.SetupStep(step)] = workspace.SetupMark(mark)
			}
			return discard(u.w.ChangeSetup(ctx, u.id, change))
		}})
	}
	return steps
}

func (u projectUpdate) ticketFieldSteps(c *ticketFieldChanges) []step {
	if c == nil {
		return nil
	}
	var steps []step
	for i, f := range c.Create {
		steps = append(steps, step{fmt.Sprintf("ticket_fields.create[%d]", i), "", func(ctx context.Context) error {
			return discard(u.t.CreateField(ctx, u.id, f.Name, tickets.FieldKind(f.Kind), f.Options))
		}})
	}
	for i, f := range c.Update {
		steps = append(steps, step{fmt.Sprintf("ticket_fields.update[%d]", i), idHint, func(ctx context.Context) error {
			if err := u.ownsField(ctx, f.ID); err != nil {
				return err
			}
			return discard(u.t.UpdateField(ctx, f.ID, tickets.FieldPatch{Name: f.Name, Options: f.Options, Removed: f.Removed}))
		}})
	}
	return steps
}

// ownsField refuses a field of another project, which the use-case would change by id alone.
func (u projectUpdate) ownsField(ctx context.Context, id string) error {
	fields, err := u.t.ListFields(ctx, u.id, true)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(fields, func(f *tickets.Field) bool { return f.ID == id }) {
		return fmt.Errorf("%w: ticket field %s is not in this project", apperrs.ErrInvalid, id)
	}
	return nil
}

const docFolderHint = "project_get lists the project's doc folders"

func (u projectUpdate) docFolderSteps(c *docFolderChanges) []step {
	if c == nil {
		return nil
	}
	var steps []step
	for i, f := range c.Create {
		steps = append(steps, step{fmt.Sprintf("doc_folders.create[%d]", i), "", func(ctx context.Context) error {
			return discard(u.folders.CreateFolder(ctx, u.id, f.ParentID, f.Name))
		}})
	}
	for i, f := range c.Update {
		steps = append(steps, step{fmt.Sprintf("doc_folders.update[%d]", i), docFolderHint, func(ctx context.Context) error {
			if err := u.ownsFolder(ctx, f.ID); err != nil {
				return err
			}
			return runParts(ctx,
				part{"name", f.Name != "", func(ctx context.Context) error { return discard(u.folders.RenameFolder(ctx, f.ID, f.Name)) }},
				part{"parent_id", f.ParentID != nil, func(ctx context.Context) error { return discard(u.folders.MoveFolder(ctx, f.ID, *f.ParentID)) }},
				part{"public", f.Public != nil && *f.Public, func(ctx context.Context) error { return discard(u.folders.PublishFolder(ctx, f.ID, f.Indexable)) }},
				part{"public", f.Public != nil && !*f.Public, func(ctx context.Context) error { return discard(u.folders.UnpublishFolder(ctx, f.ID)) }})
		}})
	}
	for i, id := range c.Delete {
		steps = append(steps, step{fmt.Sprintf("doc_folders.delete[%d]", i), docFolderHint, func(ctx context.Context) error {
			if err := u.ownsFolder(ctx, id); err != nil {
				return err
			}
			return u.folders.DeleteFolder(ctx, id)
		}})
	}
	return steps
}

// ownsFolder refuses a folder of another project, which the use-cases would change by id alone.
func (u projectUpdate) ownsFolder(ctx context.Context, id string) error {
	folders, err := u.folders.ListFolders(ctx, u.id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(folders, func(f *docs.Folder) bool { return f.ID == id }) {
		return fmt.Errorf("%w: doc folder %s is not in this project", apperrs.ErrInvalid, id)
	}
	return nil
}

func (u projectUpdate) rename(ctx context.Context, name, icon *string) error {
	return discard(u.w.Rename(ctx, u.id, name, (*workspace.ProjectIcon)(icon)))
}

func (u projectUpdate) moveProject(ctx context.Context, position int) error {
	p, err := u.w.Get(ctx, u.id)
	if err != nil {
		return err
	}
	projects, err := u.w.List(ctx, p.WorkspaceID)
	if err != nil {
		return err
	}
	return u.w.Reorder(ctx, p.WorkspaceID, moveTo(idsOf(projects, func(p *workspace.Project) string {
		return p.ID
	}), u.id, position))
}

func (u projectUpdate) repoSteps(in projectUpdateIn) []step {
	var steps []step
	for i, r := range in.AddRepos {
		steps = append(steps, step{fmt.Sprintf("add_repos[%d]", i), "", func(ctx context.Context) error {
			return u.w.AddRepo(ctx, u.id, r.Owner, r.Name, r.ConnectorID, workspace.RepoRole(r.Role))
		}})
	}
	for i, r := range in.RemoveRepos {
		steps = append(steps, step{fmt.Sprintf("remove_repos[%d]", i), "project_get lists the project's repositories", func(ctx context.Context) error { return u.removeRepo(ctx, r) }})
	}
	return steps
}

func (u projectUpdate) setIssueSync(ctx context.Context, in issueSyncIn) error {
	owner, name, ok := strings.Cut(in.Repository, "/")
	if !ok {
		return fmt.Errorf("%w: repository is owner/name; project_get lists the project's repositories", apperrs.ErrInvalid)
	}
	c := issuesync.Change{Owner: owner, Repo: name, Label: in.Label, Enabled: in.Enabled}
	if in.Mode != nil {
		mode := issuesync.Mode(*in.Mode)
		c.Mode = &mode
	}
	_, err := u.syncs.Set(ctx, u.id, c)
	return err
}

func (u projectUpdate) secretScanSteps(in secretScanIn) []step {
	var steps []step
	if in.Enabled != nil {
		steps = append(steps, step{"secret_scan.enabled", "", func(ctx context.Context) error {
			owner, name, ok := strings.Cut(in.Repository, "/")
			if !ok {
				return fmt.Errorf("%w: repository is owner/name; project_get lists the project's repositories", apperrs.ErrInvalid)
			}
			return discard(u.scans.Set(ctx, u.id, owner, name, *in.Enabled))
		}})
	}
	for i, id := range in.Dismiss {
		steps = append(steps, step{fmt.Sprintf("secret_scan.dismiss[%d]", i), "", func(ctx context.Context) error {
			return discard(u.scans.Dismiss(ctx, u.id, id, in.Reason))
		}})
	}
	for i, id := range in.Restore {
		steps = append(steps, step{fmt.Sprintf("secret_scan.restore[%d]", i), "", func(ctx context.Context) error {
			return discard(u.scans.Restore(ctx, u.id, id))
		}})
	}
	return steps
}

// removeRepo detaches only this project's repository; the use-case finds a repository by name in any project.
func (u projectUpdate) removeRepo(ctx context.Context, r repoRefIn) error {
	repos, err := u.w.ListRepos(ctx, u.id)
	if err != nil {
		return err
	}
	for _, have := range repos {
		if strings.EqualFold(have.Owner, r.Owner) && strings.EqualFold(have.Name, r.Name) {
			return u.w.RemoveRepo(ctx, have.Owner, have.Name)
		}
	}
	return fmt.Errorf("%w: %s/%s is not a repository of this project", apperrs.ErrInvalid, r.Owner, r.Name)
}

func (u projectUpdate) statusSteps(c *statusChanges) []step {
	if c == nil {
		return nil
	}
	var steps []step
	for i, s := range c.Create {
		steps = append(steps, step{fmt.Sprintf("statuses.create[%d]", i), "", func(ctx context.Context) error {
			return discard(u.w.CreateStatus(ctx, u.id, s.Name, workspace.StatusKind(s.Stage), workspace.StatusIcon(s.Icon)))
		}})
	}
	for i, s := range c.Update {
		steps = append(steps, step{fmt.Sprintf("statuses.update[%d]", i), idHint, func(ctx context.Context) error { return u.updateStatus(ctx, s) }})
	}
	for i, id := range c.Delete {
		steps = append(steps, step{fmt.Sprintf("statuses.delete[%d]", i), idHint, func(ctx context.Context) error {
			current, err := u.w.GetStatus(ctx, id)
			if err != nil {
				return err
			}
			if err := u.owns("status column", id, current.ProjectID); err != nil {
				return err
			}
			return u.w.DeleteStatus(ctx, id)
		}})
	}
	return steps
}

func (u projectUpdate) updateStatus(ctx context.Context, in statusUpdateIn) error {
	current, err := u.w.GetStatus(ctx, in.ID)
	if err != nil {
		return err
	}
	if err := u.owns("status column", in.ID, current.ProjectID); err != nil {
		return err
	}
	return runParts(ctx,
		part{"name, stage or icon", in.Name != nil || in.Stage != nil || in.Icon != nil, func(ctx context.Context) error {
			return discard(u.w.UpdateStatus(ctx, in.ID, in.Name, (*workspace.StatusKind)(in.Stage), (*workspace.StatusIcon)(in.Icon)))
		}},
		part{"position", in.Position != nil, func(ctx context.Context) error {
			statuses, err := u.w.ListStatusesByProject(ctx, u.id)
			if err != nil {
				return err
			}
			order := moveTo(idsOf(statuses, func(s *workspace.Status) string { return s.ID }), in.ID, *in.Position)
			return u.w.ReorderStatuses(ctx, u.id, order)
		}})
}

func (u projectUpdate) categorySteps(c *categoryChanges) []step {
	if c == nil {
		return nil
	}
	var steps []step
	for i, cat := range c.Create {
		steps = append(steps, step{fmt.Sprintf("categories.create[%d]", i), "", func(ctx context.Context) error {
			return discard(u.w.CreateCategory(ctx, u.id, cat.Name, colors.Color(cat.Color), cat.days()))
		}})
	}
	for i, cat := range c.Update {
		steps = append(steps, step{fmt.Sprintf("categories.update[%d]", i), idHint, func(ctx context.Context) error { return u.updateCategory(ctx, cat) }})
	}
	for i, id := range c.Delete {
		steps = append(steps, step{fmt.Sprintf("categories.delete[%d]", i), idHint, func(ctx context.Context) error {
			current, err := u.w.GetCategory(ctx, id)
			if err != nil {
				return err
			}
			if err := u.owns("category", id, current.ProjectID); err != nil {
				return err
			}
			return u.w.DeleteCategory(ctx, id)
		}})
	}
	return steps
}

func (u projectUpdate) updateCategory(ctx context.Context, in categoryUpdateIn) error {
	current, err := u.w.GetCategory(ctx, in.ID)
	if err != nil {
		return err
	}
	if err := u.owns("category", in.ID, current.ProjectID); err != nil {
		return err
	}
	return runParts(ctx,
		part{"name, color or days", in.Name != nil || in.Color != nil || in.days() != nil, func(ctx context.Context) error {
			return discard(u.w.UpdateCategory(ctx, in.ID, in.Name, (*colors.Color)(in.Color), in.days()))
		}},
		part{"position", in.Position != nil, func(ctx context.Context) error {
			cats, err := u.w.ListCategoriesByProject(ctx, u.id)
			if err != nil {
				return err
			}
			order := moveTo(idsOf(cats, func(c *workspace.Category) string { return c.ID }), in.ID, *in.Position)
			return u.w.ReorderCategories(ctx, u.id, order)
		}})
}

func (u projectUpdate) ticketTypeSteps(c *ticketTypeChanges) []step {
	if c == nil {
		return nil
	}
	var steps []step
	for i, tt := range c.Create {
		steps = append(steps, step{fmt.Sprintf("ticket_types.create[%d]", i), "", func(ctx context.Context) error { return u.createTicketType(ctx, tt) }})
	}
	for i, tt := range c.Update {
		steps = append(steps, step{fmt.Sprintf("ticket_types.update[%d]", i), idHint, func(ctx context.Context) error { return u.updateTicketType(ctx, tt) }})
	}
	for i, id := range c.Delete {
		steps = append(steps, step{fmt.Sprintf("ticket_types.delete[%d]", i), idHint, func(ctx context.Context) error {
			current, err := u.w.GetTicketType(ctx, id)
			if err != nil {
				return err
			}
			if err := u.owns("ticket type", id, current.ProjectID); err != nil {
				return err
			}
			return u.w.DeleteTicketType(ctx, id)
		}})
	}
	return steps
}

func (u projectUpdate) createTicketType(ctx context.Context, in ticketTypeCreateIn) error {
	var created *workspace.TicketType
	return runParts(ctx,
		part{"name", true, func(ctx context.Context) (err error) {
			created, err = u.w.CreateTicketType(ctx, u.id, in.Name, colors.Color(in.Color))
			return err
		}},
		part{"body_template", in.BodyTemplate != "", func(ctx context.Context) error {
			return discard(u.w.SetTicketTypeTemplate(ctx, created.ID, in.BodyTemplate))
		}})
}

func (u projectUpdate) updateTicketType(ctx context.Context, in ticketTypeUpdateIn) error {
	current, err := u.w.GetTicketType(ctx, in.ID)
	if err != nil {
		return err
	}
	if err := u.owns("ticket type", in.ID, current.ProjectID); err != nil {
		return err
	}
	return runParts(ctx,
		part{"name or color", in.Name != nil || in.Color != nil, func(ctx context.Context) error {
			return discard(u.w.RenameTicketType(ctx, in.ID, in.Name, (*colors.Color)(in.Color)))
		}},
		part{"body_template", in.BodyTemplate != nil, func(ctx context.Context) error {
			return discard(u.w.SetTicketTypeTemplate(ctx, in.ID, *in.BodyTemplate))
		}},
		part{"done_checklist", in.DoneChecklist != nil, func(ctx context.Context) error {
			return discard(u.w.SetTicketTypeDoneChecklist(ctx, in.ID, *in.DoneChecklist))
		}},
		part{"position", in.Position != nil, func(ctx context.Context) error {
			types, err := u.w.ListTicketTypesByProject(ctx, u.id)
			if err != nil {
				return err
			}
			order := moveTo(idsOf(types, func(tt *workspace.TicketType) string { return tt.ID }), in.ID, *in.Position)
			return u.w.ReorderTicketTypes(ctx, u.id, order)
		}})
}

// owns refuses a column, category, or type of another project, which the use-cases would change by id alone.
func (u projectUpdate) owns(kind, id, projectID string) error {
	if projectID == u.id {
		return nil
	}
	return fmt.Errorf("%w: %s %s is not in this project", apperrs.ErrInvalid, kind, id)
}

// valueOr overlays a sent patch field on the stored value.
func valueOr[T any](sent *T, current T) T {
	if sent != nil {
		return *sent
	}
	return current
}

func idsOf[T any](items []T, id func(T) string) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = id(item)
	}
	return out
}

// pairLabel names which of a step's two fields were sent.
func pairLabel(first string, firstSent bool, second string, secondSent bool) string {
	if firstSent && secondSent {
		return first + ", " + second
	}
	if firstSent {
		return first
	}
	return second
}

func projectViews(ctx context.Context, t *tickets.Service, projectID string) ([]viewResult, error) {
	vs, err := t.ListViews(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]viewResult, 0, len(vs))
	for _, v := range vs {
		out = append(out, viewResult{ID: v.ID, Name: v.Name, Shared: v.Shared, Owner: v.OwnerLogin})
	}
	return out, nil
}
