package tickets

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Stages the testing step reads; they mirror workspace's fixed board stages, matched by stage and never by column name.
const (
	StageProgress = "progress"
	StageDone     = "done"
)

// Stages reads a project's status columns by stage, without importing workspace (ADR 0017).
type Stages interface {
	// StageOf returns a status column's stage, or ErrNotFound when the status is not a column.
	StageOf(ctx context.Context, statusID string) (string, error)
	// FirstOfStage returns a project's first column of a stage in board order, or ErrNotFound when it has none.
	FirstOfStage(ctx context.Context, projectID, stage string) (Status, error)
}

// TicketThreads posts into a ticket's own chat thread, without importing chat (ADR 0017).
type TicketThreads interface {
	PostToTicketThread(ctx context.Context, t *Ticket, authorID, body string) error
}

// TestTargets resolves where a ticket's branches can be tested, without importing deploy (ADR 0017).
type TestTargets interface {
	ResolveTestTarget(ctx context.Context, projectID string, branches []BranchLink) (TestTarget, error)
}

// TraceFiles reads the Playwright traces attached to a ticket, without importing attachments (ADR 0017).
type TraceFiles interface {
	// TraceName names a ticket's attachment that holds a trace, refusing a file on another owner or one that is no trace.
	TraceName(ctx context.Context, ticketID, attachmentID string) (string, error)
}

// ScreenshotFiles checks the images a test result shows, without importing attachments (ADR 0017).
type ScreenshotFiles interface {
	// RequireImages refuses the first attachment id that is not an image attached to the ticket, in one lookup.
	RequireImages(ctx context.Context, ticketID string, attachmentIDs []string) error
}

// Testing is what the testing step needs from other domains, wired in the composition root.
type Testing struct {
	Stages  Stages
	Threads TicketThreads
	Targets TestTargets
	Traces  TraceFiles
	// Screenshots checks the images a result names; the server always wires it.
	Screenshots ScreenshotFiles
}

// SetTesting wires the testing step's lookups; a report that names traces also needs Traces.
func (s *Service) SetTesting(t Testing) { s.testing = t }

// TestTarget is where a tester checks a ticket; Kind is preview or shared, and an empty URL means nothing safe exists.
// DeployID and Commit name the deploy it runs now, empty until it has a healthy one.
type TestTarget struct {
	URL      string `json:"url"`
	Kind     string `json:"kind,omitempty"`
	Branch   string `json:"branch,omitempty"`
	DeployID string `json:"deploy_id,omitempty"`
	Commit   string `json:"commit,omitempty"`
	// Reason is why a branch rule's address is not offered.
	Reason string `json:"reason,omitempty"`
}

// TestReport is a test result's notes in the bug template's sections; Screenshots and Traces are ticket attachment ids,
// and Checked lists what the tester checked, one line each.
type TestReport struct {
	Steps       string   `json:"steps"`
	Expected    string   `json:"expected"`
	Actual      string   `json:"actual"`
	Screenshots []string `json:"screenshots"`
	Traces      []string `json:"traces,omitempty"`
	Checked     []string `json:"checked,omitempty"`
	traceLinks  []string
	// Classification labels a fail (ADR 0284): anything but product_bug leaves the ticket in its column.
	Classification string `json:"classification,omitempty"`
}

// LabelProductBug is the one failure label that sends a ticket back to its developer (ADR 0284).
const LabelProductBug = "product_bug"

var failureLabels = []string{LabelProductBug, "flaky", "environment", "test_data", "infra"}

func checkLabel(label string, required bool) error {
	if (label == "" && !required) || slices.Contains(failureLabels, label) {
		return nil
	}
	return fmt.Errorf("%w: classification is one of %s", apperrs.ErrInvalid, strings.Join(failureLabels, ", "))
}

// labelLine tells the thread what a labelled fail means for the ticket.
func labelLine(label string) []string {
	if label == "" {
		return nil
	}
	if label == LabelProductBug {
		return []string{"Labelled **product bug**: back to its developer."}
	}
	return []string{"Labelled **" + strings.ReplaceAll(label, "_", " ") + "**, not a product bug: the ticket stays where it is."}
}

