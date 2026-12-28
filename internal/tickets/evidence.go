package tickets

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
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Kinds of recorded evidence.
const (
	EvidenceTest = "test"
	EvidenceNote = "note"
)

// Evidence is what a ticket shows a reviewer about its change: the CI checks on each linked pull request, the newest
// test result and the newest agent note, each naming the commits it applies to (ADR 0225), every test result newest
// first (ADR 0251), and its CI test reports (ADR 0280).
type Evidence struct {
	Heads  []string      `json:"heads"`
	Checks []PRCheck     `json:"checks"`
	Test   *EvidenceItem `json:"test,omitempty"`
	Note   *EvidenceItem `json:"note,omitempty"`
	// Checklist counts the body's definition-of-done lines; open lines keep the block from proven (ADR 0258).
	Checklist *Checklist     `json:"checklist,omitempty"`
	Proven    bool           `json:"proven"`
	Tests     []EvidenceItem `json:"tests"`
	// Reports are each suite's newest CI report on the heads or linked branches (ADR 0280); they never count toward Proven.
	Reports []CIReport `json:"reports"`
}

// PRCheck is a linked pull request's CI state on its newest commit: none, pending, passing or failing (ADR 0218).
type PRCheck struct {
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	State     string `json:"state"`
	HeadSHA   string `json:"head_sha,omitempty"`
	FailedURL string `json:"failed_url,omitempty"`
}

// EvidenceItem is one recorded test result or note; Heads are the pull request heads it was recorded on, and Stale is
// set once those moved. A test's DeployID and Commit name the deploy it was made against, read by the server.
type EvidenceItem struct {
	ID          string    `json:"id"`
	TicketID    string    `json:"-"`
	Kind        string    `json:"kind" enum:"test,note"`
	Passed      bool      `json:"passed"`
	ByAgent     bool      `json:"by_agent"`
	Author      string    `json:"author"`
	Summary     string    `json:"summary"`
	Heads       []string  `json:"heads"`
	Stale       bool      `json:"stale"`
	MessageID   string    `json:"message_id,omitempty"`
	Attachments []string  `json:"attachments"`
	CreatedAt   time.Time `json:"created_at"`
	DeployID    string    `json:"deploy_id,omitempty"`
	Commit      string    `json:"commit,omitempty"`
	Note        string    `json:"note,omitempty"`
	// Classification is a failed result's label (ADR 0284); empty when nobody set one.
	Classification string `json:"classification,omitempty" enum:",product_bug,flaky,environment,test_data,infra"`
	// ClassifiedBy is the login of the person who set the label from their own device, which only a person may change;
	// empty for a label a token, app or agent set (ClassifiedByPerson false).
	ClassifiedBy       string `json:"classified_by,omitempty"`
	ClassifiedByPerson bool   `json:"-"`
	// DoneBody is the ticket's body where it may hold a Definition of done, set by a board's candidate read only.
	DoneBody string `json:"-"`
}

// Announce makes the events a new test result's place among the ticket's others calls for; before and after are the
// results just before and after it by (created_at, id), nil at either end.
type Announce func(before, after *EvidenceItem) []eventbus.OutboxEvent

// EvidenceStore keeps recorded evidence; writes carry outbox events.
type EvidenceStore interface {
	// RecordEvidence inserts item once by its id, with evts and what announce, when given, makes of its neighbours, in
	// one transaction; a second insert of the same id writes nothing, events included.
	RecordEvidence(ctx context.Context, item EvidenceItem, announce Announce, evts ...eventbus.OutboxEvent) error
	// LatestEvidence returns each ticket's newest test and newest note whose message is not deleted.
	LatestEvidence(ctx context.Context, ticketIDs []string) (map[string][]EvidenceItem, error)
	// ClassifyTest sets a ticket's failed test result's label with evts and move, when set, in one transaction: ErrNotFound
	// when it has no such failed result, ErrForbidden when a person set the label and l is not a person's.
	ClassifyTest(ctx context.Context, ticketID, resultID string, l TestLabel, move *StatusMove, evts ...eventbus.OutboxEvent) error
	// TestHistory returns a ticket's newest test results, newest first, up to 100.
	TestHistory(ctx context.Context, ticketID string) ([]EvidenceItem, error)
	// LatestEvidenceInProject is LatestEvidence for the tickets of a project that can be proven: those with a test result and a note.
	LatestEvidenceInProject(ctx context.Context, projectID string) (map[string][]EvidenceItem, error)
	// TicketOfThread returns the ticket a conversation is the thread of, or ErrNotFound.
	TicketOfThread(ctx context.Context, conversationID string) (ticketID, projectID string, err error)
	// Publish writes outbox events with no other change.
	Publish(ctx context.Context, evts ...eventbus.OutboxEvent) error
}

