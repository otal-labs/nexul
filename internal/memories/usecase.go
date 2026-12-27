package memories

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/textedit"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// maxWhenToUseChars caps the one-line when-to-use field, mirroring docs' former memory field.
const maxWhenToUseChars = 200

// AccessGate is the slice of access memories consumes (ADR 0017): a memory is checked through its project
// (ADR 0099), the Interview template through its workspace. A call with no actor is the server's own and passes.
type AccessGate interface {
	Require(ctx context.Context, workspaceID string, action permissions.Action) error
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
	// Can answers a doc check for userID, the doc's own sharing included.
	Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error)
}

// ProjectLookup resolves a project's workspace and name without memories importing workspace (ADR 0017).
type ProjectLookup interface {
	WorkspaceForProject(ctx context.Context, projectID string) (string, error)
	ProjectName(ctx context.Context, projectID string) (string, error)
}

// DocLookup reads a source's doc unchecked, ErrNotFound when gone (ADR 0017: memories never imports docs).
type DocLookup interface {
	DocForSource(ctx context.Context, docID string) (DocInfo, error)
}

// DocInfo is what a doc source needs of its doc.
type DocInfo struct {
	ProjectID   string
	WorkspaceID string
	Title       string
	UpdatedAt   time.Time
}

// AttachmentsCopier duplicates a memory's attachments under a clone's id (ADR 0017: memories never imports
// attachments). ListOwnerIDs runs before the clone row exists so its body can be rewritten to the new ids up
// front; CopyOwnerWithIDs then creates the copies under those pre-assigned ids once the clone row is there to
// satisfy the FK.
type AttachmentsCopier interface {
	ListOwnerIDs(ctx context.Context, memoryID string) ([]string, error)
	CopyOwnerWithIDs(ctx context.Context, fromMemoryID, toMemoryID string, idMap map[string]string) error
}

// Service is the memories use-case layer (ADR 0019); permission checks run here so every adapter inherits them.
type Service struct {
	repo        Repo
	access      AccessGate
	projects    ProjectLookup
	attachments AttachmentsCopier
	instance    InstanceTemplates
	docs        DocLookup
	tickets     TicketLookup
	now         func() time.Time
	// changingSources has an interview source changed one change after the other.
	changingSources turns.Turns
}

// InstanceTemplates reads the instance's text for a template kind and key, the code default until edited (ADR 0103).
type InstanceTemplates interface {
	Effective(ctx context.Context, kind, key string) (string, error)
}

// SetDocLookup wires the doc reads a doc interview source resolves through.
func (s *Service) SetDocLookup(d DocLookup) { s.docs = d }

// SetInstanceTemplates wires the instance layer an unedited workspace Interview template follows.
func (s *Service) SetInstanceTemplates(t InstanceTemplates) { s.instance = t }

// NewService wires the memories use-cases over the given repo, access gate, project lookup, and attachments
// copier (for Clone).
func NewService(repo Repo, access AccessGate, projects ProjectLookup, attachmentsCopier AttachmentsCopier) *Service {
	return &Service{repo: repo, access: access, projects: projects, attachments: attachmentsCopier, now: time.Now}
}

// Create validates and persists a new memory in projectID as version 1, enqueuing memory.created; a memory always
// names a project (ADR 0099). via is "mcp" when the call came through an MCP tool (ADR 0049), empty for the browser.
func (s *Service) Create(ctx context.Context, projectID, title, whenToUse, body string, alwaysIncluded bool, via string) (*Memory, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required; a memory belongs to one project", apperrs.ErrInvalid)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	workspaceID, err := s.projectForWrite(ctx, projectID, permissions.MemoriesWrite)
	if err != nil {
		return nil, err
	}
	if err := limits.Name("a memory's title", title, ""); err != nil {
		return nil, err
	}
	normalized, err := richtext.Normalize(body)
	if err != nil {
		return nil, fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
	}
	if err := richtext.Fits("a memory", normalized, ""); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	m := &Memory{
		ID:             ids.New(),
		WorkspaceID:    workspaceID,
		ProjectID:      projectID,
		Title:          title,
		WhenToUse:      capWhenToUse(whenToUse),
		Body:           normalized,
		AlwaysIncluded: alwaysIncluded,
		Version:        1,
		CreatedBy:      actor.ID,
		CreatedAt:      now,
		UpdatedBy:      actor.ID,
		UpdatedAt:      now,
	}
	m.Publish, m.MayPublish = s.publishes(ctx, projectID, "", via)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCreated, Payload: CreatedEvent{Memory: savedRef(m), AuthorID: actor.ID}}
	if err := s.repo.Create(ctx, m, via, evt); err != nil {
		return nil, fmt.Errorf("create memory: %w", err)
	}
	return m, nil
}

