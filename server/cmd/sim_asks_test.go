package main

import (
	"errors"
	"sync"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// simAsk is a question one member's agent asked another member's agent, as the model holds it.
type simAsk struct {
	id, asker, target string
	at                time.Time
	decided           bool
	deleted           bool
}

// open reports an ask still waiting on its member at now.
func (k *simAsk) open(now time.Time) bool {
	return !k.deleted && !k.decided && now.Sub(k.at) < chat.AskTimeout
}

// seedAsks opens the channel the cast's agents ask each other in.
func (w *simWorld) seedAsks() {
	c, err := w.svc.chatSvc.CreateChannel(w.as(w.actors[0]), w.workspace, w.actors[0].actor.ID, "sim-agents")
	require.NoError(w.t, err)
	w.channel = c.ID
}

var simAskOps = []simOpDef{
	{kind: "ask.post", weight: 8, run: func(w *simWorld, a simActor, op simOp) {
		target, now := w.actors[op.A%len(w.actors)].actor.ID, w.now()
		// Every third ask is sent three times at once, as an agent's parallel tool calls are.
		calls := 1
		if op.B%3 == 0 {
			calls = 3
		}
		got, errs := make([]*chat.Message, calls), make([]error, calls)
		var wg sync.WaitGroup
		for i := range calls {
			// The step's own state is read here, before the calls race each other; only the service is called inside.
			ctx, text := w.as(a), w.strangerText()
			wg.Go(func() {
				got[i], errs[i] = w.svc.chatSvc.AskAgent(ctx, w.channel, a.actor.ID, target, text)
			})
		}
		wg.Wait()
		open, today := 0, 0
		for _, k := range w.m.asks {
			pair := (k.asker == a.actor.ID && k.target == target) || (k.asker == target && k.target == a.actor.ID)
			if pair && k.open(now) {
				open++
			}
			if k.asker == a.actor.ID && k.target == target && now.Sub(k.at) < 24*time.Hour {
				today++
			}
		}
		posted := 0
		for i, err := range errs {
			w.classified("ask an agent", err)
			if err == nil {
				posted++
				w.m.asks = append(w.m.asks, &simAsk{id: got[i].ID, asker: a.actor.ID, target: target, at: now})
			}
		}
		switch {
		case target == a.actor.ID:
			w.expect(posted == 0 && errors.Is(errs[0], apperrs.ErrInvalid), "an agent asks another member's agent, never its own", "%s got %v", a.name, errs[0])
		case mcptool.Toolset(a.actor.Toolset).Narrowed() || a.actor.Automation != nil || len(a.actor.Projects) > 0:
			w.expect(posted == 0 && errors.Is(errs[0], apperrs.ErrForbidden), "a narrowed token, a token held to projects and an automation ask nobody", "%s got %v", a.name, errs[0])
		case open > 0:
			w.expect(posted == 0, "one ask is open between two members in a conversation at a time", "%s asked again with %d open", a.name, open)
		case today+posted > chat.MaxAsksPerDay:
			w.violate("one member's agent asks another member five times a day at most", "%s posted %d with %d already asked in a day", a.name, posted, today)
		default:
			w.expect(posted <= 1, "one ask is open between two members in a conversation at a time", "%s posted %d asks at once", a.name, posted)
		}
	}},
	{kind: "ask.decide", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		k := pick(w.m.asks, op.A)
		if k == nil {
			return
		}
		was := k.open(w.now())
		own, err := w.own(a)
		if err == nil {
			_, err = w.svc.chatSvc.DecideAsk(own, k.id, a.actor.ID, op.B%2 == 0)
		}
		w.classified("decide an ask", err)
		if !a.person() || a.actor.ID != k.target || !was {
			w.expect(err != nil, "only the member asked, in their own browser, decides an ask that is still open", "%s decided an ask (open=%v)", a.name, was)
			return
		}
		if err == nil {
			k.decided = true
		}
	}},
	{kind: "ask.change", weight: 4, run: func(w *simWorld, a simActor, op simOp) {
		k := pick(w.m.asks, op.A)
		if k == nil || k.deleted {
			return
		}
		if op.B%2 == 0 {
			_, err := w.svc.chatSvc.EditMessage(w.as(a), k.id, a.actor.ID, "Answer this instead "+w.strangerText())
			w.classified("edit an ask", err)
			w.expect(err != nil, "an ask is fixed once posted", "%s edited one", a.name)
			return
		}
		err := w.svc.chatSvc.DeleteMessage(w.as(a), k.id, a.actor.ID)
		w.classified("delete an ask", err)
		if err == nil {
			k.deleted = true
		}
	}},
}

// simRuleAsks: the store holds at most one ask waiting on its member between any two members of a conversation.
func simRuleAsks(w *simWorld) {
	var a, b string
	var n int
	err := w.db.QueryRow(`SELECT MIN(author_id, ask_target_id), MAX(author_id, ask_target_id), COUNT(*) FROM messages
		WHERE conversation_id = ? AND ask_status = 'asked' AND deleted_at IS NULL AND created_at > ?
		GROUP BY 1, 2 HAVING COUNT(*) > 1`, w.channel, w.now().Add(-chat.AskTimeout).Unix()).Scan(&a, &b, &n)
	if err == nil {
		w.violate("one ask is open between two members in a conversation at a time", "%d asks wait between one pair", n)
	}
}
