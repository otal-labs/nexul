package imports

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Owners answers who may run an import: the workspace's Owner alone.
type Owners interface {
	IsOwner(ctx context.Context, userID, workspaceID string) (bool, error)
}

// Projects resolves a project's workspace.
type Projects interface {
	WorkspaceOf(ctx context.Context, projectID string) (string, error)
}

// Column is one of a project's status columns.
type Column struct {
	ID   string
	Name string
	Kind StatusKind
}

// Category is one of a project's categories.
type Category struct {
	ID   string
	Name string
}

// Board is the project's columns, which statuses map onto, and its categories (ADR 0017: imports never imports
// workspace).
type Board interface {
	Columns(ctx context.Context, projectID string) ([]Column, error)
	AddColumn(ctx context.Context, projectID, name string, kind StatusKind) (Column, error)
	Categories(ctx context.Context, projectID string) ([]Category, error)
	AddCategory(ctx context.Context, projectID, name string) (Category, error)
}

// Member is someone who can open the project, the logins and emails their linked sign-ins carry, lowercased, and the
// names they go by.
type Member struct {
	UserID       string
	Login        string
	GitHubLogins []string
	Emails       []string
	Names        []string
}

// People lists who can open a project, whom a source's people are matched against.
type People interface {
	Members(ctx context.Context, projectID string) ([]Member, error)
}

// NewTicket is one ticket the import files; ID is derived, so filing it again is ErrConflict. Type names the
// project's ticket type to use, ignoring case, falling back to its default.
type NewTicket struct {
	ID, ProjectID, Title, Body, Status, Developer, Source, CategoryID, DueOn, Priority, Type string
	Labels                                                                                   []string
}

// NewComment is one comment copied into a ticket's thread; ID is derived, so posting it again is ErrConflict.
type NewComment struct {
	ID, AuthorKey, Name, AvatarURL, Body, Via string
	At                                        time.Time
}

// Desk writes the records, as the person who started the import.
type Desk interface {
	FileTicket(ctx context.Context, t NewTicket) error
	// EditBody saves what edit makes of the description as it is now: the ticket is live by then, so people may have changed it.
	EditBody(ctx context.Context, ticketID string, edit func(body string) string) error
	Comment(ctx context.Context, ticketID string, c NewComment) error
	// Attach stores a file on the ticket and returns the attachment's id.
	Attach(ctx context.Context, ticketID, name string, data []byte) (string, error)
	// Block records that ticketID waits on blockerID; a link already there is no change.
	Block(ctx context.Context, ticketID, blockerID string) error
	// Nest records childID as a sub-ticket of parentID; a link already there is no change.
	Nest(ctx context.Context, childID, parentID string) error
}

// NewDoc is one doc the import writes; ID is derived, so writing it again is ErrConflict.
type NewDoc struct {
	ID, ProjectID, FolderID, Title, Body string
}

// Shelf writes docs and their folders, as the person who started the import.
type Shelf interface {
	// Folder is the id of the project's doc folder of that name, ignoring case, made when there is none.
	Folder(ctx context.Context, projectID, name string) (string, error)
	CreateDoc(ctx context.Context, d NewDoc) error
	// EditDocBody saves what edit makes of the body as it is now, as Desk.EditBody does.
	EditDocBody(ctx context.Context, docID string, edit func(body string) string) error
	AttachToDoc(ctx context.Context, docID, name string, data []byte) (string, error)
	ArchiveDoc(ctx context.Context, docID string) error
}

// NewMessage is one message the import posts into a channel; ID is derived, so posting it again is ErrConflict.
type NewMessage struct {
	ID, ChannelID, AuthorKey, Name, Body, Via string
	At                                        time.Time
}

// Chat makes the channels an import fills and posts its messages, as text no member wrote, mentioning nobody.
type Chat interface {
	// CreateChannel makes a public channel and returns its id; a name already taken is ErrConflict.
	CreateChannel(ctx context.Context, workspaceID, name string) (string, error)
	Post(ctx context.Context, m NewMessage) error
}

// Service runs imports; HTTP and MCP both go through it (ADR 0019).
type Service struct {
	repo    Repo
	owners  Owners
	project Projects
	board   Board
	people  People
	desk    Desk
	shelf   Shelf
	chat    Chat
	files   Files
	fit     func(body string) (string, bool)
	// uploads is the folder exports uploaded for an import wait in, one folder per workspace.
	uploads string
	sources map[string]Source
	log     *slog.Logger
	now     func() time.Time
	// writing is the import the loop is writing now; its own stop archives what it left unfilled.
	writing atomic.Pointer[string]
	// paused is when each import a passing failure paused may be read again; only the loop touches it.
	paused map[string]time.Time
}

// Deps are the Service's collaborators.
type Deps struct {
	Repo     Repo
	Owners   Owners
	Projects Projects
	Board    Board
	People   People
	Desk     Desk
	Shelf    Shelf
	Chat     Chat
	// Uploads is the folder uploaded exports are kept in until their import ends; empty refuses uploads.
	Uploads string
	// Fit is a body shortened until a ticket or a doc can store it, and whether it had to be; nil leaves it as it came.
	Fit func(body string) (string, bool)
	// Files downloads source files; nil uses a client that carries no credential and keeps to each source's hosts.
	Files Files
	// Sources is every tool an import can read, by the name import_run takes.
	Sources map[string]Source
	Log     *slog.Logger
}

