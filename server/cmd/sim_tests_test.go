package main

import (
	"database/sql"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
)

// simResult is one test result of a ticket as the model holds it: its outcome, its label and whether a person set it.
type simResult struct {
	passed      bool
	label       string
	labelPerson bool
	// at is when it was recorded, which orders a ticket's results once a merge brings another's in.
	at time.Time
}

var simLabels = []string{"", tickets.LabelProductBug, "flaky", "environment", "test_data", "infra"}

// simPNG is a one-pixel image, the smallest thing a screenshot can be.
var simPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==") //nolint:errcheck // the constant is valid base64

// screenshots is what a result shows for kind: nothing, an id nobody uploaded, or an image a uploaded to the ticket;
// real reports the last.
func (w *simWorld) screenshots(a simActor, t *simTicket, kind int) (ids []string, real bool) {
	switch kind % 3 {
	case 0:
		return nil, false
	case 1:
		return []string{"made-up-screenshot"}, false
	}
	att, err := w.svc.attachmentsSvc.Upload(w.as(a), attachments.Owner{TicketID: t.id}, "shot.png", simPNG)
	if err != nil {
		return nil, false
	}
	return []string{att.ID}, true
}

var simTestOps = []simOpDef{
	{kind: "test.pass", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		// Results are ordered by the second they were recorded in.
		time.Sleep(time.Second)
		shots, real := w.screenshots(a, t, op.B)
		_, err := w.svc.ticketsSvc.TestPass(w.as(a), t.id, tickets.TestReport{Screenshots: shots, Checked: []string{"It loads."}}, a.actor.MCP)
		w.classified("test pass", err)
		if !w.m.can(a, permissions.TicketsWrite, t.project) {
			w.expect(simRefused(err), "a test result needs tickets:write", "%s got %v", a.name, err)
			return
		}
		// A named screenshot is an image on the ticket, and a pass over MCP names one.
		if !real && (len(shots) > 0 || a.actor.MCP) {
			w.expect(err != nil, "a pass shows only images attached to its ticket, and one over MCP shows one", "%s passed %s showing %v", a.name, t.id, shots)
			return
		}
		if err != nil {
			return
		}
		t.results = append(t.results, &simResult{passed: true, at: w.now()})
		w.m.tested = t
	}},
	{kind: "test.fail", weight: 8, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		time.Sleep(time.Second)
		label := simLabels[op.B%len(simLabels)]
		shots, real := w.screenshots(a, t, op.B/len(simLabels))
		_, err := w.svc.ticketsSvc.TestFail(w.as(a), t.id, tickets.TestReport{Actual: "It does not load.", Screenshots: shots, Classification: label}, a.actor.MCP)
		w.classified("test fail", err)
		if !w.m.can(a, permissions.TicketsWrite, t.project) {
			w.expect(simRefused(err), "a test result needs tickets:write", "%s got %v", a.name, err)
			return
		}
		// A named screenshot is an image on the ticket, and an unlabelled fail over MCP names one.
		if !real && (len(shots) > 0 || (a.actor.MCP && label == "")) {
			w.expect(err != nil, "a fail shows only images attached to its ticket, and an unlabelled one over MCP shows one", "%s failed %s showing %v", a.name, t.id, shots)
			return
		}
		if err != nil {
			return
		}
		t.results = append(t.results, &simResult{label: label, labelPerson: a.person() && label != "", at: w.now()})
		w.m.tested = t
	}},
	{kind: "test.label", weight: 8, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil || len(t.results) == 0 {
			return
		}
		at := op.B % len(t.results)
		r, label := t.results[at], simLabels[1+(op.B/7)%(len(simLabels)-1)]
		var id string
		if err := w.db.QueryRow(`SELECT id FROM ticket_evidence WHERE ticket_id = ? AND kind = 'test' ORDER BY created_at, id LIMIT 1 OFFSET ?`, t.id, at).Scan(&id); err != nil {
			w.violate("every test result recorded is stored", "result %d of ticket %s: %v", at, t.id, err)
			return
		}
		_, err := w.svc.ticketsSvc.ClassifyTest(w.as(a), t.id, id, label, a.actor.MCP)
		w.classified("label a test result", err)
		switch {
		case !w.m.can(a, permissions.TicketsWrite, t.project):
			w.expect(simRefused(err), "a label needs tickets:write", "%s got %v", a.name, err)
		case r.passed:
			w.expect(err != nil, "a passed result takes no label", "%s labelled a pass of %s %s", a.name, t.id, label)
		case r.labelPerson && !a.person():
			w.expect(err != nil, "a label a person set is changed only by a person in their browser", "%s relabelled %s on %s", a.name, r.label, t.id)
		case err == nil:
			r.label, r.labelPerson = label, a.person()
			w.m.tested = t
		}
	}},
}

// simRuleTests: every result recorded is stored with the outcome and label the model holds, so a refused result
// records nothing and a person's label stands until a person changes it.
func simRuleTests(w *simWorld) {
	for _, t := range w.m.liveTickets() {
		if len(t.results) == 0 && t != w.m.tested {
			continue
		}
		stored, ok := simQuery(w, "test results", `SELECT passed, classification, classified_by_person FROM ticket_evidence
			WHERE ticket_id = ? AND kind = 'test' ORDER BY created_at, id`, func(rows *sql.Rows) (simResult, error) {
			var passed sql.NullBool
			var r simResult
			err := rows.Scan(&passed, &r.label, &r.labelPerson)
			r.passed = passed.Bool
			return r, err
		}, t.id)
		if !ok {
			return
		}
		want := make([]simResult, len(t.results))
		for i, r := range t.results {
			want[i] = simResult{passed: r.passed, label: r.label, labelPerson: r.labelPerson}
		}
		if fmt.Sprint(stored) != fmt.Sprint(want) {
			w.violate("a ticket's test results are the ones recorded, each with the label last set by who may set it", "ticket %s stores %v, the model %v", t.id, stored, want)
			return
		}
	}
	simRuleNewestTest(w)
}

// simRuleNewestTest: the result a ticket's evidence counts, which alone can prove it, is its newest.
func simRuleNewestTest(w *simWorld) {
	t := w.m.tested
	if t == nil || t.deleted || len(t.results) == 0 {
		return
	}
	ev, err := w.svc.ticketsSvc.Evidence(w.as(w.actors[0]), t.id)
	if err != nil || ev == nil || ev.Test == nil {
		w.violate("a ticket's evidence shows its newest test result", "ticket %s: %+v, %v", t.id, ev, err)
		return
	}
	newest := t.results[len(t.results)-1]
	if ev.Test.Passed != newest.passed || ev.Test.Classification != newest.label || (ev.Proven && !newest.passed) {
		w.violate("only a ticket's newest test result counts, and a fail never reads proven", "ticket %s counts passed=%v label=%q proven=%v, its newest is %+v",
			t.id, ev.Test.Passed, ev.Test.Classification, ev.Proven, *newest)
	}
}
