package storage

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/tickets"
)

// followed is the cell a client holds after it followed a move without reading, as client-core/ticketOrder.ts does it.
func followed(held map[string]int, id string, at tickets.Cell) map[string]int {
	out := maps.Clone(held)
	for other, position := range held {
		if other != id && position >= at.Order.From && position <= at.Order.To {
			out[other] = position + at.Order.By
		}
	}
	out[id] = at.Position
	return out
}

// Whatever the order was and wherever a card goes, somebody who follows the move from the order before it has either the
// order as it is stored, or a check that says they haven't. With no two cards on one place they always have it.
func TestTicketsRepo_AMovesOrderLeadsToTheStoredOneOrSaysItDoesNot(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	const cards = 8
	card := func(i int) string { return fmt.Sprintf("t-%d", i) }
	for i := range cards {
		require.NoError(t, s.Tickets.Create(t.Context(), newTestTicket(card(i), "")))
	}
	stored := func(t require.TestingT) map[string]int {
		rows, err := s.db.Query(`SELECT id, position FROM tickets`)
		require.NoError(t, err)
		defer func() { require.NoError(t, rows.Close()) }()
		out := map[string]int{}
		for rows.Next() {
			var id string
			var position int
			require.NoError(t, rows.Scan(&id, &position))
			out[id] = position
		}
		require.NoError(t, rows.Err())
		return out
	}
	rapid.Check(t, func(t *rapid.T) {
		for i := range cards {
			_, err := s.db.Exec(`UPDATE tickets SET position = ? WHERE id = ?`, rapid.IntRange(0, 12).Draw(t, "position"), card(i))
			require.NoError(t, err)
		}
		for range rapid.IntRange(1, 6).Draw(t, "moves") {
			before := stored(t)
			places := map[int]bool{}
			for _, position := range before {
				places[position] = true
			}
			id := card(rapid.IntRange(0, cards-1).Draw(t, "card"))
			var got tickets.Cell
			moved := func(at tickets.Cell) eventbus.OutboxEvent {
				got = at
				return eventbus.OutboxEvent{ID: ids.New(), Topic: tickets.TopicPositionChanged, Payload: tickets.PositionChangedEvent{TicketID: id}}
			}
			// One past the last card names nobody.
			next := tickets.Neighbours{After: card(rapid.IntRange(0, cards).Draw(t, "after")), Before: card(rapid.IntRange(0, cards).Draw(t, "before"))}
			move := func() error { return s.Tickets.SetNeighbours(t.Context(), id, next, time.Now(), moved) }
			if rapid.Bool().Draw(t, "by number") {
				position := rapid.IntRange(0, 14).Draw(t, "to")
				move = func() error { return s.Tickets.SetPosition(t.Context(), id, position, time.Now(), moved) }
			}
			require.NoError(t, move())

			after, has := stored(t), followed(before, id, got)
			require.Equal(t, tickets.CheckOrder(after), got.Order.Check, "the check is of what is stored")
			if tickets.CheckOrder(has) == got.Order.Check {
				require.Equal(t, after, has)
			}
			if len(places) == cards {
				require.Equal(t, after, has, "no two cards shared a place, so nobody has to read")
			}
		}
	})
}
