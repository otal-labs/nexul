package osfile

import (
	"errors"
	"os"
	"syscall"
)

// Rename renames src to dst and fails with os.ErrExist when there is a file at dst, which it never replaces.
func Rename(src, dst string) error {
	err := renameNew(src, dst)
	if !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) {
		return err
	}
	// A file system that can't promise it leaves the check to us; the callers hold a lock against each other.
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(&os.LinkError{Op: "rename", Old: src, New: dst, Err: os.ErrExist}, err)
	}
	return os.Rename(src, dst)
}

// CrossesDisks reports whether a rename failed because src and dst are on two disks.
func CrossesDisks(err error) bool { return errors.Is(err, crossesDisks) }
