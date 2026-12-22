package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// stackRules are the rules one stack passes or fails by its own settings. Backups cover every stack at once and are
// instance:read's to know, so no event and no campaign names them.
var stackRules = slices.DeleteFunc(slices.Clone(ScorecardRules), func(r ScorecardRule) bool { return r == RuleBackups })

// ScorecardScope picks the base stacks to look at again; the zero value is every one in a project.
type ScorecardScope struct{ StackID, ProjectID, DocID string }

// SeenScorecard is a stack and what its scorecard failed at its last look; Known is false before the first one.
type SeenScorecard struct {
	StackID     string
	StackName   string
	ProjectID   string
	WorkspaceID string
	Failing     []ScorecardRule
	Known       bool
}

// Campaign files one ticket per stack failing a rule in a project while it is on (ADR 0356).
type Campaign struct {
	Rule    ScorecardRule `json:"rule"`
	PlayID  string        `json:"play_id"`
	Play    string        `json:"play"`
	Enabled bool          `json:"enabled"`
}

// CampaignRepo stores what each stack failed at its last look, and the campaigns with the tickets they filed.
type CampaignRepo interface {
	Seen(ctx context.Context, scope ScorecardScope) ([]SeenScorecard, error)
	// Look records failing as what the stack fails now and writes evts, unless another look recorded one since was.
	Look(ctx context.Context, was SeenScorecard, failing []ScorecardRule, at time.Time, evts ...eventbus.OutboxEvent) error
	Campaigns(ctx context.Context, projectID string) ([]Campaign, error)
	SetCampaign(ctx context.Context, projectID string, c Campaign, by string, at time.Time, evts ...eventbus.OutboxEvent) error
	// Ticket is the newest ticket filed for the stack's rule, "" for none.
	Ticket(ctx context.Context, stackID string, rule ScorecardRule) (string, error)
	SetTicket(ctx context.Context, stackID string, rule ScorecardRule, ticketID string) error
}

// CampaignPlays names a play that may run on a project's tickets (the plays domain, ADR 0017); ok is false for any other.
type CampaignPlays interface {
	TicketPlay(ctx context.Context, projectID, playID string) (label string, ok bool, err error)
}

// SetCampaigns wires campaigns and the look at each stack's scorecard; unset, neither happens.
func (s *Service) SetCampaigns(repo CampaignRepo, plays CampaignPlays) {
	s.campaigns, s.campaignPlays = repo, plays
}

// LookAtScorecards compares what the stacks in scope fail now with their last look and says which rules started
// failing. A stack's first look says nothing: its gaps are not news.
func (s *Service) LookAtScorecards(ctx context.Context, scope ScorecardScope) error {
	if s.campaigns == nil || s.catalog == nil {
		return nil
	}
	seen, err := s.campaigns.Seen(ctx, scope)
	if err != nil || len(seen) == 0 {
		return err
	}
	stackIDs := make([]string, 0, len(seen))
	for _, st := range seen {
		stackIDs = append(stackIDs, st.StackID)
	}
	facts, err := s.catalog.Catalog(ctx, stackIDs)
	if err != nil {
		return fmt.Errorf("read the catalog: %w", err)
	}
	failing := make(map[string][]ScorecardRule, len(facts))
	for _, f := range facts {
		failing[f.StackID] = failingRules(f, len(f.RunbookDocIDs), stackRules)
	}
	for _, was := range seen {
		now, ok := failing[was.StackID]
		if !ok || (was.Known && slices.Equal(was.Failing, now)) {
			continue
		}
		if err := s.campaigns.Look(ctx, was, now, s.now().UTC(), startedFailing(was, now)...); err != nil {
			return err
		}
	}
	return nil
}

func startedFailing(was SeenScorecard, now []ScorecardRule) []eventbus.OutboxEvent {
	var evts []eventbus.OutboxEvent
	for _, rule := range now {
		if !was.Known || slices.Contains(was.Failing, rule) {
			continue
		}
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRuleFailing, Payload: RuleFailingEvent{
			WorkspaceID: was.WorkspaceID, ProjectID: was.ProjectID, StackID: was.StackID, StackName: was.StackName, Rule: rule,
		}})
	}
	return evts
}

