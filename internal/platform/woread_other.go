//go:build !windows

package platform

import "syscall"

// WoReadErrno is the errno the official surfaces when a read hits a
// stream with no read direction: POSIX glibc sets EBADF per the stream
// rule (golden-verified — the i11_modes official capture: a read on the
// write-only handle returns (nil, "Bad file descriptor", 9); the zz8
// probe's read-from-"w"-popen arm agrees), which is also what Go's
// native OS read fails with.
func WoReadErrno() int { return int(syscall.EBADF) }
