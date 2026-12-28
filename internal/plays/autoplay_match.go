package plays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Facts is a ticket, doc, or stack as an auto play's conditions read it now; type and category are names, developer and
// tester user ids, status a column id. Service is the stack service the moment is about, which the stack alone cannot say.
type Facts struct {
	ProjectID string
	FolderID  string
	StackID   string
	Service   string
	Type      string
	Stage     Stage
	Status    string
	Category  string
	Labels    []string
	Developer string
	Tester    string
	SourceDoc bool
	LinkedPR  bool
	Blocked   bool
	Archived  bool
	// Reporter is the kind of who filed a ticket, such as email.
	Reporter string
	// Stranger marks a ticket whose text a stranger wrote: mailed in, or filed from a chat message no person wrote.
	// Nothing starts a run on it by itself (ADR 0253, ADR 0262).
	Stranger bool
	// Merged holds once the ticket was merged into another: it is closed, and its work goes on there (ADR 0265).
	Merged bool
	// ClaimedBy is the login holding a live claim on a ticket, "" once it lapsed (ADR 0260).
	ClaimedBy string
}

// FactReader reads a ticket's or doc's facts without an access check, since matching runs in the background as
// nobody; a deleted target is ErrNotFound.
type FactReader interface {
	Facts(ctx context.Context, targetType TargetType, id string) (Facts, error)
	// WorkspaceTickets reads every ticket of a workspace's projects with its facts, in board order: stage, then position.
	WorkspaceTickets(ctx context.Context, workspaceID string) ([]TicketFacts, error)
}

var factFields = map[Field]func(Facts) []string{
	FieldType:      func(f Facts) []string { return present(f.Type) },
	FieldProject:   func(f Facts) []string { return present(f.ProjectID) },
	FieldStage:     func(f Facts) []string { return present(string(f.Stage)) },
	FieldStatus:    func(f Facts) []string { return present(f.Status) },
	FieldCategory:  func(f Facts) []string { return present(f.Category) },
	FieldLabel:     func(f Facts) []string { return f.Labels },
	FieldDeveloper: func(f Facts) []string { return present(f.Developer) },
	FieldTester:    func(f Facts) []string { return present(f.Tester) },
	FieldSourceDoc: func(f Facts) []string { return flag(f.SourceDoc) },
	FieldLinkedPR:  func(f Facts) []string { return flag(f.LinkedPR) },
	FieldBlocked:   func(f Facts) []string { return flag(f.Blocked) },
	FieldFolder:    func(f Facts) []string { return present(f.FolderID) },
	FieldStack:     func(f Facts) []string { return present(f.StackID) },
	FieldService:   func(f Facts) []string { return present(f.Service) },
}

func present(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}

func flag(set bool) []string {
	if !set {
		return nil
	}
	return []string{"set"}
}

// holds compares names without case, as a person typing a label or picking a type expects.
func (r Rule) holds(f Facts) bool {
	read, ok := factFields[r.Field]
	if !ok {
		return false
	}
	got := read(f)
	switch r.Op {
	case OpSet:
		return len(got) > 0
	case OpUnset:
		return len(got) == 0
	case OpIsNot:
		return !anyEqual(got, r.Values)
	}
	return anyEqual(got, r.Values)
}

func anyEqual(got, want []string) bool {
	return slices.ContainsFunc(got, func(g string) bool {
		return slices.ContainsFunc(want, func(w string) bool { return strings.EqualFold(g, w) })
	})
}

func (g Group) holds(f Facts) bool {
	return matches(g.Match, len(g.Rules), func(i int) bool { return g.Rules[i].holds(f) })
}

// holds is true for no groups at all: such an auto play fires on every match of its moment.
func (c Conditions) holds(f Facts) bool {
	if len(c.Groups) == 0 {
		return true
	}
	return matches(c.Match, len(c.Groups), func(i int) bool { return c.Groups[i].holds(f) })
}

