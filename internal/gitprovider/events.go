package gitprovider

import (
	"context"
	"encoding/json"

	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

const (
	// TopicPROpened is published when a pull request is opened, or opened again after it was closed.
	TopicPROpened = "git.pr_opened"
	// TopicPRSynchronized is published when a push, forced or not, moves an open pull request's head; a draft's too.
	TopicPRSynchronized = "git.pr_synchronized"
	// TopicPRReviewSubmitted is published when a review is submitted (approved/changes_requested/commented/dismissed).
	TopicPRReviewSubmitted = "git.pr_review_submitted"
	// TopicPRMerged is published when a pull request is merged.
	TopicPRMerged = "git.pr_merged"
	// TopicPRClosed is published when a pull request is closed without merging.
	TopicPRClosed = "git.pr_closed"
	// TopicPush covers a push to an existing branch, both exact and wildcard rules; not a delete (see TopicBranchDeleted).
	TopicPush = "git.push"
	// TopicBranchDeleted is published when a branch is deleted, the one unambiguous teardown signal.
	TopicBranchDeleted = "git.branch_deleted"
	// TopicPRCommentCreated is published for both a general conversation comment and an inline review comment on the diff.
	TopicPRCommentCreated = "git.pr_comment"
	// TopicIssue is published for an issue opened, edited, closed, reopened, labeled, assigned, deleted or transferred; never a pull request.
	TopicIssue = "git.issue"
	// TopicIssueComment is published for a comment created, edited or deleted on an issue; a pull request's stays git.pr_comment.
	TopicIssueComment = "git.issue_comment"
	// TopicCheckRun is published when a CI check run is created or completes on a repository (ADR 0218).
	TopicCheckRun = "git.check_run"
)

// Topics returns every topic gitprovider publishes; TopicProviderEvent is declared in envelope.go but lives here.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicProviderEvent, Payload: ProviderEvent{}},
		{Name: TopicPROpened, Payload: PREvent{}},
		{Name: TopicPRSynchronized, Payload: PRSynchronizedEvent{}},
		{Name: TopicPRReviewSubmitted, Payload: ReviewSubmittedEvent{}},
		{Name: TopicPRMerged, Payload: PREvent{}},
		{Name: TopicPRClosed, Payload: PREvent{}},
		{Name: TopicPush, Payload: PushEvent{}},
		{Name: TopicBranchDeleted, Payload: BranchDeletedEvent{}},
		{Name: TopicPRCommentCreated, Payload: PRCommentEvent{}},
		{Name: TopicIssue, Payload: IssueEvent{}},
		{Name: TopicIssueComment, Payload: IssueCommentEvent{}},
		{Name: TopicCheckRun, Payload: CheckRunEvent{}},
	}
}

// CheckRunEvent is the git.check_run payload; PRNumbers are the pull requests GitHub matched to the run's commit,
// never one opened from a fork, so a fork's code never reaches a run.
type CheckRunEvent struct {
	Owner     string   `json:"owner"`
	Repo      string   `json:"repo"`
	Run       CheckRun `json:"run"`
	PRNumbers []int    `json:"pr_numbers"`
}

// CheckRun is one CI check; Status is queued, in_progress or completed, and Conclusion is set once it completes.
type CheckRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	URL        string `json:"html_url,omitempty"`
}

// PREvent is the payload for git.pr_opened/pr_merged/pr_closed; fields are part of the contract, additive-only.
type PREvent struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	PR    PR     `json:"pr"`
}

// PRSynchronizedEvent is the git.pr_synchronized payload: PR's head_sha is the commit the push left it at.
type PRSynchronizedEvent struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	PR    PR     `json:"pr"`
	// Before is the head the push moved it from.
	Before string `json:"before,omitempty" jsonschema:"The head before the push; absent when the host does not say."`
}

// ReviewSubmittedEvent is the git.pr_review_submitted payload: one review outcome (State: approved/etc).
type ReviewSubmittedEvent struct {
	Owner string    `json:"owner"`
	Repo  string    `json:"repo"`
	PR    ReviewRef `json:"pr"`
}

