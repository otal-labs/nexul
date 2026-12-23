package tickets_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// projectGrants is what each person may do in each project, keyed "person/project"; anything else is refused.
type projectGrants map[string][]permissions.Action

func (g projectGrants) RequireProject(ctx context.Context, projectID string, action permissions.Action) error {
	a, _ := identity.ActorFromCtx(ctx)
	if !slices.Contains(g[a.ID+"/"+projectID], action) {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return nil
}

func (projectGrants) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (projectGrants) CallerProjectsIn(context.Context, string, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (projectGrants) Require(context.Context, string, permissions.Action) error { return nil }

// deployedAs is a ticket's test target: the deploy it runs, or the failure to tell.
type deployedAs struct {
	target tickets.TestTarget
	err    error
}

func (d *deployedAs) ResolveTestTarget(context.Context, string, []tickets.BranchLink) (tickets.TestTarget, error) {
	return d.target, d.err
}

// visualRig is the tickets service on a real database with /home and /settings on project-general's visual check. alice
// may do anything there, rita only read, and mallory only knows the other project p-web.
type visualRig struct {
	merges
	h      http.Handler
	s      *storage.Store
	target *deployedAs
}

func newVisualRig(t *testing.T) *visualRig {
	t.Helper()
	db := migrated.DB(t)
	exec := func(stmt string, args ...any) {
		_, err := db.ExecContext(t.Context(), stmt, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1), ('rita', 'rita', 1, 1), ('mallory', 'mallory', 1, 1)`)
	exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 1, 'workspace-default', 1, 1)`)
	exec(`INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES ('web-open', 'p-web', 'Open', 0, 'backlog', '', 1, 1)`)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	r := &visualRig{s: s, target: &deployedAs{target: tickets.TestTarget{DeployID: "d-1", Commit: "abc123"}}}
	r.svc, r.store, r.exec = tickets.NewService(s.Tickets, s.Statuses, nil), s.Tickets, exec
	all := []permissions.Action{permissions.TicketsRead, permissions.TicketsWrite, permissions.ProjectsWrite}
	r.svc.SetGate(projectGrants{"alice/project-general": all, "alice/p-web": all, "rita/project-general": {permissions.TicketsRead}, "mallory/p-web": all})
	r.svc.SetMerges(s.Tickets)
	r.svc.SetVisuals(s.Tickets)
	r.svc.SetFields(s.Tickets)
	r.svc.SetTesting(tickets.Testing{Targets: r.target})
	r.dup, r.keep = r.ticket(t, "Login times out on 3G"), r.ticket(t, "Login timeout on slow networks")
	_, err := r.svc.SetVisualPages(person(), "project-general", []string{"/home", "/settings"})
	require.NoError(t, err)
	h := tickets.NewHandler(r.svc)
	mux := http.NewServeMux()
	mux.Handle("/api/tickets/", h.Routes())
	mux.Handle("/api/visual/", h.VisualRoutes())
	mux.Handle("/api/ticket-fields", h.FieldRoutes())
	mux.Handle("/api/ticket-fields/", h.FieldRoutes())
	r.h = mux
	return r
}

// signedIn is login on their own device.
func signedIn(login string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: login, Session: true})
}

