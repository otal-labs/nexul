package gitea

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// Hosts opens an attached repository and its host once a delivery about it is recorded.
type Hosts interface {
	gitprovider.RepoMatcher
	// Open is the attachment of the repository with id on the host keyed key and the host's client, ErrNotFound when it was
	// detached or its host disconnected meanwhile.
	Open(ctx context.Context, key string, id int64) (Attachment, *Client, error)
}

// Translator turns a recorded delivery into the events GitHub's become. What a delivery says by itself goes out at once;
// the rest waits in its host's own queue, which Run works through, so a host that stalls holds up no other.
type Translator struct {
	hosts   Hosts
	events  gitprovider.Recorder
	tickets gitprovider.TicketResolver
	checks  HeadChecks
	queue   gitprovider.HostQueue
	now     func() time.Time
}

// HeadChecks keeps what a pull request's checks are.
type HeadChecks interface {
	// SetHeadChecks replaces a pull request's checks with runs, all there are on its head sha as the host was asked at seen;
	// an answer from before the one kept changes nothing.
	SetHeadChecks(ctx context.Context, repo string, number int, sha string, seen time.Time, runs []gitprovider.CheckRun) error
}

// NewTranslator wires the translator; tickets links a pull request to the tickets its keys name.
func NewTranslator(hosts Hosts, events gitprovider.Recorder, tickets gitprovider.TicketResolver, checks HeadChecks, queue gitprovider.HostQueue) *Translator {
	return &Translator{hosts: hosts, events: events, tickets: tickets, checks: checks, queue: queue, now: time.Now}
}

// outEvent is one event a delivery stands for; its receipt is set for one another delivery may bring too.
type outEvent struct {
	topic   string
	payload any
	receipt string
}

// Handle is registered on git.provider_event, whose GitHub deliveries their own receiver has already read. It asks no
// host: a delivery that needs its host's word is queued.
func (t *Translator) Handle(ctx context.Context, ev eventbus.Event) error {
	d, ok, err := readRecorded(ev.Payload)
	if err != nil || !ok {
		return err
	}
	at, _, err := t.hosts.Open(ctx, d.key, d.repoID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return apperrors.Retryable(err)
	}
	waits := asksHost[d.event] || !d.names(at)
	if !waits && (d.event == "push" || d.event == "delete") {
		// After a rename a push from before it may still wait, and going out last it would deploy the older commit.
		if waits, err = t.queue.BranchWaits(ctx, d.key, d.repoID); err != nil {
			return apperrors.Retryable(err)
		}
	}
	if waits {
		return t.queue.Add(ctx, gitprovider.HostDelivery{EventID: ev.ID, Host: d.key, RepoID: d.repoID, NextAttempt: t.now()})
	}
	return t.record(ctx, nil, at, d)
}

// asksHost names the deliveries that say too little by themselves.
var asksHost = map[string]bool{
	"pull_request": true, "pull_request_sync": true, "pull_request_approved": true, "pull_request_rejected": true, "pull_request_comment": true,
	"status": true, "action_run_failure": true, "action_run_recover": true, "action_run_success": true,
}

// recorded is a delivery as the receiver recorded it.
type recorded struct {
	delivery
	key     string
	repoID  int64
	event   string
	receipt string
}

// readRecorded reads a git.provider_event, false for one of another provider.
func readRecorded(payload []byte) (recorded, bool, error) {
	var env gitprovider.ProviderEvent
	if err := json.Unmarshal(payload, &env); err != nil {
		return recorded{}, false, apperrors.Fatal(fmt.Errorf("read %s: %w", gitprovider.TopicProviderEvent, err))
	}
	if env.Provider != repohost.Connector || env.Repository == nil {
		return recorded{}, false, nil
	}
	d, err := parseDelivery(env.Payload)
	if err != nil {
		return recorded{}, false, apperrors.Fatal(fmt.Errorf("read a %s delivery: %w", env.EventType, err))
	}
	_, key := repohost.Split(env.Repository.Owner)
	return recorded{delivery: d, key: key, repoID: env.Repository.ID, event: env.EventType, receipt: receiptOf(key, env.Repository.ID, env.EventType, env.Payload)}, true, nil
}

