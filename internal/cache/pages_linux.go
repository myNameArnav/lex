//go:build linux

package cache

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropPages drops [off, off+n) of a finished stretch of copy from the page
// cache: the copy's dirty pages are written out first (only clean pages
// can be dropped), then both files' pages go.
func dropPages(src, dst *os.File, off, n int64) {
	fd := int(dst.Fd())
	_ = unix.SyncFileRange(fd, off, n, unix.SYNC_FILE_RANGE_WAIT_BEFORE|unix.SYNC_FILE_RANGE_WRITE|unix.SYNC_FILE_RANGE_WAIT_AFTER)
	_ = unix.Fadvise(fd, off, n, unix.FADV_DONTNEED)
	_ = unix.Fadvise(int(src.Fd()), off, n, unix.FADV_DONTNEED)
}
