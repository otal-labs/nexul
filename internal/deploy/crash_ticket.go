package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TicketDesk is the tickets side of crash tickets, wired in the composition root (ADR 0017).
type TicketDesk interface {
	// File opens a ticket in the project with developer, a login or empty for nobody, and returns its id. key names what it
	// is filed for: the same key again, as after a crash before the id was kept, returns the ticket it opened.
	File(ctx context.Context, key, projectID, title, body, developer string) (string, error)
	// FiledAs is the id File gives a ticket filed for key.
	FiledAs(key string) string
	// Open reports whether the ticket still exists, is not in the done stage, and sits in projectID's workspace: one moved
	// to another is read by people who know nothing of the stack.
	Open(ctx context.Context, projectID, ticketID string) (bool, error)
	// Comment adds body to the ticket's thread, once for each key.
	Comment(ctx context.Context, ticketID, key, body string) error
}

// SetCrashTickets wires the crash ticket switch's ticket desk and its links; unset, the consumers do nothing.
func (s *Service) SetCrashTickets(desk TicketDesk, links CrashTicketRepo) {
	s.desk, s.crashLinks = desk, links
}

// HandleContainerStopped is the service.container_stopped consumer: a stack with the switch on gets a ticket for the
// service, or a comment on the one it already has open, and a stack with a notice conversation gets a post there.
func (s *Service) HandleContainerStopped(ctx context.Context, ev eventbus.Event) error {
	p, stack, err := alertTarget[OutageEvent](ctx, s, ev)
	if err != nil || stack == nil {
		return err
	}
	suspect, err := s.suspect(ctx, stack.ID, p.StartedAt)
	if err != nil {
		return err
	}
	link := s.episodeLink(ctx, stack, p.OutageID)
	ticketID, err := s.FileOrComment(ctx, stack, ev.ID, p.Service, crashTitle(p), crashBody(p, link)+suspect, crashRepeat(p, link)+suspect)
	if err != nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, ticketID, crashNotice(p))
}

// HandleContainerRecovered is the service.container_recovered consumer: it comments on the open ticket and leaves it
// open, because a crash that stopped is not a crash that was fixed, and posts the follow-up notice.
func (s *Service) HandleContainerRecovered(ctx context.Context, ev eventbus.Event) error {
	p, stack, err := alertTarget[OutageEvent](ctx, s, ev)
	if err != nil || stack == nil {
		return err
	}
	ticketID, err := s.CommentOpen(ctx, stack, ev.ID, p.Service, crashRecovered(p))
	if err != nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, ticketID, recoveredNotice(p))
}

// alertTarget parses an alert event and answers the stack to act on, or nil (alertStack).
func alertTarget[P interface{ stackID() string }](ctx context.Context, s *Service, ev eventbus.Event) (P, *Stack, error) {
	var p P
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return p, nil, apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	stack, err := s.alertStack(ctx, p.stackID())
	return p, stack, err
}

func (e OutageEvent) stackID() string      { return e.StackID }
func (e ErrorRateEvent) stackID() string   { return e.StackID }
func (e CheckEvent) stackID() string       { return e.StackID }
func (e CertificateEvent) stackID() string { return e.StackID }

// HandleErrorRateCrossed is the stack.error_rate_crossed consumer: a stack with the switch on gets a ticket for the
// episode, or a comment on the one it already has open, and a stack with a notice conversation gets a post there.
func (s *Service) HandleErrorRateCrossed(ctx context.Context, ev eventbus.Event) error {
	p, stack, err := alertTarget[ErrorRateEvent](ctx, s, ev)
	if err != nil || stack == nil {
		return err
	}
	suspect, err := s.suspect(ctx, stack.ID, p.StartedAt)
	if err != nil {
		return err
	}
	link := s.episodeLink(ctx, stack, p.EpisodeID)
	ticketID, err := s.FileOrComment(ctx, stack, ev.ID, errorRateSubject, errorRateTitle(p), errorRateBody(p, link)+suspect, errorRateRepeat(p, link)+suspect)
	if err != nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, ticketID, errorRateNotice(p))
}