var attachmentID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// verifiedMark heads an agent's result so a person knows its evidence is theirs to confirm.
const verifiedMark = "**Verified by AI** · "

// markdown renders the report as the thread message under the deploy it was made against; empty sections are left
// out, and an agent's result must show a screenshot.
func (r TestReport) markdown(heading string, target TestTarget, viaMCP bool) (string, error) {
	// A labelled fail is read from CI's output, which a screenshot would not show.
	if viaMCP && len(r.Screenshots) == 0 && r.Classification == "" {
		return "", fmt.Errorf("%w: an agent's test result needs a screenshot: attach one to the ticket with attachment_create and pass its id in screenshots", apperrs.ErrInvalid)
	}
	if viaMCP {
		heading = verifiedMark + heading
	}
	parts := append([]string{heading}, labelLine(r.Classification)...)
	if target.DeployID != "" {
		parts = append(parts, "Tested on deploy `"+target.DeployID+"`"+commitSuffix(target.Commit))
	}
	checked := []string{"## Checked"}
	for _, line := range r.Checked {
		if text := strings.TrimSpace(line); text != "" {
			checked = append(checked, "- "+text)
		}
	}
	if len(checked) > 1 {
		parts = append(parts, strings.Join(checked, "\n"))
	}
	for _, sec := range [][2]string{{"Steps to reproduce", r.Steps}, {"Expected result", r.Expected}, {"Actual result", r.Actual}} {
		if text := strings.TrimSpace(sec[1]); text != "" {
			parts = append(parts, "## "+sec[0]+"\n"+text)
		}
	}
	if len(r.traceLinks) > 0 {
		parts = append(parts, "## Trace\n"+strings.Join(r.traceLinks, "\n"))
	}
	if len(r.Screenshots) == 0 {
		return strings.Join(parts, "\n\n"), nil
	}
	lines := []string{"## Screenshot"}
	for _, id := range r.Screenshots {
		lines = append(lines, "![screenshot](/api/attachments/"+id+")")
	}
	return strings.Join(append(parts, strings.Join(lines, "\n")), "\n\n"), nil
}

// note is the report's written part as the test history shows it: what was checked, then each section under a bold label.
func (r TestReport) note() string {
	var parts []string
	for _, line := range r.Checked {
		if text := strings.TrimSpace(line); text != "" {
			parts = append(parts, "- "+text)
		}
	}
	for _, sec := range [][2]string{{"Steps to reproduce", r.Steps}, {"Expected result", r.Expected}, {"Actual result", r.Actual}} {
		if text := strings.TrimSpace(sec[1]); text != "" {
			parts = append(parts, "**"+sec[0]+"**\n"+text)
		}
	}
	return strings.Join(parts, "\n")
}

// TestTarget resolves where to test a ticket from its linked branches; production is never offered.
func (s *Service) TestTarget(ctx context.Context, id string) (TestTarget, error) {
	return readOf(ctx, s, id, s.TestTargetOf)
}

// TestTargetOf is TestTarget for a ticket already loaded.
func (s *Service) TestTargetOf(ctx context.Context, t *Ticket) (TestTarget, error) {
	if err := s.require(ctx, t.ProjectID, permissions.TicketsRead); err != nil {
		return TestTarget{}, fmt.Errorf("test target for ticket %s: %w", t.ID, err)
	}
	branches, err := s.repo.ListBranchLinks(ctx, t.ID)
	if err != nil {
		return TestTarget{}, fmt.Errorf("test target for ticket %s: %w", t.ID, err)
	}
	target, err := s.testing.Targets.ResolveTestTarget(ctx, t.ProjectID, branches)
	if err != nil {
		return TestTarget{}, fmt.Errorf("test target for ticket %s: %w", t.ID, err)
	}
	return target, nil
}

