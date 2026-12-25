package docs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/textedit"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// AccessChecker is the slice of access docs consumes, defined consumer-side so docs never imports it (ADR 0017).
type AccessChecker interface {
	Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error)
	// CanDocs answers Can for each of docIDs, all in projectID, at the cost of one check.
	CanDocs(ctx context.Context, userID, projectID string, docIDs []string, action permissions.Action) (map[string]bool, error)
	// RequireProject checks the caller holds action in projectID's workspace; permissions.Member asks for membership.
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	// CallerProjects lists the projects RequireProject lets the caller act in with action; all is true for any project.
	CallerProjects(ctx context.Context, action permissions.Action) (projectIDs []string, all bool, err error)
	// DocsWith is the docs userID may act on with action, in projectID when named: a project set, and the folders and
	// docs whose own rules turn it.
	DocsWith(ctx context.Context, userID, projectID string, action permissions.Action) (permissions.DocReach, error)
	// RefuseDoc is the forbidden answer to userID's action on docID, naming the rule or role that refused it.
	RefuseDoc(ctx context.Context, userID, docID string, action permissions.Action) error
	// CanBeforeTrash answers Can as if docID were not in the trash.
	CanBeforeTrash(ctx context.Context, userID, docID string, action permissions.Action) bool
}

// AttachmentsCopier duplicates a doc's attachments under a clone's id; docs never imports attachments (ADR 0017).
type AttachmentsCopier interface {
	ListOwnerIDs(ctx context.Context, docID string) ([]string, error)
	CopyOwnerWithIDs(ctx context.Context, fromDocID, toDocID string, idMap map[string]string) error
}

// LiveSessions fences a body write against the doc's open editing session and resets the session after it, so the
// write wins; docs never imports collab (ADR 0017).
type LiveSessions interface {
	Reset(ctx context.Context, docID string, write func(context.Context) error) error
}

// SnippetRunes bounds the list preview storage writes with each body; changing it needs a migration rewriting the stored ones.
const SnippetRunes = 140

// Service is the docs use-case layer (ADR 0019); permission checks run here so every adapter inherits them.
type Service struct {
	repo        Repo
	access      AccessChecker
	attachments AttachmentsCopier
	live        LiveSessions
	clarify     ClarifyGate
	runs        RunningPlays
	retros      Retrospectives
	publishing  Publishing
	meaning     Meaning
	privateRuns PrivateRuns
	// mirrors, mirrorTargets and pusher write docs out to a repository (ADR 0301); nil leaves mirroring off.
	mirrors       MirrorStore
	mirrorTargets MirrorTargets
	pusher        MirrorPusher
	// searches holds a place for each public search running now; texts caches the public words it matches.
	searches chan struct{}
	texts    *pageTexts
	now      func() time.Time
	// changingFolders has a folder's name, place and review changed one after the other.
	changingFolders turns.Turns
	// sharing has a doc's share links counted and added one after the other, since one past the limit would not be listed.
	sharing turns.Turns
}

// NewService wires the docs use-cases over the given repo, access checker, and attachment copier (for Clone).
func NewService(repo Repo, access AccessChecker, attachments AttachmentsCopier) *Service {
	return &Service{repo: repo, access: access, attachments: attachments, now: time.Now}
}

// Meaning turns a search's text into what stored vectors are compared with; nil answers by words alone.
type Meaning interface {
	Near(ctx context.Context, text string, patience meaning.Patience) (near *meaning.Query, later bool)
}

// SetMeaning wires search by meaning; without it a query finds words alone.
func (s *Service) SetMeaning(m Meaning) {
	s.meaning = m
}

// SetLiveSessions wires the editing sessions a body write must win over; without it a write touches only the doc.
func (s *Service) SetLiveSessions(live LiveSessions) {
	s.live = live
}

// Create validates and persists a new doc in its project's default folder; see CreateInFolder.
func (s *Service) Create(ctx context.Context, projectID, title, body string) (*Doc, error) {
	return s.CreateInFolder(ctx, projectID, "", title, body)
}

// CreateInFolder persists a new doc (v1) in folderID, or the project's default folder when empty, enqueuing
// doc.created and granting the creator full permissions.
func (s *Service) CreateInFolder(ctx context.Context, projectID, folderID, title, body string) (*Doc, error) {
	return s.CreateWithID(ctx, ids.New(), projectID, folderID, title, body)
}

