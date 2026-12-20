//go:build darwin

package platform

import (
	"os"
	"syscall"
)

// FileBlksize reports the st_blksize of f — the block width the host libc's
// stdio buffer allocation gives a regular file's buffer, i.e. the effective
// write-buffer width of the official io file handles on macOS. The probe
// behind this seam ran on the glibc reference host (2026-12-19): a size-16
// setvbuf request still buffered 64 bytes and a 5000-byte write flushed
// exactly st_blksize (4096 there) — libc ignores the setvbuf size when
// buf == NULL and allocates st_blksize at the first I/O; the darwin libc
// caliber is unverified on a reference build (no official darwin binary
// probe — registered best effort).
//
// false when the file cannot be stat'd or the stat backend carries no block
// size; the caller's BUFSIZ fallback applies. The no-unsafe caliber
// (ADR-0009): the value comes through fs.FileInfo.Sys's *syscall.Stat_t,
// the same seam IsTTY uses. This arm shares one mechanism with its linux
// sibling.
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
