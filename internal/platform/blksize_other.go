//go:build !unix

package platform

import "os"

// FileBlksize reports the st_blksize of f — false on !unix: the Windows
// stat backend carries no block size, so the caller's BUFSIZ fallback
// applies. (The official's Windows CRT buffers per its own defaults; the
// POSIX arm the reference conformance runs on keys on st_blksize — see
// the unix arm. golua54's io file handles keep one width per platform,
// registered in the iolib package doc.)
func FileBlksize(f *os.File) (int64, bool) { return 0, false }