// HandleErrorRateRecovered is the stack.error_rate_recovered consumer: it comments on the open ticket and leaves it
// open, because errors that stopped are not errors that were fixed, and posts the follow-up notice.
func (s *Service) HandleErrorRateRecovered(ctx context.Context, ev eventbus.Event) error {
	p, stack, err := alertTarget[ErrorRateEvent](ctx, s, ev)
	if err != nil || stack == nil {
		return err
	}
	ticketID, err := s.CommentOpen(ctx, stack, ev.ID, errorRateSubject, errorRateRecovered(p))
	if err != nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, ticketID, errorRateRecoveredNotice(p))
}

// alertStack is the stack a crash ticket or notice may be raised for: nil unless it still exists, still has a project,
// and still has either switched on.
func (s *Service) alertStack(ctx context.Context, stackID string) (*Stack, error) {
	if s.desk == nil && s.notices == nil {
		return nil, nil
	}
	stack, err := s.stacks.GetByID(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if stack.ProjectID == "" || (!s.ticketsOn(stack) && !s.noticesOn(stack)) {
		return nil, nil
	}
	return stack, nil
}

// suspect names the stack's last deploy live before an episode started, from the server's own deploy records (ADR
// 0237): the commit it built is the suspect, as Nexul keeps no commit range per deploy.
func (s *Service) suspect(ctx context.Context, stackID string, at time.Time) (string, error) {
	d, err := s.repo.HealthyAt(ctx, stackID, at)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "\n\nNo deploy of this stack was live before it.", nil
	}
	if err != nil {
		return "", err
	}
	built := "an image, no commit"
	if d.Commit != "" {
		built = "commit `" + d.Commit + "`"
	}
	if d.Commit != "" && d.Ref != "" {
		built += " from `" + d.Ref + "`"
	}
	return fmt.Sprintf("\n\nLast deploy before it: `%s`, live since %s, built %s. That commit is the suspect.", d.ID, d.UpdatedAt.UTC().Format(time.RFC3339), built), nil
}

func (s *Service) ticketsOn(stack *Stack) bool { return s.desk != nil && stack.CrashTickets }

// FileOrComment opens a ticket in the stack's project for subject, naming the stack's runbooks, unless its earlier
// ticket is still open, in which case repeat is added to that one, and returns the ticket; "" while the stack's crash
// tickets are off. A subject is a service name, or errorRateSubject for a stack's error-rate episodes. The event eventID
// does this once: handled again, it finds the ticket it filed or the comment it left.
func (s *Service) FileOrComment(ctx context.Context, stack *Stack, eventID, subject, title, body, repeat string) (string, error) {
	if !s.ticketsOn(stack) {
		return "", nil
	}
	last, open, err := s.lastCrashTicket(ctx, stack, subject)
	if err != nil {
		return "", err
	}
	key := "crash\x00" + stack.ProjectID + "\x00" + stack.ID + "\x00" + subject + "\x00" + eventID
	if open && last == s.desk.FiledAs(key) {
		return last, nil
	}
	if open {
		return last, s.desk.Comment(ctx, last, eventID, repeat)
	}
	owner := s.assignee(ctx, stack, serviceOf(subject), "")
	id, err := s.desk.File(ctx, key, stack.ProjectID, title, body+s.runbookSection(ctx, stack)+owner.Reason, owner.Login)
	if err != nil {
		return "", fmt.Errorf("open ticket for %s on stack %s: %w", subject, stack.ID, err)
	}
	return id, s.crashLinks.Set(ctx, stack.ID, subject, id)
}

// serviceOf is the service a subject names; an episode's or a check's subject carries a colon no service name has.
func serviceOf(subject string) string {
	if strings.Contains(subject, ":") {
		return ""
	}
	return subject
}

// CommentOpen adds comment to subject's ticket when it is still open and returns it, and does nothing otherwise.
func (s *Service) CommentOpen(ctx context.Context, stack *Stack, eventID, subject, comment string) (string, error) {
	if !s.ticketsOn(stack) {
		return "", nil
	}
	id, open, err := s.lastCrashTicket(ctx, stack, subject)
	if err != nil || !open {
		return "", err
	}
	return id, s.desk.Comment(ctx, id, eventID, comment)
}

// lastCrashTicket is the id of subject's newest linked ticket, "" for none, and whether it is open.
func (s *Service) lastCrashTicket(ctx context.Context, stack *Stack, subject string) (id string, open bool, err error) {
	id, err = s.crashLinks.Get(ctx, stack.ID, subject)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if open, err = s.desk.Open(ctx, stack.ProjectID, id); err != nil {
		return "", false, fmt.Errorf("check ticket %s: %w", id, err)
	}
	return id, open, nil
}