// Get returns a memory by id; requires memories:read on its project.
func (s *Service) Get(ctx context.Context, id string) (*Memory, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	m, err := s.getChecked(ctx, id, permissions.MemoriesRead)
	if err != nil {
		return nil, err
	}
	return asRead(ctx, m)
}

// errDraft refuses unreviewed text to a reader who neither wrote it nor reviews it.
var errDraft = fmt.Errorf("%w: this is an unpublished draft; agents read a memory once a person publishes it, and only its author reads the draft before", apperrs.ErrForbidden)

// readsDrafts says the caller reads working copies: a person in their own browser session, or the server itself.
// A call over MCP, a token, an agent's sign-in, an automation and view-as read what was published (ADR 0294).
func readsDrafts(ctx context.Context) bool {
	actor, ok := identity.ActorFromCtx(ctx)
	return !ok || actor.OnOwnDevice()
}

// wrote says the caller saved the text, the one other reader an unpublished draft has.
func wrote(ctx context.Context, authorID string) bool {
	return identity.IsSelf(ctx, authorID)
}

// asRead is m as the caller reads it: its published copy unless they read drafts, and a never-published draft for
// its author alone.
func asRead(ctx context.Context, m *Memory) (*Memory, error) {
	if readsDrafts(ctx) {
		return m, nil
	}
	if p, ok := m.AsPublished(); ok {
		return p, nil
	}
	if !wrote(ctx, m.UpdatedBy) {
		return nil, errDraft
	}
	return m, nil
}

// versionReadable refuses a version no person published to anyone who neither reads drafts nor wrote it.
func versionReadable(ctx context.Context, m *Memory, v *MemoryVersion) error {
	if readsDrafts(ctx) || !m.DraftVersion(v.Version, v.Draft) || wrote(ctx, v.AuthorID) {
		return nil
	}
	return errDraft
}

// SaveBase is the copy a save that sends only some fields builds on: the working copy for whoever reads drafts and
// for the author of its newest save, the copy they read for everyone else, so no save carries text its caller never saw.
func (s *Service) SaveBase(ctx context.Context, id string) (*Memory, error) {
	m, err := s.getChecked(ctx, id, permissions.MemoriesRead)
	if err != nil || wrote(ctx, m.UpdatedBy) {
		return m, err
	}
	return asRead(ctx, m)
}

// getChecked loads a memory and checks action on its project, so every per-memory use-case asks the same way.
func (s *Service) getChecked(ctx context.Context, id string, action permissions.Action) (*Memory, error) {
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get memory %s: %w", id, err)
	}
	if err := s.requireProject(ctx, m.ProjectID, action); err != nil {
		return nil, err
	}
	return m, nil
}

// List returns the memories of a workspace's projects the caller may read, ordered by project then creation; the
// page groups them by project. A project the caller cannot read is left out rather than failing the list.
func (s *Service) List(ctx context.Context, workspaceID string) ([]*Memory, error) {
	return s.listFrom(ctx, workspaceID, s.repo.ListByWorkspace)
}

// Titles is List without what each memory says, for a search by name.
func (s *Service) Titles(ctx context.Context, workspaceID string) ([]*Memory, error) {
	return s.listFrom(ctx, workspaceID, s.repo.ListTitles)
}