// TestPass moves the ticket to the first done-stage column, fills an empty Tester, and posts who passed it, with the
// report's evidence, to its thread.
func (s *Service) TestPass(ctx context.Context, id string, report TestReport, viaMCP bool) (*Ticket, error) {
	viaMCP = agentRecords(ctx, viaMCP)
	if report.Classification != "" {
		return nil, fmt.Errorf("%w: only a failed result takes a classification", apperrs.ErrInvalid)
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if err := s.refuseMerged(ctx, t); err != nil {
		return nil, err
	}
	done, err := s.firstOfStage(ctx, t.ProjectID, StageDone)
	if err != nil {
		return nil, err
	}
	tester, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}
	target, err := s.TestTarget(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.linkTraces(ctx, t.ID, &report); err != nil {
		return nil, err
	}
	body, err := report.markdown(passedMessage(signedBy(tester, viaMCP), target.URL), target, viaMCP)
	if err != nil {
		return nil, err
	}
	if t.Tester == "" {
		if _, err := s.SetPerson(ctx, id, RoleTester, tester); err != nil {
			return nil, err
		}
	}
	heads, err := s.headsNow(ctx, id)
	if err != nil {
		return nil, err
	}
	moved, err := s.transition(ctx, id, done, testActor(ctx, viaMCP), "", testedEvent(ids.New(), TopicTestPassed, tester, body, report, heads, target, testActor(ctx, viaMCP), false))
	if err != nil {
		return nil, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	if err := s.testing.Threads.PostToTicketThread(ctx, moved, actor.ID, body); err != nil {
		return nil, fmt.Errorf("post test result to ticket %s: %w", id, err)
	}
	return moved, nil
}

func passedMessage(tester, url string) string {
	if url == "" {
		return "Passed by " + tester
	}
	return "Passed by " + tester + " on " + url
}

// TestFail moves the ticket back to progress and posts the report to its thread; a done ticket is never reopened (ADR 0064).
func (s *Service) TestFail(ctx context.Context, id string, report TestReport, viaMCP bool) (*Ticket, error) {
	viaMCP = agentRecords(ctx, viaMCP)
	tester, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkLabel(report.Classification, false); err != nil {
		return nil, err
	}
	if strings.TrimSpace(report.Actual) == "" {
		return nil, fmt.Errorf("%w: actual result is required: say what went wrong", apperrs.ErrInvalid)
	}
	heading := "Test failed"
	if viaMCP {
		heading += " by " + signedBy(tester, viaMCP)
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if err := s.refuseDone(ctx, t); err != nil {
		return nil, err
	}
	target, err := s.TestTarget(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.linkTraces(ctx, t.ID, &report); err != nil {
		return nil, err
	}
	body, err := report.markdown(heading, target, viaMCP)
	if err != nil {
		return nil, err
	}
	progress, err := s.firstOfStage(ctx, t.ProjectID, StageProgress)
	if err != nil {
		return nil, err
	}
	heads, err := s.headsNow(ctx, id)
	if err != nil {
		return nil, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	resultID := ids.New()
	evts := []func(Ticket) eventbus.OutboxEvent{testedEvent(resultID, TopicTestFailed, tester, body, report, heads, target, testActor(ctx, viaMCP), onOwnDevice(ctx))}
	if report.Classification != "" {
		evts = append(evts, classifiedEvent(resultID, report.Classification, testActor(ctx, viaMCP)))
	}
	moved, err := s.failMove(ctx, t, progress, report.Classification, testActor(ctx, viaMCP), evts)
	if err != nil {
		return nil, err
	}
	if err := s.testing.Threads.PostToTicketThread(ctx, moved, actor.ID, body); err != nil {
		return nil, fmt.Errorf("post test result to ticket %s: %w", id, err)
	}
	return moved, nil
}

// maxTraces caps the traces one result names, since each is read whole to check it.
const maxTraces = 5

// checkScreenshots refuses a result that shows an id which is no image on the ticket: an agent's pass needs a
// screenshot, and a made-up id would stand in for one.
func (s *Service) checkScreenshots(ctx context.Context, ticketID string, r TestReport) error {
	for _, id := range r.Screenshots {
		if !attachmentID.MatchString(id) {
			return fmt.Errorf("%w: screenshot %q is not an attachment id", apperrs.ErrInvalid, id)
		}
	}
	if s.testing.Screenshots == nil {
		return nil
	}
	return s.testing.Screenshots.RequireImages(ctx, ticketID, r.Screenshots)
}

// linkTraces checks the result's files: each screenshot is an image on this ticket, and each named trace, once, is a
// Playwright trace on it, whose download link is kept for the message.
func (s *Service) linkTraces(ctx context.Context, ticketID string, r *TestReport) error {
	if err := s.checkScreenshots(ctx, ticketID, *r); err != nil {
		return err
	}
	seen := map[string]bool{}
	r.Traces = slices.DeleteFunc(slices.Clone(r.Traces), func(id string) bool { dup := seen[id]; seen[id] = true; return dup })
	if len(r.Traces) > maxTraces {
		return fmt.Errorf("%w: a test result names at most %d traces, got %d", apperrs.ErrInvalid, maxTraces, len(r.Traces))
	}
	for _, id := range r.Traces {
		if !attachmentID.MatchString(id) {
			return fmt.Errorf("%w: trace %q is not an attachment id", apperrs.ErrInvalid, id)
		}
		if s.testing.Traces == nil {
			return fmt.Errorf("%w: traces cannot be read here", apperrs.ErrInvalid)
		}
		name, err := s.testing.Traces.TraceName(ctx, ticketID, id)
		if err != nil {
			return err
		}
		r.traceLinks = append(r.traceLinks, "["+linkText.Replace(name)+"](/api/attachments/"+id+")")
	}
	return nil
}

// linkText keeps a file's name from closing or opening markdown around its link.
var linkText = strings.NewReplacer("[", "(", "]", ")", "\n", " ", "`", "'")

func (s *Service) refuseDone(ctx context.Context, t *Ticket) error {
	if err := s.refuseMerged(ctx, t); err != nil {
		return err
	}
	stage, err := s.testing.Stages.StageOf(ctx, string(t.Status))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stage of ticket %s: %w", t.ID, err)
	}
	if stage == StageDone {
		return fmt.Errorf("%w: ticket %s is done and is never reopened; report a bug found in it instead", apperrs.ErrInvalid, t.ID)
	}
	return nil
}

func (s *Service) firstOfStage(ctx context.Context, projectID, stage string) (Status, error) {
	status, err := s.testing.Stages.FirstOfStage(ctx, projectID, stage)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", fmt.Errorf("%w: the project has no %s-stage column; add one on the board", apperrs.ErrInvalid, stage)
	}
	if err != nil {
		return "", fmt.Errorf("first %s column of project %s: %w", stage, projectID, err)
	}
	return status, nil
}

// caller is the acting person's login; a test result always names who tested.
func (s *Service) caller(ctx context.Context) (string, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return "", fmt.Errorf("%w: a test result needs a signed-in tester", apperrs.ErrUnauthorized)
	}
	return s.login(ctx, actor.ID), nil
}

// signedBy names a test result's tester; through MCP it reads as Nexul acting on their behalf, as a reporter does.
func signedBy(tester string, viaMCP bool) string {
	if viaMCP {
		return "Nexul · from " + tester
	}
	return tester
}

// testActor records a move made through MCP as user:mcp, the kind reporter gives a ticket filed that way.
func testActor(ctx context.Context, viaMCP bool) Actor {
	actor := ActorOf(ctx)
	if viaMCP && actor.Kind == ActorKindUser {
		actor.Kind = ActorKindUserMCP
	}
	return actor
}

// failMove sends the ticket back to progress with evts, unless the fail is labelled other than a product bug: then it
// stays in its column and evts are published alone.
func (s *Service) failMove(ctx context.Context, t *Ticket, progress Status, label string, actor Actor, evts []func(Ticket) eventbus.OutboxEvent) (*Ticket, error) {
	if label == "" || label == LabelProductBug {
		return s.transition(ctx, t.ID, progress, actor, "", evts...)
	}
	return t, s.publishResult(ctx, *t, evts)
}

// publishResult records a test result's events on t without moving it.
func (s *Service) publishResult(ctx context.Context, t Ticket, evts []func(Ticket) eventbus.OutboxEvent) error {
	if !s.evidenceWired() {
		return fmt.Errorf("%w: a test result that moves no ticket needs the evidence store", apperrs.ErrInvalid)
	}
	out := make([]eventbus.OutboxEvent, 0, len(evts))
	for _, build := range evts {
		out = append(out, build(t))
	}
	if err := s.evidence.Store.Publish(ctx, out...); err != nil {
		return fmt.Errorf("record test result on ticket %s: %w", t.ID, err)
	}
	return nil
}

// TestLabel is a failed result's label with who set it; Person is a person on their own signed-in device.
type TestLabel struct {
	Label  string
	By     string
	Person bool
}

// agentRecords says a result is an agent's: one over MCP, or one any token records over HTTP. Only a person in their
// own browser session gives their own verdict.
func agentRecords(ctx context.Context, viaMCP bool) bool {
	return viaMCP || !onOwnDevice(ctx)
}

// onOwnDevice says the caller is a person signed in as themselves, whose label only another such person may change.
func onOwnDevice(ctx context.Context) bool {
	a, ok := identity.ActorFromCtx(ctx)
	return ok && a.OnOwnDevice()
}

// ClassifyTest labels one of a ticket's failed test results. A token, app or agent may label an unlabelled result or
// change a label no person set; a person's label is changed only by a person on their own device. Labelling the newest
// result a product bug sends the ticket back to progress in the same write, as a fail with that label would.
func (s *Service) ClassifyTest(ctx context.Context, id, resultID, label string, viaMCP bool) (*Ticket, error) {
	viaMCP = agentRecords(ctx, viaMCP)
	if err := checkLabel(label, true); err != nil {
		return nil, err
	}
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, err
	}
	if !s.evidenceWired() {
		return nil, fmt.Errorf("%w: test results are not recorded on this server", apperrs.ErrInvalid)
	}
	by, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}
	actor := testActor(ctx, viaMCP)
	move, err := s.productBugMove(ctx, t, resultID, label, actor)
	if err != nil {
		return nil, err
	}
	err = s.evidence.Store.ClassifyTest(ctx, t.ID, resultID, TestLabel{Label: label, By: by, Person: onOwnDevice(ctx)}, move,
		classifiedEvent(resultID, label, actor)(*t), evidenceChanged(t.ID, t.ProjectID, EvidenceTest, ""))
	if err != nil {
		return nil, fmt.Errorf("label test result on ticket %s: %w", id, err)
	}
	if move == nil {
		return t, nil
	}
	return s.repo.GetByID(ctx, t.ID)
}

