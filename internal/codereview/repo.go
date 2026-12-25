package codereview

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Repo's review records, each with its CheckRuns filled, are mirrored state fed by git provider webhook events (ADR 0034).
type Repo interface {
	Create(ctx context.Context, r *CodeReview) error
	Get(ctx context.Context, id string) (*CodeReview, error)
	// UpdateStatus moves a review and writes evts in one transaction; moved is false, and nothing is written, once it is merged.
	UpdateStatus(ctx context.Context, id string, status Status, reviewer string, evts ...eventbus.OutboxEvent) (moved bool, err error)
	ListByTicket(ctx context.Context, ticketID string) ([]*CodeReview, error)
	// ListByTickets is ListByTicket for many tickets at once, keyed by ticket id.
	ListByTickets(ctx context.Context, ticketIDs []string) (map[string][]*CodeReview, error)
	ListByPR(ctx context.Context, repo string, number int) ([]*CodeReview, error)
	// Head is the commit a review's pull request is at as far as is known: its check runs', else the one its ticket links
	// hold, "" when neither says.
	Head(ctx context.Context, id string) (string, error)
	// SetChecks replaces a review's check runs with runs on sha, writing evts in the same transaction, and moves its head
	// there; ErrConflict, and nothing written, when the head is no longer was.
	SetChecks(ctx context.Context, id, was, sha string, runs []CheckRun, evts ...eventbus.OutboxEvent) error
	// SetHeadChecks replaces them with what a host answered at asked, false, and nothing written, when a newer answer is kept.
	SetHeadChecks(ctx context.Context, id, sha string, asked time.Time, runs []CheckRun, evts ...eventbus.OutboxEvent) (bool, error)
	// MoveHead moves a review's head as m says, dropping the runs of any other commit, and writes evts when it did move; a
	// move that does not come after what is kept changes nothing.
	MoveHead(ctx context.Context, id string, m HeadMove, evts ...eventbus.OutboxEvent) error
}
