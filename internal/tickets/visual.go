package tickets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// MaxVisualPages is how many pages a project's visual check lists.
	MaxVisualPages = 20
	// MaxVisualPicture caps one picture's file.
	MaxVisualPicture = 4 << 20
	// MaxVisualBytes caps what one project's pictures weigh together, baselines too. The current baselines and one whole
	// ticket fit in it.
	MaxVisualBytes = 512 << 20
	// KeptVisualBaselines is how many approvals of one page and width are kept, so an approval can be undone.
	KeptVisualBaselines = 3
	// visualLife is how long a ticket's pictures and a page taken off the list are kept.
	visualLife          = 30 * 24 * time.Hour
	visualSweepDelay    = time.Minute
	visualSweepInterval = 24 * time.Hour
	maxVisualPath       = 200
)

// VisualWidths are the viewport widths a page is checked at.
var VisualWidths = []int{768, 1024, 1440}

// States of a picture beside its baseline.
const (
	VisualNew     = "new"
	VisualChanged = "changed"
	VisualSame    = "same"
)

// VisualImage is a stored picture without its bytes.
type VisualImage struct {
	ID     string `json:"id"`
	Src    string `json:"src"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// VisualPicturePath is where a picture is served, before its id.
const VisualPicturePath = "/api/visual/pictures/"

// NewVisualImage names a stored picture by where it is served.
func NewVisualImage(id string, width, height int) VisualImage {
	return VisualImage{ID: id, Src: VisualPicturePath + id, Width: width, Height: height}
}

// VisualBaseline is the picture a person last approved for a page and width. It names no ticket once the one it was
// approved on left the project.
type VisualBaseline struct {
	ID           string      `json:"id"`
	ProjectID    string      `json:"-"`
	Path         string      `json:"path"`
	Width        int         `json:"width"`
	Picture      VisualImage `json:"picture"`
	TicketID     string      `json:"ticket_id,omitempty"`
	TicketKey    string      `json:"ticket_key,omitempty"`
	TicketMerged bool        `json:"ticket_merged"`
	ApprovedBy   string      `json:"approved_by"`
	ApprovedAt   time.Time   `json:"approved_at"`
}

// VisualShot is the newest picture a ticket has of a page at a width. ChangedPixels is set only while the baseline it
// was compared with is still the current one.
type VisualShot struct {
	TicketID      string          `json:"-"`
	ProjectID     string          `json:"-"`
	Path          string          `json:"path"`
	Width         int             `json:"width"`
	State         string          `json:"state"`
	Picture       VisualImage     `json:"picture"`
	Baseline      *VisualBaseline `json:"-"`
	ComparedTo    string          `json:"-"`
	ChangedPixels int             `json:"changed_pixels,omitempty"`
	DeployID      string          `json:"deploy_id,omitempty"`
	Commit        string          `json:"commit,omitempty"`
	Author        string          `json:"author"`
	ByAgent       bool            `json:"by_agent"`
	CreatedAt     time.Time       `json:"created_at"`
}

// VisualCheck is a ticket's visual check: what its project lists, and the pictures handed over so far.
type VisualCheck struct {
	Pages  []string     `json:"pages"`
	Widths []int        `json:"widths"`
	Shots  []VisualShot `json:"shots"`
	// Baselines are the current ones of the listed pages, whether this ticket has a picture of the page or not.
	Baselines []VisualBaseline `json:"baselines"`
}

// VisualFile is a stored picture with its bytes.
type VisualFile struct {
	ID        string
	ProjectID string
	Pixels    string
	Width     int
	Height    int
	Data      []byte
}

// VisualApproval is what a person approves: the picture they looked at, over the baseline they saw, empty for none.
type VisualApproval struct {
	Path       string `json:"path"`
	Width      int    `json:"width"`
	PictureID  string `json:"picture_id"`
	BaselineID string `json:"baseline_id"`
}

// VisualRepo persists visual checks (ADR 0430).
type VisualRepo interface {
	ListVisualPages(ctx context.Context, projectID string) ([]string, error)
	SaveVisualPages(ctx context.Context, projectID string, paths []string, at time.Time, evts ...eventbus.OutboxEvent) error
	ListVisualShots(ctx context.Context, ticketID string) ([]VisualShot, error)
	// ListVisualBaselines returns the current baseline of each page and width.
	ListVisualBaselines(ctx context.Context, projectID string) ([]VisualBaseline, error)
	GetVisualPicture(ctx context.Context, id string) (*VisualFile, error)
	// SaveVisualShot replaces the ticket's picture of that page and width, and refuses a page off the list with ErrVisualPage.
	SaveVisualShot(ctx context.Context, shot VisualShot, file VisualFile, evts ...eventbus.OutboxEvent) error
	// ApproveVisual refuses with ErrVisualMoved once the picture or the baseline is not the one named.
	ApproveVisual(ctx context.Context, b VisualBaseline, over string, evts ...eventbus.OutboxEvent) error
	GetVisualBaseline(ctx context.Context, id string) (*VisualBaseline, error)
	// DropVisualBaseline refuses with ErrVisualMoved a baseline a newer one replaced.
	DropVisualBaseline(ctx context.Context, b VisualBaseline, evts ...eventbus.OutboxEvent) error
	// SweepVisuals drops shots and unlisted pages older than before, then pictures nothing shows.
	SweepVisuals(ctx context.Context, before time.Time) error
}

var (
	// ErrVisualPage refuses a page its project does not list.
	ErrVisualPage = fmt.Errorf("%w: the project's visual check does not list that page; its settings and project_get name the pages", apperrs.ErrInvalid)
	// ErrVisualMoved refuses a decision made on a picture or a baseline that was replaced meanwhile.
	ErrVisualMoved = fmt.Errorf("%w: a newer picture or baseline replaced the one you looked at; look again", apperrs.ErrConflict)

	errVisualOnOwnDevice = fmt.Errorf("%w: a baseline is approved or undone in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)
	errVisualUnwired     = fmt.Errorf("%w: visual checks are not available", apperrs.ErrNotFound)
)

// SetVisuals wires visual checks; unset, no project has pages to check.
func (s *Service) SetVisuals(r VisualRepo) { s.visuals = r }

// VisualPages returns the pages a project's visual check lists; it needs tickets:read there.
func (s *Service) VisualPages(ctx context.Context, projectID string) ([]string, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	if s.visuals == nil {
		return []string{}, nil
	}
	return s.visuals.ListVisualPages(ctx, projectID)
}

// SetVisualPages replaces the list; it needs projects:write. A page left out keeps its baselines for 30 days.
func (s *Service) SetVisualPages(ctx context.Context, projectID string, paths []string) ([]string, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	paths, err := cleanVisualPages(paths)
	if err != nil {
		return nil, err
	}
	if s.visuals == nil {
		return nil, errVisualUnwired
	}
	evt := visualEvent(ctx, VisualChangedEvent{ProjectID: projectID, Change: "pages"})
	if err := s.visuals.SaveVisualPages(ctx, projectID, paths, s.now().UTC(), evt); err != nil {
		return nil, fmt.Errorf("save visual pages of project %s: %w", projectID, err)
	}
	return paths, nil
}

func cleanVisualPages(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || utf8.RuneCountInString(p) > maxVisualPath || strings.ContainsFunc(p, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) {
			return nil, fmt.Errorf("%w: page %q is not a path such as /settings, of at most %d characters without spaces", apperrs.ErrInvalid, p, maxVisualPath)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > MaxVisualPages {
		return nil, fmt.Errorf("%w: a project lists at most %d pages, got %d", apperrs.ErrInvalid, MaxVisualPages, len(out))
	}
	return out, nil
}

// VisualCheck returns a ticket's pictures beside their baselines; it needs tickets:read on the ticket.
func (s *Service) VisualCheck(ctx context.Context, ticketID string) (*VisualCheck, error) {
	return readOf(ctx, s, ticketID, s.VisualCheckOf)
}

// VisualCheckOf is VisualCheck for a ticket already loaded.
func (s *Service) VisualCheckOf(ctx context.Context, t *Ticket) (*VisualCheck, error) {
	if err := s.require(ctx, t.ProjectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	out := &VisualCheck{Pages: []string{}, Widths: VisualWidths, Shots: []VisualShot{}, Baselines: []VisualBaseline{}}
	if s.visuals == nil {
		return out, nil
	}
	var err error
	if out.Pages, err = s.visuals.ListVisualPages(ctx, t.ProjectID); err != nil || len(out.Pages) == 0 {
		return out, err
	}
	if out.Shots, err = s.visuals.ListVisualShots(ctx, t.ID); err != nil {
		return nil, err
	}
	if out.Baselines, err = s.visuals.ListVisualBaselines(ctx, t.ProjectID); err != nil {
		return nil, err
	}
	for i := range out.Shots {
		out.Shots[i].beside(out.Baselines)
	}
	return out, nil
}

// beside sets the shot's state from the current baseline of its page and width. Equal pixels are one stored picture.
func (v *VisualShot) beside(baselines []VisualBaseline) {
	v.State = VisualNew
	at := slices.IndexFunc(baselines, func(b VisualBaseline) bool { return b.Path == v.Path && b.Width == v.Width })
	if at >= 0 {
		v.Baseline, v.State = &baselines[at], VisualChanged
	}
	if at >= 0 && v.Baseline.Picture.ID == v.Picture.ID {
		v.State = VisualSame
	}
	if v.State != VisualChanged || v.ComparedTo != v.Baseline.Picture.ID {
		v.ChangedPixels = 0
	}
}

// CaptureVisual keeps a PNG of a listed page as the ticket's newest at that width, compared with the baseline and tied to
// the deploy the ticket is tested on; it needs tickets:write.
func (s *Service) CaptureVisual(ctx context.Context, ticketID, path string, width int, data []byte) (*VisualShot, error) {
	t, err := s.load(ctx, ticketID, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if err := s.refuseMerged(ctx, t); err != nil {
		return nil, err
	}
	author, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}
	if s.visuals == nil {
		return nil, errVisualUnwired
	}
	if !slices.Contains(VisualWidths, width) {
		return nil, fmt.Errorf("%w: width is one of %v, got %d", apperrs.ErrInvalid, VisualWidths, width)
	}
	pages, err := s.visuals.ListVisualPages(ctx, t.ProjectID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(pages, path) {
		return nil, ErrVisualPage
	}
	target, err := s.TestTarget(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	shot := VisualShot{
		TicketID: t.ID, ProjectID: t.ProjectID, Path: path, Width: width, DeployID: target.DeployID, Commit: target.Commit,
		Author: author, ByAgent: agentRecords(ctx, ctx.Value(viaMCPKey{}) != nil), CreatedAt: s.now().UTC(),
	}
	file, err := s.compareVisual(ctx, &shot, data)
	if err != nil {
		return nil, err
	}
	evt := visualEvent(ctx, VisualChangedEvent{ProjectID: t.ProjectID, TicketID: t.ID, Path: path, Width: width, Change: "captured"})
	if err := s.visuals.SaveVisualShot(ctx, shot, file, evt); err != nil {
		return nil, fmt.Errorf("save picture of %s on ticket %s: %w", path, t.ID, err)
	}
	check, err := s.VisualCheck(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(check.Shots, func(v VisualShot) bool { return v.Path == path && v.Width == width })
	if at < 0 {
		return nil, ErrVisualPage
	}
	return &check.Shots[at], nil
}

// compareVisual reads the picture and counts what differs from the current baseline, one picture at a time on this
// server, since each is held decoded.
func (s *Service) compareVisual(ctx context.Context, shot *VisualShot, data []byte) (VisualFile, error) {
	select {
	case visualTurn <- struct{}{}:
		defer func() { <-visualTurn }()
	case <-ctx.Done():
		return VisualFile{}, ctx.Err()
	}
	img, data, err := readPicture(data)
	if err != nil {
		return VisualFile{}, err
	}
	size := img.Bounds().Size()
	if size.X%shot.Width != 0 || size.X/shot.Width > 3 {
		return VisualFile{}, fmt.Errorf("%w: the picture is %d pixels wide; one of a %d pixel viewport is %d, or two or three times that on a dense screen", apperrs.ErrInvalid, size.X, shot.Width, shot.Width)
	}
	file := VisualFile{ID: ids.New(), ProjectID: shot.ProjectID, Pixels: pixelHash(img), Width: size.X, Height: size.Y, Data: data}
	baselines, err := s.visuals.ListVisualBaselines(ctx, shot.ProjectID)
	if err != nil {
		return VisualFile{}, err
	}
	at := slices.IndexFunc(baselines, func(b VisualBaseline) bool { return b.Path == shot.Path && b.Width == shot.Width })
	if at < 0 {
		return file, nil
	}
	before, err := s.visuals.GetVisualPicture(ctx, baselines[at].Picture.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return file, nil
	}
	if err != nil {
		return VisualFile{}, err
	}
	shot.ComparedTo = before.ID
	if before.Pixels == file.Pixels {
		return file, nil
	}
	was, _, err := readPicture(before.Data)
	if err != nil {
		return VisualFile{}, fmt.Errorf("read baseline picture %s: %w", before.ID, err)
	}
	shot.ChangedPixels = changedPixels(was, img)
	return file, nil
}

// ApproveVisual makes the picture a person looked at the baseline of its page and width; it needs tickets:write.
func (s *Service) ApproveVisual(own identity.OwnDevice, ticketID string, a VisualApproval) (*VisualCheck, error) {
	ctx := own.Context()
	t, err := s.load(ctx, ticketID, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if err := s.refuseMerged(ctx, t); err != nil {
		return nil, err
	}
	approver, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}
	if s.visuals == nil {
		return nil, errVisualUnwired
	}
	b := VisualBaseline{
		ID: ids.New(), ProjectID: t.ProjectID, Path: a.Path, Width: a.Width, Picture: VisualImage{ID: a.PictureID},
		TicketID: t.ID, ApprovedBy: approver, ApprovedAt: s.now().UTC(),
	}
	evt := visualEvent(ctx, VisualChangedEvent{ProjectID: t.ProjectID, TicketID: t.ID, Path: a.Path, Width: a.Width, Change: "approved"})
	if err := s.visuals.ApproveVisual(ctx, b, a.BaselineID, evt); err != nil {
		return nil, fmt.Errorf("approve %s at %d: %w", a.Path, a.Width, err)
	}
	return s.VisualCheck(ctx, t.ID)
}

// UndoVisualBaseline takes the current baseline back, which leaves the one approved before it; it needs tickets:write.
func (s *Service) UndoVisualBaseline(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	if s.visuals == nil {
		return errVisualUnwired
	}
	b, err := s.visuals.GetVisualBaseline(ctx, id)
	if err != nil {
		return err
	}
	if err := s.requireSeen(ctx, b.ProjectID); err != nil {
		return fmt.Errorf("baseline %s: %w", id, err)
	}
	if err := s.require(ctx, b.ProjectID, permissions.TicketsWrite); err != nil {
		return err
	}
	evt := visualEvent(ctx, VisualChangedEvent{ProjectID: b.ProjectID, TicketID: b.TicketID, Path: b.Path, Width: b.Width, Change: "undone"})
	if err := s.visuals.DropVisualBaseline(ctx, *b, evt); err != nil {
		return fmt.Errorf("undo baseline %s: %w", id, err)
	}
	return nil
}

// MayCaptureVisual says whether the caller could hand over a picture on a ticket, before one is asked of them.
func (s *Service) MayCaptureVisual(ctx context.Context, t *Ticket) bool {
	return s.require(ctx, t.ProjectID, permissions.TicketsWrite) == nil && s.refuseMerged(ctx, t) == nil
}

// VisualPicture returns a stored picture to whoever may read its project's tickets.
func (s *Service) VisualPicture(ctx context.Context, id string) (*VisualFile, error) {
	if s.visuals == nil {
		return nil, errVisualUnwired
	}
	file, err := s.visuals.GetVisualPicture(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireSeen(ctx, file.ProjectID); err != nil {
		return nil, fmt.Errorf("picture %s: %w", id, err)
	}
	return file, nil
}

// SweepVisuals drops the pictures of checks older than 30 days, and what a page taken off the list that long ago held.
func (s *Service) SweepVisuals(ctx context.Context) error {
	return s.visuals.SweepVisuals(ctx, s.now().Add(-visualLife))
}

// RunVisualSweep runs SweepVisuals a minute after start and daily after that, until ctx is cancelled.
func (s *Service) RunVisualSweep(ctx context.Context, log *slog.Logger) {
	timer := time.NewTimer(visualSweepDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(visualSweepInterval)
		if err := s.SweepVisuals(ctx); err != nil {
			log.Warn("old visual check pictures not dropped", "error", err)
		}
	}
}

func visualEvent(ctx context.Context, e VisualChangedEvent) eventbus.OutboxEvent {
	e.Actor = ActorOf(ctx)
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicVisualChanged, Payload: e}
}
