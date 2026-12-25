package storage

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newTestNotification(id, userID string, read bool) *workspace.Notification {
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	return &workspace.Notification{
		ID: id, UserID: userID, Kind: workspace.KindDocCreated,
		SubjectType: workspace.SubjectDoc, SubjectID: "d-1", SubjectTitle: "Spec",
		Read: read, CreatedAt: now,
	}
}

// telling sends evt whoever the news is for.
func telling(evt eventbus.OutboxEvent) workspace.Tell {
	return func([]*workspace.Notification) []eventbus.OutboxEvent { return []eventbus.OutboxEvent{evt} }
}

// inbox is the first limit of userID's notifications in workspaceID, with nothing left out for access.
func inbox(ctx context.Context, s *Store, userID, workspaceID string, limit int) ([]*workspace.Notification, error) {
	ns, _, err := s.Notifications.Page(ctx, userID, workspace.InboxFilter{WorkspaceID: workspaceID}, nil, paging.Window{Limit: limit})
	return ns, err
}

func mustCreateUser(t *testing.T, s *Store, id, login string) {
	t.Helper()
	_, _, err := s.Users.UpsertUser(context.Background(), &auth.Identity{
		UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: "p-" + id, Login: login,
	})
	require.NoError(t, err)
}

func TestNotificationsRepo_CreateMany_DuplicateID_IsNoOp(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n1", "u1", false)}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n1", "u1", false)}))

	ns, err := inbox(context.Background(), s, "u1", "", 50)
	require.NoError(t, err)
	require.Len(t, ns, 1)
}

func TestNotificationsRepo_CreateMany_WritesRowsAndOutboxInSameTx(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	ns := []*workspace.Notification{newTestNotification("n1", "u1", false), newTestNotification("n2", "u2", false)}
	evt := eventbus.OutboxEvent{ID: "evt-1", Topic: workspace.TopicNotificationCreated, Payload: workspace.NotificationCreatedEvent{}}
	require.NoError(t, s.Notifications.CreateMany(context.Background(), ns, telling(evt)))

	got, err := inbox(context.Background(), s, "u1", "", 50)
	require.NoError(t, err)
	require.Len(t, got, 1)

	var count int
	require.NoError(t, s.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM outbox WHERE id = 'evt-1'`).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestNotificationsRepo_CreateMany_AllRowsConflict_SkipsOutbox(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	n := newTestNotification("n1", "u1", false)
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{n}))

	// Retried delivery of the same source event must not re-enqueue the outbox event.
	evt := eventbus.OutboxEvent{ID: "evt-2", Topic: workspace.TopicNotificationCreated, Payload: workspace.NotificationCreatedEvent{}}
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{n}, telling(evt)))

	var count int
	require.NoError(t, s.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM outbox WHERE id = 'evt-2'`).Scan(&count))
	assert.Equal(t, 0, count)
}

