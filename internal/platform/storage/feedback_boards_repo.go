package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.BoardRepo = (*FeedbackBoardsRepo)(nil)

// FeedbackBoardsRepo backs tickets.BoardRepo: a project's public board, its requests, votes and comments (ADR 0287).
type FeedbackBoardsRepo struct {
	db *sql.DB
	w  *Serializer
}

const boardDay = int64(24 * time.Hour / time.Second)

func (r *FeedbackBoardsRepo) Board(ctx context.Context, projectID string) (*tickets.Board, error) {
	return r.board(ctx, `SELECT project_id, site, title, sign_in, ship_mail, keep_days, updated_by, updated_at FROM feedback_boards WHERE project_id = ?`, projectID)
}

func (r *FeedbackBoardsRepo) BoardBySite(ctx context.Context, site string) (*tickets.Board, error) {
	return r.board(ctx, `SELECT b.project_id, b.site, b.title, b.sign_in, b.ship_mail, b.keep_days, b.updated_by, b.updated_at FROM feedback_boards b
JOIN projects p ON p.id = b.project_id JOIN workspaces w ON w.id = p.workspace_id
WHERE b.site = ? AND b.site <> '' AND w.archived_at IS NULL`, site)
}

func (r *FeedbackBoardsRepo) board(ctx context.Context, query, arg string) (*tickets.Board, error) {
	var b tickets.Board
	var at int64
	if err := r.db.QueryRowContext(ctx, query, arg).Scan(&b.ProjectID, &b.Site, &b.Title, &b.SignIn, &b.ShipMail, &b.KeepDays, &b.UpdatedBy, &at); err != nil {
		return nil, notFoundIfNoRows(err)
	}
	b.UpdatedAt = time.Unix(at, 0).UTC()
	return &b, nil
}

