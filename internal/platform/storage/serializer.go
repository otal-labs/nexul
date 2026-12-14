package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/otal-labs/nexul/internal/platform/wake"
)

type Serializer struct {
	// A channel, not a sync.Mutex: synctest counts a wait on it as durable, so a holder's busy wait on the clock ends.
	mu        chan struct{}
	committed wake.Broadcast
	watches   []*tableWatch
	// wrote is the writes the open transaction made, per table; unknown means the connection could not report them.
	wrote   map[string]writeOps
	unknown bool
}

type writeOps uint8

const (
	opInsert writeOps = 1 << iota
	opUpdate
	opDelete
)

// TableWrite is the writes to one table that can give a background loop work.
type TableWrite struct {
	table string
	ops   writeOps
}

// Inserts is a row inserted into table.
func Inserts(table string) TableWrite { return TableWrite{table: table, ops: opInsert} }

// Changes is a row updated in or deleted from table.
func Changes(table string) TableWrite { return TableWrite{table: table, ops: opUpdate | opDelete} }

// Writes is a row inserted into, updated in or deleted from table.
func Writes(table string) TableWrite {
	return TableWrite{table: table, ops: opInsert | opUpdate | opDelete}
}

type tableWatch struct {
	writes []TableWrite
	b      wake.Broadcast
}

type preUpdateHooker interface {
	RegisterPreUpdateHook(sqlite.PreUpdateHookFn)
}

func newSerializer() *Serializer { return &Serializer{mu: make(chan struct{}, 1)} }

func (s *Serializer) lock()   { s.mu <- struct{}{} }
func (s *Serializer) unlock() { <-s.mu }

func (s *Serializer) WithTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) (err error) {
	s.lock()
	defer s.unlock()

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if err := conn.Raw(s.track); err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Raw(untrack)) }()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		// Rollback after a successful Commit is a harmless no-op that returns sql.ErrTxDone.
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	s.notify()
	return nil
}

// track records every row the transaction writes, triggers' included, into s.wrote.
func (s *Serializer) track(dc any) error {
	if s.wrote == nil {
		s.wrote = map[string]writeOps{}
	}
	clear(s.wrote)
	h, ok := dc.(preUpdateHooker)
	s.unknown = !ok
	if !ok {
		return nil
	}
	h.RegisterPreUpdateHook(func(d sqlite.SQLitePreUpdateData) {
		s.wrote[d.TableName] |= opOf(d.Op)
	})
	return nil
}

func untrack(dc any) error {
	if h, ok := dc.(preUpdateHooker); ok {
		h.RegisterPreUpdateHook(nil)
	}
	return nil
}

func opOf(op int32) writeOps {
	switch op {
	case sqlite3.SQLITE_INSERT:
		return opInsert
	case sqlite3.SQLITE_UPDATE:
		return opUpdate
	case sqlite3.SQLITE_DELETE:
		return opDelete
	}
	return opInsert | opUpdate | opDelete
}

func (s *Serializer) notify() {
	for _, b := range s.woken() {
		b.Notify()
	}
}

// woken is what the commit just made wakes, in order: the table watches first, so a loop woken by any commit (the
// outbox relay, which publishes the live frames) never runs before the access memo has heard of the same commit.
func (s *Serializer) woken() []*wake.Broadcast {
	out := make([]*wake.Broadcast, 0, len(s.watches)+1)
	for _, w := range s.watches {
		if s.unknown || w.wokenBy(s.wrote) {
			out = append(out, &w.b)
		}
	}
	return append(out, &s.committed)
}

func (w *tableWatch) wokenBy(wrote map[string]writeOps) bool {
	for _, tw := range w.writes {
		if wrote[tw.table]&tw.ops != 0 {
			return true
		}
	}
	return false
}

// watch returns a broadcast that a commit wakes only when it made one of writes.
func (s *Serializer) watch(writes []TableWrite) *wake.Broadcast {
	s.lock()
	defer s.unlock()
	w := &tableWatch{writes: writes}
	s.watches = append(s.watches, w)
	return &w.b
}