// CreateWithID is CreateInFolder with the doc's id chosen by the caller, as an import derives it; a doc that already
// has the id is ErrConflict.
func (s *Service) CreateWithID(ctx context.Context, id, projectID, folderID, title, body string) (*Doc, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required — create a project before creating docs", apperrs.ErrInvalid)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	if err := limits.Name("a doc's title", title, ""); err != nil {
		return nil, err
	}
	body, err := richtext.Normalize(body)
	if err != nil {
		return nil, fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
	}
	if err := richtext.Fits("a doc", body, ""); err != nil {
		return nil, err
	}
	folderID, err = s.folderIn(ctx, projectID, folderID)
	if err != nil {
		return nil, err
	}
	if err := s.requireFolderDocs(ctx, projectID, folderID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	if err := s.requireCreateReviewed(ctx, folderID); err != nil {
		return nil, err
	}
	if err := s.requireIntoPublic(ctx, projectID, folderID); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	d := &Doc{
		ID:        id,
		ProjectID: projectID,
		FolderID:  folderID,
		Title:     title,
		Body:      body,
		Version:   1,
		CreatedBy: actor.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.persistNew(ctx, d, richtext.PersonMentions(d.Body)); err != nil {
		return nil, err
	}
	return d, nil
}

// persistNew writes a new doc with its doc.created event and grants its author full permissions on it.
func (s *Service) persistNew(ctx context.Context, d *Doc, mentioned []string) error {
	d.Settler = settler(ctx, true)
	d.Via = viaOf(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCreated, Payload: CreatedEvent{Doc: *d, ActorID: d.CreatedBy, MentionedUserIDs: mentioned}}
	if s.access != nil {
		d.CreatorHolds = permissions.CreatorGrant
	}
	if err := s.repo.Create(ctx, d, evt); err != nil {
		return fmt.Errorf("create doc: %w", err)
	}
	return nil
}

// Clone copies a doc, with its attachments, into destinationProjectID's default folder as a new doc with a fresh
// history; an empty destination duplicates it beside the original with " (copy)" on the title. Needs docs:read and
// docs:clone on the source and docs:write in the destination project.
func (s *Service) Clone(ctx context.Context, id, destinationProjectID string) (*Doc, error) {
	source, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.require(ctx, source.ID, permissions.DocsClone); err != nil {
		return nil, err
	}
	title, folderID := source.Title, ""
	destinationProjectID = strings.TrimSpace(destinationProjectID)
	if destinationProjectID == "" || destinationProjectID == source.ProjectID {
		destinationProjectID, folderID = source.ProjectID, source.FolderID
		title = limits.NameWith(title, " (copy)")
	}
	folderID, err = s.folderIn(ctx, destinationProjectID, folderID)
	if err != nil {
		return nil, err
	}
	if err := s.requireFolderDocs(ctx, destinationProjectID, folderID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	if err := s.requireCreateReviewed(ctx, folderID); err != nil {
		return nil, err
	}
	if err := s.requireIntoPublic(ctx, destinationProjectID, folderID); err != nil {
		return nil, err
	}
	idMap, err := s.attachmentIDMap(ctx, source.ID)
	if err != nil {
		return nil, fmt.Errorf("list attachments for doc %s: %w", id, err)
	}
	body, err := richtext.RewriteAttachmentRefs(source.Body, idMap)
	if err != nil {
		return nil, fmt.Errorf("rewrite attachment refs for doc %s: %w", id, err)
	}
	now := s.now().UTC()
	clone := &Doc{
		ID: ids.New(), ProjectID: destinationProjectID, FolderID: folderID, Title: title, Body: body,
		Version: 1, CreatedBy: actorID(ctx), CreatedAt: now, UpdatedAt: now,
	}
	if err := s.persistNew(ctx, clone, nil); err != nil {
		return nil, err
	}
	if len(idMap) > 0 {
		if err := s.attachments.CopyOwnerWithIDs(ctx, source.ID, clone.ID, idMap); err != nil {
			return nil, fmt.Errorf("copy attachments for doc clone %s: %w", id, err)
		}
	}
	return clone, nil
}

// attachmentIDMap pre-assigns a fresh id per attachment, so the clone's body can point at the copies before they exist.
func (s *Service) attachmentIDMap(ctx context.Context, docID string) (map[string]string, error) {
	if s.attachments == nil {
		return nil, nil
	}
	oldIDs, err := s.attachments.ListOwnerIDs(ctx, docID)
	if err != nil || len(oldIDs) == 0 {
		return nil, err
	}
	idMap := make(map[string]string, len(oldIDs))
	for _, oldID := range oldIDs {
		idMap[oldID] = ids.New()
	}
	return idMap, nil
}

type viaMCPKey struct{}

// viaMCP is the via of a version saved through an MCP tool call, as for memories (ADR 0049).
const viaMCP = "mcp"

// withViaMCP marks a call as an agent's over MCP, whose saves never settle a doc.
func withViaMCP(ctx context.Context) context.Context {
	return context.WithValue(ctx, viaMCPKey{}, true)
}

// RunningPlays finds a person's play run on a target, crediting their MCP saves to it; docs never imports plays (ADR 0017).
type RunningPlays interface {
	RunningOn(ctx context.Context, userID, targetType, targetID string) (label, trailID string, ok bool, err error)
}

// Retrospectives writes a resolved episode's retrospective into a doc, so docs never imports deploy (ADR 0017).
type Retrospectives interface {
	// WriteRetrospective returns the doc and a note: that it was written before, or how many lines it left out.
	WriteRetrospective(ctx context.Context, episodeID, folderID string) (docID, note string, err error)
}

// SetRetrospectives wires doc_create's episode_id; without it every episode is not found.
func (s *Service) SetRetrospectives(r Retrospectives) { s.retros = r }

// SetRunningPlays wires the run lookup; without it an MCP save is always credited to the person's agent.
func (s *Service) SetRunningPlays(r RunningPlays) { s.runs = r }

type playLabelKey struct{}

// playRunTarget is the plays domain's target type for a doc.
const playRunTarget = "doc"

// withViaMCPOn marks a call as an agent's over MCP on a doc and, when the person has a play running on it, as that run's.
func (s *Service) withViaMCPOn(ctx context.Context, docID string) context.Context {
	ctx = withViaMCP(ctx)
	a, _ := identity.ActorFromCtx(ctx)
	if s.runs == nil || a.ID == "" || a.Automation != nil {
		return ctx
	}
	label, _, ok, err := s.runs.RunningOn(ctx, a.ID, playRunTarget, docID)
	if err != nil {
		logging.FromCtx(ctx).Warn("find the play run behind an MCP save", "doc", docID, "error", err)
		return ctx
	}
	if !ok {
		return ctx
	}
	return context.WithValue(ctx, playLabelKey{}, label)
}

// settler is who an edit settles the doc for: "" when nothing changed or an agent, automation, or the server made it.
func settler(ctx context.Context, edited bool) string {
	a, ok := identity.ActorFromCtx(ctx)
	if !edited || !ok || a.Automation != nil || ctx.Value(viaMCPKey{}) != nil {
		return ""
	}
	return a.ID
}

// viaOf is a version's via: the automation's name, the running play's label, "mcp" for an agent's call, else "".
func viaOf(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	if a.Automation != nil {
		return a.Automation.Name
	}
	if label, ok := ctx.Value(playLabelKey{}).(string); ok {
		return label
	}
	if ctx.Value(viaMCPKey{}) != nil {
		return viaMCP
	}
	return ""
}

// actorID is the authenticated user behind ctx, or "" for a caller without one.
func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}

// Get returns a doc by id; a user without the read bit gets ErrNotFound, though a mention pill still shows its title.
func (s *Service) Get(ctx context.Context, id string) (*Doc, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get doc %s: %w", id, err)
	}
	if err := s.require(ctx, d.ID, permissions.DocsRead); err != nil {
		return nil, err
	}
	return d, nil
}

