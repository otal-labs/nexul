package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// automationAudience holds an event to what an automation's creator may read of its subject (ADR 0095): the rule an open
// client's frame of that event takes, or, for an event no client is sent, one of automationRules.
type automationAudience struct {
	live  liveAudience
	repos codereview.Gate
}

// Shown implements automations.EventAudience. An event a frame would carry in two versions, such as a doc comment with
// and without the text it quotes, is delivered in the one its creator is shown.
// What an automation or integration is sent follows its scopes too: the permission the event takes, and the reads of what
// people wrote. One from before ADR 0599 is sent what its creator may read.
func (a automationAudience) Shown(ctx context.Context, creatorID string, scopes []string, ev automations.LogEvent) ([]byte, bool, error) {
	if slices.Contains(scopes, identity.ScopesAsBefore) {
		return a.shownTo(identity.WithActor(ctx, identity.Actor{ID: creatorID}), ev)
	}
	if eventcatalog.Lacks(ev.Topic, scopes) != "" {
		return nil, false, nil
	}
	return a.shownTo(identity.WithActor(ctx, identity.Actor{ID: creatorID, Scopes: eventcatalog.HeldForEvents(scopes)}), ev)
}

// shownTo is Shown for the person on ctx, held to whatever their token is held to.
func (a automationAudience) shownTo(ctx context.Context, ev automations.LogEvent) ([]byte, bool, error) {
	ctx, unread := permissions.WithUnread(ctx)
	shown, ok := a.shown(ctx, ev)
	if err := unread(); err != nil || !ok {
		return nil, false, err
	}
	return shown, true, nil
}

func (a automationAudience) shown(ctx context.Context, ev automations.LogEvent) ([]byte, bool) {
	// What the event is about is gone, and with it the rules on it, so only the people it names could read it.
	if ev.Audience != nil {
		return ev.Payload, slices.Contains(ev.Audience, identity.ActorID(ctx))
	}
	if rule, ok := automationRules[ev.Topic]; ok {
		return ev.Payload, rule(a, ev.Payload)(ctx)
	}
	for _, frame := range liveFrames(eventbus.Event{Topic: ev.Topic, Payload: ev.Payload}) {
		if !a.live.frame(ev.Topic, frame)(ctx) {
			continue
		}
		if raw, ok := frame.(json.RawMessage); ok {
			return raw, true
		}
		shown, err := json.Marshal(frame)
		return shown, err == nil
	}
	return nil, false
}

// integrationAudience sends an integration what an automation of its installer's would be sent (ADR 0043).
type integrationAudience struct{ of automationAudience }

// Shown implements integrations.Audience. A meeting shows only to the people in it, so its events leave with neither (ADR 0168).
func (a integrationAudience) Shown(ctx context.Context, installerID string, scopes []string, ev eventbus.Event) (json.RawMessage, bool, error) {
	if eventbus.MembersOnly(ev.Payload) || strings.HasPrefix(ev.Topic, "meeting.") {
		return nil, false, nil
	}
	return a.of.Shown(ctx, installerID, scopes, automations.LogEvent{Topic: ev.Topic, Payload: ev.Payload, Audience: ev.Audience})
}

func automationAudienceOf(svc *coreServices, store *storage.Store) automationAudience {
	return automationAudience{liveAudienceOf(svc), projectEntityGate{access: svc.accessSvc, projects: store.Projects, tickets: store.Tickets}}
}

// newAutomationDryRuns wires the dry runs: the event an automation is run on is one it hears and its caller is shown the same of.
func newAutomationDryRuns(svc *coreServices, store *storage.Store) *automations.DryRunService {
	audience := automationAudienceOf(svc, store)
	return automations.NewDryRunService(automations.DryRunDeps{
		Automations: svc.automationsSvc,
		Versions:    store.AutomationVersions,
		Events:      store.AutomationEventLog,
		Scope:       automationScope{lookup: store.EventWorkspaces},
		Audience:    audience,
		CallerShown: audience.shownTo,
		Topics:      eventcatalog.AllTopics(),
	})
}

// payloadReader shows of a stored event, one that failed or was sent to an integration, what an automation of the
// caller's would be sent of it. What is for its members only is shown to nobody.
func payloadReader(svc *coreServices, store *storage.Store) eventbus.PayloadReader {
	audience := automationAudienceOf(svc, store)
	return func(ctx context.Context) eventbus.PayloadRead {
		ctx = access.WithMemo(ctx, svc.accessSvc.NewMemo())
		return func(topic string, payload json.RawMessage) (json.RawMessage, bool, error) {
			if eventbus.MembersOnly(payload) {
				return nil, false, nil
			}
			return audience.shownTo(ctx, automations.LogEvent{Topic: topic, Payload: payload})
		}
	}
}

// automationRule is a liveRule for an event no open client is sent.
type automationRule func(a automationAudience, raw json.RawMessage) liveCheck

func asLive(rule liveRule) automationRule {
	return func(a automationAudience, raw json.RawMessage) liveCheck { return rule(a.live, raw) }
}

var (
	ownEvent      = asLive(ownFrame)
	instanceEvent = asLive(anywhere(permissions.InstanceRead))
	ticketEvent   = asLive(ticketFrame)
	ticketIDEvent = asLive(ticketIDFrame)
	runEvent      = asLive(playRunFrame)
	deployEvent   = asLive(deployFrame)
	huddleEvent   = asLive(conversationFrame)
)

