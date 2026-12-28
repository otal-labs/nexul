package gitprovider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	githubapi "github.com/google/go-github/v71/github"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// providerGitHub identifies the GitHub adapter in published envelopes.
const providerGitHub = "github"

// Publisher is the fan-out slice of the event bus (ADR 0019), for git events that skip the outbox.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// Recorder writes an event to the outbox, which the relay fans out and automations read; a receipt it holds writes nothing.
type Recorder interface {
	Record(ctx context.Context, receipt string, ev eventbus.OutboxEvent) error
}

// WebhookHandler validates GitHub signatures and records a normalized envelope, plus typed git.* topics, in the outbox.
type WebhookHandler struct {
	secret  []byte
	events  Recorder
	tickets TicketResolver
	repos   RepoMatcher
	// refused writes a refused delivery's log line at most once a second: anyone can post here, and a flood must not
	// fill the log.
	refused logging.Occasional
}

// NewWebhookHandler wires a webhook receiver; an empty secret skips signature checks (dev only) and logs a warning.
func NewWebhookHandler(secret string, events Recorder) *WebhookHandler {
	return &WebhookHandler{secret: []byte(secret), events: events}
}

// WithTicketResolver links each PR event to the tickets its keys name; without one, a PR event links none.
func (h *WebhookHandler) WithTicketResolver(r TicketResolver) *WebhookHandler {
	h.tickets = r
	return h
}

// RepoMatcher brings the stored name of the repository a delivery names up to date, by the host's repository id, before
// anything downstream matches it by owner/name (ADR 0330).
type RepoMatcher interface {
	MatchDeliveredRepo(ctx context.Context, id int64, owner, name, formerOwner, formerName string) error
}

// WithRepoMatcher follows renames and transfers through every delivery; without one, deliveries match by name alone.
func (h *WebhookHandler) WithRepoMatcher(m RepoMatcher) *WebhookHandler {
	h.repos = m
	return h
}

// recordWait bounds recording a delivery the host has stopped waiting for.
const recordWait = time.Minute

// WholeDelivery is r for a delivery that is in and signed: a host waits some seconds and sends none again by itself, so one
// that meets a busy database is recorded all the same.
func WholeDelivery(r *http.Request) (*http.Request, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), recordWait)
	return r.WithContext(ctx), cancel
}

// maxWebhookBody is GitHub's own ceiling for a delivery.
const maxWebhookBody = 25 << 20

