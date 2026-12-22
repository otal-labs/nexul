package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// lockWait bounds how long a start or a command waits for whoever holds a lock: a server that is stopping lets go
// within it, and a service manager starts one that gave up again.
const lockWait = 10 * time.Second

// DatabaseLock is the one hold on a database's files. A server keeps it from before it swaps a staged restore in until
// it exits, and a rollback for as long as it runs, so no two of them ever work on the same files (ADR 0229).
type DatabaseLock struct {
	dbPath string
	held   *osfile.Lock
}

// LockDatabase takes the database at dbPath for this process, named as to whoever is refused meanwhile. The system
// drops it with the process, so a crash or a power cut never keeps the next start out.
func LockDatabase(ctx context.Context, dbPath, as string) (*DatabaseLock, error) {
	held, err := takeLock(ctx, dbPath+".lock", as)
	if by := (*osfile.HeldError)(nil); errors.As(err, &by) {
		return nil, fmt.Errorf("the database %s is in use by %s; only one process may use it, so stop that one first", dbPath, by.By)
	}
	return &DatabaseLock{dbPath: dbPath, held: held}, err
}

// Release gives the database up before the process ends.
func (l *DatabaseLock) Release() error { return l.held.Release() }

// lockRestoreDir keeps a restore from being staged while a start swaps one in. It is not the database's lock, which a
// serving server holds: a restore is staged beside a running one.
func lockRestoreDir(ctx context.Context, dbPath, as string) (*osfile.Lock, error) {
	held, err := takeLock(ctx, dbPath+".restore-lock", as)
	if by := (*osfile.HeldError)(nil); errors.As(err, &by) {
		return nil, fmt.Errorf("%s is working on the restore files beside %s; try again when it is done", by.By, dbPath)
	}
	return held, err
}

// awaitRestoreDir is lockRestoreDir for a start, which waits for as long as a restore command is copying its backup: a
// large one takes longer than lockWait, and the command never holds the lock while it waits for a person.
func awaitRestoreDir(ctx context.Context, dbPath, as string) (*osfile.Lock, error) {
	for {
		held, err := takeLock(ctx, dbPath+".restore-lock", as)
		by := (*osfile.HeldError)(nil)
		if !errors.As(err, &by) {
			return held, err
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("gave up waiting for %s: %w", by.By, ctx.Err())
		}
		slog.Info("the start waits for a restore that is being copied", "holder", by.By)
	}
}

// takeLock waits for the lock at path. Only another holder is an error: a folder that can't hold a lock must not keep
// a server from starting.
func takeLock(ctx context.Context, path, as string) (*osfile.Lock, error) {
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	held, err := osfile.Acquire(ctx, path, as)
	if by := (*osfile.HeldError)(nil); err != nil && !errors.As(err, &by) {
		slog.Warn("going on without a lock, so nothing keeps a second server off this database", "error", err)
		return nil, nil
	}
	return held, err
}