// whyNot names the failing rules of the groups that keep c from holding on f, "" when it holds.
func (c Conditions) whyNot(f Facts) string {
	if c.holds(f) {
		return ""
	}
	failed := []string{}
	for _, g := range c.Groups {
		if g.holds(f) {
			continue
		}
		for _, r := range g.Rules {
			if !r.holds(f) {
				failed = append(failed, r.text())
			}
		}
	}
	return "its conditions do not hold: " + strings.Join(failed, "; ")
}

// text reads r as a person wrote it, such as "label is bug, urgent" or "developer set".
func (r Rule) text() string {
	op := strings.ReplaceAll(string(r.Op), "_", " ")
	if len(r.Values) == 0 {
		return string(r.Field) + " " + op
	}
	return string(r.Field) + " " + op + " " + strings.Join(r.Values, ", ")
}

func matches(m Match, n int, holds func(int) bool) bool {
	anyOf := m == MatchAny
	for i := range n {
		if holds(i) == anyOf {
			return anyOf
		}
	}
	return !anyOf
}

// level is the first rule's level whose group holds, else Otherwise.
func (p Priority) level(f Facts) Level {
	for _, r := range p.Rules {
		if r.When.holds(f) {
			return r.Level
		}
	}
	return p.Otherwise
}

// moment is one thing that happened to a ticket or doc, as the matcher reads it off an event.
type moment struct {
	name       Moment
	stage      Stage
	targetType TargetType
	targetID   string
	projectID  string
	causerID   string
	// service and outageID name the stack service that went down or came back, for a stack moment.
	service  string
	outageID string
	// deployID is the deploy a stack.deploy_failed moment is about.
	deployID string
	// refused is why the moment's matching auto plays record a didn't-run line instead of queueing a run.
	refused string
	// automation marks a moment an automation caused; it runs on the developer, as nobody pressed anything.
	automation bool
	via        Via
	// from is who held the developer or tester before a person-set moment, a user id.
	from string
	// eventID makes a redelivered event's match the same queue row, so it never queues a second run.
	eventID string
	// pr is the pull request a ticket.ci_failed or ticket.changes_requested moment happened on.
	pr *prMoment
}

// person is whose computer a's run lands on.
func (a *AutoPlay) person(f Facts, m moment) string {
	if a.RunOn == RunOnPerson {
		return a.RunAs
	}
	if a.RunOn == RunOnDeveloper {
		return f.Developer
	}
	if a.RunOn == RunOnTester {
		return f.Tester
	}
	if m.automation {
		return f.Developer
	}
	return m.causerID
}

// momentPayload is the union of the event payloads moments come from, declared here so plays never imports tickets or docs.
type momentPayload struct {
	TicketID  string `json:"ticket_id"`
	ProjectID string `json:"project_id"`
	Ticket    struct {
		ID        string `json:"id"`
		ProjectID string `json:"project_id"`
		Reporter  struct {
			Kind         string `json:"kind"`
			Login        string `json:"login"`
			AutomationID string `json:"automation_id"`
		} `json:"reporter"`
	} `json:"ticket"`
	// Quiet is a ticket.created payload's mark for a bulk filing, such as an issue sync's backfill.
	Quiet bool `json:"quiet"`
	Doc   struct {
		ID        string `json:"id"`
		ProjectID string `json:"project_id"`
	} `json:"doc"`
	StackID string `json:"stack_id"`
	// ID and Status are a deploy.updated payload's deploy and its state.
	ID       string `json:"id"`
	Status   string `json:"status"`
	Service  string `json:"service"`
	OutageID string `json:"outage_id"`
	From     string `json:"from"`
	FromID   string `json:"from_id"`
	To       string `json:"to"`
	Tester   string `json:"tester"`
	// Classification is a ticket.test_failed payload's label; only a product bug sends the ticket back (ADR 0284).
	Classification string `json:"classification"`
	First          bool   `json:"first"`
	ActorID        string `json:"actor_id"`
	Actor          struct {
		Kind   string `json:"kind"`
		UserID string `json:"user_id"`
	} `json:"actor"`
}