// names reports whether the delivery calls its repository what it is stored as.
func (d recorded) names(at Attachment) bool {
	return repohost.Join(d.Repository.Owner.Login, d.key) == at.Owner && d.Repository.Name == at.Name
}

// ask turns a queued delivery into its events with its host's answers.
func (t *Translator) ask(ctx context.Context, payload []byte) error {
	d, ok, err := readRecorded(payload)
	if err != nil || !ok {
		return err
	}
	at, host, err := t.open(ctx, d)
	if errors.Is(err, errDetached) {
		return nil
	}
	if err != nil {
		return err
	}
	return t.record(ctx, host, at, d)
}

// record publishes what d stands for, each event once however often it is read.
func (t *Translator) record(ctx context.Context, host *Client, at Attachment, d recorded) error {
	events, err := t.eventsOf(ctx, host, d.event, at.Owner, at.Name, d.delivery)
	if err != nil {
		return err
	}
	for _, ev := range events {
		receipt := cmp.Or(ev.receipt, d.receipt) + ev.topic
		if err := t.events.Record(ctx, receipt, eventbus.OutboxEvent{ID: ids.New(), Topic: ev.topic, Payload: ev.payload}); err != nil {
			return err
		}
	}
	return nil
}

// eventsOf is what a delivery stands for in Nexul's own words, nothing for one nothing listens for.
func (t *Translator) eventsOf(ctx context.Context, host *Client, event, owner, repo string, d delivery) ([]outEvent, error) {
	switch event {
	case "pull_request", "pull_request_sync":
		return t.pullRequest(ctx, host, owner, repo, d)
	case "pull_request_approved", "pull_request_rejected", "pull_request_comment":
		return t.review(ctx, host, event, owner, repo, d)
	case "issue_comment":
		return comment(owner, repo, d), nil
	case "status":
		return t.commitChecks(ctx, host, owner, repo, d.SHA)
	case "action_run_failure", "action_run_recover", "action_run_success":
		return t.commitChecks(ctx, host, owner, repo, d.Run.CommitSHA)
	}
	topic, payload := mapEvent(event, owner, repo, d)
	if topic == "" {
		return nil, nil
	}
	return []outEvent{{topic: topic, payload: payload}}, nil
}

// errDetached is a delivery whose repository was detached or its host disconnected meanwhile, which is not the host's own 404.
var errDetached = errors.New("the repository is no longer attached")

// open is the repository under its stored name. A delivery with another name may be a rename, or somebody who reads one
// repository's secret on the host naming another, so the host is asked what the id is called now and only it is followed.
func (t *Translator) open(ctx context.Context, d recorded) (Attachment, *Client, error) {
	at, host, err := t.attached(ctx, d)
	if err != nil || d.names(at) {
		return at, host, err
	}
	now, err := host.repoByID(ctx, d.repoID)
	if err != nil {
		return at, nil, err
	}
	if now.Owner == at.Owner && now.Name == at.Name {
		return at, host, nil
	}
	if err := t.hosts.MatchDeliveredRepo(ctx, d.repoID, now.Owner, now.Name, "", ""); err != nil {
		return at, nil, err
	}
	// The new name may be attached on its own as well, and then this one keeps the name it had.
	return t.attached(ctx, d)
}

func (t *Translator) attached(ctx context.Context, d recorded) (Attachment, *Client, error) {
	at, host, err := t.hosts.Open(ctx, d.key, d.repoID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return at, nil, errDetached
	}
	return at, host, err
}

// pullRequest maps opened, reopened, merged and closed, as GitHub's, and brings the checks a head already has: one that ended
// before its pull request was opened belonged to none.
func (t *Translator) pullRequest(ctx context.Context, host *Client, owner, repo string, d delivery) ([]outEvent, error) {
	if d.PullRequest == nil {
		return nil, nil
	}
	pr := *toPR(*d.PullRequest)
	if d.Action == "synchronized" {
		return t.pushed(ctx, host, owner, repo, pr.Number, d.PullRequest.Head.Ref)
	}
	opened := d.Action == "opened" || d.Action == "reopened"
	if !opened && d.Action != "closed" {
		return nil, nil
	}
	linked, err := t.linkedTickets(ctx, host, owner, repo, pr, d.PullRequest.Head.Ref)
	if err != nil {
		return nil, err
	}
	pr.LinkedTicketIDs = linked
	ev := gitprovider.PREvent{Owner: owner, Repo: repo, PR: pr}
	switch {
	case opened:
		found, err := t.headChecks(ctx, host, owner, repo, pr.Number)
		return append([]outEvent{{topic: gitprovider.TopicPROpened, payload: ev}}, found...), err
	case pr.Merged:
		return []outEvent{{topic: gitprovider.TopicPRMerged, payload: ev}}, nil
	}
	return []outEvent{{topic: gitprovider.TopicPRClosed, payload: ev}}, nil
}