// List returns every doc the actor may read, oldest first.
func (s *Service) List(ctx context.Context) ([]*DocListItem, error) {
	ds, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list docs: %w", err)
	}
	return s.toListItems(ctx, ds)
}

// ListByProject returns the docs in a project, oldest first, each naming its folder (ADR 0096).
func (s *Service) ListByProject(ctx context.Context, projectID string) ([]*DocListItem, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	ds, err := s.repo.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list docs for project %s: %w", projectID, err)
	}
	return s.toListItems(ctx, ds)
}

// InProject keeps those of ids that ListByProject would show the caller.
func (s *Service) InProject(ctx context.Context, projectID string, ids []string) ([]string, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	kept, err := s.repo.IDsInProject(ctx, projectID, ids)
	if err != nil {
		return nil, fmt.Errorf("list docs for project %s: %w", projectID, err)
	}
	ds := make([]*Doc, len(kept))
	for i, id := range kept {
		ds[i] = &Doc{ID: id, ProjectID: projectID}
	}
	if ds, err = s.readable(ctx, ds); err != nil {
		return nil, err
	}
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.ID
	}
	return out, nil
}

// PageDocs returns one window of the docs f keeps that the caller may read, and how many there are: oldest first, or by
// relevance for a query. It is filtered in SQL, a doc's own rules included, so the total counts only what the pages
// hold (ADR 0140), and a doc they cannot read is left out (ADR 0148).
func (s *Service) PageDocs(ctx context.Context, f DocFilter, w paging.Window) ([]*DocListItem, int, error) {
	f, scope, err := s.asked(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	return s.page(ctx, f, scope, w.Clamped())
}

func (s *Service) page(ctx context.Context, f DocFilter, scope DocScope, w paging.Window) ([]*DocListItem, int, error) {
	ds, total, err := s.repo.Page(ctx, f, scope, w)
	if err != nil {
		return nil, 0, fmt.Errorf("list docs: %w", err)
	}
	items, err := s.listItems(ctx, ds)
	return items, total, err
}

// SearchDocs is PageDocs with what is close in meaning to f.Query after the last doc that holds its words, each marked
// ByMeaning, while the Owner has search by meaning on (ADR 0550). It meets the same filters and access.
func (s *Service) SearchDocs(ctx context.Context, f DocFilter, w paging.Window) (meaning.Found[*DocListItem], error) {
	w = w.Clamped()
	f, scope, err := s.asked(ctx, f)
	if err != nil {
		return meaning.Found[*DocListItem]{}, err
	}
	items, words, err := s.page(ctx, f, scope, w)
	if err != nil {
		return meaning.Found[*DocListItem]{}, err
	}
	var closeTo []string
	if s.meaning != nil && f.Query != "" && !f.Trash {
		near, _ := s.meaning.Near(ctx, f.Query, meaning.Quick)
		if near != nil {
			if closeTo, err = s.repo.CloseTo(ctx, f, scope, near); err != nil {
				return meaning.Found[*DocListItem]{}, err
			}
		}
	}
	return meaning.After(items, words, closeTo, w, func(ids []string) ([]*DocListItem, error) {
		// Read under the same access as the page, in the order of ids.
		found, _, err := s.page(ctx, DocFilter{IDs: ids}, scope, paging.Window{Limit: len(ids)})
		slices.SortFunc(found, func(a, b *DocListItem) int { return cmp.Compare(slices.Index(ids, a.ID), slices.Index(ids, b.ID)) })
		for _, d := range found {
			d.ByMeaning = true
		}
		return found, err
	})
}

// asked is f checked, with the docs the caller may see listed.
func (s *Service) asked(ctx context.Context, f DocFilter) (DocFilter, DocScope, error) {
	if f.Query != "" && strings.TrimSpace(f.Query) == "" {
		return f, DocScope{}, fmt.Errorf("%w: query is required", apperrs.ErrInvalid)
	}
	f.Query = strings.TrimSpace(f.Query)
	scope, err := s.listScope(ctx, f.Query != "" || f.Trash, f.ProjectID, listAction(f))
	return f, scope, err
}

// CloseTo returns the ids of the workspace's docs nearest in meaning to query's near that hold none of its words and that
// the caller may read, the closest first.
func (s *Service) CloseTo(ctx context.Context, workspaceID, query string, near *meaning.Query) ([]string, error) {
	scope, err := s.listScope(ctx, true, "", permissions.DocsRead)
	if err != nil {
		return nil, err
	}
	return s.repo.CloseTo(ctx, DocFilter{WorkspaceID: workspaceID, Query: query}, scope, near)
}

// listAction is what a list needs on each doc it shows: reading it, or for the trash, deleting it.
func listAction(f DocFilter) permissions.Action {
	if f.Trash {
		return permissions.DocsDelete
	}
	return permissions.DocsRead
}

// listScope is the projects whose docs the caller may see listed and, within them, the docs they may act on with
// action; a search or the trash with no person to check reads nothing, as a single doc read does.
func (s *Service) listScope(ctx context.Context, search bool, projectID string, action permissions.Action) (DocScope, error) {
	if s.access == nil && search {
		return DocScope{Read: &permissions.DocReach{}}, nil
	}
	if s.access == nil {
		return DocScope{All: permissions.Ungated(ctx) == nil}, nil
	}
	projectIDs, all, err := s.access.CallerProjects(ctx, permissions.Member)
	if err != nil {
		return DocScope{}, fmt.Errorf("list docs: %w", err)
	}
	scope := DocScope{All: all, ProjectIDs: projectIDs}
	if all && !search {
		return scope, nil
	}
	actor, _ := identity.ActorFromCtx(ctx)
	read, err := s.access.DocsWith(ctx, actor.ID, projectID, action)
	if err != nil {
		return DocScope{}, fmt.Errorf("list docs: %w", err)
	}
	scope.Read = &read
	return scope, nil
}

// toListItems lists the docs the caller may read, one read check per project rather than one per doc.
func (s *Service) toListItems(ctx context.Context, ds []*Doc) ([]*DocListItem, error) {
	ds, err := s.readable(ctx, ds)
	if err != nil {
		return nil, err
	}
	return s.listItems(ctx, ds)
}

// readable keeps the docs the caller may read; only their ids and projects are needed.
func (s *Service) readable(ctx context.Context, ds []*Doc) ([]*Doc, error) {
	ds, err := permissions.Filter(ds, func(d *Doc) string { return d.ProjectID }, func(projectID string) error {
		return s.requireProject(ctx, projectID, permissions.Member)
	})
	if err != nil {
		return nil, err
	}
	reads, err := s.canEach(ctx, ds, permissions.DocsRead)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ds, func(d *Doc) bool { return !reads[d.ID] }), nil
}

