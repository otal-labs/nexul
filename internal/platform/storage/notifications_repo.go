package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ workspace.NotificationRepo = (*NotificationsRepo)(nil)

// NotificationsRepo persists notifications; inserts are idempotent since fan-out derives IDs from the source event.
type NotificationsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *NotificationsRepo) CloseNotice(ctx context.Context, n *workspace.Notification, from workspace.Kind, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		rows, err := r.q.WithTx(tx).CloseNewestNotification(ctx, sqlcgen.CloseNewestNotificationParams{
			ID: n.ID, Kind: string(n.Kind), SubjectTitle: n.SubjectTitle, CreatedAt: n.CreatedAt.Unix(), FromKind: string(from), UserID: n.UserID,
			SubjectType: string(n.SubjectType), SubjectID: n.SubjectID,
		})
		if err != nil {
			return fmt.Errorf("close notification %s: %w", n.ID, err)
		}
		if rows == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// CreateMany enqueues events only about the rows newly inserted or lifted by a repeat while unread, and none without any.
func (r *NotificationsRepo) CreateMany(ctx context.Context, ns []*workspace.Notification, tell ...workspace.Tell) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		var news []*workspace.Notification
		for _, n := range ns {
			rows, err := q.CreateNotificationIfAbsent(ctx, sqlcgen.CreateNotificationIfAbsentParams{
				ID: n.ID, UserID: n.UserID, WorkspaceID: n.WorkspaceID, Kind: string(n.Kind), SubjectType: string(n.SubjectType),
				SubjectID: n.SubjectID, SubjectTitle: n.SubjectTitle, Read: boolToInt(n.Read), ReadAt: nullUnixPtr(n.ReadAt), CreatedAt: n.CreatedAt.Unix(),
				CoversSince: nullUnixPtr(n.CoversSince),
			})
			if err != nil {
				if errors.Is(classifyWriteErr(err), apperrs.ErrConflict) {
					continue // idempotent fan-out: same source event already created it
				}
				return fmt.Errorf("insert notification %s: %w", n.ID, err)
			}
			if rows == 0 && n.Kind.LiftsOnRepeat() {
				rows, err = q.BumpUnreadNotification(ctx, sqlcgen.BumpUnreadNotificationParams{
					ID: n.ID, SubjectTitle: n.SubjectTitle, CreatedAt: n.CreatedAt.Unix(), UserID: n.UserID, WorkspaceID: n.WorkspaceID,
					Kind: string(n.Kind), SubjectType: string(n.SubjectType), SubjectID: n.SubjectID, CoversSince: nullUnixPtr(n.CoversSince),
				})
				if err != nil {
					return fmt.Errorf("lift notification %s: %w", n.ID, err)
				}
			}
			if rows > 0 {
				news = append(news, n)
			}
		}
		if len(news) == 0 {
			return nil
		}
		for _, events := range tell {
			if err := insertOutboxRows(ctx, tx, events(news)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Page reads one window of userID's inbox, newest first, and how many notifications it holds under the same filters.
func (r *NotificationsRepo) Page(ctx context.Context, userID string, f workspace.InboxFilter, reach *permissions.InboxReach, w paging.Window) ([]*workspace.Notification, int, error) {
	q := pageQuery{from: "notifications n", id: "n.id, " + noticeProject, order: "n.created_at DESC, n.id DESC"}
	q.where("n.user_id = ?", userID)
	if f.WorkspaceID != "" {
		q.where("n.workspace_id = ?", f.WorkspaceID)
	}
	if f.UnreadOnly {
		q.where("n.read = 0")
	}
	if reach != nil {
		q.aboutReadable(*reach)
	}
	total, err := q.count(ctx, r.db)
	if err != nil {
		return nil, 0, fmt.Errorf("count notifications for %s: %w", userID, err)
	}
	stmt, args := q.window(w)
	ids, projects, err := readPairs(ctx, r.db, stmt, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("page notifications for %s: %w", userID, err)
	}
	rows, err := r.q.ListNotificationsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, 0, fmt.Errorf("page notifications for %s: %w", userID, err)
	}
	return inOrder(ids, toNotifications(rows, projects), func(n *workspace.Notification) string { return n.ID }), total, nil
}

// readPairs reads a statement of two text columns: the first in order, and the second by the first.
func readPairs(ctx context.Context, db *sql.DB, stmt string, args ...any) (keys []string, values map[string]string, err error) {
	rows, err := db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()
	values = map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, nil, err
		}
		keys = append(keys, key)
		values[key] = value
	}
	return keys, values, rows.Err()
}