// PRChecks reads the checks mirrored on tickets' pull requests, without importing codereview (ADR 0017); the caller
// has already read the tickets.
type PRChecks interface {
	ChecksOf(ctx context.Context, ticketIDs []string) (map[string][]PRCheck, error)
}

// EvidenceSources is what the evidence block reads beside the ticket, wired in the composition root.
type EvidenceSources struct {
	Store  EvidenceStore
	Checks PRChecks
}

// SetEvidence wires the evidence block's store and check reader; unwired, a ticket reads no evidence and records none.
func (s *Service) SetEvidence(e EvidenceSources) { s.evidence = e }

func (s *Service) evidenceWired() bool { return s.evidence.Store != nil && s.evidence.Checks != nil }

// Evidence gathers a ticket's proof of work in the same few statements however many pull requests and notes it has.
func (s *Service) Evidence(ctx context.Context, id string) (*Evidence, error) {
	return readOf(ctx, s, id, s.EvidenceOf)
}

// EvidenceOf is Evidence for a ticket already loaded.
func (s *Service) EvidenceOf(ctx context.Context, t *Ticket) (*Evidence, error) {
	if err := s.require(ctx, t.ProjectID, permissions.TicketsRead); err != nil {
		return nil, fmt.Errorf("evidence of ticket %s: %w", t.ID, err)
	}
	if !s.evidenceWired() {
		return nil, nil
	}
	out, err := s.evidenceOf(ctx, []string{t.ID}, nil, map[string]string{t.ID: t.Body})
	if err != nil {
		return nil, fmt.Errorf("evidence of ticket %s: %w", t.ID, err)
	}
	e := out[t.ID]
	if e.Tests, err = s.evidence.Store.TestHistory(ctx, t.ID); err != nil {
		return nil, fmt.Errorf("test history of ticket %s: %w", t.ID, err)
	}
	for i := range e.Tests {
		e.Tests[i].Stale = !slices.Equal(e.Tests[i].Heads, e.Heads)
	}
	if e.Reports, err = s.ciReportsOf(ctx, t, e); err != nil {
		return nil, fmt.Errorf("ci reports of ticket %s: %w", t.ID, err)
	}
	return e, nil
}

// ProvenTickets names the tickets of a project whose checks pass and whose newest test passed and newest note were
// both recorded on the current heads, for the board's marker.
func (s *Service) ProvenTickets(ctx context.Context, projectID string) (map[string]bool, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, fmt.Errorf("proven tickets of project %s: %w", projectID, err)
	}
	if !s.evidenceWired() {
		return map[string]bool{}, nil
	}
	items, err := s.evidence.Store.LatestEvidenceInProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("proven tickets of project %s: %w", projectID, err)
	}
	var candidates []string
	for id, its := range items {
		test, note := pickEvidence(its)
		if test != nil && test.Passed && note != nil {
			candidates = append(candidates, id)
		}
	}
	out := map[string]bool{}
	if len(candidates) == 0 {
		return out, nil
	}
	bodies := make(map[string]string, len(candidates))
	for _, id := range candidates {
		bodies[id] = items[id][0].DoneBody
	}
	all, err := s.evidenceOf(ctx, candidates, items, bodies)
	if err != nil {
		return nil, fmt.Errorf("proven tickets of project %s: %w", projectID, err)
	}
	for id, e := range all {
		if e.Proven {
			out[id] = true
		}
	}
	return out, nil
}