// scorecardCause is the part of an event that says which stacks' scorecards it may have changed.
type scorecardCause struct {
	StackID   string `json:"stack_id"`
	ProjectID string `json:"project_id"`
	ID        string `json:"id"`
	Stack     struct {
		ID string `json:"id"`
	} `json:"stack"`
	Doc struct {
		ID string `json:"id"`
	} `json:"doc"`
}

// HandleScorecardChange consumes every event that can turn a rule: it looks again at the stacks the event names, or at
// every one when it names none, as a role's does.
func (s *Service) HandleScorecardChange(ctx context.Context, ev eventbus.Event) error {
	var p scorecardCause
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	scope := ScorecardScope{StackID: p.StackID + p.Stack.ID}
	if strings.HasPrefix(ev.Topic, "doc.") {
		if scope.DocID = p.Doc.ID; scope.DocID == "" {
			scope.DocID = p.ID
		}
	}
	if ev.Topic == TopicStatusPageChanged {
		scope.ProjectID = p.ProjectID
	}
	return s.LookAtScorecards(ctx, scope)
}

// Campaigns lists a project's campaigns, needing stacks:read.
func (s *Service) Campaigns(ctx context.Context, projectID string) ([]Campaign, error) {
	if err := s.requireCampaigns(ctx, projectID, permissions.StacksRead); err != nil {
		return nil, err
	}
	return s.campaignsOf(ctx, projectID)
}

