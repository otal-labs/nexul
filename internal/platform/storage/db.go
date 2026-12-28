package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// WAL gives concurrent readers, synchronous(NORMAL) is safe under it, and busy_timeout waits on a writer only because transactions begin immediate.
// journal_size_limit truncates the -wal to 32 MiB after a checkpoint, so a large purge does not leave it at its peak size until restart.
const pragmas = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=journal_size_limit(33554432)&_txlock=immediate"

func OpenDB(path string) (*sql.DB, error) {
	if errSearchFunctions != nil {
		return nil, fmt.Errorf("open sqlite: %w", errSearchFunctions)
	}
	db, err := sql.Open("sqlite", path+"?"+pragmas)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// A single connection turns one stuck statement into an outage; the lifetime cap recycles stale WAL snapshots.
	db.SetMaxOpenConns(8)
	// Opening a connection re-parses the whole schema, so a burst must never close the ones it opened.
	db.SetMaxIdleConns(8)
	db.SetConnMaxLifetime(5 * time.Minute)
	return db, nil
}

// sqliteIOErr is the class of codes a file that can't be read, written or grown gives.
const sqliteIOErr = 10

// tooFull is the free space below which SQLite can't open a database: its -shm file alone grows by 32 KiB.
const tooFull = 1 << 20

// NameFullDisk says that the disk is full when that is why err, met opening or writing the database at path, came: SQLite
// reports an -shm file it can't grow as "disk I/O error (4874)", which reads as a broken disk.
func NameFullDisk(path string, err error) error { return nameFullDisk(path, err, osfile.Free) }

func nameFullDisk(path string, err error, freeOn func(string) (int64, error)) error {
	var se *sqlite.Error
	if !errors.As(err, &se) || se.Code()&0xff != sqliteIOErr {
		return err
	}
	dir := filepath.Dir(path)
	free, freeErr := freeOn(dir)
	if freeErr != nil || free >= tooFull {
		return err
	}
	return fmt.Errorf("the disk that holds %s is full: free some space on it, then start again (%w)", dir, err)
}

// idsJSON renders a string list as a JSON array, [] for none: how a list column is stored, and the form a query reads a
// runtime set in through json_each, so one static statement serves any number of ids and may name the set twice.
func idsJSON(ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal(ids) //nolint:errcheck // a []string always encodes
	return string(b)
}

// each converts rows, or fails with the first that can't be read.
func each[Row, T any](rows []Row, to func(Row) (T, error)) ([]T, error) {
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		v, err := to(row)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// toAll converts rows with a converter that can't fail.
func toAll[Row, T any](rows []Row, to func(Row) T) []T {
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		out = append(out, to(row))
	}
	return out
}
