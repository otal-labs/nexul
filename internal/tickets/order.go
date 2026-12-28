package tickets

import (
	"encoding/json"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
)

// OrderChange says how a move by hand changed the order of its column and category, so that whoever holds that order can
// follow it without reading it again (ADR 0610).
type OrderChange struct {
	From  int    `json:"from" jsonschema:"With to and by: every other ticket there whose position was from this to to, both included, moved down by by."`
	To    int    `json:"to"`
	By    int    `json:"by" jsonschema:"0 when no other ticket had to make room."`
	Check uint32 `json:"check" jsonschema:"The 32-bit FNV-1a hash of every ticket there after the move, each as <id>:<position>; and sorted by id. An order that hashes to anything else has missed a change: read it again."`
}

// CheckOrder is OrderChange's Check of the tickets of one column and category, by id. It is one hash over all of them, not
// a sum of one each: two cards moved by the same amount would cancel out in that.
func CheckOrder(positions map[string]int) uint32 {
	h := fnv.New32a()
	for _, id := range slices.Sorted(maps.Keys(positions)) {
		_, _ = h.Write([]byte(id + ":" + strconv.Itoa(positions[id]) + ";"))
	}
	return h.Sum32()
}

// PlacedTicket is a ticket put at a place by hand, with what that did to the others.
type PlacedTicket struct {
	*Ticket
	Order OrderChange
}

// MarshalJSON is the ticket's own wire shape with the order beside it; the embedded ticket's would leave it out.
func (p PlacedTicket) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ticketJSON
		Order OrderChange `json:"order"`
	}{p.wire(), p.Order})
}
