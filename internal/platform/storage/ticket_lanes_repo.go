package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/tickets"
)

// The lanes are expressions over the records that already hold the work's state (ADR 0241): a ticket's play trails,
// its open linked pull requests with their mirrored review and checks (ADR 0218), and its column's stage.

// personIn matches a ticket person field, which holds a user id or a login (ADR 0170), against one login bound twice.
const personIn = "IN (SELECT id FROM users WHERE login = ? UNION SELECT ?)"

// starterIn matches a trail's starter, a user id, against one login.
const starterIn = "tr.starter_id IN (SELECT id FROM users WHERE login = ?)"

const activeRun = `SELECT 1 FROM play_trails tr WHERE tr.target_type = 'ticket' AND tr.target_id = t.id
	AND tr.state IN ('starting', 'running', 'waiting')`

// activeTargets are what any run is going on, found by idx_play_trails_computer_active alone, as in ListActiveRunTargets.
const activeTargets = `SELECT r.target_id FROM play_trails r
	WHERE r.rowid IN (SELECT a.rowid FROM play_trails a WHERE a.state IN ('starting', 'running', 'waiting'))`

// waitingRun matches a run assigned to ticket t and waiting, or any run being dispatched there; an auto play's run held
// for an offline computer is no deliberate hold, so it leaves the ticket free (ADR 0281).
const waitingRun = `SELECT 1 FROM play_queue pq WHERE pq.target_type = 'ticket' AND pq.target_id = t.id
	AND (pq.status = 'dispatching' OR pq.status = 'queued' AND pq.moment = 'ticket.assigned')`

// openPRs are the ticket's open linked pull requests, each beside its review record when one was mirrored (rv).
const openPRs = `SELECT 1 FROM ticket_pr_links l
	LEFT JOIN code_reviews rv ON rv.repo = l.pr_owner || '/' || l.pr_repo AND rv.pr_number = l.pr_number
	WHERE l.ticket_id = t.id AND l.pr_state = 'open'`

// checksFailing and checksPending read rv's runs on its newest commit as codereview.checkState adds them up.
const (
	checksFailing = `EXISTS (SELECT 1 FROM code_review_checks c WHERE c.review_id = rv.id AND c.status = 'completed'
		AND c.conclusion NOT IN ('success', 'neutral', 'skipped'))`
	checksPending = `EXISTS (SELECT 1 FROM code_review_checks c WHERE c.review_id = rv.id AND c.status != 'completed')`
	// checksSucceeded holds once a run concluded success: skipped and neutral alone read as no checks, as on the Evidence block.
	checksSucceeded = `EXISTS (SELECT 1 FROM code_review_checks c WHERE c.review_id = rv.id AND c.conclusion = 'success')`
)

// claimedBy matches a ticket's claim holder, a login, against one login.
const claimedBy = "t.claim_id != '' AND t.claimed_by = ?"

// laneReason is the reason ticket t is in login's lane, the first that holds in tickets.LaneReason's order, or empty.
// A waiting run is the person's question when they started it; Ready to merge needs approval and a passing check.
func laneReason(login string) (string, []any) {
	return `(CASE
		WHEN EXISTS (` + activeRun + ` AND tr.state = 'waiting' AND ` + starterIn + `) THEN 'question'
		WHEN EXISTS (` + activeRun + `) THEN 'run'
		WHEN ` + ticketStage + ` = 'testing' AND t.tester ` + personIn + ` THEN 'to_test'
		WHEN EXISTS (` + openPRs + ` AND rv.status = 'changes_requested') THEN 'changes_requested'
		WHEN EXISTS (` + openPRs + ` AND ` + checksFailing + `) THEN 'checks_failing'
		WHEN EXISTS (` + openPRs + ` AND ` + checksPending + `) THEN 'checks_pending'
		WHEN EXISTS (` + openPRs + `) AND NOT EXISTS (` + openPRs + ` AND (COALESCE(rv.status, '') != 'approved' OR NOT ` + checksSucceeded + `)) THEN 'approved'
		WHEN EXISTS (` + openPRs + `) THEN 'pr_open'
		WHEN ` + claimedBy + ` AND COALESCE(t.claimed_until, 0) > ? THEN 'claimed'
		WHEN ` + claimedBy + ` THEN 'claim_lapsed'
		WHEN ` + ticketStage + ` = 'review' THEN 'review'
		ELSE '' END)`, []any{login, login, login, login, time.Now().Unix(), login}
}

// laneCandidates narrows the page to login's open tickets: those whose next move is theirs, as waitingOn reads it, those
// carrying a run they started, and those they claimed.
func (q *pageQuery) laneCandidates(login string) {
	// The conditions below imply this one: it finds login's tickets by index, so nobody else's row or stage is read for them.
	q.where("t.rowid IN ("+openOfPerson+`
		UNION SELECT x.rowid FROM tickets x WHERE x.claimed_by = ? AND x.rowid IN (SELECT o.rowid FROM tickets o WHERE o.status `+notDone+`)
		UNION SELECT x.rowid FROM tickets x WHERE x.id IN (`+activeTargets+`) AND x.status `+notDone+`)`, login, login, login, login, login)
	q.where(ticketStage + " != 'done'")
	q.where("((CASE "+ticketStage+" WHEN 'testing' THEN t.tester ELSE t.developer END) "+personIn+
		" OR EXISTS ("+activeRun+" AND "+starterIn+") OR ("+claimedBy+"))", login, login, login, login)
}

