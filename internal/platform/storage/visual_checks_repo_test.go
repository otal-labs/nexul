package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

// newVisualStore is newBoardStore with p-1 checking its home and pricing pages, and p-2 its home.
func newVisualStore(t *testing.T) *Store {
	t.Helper()
	s := newBoardStore(t)
	require.NoError(t, s.Tickets.SaveVisualPages(t.Context(), "p-1", []string{"/", "/pricing"}, boardAt))
	require.NoError(t, s.Tickets.SaveVisualPages(t.Context(), "p-2", []string{"/"}, boardAt))
	return s
}

func shotOf(ticketID, path string, at time.Time) tickets.VisualShot {
	return tickets.VisualShot{TicketID: ticketID, ProjectID: "p-1", Path: path, Width: 1024, Author: "alice", CreatedAt: at}
}

// shoot hands over a picture with these pixels as pictureID.
func shoot(t *testing.T, s *Store, shot tickets.VisualShot, pictureID, pixels string) {
	t.Helper()
	require.NoError(t, s.Tickets.SaveVisualShot(t.Context(), shot, visualFile(shot.ProjectID, pictureID, pixels)))
}

func visualFile(projectID, id, pixels string) tickets.VisualFile {
	return tickets.VisualFile{ID: id, ProjectID: projectID, Pixels: pixels, Width: 1024, Height: 640, Data: []byte(pixels)}
}

func baselineOf(id, ticketID, pictureID string) tickets.VisualBaseline {
	return tickets.VisualBaseline{ID: id, ProjectID: "p-1", Path: "/", Width: 1024, Picture: tickets.VisualImage{ID: pictureID}, TicketID: ticketID, ApprovedBy: "alice", ApprovedAt: boardAt}
}

func pictureKept(t *testing.T, s *Store, id string) bool {
	t.Helper()
	_, err := s.Tickets.GetVisualPicture(t.Context(), id)
	if err != nil {
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	}
	return err == nil
}

func TestTicketsRepo_SaveVisualPages_ReplacesTheListAndKeepsWhatAPageShowed(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	ctx := t.Context()
	shoot(t, s, shotOf("a", "/pricing", boardAt), "pic-1", "blue")
	pages := func(project string) []string {
		got, err := s.Tickets.ListVisualPages(ctx, project)
		require.NoError(t, err)
		return got
	}
	require.NoError(t, s.Tickets.SaveVisualPages(ctx, "p-1", []string{"/docs", "/"}, boardAt, noticeOf("e-1", tickets.TopicVisualChanged)))
	assert.Equal(t, []string{"/docs", "/"}, pages("p-1"))
	assert.Equal(t, []string{"/"}, pages("p-2"))
	shots, err := s.Tickets.ListVisualShots(ctx, "a")
	require.NoError(t, err)
	assert.Empty(t, shots, "its page is off the list")
	require.ErrorIs(t, s.Tickets.SaveVisualShot(ctx, shotOf("a", "/pricing", boardAt), visualFile("p-1", "pic-2", "red")), tickets.ErrVisualPage)
	assert.False(t, pictureKept(t, s, "pic-2"))

	require.NoError(t, s.Tickets.SaveVisualPages(ctx, "p-1", []string{"/pricing"}, boardAt))
	shots, err = s.Tickets.ListVisualShots(ctx, "a")
	require.NoError(t, err)
	assert.Len(t, shots, 1, "back on the list, it shows what it did")
	assert.Len(t, outboxTopicsOf(t, s), 1)
}

func TestTicketsRepo_SaveVisualShot_ReplacesTheTicketsPictureOfThePage(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	ctx := t.Context()
	shoot(t, s, shotOf("a", "/", boardAt), "pic-1", "blue")
	want := shotOf("a", "/", boardAt.Add(time.Hour))
	want.ComparedTo, want.ChangedPixels, want.DeployID, want.Commit, want.ByAgent = "base-1", 40, "dep-1", "abc123", true
	require.NoError(t, s.Tickets.SaveVisualShot(ctx, want, visualFile("p-1", "pic-2", "red"), noticeOf("e-1", tickets.TopicVisualChanged)))
	shoot(t, s, shotOf("a", "/pricing", boardAt), "pic-3", "green")
	shoot(t, s, shotOf("b", "/", boardAt), "pic-4", "red")

	shots, err := s.Tickets.ListVisualShots(ctx, "a")
	require.NoError(t, err)
	require.Len(t, shots, 2)
	want.Picture = tickets.NewVisualImage("pic-2", 1024, 640)
	assert.Equal(t, want, shots[0])
	assert.Equal(t, "/pricing", shots[1].Path)
	shots, err = s.Tickets.ListVisualShots(ctx, "b")
	require.NoError(t, err)
	assert.Equal(t, "pic-2", shots[0].Picture.ID, "the same pixels are stored once")

	file, err := s.Tickets.GetVisualPicture(ctx, "pic-2")
	require.NoError(t, err)
	assert.Equal(t, visualFile("p-1", "pic-2", "red"), *file)
	assert.False(t, pictureKept(t, s, "pic-1"), "nothing shows it any more")
	assert.Equal(t, []string{tickets.TopicVisualChanged}, outboxTopicsOf(t, s))
}