func (r *visualRig) call(ctx context.Context, method, path, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

func (r *visualRig) topics(t *testing.T) []string {
	t.Helper()
	rows, err := r.s.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	var out []string
	for _, row := range rows {
		out = append(out, row.Topic)
	}
	return out
}

// baselineOf is the current baseline of a page at 768.
func (r *visualRig) baselineOf(t *testing.T, path string) *tickets.VisualBaseline {
	t.Helper()
	check, err := r.svc.VisualCheck(person(), r.keep.ID)
	require.NoError(t, err)
	at := slices.IndexFunc(check.Baselines, func(b tickets.VisualBaseline) bool { return b.Path == path && b.Width == 768 })
	if at < 0 {
		return nil
	}
	return &check.Baselines[at]
}

func (r *visualRig) capture(t *testing.T, on *tickets.Ticket, data []byte) *tickets.VisualShot {
	t.Helper()
	shot, err := r.svc.CaptureVisual(person(), on.ID, "/home", 768, data)
	require.NoError(t, err)
	return shot
}

func (r *visualRig) approve(t *testing.T, on *tickets.Ticket, shot *tickets.VisualShot) {
	t.Helper()
	over := ""
	if b := r.baselineOf(t, shot.Path); b != nil {
		over = b.ID
	}
	_, err := r.svc.ApproveVisual(identitytest.OwnDevice(person()), on.ID, tickets.VisualApproval{Path: shot.Path, Width: shot.Width, PictureID: shot.Picture.ID, BaselineID: over})
	require.NoError(t, err)
}

// pictured is a white PNG of w by h with its first red pixels red.
func pictured(t *testing.T, w, h, red int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for i := range red {
		img.Set(i%w, i/w, color.RGBA{R: 255, A: 255})
	}
	return encoded(t, img)
}

func encoded(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

// withChunk puts a chunk of that name after a PNG's header, as a tool leaves a colour profile there.
func withChunk(file []byte, name string, body []byte) []byte {
	const header = 8 + 25
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(body))) //nolint:gosec // a test's few bytes
	chunk = append(append(chunk, name...), body...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return slices.Concat(file[:header], chunk, file[header:])
}

// claiming is a PNG whose header says it is w by h, whatever it holds.
func claiming(file []byte, w, h uint32) []byte {
	out := slices.Clone(file)
	binary.BigEndian.PutUint32(out[16:], w)
	binary.BigEndian.PutUint32(out[20:], h)
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

func TestSetVisualPages_KeepsEachPathOnceInOrderAndRefusesWhatIsNoPath(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	many := make([]string, tickets.MaxVisualPages+1)
	for i := range many {
		many[i] = fmt.Sprintf("/page-%d", i)
	}
	for name, pages := range map[string][]string{
		"no leading slash": {"settings"}, "another host": {"//evil.example.com"}, "a space": {"/a b"}, "a control character": {"/a\x00"},
		"too long": {"/" + strings.Repeat("a", 200)}, "empty": {""}, "too many": many,
	} {
		_, err := r.svc.SetVisualPages(person(), "project-general", pages)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	kept, err := r.svc.VisualPages(person(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, []string{"/home", "/settings"}, kept, "a refused list changes nothing")

	saved, err := r.svc.SetVisualPages(person(), "project-general", []string{" /settings ", "/", "/settings"})
	require.NoError(t, err)
	assert.Equal(t, []string{"/settings", "/"}, saved)
	kept, err = r.svc.VisualPages(person(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, saved, kept)
	other, err := r.svc.VisualPages(person(), "p-web")
	require.NoError(t, err)
	assert.Empty(t, other, "another project's list stays its own")
}

func TestVisual_IsHeldToWhatItsCallerMayDoInTheProject(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	shot := r.capture(t, r.dup, pictured(t, 768, 2, 0))
	r.approve(t, r.dup, shot)
	baseline := r.baselineOf(t, "/home")
	approval := tickets.VisualApproval{Path: "/home", Width: 768, PictureID: shot.Picture.ID, BaselineID: baseline.ID}

	calls := map[string]func(ctx context.Context) error{
		"pages":   func(ctx context.Context) error { _, err := r.svc.VisualPages(ctx, "project-general"); return err },
		"check":   func(ctx context.Context) error { _, err := r.svc.VisualCheck(ctx, r.dup.ID); return err },
		"picture": func(ctx context.Context) error { _, err := r.svc.VisualPicture(ctx, shot.Picture.ID); return err },
		"set pages": func(ctx context.Context) error {
			_, err := r.svc.SetVisualPages(ctx, "project-general", nil)
			return err
		},
		"capture": func(ctx context.Context) error {
			_, err := r.svc.CaptureVisual(ctx, r.dup.ID, "/home", 768, pictured(t, 768, 2, 1))
			return err
		},
		"approve": func(ctx context.Context) error {
			_, err := r.svc.ApproveVisual(identitytest.OwnDevice(ctx), r.dup.ID, approval)
			return err
		},
		"undo": func(ctx context.Context) error {
			return r.svc.UndoVisualBaseline(identitytest.OwnDevice(ctx), baseline.ID)
		},
	}
	for _, tc := range []struct {
		who, call string
		want      error
	}{
		{"rita", "pages", nil}, {"rita", "check", nil}, {"rita", "picture", nil},
		{"rita", "set pages", apperrs.ErrForbidden}, {"rita", "capture", apperrs.ErrForbidden}, {"rita", "approve", apperrs.ErrForbidden}, {"rita", "undo", apperrs.ErrForbidden},
		{"mallory", "pages", apperrs.ErrForbidden}, {"mallory", "check", apperrs.ErrForbidden}, {"mallory", "set pages", apperrs.ErrForbidden},
		{"mallory", "capture", apperrs.ErrForbidden}, {"mallory", "approve", apperrs.ErrForbidden},
		{"mallory", "picture", apperrs.ErrNotFound}, {"mallory", "undo", apperrs.ErrNotFound},
	} {
		assert.ErrorIs(t, calls[tc.call](signedIn(tc.who)), tc.want, "%s: %s", tc.who, tc.call)
	}
	assert.Equal(t, baseline, r.baselineOf(t, "/home"), "no refused call moved the baseline")

	assert.True(t, r.svc.MayCaptureVisual(person(), r.dup))
	assert.False(t, r.svc.MayCaptureVisual(signedIn("rita"), r.dup))
}

// TestCaptureVisual_ComparesWithTheCurrentBaseline walks a page from its first picture through an approval to a change and
// a second approval, and takes that one back.
func TestCaptureVisual_ComparesWithTheCurrentBaseline(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)

	first := r.capture(t, r.dup, pictured(t, 768, 2, 0))
	assert.Equal(t, tickets.VisualNew, first.State)
	assert.Equal(t, "alice", first.Author)
	assert.False(t, first.ByAgent)
	assert.Equal(t, "d-1", first.DeployID)
	assert.Equal(t, "abc123", first.Commit)
	assert.Equal(t, tickets.VisualPicturePath+first.Picture.ID, first.Picture.Src)
	r.approve(t, r.dup, first)
	approved := r.baselineOf(t, "/home")
	require.NotNil(t, approved)
	assert.Equal(t, "alice", approved.ApprovedBy)
	assert.Equal(t, r.dup.ID, approved.TicketID)

	same := r.capture(t, r.keep, withChunk(pictured(t, 768, 2, 0), "tEXt", []byte("Comment\x00another file, the same pixels")))
	assert.Equal(t, tickets.VisualSame, same.State)
	assert.Zero(t, same.ChangedPixels)

	changed := r.capture(t, r.keep, pictured(t, 768, 2, 5))
	assert.Equal(t, tickets.VisualChanged, changed.State)
	assert.Equal(t, 5, changed.ChangedPixels)
	taller := r.capture(t, r.keep, pictured(t, 768, 3, 0))
	assert.Equal(t, 768, taller.ChangedPixels, "a row only the new picture has counts whole")

	require.Equal(t, 3, r.capture(t, r.dup, pictured(t, 768, 2, 3)).ChangedPixels)
	changed = r.capture(t, r.keep, pictured(t, 768, 2, 5))
	r.approve(t, r.keep, changed)
	check, err := r.svc.VisualCheck(person(), r.dup.ID)
	require.NoError(t, err)
	require.Len(t, check.Shots, 1)
	assert.Equal(t, tickets.VisualChanged, check.Shots[0].State, "the older ticket's picture is behind the new baseline")
	assert.Zero(t, check.Shots[0].ChangedPixels, "its count was against a baseline that is gone")

	second := r.baselineOf(t, "/home")
	require.NoError(t, r.svc.UndoVisualBaseline(identitytest.OwnDevice(person()), second.ID))
	assert.Equal(t, approved.ID, r.baselineOf(t, "/home").ID, "undoing leaves the one approved before")
	assert.ErrorIs(t, r.svc.UndoVisualBaseline(identitytest.OwnDevice(person()), second.ID), apperrs.ErrNotFound)
}

func TestApproveVisual_OfAPictureOrOverABaselineReplacedMeanwhile_Conflicts(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	seen := r.capture(t, r.dup, pictured(t, 768, 2, 0))
	newer := r.capture(t, r.dup, pictured(t, 768, 2, 1))
	own := identitytest.OwnDevice(person())
	at := func(picture, over string) tickets.VisualApproval {
		return tickets.VisualApproval{Path: "/home", Width: 768, PictureID: picture, BaselineID: over}
	}

	_, err := r.svc.ApproveVisual(own, r.dup.ID, at(seen.Picture.ID, ""))
	require.ErrorIs(t, err, tickets.ErrVisualMoved, "a newer picture came in")
	_, err = r.svc.ApproveVisual(own, r.keep.ID, at(newer.Picture.ID, ""))
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the ticket has no picture of the page")
	r.approve(t, r.dup, newer)
	first := r.baselineOf(t, "/home")
	other := r.capture(t, r.keep, pictured(t, 768, 2, 2))
	_, err = r.svc.ApproveVisual(own, r.keep.ID, at(other.Picture.ID, ""))
	require.ErrorIs(t, err, tickets.ErrVisualMoved, "a baseline was approved since the person looked")
	r.approve(t, r.keep, other)
	assert.ErrorIs(t, r.svc.UndoVisualBaseline(own, first.ID), tickets.ErrVisualMoved, "only the current baseline is undone")
	assert.Equal(t, other.Picture.ID, r.baselineOf(t, "/home").Picture.ID)
}

func TestCaptureVisual_RefusesWhatIsNoPictureOfTheListedPage(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	good := pictured(t, 768, 2, 0)
	cut := slices.Clone(good)
	cut[len(cut)-20] ^= 0xff
	for name, tc := range map[string]struct {
		path  string
		width int
		data  []byte
		says  string
	}{
		"a page off the list":     {"/billing", 768, good, "does not list that page"},
		"a width not checked":     {"/home", 800, good, "width is one of"},
		"a picture of 800 pixels": {"/home", 768, pictured(t, 800, 2, 0), "800 pixels wide"},
		"four times as dense":     {"/home", 768, pictured(t, 768*4, 1, 0), "two or three times"},
		"no PNG":                  {"/home", 768, []byte("GIF89a"), "not a PNG"},
		"nothing after its mark":  {"/home", 768, good[:8], "damaged"},
		"a cut file":              {"/home", 768, good[:len(good)-20], "damaged"},
		"a broken body":           {"/home", 768, cut, "damaged"},
		"no header":               {"/home", 768, slices.Concat(good[:8], good[33:]), "not a PNG"},
		"too many pixels":         {"/home", 768, claiming(good, 768, 1<<20), "million pixels"},
		"no height":               {"/home", 768, claiming(good, 768, 0), "PNG"},
		"16 bits a channel":       {"/home", 768, encoded(t, image.NewRGBA64(image.Rect(0, 0, 768, 1))), "16 bits"},
		"too large a file":        {"/home", 768, make([]byte, tickets.MaxVisualPicture+1), "at most 4 MiB"},
	} {
		_, err := r.svc.CaptureVisual(person(), r.dup.ID, tc.path, tc.width, tc.data)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
		assert.ErrorContains(t, err, tc.says, name)
	}
	check, err := r.svc.VisualCheck(person(), r.dup.ID)
	require.NoError(t, err)
	assert.Empty(t, check.Shots, "no refused picture is kept")
}

// TestCaptureVisual_StoresOnlyWhatWasCompared: a browser also reads chunks Go does not, so a picture that kept them could
// show a person something else than what was compared.
func TestCaptureVisual_StoresOnlyWhatWasCompared(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	plain := pictured(t, 768, 2, 3)
	shot := r.capture(t, r.dup, append(withChunk(plain, "acTL", make([]byte, 8)), "after the end"...))

	file, err := r.svc.VisualPicture(signedIn("rita"), shot.Picture.ID)
	require.NoError(t, err)
	assert.Equal(t, plain, file.Data)

	grey := image.NewGray(image.Rect(0, 0, 768, 2))
	for i := range grey.Pix {
		grey.Pix[i] = 255
	}
	r.approve(t, r.dup, r.capture(t, r.dup, pictured(t, 768, 2, 0)))
	assert.Equal(t, tickets.VisualSame, r.capture(t, r.dup, encoded(t, grey)).State, "the same pixels in another colour type")
}

func TestVisual_OnAMergedTicket_TakesNoPictureAndNoApproval(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	shot := r.capture(t, r.dup, pictured(t, 768, 2, 0))
	_, err := r.svc.Merge(person(), r.dup.ID, r.keep.ID)
	require.NoError(t, err)

	_, err = r.svc.CaptureVisual(person(), r.dup.ID, "/home", 768, pictured(t, 768, 2, 1))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = r.svc.ApproveVisual(identitytest.OwnDevice(person()), r.dup.ID, tickets.VisualApproval{Path: "/home", Width: 768, PictureID: shot.Picture.ID})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.False(t, r.svc.MayCaptureVisual(person(), r.dup))
	assert.Nil(t, r.baselineOf(t, "/home"))
}

// failingVisuals fails one call to the store by name, as a full disk or a lost read would.
type failingVisuals struct {
	tickets.VisualRepo
	fail string
}

var errDisk = errors.New("disk I/O error")

func (f failingVisuals) or(call string, err error) error {
	if f.fail == call {
		return errDisk
	}
	return err
}

func (f failingVisuals) ListVisualPages(ctx context.Context, projectID string) ([]string, error) {
	pages, err := f.VisualRepo.ListVisualPages(ctx, projectID)
	return pages, f.or("pages", err)
}

func (f failingVisuals) ListVisualShots(ctx context.Context, ticketID string) ([]tickets.VisualShot, error) {
	shots, err := f.VisualRepo.ListVisualShots(ctx, ticketID)
	return shots, f.or("shots", err)
}

func (f failingVisuals) ListVisualBaselines(ctx context.Context, projectID string) ([]tickets.VisualBaseline, error) {
	baselines, err := f.VisualRepo.ListVisualBaselines(ctx, projectID)
	return baselines, f.or("baselines", err)
}

func (f failingVisuals) GetVisualPicture(ctx context.Context, id string) (*tickets.VisualFile, error) {
	file, err := f.VisualRepo.GetVisualPicture(ctx, id)
	return file, f.or("picture", err)
}

// TestVisual_AFailedReadIsAnErrorNeverAnEmptyCheck: a check read as empty would show a changed page as new.
func TestVisual_AFailedReadIsAnErrorNeverAnEmptyCheck(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	r.approve(t, r.dup, r.capture(t, r.dup, pictured(t, 768, 2, 0)))
	for call, reads := range map[string]bool{"pages": true, "shots": true, "baselines": true, "picture": false} {
		r.svc.SetVisuals(failingVisuals{r.s.Tickets, call})
		if reads {
			_, err := r.svc.VisualCheck(person(), r.dup.ID)
			require.ErrorIs(t, err, errDisk, call)
		}
		_, err := r.svc.CaptureVisual(person(), r.dup.ID, "/home", 768, pictured(t, 768, 2, 1))
		require.ErrorIs(t, err, errDisk, call)
	}
	r.svc.SetVisuals(r.s.Tickets)
	r.target.err = errDisk
	_, err := r.svc.CaptureVisual(person(), r.dup.ID, "/home", 768, pictured(t, 768, 2, 1))
	require.ErrorIs(t, err, errDisk, "a picture is never tied to the wrong deploy")
}

// TestVisual_WithoutAStore_HasNoPagesAndTakesNothing: a server without the visual check answers reads as empty.
func TestVisual_WithoutAStore_HasNoPagesAndTakesNothing(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	r.svc.SetVisuals(nil)
	own := identitytest.OwnDevice(person())

	pages, err := r.svc.VisualPages(person(), "project-general")
	require.NoError(t, err)
	assert.Empty(t, pages)
	check, err := r.svc.VisualCheck(person(), r.dup.ID)
	require.NoError(t, err)
	assert.Empty(t, check.Pages)
	_, err = r.svc.SetVisualPages(person(), "project-general", []string{"/"})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.svc.CaptureVisual(person(), r.dup.ID, "/home", 768, nil)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.svc.ApproveVisual(own, r.dup.ID, tickets.VisualApproval{})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, r.svc.UndoVisualBaseline(own, "b-1"), apperrs.ErrNotFound)
	_, err = r.svc.VisualPicture(person(), "p-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// sweeps answers each sweep with the next of errs and says when it ran.
type sweeps struct {
	tickets.VisualRepo
	errs []error
	ran  []time.Time
}

func (s *sweeps) SweepVisuals(_ context.Context, before time.Time) error {
	s.ran = append(s.ran, before)
	return s.errs[len(s.ran)-1]
}

func TestRunVisualSweep_RunsAMinuteAfterStartAndDailyThroughAFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		store := &sweeps{errs: []error{errDisk, nil}}
		svc := tickets.NewService(nil, nil, nil)
		svc.SetVisuals(store)
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Hour)
		defer cancel()
		svc.RunVisualSweep(ctx, slog.New(slog.DiscardHandler))
		month := 30 * 24 * time.Hour
		assert.Equal(t, []time.Time{start.Add(time.Minute - month), start.Add(24*time.Hour + time.Minute - month)}, store.ran)
	})
}

// upload is the multipart form a picture is handed over in; a nil file leaves it out.
func upload(t *testing.T, path, width string, file []byte) (contentType, body string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	require.NoError(t, w.WriteField("path", path))
	require.NoError(t, w.WriteField("width", width))
	if file != nil {
		part, err := w.CreateFormFile("file", "home.png")
		require.NoError(t, err)
		_, err = part.Write(file)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return w.FormDataContentType(), b.String()
}

func TestVisualHandler_TakesAPictureAndServesItToReaders(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	visual := "/api/tickets/" + r.dup.ID + "/visual"
	data := pictured(t, 768, 2, 0)
	send := func(width string, file []byte) *httptest.ResponseRecorder {
		contentType, body := upload(t, "/home", width, file)
		return r.call(person(), http.MethodPost, visual, contentType, body)
	}

	assert.Equal(t, http.StatusBadRequest, r.call(person(), http.MethodPost, visual, "application/json", `{}`).Code, "no form")
	assert.Equal(t, http.StatusBadRequest, send("768", nil).Code, "no file")
	assert.Equal(t, http.StatusBadRequest, send("wide", data).Code, "no number")
	assert.Equal(t, http.StatusBadRequest, send("768", make([]byte, tickets.MaxVisualPicture+1<<20)).Code, "a file past the cap")
	rec := send("768", data)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var shot tickets.VisualShot
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &shot))

	rec = r.call(signedIn("rita"), http.MethodGet, shot.Picture.Src, "", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, data, rec.Body.Bytes())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"), "a stranger's file is never sniffed")
	assert.Contains(t, rec.Header().Get("Cache-Control"), "private", "no shared cache keeps a project's picture")
	assert.Equal(t, http.StatusNotFound, r.call(signedIn("mallory"), http.MethodGet, shot.Picture.Src, "", "").Code)

	var check tickets.VisualCheck
	rec = r.call(signedIn("rita"), http.MethodGet, visual, "", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &check))
	assert.Equal(t, []string{"/home", "/settings"}, check.Pages)
	assert.Equal(t, tickets.VisualWidths, check.Widths)
	require.Len(t, check.Shots, 1)
}