// evidenceOf builds each ticket's evidence from three batched reads; items, when given, are its recorded evidence
// already read, and bodies are the tickets' bodies, read with them.
func (s *Service) evidenceOf(ctx context.Context, ticketIDs []string, items map[string][]EvidenceItem, bodies map[string]string) (map[string]*Evidence, error) {
	links, err := s.repo.ListPRLinksBatch(ctx, ticketIDs)
	if err != nil {
		return nil, err
	}
	checks, err := s.evidence.Checks.ChecksOf(ctx, ticketIDs)
	if err != nil {
		return nil, err
	}
	if items == nil {
		if items, err = s.evidence.Store.LatestEvidence(ctx, ticketIDs); err != nil {
			return nil, err
		}
	}
	out := make(map[string]*Evidence, len(ticketIDs))
	for _, id := range ticketIDs {
		out[id] = buildEvidence(links[id], checks[id], items[id], checklistOf(bodies[id]))
	}
	return out, nil
}

// buildEvidence reads the ticket's live pull requests (any not closed unmerged) as its change; a test or note recorded
// on other heads is stale, and the block is proven only when every live pull request's checks pass.
func buildEvidence(links []PRLink, checks []PRCheck, items []EvidenceItem, checklist *Checklist) *Evidence {
	e := &Evidence{Checks: liveChecks(links, checks), Checklist: checklist}
	e.Heads = headsOf(e.Checks)
	e.Test, e.Note = pickEvidence(items)
	for _, it := range []*EvidenceItem{e.Test, e.Note} {
		if it != nil {
			it.Stale = !slices.Equal(it.Heads, e.Heads)
		}
	}
	green := len(e.Checks) > 0 && !slices.ContainsFunc(e.Checks, func(c PRCheck) bool { return c.State != "passing" })
	// A pass on a deploy of an older commit proves nothing about the head, even when recorded while the head stood (ADR 0234).
	deployed := e.Test != nil && (e.Test.Commit == "" || slices.Contains(e.Heads, e.Test.Commit))
	e.Proven = green && deployed && e.Test.Passed && !e.Test.Stale && e.Note != nil && !e.Note.Stale
	e.Proven = e.Proven && (checklist == nil || checklist.Done == checklist.Total)
	return e
}

// liveChecks pairs each pull request not closed unmerged with its mirrored checks; its head is its runs' commit, else the one it was linked at.
func liveChecks(links []PRLink, checks []PRCheck) []PRCheck {
	out := []PRCheck{}
	for _, l := range links {
		if l.State == PRStateClosed {
			continue
		}
		c := PRCheck{Owner: l.Owner, Repo: l.Repo, Number: l.Number, State: "none", HeadSHA: l.SHA}
		if i := slices.IndexFunc(checks, func(c PRCheck) bool { return c.Owner == l.Owner && c.Repo == l.Repo && c.Number == l.Number }); i >= 0 {
			c.State, c.FailedURL = checks[i].State, checks[i].FailedURL
			if checks[i].HeadSHA != "" {
				c.HeadSHA = checks[i].HeadSHA
			}
		}
		out = append(out, c)
	}
	return out
}

func pickEvidence(items []EvidenceItem) (test, note *EvidenceItem) {
	for i := range items {
		switch items[i].Kind {
		case EvidenceTest:
			test = &items[i]
		case EvidenceNote:
			note = &items[i]
		}
	}
	return test, note
}

// headsOf is the sorted set of the pull requests' head commits.
func headsOf(checks []PRCheck) []string {
	heads := []string{}
	for _, c := range checks {
		if c.HeadSHA != "" && !slices.Contains(heads, c.HeadSHA) {
			heads = append(heads, c.HeadSHA)
		}
	}
	slices.Sort(heads)
	return heads
}

// headsNow is currentHeads for a test result being made, empty where evidence is not wired.
func (s *Service) headsNow(ctx context.Context, ticketID string) ([]string, error) {
	if !s.evidenceWired() {
		return []string{}, nil
	}
	heads, err := s.currentHeads(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("heads of ticket %s: %w", ticketID, err)
	}
	return heads, nil
}

