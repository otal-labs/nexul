package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// checkSubject keys a check's crash ticket beside service names, which never contain a colon.
func checkSubject(checkID string) string { return "check:" + checkID }

// HandleCheckFailed is the stack.check_failed consumer: a stack with crash tickets on gets a ticket for the check, or a
// comment on the one still open, and a stack with a notice conversation gets a post there.
func (s *Service) HandleCheckFailed(ctx context.Context, ev eventbus.Event) error {
	p, stack, err := s.checkTarget(ctx, ev)
	if err != nil || stack == nil {
		return err
	}
	ticketID, err := s.FileOrComment(ctx, stack, checkSubject(p.CheckID), checkTitle(p), checkBody(p), checkRepeat(p))
	if err != nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, ticketID, fmt.Sprintf("Check `%s` on `%s` failed: %s.", p.CheckName, p.StackName, CheckOutcome(p.Kind, p.Status, p.StatusCode)))
}

// HandleCheckRecovered is the stack.check_recovered consumer: it comments on the open ticket and leaves it open, as a
// crash's recovery does, and posts the follow-up notice.
func (s *Service) HandleCheckRecovered(ctx context.Context, ev eventbus.Event) error {
	p, stack, err := s.checkTarget(ctx, ev)
	if err != nil || stack == nil {
		return err
	}
	back := p.StartedAt
	if p.EndedAt != nil {
		back = *p.EndedAt
	}
	comment := fmt.Sprintf("Check `%s` passed again at %s after failing since %s. This ticket stays open until someone closes it.",
		p.CheckName, back.UTC().Format(time.RFC3339), p.StartedAt.UTC().Format(time.RFC3339))
	ticketID, err := s.CommentOpen(ctx, stack, checkSubject(p.CheckID), comment)
	if err != nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, ticketID, fmt.Sprintf("Check `%s` on `%s` passes again.", p.CheckName, p.StackName))
}

// HandleCertificateExpiring posts a certificate's coming expiry to the stack's notice conversation; it opens no ticket.
func (s *Service) HandleCertificateExpiring(ctx context.Context, ev eventbus.Event) error {
	var p CertificateEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	stack, err := s.alertStack(ctx, p.StackID)
	if err != nil || stack == nil {
		return err
	}
	return s.postCrashNotice(ctx, stack, ev.ID, "", fmt.Sprintf("The certificate of `%s` expires in %d days, on %s.", p.Hostname, p.DaysLeft, p.ExpiresAt.UTC().Format(time.DateOnly)))
}

func (s *Service) checkTarget(ctx context.Context, ev eventbus.Event) (CheckEvent, *Stack, error) {
	var p CheckEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return p, nil, apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	stack, err := s.alertStack(ctx, p.StackID)
	return p, stack, err
}

// CheckOutcome words a result the way a person reads it: never more than up, down with its code, or unreachable.
func CheckOutcome(kind CheckKind, status CheckStatus, code int) string {
	switch {
	case kind == CheckHeartbeat && status == CheckDown:
		return "no ping came in time"
	case kind == CheckHeartbeat && status == CheckUp:
		return "pinged"
	case status == CheckUp:
		return fmt.Sprintf("up (%d)", code)
	case status == CheckDown:
		return fmt.Sprintf("down (%d)", code)
	case status == CheckUnreachable:
		return "could not be reached"
	}
	return "not run yet"
}

func checkTitle(p CheckEvent) string {
	return fmt.Sprintf("%s check failed: %s", p.CheckName, CheckOutcome(p.Kind, p.Status, p.StatusCode))
}

func checkBody(p CheckEvent) string {
	what := fmt.Sprintf("probes https://%s", p.Hostname)
	if p.Kind == CheckHeartbeat {
		what = "waits on a ping from an outside job"
	}
	return fmt.Sprintf("Check `%s` of stack `%s` %s and failed: %s.\n\n- Since: %s\n- Episode: %s\n\n"+
		"Read the stack with `stack_get` on stack `%s`: its checks, services, and `logs` for a service.",
		p.CheckName, p.StackName, what, CheckOutcome(p.Kind, p.Status, p.StatusCode), p.StartedAt.UTC().Format(time.RFC3339), p.EpisodeID, p.StackID)
}

func checkRepeat(p CheckEvent) string {
	return fmt.Sprintf("Check `%s` failed again: %s. Since %s (episode %s).", p.CheckName, CheckOutcome(p.Kind, p.Status, p.StatusCode),
		p.StartedAt.UTC().Format(time.RFC3339), p.EpisodeID)
}
