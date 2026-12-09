//go:build !windows

package runner

import "golang.org/x/sys/unix"

// freeDisk is the space left for the person in the file system holding path, in bytes.
func freeDisk(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}

// diskUsage is the file system holding path as df(1) reads it: used, and used plus what is left for a person.
func diskUsage(path string) (used, total int64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	used = int64(st.Blocks-st.Bfree) * int64(st.Bsize)
	return used, used + int64(st.Bavail)*int64(st.Bsize), nil
}