// mailedReporter files a ticket for a received mail, whose text a stranger wrote (ADR 0243).
const mailedReporter = "email"

// syncedReporter files a ticket for a GitHub issue an issue sync brought in, naming its author by GitHub login.
const syncedReporter = "github"

// strangerSkip is why no auto play or automation runs a play on a ticket a stranger wrote; a person may still run one
// on it (ADR 0253, ADR 0262).
const strangerSkip = "a stranger wrote its text, in an email, a public form, an app's error event or a chat post no person wrote; run a play on it yourself to work on it"

// quietReporters file tickets no ticket.created play waits for: an import's were filed long ago elsewhere (ADR 0201).
var quietReporters = map[string]bool{"import": true, mailedReporter: true, "form": true}

// Why a moment's matching auto plays did not run (ADR 0250).
const (
	narrowedReason = "a run held to a narrowed toolset caused it, and such a run's writes start no auto play"
	instanceReason = "Nexul filed the ticket itself, and its text may come from outside the team"
)

// byInstance is a ticket.created reporter naming no automation and no person: error tracking's, or a crash ticket's.
func byInstance(p momentPayload) bool {
	r := p.Ticket.Reporter
	return r.Kind == "automation" && r.AutomationID == "" || strings.HasPrefix(r.Kind, "user") && r.Login == ""
}

// quietlyFiled is whether a ticket its reporter filed starts no ticket.created play.
func quietlyFiled(reporterKind string) bool { return quietReporters[reporterKind] }

// MomentTopics are the topics auto play moments come from; HandleAutoPlayMoment is subscribed to each.
var MomentTopics = []string{
	"ticket.unblocked", "ticket.created", "ticket.status_changed", "ticket.developer_changed", "ticket.tester_changed",
	"ticket.test_failed", "doc.settled", "service.container_stopped", "service.container_recovered", "stack.error_rate_crossed",
	topicDeployUpdated, topicChecksChanged, topicReviewSubmitted,
}

// topicDeployUpdated is a deploy's state or log changing; only its landing failed is a moment.
const topicDeployUpdated = "deploy.updated"

// HandleAutoPlayMoment queues a run for every switched-on auto play the event's moment matches (ADR 0132).
func (r *Runner) HandleAutoPlayMoment(ctx context.Context, ev eventbus.Event) error {
	if r.queue == nil || r.facts == nil {
		return nil
	}
	if ev.Topic == topicChecksChanged || ev.Topic == topicReviewSubmitted {
		return r.handlePullRequestMoment(ctx, ev)
	}
	var p momentPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	read := r.momentOf
	if ev.Topic == topicDeployUpdated {
		read = r.deployFailed
	}
	m, ok, err := read(ctx, ev.Topic, p)
	if err != nil {
		return apperrs.Retryable(err)
	}
	if !ok {
		return nil
	}
	m.eventID = ev.ID
	if ev.Narrowed {
		m.refused = narrowedReason
	}
	// A failed deploy's later log lines publish its status again; keyed by the deploy, they all match one queue row.
	if m.deployID != "" {
		m.eventID = "deploy-failed:" + m.deployID
	}
	if err := r.match(ctx, m); err != nil {
		return apperrs.Retryable(err)
	}
	return nil
}

