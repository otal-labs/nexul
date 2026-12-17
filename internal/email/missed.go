package email

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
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
// shortcut: one access read and one query per opted-in person each pass, fine while few opt in; batch the reach if
// thousands do.
func (s *Service) SendMissed(ctx context.Context) (time.Duration, error) {
	if !s.Ready(ctx) {
		return missedIdle, nil
	}
	opted, err := s.cfg.Repo.MissedOptedIn(ctx)
	if err != nil {
		return 0, fmt.Errorf("missed-item mail opted in: %w", err)
	}
	now := s.cfg.Now().UTC()
	next := now.Add(missedIdle)
	for _, p := range opted {
		items, err := s.visibleMissed(ctx, p)
		if err != nil {
			return 0, err
		}
		if len(items) == 0 {
			continue
		}
		if at := items[0].CreatedAt.Add(MissedDelay); at.After(now) {
			next = minTime(next, at)
			continue
		}
		items, held := unheld(items, now)
		if len(items) == 0 {
			next = minTime(next, held)
			continue
		}
		if err := s.mailMissed(ctx, p, items, now); err != nil {
			return 0, err
		}
	}
	return next.Sub(now), nil
}

// unheld is the items before the first one an acknowledged episode holds back (ADR 0259), and when that hold ends. The
// mail stops short of the held item's second, since what is mailed moves the cursor past everything up to it.
func unheld(items []Item, now time.Time) ([]Item, time.Time) {
	i := slices.IndexFunc(items, func(it Item) bool { return it.HeldUntil.After(now) })
	if i < 0 {
		return items, time.Time{}
	}
	held := items[i]
	return slices.DeleteFunc(items[:i:i], func(it Item) bool { return !it.CreatedAt.Before(held.CreatedAt) }), held.HeldUntil
}

// visibleMissed is p's unmailed unread items their inbox shows now, so an item from a workspace they left or a project
// they lost is never mailed.
func (s *Service) visibleMissed(ctx context.Context, p StoredPreference) ([]Item, error) {
	if s.cfg.Access == nil {
		return nil, nil
	}
	workspaceIDs, projectIDs, err := s.cfg.Access.ProjectsAnywhere(ctx, p.UserID, permissions.Member)
	if err != nil {
		return nil, fmt.Errorf("inbox access of %s: %w", p.UserID, err)
	}
	items, err := s.cfg.Repo.MissedItems(ctx, p, Scope{WorkspaceIDs: workspaceIDs, ProjectIDs: projectIDs}, missedLimit+1)
	if err != nil {
		return nil, fmt.Errorf("missed items for %s: %w", p.UserID, err)
	}
	return items, nil
}

// mailMissed sends one batch; a refused mail still counts as sent, since the items stay in the inbox and a retry would
// hit the same refusal every pass. deliver keeps the refusal for Settings to show.
func (s *Service) mailMissed(ctx context.Context, p StoredPreference, items []Item, now time.Time) error {
	through := items[len(items)-1].CreatedAt
	if len(items) > missedLimit {
		items, through = items[:missedLimit], now
	}
	m := s.missedMessage(ctx, p, items, through.Equal(now))
	// Only a mail about one ticket takes a reply: in a batch, nothing says which ticket a reply means.
	if len(items) == 1 {
		replyTo, err := s.replyAddress(ctx, p, items[0])
		if err != nil {
			return err
		}
		m = withReplyTo(m, replyTo)
	}
	// A refusal is already logged and on Settings, so it ends the batch; any other failure leaves it for the next pass.
	if err := s.deliver(ctx, m, p.UserID); err != nil && !errors.Is(err, errRefused) {
		return err
	}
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

// withReplyTo sends m's replies to replyTo, opening it with the line a reply is cut at; an empty one leaves m as it was.
func withReplyTo(m mail.Message, replyTo string) mail.Message {
	if replyTo == "" {
		return m
	}
	m.ReplyTo = replyTo
	m.Text = "--- " + mail.ReplyAbove + " to comment on the ticket as yourself; only your text is posted. ---\n\n" + m.Text
	return m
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