func (s *Service) listFrom(ctx context.Context, workspaceID string, read func(context.Context, string) ([]*Memory, error)) ([]*Memory, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, workspaceID, permissions.Member); err != nil {
		return nil, err
	}
	ms, err := read(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list memories for workspace %s: %w", workspaceID, err)
	}
	ms, err = permissions.Filter(ms, func(m *Memory) string { return m.ProjectID }, func(projectID string) error {
		return s.requireProject(ctx, projectID, permissions.MemoriesRead)
	})
	// Search and every token read this list: only a person in their own browser sees drafts and working titles.
	if actor, _ := identity.ActorFromCtx(ctx); err != nil || actor.OnOwnDevice() {
		return ms, err
	}
	return PublishedOnly(ms), nil
}

// ListForProject returns the project's memories; requires memories:read on the project.
func (s *Service) ListForProject(ctx context.Context, projectID string) ([]*Memory, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.requireProject(ctx, projectID, permissions.MemoriesRead); err != nil {
		return nil, err
	}
	ms, err := s.repo.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list memories for project %s: %w", projectID, err)
	}
	if !readsDrafts(ctx) {
		return PublishedOnly(ms), nil
	}
	return ms, nil
}

// PageForProject returns one window of a project's memories, oldest first, and how many it has; it needs memories:read
// in the project, as ListForProject does.
func (s *Service) PageForProject(ctx context.Context, projectID string, w paging.Window) ([]*Memory, int, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, 0, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.requireProject(ctx, projectID, permissions.MemoriesRead); err != nil {
		return nil, 0, err
	}
	ms, total, err := s.repo.PageByProject(ctx, projectID, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list memories for project %s: %w", projectID, err)
	}
	// The page holds published memories only, filtered in SQL so the count agrees; each reads as its published copy.
	return PublishedOnly(ms), total, nil
}

// ListMemoryItems returns the project's memories for an agent turn to name, none for a turn with no project
// (ADR 0099). It carries no permission check: the turn pipeline reads it on the server's behalf.
func (s *Service) ListMemoryItems(ctx context.Context, projectID string) ([]MemoryItem, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, nil
	}
	ms, err := s.repo.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list memory items for project %s: %w", projectID, err)
	}
	out := make([]MemoryItem, 0, len(ms))
	for _, m := range PublishedOnly(ms) {
		out = append(out, MemoryItem{ID: m.ID, Title: m.Title, AlwaysIncluded: m.AlwaysIncluded, Kind: m.Kind})
	}
	return out, nil
}

// PublishedOnly is ms as agents read them: each published copy, drafts left out (ADR 0294).
func PublishedOnly(ms []*Memory) []*Memory {
	out := make([]*Memory, 0, len(ms))
	for _, m := range ms {
		if p, ok := m.AsPublished(); ok {
			out = append(out, p)
		}
	}
	return out
}

