package codereview

import (
	"context"
	"encoding/json"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

const (
	// TopicStatusChanged is published on every review status change.
	TopicStatusChanged = "review.status_changed"
	// TopicChecksChanged is published when a pull request's checks move between none, pending, passing and failing.
	TopicChecksChanged = "review.checks_changed"
)

// Topics returns every topic the codereview domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicStatusChanged, Payload: StatusChangedEvent{}},
		{Name: TopicChecksChanged, Payload: ChecksChangedEvent{}},
	}
}

// ChecksChangedEvent is the review.checks_changed payload; HeadSHA is the commit the new state was read on.
type ChecksChangedEvent struct {
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	PRNumber int    `json:"pr_number"`
	Checks   string `json:"checks" enum:"none,pending,passing,failing"`
	HeadSHA  string `json:"head_sha"`
}

// StatusChangedEvent is the review.status_changed payload.
type StatusChangedEvent struct {
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	PRNumber int    `json:"pr_number"`
	Status   string `json:"status"`
	Reviewer string `json:"reviewer,omitempty"`
}

// prEvent is declared consumer-side so codereview stays decoupled from gitprovider (ADR 0017).
type prEvent struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	PR    prRef  `json:"pr"`
}

type prRef struct {
	Number int `json:"number"`
}

// reviewSubmittedEvent mirrors the git.pr_review_submitted payload published by the gitprovider domain.
type reviewSubmittedEvent struct {
	Owner string             `json:"owner"`
	Repo  string             `json:"repo"`
	PR    reviewSubmittedRef `json:"pr"`
}

type reviewSubmittedRef struct {
	Number   int    `json:"number"`
	State    string `json:"state"`
	Reviewer string `json:"reviewer"`
}

// HandlePROpened is registered on git.pr_opened.
func HandlePROpened(ctx context.Context, svc *Service, ev eventbus.Event) error {
	return onPR(ctx, ev, svc.ApplyPROpened)
}

// HandlePRReviewSubmitted is registered on git.pr_review_submitted.
func HandlePRReviewSubmitted(ctx context.Context, svc *Service, ev eventbus.Event) error {
	var e reviewSubmittedEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(err)
	}
	if e.Owner == "" || e.Repo == "" || e.PR.Number < 1 {
		return apperrs.Fatal(fmt.Errorf("git.pr_review_submitted missing owner, repo, or number"))
	}
	if _, err := svc.ApplyReviewSubmitted(ctx, e.Owner+"/"+e.Repo, e.PR.Number, e.PR.State, e.PR.Reviewer); err != nil {
		return apperrs.Retryable(err)
	}
	return nil
}

// checkRunEvent mirrors the git.check_run payload published by the gitprovider domain.
type checkRunEvent struct {
	Owner     string   `json:"owner"`
	Repo      string   `json:"repo"`
	Run       CheckRun `json:"run"`
	PRNumbers []int    `json:"pr_numbers"`
}

// HandleCheckRun is registered on git.check_run; a run GitHub matched to no pull request changes nothing. A connected git
// host's checks are kept by SetHeadChecks, whole, so its runs are for whoever else listens.
func HandleCheckRun(ctx context.Context, svc *Service, ev eventbus.Event) error {
	var e checkRunEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(err)
	}
	if e.Owner == "" || e.Repo == "" || e.Run.ID < 1 || e.Run.Name == "" || e.Run.HeadSHA == "" {
		return apperrs.Fatal(fmt.Errorf("git.check_run missing owner, repo, or the run's id, name or commit"))
	}
	if repohost.ConnectorOf(e.Owner) == repohost.Connector {
		return nil
	}
	for _, number := range e.PRNumbers {
		if _, err := svc.ApplyCheckRun(ctx, e.Owner+"/"+e.Repo, number, e.Run); err != nil {
			return apperrs.Retryable(err)
		}
	}
	return nil
}

// HandlePRMerged is registered on git.pr_merged.
func HandlePRMerged(ctx context.Context, svc *Service, ev eventbus.Event) error {
	return onPR(ctx, ev, svc.ApplyPRMerged)
}

// HandlePRClosed is registered on git.pr_closed.
func HandlePRClosed(ctx context.Context, svc *Service, ev eventbus.Event) error {
	return onPR(ctx, ev, svc.ApplyPRClosed)
}

// onPR hands apply the pull request a git event names; what apply could not write is tried again.
func onPR(ctx context.Context, ev eventbus.Event, apply func(ctx context.Context, repo string, number int) (*CodeReview, error)) error {
	e, err := unmarshalPREvent(ev)
	if err != nil {
		return err
	}
	if _, err := apply(ctx, e.Owner+"/"+e.Repo, e.PR.Number); err != nil {
		return apperrs.Retryable(err)
	}
	return nil
}

func unmarshalPREvent(ev eventbus.Event) (prEvent, error) {
	var e prEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return prEvent{}, apperrs.Fatal(err)
	}
	if e.Owner == "" || e.Repo == "" || e.PR.Number < 1 {
		return prEvent{}, apperrs.Fatal(fmt.Errorf("git event missing owner, repo, or number"))
	}
	return e, nil
}
