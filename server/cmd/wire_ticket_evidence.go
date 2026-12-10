package main

import (
	"context"
	"strings"

	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/tickets"
)

// ticketChecks adapts codereview's mirrored check runs to tickets' PRChecks seam (ADR 0017).
type ticketChecks struct {
	reviews *codereview.Service
}

func (a ticketChecks) ChecksOf(ctx context.Context, ticketIDs []string) (map[string][]tickets.PRCheck, error) {
	byTicket, err := a.reviews.ChecksOfTickets(ctx, ticketIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]tickets.PRCheck, len(byTicket))
	for id, reviews := range byTicket {
		for _, r := range reviews {
			owner, repo, _ := strings.Cut(r.Repo, "/")
			c := tickets.PRCheck{Owner: owner, Repo: repo, Number: r.PRNumber, State: string(r.Checks)}
			ran := false
			for _, run := range r.CheckRuns {
				c.HeadSHA = run.HeadSHA
				ran = ran || run.Conclusion == "success"
				if c.FailedURL == "" && r.Checks == codereview.ChecksFailing && run.Status == "completed" && !run.Passed() {
					c.FailedURL = run.URL
				}
			}
			// Runs that were all skipped or neutral let GitHub merge, but prove nothing ran (ADR 0225).
			if r.Checks == codereview.ChecksPassing && !ran {
				c.State = string(codereview.ChecksNone)
			}
			out[id] = append(out[id], c)
		}
	}
	return out, nil
}
