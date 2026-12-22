package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

// AskSignIn inserts only while the asker, the address and the board are under today's bounds, counted in the same statement.
func (r *FeedbackBoardsRepo) AskSignIn(ctx context.Context, a tickets.SignInAsk) error {
	since := a.At.Unix() - boardDay
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return capped(tx.ExecContext(ctx, `INSERT INTO feedback_sign_ins (id, project_id, asker, client, created_at)
SELECT ?, ?, ?, ?, ?
WHERE (SELECT COUNT(*) FROM feedback_sign_ins WHERE project_id = ? AND created_at > ? AND asker = ?) < ?
  AND (SELECT COUNT(*) FROM feedback_sign_ins WHERE project_id = ? AND created_at > ? AND client = ?) < ?
  AND (SELECT COUNT(*) FROM feedback_sign_ins WHERE project_id = ? AND created_at > ?) < ?`,
			a.ID, a.ProjectID, a.Asker, a.Client, a.At.Unix(),
			a.ProjectID, since, a.Asker, tickets.SignInsPerClientDay, a.ProjectID, since, a.Client, tickets.SignInsPerAddressDay,
			a.ProjectID, since, tickets.SignInsPerBoardDay))
	})
}

func (r *FeedbackBoardsRepo) SignIn(ctx context.Context, askID string, since time.Time, projectID, client, address string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE feedback_sign_ins SET used_at = ? WHERE id = ? AND project_id = ? AND client = ? AND used_at IS NULL AND created_at >= ?`,
			at.Unix(), askID, projectID, client, since.Unix())
		if err != nil {
			return fmt.Errorf("spend a sign-in link: %w", classifyWriteErr(err))
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, apperrs.ErrNotFound)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO feedback_visitors (project_id, client, address, seen_at) VALUES (?, ?, ?, ?)
ON CONFLICT (project_id, client) DO UPDATE SET address = excluded.address, seen_at = excluded.seen_at`, projectID, client, address, at.Unix())
		if err != nil {
			return fmt.Errorf("keep a feedback board visitor: %w", classifyWriteErr(err))
		}
		return nil
	})
}

