package codereview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Service records are created and mutated only by git provider events; HTTP/MCP adapters are read-only (ADR 0034).
type Service struct {
	repo Repo
	gate Gate
	now  func() time.Time
}

// Gate is the permission check a review record's reads pass: a record is read where its repository lives, its
// project's workspace, and a ticket's records only by someone who may read the ticket (ADR 0087).
type Gate interface {
	RequireRepo(ctx context.Context, owner, name string, action permissions.Action) error
	RequireTicket(ctx context.Context, ticketID string, action permissions.Action) error
}

// SetGate wires the permission check; unset, only the server's own calls pass.
func (s *Service) SetGate(g Gate) { s.gate = g }

// requireRepo checks action on repo, an owner/name full name; one Nexul never linked is not found.
func (s *Service) requireRepo(ctx context.Context, repo string, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return fmt.Errorf("%w: repository %s", apperrs.ErrNotFound, repo)
	}
	return s.gate.RequireRepo(ctx, owner, name, action)
}

// NewService wires the codereview use-cases over the given repo.
func NewService(repo Repo) *Service {
	return &Service{repo: repo, now: time.Now}
}

// Create's unique (repo, number) constraint makes redelivered git.pr_opened events idempotent.
func (s *Service) Create(ctx context.Context, repo string, number int) (*CodeReview, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return nil, fmt.Errorf("%w: repo is required", apperrs.ErrInvalid)
	}
	if number < 1 {
		return nil, fmt.Errorf("%w: pr number must be a positive integer", apperrs.ErrInvalid)
	}
	r := &CodeReview{
		ID:        ids.New(),
		PRNumber:  number,
		Repo:      repo,
		Status:    StatusPending,
		CreatedAt: s.now().UTC(),
	}
	if err := s.repo.Create(ctx, r); err != nil {
		return nil, fmt.Errorf("create review %s#%d: %w", repo, number, err)
	}
	return r, nil
}

// ApplyReviewSubmitted is the git.pr_review_submitted consumer; the latest review wins (ADR 0034).
func (s *Service) ApplyReviewSubmitted(ctx context.Context, repo string, number int, state, reviewer string) (*CodeReview, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return nil, fmt.Errorf("%w: repo is required", apperrs.ErrInvalid)
	}
	if number < 1 {
		return nil, fmt.Errorf("%w: pr number must be a positive integer", apperrs.ErrInvalid)
	}
	review, err := s.byPR(ctx, repo, number)
	if err != nil {
		if !isNotFound(err) {
			return nil, err
		}
		created, err := s.Create(ctx, repo, number)
		if err != nil {
			return nil, err
		}
		review = created
	}
	switch state {
	case "approved":
		return s.setStatus(ctx, review, StatusApproved, strings.TrimSpace(reviewer))
	case "changes_requested":
		return s.setStatus(ctx, review, StatusChangesRequested, strings.TrimSpace(reviewer))
	default:
		// A commented or dismissed review deliberately leaves the aggregate alone, mirroring GitHub: an
		// approval has to survive later non-blocking activity or a PR stops reading as ready to merge.
		return review, nil
	}
}

// ApplyCheckRun is the git.check_run consumer: it folds run into the pull request's checks, creating its record when
// the check landed before the pull request's own event, and publishes review.checks_changed when their state or head commit moves.
func (s *Service) ApplyCheckRun(ctx context.Context, repo string, number int, run CheckRun) (*CodeReview, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return nil, fmt.Errorf("%w: repo is required", apperrs.ErrInvalid)
	}
	if number < 1 {
		return nil, fmt.Errorf("%w: pr number must be a positive integer", apperrs.ErrInvalid)
	}
	if run.ID < 1 || strings.TrimSpace(run.Name) == "" || run.HeadSHA == "" {
		return nil, fmt.Errorf("%w: a check run needs an id, a name and a commit", apperrs.ErrInvalid)
	}
	review, err := s.recordOf(ctx, repo, number)
	if err != nil {
		return nil, err
	}
	runs := mergeRun(review.CheckRuns, run)
	if slices.Equal(runs, review.CheckRuns) {
		return withChecks(review), nil
	}
	if err := s.repo.SetChecks(ctx, review.ID, runs, checksChanged(review, run.HeadSHA, runs)...); err != nil {
		return nil, fmt.Errorf("set checks of review %s: %w", review.ID, err)
	}
	review.CheckRuns = runs
	return withChecks(review), nil
}