// listItems shows each doc, every one of which the caller may read.
func (s *Service) listItems(ctx context.Context, ds []*Doc) ([]*DocListItem, error) {
	ids := make([]string, 0, len(ds))
	for _, d := range ds {
		ids = append(ids, d.ID)
	}
	closed, err := s.repo.ClosedClarifications(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list docs: %w", err)
	}
	out := make([]*DocListItem, 0, len(ds))
	for _, d := range ds {
		item := &DocListItem{
			ID:                  d.ID,
			ProjectID:           d.ProjectID,
			FolderID:            d.FolderID,
			Title:               d.Title,
			Version:             d.Version,
			Archived:            d.Archived,
			Locked:              d.Locked,
			CanOpen:             true,
			CreatedAt:           d.CreatedAt,
			UpdatedAt:           d.UpdatedAt,
			CreatedBy:           d.CreatedBy,
			Snippet:             d.Snippet,
			ClarificationClosed: closed[d.ID],
		}
		if d.DeletedAt != nil {
			purge := d.DeletedAt.Add(TrashRetention)
			item.CanOpen, item.DeletedAt, item.DeletedBy, item.PurgeAt = false, d.DeletedAt, d.DeletedBy, &purge
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) requireProject(ctx context.Context, projectID string, action permissions.Action) error {
	if s.access == nil {
		return permissions.Ungated(ctx)
	}
	return s.access.RequireProject(ctx, projectID, action)
}

// Update replaces the title/body, bumps the version, appends a version row unless nothing changed since the newest one,
// and enqueues doc.updated; requires the edit bit.
func (s *Service) Update(ctx context.Context, id, title, body string) (*Doc, error) {
	return s.update(ctx, id, &title, &body, saveOpts{})
}

// ApplyEdits is the body doc_get shows with edits applied, ready for UpdateEdited with the version it was applied to;
// it needs the edit bit, like the save.
func (s *Service) ApplyEdits(ctx context.Context, id string, edits []textedit.Edit) (string, int, error) {
	if strings.TrimSpace(id) == "" {
		return "", 0, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return "", 0, fmt.Errorf("edit doc %s: %w", id, err)
	}
	if err := s.require(ctx, current.ID, permissions.DocsWrite); err != nil {
		return "", 0, err
	}
	md, err := richtext.ToMarkdown(current.Body)
	if err != nil {
		return "", 0, fmt.Errorf("render doc %s: %w", id, err)
	}
	body, err := textedit.Apply(md, edits)
	if err != nil {
		return "", 0, fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	return body, current.Version, nil
}

// UpdateEdited is Update for a body ApplyEdits built on version basedOn: a save landing in between refuses it as a
// conflict, so the edits are applied again to the newer text instead of overwriting it. A nil title or body is not
// written, so what someone else saved there meanwhile stays; basedOn 0 checks nothing.
func (s *Service) UpdateEdited(ctx context.Context, id string, title, body *string, basedOn int) (*Doc, error) {
	return s.update(ctx, id, title, body, saveOpts{basedOn: basedOn})
}

// saveOpts is what a save records beyond its text: the version a restore copied, or the change request it applies.
type saveOpts struct {
	restoredFrom int
	basedOn      int
	accepting    *ChangeAcceptance
	events       []eventbus.OutboxEvent
}

// update is Update with what opts records, writing only the title or body that is given and differs from the one read.
func (s *Service) update(ctx context.Context, id string, title, body *string, opts saveOpts) (*Doc, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if title != nil && strings.TrimSpace(*title) == "" {
		return nil, fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
	}
	newBody, err := normalizeGiven(body)
	if err != nil {
		return nil, err
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("update doc %s: %w", id, err)
	}
	if err := s.require(ctx, current.ID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	if current.Locked {
		return nil, errLocked(current.ID)
	}
	read := *current
	if title != nil {
		current.Title = strings.TrimSpace(*title)
	}
	if body != nil {
		current.Body = newBody
		if !richtext.IsStructured(*body) {
			current.Body = richtext.KeepTableSizes(read.Body, newBody)
		}
	}
	// A restored version was stored once already.
	if opts.restoredFrom == 0 {
		if err := saveFits(&read, current.Title, current.Body); err != nil {
			return nil, err
		}
	}
	mentioned := richtext.AddedPersonMentions(read.Body, current.Body)
	current.KeepTitle, current.KeepBody = current.Title == read.Title, current.Body == read.Body
	current.Settler = settler(ctx, !current.KeepTitle || !current.KeepBody)
	current.RestoredFrom = opts.restoredFrom
	current.Accepting = opts.accepting
	current.BasedOn = opts.basedOn
	current.KeepPrivate = s.writesPrivately(ctx)
	current.UpdatedAt = s.now().UTC()
	if err := s.persistUpdate(ctx, current, mentioned, opts.events...); err != nil {
		return nil, fmt.Errorf("update doc %s: %w", id, err)
	}
	return current, nil
}

// saveFits holds a save's title and body to the length limits (ADR 0604).
func saveFits(read *Doc, title, body string) error {
	if err := limits.Name("a doc's title", title, read.Title); err != nil {
		return err
	}
	return richtext.Fits("a doc", body, read.Body)
}

func normalizeGiven(body *string) (string, error) {
	if body == nil {
		return "", nil
	}
	normalized, err := richtext.Normalize(*body)
	if err != nil {
		return "", fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
	}
	return normalized, nil
}

// persistUpdate saves an edit unless it skips review; a new body goes through the live session reset, so an open
// editor cannot overwrite it.
func (s *Service) persistUpdate(ctx context.Context, d *Doc, mentioned []string, extra ...eventbus.OutboxEvent) error {
	if err := s.requireReviewed(ctx, d); err != nil {
		return err
	}
	write := func(ctx context.Context) error {
		return s.repo.Update(ctx, d, actorID(ctx), viaOf(ctx), updatedEvents(ctx, mentioned, extra...))
	}
	if d.KeepBody || s.live == nil {
		return write(ctx)
	}
	return s.live.Reset(ctx, d.ID, write)
}

// updatedEvents is a save's doc.updated, carrying the doc as stored, and what else it records.
func updatedEvents(ctx context.Context, mentioned []string, extra ...eventbus.OutboxEvent) SavedEvents {
	return func(saved Doc) []eventbus.OutboxEvent {
		return append([]eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicUpdated, Payload: UpdatedEvent{Doc: saved, ActorID: actorID(ctx), MentionedUserIDs: mentioned}}}, extra...)
	}
}

// Archive marks a doc archived (hidden from search), requiring the archive bit; Restore is the inverse.
func (s *Service) Archive(ctx context.Context, id string) (*Doc, error) {
	return s.setArchived(ctx, id, true)
}

// ArchiveUnasked archives a doc for the server itself, asking nobody's rights: what an ended import wrote and never filled,
// whose person may hold none any more.
func (s *Service) ArchiveUnasked(ctx context.Context, id string) error {
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get doc %s: %w", id, err)
	}
	_, err = s.storeArchived(ctx, current, true)
	return err
}

func (s *Service) Restore(ctx context.Context, id string) (*Doc, error) {
	return s.setArchived(ctx, id, false)
}

func (s *Service) setArchived(ctx context.Context, id string, archived bool) (*Doc, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get doc %s: %w", id, err)
	}
	if err := s.require(ctx, current.ID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	if !archived {
		if err := s.requireIntoPublic(ctx, current.ProjectID, current.FolderID); err != nil {
			return nil, err
		}
		if err := s.requireLinksRevived(ctx, current); err != nil {
			return nil, err
		}
	}
	return s.storeArchived(ctx, current, archived)
}

func (s *Service) storeArchived(ctx context.Context, current *Doc, archived bool) (*Doc, error) {
	current.Archived = archived
	current.UpdatedAt = s.now().UTC()
	if err := s.repo.SetArchived(ctx, current.ID, archived, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: UpdatedEvent{Doc: *current, ActorID: actorID(ctx)}}); err != nil {
		return nil, fmt.Errorf("archive doc %s: %w", current.ID, err)
	}
	return current, nil
}

