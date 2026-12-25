package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// topicDocUpdated mirrors the docs domain's topic (ADR 0017).
const topicDocUpdated = "doc.updated"

// maxRunbooks bounds what stack_get hands an agent with every read of the stack.
const maxRunbooks = 5

// Runbook is a doc of a stack's project that holds the team's steps for it (ADR 0230). It is only ever text: a step
// that runs something runs through that action's own path, by whoever holds its permission.
type Runbook struct {
	DocID string `json:"doc_id"`
	Title string `json:"title"`
	// Snippet is the doc's first lines, as its list preview stores them.
	Snippet string `json:"snippet"`
	// Body is the doc as markdown, read only for an agent.
	Body string `json:"-"`
}

// RunbookRepo stores which docs are a stack's runbooks; a change writes evts in its transaction.
type RunbookRepo interface {
	// List is the stack's runbooks in the order they were linked, only live docs of its project, without their bodies.
	List(ctx context.Context, stackID string) ([]Runbook, error)
	// Bodies reads docIDs as markdown, by doc id.
	Bodies(ctx context.Context, docIDs []string) (map[string]string, error)
	// Add links a live doc of the stack's project; any other doc is ErrNotFound, and one linked already stays as it is.
	Add(ctx context.Context, stackID, docID string, at time.Time, evts ...eventbus.OutboxEvent) error
	Remove(ctx context.Context, stackID, docID string, evts ...eventbus.OutboxEvent) error
	// Announce writes event for each stack that links docID, whatever state the doc is in, and returns how many do.
	Announce(ctx context.Context, docID string, event func(*Stack) eventbus.OutboxEvent) (int, error)
}

// RunbookAccess answers who may read a runbook's doc (the access domain, ADR 0017).
type RunbookAccess interface {
	// Readable is which of docIDs, all in projectID, the caller may read; access that can't be read is an error, not a no.
	Readable(ctx context.Context, projectID string, docIDs []string) (map[string]bool, error)
	// OpenToTicketReaders is which of docIDs everyone who reads projectID's tickets may read too.
	OpenToTicketReaders(ctx context.Context, projectID string, docIDs []string) (map[string]bool, error)
}

// SetRunbooks wires runbook storage and doc access; unset, no stack has runbooks.
func (s *Service) SetRunbooks(repo RunbookRepo, access RunbookAccess) {
	s.runbooks, s.runbookAccess = repo, access
}

// Runbooks is the stack's runbooks the caller may read, needing stacks:read; a doc they can't open leaves no trace.
// bodies adds each one's markdown, for an agent diagnosing the stack.
func (s *Service) Runbooks(ctx context.Context, stackID string, bodies bool) ([]Runbook, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	return s.readableRunbooks(ctx, stack, bodies)
}

func (s *Service) readableRunbooks(ctx context.Context, stack *Stack, bodies bool) ([]Runbook, error) {
	if s.runbooks == nil || stack.ProjectID == "" {
		return []Runbook{}, nil
	}
	all, err := s.runbooks.List(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list runbooks of stack %s: %w", stack.ID, err)
	}
	can, err := s.runbookAccess.Readable(ctx, stack.ProjectID, runbookDocIDs(all))
	if err != nil {
		return nil, fmt.Errorf("list runbooks of stack %s: %w", stack.ID, err)
	}
	readable := slices.DeleteFunc(all, func(r Runbook) bool { return !can[r.DocID] })
	if !bodies || len(readable) == 0 {
		return readable, nil
	}
	// Read after the filter, so a doc the caller can't open is never read for them, nor named in an error.
	md, err := s.runbooks.Bodies(ctx, runbookDocIDs(readable))
	if err != nil {
		return nil, fmt.Errorf("read runbooks of stack %s: %w", stack.ID, err)
	}
	for i := range readable {
		readable[i].Body = md[readable[i].DocID]
	}
	return readable, nil
}

// AddRunbook links a doc of the stack's project the caller may read, needing stacks:write, and returns the runbooks
// they may read; linking one twice changes nothing.
func (s *Service) AddRunbook(ctx context.Context, stackID, docID string) ([]Runbook, error) {
	stack, docID, err := s.runbookChange(ctx, stackID, docID)
	if err != nil {
		return nil, err
	}
	can, err := s.runbookAccess.Readable(ctx, stack.ProjectID, []string{docID})
	if err != nil {
		return nil, fmt.Errorf("add runbook %s to stack %s: %w", docID, stack.ID, err)
	}
	if !can[docID] {
		return nil, notARunbookDoc(docID)
	}
	defer s.adding.Take(stack.ID)()
	all, err := s.runbooks.List(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list runbooks of stack %s: %w", stack.ID, err)
	}
	if slices.Contains(runbookDocIDs(all), docID) {
		return s.readableRunbooks(ctx, stack, false)
	}
	// The cap counts runbooks the caller may not see, so the refusal names no count.
	if len(all) >= maxRunbooks {
		return nil, fmt.Errorf("%w: this stack cannot take another runbook; remove one first", apperrs.ErrInvalid)
	}
	err = s.runbooks.Add(ctx, stack.ID, docID, s.now().UTC(), runbooksChanged(stack))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, notARunbookDoc(docID)
	}
	if err != nil {
		return nil, fmt.Errorf("add runbook %s to stack %s: %w", docID, stack.ID, err)
	}
	return s.readableRunbooks(ctx, stack, false)
}