// momentOf reads the moment an event carries; false when it carries none, such as a developer cleared or a move
// within one stage.
func (r *Runner) momentOf(ctx context.Context, topic string, p momentPayload) (moment, bool, error) {
	ticket := moment{targetType: TargetTicket, targetID: p.Ticket.ID, projectID: p.Ticket.ProjectID, via: ViaWeb}
	ticket.actor(p.Actor.Kind, p.Actor.UserID)
	switch topic {
	case "ticket.unblocked":
		ticket.name, ticket.targetID, ticket.projectID = MomentTicketUnblocked, p.TicketID, p.ProjectID
	case "ticket.created":
		return r.created(ctx, ticket, p)
	case "ticket.status_changed":
		stage, entered, err := r.enteredStage(ctx, p.From, p.To)
		ticket.name, ticket.stage = MomentTicketEnteredStage, stage
		return ticket, entered, err
	case "ticket.developer_changed", "ticket.tester_changed":
		return r.personSet(ctx, ticket, topic, p)
	case "ticket.test_failed":
		return r.testFailed(ctx, ticket, p)
	case "doc.settled":
		doc := moment{name: MomentDocChanged, targetType: TargetDoc, targetID: p.Doc.ID, projectID: p.Doc.ProjectID, causerID: p.ActorID, via: ViaWeb}
		if p.First {
			doc.name = MomentDocCreated
		}
		return doc, doc.targetID != "", nil
	case "service.container_stopped", "service.container_recovered":
		stack := moment{
			name: MomentStackServiceCrashed, targetType: TargetStack, targetID: p.StackID, projectID: p.ProjectID, service: p.Service,
			outageID: p.OutageID, via: ViaWeb,
		}
		if topic == "service.container_recovered" {
			stack.name = MomentStackServiceRecovered
		}
		// An instance stack has no project, so no workspace's auto play can wait for it.
		return stack, stack.targetID != "" && stack.projectID != "", nil
	case "stack.error_rate_crossed":
		stack := moment{name: MomentStackErrorRateCrossed, targetType: TargetStack, targetID: p.StackID, projectID: p.ProjectID, via: ViaWeb}
		return stack, stack.targetID != "" && stack.projectID != "", nil
	}
	return ticket, ticket.name != "" && ticket.targetID != "", nil
}

// deployFailed reads a deploy that landed failed as its stack's moment; the payload names no project, so the stack is read.
func (r *Runner) deployFailed(ctx context.Context, _ string, p momentPayload) (moment, bool, error) {
	if p.Status != "failed" || p.ID == "" || p.StackID == "" {
		return moment{}, false, nil
	}
	f, err := r.facts.Facts(ctx, TargetStack, p.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return moment{}, false, nil
	}
	if err != nil {
		return moment{}, false, fmt.Errorf("read stack %s: %w", p.StackID, err)
	}
	m := moment{name: MomentStackDeployFailed, targetType: TargetStack, targetID: p.StackID, projectID: f.ProjectID, deployID: p.ID, via: ViaWeb}
	// An instance stack has no project, so no workspace's auto play can wait for it.
	return m, m.projectID != "", nil
}

// created reads a filed ticket's moment; a bulk filing, such as an import or a backfill, carries none and says
// nothing (ADR 0201), and the instance's own filing one its auto plays record as didn't run (ADR 0250).
func (r *Runner) created(ctx context.Context, ticket moment, p momentPayload) (moment, bool, error) {
	if quietlyFiled(p.Ticket.Reporter.Kind) || p.Quiet {
		return moment{}, false, nil
	}
	ticket.name = MomentTicketCreated
	if byInstance(p) {
		ticket.refused = instanceReason
	}
	ticket.actor(p.Ticket.Reporter.Kind, "")
	// A synced issue's login is a GitHub login, which an outsider may share with a member's Nexul login.
	if p.Ticket.Reporter.Kind == syncedReporter {
		return ticket, ticket.targetID != "", nil
	}
	return r.withLogin(ctx, ticket, p.Ticket.Reporter.Login)
}

// actor records who caused the moment: an automation, or a person and whether they acted through MCP.
func (m *moment) actor(kind, userID string) {
	m.causerID, m.automation = userID, kind == "automation"
	if strings.HasSuffix(kind, ":mcp") {
		m.via = ViaMCP
	}
}

// testFailed is a failed test's moment; a fail labelled other than a product bug leaves the ticket be and carries none.
func (r *Runner) testFailed(ctx context.Context, ticket moment, p momentPayload) (moment, bool, error) {
	if p.Classification != "" && p.Classification != "product_bug" {
		return moment{}, false, nil
	}
	ticket.name = MomentTicketTestFailed
	return r.withLogin(ctx, ticket, p.Tester)
}