// Lock makes a doc read-only for everyone until Unlock, requiring docs:lock; archive, clone, and delete still work.
func (s *Service) Lock(ctx context.Context, id string) (*Doc, error) {
	return s.setLocked(ctx, id, true)
}

func (s *Service) Unlock(ctx context.Context, id string) (*Doc, error) {
	return s.setLocked(ctx, id, false)
}

func (s *Service) setLocked(ctx context.Context, id string, locked bool) (*Doc, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get doc %s: %w", id, err)
	}
	if err := s.require(ctx, current.ID, permissions.DocsLock); err != nil {
		return nil, err
	}
	if err := s.persistLocked(ctx, current, locked); err != nil {
		return nil, err
	}
	return current, nil
}

// LockForPlay locks a doc as a doc play starts on it, with no check of its own: the run's start already checked the
// starter, and the lock comes with the run (ADR 0107). It reports whether the doc was unlocked until now.
func (s *Service) LockForPlay(ctx context.Context, id string) (bool, error) {
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return false, fmt.Errorf("get doc %s: %w", id, err)
	}
	if current.Locked {
		return false, nil
	}
	if err := s.persistLocked(ctx, current, true); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) persistLocked(ctx context.Context, d *Doc, locked bool) error {
	d.Locked = locked
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUpdated, Payload: UpdatedEvent{Doc: *d, ActorID: actorID(ctx), LockChanged: true}}
	if err := s.repo.SetLocked(ctx, d.ID, locked, unlessTrashed(d, evt)...); err != nil {
		return fmt.Errorf("lock doc %s: %w", d.ID, err)
	}
	return nil
}