// ApplyEdits is the body memory_get shows with edits applied and the version they were applied to, ready for an update
// that expects that version; it needs memories:write.
func (s *Service) ApplyEdits(ctx context.Context, id string, edits []textedit.Edit) (string, int, error) {
	if strings.TrimSpace(id) == "" {
		return "", 0, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	current, err := s.getChecked(ctx, id, permissions.MemoriesWrite)
	if err != nil {
		return "", 0, err
	}
	// memory_get shows the published copy, so find/replace pairs would land on a draft the caller never saw.
	if current.UnpublishedChanges {
		return "", 0, fmt.Errorf("%w: this memory has unpublished changes the copy you read doesn't show; read the newest version and send the whole body with expected_version instead of edits", apperrs.ErrConflict)
	}
	md, err := richtext.ToMarkdown(current.Body)
	if err != nil {
		return "", 0, fmt.Errorf("render memory %s: %w", id, err)
	}
	body, err := textedit.Apply(md, edits)
	if err != nil {
		return "", 0, fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
	}
	return body, current.Version, nil
}

// Update replaces title/when-to-use/body/always-included and appends a version unless nothing changed, keeping the
// footer flag; requires memories:write on the memory's project. via is "mcp" for an MCP tool call (ADR 0049),
// empty for the browser.
func (s *Service) Update(ctx context.Context, id, title, whenToUse, body string, alwaysIncluded bool, via string) (*Memory, error) {
	return s.UpdateWithFooter(ctx, id, title, whenToUse, body, alwaysIncluded, nil, via, 0)
}

// UpdateWithFooter is Update that also sets whether a play run names the memory last, to conclude it (ADR 0112); a
// nil footer keeps the current setting, and only an ordinary memory can be one. A non-zero expectedVersion refuses
// the save with a conflict once the memory has moved past the version the caller read (ADR 0269).
func (s *Service) UpdateWithFooter(ctx context.Context, id, title, whenToUse, body string, alwaysIncluded bool, footer *bool, via string, expectedVersion int) (*Memory, error) {
	return s.Patch(ctx, id, Content{Title: &title, WhenToUse: &whenToUse, Body: &body, AlwaysIncluded: &alwaysIncluded, Footer: footer}, via, expectedVersion)
}

// Patch is UpdateWithFooter for a caller that sends only some fields: what it leaves nil, or sends as it already reads,
// is not written, so what someone else saved there meanwhile stays.
func (s *Service) Patch(ctx context.Context, id string, c Content, via string, expectedVersion int) (*Memory, error) {
	return s.update(ctx, id, c, saveOpts{via: via, expectedVersion: expectedVersion})
}

// saveOpts is what a save records beyond its content; restoredFrom is the version a restore copied it from.
type saveOpts struct {
	via                           string
	restoredFrom, expectedVersion int
	discard                       bool
}

func (s *Service) update(ctx context.Context, id string, c Content, opts saveOpts) (*Memory, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if c.Title != nil && strings.TrimSpace(*c.Title) == "" {
		return nil, fmt.Errorf("%w: title is required", apperrs.ErrInvalid)
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	current, err := s.getChecked(ctx, id, permissions.MemoriesWrite)
	if err != nil {
		return nil, err
	}
	read := current.working()
	if err := c.applyTo(current); err != nil {
		return nil, err
	}
	now := current.working()
	// A restored version was stored once already.
	if opts.restoredFrom == 0 && !opts.discard {
		if err := limits.Name("a memory's title", now.Title, read.Title); err != nil {
			return nil, err
		}
		if err := richtext.Fits("a memory", now.Body, read.Body); err != nil {
			return nil, err
		}
	}
	current.Keep = KeptFields{
		Title: now.Title == read.Title, WhenToUse: now.WhenToUse == read.WhenToUse, Body: now.Body == read.Body,
		AlwaysIncluded: now.AlwaysIncluded == read.AlwaysIncluded, Footer: now.Footer == read.Footer,
	}
	current.RestoredFrom = opts.restoredFrom
	current.UpdatedBy = actor.ID
	current.UpdatedAt = s.now().UTC()
	s.holdForReview(ctx, current, opts.via)
	current.Discard = opts.discard
	events := func(saved *Memory) []eventbus.OutboxEvent {
		return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicUpdated, Payload: UpdatedEvent{Memory: savedRef(saved), AuthorID: actor.ID, AuthorVia: opts.via}}}
	}
	if err := s.repo.Update(ctx, current, opts.via, opts.expectedVersion, events); err != nil {
		return nil, fmt.Errorf("update memory %s: %w", id, err)
	}
	return current, nil
}

// applyTo writes the fields c sends onto m, within what m's kind allows.
func (c Content) applyTo(m *Memory) error {
	if c.Title != nil {
		m.Title = strings.TrimSpace(*c.Title)
	}
	if c.WhenToUse != nil {
		m.WhenToUse = capWhenToUse(*c.WhenToUse)
	}
	if c.Body != nil {
		normalized, err := richtext.Normalize(*c.Body)
		if err != nil {
			return fmt.Errorf("%w: body is not valid document content", apperrs.ErrInvalid)
		}
		m.Body = normalized
	}
	if c.AlwaysIncluded != nil {
		m.AlwaysIncluded = *c.AlwaysIncluded
	}
	if c.Footer != nil {
		m.Footer = *c.Footer && m.Kind == ""
	}
	// The decisions log is found with memory_list, never named every turn (ADR 0065).
	if m.Kind == KindDecisionsLog {
		m.AlwaysIncluded = false
	}
	// The interview memory is never switched off and stays under its cap (ADR 0065).
	if m.Kind == KindInterview {
		m.AlwaysIncluded = true
		return checkInterviewBody(m.Body)
	}
	return nil
}

