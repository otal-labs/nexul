package plays

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/fence"
)

// originLine names a bug's origin for the agent to read itself, one hop only (ADR 0064, ADR 0111).
const originLine = "This bug was found in %s %q, a ticket whose work is recorded; fix the bug without rewriting that record. " +
	"Read it with ticket_get for its body, doc, and pull requests, one hop only."

// mailedOriginLine names a bug's origin filed from an email without its title, which follows fenced (ADR 0253).
const mailedOriginLine = "This bug was found in %s, one hop only; fix the bug without rewriting that ticket."

// LinkedTicket is a ticket at the other end of a found-in or blocked-by link, as the prompt names it.
type LinkedTicket struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
	// Mailed is a ticket filed from a received email, whose title a stranger wrote.
	Mailed bool `json:"-"`
}

// TicketLinks is what a ticket play's prompt is told about the ticket's found-in and blocked-by links.
type TicketLinks struct {
	// Origin is the ticket a bug was found in, named rather than carried.
	Origin        *LinkedTicket
	OriginUnknown bool
	Blockers      []LinkedTicket
}

// LinkReader is the runner's seam onto tickets' links (ADR 0017); the origin's own origin is never read.
type LinkReader interface {
	TicketLinks(ctx context.Context, ticketID string) (TicketLinks, error)
	// BugsFoundSince names the bugs recorded as found in the ticket that were created at or after since, as the caller may read them.
	BugsFoundSince(ctx context.Context, ticketID string, since time.Time) ([]LinkedTicket, error)
	// PullRequestHeads reads the ticket's open linked pull requests from their git host, as the caller may read the ticket.
	PullRequestHeads(ctx context.Context, ticketID string) ([]PullRequestHead, error)
	// HealHeads reads the ticket's open linked pull requests strictly, marking each fork's head and each outside the project.
	HealHeads(ctx context.Context, ticketID string) ([]PullRequestHead, error)
	// SetPullRequestOpen closes a pull request linked to the ticket on its git host, or opens it again, as the caller may
	// change the ticket; one outside the project's repositories, or in one they may not read, is refused.
	SetPullRequestOpen(ctx context.Context, ticketID string, pr AttemptPR, open bool) error
	// PullRequestOpen asks its git host whether a pull request linked to the ticket is open.
	PullRequestOpen(ctx context.Context, ticketID string, pr AttemptPR) (bool, error)
	// OpenPullRequests reads the ticket's open linked pull requests with one request for each repository they are in.
	OpenPullRequests(ctx context.Context, ticketID string) ([]PullRequestHead, error)
	// FailingTests reads the suites of the ticket's current CI reports that have failed tests, as the caller may read the ticket.
	FailingTests(ctx context.Context, ticketID string) ([]FailingSuite, error)
}

// linkBlocks reads a ticket target's links into prompt blocks; a doc target, or no reader wired, carries none.
func (r *Runner) linkBlocks(ctx context.Context, targetType TargetType, targetID string) ([]string, error) {
	if targetType != TargetTicket || r.links == nil {
		return nil, nil
	}
	links, err := r.links.TicketLinks(ctx, targetID)
	if err != nil {
		return nil, fmt.Errorf("read links for ticket %s: %w", targetID, err)
	}
	return renderLinkBlocks(links), nil
}

func renderLinkBlocks(l TicketLinks) []string {
	var blocks []string
	if l.Origin != nil && l.Origin.Mailed {
		blocks = append(blocks, fmt.Sprintf(mailedOriginLine, l.Origin.Key)+" "+fence.Mailed(l.Origin.Key, l.Origin.Title))
	}
	if l.Origin != nil && !l.Origin.Mailed {
		blocks = append(blocks, fmt.Sprintf(originLine, l.Origin.Key, l.Origin.Title))
	}
	if l.OriginUnknown {
		blocks = append(blocks, "This bug's origin is unknown: its reporter could not say which ticket it was found in. Do not guess one.")
	}
	if len(l.Blockers) > 0 {
		blocks = append(blocks, renderBlockers(l.Blockers))
	}
	return blocks
}

func renderBlockers(blockers []LinkedTicket) string {
	header := "This ticket was blocked by these tickets, all now done:"
	for _, t := range blockers {
		if !t.Done {
			header = "This ticket is blocked by these tickets; the user chose to run the play before they are all done:"
		}
	}
	var b strings.Builder
	b.WriteString(header)
	var mailed []string
	for _, t := range blockers {
		state := "not done"
		if t.Done {
			state = "done"
		}
		if t.Mailed {
			fmt.Fprintf(&b, "\n- %s, filed from an email: %s", t.Key, state)
			mailed = append(mailed, fence.Mailed(t.Key, t.Title))
			continue
		}
		fmt.Fprintf(&b, "\n- %s %q: %s", t.Key, t.Title, state)
	}
	for _, m := range mailed {
		b.WriteString("\n" + m)
	}
	return b.String()
}
