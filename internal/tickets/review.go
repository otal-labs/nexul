package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TopicReviewPosted is published when an advisory review comment lands on a ticket's linked pull request (ADR 0220).
const TopicReviewPosted = "ticket.review_posted"

// maxReviewBody keeps a review under the git host's comment limit with room for its heading.
const maxReviewBody = 60000

// PRHead is an open pull request linked to a ticket, read from its git host: the commit a review is pinned to.
type PRHead struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Base   string `json:"base"`
	Head   string `json:"head"`
	// Branch is the head's branch, "" when the host did not say.
	Branch string `json:"-"`
	Open   bool   `json:"-"`
	// Fork and OutsideProject mark a head a play must not run or push from: a fork's, or one in a repository that is
	// not one of the ticket's project's.
	Fork           bool `json:"-"`
	OutsideProject bool `json:"-"`
}

// PRHost reads a pull request from its git host and comments on it as Nexul's own connection, never the caller's (ADR 0017).
type PRHost interface {
	// RequireRepo checks the caller may read the repository's code.
	RequireRepo(ctx context.Context, owner, repo string) error
	PR(ctx context.Context, owner, repo string, number int) (PRHead, error)
	Comment(ctx context.Context, owner, repo string, number int, body string) (url string, err error)
	// SetOpen closes a pull request without merging it, or opens it again.
	SetOpen(ctx context.Context, owner, repo string, number int, open bool) error
	// OpenPRs reads the repository's newest open pull requests, up to 100, in one request.
	OpenPRs(ctx context.Context, owner, repo string) ([]PRHead, error)
}

