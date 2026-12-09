package main

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// reviewGit is the git host one pull request lives on: its head and state, its failures, and the comments posted to it.
// With entered set, the first comment says it arrived and waits for release before it lands.
type reviewGit struct {
	gitprovider.GitProvider
	mu         sync.Mutex
	head       string
	closed     bool
	readErr    error
	commentErr error
	entered    chan struct{}
	release    chan struct{}
	held       bool
	comments   []string
}

func (g *reviewGit) GetPR(_ context.Context, _, _ string, number int) (*gitprovider.PR, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.readErr != nil {
		return nil, g.readErr
	}
	state := gitprovider.PRStateOpen
	if g.closed {
		state = gitprovider.PRStateClosed
	}
	return &gitprovider.PR{Number: number, State: state, HeadSHA: g.head, BaseBranch: "main"}, nil
}

func (g *reviewGit) CreateIssueComment(_ context.Context, _, _ string, _ int, body string) (*gitprovider.IssueComment, error) {
	g.mu.Lock()
	hold := g.entered != nil && !g.held
	g.held = g.held || hold
	g.mu.Unlock()
	if hold {
		g.entered <- struct{}{}
		<-g.release
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.commentErr; err != nil {
		g.commentErr = nil
		return nil, err
	}
	g.comments = append(g.comments, body)
	return &gitprovider.IssueComment{ID: 7, HTMLURL: "https://example.com/acme/shop/pull/12#issuecomment-7"}, nil
}

func (g *reviewGit) posted() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.comments)
}

// reviewFixture is a ticket with acme/shop#12 linked at sha 0000000, on real storage.
func reviewFixture(t *testing.T, git *reviewGit) (*tickets.Service, *sql.DB, string) {
	t.Helper()
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, workspaceUserStore{users: s.Users})
	svc.SetGate(allowTickets{})
	svc.SetPRReviews(ticketPRHost{git: git, gate: repoReaders{"u-alice": true}}, s.Tickets)
	tk, err := svc.Create(t.Context(), "project-general", "Checkout", "", "", "")
	require.NoError(t, err)
	require.NoError(t, svc.LinkPR(t.Context(), tk.ID, tickets.PRRef{Owner: "acme", Repo: "shop", Number: 12, SHA: "0000000"}))
	return svc, db, tk.ID
}

// repoReaders lets through only the callers it names, as repos:read on the repository's project would.
type repoReaders map[string]bool

func (r repoReaders) RequireRepo(ctx context.Context, _, _ string, _ permissions.Action) error {
	actor, _ := identity.ActorFromCtx(ctx)
	if r[actor.ID] {
		return nil
	}
	return apperrs.ErrForbidden
}

// TestIntegration_ReviewPR_PostsOncePerHeadAndNeverOnAMovedOne walks one pull request through every refusal and the
// one review its head gets, over real storage.
func TestIntegration_ReviewPR_PostsOncePerHeadAndNeverOnAMovedOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	git := &reviewGit{head: "1111111aaaaaaa"}
	svc, db, id := reviewFixture(t, git)
	alice := identity.WithActor(ctx, identity.Actor{ID: "u-alice"})
	bob := identity.WithActor(ctx, identity.Actor{ID: "u-bob"})

	_, err := svc.ReviewPR(alice, id, "0000000", "Looks good")
	require.ErrorIs(t, err, apperrs.ErrConflict, "the head moved since the link")
	assert.ErrorContains(t, err, "acme/shop#12 is at 1111111aaaaa")
	_, err = svc.ReviewPR(bob, id, "0000000", "Looks good")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a caller who may not read the repository posts nothing")
	assert.NotContains(t, err.Error(), "1111111", "nor learns its head")
	_, err = svc.ReviewPR(ctx, id, "1111111", "Looks good")
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
	git.commentErr = errors.New("502 bad gateway")
	_, err = svc.ReviewPR(alice, id, "1111111", "Looks good")
	require.ErrorContains(t, err, "nothing was posted")
	require.Empty(t, git.posted())

	review, err := svc.ReviewPR(alice, id, "1111111", "Looks good\n\nNo findings.")
	require.NoError(t, err, "a failed comment released its head")
	assert.Equal(t, []any{"acme", "shop", 12, "1111111aaaaaaa", "https://example.com/acme/shop/pull/12#issuecomment-7", "u-alice"},
		[]any{review.Owner, review.Repo, review.Number, review.HeadSHA, review.CommentURL, review.ReviewerID})
	assert.Equal(t, []string{"**Advisory review** of `1111111aaaaa`. It is not a required check, and a newer commit is not covered.\n\nLooks good\n\nNo findings."}, git.posted())
	var posted int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE topic = ? AND json_extract(payload, '$.project_id') = 'project-general'
		AND json_extract(payload, '$.review.head_sha') = '1111111aaaaaaa' AND json_extract(payload, '$.review.html_url') != ''`, tickets.TopicReviewPosted).Scan(&posted))
	assert.Equal(t, 1, posted)

	_, err = svc.ReviewPR(alice, id, "1111111aaaaaaa", "Again")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "already reviewed at 1111111aaaaa")

	git.closed = true
	heads, err := svc.PRHeads(alice, id)
	require.NoError(t, err)
	assert.Empty(t, heads, "a closed pull request is no review's target")
	_, err = svc.ReviewPR(alice, id, "1111111", "Late")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Len(t, git.posted(), 1, "only the one review was posted")
}

// TestIntegration_ReviewPR_AnUnreadableHostPostsNothing never pins a review to the head stored at link time, which the
// linker supplied: when the host cannot be read, nothing is posted, while the run's prompt may still name that head.
func TestIntegration_ReviewPR_AnUnreadableHostPostsNothing(t *testing.T) {
	t.Parallel()
	git := &reviewGit{head: "1111111aaaaaaa", readErr: errors.New("502 bad gateway")}
	svc, _, id := reviewFixture(t, git)
	alice := identity.WithActor(t.Context(), identity.Actor{ID: "u-alice"})

	_, err := svc.ReviewPR(alice, id, "0000000", "Looks good")
	require.ErrorContains(t, err, "nothing was posted")
	assert.Empty(t, git.posted())

	heads, err := svc.PRHeads(alice, id)
	require.NoError(t, err)
	assert.Equal(t, []tickets.PRHead{{Owner: "acme", Repo: "shop", Number: 12, Head: "0000000", Open: true}}, heads)
}

// TestIntegration_ReviewPR_TwoAtOnceCommentOnce holds the first review inside its comment while a second for the same
// head arrives: the head is reserved before posting, so the second is refused and one comment lands.
func TestIntegration_ReviewPR_TwoAtOnceCommentOnce(t *testing.T) {
	t.Parallel()
	git := &reviewGit{head: "1111111aaaaaaa", entered: make(chan struct{}), release: make(chan struct{})}
	svc, _, id := reviewFixture(t, git)
	alice := identity.WithActor(t.Context(), identity.Actor{ID: "u-alice"})

	first := make(chan error, 1)
	go func() {
		_, err := svc.ReviewPR(alice, id, "1111111", "First")
		first <- err
	}()
	<-git.entered
	_, err := svc.ReviewPR(alice, id, "1111111", "Second")
	close(git.release)

	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.NoError(t, <-first)
	assert.Len(t, git.posted(), 1)
}