// withLogin sets the causer from a login, as ticket.created and ticket.test_failed name people.
func (r *Runner) withLogin(ctx context.Context, m moment, login string) (moment, bool, error) {
	if login == "" || r.users == nil || m.automation {
		return m, m.targetID != "", nil
	}
	id, err := r.users.UserID(ctx, login)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return m, false, fmt.Errorf("resolve %s: %w", login, err)
	}
	m.causerID = id
	return m, m.targetID != "", nil
}

// personSet reads a developer or tester set and who held it before; a clear is no moment, a deleted earlier one nobody.
func (r *Runner) personSet(ctx context.Context, m moment, topic string, p momentPayload) (moment, bool, error) {
	m.name = MomentTicketDeveloperSet
	if topic == "ticket.tester_changed" {
		m.name = MomentTicketTesterSet
	}
	if p.To == "" {
		return m, false, nil
	}
	if p.FromID != "" {
		m.from = p.FromID
		return m, m.targetID != "", nil
	}
	// A change published before people were stored as ids names them only by login.
	if p.From == "" || r.users == nil {
		return m, m.targetID != "", nil
	}
	id, err := r.users.UserID(ctx, p.From)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return m, false, fmt.Errorf("resolve %s: %w", p.From, err)
	}
	m.from = id
	return m, m.targetID != "", nil
}

// enteredStage is the stage a move lands in, and whether it entered it rather than moving within it.
func (r *Runner) enteredStage(ctx context.Context, from, to string) (Stage, bool, error) {
	toStatus, err := r.targets.GetStatus(ctx, to)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get status %s: %w", to, err)
	}
	if from == "" {
		return toStatus.Stage, true, nil
	}
	fromStatus, err := r.targets.GetStatus(ctx, from)
	if errors.Is(err, apperrs.ErrNotFound) {
		return toStatus.Stage, true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get status %s: %w", from, err)
	}
	return toStatus.Stage, fromStatus.Stage != toStatus.Stage, nil
}

// match queues m on every switched-on auto play of the workspace waiting for it whose play and conditions hold now.
func (r *Runner) match(ctx context.Context, m moment) error {
	workspaceID, err := r.projects.WorkspaceForProject(ctx, m.projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve workspace for project %s: %w", m.projectID, err)
	}
	autoPlays, err := r.plays.ListEnabledAutoPlays(ctx, workspaceID, m.name)
	if err != nil {
		return err
	}
	late, err := r.lateStageAutoPlays(ctx, workspaceID, m)
	if err != nil || len(autoPlays)+len(late) == 0 {
		return err
	}
	f, err := r.facts.Facts(ctx, m.targetType, m.targetID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s %s: %w", m.targetType, m.targetID, err)
	}
	f.Service = m.service
	queued := false
	for _, a := range autoPlays {
		ok, err := r.matchOne(ctx, workspaceID, a, m, f)
		if err != nil {
			return err
		}
		queued = queued || ok
	}
	lateQueued, err := r.matchLate(ctx, workspaceID, late, m, f)
	if err != nil {
		return err
	}
	if queued || lateQueued {
		r.Kick()
	}
	return nil
}

// lateStageAutoPlays are the stage auto plays a developer or tester set after the move may still start (ADR 0132).
func (r *Runner) lateStageAutoPlays(ctx context.Context, workspaceID string, m moment) ([]*AutoPlay, error) {
	if m.name != MomentTicketDeveloperSet && m.name != MomentTicketTesterSet {
		return nil, nil
	}
	return r.plays.ListEnabledAutoPlays(ctx, workspaceID, MomentTicketEnteredStage)
}

