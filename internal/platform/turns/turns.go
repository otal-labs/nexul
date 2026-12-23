// Package turns has the changes to one record made one after the other. A save that writes every field takes back what
// another one made meanwhile of the same read; inside a turn the read is of what the last one left.
package turns

import "sync"

// Turns is a turn per id, for the one server that owns the database. The zero value is ready to use.
type Turns struct {
	byID sync.Map // id to its *sync.Mutex
}

// Take waits for id's turn and holds it until done is called. A holder must not take the same id again.
func (t *Turns) Take(id string) (done func()) {
	turn, _ := t.byID.LoadOrStore(id, &sync.Mutex{})
	turn.(*sync.Mutex).Lock()
	return turn.(*sync.Mutex).Unlock
}