func TestNotificationsRepo_CreateMany_RepeatWhileUnread_LiftsTheRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	outboxRows := func(id string) int {
		var n int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE id = ?`, id).Scan(&n))
		return n
	}

	first := newTestNotification("c1", "u1", false)
	first.Kind = workspace.KindDocQuestionsAsked
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{first}))

	repeat := newTestNotification("c2", "u1", false)
	repeat.Kind, repeat.SubjectTitle, repeat.CreatedAt = workspace.KindDocQuestionsAsked, "New questions on Spec v2", first.CreatedAt.Add(time.Hour)
	evt := eventbus.OutboxEvent{ID: "evt-repeat", Topic: workspace.TopicNotificationCreated, Payload: workspace.NotificationCreatedEvent{}}
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{repeat}, telling(evt)))
	ns, err := inbox(ctx, s, "u1", "", 50)
	require.NoError(t, err)
	require.Len(t, ns, 1, "still one unread row for the subject")
	assert.Equal(t, "c2", ns[0].ID, "the row carries the newest event's id, the one its push names")
	assert.Equal(t, "New questions on Spec v2", ns[0].SubjectTitle)
	assert.True(t, ns[0].CreatedAt.Equal(repeat.CreatedAt), "it rises to the top of the inbox")
	assert.Equal(t, 1, outboxRows("evt-repeat"), "and its push fires")

	again := eventbus.OutboxEvent{ID: "evt-redelivered", Topic: workspace.TopicNotificationCreated, Payload: workspace.NotificationCreatedEvent{}}
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{repeat}, telling(again)))
	assert.Equal(t, 0, outboxRows("evt-redelivered"), "a redelivery of the same event changes nothing")

	require.NoError(t, s.Notifications.MarkRead(ctx, "u1", "c2", time.Now()))
	after := newTestNotification("c3", "u1", false)
	after.Kind = workspace.KindDocQuestionsAsked
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{after}))
	ns, err = inbox(ctx, s, "u1", "", 50)
	require.NoError(t, err)
	require.Len(t, ns, 2, "a read row stays as it was and the next one is new")
}

func TestNotificationsRepo_Reword_RetitlesOnlyTheNewestWhileItStillReadsFrom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	run := func(id, title string, at time.Duration) *workspace.Notification {
		n := newTestNotification(id, "u1", true)
		n.Kind, n.SubjectType, n.SubjectID, n.SubjectTitle = workspace.KindPlayRunFinished, workspace.SubjectTicket, "t-1", title
		n.CreatedAt = n.CreatedAt.Add(at)
		return n
	}
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{run("old", "Fix failed on NEX-1", 0), run("new", "Fix failed on NEX-1", time.Minute)}))
	title := func(id string) string {
		var got string
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT subject_title FROM notifications WHERE id = ?`, id).Scan(&got))
		return got
	}
	outboxRows := func(id string) int {
		var n int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE id = ?`, id).Scan(&n))
		return n
	}
	evt := func(id string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: workspace.TopicNotificationCreated, Payload: workspace.NotificationCreatedEvent{}}
	}

	require.NoError(t, s.Notifications.Reword(ctx, "u1", workspace.KindPlayRunFinished, workspace.SubjectTicket, "t-1", "Fix failed on NEX-1", "Fix resumed on NEX-1", evt("evt-1")))
	assert.Equal(t, "Fix resumed on NEX-1", title("new"))
	assert.Equal(t, "Fix failed on NEX-1", title("old"), "an older run's notice keeps its words")
	assert.Equal(t, 1, outboxRows("evt-1"))

	require.NoError(t, s.Notifications.Reword(ctx, "u1", workspace.KindPlayRunFinished, workspace.SubjectTicket, "t-1", "Fix failed on NEX-1", "Fix resumed on NEX-1", evt("evt-2")))
	assert.Equal(t, "Fix failed on NEX-1", title("old"), "a redelivery never reaches past the newest notice")
	assert.Equal(t, 0, outboxRows("evt-2"), "and writes no event")
}

// TestNotificationsRepo_ARedeliveryBesideANewerUnreadNotice_ChangesNothing: an event told and read comes again while a later one
// is unread. The later notice stays as it is, a page included, and the person in the same event who wasn't told yet is.
func TestNotificationsRepo_ARedeliveryBesideANewerUnreadNotice_ChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	note := func(event, userID string, kind workspace.Kind, after time.Duration) *workspace.Notification {
		n := newTestNotification(event+":"+userID, userID, false)
		n.Kind, n.CreatedAt = kind, n.CreatedAt.Add(after)
		return n
	}
	ids := func(userID string) (out []string) {
		ns, err := inbox(ctx, s, userID, "", 50)
		require.NoError(t, err)
		for _, n := range ns {
			out = append(out, n.ID+" "+string(n.Kind)+map[bool]string{true: " read"}[n.Read])
		}
		return out
	}

	first := note("e1", "u1", workspace.KindTicketMentioned, 0)
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{first}))
	require.NoError(t, s.Notifications.MarkRead(ctx, "u1", first.ID, time.Now()))
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{note("e2", "u1", workspace.KindTicketMentioned, time.Minute)}))
	var told []string
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{note("e1", "u1", workspace.KindTicketMentioned, time.Hour), note("e1", "u2", workspace.KindTicketMentioned, time.Hour)},
		func(news []*workspace.Notification) []eventbus.OutboxEvent {
			for _, n := range news {
				told = append(told, n.UserID)
			}
			return nil
		}))
	assert.Equal(t, []string{"e2:u1 ticket.mentioned", "e1:u1 ticket.mentioned read"}, ids("u1"))
	assert.Equal(t, []string{"e1:u2 ticket.mentioned"}, ids("u2"))
	assert.Equal(t, []string{"u2"}, told, "only she is news")

	over := note("o1", "u2", workspace.KindOnCallOver, time.Minute)
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{note("p1", "u2", workspace.KindOnCallPaged, 0)}))
	require.NoError(t, s.Notifications.CloseNotice(ctx, over, workspace.KindOnCallPaged))
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{note("p2", "u2", workspace.KindOnCallPaged, 2*time.Hour)}))
	require.NoError(t, s.Notifications.CloseNotice(ctx, over, workspace.KindOnCallPaged))
	assert.Equal(t, []string{"p2:u2 stack.on_call_paged", "e1:u2 ticket.mentioned", "o1:u2 stack.on_call_over"}, ids("u2"), "the stack that is down again still pages")
}

func TestNotificationsRepo_CreateMany_EditRepeatWhileUnread_StaysCollapsed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")

	first := newTestNotification("e1", "u1", false)
	first.Kind = workspace.KindDocUpdated
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{first}))

	// Collab commits fire doc.updated every few seconds mid-edit; each must not push again.
	repeat := newTestNotification("e2", "u1", false)
	repeat.Kind, repeat.CreatedAt = workspace.KindDocUpdated, first.CreatedAt.Add(time.Minute)
	evt := eventbus.OutboxEvent{ID: "evt-edit", Topic: workspace.TopicNotificationCreated, Payload: workspace.NotificationCreatedEvent{}}
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{repeat}, telling(evt)))
	ns, err := inbox(ctx, s, "u1", "", 50)
	require.NoError(t, err)
	require.Len(t, ns, 1)
	assert.Equal(t, "e1", ns[0].ID)
	var n int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE id = 'evt-edit'`).Scan(&n))
	assert.Equal(t, 0, n)
}