// currentHeads reads a ticket's heads now, for a piece of evidence being recorded.
func (s *Service) currentHeads(ctx context.Context, ticketID string) ([]string, error) {
	links, err := s.repo.ListPRLinksBatch(ctx, []string{ticketID})
	if err != nil {
		return nil, err
	}
	checks, err := s.evidence.Checks.ChecksOf(ctx, []string{ticketID})
	if err != nil {
		return nil, err
	}
	return buildEvidence(links[ticketID], checks[ticketID], nil, nil).Heads, nil
}

// HandleTestResult is registered on ticket.test_passed and ticket.test_failed; it records the result on the current heads.
func (s *Service) HandleTestResult(ctx context.Context, ev eventbus.Event) error {
	if !s.evidenceWired() {
		return nil
	}
	var e TestedEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(err)
	}
	heading, _, _ := strings.Cut(e.Report, "\n")
	item := EvidenceItem{
		ID: ev.ID, TicketID: e.Ticket.ID, Kind: EvidenceTest, Passed: ev.Topic == TopicTestPassed,
		ByAgent: strings.HasSuffix(e.Actor.Kind, ":mcp"), Author: e.Tester, Summary: heading,
		Attachments: e.Screenshots, CreatedAt: ev.Timestamp.UTC(), Heads: e.Heads, DeployID: e.DeployID, Commit: e.Commit, Note: e.Note,
		Classification: e.Classification,
	}
	if e.Classification != "" {
		item.ClassifiedBy, item.ClassifiedByPerson = e.Tester, e.ClassifiedByPerson
	}
	if ev.Timestamp.IsZero() {
		item.CreatedAt = s.now().UTC()
	}
	// A result names the heads it was made on, so a retried or replayed event never lands on a later commit; one
	// published before results carried them names none.
	if item.Heads == nil {
		item.Heads = []string{}
	}
	return s.store(ctx, item, e.Ticket.ProjectID, regressions(e.Ticket, item))
}

// regressions announces a fail right after a pass in the rows' order, whichever of the two is handled last, since the
// two topics' handlers run apart; a fail after a fail says nothing new.
func regressions(t Ticket, item EvidenceItem) Announce {
	return func(before, after *EvidenceItem) []eventbus.OutboxEvent {
		pass, fail := before, &item
		if item.Passed {
			pass, fail = &item, after
		}
		if pass == nil || fail == nil || !pass.Passed || fail.Passed {
			return nil
		}
		p := *pass
		p.Stale = !slices.Equal(p.Heads, fail.Heads)
		return []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicTestRegressed, Payload: RegressedEvent{Ticket: t, Fail: *fail, Pass: p}}}
	}
}

// noteMessage is the slice of chat.message.created tickets reads, declared here so tickets stays decoupled from chat.
type noteMessage struct {
	Message struct {
		ID             string    `json:"id"`
		ConversationID string    `json:"conversation_id"`
		AuthorID       string    `json:"author_id"`
		Body           string    `json:"body"`
		AttachmentID   string    `json:"attachment_id"`
		CreatedAt      time.Time `json:"created_at"`
	} `json:"message"`
}

// HandleNotePosted is registered on chat.message.created; a note on a ticket's thread is recorded on the current heads.
func (s *Service) HandleNotePosted(ctx context.Context, ev eventbus.Event) error {
	if !s.evidenceWired() {
		return nil
	}
	var e noteMessage
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(err)
	}
	m := e.Message
	if m.AttachmentID == "" {
		return nil
	}
	ticketID, projectID, err := s.evidence.Store.TicketOfThread(ctx, m.ConversationID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return apperrs.Retryable(err)
	}
	item := EvidenceItem{
		ID: "note-" + m.ID, TicketID: ticketID, Kind: EvidenceNote, ByAgent: true, Author: s.login(ctx, m.AuthorID),
		Summary: m.Body, MessageID: m.ID, Attachments: []string{m.AttachmentID}, CreatedAt: m.CreatedAt.UTC(),
	}
	return s.record(ctx, item, projectID)
}