func TestTicketsRepo_SaveVisualShot_MakesRoomFromTheOldest(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	ctx := t.Context()
	for i, ticket := range []string{"a", "b"} {
		shoot(t, s, shotOf(ticket, "/", boardAt.Add(time.Duration(i)*time.Hour)), "pic-base-"+ticket, "base "+ticket)
	}
	require.NoError(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-1", "a", "pic-base-a"), ""))
	require.NoError(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-2", "b", "pic-base-b"), "base-1"))
	shoot(t, s, shotOf("a", "/", boardAt.Add(2*time.Hour)), "pic-a", "newer a")
	shoot(t, s, shotOf("b", "/", boardAt.Add(3*time.Hour)), "pic-b", "newer b")
	weigh := func(id string, bytes int) {
		execSQL(t, s, `UPDATE visual_pictures SET size = ? WHERE id = ?`, bytes, id)
	}
	kept := func() []bool {
		return []bool{pictureKept(t, s, "pic-a"), pictureKept(t, s, "pic-b"), pictureKept(t, s, "pic-base-a"), pictureKept(t, s, "pic-base-b")}
	}

	weigh("pic-a", tickets.MaxVisualBytes)
	shoot(t, s, shotOf("c", "/", boardAt.Add(4*time.Hour)), "pic-c", "of c")
	assert.Equal(t, []bool{false, true, true, true}, kept(), "the oldest on a ticket goes first")
	weigh("pic-base-b", tickets.MaxVisualBytes)
	shoot(t, s, shotOf("c", "/pricing", boardAt.Add(5*time.Hour)), "pic-d", "prices of c")
	assert.Equal(t, []bool{false, false, false, true}, kept(), "then the baseline a newer one replaced, never the current one")
	assert.True(t, pictureKept(t, s, "pic-d"), "nor the one just handed over")
}

func TestTicketsRepo_ApproveVisual_OnlyWhatWasLookedAt(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	ctx := t.Context()
	note := noticeOf("e-1", tickets.TopicVisualChanged)
	require.ErrorIs(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-1", "a", "pic-1"), "", note), apperrs.ErrNotFound, "the ticket has no picture")
	shoot(t, s, shotOf("a", "/", boardAt), "pic-1", "blue")
	require.ErrorIs(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-1", "a", "pic-0"), "", note), tickets.ErrVisualMoved, "another picture was looked at")
	require.ErrorIs(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-1", "a", "pic-1"), "base-0", note), tickets.ErrVisualMoved, "another baseline was compared to")
	assert.Empty(t, outboxTopicsOf(t, s))

	require.NoError(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-1", "a", "pic-1"), "", note))
	require.NoError(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-2", "a", "pic-1"), "base-1", noticeOf("e-2", tickets.TopicVisualChanged)))
	assert.Len(t, outboxTopicsOf(t, s), 1, "the same picture again changes nothing")
	got, err := s.Tickets.GetVisualBaseline(ctx, "base-1")
	require.NoError(t, err)
	assert.Equal(t, baselineOf("base-1", "a", "pic-1"), *got)
	_, err = s.Tickets.GetVisualBaseline(ctx, "base-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestTicketsRepo_ListVisualBaselines_TheCurrentOneOfEachPageWithItsTicket(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	ctx := t.Context()
	over := ""
	for i, id := range []string{"base-1", "base-2", "base-3", "base-4"} {
		shoot(t, s, shotOf("a", "/", boardAt.Add(time.Duration(i)*time.Hour)), "pic-"+id, "pixels of "+id)
		require.NoError(t, s.Tickets.ApproveVisual(ctx, baselineOf(id, "a", "pic-"+id), over))
		over = id
	}
	assert.Equal(t, 3, count(t, s.db, `SELECT COUNT(*) FROM visual_baselines`))
	assert.False(t, pictureKept(t, s, "pic-base-1"), "only so many are kept to undo to")

	current := func() tickets.VisualBaseline {
		got, err := s.Tickets.ListVisualBaselines(ctx, "p-1")
		require.NoError(t, err)
		require.Len(t, got, 1)
		return got[0]
	}
	want := baselineOf("base-4", "a", "")
	want.Picture, want.TicketKey = tickets.NewVisualImage("pic-base-4", 1024, 640), "WEB-2"
	assert.Equal(t, want, current())
	execSQL(t, s, `UPDATE tickets SET finished_at = 5 WHERE id = 'a'`)
	assert.True(t, current().TicketMerged)
	execSQL(t, s, `UPDATE tickets SET finished_at = NULL, project_id = 'p-2', status = 'p2-todo', number = 9 WHERE id = 'a'`)
	assert.Empty(t, current().TicketID+current().TicketKey, "a ticket that left the project is not named")
	none, err := s.Tickets.ListVisualBaselines(ctx, "p-2")
	require.NoError(t, err)
	assert.Empty(t, none)

	older, err := s.Tickets.GetVisualBaseline(ctx, "base-3")
	require.NoError(t, err)
	require.ErrorIs(t, s.Tickets.DropVisualBaseline(ctx, *older), tickets.ErrVisualMoved, "a newer one replaced it")
	require.NoError(t, s.Tickets.DropVisualBaseline(ctx, current(), noticeOf("e-1", tickets.TopicVisualChanged)))
	assert.Equal(t, "base-3", current().ID, "undone, the one before counts again")
	assert.Equal(t, []string{tickets.TopicVisualChanged}, outboxTopicsOf(t, s))
}

func TestTicketsRepo_SweepVisuals_DropsOldShotsAndPagesLongOffTheList(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	ctx := t.Context()
	shoot(t, s, shotOf("a", "/", boardAt), "pic-old", "blue")
	shoot(t, s, shotOf("b", "/", boardAt), "pic-base", "red")
	require.NoError(t, s.Tickets.ApproveVisual(ctx, baselineOf("base-1", "b", "pic-base"), ""))
	later := boardAt.Add(48 * time.Hour)
	shoot(t, s, shotOf("c", "/", later), "pic-new", "green")
	shoot(t, s, shotOf("c", "/pricing", later), "pic-off", "grey")
	require.NoError(t, s.Tickets.SaveVisualPages(ctx, "p-1", []string{"/"}, boardAt.Add(time.Hour)))

	require.NoError(t, s.Tickets.SweepVisuals(ctx, boardAt.Add(24*time.Hour)))
	for id, want := range map[string]bool{"pic-old": false, "pic-base": true, "pic-new": true, "pic-off": false} {
		assert.Equal(t, want, pictureKept(t, s, id), id)
	}
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM visual_pages WHERE project_id = 'p-1'`))
}

func TestTicketsRepo_AVisualStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newVisualStore(t)
	over := ""
	for _, id := range []string{"base-1", "base-2", "base-3"} {
		shoot(t, s, shotOf("a", "/", boardAt), "pic-"+id, "pixels of "+id)
		require.NoError(t, s.Tickets.ApproveVisual(t.Context(), baselineOf(id, "a", "pic-"+id), over))
		over = id
	}
	shoot(t, s, shotOf("b", "/", boardAt), "pic-b", "of b")
	require.NoError(t, s.Tickets.SaveVisualPages(t.Context(), "p-1", []string{"/"}, boardAt))
	execSQL(t, s, `INSERT INTO visual_pictures (id, project_id, pixels, width, height, size, data, created_at) VALUES ('pic-spare', 'p-1', 'spare', 1, 1, 1, 'x', 1)`)
	note := noticeOf("e-1", tickets.TopicVisualChanged)
	pages := func(ctx context.Context) error {
		return s.Tickets.SaveVisualPages(ctx, "p-1", []string{"/new"}, boardAt, note)
	}
	shot := func(ctx context.Context) error {
		return s.Tickets.SaveVisualShot(ctx, shotOf("c", "/", boardAt), visualFile("p-1", "pic-c", "of c"), note)
	}
	approve := func(ctx context.Context) error {
		return s.Tickets.ApproveVisual(ctx, baselineOf("base-4", "b", "pic-b"), "base-3", note)
	}
	drop := func(ctx context.Context) error {
		return s.Tickets.DropVisualBaseline(ctx, baselineOf("base-3", "a", ""), note)
	}
	sweep := func(ctx context.Context) error { return s.Tickets.SweepVisuals(ctx, boardAt.Add(time.Hour)) }
	assertNothingLeft(t, s, []string{"visual_pages", "visual_pictures", "visual_shots", "visual_baselines"}, []brokenWrite{
		{"pages", "UPDATE ON visual_pages", pages},
		{"pages", "INSERT ON visual_pages", pages},
		{"pages", "INSERT ON outbox", pages},
		{"shot", "INSERT ON visual_pictures", shot},
		{"shot", "INSERT ON visual_shots", shot},
		{"shot", "DELETE ON visual_pictures", shot},
		{"shot", "INSERT ON outbox", shot},
		{"approve", "INSERT ON visual_baselines", approve},
		{"approve", "DELETE ON visual_baselines", approve},
		{"approve", "DELETE ON visual_pictures", approve},
		{"approve", "INSERT ON outbox", approve},
		{"drop", "DELETE ON visual_baselines", drop},
		{"drop", "DELETE ON visual_pictures", drop},
		{"sweep", "DELETE ON visual_shots", sweep},
		{"sweep", "DELETE ON visual_pages", sweep},
		{"sweep", "DELETE ON visual_pictures", sweep},
	})
}
