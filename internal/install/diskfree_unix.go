//go:build !windows

package install

import "golang.org/x/sys/unix"

// diskFree is the space left for an unprivileged writer in the file system holding path, in bytes.
func diskFree(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
