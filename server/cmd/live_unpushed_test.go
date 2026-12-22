package main

import (
	"slices"
	"testing"

	"github.com/otal-labs/nexul/internal/eventcatalog"
)

const (
	forAutomations = "nothing on screen shows it by itself; automations and webhooks follow it"
	byGitProvider  = "a git host's event, which the domains that show it answer with frames of their own"
	byPlayRun      = "the run's play.run frame says it"
	byEvidence     = "ticket.evidence_changed says it"
	routeGap       = "a gap of the routes that publish it, in testdata/live_writes.txt"
	retired        = "no longer published; the topic stays in the contract"
)

// unpushedTopics are the published topics no open client receives, each with why. What a writing route leaves old on an
// open page is that route's gap in testdata/live_writes.txt; a reason here names the frame that says it instead, or why
// no page needs one.
var unpushedTopics = map[string]string{
	"access_review.due":              "becomes a notification, whose notification.created is pushed",
	"chat.bot_message.posted":        "published beside the chat.message.created that open clients follow",
	"computer.move_requested":        "a one-time notice to the owner, whose notification.created is pushed",
	"computer.placement_changed":     "wakes the run queue; the runs it moves send play.queue_updated",
	"computer.tunnel_created":        retired,
	"computer.tunnel_status_changed": retired,
	"deploy.cancel_requested":        "an order to the runner, whose answer is pushed as the deploy's status",
	"deploy.log":                     "stored in batches and pushed as deploy.updated",
	"deploy.requested":               "an order to the runner; POST /api/deploys keeps the gap",
	"deploy.retried":                 forAutomations,
	"doc.settled":                    "starts plays once edits stop; the edits were pushed as doc.updated",
	"due_date.reminder_due":          "becomes a notification, whose notification.created is pushed",
	"git.branch_deleted":             byGitProvider,
	"git.check_run":                  byGitProvider,
	"git.issue":                      byGitProvider,
	"git.issue_comment":              byGitProvider,
	"git.pr_closed":                  byGitProvider,
	"git.pr_comment":                 byGitProvider,
	"git.pr_merged":                  byGitProvider,
	"git.pr_opened":                  byGitProvider,
	"git.pr_review_submitted":        byGitProvider,
	"git.provider_event":             byGitProvider,
	"git.push":                       byGitProvider,
	"github_link.changed":            routeGap,
	"identity.unlinked":              routeGap,
	"instance.upgrade_requested":     "an order to the runner, whose progress is pushed as instance.upgrade_changed",
	"interview_template.updated":     routeGap,
	"mail.dropped":                   "a count on the Mail card, read with the page; the managers get a notification.created",
	"mail.failed":                    forAutomations,
	"mail.sent":                      forAutomations,
	"meeting.reminder_due":           "becomes a notification, whose notification.created is pushed",
	"notification.push_requested":    "an order to the phone push sender; the inbox follows notification.created",
	"passkey.added":                  routeGap,
	"passkey.removed":                routeGap,
	"play.run_finished":              byPlayRun,
	"play.run_resumed":               byPlayRun,
	"play.run_started":               byPlayRun,
	"play.run_steered":               byPlayRun,
	"play.run_waiting":               byPlayRun,
	"review.checks_changed":          byEvidence,
	"review.status_changed":          byEvidence,
	"runner.facts_reported":          "a personal runner's report for pairing, pushed as computer.facts_changed",
	"runner.heartbeat":               "every runner's beat; only a runner going or coming is pushed",
	"secret_manager.token_rejected":  "becomes a notification, whose notification.created is pushed",
	"ticket.review_posted":           "the comment lands on the pull request, not on a page here",
	"ticket.test_classified":         byEvidence,
	"ticket.test_failed":             byEvidence,
	"ticket.test_flaky_marked":       byEvidence,
	"ticket.test_passed":             byEvidence,
	"ticket.test_regressed":          byEvidence,
	"ticket.unblocked":               "starts plays; the blocker's own change is pushed",
	"topology.updated":               "one workspace's canvas is pushed as the topology frame",
	"voice.huddle.ended":             "pushed as voice.occupancy_changed",
	"voice.huddle.started":           "pushed as voice.occupancy_changed",
}

// TestLiveRules_EveryPublishedTopicIsPushedOrSaysWhyNot covers what the routes' ledger can't: an event a
// background loop, a runner or a git host publishes, which no route names. One that reaches no open client says why.
func TestLiveRules_EveryPublishedTopicIsPushedOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	published := eventcatalog.AllTopics()
	for _, topic := range published {
		_, pushed := liveRules[topic]
		pushed = pushed || slices.Contains(directLiveTopics, topic)
		reason, listed := unpushedTopics[topic]
		if !pushed && reason == "" {
			t.Errorf("%s is published and reaches no open client: give it a rule in live_audience.go and a follower, or say in unpushedTopics why no page needs it", topic)
		}
		if pushed && listed {
			t.Errorf("%s is pushed now; take it off unpushedTopics", topic)
		}
	}
	for topic := range unpushedTopics {
		if !slices.Contains(published, topic) {
			t.Errorf("%s is no longer published; take it off unpushedTopics", topic)
		}
	}
}