// History returns a memory's kept versions newest first, without bodies; requires memories:read on its project.
func (s *Service) History(ctx context.Context, id string) (*History, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	m, err := s.getChecked(ctx, id, permissions.MemoriesRead)
	if err != nil {
		return nil, err
	}
	vs, err := s.repo.ListVersionSummaries(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("memory %s history: %w", id, err)
	}
	if len(vs) > 0 {
		vs[0].Current = true
	}
	// A draft version's working title is unreviewed text too.
	vs = slices.DeleteFunc(vs, func(v VersionSummary) bool {
		return !readsDrafts(ctx) && m.DraftVersion(v.Version, v.Draft) && !slices.ContainsFunc(v.EditorIDs, func(id string) bool { return wrote(ctx, id) })
	})
	return &History{Versions: vs, Changes: []struct{}{}}, nil
}

// GetVersion returns one historical version of a memory; requires memories:read on its project.
func (s *Service) GetVersion(ctx context.Context, id string, version int) (*MemoryVersion, error) {
	m, v, err := s.getVersion(ctx, id, version)
	if err != nil {
		return nil, err
	}
	if err := s.requireProject(ctx, m.ProjectID, permissions.MemoriesRead); err != nil {
		return nil, err
	}
	return v, versionReadable(ctx, m, v)
}

// getVersion is the permission-free lookup Revert builds on: reverting only needs memories:write (checked by
// the Update call it delegates to), not memories:read as well.
func (s *Service) getVersion(ctx context.Context, id string, version int) (*Memory, *MemoryVersion, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if version < 1 {
		return nil, nil, fmt.Errorf("%w: version must be positive", apperrs.ErrInvalid)
	}
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("get memory %s version %d: %w", id, version, err)
	}
	v, err := s.repo.GetVersion(ctx, id, version)
	if err != nil {
		return nil, nil, fmt.Errorf("get memory %s version %d: %w", id, version, err)
	}
	return m, v, nil
}

// Revert copies a historical version's content back onto the memory as a new version that names the version it came
// from; it never deletes history. Requires memories:write on the memory's project. via is "mcp" for an MCP tool call.
// Like any save, it reaches agents only when a person who may publish makes it in their own browser session (ADR 0294).
func (s *Service) Revert(ctx context.Context, id string, version int, via string) (*Memory, error) {
	m, target, err := s.getVersion(ctx, id, version)
	if err != nil {
		return nil, err
	}
	if err := s.requireProject(ctx, m.ProjectID, permissions.MemoriesWrite); err != nil {
		return nil, err
	}
	// Restoring a version copies its text into the reply and the working copy: only a version the caller may read.
	if err := versionReadable(ctx, m, target); err != nil {
		return nil, err
	}
	restored := Content{Title: &target.Title, WhenToUse: &target.WhenToUse, Body: &target.Body, AlwaysIncluded: &target.AlwaysIncluded}
	return s.update(ctx, id, restored, saveOpts{via: via, restoredFrom: version})
}

var errDeleteOnOwnDevice = fmt.Errorf("%w: only a person deletes a memory for good, from its menu in the web app, signed in as themselves; an agent or a token can't, but memory_update corrects one", apperrs.ErrForbidden)

