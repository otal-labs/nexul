package email

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/mail"
)

const (
	// MissedDelay is how long an inbox item stays unread before it is mailed.
	MissedDelay = 15 * time.Minute
	// missedLimit is how many items one mail lists; the rest wait in the inbox.
	missedLimit = 50
	// missedRetry is how soon a pass that failed to read runs again.
	missedRetry = 5 * time.Minute
	// missedIdle is the fallback wait with nothing pending; a commit that may bring work wakes the loop sooner.
	missedIdle = 24 * time.Hour
)

// RunMissedLoop mails each person their unread items once the oldest has waited MissedDelay, sleeping until the next is
// due or a commit that may bring one, until ctx ends.
func (s *Service) RunMissedLoop(ctx context.Context, wake func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := wake()
		wait, err := s.SendMissed(ctx)
		if err != nil {
			logger.Error("send missed-item mail", "error", err)
			wait = missedRetry
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-committed:
		case <-timer.C:
		}
		timer.Stop()
	}
}

// SendMissed mails everyone whose oldest unmailed unread item is due and returns how long until the next one is.
func (s *Service) SendMissed(ctx context.Context) (time.Duration, error) {
	if !s.Ready(ctx) {
		return missedIdle, nil
	}
	due, err := s.cfg.Repo.MissedDue(ctx)
	if err != nil {
		return 0, fmt.Errorf("missed-item mail due: %w", err)
	}
	now := s.cfg.Now().UTC()
	next := now.Add(missedIdle)
	for _, d := range due {
		at := d.Oldest.Add(MissedDelay)
		if at.After(now) {
			next = minTime(next, at)
			continue
		}
		if err := s.mailMissed(ctx, d.StoredPreference, now); err != nil {
			return 0, err
		}
	}
	return next.Sub(now), nil
}

// mailMissed sends one batch; a refused mail still counts as sent, since the items stay in the inbox and a retry would
// hit the same refusal every pass.
func (s *Service) mailMissed(ctx context.Context, p StoredPreference, now time.Time) error {
	items, err := s.cfg.Repo.MissedItems(ctx, p, missedLimit+1)
	if err != nil {
		return fmt.Errorf("missed items for %s: %w", p.UserID, err)
	}
	if len(items) == 0 {
		return nil
	}
	through := items[len(items)-1].CreatedAt
	if len(items) > missedLimit {
		items, through = items[:missedLimit], now
	}
	m := s.missedMessage(ctx, p, items, through.Equal(now))
	// deliver logs a refusal and records it as mail.failed; the batch is done either way.
	_ = s.deliver(ctx, m, p.UserID)
	return s.cfg.Repo.MarkMailed(ctx, p.UserID, through)
}

// missedMessage lists titles and links only: an item's text never leaves the instance in a mail.
func (s *Service) missedMessage(ctx context.Context, p StoredPreference, items []Item, more bool) mail.Message {
	base := s.instanceURL(ctx)
	var b strings.Builder
	b.WriteString("Unread in your inbox:\n\n")
	var inboxes []string
	seen := map[string]bool{}
	for _, it := range items {
		b.WriteString("- " + kindLabel(it.Kind) + ": " + it.Title)
		if it.WorkspaceName != "" {
			b.WriteString(" (" + it.WorkspaceName + ")")
		}
		b.WriteString("\n")
		if it.WorkspaceSlug != "" && !seen[it.WorkspaceSlug] {
			seen[it.WorkspaceSlug] = true
			inboxes = append(inboxes, base+"/"+it.WorkspaceSlug+"/inbox")
		}
	}
	if more {
		b.WriteString("- and more\n")
	}
	b.WriteString("\nOpen your inbox: " + strings.Join(inboxes, " "))
	if len(inboxes) == 0 {
		b.WriteString(base + "/")
	}
	unsubscribe := base + "/unsubscribe#" + p.UnsubscribeToken
	b.WriteString("\n\nYou get these because missed-item emails are on in your settings: " + base + "/settings/notifications\n")
	b.WriteString("Stop them: " + unsubscribe + "\n")
	subject := strconv.Itoa(len(items)) + " unread items"
	if len(items) == 1 {
		subject = "Unread: " + items[0].Title
	}
	return mail.Message{To: p.Address, Kind: "missed", Subject: oneLine(subject), Text: b.String(), Unsubscribe: unsubscribe}
}

// kindLabel words an inbox item's kind for a mail.
func kindLabel(kind string) string {
	switch kind {
	case "ticket.mentioned", "doc.mentioned":
		return "Mentioned you"
	case "ticket.assigned":
		return "Assigned to you"
	case "ticket.status_changed":
		return "Status changed"
	case "play.run_finished":
		return "Run finished"
	case "play.run_waiting":
		return "Run waiting"
	case "meeting.invited", "meeting.reminder", "meeting.booked", "meeting.cancelled":
		return "Meeting"
	}
	return "Update"
}

// oneLine keeps a title from breaking the Subject header.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
