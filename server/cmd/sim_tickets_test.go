package main

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// simTicket is the model's ticket: where it is and who holds it.
type simTicket struct {
	id      string
	project string
	deleted bool
	// claimID is the secret of the claim held, "" when nobody holds the ticket; a lapsed claim keeps its holder.
	claimID    string
	claimBy    string
	claimUntil *time.Time
	// stranger is set when no member wrote its text; mergedFrom are the tickets merged into it now, and heldStranger
	// is set once a stranger's ticket was ever among them.
	stranger     bool
	mergedInto   *simTicket
	mergedFrom   []*simTicket
	heldStranger bool
	// results are its test results, oldest first; moved are those a merge took to the survivor.
	results []*simResult
	moved   []*simResult
}

// live reports whether the model's claim still holds at now, to the second as the store keeps it.
func (t *simTicket) live(now time.Time) bool {
	return t.claimID != "" && t.claimUntil != nil && t.claimUntil.Unix() > now.Unix()
}

func (m *simModel) liveTickets() []*simTicket {
	var out []*simTicket
	for _, t := range m.tickets {
		if !t.deleted {
			out = append(out, t)
		}
	}
	return out
}

const simMaxTickets = 10

var simTicketOps = []simOpDef{
	{kind: "ticket.create", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		if len(w.m.tickets) >= simMaxTickets {
			return
		}
		tk, err := w.svc.ticketsSvc.Create(w.as(a), w.project, fmt.Sprintf("Ticket %d", len(w.m.tickets)+1), "Steps to reproduce.", "", "")
		w.classified("ticket create", err)
		may := w.m.can(a, permissions.TicketsWrite, w.project)
		if may != (err == nil) {
			w.violate("a ticket is created exactly by who may write tickets", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err == nil {
			w.m.tickets = append(w.m.tickets, &simTicket{id: tk.ID, project: w.project})
		}
	}},
	{kind: "ticket.read", weight: 4, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		got, err := w.svc.ticketsSvc.Get(w.as(a), t.id)
		w.classified("ticket get", err)
		may := w.m.can(a, permissions.TicketsRead, t.project)
		if may != (err == nil) {
			w.violate("a ticket is read exactly by who may read tickets", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err != nil {
			return
		}
		if (got.Claim != nil) != (t.claimID != "") || got.Claim.Live(w.now()) != t.live(w.now()) {
			w.violate("a ticket read shows the claim it holds", "ticket %s: read live=%v, the model until %v", t.id, got.Claim.Live(w.now()), t.claimUntil)
		}
	}},
	{kind: "claim.take", weight: 10, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		minutes := 1 + op.B%90
		now, agent := w.now(), w.agentOn(t.id)
		_, id, err := w.svc.ticketsSvc.Claim(w.as(a), t.id, minutes, "")
		w.classified("claim", err)
		switch {
		case a.actor.Automation != nil:
			w.expect(errors.Is(err, apperrs.ErrInvalid), "an automation never claims a ticket", "%s got %v", a.name, err)
		case !w.m.can(a, permissions.TicketsWrite, t.project):
			w.expect(simRefused(err), "a claim needs tickets:write", "%s got %v", a.name, err)
		case t.mergedInto != nil:
			w.expect(errors.Is(err, apperrs.ErrConflict), "a merged duplicate takes no claim", "%s claimed %s: %v", a.name, t.id, err)
		case t.live(now):
			w.expect(errors.Is(err, apperrs.ErrConflict), "a live claim refuses another", "%s claimed %s held until %v: %v", a.name, t.id, t.claimUntil, err)
		case agent:
			w.expect(errors.Is(err, apperrs.ErrConflict), "a ticket an assigned run waits on takes no claim", "%s claimed %s: %v", a.name, t.id, err)
		default:
			if err != nil || id == "" || id == t.claimID {
				w.violate("a free ticket is claimed under a new id", "%s on %s: id %q (was %q), %v", a.name, t.id, id, t.claimID, err)
				return
			}
			until := now.Add(time.Duration(minutes) * time.Minute)
			t.claimID, t.claimBy, t.claimUntil = id, w.m.logins[a.actor.ID], &until
		}
	}},
	{kind: "claim.renew", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		id := t.claimID
		if id == "" || op.B%4 == 0 {
			id = "made-up-claim-id"
		}
		minutes := 1 + op.B%90
		now := w.now()
		_, _, err := w.svc.ticketsSvc.Claim(w.as(a), t.id, minutes, id)
		w.classified("renew claim", err)
		switch {
		case a.actor.Automation != nil:
			w.expect(errors.Is(err, apperrs.ErrInvalid), "an automation never claims a ticket", "%s got %v", a.name, err)
		case !w.m.can(a, permissions.TicketsWrite, t.project):
			w.expect(simRefused(err), "a claim needs tickets:write", "%s got %v", a.name, err)
		case t.mergedInto != nil:
			w.expect(errors.Is(err, apperrs.ErrConflict), "a merged duplicate takes no claim", "%s renewed a claim on %s: %v", a.name, t.id, err)
		case id != t.claimID || w.m.logins[a.actor.ID] != t.claimBy:
			w.expect(errors.Is(err, apperrs.ErrConflict), "only a claim's holder renews it, with its own id", "%s renewed %s with %q: %v", a.name, t.id, id, err)
		default:
			if err != nil {
				w.violate("a claim's holder renews it", "%s on %s: %v", a.name, t.id, err)
				return
			}
			until := now.Add(time.Duration(minutes) * time.Minute)
			t.claimUntil = &until
		}
	}},
	{kind: "claim.release", weight: 4, run: func(w *simWorld, a simActor, op simOp) {
		t := pick(w.m.liveTickets(), op.A)
		if t == nil {
			return
		}
		_, err := w.svc.ticketsSvc.ReleaseClaim(w.as(a), t.id)
		w.classified("release claim", err)
		may := w.m.can(a, permissions.TicketsWrite, t.project)
		if may != (err == nil) {
			w.violate("a claim is released exactly by who may write tickets", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err == nil {
			t.claimID, t.claimBy, t.claimUntil = "", "", nil
		}
	}},
}

// expect records rule as broken unless held.
func (w *simWorld) expect(held bool, rule, format string, args ...any) {
	if !held {
		w.violate(rule, format, args...)
	}
}

// simRules are checked after every step, against the store itself.
var simRules = []func(w *simWorld){simRuleClaims, simRuleOneAgent, simRuleStrangers, simRuleDocs, simRuleMemories, simRuleTests, simRuleCaps, simRuleAsks}

// simRuleClaims: every ticket's stored claim is the model's, and a claim past its time has lapsed and kept its holder.
func simRuleClaims(w *simWorld) {
	now := w.now()
	stored := map[string][3]string{}
	for _, t := range w.m.liveTickets() {
		var claimID, by string
		var until sql.NullInt64
		if err := w.db.QueryRow(`SELECT claim_id, claimed_by, claimed_until FROM tickets WHERE id = ?`, t.id).Scan(&claimID, &by, &until); err != nil {
			w.violate("the store answers", "read the claim of %s: %v", t.id, err)
			return
		}
		at := ""
		if until.Valid {
			at = time.Unix(until.Int64, 0).UTC().Format(time.RFC3339)
		}
		stored[t.id] = [3]string{claimID, by, at}
	}
	for _, t := range w.m.liveTickets() {
		if t.claimID != "" && !t.live(now) {
			t.claimUntil = nil
		}
		want := [3]string{t.claimID, t.claimBy, ""}
		if t.claimUntil != nil {
			want[2] = t.claimUntil.UTC().Truncate(time.Second).Format(time.RFC3339)
		}
		if got := stored[t.id]; got != want {
			w.violate("a claim is a lease that lapses on its own and keeps its holder", "ticket %s: id %v, holder %v, until %q against %q", t.id, got[0] == want[0], got[1] == want[1], got[2], want[2])
			return
		}
	}
}

// simRegressions are the shrunk sequences of rules a seed once broke, each replayed in the normal suite.
var simRegressions = map[string][]simOp{
	// A token made a doc in an open folder and moved it into the folder that requires review.
	"an agent's doc moved into a Require-review folder": {
		{Kind: "doc.create", Actor: 4, A: 0, B: 0},
		{Kind: "doc.move", Actor: 4, A: 0, B: 2},
	},
}
