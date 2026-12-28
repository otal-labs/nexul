package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/plays"
)

// playRunsFrom joins each run to its live doc, so readClause can say whether a doc run's doc is reached; a trashed one is not.
const playRunsFrom = "play_trails pt LEFT JOIN docs d ON pt.target_type = 'doc' AND d.id = pt.target_id AND d.deleted_at IS NULL"

// whereRunScope adds the conditions that keep the runs scope shows: in its projects, a doc run only on a reached doc, and
// a ticket's as whereTicketRuns says.
func whereRunScope(where func(cond string, args ...any), scope plays.RunScope) {
	if !scope.All {
		where("pt.project_id IN (SELECT value FROM json_each(?))", idsJSON(scope.ProjectIDs))
	}
	if scope.Docs != nil {
		cond, args := readClause("d", scope.Docs)
		where("(pt.target_type <> 'doc' OR "+cond+")", args...)
	}
	whereTicketRuns(where, scope.Tickets)
}

// whereTicketRuns keeps the runs on tickets that t lets through, by the project a ticket is in now; one that is gone keeps
// its run's.
func whereTicketRuns(where func(cond string, args ...any), t *plays.TicketRuns) {
	if t == nil {
		return
	}
	where(`(pt.target_type <> 'ticket' OR (pt.starter_id = ? AND pt.starter_id <> '')
		OR COALESCE((SELECT tk.project_id FROM tickets tk WHERE tk.id = pt.target_id), pt.project_id) IN (SELECT value FROM json_each(?)))`,
		t.Mine, idsJSON(t.ProjectIDs))
}

func (r *PlayTrailsRepo) ListPlayRuns(ctx context.Context, playID string, scope plays.RunScope, waiting bool, w paging.Window) ([]plays.PlayRun, int, error) {
	q := &pageQuery{from: playRunsFrom, id: "pt.id", order: "pt.started_at DESC, pt.id DESC"}
	q.where("pt.play_id = ?", playID)
	if waiting {
		q.where("pt.state = ?", string(plays.TrailWaiting))
		q.order = "pt.started_at, pt.id"
	}
	whereRunScope(q.where, scope)
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page the runs of play %s: %w", playID, err)
	}
	if len(ids) == 0 {
		return []plays.PlayRun{}, total, nil
	}
	rows, err := r.q.ListPlayRunsByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, 0, fmt.Errorf("read the runs of play %s: %w", playID, err)
	}
	runs := make([]plays.PlayRun, 0, len(rows))
	for _, row := range rows {
		t, err := toTrail(row.PlayTrail)
		if err != nil {
			return nil, 0, err
		}
		runs = append(runs, plays.PlayRun{Trail: *t, TargetKey: row.TargetKey, TargetTitle: row.TargetTitle, AutoPlayID: row.AutoPlayID})
	}
	return inOrder(ids, runs, func(run plays.PlayRun) string { return run.ID }), total, nil
}

func (r *PlaysRepo) RunHealth(ctx context.Context, playIDs []string, scope plays.RunScope, since time.Time) (out map[string]plays.RunHealth, err error) {
	out = make(map[string]plays.RunHealth, len(playIDs))
	if len(playIDs) == 0 {
		return out, nil
	}
	inScope, scopeArgs := "", []any{}
	whereRunScope(func(cond string, args ...any) {
		inScope += " AND " + cond
		scopeArgs = append(scopeArgs, args...)
	}, scope)
	// hand-written: sqlc cannot express the scope's optional conditions. Runs are kept for good, so it reads the week's, the
	// active ones and each play's newest by index. UNION ALL, since plain UNION finds the active ones by reading every run.
	stmt := `WITH p AS (SELECT value AS id FROM json_each(?)),
recent AS (SELECT pt.play_id, pt.state, pt.started_at FROM ` + playRunsFrom + ` WHERE pt.play_id IN (SELECT id FROM p) AND pt.rowid IN (
    SELECT w.rowid FROM play_trails w WHERE w.play_id IN (SELECT id FROM p) AND w.started_at >= ?
    UNION ALL SELECT a.rowid FROM play_trails a WHERE a.state IN ('starting', 'running', 'waiting'))` + inScope + `),
counts AS (SELECT play_id, SUM(started_at >= ?) AS runs, SUM(started_at >= ? AND state = 'failed') AS failed,
       SUM(state = 'waiting') AS waiting, SUM(state IN ('starting', 'running')) AS running FROM recent GROUP BY play_id)
SELECT p.id, COALESCE(c.runs, 0), COALESCE(c.failed, 0), COALESCE(c.waiting, 0), COALESCE(c.running, 0), n.state, n.started_at
FROM p LEFT JOIN counts c ON c.play_id = p.id
JOIN play_trails n ON n.rowid = (SELECT pt.rowid FROM ` + playRunsFrom + ` WHERE pt.play_id = p.id` + inScope + ` ORDER BY pt.started_at DESC, pt.id DESC LIMIT 1)`
	args := append([]any{idsJSON(playIDs), since.Unix()}, scopeArgs...)
	args = append(append(args, since.Unix(), since.Unix()), scopeArgs...)
	rows, err := r.db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("read the health of %d plays: %w", len(playIDs), err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var (
			playID, state                     string
			runs, failed, waitingNow, running int
			last                              int64
		)
		if err := rows.Scan(&playID, &runs, &failed, &waitingNow, &running, &state, &last); err != nil {
			return nil, fmt.Errorf("scan play health: %w", err)
		}
		out[playID] = plays.RunHealth{
			LastRun:  &plays.LastRun{State: plays.TrailState(state), StartedAt: time.Unix(last, 0).UTC()},
			Runs7d:   runs,
			Failed7d: failed,
			Waiting:  waitingNow,
			Running:  running,
		}
	}
	return out, rows.Err()
}