// NewService wires the import service.
func NewService(d Deps) *Service {
	s := &Service{
		repo: d.Repo, owners: d.Owners, project: d.Projects, board: d.Board, people: d.People, desk: d.Desk,
		shelf: d.Shelf, chat: d.Chat, fit: d.Fit, uploads: d.Uploads, files: d.Files, sources: d.Sources, log: d.Log, now: time.Now, paused: map[string]time.Time{},
	}
	if s.files == nil {
		s.files = NewFetcher()
	}
	if s.fit == nil {
		s.fit = func(body string) (string, bool) { return body, false }
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

// SourceNames lists the sources an import can read, sorted.
func (s *Service) SourceNames() []string { return slices.Sorted(maps.Keys(s.sources)) }

// Start begins an import by scanning; the loop counts what it would bring, then it waits to be confirmed.
func (s *Service) Start(ctx context.Context, in Start) (*Import, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	in.Source, in.ProjectID, in.From = strings.TrimSpace(in.Source), strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.From)
	if _, ok := s.sources[in.Source]; !ok {
		return nil, fmt.Errorf("%w: source must be one of %s", apperrs.ErrInvalid, strings.Join(s.SourceNames(), ", "))
	}
	if in.ProjectID == "" {
		return nil, fmt.Errorf("%w: project_id is required; project_list lists them", apperrs.ErrInvalid)
	}
	workspaceID, err := s.project.WorkspaceOf(ctx, in.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("start import into project %s: %w", in.ProjectID, err)
	}
	if err := s.requireOwner(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	imp := &Import{
		ID: ids.New(), WorkspaceID: workspaceID, ProjectID: in.ProjectID, Source: in.Source, From: in.From, State: StateScanning,
		CreatedBy: userID, Credential: strings.TrimSpace(in.Credential), CreatedAt: now, UpdatedAt: now,
		FromSession: startedOnOwnDevice(ctx),
	}
	err = s.repo.Create(ctx, imp, progressEvent(imp))
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("%w: this workspace already has an import under way; finish or cancel it first", apperrs.ErrConflict)
	}
	if err != nil {
		return nil, fmt.Errorf("start import: %w", err)
	}
	return imp, nil
}

// Confirm starts a scanned import's writes.
func (s *Service) Confirm(ctx context.Context, id string) (*Import, error) {
	imp, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if imp.State != StateReady {
		return nil, fmt.Errorf("%w: import %s is %s; only a scanned, ready import can be confirmed", apperrs.ErrInvalid, id, imp.State)
	}
	return s.move(ctx, imp, StateReady, StateImporting, "")
}

// Cancel stops an import that has not ended; what it already wrote stays, and a re-run skips it.
func (s *Service) Cancel(ctx context.Context, id string) (*Import, error) {
	moved, err := s.cancel(ctx, id)
	// It may have gone on to its next state since it was read, and is to end whichever it is in; there are only a few.
	for tries := 0; errors.Is(err, apperrs.ErrConflict) && tries < 5; tries++ {
		moved, err = s.cancel(ctx, id)
	}
	if err != nil {
		return nil, err
	}
	if w := s.writing.Load(); w == nil || *w != moved.ID {
		s.archiveUnfilled(ctx, moved)
	}
	return moved, nil
}

func (s *Service) cancel(ctx context.Context, id string) (*Import, error) {
	imp, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if imp.State.Final() {
		return nil, fmt.Errorf("%w: import %s has already ended (%s)", apperrs.ErrInvalid, id, imp.State)
	}
	return s.move(ctx, imp, imp.State, StateCancelled, "")
}

// move changes imp's state from from to to, leaving its counts and report as stored, or says the import moved on
// meanwhile.
func (s *Service) move(ctx context.Context, imp *Import, from, to State, reason string) (*Import, error) {
	moved, ok, err := s.repo.Move(ctx, imp.ID, from, to, reason, s.now().UTC(), progressEvent)
	if err != nil {
		return nil, fmt.Errorf("move import %s to %s: %w", imp.ID, to, err)
	}
	if !ok {
		return nil, fmt.Errorf("%w: import %s changed meanwhile; read it again", apperrs.ErrConflict, imp.ID)
	}
	if to.Final() {
		s.discardUpload(ctx, moved)
	}
	return moved, nil
}

// zipMagic opens every zip archive.
var zipMagic = []byte("PK\x03\x04")

// Upload keeps an export file until an import of it ends, and returns its id, which the import takes as from.
func (s *Service) Upload(ctx context.Context, projectID string, r io.Reader) (string, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return "", err
	}
	if s.uploads == "" {
		return "", fmt.Errorf("%w: this server keeps no uploaded exports", apperrs.ErrInvalid)
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", fmt.Errorf("%w: project_id is required; project_list lists them", apperrs.ErrInvalid)
	}
	workspaceID, err := s.project.WorkspaceOf(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("upload an export into project %s: %w", projectID, err)
	}
	if err := s.requireOwner(ctx, userID, workspaceID); err != nil {
		return "", err
	}
	s.sweepUploads(ctx, workspaceID)
	id := ids.New()
	path := s.uploadPath(workspaceID, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("make the uploads folder: %w", err)
	}
	if err := saveExport(path, r); err != nil {
		_ = os.Remove(path) //nolint:errcheck // best effort: a partial file is never read, as no import names it
		return "", err
	}
	return id, nil
}