// Delete removes a memory and its history for good, which a person decides (ADR 0309); requires memories:delete on its
// project.
func (s *Service) Delete(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	m, err := s.getChecked(ctx, id, permissions.MemoriesDelete)
	if err != nil {
		return err
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeleted, Payload: DeletedEvent{ID: m.ID, WorkspaceID: m.WorkspaceID, ProjectID: m.ProjectID, Title: publishedTitle(m), AuthorID: actor.ID}}
	if err := s.repo.Delete(ctx, id, evt); err != nil {
		return fmt.Errorf("delete memory %s: %w", id, err)
	}
	return nil
}

// ExportMarkdown renders a memory's body as markdown for LLM/MCP consumption; requires the read bit.
func (s *Service) ExportMarkdown(ctx context.Context, id string) (string, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	md, err := richtext.ToMarkdown(m.Body)
	if err != nil {
		return "", fmt.Errorf("export memory %s: %w", id, err)
	}
	return md, nil
}

// Clone copies a memory into a project as a new, independent memory with fresh version history; its attachments
// are copied as new rows and the body's references rewritten to them (ADR 0057, ticket 18). Requires
// memories:clone on the source's project and memories:write on the destination; the error names whichever is
// missing.
func (s *Service) Clone(ctx context.Context, id, destinationProjectID string) (*Memory, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	destinationProjectID = strings.TrimSpace(destinationProjectID)
	if destinationProjectID == "" {
		return nil, fmt.Errorf("%w: destination project id is required; a memory belongs to one project", apperrs.ErrInvalid)
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	source, carriesDraft, err := s.cloneSource(ctx, id)
	if err != nil {
		return nil, err
	}
	destWorkspaceID, err := s.projectForWrite(ctx, destinationProjectID, permissions.MemoriesWrite)
	if err != nil {
		return nil, err
	}
	idMap, err := s.attachmentIDMap(ctx, source.ID)
	if err != nil {
		return nil, fmt.Errorf("list attachments for memory %s: %w", id, err)
	}
	body, err := richtext.RewriteAttachmentRefs(source.Body, idMap)
	if err != nil {
		return nil, fmt.Errorf("rewrite attachment refs for memory %s: %w", id, err)
	}
	now := s.now().UTC()
	clone := &Memory{
		ID:             ids.New(),
		WorkspaceID:    destWorkspaceID,
		ProjectID:      destinationProjectID,
		Title:          source.Title,
		WhenToUse:      source.WhenToUse,
		Body:           body,
		AlwaysIncluded: source.AlwaysIncluded,
		Footer:         source.Footer,
		Version:        1,
		CreatedBy:      actor.ID,
		CreatedAt:      now,
		UpdatedBy:      actor.ID,
		UpdatedAt:      now,
	}
	publish, mayPublish := s.publishes(ctx, destinationProjectID, "", "")
	clone.Publish, clone.MayPublish = !carriesDraft && publish, mayPublish
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCreated, Payload: CreatedEvent{Memory: savedRef(clone), AuthorID: actor.ID}}
	if err := s.repo.Create(ctx, clone, "", evt); err != nil {
		return nil, fmt.Errorf("clone memory %s: %w", id, err)
	}
	if s.attachments != nil && len(idMap) > 0 {
		if err := s.attachments.CopyOwnerWithIDs(ctx, source.ID, clone.ID, idMap); err != nil {
			return nil, fmt.Errorf("copy attachments for memory clone %s: %w", id, err)
		}
	}
	return clone, nil
}

// cloneSource is what a copy of the memory holds, the copy its maker may read, and whether that is a working copy
// nobody published, which stays a draft in the copy too.
func (s *Service) cloneSource(ctx context.Context, id string) (*Memory, bool, error) {
	m, err := s.getChecked(ctx, id, permissions.MemoriesClone)
	if err != nil {
		return nil, false, err
	}
	carriesDraft := readsDrafts(ctx) && m.UnpublishedChanges
	m, err = asRead(ctx, m)
	return m, carriesDraft, err
}