func TestNotificationsRepo_CreateMany_UnreadInAnotherWorkspace_DoesNotCollapse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{newTestNotification("old", "u1", false)}))

	scoped := newTestNotification("new", "u1", false)
	scoped.WorkspaceID = "ws-1"
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{scoped}))

	ns, err := inbox(ctx, s, "u1", "ws-1", 50)
	require.NoError(t, err)
	assert.Len(t, ns, 1, "an unread row the ws-1 inbox never shows must not silence ws-1")
}

func TestNotificationsRepo_List_ScopesByUserAndOrdersNewestFirst(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	n1 := newTestNotification("n1", "u1", false)
	n1.CreatedAt = time.Date(2026, 8, 2, 10, 0, 0, 0, time.UTC)
	n3 := newTestNotification("n3", "u1", true)
	// A different subject: n1 is still unread for d-1, and the unread-collapse
	// guard would (correctly) suppress a second d-1 row.
	n3.SubjectID = "d-2"
	n3.CreatedAt = time.Date(2026, 8, 2, 11, 0, 0, 0, time.UTC)
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{n1}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n2", "u2", false)}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{n3}))

	ns, err := inbox(context.Background(), s, "u1", "", 50)
	require.NoError(t, err)
	require.Len(t, ns, 2)
	assert.Equal(t, "n3", ns[0].ID) // newest first
	assert.Equal(t, "n1", ns[1].ID)
	assert.True(t, ns[0].Read)
	assert.False(t, ns[1].Read)
}

func TestNotificationsRepo_List_RespectsLimit(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n1", "u1", false)}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n2", "u1", false)}))

	ns, err := inbox(context.Background(), s, "u1", "", 1)
	require.NoError(t, err)
	require.Len(t, ns, 1)
}

func TestNotificationsRepo_UnreadCount(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n1", "u1", false)}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n2", "u1", true)}))

	n, err := s.Notifications.UnreadByWorkspace(context.Background(), "u1", "", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"": 1}, n)
}

func TestNotificationsRepo_MarkRead_NotFoundForOtherUser(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n1", "u1", false)}))

	readAt := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)
	err := s.Notifications.MarkRead(context.Background(), "u2", "n1", readAt)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	require.NoError(t, s.Notifications.MarkRead(context.Background(), "u1", "n1", readAt))
	require.NoError(t, s.Notifications.MarkRead(context.Background(), "u1", "n1", readAt.Add(48*time.Hour)))
	ns, err := inbox(context.Background(), s, "u1", "", 50)
	require.NoError(t, err)
	assert.True(t, ns[0].Read)
	require.NotNil(t, ns[0].ReadAt, "reading records when, which retention counts from")
	assert.Equal(t, readAt, *ns[0].ReadAt, "reading it again keeps the first read time, so retention is never extended")
}