// matchLate queues each of late whose run the person change lets go ahead: before it, its conditions failed or it had nobody.
func (r *Runner) matchLate(ctx context.Context, workspaceID string, late []*AutoPlay, m moment, f Facts) (bool, error) {
	entered, before := m, f
	entered.name, entered.stage = MomentTicketEnteredStage, f.Stage
	before.Developer = m.from
	if m.name == MomentTicketTesterSet {
		before.Developer, before.Tester = f.Developer, m.from
	}
	queued := false
	for _, a := range late {
		if a.Conditions.holds(before) && a.person(before, entered) != "" {
			continue
		}
		ok, err := r.matchOne(ctx, workspaceID, a, entered, f)
		if err != nil {
			return false, err
		}
		queued = queued || ok
	}
	return queued, nil
}

// whyOut says why a's play does not take the target, "" when it does; the matcher, a sweep and a dry run all ask it.
func whyOut(play *Play, a *AutoPlay, f Facts) string {
	if !play.Enabled {
		return "the play is switched off"
	}
	if slices.Contains(play.ExcludedProjectIDs, f.ProjectID) {
		return "the play is switched off in its project"
	}
	if f.Archived {
		return "it is archived"
	}
	return a.Conditions.whyNot(f)
}

// sweepWhyOut is whyOut for a sweep, which also leaves out a ticket a stranger wrote.
func sweepWhyOut(play *Play, a *AutoPlay, f Facts) string {
	if f.Stranger {
		return "a sweep takes no ticket a stranger wrote"
	}
	return whyOut(play, a, f)
}

// playFor is a's play when a may run on f at m; false when the stage differs, the play is gone or off, or a's conditions don't hold.
func (r *Runner) playFor(ctx context.Context, a *AutoPlay, m moment, f Facts) (*Play, bool, error) {
	if a.Moment == MomentTicketEnteredStage && (a.MomentStage == nil || *a.MomentStage != m.stage) {
		return nil, false, nil
	}
	play, err := r.plays.Get(ctx, a.PlayID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get play %s: %w", a.PlayID, err)
	}
	if whyOut(play, a, f) != "" {
		return nil, false, nil
	}
	return play, true, nil
}

// matchOne queues a's run on m, or records that it didn't run when nobody may run it; true when a run now waits.
func (r *Runner) matchOne(ctx context.Context, workspaceID string, a *AutoPlay, m moment, f Facts) (bool, error) {
	play, ok, err := r.playFor(ctx, a, m, f)
	if err != nil || !ok {
		return false, err
	}
	now := r.now().UTC()
	it := &QueueItem{
		ID: ids.From("auto-play-match:" + m.eventID + ":" + a.ID), WorkspaceID: workspaceID, ProjectID: f.ProjectID,
		TargetType: m.targetType, TargetID: m.targetID, PlayID: play.ID, PlayLabel: play.Label, AutoPlayID: a.ID,
		PersonID: a.person(f, m), RunOn: a.RunOn, Moment: m.name, Service: m.service, OutageID: m.outageID, DeployID: m.deployID,
		Priority: a.Priority.level(f), Status: QueueQueued, Via: m.via, QueuedAt: now, NotBefore: now,
		HeldTo: eventbus.HeldTo(ctx),
	}
	if reason := skipReason(ctx, f); reason != "" {
		return false, r.recordSkip(ctx, it, reason)
	}
	if reason := alreadyClaimed(a, f); reason != "" {
		return false, r.recordSkip(ctx, it, reason)
	}
	if m.refused != "" {
		return false, r.didntRun(ctx, it, m.refused)
	}
	if m.targetType == TargetTicket {
		swept, err := r.queue.SweepWorkingOn(ctx, m.targetType, m.targetID)
		if err != nil {
			return false, err
		}
		if swept {
			return false, r.recordSkip(ctx, it, "a scheduled sweep was working on it")
		}
	}
	if m.pr != nil {
		return r.offerPullRequest(ctx, a, it, m)
	}
	return r.offer(ctx, a, it)
}