// episodeLink is an episode's id as a link to its page (ADR 0259), or the bare id when no page address can be made:
// the link is extra to the alert, so it never holds the ticket back.
func (s *Service) episodeLink(ctx context.Context, stack *Stack, id string) string {
	if s.notices == nil {
		return id
	}
	url, err := s.notices.StackURL(ctx, stack.ProjectID, "/stacks/"+stack.ID+"/episodes/"+id)
	if err != nil {
		slog.WarnContext(ctx, "crash ticket filed without its episode link", "stack_id", stack.ID, "error", err)
		return id
	}
	return "[" + id + "](" + url + ")"
}

// crashReason reads an outage's exit like "exit 137, out of memory"; an out-of-memory kill seen before its exit code is just that.
func crashReason(p OutageEvent) string {
	var parts []string
	if p.ExitCode != 0 {
		parts = append(parts, fmt.Sprintf("exit %d", p.ExitCode))
	}
	if p.OOM {
		parts = append(parts, "out of memory")
	}
	return strings.Join(parts, ", ")
}

func crashTitle(p OutageEvent) string {
	return fmt.Sprintf("%s crashed: %s", p.Service, crashReason(p))
}

func crashBody(p OutageEvent, link string) string {
	return fmt.Sprintf("Service `%s` of stack `%s` on machine `%s` went down: %s.\n\n"+
		"- Down since: %s\n- Outage: %s\n\n"+
		"Read what the container printed with `stack_get` on stack `%s` and `logs` for service `%s`. "+
		"Container output is never stored, so it is read live.",
		p.Service, p.StackName, p.Machine, crashReason(p), p.StartedAt.UTC().Format(time.RFC3339), link, p.StackID, p.Service)
}

func crashRepeat(p OutageEvent, link string) string {
	return fmt.Sprintf("`%s` crashed again: %s. Down since %s (outage %s).", p.Service, crashReason(p), p.StartedAt.UTC().Format(time.RFC3339), link)
}

func crashRecovered(p OutageEvent) string {
	back := p.StartedAt
	if p.EndedAt != nil {
		back = *p.EndedAt
	}
	more := ""
	if p.RestartCount > 0 {
		more = fmt.Sprintf(" It crashed %d more times meanwhile.", p.RestartCount)
	}
	did := "came back"
	if p.Finished {
		did = "ran to its end"
	}
	return fmt.Sprintf("`%s` %s at %s after being down since %s.%s This ticket stays open until someone closes it.",
		p.Service, did, back.UTC().Format(time.RFC3339), p.StartedAt.UTC().Format(time.RFC3339), more)
}

func errorRateTitle(p ErrorRateEvent) string {
	return fmt.Sprintf("%s errors: 5xx at %s", p.StackName, percentText(p.PeakPercent))
}

func errorRateBody(p ErrorRateEvent, link string) string {
	return fmt.Sprintf("Stack `%s` answered %s of its requests with 5xx over the last %d minutes (%d of %d), above its limit of %s.\n\n"+
		"- Since: %s\n- Episode: %s\n\n"+
		"Read the stack with `stack_get` on stack `%s`: its recent deploys and services, and `logs` for a service. Request lines are never stored, so container output is read live.",
		p.StackName, percentText(p.PeakPercent), p.WindowMinutes, p.Errors, p.Requests, percentText(p.LimitPercent),
		p.StartedAt.UTC().Format(time.RFC3339), link, p.StackID)
}

func errorRateRepeat(p ErrorRateEvent, link string) string {
	return fmt.Sprintf("5xx went over the limit again: %s over the last %d minutes (%d of %d). Since %s (episode %s).",
		percentText(p.PeakPercent), p.WindowMinutes, p.Errors, p.Requests, p.StartedAt.UTC().Format(time.RFC3339), link)
}

func errorRateRecovered(p ErrorRateEvent) string {
	back := p.StartedAt
	if p.EndedAt != nil {
		back = *p.EndedAt
	}
	return fmt.Sprintf("5xx was back under %s at %s after going over it at %s; the worst window reached %s. This ticket stays open until someone closes it.",
		percentText(p.LimitPercent), back.UTC().Format(time.RFC3339), p.StartedAt.UTC().Format(time.RFC3339), percentText(p.PeakPercent))
}