func (r *FeedbackBoardsRepo) Visitor(ctx context.Context, projectID, client string) (address string, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT address FROM feedback_visitors WHERE project_id = ? AND client = ?`, projectID, client).Scan(&address)
	return address, notFoundIfNoRows(err)
}

func (r *FeedbackBoardsRepo) ForgetVisitor(ctx context.Context, projectID, client string) error {
	return r.exec(ctx, `DELETE FROM feedback_visitors WHERE project_id = ? AND client = ?`, projectID, client)
}

// QueueShipped marks each request the ticket ships, through any ticket merged into it, and queues its mails in the same
// transaction, so a ticket that leaves the done stage and comes back mails nobody again.
func (r *FeedbackBoardsRepo) QueueShipped(ctx context.Context, ticketID string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		requests, err := markShipped(ctx, tx, ticketID, at)
		if err != nil {
			return err
		}
		for _, id := range requests {
			_, err := tx.ExecContext(ctx, `INSERT INTO feedback_ship_mails (request_id, project_id, client, next_at)
SELECT fr.id, v.project_id, v.client, ? FROM feedback_requests fr JOIN feedback_visitors v ON v.project_id = fr.project_id
WHERE fr.id = ? AND (v.client = fr.client OR v.client IN (SELECT client FROM feedback_votes WHERE request_id = fr.id))
ON CONFLICT DO NOTHING`, at.Unix(), id)
			if err != nil {
				return fmt.Errorf("queue mail for feedback request %s: %w", id, classifyWriteErr(err))
			}
		}
		return nil
	})
}

func markShipped(ctx context.Context, tx *sql.Tx, ticketID string, at time.Time) (out []string, err error) {
	rows, err := tx.QueryContext(ctx, `UPDATE feedback_requests SET shipped_mail_at = ?
WHERE shipped_mail_at IS NULL AND archived_at IS NULL
  AND ticket_id IN (WITH RECURSIVE held(id) AS (
    SELECT ? UNION SELECT m.ticket_id FROM ticket_merges m JOIN held h ON m.into_id = h.id WHERE m.state = 'merged') SELECT id FROM held)
  AND (SELECT `+ticketStage+` FROM tickets t WHERE t.id = ?) = 'done'
  AND project_id IN (SELECT b.project_id FROM feedback_boards b JOIN projects p ON p.id = b.project_id JOIN workspaces w ON w.id = p.workspace_id
    WHERE b.ship_mail = 1 AND b.site <> '' AND w.archived_at IS NULL)
RETURNING id`, at.Unix(), ticketID, ticketID)
	if err != nil {
		return nil, fmt.Errorf("mark the requests ticket %s ships: %w", ticketID, classifyWriteErr(err))
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (r *FeedbackBoardsRepo) DueShipMails(ctx context.Context, now time.Time, limit int) (out []tickets.ShipMail, err error) {
	rows, err := r.db.QueryContext(ctx, `SELECT m.request_id, m.project_id, m.client, m.tries, fr.title, b.title, b.site, v.address
FROM feedback_ship_mails m JOIN feedback_requests fr ON fr.id = m.request_id JOIN feedback_boards b ON b.project_id = m.project_id
JOIN feedback_visitors v ON v.project_id = m.project_id AND v.client = m.client
WHERE m.next_at <= ? ORDER BY m.next_at, m.request_id, m.client LIMIT ?`, now.Unix(), limit)
	if err != nil {
		return nil, fmt.Errorf("list feedback board mail: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m tickets.ShipMail
		if err := rows.Scan(&m.RequestID, &m.ProjectID, &m.Client, &m.Tries, &m.Title, &m.BoardTitle, &m.Site, &m.Address); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *FeedbackBoardsRepo) DropShipMail(ctx context.Context, requestID, client string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return sqlcgen.New(tx).DeleteFeedbackShipMail(ctx, sqlcgen.DeleteFeedbackShipMailParams{RequestID: requestID, Client: client})
	})
}

func (r *FeedbackBoardsRepo) DelayShipMail(ctx context.Context, requestID, client string, next time.Time) error {
	return r.exec(ctx, `UPDATE feedback_ship_mails SET tries = tries + 1, next_at = ? WHERE request_id = ? AND client = ?`, next.Unix(), requestID, client)
}

func (r *FeedbackBoardsRepo) DropShipMails(ctx context.Context) error {
	return r.exec(ctx, `DELETE FROM feedback_ship_mails`)
}

func (r *FeedbackBoardsRepo) NextShipMail(ctx context.Context) (time.Time, error) {
	var at sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `SELECT MIN(next_at) FROM feedback_ship_mails`).Scan(&at); err != nil || !at.Valid {
		return time.Time{}, err
	}
	return time.Unix(at.Int64, 0).UTC(), nil
}

// PruneVisitors reads first, so a pass with nothing past its time takes no write.
func (r *FeedbackBoardsRepo) PruneVisitors(ctx context.Context, seen, asked time.Time) error {
	var stale bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM feedback_visitors WHERE seen_at < ?) OR EXISTS (SELECT 1 FROM feedback_sign_ins WHERE created_at < ?)`,
		seen.Unix(), asked.Unix()).Scan(&stale)
	if err != nil || !stale {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := sqlcgen.New(tx)
		return errors.Join(q.PruneFeedbackVisitors(ctx, seen.Unix()), q.PruneFeedbackSignIns(ctx, asked.Unix()))
	})
}

func (r *FeedbackBoardsRepo) exec(ctx context.Context, stmt string, args ...any) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, stmt, args...); err != nil {
			return fmt.Errorf("write feedback board visitors: %w", classifyWriteErr(err))
		}
		return nil
	})
}