// SetHeadChecks replaces a pull request's checks with runs, all there are on its head sha as its host answered at asked: a
// connected git host is asked for them whole, where GitHub sends them one by one. An older answer changes nothing.
func (s *Service) SetHeadChecks(ctx context.Context, repo string, number int, sha string, asked time.Time, runs []CheckRun) error {
	if strings.TrimSpace(repo) == "" || number < 1 || sha == "" {
		return fmt.Errorf("%w: a head's checks need a repository, a pull request number and a commit", apperrs.ErrInvalid)
	}
	review, err := s.recordOf(ctx, repo, number)
	if err != nil {
		return err
	}
	if _, err := s.repo.SetHeadChecks(ctx, review.ID, asked, runs, checksChanged(review, sha, runs)...); err != nil {
		return fmt.Errorf("set head checks of review %s: %w", review.ID, err)
	}
	return nil
}

// recordOf is a pull request's record, made when its checks landed before its own event.
func (s *Service) recordOf(ctx context.Context, repo string, number int) (*CodeReview, error) {
	review, err := s.byPR(ctx, repo, number)
	if !isNotFound(err) {
		return review, err
	}
	if _, err := s.Create(ctx, repo, number); err != nil {
		return nil, err
	}
	return s.byPR(ctx, repo, number)
}

// checksChanged is review.checks_changed when runs on sha move the record's state or commit. A new head is announced even
// when the state holds, since it leaves the ticket's recorded evidence stale (ADR 0225).
func checksChanged(review *CodeReview, sha string, runs []CheckRun) []eventbus.OutboxEvent {
	before, after := checkState(review.CheckRuns), checkState(runs)
	headMoved := len(review.CheckRuns) > 0 && review.CheckRuns[0].HeadSHA != sha
	if before == after && !headMoved {
		return nil
	}
	ev := ChecksChangedEvent{ID: review.ID, Repo: review.Repo, PRNumber: review.PRNumber, Checks: string(after), HeadSHA: sha}
	return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicChecksChanged, Payload: ev}}
}

// withChecks reads the record's check state from its runs.
func withChecks(r *CodeReview) *CodeReview {
	if r.CheckRuns == nil {
		r.CheckRuns = []CheckRun{}
	}
	r.Checks = checkState(r.CheckRuns)
	return r
}

// ApplyPROpened mirrors a pull request that opened; one that was closed awaits review again.
func (s *Service) ApplyPROpened(ctx context.Context, repo string, number int) (*CodeReview, error) {
	if _, err := s.Create(ctx, repo, number); err != nil {
		return nil, err
	}
	review, err := s.byPR(ctx, strings.TrimSpace(repo), number)
	if err != nil || review.Status != StatusClosed {
		return review, err
	}
	return s.setStatus(ctx, review, StatusPending, "")
}

// ApplyPRMerged is a no-op for unknown PRs, since nothing was mirrored.
func (s *Service) ApplyPRMerged(ctx context.Context, repo string, number int) (*CodeReview, error) {
	return s.end(ctx, repo, number, StatusMerged)
}

// ApplyPRClosed moves an unmerged-close to closed so it never displays as awaiting review (ADR 0034).
func (s *Service) ApplyPRClosed(ctx context.Context, repo string, number int) (*CodeReview, error) {
	return s.end(ctx, repo, number, StatusClosed)
}

func (s *Service) end(ctx context.Context, repo string, number int, status Status) (*CodeReview, error) {
	review, err := s.byPR(ctx, strings.TrimSpace(repo), number)
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.setStatus(ctx, review, status, "")
}

// byPR returns the single review record for a pull request.
func (s *Service) byPR(ctx context.Context, repo string, number int) (*CodeReview, error) {
	rs, err := s.repo.ListByPR(ctx, repo, number)
	if err != nil {
		return nil, fmt.Errorf("get review %s#%d: %w", repo, number, err)
	}
	if len(rs) == 0 {
		return nil, fmt.Errorf("%w: no review for %s#%d", apperrs.ErrNotFound, repo, number)
	}
	return rs[0], nil
}