func (h *WebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	logger := logging.FromCtx(r.Context())
	if len(h.secret) == 0 {
		logger.Warn("webhook receiver has no secret; requests are not authenticated")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBody)
	payload, err := githubapi.ValidatePayload(r, h.secret)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		h.refused.Do(func(more int) {
			logger.Warn("webhook delivery is larger than the host sends", "limit", maxWebhookBody, "suppressed", more)
		})
		http.Error(w, "webhook delivery too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		h.refused.Do(func(more int) { logger.Warn("webhook signature validation failed", "error", err, "suppressed", more) })
		http.Error(w, "invalid webhook signature", http.StatusBadRequest)
		return
	}
	r, recorded := WholeDelivery(r)
	defer recorded()
	eventType := githubapi.WebHookType(r)
	if !json.Valid(payload) {
		logger.Warn("webhook body is not valid JSON", "event_type", eventType)
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}

	// Normalize into the envelope before dispatch, so unknown types reach the bus too; failure returns non-2xx.
	delivery := githubapi.DeliveryID(r)
	envelope := h.normalizeProviderEvent(eventType, delivery, payload)
	if err := h.matchRepo(r.Context(), envelope); err != nil {
		h.failDispatch(r.Context(), w, err)
		return
	}
	if err := h.publish(r.Context(), delivery, TopicProviderEvent, envelope); err != nil {
		h.failDispatch(r.Context(), w, err)
		return
	}

	switch eventType {
	case "pull_request", "pull_request_review", "pull_request_review_comment", "issues", "issue_comment", "push", "check_run":
		h.dispatch(r.Context(), w, eventType, delivery, payload)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

// matchRepo runs before every dispatch, so a repository event's rename and any later delivery under the new name agree.
func (h *WebhookHandler) matchRepo(ctx context.Context, ev *ProviderEvent) error {
	repo := ev.Repository
	if h.repos == nil || repo == nil {
		return nil
	}
	formerOwner, formerName := formerRepo(ev)
	if err := h.repos.MatchDeliveredRepo(ctx, repo.ID, repo.Owner, repo.Name, formerOwner, formerName); err != nil {
		return fmt.Errorf("match repository %d %s/%s: %w", repo.ID, repo.Owner, repo.Name, err)
	}
	return nil
}

// formerRepo is the owner/name a repository rename or transfer delivery says the repository had, "" for any other.
func formerRepo(ev *ProviderEvent) (string, string) {
	if ev.EventType != "repository" {
		return "", ""
	}
	type login struct {
		Login string `json:"login"`
	}
	var body struct {
		Changes struct {
			Repository struct {
				Name struct {
					From string `json:"from"`
				} `json:"name"`
			} `json:"repository"`
			Owner struct {
				From struct {
					User         login `json:"user"`
					Organization login `json:"organization"`
				} `json:"from"`
			} `json:"owner"`
		} `json:"changes"`
	}
	//nolint:errcheck // Best-effort: a delivery without changes leaves the former name to the delivered one.
	_ = json.Unmarshal(ev.Payload, &body)
	return cmp.Or(body.Changes.Owner.From.User.Login, body.Changes.Owner.From.Organization.Login, ev.Repository.Owner),
		cmp.Or(body.Changes.Repository.Name.From, ev.Repository.Name)
}

// normalizeProviderEvent builds the provider-agnostic envelope; GitHub's vocabulary stays inside this receiver.
func (h *WebhookHandler) normalizeProviderEvent(eventType, deliveryID string, body []byte) *ProviderEvent {
	var meta struct {
		Action     string         `json:"action"`
		Repository repositoryBody `json:"repository"`
	}
	//nolint:errcheck // Extraction is best-effort: a delivery missing action/repository still publishes, fields empty, rather than failing.
	_ = json.Unmarshal(body, &meta)

	var repo *RepositoryRef
	if meta.Repository.Name != "" {
		repo = &RepositoryRef{
			ID:            meta.Repository.ID,
			Name:          meta.Repository.Name,
			FullName:      meta.Repository.FullName,
			Owner:         meta.Repository.Owner.Login,
			HTMLURL:       meta.Repository.HTMLURL,
			DefaultBranch: meta.Repository.DefaultBranch,
		}
	}
	return &ProviderEvent{
		Provider:   providerGitHub,
		EventType:  eventType,
		DeliveryID: deliveryID,
		Action:     meta.Action,
		Repository: repo,
		Payload:    body,
		ReceivedAt: time.Now().UTC(),
	}
}

// repositoryBody mirrors GitHub's embedded repository object; only RepositoryRef crosses the published contract.
type repositoryBody struct {
	ID            int64               `json:"id"`
	Name          string              `json:"name"`
	FullName      string              `json:"full_name"`
	Owner         repositoryBodyOwner `json:"owner"`
	HTMLURL       string              `json:"html_url"`
	DefaultBranch string              `json:"default_branch"`
}

type repositoryBodyOwner struct {
	Login string `json:"login"`
}

// dispatch publishes the Nexul event a delivery stands for, if it stands for one.
func (h *WebhookHandler) dispatch(ctx context.Context, w http.ResponseWriter, eventType, delivery string, payload []byte) {
	parsed, err := githubapi.ParseWebHook(eventType, payload)
	if err != nil {
		logging.FromCtx(ctx).Warn("webhook payload parse failed", "error", err)
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}
	if parsed == nil { // the body is JSON null
		logging.FromCtx(ctx).Warn("webhook delivered an unexpected payload", "event_type", eventType)
		http.Error(w, "unexpected webhook payload", http.StatusBadRequest)
		return
	}
	topic, ev, ok, err := h.mapEvent(ctx, parsed)
	if err == nil && ok {
		err = h.publish(ctx, delivery, topic, ev)
	}
	if err != nil {
		h.failDispatch(ctx, w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// mapEvent is the topic and payload a parsed delivery is published as; ok is false for one nothing listens for.
func (h *WebhookHandler) mapEvent(ctx context.Context, parsed any) (topic string, ev any, ok bool, err error) {
	switch e := parsed.(type) {
	case *githubapi.PullRequestEvent:
		return h.mapPullRequest(ctx, e)
	case *githubapi.PullRequestReviewEvent:
		ev, ok = mapReviewEvent(e)
		return TopicPRReviewSubmitted, ev, ok, nil
	case *githubapi.PullRequestReviewCommentEvent:
		// An inline diff comment goes out on the same topic as a conversation comment.
		ev, ok = mapReviewCommentEvent(e)
		return TopicPRCommentCreated, ev, ok, nil
	case *githubapi.IssuesEvent:
		ev, ok = mapIssueEvent(e)
		return TopicIssue, ev, ok, nil
	case *githubapi.IssueCommentEvent:
		topic, ev, ok = mapIssueCommentEvent(e)
		return topic, ev, ok, nil
	case *githubapi.PushEvent:
		topic, ev, ok = mapPushEvent(e)
		return topic, ev, ok, nil
	case *githubapi.CheckRunEvent:
		ev, ok = mapCheckRunEvent(e)
		return TopicCheckRun, ev, ok, nil
	}
	return "", nil, false, fmt.Errorf("no event is mapped from a %T", parsed)
}

// mapPullRequest maps opened, reopened, a push, merged close, and unmerged close to a git.pr_* event with the tickets it links.
func (h *WebhookHandler) mapPullRequest(ctx context.Context, e *githubapi.PullRequestEvent) (string, any, bool, error) {
	ev, ok := mapPREvent(e)
	opened := e.GetAction() == "opened" || e.GetAction() == "reopened"
	pushed := e.GetAction() == "synchronize"
	if !ok || (!opened && !pushed && e.GetAction() != "closed") {
		return "", nil, false, nil
	}
	pr := e.GetPullRequest()
	keys := []string{}
	if linksByKey(pr) {
		keys = TicketKeys(pr.GetTitle(), pr.GetBody(), pr.GetHead().GetRef())
	}
	ids, err := h.linkedTicketIDs(ctx, ev.Owner, ev.Repo, keys)
	if err != nil {
		return "", nil, false, err
	}
	ev.PR.LinkedTicketIDs = ids
	switch {
	case opened:
		return TopicPROpened, ev, true, nil
	case pushed:
		return TopicPRSynchronized, PRSynchronizedEvent{Owner: ev.Owner, Repo: ev.Repo, PR: ev.PR, Before: e.GetBefore()}, true, nil
	case pr.GetMerged():
		return TopicPRMerged, ev, true, nil
	}
	return TopicPRClosed, ev, true, nil
}

// branchRefPrefix is the git ref prefix for branches; a tag push carries no branch and is left as envelope-only.
const branchRefPrefix = "refs/heads/"

// mapPushEvent maps a push to an existing branch to git.push, a deleted branch to git.branch_deleted.
func mapPushEvent(e *githubapi.PushEvent) (string, any, bool) {
	branch, ok := strings.CutPrefix(e.GetRef(), branchRefPrefix)
	if !ok || e.Repo == nil {
		return "", nil, false
	}
	owner, repo := e.Repo.GetOwner().GetLogin(), e.Repo.GetName()
	if e.GetDeleted() {
		return TopicBranchDeleted, BranchDeletedEvent{Owner: owner, Repo: repo, Branch: branch}, true
	}
	return TopicPush, PushEvent{
		Owner: owner, Repo: repo, Branch: branch, SHA: e.GetAfter(), Pusher: e.GetPusher().GetName(),
		Before: e.GetBefore(), DefaultBranch: e.Repo.GetDefaultBranch(),
	}, true
}

// mapCheckRunEvent maps a check run's created and completed deliveries, the two a repository webhook gets.
func mapCheckRunEvent(e *githubapi.CheckRunEvent) (CheckRunEvent, bool) {
	if e.Repo == nil || e.CheckRun == nil || (e.GetAction() != "created" && e.GetAction() != "completed") {
		return CheckRunEvent{}, false
	}
	run := e.CheckRun
	numbers := make([]int, 0, len(run.PullRequests))
	for _, pr := range run.PullRequests {
		if FromFork(pr) {
			continue
		}
		numbers = append(numbers, pr.GetNumber())
	}
	return CheckRunEvent{
		Owner: e.Repo.GetOwner().GetLogin(),
		Repo:  e.Repo.GetName(),
		Run: CheckRun{
			ID: run.GetID(), Name: run.GetName(), HeadSHA: run.GetHeadSHA(),
			Status: run.GetStatus(), Conclusion: run.GetConclusion(), URL: run.GetHTMLURL(),
		},
		PRNumbers: numbers,
	}, true
}

// ShownTitle is a pull request's title as people and agents read it: anyone titles one on a public repository, and a
// direction override or a line break in it would make it read as something else.
func ShownTitle(pr *githubapi.PullRequest) string { return fence.Line(pr.GetTitle(), limits.NameChars) }

// FromFork is whether a pull request's head lives in another repository than its base, as a fork's does.
func FromFork(pr *githubapi.PullRequest) bool {
	head, base := pr.GetHead().GetRepo(), pr.GetBase().GetRepo()
	return head.GetFork() || (head.GetID() != 0 && base.GetID() != 0 && head.GetID() != base.GetID())
}

// linksByKey is whether a pull request's keys link it to tickets: anyone may open a fork's on a public repository, so
// one counts only once someone with write standing opened or merged it, and plays never act on an outsider's code.
func linksByKey(pr *githubapi.PullRequest) bool {
	if !FromFork(pr) || pr.GetMerged() {
		return true
	}
	switch pr.GetAuthorAssociation() {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return true
	}
	return false
}

// linkedTicketIDs resolves keys to ticket ids, always a list so the event's linked_ticket_ids is [] and never null.
func (h *WebhookHandler) linkedTicketIDs(ctx context.Context, owner, repo string, keys []string) ([]string, error) {
	if h.tickets == nil || len(keys) == 0 {
		return []string{}, nil
	}
	ids, err := h.tickets.TicketIDs(ctx, owner, repo, keys)
	if err != nil {
		return nil, fmt.Errorf("resolve ticket keys of %s/%s: %w", owner, repo, err)
	}
	return append([]string{}, ids...), nil
}

// publish records the event under a receipt per delivery and topic, so a redelivered webhook writes nothing new.
func (h *WebhookHandler) publish(ctx context.Context, delivery, topic string, payload any) error {
	receipt := ""
	if delivery != "" {
		receipt = "github-webhook:" + delivery + ":" + topic
	}
	return h.events.Record(ctx, receipt, eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: payload})
}

// failDispatch answers 500, which GitHub only marks as a failed delivery in its log; it never redelivers on its own.
func (h *WebhookHandler) failDispatch(ctx context.Context, w http.ResponseWriter, err error) {
	logging.FromCtx(ctx).Error("webhook event dispatch failed", "error", err)
	http.Error(w, "event dispatch failed", http.StatusInternalServerError)
}

func mapPREvent(e *githubapi.PullRequestEvent) (PREvent, bool) {
	if e.Repo == nil || e.PullRequest == nil {
		return PREvent{}, false
	}
	return PREvent{Owner: e.Repo.GetOwner().GetLogin(), Repo: e.Repo.GetName(), PR: *PRFromGitHub(e.PullRequest)}, true
}

// PRFromGitHub is a pull request as GitHub sends it, in a delivery or an API answer; a listed one has no merged flag, only
// when it merged.
func PRFromGitHub(p *githubapi.PullRequest) *PR {
	pr := &PR{
		Number:     p.GetNumber(),
		Title:      ShownTitle(p),
		Body:       p.GetBody(),
		State:      PRState(p.GetState()),
		Merged:     p.GetMerged() || !p.GetMergedAt().IsZero(),
		HeadSHA:    p.GetHead().GetSHA(),
		BaseBranch: p.GetBase().GetRef(),
		Author:     p.GetUser().GetLogin(),
		Fork:       FromFork(p),
		UpdatedAt:  p.GetUpdatedAt().Time,
	}
	// A fork's branch lives in another repository, so it is no branch of this one.
	if !pr.Fork {
		pr.HeadBranch = p.GetHead().GetRef()
	}
	return pr
}

func mapReviewEvent(e *githubapi.PullRequestReviewEvent) (ReviewSubmittedEvent, bool) {
	if e.Repo == nil || e.PullRequest == nil || e.Review == nil {
		return ReviewSubmittedEvent{}, false
	}
	if e.GetAction() != "submitted" {
		return ReviewSubmittedEvent{}, false
	}
	return ReviewSubmittedEvent{
		Owner: e.Repo.GetOwner().GetLogin(),
		Repo:  e.Repo.GetName(),
		PR: ReviewRef{
			Number:            e.GetPullRequest().GetNumber(),
			State:             e.Review.GetState(),
			Reviewer:          e.Review.GetUser().GetLogin(),
			ReviewID:          e.Review.GetID(),
			Body:              e.Review.GetBody(),
			CommitID:          e.Review.GetCommitID(),
			Bot:               e.Review.GetUser().GetType() == "Bot",
			AuthorAssociation: e.Review.GetAuthorAssociation(),
			Fork:              FromFork(e.PullRequest),
		},
	}, true
}

// issueActions are the issues actions git.issue carries; the rest (pinned, milestoned, locked and so on) are envelope-only.
var issueActions = map[string]bool{
	"opened": true, "edited": true, "closed": true, "reopened": true, "labeled": true, "unlabeled": true,
	"assigned": true, "unassigned": true, "deleted": true, "transferred": true,
}

// mapIssueEvent skips a pull request: GitHub sends its lifecycle on pull_request.
func mapIssueEvent(e *githubapi.IssuesEvent) (IssueEvent, bool) {
	if e.Repo == nil || e.Issue == nil || e.Issue.IsPullRequest() || !issueActions[e.GetAction()] {
		return IssueEvent{}, false
	}
	return IssueEvent{
		Owner:  e.Repo.GetOwner().GetLogin(),
		Repo:   e.Repo.GetName(),
		Action: e.GetAction(),
		Issue:  IssueFromGitHub(e.Issue),
		Sender: senderOf(e.Sender),
	}, true
}

// mapIssueCommentEvent keeps a pull request's comment exactly as git.pr_comment always carried it, whatever the action.
func mapIssueCommentEvent(e *githubapi.IssueCommentEvent) (string, any, bool) {
	if e.Repo == nil || e.Issue == nil || e.Comment == nil {
		return "", nil, false
	}
	owner, repo := e.Repo.GetOwner().GetLogin(), e.Repo.GetName()
	if e.Issue.IsPullRequest() {
		return TopicPRCommentCreated, PRCommentEvent{
			Owner:   owner,
			Repo:    repo,
			PR:      PRCommentRef{Number: e.Issue.GetNumber()},
			Comment: CommentRef{Body: e.Comment.GetBody(), Author: e.Comment.GetUser().GetLogin()},
		}, true
	}
	if a := e.GetAction(); a != "created" && a != "edited" && a != "deleted" {
		return "", nil, false
	}
	return TopicIssueComment, IssueCommentEvent{
		Owner:       owner,
		Repo:        repo,
		IssueNumber: e.Issue.GetNumber(),
		Action:      e.GetAction(),
		Comment:     IssueCommentFromGitHub(e.Comment),
		Sender:      senderOf(e.Sender),
	}, true
}

// IssueFromGitHub converts GitHub's issue; its lists are never nil, so the payload always carries [].
func IssueFromGitHub(i *githubapi.Issue) Issue {
	labels := make([]string, 0, len(i.Labels))
	for _, l := range i.Labels {
		labels = append(labels, l.GetName())
	}
	assignees := make([]string, 0, len(i.Assignees))
	for _, a := range i.Assignees {
		assignees = append(assignees, a.GetLogin())
	}
	return Issue{
		ID:          i.GetID(),
		Number:      i.GetNumber(),
		Title:       i.GetTitle(),
		Body:        i.GetBody(),
		State:       i.GetState(),
		StateReason: i.GetStateReason(),
		Labels:      labels,
		Assignees:   assignees,
		Author:      i.GetUser().GetLogin(),
		HTMLURL:     i.GetHTMLURL(),
		UpdatedAt:   i.GetUpdatedAt().Time,
		Comments:    i.GetComments(),
		ClosedAt:    i.GetClosedAt().Time,
		ClosedBy:    i.GetClosedBy().GetLogin(),
	}
}

// IssueCommentFromGitHub converts GitHub's issue comment.
func IssueCommentFromGitHub(c *githubapi.IssueComment) IssueComment {
	return IssueComment{
		ID:              c.GetID(),
		Body:            c.GetBody(),
		Author:          c.GetUser().GetLogin(),
		AuthorAvatarURL: c.GetUser().GetAvatarURL(),
		HTMLURL:         c.GetHTMLURL(),
		CreatedAt:       c.GetCreatedAt().Time,
		UpdatedAt:       c.GetUpdatedAt().Time,
	}
}

func senderOf(u *githubapi.User) Sender {
	return Sender{Login: u.GetLogin(), Type: u.GetType()}
}

func mapReviewCommentEvent(e *githubapi.PullRequestReviewCommentEvent) (PRCommentEvent, bool) {
	if e.Repo == nil || e.PullRequest == nil || e.Comment == nil {
		return PRCommentEvent{}, false
	}
	return PRCommentEvent{
		Owner:   e.Repo.GetOwner().GetLogin(),
		Repo:    e.Repo.GetName(),
		PR:      PRCommentRef{Number: e.PullRequest.GetNumber()},
		Comment: CommentRef{Body: e.Comment.GetBody(), Author: e.Comment.GetUser().GetLogin()},
	}, true
}