// pushed names the head a push left an open pull request at, as the host names it now: the delivery may be an old one.
func (t *Translator) pushed(ctx context.Context, host *Client, owner, repo string, number int, headRef string) ([]outEvent, error) {
	seen := t.now()
	pr, err := host.GetPR(ctx, owner, repo, number)
	if err != nil || pr.State != gitprovider.PRStateOpen {
		return nil, err
	}
	if pr.LinkedTicketIDs, err = t.linkedTickets(ctx, host, owner, repo, *pr, headRef); err != nil {
		return nil, err
	}
	found, err := t.checksOf(ctx, host, owner, repo, pr, seen)
	ev := gitprovider.PRSynchronizedEvent{Owner: owner, Repo: repo, PR: *pr}
	return append([]outEvent{{topic: gitprovider.TopicPRSynchronized, payload: ev}}, found...), err
}

// linkedTickets resolves the keys a pull request names, always a list. Anyone may open one from a fork, so its keys count
// only once it is merged or its author may push to the repository.
func (t *Translator) linkedTickets(ctx context.Context, host *Client, owner, repo string, pr gitprovider.PR, headRef string) ([]string, error) {
	keys := gitprovider.TicketKeys(pr.Title, pr.Body, headRef)
	if t.tickets == nil || len(keys) == 0 {
		return []string{}, nil
	}
	if pr.Fork && !pr.Merged {
		trusted, err := host.MayWrite(ctx, owner, repo, pr.Author)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return nil, err
		}
		if !trusted {
			return []string{}, nil
		}
	}
	found, err := t.tickets.TicketIDs(ctx, owner, repo, keys)
	return append([]string{}, found...), err
}

// commitChecks reads the checks of a commit the open pull requests it heads take.
func (t *Translator) commitChecks(ctx context.Context, host *Client, owner, repo, sha string) ([]outEvent, error) {
	if sha == "" {
		return nil, nil
	}
	seen := t.now()
	numbers, err := host.OpenPRsAt(ctx, owner, repo, sha)
	if err != nil || len(numbers) == 0 {
		return nil, err
	}
	return t.setChecks(ctx, host, owner, repo, sha, seen, numbers)
}

// headChecks reads the checks of an open pull request's head as the host names it now: the delivery may be an old one.
func (t *Translator) headChecks(ctx context.Context, host *Client, owner, repo string, number int) ([]outEvent, error) {
	seen := t.now()
	pr, err := host.GetPR(ctx, owner, repo, number)
	if err != nil || pr.State != gitprovider.PRStateOpen {
		return nil, err
	}
	return t.checksOf(ctx, host, owner, repo, pr, seen)
}

// checksOf reads the checks of an open pull request's head as the host named it at seen. A fork's count for nothing, but
// its head still moves.
func (t *Translator) checksOf(ctx context.Context, host *Client, owner, repo string, pr *gitprovider.PR, seen time.Time) ([]outEvent, error) {
	if pr.Fork {
		return nil, t.checks.SetHeadChecks(ctx, owner+"/"+repo, pr.Number, pr.HeadSHA, seen, nil)
	}
	return t.setChecks(ctx, host, owner, repo, pr.HeadSHA, seen, []int{pr.Number})
}