// unlessTrashed keeps a doc in the trash silent, since an event names it (ADR 0248); doc.restored brings what changed.
func unlessTrashed(d *Doc, evts ...eventbus.OutboxEvent) []eventbus.OutboxEvent {
	if d.DeletedAt != nil {
		return nil
	}
	return evts
}

// Locked reports whether a doc refuses edits; the collab relay asks per update, having checked access at join.
func (s *Service) Locked(ctx context.Context, id string) (bool, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return false, fmt.Errorf("get doc %s: %w", id, err)
	}
	return d.Locked, nil
}

// SavedText is the doc's stored body for its live room, and whether it is blank; the hub has asked who may join.
func (s *Service) SavedText(ctx context.Context, id string) (body string, blank bool, err error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return "", false, fmt.Errorf("get doc %s: %w", id, err)
	}
	return d.Body, richtext.Blank(d.Body), nil
}

func errLocked(id string) error {
	return fmt.Errorf("%w: doc %s is locked; unlock it before changing its title or body", apperrs.ErrConflict, id)
}

// Delete moves a doc to the trash, requiring the delete bit: it reads as gone everywhere but the trash, and nothing it
// holds is lost until Purge or the retention sweep deletes it for good (ADR 0248).
func (s *Service) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("delete doc %s: %w", id, err)
	}
	if err := s.require(ctx, d.ID, permissions.DocsDelete); err != nil {
		return err
	}
	now := s.now().UTC()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTrashed, Payload: TrashedEvent{ID: d.ID, ProjectID: d.ProjectID, ActorID: actorID(ctx), PurgeAt: now.Add(TrashRetention)}}
	if err := s.repo.Trash(ctx, d.ID, actorID(ctx), now, evt); err != nil {
		return fmt.Errorf("delete doc %s: %w", id, err)
	}
	return nil
}

