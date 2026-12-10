package tickets

import (
	"context"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Lane is where one of a person's open tickets stands, derived on read from its runs, pull requests, checks, reviews
// and stage, never stored (ADR 0241).
type Lane string

const (
	LaneNeedsYou     Lane = "needs_you"
	LaneWorking      Lane = "working"
	LaneInReview     Lane = "in_review"
	LaneReadyToMerge Lane = "ready_to_merge"
)

// Lanes in the order they are shown.
var Lanes = []Lane{LaneNeedsYou, LaneWorking, LaneInReview, LaneReadyToMerge}

// LaneReason is why a ticket is in its lane; the first that holds wins, in this order.
type LaneReason string

const (
	// ReasonQuestion: a play run on it waits on the person's answer.
	ReasonQuestion LaneReason = "question"
	// ReasonRun: a play run on it is going, or waits on someone else's answer.
	ReasonRun LaneReason = "run"
	// ReasonToTest: it is in a testing column and the person tests it.
	ReasonToTest           LaneReason = "to_test"
	ReasonChangesRequested LaneReason = "changes_requested"
	ReasonChecksFailing    LaneReason = "checks_failing"
	ReasonChecksPending    LaneReason = "checks_pending"
	// ReasonApproved: every open linked pull request is approved and no check fails or runs.
	ReasonApproved LaneReason = "approved"
	// ReasonPROpen: an open linked pull request waits on a review.
	ReasonPROpen LaneReason = "pr_open"
	// ReasonClaimed: the person holds a live claim on it, with nothing above in motion (ADR 0260).
	ReasonClaimed LaneReason = "claimed"
	// ReasonClaimLapsed: the person's claim on it lapsed unrenewed, the stall of whatever held it.
	ReasonClaimLapsed LaneReason = "claim_lapsed"
	// ReasonReview: it is in a review column with no open pull request.
	ReasonReview LaneReason = "review"
)

// LaneReasons maps each lane to the reasons that put a ticket in it.
var LaneReasons = map[Lane][]LaneReason{
	LaneNeedsYou:     {ReasonQuestion, ReasonToTest, ReasonChangesRequested, ReasonChecksFailing, ReasonClaimLapsed},
	LaneWorking:      {ReasonRun, ReasonChecksPending, ReasonClaimed},
	LaneInReview:     {ReasonPROpen, ReasonReview},
	LaneReadyToMerge: {ReasonApproved},
}

// LaneOf is the lane reason puts a ticket in, or "" for a ticket in none.
func LaneOf(reason LaneReason) Lane {
	for lane, reasons := range LaneReasons {
		if slices.Contains(reasons, reason) {
			return lane
		}
	}
	return ""
}

// LanePR is the open pull request a reason is about.
type LanePR struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// LaneDetail is why one ticket is in its lane, and the run or pull request that needs the move.
type LaneDetail struct {
	Reason LaneReason `json:"reason"`
	// TrailID and TrailState name the run a run reason is about.
	TrailID    string  `json:"trail_id,omitempty"`
	TrailState string  `json:"trail_state,omitempty"`
	PR         *LanePR `json:"pr,omitempty"`
}

// relevant keeps the run for a run reason and the pull request for a pull request reason, and drops the other.
func (d LaneDetail) relevant() LaneDetail {
	if d.Reason != ReasonQuestion && d.Reason != ReasonRun {
		d.TrailID, d.TrailState = "", ""
	}
	if !slices.Contains([]LaneReason{ReasonChangesRequested, ReasonChecksFailing, ReasonChecksPending, ReasonApproved, ReasonPROpen}, d.Reason) {
		d.PR = nil
	}
	return d
}

// LaneItem is a ticket in a lane with why it is there.
type LaneItem struct {
	Ticket *Ticket
	LaneDetail
}

// LanePage is one window of a lane, how many tickets it holds, and how many each lane holds under the same filter.
type LanePage struct {
	Items  []LaneItem
	Total  int
	Counts map[Lane]int
}

// PageLane returns one window of f.Lane for the person f.WaitingOn names (Me when empty): their open tickets, whose
// next move is theirs or that carry a run they started, that are in that lane, newest change first. Reads are filtered
// by access in SQL as PageTickets', and the whole page costs the same statements at any length.
func (s *Service) PageLane(ctx context.Context, f TicketFilter, w paging.Window) (LanePage, error) {
	if !slices.Contains(Lanes, f.Lane) {
		return LanePage{}, fmt.Errorf("%w: lane must be needs_you, working, in_review or ready_to_merge", apperrs.ErrInvalid)
	}
	if f.WaitingOn == "" || f.WaitingOn == Me {
		login, err := s.CallerLogin(ctx)
		if err != nil {
			return LanePage{}, err
		}
		f.WaitingOn = login
	}
	// The page reads no count of its own: the lane's total is its count below.
	ts, _, err := s.PageTickets(ctx, f, w)
	if err != nil {
		return LanePage{}, err
	}
	scope, err := s.readScope(ctx)
	if err != nil {
		return LanePage{}, err
	}
	byReason, err := s.repo.LaneCounts(ctx, f, scope)
	if err != nil {
		return LanePage{}, fmt.Errorf("count lanes: %w", err)
	}
	counts := make(map[Lane]int, len(Lanes))
	for _, lane := range Lanes {
		counts[lane] = 0
	}
	for reason, n := range byReason {
		if lane := LaneOf(reason); lane != "" {
			counts[lane] += n
		}
	}
	details, err := s.repo.LaneDetails(ctx, f.WaitingOn, ticketIDsOf(ts))
	if err != nil {
		return LanePage{}, fmt.Errorf("read lane reasons: %w", err)
	}
	items := make([]LaneItem, 0, len(ts))
	for _, t := range ts {
		items = append(items, LaneItem{Ticket: t, LaneDetail: details[t.ID].relevant()})
	}
	return LanePage{Items: items, Total: counts[f.Lane], Counts: counts}, nil
}

func ticketIDsOf(ts []*Ticket) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