func TestVisualHandler_OnlyAPersonOnTheirOwnDeviceApprovesAndUndoes(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	shot := r.capture(t, r.dup, pictured(t, 768, 2, 0))
	approve := "/api/tickets/" + r.dup.ID + "/visual/approve"
	body := `{"path":"/home","width":768,"picture_id":"` + shot.Picture.ID + `","baseline_id":""}`

	assert.Equal(t, http.StatusForbidden, r.call(agent(), http.MethodPost, approve, "", body).Code, "a token approves nothing")
	assert.Equal(t, http.StatusBadRequest, r.call(person(), http.MethodPost, approve, "", `{`).Code)
	assert.Nil(t, r.baselineOf(t, "/home"))
	require.Equal(t, http.StatusOK, r.call(person(), http.MethodPost, approve, "", body).Code)
	undo := "/api/visual/baselines/" + r.baselineOf(t, "/home").ID
	assert.Equal(t, http.StatusForbidden, r.call(agent(), http.MethodDelete, undo, "", "").Code)
	require.NotNil(t, r.baselineOf(t, "/home"))
	assert.Equal(t, http.StatusNoContent, r.call(person(), http.MethodDelete, undo, "", "").Code)
	assert.Nil(t, r.baselineOf(t, "/home"))
}

func TestVisualHandler_Pages(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	const pages = "/api/visual/pages"
	for name, tc := range map[string]struct {
		ctx          context.Context
		method, path string
		body         string
		want         int
	}{
		"no project to read":  {person(), http.MethodGet, pages, "", http.StatusBadRequest},
		"no project to write": {person(), http.MethodPut, pages, `{"pages":["/"]}`, http.StatusBadRequest},
		"a broken body":       {person(), http.MethodPut, pages, `{`, http.StatusBadRequest},
		"a reader's save":     {signedIn("rita"), http.MethodPut, pages, `{"project_id":"project-general","pages":["/"]}`, http.StatusForbidden},
	} {
		assert.Equal(t, tc.want, r.call(tc.ctx, tc.method, tc.path, "", tc.body).Code, name)
	}
	rec := r.call(signedIn("rita"), http.MethodGet, pages+"?project_id=project-general", "", "")
	assert.JSONEq(t, `["/home","/settings"]`, rec.Body.String())
	rec = r.call(person(), http.MethodPut, pages, "", `{"project_id":"project-general","pages":["/billing"]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `["/billing"]`, rec.Body.String())
	assert.Contains(t, r.topics(t), tickets.TopicVisualChanged)
}
