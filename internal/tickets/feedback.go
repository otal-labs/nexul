package tickets

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// FeedbackLabel marks the one open ticket that collects a doc's feedback reports (ADR 0235).
const FeedbackLabel = "doc-feedback"

// Report size caps, in characters.
const (
	MaxFeedbackText  = 4000
	MaxFeedbackQuote = 2000
	feedbackTitleLen = 80
)

// DocReport is a member's report that a doc is wrong; Quote is the passage it is about, empty for the whole doc.
type DocReport struct {
	DocID  string
	Text   string
	Quote  string
	ViaMCP bool
}

// FeedbackResult is the ticket a report landed on; Joined is true when it was added to an open one as a thread note.
type FeedbackResult struct {
	Ticket *Ticket `json:"ticket"`
	Joined bool    `json:"joined"`
}

// ReportDoc files a report on the doc's open feedback ticket as a note on its thread, or opens one in the doc's
// project, so repeated reports on a doc never become a ticket each. The caller must read the doc and write tickets.
func (s *Service) ReportDoc(ctx context.Context, r DocReport) (FeedbackResult, error) {
	r.DocID, r.Text, r.Quote = strings.TrimSpace(r.DocID), strings.TrimSpace(r.Text), strings.TrimSpace(r.Quote)
	if err := r.check(); err != nil {
		return FeedbackResult{}, err
	}
	if s.docs == nil || s.testing.Threads == nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s: doc feedback is not wired", r.DocID)
	}
	projectID, err := s.docs.ProjectOf(ctx, r.DocID)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s: %w", r.DocID, err)
	}
	if err := s.require(ctx, projectID, permissions.TicketsWrite); err != nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s: %w", r.DocID, err)
	}
	// One report at a time, so two at once on a doc with no open ticket open one between them.
	s.feedbackMu.Lock()
	defer s.feedbackMu.Unlock()
	// Only the doc's own project counts, so a labelled ticket elsewhere can't capture its reports.
	openID, err := s.repo.OpenFeedbackTicket(ctx, projectID, r.DocID)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s: %w", r.DocID, err)
	}
	if openID != "" {
		return s.joinFeedback(ctx, openID, r)
	}
	created, err := s.openFeedback(ctx, projectID, r)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s: %w", r.DocID, err)
	}
	return FeedbackResult{Ticket: created}, nil
}

func (r DocReport) check() error {
	if r.DocID == "" {
		return fmt.Errorf("%w: doc id is required", apperrs.ErrInvalid)
	}
	if r.Text == "" {
		return fmt.Errorf("%w: say what is wrong with the doc", apperrs.ErrInvalid)
	}
	if utf8.RuneCountInString(r.Text) > MaxFeedbackText {
		return fmt.Errorf("%w: a report takes at most %d characters", apperrs.ErrInvalid, MaxFeedbackText)
	}
	if utf8.RuneCountInString(r.Quote) > MaxFeedbackQuote {
		return fmt.Errorf("%w: a quoted passage takes at most %d characters", apperrs.ErrInvalid, MaxFeedbackQuote)
	}
	return nil
}

func (s *Service) joinFeedback(ctx context.Context, id string, r DocReport) (FeedbackResult, error) {
	t, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s: %w", r.DocID, err)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	if err := s.testing.Threads.PostToTicketThread(ctx, t, actor.ID, r.markdown()); err != nil {
		return FeedbackResult{}, fmt.Errorf("report doc %s on ticket %s: %w", r.DocID, id, err)
	}
	return FeedbackResult{Ticket: t, Joined: true}, nil
}

// openFeedback files the doc's feedback ticket as the project's default type; a bug's origin is unknown, as a report has none.
func (s *Service) openFeedback(ctx context.Context, projectID string, r DocReport) (*Ticket, error) {
	typeID, err := s.typeOrDefault(ctx, projectID, "")
	if err != nil {
		return nil, err
	}
	bug, err := s.isBug(ctx, typeID)
	if err != nil {
		return nil, err
	}
	return s.Create(ctx, projectID, r.title(), r.markdown(), r.DocID, "", CreateOptions{
		TypeID: typeID, ViaMCP: r.ViaMCP, OriginUnknown: bug, Labels: []string{FeedbackLabel},
	})
}

// title is the reporter's first line, never the doc's title, which a ticket reader may not be allowed to see.
func (r DocReport) title() string {
	line, _, _ := strings.Cut(r.Text, "\n")
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) > feedbackTitleLen {
		line = string([]rune(line)[:feedbackTitleLen-1]) + "…"
	}
	return "Doc feedback: " + line
}

func (r DocReport) markdown() string {
	if r.Quote == "" {
		return r.Text
	}
	return "> " + strings.ReplaceAll(r.Quote, "\n", "\n> ") + "\n\n" + r.Text
}