var errPublishOnOwnDevice = fmt.Errorf("%w: publish a memory in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Publish makes the working copy a person reviewed at expectedVersion the copy agents read (ADR 0294). Only a person
// holding memories:publish, in their own browser session, publishes: MCP, any token, an agent's sign-in and view-as can't.
func (s *Service) Publish(own identity.OwnDevice, id string, expectedVersion int) (*Memory, error) {
	ctx := own.Context()
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	if expectedVersion < 1 {
		return nil, fmt.Errorf("%w: expected_version is required: the version you reviewed", apperrs.ErrInvalid)
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	m, err := s.getChecked(ctx, id, permissions.MemoriesPublish)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	m.Version = expectedVersion
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPublished, Payload: PublishedEvent{Memory: toRef(m), AuthorID: actor.ID}}
	published, err := s.repo.Publish(ctx, id, expectedVersion, actor.ID, now, evt)
	if err != nil {
		return nil, fmt.Errorf("publish memory %s: %w", id, err)
	}
	return published, nil
}

// ReviewRequired says whether the project's memory changes wait for a person to publish them; memories:read.
func (s *Service) ReviewRequired(ctx context.Context, projectID string) (bool, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return false, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.requireProject(ctx, projectID, permissions.MemoriesRead); err != nil {
		return false, err
	}
	on, err := s.repo.ReviewRequired(ctx, projectID)
	if err != nil {
		return false, fmt.Errorf("memory review for project %s: %w", projectID, err)
	}
	return on, nil
}

var errReviewSwitchOnOwnDevice = fmt.Errorf("%w: turn memory review on or off in the web app, signed in as yourself", apperrs.ErrForbidden)

// SetReviewRequired turns the project's memory review on or off (ADR 0294). Only a person holding memories:publish, in
// their own browser session, flips it; turning it off publishes nothing by itself, so drafts waiting stay drafts.
func (s *Service) SetReviewRequired(own identity.OwnDevice, projectID string, on bool) (bool, error) {
	ctx := own.Context()
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return false, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	projectID = strings.TrimSpace(projectID)
	workspaceID, err := s.projectForWrite(ctx, projectID, permissions.MemoriesPublish)
	if err != nil {
		return false, err
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicReviewChanged, Payload: ReviewEvent{WorkspaceID: workspaceID, ProjectID: projectID, ReviewRequired: on, AuthorID: actor.ID}}
	if err := s.repo.SetReviewRequired(ctx, projectID, on, actor.ID, s.now().UTC(), evt); err != nil {
		return false, fmt.Errorf("set memory review for project %s: %w", projectID, err)
	}
	return on, nil
}

var errDiscardOnOwnDevice = fmt.Errorf("%w: discard a memory's draft in the web app, signed in as yourself", apperrs.ErrForbidden)

// Discard drops a memory's unpublished changes by saving its published copy again as the newest version; a memory
// never published has nothing to go back to and is deleted instead. Same rule as Publish: memories:publish, own session.
func (s *Service) Discard(own identity.OwnDevice, id string, via string) (*Memory, error) {
	ctx := own.Context()
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	m, err := s.getChecked(ctx, strings.TrimSpace(id), permissions.MemoriesPublish)
	if err != nil {
		return nil, err
	}
	if m.PublishedVersion == 0 {
		return nil, fmt.Errorf("%w: this memory was never published, so there is nothing to go back to; delete it instead", apperrs.ErrConflict)
	}
	// The drafts it drops leave no version behind: nobody reviewed them, so nobody reads them, by number or in the history.
	return s.update(ctx, m.ID, Content{}, saveOpts{via: via, discard: true})
}

// holdForReview sets how a save of m reaches agents. Whatever the switch says now, a draft that waits keeps waiting for
// a person: a save onto it stays a draft, and one by someone never shown it is refused. So turning review off publishes
// nothing, then or later. A decisions log nobody published yet is held as an ordinary memory is; once published, every
// entry goes out.
func (s *Service) holdForReview(ctx context.Context, m *Memory, via string) {
	kind := m.Kind
	if kind == KindDecisionsLog && m.PublishedVersion == 0 {
		kind = ""
	}
	m.Publish, m.MayPublish = s.publishes(ctx, m.ProjectID, kind, via)
	m.PublishIfClean = kind == ""
	m.KeepOthersDraft = kind == "" && !readsDrafts(ctx)
}

// publishes says whether a save goes to agents at once: always while the project's review is off (the default), and
// for the interview memory and the decisions log; with review on, only when a person holding memories:publish saves it
// in their own browser session. A review setting that can't be read counts as on, so nothing goes out unreviewed.
func (s *Service) publishes(ctx context.Context, projectID, kind, via string) (publish, mayPublish bool) {
	if kind != "" {
		return true, true
	}
	actor, _ := identity.ActorFromCtx(ctx)
	mayPublish = via != viaMCP && actor.OnOwnDevice() && s.requireProject(ctx, projectID, permissions.MemoriesPublish) == nil
	// This reading of the switch is the answer's first half: the write reads it again and holds back a save that may not go out.
	return mayPublish || !s.reviewOn(ctx, projectID), mayPublish
}

// reviewOn reads the project's review switch; one that can't be read counts as on, so nothing goes out unreviewed.
func (s *Service) reviewOn(ctx context.Context, projectID string) bool {
	on, err := s.repo.ReviewRequired(ctx, projectID)
	return err != nil || on
}

// projectForWrite checks action on projectID and returns its workspace, which a new memory denormalizes.
func (s *Service) projectForWrite(ctx context.Context, projectID string, action permissions.Action) (string, error) {
	if err := s.requireProject(ctx, projectID, action); err != nil {
		return "", err
	}
	return s.workspaceOf(ctx, projectID)
}

func (s *Service) workspaceOf(ctx context.Context, projectID string) (string, error) {
	workspaceID, err := s.projects.WorkspaceForProject(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("resolve workspace for project %s: %w", projectID, err)
	}
	return workspaceID, nil
}

// attachmentIDMap pre-assigns a fresh id for each of a memory's attachments, so the clone's body can be
// rewritten to them before the clone row (and therefore the attachment FK target) exists.
func (s *Service) attachmentIDMap(ctx context.Context, memoryID string) (map[string]string, error) {
	if s.attachments == nil {
		return nil, nil
	}
	oldIDs, err := s.attachments.ListOwnerIDs(ctx, memoryID)
	if err != nil {
		return nil, err
	}
	if len(oldIDs) == 0 {
		return nil, nil
	}
	idMap := make(map[string]string, len(oldIDs))
	for _, oldID := range oldIDs {
		idMap[oldID] = ids.New()
	}
	return idMap, nil
}

func capWhenToUse(whenToUse string) string {
	whenToUse = strings.TrimSpace(whenToUse)
	if r := []rune(whenToUse); len(r) > maxWhenToUseChars {
		return string(r[:maxWhenToUseChars])
	}
	return whenToUse
}

func (s *Service) require(ctx context.Context, workspaceID string, action permissions.Action) error {
	if s.access == nil {
		return permissions.Ungated(ctx)
	}
	return s.access.Require(ctx, workspaceID, action)
}

// errProposeOnly refuses a memory write to a narrowed run whose play did not opt in, and says both ways on (ADR 0340).
var errProposeOnly = fmt.Errorf("%w: this run may not write memories; propose the lesson instead, with memory_create and proposed_from_ticket, "+
	"or ask a person to turn on Writes memories on its play", apperrs.ErrForbidden)

// requireProject checks action on projectID; a run that may only propose is refused every memory write here, so a new
// write path is covered without asking.
func (s *Service) requireProject(ctx context.Context, projectID string, action permissions.Action) error {
	if err := s.mayInProject(ctx, projectID, action); err != nil {
		return err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	writes := action != permissions.MemoriesRead && action != permissions.MemoriesClone
	if writes && mcptool.Toolset(actor.Toolset).Narrowed() && !actor.WritesMemories {
		return errProposeOnly
	}
	return nil
}

// mayInProject is the permission check alone, which is all a proposal needs.
func (s *Service) mayInProject(ctx context.Context, projectID string, action permissions.Action) error {
	if s.access == nil {
		return permissions.Ungated(ctx)
	}
	return s.access.RequireProject(ctx, projectID, action)
}
