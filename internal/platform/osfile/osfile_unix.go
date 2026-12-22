//go:build !windows

package osfile

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func tryLock(f *os.File) (bool, error) {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if errors.Is(err, unix.EWOULDBLOCK) {
			return false, nil
		}
		return err == nil, err
	}
}

// noFollow keeps root from opening what a link in a service's own folder points at.
const noFollow = unix.O_NOFOLLOW

// CopyOwner gives path the owner of like when root runs it: what root writes for a service, the service must open. A
// link at path is changed itself, never what it points at.
func CopyOwner(like, path string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	info, err := os.Stat(like)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("read the owner of %s", like)
	}
	return os.Lchown(path, int(st.Uid), int(st.Gid))
}

// Free is the space left for an unprivileged writer in the file system holding path, in bytes.
func Free(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}

// SameDisk reports whether a rename can take a file from folder a to folder b.
func SameDisk(a, b string) (bool, error) {
	var in, to unix.Stat_t
	if err := errors.Join(unix.Stat(a, &in), unix.Stat(b, &to)); err != nil {
		return false, err
	}
	return in.Dev == to.Dev, nil
}

// crossesDisks is how a rename to another file system fails.
const crossesDisks = syscall.EXDEV
