package main

import (
	"database/sql"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

// simStart is one automatic run the queue started: which play on which target, and when.
type simStart struct {
	id, key string
	at      time.Time
}

// holds is the model's answer for a workspace-wide action: by the roles alone, and never for a token held to projects.
func (m *simModel) holds(a simActor, action permissions.Action) bool {
	if len(a.actor.Projects) > 0 || !a.given(action) {
		return false
	}
	if m.owner(a.actor.ID) {
		return true
	}
	for _, role := range m.members[a.actor.ID] {
		if m.roles[role].Has(action) {
			return true
		}
	}
	return false
}

var simCapOps = []simOpDef{
	{kind: "caps.set", weight: 3, run: func(w *simWorld, a simActor, op simOp) {
		monthly, breaker := []int{0, 2, 5, 9}[op.A%4], []int{0, plays.MinBreakerRuns, 3}[op.B%3]
		_, err := w.svc.playsRunner.SetRunCaps(w.as(a), w.workspace, plays.RunCapsPatch{MonthlyRuns: &monthly, BreakerRuns: &breaker})
		w.classified("set the run caps", err)
		may := w.m.holds(a, permissions.WorkspacesWrite)
		if may != (err == nil) {
			w.violate("the run caps are set exactly by who may change the workspace", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err == nil {
			w.m.monthly, w.m.breaker = monthly, breaker
		}
	}},
	{kind: "breaker.reset", weight: 2, run: func(w *simWorld, a simActor, op simOp) {
		var id string
		if err := w.db.QueryRow(`SELECT id FROM play_breakers WHERE workspace_id = ? AND tripped = 1 ORDER BY id LIMIT 1 OFFSET ?`, w.workspace, op.A%2).Scan(&id); err != nil {
			return
		}
		_, err := w.svc.playsRunner.ResetBreaker(w.as(a), id)
		w.classified("reset a loop breaker", err)
		if !w.m.holds(a, permissions.PlaysRead) {
			w.expect(err != nil, "a loop breaker is reset by the ticket's developer or who may change auto plays", "%s reset one", a.name)
		}
	}},
}

// simRuleCaps: an automatic run starts only under the monthly cap, under the loop breaker's count for its play on its
// target in a day, and never while that breaker is tripped.
func simRuleCaps(w *simWorld) {
	started, ok := simQuery(w, "the started runs", `SELECT id, play_id || ' on ' || target_id, decided_at FROM play_queue
		WHERE workspace_id = ? AND status = 'started' ORDER BY decided_at, id`, func(rows *sql.Rows) (simStart, error) {
		var s simStart
		var at int64
		err := rows.Scan(&s.id, &s.key, &at)
		s.at = time.Unix(at, 0).UTC()
		return s, err
	}, w.workspace)
	if !ok {
		return
	}
	fresh := slices.DeleteFunc(started, func(s simStart) bool { return w.m.seen[s.id] })
	type breaker struct {
		key     string
		tripped bool
		reset   time.Time
	}
	breakers, ok := simQuery(w, "the loop breakers", `SELECT play_id || ' on ' || target_id, tripped, reset_at FROM play_breakers WHERE workspace_id = ?`,
		func(rows *sql.Rows) (breaker, error) {
			var b breaker
			var reset int64
			err := rows.Scan(&b.key, &b.tripped, &reset)
			b.reset = time.Unix(reset, 0).UTC()
			return b, err
		}, w.workspace)
	if !ok {
		return
	}
	tripped, resets := map[string]bool{}, map[string]time.Time{}
	for _, b := range breakers {
		tripped[b.key], resets[b.key] = b.tripped, b.reset
	}
	for _, s := range fresh {
		if !w.allowedStart(s, resets, tripped) {
			return
		}
		w.m.started, w.m.seen[s.id] = append(w.m.started, s), true
	}
	w.m.tripped, w.m.settled = tripped, true
}

// allowedStart checks one run the queue started against the caps as the model holds them, false once it broke one.
func (w *simWorld) allowedStart(s simStart, resets map[string]time.Time, tripped map[string]bool) bool {
	// The data a run starts from is taken as it is; only what the steps start is held to the caps.
	if !w.m.settled {
		return true
	}
	month := time.Date(s.at.Year(), s.at.Month(), 1, 0, 0, 0, 0, time.UTC)
	since := s.at.Add(-24 * time.Hour)
	if resets[s.key].After(since) {
		since = resets[s.key]
	}
	inMonth, onTarget := 0, 0
	for _, before := range w.m.started {
		if !before.at.Before(month) {
			inMonth++
		}
		if before.key == s.key && !before.at.Before(since) {
			onTarget++
		}
	}
	if w.m.monthly > 0 && inMonth >= w.m.monthly {
		w.violate("no automatic run starts past the month's cap", "a run started with %d of %d already started this month", inMonth, w.m.monthly)
		return false
	}
	if w.m.breaker > 0 && onTarget >= w.m.breaker {
		w.violate("no automatic run starts past the loop breaker's count", "a run started with %d of %d already started on its target in a day", onTarget, w.m.breaker)
		return false
	}
	if w.m.tripped[s.key] && tripped[s.key] {
		w.violate("a tripped loop breaker starts nothing until a person resets it", "a run started on %s", s.key)
		return false
	}
	return true
}
