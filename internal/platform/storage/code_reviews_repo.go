package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/codereview"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ codereview.Repo = (*CodeReviewsRepo)(nil)

type CodeReviewsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

// Create inserts a review record. The unique (repo, pr_number) constraint
// makes redelivered git events idempotent: a duplicate PR is a no-op.
func (r *CodeReviewsRepo) Create(ctx context.Context, review *codereview.CodeReview) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateCodeReview(ctx, sqlcgen.CreateCodeReviewParams{
			ID: review.ID, PrNumber: int64(review.PRNumber), Repo: review.Repo,
			Status: string(review.Status), Reviewer: review.Reviewer, CreatedAt: review.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("insert review %s: %w", review.ID, classifyWriteErr(err))
		}
		return nil
	})
}

func (r *CodeReviewsRepo) Get(ctx context.Context, id string) (*codereview.CodeReview, error) {
	row, err := r.q.GetCodeReview(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get review %s: %w", id, notFoundIfNoRows(err))
	}
	reviews, err := r.withRuns(ctx, []*codereview.CodeReview{toCodeReview(row)})
	if err != nil {
		return nil, err
	}
	return reviews[0], nil
}

func (r *CodeReviewsRepo) UpdateStatus(ctx context.Context, id string, status codereview.Status, reviewer string, evts ...eventbus.OutboxEvent) (moved bool, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.UpdateCodeReviewStatus(ctx, sqlcgen.UpdateCodeReviewStatusParams{
			Status: string(status), Reviewer: reviewer, ID: id,
		})
		if err != nil {
			return fmt.Errorf("update review %s status: %w", id, err)
		}
		if n == 0 {
			_, err := q.GetCodeReview(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				err = apperrs.ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("update review %s status: %w", id, err)
			}
			return nil
		}
		moved = true
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
	return moved, err
}

// ListByTicket returns every PR's review linked to the ticket, joined since the association lives in tickets.
func (r *CodeReviewsRepo) ListByTicket(ctx context.Context, ticketID string) ([]*codereview.CodeReview, error) {
	rows, err := r.q.ListCodeReviewsByTicket(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list reviews for ticket %s: %w", ticketID, err)
	}
	return r.withRuns(ctx, toCodeReviews(rows))
}

// ListByTickets costs the same two statements as ListByTicket however many tickets it is given.
func (r *CodeReviewsRepo) ListByTickets(ctx context.Context, ticketIDs []string) (map[string][]*codereview.CodeReview, error) {
	out := map[string][]*codereview.CodeReview{}
	if len(ticketIDs) == 0 {
		return out, nil
	}
	rows, err := r.q.ListCodeReviewsByTickets(ctx, ticketIDs)
	if err != nil {
		return nil, fmt.Errorf("list reviews for %d tickets: %w", len(ticketIDs), err)
	}
	// A pull request linked to several tickets is one record, shared, so withRuns fills it once.
	byID := map[string]*codereview.CodeReview{}
	all := make([]*codereview.CodeReview, 0, len(rows))
	for _, row := range rows {
		rv, ok := byID[row.ID]
		if !ok {
			rv = toCodeReview(sqlcgen.CodeReview{ID: row.ID, PrNumber: row.PrNumber, Repo: row.Repo, Status: row.Status, Reviewer: row.Reviewer, CreatedAt: row.CreatedAt})
			byID[row.ID] = rv
			all = append(all, rv)
		}
		out[row.TicketID] = append(out[row.TicketID], rv)
	}
	if _, err := r.withRuns(ctx, all); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CodeReviewsRepo) ListByPR(ctx context.Context, repo string, number int) ([]*codereview.CodeReview, error) {
	rows, err := r.q.ListCodeReviewsByPR(ctx, sqlcgen.ListCodeReviewsByPRParams{Repo: repo, PrNumber: int64(number)})
	if err != nil {
		return nil, fmt.Errorf("list reviews for %s#%d: %w", repo, number, err)
	}
	return r.withRuns(ctx, toCodeReviews(rows))
}

// Head implements codereview.Repo.
func (r *CodeReviewsRepo) Head(ctx context.Context, id string) (string, error) {
	return reviewHead(ctx, r.q, id)
}

func reviewHead(ctx context.Context, q *sqlcgen.Queries, id string) (string, error) {
	head, err := q.CodeReviewHead(ctx, id)
	if err != nil {
		return "", fmt.Errorf("read the head of review %s: %w", id, notFoundIfNoRows(err))
	}
	return head, nil
}

// SetChecks implements codereview.Repo.
func (r *CodeReviewsRepo) SetChecks(ctx context.Context, id, was, sha string, runs []codereview.CheckRun, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		head, err := reviewHead(ctx, r.q.WithTx(tx), id)
		if err != nil {
			return err
		}
		if head != was {
			return fmt.Errorf("%w: the head of review %s moved meanwhile", apperrs.ErrConflict, id)
		}
		return r.replaceChecks(ctx, tx, id, sha, runs, evts)
	})
}