func (r *FeedbackBoardsRepo) SaveBoard(ctx context.Context, b *tickets.Board, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO feedback_boards (project_id, site, title, sign_in, ship_mail, keep_days, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET site = excluded.site, title = excluded.title, sign_in = excluded.sign_in, ship_mail = excluded.ship_mail, keep_days = excluded.keep_days, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
			b.ProjectID, b.Site, b.Title, b.SignIn, b.ShipMail, b.KeepDays, b.UpdatedBy, b.UpdatedAt.Unix())
		if err != nil {
			return fmt.Errorf("save feedback board of project %s: %w", b.ProjectID, classifyWriteErr(err))
		}
		if !b.SignIn {
			for _, stmt := range []string{`DELETE FROM feedback_visitors WHERE project_id = ?`, `DELETE FROM feedback_sign_ins WHERE project_id = ?`} {
				if _, err := tx.ExecContext(ctx, stmt, b.ProjectID); err != nil {
					return fmt.Errorf("forget the visitors of project %s: %w", b.ProjectID, classifyWriteErr(err))
				}
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// requestStage is the stage of the ticket that holds request fr's work now, ” with none. A merge closes the ticket with
// nothing built, so a merged one reads the stage of the ticket it went into (ADR 0265).
var requestStage = `COALESCE((WITH RECURSIVE held(id) AS (
    SELECT fr.ticket_id UNION SELECT m.into_id FROM ticket_merges m JOIN held h ON m.ticket_id = h.id WHERE m.state = 'merged')
  SELECT ` + ticketStage + ` FROM tickets t JOIN held h ON h.id = t.id WHERE ` + notMergedAway("t") + `), '')`

// requestColumns reads a request with its comment count and its requestStage.
var requestColumns = `fr.id, fr.title, fr.body, fr.votes, fr.ticket_id, fr.archived_at, fr.created_at,
(SELECT COUNT(*) FROM feedback_comments c WHERE c.request_id = fr.id),
` + requestStage

func (r *FeedbackBoardsRepo) BoardRequests(ctx context.Context, projectID string, withArchived bool, limit int) (out []tickets.BoardRequest, err error) {
	query := `SELECT ` + requestColumns + ` FROM feedback_requests fr WHERE fr.project_id = ? AND fr.archived_at IS NULL
ORDER BY fr.votes DESC, fr.created_at DESC LIMIT ?`
	if withArchived {
		query = `SELECT ` + requestColumns + ` FROM feedback_requests fr WHERE fr.project_id = ?
ORDER BY fr.archived_at IS NOT NULL, fr.votes DESC, fr.created_at DESC LIMIT ?`
	}
	rows, err := r.db.QueryContext(ctx, query, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list feedback requests of project %s: %w", projectID, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []tickets.BoardRequest{}
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *req)
	}
	return out, rows.Err()
}

func (r *FeedbackBoardsRepo) BoardRequest(ctx context.Context, projectID, id string) (*tickets.BoardRequest, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+requestColumns+` FROM feedback_requests fr WHERE fr.id = ? AND fr.project_id = ?`, id, projectID)
	req, err := scanRequest(row)
	if err != nil {
		return nil, fmt.Errorf("feedback request %s: %w", id, notFoundIfNoRows(err))
	}
	return req, nil
}

func scanRequest(s interface{ Scan(...any) error }) (*tickets.BoardRequest, error) {
	var req tickets.BoardRequest
	var ticketID sql.NullString
	var archived sql.NullInt64
	var at int64
	if err := s.Scan(&req.ID, &req.Title, &req.Body, &req.Votes, &ticketID, &archived, &at, &req.Comments, &req.Stage); err != nil {
		return nil, err
	}
	req.TicketID, req.Archived, req.CreatedAt = ticketID.String, archived.Valid, time.Unix(at, 0).UTC()
	req.State = tickets.RequestStateOf(req.Stage)
	return &req, nil
}

func (r *FeedbackBoardsRepo) RequestComments(ctx context.Context, requestID string, limit int) (out []tickets.BoardComment, err error) {
	rows, err := r.db.QueryContext(ctx, `SELECT body, created_at FROM feedback_comments WHERE request_id = ? ORDER BY created_at, id LIMIT ?`, requestID, limit)
	if err != nil {
		return nil, fmt.Errorf("list comments of feedback request %s: %w", requestID, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []tickets.BoardComment{}
	for rows.Next() {
		var c tickets.BoardComment
		var at int64
		if err := rows.Scan(&c.Body, &at); err != nil {
			return nil, err
		}
		c.CreatedAt = time.Unix(at, 0).UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// errDailyCap is what a stranger past a daily bound is told; the write it refused left nothing behind.
var errDailyCap = fmt.Errorf("%w: that is today's limit for this board; try again tomorrow", apperrs.ErrConflict)

// PostRequest inserts only while this client and the board are under today's bounds, counted in the same statement.
func (r *FeedbackBoardsRepo) PostRequest(ctx context.Context, p tickets.NewBoardPost, evts ...eventbus.OutboxEvent) error {
	since := p.At.Unix() - boardDay
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO feedback_requests (id, project_id, title, body, client, created_at)
SELECT ?, ?, ?, ?, ?, ?
WHERE (SELECT COUNT(*) FROM feedback_requests WHERE project_id = ? AND client = ? AND created_at > ?) < ?
  AND (SELECT COUNT(*) FROM feedback_requests WHERE project_id = ? AND created_at > ?) < ?`,
			p.ID, p.ProjectID, p.Title, p.Body, p.Client, p.At.Unix(),
			p.ProjectID, p.Client, since, tickets.PostsPerClientDay, p.ProjectID, since, tickets.PostsPerBoardDay)
		if err := capped(res, err); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *FeedbackBoardsRepo) VoteRequest(ctx context.Context, p tickets.NewBoardPost, evts ...eventbus.OutboxEvent) (bool, error) {
	added := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var seen int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM feedback_votes WHERE request_id = ? AND client = ?`, p.RequestID, p.Client).Scan(&seen)
		if err != nil || seen > 0 {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO feedback_votes (request_id, project_id, client, created_at)
SELECT ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM feedback_votes WHERE project_id = ? AND client = ? AND created_at > ?) < ?
  AND (SELECT COUNT(*) FROM feedback_votes WHERE project_id = ? AND created_at > ?) < ?`,
			p.RequestID, p.ProjectID, p.Client, p.At.Unix(), p.ProjectID, p.Client, p.At.Unix()-boardDay, tickets.VotesPerClientDay,
			p.ProjectID, p.At.Unix()-boardDay, tickets.VotesPerBoardDay)
		if err := capped(res, err); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE feedback_requests SET votes = votes + 1 WHERE id = ?`, p.RequestID); err != nil {
			return fmt.Errorf("count vote on feedback request %s: %w", p.RequestID, err)
		}
		added = true
		return insertOutboxRows(ctx, tx, evts)
	})
	return added, err
}

func (r *FeedbackBoardsRepo) CommentRequest(ctx context.Context, p tickets.NewBoardPost, evts ...eventbus.OutboxEvent) error {
	since := p.At.Unix() - boardDay
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO feedback_comments (id, request_id, project_id, body, client, created_at)
SELECT ?, ?, ?, ?, ?, ?
WHERE (SELECT COUNT(*) FROM feedback_comments WHERE project_id = ? AND client = ? AND created_at > ?) < ?
  AND (SELECT COUNT(*) FROM feedback_comments WHERE project_id = ? AND created_at > ?) < ?`,
			p.ID, p.RequestID, p.ProjectID, p.Body, p.Client, p.At.Unix(),
			p.ProjectID, p.Client, since, tickets.CommentsPerClientDay, p.ProjectID, since, tickets.CommentsPerBoardDay)
		if err := capped(res, err); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func capped(res sql.Result, err error) error {
	if err != nil {
		return classifyWriteErr(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errDailyCap
	}
	return nil
}

func (r *FeedbackBoardsRepo) ArchiveRequest(ctx context.Context, projectID, id string, at *time.Time, evts ...eventbus.OutboxEvent) error {
	var v any
	if at != nil {
		v = at.Unix()
	}
	return r.updateRequest(ctx, `UPDATE feedback_requests SET archived_at = ? WHERE id = ? AND project_id = ?`, []any{v, id, projectID}, evts)
}

func (r *FeedbackBoardsRepo) LinkRequest(ctx context.Context, projectID, id, ticketID string, evts ...eventbus.OutboxEvent) error {
	return r.updateRequest(ctx, `UPDATE feedback_requests SET ticket_id = ? WHERE id = ? AND project_id = ?`, []any{ticketID, id, projectID}, evts)
}

func (r *FeedbackBoardsRepo) updateRequest(ctx context.Context, stmt string, args []any, evts []eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, stmt, args...)
		if err != nil {
			return classifyWriteErr(err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return fmt.Errorf("feedback request %v: %w", args[1], apperrs.ErrNotFound)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// boardPrunes are what a board's keep_days lets go of, oldest first; ?1 is the board's project and ?2 the time before which. A
// visitor signed in keeps their votes' id until their address goes, since the mail on ship is sent by it.
var boardPrunes = []string{
	`DELETE FROM feedback_requests WHERE project_id = ?1 AND archived_at < ?2`,
	`DELETE FROM feedback_votes WHERE project_id = ?1 AND created_at < ?2 AND ` + noVisitor("feedback_votes"),
	`UPDATE feedback_comments SET client = '' WHERE project_id = ?1 AND created_at < ?2 AND client <> '' AND ` + noVisitor("feedback_comments"),
	`UPDATE feedback_requests SET client = '' WHERE project_id = ?1 AND created_at < ?2 AND client <> '' AND ` + noVisitor("feedback_requests"),
}

func noVisitor(table string) string {
	return `NOT EXISTS (SELECT 1 FROM feedback_visitors v WHERE v.project_id = ` + table + `.project_id AND v.client = ` + table + `.client)`
}

// PruneRequests writes only for a board with something past its time, so a pass over quiet boards takes no write.
func (r *FeedbackBoardsRepo) PruneRequests(ctx context.Context, now time.Time, evt func(projectID string) eventbus.OutboxEvent) error {
	rows, err := r.db.QueryContext(ctx, `SELECT project_id FROM feedback_boards b WHERE keep_days > 0 AND (
  EXISTS (SELECT 1 FROM feedback_requests x WHERE x.project_id = b.project_id AND (x.archived_at < ?1 - b.keep_days * ?2 OR x.client <> '' AND x.created_at < ?1 - b.keep_days * ?2 AND `+noVisitor("x")+`))
  OR EXISTS (SELECT 1 FROM feedback_votes x WHERE x.project_id = b.project_id AND x.created_at < ?1 - b.keep_days * ?2 AND `+noVisitor("x")+`)
  OR EXISTS (SELECT 1 FROM feedback_comments x WHERE x.project_id = b.project_id AND x.client <> '' AND x.created_at < ?1 - b.keep_days * ?2 AND `+noVisitor("x")+`))`, now.Unix(), boardDay)
	if err != nil {
		return fmt.Errorf("list feedback boards to prune: %w", err)
	}
	var projects []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return errors.Join(err, rows.Close())
		}
		projects = append(projects, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("list feedback boards to prune: %w", err)
	}
	for _, id := range projects {
		if err := r.pruneBoard(ctx, id, now, evt(id)); err != nil {
			return fmt.Errorf("prune the feedback board of project %s: %w", id, err)
		}
	}
	return nil
}

func (r *FeedbackBoardsRepo) pruneBoard(ctx context.Context, projectID string, now time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		// Read where it is written: an Owner may have just chosen to keep everything.
		var days int64
		if err := tx.QueryRowContext(ctx, `SELECT keep_days FROM feedback_boards WHERE project_id = ?`, projectID).Scan(&days); err != nil || days == 0 {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		for _, stmt := range boardPrunes {
			if _, err := tx.ExecContext(ctx, stmt, projectID, now.Unix()-days*boardDay); err != nil {
				return classifyWriteErr(err)
			}
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}
