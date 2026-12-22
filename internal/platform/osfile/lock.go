// Package osfile holds the file operations the standard library leaves to each system: a lock that ends with its
// process, a rename that never replaces, a file's owner, and a disk's free space.
package osfile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Lock is a held lock. The system drops it when the process ends, however it ends, so a crash leaves nothing behind.
type Lock struct{ f *os.File }

// HeldError says another process holds the lock, and how that process named itself.
type HeldError struct{ By string }

func (e *HeldError) Error() string { return "held by " + e.By }

const lockRetry = 100 * time.Millisecond

// Acquire takes the lock on the file at path, which it makes and never removes, waiting for it until ctx is done. as
// is how the holder is named to whoever is refused. The file belongs to its folder's owner, so root taking the lock
// first does not keep a service user from it.
func Acquire(ctx context.Context, path, as string) (*Lock, error) {
	for {
		f, err := openLock(path)
		if err != nil {
			return nil, fmt.Errorf("open the lock %s: %w", path, err)
		}
		got, err := tryLock(f)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("lock %s: %w", path, err), f.Close())
		}
		if got && stillAt(f, path) {
			// best-effort: a holder that may only read the file still holds the lock
			if f.Truncate(0) == nil {
				_, _ = fmt.Fprintf(f, "%s (pid %d) since %s", as, os.Getpid(), time.Now().UTC().Format("2006-01-02 15:04 MST")) //nolint:errcheck // see above
			}
			return &Lock{f: f}, nil
		}
		by := holder(f)
		if err := f.Close(); err != nil {
			return nil, err
		}
		if got {
			continue // whoever removed the file has let go of it, and the next one is a new file
		}
		select {
		case <-ctx.Done():
			return nil, &HeldError{By: by}
		case <-time.After(lockRetry):
		}
	}
}

// Release lets go of the lock before the process ends; on a nil lock it does nothing.
func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	return l.f.Close()
}

func openLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|noFollow, 0o644)
	if errors.Is(err, os.ErrPermission) {
		return os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	}
	if err != nil {
		return nil, err
	}
	if err := CopyOwner(filepath.Dir(path), path); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func stillAt(f *os.File, path string) bool {
	opened, err := f.Stat()
	if err != nil {
		return false
	}
	now, err := os.Stat(path)
	return err == nil && os.SameFile(opened, now)
}

func holder(f *os.File) string {
	name, err := io.ReadAll(io.NewSectionReader(f, 0, 1<<10))
	if err != nil || len(name) == 0 {
		return "another process"
	}
	return strings.TrimSpace(string(name))
}
