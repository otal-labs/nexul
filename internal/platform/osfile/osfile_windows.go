//go:build windows

package osfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// tryLock locks one byte far past the holder's name, because Windows keeps others from reading what is locked.
func tryLock(f *os.File) (bool, error) {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{Offset: 1 << 30})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return false, nil
	}
	return err == nil, err
}

const noFollow = 0

// ActAsOwner does nothing: a server here runs as the person who installs it.
func ActAsOwner(string) error { return nil }

// ownLikeFolder does nothing: files take their folder's permissions here.
func ownLikeFolder(*os.File, string) error { return nil }

// likeFile does nothing: a file takes its folder's permissions here.
func likeFile(*os.File, string) error { return nil }

// Free is the space left for the person on the volume holding path, in bytes.
func Free(path string) (int64, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(name, &free, nil, nil); err != nil {
		return 0, err
	}
	return int64(free), nil
}

// SameDisk reports whether a rename can take a file from folder a to folder b.
func SameDisk(a, b string) (bool, error) {
	in, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false, err
	}
	to, err := filepath.EvalSymlinks(b)
	return strings.EqualFold(filepath.VolumeName(in), filepath.VolumeName(to)), err
}

// crossesDisks is how Windows words a rename to another volume.
const crossesDisks = windows.ERROR_NOT_SAME_DEVICE
