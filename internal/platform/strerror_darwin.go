//go:build darwin

package platform

import (
	"fmt"
	"syscall"
)

// errnoNames: darwin (macOS) BSD numbering — verified against Go's
// zerrors_darwin_arm64.go / zerrors_darwin_amd64.go (identical values on
// both architectures; they mirror the system sys/errno.h the official C
// build uses). The numbering differs from Linux in ways a shared table
// cannot express: EDEADLK=11/EAGAIN=35 are swapped relative to Linux,
// ELOOP=62, ENAMETOOLONG=63, ENOTEMPTY=66, ENOLCK=77, ENOSYS=78. Darwin
// numbers 36..61 belong to errnos outside the file-operation message set
// and deliberately fall through to the host fallback — on this host
// UnknownErrnoFormat ("Unknown error: %d", the colon included; C probe
// 2026-12-20). Messages come from the shared errnoStrings except five
// BSD-divergent names, which errnoStringOverrides below carries. CI
// evidence 2026-12-20 (run 50625138111, macos/arm64): the
// linux-only table rendered "Unknown error 62/63" for the reachable
// ELOOP/ENAMETOOLONG arms; this table closes that gap.
var errnoNames = map[int]string{
	int(syscall.EPERM):        "EPERM",
	int(syscall.ENOENT):       "ENOENT",
	int(syscall.ESRCH):        "ESRCH",
	int(syscall.EINTR):        "EINTR",
	int(syscall.EIO):          "EIO",
	int(syscall.ENXIO):        "ENXIO",
	int(syscall.E2BIG):        "E2BIG",
	int(syscall.ENOEXEC):      "ENOEXEC",
	int(syscall.EBADF):        "EBADF",
	int(syscall.ECHILD):       "ECHILD",
	int(syscall.EDEADLK):      "EDEADLK",
	int(syscall.ENOMEM):       "ENOMEM",
	int(syscall.EACCES):       "EACCES",
	int(syscall.EFAULT):       "EFAULT",
	int(syscall.ENOTBLK):      "ENOTBLK",
	int(syscall.EBUSY):        "EBUSY",
	int(syscall.EEXIST):       "EEXIST",
	int(syscall.EXDEV):        "EXDEV",
	int(syscall.ENODEV):       "ENODEV",
	int(syscall.ENOTDIR):      "ENOTDIR",
	int(syscall.EISDIR):       "EISDIR",
	int(syscall.EINVAL):       "EINVAL",
	int(syscall.ENFILE):       "ENFILE",
	int(syscall.EMFILE):       "EMFILE",
	int(syscall.ENOTTY):       "ENOTTY",
	int(syscall.ETXTBSY):      "ETXTBSY",
	int(syscall.EFBIG):        "EFBIG",
	int(syscall.ENOSPC):       "ENOSPC",
	int(syscall.ESPIPE):       "ESPIPE",
	int(syscall.EROFS):        "EROFS",
	int(syscall.EMLINK):       "EMLINK",
	int(syscall.EPIPE):        "EPIPE",
	int(syscall.EDOM):         "EDOM",
	int(syscall.ERANGE):       "ERANGE",
	int(syscall.EAGAIN):       "EAGAIN",
	int(syscall.ENAMETOOLONG): "ENAMETOOLONG",
	int(syscall.ENOTEMPTY):    "ENOTEMPTY",
	int(syscall.ELOOP):        "ELOOP",
	int(syscall.ENOLCK):       "ENOLCK",
	int(syscall.ENOSYS):       "ENOSYS",
}

// UnknownErrno is the host's own fallback rendering for errno numbers
// outside the table (C probe 2026-12-20: macOS strerror(999) = "Unknown
// error: 999" — WITH the colon, unlike glibc; the function caliber exists
// because the UCRT's numberless "Unknown error" form cannot ride a format
// string — strerror_windows.go).
func UnknownErrno(n int) string { return fmt.Sprintf("Unknown error: %d", n) }

// errnoStringOverrides: darwin's BSD libc renders five names of this set
// with its own text — authoritative capture: a host cc probe over the
// <errno.h> names + strerror(1..80), 2026-12-20 (the shared errnoStrings
// carry the glibc caliber). Darwin numbers 36..40 are socket errnos
// (EINPROGRESS/EALREADY/ENOTSOCK/EDESTADDRREQ/EMSGSIZE) unreachable from a
// file operation, so they carry no entry — the same reachable-set caliber
// as the glibc table.
var errnoStringOverrides = map[string]string{
	"ENXIO":  "Device not configured",
	"EBUSY":  "Resource busy",
	"EXDEV":  "Cross-device link",
	"ENODEV": "Operation not supported by device",
	"ERANGE": "Result too large",
}