// PRReview is one head of a pull request reviewed, the ledger row that keeps a head from being reviewed twice.
type PRReview struct {
	TicketID   string    `json:"ticket_id"`
	Owner      string    `json:"owner"`
	Repo       string    `json:"repo"`
	Number     int       `json:"number"`
	HeadSHA    string    `json:"head_sha"`
	CommentURL string    `json:"html_url"`
	ReviewerID string    `json:"reviewer_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// ReviewLedger records the heads reviewed. A head is reserved before its comment is posted, so it is posted once.
type ReviewLedger interface {
	// Reserve claims a pull request's head for one review; a head already claimed is ErrConflict.
	Reserve(ctx context.Context, r PRReview) error
	// Complete records the posted comment's URL on the reservation and writes evts in the same transaction.
	Complete(ctx context.Context, r PRReview, evts ...eventbus.OutboxEvent) error
	// Release drops a reservation whose comment was never posted.
	Release(ctx context.Context, r PRReview) error
}

// ReviewPostedEvent is the ticket.review_posted payload.
type ReviewPostedEvent struct {
	Review    PRReview `json:"review"`
	ProjectID string   `json:"project_id"`
}

// SetPRReviews wires the git host and the ledger the review use-cases need; unset, they refuse.
func (s *Service) SetPRReviews(host PRHost, ledger ReviewLedger) { s.prHost, s.reviews = host, ledger }

// PRHeads reads the ticket's open linked pull requests from their git host, each pinned to its head now. One the host
// cannot read keeps the head it was linked at, for the run's prompt only: posting reads every head again, strictly.
func (s *Service) PRHeads(ctx context.Context, id string) ([]PRHead, error) {
	t, err := s.load(ctx, id, permissions.TicketsRead)
	if err != nil {
		return nil, err
	}
	return s.openHeads(ctx, t.ID, false)
}

// HealHeads reads the ticket's open linked pull requests strictly, as a play that runs and pushes from their heads needs:
// a host it cannot read refuses rather than hand a head stored at link time, and each head says whether it is a fork's
// or outside the ticket's project's repositories (ADR 0296).
func (s *Service) HealHeads(ctx context.Context, id string) ([]PRHead, error) {
	t, err := s.load(ctx, id, permissions.TicketsRead)
	if err != nil {
		return nil, err
	}
	if s.prHost == nil || s.repos == nil {
		return nil, fmt.Errorf("%w: no git connection reads the pull requests of ticket %s", apperrs.ErrInvalid, t.ID)
	}
	heads, err := s.openHeads(ctx, t.ID, true)
	if err != nil {
		return nil, err
	}
	for i, h := range heads {
		in, err := s.repos.HasRepo(ctx, t.ProjectID, h.Owner, h.Repo)
		if err != nil {
			return nil, fmt.Errorf("check repository %s/%s: %w", h.Owner, h.Repo, err)
		}
		heads[i].OutsideProject = !in
	}
	return heads, nil
}

// SetPullRequestOpen closes a pull request linked to the ticket, or opens it again, as Nexul's own git connection. The
// caller changes tickets there and reads the repository's code, and it is one of the project's own (ADR 0402).
func (s *Service) SetPullRequestOpen(ctx context.Context, id, owner, repo string, number int, open bool) error {
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return err
	}
	if s.prHost == nil || s.repos == nil {
		return fmt.Errorf("%w: no git connection changes the pull requests of ticket %s", apperrs.ErrInvalid, t.ID)
	}
	links, err := s.repo.ListPRLinks(ctx, t.ID)
	if err != nil {
		return fmt.Errorf("list pull requests of ticket %s: %w", t.ID, err)
	}
	if !slices.ContainsFunc(links, func(l PRLink) bool { return l.Owner == owner && l.Repo == repo && l.Number == number }) {
		return fmt.Errorf("%w: %s/%s#%d is not linked to ticket %s", apperrs.ErrNotFound, owner, repo, number, t.ID)
	}
	in, err := s.repos.HasRepo(ctx, t.ProjectID, owner, repo)
	if err != nil {
		return fmt.Errorf("check repository %s/%s: %w", owner, repo, err)
	}
	if !in {
		return fmt.Errorf("%w: %s/%s is not one of the project's repositories", apperrs.ErrForbidden, owner, repo)
	}
	if err := s.prHost.RequireRepo(ctx, owner, repo); err != nil {
		return err
	}
	return s.prHost.SetOpen(ctx, owner, repo, number, open)
}

// PullRequestOpen asks its git host whether a pull request linked to the ticket is open.
func (s *Service) PullRequestOpen(ctx context.Context, id, owner, repo string, number int) (bool, error) {
	t, err := s.load(ctx, id, permissions.TicketsRead)
	if err != nil {
		return false, err
	}
	links, err := s.repo.ListPRLinks(ctx, t.ID)
	if err != nil {
		return false, fmt.Errorf("list pull requests of ticket %s: %w", t.ID, err)
	}
	if s.prHost == nil || !slices.ContainsFunc(links, func(l PRLink) bool { return l.Owner == owner && l.Repo == repo && l.Number == number }) {
		return false, fmt.Errorf("%w: %s/%s#%d is not linked to ticket %s", apperrs.ErrNotFound, owner, repo, number, t.ID)
	}
	head, err := s.prHost.PR(ctx, owner, repo, number)
	if err != nil {
		return false, fmt.Errorf("read %s/%s#%d from its git host: %w", owner, repo, number, err)
	}
	return head.Open, nil
}

// OpenPullRequests reads the ticket's open linked pull requests with one request for each repository they are in.
func (s *Service) OpenPullRequests(ctx context.Context, id string) ([]PRHead, error) {
	t, err := s.load(ctx, id, permissions.TicketsRead)
	if err != nil {
		return nil, err
	}
	links, err := s.repo.ListPRLinks(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("list pull requests of ticket %s: %w", t.ID, err)
	}
	out := []PRHead{}
	if s.prHost == nil {
		return out, nil
	}
	read := map[string]bool{}
	for _, l := range links {
		if l.State != PRStateOpen || read[l.Owner+"/"+l.Repo] {
			continue
		}
		read[l.Owner+"/"+l.Repo] = true
		heads, err := s.prHost.OpenPRs(ctx, l.Owner, l.Repo)
		if err != nil {
			return nil, fmt.Errorf("read the pull requests of %s/%s: %w", l.Owner, l.Repo, err)
		}
		for _, h := range heads {
			if slices.ContainsFunc(links, func(l PRLink) bool { return l.Owner == h.Owner && l.Repo == h.Repo && l.Number == h.Number }) {
				out = append(out, h)
			}
		}
	}
	return out, nil
}

// openHeads reads the open linked pull requests' heads. Strict, it skips a repository the caller may not read before
// asking its host, and refuses when a host cannot be read rather than trust a head stored at link time.
func (s *Service) openHeads(ctx context.Context, id string, strict bool) ([]PRHead, error) {
	links, err := s.repo.ListPRLinks(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list pull requests of ticket %s: %w", id, err)
	}
	out := []PRHead{}
	var denied error
	for _, l := range links {
		if l.State != PRStateOpen {
			continue
		}
		if strict {
			if err := s.prHost.RequireRepo(ctx, l.Owner, l.Repo); err != nil {
				denied = err
				continue
			}
		}
		head, ok, err := s.readHead(ctx, l, strict)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, head)
		}
	}
	if len(out) == 0 && denied != nil {
		return nil, denied
	}
	return out, nil
}

// readHead is a link's head as its host reports it, false once it closed; a failed read is an error only when strict.
func (s *Service) readHead(ctx context.Context, l PRLink, strict bool) (PRHead, bool, error) {
	stored := PRHead{Owner: l.Owner, Repo: l.Repo, Number: l.Number, Head: l.SHA, Open: true}
	if s.prHost == nil {
		return stored, true, nil
	}
	read, err := s.prHost.PR(ctx, l.Owner, l.Repo, l.Number)
	if err != nil && strict {
		return PRHead{}, false, fmt.Errorf("read %s/%s#%d from its git host: %w; nothing was posted", l.Owner, l.Repo, l.Number, err)
	}
	if err != nil {
		logging.FromCtx(ctx).Warn("read a linked pull request's head", "owner", l.Owner, "repo", l.Repo, "number", l.Number, "error", err)
		return stored, true, nil
	}
	return read, read.Open, nil
}

// ReviewPR posts body as one advisory comment on the ticket's open linked pull request whose head is headSHA, as Nexul's
// own git connection, and records that head as reviewed (ADR 0220). It refuses once the head moved or was reviewed.
func (s *Service) ReviewPR(ctx context.Context, id, headSHA, body string) (*PRReview, error) {
	headSHA, body, err := s.checkReview(headSHA, body)
	if err != nil {
		return nil, err
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return nil, fmt.Errorf("%w: a review needs a signed-in reviewer", apperrs.ErrUnauthorized)
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	heads, err := s.openHeads(ctx, t.ID, true)
	if err != nil {
		return nil, err
	}
	pr, err := pinned(heads, headSHA)
	if err != nil {
		return nil, err
	}
	r := PRReview{TicketID: t.ID, Owner: pr.Owner, Repo: pr.Repo, Number: pr.Number, HeadSHA: pr.Head, ReviewerID: actor.ID, CreatedAt: s.now().UTC()}
	if err := s.post(ctx, &r, body); err != nil {
		return nil, err
	}
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicReviewPosted, Payload: ReviewPostedEvent{Review: r, ProjectID: t.ProjectID}}
	if err := s.reviews.Complete(ctx, r, ev); err != nil {
		return nil, fmt.Errorf("the review was posted at %s but not recorded, and its head stays reviewed: %w", r.CommentURL, err)
	}
	return &r, nil
}

// post reserves r's head, then comments; a failed comment releases the head so it can be reviewed again.
func (s *Service) post(ctx context.Context, r *PRReview, body string) error {
	err := s.reviews.Reserve(ctx, *r)
	if errors.Is(err, apperrs.ErrConflict) {
		return fmt.Errorf("%w: %s/%s#%d was already reviewed at %s; nothing was posted", apperrs.ErrConflict, r.Owner, r.Repo, r.Number, short(r.HeadSHA))
	}
	if err != nil {
		return fmt.Errorf("reserve the review of %s/%s#%d: %w", r.Owner, r.Repo, r.Number, err)
	}
	url, err := s.prHost.Comment(ctx, r.Owner, r.Repo, r.Number, reviewComment(r.HeadSHA, body))
	if err == nil {
		r.CommentURL = url
		return nil
	}
	if rerr := s.reviews.Release(ctx, *r); rerr != nil {
		logging.FromCtx(ctx).Error("release a review whose comment failed", "owner", r.Owner, "repo", r.Repo, "number", r.Number, "error", rerr)
	}
	return fmt.Errorf("comment on %s/%s#%d: %w; nothing was posted", r.Owner, r.Repo, r.Number, err)
}

// checkReview trims a review's head and body and refuses one that cannot be posted.
func (s *Service) checkReview(headSHA, body string) (string, string, error) {
	headSHA, body = strings.ToLower(strings.TrimSpace(headSHA)), strings.TrimSpace(body)
	if len(headSHA) < 7 {
		return "", "", fmt.Errorf("%w: head_sha is required, at least 7 characters of the commit the review read", apperrs.ErrInvalid)
	}
	if body == "" || utf8.RuneCountInString(body) > maxReviewBody {
		return "", "", fmt.Errorf("%w: body is required, at most %d characters", apperrs.ErrInvalid, maxReviewBody)
	}
	if s.prHost == nil || s.reviews == nil {
		return "", "", fmt.Errorf("%w: this server has no git host to post a review to", apperrs.ErrInvalid)
	}
	return headSHA, body, nil
}

// pinned is the pull request whose head headSHA names, a full sha or a prefix of one.
func pinned(heads []PRHead, headSHA string) (PRHead, error) {
	if len(heads) == 0 {
		return PRHead{}, fmt.Errorf("%w: the ticket has no open linked pull request; nothing was posted", apperrs.ErrConflict)
	}
	now := make([]string, 0, len(heads))
	for _, h := range heads {
		if strings.HasPrefix(strings.ToLower(h.Head), headSHA) {
			return h, nil
		}
		now = append(now, fmt.Sprintf("%s/%s#%d is at %s", h.Owner, h.Repo, h.Number, short(h.Head)))
	}
	return PRHead{}, fmt.Errorf("%w: no open linked pull request is at %s any more (%s); nothing was posted", apperrs.ErrConflict, short(headSHA), strings.Join(now, ", "))
}

func reviewComment(head, body string) string {
	return fmt.Sprintf("**Advisory review** of `%s`. It is not a required check, and a newer commit is not covered.\n\n%s", short(head), body)
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