// ReviewRef identifies the pull request and the review outcome; Bot marks a review a GitHub App or bot account wrote,
// AuthorAssociation is the reviewer's standing on the repository (OWNER, MEMBER, COLLABORATOR, CONTRIBUTOR, NONE...),
// and Fork marks a pull request whose head is in another repository.
type ReviewRef struct {
	Number            int    `json:"number"`
	State             string `json:"state"`
	Reviewer          string `json:"reviewer"`
	ReviewID          int64  `json:"review_id,omitempty"`
	Body              string `json:"body,omitempty"`
	CommitID          string `json:"commit_id,omitempty"`
	Bot               bool   `json:"bot,omitempty"`
	AuthorAssociation string `json:"author_association,omitempty"`
	Fork              bool   `json:"fork,omitempty"`
}

// PushEvent is the git.push payload; SHA is the branch's new HEAD, the ref a branch deployment builds from.
type PushEvent struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	SHA    string `json:"sha"`
	Pusher string `json:"pusher,omitempty"`
	// Before is the branch's head before the push, all zeros for a new branch; with SHA it names what the push added.
	Before string `json:"before,omitempty"`
	// DefaultBranch is the repository's default branch when the push arrived.
	DefaultBranch string `json:"default_branch,omitempty"`
}

// BranchDeletedEvent is the payload for git.branch_deleted.
type BranchDeletedEvent struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// PRCommentEvent is the payload for git.pr_comment.
type PRCommentEvent struct {
	Owner   string       `json:"owner"`
	Repo    string       `json:"repo"`
	PR      PRCommentRef `json:"pr"`
	Comment CommentRef   `json:"comment"`
}

// PRCommentRef identifies the commented-on pull request.
type PRCommentRef struct {
	Number int `json:"number"`
}

// CommentRef is the comment body and author, shared by both general and inline review comments.
type CommentRef struct {
	Body   string `json:"body"`
	Author string `json:"author"`
}

// IssueEvent is the git.issue payload.
type IssueEvent struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Action string `json:"action" enum:"opened,edited,closed,reopened,labeled,unlabeled,assigned,unassigned,deleted,transferred"`
	Issue  Issue  `json:"issue"`
	Sender Sender `json:"sender"`
}

// IssueCommentEvent is the git.issue_comment payload.
type IssueCommentEvent struct {
	Owner       string       `json:"owner"`
	Repo        string       `json:"repo"`
	IssueNumber int          `json:"issue_number"`
	Action      string       `json:"action" enum:"created,edited,deleted"`
	Comment     IssueComment `json:"comment"`
	Sender      Sender       `json:"sender"`
}

// Sender is who caused a delivery; Type is the host's account type, such as User or Bot.
type Sender struct {
	Login string `json:"login"`
	Type  string `json:"type" jsonschema:"The account type, such as User, Bot or Organization."`
}

// TicketLinker lets gitprovider declare LinkPR without importing tickets, which implements it.
type TicketLinker interface {
	LinkPR(ctx context.Context, ticketID string, ref PRRef) error
	LinkBranch(ctx context.Context, ticketID, owner, repo, branch string) error
}

// HandlePROpened links the PR, and the branch it merges from, to every ticket it references; the branch is how a
// ticket finds its preview to test on.
func HandlePROpened(ctx context.Context, linker TicketLinker, ev eventbus.Event) error {
	e, err := unmarshalPREvent(ev)
	if err != nil {
		return err
	}
	for _, id := range e.PR.LinkedTicketIDs {
		if err := linker.LinkPR(ctx, id, refFromEvent(e)); err != nil {
			return apperrors.Retryable(err)
		}
		if e.PR.HeadBranch == "" {
			continue
		}
		if err := linker.LinkBranch(ctx, id, e.Owner, e.Repo, e.PR.HeadBranch); err != nil {
			return apperrors.Retryable(err)
		}
	}
	return nil
}

func unmarshalPREvent(ev eventbus.Event) (PREvent, error) {
	var e PREvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return PREvent{}, apperrors.Fatal(err)
	}
	return e, nil
}

func refFromEvent(e PREvent) PRRef {
	return PRRef{Owner: e.Owner, Repo: e.Repo, Number: e.PR.Number, Title: e.PR.Title, SHA: e.PR.HeadSHA}
}