func TestNotificationsRepo_MarkUnread_ClearsTheReadTimeSoRetentionSparesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{newTestNotification("n1", "u1", false)}))
	readAt := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	require.NoError(t, s.Notifications.MarkRead(ctx, "u1", "n1", readAt))

	require.ErrorIs(t, s.Notifications.MarkUnread(ctx, "u2", "n1"), apperrs.ErrNotFound)
	require.NoError(t, s.Notifications.MarkUnread(ctx, "u1", "n1"))

	ns, err := inbox(ctx, s, "u1", "", 50)
	require.NoError(t, err)
	assert.False(t, ns[0].Read)
	assert.Nil(t, ns[0].ReadAt)
	count, err := s.Notifications.UnreadByWorkspace(ctx, "u1", "", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"": 1}, count)
	read, _, err := s.Notifications.DeleteExpired(ctx, readAt.Add(time.Hour), time.Time{})
	require.NoError(t, err)
	assert.Zero(t, read, "the read-retention sweep must not delete a notification that is unread again")
}

func TestNotificationsRepo_MarkAllRead_ScopedToUser(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n1", "u1", false)}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n2", "u1", false)}))
	require.NoError(t, s.Notifications.CreateMany(context.Background(), []*workspace.Notification{newTestNotification("n3", "u2", false)}))

	readAt := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)
	require.NoError(t, s.Notifications.MarkAllRead(context.Background(), "u1", "", nil, readAt))

	u1, err := inbox(context.Background(), s, "u1", "", 50)
	require.NoError(t, err)
	for _, n := range u1 {
		assert.True(t, n.Read)
		require.NotNil(t, n.ReadAt)
		assert.Equal(t, readAt, *n.ReadAt)
	}
	u2, err := inbox(context.Background(), s, "u2", "", 50)
	require.NoError(t, err)
	for _, n := range u2 {
		assert.False(t, n.Read)
		assert.Nil(t, n.ReadAt)
	}
}

func TestNotificationsRepo_WorkspaceFilter_ScopesListCountAndReadAll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	for _, n := range []struct{ id, ws, subject string }{{"n1", "ws-1", "d-1"}, {"n2", "ws-2", "d-2"}, {"n3", "ws-2", "d-3"}} {
		row := newTestNotification(n.id, "u1", false)
		row.WorkspaceID, row.SubjectID = n.ws, n.subject
		require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{row}))
	}

	ws1, err := inbox(ctx, s, "u1", "ws-1", 50)
	require.NoError(t, err)
	require.Len(t, ws1, 1)
	assert.Equal(t, "ws-1", ws1[0].WorkspaceID, "the stored workspace round-trips")
	all, err := inbox(ctx, s, "u1", "", 50)
	require.NoError(t, err)
	assert.Len(t, all, 3, "no workspace lists every workspace")

	count, err := s.Notifications.UnreadByWorkspace(ctx, "u1", "ws-2", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"ws-2": 2}, count)

	require.NoError(t, s.Notifications.MarkAllRead(ctx, "u1", "ws-2", nil, time.Now()))
	count, err = s.Notifications.UnreadByWorkspace(ctx, "u1", "", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"ws-1": 1}, count, "read-all in ws-2 leaves ws-1 unread")
}

func TestNotificationsRepo_List_CarriesTheDocsCurrentFolder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	mustCreateUser(t, s, "u1", "oscar97")
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-gs", ProjectID: "project-general", Name: "GetSource"}))
	ep := newTestDoc("d-ep07")
	ep.FolderID = "f-gs"
	require.NoError(t, s.Docs.Create(ctx, ep))
	inMain := newTestDoc("d-main")
	inMain.FolderID = "folder-general-main"
	require.NoError(t, s.Docs.Create(ctx, inMain))

	docNote := newTestNotification("n-ep", "u1", false)
	docNote.SubjectID = "d-ep07"
	mainNote := newTestNotification("n-main", "u1", false)
	mainNote.SubjectID = "d-main"
	ticketNote := newTestNotification("n-ticket", "u1", false)
	ticketNote.Kind, ticketNote.SubjectType, ticketNote.SubjectID = workspace.KindTicketAssigned, workspace.SubjectTicket, "d-ep07"
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{docNote, mainNote, ticketNote}))

	byID := func() map[string]*workspace.Notification {
		ns, err := inbox(ctx, s, "u1", "", 50)
		require.NoError(t, err)
		out := map[string]*workspace.Notification{}
		for _, n := range ns {
			out[n.ID] = n
		}
		return out
	}
	got := byID()
	assert.Equal(t, "f-gs", got["n-ep"].FolderID)
	assert.Equal(t, "GetSource", got["n-ep"].FolderName)
	assert.False(t, got["n-ep"].FolderIsDefault)
	assert.Equal(t, "folder-general-main", got["n-main"].FolderID)
	assert.True(t, got["n-main"].FolderIsDefault)
	assert.Empty(t, got["n-ticket"].FolderID, "a ticket sharing the doc's id is not a doc")

	require.NoError(t, s.Docs.SetDocFolder(ctx, "d-ep07", "folder-general-main"))
	got = byID()
	assert.Equal(t, "folder-general-main", got["n-ep"].FolderID, "the folder is read at list time, so a move shows")
	assert.True(t, got["n-ep"].FolderIsDefault)
}

