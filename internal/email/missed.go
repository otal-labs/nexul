package email

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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
	// missedRetry is how soon a pass that failed runs again, doubling up to missedRetryMax while it keeps failing.
	missedRetry    = 5 * time.Minute
	missedRetryMax = time.Hour
	// missedTries is how often a mail the server asks to have later is sent, about two days of tries.
	missedTries = 48
	// missedSettle is how old an item is before a mail lists it: one is stamped before its write waits its turn, and the
	// mail moves the cursor past everything up to its last item, one still on its way in included.
	missedSettle = time.Minute
	// missedIdle is the fallback wait with nothing pending; a commit that may bring work wakes the loop sooner.
	missedIdle = 24 * time.Hour
)

// RunMissedLoop mails each person their unread items once the oldest has waited MissedDelay, sleeping until the next is
// due or a commit that may bring one, until ctx ends. credentials wakes it on a change of any connector's; one that
// changed the SMTP server ends every wait for it.
func (s *Service) RunMissedLoop(ctx context.Context, wake, credentials func() <-chan struct{}, logger *slog.Logger) {
	retry := missedRetry
	changed, server := credentials(), s.serverSum(ctx)
	for {
		committed := wake()
		wait, err := s.SendMissed(ctx)
		if err != nil {
			logger.Error("send missed-item mail", "error", err)
			// A failed send writes its own error down, a commit that would start the next try at once.
			committed = nil
			wait, retry = retry, min(2*retry, missedRetryMax)
		}
		if err == nil {
			retry = missedRetry
		}
		timer := time.NewTimer(wait)
		for resting := true; resting; {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-changed:
				changed = credentials()
				if now := s.serverSum(ctx); now != server {
					server, retry, resting = now, missedRetry, false
					clear(s.putOff)
				}
			case <-committed:
				resting = false
			case <-timer.C:
				resting = false
			}
		}
		timer.Stop()
	}
}

// serverSum tells one SMTP server's settings from another's; it is empty with none set.
func (s *Service) serverSum(ctx context.Context) string {
	fields, err := s.cfg.Connector.Fields(ctx)
	if err != nil {
		return ""
	}
	raw, _ := json.Marshal(fields) //nolint:errcheck // a map of strings always encodes, its keys in order
	sum := sha256.Sum256(raw)
	return string(sum[:])
}

// mailTo is whose mail a wait is for; a new address starts without one.
type mailTo struct{ userID, address string }

// putOff is a person whose mail did not go and may go later.
// shortcut: kept in memory, so a restart starts every count over, which holds nobody up; keeping it needs a column.
type putOff struct {
	tries int
	next  time.Time
	// through is what the first of these tries covered, which giving up passes over.
	through time.Time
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
		if until := s.putOff[mailTo{p.UserID, p.Address}].next; until.After(now) {
			next = minTime(next, until)
			continue
		}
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
		through, err := s.mailMissed(ctx, p, items, now.Add(-missedSettle))
		// What went wrong with one person's mail holds up nobody else's; a server that can't be used fails for the next as well.
		if undelivered := (*mail.Undelivered)(nil); errors.As(err, &undelivered) {
			until, err := s.later(ctx, p, through, now)
			if err != nil {
				return 0, err
			}
			next = minTime(next, until)
			continue
		}
		if err != nil {
			return 0, err
		}
		delete(s.putOff, mailTo{p.UserID, p.Address})
	}
	return next.Sub(now), nil
}

// later puts p's mail off and returns when to try again, each wait longer than the last. After missedTries it gives up on
// the items the first try covered, which stay in the inbox.
func (s *Service) later(ctx context.Context, p StoredPreference, through, now time.Time) (time.Time, error) {
	w := s.putOff[mailTo{p.UserID, p.Address}]
	if w.tries == 0 {
		w.through = through
	}
	w.tries++
	if w.tries >= missedTries {
		s.cfg.Logger.WarnContext(ctx, "missed-item mail given up", "user_id", p.UserID, "tries", w.tries)
		delete(s.putOff, mailTo{p.UserID, p.Address})
		return now.Add(missedRetry), s.cfg.Repo.MarkMailed(ctx, p.UserID, w.through)
	}
	w.next = now.Add(min(missedRetry<<min(w.tries-1, 10), missedRetryMax))
	s.putOff[mailTo{p.UserID, p.Address}] = w
	return w.next, nil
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

// mailMissed sends one batch of what was filed by settled and returns the time it covers items through; a mail that is
// final still counts as sent, since the items stay in the inbox and a retry would meet the same refusal every pass, or
// mail them twice. deliver keeps the refusal for Settings to show. Any other mail that did not go is left for later.
func (s *Service) mailMissed(ctx context.Context, p StoredPreference, items []Item, settled time.Time) (through time.Time, err error) {
	items = slices.DeleteFunc(slices.Clone(items), func(it Item) bool { return it.CreatedAt.After(settled) })
	more := len(items) > missedLimit
	through = items[len(items)-1].CreatedAt
	if more {
		items, through = items[:missedLimit], settled
	}
	m := s.missedMessage(ctx, p, items, more)
	// Only a mail about one ticket takes a reply: in a batch, nothing says which ticket a reply means.
	if len(items) == 1 {
		replyTo, err := s.replyAddress(ctx, p, items[0])
		if err != nil {
			return through, err
		}
		m = withReplyTo(m, replyTo)
	}
	err = s.deliver(ctx, m, p.UserID)
	if undelivered := (*mail.Undelivered)(nil); err != nil && (!errors.As(err, &undelivered) || !undelivered.Final) {
		return through, err
	}
	return through, s.cfg.Repo.MarkMailed(ctx, p.UserID, through)
}

// missedMessage lists titles and links only: an item's text never leaves the instance in a mail.
func (s *Service) missedMessage(ctx context.Context, p StoredPreference, items []Item, more bool) mail.Message {
	base := s.instanceURL(ctx)
	var b strings.Builder
	b.WriteString("Unread in your inbox:\n\n")
	var inboxes []string
	seen := map[string]bool{}
	for _, it := range items {
		b.WriteString("- " + kindLabel(it.Kind) + ": " + titleThen(it))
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
		subject = "Unread: " + titleThen(items[0])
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

// titleThen is an item's title for a mail. A reminder's says how soon the meeting starts, which was so when it was filed: by
// the time its mail goes, the meeting may have begun.
func titleThen(it Item) string {
	if it.Kind != "meeting.reminder" {
		return it.Title
	}
	return it.Title + ", as of " + it.CreatedAt.UTC().Format("2 Jan 15:04 UTC")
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
	case "meeting.invited", "meeting.reminder", "meeting.booked", "meeting.cancelled", "meeting.moved", "meeting.restored":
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