// saveExport writes r to path, refusing anything over MaxExportBytes or not a zip archive.
func saveExport(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("keep the export: %w", err)
	}
	head := make([]byte, len(zipMagic))
	read, _ := io.ReadFull(r, head) //nolint:errcheck // a short file compares unequal to the magic below
	if !bytes.Equal(head[:read], zipMagic) {
		_ = f.Close() //nolint:errcheck // the refusal is the one to report
		return fmt.Errorf("%w: the file is not a zip archive; upload the export as the service made it", apperrs.ErrInvalid)
	}
	n, err := io.Copy(f, io.MultiReader(bytes.NewReader(head), io.LimitReader(r, MaxExportBytes+1-int64(read))))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("keep the export: %w", err)
	}
	if n > MaxExportBytes {
		return fmt.Errorf("%w: the export is larger than %d GB", apperrs.ErrInvalid, MaxExportBytes>>30)
	}
	return nil
}

// uploadPath is where the export uploaded as from waits for a workspace's import; empty when from names no upload.
func (s *Service) uploadPath(workspaceID, from string) string {
	if s.uploads == "" || uuid.Validate(from) != nil || workspaceID == "" || strings.ContainsAny(workspaceID, `/\.`) {
		return ""
	}
	return filepath.Join(s.uploads, workspaceID, from+".zip")
}

// sweepUploads deletes a workspace's exports uploaded over ReadyFor ago that no open import reads, so an upload never
// started does not stay on disk; it runs as the next upload starts, with no timer.
func (s *Service) sweepUploads(ctx context.Context, workspaceID string) {
	dir := filepath.Dir(s.uploadPath(workspaceID, ids.New()))
	entries, err := os.ReadDir(dir)
	if dir == "." || err != nil {
		return
	}
	open, err := s.repo.Open(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "list open imports to sweep old exports", "error", err)
		return
	}
	reading := map[string]bool{}
	for _, imp := range open {
		reading[imp.From] = true
	}
	for _, e := range entries {
		info, err := e.Info()
		id := strings.TrimSuffix(e.Name(), ".zip")
		if err != nil || reading[id] || s.now().Sub(info.ModTime()) < ReadyFor {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			s.log.WarnContext(ctx, "delete an old export", "file", e.Name(), "error", err)
		}
	}
}

// discardUpload deletes an ended import's uploaded export, which nothing reads again.
func (s *Service) discardUpload(ctx context.Context, imp *Import) {
	path := s.uploadPath(imp.WorkspaceID, imp.From)
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.WarnContext(ctx, "delete an ended import's export", "import_id", imp.ID, "error", err)
	}
}

// Get returns one import to an Owner of its workspace.
func (s *Service) Get(ctx context.Context, id string) (*Import, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	imp, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get import %s: %w", id, err)
	}
	if err := s.requireOwner(ctx, userID, imp.WorkspaceID); err != nil {
		if errors.Is(err, apperrs.ErrForbidden) {
			return nil, fmt.Errorf("%w: import %s", apperrs.ErrNotFound, id)
		}
		return nil, err
	}
	return imp, nil
}

// ListImportsLimit is how many of a workspace's imports List returns, newest first.
const ListImportsLimit = 20

// List returns a workspace's latest imports to its Owner.
func (s *Service) List(ctx context.Context, workspaceID string) ([]*Import, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.requireOwner(ctx, userID, strings.TrimSpace(workspaceID)); err != nil {
		return nil, err
	}
	return s.repo.ListByWorkspace(ctx, strings.TrimSpace(workspaceID), ListImportsLimit)
}

func (s *Service) requireOwner(ctx context.Context, userID, workspaceID string) error {
	owner, err := s.owners.IsOwner(ctx, userID, workspaceID)
	if err != nil {
		return fmt.Errorf("check owner of workspace %s: %w", workspaceID, err)
	}
	if !owner {
		return fmt.Errorf("%w: only the workspace's Owner can run an import", apperrs.ErrForbidden)
	}
	return nil
}

func callerID(ctx context.Context) (string, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" || actor.Automation != nil {
		return "", fmt.Errorf("%w: an import is run by a signed-in person", apperrs.ErrUnauthorized)
	}
	return actor.ID, nil
}

// startedOnOwnDevice is a person starting the import in their own web session, not a token, an agent or a view-as.
func startedOnOwnDevice(ctx context.Context) bool {
	a, _ := identity.ActorFromCtx(ctx)
	return a.OnOwnDevice()
}
