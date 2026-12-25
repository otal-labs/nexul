// Package turns has the changes to one record made one after the other. A save that writes every field takes back what
// another one made meanwhile of the same read; inside a turn the read is of what the last one left.
package turns

import "sync"

// Turns is a turn per id, for the one server that owns the database. The zero value is ready to use.
type Turns struct {
	mu sync.Mutex
	// byID holds the ids somebody has or waits for alone: many are taken before the record is looked up, so whatever a
	// caller types is one.
	byID map[string]*turn
}

type turn struct {
	sync.Mutex
	takers int
}

// Take waits for id's turn and holds it until done is called. A holder must not take the same id again.
func (t *Turns) Take(id string) (done func()) {
	t.mu.Lock()
	if t.byID == nil {
		t.byID = map[string]*turn{}
	}
	mine := t.byID[id]
	if mine == nil {
		mine = &turn{}
		t.byID[id] = mine
	}
	mine.takers++
	t.mu.Unlock()
	mine.Lock()
	return func() {
		mine.Unlock()
		t.mu.Lock()
		defer t.mu.Unlock()
		if mine.takers--; mine.takers == 0 {
			delete(t.byID, id)
		}
	}
}
