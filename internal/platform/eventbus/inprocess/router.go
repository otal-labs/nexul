package inprocess

import (
	"sync/atomic"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// subscriber delivers events to its middleware-wrapped handler one at a time, so in-flight work drains under Close.
type subscriber struct {
	topic    string
	consumer string
	// relayed takes what the outbox relay hands over and ch what is published straight on the bus, each with its own
	// buffer: a burst of the latter would otherwise make the relay wait, and every other topic behind it.
	relayed chan *delivery
	// waiting counts the events handed to it that its handler has not returned for.
	waiting atomic.Int64
	ch      chan *delivery
	stop    chan struct{}
	chain   eventbus.Handler
	bus     *Bus
}

func (s *subscriber) run() {
	defer s.bus.wg.Done()
	for {
		select {
		case <-s.stop:
			return
		case <-s.bus.ctx.Done():
			return
		case d := <-s.relayed:
			s.handle(d)
		case d := <-s.ch:
			s.handle(d)
		}
	}
}

// delivery is one event on a subscriber's channel and, for a tracked publish, the count it settles.
type delivery struct {
	ev  eventbus.Event
	ack *settle
}

func (s *subscriber) handle(d *delivery) {
	ev := d.ev
	ctx := logging.CtxWithTraceID(s.bus.ctx, ev.TraceID)
	ctx = logging.CtxWithLogger(ctx, s.bus.log)
	// What a handler writes in answer to a held call's event is held to the same tools (ADR 0236).
	ctx = eventbus.WithHeldTo(ctx, ev.HeldTo)
	ctx = eventbus.WithNarrowed(ctx, ev.Narrowed)
	err := s.chain(ctx, ev)
	if err != nil {
		s.bus.log.Error("event handler failed", "topic", ev.Topic, "id", ev.ID, "err", err)
	}
	s.waiting.Add(-1)
	d.ack.done(err)
}