// UnreadByWorkspace counts through the unread index: without table statistics SQLite reads every notification the user has.
func (r *NotificationsRepo) UnreadByWorkspace(ctx context.Context, userID, workspaceID string, reach *permissions.InboxReach) (out map[string]int, err error) {
	q := pageQuery{from: "notifications n INDEXED BY idx_notifications_user_unread"}
	q.where("n.user_id = ? AND n.read = 0 AND (? = '' OR n.workspace_id = ?)", userID, workspaceID, workspaceID)
	q.where("NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = n.workspace_id AND w.archived_at IS NOT NULL)")
	if reach != nil {
		q.aboutReadable(*reach)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT n.workspace_id, COUNT(*) FROM "+q.from+q.clause()+" GROUP BY 1", q.args...)
	if err != nil {
		return nil, fmt.Errorf("unread count for %s: %w", userID, err)
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()
	out = map[string]int{}
	for rows.Next() {
		var id string
		var unread int
		if err := rows.Scan(&id, &unread); err != nil {
			return nil, fmt.Errorf("unread count for %s: %w", userID, err)
		}
		out[id] = unread
	}
	return out, rows.Err()
}

func (r *NotificationsRepo) MarkRead(ctx context.Context, userID, id string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkNotificationRead(ctx, sqlcgen.MarkNotificationReadParams{ID: id, UserID: userID, ReadAt: nullUnixPtr(&at)})
		return affectedOne(n, err, "mark notification %s read", id)
	})
}

func (r *NotificationsRepo) MarkUnread(ctx context.Context, userID, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkNotificationUnread(ctx, sqlcgen.MarkNotificationUnreadParams{ID: id, UserID: userID})
		return affectedOne(n, err, "mark notification %s unread", id)
	})
}

// MarkAllRead leaves what the inbox hides unread, so access given back shows it as news.
// hand-written: the reach's clause is shared with the inbox's own reads.
func (r *NotificationsRepo) MarkAllRead(ctx context.Context, userID, workspaceID string, reach *permissions.InboxReach, at time.Time) error {
	var q pageQuery
	q.where("n.user_id = ? AND n.read = 0 AND (? = '' OR n.workspace_id = ?)", userID, workspaceID, workspaceID)
	if reach != nil {
		q.aboutReadable(*reach)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE notifications AS n INDEXED BY idx_notifications_user_unread SET read = 1, read_at = ?"+q.clause(), append([]any{at.Unix()}, q.args...)...)
		if err != nil {
			return fmt.Errorf("mark all notifications read for %s: %w", userID, err)
		}
		return nil
	})
}