// MoveHead implements codereview.Repo.
func (r *CodeReviewsRepo) MoveHead(ctx context.Context, id string, m codereview.HeadMove, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetCodeReview(ctx, id)
		if err != nil {
			return fmt.Errorf("get review %s: %w", id, notFoundIfNoRows(err))
		}
		head, err := reviewHead(ctx, q, id)
		if err != nil {
			return err
		}
		if !m.After(time.UnixMilli(row.ChecksAskedAt), head) {
			return nil
		}
		if !m.At.IsZero() {
			if _, err := q.AskedCodeReviewChecks(ctx, sqlcgen.AskedCodeReviewChecksParams{AskedAt: m.At.UnixMilli(), ID: id}); err != nil {
				return fmt.Errorf("note when the head of review %s moved: %w", id, err)
			}
		}
		if head == m.SHA {
			return q.MoveLinkedPullRequestHead(ctx, sqlcgen.MoveLinkedPullRequestHeadParams{Sha: m.SHA, ReviewID: id})
		}
		return r.replaceChecks(ctx, tx, id, m.SHA, nil, evts)
	})
}

// SetHeadChecks is SetChecks for what a host answered at asked, false when a newer answer is kept already.
func (r *CodeReviewsRepo) SetHeadChecks(ctx context.Context, id, sha string, asked time.Time, runs []codereview.CheckRun, evts ...eventbus.OutboxEvent) (bool, error) {
	var kept bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).AskedCodeReviewChecks(ctx, sqlcgen.AskedCodeReviewChecksParams{AskedAt: asked.UnixMilli(), ID: id})
		if err != nil {
			return fmt.Errorf("note when the checks of review %s were asked for: %w", id, err)
		}
		if kept = n > 0; !kept {
			return nil
		}
		return r.replaceChecks(ctx, tx, id, sha, runs, evts)
	})
	return kept, err
}

// replaceChecks makes runs, all on sha, the review's, and moves the head every ticket link holds there with them, so what the
// ticket shows as the pull request's commit never falls back to an older one once a head has no checks (ADR 0225).
func (r *CodeReviewsRepo) replaceChecks(ctx context.Context, tx *sql.Tx, id, sha string, runs []codereview.CheckRun, evts []eventbus.OutboxEvent) error {
	q := r.q.WithTx(tx)
	if err := q.MoveLinkedPullRequestHead(ctx, sqlcgen.MoveLinkedPullRequestHeadParams{Sha: sha, ReviewID: id}); err != nil {
		return fmt.Errorf("move the linked head of review %s: %w", id, err)
	}
	if err := q.DeleteCodeReviewChecks(ctx, id); err != nil {
		return fmt.Errorf("clear checks of review %s: %w", id, err)
	}
	for _, run := range runs {
		err := q.InsertCodeReviewCheck(ctx, sqlcgen.InsertCodeReviewCheckParams{
			ReviewID: id, Name: run.Name, RunID: run.ID, HeadSha: run.HeadSHA,
			Status: run.Status, Conclusion: run.Conclusion, Url: run.URL,
		})
		if err != nil {
			return fmt.Errorf("insert check %q of review %s: %w", run.Name, id, classifyWriteErr(err))
		}
	}
	for _, evt := range evts {
		if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
			return err
		}
	}
	return nil
}

// withRuns fills each review's CheckRuns in one query, so a ticket's reviews cost two statements however many it has.
func (r *CodeReviewsRepo) withRuns(ctx context.Context, reviews []*codereview.CodeReview) ([]*codereview.CodeReview, error) {
	if len(reviews) == 0 {
		return reviews, nil
	}
	ids := make([]string, 0, len(reviews))
	byID := make(map[string]*codereview.CodeReview, len(reviews))
	for _, rv := range reviews {
		ids = append(ids, rv.ID)
		byID[rv.ID] = rv
		rv.CheckRuns = []codereview.CheckRun{}
	}
	rows, err := r.q.ListCodeReviewChecks(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list checks of %d reviews: %w", len(ids), err)
	}
	for _, row := range rows {
		rv := byID[row.ReviewID]
		rv.CheckRuns = append(rv.CheckRuns, codereview.CheckRun{
			ID: row.RunID, Name: row.Name, HeadSHA: row.HeadSha, Status: row.Status, Conclusion: row.Conclusion, URL: row.Url,
		})
	}
	return reviews, nil
}

func toCodeReview(row sqlcgen.CodeReview) *codereview.CodeReview {
	return &codereview.CodeReview{
		ID:        row.ID,
		PRNumber:  int(row.PrNumber),
		Repo:      row.Repo,
		Status:    codereview.Status(row.Status),
		Reviewer:  row.Reviewer,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}

func toCodeReviews(rows []sqlcgen.CodeReview) []*codereview.CodeReview {
	var out []*codereview.CodeReview
	for _, row := range rows {
		out = append(out, toCodeReview(row))
	}
	return out
}