// offerPullRequest queues a pull request moment's one run per auto play on the first ticket linking it that has somebody
// to run it; a later ticket gets a skipped line naming the ticket that has the run.
func (r *Runner) offerPullRequest(ctx context.Context, a *AutoPlay, it *QueueItem, m moment) (bool, error) {
	it.Repository, it.PullRequest, it.HeadSHA, it.Wake = m.pr.repo, m.pr.number, m.pr.head, m.pr.wake
	other, err := r.takenBy(ctx, it, m.pr.key)
	if err != nil {
		return false, err
	}
	if other != "" {
		return false, r.recordSkip(ctx, it, other)
	}
	// Before the row takes the pull request's one id, so a ticket with nobody to run it leaves the run to the next one.
	nobody, err := r.whyNobody(ctx, it)
	if err != nil {
		return false, err
	}
	if nobody != "" {
		// This ticket may have had the commit's run while it still had somebody.
		if had, err := r.recorded(ctx, pullRequestRunID(it, m.pr.key)); err != nil || had {
			return false, err
		}
		return false, r.didntRun(ctx, it, nobody)
	}
	id := it.ID
	it.ID = pullRequestRunID(it, m.pr.key)
	waiting, err := r.supersede(ctx, it)
	if err != nil {
		return false, err
	}
	if waiting != "" {
		it.ID = id
		return false, r.recordSkip(ctx, it, fmt.Sprintf("a run for %s already waits on this ticket", waiting))
	}
	return r.offer(ctx, a, it)
}

// skipReason is why a matched auto play records a skipped line instead of a run, "" for none.
func skipReason(ctx context.Context, f Facts) string {
	// A token held to projects is trusted less than the computer an auto play runs on, which holds its own unscoped token
	// and would read what the token wrote, so its changes start none (ADR 0249).
	if eventbus.HeldToProjects(ctx) {
		return "a token held to projects made this change, and its changes start no auto play"
	}
	if f.Stranger {
		return strangerSkip
	}
	return ""
}

// alreadyClaimed is why a, waiting for tickets to enter progress, leaves one its worker claimed, "" when it doesn't: a
// run would build it a second time. Later stages hand the ticket on, so a claim keeps nothing from them (ADR 0260).
func alreadyClaimed(a *AutoPlay, f Facts) string {
	if f.ClaimedBy == "" || a.Moment != MomentTicketEnteredStage || a.MomentStage == nil || *a.MomentStage != StageProgress {
		return ""
	}
	return f.ClaimedBy + " holds a claim on this ticket, so it is already being worked on"
}

// recordSkip records it skipped with reason, so the ticket's thread says why the moment started nothing.
func (r *Runner) recordSkip(ctx context.Context, it *QueueItem, reason string) error {
	now := it.QueuedAt
	it.Status, it.Reason, it.DecidedAt = QueueSkipped, reason, &now
	_, err := r.queue.EnqueueRun(ctx, it, r.queueEvent(TopicQueued, it))
	return err
}

// offer queues it for a, or records it skipped inside a's once-within window or not run when nobody may run it; true
// when a run now waits.
func (r *Runner) offer(ctx context.Context, a *AutoPlay, it *QueueItem) (bool, error) {
	now := it.QueuedAt
	it.LockKey = a.LockKey()
	// The branch is the shared thing a pull request run writes to, so its lock wins over the auto play's own.
	if it.PullRequest > 0 {
		it.LockKey = pullRequestLock(it)
	}
	if a.OnceWithinMinutes > 0 {
		since := now.Add(-time.Duration(a.OnceWithinMinutes) * time.Minute)
		ran, err := r.queue.QueuedSince(ctx, a.ID, it.TargetType, it.TargetID, since)
		if err != nil {
			return false, err
		}
		if ran {
			return false, r.recordSkip(ctx, it, fmt.Sprintf("it ran on this %s within the last %s", it.TargetType, windowText(a.OnceWithinMinutes)))
		}
	}
	reason, err := r.whyNobody(ctx, it)
	if err != nil {
		return false, err
	}
	if reason != "" {
		return false, r.didntRun(ctx, it, reason)
	}
	return r.queue.EnqueueRun(ctx, it, r.queueEvent(TopicQueued, it))
}