func isNotFound(err error) bool {
	return err != nil && errors.Is(err, apperrs.ErrNotFound)
}

// setStatus enqueues review.status_changed via the outbox in the same transaction.
func (s *Service) setStatus(ctx context.Context, r *CodeReview, status Status, reviewer string) (*CodeReview, error) {
	if r.Status == status {
		return r, nil
	}
	ev := StatusChangedEvent{ID: r.ID, Repo: r.Repo, PRNumber: r.PRNumber, Status: string(status), Reviewer: reviewer}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStatusChanged, Payload: ev}
	moved, err := s.repo.UpdateStatus(ctx, r.ID, status, reviewer, evt)
	if err != nil {
		return nil, fmt.Errorf("update review %s status: %w", r.ID, err)
	}
	if !moved {
		return s.repo.Get(ctx, r.ID)
	}
	r.Status = status
	r.Reviewer = reviewer
	return r, nil
}

// Get returns a single review record by id.
func (s *Service) Get(ctx context.Context, id string) (*CodeReview, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	r, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get review %s: %w", id, err)
	}
	if err := s.requireRepo(ctx, r.Repo, permissions.ReviewsRead); err != nil {
		return nil, fmt.Errorf("get review %s: %w", id, err)
	}
	return withChecks(r), nil
}

// ListByTicket returns the review records for every PR linked to a ticket, oldest first, leaving out the ones
// whose repository the caller may not read reviews in.
func (s *Service) ListByTicket(ctx context.Context, ticketID string) ([]*CodeReview, error) {
	if strings.TrimSpace(ticketID) == "" {
		return nil, fmt.Errorf("%w: ticket id is required", apperrs.ErrInvalid)
	}
	if err := s.requireTicket(ctx, ticketID); err != nil {
		return nil, fmt.Errorf("list reviews for ticket %s: %w", ticketID, err)
	}
	rs, err := s.repo.ListByTicket(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("list reviews for ticket %s: %w", ticketID, err)
	}
	for _, r := range rs {
		withChecks(r)
	}
	return permissions.Filter(rs, func(r *CodeReview) string { return r.Repo }, func(repo string) error {
		return s.requireRepo(ctx, repo, permissions.ReviewsRead)
	})
}

// ChecksOfTickets returns each ticket's review records with their check state, for a caller that has already read the
// tickets: a ticket's evidence shows its checks to whoever reads the ticket (ADR 0225).
func (s *Service) ChecksOfTickets(ctx context.Context, ticketIDs []string) (map[string][]*CodeReview, error) {
	out, err := s.repo.ListByTickets(ctx, ticketIDs)
	if err != nil {
		return nil, fmt.Errorf("list reviews for %d tickets: %w", len(ticketIDs), err)
	}
	for _, rs := range out {
		for _, r := range rs {
			withChecks(r)
		}
	}
	return out, nil
}

func (s *Service) requireTicket(ctx context.Context, ticketID string) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireTicket(ctx, ticketID, permissions.TicketsRead)
}

// ListByPR returns the review records for a pull request (one per PR), oldest first; repo is the owner/name full name.
func (s *Service) ListByPR(ctx context.Context, repo string, number int) ([]*CodeReview, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return nil, fmt.Errorf("%w: repo is required", apperrs.ErrInvalid)
	}
	if number < 1 {
		return nil, fmt.Errorf("%w: pr number must be a positive integer", apperrs.ErrInvalid)
	}
	if err := s.requireRepo(ctx, repo, permissions.ReviewsRead); err != nil {
		return nil, fmt.Errorf("list reviews for %s#%d: %w", repo, number, err)
	}
	rs, err := s.repo.ListByPR(ctx, repo, number)
	if err != nil {
		return nil, fmt.Errorf("list reviews for %s#%d: %w", repo, number, err)
	}
	for _, r := range rs {
		withChecks(r)
	}
	return rs, nil
}
