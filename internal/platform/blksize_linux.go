//go:build linux

package platform

import (
	"os"
	"syscall"
)

// FileBlksize reports the st_blksize of f — the block width glibc's
// _IO_file_doallocate gives a regular file's stdio buffer, i.e. the
// effective write-buffer width of the official io file handles on Linux.
// Probe-verified against the reference host (2026-12-19): a size-16 setvbuf
// request still buffered 64 bytes and a 5000-byte write flushed exactly
// st_blksize (4096 here) — glibc ignores the setvbuf size when buf == NULL
// and allocates st_blksize at the first I/O.
//
// false when the file cannot be stat'd or the stat backend carries no block
// size; the caller's BUFSIZ fallback (glibc's default for non-regular
// files) applies. The no-unsafe caliber (ADR-0009): the value comes through
// fs.FileInfo.Sys's *syscall.Stat_t, the same seam IsTTY uses. This arm
// shares one mechanism with its darwin sibling.
func FileBlksize(f *os.File) (int64, bool) {
	st, err := f.Stat()
	if err != nil {
		return 0, false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int64(sys.Blksize), true
}