// recorded is whether the queue holds a row of this id.
func (r *Runner) recorded(ctx context.Context, id string) (bool, error) {
	_, err := r.queue.GetQueueItem(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read queue item %s: %w", id, err)
	}
	return true, nil
}

// didntRun records it as a run that didn't run, with a failed trail saying why on its target; once, however often the
// same moment comes.
func (r *Runner) didntRun(ctx context.Context, it *QueueItem, reason string) error {
	if had, err := r.recorded(ctx, it.ID); err != nil || had {
		return err
	}
	r.failedTrail(ctx, it, reason)
	decided := it.QueuedAt
	it.Status, it.Reason, it.DecidedAt = QueueDidntRun, reason, &decided
	_, err := r.queue.EnqueueRun(ctx, it, r.queueEvent(TopicQueued, it))
	return err
}

// whyNobody says why a run has nobody to land on: no such person, or one who can't see or run the play there.
func (r *Runner) whyNobody(ctx context.Context, it *QueueItem) (string, error) {
	if it.PersonID == "" && (it.RunOn == RunOnPerson || it.RunOn == RunOnComputer) {
		return "nobody to run it on: no one has picked who it runs as", nil
	}
	if it.PersonID == "" && it.RunOn == RunOnCauser {
		return fmt.Sprintf("nobody to run it on: no person caused it and the %s has no developer", it.TargetType), nil
	}
	if it.PersonID == "" {
		return fmt.Sprintf("nobody to run it on: the %s has no %s", it.TargetType, it.RunOn), nil
	}
	err := permissions.Told(ctx, func(ctx context.Context) error {
		if !r.perm.HasPermission(ctx, it.PersonID, it.WorkspaceID, permissions.Member, resourceTypeProject, it.ProjectID) ||
			!r.sees(ctx, it.PersonID, it) ||
			!r.perm.HasPermission(ctx, it.PersonID, it.WorkspaceID, permissions.PlaysRun, resourceTypePlay, it.PlayID) {
			return apperrs.ErrForbidden
		}
		return nil
	})
	if permissions.Refused(err) {
		return fmt.Sprintf("%s may not run %s here", r.login(ctx, it.PersonID), it.PlayLabel), nil
	}
	return "", err
}

// sees is whether userID can see it's play.
func (r *Runner) sees(ctx context.Context, userID string, it *QueueItem) bool {
	return r.perm.HasPermission(ctx, userID, it.WorkspaceID, permissions.PlaysRead, resourceTypePlay, it.PlayID)
}

// failedTrail keeps a run that didn't run as a failed trail on its target, so the target says why; its person starts it
// only when they can see the play, since a starter always reads their run.
func (r *Runner) failedTrail(ctx context.Context, it *QueueItem, reason string) {
	starter := it.PersonID
	if starter != "" && !r.sees(ctx, starter, it) {
		starter = ""
	}
	trail := &Trail{
		ID: ids.New(), WorkspaceID: it.WorkspaceID, PlayID: it.PlayID, PlayLabel: it.PlayLabel, TargetType: it.TargetType,
		TargetID: it.TargetID, ProjectID: it.ProjectID, StarterID: starter, Via: it.Via, SelectedMemoryIDs: []string{},
		StartedAt: r.now().UTC(),
	}
	title := ""
	if it.PersonID != "" {
		if tgt, err := r.readTarget(identity.WithActor(ctx, identity.Actor{ID: it.PersonID}), it.TargetType, it.TargetID); err == nil {
			title = tgt.title
		}
	}
	r.createFailed(ctx, trail, title, reason)
	it.TrailID = trail.ID
}

// windowText names an auto play's once-within window: "hour", "24 hours", "90 minutes".
func windowText(minutes int) string {
	if minutes == 60 {
		return "hour"
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d hours", minutes/60)
	}
	return fmt.Sprintf("%d minutes", minutes)
}