// automationRules names who reads the subject of each event that has no live rule: a topic in neither map reaches no
// automation a person made.
var automationRules = map[string]automationRule{
	chat.TopicBotMessagePosted:        huddleEvent,
	"voice.huddle.started":            huddleEvent,
	"voice.huddle.ended":              huddleEvent,
	"computer.move_requested":         ownEvent,
	"computer.tunnel_created":         ownEvent,
	"computer.tunnel_status_changed":  ownEvent,
	"runner.facts_reported":           ownEvent,
	"notification.push_requested":     ownNoticesEvent,
	deploy.TopicDeployRequested:       deployEvent,
	deploy.TopicDeployRetried:         deployEvent,
	deploy.TopicDeployCancelRequested: deployEvent,
	deploy.TopicDeployLog:             deployEvent,
	"doc.settled":                     asLive(docFrame),
	"ticket.test_passed":              ticketEvent,
	"ticket.test_failed":              ticketEvent,
	"ticket.test_regressed":           ticketEvent,
	"ticket.test_classified":          ticketEvent,
	"ticket.test_flaky_marked":        asLive(projectTicketsFrame),
	"ticket.unblocked":                ticketIDEvent,
	"due_date.reminder_due":           ticketIDEvent,
	"ticket.review_posted":            asLive(reviewedTicketFrame),
	"play.run_started":                runEvent,
	"play.run_waiting":                runEvent,
	"play.run_finished":               runEvent,
	"play.run_resumed":                runEvent,
	"play.run_steered":                runEvent,
	"topology.updated":                asLive(topologyCanvasFrame),
	"mail.dropped":                    asLive(mailAddressFrame),
	"mail.sent":                       instanceEvent,
	"mail.failed":                     asLive(failedMailFrame),
	"runner.heartbeat":                instanceEvent,
	"instance.upgrade_requested":      instanceEvent,
	"access_review.due":               instanceEvent,
	"secret_manager.token_rejected":   instanceEvent,
	"git.pr_opened":                   repoEvent,
	"git.pr_merged":                   repoEvent,
	"git.pr_closed":                   repoEvent,
	"git.pr_synchronized":             repoEvent,
	"git.pr_comment":                  repoEvent,
	"git.pr_review_submitted":         repoEvent,
	"git.push":                        repoEvent,
	"git.branch_deleted":              repoEvent,
	"git.issue":                       repoEvent,
	"git.issue_comment":               repoEvent,
	"git.check_run":                   repoEvent,
	"git.provider_event":              providerEvent,
	"review.status_changed":           reviewEvent,
	"review.checks_changed":           reviewEvent,
}

// failedMailFrame reaches the person mailed and whoever reads accounts: it says whose mail failed.
var failedMailFrame = perPerson(func(ctx context.Context, a liveAudience, p userPayload) bool {
	return p.UserID != "" && p.UserID == identity.ActorID(ctx) || passes(ctx, a.access.RequireAnywhere(ctx, permissions.AccountsRead))
})

// ownNoticesEvent reaches a creator every one of whose notices it is: the event carries what each of them says.
func ownNoticesEvent(_ automationAudience, raw json.RawMessage) liveCheck {
	var p struct {
		Notifications []userPayload `json:"notifications"`
	}
	if !decode(raw, &p) || len(p.Notifications) == 0 {
		return never
	}
	return func(ctx context.Context) bool {
		for _, n := range p.Notifications {
			if n.UserID != identity.ActorID(ctx) {
				return false
			}
		}
		return true
	}
}

// reviewedTicketFrame reads the ticket a pull request's review comment was posted for.
var reviewedTicketFrame = prepared(func(a liveAudience, p struct {
	Review struct {
		TicketID string `json:"ticket_id"`
	} `json:"review"`
}) liveCheck {
	return readsTicket(a, p.Review.TicketID)
})

func (a automationAudience) readsRepo(owner, name string, action permissions.Action) liveCheck {
	return func(ctx context.Context) bool {
		return owner != "" && name != "" && passes(ctx, a.repos.RequireRepo(ctx, owner, name, action))
	}
}

func repoEvent(a automationAudience, raw json.RawMessage) liveCheck {
	var p struct {
		Owner string `json:"owner"`
		Repo  string `json:"repo"`
	}
	if !decode(raw, &p) {
		return never
	}
	return a.readsRepo(p.Owner, p.Repo, permissions.ReposRead)
}

func providerEvent(a automationAudience, raw json.RawMessage) liveCheck {
	var p struct {
		Repository struct {
			Owner string `json:"owner"`
			Name  string `json:"name"`
		} `json:"repository"`
	}
	if !decode(raw, &p) {
		return never
	}
	return a.readsRepo(p.Repository.Owner, p.Repository.Name, permissions.ReposRead)
}

func reviewEvent(a automationAudience, raw json.RawMessage) liveCheck {
	var p struct {
		Repo string `json:"repo"`
	}
	if !decode(raw, &p) {
		return never
	}
	owner, name, _ := strings.Cut(p.Repo, "/")
	return a.readsRepo(owner, name, permissions.ReviewsRead)
}