// productBugMove is the move back to progress that labelling the newest result a product bug makes; nil when the
// label is another, the result is not the newest, or the ticket is already in progress or done.
func (s *Service) productBugMove(ctx context.Context, t *Ticket, resultID, label string, actor Actor) (*StatusMove, error) {
	if label != LabelProductBug {
		return nil, nil
	}
	tests, err := s.evidence.Store.TestHistory(ctx, t.ID)
	if err != nil || len(tests) == 0 || tests[0].ID != resultID {
		return nil, err
	}
	stage, err := s.testing.Stages.StageOf(ctx, string(t.Status))
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, err
	}
	if stage == StageDone || stage == StageProgress {
		return nil, nil
	}
	progress, err := s.firstOfStage(ctx, t.ProjectID, StageProgress)
	if err != nil {
		return nil, err
	}
	m := s.planMove(ctx, t, progress, actor, "")
	return &m, nil
}

func classifiedEvent(resultID, label string, actor Actor) func(Ticket) eventbus.OutboxEvent {
	return func(t Ticket) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicTestClassified, Payload: ClassifiedEvent{Ticket: t, ResultID: resultID, Classification: label, Actor: actor}}
	}
}

func testedEvent(id, topic, tester, body string, report TestReport, heads []string, target TestTarget, actor Actor, person bool) func(Ticket) eventbus.OutboxEvent {
	return func(t Ticket) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: topic, Payload: TestedEvent{
			Ticket: t, Tester: tester, Report: body, Note: report.note(), Actor: actor, Screenshots: report.Screenshots, Heads: heads,
			DeployID: target.DeployID, Commit: target.Commit, Classification: report.Classification, ClassifiedByPerson: person && report.Classification != "",
		}}
	}
}

func commitSuffix(commit string) string {
	if commit == "" {
		return ""
	}
	return " at commit `" + commit[:min(len(commit), 7)] + "`"
}