// Reword writes evts only when it retitled a row, so a redelivered event changes nothing and pushes nothing.
func (r *NotificationsRepo) Reword(ctx context.Context, userID string, kind workspace.Kind, subjectType workspace.SubjectType, subjectID, from, to string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RewordNewestNotification(ctx, sqlcgen.RewordNewestNotificationParams{
			ToTitle: to, UserID: userID, Kind: string(kind), SubjectType: string(subjectType), SubjectID: subjectID, FromTitle: from,
		})
		if err != nil {
			return fmt.Errorf("reword notification on %s: %w", subjectID, err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// Withdraw reads before it takes the write lock, since a stack's every save asks and nearly none has a notice to withdraw.
func (r *NotificationsRepo) Withdraw(ctx context.Context, prefix, keep string, tell workspace.Tell) error {
	find := sqlcgen.ListNoticesToWithdrawParams{Prefix: prefix, Until: prefix[:len(prefix)-1] + string(prefix[len(prefix)-1]+1), Keep: keep}
	found, err := r.q.ListNoticesToWithdraw(ctx, find)
	if err != nil {
		return fmt.Errorf("list notices to withdraw under %s: %w", prefix, err)
	}
	if len(found) == 0 {
		return nil
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListNoticesToWithdraw(ctx, find)
		if err != nil {
			return fmt.Errorf("list notices to withdraw under %s: %w", prefix, err)
		}
		if len(rows) == 0 {
			return nil
		}
		gone := make([]*workspace.Notification, len(rows))
		noticeIDs := make([]string, len(rows))
		for i, row := range rows {
			gone[i], noticeIDs[i] = &workspace.Notification{ID: row.ID, UserID: row.UserID, WorkspaceID: row.WorkspaceID}, row.ID
		}
		if err := q.DeleteNotices(ctx, idsJSON(noticeIDs)); err != nil {
			return fmt.Errorf("withdraw notices under %s: %w", prefix, err)
		}
		return insertOutboxRows(ctx, tx, tell(gone))
	})
}

func (r *NotificationsRepo) PeopleNotifiedSince(ctx context.Context, kind workspace.Kind, subjectType workspace.SubjectType, subjectID string, since time.Time) ([]string, error) {
	people, err := r.q.ListPeopleNotifiedSince(ctx, sqlcgen.ListPeopleNotifiedSinceParams{Since: since.Unix(), Kind: string(kind), SubjectType: string(subjectType), SubjectID: subjectID})
	if err != nil {
		return nil, fmt.Errorf("list who was told %s of %s %s: %w", kind, subjectType, subjectID, err)
	}
	return people, nil
}

// DeleteExpired deletes every notification created before createdBefore, then every one read before readBefore.
func (r *NotificationsRepo) DeleteExpired(ctx context.Context, readBefore, createdBefore time.Time) (read, old int64, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if old, err = q.DeleteNotificationsCreatedBefore(ctx, createdBefore.Unix()); err != nil {
			return fmt.Errorf("delete notifications created before %s: %w", createdBefore, err)
		}
		if read, err = q.DeleteNotificationsReadBefore(ctx, nullUnixPtr(&readBefore)); err != nil {
			return fmt.Errorf("delete notifications read before %s: %w", readBefore, err)
		}
		return nil
	})
	return read, old, err
}

func toNotification(row sqlcgen.Notification) *workspace.Notification {
	return &workspace.Notification{
		ID:           row.ID,
		UserID:       row.UserID,
		WorkspaceID:  row.WorkspaceID,
		Kind:         workspace.Kind(row.Kind),
		SubjectType:  workspace.SubjectType(row.SubjectType),
		SubjectID:    row.SubjectID,
		SubjectTitle: row.SubjectTitle,
		Read:         row.Read != 0,
		ReadAt:       unixPtrFromNull(row.ReadAt),
		CreatedAt:    time.Unix(row.CreatedAt, 0).UTC(),
		CoversSince:  unixPtrFromNull(row.CoversSince),
	}
}

func toNotifications(rows []sqlcgen.ListNotificationsByIDsRow, projects map[string]string) []*workspace.Notification {
	var out []*workspace.Notification
	for _, row := range rows {
		n := toNotification(row.Notification)
		n.FolderID, n.FolderName, n.FolderIsDefault = row.FolderID, row.FolderName, row.FolderIsDefault != 0
		n.ProjectID = projects[n.ID]
		n.TicketKey, n.TicketTitle = ticketKey(row.TicketPrefix, row.TicketNumber), row.TicketTitle
		out = append(out, n)
	}
	return out
}