func TestNotificationsRepo_DeleteExpired_DeletesExactlyPastEachCutoff(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	readBefore := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	createdBefore := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	at := func(t time.Time, seconds int) *time.Time {
		v := t.Add(time.Duration(seconds) * time.Second)
		return &v
	}
	rows := []struct {
		id        string
		createdAt time.Time
		readAt    *time.Time
	}{
		{"read-past", *at(createdBefore, 10), at(readBefore, -1)},
		{"read-at-cutoff", *at(createdBefore, 10), at(readBefore, 0)},
		{"unread-recent", *at(createdBefore, 10), nil},
		{"unread-past", *at(createdBefore, -1), nil},
		{"unread-at-cutoff", *at(createdBefore, 0), nil},
		{"read-recently-sent-long-ago", *at(createdBefore, -1), at(readBefore, 60)},
	}
	for i, r := range rows {
		n := newTestNotification(r.id, "u1", r.readAt != nil)
		n.SubjectID, n.CreatedAt, n.ReadAt = "d-"+strconv.Itoa(i), r.createdAt, r.readAt
		require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{n}))
	}

	read, old, err := s.Notifications.DeleteExpired(ctx, readBefore, createdBefore)
	require.NoError(t, err)
	assert.Equal(t, int64(1), read)
	assert.Equal(t, int64(2), old, "an old notification goes whether or not it was read")

	ns, err := inbox(ctx, s, "u1", "", 50)
	require.NoError(t, err)
	var kept []string
	for _, n := range ns {
		kept = append(kept, n.ID)
	}
	assert.ElementsMatch(t, []string{"read-at-cutoff", "unread-recent", "unread-at-cutoff"}, kept)
}

func TestNotificationsRepo_UnreadCount_ReadsOnlyUnreadRows(t *testing.T) {
	s, st := newCountedStore(t)
	ctx := t.Context()
	mustCreateUser(t, s, "u1", "oscar97")
	require.NoError(t, s.Notifications.CreateMany(ctx, []*workspace.Notification{newTestNotification("n1", "u1", false), newTestNotification("n2", "u1", true)}))

	_, err := s.Notifications.UnreadByWorkspace(ctx, "u1", "workspace-default", nil)
	require.NoError(t, err)

	query, args := st.Last()
	assert.Contains(t, queryPlan(t, s.db, query, args...), "USING INDEX idx_notifications_user_unread", "read rows outnumber unread ones by far")
}