// setChecks keeps every check on sha, none included, as those of the pull requests it heads, and names each to whoever
// listens, once however many deliveries bring it.
func (t *Translator) setChecks(ctx context.Context, host *Client, owner, repo, sha string, seen time.Time, numbers []int) ([]outEvent, error) {
	runs, err := host.Statuses(ctx, owner, repo, sha)
	if err != nil {
		return nil, err
	}
	for _, number := range numbers {
		if err := t.checks.SetHeadChecks(ctx, owner+"/"+repo, number, sha, seen, runs); err != nil {
			return nil, err
		}
	}
	out := make([]outEvent, 0, len(runs))
	for _, run := range runs {
		out = append(out, outEvent{
			topic: gitprovider.TopicCheckRun, payload: gitprovider.CheckRunEvent{Owner: owner, Repo: repo, Run: run, PRNumbers: numbers},
			receipt: "git-status:" + owner + "/" + repo + "@" + sha + ":" + strconv.FormatInt(run.ID, 10) + ":",
		})
	}
	return out, nil
}

// reviewStates are GitHub's words for the outcomes these hosts name in the event itself.
var reviewStates = map[string]string{"pull_request_approved": "approved", "pull_request_rejected": "changes_requested", "pull_request_comment": "commented"}

// review maps a submitted review. Its delivery says neither the review's id and commit nor whether its author may push; an
// author the host can't answer for has no standing, and their review starts nothing.
func (t *Translator) review(ctx context.Context, host *Client, event, owner, repo string, d delivery) ([]outEvent, error) {
	if d.PullRequest == nil || d.Action != "reviewed" {
		return nil, nil
	}
	pr := toPR(*d.PullRequest)
	ref := gitprovider.ReviewRef{
		Number: pr.Number, State: reviewStates[event], Reviewer: d.Sender.Login, Body: d.Review.Content, CommitID: pr.HeadSHA, AuthorAssociation: "NONE", Fork: pr.Fork,
	}
	if err := standing(ctx, host, owner, repo, &ref); err != nil {
		return nil, err
	}
	// Forgejo sends no word of a commit status, so a review brings the head's checks up to date as well.
	found, err := t.headChecks(ctx, host, owner, repo, pr.Number)
	return append([]outEvent{{topic: gitprovider.TopicPRReviewSubmitted, payload: gitprovider.ReviewSubmittedEvent{Owner: owner, Repo: repo, PR: ref}}}, found...), err
}

// standing asks the host for a changes-requested review's id and commit and whether its author may push, the one outcome
// that starts a play.
func standing(ctx context.Context, host *Client, owner, repo string, ref *gitprovider.ReviewRef) error {
	if ref.State != "changes_requested" {
		return nil
	}
	found, ok, err := host.latestReview(ctx, owner, repo, ref.Number, ref.Reviewer)
	if err != nil {
		return err
	}
	if ok {
		ref.ReviewID, ref.CommitID = found.ID, found.CommitID
	}
	trusted, err := host.MayWrite(ctx, owner, repo, ref.Reviewer)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return err
	}
	if trusted {
		ref.AuthorAssociation = "COLLABORATOR"
	}
	return nil
}

// comment maps a comment in a pull request's conversation; an issue's is not Nexul's, which syncs no issues from here.
func comment(owner, repo string, d delivery) []outEvent {
	if !d.IsPull {
		return nil
	}
	return []outEvent{{topic: gitprovider.TopicPRCommentCreated, payload: gitprovider.PRCommentEvent{
		Owner: owner, Repo: repo, PR: gitprovider.PRCommentRef{Number: d.Issue.Number},
		Comment: gitprovider.CommentRef{Body: d.Comment.Body, Author: d.Comment.User.Login},
	}}}
}

// mapEvent is the topic and payload a delivery stands for, "" for one nothing listens for.
func mapEvent(event, owner, repo string, d delivery) (string, any) {
	switch event {
	case "push":
		branch, ok := strings.CutPrefix(d.Ref, "refs/heads/")
		// A push that leaves nothing behind is a deletion, which "delete" says.
		if !ok || strings.Trim(d.After, "0") == "" {
			return "", nil
		}
		return gitprovider.TopicPush, gitprovider.PushEvent{
			Owner: owner, Repo: repo, Branch: branch, SHA: d.After, Pusher: d.Pusher.Login, Before: d.Before, DefaultBranch: d.Repository.DefaultBranch,
		}
	case "delete":
		if d.RefType != "branch" {
			return "", nil
		}
		return gitprovider.TopicBranchDeleted, gitprovider.BranchDeletedEvent{Owner: owner, Repo: repo, Branch: strings.TrimPrefix(d.Ref, "refs/heads/")}
	}
	return "", nil
}