// record stores item on the ticket's heads now: a note's event carries none.
func (s *Service) record(ctx context.Context, item EvidenceItem, projectID string) error {
	heads, err := s.currentHeads(ctx, item.TicketID)
	if err != nil {
		return apperrs.Retryable(err)
	}
	item.Heads = heads
	return s.store(ctx, item, projectID, nil)
}

func (s *Service) store(ctx context.Context, item EvidenceItem, projectID string, announce Announce) error {
	if item.Attachments == nil {
		item.Attachments = []string{}
	}
	if err := s.evidence.Store.RecordEvidence(ctx, item, announce, evidenceChanged(item.TicketID, projectID, item.Kind, "")); err != nil {
		return apperrs.Retryable(fmt.Errorf("record %s evidence on ticket %s: %w", item.Kind, item.TicketID, err))
	}
	return nil
}

// topicReviewStatusChanged is codereview's, named here as tickets may not import it (ADR 0017).
const topicReviewStatusChanged = "review.status_changed"

// checksChanged is the slice of review.checks_changed and review.status_changed tickets reads; repo is owner/name.
type checksChanged struct {
	Repo     string `json:"repo"`
	PRNumber int    `json:"pr_number"`
	HeadSHA  string `json:"head_sha"`
}

// HandleChecksChanged is registered on review.checks_changed: a pull request's checks or head moved, so each linked
// ticket's evidence may have gone stale or green. On review.status_changed it says a review moved, which moves lanes.
func (s *Service) HandleChecksChanged(ctx context.Context, ev eventbus.Event) error {
	if !s.evidenceWired() {
		return nil
	}
	var e checksChanged
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(err)
	}
	owner, repo, ok := strings.Cut(e.Repo, "/")
	if !ok || e.PRNumber < 1 {
		return apperrs.Fatal(fmt.Errorf("%s names no pull request: %q #%d", ev.Topic, e.Repo, e.PRNumber))
	}
	cause := "checks"
	if ev.Topic == topicReviewStatusChanged {
		cause = "review"
	}
	ticketIDs, err := s.repo.ListIDsByPR(ctx, owner, repo, e.PRNumber)
	if err != nil {
		return apperrs.Retryable(err)
	}
	evts := make([]eventbus.OutboxEvent, 0, len(ticketIDs))
	for _, id := range ticketIDs {
		t, err := s.repo.GetByID(ctx, id)
		if errors.Is(err, apperrs.ErrNotFound) {
			continue
		}
		if err != nil {
			return apperrs.Retryable(err)
		}
		evts = append(evts, evidenceChanged(id, t.ProjectID, cause, e.HeadSHA))
	}
	if len(evts) == 0 {
		return nil
	}
	if err := s.evidence.Store.Publish(ctx, evts...); err != nil {
		return apperrs.Retryable(err)
	}
	return nil
}

// announceEvidence publishes ticket.evidence_changed for a change that records no evidence but changes what it reads:
// a pull request linked, unlinked or closed, or a branch linked or unlinked.
func (s *Service) announceEvidence(ctx context.Context, t *Ticket) error {
	if !s.evidenceWired() {
		return nil
	}
	return s.evidence.Store.Publish(ctx, evidenceChanged(t.ID, t.ProjectID, "link", ""))
}

// HandleMessageDeleted is registered on chat.message.deleted: a deleted note on a ticket's thread leaves its evidence.
func (s *Service) HandleMessageDeleted(ctx context.Context, ev eventbus.Event) error {
	if !s.evidenceWired() {
		return nil
	}
	var e struct {
		ConversationID string `json:"conversation_id"`
	}
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(err)
	}
	ticketID, projectID, err := s.evidence.Store.TicketOfThread(ctx, e.ConversationID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return apperrs.Retryable(err)
	}
	if err := s.evidence.Store.Publish(ctx, evidenceChanged(ticketID, projectID, EvidenceNote, "")); err != nil {
		return apperrs.Retryable(err)
	}
	return nil
}

func evidenceChanged(ticketID, projectID, cause, headSHA string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicEvidenceChanged, Payload: EvidenceChangedEvent{
		TicketID: ticketID, ProjectID: projectID, Cause: cause, HeadSHA: headSHA,
	}}
}