// RunStats counts the 7- and 30-day windows of a play's runs in one statement: r is each run that reached a computer, and
// whether a schedule or doc.changed auto play started it, which reruns a target by design; v adds its seconds once ended,
// whether the play's next run on its target started within a day of its end and was not such a routine run, and whether
// a day has passed since it ended; x ranks the ended ones per window so the middle one gives the median, and the ones with
// a token count the same way.
func (r *PlaysRepo) RunStats(ctx context.Context, playID string, scope plays.RunScope, now time.Time) (out plays.RunStats, err error) {
	week, month := now.Add(-7*24*time.Hour).Unix(), now.Add(-30*24*time.Hour).Unix()
	out = plays.RunStats{Week: plays.RunWindow{Days: 7}, Month: plays.RunWindow{Days: 30}}
	where, args := "pt.play_id = ? AND pt.started_at >= ? AND pt.computer_id <> ''", []any{playID, month}
	whereRunScope(func(cond string, condArgs ...any) {
		where += " AND " + cond
		args = append(args, condArgs...)
	}, scope)
	args = append(args, int64(plays.RedoneWithin.Seconds()), now.Add(-plays.RedoneWithin).Unix(), week, month)
	// hand-written: sqlc cannot express the scope's optional conditions.
	stmt := `WITH r AS (
  SELECT pt.id, pt.target_type, pt.target_id, pt.started_at, pt.ended_at, pt.state,
         json_extract(pt.usage, '$.total.input_tokens') + json_extract(pt.usage, '$.total.output_tokens') AS tokens,
         EXISTS (SELECT 1 FROM play_queue q WHERE q.trail_id = pt.id AND q.trail_id <> '' AND q.moment IN ('` + string(plays.MomentSchedule) + `', '` + string(plays.MomentDocChanged) + `')) AS routine
  FROM ` + playRunsFrom + ` WHERE ` + where + `),
v AS (
  SELECT started_at, state, tokens,
         CASE WHEN state IN ('done', 'failed', 'interrupted') AND ended_at IS NOT NULL THEN ended_at - started_at END AS secs,
         state = 'done' AND COALESCE(LEAD(started_at) OVER n <= ended_at + ? AND NOT LEAD(routine) OVER n, 0) AS redone,
         COALESCE(ended_at <= ?, 0) AS settled
  FROM r WINDOW n AS (PARTITION BY target_type, target_id ORDER BY started_at, id)),
x AS (
  SELECT w.days, v.state, v.secs, v.redone, v.settled, v.tokens,
         ROW_NUMBER() OVER (PARTITION BY w.days ORDER BY v.secs IS NULL, v.secs) AS rn,
         COUNT(v.secs) OVER (PARTITION BY w.days) AS ended,
         ROW_NUMBER() OVER (PARTITION BY w.days ORDER BY v.tokens IS NULL, v.tokens) AS tn,
         COUNT(v.tokens) OVER (PARTITION BY w.days) AS counted
  FROM (SELECT 7 AS days, ? AS since UNION ALL SELECT 30, ?) w JOIN v ON v.started_at >= w.since)
SELECT days, COUNT(*), SUM(state = 'done' AND NOT redone AND settled), SUM(redone), SUM(state = 'failed'), SUM(state = 'interrupted'),
       MAX(CASE WHEN secs IS NOT NULL AND rn = (ended + 1) / 2 THEN secs END),
       COUNT(tokens), SUM(tokens), MAX(CASE WHEN tn = (counted + 1) / 2 THEN tokens END)
FROM x GROUP BY days`
	rows, err := r.db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return out, fmt.Errorf("read the run stats of play %s: %w", playID, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		w := plays.RunWindow{}
		if err := rows.Scan(&w.Days, &w.Runs, &w.Succeeded, &w.Redone, &w.Failed, &w.Stopped, &w.MedianSeconds,
			&w.CountedRuns, &w.TotalTokens, &w.MedianTokens); err != nil {
			return out, fmt.Errorf("scan play run stats: %w", err)
		}
		if w.Days == 7 {
			out.Week = w
			continue
		}
		out.Month = w
	}
	return out, rows.Err()
}