// TestNotificationsRepo_Page_FiltersInSQLAndCoversTheInboxOnce: past a thousand notices, with ties on the second, a
// workspace the reader left, a project they cannot open and a doc that is gone, the pages hold exactly what the per-row
// rules keep.
func TestNotificationsRepo_Page_FiltersInSQLAndCoversTheInboxOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "oscar97")
	mustCreateUser(t, s, "u2", "alice")
	seedProject(t, s, "p-hidden", "workspace-default", "HID")
	open, hidden := newTestDoc("d-open"), newTestDoc("d-hidden")
	hidden.ProjectID = "p-hidden"
	require.NoError(t, s.Docs.Create(ctx, open))
	require.NoError(t, s.Docs.Create(ctx, hidden))
	base := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	subjects := []string{"d-open", "d-hidden", "gone"}
	workspaces := []string{"ws-1", "ws-2", "ws-left", ""}
	var rows []*workspace.Notification
	for i := range 1300 {
		n := newTestNotification(fmt.Sprintf("n-%04d", i), "u1", i%3 == 0)
		n.SubjectID, n.WorkspaceID = subjects[i%3], workspaces[i%4]
		// The collapse of a repeated unread notice keys on the subject; a distinct kind per row keeps every row.
		n.Kind = workspace.Kind(fmt.Sprintf("kind-%d", i))
		n.CreatedAt = base.Add(time.Duration(i/7) * time.Second)
		rows = append(rows, n)
	}
	rows = append(rows, newTestNotification("someone-else", "u2", false))
	require.NoError(t, s.Notifications.CreateMany(ctx, rows))
	scope := &permissions.InboxReach{WorkspaceIDs: []string{"ws-1", "ws-2"}, ProjectIDs: []string{"project-general"}, Docs: permissions.DocReach{ProjectIDs: []string{"project-general"}}}

	for _, f := range []workspace.InboxFilter{{}, {UnreadOnly: true}, {WorkspaceID: "ws-2"}} {
		var want []string
		for i := len(rows) - 2; i >= 0; i-- {
			n := rows[i]
			shown := (f.WorkspaceID == "" || n.WorkspaceID == f.WorkspaceID) && (!f.UnreadOnly || !n.Read) &&
				n.WorkspaceID != "ws-left" && n.SubjectID == "d-open"
			if shown {
				want = append(want, n.ID)
			}
		}

		got := pageAll(t, 100, func(offset, limit int) ([]string, int) {
			ns, total, err := s.Notifications.Page(ctx, "u1", f, scope, paging.Window{Offset: offset, Limit: limit})
			require.NoError(t, err)
			ids := make([]string, len(ns))
			for i, n := range ns {
				ids[i] = n.ID
			}
			return ids, total
		})

		assert.Equal(t, want, got, "%+v", f)
	}
}

func TestNotificationsRepo_AnInterviewNoticeFollowsItsProjectsAccess(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	mustCreateUser(t, s, "u1", "alice")
	seedProject(t, s, "p-hidden", "workspace-default", "HID")
	var rows []*workspace.Notification
	for _, id := range []string{"project-general", "p-hidden"} {
		n := newTestNotification("n-"+id, "u1", false)
		n.WorkspaceID, n.Kind, n.SubjectType, n.SubjectID = "workspace-default", workspace.KindPlayRunWaiting, workspace.SubjectInterview, id
		rows = append(rows, n)
	}
	require.NoError(t, s.Notifications.CreateMany(ctx, rows))
	scope := &permissions.InboxReach{WorkspaceIDs: []string{"workspace-default"}, ProjectIDs: []string{"project-general"}}

	ns, total, err := s.Notifications.Page(ctx, "u1", workspace.InboxFilter{}, scope, paging.Window{Limit: 10})

	require.NoError(t, err)
	require.Len(t, ns, 1)
	assert.Equal(t, "project-general", ns[0].SubjectID, "an interview of a project the reader cannot open is left out")
	assert.Equal(t, 1, total)
	assert.Equal(t, "project-general", ns[0].ProjectID)

	unread, err := s.Notifications.UnreadByWorkspace(ctx, "u1", "", scope)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"workspace-default": 1}, unread, "the badge counts what the inbox shows")
}

// TestNotificationsRepo_PeopleNotifiedSince_ReadsOnlyRecentNotices: it runs as an outage ends, over everyone's inboxes.
func TestNotificationsRepo_PeopleNotifiedSince_ReadsOnlyRecentNotices(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 49)
		INSERT INTO users (id, login, created_at, updated_at) SELECT 'u-' || i, 'u-' || i, 1, 1 FROM n;
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000)
		INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
		SELECT 'n-' || i, 'u-' || (i % 50), 'ws', 'stack.on_call_paged', 'stack', 'st-1', '', 0, i FROM n; ANALYZE`)
	require.NoError(t, err)
	people, err := s.Notifications.PeopleNotifiedSince(t.Context(), workspace.KindOnCallPaged, workspace.SubjectStack, "st-1", time.Unix(4999, 0))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"u-49", "u-0"}, people)
	assert.Contains(t, queryPlan(t, s.db, `SELECT user_id FROM notifications WHERE created_at >= ? AND kind = ? AND subject_type = ? AND subject_id = ?`, 4999, "stack.on_call_paged", "stack", "st-1"),
		"SEARCH notifications USING INDEX idx_notifications_created (created_at>?)")
}