// RemoveRunbook unlinks a doc from the stack, needing stacks:write, and returns the runbooks the caller may read; the
// doc itself is untouched, and one that was not linked changes nothing.
func (s *Service) RemoveRunbook(ctx context.Context, stackID, docID string) ([]Runbook, error) {
	stack, docID, err := s.runbookChange(ctx, stackID, docID)
	if err != nil {
		return nil, err
	}
	if err := s.runbooks.Remove(ctx, stack.ID, docID, runbooksChanged(stack)); err != nil {
		return nil, fmt.Errorf("remove runbook %s from stack %s: %w", docID, stack.ID, err)
	}
	return s.readableRunbooks(ctx, stack, false)
}

// runbookChange loads the stack a runbook change is for, as someone who may write it.
func (s *Service) runbookChange(ctx context.Context, stackID, docID string) (*Stack, string, error) {
	docID = strings.TrimSpace(docID)
	if strings.TrimSpace(stackID) == "" || docID == "" {
		return nil, "", fmt.Errorf("%w: stack id and doc id are required", apperrs.ErrInvalid)
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, "", fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if s.runbooks == nil {
		return nil, "", fmt.Errorf("%w: runbooks are not available on this server", apperrs.ErrInvalid)
	}
	if stack.ProjectID == "" {
		return nil, "", fmt.Errorf("%w: only a stack in a project has runbooks", apperrs.ErrInvalid)
	}
	return stack, docID, nil
}

// runbookDocs is how each linked doc last stood, so an edit of its text announces nothing.
type runbookDocs struct {
	mu   sync.Mutex
	last map[string]string
}

// HandleRunbookDocChange consumes the doc events that can take a doc out of its stacks' runbooks, for everyone or for one
// reader, or put it back: the stacks that link it are read again. An open doc saves every few seconds, so of its updates
// only an archive, a restore or a rename counts, and the first since the server started, whose doc is not known yet.
func (s *Service) HandleRunbookDocChange(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		ID  string `json:"id"`
		Doc *struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Archived bool   `json:"archived"`
		} `json:"doc"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if s.runbooks == nil {
		return nil
	}
	docID, stands := p.ID, ""
	if p.Doc != nil {
		docID, stands = p.Doc.ID, fmt.Sprintf("%t %s", p.Doc.Archived, p.Doc.Title)
	}
	s.runbookDocs.mu.Lock()
	defer s.runbookDocs.mu.Unlock()
	if ev.Topic == topicDocUpdated && s.runbookDocs.last[docID] == stands {
		return nil
	}
	stacks, err := s.runbooks.Announce(ctx, docID, runbooksChanged)
	if err != nil {
		return fmt.Errorf("announce runbook doc %s: %w", docID, err)
	}
	if stacks == 0 {
		delete(s.runbookDocs.last, docID)
		return nil
	}
	if s.runbookDocs.last == nil {
		s.runbookDocs.last = map[string]string{}
	}
	s.runbookDocs.last[docID] = stands
	return nil
}

// runbooksChanged tells the stack's open pages to read it again.
func runbooksChanged(stack *Stack) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRunbooksChanged, Payload: RunbooksChangedEvent{StackID: stack.ID, ProjectID: stack.ProjectID}}
}

func notARunbookDoc(docID string) error {
	return fmt.Errorf("%w: doc %s is not a live doc of this stack's project that you can read; doc_list lists them", apperrs.ErrNotFound, docID)
}

// linkText keeps a title's brackets from closing its link early.
var linkText = strings.NewReplacer("[", `\[`, "]", `\]`)

func runbookDocIDs(runbooks []Runbook) []string {
	out := make([]string, len(runbooks))
	for i, r := range runbooks {
		out[i] = r.DocID
	}
	return out
}

// runbookSection lists, for a crash ticket's body, the stack's runbooks that everyone who reads the ticket may open:
// each as a doc chip and its first lines. A ticket is written once for all its readers, so any narrower doc is left out,
// and since runbooks are extra to the alert, one that can't be checked leaves the section out rather than the ticket.
func (s *Service) runbookSection(ctx context.Context, stack *Stack) string {
	if s.runbooks == nil || stack.ProjectID == "" {
		return ""
	}
	all, err := s.runbooks.List(ctx, stack.ID)
	if err != nil {
		slog.WarnContext(ctx, "crash ticket filed without runbooks", "stack_id", stack.ID, "error", err)
		return ""
	}
	if len(all) == 0 {
		return ""
	}
	open, err := s.runbookAccess.OpenToTicketReaders(ctx, stack.ProjectID, runbookDocIDs(all))
	if err != nil {
		slog.WarnContext(ctx, "crash ticket filed without runbooks", "stack_id", stack.ID, "error", err)
		return ""
	}
	var b strings.Builder
	for _, r := range all {
		if !open[r.DocID] {
			continue
		}
		fmt.Fprintf(&b, "\n- [%s](/docs/%s)", linkText.Replace(r.Title), r.DocID)
		if snippet := strings.TrimSpace(r.Snippet); snippet != "" {
			b.WriteString(": " + snippet)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\nRunbooks for this stack, the team's own steps:" + b.String()
}
