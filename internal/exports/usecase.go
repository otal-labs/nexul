package exports

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// listLimit is how many of a workspace's exports the Export page shows.
const listLimit = 20

// Service runs exports; HTTP and MCP both go through it (ADR 0019).
type Service struct {
	repo Repo
	read Reader
	gate Gate
	dir  string
	log  *slog.Logger
	now  func() time.Time
	// pageSize bounds every page the writer reads.
	pageSize int
	// free reads the space left under the export folder.
	free func(dir string) (uint64, error)
}

// Deps are the Service's collaborators.
type Deps struct {
	Repo   Repo
	Reader Reader
	Gate   Gate
	// Dir holds the written zips, beside the database.
	Dir string
	Log *slog.Logger
}

// NewService wires the export service.
func NewService(d Deps) *Service {
	s := &Service{repo: d.Repo, read: d.Reader, gate: d.Gate, dir: d.Dir, log: d.Log, now: time.Now, pageSize: 200, free: diskFree}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

// Start queues an export of projectID for the loop to write as the caller; it needs workspaces:export in the
// project's workspace and tickets:read in the project.
func (s *Service) Start(ctx context.Context, projectID string) (*Export, error) {
	userID, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project_id is required; project_list lists them", apperrs.ErrInvalid)
	}
	p, err := s.read.Project(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("export project %s: %w", projectID, err)
	}
	if err := s.allowed(ctx, p); err != nil {
		return nil, err
	}
	if err := s.roomToWrite(); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	e := &Export{
		ID: rand.Text(), WorkspaceID: p.WorkspaceID, ProjectID: p.ID, State: StateQueued, CreatedBy: userID,
		CreatedAt: now, UpdatedAt: now,
	}
	err = s.repo.Create(ctx, e)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("%w: this workspace already has an export under way; wait for it to finish", apperrs.ErrConflict)
	}
	if err != nil {
		return nil, fmt.Errorf("start export: %w", err)
	}
	return s.shaped(e, true), nil
}

// Get is one export, for anyone who may export in its workspace; only its creator gets its download link, while they
// still read its project.
func (s *Service) Get(ctx context.Context, id string) (*Export, error) {
	if _, err := callerID(ctx); err != nil {
		return nil, err
	}
	e, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, fmt.Errorf("get export %s: %w", id, err)
	}
	err = s.gate.Require(ctx, e.WorkspaceID, permissions.WorkspacesExport)
	if permissions.Refused(err) {
		return nil, fmt.Errorf("%w: export %s", apperrs.ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("get export %s: %w", id, err)
	}
	mine, err := s.downloads(ctx, e)
	if err != nil {
		return nil, fmt.Errorf("get export %s: %w", id, err)
	}
	return s.shaped(e, mine), nil
}

// downloads reports that the caller is e's creator and may still read its project's tickets, as starting it took. A
// project deleted since has no rules left, and its export is what its creator kept of it.
func (s *Service) downloads(ctx context.Context, e *Export) (bool, error) {
	if !identity.IsSelf(ctx, e.CreatedBy) || e.State != StateCompleted {
		return false, nil
	}
	_, err := s.read.Project(ctx, e.ProjectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	err = s.gate.RequireProject(ctx, e.ProjectID, permissions.TicketsRead)
	if permissions.Refused(err) {
		return false, nil
	}
	return err == nil, err
}

// List is the workspace's latest exports, newest first.
func (s *Service) List(ctx context.Context, workspaceID string) ([]*Export, error) {
	if _, err := callerID(ctx); err != nil {
		return nil, err
	}
	if err := s.gate.Require(ctx, workspaceID, permissions.WorkspacesExport); err != nil {
		return nil, err
	}
	list, err := s.repo.ListByWorkspace(ctx, workspaceID, listLimit)
	if err != nil {
		return nil, fmt.Errorf("list exports: %w", err)
	}
	for i, e := range list {
		mine, err := s.downloads(ctx, e)
		if err != nil {
			return nil, fmt.Errorf("list exports: %w", err)
		}
		list[i] = s.shaped(e, mine)
	}
	return list, nil
}

// One call would otherwise carry a whole project out for any token or agent grant the creator ever issued.
var errDownloadOnOwnDevice = fmt.Errorf("%w: download an export from the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Download opens a completed export's zip for its creator, on a device session, while they still hold
// workspaces:export and read its project, and it has not expired; anyone else, and an expired export, is ErrNotFound.
func (s *Service) Download(own identity.OwnDevice, id string) (*os.File, *Export, error) {
	ctx := own.Context()
	e, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if e.DownloadURL == "" {
		return nil, nil, fmt.Errorf("%w: export %s has no file to download; only its creator downloads it, for %s after it is written", apperrs.ErrNotFound, id, KeepFor)
	}
	f, err := os.Open(s.path(e.ID))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: export %s's file is gone", apperrs.ErrNotFound, id)
	}
	return f, e, nil
}

// FileName is what a download saves the zip as.
func FileName(p string, e *Export) string {
	return fmt.Sprintf("%s-export-%s.zip", p, e.CreatedAt.Format("2006-01-02"))
}

// allowed is what a start, and the loop again before it writes, require of the person exporting.
func (s *Service) allowed(ctx context.Context, p Project) error {
	if err := s.gate.RequireProject(ctx, p.ID, permissions.TicketsRead); err != nil {
		return err
	}
	return s.gate.Require(ctx, p.WorkspaceID, permissions.WorkspacesExport)
}

// shaped adds the download link when the reader is the export's creator and its file is still there.
func (s *Service) shaped(e *Export, creator bool) *Export {
	out := *e
	out.DownloadURL = ""
	if creator && e.State == StateCompleted && e.ExpiresAt != nil && s.now().Before(*e.ExpiresAt) {
		out.DownloadURL = "/api/exports/" + e.ID + "/download"
	}
	return &out
}

func (s *Service) path(id string) string { return filepath.Join(s.dir, id+".zip") }

// minFree is the space an export must leave on the disk under the database, whose every write fails once it is full.
const minFree = 1 << 30

const lowSpace = "the disk the database is on has under 1 GB free; free some space, then export again"

var errLowSpace = fmt.Errorf("%w: %s", apperrs.ErrConflict, lowSpace)

// roomToWrite refuses an export while the disk under the database is nearly full.
func (s *Service) roomToWrite() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("make export folder: %w", err)
	}
	free, err := s.free(s.dir)
	if err != nil {
		return fmt.Errorf("read free space: %w", err)
	}
	if free < minFree {
		return errLowSpace
	}
	return nil
}

func callerID(ctx context.Context) (string, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" || actor.Automation != nil {
		return "", fmt.Errorf("%w: an export is run by a signed-in person", apperrs.ErrUnauthorized)
	}
	return actor.ID, nil
}
