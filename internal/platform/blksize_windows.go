//go:build windows

package platform

import (
	"os"
)

// FileBlksize reports false on windows: the Go stat backend carries no
// block size there, so the caller's BUFSIZ fallback applies. (The official
// Windows CRT buffers per its own defaults; the POSIX reference hosts key
// on st_blksize — see the linux/darwin arms.) Carved out of the former
// !unix arm when the channel family was unified onto the canonical
// windows/linux/darwin/other naming (PRJ-023) — same value on this host as
// before the split.
func FileBlksize(f *os.File) (int64, bool) {
	return 0, false
}