// trashed reads a doc in the trash for someone who may delete it; to anyone else it does not exist.
func (s *Service) trashed(ctx context.Context, id string) (*Doc, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	d, err := s.repo.GetTrashed(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("doc %s in the trash: %w", id, err)
	}
	err = permissions.Told(ctx, func(ctx context.Context) error {
		if !s.can(ctx, d.ID, permissions.DocsDelete) {
			return fmt.Errorf("%w: doc %s in the trash", apperrs.ErrNotFound, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

// Consent a person gives: an agent able to trash and then purge would make the trash promise nothing.
var errPurgeOnOwnDevice = fmt.Errorf("%w: delete a doc for good from the Trash in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Purge deletes a doc in the trash for good, requiring the delete bit, and publishes doc.deleted; a live doc is never
// purged in one step, so it must be deleted to the trash first. It takes a person's own web or phone session (ADR 0248).
func (s *Service) Purge(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	d, err := s.trashed(ctx, id)
	if err != nil {
		return err
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeleted, Payload: DeletedEvent{ID: d.ID, Title: d.Title, ProjectID: d.ProjectID}}
	if err := s.repo.Delete(ctx, d.ID, evt); err != nil {
		return fmt.Errorf("purge doc %s: %w", id, err)
	}
	return nil
}

// RestoreFromTrash makes a trashed doc live again, whole, in the folder it was deleted from, or the project's default
// folder when that folder is gone; it requires the delete bit, as only who could delete the doc sees it in the trash.
func (s *Service) RestoreFromTrash(ctx context.Context, id string) (*RestoredDoc, error) {
	d, err := s.trashed(ctx, id)
	if err != nil {
		return nil, err
	}
	folderID, err := s.folderIn(ctx, d.ProjectID, d.FolderID)
	gone := errors.Is(err, apperrs.ErrInvalid)
	if gone {
		folderID, err = s.folderIn(ctx, d.ProjectID, "")
	}
	if err != nil {
		return nil, err
	}
	// Back where it was deleted from is no move; into the default folder for want of its own is one.
	if gone {
		if err := s.requireMoveReviewed(ctx, folderID); err != nil {
			return nil, err
		}
	}
	if !d.Archived {
		if err := s.requireIntoPublic(ctx, d.ProjectID, folderID); err != nil {
			return nil, err
		}
		if err := s.requireLinksRevived(ctx, d); err != nil {
			return nil, err
		}
	}
	d.FolderID, d.DeletedAt, d.DeletedBy = folderID, nil, ""
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRestored, Payload: RestoredEvent{Doc: *d, FolderGone: gone, ActorID: actorID(ctx)}}
	err = s.repo.RestoreFromTrash(ctx, d.ID, folderID, evt)
	if errors.Is(err, apperrs.ErrInvalid) && !gone {
		// Its folder was deleted since it was read, so this time round it is gone.
		return s.RestoreFromTrash(ctx, id)
	}
	if err != nil {
		return nil, fmt.Errorf("restore doc %s from the trash: %w", id, err)
	}
	return &RestoredDoc{Doc: d, FolderGone: gone}, nil
}

// ExportMarkdown renders a doc's body as markdown for LLM/import/export/integrations; requires the read bit.
func (s *Service) ExportMarkdown(ctx context.Context, id string) (string, error) {
	d, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	md, err := richtext.ToMarkdown(d.Body)
	if err != nil {
		return "", fmt.Errorf("export doc %s: %w", id, err)
	}
	return md, nil
}

// ImportMarkdown creates a doc from a markdown body, converted to the canonical structured representation.
func (s *Service) ImportMarkdown(ctx context.Context, projectID, folderID, title, body string) (*Doc, error) {
	return s.CreateInFolder(ctx, projectID, folderID, title, body)
}

// Search runs an FTS5 query over doc titles and bodies; archived and inaccessible docs are excluded entirely, never disclosed (ADR 0028).
func (s *Service) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%w: query is required", apperrs.ErrInvalid)
	}
	if limit < 1 {
		limit = 20
	}
	results, err := s.repo.Search(ctx, query, min(limit, paging.MaxLimit))
	if err != nil {
		return nil, fmt.Errorf("search docs: %w", err)
	}
	out := results[:0]
	for _, r := range results {
		if s.can(ctx, r.ID, permissions.DocsRead) {
			out = append(out, r)
		}
	}
	return out, nil
}

// ListVersions returns the version history for a doc, newest first; requires the read bit.
func (s *Service) ListVersions(ctx context.Context, docID string) ([]*DocVersion, error) {
	if strings.TrimSpace(docID) == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, docID, permissions.DocsRead); err != nil {
		return nil, err
	}
	vs, err := s.repo.ListVersions(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("list doc versions %s: %w", docID, err)
	}
	return vs, nil
}

// History returns the doc's versions newest first, without bodies; requires the read bit, as GetVersion does.
func (s *Service) History(ctx context.Context, docID string) (*History, error) {
	if strings.TrimSpace(docID) == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, docID, permissions.DocsRead); err != nil {
		return nil, err
	}
	vs, err := s.repo.ListVersionSummaries(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("doc %s history: %w", docID, err)
	}
	if len(vs) > 0 {
		vs[0].Current = true
	}
	return &History{Versions: vs, Changes: []struct{}{}}, nil
}

// GetVersion returns a specific historical version of a doc; requires the read bit.
func (s *Service) GetVersion(ctx context.Context, docID string, version int) (*DocVersion, error) {
	if strings.TrimSpace(docID) == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	if version < 1 {
		return nil, fmt.Errorf("%w: version must be positive", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, docID, permissions.DocsRead); err != nil {
		return nil, err
	}
	v, err := s.repo.GetVersion(ctx, docID, version)
	if err != nil {
		return nil, fmt.Errorf("get doc %s version %d: %w", docID, version, err)
	}
	return v, nil
}

// RestoreVersion saves an old version's title and body as a new version on top, through Update, so the open sitting is
// saved first, open editors follow, and a locked doc refuses it; requires the edit bit.
func (s *Service) RestoreVersion(ctx context.Context, docID string, version int) (*Doc, error) {
	if strings.TrimSpace(docID) == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, docID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	v, err := s.GetVersion(ctx, docID, version)
	if err != nil {
		return nil, err
	}
	return s.update(ctx, docID, &v.Title, &v.Body, saveOpts{restoredFrom: version})
}

// CommitCollab persists a converged collaboration state to the canonical doc without a heavyweight version row. A body past
// the length limit is refused and its title saved all the same, which titled tells.
func (s *Service) CommitCollab(ctx context.Context, id, title, body string) (titled bool, err error) {
	current, err := s.openToLiveEdit(ctx, id)
	if err != nil {
		return false, err
	}
	return s.commitLiveBody(ctx, current, title, body)
}

// CommitLeftover saves what typedBy typed before a crash, found by the caller opening the doc: the caller must be able to
// edit it live, and the save is recorded as typedBy's.
func (s *Service) CommitLeftover(ctx context.Context, id, body, typedBy string) error {
	current, err := s.openToLiveEdit(ctx, id)
	if err != nil {
		return err
	}
	_, err = s.commitLiveBody(identity.WithActor(ctx, identity.Actor{ID: typedBy}), current, "", body)
	return err
}

// openToLiveEdit is the doc, unless it is locked or its folder's review refuses the caller.
func (s *Service) openToLiveEdit(ctx context.Context, id string) (*Doc, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("commit doc %s: %w", id, err)
	}
	if current.Locked {
		return nil, errLocked(current.ID)
	}
	return current, s.requireReviewed(ctx, current)
}

func (s *Service) commitLiveBody(ctx context.Context, current *Doc, title, body string) (bool, error) {
	body, err := richtext.Normalize(body)
	if err != nil {
		return false, fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
	}
	title = strings.TrimSpace(title)
	if err := limits.Name("a doc's title", title, current.Title); err != nil {
		return false, err
	}
	tooLong := richtext.Fits("a doc", body, current.Body)
	if tooLong != nil && title == "" {
		return false, tooLong
	}
	if tooLong != nil {
		body = current.Body
	}
	current.Settler = settler(ctx, body != current.Body || title != "" && title != current.Title)
	// An empty title means "unchanged": commits carry the title only from the
	// client that actually renamed, so a peer's body commit never resets it.
	current.KeepTitle = title == ""
	if !current.KeepTitle {
		current.Title = title
	}
	mentioned := richtext.AddedPersonMentions(current.Body, body)
	current.Body = body
	current.UpdatedAt = s.now().UTC()
	if err := s.repo.CommitBody(ctx, current, actorID(ctx), updatedEvents(ctx, mentioned)); err != nil {
		return false, fmt.Errorf("commit doc %s: %w", current.ID, err)
	}
	return title != "", tooLong
}

// CommitSitting writes the version a live editing sitting ends with, crediting everyone who edited; the room already
// refused edits to a locked doc, and a body the newest version holds writes nothing.
func (s *Service) CommitSitting(ctx context.Context, id string, editorIDs []string) error {
	if len(editorIDs) == 0 {
		return nil
	}
	if err := s.repo.AppendSittingVersion(ctx, id, editorIDs, s.now().UTC()); err != nil {
		return fmt.Errorf("commit sitting of doc %s: %w", id, err)
	}
	return nil
}

// CreateNamedVersion snapshots the doc's current state as a named milestone version; requires the edit bit.
func (s *Service) CreateNamedVersion(ctx context.Context, docID, name string) (*DocVersion, error) {
	if strings.TrimSpace(docID) == "" {
		return nil, fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: version name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a version's name", name, ""); err != nil {
		return nil, err
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	current, err := s.repo.GetByID(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("version doc %s: %w", docID, err)
	}
	if err := s.require(ctx, current.ID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	v := &DocVersion{
		DocID:     current.ID,
		Name:      name,
		AuthorID:  actor.ID,
		EditorIDs: []string{actor.ID},
		Via:       viaOf(ctx),
		CreatedAt: s.now().UTC(),
	}
	if err := s.repo.CreateNamedVersion(ctx, v); err != nil {
		return nil, fmt.Errorf("version doc %s: %w", docID, err)
	}
	return v, nil
}

// require answers a doc its caller may not read, whose project they are not in, or outside their workspaces, as not
// found; an action refused on a doc they read is forbidden, naming its source (ADR 0148).
func (s *Service) require(ctx context.Context, docID string, action permissions.Action) error {
	return permissions.Told(ctx, func(ctx context.Context) error {
		if s.can(ctx, docID, action) {
			return nil
		}
		d, err := s.repo.GetByID(ctx, docID)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return fmt.Errorf("get doc %s: %w", docID, err)
		}
		if err == nil {
			if memberErr := s.requireProject(ctx, d.ProjectID, permissions.Member); memberErr != nil {
				return memberErr
			}
		}
		actor, _ := identity.ActorFromCtx(ctx)
		if s.access == nil || actor.ID == "" {
			return fmt.Errorf("%w: no %s permission on doc %s", apperrs.ErrForbidden, action, docID)
		}
		if action == permissions.DocsRead || !s.can(ctx, docID, permissions.DocsRead) {
			return fmt.Errorf("%w: doc %s", apperrs.ErrNotFound, docID)
		}
		return s.access.RefuseDoc(ctx, actor.ID, docID, action)
	})
}

// canEach is can for every doc in ds, one check per project rather than one per doc.
func (s *Service) canEach(ctx context.Context, ds []*Doc, action permissions.Action) (map[string]bool, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if s.access == nil || !ok || actor.ID == "" {
		return map[string]bool{}, nil
	}
	byProject := map[string][]string{}
	for _, d := range ds {
		byProject[d.ProjectID] = append(byProject[d.ProjectID], d.ID)
	}
	out := make(map[string]bool, len(ds))
	for projectID, docIDs := range byProject {
		can, err := s.access.CanDocs(ctx, actor.ID, projectID, docIDs, action)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, can)
	}
	return out, nil
}

func (s *Service) can(ctx context.Context, docID string, action permissions.Action) bool {
	// Fail closed: a service without a wired access checker (misconfiguration) must deny, never silently allow.
	if s.access == nil {
		return false
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return false
	}
	return permissions.Sure(ctx, func(ctx context.Context) bool {
		allowed, err := s.access.Can(ctx, actor.ID, docID, action)
		permissions.NoteUnread(ctx, err)
		return err == nil && allowed
	})
}