func (s *Service) campaignsOf(ctx context.Context, projectID string) ([]Campaign, error) {
	list, err := s.campaigns.Campaigns(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Play, err = s.campaignPlay(ctx, projectID, list[i].PlayID); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// SetCampaign switches a rule's campaign on or off, needing stacks:write and tickets:write, which filing its tickets
// by hand takes. On, the consumer of the event files them; off files no more and leaves the filed ones.
func (s *Service) SetCampaign(ctx context.Context, projectID string, c Campaign) ([]Campaign, error) {
	if err := s.requireCampaigns(ctx, projectID, permissions.StacksWrite, permissions.TicketsWrite); err != nil {
		return nil, err
	}
	if !slices.Contains(stackRules, c.Rule) {
		return nil, fmt.Errorf("%w: a campaign's rule is one of %v", apperrs.ErrInvalid, stackRules)
	}
	c.PlayID = strings.TrimSpace(c.PlayID)
	label, err := s.campaignPlay(ctx, projectID, c.PlayID)
	if err != nil {
		return nil, err
	}
	if c.PlayID != "" && c.Enabled && label == "" {
		return nil, fmt.Errorf("%w: pick a play that runs on this project's tickets and is switched on", apperrs.ErrInvalid)
	}
	by := identity.UserID(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCampaignChanged, Payload: CampaignChangedEvent{ProjectID: projectID, Rule: c.Rule, Enabled: c.Enabled, ActorID: by}}
	if err := s.campaigns.SetCampaign(ctx, projectID, c, by, s.now().UTC(), evt); err != nil {
		return nil, err
	}
	return s.campaignsOf(ctx, projectID)
}

func (s *Service) requireCampaigns(ctx context.Context, projectID string, actions ...permissions.Action) error {
	if projectID == "" {
		return fmt.Errorf("%w: a campaign needs a project", apperrs.ErrInvalid)
	}
	for _, action := range actions {
		if err := s.requireIn(ctx, projectID, action); err != nil {
			return err
		}
	}
	if s.campaigns == nil {
		return fmt.Errorf("%w: campaigns are not available on this server", apperrs.ErrInvalid)
	}
	return nil
}

func (s *Service) campaignPlay(ctx context.Context, projectID, playID string) (string, error) {
	if playID == "" || s.campaignPlays == nil {
		return "", nil
	}
	label, ok, err := s.campaignPlays.TicketPlay(ctx, projectID, playID)
	if err != nil || !ok {
		return "", err
	}
	return label, nil
}

// HandleCampaignChanged consumes stack.campaign_changed: a campaign switched on files a ticket for every stack of the
// project failing its rule.
func (s *Service) HandleCampaignChanged(ctx context.Context, ev eventbus.Event) error {
	var p CampaignChangedEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.fileCampaign(ctx, p.ProjectID, p.Rule, ScorecardScope{ProjectID: p.ProjectID})
}

// HandleRuleFailing consumes stack.rule_failing: a stack that starts failing a campaign's rule gets its ticket.
func (s *Service) HandleRuleFailing(ctx context.Context, ev eventbus.Event) error {
	var p RuleFailingEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.fileCampaign(ctx, p.ProjectID, p.Rule, ScorecardScope{StackID: p.StackID})
}

// fileCampaign opens a ticket for each stack in scope that fails rule and has none open, while the campaign is on.
func (s *Service) fileCampaign(ctx context.Context, projectID string, rule ScorecardRule, scope ScorecardScope) error {
	if s.campaigns == nil || s.desk == nil {
		return nil
	}
	// The switch and a rule starting to fail reach this from two consumers, and one stack must not get two tickets.
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	list, err := s.campaigns.Campaigns(ctx, projectID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(c Campaign) bool { return c.Rule == rule && c.Enabled })
	if i < 0 {
		return nil
	}
	seen, err := s.campaigns.Seen(ctx, scope)
	if err != nil {
		return err
	}
	play, err := s.campaignPlay(ctx, projectID, list[i].PlayID)
	if err != nil {
		return err
	}
	var failed []error
	for _, st := range seen {
		if st.ProjectID != projectID || !slices.Contains(st.Failing, rule) {
			continue
		}
		// One stack whose ticket can't be filed must not keep the others from theirs; the retry skips the filed ones.
		failed = append(failed, s.fileCampaignTicket(ctx, st, rule, play))
	}
	return errors.Join(failed...)
}

func (s *Service) fileCampaignTicket(ctx context.Context, st SeenScorecard, rule ScorecardRule, play string) error {
	last, err := s.campaigns.Ticket(ctx, st.StackID, rule)
	if err != nil {
		return err
	}
	if last != "" {
		open, err := s.desk.Open(ctx, last)
		if err != nil || open {
			return err
		}
	}
	owner := Assignee{}
	if stack, err := s.stacks.GetByID(ctx, st.StackID); err == nil {
		owner = s.assignee(ctx, stack, "", "")
	}
	id, err := s.desk.File(ctx, st.ProjectID, campaignTitle(st, rule), campaignBody(st, rule, play)+owner.Reason, owner.Login)
	if err != nil {
		return fmt.Errorf("open the campaign ticket for %s on stack %s: %w", rule, st.StackID, err)
	}
	slog.InfoContext(ctx, "campaign ticket filed", "stack_id", st.StackID, "rule", rule, "ticket_id", id)
	return s.campaigns.SetTicket(ctx, st.StackID, rule, id)
}

// ruleGap says what a stack failing each rule is missing, and how it passes.
var ruleGap = map[ScorecardRule][2]string{
	RuleOwner:        {"has no owner", "Name an owner, a person or a role, under the stack's Settings, Alerts, Ownership."},
	RuleRunbook:      {"has no runbook", "Write the steps for when it goes down as a doc in this project, and link it to the stack as a runbook."},
	RuleHealthCheck:  {"has no health check", "Add a check to the stack and switch it on."},
	RuleCrashTickets: {"opens no crash tickets", "Switch crash tickets on under the stack's Settings, Alerts."},
	RuleErrorRate:    {"has no error-rate rule", "Switch the error-rate rule on under the stack's Settings, Alerts; it needs a hostname on the stack."},
	RuleStatusPage:   {"is on no status page", "List it on this project's status page, once the page has an address."},
}

func campaignTitle(st SeenScorecard, rule ScorecardRule) string {
	return st.StackName + " " + ruleGap[rule][0]
}

func campaignBody(st SeenScorecard, rule ScorecardRule, play string) string {
	body := fmt.Sprintf("Stack %s (`%s`) fails the scorecard rule `%s`.\n\n%s The stack passes as soon as that is saved; close this ticket then.",
		inlineCode(st.StackName), st.StackID, rule, ruleGap[rule][1])
	if play != "" {
		body += "\n\nTo have an agent do it, run the play " + inlineCode(play) + " on this ticket. Nothing has started it."
	}
	return body + "\n\nFiled by this project's campaign for the rule, from the Catalog page."
}
