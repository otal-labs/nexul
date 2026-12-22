package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// shotOf is a PNG w wide and 4 tall whose first marked pixels are red on white, compressed at level.
func shotOf(t *testing.T, w, marked int, level png.CompressionLevel) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, 4))
	for i := range w * 4 {
		c := color.RGBA{R: 255, G: 255, B: 255, A: 255}
		if i < marked {
			c = color.RGBA{R: 200, A: 255}
		}
		img.SetRGBA(i%w, i/w, c)
	}
	return encodedPNG(t, img, level)
}

func encodedPNG(t *testing.T, img image.Image, level png.CompressionLevel) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, (&png.Encoder{CompressionLevel: level}).Encode(&buf, img))
	return buf.Bytes()
}

// claiming rewrites a PNG's header to say it is w by h, which its few bytes do not hold.
func claiming(file []byte, w, h uint32) []byte {
	out := bytes.Clone(file)
	binary.BigEndian.PutUint32(out[16:], w)
	binary.BigEndian.PutUint32(out[20:], h)
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

// withChunks puts extra chunks after a PNG's header and bytes after its end, which a browser reads and Go's decoder skips.
func withChunks(file []byte, names ...string) []byte {
	const header = 8 + 25
	out := bytes.Clone(file[:header])
	for _, name := range names {
		body := append([]byte(name), 0, 0, 0, 2, 0, 0, 0, 0)
		out = binary.BigEndian.AppendUint32(out, uint32(len(body)-4))
		out = binary.BigEndian.AppendUint32(append(out, body...), crc32.ChecksumIEEE(body))
	}
	return append(append(out, file[header:]...), "after the end"...)
}

func countRows(t *testing.T, f permFixture, table string) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM `+table).Scan(&n)) //nolint:gosec // table is a constant of this file
	return n
}

// TestVisualChecks_RefusesWhatIsNoPictureOfAListedPage: a file is judged by its header before it is decoded, and a refused one,
// or one from somebody who only reads, leaves nothing stored.
func TestVisualChecks_RefusesWhatIsNoPictureOfAListedPage(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner := as(uOwner)
	tk, err := s.Create(owner, pGeneral, "Widen the header", "", "", "")
	require.NoError(t, err)
	good := shotOf(t, 768, 0, png.DefaultCompression)

	_, err = s.CaptureVisual(owner, tk.ID, "/settings", 768, good)
	require.ErrorIs(t, err, tickets.ErrVisualPage, "a project that lists no page takes no picture")
	for _, pages := range [][]string{{"settings"}, {"//example.com"}, {"/a b"}, {"/a\nb"}, manyPages(tickets.MaxVisualPages + 1)} {
		_, err := s.SetVisualPages(owner, pGeneral, pages)
		require.ErrorIs(t, err, apperrs.ErrInvalid, "%q", pages[0])
	}
	_, err = s.SetVisualPages(as(uReader), pGeneral, []string{"/settings"})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading a project does not set its pages")
	_, err = s.SetVisualPages(owner, pGeneral, []string{"/settings"})
	require.NoError(t, err)

	for name, c := range map[string]struct {
		path  string
		width int
		file  []byte
	}{
		"a page off the list":         {"/other", 768, good},
		"a width off the list":        {"/settings", 800, good},
		"a picture of another width":  {"/settings", 1024, good},
		"no picture":                  {"/settings", 768, []byte("<svg onload=alert(1)>")},
		"a header with nothing in it": {"/settings", 768, good[:40]},
		"more pixels than it holds":   {"/settings", 768, claiming(good, 768, 1<<30)},
		"sides that overflow":         {"/settings", 768, claiming(good, 1<<30, 1<<30)},
		"16 bits a channel":           {"/settings", 768, encodedPNG(t, image.NewRGBA64(image.Rect(0, 0, 768, 1)), png.DefaultCompression)},
		"a file over the cap":         {"/settings", 768, append(bytes.Clone(good), make([]byte, tickets.MaxVisualPicture)...)},
	} {
		_, err := s.CaptureVisual(owner, tk.ID, c.path, c.width, c.file)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	_, err = s.CaptureVisual(as(uReader), tk.ID, "/settings", 768, good)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Zero(t, countRows(t, f, "visual_pictures"))
	assert.Zero(t, countRows(t, f, "visual_shots"))

	shot, err := s.CaptureVisual(as(uWriter), tk.ID, "/settings", 768, good)
	require.NoError(t, err)
	_, err = s.VisualPicture(as(uReader), shot.Picture.ID)
	require.NoError(t, err)
	_, err = s.VisualPicture(as(uOutsider), shot.Picture.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a stranger to the project learns of no picture")
	_, err = s.ApproveVisual(identitytest.OwnDevice(signedIn(uReader)), tk.ID, tickets.VisualApproval{Path: "/settings", Width: 768, PictureID: shot.Picture.ID})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

// TestVisualChecks_WhatIsComparedIsWhatIsShown: an animation, a colour correction or a note beside the pixels is not stored, so
// no file reads as the approved picture and shows another.
func TestVisualChecks_WhatIsComparedIsWhatIsShown(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner := as(uOwner)
	_, err := s.SetVisualPages(owner, pGeneral, []string{"/"})
	require.NoError(t, err)
	tk, err := s.Create(owner, pGeneral, "Widen the header", "", "", "")
	require.NoError(t, err)
	still := shotOf(t, 768, 3, png.DefaultCompression)
	shot, err := s.CaptureVisual(owner, tk.ID, "/", 768, withChunks(still, "acTL", "fcTL", "gAMA", "tEXt", "fdAT"))
	require.NoError(t, err)
	stored, err := s.VisualPicture(owner, shot.Picture.ID)
	require.NoError(t, err)
	assert.Equal(t, still, stored.Data)
}

// TestVisualChecks_APicturePastWhatAProjectHoldsPushesTheOldestOut: a shared picture weighs once and baselines weigh too; tickets'
// oldest pictures go first, then approvals already replaced, and never a current baseline or the new picture.
func TestVisualChecks_APicturePastWhatAProjectHoldsPushesTheOldestOut(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner, me := as(uOwner), identitytest.OwnDevice(signedIn(uOwner))
	_, err := s.SetVisualPages(owner, pGeneral, []string{"/"})
	require.NoError(t, err)
	ticket := func() string {
		tk, err := s.Create(owner, pGeneral, "Widen the header", "", "", "")
		require.NoError(t, err)
		return tk.ID
	}
	capture := func(id string, marked int) *tickets.VisualShot {
		shot, err := s.CaptureVisual(owner, id, "/", 768, shotOf(t, 768, marked, png.DefaultCompression))
		require.NoError(t, err)
		return shot
	}
	weigh := func(each int) {
		_, err := f.db.ExecContext(t.Context(), `UPDATE visual_pictures SET size = ?`, each)
		require.NoError(t, err)
	}
	approver := ticket()
	over := ""
	for marked := range 2 {
		check, err := s.ApproveVisual(me, approver, tickets.VisualApproval{Path: "/", Width: 768, PictureID: capture(approver, marked).Picture.ID, BaselineID: over})
		require.NoError(t, err)
		over = check.Shots[0].Baseline.ID
	}
	oldest, twin := ticket(), ticket()
	capture(oldest, 7)
	capture(twin, 7)
	_, err = f.db.ExecContext(t.Context(), `UPDATE visual_shots SET created_at = created_at - 60 WHERE ticket_id = ?`, oldest)
	require.NoError(t, err)

	weigh(tickets.MaxVisualBytes/3 - 1000)
	capture(ticket(), 8)
	assert.Equal(t, 4, countRows(t, f, "visual_pictures"), "a picture two tickets show weighs once, so all of them fit")

	weigh(tickets.MaxVisualBytes / 4)
	capture(ticket(), 9)
	assert.Equal(t, [2]int{4, 2}, [2]int{countRows(t, f, "visual_pictures"), countRows(t, f, "visual_baselines")}, "the tickets' oldest go before an approval does")

	weigh(tickets.MaxVisualBytes)
	last := capture(ticket(), 10)
	assert.Equal(t, 1, countRows(t, f, "visual_baselines"), "an approval already replaced goes last")
	check, err := s.VisualCheck(owner, approver)
	require.NoError(t, err)
	require.Len(t, check.Baselines, 1)
	assert.Equal(t, over, check.Baselines[0].ID, "the current baseline stays")
	_, err = s.VisualPicture(owner, last.Picture.ID)
	require.NoError(t, err)
}

// TestVisualChecks_ABaselineNamesItsTicket: every row with a baseline says which ticket it came from and whether that merged, also one
// this ticket has no picture for, and a ticket out of the project is not named.
func TestVisualChecks_ABaselineNamesItsTicket(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner, me := as(uOwner), identitytest.OwnDevice(signedIn(uOwner))
	_, err := s.SetVisualPages(owner, pGeneral, []string{"/"})
	require.NoError(t, err)
	from, err := s.Create(owner, pGeneral, "Widen the header", "", "", "")
	require.NoError(t, err)
	other, err := s.Create(owner, pGeneral, "Move the menu", "", "", "")
	require.NoError(t, err)
	shot, err := s.CaptureVisual(owner, from.ID, "/", 768, shotOf(t, 768, 0, png.DefaultCompression))
	require.NoError(t, err)
	approval := tickets.VisualApproval{Path: "/", Width: 768, PictureID: shot.Picture.ID}
	_, err = s.ApproveVisual(me, from.ID, approval)
	require.NoError(t, err)
	baseline := func() tickets.VisualBaseline {
		t.Helper()
		check, err := s.VisualCheck(owner, other.ID)
		require.NoError(t, err)
		require.Len(t, check.Baselines, 1)
		return check.Baselines[0]
	}
	_, err = f.svc.workspaceSvc.SetPrefix(owner, pGeneral, "WEB")
	require.NoError(t, err)
	named := baseline()
	assert.Equal(t, [2]string{from.ID, fmt.Sprintf("WEB-%d", from.Number)}, [2]string{named.TicketID, named.TicketKey})
	assert.False(t, named.TicketMerged)
	_, err = f.db.ExecContext(t.Context(), `UPDATE tickets SET finished_at = 1 WHERE id = ?`, from.ID)
	require.NoError(t, err)
	assert.True(t, baseline().TicketMerged)

	shop, err := f.svc.workspaceSvc.Create(owner, "workspace-default", "Shop", "SHOP", workspace.ProjectIcon(""))
	require.NoError(t, err)
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, from.ID, shop.ID))
	gone := baseline()
	assert.Equal(t, [2]string{}, [2]string{gone.TicketID, gone.TicketKey})

	dup, err := s.CaptureVisual(owner, other.ID, "/", 768, shotOf(t, 768, 4, png.DefaultCompression))
	require.NoError(t, err)
	into, err := s.Create(owner, pGeneral, "Move the menu left", "", "", "")
	require.NoError(t, err)
	_, err = s.Merge(signedIn(uOwner), other.ID, into.ID)
	require.NoError(t, err)
	_, err = s.ApproveVisual(me, other.ID, tickets.VisualApproval{Path: "/", Width: 768, PictureID: dup.Picture.ID, BaselineID: gone.ID})
	require.Error(t, err, "a ticket merged away decides nothing")
	assert.Equal(t, 1, countRows(t, f, "visual_baselines"))
}

func manyPages(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("/page-%d", i)
	}
	return out
}

// TestVisualChecks_ABaselineIsWhatAPersonLastApproved walks a page through new, approved, changed and undone: a decision made on a
// picture or baseline since replaced is refused, and an undo brings the one before back.
func TestVisualChecks_ABaselineIsWhatAPersonLastApproved(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner, me := as(uOwner), identitytest.OwnDevice(signedIn(uWriter))
	_, err := s.SetVisualPages(owner, pGeneral, []string{"/", "/settings"})
	require.NoError(t, err)
	tk, err := s.Create(owner, pGeneral, "Widen the header", "", "", "")
	require.NoError(t, err)
	other, err := s.Create(owner, pGeneral, "Move the menu", "", "", "")
	require.NoError(t, err)
	capture := func(ticket string, marked int, level png.CompressionLevel) *tickets.VisualShot {
		t.Helper()
		shot, err := s.CaptureVisual(as(uWriter), ticket, "/", 768, shotOf(t, 768, marked, level))
		require.NoError(t, err)
		return shot
	}
	approve := func(shot *tickets.VisualShot, ticket, over string) error {
		_, err := s.ApproveVisual(me, ticket, tickets.VisualApproval{Path: "/", Width: 768, PictureID: shot.Picture.ID, BaselineID: over})
		return err
	}

	first := capture(tk.ID, 0, png.DefaultCompression)
	assert.Equal(t, tickets.VisualNew, first.State)
	assert.True(t, first.ByAgent, "a call with no session is an agent's")
	require.NoError(t, approve(first, tk.ID, ""))
	same := capture(other.ID, 0, png.NoCompression)
	assert.Equal(t, tickets.VisualSame, same.State, "the same pixels compressed another way are the same picture")
	assert.Equal(t, first.Picture.ID, same.Picture.ID)

	changed := capture(other.ID, 5, png.DefaultCompression)
	assert.Equal(t, tickets.VisualChanged, changed.State)
	assert.Equal(t, 5, changed.ChangedPixels)
	require.NotNil(t, changed.Baseline)
	assert.Equal(t, [2]string{tk.ID, uWriter}, [2]string{changed.Baseline.TicketID, changed.Baseline.ApprovedBy})
	require.ErrorIs(t, approve(changed, other.ID, ""), tickets.ErrVisualMoved, "approved over no baseline while there is one")
	require.ErrorIs(t, approve(same, other.ID, changed.Baseline.ID), tickets.ErrVisualMoved, "the picture looked at was replaced")
	require.NoError(t, approve(changed, other.ID, changed.Baseline.ID))
	require.ErrorIs(t, s.UndoVisualBaseline(me, changed.Baseline.ID), tickets.ErrVisualMoved, "only the newest approval is undone")

	at := func(ticket string) tickets.VisualShot {
		t.Helper()
		check, err := s.VisualCheck(owner, ticket)
		require.NoError(t, err)
		require.Len(t, check.Shots, 1)
		return check.Shots[0]
	}
	assert.Equal(t, tickets.VisualSame, at(other.ID).State)
	assert.Equal(t, tickets.VisualChanged, at(tk.ID).State, "a new baseline is every ticket's")
	assert.Zero(t, at(tk.ID).ChangedPixels, "it was never compared with this one")
	require.NoError(t, s.UndoVisualBaseline(me, at(other.ID).Baseline.ID))
	assert.Equal(t, tickets.VisualSame, at(tk.ID).State)
	assert.Equal(t, 5, at(other.ID).ChangedPixels)

	for i := range tickets.KeptVisualBaselines + 2 {
		shot := capture(tk.ID, 10+i, png.DefaultCompression)
		require.NoError(t, approve(shot, tk.ID, shot.Baseline.ID))
	}
	assert.Equal(t, tickets.KeptVisualBaselines, countRows(t, f, "visual_baselines"))
	assert.Equal(t, tickets.KeptVisualBaselines+1, countRows(t, f, "visual_pictures"), "the kept baselines and the other ticket's picture")

	_, err = s.SetVisualPages(owner, pGeneral, []string{"/settings"})
	require.NoError(t, err)
	check, err := s.VisualCheck(owner, tk.ID)
	require.NoError(t, err)
	assert.Empty(t, check.Shots, "a page off the list is not checked")
	_, err = s.SetVisualPages(owner, pGeneral, []string{"/"})
	require.NoError(t, err)
	assert.Equal(t, tickets.VisualSame, at(tk.ID).State, "listing it again brings its baseline back")
}

// TestVisualChecks_OldPicturesGoAndNothingElse: the sweep drops a ticket's old pictures, a page long off the list and what only
// they used, and keeps the baselines and every attachment.
func TestVisualChecks_OldPicturesGoAndNothingElse(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner := as(uOwner)
	_, err := s.SetVisualPages(owner, pGeneral, []string{"/", "/old"})
	require.NoError(t, err)
	tk, err := s.Create(owner, pGeneral, "Widen the header", "", "", "")
	require.NoError(t, err)
	file, err := f.svc.attachmentsSvc.Upload(owner, attachments.Owner{TicketID: tk.ID}, "shot.png", shotOf(t, 768, 0, png.DefaultCompression))
	require.NoError(t, err)
	for i, path := range []string{"/", "/old"} {
		shot, err := s.CaptureVisual(owner, tk.ID, path, 768, shotOf(t, 768, i, png.DefaultCompression))
		require.NoError(t, err)
		_, err = s.ApproveVisual(identitytest.OwnDevice(signedIn(uOwner)), tk.ID, tickets.VisualApproval{Path: path, Width: 768, PictureID: shot.Picture.ID})
		require.NoError(t, err)
	}
	_, err = s.CaptureVisual(owner, tk.ID, "/", 768, shotOf(t, 768, 9, png.DefaultCompression))
	require.NoError(t, err)
	_, err = s.SetVisualPages(owner, pGeneral, []string{"/"})
	require.NoError(t, err)

	require.NoError(t, s.SweepVisuals(owner))
	assert.Equal(t, [2]int{3, 2}, [2]int{countRows(t, f, "visual_pictures"), countRows(t, f, "visual_shots")}, "nothing is old yet")
	old := time.Now().Add(-31 * 24 * time.Hour).Unix()
	for _, q := range []string{`UPDATE visual_shots SET created_at = ?`, `UPDATE visual_baselines SET created_at = ?`, `UPDATE visual_pictures SET created_at = ?`, `UPDATE visual_pages SET removed_at = ? WHERE removed_at > 0`} {
		_, err := f.db.ExecContext(t.Context(), q, old)
		require.NoError(t, err)
	}
	require.NoError(t, s.SweepVisuals(owner))
	assert.Equal(t, [4]int{1, 0, 1, 1}, [4]int{countRows(t, f, "visual_pages"), countRows(t, f, "visual_shots"), countRows(t, f, "visual_baselines"), countRows(t, f, "visual_pictures")})
	_, err = f.svc.attachmentsSvc.Get(owner, file.ID)
	require.NoError(t, err, "an attachment is no picture of the check")
}

// TestVisualChecks_BothDoors: an agent hands a picture over and reads it back, and is refused the approval, which is a person's.
func TestVisualChecks_BothDoors(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, token := signedInOwner(t, store, svc)
	rec := callAPI(t, h, http.MethodPost, "/api/tickets", token, `{"project_id":"project-general","title":"Widen the header"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var tk tickets.Ticket
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tk))
	assert.NotContains(t, callTool(t, h, token, "ticket_get", `{"id":"`+tk.ID+`"}`), `visual_page`, "with no page listed an agent is asked for nothing")

	assert.Contains(t, callTool(t, h, token, "project_update", `{"id":"project-general","visual_pages":["/settings"]}`), `\"visual_pages\":[\"/settings\"]`)
	content := base64.StdEncoding.EncodeToString(shotOf(t, 768, 3, png.DefaultCompression))
	assert.Contains(t, callTool(t, h, token, "attachment_create", `{"ticket_id":"`+tk.ID+`","name":"s.png","content":"`+content+`","visual_page":"/settings","visual_width":768}`), `\"state\":\"new\"`)
	files, err := store.Attachments.ListByOwner(context.Background(), attachments.Owner{TicketID: tk.ID})
	require.NoError(t, err)
	assert.Empty(t, files, "the picture is the check's and leaves no attachment behind")

	rec = callAPI(t, h, http.MethodGet, "/api/tickets/"+tk.ID+"/visual", token, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var check tickets.VisualCheck
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &check))
	require.Len(t, check.Shots, 1)
	src := check.Shots[0].Picture.Src
	assert.Contains(t, callTool(t, h, token, "ticket_get", `{"id":"`+tk.ID+`"}`), src)
	assert.Contains(t, callTool(t, h, token, "ticket_get", `{"id":"`+tk.ID+`"}`), "When testing this ticket")
	readOnly, _, err := svc.authSvc.MintRunPAT(t.Context(), "u-alice", "run", "", time.Now().Add(time.Hour), mcptool.ToolsetReadOnly)
	require.NoError(t, err)
	held := callTool(t, h, readOnly, "ticket_get", `{"id":"`+tk.ID+`"}`)
	assert.Contains(t, held, src)
	assert.NotContains(t, held, "When testing this ticket", "a run served no attachment_create is not told to use it")
	assert.Contains(t, callTool(t, h, token, "attachment_get", `{"id":"`+src+`"}`), "image/png")
	rec = callAPI(t, h, http.MethodGet, src, token, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, [2]string{"image/png", "nosniff"}, [2]string{rec.Header().Get("Content-Type"), rec.Header().Get("X-Content-Type-Options")})

	rec = callAPI(t, h, http.MethodPost, "/api/tickets/"+tk.ID+"/visual/approve", token, `{"path":"/settings","width":768,"picture_id":"`+check.Shots[0].Picture.ID+`"}`)
	assert.Equal(t, http.StatusForbidden, rec.Code, "a token is no person's decision")
	rec = callAPI(t, h, http.MethodDelete, "/api/visual/baselines/any", token, "")
	assert.Equal(t, http.StatusForbidden, rec.Code)
}
