//go:build !windows

package osfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// ActAsOwner has a process that root started go on as the owner of dir, for good. In a folder a service owns, the
// service can put a link where root is about to read, write or change a file; its owner reaches nothing through one that
// it could not reach before, and what it writes is the service's to open. For a folder yet to be made, the owner is that
// of the one it goes in.
func ActAsOwner(dir string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	var st unix.Stat_t
	err := unix.Stat(dir, &st)
	for errors.Is(err, unix.ENOENT) && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
		err = unix.Stat(dir, &st)
	}
	if err != nil {
		return fmt.Errorf("read the owner of %s: %w", dir, err)
	}
	if st.Uid == 0 {
		return nil
	}
	uid, gid := int(st.Uid), int(st.Gid)
	if err := errors.Join(syscall.Setgroups([]int{gid}), syscall.Setgid(gid), syscall.Setuid(uid)); err != nil {
		return fmt.Errorf("go on as the owner of %s: %w", dir, err)
	}
	return nil
}

// ownLikeFolder gives a file root has just made the owner of the folder it is in. It works on the open file, so nothing
// put at its path meanwhile is changed instead.
func ownLikeFolder(f *os.File, dir string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	var st unix.Stat_t
	if err := unix.Stat(dir, &st); err != nil {
		return fmt.Errorf("read the owner of %s: %w", dir, err)
	}
	return f.Chown(int(st.Uid), int(st.Gid))
}

// likeFile gives f the owner and mode of the file at path, if there is one. A link there is not followed.
func likeFile(f *os.File, path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return nil
	}
	if err != nil {
		return err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
		if err := f.Chown(int(st.Uid), int(st.Gid)); err != nil {
			return err
		}
	}
	return f.Chmod(info.Mode().Perm())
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