// inLane narrows the page to login's tickets in lane; ordered, without a query, newest change first.
func (q *pageQuery) inLane(login string, lane tickets.Lane, ordered bool) {
	if lane == "" {
		return
	}
	q.laneCandidates(login)
	// The lane's total is its count, which LaneCounts reads with every other lane's.
	q.uncounted = true
	reason, args := laneReason(login)
	reasons, err := json.Marshal(tickets.LaneReasons[lane])
	if err != nil {
		reasons = []byte("[]")
	}
	q.where(reason+" IN (SELECT value FROM json_each(?))", append(args, string(reasons))...)
	if ordered {
		q.order = "t.updated_at DESC, t.id"
	}
}

// LaneCounts counts login's tickets that f and scope keep by the reason they are in a lane, in one statement.
func (r *TicketsRepo) LaneCounts(ctx context.Context, f tickets.TicketFilter, scope tickets.TicketScope) (out map[tickets.LaneReason]int, err error) {
	login := f.WaitingOn
	f.Lane, f.WaitingOn = "", ""
	q := ticketsQuery(f, scope)
	q.laneCandidates(login)
	reason, reasonArgs := laneReason(login)
	from := q.from
	args := append(reasonArgs, q.fromArgs...)
	if q.countFrom != "" {
		from, args = q.countFrom, append(reasonArgs, q.countFromArgs...)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+reason+" AS reason, COUNT(*) FROM "+from+q.clause()+" GROUP BY reason", append(args, q.args...)...)
	if err != nil {
		return nil, fmt.Errorf("count lanes: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = map[tickets.LaneReason]int{}
	for rows.Next() {
		var reason string
		var n int
		if err := rows.Scan(&reason, &n); err != nil {
			return nil, fmt.Errorf("count lanes: %w", err)
		}
		out[tickets.LaneReason(reason)] = n
	}
	return out, rows.Err()
}

// LaneDetails reads, for each of ids, the reason it is in login's lane, the run the person's move is on (their own
// waiting run first), and the open pull request a pull request reason is about (the one asking most of them).
func (r *TicketsRepo) LaneDetails(ctx context.Context, login string, ids []string) (out map[string]tickets.LaneDetail, err error) {
	out = map[string]tickets.LaneDetail{}
	if len(ids) == 0 {
		return out, nil
	}
	reason, args := laneReason(login)
	stmt := `SELECT t.id, ` + reason + `,
		COALESCE((SELECT json_object('id', tr.id, 'state', tr.state) FROM play_trails tr WHERE tr.target_type = 'ticket'
			AND tr.target_id = t.id AND tr.state IN ('starting', 'running', 'waiting')
			ORDER BY (tr.state = 'waiting' AND ` + starterIn + `) DESC, tr.started_at DESC, tr.id LIMIT 1), ''),
		COALESCE((SELECT json_object('owner', l.pr_owner, 'repo', l.pr_repo, 'number', l.pr_number) ` + strings.TrimPrefix(openPRs, "SELECT 1") + `
			ORDER BY CASE WHEN rv.status = 'changes_requested' THEN 0 WHEN ` + checksFailing + ` THEN 1 WHEN ` + checksPending + ` THEN 2
				WHEN COALESCE(rv.status, '') != 'approved' OR NOT ` + checksSucceeded + ` THEN 3 ELSE 4 END, l.linked_at, l.pr_number LIMIT 1), '')
		FROM tickets t WHERE t.id IN (SELECT value FROM json_each(?))`
	rows, err := r.db.QueryContext(ctx, stmt, append(args, login, idsJSON(ids))...)
	if err != nil {
		return nil, fmt.Errorf("read lane reasons: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id, reason, trail, pr string
		if err := rows.Scan(&id, &reason, &trail, &pr); err != nil {
			return nil, fmt.Errorf("read lane reasons: %w", err)
		}
		d := tickets.LaneDetail{Reason: tickets.LaneReason(reason)}
		if trail != "" {
			var run struct{ ID, State string }
			if err := json.Unmarshal([]byte(trail), &run); err != nil {
				return nil, fmt.Errorf("read lane run of %s: %w", id, err)
			}
			d.TrailID, d.TrailState = run.ID, run.State
		}
		if pr != "" {
			d.PR = &tickets.LanePR{}
			if err := json.Unmarshal([]byte(pr), d.PR); err != nil {
				return nil, fmt.Errorf("read lane pull request of %s: %w", id, err)
			}
		}
		out[id] = d
	}
	return out, rows.Err()
}
