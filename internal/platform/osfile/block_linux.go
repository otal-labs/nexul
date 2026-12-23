package osfile

import (
	"cmp"

	"golang.org/x/sys/unix"
)

// blockSize is what a file system counts its free blocks in. Bsize is only the size it likes to be read in, which a
// FUSE or virtiofs mount may give as many times that.
func blockSize(st *unix.Statfs_t) int64 { return cmp.Or(int64(st.Frsize), int64(st.Bsize)) }
